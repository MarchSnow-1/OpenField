// 本文件实现 OpenField 的 HTTP Dispatch 与 PC SDK OAuth 兼容层，提供启动校验与账号登录接口
// 账号令牌保存在并发安全的内存映射中，供游戏 TCP 网关在收到 VerifyLoginTokenReq 时查询玩家身份
//
// This file implements the OpenField HTTP Dispatch and PC SDK OAuth compatibility server, exposing startup-check and account-login endpoints
// Issued session tokens are stored in a concurrency-safe in-memory map so the TCP gateway can resolve player identity on VerifyLoginTokenReq
package dispatch

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openfield/internal/config"
	"openfield/internal/store"
)

// HTTP 服务的超时与请求体上限
// 限制慢连接占用与超大请求体，避免无认证端点被用作资源耗尽入口
//
// HTTP server timeouts and request body limits
// These bound slow-peer resource usage and oversized bodies on unauthenticated endpoints
const (
	httpReadTimeout     = 30 * time.Second
	httpWriteTimeout    = 60 * time.Second
	httpIdleTimeout     = 120 * time.Second
	maxRequestBodyBytes = 8 << 20
)

type AccountSession struct {
	UID      uint32
	Username string
	Token    string
}

// TokenStore 维护账号与会话令牌映射，当注入 store.AccountStore 时自动持久化至底层数据库
//
// TokenStore manages account and session token mappings, persisting through store.AccountStore when configured
type TokenStore struct {
	accounts store.AccountStore
	mu       sync.RWMutex
	byUser   map[string]*AccountSession
	byToken  map[string]*AccountSession
	nextUID  atomic.Uint32
}

// NewTokenStore 初始化令牌存储；当 accounts 非空时优先经由统一存储接口持久化账号与令牌
//
// NewTokenStore creates a token store backed by accounts when non-nil, or in-memory maps when nil
func NewTokenStore(accounts store.AccountStore) *TokenStore {
	s := &TokenStore{
		accounts: accounts,
		byUser:   make(map[string]*AccountSession),
		byToken:  make(map[string]*AccountSession),
	}
	s.nextUID.Store(1000000)
	return s
}

// IssueOrGet 为指定用户名获取或创建账号会话，写库失败时返回错误
// IssueOrGet looks up or creates an account session for username, returning an error when persistence fails
func (s *TokenStore) IssueOrGet(username string) (*AccountSession, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		username = "example"
	}
	if s.accounts != nil {
		ctx := context.Background()
		if acc, err := s.accounts.GetAccountByUsername(ctx, username); err == nil {
			if acc.Token == "" {
				acc.Token = randomHex(16)
				if err := s.accounts.UpdateAccountToken(ctx, acc.UID, acc.Token); err != nil {
					return nil, fmt.Errorf("issue token for %q: %w", username, err)
				}
			}
			return &AccountSession{UID: acc.UID, Username: acc.Username, Token: acc.Token}, nil
		}
		tok := randomHex(16)
		if acc, err := s.accounts.CreateAccount(ctx, username, "", tok); err == nil {
			return &AccountSession{UID: acc.UID, Username: acc.Username, Token: acc.Token}, nil
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if acc, ok := s.byUser[username]; ok {
		return acc, nil
	}
	uid := s.allocateUID()
	tok := randomHex(16)
	acc := &AccountSession{
		UID:      uid,
		Username: username,
		Token:    tok,
	}
	s.byUser[username] = acc
	s.byToken[tok] = acc
	return acc, nil
}

// ResolveByToken 严格按已签发的登录令牌查询账号，不自动创建未知账号
//
// ResolveByToken strictly resolves an issued login token without auto-creating unknown accounts
func (s *TokenStore) ResolveByToken(token string) (*AccountSession, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, false
	}
	if s.accounts != nil {
		if acc, err := s.accounts.GetAccountByToken(context.Background(), token); err == nil {
			return &AccountSession{UID: acc.UID, Username: acc.Username, Token: acc.Token}, true
		}
	}
	s.mu.RLock()
	acc, ok := s.byToken[token]
	s.mu.RUnlock()
	if ok && acc != nil {
		return acc, true
	}
	return nil, false
}

// ResolveByTokenOrSDKUID 按登录令牌或 sdkUid 查询账号会话，未命中时尝试创建本地持久化账号
//
// ResolveByTokenOrSDKUID resolves an account by token or sdkUid, attempting to create a persisted local account when absent
func (s *TokenStore) ResolveByTokenOrSDKUID(token, sdkUID string) *AccountSession {
	if acc, ok := s.ResolveByToken(token); ok {
		return acc
	}
	name := sdkUID
	if name == "" {
		name = "example"
	}
	acc, _ := s.IssueOrGet(name)
	return acc
}

// DeleteAccountByUID 按 UID 删除账号并返回被删账号信息，便于游戏引擎同步踢下在线会话
//
// DeleteAccountByUID deletes an account by UID and returns the removed account so the game engine can kick any active session
func (s *TokenStore) DeleteAccountByUID(uid uint32) (*store.Account, error) {
	if uid == 0 {
		return nil, errors.New("uid must be positive")
	}
	if s.accounts != nil {
		acc, err := s.accounts.DeleteAccountByUID(context.Background(), uid)
		if errors.Is(err, store.ErrNotFound) {
			return nil, fmt.Errorf("account uid=%d not found", uid)
		}
		return acc, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for uname, acc := range s.byUser {
		if acc.UID == uid {
			delete(s.byUser, uname)
			delete(s.byToken, acc.Token)
			return &store.Account{UID: acc.UID, Username: acc.Username}, nil
		}
	}
	return nil, fmt.Errorf("account uid=%d not found", uid)
}

// AccountExistsByUID 判断指定 UID 是否已注册账号，供控制台在写入前拒绝未知目标
//
// AccountExistsByUID reports whether an account is registered for the UID so the console can reject unknown targets before writing
func (s *TokenStore) AccountExistsByUID(uid uint32) (bool, error) {
	if uid == 0 {
		return false, nil
	}
	if s.accounts != nil {
		_, err := s.accounts.GetAccountByUID(context.Background(), uid)
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, acc := range s.byUser {
		if acc.UID == uid {
			return true, nil
		}
	}
	return false, nil
}

// ChangePasswordByUID 按 UID 修改账号密码并作废旧会话令牌
//
// ChangePasswordByUID updates an account's password hash by UID and invalidates its old session token
func (s *TokenStore) ChangePasswordByUID(uid uint32, newPassword string) (*store.Account, error) {
	if uid == 0 {
		return nil, errors.New("uid must be positive")
	}
	if len(newPassword) < 4 || len(newPassword) > 128 {
		return nil, errors.New("password must be 4-128 characters")
	}
	passHash := hashPassword(newPassword)
	newTok := randomHex(16)
	if s.accounts != nil {
		acc, err := s.accounts.UpdateAccountPasswordByUID(context.Background(), uid, passHash, newTok)
		if errors.Is(err, store.ErrNotFound) {
			return nil, fmt.Errorf("account uid=%d not found", uid)
		}
		return acc, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, acc := range s.byUser {
		if acc.UID == uid {
			delete(s.byToken, acc.Token)
			acc.Token = newTok
			s.byToken[newTok] = acc
			return &store.Account{UID: acc.UID, Username: acc.Username, Token: newTok}, nil
		}
	}
	return nil, fmt.Errorf("account uid=%d not found", uid)
}

func (s *TokenStore) ListAccounts() ([]*store.Account, error) {
	if s.accounts != nil {
		return s.accounts.ListAccounts(context.Background())
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*store.Account, 0, len(s.byUser))
	for _, acc := range s.byUser {
		out = append(out, &store.Account{UID: acc.UID, Username: acc.Username, Token: acc.Token})
	}
	return out, nil
}

// Register 创建新账号并将加盐密码哈希写入统一存储，用户名已存在时返回错误
//
// Register creates a new account with a salted password hash in storage, returning an error if the username already exists
func (s *TokenStore) Register(username, password string) (*AccountSession, error) {
	username = strings.TrimSpace(username)
	if username == "" || len(username) > 128 {
		return nil, errors.New("account must be 1-128 bytes")
	}
	if len(password) < 4 || len(password) > 128 {
		return nil, errors.New("password must be 4-128 characters")
	}
	passHash := hashPassword(password)
	tok := randomHex(16)

	if s.accounts != nil {
		ctx := context.Background()
		if _, err := s.accounts.GetAccountByUsername(ctx, username); err == nil {
			return nil, errors.New("username already exists")
		}
		acc, err := s.accounts.CreateAccount(ctx, username, passHash, tok)
		if err != nil {
			return nil, err
		}
		return &AccountSession{UID: acc.UID, Username: acc.Username, Token: acc.Token}, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.byUser[username]; exists {
		return nil, errors.New("username already exists")
	}
	uid := s.allocateUID()
	acc := &AccountSession{UID: uid, Username: username, Token: tok}
	s.byUser[username] = acc
	s.byToken[tok] = acc
	return acc, nil
}

// allocateUID 递增内存编号，遇到保留给内置虚拟好友的编号时继续取下一个
//
// allocateUID advances the in-memory sequence and skips the ID reserved for the built-in virtual friend
func (s *TokenStore) allocateUID() uint32 {
	for {
		uid := s.nextUID.Add(1)
		if uid != store.ReservedVirtualFriendUID {
			return uid
		}
	}
}

// Authenticate 严格校验用户名与密码并签发新会话令牌，拒绝未设置密码或密码不匹配的账号
//
// Authenticate strictly verifies username and password and issues a fresh session token, rejecting accounts without a password hash or with a wrong password
func (s *TokenStore) Authenticate(username, password string) (*AccountSession, error) {
	username = strings.TrimSpace(username)
	if username == "" || len(username) > 128 {
		return nil, errors.New("account must be 1-128 bytes")
	}
	if password == "" {
		return nil, errors.New("password is required")
	}
	if s.accounts != nil {
		ctx := context.Background()
		acc, err := s.accounts.GetAccountByUsername(ctx, username)
		if errors.Is(err, store.ErrNotFound) {
			return nil, errors.New("account not found; create one via server console 'account create <user> <pass>'")
		}
		if err != nil {
			return nil, err
		}
		if acc.PasswordHash == "" || !verifyPassword(password, acc.PasswordHash) {
			return nil, errors.New("incorrect password")
		}
		tok := randomHex(16)
		if err := s.accounts.UpdateAccountToken(ctx, acc.UID, tok); err != nil {
			return nil, err
		}
		return &AccountSession{UID: acc.UID, Username: acc.Username, Token: tok}, nil
	}
	return nil, errors.New("password authentication requires an account store; create an account via server console first")
}

func hashPassword(password string) string {
	salt := randomHex(16)
	sum := sha256.Sum256([]byte(salt + ":" + password))
	return salt + "$" + hex.EncodeToString(sum[:])
}

func verifyPassword(password, stored string) bool {
	parts := strings.SplitN(stored, "$", 2)
	if len(parts) != 2 {
		return false
	}
	sum := sha256.Sum256([]byte(parts[0] + ":" + password))
	actual := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(actual), []byte(parts[1])) == 1
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type Server struct {
	cfg    *config.Config
	tokens *TokenStore
	srv    *http.Server
	tlsSrv *http.Server
}

func NewServer(cfg *config.Config, tokens *TokenStore) *Server {
	s := &Server{
		cfg:    cfg,
		tokens: tokens,
	}
	mux := http.NewServeMux()
	s.registerRoutes(mux)
	handler := limitRequestBodyMiddleware(loggingMiddleware(mux))
	s.srv = &http.Server{
		Addr:              cfg.Dispatch.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
	}
	if strings.TrimSpace(cfg.Dispatch.OAuthListenAddr) != "" {
		s.tlsSrv = &http.Server{
			Addr:              cfg.Dispatch.OAuthListenAddr,
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       httpReadTimeout,
			WriteTimeout:      httpWriteTimeout,
			IdleTimeout:       httpIdleTimeout,
		}
	}
	return s
}

// Handler 返回内部 HTTP 路由处理器，方便单元测试与反向代理复用
//
// Handler returns the underlying http.Handler for unit tests or external TLS proxies
func (s *Server) Handler() http.Handler {
	return s.srv.Handler
}

// Start 启动 HTTP 与可选 HTTPS（如 443）监听并在 ctx 取消时优雅关闭
//
// Start begins serving HTTP and optional HTTPS (e.g. 443) requests and shuts down gracefully when ctx is canceled
func (s *Server) Start(ctx context.Context) error {
	lang := dispatchLanguage(s.cfg)
	if s.tlsSrv != nil {
		cert, err := loadOrCreateTLSCert(s.cfg.Dispatch.TLSCertFile, s.cfg.Dispatch.TLSKeyFile, s.cfg.Dispatch.TLSExtraHosts)
		if err != nil {
			log.Printf("[dispatch] warning: HTTPS listener %s disabled (tls cert error: %v)", s.tlsSrv.Addr, err)
		} else {
			s.tlsSrv.TLSConfig = &tls.Config{
				MinVersion:   tls.VersionTLS12,
				Certificates: []tls.Certificate{cert},
			}
			go func() {
				log.Printf("%s", dispatchMessage(lang, "https_listening", s.tlsSrv.Addr, s.cfg.Dispatch.TLSCertFile))
				if err := s.tlsSrv.ListenAndServeTLS("", ""); err != nil && err != http.ErrServerClosed {
					log.Printf("[dispatch] warning: HTTPS listener %s failed: %v", s.tlsSrv.Addr, err)
				}
			}()
		}
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.srv.Shutdown(shutCtx)
		if s.tlsSrv != nil {
			_ = s.tlsSrv.Shutdown(shutCtx)
		}
	}()
	log.Printf("%s", dispatchMessage(lang, "http_listening", s.cfg.Dispatch.ListenAddr))
	err := s.srv.ListenAndServe()
	if err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func (s *Server) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/", s.handleRoot)
	mux.HandleFunc("/dispatch/client_hot_update", s.handleHotUpdate)
	mux.HandleFunc("/dispatch/region_info", s.handleRegionInfo)
	mux.HandleFunc("/dispatch/get_login_url_list", s.handleLoginURLList)
	mux.HandleFunc("/dispatch/get_notice_list", s.handleNoticeList)
	mux.HandleFunc("/dispatch/get_notice_url_list", s.handleNoticeURLList)
	mux.HandleFunc("/Packages/ForceUpdateConfig.json", s.handleForceUpdateConfig)
	mux.HandleFunc("/resolve", s.handleResolve)

	mux.HandleFunc("/openapi/oauth", s.handleOAuthPage)
	mux.HandleFunc("/open/oauth", s.handleOAuthPage)
	mux.HandleFunc("/api/register", s.handleAPIRegister)
	mux.HandleFunc("/api/login", s.handleAPILogin)
	mux.HandleFunc("/loginSuccess.html", s.handleEmptyOK)
	mux.HandleFunc("/loginCancel.html", s.handleEmptyOK)
	mux.HandleFunc("/userCenter/onlineHeartbeat", s.handleOnlineHeartbeat)
	mux.HandleFunc("/onlineHeartbeat", s.handleOnlineHeartbeat)
	mux.HandleFunc("/openCenter/checkToken", s.handleCheckToken)
	mux.HandleFunc("/openCenter/setGameRoleInfo", s.handleSetGameRoleInfo)
	mux.HandleFunc("/sync", s.handleSync)
	mux.HandleFunc("/config", s.handleSDKConfig)
	mux.HandleFunc("/v2/system/init", s.handleMobileSDKInit)
	mux.HandleFunc("/v2/user/registerVisitor", s.handleMobileSDKLogin(true))
	mux.HandleFunc("/v2/user/loginByName", s.handleMobileSDKLogin(false))
	mux.HandleFunc("/v2/user/registerByName", s.handleMobileSDKLogin(false))
	mux.HandleFunc("/v2/user/register", s.handleMobileSDKLogin(false))
	mux.HandleFunc("/v2/user/autoLogin", s.handleMobileSDKLogin(false))
	mux.HandleFunc("/v2/user/loginByToken", s.handleMobileSDKLogin(false))
	mux.HandleFunc("/v2/auth/asyUonline", s.handleMobileSDKOK)
	mux.HandleFunc("/v2/", s.handleMobileSDKFallback)

	if strings.TrimSpace(s.cfg.Dispatch.ResourcesDir) != "" || s.cfg.Dispatch.ResourceFallbackRedirect {
		mux.Handle("/Resources/", s.handleResources())
	}
	if photoDir := strings.TrimSpace(s.cfg.Dispatch.PhotoDir); photoDir != "" {
		if err := os.MkdirAll(photoDir, 0o755); err != nil {
			log.Printf("[dispatch] warning: create photo dir %s failed: %v", photoDir, err)
		}
		mux.HandleFunc("/photo/", s.handlePhoto(photoDir))
	}
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("OpenField Dispatch OK"))
}

func (s *Server) handleHotUpdate(w http.ResponseWriter, r *http.Request) {
	currentVersion := s.resolveClientVersion(r)
	effectiveIP := s.effectiveIPForRequest(r, s.cfg.Dispatch.PublicGateIP)
	rewrittenURLs := make([]string, 0, len(s.cfg.Dispatch.ResourceBaseURLs))
	for _, raw := range s.cfg.Dispatch.ResourceBaseURLs {
		rewrittenURLs = append(rewrittenURLs, rewriteLoopbackURL(raw, effectiveIP))
	}
	resURLs := strings.Join(rewrittenURLs, ";")
	log.Printf("[dispatch] client_hot_update remote=%s os=%q accountType=%q reqVersion=%q reqVersion2=%q -> currentVersion=%q",
		r.RemoteAddr, r.FormValue("os"), r.FormValue("accountType"), r.FormValue("version"), r.FormValue("version2"), currentVersion)
	writeJSON(w, map[string]any{
		"status":                 true,
		"message":                "success",
		"hotOssUrl":              resURLs,
		"currentVersion":         currentVersion,
		"server":                 s.cfg.Server.Region,
		"ssAppId":                "",
		"ssServerUrl":            "",
		"open_gm":                s.cfg.Server.OpenGM,
		"open_error_log":         false,
		"open_netConnecting_log": false,
		"ipAddress":              effectiveIP,
		"payUrl":                 "",
		"isTestServer":           false,
		"error_log_level":        2,
		"server_id":              s.cfg.Server.ServerID,
		"open_cs":                false,
		"serverTime":             time.Now().UnixMilli(),
	})
}

func (s *Server) handleRegionInfo(w http.ResponseWriter, r *http.Request) {
	currentVersion := s.resolveClientVersion(r)
	gateIP := s.effectiveIPForRequest(r, s.cfg.Dispatch.PublicGateIP)
	logIP := s.effectiveIPForRequest(r, s.cfg.Dispatch.PublicLogIP)
	photoCDN := rewriteLoopbackURL(s.cfg.Dispatch.PhotoShareCDNURL, gateIP)
	log.Printf("[dispatch] region_info remote=%s os=%q accountType=%q reqVersion=%q -> currentVersion=%q gate=%s:%d",
		r.RemoteAddr, r.FormValue("os"), r.FormValue("accountType"), r.FormValue("version"), currentVersion, gateIP, s.cfg.Dispatch.PublicGatePort)
	writeJSON(w, map[string]any{
		"status":              true,
		"message":             "success",
		"gate_tcp_ip":         gateIP,
		"gate_tcp_port":       s.cfg.Dispatch.PublicGatePort,
		"is_server_open":      true,
		"text":                "",
		"client_log_tcp_ip":   logIP,
		"client_log_tcp_port": s.cfg.Dispatch.PublicLogPort,
		"currentVersion":      currentVersion,
		"photo_share_cdn_url": photoCDN,
	})
}

// resolveClientVersion 根据客户端在表单或查询参数中上报的 program version 与 os 构造兼容的 currentVersion
// 程序版本回显客户端上报值，patch 版本按 os 分别替换为对应客户端的热更清单版本，避免强更拦截与清单 404
//
// resolveClientVersion builds a compatible currentVersion from the client's reported program version and os
// The program version echoes the client's reported value, and the patch version is replaced per os with the client's manifest version to avoid force-update blocks and manifest 404s
func (s *Server) resolveClientVersion(r *http.Request) string {
	_ = r.ParseForm()
	reqVer := strings.TrimSpace(r.FormValue("version"))
	if reqVer == "" {
		return s.cfg.Server.CurrentVersion()
	}
	if strings.Contains(reqVer, "_") {
		return reqVer
	}
	patchVer := s.cfg.Server.PatchVersion
	if strings.TrimSpace(r.FormValue("os")) == "1" && patchVer == "2026-11-25-17-28-12" {
		patchVer = "2026-11-25-17-28-15"
	}
	if strings.TrimSpace(r.FormValue("os")) == "2" && patchVer == "2026-11-25-17-28-12" {
		patchVer = "2026-11-25-17-28-26"
	}
	if patchVer == "" {
		return reqVer
	}
	return reqVer + "_" + patchVer
}

// effectiveIPForRequest 在默认回环配置面对局域网客户端时自动替换为本机监听接口 IP
// 避免手机等跨设备客户端拿到 127.0.0.1 导致连不上游戏网关
//
// effectiveIPForRequest replaces loopback defaults with the accepted local interface IP for non-loopback LAN clients
// This prevents mobile clients on another device from receiving 127.0.0.1 as the TCP gate address
func (s *Server) effectiveIPForRequest(r *http.Request, configured string) string {
	if !isLoopbackHost(configured) {
		return configured
	}
	remoteHost, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		remoteHost = strings.TrimSpace(r.RemoteAddr)
	}
	if remoteHost == "" || isLoopbackHost(remoteHost) {
		return configured
	}
	if localAddr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok && localAddr != nil {
		localHost, _, err := net.SplitHostPort(localAddr.String())
		if err == nil && localHost != "" && !isLoopbackHost(localHost) {
			return localHost
		}
	}
	return configured
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func rewriteLoopbackURL(rawURL, effectiveIP string) string {
	if rawURL == "" || effectiveIP == "" || isLoopbackHost(effectiveIP) {
		return rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || !isLoopbackHost(u.Hostname()) {
		return rawURL
	}
	if port := u.Port(); port != "" {
		u.Host = net.JoinHostPort(effectiveIP, port)
	} else {
		u.Host = effectiveIP
	}
	return u.String()
}

// handleLoginURLList 返回客户端登录页列表，即便未配置也输出合法的 LoginUrlList 数组
// 数组形状与 C# LoginUrls.LoginUrlList 保持一致，避免客户端反序列化空 body 报错
//
// handleLoginURLList returns the client login page list, emitting a valid LoginUrlList array even when unconfigured
// The array shape matches C# LoginUrls.LoginUrlList so the client does not fail on an empty body
func (s *Server) handleLoginURLList(w http.ResponseWriter, r *http.Request) {
	urls := s.cfg.Dispatch.LoginURLs
	if urls == nil {
		urls = []config.LoginURLEntry{}
	}
	writeJSON(w, map[string]any{
		"data": urls,
	})
}

func (s *Server) handleNoticeList(w http.ResponseWriter, r *http.Request) {
	data := s.cfg.Dispatch.Notices
	if data == nil {
		data = []config.NoticeEntry{}
	}
	writeJSON(w, map[string]any{
		"data":       data,
		"serverTime": time.Now().UnixMilli(),
	})
}

func (s *Server) handleNoticeURLList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"data": []string{},
	})
}

// handleForceUpdateConfig 返回空的强更配置数组，避免客户端因 404 弹出强更提示
//
// handleForceUpdateConfig returns an empty force-update array so the client does not prompt an update on 404
func (s *Server) handleForceUpdateConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"ChannelForceUpdateConfigs": []any{},
	})
}

// handleResolve 为自建 HTTPDNS 提供离线兜底，把查询域名映射到配置中的网关 IP
// 客户端传入的 domain 参数不参与鉴权，仅原样回显到 host 字段
// 应答按权威 DTO 补齐 host/ttl/ips/cip/cl，配置为空时回退至本机地址
//
// handleResolve provides an offline HTTPDNS fallback that maps the queried domain to the configured gateway IP
// The client-supplied domain parameter is not used for authorization and is echoed back in the host field
// The answer fills host/ttl/ips/cip/cl per the authoritative DTO and falls back to loopback when configuration is empty
func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	host := strings.TrimSpace(r.URL.Query().Get("domain"))
	if host == "" {
		host = "example.com"
	}
	ip := strings.TrimSpace(s.cfg.Dispatch.PublicGateIP)
	if ip == "" {
		ip = "127.0.0.1"
	}
	cip := r.RemoteAddr
	if h, _, err := net.SplitHostPort(cip); err == nil {
		cip = h
	}
	writeJSON(w, map[string]any{
		"host": host,
		"ttl":  60,
		"ips":  []string{ip},
		"cip":  cip,
		"cl":   []int{3},
	})
}

// handleResources 返回本地 YooAsset 资源处理器；开关开启且本地文件缺失时以 302 跳转到回源根地址下的相同路径
// 只有 GET 与 HEAD 请求参与回源，带穿越片段、目录形态或空路径的请求仍交给本地处理器处理
//
// handleResources serves local YooAsset resources and redirects a missing file to the same path under the fallback root when enabled
// Only GET and HEAD requests use the fallback; traversal segments, directory paths, and empty paths still go through the local handler
func (s *Server) handleResources() http.Handler {
	resourcesDir := strings.TrimSpace(s.cfg.Dispatch.ResourcesDir)
	local := http.NotFoundHandler()
	if resourcesDir != "" {
		local = http.StripPrefix("/Resources/", http.FileServer(http.Dir(resourcesDir)))
	}
	if !s.cfg.Dispatch.ResourceFallbackRedirect {
		return local
	}
	fallback, ok := parseResourceFallbackBaseURL(s.cfg.Dispatch.ResourceFallbackBaseURL)
	if !ok {
		log.Printf("[dispatch] warning: resource fallback redirect disabled: invalid resource_fallback_base_url")
		return local
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel, ok := resourceRelativePath(r.URL.Path)
		if ok && (r.Method == http.MethodGet || r.Method == http.MethodHead) && !localResourceExists(resourcesDir, rel) {
			target := *fallback
			target.Path = strings.TrimRight(target.Path, "/") + "/" + rel
			target.RawPath = ""
			target.RawQuery = r.URL.RawQuery
			target.ForceQuery = false
			http.Redirect(w, r, target.String(), http.StatusFound)
			return
		}
		local.ServeHTTP(w, r)
	})
}

// resourceRelativePath 返回 /Resources/ 之后逐段为普通名称的相对路径
// 空路径、结尾斜杠、反斜杠、空字节与 "."、".." 片段都不参与回源，避免把请求引向回源根之外
//
// resourceRelativePath returns the relative path after /Resources/ when every segment is a plain name
// Empty paths, trailing slashes, backslashes, NUL bytes, and "." or ".." segments are excluded from fallback so a request cannot leave the fallback root
func resourceRelativePath(requestPath string) (string, bool) {
	if !strings.HasPrefix(requestPath, "/Resources/") {
		return "", false
	}
	rel := strings.TrimPrefix(requestPath, "/Resources/")
	if rel == "" || strings.HasSuffix(rel, "/") || strings.ContainsAny(rel, "\\\x00") {
		return "", false
	}
	for _, segment := range strings.Split(rel, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", false
		}
	}
	return rel, true
}

// localResourceExists 判断本地资源目录中是否已有对应路径
// resourcesDir 为空时始终返回 false，本地存在文件或目录时由 FileServer 继续处理
//
// localResourceExists reports whether the local resource directory already has the requested path
// An empty resourcesDir always returns false, while an existing local file or directory stays with FileServer
func localResourceExists(resourcesDir, rel string) bool {
	if resourcesDir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(resourcesDir, filepath.FromSlash(rel)))
	return err == nil
}

// parseResourceFallbackBaseURL 解析并校验 302 回源根地址
// 规则与 config.Validate 保持一致，防止绕过配置加载直接构造服务时产生非法跳转目标
//
// parseResourceFallbackBaseURL parses and validates the 302 fallback root
// The rules match config.Validate so a server built without loading configuration cannot emit an invalid redirect target
func parseResourceFallbackBaseURL(raw string) (*url.URL, bool) {
	fallback, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !fallback.IsAbs() || fallback.Host == "" || fallback.RawQuery != "" || fallback.ForceQuery || fallback.Fragment != "" {
		return nil, false
	}
	scheme := strings.ToLower(fallback.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, false
	}
	return fallback, true
}

// handlePhoto 按客户端实际拉图路径提供照片静态文件，兼容 thumb 前缀与省略 webp 后缀的写法
// 文件名仅允许纯数字或数字加 webp 后缀，缺少后缀时自动补查 webp 文件，非法名称返回 404
//
// handlePhoto serves photo files using the client's real URL shapes, supporting the thumb prefix and an omitted webp suffix
// Only digit names with an optional webp suffix are allowed, a missing suffix triggers a webp lookup, and invalid names return 404
func (s *Server) handlePhoto(photoDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/photo/")
		name = strings.TrimPrefix(name, "thumb/")
		if !validPhotoName(name) {
			http.NotFound(w, r)
			return
		}
		path := filepath.Join(photoDir, name)
		if _, err := os.Stat(path); err != nil && !strings.HasSuffix(name, ".webp") {
			candidate := filepath.Join(photoDir, name+".webp")
			if _, altErr := os.Stat(candidate); altErr == nil {
				path = candidate
			}
		}
		if _, err := os.Stat(path); err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/webp")
		http.ServeFile(w, r, path)
	}
}

func validPhotoName(name string) bool {
	if name == "" || strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") {
		return false
	}
	base := strings.TrimSuffix(name, ".webp")
	if base == "" || strings.Contains(base, ".") {
		return false
	}
	for _, ch := range base {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

// handleOAuthPage 渲染本地登录页，并先校验 successUrl/cancelUrl 回跳参数
// 仅接受相对路径、本机回环地址、证书额外主机与官方回调路径，非法地址返回 400
// 合法地址经安全转义后注入页面脚本，页面脚本只把它们当作字符串值读取
//
// handleOAuthPage renders the local login page after validating successUrl/cancelUrl redirect parameters
// Only relative paths, loopback addresses, configured TLS extra hosts and official callback paths are accepted
// Validated values are JSON-escaped before injection so the page script reads them only as string values
func (s *Server) handleOAuthPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	targets := map[string]string{}
	allowSuffix := "false"
	for _, key := range []string{"successUrl", "cancelUrl"} {
		raw := strings.TrimSpace(q.Get(key))
		if raw == "" {
			continue
		}
		if !s.isTrustedRedirect(raw) {
			http.Error(w, "untrusted redirect url", http.StatusBadRequest)
			return
		}
		// 只有运营方显式配置在 oauth_callback_hosts 里的回调主机才追加密钥查询串
		// 其它绝对地址仍然丢弃查询串，避免凭证流向未声明的外部主机
		//
		// Only callback hosts explicitly listed in oauth_callback_hosts receive the credential query
		// Other absolute targets still drop it so credentials cannot reach an undeclared external host
		if key == "successUrl" && s.isOAuthCallbackHost(raw) {
			allowSuffix = "true"
		}
		encoded, err := json.Marshal(raw)
		if err != nil {
			http.Error(w, "invalid redirect url", http.StatusBadRequest)
			return
		}
		targets[key] = string(encoded)
	}
	successTarget := targets["successUrl"]
	if successTarget == "" {
		successTarget = `""`
	}
	cancelTarget := targets["cancelUrl"]
	if cancelTarget == "" {
		cancelTarget = `""`
	}
	page := strings.Replace(oauthLoginHTML, "__CANCEL_BUTTON__", cancelButtonHTML(targets["cancelUrl"]), 1)
	page = strings.Replace(page, "__SUCCESS_URL__", successTarget, 1)
	page = strings.Replace(page, "__CANCEL_URL__", cancelTarget, 1)
	page = strings.Replace(page, "__ALLOW_SUFFIX__", allowSuffix, 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(page))
}

// isTrustedRedirect 判断回跳地址是否位于允许集合中
// 无 scheme/authority 的相对路径与以 / 开头的绝对路径视为本机回调
// 绝对 URL 仅允许 http/https 且主机为回环地址、TLS 额外主机或官方 SDK 回调域名上的白名单路径
//
// isTrustedRedirect reports whether a redirect target belongs to the allowed set
// Scheme-less relative paths are treated as local callbacks
// Absolute URLs must use http/https with a loopback host, a configured TLS extra host, or an official SDK callback host and path
func (s *Server) isTrustedRedirect(raw string) bool {
	if raw == "" || strings.ContainsAny(raw, "\\\r\n\x00") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme == "" && u.Host == "" {
		if strings.HasPrefix(raw, "//") {
			return false
		}
		return true
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	for _, hosts := range [][]string{s.cfg.Dispatch.TLSExtraHosts, s.cfg.Dispatch.OAuthCallbackHosts} {
		for _, h := range hosts {
			if strings.EqualFold(strings.TrimSpace(h), host) {
				return true
			}
		}
	}
	return false
}

// isOAuthCallbackHost 判断回调地址的主机是否显式配置在 oauth_callback_hosts 中
// 相对路径没有主机，返回 false，由页面的相对判断分支自行追加查询串
//
// isOAuthCallbackHost reports whether the callback host is explicitly listed in oauth_callback_hosts
// A relative path has no host and returns false, leaving the query append to the page's relative branch
func (s *Server) isOAuthCallbackHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range s.cfg.Dispatch.OAuthCallbackHosts {
		if strings.EqualFold(strings.TrimSpace(h), host) {
			return true
		}
	}
	return false
}

func (s *Server) handleAPIRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, map[string]any{"success": false, "msg": "invalid request body"})
		return
	}
	acc, err := s.tokens.Register(req.Username, req.Password)
	if err != nil {
		writeJSON(w, map[string]any{"success": false, "msg": err.Error()})
		return
	}
	writeJSON(w, map[string]any{
		"success":    true,
		"successUrl": buildLoginSuccessURL(acc),
	})
}

func (s *Server) handleAPILogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Email    string `json:"email"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, map[string]any{"success": false, "msg": "invalid request body"})
		return
	}
	loginID := strings.TrimSpace(req.Email)
	if loginID == "" {
		loginID = strings.TrimSpace(req.Username)
	}
	acc, err := s.tokens.Authenticate(loginID, req.Password)
	if err != nil {
		writeJSON(w, map[string]any{"success": false, "msg": err.Error()})
		return
	}
	writeJSON(w, map[string]any{
		"success":    true,
		"successUrl": buildLoginSuccessURL(acc),
	})
}

func buildLoginSuccessURL(acc *AccountSession) string {
	q := url.Values{}
	q.Set("uid", fmt.Sprintf("%d", acc.UID))
	q.Set("username", acc.Username)
	q.Set("userToken", acc.Token)
	q.Set("authToken", acc.Token)
	q.Set("timeleft", "-1")
	return "/loginSuccess.html?" + q.Encode()
}

func (s *Server) handleEmptyOK(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleOnlineHeartbeat(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"status": true,
		"data": map[string]any{
			"needLogout":    0,
			"needLogoutTip": 0,
		},
		"message": "",
	})
}

func (s *Server) handleCheckToken(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	if tok == "" {
		tok = r.URL.Query().Get("userToken")
	}
	if tok == "" {
		tok = r.URL.Query().Get("authToken")
	}
	if tok == "" {
		writeJSON(w, map[string]any{
			"status":  false,
			"data":    map[string]any{"valid": false},
			"message": "missing token",
		})
		return
	}
	if _, ok := s.tokens.ResolveByToken(tok); !ok {
		writeJSON(w, map[string]any{
			"status":  false,
			"data":    map[string]any{"valid": false},
			"message": "invalid token",
		})
		return
	}
	writeJSON(w, map[string]any{
		"status":  true,
		"data":    map[string]any{"valid": true},
		"message": "success",
	})
}

func (s *Server) handleSetGameRoleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"code": 0})
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"status":  true,
		"data":    nil,
		"message": "role up success",
	})
}

func (s *Server) handleSDKConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"code": 0,
		"data": map[string]any{
			"server_timestamp": time.Now().UnixMilli(),
			"sync_batch_size":  100,
			"sync_interval":    90,
		},
		"msg": "",
	})
}

func (s *Server) handleMobileSDKInit(w http.ResponseWriter, r *http.Request) {
	reqIP, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil || reqIP == "" {
		reqIP = "127.0.0.1"
	}
	writeJSON(w, map[string]any{
		"result": true,
		"data": map[string]any{
			"countryCode":   "CN",
			"first_install": 0,
			"pt_ver": map[string]any{
				"versionName": "empty",
				"versionNo":   "empty",
				"versionUrl":  "empty",
				"updateTime":  "empty",
				"isMust":      "empty",
				"updateTips":  "empty",
			},
			"log_tps": []string{"1", "6", "7"},
			"pt_config": map[string]any{
				"trashTime": "0",
			},
			"reqt_ip": reqIP,
		},
		"error": map[string]any{
			"id":      0,
			"message": "",
		},
	})
}

// handleMobileSDKLogin 兼容 iOS/Android QuickSDK Mobile v2 的注册、游客登录与账号登录端点
// 签发 TokenStore 中的本地持久化会话令牌，供客户端随后在 TCP 1001 VerifyLoginTokenReq 中直接校验通过
//
// handleMobileSDKLogin handles iOS/Android QuickSDK Mobile v2 register, visitor, and account login endpoints
// It issues a persisted TokenStore session token so the client immediately passes TCP 1001 VerifyLoginTokenReq
func (s *Server) handleMobileSDKLogin(isGuest bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username := strings.TrimSpace(s.cfg.Dispatch.MobileDefaultAccount)
		if username == "" {
			if isGuest {
				username = "ios_visitor"
			} else {
				username = "ios_player"
			}
		}
		acc, err := s.tokens.IssueOrGet(username)
		if err != nil {
			log.Printf("[dispatch] mobile sdk login %s failed: %v", r.URL.Path, err)
			writeJSON(w, map[string]any{
				"result": false,
				"data":   []any{},
				"error": map[string]any{
					"id":      50001,
					"message": err.Error(),
				},
			})
			return
		}
		uidStr := fmt.Sprintf("%d", acc.UID)
		guestFlag := "0"
		emailBound := 1
		if isGuest {
			guestFlag = "1"
			emailBound = 0
		}
		log.Printf("[dispatch] mobile sdk %s remote=%s -> uid=%s username=%q guest=%s",
			r.URL.Path, r.RemoteAddr, uidStr, acc.Username, guestFlag)
		writeJSON(w, map[string]any{
			"result": true,
			"data": map[string]any{
				"checkRealName": 0,
				"auth_token":    acc.Token,
				"user_data": map[string]any{
					"uid":      uidStr,
					"username": acc.Username,
					"mobile":   "",
					"isGuest":  guestFlag,
					"fbName":   "",
					"token":    acc.Token,
					"bindInfo": map[string]any{
						"bindVK":    map[string]any{"isBind": 0, "otherAccountName": "", "bid": 14, "buid": ""},
						"signApple": map[string]any{"isBind": 0, "otherAccountName": "", "bid": 16, "buid": ""},
						"bindPlay":  map[string]any{"isBind": 0, "otherAccountName": "", "bid": 17, "buid": ""},
						"bdhw":      map[string]any{"isBind": 0, "otherAccountName": "", "bid": 19, "buid": ""},
						"bdTapTap":  map[string]any{"isBind": 0, "otherAccountName": "", "bid": 21, "buid": ""},
						"bdQooApps": map[string]any{"isBind": 0, "otherAccountName": "", "bid": 24, "buid": ""},
						"bdTiktok":  map[string]any{"isBind": 0, "otherAccountName": "", "bid": 27, "buid": ""},
						"bdDMM":     map[string]any{"isBind": 0, "otherAccountName": "", "bid": 35, "buid": ""},
						"bem":       map[string]any{"isBind": emailBound, "otherAccountName": acc.Username, "bid": 13, "buid": uidStr},
						"bfb":       map[string]any{"isBind": 0, "otherAccountName": "", "bid": 6, "buid": ""},
						"bgc":       map[string]any{"isBind": 0, "otherAccountName": "", "bid": 7, "buid": ""},
						"bgg":       map[string]any{"isBind": 0, "otherAccountName": "", "bid": 8, "buid": ""},
						"ble":       map[string]any{"isBind": 0, "otherAccountName": "", "bid": 11, "buid": ""},
						"bnv":       map[string]any{"isBind": 0, "otherAccountName": "", "bid": 9, "buid": ""},
						"btw":       map[string]any{"isBind": 0, "otherAccountName": "", "bid": 10, "buid": ""},
					},
					"noLoginLongTime": 0,
				},
			},
			"error": map[string]any{
				"id":      0,
				"message": "",
			},
		})
	}
}

func (s *Server) handleMobileSDKOK(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"result": true,
		"data":   []any{},
		"error": map[string]any{
			"id":      0,
			"message": "",
		},
	})
}

func (s *Server) handleMobileSDKFallback(w http.ResponseWriter, r *http.Request) {
	log.Printf("[dispatch] mobile sdk unhandled %s %s remote=%s -> ok", r.Method, r.URL.Path, r.RemoteAddr)
	s.handleMobileSDKOK(w, r)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("[dispatch] %s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

// limitRequestBodyMiddleware 对所有带请求体的请求设置最大字节数，超限读取返回错误
// 登录与注册端点只解析几 KB 的 JSON，8 MB 上限足以覆盖正常请求并阻止超大载荷进入解码器
//
// limitRequestBodyMiddleware caps request bodies for every handler, turning oversized reads into errors
// Login and registration parse only a few kilobytes of JSON, so an 8 MB cap covers legitimate traffic while blocking huge payloads
func limitRequestBodyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
		}
		next.ServeHTTP(w, r)
	})
}

const oauthLoginHTML = `<!DOCTYPE html>
<html lang="zh-Hans">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>OpenField Login</title>
<style>
  body { font-family: system-ui, -apple-system, sans-serif; background: #f4f7fb; color: #1f2937; display: flex; align-items: center; justify-content: center; height: 100vh; margin: 0; }
  .card { background: #fff; padding: 28px 32px; border-radius: 14px; box-shadow: 0 10px 30px rgba(0,0,0,0.08); width: 320px; }
  h2 { margin: 0 0 6px; font-size: 22px; }
  .hint { margin: 0 0 16px; font-size: 12px; color: #6b7280; }
  input { width: 100%; box-sizing: border-box; padding: 10px 12px; border: 1px solid #d1d5db; border-radius: 8px; font-size: 14px; margin-bottom: 12px; }
  button.submit { width: 100%; padding: 10px; border: 0; border-radius: 8px; background: #2563eb; color: #fff; font-size: 15px; font-weight: 600; cursor: pointer; }
  button.submit:hover { background: #1d4ed8; }
  button.cancel { width: 100%; margin-top: 10px; padding: 10px; border: 1px solid #d1d5db; border-radius: 8px; background: #fff; color: #374151; font-size: 14px; cursor: pointer; }
  button.cancel:hover { background: #f3f4f6; }
  .err { color: #dc2626; font-size: 12px; margin-top: 8px; min-height: 16px; }
</style>
</head>
<body>
<div class="card">
  <h2>OpenField</h2>
  <p class="hint">Sign in with an email account created via server console (account create)</p>
  <input id="u" type="email" placeholder="Email (邮箱)" maxlength="128" />
  <input id="p" type="password" placeholder="Password (密码)" maxlength="128" />
  <button id="btn" class="submit" onclick="doSubmit()">Login / 登录</button>
  __CANCEL_BUTTON__
  <div id="err" class="err"></div>
</div>
<script>
document.addEventListener('keydown', (e) => { if (e.key === 'Enter') doSubmit(); });
const customCancel = __CANCEL_URL__;
function doCancel() {
  if (customCancel) { window.location.href = customCancel; }
}
// 已知失败文案映射为双语提示，未知消息保留服务端原文供排障
// Known failure messages map to bilingual hints, while unknown messages keep the server text for troubleshooting
const loginErrors = new Map([
  ["account not found; create one via server console 'account create <user> <pass>'", '账号不存在，请在服务端控制台创建账号 / Account not found, create one via the server console'],
  ["incorrect password", '密码错误 / Incorrect password'],
  ["invalid request body", '请求体非法 / Invalid request body']
]);
function showLoginError(errEl, msg) {
  errEl.title = msg || '';
  errEl.textContent = loginErrors.get(msg) || msg || 'Login failed / 登录失败';
}
async function doSubmit() {
  const errEl = document.getElementById('err');
  errEl.textContent = '';
  const email = document.getElementById('u').value.trim();
  const password = document.getElementById('p').value;
  if (!email) { errEl.textContent = 'Email is required'; return; }
  if (!password) { errEl.textContent = 'Password is required'; return; }
  const customSuccess = __SUCCESS_URL__;
  const res = await fetch('/api/login', {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify({email, password})
  });
  const data = await res.json();
  if (data.success && data.successUrl) {
    const idx = data.successUrl.indexOf('?');
    const suffix = idx >= 0 ? data.successUrl.slice(idx) : '';
    const isRelative = !(customSuccess && /^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(customSuccess));
    // allowSuffix 由服务端按 oauth_callback_hosts 白名单决定，仅显式声明的客户端回调域才追加密钥
    // The server sets allowSuffix from the oauth_callback_hosts allowlist, so only declared client callback hosts receive the credential query
    const allowSuffix = __ALLOW_SUFFIX__;
    window.location.href = (customSuccess || data.successUrl) + ((isRelative || allowSuffix) ? suffix : '');
  } else {
    // 认证失败只展示服务端消息，取消跳转由用户点击取消按钮触发
    // Authentication failures only display the server message, and cancel redirects require an explicit button click
    showLoginError(errEl, data.msg);
  }
}
</script>
</body>
</html>`

// cancelButtonHTML 按 cancelUrl 是否存在渲染取消按钮，按钮点击是取消跳转的入口
// 未提供合法 cancelUrl 时占位符替换为空，页面不出现取消按钮
//
// cancelButtonHTML renders the cancel button only when a cancelUrl is present, and clicking it is the cancel redirect entry
// Without a valid cancelUrl the placeholder is replaced with an empty string and the page has no cancel button
func cancelButtonHTML(cancelTarget string) string {
	if cancelTarget == "" {
		return ""
	}
	return `<button id="cancelBtn" class="cancel" type="button" onclick="doCancel()">Cancel / 取消</button>`
}

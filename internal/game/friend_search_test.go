// 本文件对 1727 FriendSearchReq 好友搜索进行端到端协议测试，验证不存在的玩家返回未找到错误码且不伪造玩家资料
// 使用 net.Pipe() 内存连接、临时 SQLite 库与二进制协议编解码，全部测试数据仅采用 example 通用占位值
//
// This file runs end-to-end protocol tests for the 1727 FriendSearchReq covering not-found rejection without fabricated profiles
// It uses net.Pipe() full-duplex framing, a temporary SQLite store, and binary protocol encode/decode with generic example fixtures only
package game

import (
	"bufio"
	"context"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"openfield/internal/dispatch"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// friendSearchEnv 聚合好友搜索测试所需的引擎、注册表与客户端会话
//
// friendSearchEnv aggregates the engine, registry, and client session used by friend search tests
type friendSearchEnv struct {
	reg    *protocol.Registry
	engine *Engine
	client *gomokuClient
}

// newFriendSearchEnv 创建带临时存储、已注册玩家与已绑定会话的好友搜索测试环境
//
// newFriendSearchEnv creates a friend search test environment with a temporary store, a registered player, and a bound session
func newFriendSearchEnv(t *testing.T) *friendSearchEnv {
	t.Helper()
	reg := sharedClientRegistry(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite",
		DSN:    filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := testConfig(t)
	tokens := dispatch.NewTokenStore(st)
	engine := NewTestEngine(t, cfg, reg, tokens, st)
	acc, _ := tokens.IssueOrGet("example")
	profile := engine.loadOrCreateProfile(acc.UID, acc.Username)

	srv, cli := net.Pipe()
	t.Cleanup(func() { _ = cli.Close() })
	sess := netx.NewSession(1, srv, reg, 0, 5*time.Second)
	sess.BindPlayer(profile.PlayerID, profile.PlayerName)
	go sess.Run(nil)
	t.Cleanup(func() { sess.Close() })
	engine.registerOnlineSession(profile.PlayerID, sess)

	return &friendSearchEnv{
		reg:    reg,
		engine: engine,
		client: &gomokuClient{conn: cli, reader: bufio.NewReader(cli), reg: reg, sess: sess, pid: profile.PlayerID},
	}
}

// friendSearch 发送 1727 请求并解码 1728 响应
//
// friendSearch sends a 1727 request and decodes the 1728 response
func (env *friendSearchEnv) friendSearch(t *testing.T, args string) map[string]any {
	t.Helper()
	env.client.send(t, 1727, map[string]any{"searchArgs": args})
	env.engine.handleFriendSearch(env.client.sess, netx.Packet{
		Head:    protocol.PacketHead{MsgID: 1727},
		Payload: encodeGomokuPayload(t, env.reg, 1727, map[string]any{"searchArgs": args}),
	})
	return env.client.response(t, 1728)
}

// TestFriendSearchNotFound 验证搜索不存在的编号或昵称时返回未找到错误码且不附带假玩家资料
//
// TestFriendSearchNotFound verifies searching an unknown ID or nickname returns not-found without fake profile data
func TestFriendSearchNotFound(t *testing.T) {
	t.Parallel()
	env := newFriendSearchEnv(t)
	for _, args := range []string{"2222", "example-missing"} {
		t.Run(args, func(t *testing.T) {
			rsp := env.friendSearch(t, args)
			expectStatus(t, rsp, "StatusCode_PLAYER_NOT_FOUND")
			if data, present := rsp["data"]; present && data != nil {
				t.Fatalf("not-found response must not carry data: %v", rsp)
			}
		})
	}
}

// TestFriendSearchByUID 验证按真实玩家编号搜索返回真实 nickName 与 playerId
//
// TestFriendSearchByUID verifies searching by a real player ID returns the real nickName and playerId
func TestFriendSearchByUID(t *testing.T) {
	t.Parallel()
	env := newFriendSearchEnv(t)
	pid := env.client.pid
	rsp := env.friendSearch(t, strconv.FormatUint(uint64(pid), 10))
	expectStatus(t, rsp, "StatusCode_OK")
	data, ok := rsp["data"].(map[string]any)
	if !ok {
		t.Fatalf("data should be PlayerBriefInfo: %v", rsp)
	}
	if data["playerId"] != float64(pid) {
		t.Fatalf("playerId = %v, want %d", data["playerId"], pid)
	}
	name, _ := data["nickName"].(string)
	if name == "" || name == "Player" {
		t.Fatalf("nickName should be the real profile name: %v", data)
	}
	if _, present := data["playerName"]; present {
		t.Fatalf("PlayerBriefInfo must use nickName, not playerName: %v", data)
	}
	if status, present := rsp["friendStatus"]; present && status != float64(0) {
		t.Fatalf("friendStatus should be FriendStatus_NONE for self: %v", rsp)
	}
}

// TestFriendSearchByNickname 验证按真实昵称搜索返回真实玩家编号与资料
//
// TestFriendSearchByNickname verifies searching by a real nickname returns the real player ID and profile
func TestFriendSearchByNickname(t *testing.T) {
	t.Parallel()
	env := newFriendSearchEnv(t)
	pid := env.client.pid
	profile, err := env.engine.store.GetPlayer(context.Background(), pid)
	if err != nil {
		t.Fatalf("get profile: %v", err)
	}
	rsp := env.friendSearch(t, profile.PlayerName)
	expectStatus(t, rsp, "StatusCode_OK")
	data, ok := rsp["data"].(map[string]any)
	if !ok {
		t.Fatalf("data should be PlayerBriefInfo: %v", rsp)
	}
	if data["playerId"] != float64(pid) {
		t.Fatalf("playerId = %v, want %d", data["playerId"], pid)
	}
	if got, _ := data["nickName"].(string); got != profile.PlayerName {
		t.Fatalf("nickName = %q, want %q", got, profile.PlayerName)
	}
}

// TestFriendSearchCaseInsensitiveNickname 验证昵称搜索忽略大小写
//
// TestFriendSearchCaseInsensitiveNickname verifies nickname search matches without case sensitivity
func TestFriendSearchCaseInsensitiveNickname(t *testing.T) {
	t.Parallel()
	env := newFriendSearchEnv(t)
	pid := env.client.pid
	profile, err := env.engine.store.GetPlayer(context.Background(), pid)
	if err != nil {
		t.Fatalf("get profile: %v", err)
	}
	rsp := env.friendSearch(t, strings.ToUpper(profile.PlayerName))
	expectStatus(t, rsp, "StatusCode_OK")
	data, _ := rsp["data"].(map[string]any)
	if data == nil || data["playerId"] != float64(pid) {
		t.Fatalf("case-insensitive search should find pid %d: %v", pid, rsp)
	}
}

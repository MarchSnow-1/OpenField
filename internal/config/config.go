// 本文件定义 OpenField 服务端的强类型配置结构与 YAML 加载逻辑
// 配置文件不存在时回退至面向本地测试的默认配置，避免首次启动因缺少配置文件而直接失败
//
// This file defines the strongly typed configuration schema and YAML loader for the OpenField server
// When no config file exists at the given path, it falls back to sensible localhost defaults for quick startup
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server      ServerConfig      `yaml:"server"`
	Dispatch    DispatchConfig    `yaml:"dispatch"`
	Gateway     GatewayConfig     `yaml:"gateway"`
	Storage     StorageConfig     `yaml:"storage"`
	Gameplay    GameplayConfig    `yaml:"gameplay"`
	Commerce    CommerceConfig    `yaml:"commerce"`
	Log         LogConfig         `yaml:"log"`
	Console     ConsoleConfig     `yaml:"console"`
	UpdateCheck UpdateCheckConfig `yaml:"update_check"`
	Permission  PermissionConfig  `yaml:"permission"`
}

// UpdateCheckConfig 描述启动期服务端版本更新检查的开关
// Enabled 默认开启，设为 false 可关闭检查，关闭时不联网且版本已知时保持静默
// 检查地址由 updatecheck 包内置，不接受配置
//
// UpdateCheckConfig describes the switch for the startup server-version update check
// Enabled is on by default and can be set to false to turn the check off, which makes no request and stays silent for known versions
// The check endpoints are built into the updatecheck package and are not configurable
type UpdateCheckConfig struct {
	Enabled bool `yaml:"enabled"`
}

// PermissionConfig 描述权限系统的可选预置管理员
// BootstrapAdminUIDs 留空时不预置任何游戏内管理员，管理员由服务端控制台 op 命令授予
//
// PermissionConfig describes optional bootstrap administrators for the permission system
// An empty BootstrapAdminUIDs presets no in-game administrator, and administrators are granted by the server console op command
type PermissionConfig struct {
	BootstrapAdminUIDs []uint32 `yaml:"bootstrap_admin_uids"`
}

// CommerceConfig 描述运营侧码类奖励的物品清单
// 兑换码、传承码与回归码分别对应 RedemptionCodeReward、InheritCodeReward 与 RecallCodeReward 字段
// 每条 RewardGrant 的 ItemID 与 Count 从 YAML 读取
//
// CommerceConfig describes the item lists granted by operator-issued codes
// Redemption, inherit, and recall codes map to RedemptionCodeReward, InheritCodeReward, and RecallCodeReward
// Each RewardGrant takes ItemID and Count from the loaded YAML configuration
type CommerceConfig struct {
	RedemptionCodeReward []RewardGrant `yaml:"redemption_code_reward"`
	InheritCodeReward    []RewardGrant `yaml:"inherit_code_reward"`
	RecallCodeReward     []RewardGrant `yaml:"recall_code_reward"`
}

type RewardGrant struct {
	ItemID uint32 `yaml:"item_id"`
	Count  int64  `yaml:"count"`
}

// GameplayConfig 描述跨玩法的运行时开关
// MemorialSupplyMail 控制纪念服首次进入时是否发放全物品补给邮件，默认开启以保留现有本地测试体验，常规服可由 YAML 关闭
//
// GameplayConfig describes cross-gameplay runtime switches
// MemorialSupplyMail controls whether the memorial server grants the all-items supply mail on first entry, enabled by default for local testing and overridable from YAML
type GameplayConfig struct {
	MemorialSupplyMail bool `yaml:"memorial_supply_mail"`
}

// LogConfig 描述日志落盘目录与按大小滚动策略，Dir 为空表示不写文件
//
// LogConfig describes the log file directory and size-based rotation policy, where an empty Dir disables file logging
type LogConfig struct {
	Dir        string `yaml:"dir"`
	MaxSizeMB  int    `yaml:"max_size_mb"`
	MaxBackups int    `yaml:"max_backups"`
	MaxAgeDays int    `yaml:"max_age_days"`
	Compress   bool   `yaml:"compress"`
	Debug      bool   `yaml:"debug"`
}

// ServerConfig 描述区服标识、客户端版本校验参数与纪念服开关
// 纪念模式默认开启，GM 面板默认关闭，二者均可由 YAML 覆盖
//
// ServerConfig describes region identity, client version compatibility fields and memorial server switches
// Memorial mode defaults to enabled while the GM panel defaults to disabled, both overridable from YAML
type ServerConfig struct {
	Region         string `yaml:"region"`
	ServerID       string `yaml:"server_id"`
	ProgramVersion string `yaml:"program_version"`
	PatchVersion   string `yaml:"patch_version"`
	// TablesPath 指定协议数据容器路径，与 -tables 均为空时默认尝试读取当前目录下的 ./tables.ofpd
	//
	// TablesPath names the protocol data container, defaulting to ./tables.ofpd in the working directory when both it and -tables are empty
	TablesPath   string `yaml:"tables_path"`
	MemorialMode bool   `yaml:"memorial_mode"`
	OpenGM       bool   `yaml:"open_gm"`
}

// NoticeContentItem 描述公告正文中的一条带序号文本，JSON 键名与 C# DTO 保持一致
//
// NoticeContentItem describes one ordered text block in a notice body, with JSON keys matching the C# DTO
type NoticeContentItem struct {
	OrderID uint32 `yaml:"order_id" json:"orderId"`
	Text    string `yaml:"text" json:"text"`
}

// NoticeEntry 描述一条客户端公告的字段，JSON 键名与 C# DTO 保持一致
// 时间字段使用秒级 Unix 时间戳，正文以带序号文本数组下发，其余展示与跳转字段按权威索引补齐
//
// NoticeEntry describes a client notice entry, with JSON keys matching the C# DTO
// Time fields use second-granularity Unix timestamps, the body is an ordered text array, and display/jump fields follow the authoritative index
type NoticeEntry struct {
	NoticeID         uint32              `yaml:"notice_id" json:"noticeId"`
	Title            string              `yaml:"title" json:"title"`
	Content          []NoticeContentItem `yaml:"content" json:"content"`
	StartTime        int64               `yaml:"start_time" json:"startTime"`
	EndTime          int64               `yaml:"end_time" json:"endTime"`
	LastUpdTime      int64               `yaml:"last_upd_time" json:"lastUpdTime"`
	OrderID          uint32              `yaml:"order_id" json:"orderId"`
	BeforeLoginPopup bool                `yaml:"before_login_popup" json:"beforeLoginPopup"`
	AfterLoginPopup  bool                `yaml:"after_login_popup" json:"afterLoginPopup"`
	IsPopup          bool                `yaml:"is_popup" json:"isPopup"`
	IsMaintenance    bool                `yaml:"is_maintenance" json:"isMaintenance"`
	ImageURL         string              `yaml:"image_url" json:"imageUrl"`
	ImageHeight      int32               `yaml:"image_height" json:"imageHeight"`
	JumpType         int32               `yaml:"jump_type" json:"jumpType"`
	JumpValue        string              `yaml:"jump_value" json:"jumpValue"`
	Channel          string              `yaml:"channel" json:"channel"`
	OriNoticeID      uint32              `yaml:"ori_notice_id" json:"oriNoticeId"`
	Language         string              `yaml:"language" json:"language"`
	Condition        string              `yaml:"condition" json:"condition"`
	Priority         int32               `yaml:"priority" json:"priority"`
	RefreshRedPoint  bool                `yaml:"refresh_red_point" json:"refreshRedPoint"`
	TodayOnceNotice  bool                `yaml:"today_once_notice" json:"todayOnceNotice"`
}

// LoginURLEntry 描述一条登录页地址，JSON 键名与 C# LoginUrls.LoginUrlList 保持一致
//
// LoginURLEntry describes one login page URL entry, with JSON keys matching C# LoginUrls.LoginUrlList
type LoginURLEntry struct {
	LoginURL string `yaml:"login_url" json:"loginUrl"`
	Name     string `yaml:"name" json:"name"`
}

// defaultResourceFallbackBaseURL 是官方 PC 客户端内置的资源根地址，客户端会在其后追加 APP 版本与资源文件名
//
// defaultResourceFallbackBaseURL is the resource root embedded in the official PC client, to which the client appends the app version and resource file name
const defaultResourceFallbackBaseURL = "https://cdn-of-global.inutan.com/Resources"

// DispatchConfig 描述 HTTP Dispatch 与 OAuth 兼容服务的监听、下发地址与静态资源目录
// PhotoDir 为空时不挂载照片静态服务，Notices 为空时公告接口返回空数组
//
// DispatchConfig describes listen addresses, public endpoints and static directories for HTTP Dispatch and OAuth
// An empty PhotoDir disables photo hosting, and empty Notices makes the notice endpoint return an empty array
type DispatchConfig struct {
	ListenAddr         string   `yaml:"listen_addr"`
	OAuthListenAddr    string   `yaml:"oauth_listen_addr"`
	TLSCertFile        string   `yaml:"tls_cert_file"`
	TLSKeyFile         string   `yaml:"tls_key_file"`
	TLSExtraHosts      []string `yaml:"tls_extra_hosts"`
	OAuthCallbackHosts []string `yaml:"oauth_callback_hosts"`
	PublicGateIP       string   `yaml:"public_gate_ip"`
	PublicGatePort     int      `yaml:"public_gate_port"`
	PublicLogIP        string   `yaml:"public_log_ip"`
	PublicLogPort      int      `yaml:"public_log_port"`
	ResourceBaseURLs   []string `yaml:"resource_base_urls"`
	PhotoShareCDNURL   string   `yaml:"photo_share_cdn_url"`
	ResourcesDir       string   `yaml:"resources_dir"`
	// ResourceFallbackRedirect 表示本地资源文件缺失时是否以 302 跳转到回源根地址下的相同路径
	// ResourceFallbackBaseURL 是 302 回源的资源根地址，默认指向官方 PC 客户端的 CDN 根目录
	//
	// ResourceFallbackRedirect enables an HTTP 302 redirect to the same path under ResourceFallbackBaseURL when a local resource file is missing
	// ResourceFallbackBaseURL is the fallback resource root and defaults to the CDN root used by the official PC client
	ResourceFallbackRedirect bool            `yaml:"resource_fallback_redirect"`
	ResourceFallbackBaseURL  string          `yaml:"resource_fallback_base_url"`
	PhotoDir                 string          `yaml:"photo_dir"`
	Notices                  []NoticeEntry   `yaml:"notices"`
	LoginURLs                []LoginURLEntry `yaml:"login_urls"`
	MobileDefaultAccount     string          `yaml:"mobile_default_account"`
}

type GatewayConfig struct {
	ListenAddr           string `yaml:"listen_addr"`
	LogListenAddr        string `yaml:"log_listen_addr"`
	SnappyThresholdBytes int    `yaml:"snappy_threshold_bytes"`
	ReadTimeoutSeconds   int    `yaml:"read_timeout_seconds"`
	SceneSyncTPS         int    `yaml:"scene_sync_tps"`
	// 场景同步距离裁剪开关，默认开启；关闭后每次 1206 仍包含该 tick 内全部移动玩家
	//
	// Scene-sync distance culling switch, enabled by default; when disabled every 1206 still carries all movers in the tick
	SceneSyncCullEnabled bool `yaml:"scene_sync_cull_enabled"`
	// 场景同步裁剪半径，单位为米，按接收者所在的水平 XZ 平面计算，默认值见 Default
	//
	// Scene-sync culling radius in meters on the horizontal XZ plane around each recipient, with the default set in Default
	SceneSyncCullRadiusM int `yaml:"scene_sync_cull_radius_m"`
	// 每个接收者单条 1206 最多保留的同伴数量，按距离由近到远取前 N 个
	//
	// Maximum number of peers kept in one 1206 per recipient, taking the nearest N by distance
	SceneSyncCullMaxPeers int `yaml:"scene_sync_cull_max_peers"`
}

// MaxSceneSyncCullPeers 是 scene_sync_cull_max_peers 允许的上限，避免把裁剪上限配得过大而失去裁剪意义
//
// MaxSceneSyncCullPeers is the upper bound accepted for scene_sync_cull_max_peers so an oversized value cannot defeat culling
const MaxSceneSyncCullPeers = 128

type StorageConfig struct {
	Driver                 string `yaml:"driver"`
	DSN                    string `yaml:"dsn"`
	MaxOpenConns           int    `yaml:"max_open_conns"`
	MaxIdleConns           int    `yaml:"max_idle_conns"`
	ConnMaxLifetimeSeconds int    `yaml:"conn_max_lifetime_seconds"`
}

func Default() *Config {
	return &Config{
		Server: ServerConfig{
			Region:         "jp_global_prod",
			ServerID:       "31000",
			ProgramVersion: "2026-10-24-12-00-58",
			PatchVersion:   "2026-11-25-17-28-12",
			MemorialMode:   true,
			OpenGM:         false,
		},
		Dispatch: DispatchConfig{
			ListenAddr:              "0.0.0.0:18881",
			OAuthListenAddr:         "0.0.0.0:443",
			TLSCertFile:             "./data/tls/server.crt",
			TLSKeyFile:              "./data/tls/server.key",
			PublicGateIP:            "127.0.0.1",
			PublicGatePort:          11001,
			PublicLogIP:             "127.0.0.1",
			PublicLogPort:           21001,
			ResourceBaseURLs:        []string{"http://127.0.0.1:18881/Resources"},
			PhotoShareCDNURL:        "http://127.0.0.1:18881/photo",
			ResourcesDir:            "./data/resources",
			ResourceFallbackBaseURL: defaultResourceFallbackBaseURL,
			PhotoDir:                "./data/photo",
			Notices:                 nil,
			LoginURLs:               nil,
		},
		Gateway: GatewayConfig{
			ListenAddr:            "0.0.0.0:11001",
			LogListenAddr:         "0.0.0.0:21001",
			SnappyThresholdBytes:  1024,
			ReadTimeoutSeconds:    300,
			SceneSyncTPS:          5,
			SceneSyncCullEnabled:  true,
			SceneSyncCullRadiusM:  80,
			SceneSyncCullMaxPeers: 30,
		},
		Storage: StorageConfig{
			Driver:                 "sqlite",
			DSN:                    "./data/openfield.db",
			MaxOpenConns:           0,
			MaxIdleConns:           0,
			ConnMaxLifetimeSeconds: 3600,
		},
		Gameplay: GameplayConfig{
			MemorialSupplyMail: true,
		},
		// 码类奖励默认保持既有行为，部署方可在 YAML 中按需替换
		//
		// Code rewards keep the existing behaviour by default and a deployment may replace them from YAML
		Commerce: CommerceConfig{
			RedemptionCodeReward: []RewardGrant{{ItemID: 101, Count: 100}},
			InheritCodeReward:    []RewardGrant{{ItemID: 101, Count: 100}},
			RecallCodeReward:     []RewardGrant{{ItemID: 101, Count: 100}},
		},
		Log: LogConfig{
			Dir:        "./logs",
			MaxSizeMB:  20,
			MaxBackups: 10,
			MaxAgeDays: 14,
			Compress:   true,
		},
		Console: ConsoleConfig{Language: "en-US"},
		UpdateCheck: UpdateCheckConfig{
			Enabled: true,
		},
		Permission: PermissionConfig{BootstrapAdminUIDs: nil},
	}
}

// Validate 检查启动时必须合法的配置项，场景同步裁剪半径与上限非法时返回错误
//
// Validate checks configuration that must be valid at startup and returns an error for an illegal scene-sync cull radius or cap
func (c *Config) Validate() error {
	if c == nil {
		return nil
	}
	if c.Dispatch.ResourceFallbackRedirect && !validResourceFallbackBaseURL(c.Dispatch.ResourceFallbackBaseURL) {
		return c.message("resource_fallback_base_url_invalid", c.Dispatch.ResourceFallbackBaseURL)
	}
	if c.Gateway.SceneSyncCullRadiusM <= 0 {
		return c.message("scene_sync_cull_radius_invalid", c.Gateway.SceneSyncCullRadiusM)
	}
	if c.Gateway.SceneSyncCullMaxPeers <= 0 {
		return c.message("scene_sync_cull_max_positive", c.Gateway.SceneSyncCullMaxPeers)
	}
	if c.Gateway.SceneSyncCullMaxPeers > MaxSceneSyncCullPeers {
		return c.message("scene_sync_cull_max_too_large", MaxSceneSyncCullPeers, c.Gateway.SceneSyncCullMaxPeers)
	}
	return nil
}

// validResourceFallbackBaseURL 判断回源地址是否为可拼接资源相对路径的绝对 HTTP(S) URL
// 允许带路径与结尾斜杠，拒绝查询串、片段与非 HTTP(S) 协议，避免重定向目标含义不明确
//
// validResourceFallbackBaseURL reports whether the fallback root is an absolute HTTP(S) URL that can carry an appended resource path
// Paths and a trailing slash are allowed, while queries, fragments, and non-HTTP(S) schemes are rejected so the redirect target stays unambiguous
func validResourceFallbackBaseURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !parsed.IsAbs() || parsed.Host == "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	return scheme == "http" || scheme == "https"
}

// Load 从 YAML 文件加载配置，缺省字段保留 Default() 中的默认值
// 若 path 为空或对应文件不存在，则返回默认配置且不报错
//
// Load reads configuration from a YAML file while preserving Default() values for omitted fields
// When path is empty or the file does not exist, it returns the default configuration without error
func Load(path string) (*Config, error) {
	cfg := Default()
	if path == "" {
		return cfg, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	if err := yaml.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("parse yaml %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate yaml %s: %w", path, err)
	}
	return cfg, nil
}

func (c *ServerConfig) CurrentVersion() string {
	if c.PatchVersion == "" {
		return c.ProgramVersion
	}
	return c.ProgramVersion + "_" + c.PatchVersion
}

// ConsoleConfig 描述交互式控制台的语言配置
// Language 取 zh-Hans、zh-Hant、ja-JP 或 en-US，空值与未支持的值在控制台侧回落到 en-US
// 运行时 language 命令先把新取值写回此配置项，再在当前会话中生效
//
// ConsoleConfig describes the language configuration of the interactive console
// Language accepts zh-Hans, zh-Hant, ja-JP, or en-US, and an empty or unsupported value falls back to en-US in the console
// The runtime language command writes a new value back to this item before using it in the current session
type ConsoleConfig struct {
	Language string `yaml:"language"`
}

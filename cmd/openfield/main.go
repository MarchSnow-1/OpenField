// 本文件是 OpenField v0.1.0 主服务端的命令行入口，负责加载配置与协议描述集并并发启动 HTTP Dispatch、游戏 TCP 网关与日志 TCP 网关
// 捕获 SIGINT/SIGTERM 信号后通过共享上下文触发全组件优雅退出
// 启动日志之后按 update_check 配置在独立协程中做一次版本更新检查，检查失败只记日志
// 标准库日志输出统一接到有界异步队列，队列满时阻塞，退出前等待排空
// 启动横幅、协议数据容器版本与退出提示读取共享运行时语言，控制台 language 命令切换后关服提示立即跟随，协议与存储排错日志保持英文
//
// This file is the CLI entrypoint for the OpenField v0.1.0 server, loading configuration and descriptors and starting HTTP Dispatch, the game TCP gateway, and the client log TCP gateway
// It listens for SIGINT/SIGTERM to trigger coordinated graceful shutdown across all services via a shared context
// After the startup log it starts one update check in a separate goroutine when update_check is enabled, and any failure only produces a log line
// Standard library log output goes to a bounded asynchronous queue that blocks when full and is drained before exit
// The startup banner, protocol data container versions, and shutdown notices read the shared runtime language, so shutdown notices follow a console language switch immediately, while protocol and storage diagnostics stay in English
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"gopkg.in/natefinch/lumberjack.v2"

	"openfield/internal/asynclog"
	"openfield/internal/config"
	"openfield/internal/console"
	"openfield/internal/dispatch"
	"openfield/internal/game"
	"openfield/internal/gamedata"
	"openfield/internal/i18n"
	"openfield/internal/netx"
	"openfield/internal/permission"
	"openfield/internal/protocol"
	"openfield/internal/store"
	"openfield/internal/updatecheck"
	"openfield/protocoldata"
)

var version = "dev"

func main() {
	cfgPath := flag.String("config", "./configs/config.yaml", "Path to OpenField YAML config file")
	debugFlag := flag.Bool("debug", false, "Enable debug mode to log all inbound/outbound packets")
	tablesFlag := flag.String("tables", "", "Path to an external protocol data container")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	runtime := i18n.NewRuntime(cfg.Console.Language)
	netx.SetLanguageRuntime(runtime)
	dispatch.SetLanguageRuntime(runtime)
	game.SetLanguageRuntime(runtime)
	if cfg.Log.Debug || *debugFlag {
		netx.SetDebug(true)
	}

	// 日志同时输出到控制台与按大小滚动的文件，文件写入失败时仅告警并继续使用控制台
	// 无论是否配置日志目录，所有标准库日志统一经异步队列写出，统计行直接写控制台以避开满队列
	// 秒级精度看不出请求到响应的实际耗时，改用微秒级时间戳便于计算收发间隔
	//
	// Logs go to both the console and a size-rotated file; a file failure only warns and keeps console logging
	// All standard library logs go through the asynchronous queue regardless of the log directory, while statistics lines go straight to the console to avoid a full queue
	// Second-level timestamps cannot show the actual delay from request to response, so microsecond timestamps are used to measure the interval
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	sink := io.Writer(os.Stderr)
	if cfg.Log.Dir != "" {
		if err := os.MkdirAll(cfg.Log.Dir, 0o755); err != nil {
			log.Printf("[openfield] warning: create log dir %s: %v", cfg.Log.Dir, err)
		} else {
			sink = io.MultiWriter(os.Stderr, &lumberjack.Logger{
				Filename:   filepath.Join(cfg.Log.Dir, "openfield.log"),
				MaxSize:    cfg.Log.MaxSizeMB,
				MaxBackups: cfg.Log.MaxBackups,
				MaxAge:     cfg.Log.MaxAgeDays,
				Compress:   cfg.Log.Compress,
				LocalTime:  true,
			})
			log.Printf("%s", startupMessage(runtime.Current(), "logging_to", filepath.Join(cfg.Log.Dir, "openfield.log")))
		}
	}
	asyncLogger = asynclog.New(sink, os.Stderr, netx.DebugEnabled)
	log.SetOutput(asyncLogger)

	tablesPath := *tablesFlag
	if tablesPath == "" {
		tablesPath = cfg.Server.TablesPath
	}
	if tablesPath == "" {
		tablesPath = defaultTablesPath
	}
	reg, tables, data := loadStaticData(tablesPath, runtime.Current())
	game.SetSharedProtocolData(data)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	statsCtx, stopStats := context.WithCancel(ctx)
	defer stopStats()
	if asyncLogger != nil {
		go asyncLogger.RunStats(statsCtx)
	}

	st, err := store.Open(ctx, store.Config{
		Driver:          cfg.Storage.Driver,
		DSN:             cfg.Storage.DSN,
		MaxOpenConns:    cfg.Storage.MaxOpenConns,
		MaxIdleConns:    cfg.Storage.MaxIdleConns,
		ConnMaxLifetime: time.Duration(cfg.Storage.ConnMaxLifetimeSeconds) * time.Second,
	})
	if err != nil {
		log.Fatalf("open storage (%s): %v", cfg.Storage.Driver, err)
	}
	defer st.Close()
	permManager := permission.New(st)
	for _, uid := range cfg.Permission.BootstrapAdminUIDs {
		if err := permManager.Grant(ctx, uid, permission.RootNodeID); err != nil {
			log.Printf("[permission] bootstrap admin uid=%d: %v", uid, err)
		}
	}

	log.Printf("%s", startupMessage(runtime.Current(), "starting",
		version, len(reg.ByMsgID), len(tables.Items), len(tables.Characters), len(tables.Gachas), len(tables.Shops),
		cfg.Storage.Driver, cfg.Server.Region, cfg.Server.CurrentVersion()))

	// 版本未知时无论开关如何都提示自行检查更新且不发请求
	// 开关关闭且版本已知时保持静默，开启时用内置地址启动检查
	// 日志语种取运行时语言，控制台 language 命令切换后立即生效
	//
	// An unknown version always prompts a manual check without a request, regardless of the switch
	// With the switch off and a known version the check stays silent, and when on it checks the built-in endpoints
	// The log language comes from the runtime state, so a console language switch takes effect immediately
	if cfg.UpdateCheck.Enabled {
		go updatecheck.CheckDefault(ctx, version, string(runtime.Current()), log.Printf)
	} else {
		go updatecheck.Check(ctx, "", "", version, string(runtime.Current()), log.Printf)
	}

	tokens := dispatch.NewTokenStore(st)
	engine := game.NewEngine(cfg, reg, tokens, st)
	engine.SetPermissionChecker(permManager)
	engine.SetTables(tables)

	readTimeout := time.Duration(cfg.Gateway.ReadTimeoutSeconds) * time.Second
	dispatchSrv := dispatch.NewServer(cfg, tokens)
	gameTCP := netx.NewServer("game-tcp", cfg.Gateway.ListenAddr, reg, engine, cfg.Gateway.SnappyThresholdBytes, readTimeout)
	logTCP := netx.NewServer("log-tcp", cfg.Gateway.LogListenAddr, reg, engine, cfg.Gateway.SnappyThresholdBytes, readTimeout)

	var wg sync.WaitGroup
	startService := func(name string, fn func(context.Context) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fn(ctx); err != nil {
				log.Printf("[%s] exited with error: %v", name, err)
				stop()
			}
		}()
	}

	startService("dispatch", dispatchSrv.Start)
	startService("game-tcp", gameTCP.Start)
	if cfg.Gateway.LogListenAddr != "" && cfg.Gateway.LogListenAddr != cfg.Gateway.ListenAddr {
		startService("log-tcp", logTCP.Start)
	}

	cons := console.NewWithLanguageAndPermissions(engine, cfg.Console.Language, permManager)
	cons.SetLanguageListener(runtime.Set)
	// 游戏内聊天控制台复用同一控制台实例，私聊命令与本地命令行共享命令实现与权限树
	//
	// The in-game chat console reuses the same console instance, so private-chat commands share the command implementations and permission tree with the local command line
	engine.SetChatConsoleExecutor(cons)
	cons.SetLanguageSaver(func(language string) error {
		return config.SaveConsoleLanguage(*cfgPath, language)
	})
	go cons.Run(ctx, os.Stdin, os.Stdout, stop)

	<-ctx.Done()
	log.Printf("%s", startupMessage(runtime.Current(), "shutting_down"))
	wg.Wait()
	log.Printf("%s", startupMessage(runtime.Current(), "stopped"))
	if asyncLogger != nil {
		stopStats()
		_ = asyncLogger.Close()
	}
}

var asyncLogger *asynclog.Writer

const defaultTablesPath = "./tables.ofpd"

// loadStaticData 按 tablesPath 加载协议数据容器并构造注册表与静态表
// tablesPath 为空时默认读取当前工作目录下的 ./tables.ofpd，加载失败时直接退出且不回退
// 启动期只解码容器，不生成协议数据
// 加载提示与版本不匹配提示按 lang 渲染，容器内容相关的错误原因保持英文
//
// loadStaticData loads the protocol data container selected by tablesPath and builds the registry and static tables
// An empty tablesPath defaults to ./tables.ofpd in the working directory, and a load failure exits without fallback
// Startup only decodes the container; it does not generate protocol data
// Load notices and target-version mismatches are rendered in lang, while the underlying container failure stays in English
func loadStaticData(tablesPath string, lang i18n.Language) (*protocol.Registry, *gamedata.Tables, *protocoldata.Data) {
	if tablesPath == "" {
		tablesPath = defaultTablesPath
	}
	data, err := protocoldata.LoadFrom(tablesPath)
	if err != nil {
		fatalStartupText(startupMessage(lang, "protocol_data_load_failed", tablesPath, err))
	}
	if err := protocoldata.CheckSupported(data.FormatVersion()); err != nil {
		fatalStartupText(startupMessage(lang, "container_unsupported", data.FormatVersion(), protocoldata.ContainerFormat, err))
	}
	log.Printf("%s", startupMessage(lang, "container_info", tablesPath, protocoldata.ContainerFormat, data.FormatVersion(), valueOrUnknown(lang, data.ProducerVersion()), valueOrUnknown(lang, data.SourceVersion())))
	reg, err := protocol.LoadRegistryBytes(data.NetDescriptors())
	if err != nil {
		fatalStartup("load protocol descriptors: %v", err)
	}
	tables, err := gamedata.LoadProtocolData(data)
	if err != nil {
		fatalStartup("load static tables: %v", err)
	}
	return reg, tables, data
}

// fatalStartup 把启动期错误直接写到标准错误后退出，异步日志在退出前来不及刷新
//
// fatalStartup writes a startup error to standard error and exits because the asynchronous logger cannot flush before the process ends
func fatalStartup(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[openfield] "+format+"\n", args...)
	os.Exit(1)
}

// fatalStartupText 把已经渲染好的启动期提示写到标准错误后退出，文案自带 [openfield] 前缀
//
// fatalStartupText writes an already rendered startup notice to standard error and exits, with the message carrying its own [openfield] prefix
func fatalStartupText(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}

// valueOrUnknown 在版本为空时返回当前语言的占位文本，避免日志出现空值
//
// valueOrUnknown returns the placeholder of the requested language when the version is empty so the log line shows a placeholder instead of an empty value
func valueOrUnknown(lang i18n.Language, value string) string {
	if value == "" {
		return startupMessage(lang, "unknown_value")
	}
	return value
}

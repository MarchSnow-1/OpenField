// 测试辅助：把默认配置里的相对落盘路径改到每测试独立的临时目录
//
// Test helper: redirect the relative on-disk paths of the default configuration into a per-test temporary directory
package game_test

import (
	"path/filepath"
	"testing"

	"openfield/internal/config"
)

// testConfig 返回默认配置，并把落盘路径指向本次测试的临时目录，避免在源码树内建出 data/ 目录
//
// testConfig returns the default configuration with on-disk paths redirected into this test's temporary directory, so a test run never creates data/ directories inside the source tree
func testConfig(t *testing.T) *config.Config {
	t.Helper()
	base := t.TempDir()
	cfg := config.Default()
	cfg.Dispatch.PhotoDir = filepath.Join(base, "photo")
	cfg.Dispatch.ResourcesDir = filepath.Join(base, "resources")
	cfg.Dispatch.TLSKeyFile = filepath.Join(base, "tls", "server.key")
	cfg.Storage.DSN = filepath.Join(base, "openfield.db")
	// 测试把同步节拍拉高以缩短等待 1206 批量帧的死等，生产默认仍为 5 TPS
	//
	// Tests raise the sync tick rate so waits on batched 1206 frames stay short, while production keeps the 5 TPS default
	cfg.Gateway.SceneSyncTPS = 60
	return cfg
}

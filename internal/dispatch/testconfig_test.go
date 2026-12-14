// 测试辅助：把默认配置里的相对落盘路径改到每测试独立的临时目录
//
// Test helper: redirect the relative on-disk paths of the default configuration into a per-test temporary directory
package dispatch_test

import (
	"path/filepath"
	"testing"

	"openfield/internal/config"
)

// testConfig 返回默认配置，并把落盘路径指向本次测试的临时目录，测试改在临时目录写数据而不建源码树内的 data/ 目录
// testConfig returns the default configuration with on-disk paths redirected into this test's temporary directory, so tests write under the temporary directory instead of creating data/ directories in the source tree
func testConfig(t *testing.T) *config.Config {
	t.Helper()
	base := t.TempDir()
	cfg := config.Default()
	cfg.Dispatch.PhotoDir = filepath.Join(base, "photo")
	cfg.Dispatch.ResourcesDir = filepath.Join(base, "resources")
	cfg.Dispatch.TLSKeyFile = filepath.Join(base, "tls", "server.key")
	cfg.Storage.DSN = filepath.Join(base, "openfield.db")
	return cfg
}

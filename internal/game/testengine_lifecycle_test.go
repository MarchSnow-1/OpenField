// 本文件提供测试专用的引擎构造与生命周期断言，确保测试结束后后台同步协程退出
//
// This file provides test-only engine construction and a lifecycle assertion so background sync goroutines exit after tests
package game

import (
	"runtime"
	"testing"

	"openfield/internal/config"
	"openfield/internal/dispatch"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// NewTestEngine 创建引擎并在测试结束时调用 Close
// 测试通过它替代 NewEngine，避免后台 runSceneSyncLoop 跨用例累积
//
// NewTestEngine creates an engine and calls Close when the test ends
// Tests use it instead of NewEngine so background runSceneSyncLoop goroutines do not accumulate across cases
func NewTestEngine(t *testing.T, cfg *config.Config, reg *protocol.Registry, tokens *dispatch.TokenStore, st store.Store) *Engine {
	t.Helper()
	e := NewEngine(cfg, reg, tokens, st)
	t.Cleanup(e.Close)
	return e
}

// TestEngineCloseStopsSceneSyncLoop 验证 Close 返回后后台同步协程已经退出
// 子测试结束时清理函数调用 Close，因此计数比较不需要固定等待窗口
//
// TestEngineCloseStopsSceneSyncLoop verifies the background sync goroutine is gone once Close returns
// The subtest cleanup calls Close, so the goroutine count comparison needs no fixed wait window
func TestEngineCloseStopsSceneSyncLoop(t *testing.T) {
	baseline := runtime.NumGoroutine()
	for i := 0; i < 8; i++ {
		t.Run("example", func(t *testing.T) {
			e := NewTestEngine(t, nil, nil, nil, nil)
			e.Close()
			e.Close()
		})
	}
	if got := runtime.NumGoroutine(); got > baseline+2 {
		t.Fatalf("goroutines after engine close = %d, baseline = %d", got, baseline)
	}
}

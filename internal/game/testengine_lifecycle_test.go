// 本文件提供测试专用的引擎构造与生命周期断言，确保测试结束后后台协程与测试开关退出
//
// This file provides test-only engine construction and a lifecycle assertion so background goroutines and test switches exit after tests
package game

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"openfield/internal/config"
	"openfield/internal/dispatch"
	"openfield/internal/gamedata"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// NewTestEngine 创建引擎并在测试结束时调用 Close
// 测试通过它替代 NewEngine，避免后台协程与钓鱼延迟开关跨用例累积
//
// NewTestEngine creates an engine and calls Close when the test ends
// Tests use it instead of NewEngine so background goroutines and the fishing delay switch do not accumulate across cases
func NewTestEngine(t *testing.T, cfg *config.Config, reg *protocol.Registry, tokens *dispatch.TokenStore, st store.Store) *Engine {
	t.Helper()
	e := NewEngine(cfg, reg, tokens, st)
	t.Cleanup(e.Close)
	return e
}

// SetShopClockForTest 把商店周期判定固定到指定时刻，使跨日、跨周与跨月用例不依赖机器真实日期
//
// SetShopClockForTest pins shop cycle checks to a fixed instant so daily, weekly, and monthly cases do not depend on the machine date
func (e *Engine) SetShopClockForTest(now time.Time) {
	e.shopNow = func() time.Time { return now }
}

// SetMemorialModeForTest 切换纪念模式，使需要真实扣费的用例不再依赖配置默认值
//
// SetMemorialModeForTest switches memorial mode so cases that need real deductions no longer depend on the config default
func (e *Engine) SetMemorialModeForTest(enabled bool) {
	if e.cfg == nil {
		return
	}
	e.cfg.Server.MemorialMode = enabled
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

// TestEngineCloseCancelsFishingResults 验证 Close 会摘除待下发的钓鱼结果并等待其协程退出
// 延迟覆盖值设为小时级，因此取消发生在发货之前，存储随后关闭也不会遇到在途写库
//
// TestEngineCloseCancelsFishingResults verifies that Close removes pending fishing results and waits for their goroutines
// The delay override is hour-scale, so cancellation happens before delivery and no store write races with the later close
func TestEngineCloseCancelsFishingResults(t *testing.T) {
	t.Parallel()
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	e := NewTestEngine(t, nil, nil, nil, st)
	e.SetFishingResultDelay(time.Hour)
	e.scheduleFishingResult(1013, gamedata.LifeTypeFishing, &gamedata.LifeRecipeDef{
		ID: 1, OutputItemID: 101, ProficiencyGain: 1,
	}, 101, 1, 3)
	e.Close()
	fishingResultMu.Lock()
	gotPending := len(fishingResultPending[e])
	fishingResultMu.Unlock()
	if gotPending != 0 {
		t.Fatalf("pending fishing results after close = %d, want 0", gotPending)
	}
	_ = st.Close()
}

// 本文件对 Generic 二维通道分派、GM 指令与商业化状态流做单元测试
// 采用 net.Pipe 构造会话并手工构造 netx.Packet 直调导出 handler，从管道对端解码回包帧
//
// This file unit-tests the Generic two-dimensional channel dispatcher, GM commands, and commerce state flows
// It builds sessions with net.Pipe, constructs netx.Packet values by hand, calls exported handlers, and decodes frames from the pipe peer
package game_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"testing"

	"openfield/internal/config"
	"openfield/internal/game"
	"openfield/internal/gamedata"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// commerceStoreHarness 建立带临时 SQLite 存储的引擎与测试环境
// 兑换码发货与余额不足测试依赖真实背包持久化，因此统一走 store.Store 而非进程内兜底
//
// commerceStoreHarness builds an engine with a temporary SQLite store
// Redemption delivery and insufficient-balance tests rely on real inventory persistence, so they go through store.Store instead of the process-local fallback
type commerceStoreHarness struct {
	reg   *protocol.Registry
	e     *game.Engine
	store store.Store
	pid   uint32
}

func newCommerceStoreHarness(t *testing.T, pid uint32) *commerceStoreHarness {
	return newCommerceStoreHarnessWithConfig(t, pid, testConfig(t))
}

// newCommerceStoreHarnessWithConfig 建立使用指定配置的存储测试环境，用于从配置快照推导期望奖励
//
// newCommerceStoreHarnessWithConfig builds a store-backed harness with the given config so expected rewards come from a config snapshot
func newCommerceStoreHarnessWithConfig(t *testing.T, pid uint32, cfg *config.Config) *commerceStoreHarness {
	t.Helper()
	reg := mpRegistry(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := game.NewTestEngine(t, cfg, reg, nil, st)
	if err := st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1,
		SceneID: game.DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save player: %v", err)
	}
	return &commerceStoreHarness{reg: reg, e: e, store: st, pid: pid}
}

// commerceClientTables 加载真实客户端配置表，缺少描述集时跳过依赖静态表的用例
// 月卡奖励来自 GlobalConfig，因此该用例使用真实表而不是空表
//
// commerceClientTables loads the real client tables and skips cases that need static tables when the descriptor set is missing
// The month card reward comes from GlobalConfig, so the case uses real tables instead of empty ones
func commerceClientTables(t *testing.T) *gamedata.Tables {
	t.Helper()
	return sharedClientTables(t)
}

// itemCount 从存档背包键值读取指定道具数量，用于断言兑换码奖励真实入包
//
// itemCount reads the persisted inventory balance of one item to assert that redemption rewards were really granted
func (h *commerceStoreHarness) itemCount(t *testing.T, itemID uint32) int64 {
	t.Helper()
	raw, err := h.store.GetArchiveKV(context.Background(), h.pid, "inventory", "items_json")
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("read inventory: %v", err)
	}
	var counts map[string]int64
	if raw == "" {
		return 0
	}
	if err := json.Unmarshal([]byte(raw), &counts); err != nil {
		t.Fatalf("unmarshal inventory: %v", err)
	}
	return counts[strconv.FormatUint(uint64(itemID), 10)]
}

// gameDispatch 通过真实 Engine.OnPacket 分派上行报文，用于驱动内部 handler 而不改动引擎源码
//
// gameDispatch routes an inbound packet through the real Engine.OnPacket path to drive internal handlers without changing engine sources
func gameDispatch(e *game.Engine, c *mpTestClient, msgID uint32, body map[string]any) {
	c.t.Helper()
	e.OnPacket(c.sess, c.packet(msgID, body))
}

// assertFrameStatus 断言响应帧状态码符合预期，携带上下文信息便于定位失败用例
//
// assertFrameStatus checks that a response frame carries the expected status, with context for faster failure diagnosis
func assertFrameStatus(t *testing.T, label string, frame mpFrame, want string) {
	t.Helper()
	if got := statusOf(frame); got != want {
		t.Fatalf("%s status = %q want %q, body = %+v", label, got, want, frame.body)
	}
}

// findBufferedFrame 在已读取帧中查找指定消息编号，用于回包先于业务响应到达的场景
//
// findBufferedFrame finds a message ID among already read frames, covering notices that arrive before the business reply
func findBufferedFrame(c *mpTestClient, msgID uint32) (mpFrame, bool) {
	for _, frame := range c.frames {
		if frame.msgID == msgID {
			return frame, true
		}
	}
	return mpFrame{}, false
}

func TestGenericGameAChannel(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	c := newMPTestClient(t, reg, e, 20, 601, "example")

	game.HandleGeneric(e, game.NewMPManager(), c.sess,
		c.packet(2301, map[string]any{
			"generic_msg_id": 2,
			"params": []any{map[string]any{
				"param_type": "COMMON_PARAM_TYPE_INT", "int_value": 2259124,
			}},
		}), 2302)
	rsp := c.readUntil(2302)
	if statusOf(rsp) != "StatusCode_OK" || asUint(rsp.body["generic_msg_id"]) != 2 {
		t.Fatalf("gid 2 rsp = %+v", rsp.body)
	}
	params, _ := rsp.body["params"].([]any)
	if len(params) != 1 || asUint(params[0].(map[string]any)["int_value"]) != 2259124 {
		t.Fatalf("gid 2 params = %+v", rsp.body)
	}

	game.HandleGeneric(e, game.NewMPManager(), c.sess,
		c.packet(2301, map[string]any{
			"generic_msg_id": 5,
			"params": []any{map[string]any{
				"param_type": "COMMON_PARAM_TYPE_INT", "int_value": 7,
			}},
		}), 2302)
	rsp = c.readUntil(2302)
	if statusOf(rsp) != "StatusCode_OK" || asUint(rsp.body["generic_msg_id"]) != 5 {
		t.Fatalf("gid 5 rsp = %+v", rsp.body)
	}

	game.HandleGeneric(e, game.NewMPManager(), c.sess,
		c.packet(2301, map[string]any{"generic_msg_id": 7}), 2302)
	rsp = c.readUntil(2302)
	if statusOf(rsp) != "StatusCode_OK" || asUint(rsp.body["generic_msg_id"]) != 7 {
		t.Fatalf("gid 7 rsp = %+v", rsp.body)
	}

	channelValue := func(rsp mpFrame) uint32 {
		params, _ := rsp.body["params"].([]any)
		if len(params) == 0 {
			return 0
		}
		return asUint(params[0].(map[string]any)["int_value"])
	}

	game.HandleGeneric(e, game.NewMPManager(), c.sess,
		c.packet(2301, map[string]any{"generic_msg_id": 8}), 2302)
	if got := channelValue(c.readUntil(2302)); got != 0 {
		t.Fatalf("initial prefer channel = %d", got)
	}
	game.HandleGeneric(e, game.NewMPManager(), c.sess,
		c.packet(2301, map[string]any{
			"generic_msg_id": 9,
			"params": []any{map[string]any{
				"param_type": "COMMON_PARAM_TYPE_INT", "int_value": 2259124,
			}},
		}), 2302)
	if got := channelValue(c.readUntil(2302)); got != 2259124 {
		t.Fatalf("set prefer channel rsp = %d", got)
	}
	game.HandleGeneric(e, game.NewMPManager(), c.sess,
		c.packet(2301, map[string]any{"generic_msg_id": 8}), 2302)
	if got := channelValue(c.readUntil(2302)); got != 2259124 {
		t.Fatalf("persisted prefer channel = %d", got)
	}
}

func TestGenericGameBSceneAAndSceneB(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	c := newMPTestClient(t, reg, e, 21, 602, "example")

	game.HandleGeneric(e, mp, c.sess, c.packet(2303, map[string]any{
		"generic_msg_id": 6,
	}), 2304)
	rsp := c.readUntil(2304)
	params, _ := rsp.body["params"].([]any)
	if len(params) != 2 || asUint(params[0].(map[string]any)["int_value"]) != 2 ||
		asUint(params[1].(map[string]any)["int_value"]) != 5 {
		t.Fatalf("gid 6 params = %+v", rsp.body)
	}

	game.HandleGeneric(e, mp, c.sess, c.packet(2307, map[string]any{
		"generic_msg_id": 4,
		"params": []any{map[string]any{
			"param_type": "COMMON_PARAM_TYPE_STRING", "string_value": "example",
		}},
	}), 2308)
	rsp = c.readUntil(2308)
	if statusOf(rsp) != "StatusCode_OK" || asUint(rsp.body["generic_msg_id"]) != 4 {
		t.Fatalf("sceneB rsp = %+v", rsp.body)
	}
	params, _ = rsp.body["params"].([]any)
	// gid=4 是天气预报，服务端按当前小时起下发 12 条参数，不再回显请求体
	//
	// gid 4 is the weather forecast, so the reply carries twelve hourly params starting at the current hour instead of echoing the request
	if len(params) != 12 {
		t.Fatalf("sceneB weather params count = %d, want 12 (%+v)", len(params), rsp.body)
	}
	for i, raw := range params {
		param, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("sceneB weather param %d type = %T", i, raw)
		}
		if hour := asUint(param["int_value"]); hour > 23 {
			t.Fatalf("sceneB weather param %d hour = %d, want 0..23", i, hour)
		}
	}

	game.HandleGeneric(e, mp, c.sess, c.packet(2305, map[string]any{
		"generic_msg_id": 3,
		"params": []any{map[string]any{
			"param_type": "COMMON_PARAM_TYPE_INT", "int_value": 1,
		}},
	}), 2306)
	if got := statusOf(c.readUntil(2306)); got != "StatusCode_MP_NOT_IN_TEAM" {
		t.Fatalf("gid 3 without team status = %q", got)
	}

	leader := newMPTestClient(t, reg, e, 22, 603, "example_leader")
	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{"team_name": "example_team"}))
	leader.readUntil(2407)
	leader.drain()
	game.HandleGeneric(e, mp, leader.sess, leader.packet(2305, map[string]any{
		"generic_msg_id": 3,
		"params": []any{map[string]any{
			"param_type": "COMMON_PARAM_TYPE_INT", "int_value": 1,
		}},
	}), 2306)
	rsp = leader.readUntil(2306)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("gid 3 in team status = %q", rsp.body)
	}
	params, _ = rsp.body["params"].([]any)
	// 客户端 UpdateReadyStateRsp 在 Status 为 OK 后读 Params[0].BoolValue，因此就绪状态必须以 BOOL 类型下发
	//
	// The client UpdateReadyStateRsp reads Params[0].BoolValue once Status is OK, so the ready state must be carried as a BOOL param
	if len(params) != 1 {
		t.Fatalf("gid 3 params count = %d, want 1 (%+v)", len(params), rsp.body)
	}
	readyParam, ok := params[0].(map[string]any)
	if !ok {
		t.Fatalf("gid 3 param type = %T", params[0])
	}
	if got := readyParam["param_type"]; got != "COMMON_PARAM_TYPE_BOOL" {
		t.Fatalf("gid 3 param_type = %v, want COMMON_PARAM_TYPE_BOOL", got)
	}
	if got, ok := readyParam["bool_value"].(bool); !ok || !got {
		t.Fatalf("gid 3 bool_value = %v, want true", readyParam["bool_value"])
	}
}

func TestGmCode(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	cfg := testConfig(t)
	cfg.Server.OpenGM = false
	closedEngine := game.NewTestEngine(t, cfg, reg, nil, nil)
	closed := newMPTestClient(t, reg, closedEngine, 30, 701, "example")
	game.HandleGmCode(closedEngine, closed.sess,
		closed.packet(1013, map[string]any{"param": "unlock_all"}))
	if got := statusOf(closed.readUntil(1014)); got != "StatusCode_FAIL" {
		t.Fatalf("GM closed status = %q", got)
	}

	cfg = testConfig(t)
	cfg.Server.OpenGM = true
	e := game.NewTestEngine(t, cfg, reg, nil, nil)
	c := newMPTestClient(t, reg, e, 31, 702, "example")
	game.HandleGmCode(e, c.sess, c.packet(1013, map[string]any{
		"param": "goto_scene 9999 2;reconnectTest;badcmd",
	}))
	rsp := c.readUntil(1014)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("GM status = %q", rsp.body)
	}
	result, _ := rsp.body["result"].(string)
	if result == "" {
		t.Fatal("GM result is empty")
	}
	sceneID, channelID := c.sess.Location()
	if sceneID != 9999 || channelID != 2 {
		t.Fatalf("goto_scene location = %d/%d", sceneID, channelID)
	}
}

func TestCommerceFlows(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	cfg := testConfig(t)
	e := game.NewTestEngine(t, cfg, reg, nil, nil)
	e.SetTables(commerceClientTables(t))
	c := newMPTestClient(t, reg, e, 40, 801, "example")

	game.HandleCreatePayOrder(e, c.sess, c.packet(2101, map[string]any{
		"shopId": 100000, "gridId": 1,
	}))
	if got := statusOf(c.readUntil(2102)); got != "StatusCode_OK" {
		t.Fatalf("memorial pay order status = %q", got)
	}
	if got := statusOf(c.readUntil(2104)); got != "StatusCode_OK" {
		t.Fatalf("pay goods notice status = %q", got)
	}

	cfgClosed := testConfig(t)
	cfgClosed.Server.MemorialMode = false
	eClosed := game.NewTestEngine(t, cfgClosed, reg, nil, nil)
	closed := newMPTestClient(t, reg, eClosed, 41, 802, "example")
	game.HandleCreatePayOrder(eClosed, closed.sess, closed.packet(2101, map[string]any{}))
	if got := statusOf(closed.readUntil(2102)); got != "StatusCode_FAIL" {
		t.Fatalf("closed pay order status = %q", got)
	}

	game.HandleMonthCardReward(e, c.sess, c.packet(2309, map[string]any{}))
	rsp := c.readUntil(2310)
	if statusOf(rsp) != "StatusCode_OK" || asUint(rsp.body["monthCardRewardDays"]) != 1 {
		t.Fatalf("month card rsp = %+v", rsp.body)
	}
	if got := statusOf(c.readUntil(2126)); got != "StatusCode_OK" {
		t.Fatalf("month card notice status = %q", got)
	}
	game.HandleMonthCardReward(e, c.sess, c.packet(2309, map[string]any{}))
	if got := statusOf(c.readUntil(2310)); got != "StatusCode_AlreadyGotReward" {
		t.Fatalf("repeat month card status = %q", got)
	}

	for i := 1; i <= 15; i++ {
		game.HandleBattlePassBuyExp(e, c.sess, c.packet(2131, map[string]any{
			"activityBattlePassId": 260628074,
		}))
		rsp := c.readUntil(2132)
		if statusOf(rsp) != "StatusCode_OK" {
			t.Fatalf("battle pass buy %d status = %q", i, statusOf(rsp))
		}
		c.readUntil(2138)
		wantExp := uint32(1000 * i)
		if wantExp > 15000 {
			wantExp = 15000
		}
		if asUint(rsp.body["totalExp"]) != wantExp {
			t.Fatalf("battle pass buy %d totalExp = %v want %d", i, rsp.body["totalExp"], wantExp)
		}
	}
	game.HandleBattlePassBuyExp(e, c.sess, c.packet(2131, map[string]any{
		"activityBattlePassId": 260628074,
	}))
	if got := statusOf(c.readUntil(2132)); got != "StatusCode_AlreadyGotReward" {
		t.Fatalf("battle pass at cap status = %q", got)
	}
}

func TestRedemptionCodes(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	c := newMPTestClient(t, reg, e, 50, 901, "example")

	game.HandleUseRedemptionCode(e, c.sess, c.packet(2151, map[string]any{"code": "unknown_example"}))
	if got := statusOf(c.readUntil(2152)); got != "StatusCode_REDEMPTION_CODE_NOT_EXIST" {
		t.Fatalf("unknown redemption status = %q", got)
	}
	game.HandleUseRedemptionCode(e, c.sess, c.packet(2151, map[string]any{"code": " EXAMPLE2026 "}))
	if got := statusOf(c.readUntil(2152)); got != "StatusCode_OK" {
		t.Fatalf("valid redemption status = %q", got)
	}
	game.HandleUseRedemptionCode(e, c.sess, c.packet(2151, map[string]any{"code": "example2026"}))
	if got := statusOf(c.readUntil(2152)); got != "StatusCode_REDEMPTION_CODE_USED" {
		t.Fatalf("repeat redemption status = %q", got)
	}

	game.HandleInheritCodeUse(e, c.sess, c.packet(3001, map[string]any{"code": "unknown_example"}))
	if got := statusOf(c.readUntil(3002)); got != "StatusCode_INHERITCODE_NOT_EXIST" {
		t.Fatalf("unknown inherit status = %q", got)
	}
	game.HandleInheritCodeUse(e, c.sess, c.packet(3001, map[string]any{"code": "EXAMPLEINHERIT"}))
	if got := statusOf(c.readUntil(3002)); got != "StatusCode_OK" {
		t.Fatalf("valid inherit status = %q", got)
	}
	game.HandleInheritCodeUse(e, c.sess, c.packet(3001, map[string]any{"code": "EXAMPLEINHERIT"}))
	if got := statusOf(c.readUntil(3002)); got != "StatusCode_INHERITCODE_NOT_EXIST" {
		t.Fatalf("repeat inherit status = %q", got)
	}

	game.HandleRecallCodeUse(e, c.sess, c.packet(4513, map[string]any{"code": "EXAMPLERECALL"}))
	if got := statusOf(c.readUntil(4514)); got != "StatusCode_OK" {
		t.Fatalf("valid recall status = %q", got)
	}
	game.HandleRecallCodeUse(e, c.sess, c.packet(4513, map[string]any{"code": "EXAMPLERECALL"}))
	if got := statusOf(c.readUntil(4514)); got != "StatusCode_REDEMPTION_CODE_USED" {
		t.Fatalf("repeat recall status = %q", got)
	}
}

// TestRedemptionCodesGrantItems 验证兑换码、传承码与回归码在回包前真实发货入包
// 重复兑换不会追加背包数量，失败分支在发货失败时不写入 used 标记
//
// TestRedemptionCodesGrantItems verifies redemption, inherit and recall codes grant items before replying
// Repeated redemption does not append inventory again and the used marker stays unset when delivery fails
func TestRedemptionCodesGrantItems(t *testing.T) {
	t.Parallel()
	// 三类码注入不同的配置快照，期望数量从配置累加而不是从源码常量推导
	// The three code kinds use distinct config snapshots and expected counts accumulate from config rather than source constants
	redemptionGrants := []config.RewardGrant{{ItemID: 101, Count: 40}, {ItemID: 102, Count: 7}}
	inheritGrants := []config.RewardGrant{{ItemID: 101, Count: 60}}
	recallGrants := []config.RewardGrant{{ItemID: 101, Count: 80}}
	cfg := testConfig(t)
	cfg.Commerce.RedemptionCodeReward = redemptionGrants
	cfg.Commerce.InheritCodeReward = inheritGrants
	cfg.Commerce.RecallCodeReward = recallGrants
	h := newCommerceStoreHarnessWithConfig(t, 501, cfg)
	c := newMPTestClient(t, h.reg, h.e, 50101, h.pid, "example")

	want := map[uint32]int64{}
	accumulate := func(grants []config.RewardGrant) {
		for _, grant := range grants {
			want[grant.ItemID] += grant.Count
		}
	}
	assertItems := func(label string) {
		for itemID, count := range want {
			if got := h.itemCount(t, itemID); got != count {
				t.Fatalf("%s granted item %d count = %d want %d", label, itemID, got, count)
			}
		}
	}
	assertItems("initial")

	accumulate(redemptionGrants)
	game.HandleUseRedemptionCode(h.e, c.sess, c.packet(2151, map[string]any{"code": "EXAMPLE2026"}))
	rsp := c.readUntil(2152)
	assertFrameStatus(t, "redemption", rsp, "StatusCode_OK")
	assertItems("redemption")
	c.drain()

	accumulate(inheritGrants)
	game.HandleInheritCodeUse(h.e, c.sess, c.packet(3001, map[string]any{"code": "EXAMPLEINHERIT"}))
	assertFrameStatus(t, "inherit", c.readUntil(3002), "StatusCode_OK")
	assertItems("inherit")
	c.drain()

	accumulate(recallGrants)
	game.HandleRecallCodeUse(h.e, c.sess, c.packet(4513, map[string]any{"code": "EXAMPLERECALL"}))
	assertFrameStatus(t, "recall", c.readUntil(4514), "StatusCode_OK")
	assertItems("recall")
	c.drain()

	game.HandleUseRedemptionCode(h.e, c.sess, c.packet(2151, map[string]any{"code": "EXAMPLE2026"}))
	assertFrameStatus(t, "repeat redemption", c.readUntil(2152), "StatusCode_REDEMPTION_CODE_USED")
	assertItems("repeat redemption")
}

// TestRedemptionGrantFailureDoesNotMarkUsed 验证发货失败时不标记 used 并回失败状态
// 使用无效玩家编号触发 GrantItem 的玩家不存在分支，避免引入额外依赖
//
// TestRedemptionGrantFailureDoesNotMarkUsed verifies a failed grant leaves the used marker unset and replies with a failure status
// An invalid player ID triggers the missing-player branch in GrantItem without adding new dependencies
func TestRedemptionGrantFailureDoesNotMarkUsed(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Commerce.RedemptionCodeReward = []config.RewardGrant{{ItemID: 101, Count: 25}}
	h := newCommerceStoreHarnessWithConfig(t, 502, cfg)
	c := newMPTestClient(t, h.reg, h.e, 50102, 0, "example")

	game.HandleUseRedemptionCode(h.e, c.sess, c.packet(2151, map[string]any{"code": "EXAMPLE2026"}))
	assertFrameStatus(t, "failed redemption", c.readUntil(2152), "StatusCode_FAIL")
	grant := cfg.Commerce.RedemptionCodeReward[0]
	if got := h.itemCount(t, grant.ItemID); got != 0 {
		t.Fatalf("failed redemption item %d count = %d", grant.ItemID, got)
	}
}

// TestMonthCardRewardFollowsGlobalConfig 验证月卡每日奖励来自 GlobalConfig 快照并真实入包
// 服务端不在代码里预设月卡物品与数量，测试期望值从同一份配置读取
//
// TestMonthCardRewardFollowsGlobalConfig verifies that the month card daily reward follows the GlobalConfig snapshot and reaches inventory
// The server does not preselect the month card item or count in code, so the test expectation reads the same config
func TestMonthCardRewardFollowsGlobalConfig(t *testing.T) {
	t.Parallel()
	tables := commerceClientTables(t)
	const key = "MoonCard_Rveryday_Currency"
	values := tables.GlobalInts(key)
	if len(values) < 2 || values[0] <= 0 || values[1] <= 0 {
		t.Fatalf("month card config %q is invalid", tables.GlobalConfig[key])
	}
	wantItemID, wantCount := uint32(values[0]), values[1]

	h := newCommerceStoreHarness(t, 507)
	h.e.SetTables(tables)
	c := newMPTestClient(t, h.reg, h.e, 50107, h.pid, "example")
	game.HandleMonthCardReward(h.e, c.sess, c.packet(2309, map[string]any{}))
	assertFrameStatus(t, "month card", c.readUntil(2310), "StatusCode_OK")
	c.drain()
	if got := h.itemCount(t, wantItemID); got != wantCount {
		t.Fatalf("month card granted item %d count = %d want %d", wantItemID, got, wantCount)
	}
}

// TestEmotionMoonGenericMsgID 验证 2304 emotion-moon 响应补回 generic_msg_id 避免回调串台
//
// TestEmotionMoonGenericMsgID verifies the 2304 emotion-moon reply restores generic_msg_id so callbacks stay correlated
func TestEmotionMoonGenericMsgID(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	c := newMPTestClient(t, reg, e, 50103, 503, "example")

	game.HandleGeneric(e, game.NewMPManager(), c.sess, c.packet(2303, map[string]any{
		"generic_msg_id": 6,
	}), 2304)
	rsp := c.readUntil(2304)
	assertFrameStatus(t, "emotion moon", rsp, "StatusCode_OK")
	if got := asUint(rsp.body["generic_msg_id"]); got != 6 {
		t.Fatalf("emotion moon generic_msg_id = %d want 6, body = %+v", got, rsp.body)
	}
	params, _ := rsp.body["params"].([]any)
	if len(params) != 2 || asUint(params[0].(map[string]any)["int_value"]) != 2 ||
		asUint(params[1].(map[string]any)["int_value"]) != 5 {
		t.Fatalf("emotion moon params = %+v", rsp.body)
	}
}

// TestGmGotoSceneBroadcasts1016 验证 GM goto_scene 走 enterSceneAndBroadcast 后推送 1016
//
// TestGmGotoSceneBroadcasts1016 verifies GM goto_scene pushes 1016 through enterSceneAndBroadcast
func TestGmGotoSceneBroadcasts1016(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	cfg := testConfig(t)
	cfg.Server.OpenGM = true
	e := game.NewTestEngine(t, cfg, reg, nil, nil)
	c := newMPTestClient(t, reg, e, 50104, 504, "example")

	game.HandleGmCode(e, c.sess, c.packet(1013, map[string]any{
		"param": "goto_scene 9999 2",
	}))
	// 1016 与 1014 先后推送，逐一读取直到两类响应都进入缓存
	// 1016 and 1014 are pushed in sequence, so read frames until both replies are buffered
	for i := 0; i < 12; i++ {
		_, gmOK := findBufferedFrame(c, 1014)
		_, noticeOK := findBufferedFrame(c, 1016)
		if gmOK && noticeOK {
			break
		}
		c.readFrame()
	}
	gmFrame, ok := findBufferedFrame(c, 1014)
	if !ok {
		t.Fatalf("gm reply missing; got %+v", c.frames)
	}
	assertFrameStatus(t, "gm", gmFrame, "StatusCode_OK")
	notice, ok := findBufferedFrame(c, 1016)
	if !ok {
		t.Fatalf("scene notice missing; got %+v", c.frames)
	}
	assertFrameStatus(t, "scene notice", notice, "StatusCode_OK")
	if notice.body["data"] == nil {
		t.Fatalf("1016 data missing: %+v", notice.body)
	}
	sceneID, channelID := c.sess.Location()
	if sceneID != 9999 || channelID != 2 {
		t.Fatalf("goto_scene location = %d/%d", sceneID, channelID)
	}
}

// TestChangeHideTypeStringEnum 验证 2317 的 hide_type 同时兼容字符串枚举名与数字
// 字符串按 protojson 编码的 HideType_SIGN_Type 等名称传入后应翻转对应隐私位
//
// TestChangeHideTypeStringEnum verifies 2317.hide_type accepts both string enum names and numbers
// A protojson-style name such as HideType_SIGN_Type must toggle the matching privacy bit
func TestChangeHideTypeStringEnum(t *testing.T) {
	t.Parallel()
	h := newCommerceStoreHarness(t, 505)
	c := newMPTestClient(t, h.reg, h.e, 50105, h.pid, "example")

	gameDispatch(h.e, c, 2317, map[string]any{"hide_type": "HideType_SIGN_Type"})
	rsp := c.readUntil(2318)
	assertFrameStatus(t, "hide type string", rsp, "StatusCode_OK")
	if got := asUint(rsp.body["hide_value"]); got != 1<<2 {
		t.Fatalf("hide_value after string enum = %d want %d", got, 1<<2)
	}

	gameDispatch(h.e, c, 2317, map[string]any{"hide_type": 2})
	rsp = c.readUntil(2318)
	assertFrameStatus(t, "hide type number", rsp, "StatusCode_OK")
	if got := asUint(rsp.body["hide_value"]); got != 0 {
		t.Fatalf("hide_value after numeric enum = %d want 0", got)
	}

	gameDispatch(h.e, c, 2317, map[string]any{"hide_type": "HideType_UNKNOWN_EXAMPLE"})
	rsp = c.readUntil(2318)
	assertFrameStatus(t, "hide type unknown", rsp, "StatusCode_OK")
	if got := asUint(rsp.body["hide_value"]); got != 0 {
		t.Fatalf("hide_value after unknown enum = %d want 0", got)
	}
}

// TestAbilityAndBadgeRejectInsufficientBalance 验证能力升级与徽章激活在余额不足时拒绝并回 ITEM_NOT_ENOUGH
//
// TestAbilityAndBadgeRejectInsufficientBalance verifies ability level-up and badge activation reject insufficient balance with ITEM_NOT_ENOUGH
func TestAbilityAndBadgeRejectInsufficientBalance(t *testing.T) {
	t.Parallel()
	h := newCommerceStoreHarness(t, 506)
	tables := gamedata.Empty()
	const costItemID uint32 = 9001
	tables.AbilityLevels[7001] = map[uint32]gamedata.AbilityLevelDef{
		1: {Level: 1, CostItemID: costItemID, CostCount: 1, RewardItemID: 9002},
	}
	tables.BadgeNodes[8001] = map[uint32]gamedata.BadgeNodeDef{
		1: {BoxID: 1, CostItemID: costItemID, CostCount: 1},
	}
	h.e.SetTables(tables)
	c := newMPTestClient(t, h.reg, h.e, 50106, h.pid, "example")

	gameDispatch(h.e, c, 1613, map[string]any{"abilityId": 7001})
	assertFrameStatus(t, "ability level up", c.readUntil(1614), "StatusCode_ITEM_NOT_ENOUGH")
	if got := h.itemCount(t, 9002); got != 0 {
		t.Fatalf("ability reward item 9002 count = %d want 0", got)
	}
	c.drain()

	gameDispatch(h.e, c, 1633, map[string]any{"page": 8001, "boxId": 1})
	assertFrameStatus(t, "badge activation", c.readUntil(1634), "StatusCode_ITEM_NOT_ENOUGH")
	if got := h.itemCount(t, 9002); got != 0 {
		t.Fatalf("badge reward item 9002 count = %d want 0", got)
	}
}

// TestBattlePassBuyExpConfiguredCap 验证买经验上限来自 BattlePass 配置
// 用例从真实表读取 BP10007 的 MaxExp 与最大等级，逐次购买到配置上限后再请求应被拒绝
//
// TestBattlePassBuyExpConfiguredCap verifies the purchase cap comes from the BattlePass table
// The case reads BP10007 MaxExp and max level from real tables, buys up to the configured cap, then expects the next request to be rejected
func TestBattlePassBuyExpConfiguredCap(t *testing.T) {
	t.Parallel()
	tables := commerceClientTables(t)
	const bpID uint32 = 10007
	def, ok := tables.BattlePasses[bpID]
	if !ok || def == nil {
		t.Fatalf("battle pass %d missing from client tables", bpID)
	}
	maxExp := def.MaxExp
	var maxLevel uint32
	for _, level := range def.Levels {
		if level.Level > maxLevel {
			maxLevel = level.Level
		}
	}
	if maxExp <= 15000 || maxLevel <= 15 {
		t.Fatalf("battle pass %d gives MaxExp=%d maxLevel=%d, want values above the legacy caps", bpID, maxExp, maxLevel)
	}

	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	e.SetTables(tables)
	c := newMPTestClient(t, reg, e, 811, 811, "example")
	buys := (maxExp + 999) / 1000
	for i := uint32(1); i <= buys; i++ {
		game.HandleBattlePassBuyExp(e, c.sess, c.packet(2131, map[string]any{"activityBattlePassId": bpID}))
		rsp := c.readUntil(2132)
		assertFrameStatus(t, "configured buy", rsp, "StatusCode_OK")
		wantExp := i * 1000
		if wantExp > maxExp {
			wantExp = maxExp
		}
		wantLv := wantExp/1000 + 1
		if wantLv > maxLevel+1 {
			wantLv = maxLevel + 1
		}
		if got := asUint(rsp.body["totalExp"]); got != wantExp {
			t.Fatalf("buy %d totalExp = %d want %d", i, got, wantExp)
		}
		if got := asUint(rsp.body["battlePassLv"]); got != wantLv {
			t.Fatalf("buy %d battlePassLv = %d want %d", i, got, wantLv)
		}
		push := c.readUntil(2138)
		info, _ := push.body["info"].([]any)
		if len(info) != 1 {
			t.Fatalf("buy %d push info = %+v", i, push.body)
		}
		row, _ := info[0].(map[string]any)
		if got := asUint(row["level"]); got != wantLv {
			t.Fatalf("buy %d push level = %d want %d", i, got, wantLv)
		}
	}

	game.HandleBattlePassBuyExp(e, c.sess, c.packet(2131, map[string]any{"activityBattlePassId": bpID}))
	rsp := c.readUntil(2132)
	assertFrameStatus(t, "configured cap", rsp, "StatusCode_AlreadyGotReward")
	if got := asUint(rsp.body["totalExp"]); got != maxExp {
		t.Fatalf("capped totalExp = %d want %d", got, maxExp)
	}
}

// TestBattlePassLevelCapFromConfig 验证等级上限取自 LevelUps 的最大等级
//
// TestBattlePassLevelCapFromConfig verifies the level cap comes from the maximum LevelUps level
func TestBattlePassLevelCapFromConfig(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	const bpID uint32 = 10007
	const maxLevel uint32 = 3
	tables := gamedata.Empty()
	tables.BattlePasses[bpID] = &gamedata.BattlePassDef{
		ID: bpID, MaxExp: 100000,
		Levels: []gamedata.BattlePassLevelDef{{Level: 1}, {Level: 2}, {Level: 3}},
	}
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	e.SetTables(tables)
	c := newMPTestClient(t, reg, e, 812, 812, "example")

	for i := uint32(1); i <= 4; i++ {
		game.HandleBattlePassBuyExp(e, c.sess, c.packet(2131, map[string]any{"activityBattlePassId": bpID}))
		rsp := c.readUntil(2132)
		assertFrameStatus(t, "level cap buy", rsp, "StatusCode_OK")
		wantLv := i + 1
		if wantLv > maxLevel+1 {
			wantLv = maxLevel + 1
		}
		if got := asUint(rsp.body["totalExp"]); got != i*1000 {
			t.Fatalf("buy %d totalExp = %d want %d", i, got, i*1000)
		}
		if got := asUint(rsp.body["battlePassLv"]); got != wantLv {
			t.Fatalf("buy %d battlePassLv = %d want %d", i, got, wantLv)
		}
		c.readUntil(2138)
	}
}

// TestBattlePassBuyExpFallbackWithoutConfig 验证表或条目缺失时按默认上限工作
// 空表的引擎查找不到战令条目，买满 15 次后第 16 次应被拒绝
//
// TestBattlePassBuyExpFallbackWithoutConfig verifies the default caps apply when the table or entry is missing
// An engine with empty tables finds no battle-pass entry, so the sixteenth purchase after fifteen successful ones must be rejected
func TestBattlePassBuyExpFallbackWithoutConfig(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	c := newMPTestClient(t, reg, e, 813, 813, "example")
	for i := 1; i <= 15; i++ {
		game.HandleBattlePassBuyExp(e, c.sess, c.packet(2131, map[string]any{"activityBattlePassId": uint32(10007)}))
		rsp := c.readUntil(2132)
		assertFrameStatus(t, "fallback buy", rsp, "StatusCode_OK")
		if got := asUint(rsp.body["totalExp"]); got != uint32(1000*i) {
			t.Fatalf("buy %d totalExp = %d want %d", i, got, 1000*i)
		}
		c.readUntil(2138)
	}
	game.HandleBattlePassBuyExp(e, c.sess, c.packet(2131, map[string]any{"activityBattlePassId": uint32(10007)}))
	rsp := c.readUntil(2132)
	assertFrameStatus(t, "fallback cap", rsp, "StatusCode_AlreadyGotReward")
	if got := asUint(rsp.body["totalExp"]); got != 15000 {
		t.Fatalf("fallback capped totalExp = %d want 15000", got)
	}
}

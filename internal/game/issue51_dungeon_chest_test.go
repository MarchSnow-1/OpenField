// 本文件回归 Issue #51：副本空间箱子打开无奖励
// 覆盖副本种子解析、1336 下发宝箱、1745 暂存与 1747 入包、1400 通知、防重领、重进刷新与动态宝箱映射
// 测试只使用 example 通用占位账号，副本与宝箱编号取自客户端配置表中的真实条目
//
// This file covers issue #51: opening chests in dungeon space grants no rewards
// It verifies dungeon seed parsing, the 1336 treasure box list, 1745 staging with the 1747 pickup grant, 1400 notices, replay rejection, re-entry refresh, and the dynamic box mapping
// Tests only use generic example accounts, while dungeon and box IDs come from real rows in the client config tables
package game

import (
	"math/rand"
	"testing"

	"openfield/internal/gamedata"
)

// issue51SeedDungeonBoxes 把指定副本的宝箱种子注入进程级种子缓存并在测试结束时还原
//
// issue51SeedDungeonBoxes injects treasure seeds for one dungeon into the process-wide seed cache and restores it after the test
func issue51SeedDungeonBoxes(t *testing.T, dungeonID uint32, seeds []sceneTreasureBoxSeed) {
	t.Helper()
	sceneTreasureBoxCache.mu.Lock()
	oldLoaded := sceneTreasureBoxCache.loaded
	oldScene := sceneTreasureBoxCache.byScene
	oldDungeon := sceneTreasureBoxCache.byDungeon
	sceneTreasureBoxCache.loaded = true
	sceneTreasureBoxCache.byScene = builtinSceneTreasureBoxSeeds()
	sceneTreasureBoxCache.byDungeon = map[uint32][]sceneTreasureBoxSeed{dungeonID: seeds}
	sceneTreasureBoxCache.mu.Unlock()
	t.Cleanup(func() {
		sceneTreasureBoxCache.mu.Lock()
		sceneTreasureBoxCache.loaded = oldLoaded
		sceneTreasureBoxCache.byScene = oldScene
		sceneTreasureBoxCache.byDungeon = oldDungeon
		sceneTreasureBoxCache.mu.Unlock()
	})
}

// issue51DungeonSeeds 返回副本 11101 的两只配置宝箱种子，索引零与一各一
//
// issue51DungeonSeeds returns the two configured box seeds of dungeon 11101, at indices zero and one
func issue51DungeonSeeds() []sceneTreasureBoxSeed {
	return []sceneTreasureBoxSeed{
		{BoxID: 211101101, Index: 0},
		{BoxID: 211101102, Index: 1},
	}
}

// issue51WireBoxes 从线缆回包的 treasureBoxes 列表中按索引读取条目
//
// issue51WireBoxes reads one entry by index from a wire treasureBoxes list
func issue51WireBoxes(t *testing.T, rsp map[string]any, index uint32) map[string]any {
	t.Helper()
	boxes, ok := rsp["treasureBoxes"].([]any)
	if !ok {
		t.Fatalf("treasureBoxes missing or wrong type: %v", rsp["treasureBoxes"])
	}
	for _, raw := range boxes {
		entry, _ := raw.(map[string]any)
		if entry != nil && readUint32Field(entry, "index") == index {
			return entry
		}
	}
	return nil
}

// issue51ItemNum 从回包 items 中读取指定普通道具的数量字符串，缺失时返回空串
//
// issue51ItemNum reads the count string of one base item from reply items, returning empty when absent
func issue51ItemNum(items []any, itemID uint32) string {
	for _, raw := range items {
		entry, _ := raw.(map[string]any)
		if entry == nil {
			continue
		}
		mainItem, _ := entry["mainItem"].(map[string]any)
		if mainItem == nil {
			continue
		}
		if readUint32Field(mainItem, "itemId") != itemID {
			continue
		}
		baseItem, _ := mainItem["baseItem"].(map[string]any)
		if baseItem == nil {
			continue
		}
		num, _ := baseItem["num"].(string)
		return num
	}
	return ""
}

// issue51ReadUntil 读取直到目标报文出现为止的全部帧，并返回期间的 1400 通知列表
//
// issue51ReadUntil reads frames until the wanted message arrives and returns the 1400 notices seen meanwhile
func issue51ReadUntil(t *testing.T, h *worldTestHarness, p *worldTestPeer, want uint32) (map[string]any, []map[string]any) {
	t.Helper()
	var notices []map[string]any
	for {
		msgID, body := readFrame(t, h, p)
		if msgID == 1400 {
			notices = append(notices, body)
			continue
		}
		if msgID != want {
			t.Fatalf("expected msg %d, got %d body=%v", want, msgID, body)
		}
		return body, notices
	}
}

// issue51EnterDungeon 发送 1335 进入副本并返回 1336 回包
//
// issue51EnterDungeon sends 1335 to enter a dungeon and returns the 1336 reply
func issue51EnterDungeon(t *testing.T, h *worldTestHarness, p *worldTestPeer, packetID, dungeonID uint32) map[string]any {
	t.Helper()
	h.engine.handleDungeonEnter(p.sess, requestPacket(t, h, 1335, packetID, map[string]any{
		"dungeon_id": dungeonID,
	}))
	return readFrameWant(t, h, p, 1336)
}

// issue51OpenDungeonBox 发送 1745 副本开箱请求并返回 1746 回包
//
// issue51OpenDungeonBox sends one 1745 dungeon open request and reads the 1746 response
func issue51OpenDungeonBox(t *testing.T, h *worldTestHarness, p *worldTestPeer, packetID, index uint32) map[string]any {
	t.Helper()
	h.engine.handleTreasureBoxOpen(p.sess, requestPacket(t, h, 1745, packetID, map[string]any{
		"boxType":          "TREASURE_BOX_TYPE_STATIC",
		"treasureBoxIndex": index,
		"loc_type":         "TreasureBoxLocType_DUNGEON",
	}))
	return readFrameWant(t, h, p, 1746)
}

// issue51PickupDungeonBox 发送 1747 副本拾取请求并返回 1748 回包与期间的 1400 通知
//
// issue51PickupDungeonBox sends one 1747 dungeon pickup request and returns the 1748 response plus 1400 notices seen meanwhile
func issue51PickupDungeonBox(t *testing.T, h *worldTestHarness, p *worldTestPeer, packetID, index uint32) (map[string]any, []map[string]any) {
	t.Helper()
	h.engine.handleTreasureBoxPickup(p.sess, requestPacket(t, h, 1747, packetID, map[string]any{
		"boxType":   "TREASURE_BOX_TYPE_STATIC",
		"boxIndex":  index,
		"pickIndex": int32(-1),
		"loc_type":  "TreasureBoxLocType_DUNGEON",
	}))
	return issue51ReadUntil(t, h, p, 1748)
}

// TestIssue51ParseDungeonTreasureSeeds 验证资产解析同时覆盖 Scenes 与 Dungeons 种子
//
// TestIssue51ParseDungeonTreasureSeeds verifies asset parsing covers both Scenes and Dungeons seeds
func TestIssue51ParseDungeonTreasureSeeds(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
		"Scenes": [{"ID": 1, "CollectionTreasureInfos": [{"ID": 101001}, {"Index": 1, "ID": 101002}]}],
		"Dungeons": [{"ID": 11101, "CollectionTreasureInfos": [{"ID": 211101101}, {"Index": 1, "ID": 211101102}, {"Index": 2, "ID": 21110101}]}]
	}`)
	byScene, byDungeon, ok := parseSceneTreasureBoxAsset(raw)
	if !ok {
		t.Fatal("asset fixture should parse")
	}
	if got := byScene[1]; len(got) != 2 || got[0] != (sceneTreasureBoxSeed{BoxID: 101001, Index: 0}) || got[1] != (sceneTreasureBoxSeed{BoxID: 101002, Index: 1}) {
		t.Fatalf("scene seeds = %+v", got)
	}
	if got := byDungeon[11101]; len(got) != 3 || got[0] != (sceneTreasureBoxSeed{BoxID: 211101101, Index: 0}) || got[2] != (sceneTreasureBoxSeed{BoxID: 21110101, Index: 2}) {
		t.Fatalf("dungeon seeds = %+v", got)
	}
	if _, _, ok := parseSceneTreasureBoxAsset([]byte("{not json")); ok {
		t.Fatal("malformed asset must not parse")
	}
}

// TestIssue51DungeonChestOpenPickupGrantsRewards 验证副本箱子开箱暂存、拾取入包、1400 通知与防重领
// 副本种子箱配置编号的奖励池为空时按既有最小配置池回退发放，金额与 r2 场景箱用例同源
//
// TestIssue51DungeonChestOpenPickupGrantsRewards verifies dungeon box staging, the pickup grant, 1400 notices, and replay rejection
// Type-1 dungeon boxes draw from the dungeon RewardID pool (11101 expands to item1 times 225, item102 times 60, item101 times 1000)
func TestIssue51DungeonChestOpenPickupGrantsRewards(t *testing.T) {
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	issue51SeedDungeonBoxes(t, 11101, issue51DungeonSeeds())
	const pid uint32 = 51051
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)
	h.engine.registerOnlineSession(pid, peer.sess)

	rsp := issue51EnterDungeon(t, h, peer, 1, 11101)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1336, rsp)
	box0 := issue51WireBoxes(t, rsp, 0)
	if box0 == nil {
		t.Fatalf("1336 should list dungeon box index 0: %v", rsp["treasureBoxes"])
	}
	if got := readUint32Field(box0, "boxId"); got != 211101101 {
		t.Fatalf("1336 box 0 boxId = %d, want 211101101", got)
	}
	if got := readUint32Field(box0, "index"); got != 0 {
		t.Fatalf("1336 box 0 index = %d, want 0", got)
	}
	if _, hasState := box0["state"]; hasState {
		t.Fatalf("unopened dungeon box should omit state: %v", box0)
	}
	if box1 := issue51WireBoxes(t, rsp, 1); box1 == nil || readUint32Field(box1, "boxId") != 211101102 {
		t.Fatalf("1336 should list dungeon box index 1 with boxId 211101102: %v", rsp["treasureBoxes"])
	}

	before101 := r2WorldBalance(t, h, pid, 101)
	before102 := r2WorldBalance(t, h, pid, 102)

	// 未开箱的副本拾取不得发奖
	//
	// A dungeon pickup without opening must grant nothing
	rsp, notices := issue51PickupDungeonBox(t, h, peer, 2, 1)
	r2WorldWantStatus(t, rsp, "StatusCode_REPEAT_GET_REWARD")
	if len(notices) != 0 {
		t.Fatalf("unopened pickup pushed %d pack notices", len(notices))
	}
	if got := r2WorldBalance(t, h, pid, 101) - before101; got != 0 {
		t.Fatalf("unopened pickup credited %d of item 101", got)
	}

	// 开箱只暂存奖励不入包，回包条目非空保证客户端继续发拾取
	// The open only stages rewards without crediting the bag, and non-empty entries keep the client sending the pickup
	rsp = issue51OpenDungeonBox(t, h, peer, 3, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1746, rsp)
	items, _ := rsp["items"].([]any)
	if len(items) == 0 {
		t.Fatalf("1746 should carry staging items for dungeon box 0: %v", rsp)
	}
	if got := r2WorldBalance(t, h, pid, 101) - before101; got != 0 {
		t.Fatalf("open credited %d of item 101 before pickup", got)
	}

	// 拾取真正入包并推送 1400
	// The pickup credits the bag and pushes 1400
	rsp, notices = issue51PickupDungeonBox(t, h, peer, 4, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1748, rsp)
	if got := r2WorldBalance(t, h, pid, 101) - before101; got != 1000 {
		t.Fatalf("pickup credited %d of item 101, want 1000", got)
	}
	if got := r2WorldBalance(t, h, pid, 102) - before102; got != 60 {
		t.Fatalf("pickup credited %d of item 102, want 60", got)
	}
	saw101 := false
	for _, notice := range notices {
		if worldExtPackBaseItemNum(t, notice, 101) != "" {
			saw101 = true
		}
	}
	if !saw101 {
		t.Fatalf("expected a 1400 notice carrying item 101, got %v", notices)
	}

	// 同一实例内重复开箱与重复拾取都被拒绝
	// Replays inside the same instance are rejected for both open and pickup
	rsp, notices = issue51PickupDungeonBox(t, h, peer, 5, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_REPEAT_GET_REWARD")
	if len(notices) != 0 {
		t.Fatalf("replayed pickup pushed %d pack notices", len(notices))
	}
	rsp = issue51OpenDungeonBox(t, h, peer, 6, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_REPEAT_GET_REWARD")
	if got := r2WorldBalance(t, h, pid, 101) - before101; got != 1000 {
		t.Fatalf("replays credited extra item 101: total delta %d, want 1000", got)
	}
}

// TestIssue51DungeonChestRefreshOnReenter 验证重进副本后箱子恢复可开且快照不再标已开
//
// TestIssue51DungeonChestRefreshOnReenter verifies boxes reopen after re-entering and the snapshot no longer reports them opened
func TestIssue51DungeonChestRefreshOnReenter(t *testing.T) {
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	issue51SeedDungeonBoxes(t, 11101, issue51DungeonSeeds())
	const pid uint32 = 51052
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	issue51EnterDungeon(t, h, peer, 1, 11101)
	rsp := issue51OpenDungeonBox(t, h, peer, 2, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	rsp, _ = issue51PickupDungeonBox(t, h, peer, 3, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	before := r2WorldBalance(t, h, pid, 101)

	// 再次进入同一副本视为新实例，1336 快照不再标已开
	//
	// Entering the same dungeon again is a fresh instance and the 1336 snapshot no longer reports the box opened
	rsp = issue51EnterDungeon(t, h, peer, 4, 11101)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	box0 := issue51WireBoxes(t, rsp, 0)
	if box0 == nil {
		t.Fatalf("re-entry 1336 should list dungeon box 0: %v", rsp["treasureBoxes"])
	}
	if _, hasState := box0["state"]; hasState {
		t.Fatalf("re-entered dungeon box should start closed: %v", box0)
	}

	rsp = issue51OpenDungeonBox(t, h, peer, 5, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	rsp, _ = issue51PickupDungeonBox(t, h, peer, 6, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if got := r2WorldBalance(t, h, pid, 101) - before; got != 1000 {
		t.Fatalf("second entry pickup credited %d of item 101, want 1000", got)
	}
}

// TestIssue51DynamicGamePlayRewardBoxMapping 验证 1451 动态箱编号校验、序号映射与开箱拾取发奖
//
// TestIssue51DynamicGamePlayRewardBoxMapping verifies 1451 box ID validation, sequence mapping, and the open-pickup grant
func TestIssue51DynamicGamePlayRewardBoxMapping(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 51053
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	// rewardId 本身就是有效宝箱配置编号时直接沿用
	//
	// A rewardId that is itself a configured box ID is used directly
	h.engine.handleGamePlayReward(peer.sess, requestPacket(t, h, 1451, 1, map[string]any{"rewardId": uint32(1001)}))
	rsp := readFrameWant(t, h, peer, 1452)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1452, rsp)
	info, _ := rsp["dynamicTreasureBoxInfo"].(map[string]any)
	if info == nil {
		t.Fatalf("1452 dynamicTreasureBoxInfo missing: %v", rsp)
	}
	seq := readUint32Field(info, "index")
	if got := readUint32Field(info, "boxId"); got != 1001 {
		t.Fatalf("1452 boxId = %d, want 1001", got)
	}
	if seq == 0 {
		t.Fatal("1452 index must be a positive sequence")
	}
	if got := h.engine.loadWorldState(pid).DynBoxes[dynBoxKey(0, 0, seq)]; got != 1001 {
		t.Fatalf("persisted DynBoxes[%s] = %d, want 1001", dynBoxKey(0, 0, seq), got)
	}

	// rewardId 本身不存在但加两千后存在时沿用历史形态
	//
	// When the bare rewardId is unconfigured but rewardId+2000 exists, the legacy form applies
	h.engine.handleGamePlayReward(peer.sess, requestPacket(t, h, 1451, 2, map[string]any{"rewardId": uint32(1)}))
	rsp = readFrameWant(t, h, peer, 1452)
	info, _ = rsp["dynamicTreasureBoxInfo"].(map[string]any)
	if got := readUint32Field(info, "boxId"); got != 2001 {
		t.Fatalf("1452 legacy boxId = %d, want 2001", got)
	}
	legacySeq := readUint32Field(info, "index")
	if got := h.engine.loadWorldState(pid).DynBoxes[dynBoxKey(0, 0, legacySeq)]; got != 2001 {
		t.Fatalf("persisted DynBoxes[%s] = %d, want 2001", dynBoxKey(0, 0, legacySeq), got)
	}

	// 动态箱按序号映射的奖励池开箱与拾取
	// The dynamic box opens and picks up through the reward pool of its mapped box ID
	before := r2WorldBalance(t, h, pid, 102)
	h.engine.handleTreasureBoxOpen(peer.sess, requestPacket(t, h, 1745, 3, map[string]any{
		"boxType":          "TREASURE_BOX_TYPE_DYNAMIC",
		"treasureBoxIndex": seq,
		"loc_type":         "TreasureBoxLocType_SCENE",
	}))
	rsp = readFrameWant(t, h, peer, 1746)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	items, _ := rsp["items"].([]any)
	if num := issue51ItemNum(items, 102); num != "50" {
		t.Fatalf("dynamic 1746 item 102 num = %q, want 50: %v", num, rsp)
	}
	h.engine.handleTreasureBoxPickup(peer.sess, requestPacket(t, h, 1747, 4, map[string]any{
		"boxType":   "TREASURE_BOX_TYPE_DYNAMIC",
		"boxIndex":  seq,
		"pickIndex": int32(-1),
		"loc_type":  "TreasureBoxLocType_SCENE",
	}))
	rsp, _ = issue51ReadUntil(t, h, peer, 1748)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if got := r2WorldBalance(t, h, pid, 102) - before; got != 50 {
		t.Fatalf("dynamic pickup credited %d of item 102, want 50", got)
	}
}

// TestIssue51DungeonChestWithoutTablesFallback 验证无静态表时副本开箱拾取安全回空不报错
//
// TestIssue51DungeonChestWithoutTablesFallback verifies dungeon open and pickup stay safe with empty items when tables are absent
func TestIssue51DungeonChestWithoutTablesFallback(t *testing.T) {
	h := newWorldTestHarness(t)
	h.engine.tables = nil
	issue51SeedDungeonBoxes(t, 11101, issue51DungeonSeeds())
	const pid uint32 = 51054
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	rsp := issue51EnterDungeon(t, h, peer, 1, 11101)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if box0 := issue51WireBoxes(t, rsp, 0); box0 == nil {
		t.Fatalf("1336 should still list dungeon seeds without tables: %v", rsp["treasureBoxes"])
	}

	rsp = issue51OpenDungeonBox(t, h, peer, 2, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if items, _ := rsp["items"].([]any); len(items) != 0 {
		t.Fatalf("empty tables should stage no items: %v", rsp)
	}
	rsp, notices := issue51PickupDungeonBox(t, h, peer, 3, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if items, _ := rsp["items"].([]any); len(items) != 0 {
		t.Fatalf("empty tables should grant no items: %v", rsp)
	}
	if len(notices) != 0 {
		t.Fatalf("empty tables should push no pack notices: %v", notices)
	}
}

// TestIssue51PreviewDerivedPoolDraw 验证 UI 预览推导池的货币行必出、条目来源与通用池存在
//
// TestIssue51PreviewDerivedPoolDraw verifies the currency preview row always grants and every drawn item comes from preview rows
func TestIssue51PreviewDerivedPoolDraw(t *testing.T) {
	t.Parallel()
	if !gamedata.HasPreviewShowReward(300100) {
		t.Fatal("preview row 300100 should exist in generated data")
	}
	allowed := map[uint32]bool{}
	for _, e := range gamedata.PreviewShowRewards[300100] {
		allowed[e.ItemID] = true
		if e.ShowItemID != 0 {
			allowed[e.ShowItemID] = true
		}
	}
	ctx := gamedata.PoolDrawContext{Rand: rand.New(rand.NewSource(42))}
	rewards := gamedata.DrawPreviewRewards(300100, ctx)
	foundCurrency := false
	for _, rw := range rewards {
		if !allowed[rw.ItemID] {
			t.Fatalf("preview draw item %d not in preview rows: %v", rw.ItemID, rewards)
		}
		if rw.ItemID == 1 {
			foundCurrency = true
			if rw.Count != 300 {
				t.Fatalf("preview currency count = %d, want 300", rw.Count)
			}
		}
	}
	if !foundCurrency {
		t.Fatalf("preview draw should always include the currency row: %v", rewards)
	}
	if got := gamedata.PreviewGenericPool("scene"); len(got) == 0 {
		t.Fatal("generic scene preview pool should not be empty")
	}
	if got := gamedata.DrawPreviewRewards(999999999, ctx); len(got) == 0 {
		t.Fatal("preview draw for sentinel show id should grant its rows")
	}
}

// TestIssue51PreviewDrawCapsNonCurrency 验证预览推导抽取的货币行必出且非货币条目单次只出二至四件
// show=310101 有三十余件装备预览候选，逐条掷点会一次爆出二十余件装备并撑坏客户端领奖弹窗
//
// TestIssue51PreviewDrawCapsNonCurrency verifies the preview draw always grants the currency row and yields only two to four non-currency entries per draw
// Show 310101 lists dozens of armor preview candidates whose per-row coin flips would burst out over twenty armors and break the client reward popup
func TestIssue51PreviewDrawCapsNonCurrency(t *testing.T) {
	t.Parallel()
	for seed := int64(1); seed <= 50; seed++ {
		ctx := gamedata.PoolDrawContext{Rand: rand.New(rand.NewSource(seed))}
		rewards := gamedata.DrawPreviewRewards(310101, ctx)
		currencyRows, nonCurrency := 0, 0
		for _, rw := range rewards {
			if rw.ItemID == 1 {
				currencyRows++
				if rw.Count != 300 {
					t.Fatalf("seed %d currency count = %d, want 300", seed, rw.Count)
				}
				continue
			}
			nonCurrency++
		}
		if currencyRows != 1 {
			t.Fatalf("seed %d currency rows = %d, want exactly 1: %v", seed, currencyRows, rewards)
		}
		if nonCurrency < 2 || nonCurrency > 4 {
			t.Fatalf("seed %d non-currency drops = %d, want 2..4: %v", seed, nonCurrency, rewards)
		}
	}
}

// issue51ArmorInstances 从线缆回包条目中收集护甲条目的实例号与道具编号
//
// issue51ArmorInstances collects armor instance IDs and item IDs from wire reply entries
func issue51ArmorInstances(t *testing.T, items []any) (instanceIDs []uint32, itemIDs []uint32) {
	t.Helper()
	for _, raw := range items {
		entry, _ := raw.(map[string]any)
		if entry == nil {
			continue
		}
		mainItem, _ := entry["mainItem"].(map[string]any)
		if mainItem == nil || mainItem["itemTag"] != "EBagItemTag_Armor" {
			continue
		}
		armor, _ := mainItem["armor"].(map[string]any)
		if armor == nil {
			t.Fatalf("armor entry missing armor object: %v", entry)
		}
		instanceIDs = append(instanceIDs, readUint32Field(armor, "instanceId"))
		itemIDs = append(itemIDs, readUint32Field(mainItem, "itemId"))
	}
	return instanceIDs, itemIDs
}

// TestIssue51FinalBoxArmorStagingFlow 验证常态模拟终局箱的装备在开箱暂存与拾取入袋间保持同一实例号
// 1746 的护甲条目必须带分配好的 instanceId，客户端据此弹领奖窗并发出 1747；缺实例号时客户端丢弃条目且不发拾取
// 拾取按开箱暂存批入袋，1748 护甲实例号与 1746 完全一致，装备实例真正进入装备袋
//
// TestIssue51FinalBoxArmorStagingFlow verifies final-box armor keeps the same instance IDs between open staging and pickup credit
// Entries in 1746 must carry allocated instance IDs so the client shows the reward popup and sends 1747; without them the client drops the entries and never picks up
// Pickup credits the batch staged at open time, so 1748 armor instance IDs match 1746 exactly and the instances truly enter the equipment bag
func TestIssue51FinalBoxArmorStagingFlow(t *testing.T) {
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	issue51SeedDungeonBoxes(t, 130601, []sceneTreasureBoxSeed{{BoxID: 3130601, Index: 0}})
	const pid uint32 = 51071
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	issue51GrantBalance(t, h, pid, 10, 30)
	h.engine.registerOnlineSession(pid, peer.sess)
	rsp := issue51EnterDungeon(t, h, peer, 1, 130601)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")

	h.engine.handleDungeonFinish(peer.sess, requestPacket(t, h, 1339, 2, map[string]any{}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1340), "StatusCode_OK")

	bagArmorsBefore := len(h.engine.loadEquipBag(pid).Armors)
	moneyBefore := r2WorldBalance(t, h, pid, 1)

	h.engine.handleTreasureBoxOpen(peer.sess, requestPacket(t, h, 1745, 3, map[string]any{
		"boxType":          "TREASURE_BOX_TYPE_STATIC",
		"treasureBoxIndex": uint32(0),
		"loc_type":         "TreasureBoxLocType_DUNGEON",
	}))
	rsp, _ = issue51ReadUntil(t, h, peer, 1746)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1746, rsp)
	openItems, _ := rsp["items"].([]any)
	openInstIDs, openItemIDs := issue51ArmorInstances(t, openItems)
	if len(openInstIDs) < 2 || len(openInstIDs) > 4 {
		t.Fatalf("final box armor drops = %d, want the capped preview range 2..4: %v", len(openInstIDs), rsp["items"])
	}
	seen := map[uint32]bool{}
	for _, instID := range openInstIDs {
		if instID == 0 {
			t.Fatalf("1746 armor entry missing instanceId, client would drop it without a popup: %v", rsp["items"])
		}
		if seen[instID] {
			t.Fatalf("1746 armor instance %d duplicated: %v", instID, rsp["items"])
		}
		seen[instID] = true
	}
	if got := len(h.engine.loadEquipBag(pid).Armors) - bagArmorsBefore; got != 0 {
		t.Fatalf("open staged %d armor instances into the bag before pickup", got)
	}
	for _, itemID := range openItemIDs {
		if got := r2WorldBalance(t, h, pid, itemID); got != 0 {
			t.Fatalf("open credited armor item %d to inventory before pickup, balance = %d", itemID, got)
		}
	}

	rsp, notices := issue51PickupDungeonBox(t, h, peer, 4, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1748, rsp)
	pickItems, _ := rsp["items"].([]any)
	pickInstIDs, _ := issue51ArmorInstances(t, pickItems)
	if len(pickInstIDs) != len(openInstIDs) {
		t.Fatalf("1748 armor count = %d, want the staged %d: %v", len(pickInstIDs), len(openInstIDs), rsp["items"])
	}
	for _, instID := range pickInstIDs {
		if !seen[instID] {
			t.Fatalf("1748 armor instance %d was not staged in 1746: %v", instID, rsp["items"])
		}
	}
	for _, raw := range pickItems {
		entry, _ := raw.(map[string]any)
		mainItem, _ := entry["mainItem"].(map[string]any)
		if mainItem != nil && mainItem["itemTag"] == "EBagItemTag_Armor" {
			if entry["packType"] != "PackType_TempPack" {
				t.Fatalf("1748 armor entry packType = %v, want PackType_TempPack: %v", entry["packType"], entry)
			}
			if readUint32Field(mainItem, "tempPackIndex") == 0 {
				t.Fatalf("1748 armor entry missing tempPackIndex: %v", entry)
			}
		}
	}
	if delta := r2WorldBalance(t, h, pid, 1) - moneyBefore; delta != 300 {
		t.Fatalf("pickup credited currency item 1 delta = %d, want the preview row 300", delta)
	}
	for _, itemID := range openItemIDs {
		if got := r2WorldBalance(t, h, pid, itemID); got != 1 {
			t.Fatalf("pickup credited armor item %d balance = %d, want 1", itemID, got)
		}
	}
	bag := h.engine.loadEquipBag(pid)
	for i, instID := range openInstIDs {
		found := false
		for _, a := range bag.Armors {
			if a.InstanceID == instID && a.ArmorID == openItemIDs[i] {
				found = true
			}
		}
		if !found {
			t.Fatalf("staged armor instance %d (item %d) never entered the equipment bag: %+v", instID, openItemIDs[i], bag.Armors)
		}
	}
	if len(notices) == 0 {
		t.Fatal("pickup should push a 1400 pack notice")
	}

	rsp, _ = issue51PickupDungeonBox(t, h, peer, 5, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_REPEAT_GET_REWARD")
	if got := len(h.engine.loadEquipBag(pid).Armors) - bagArmorsBefore; got != len(openInstIDs) {
		t.Fatalf("replayed pickup changed bagged armor count to %d, want %d", got, len(openInstIDs))
	}
}

// TestIssue51SceneBoxWorldLevelDraw 验证大世界场景箱经 WorldLevelPool 链抽取且货币分段取窄带档
//
// TestIssue51SceneBoxWorldLevelDraw verifies scene boxes draw through the WorldLevelPool chain with the narrow currency band
func TestIssue51SceneBoxWorldLevelDraw(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 51055
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	h.engine.handleTreasureBoxOpen(peer.sess, requestPacket(t, h, 1745, 1, map[string]any{
		"boxType":          "TREASURE_BOX_TYPE_STATIC",
		"treasureBoxIndex": uint32(74),
		"loc_type":         "TreasureBoxLocType_SCENE",
	}))
	rsp := readFrameWant(t, h, peer, 1746)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1746, rsp)
	items, _ := rsp["items"].([]any)
	if num := issue51ItemNum(items, 101); num != "40" {
		t.Fatalf("scene box 74 currency num = %q, want 40: %v", num, rsp)
	}
	for _, raw := range items {
		entry, _ := raw.(map[string]any)
		mainItem, _ := entry["mainItem"].(map[string]any)
		if readUint32Field(mainItem, "itemId") == 1 {
			t.Fatalf("scene box 74 must not grant the old smallest-pool sentinel item 1: %v", rsp)
		}
	}
}

// issue51GrantBalance 直接发放道具余额供体力用例播种，不依赖在线推送
//
// issue51GrantBalance seeds an item balance directly for stamina cases without online pushes
func issue51GrantBalance(t *testing.T, h *worldTestHarness, pid, itemID uint32, count int64) {
	t.Helper()
	if _, _, err := h.engine.GrantItem(pid, itemID, count); err != nil {
		t.Fatalf("seed item %d: %v", itemID, err)
	}
}

// TestIssue51StaminaMode2GateAndOpenDeduct 验证资源本体力门禁与首次开箱扣减
//
// TestIssue51StaminaMode2GateAndOpenDeduct verifies the resource-dungeon stamina gate and the first-open deduction
func TestIssue51StaminaMode2GateAndOpenDeduct(t *testing.T) {
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	issue51SeedDungeonBoxes(t, 120101, []sceneTreasureBoxSeed{{BoxID: 3120101, Index: 0}})
	const pid uint32 = 51056
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	issue51GrantBalance(t, h, pid, 10, 29)
	rsp := issue51EnterDungeon(t, h, peer, 1, 120101)
	if got, _ := rsp["status"].(string); got != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("insufficient stamina enter status = %v, want ITEM_NOT_ENOUGH: %v", got, rsp)
	}
	if did := h.engine.loadWorldState(pid).ActiveDungeonID; did != 0 {
		t.Fatalf("rejected entry must not activate dungeon, got %d", did)
	}

	issue51GrantBalance(t, h, pid, 10, 1)
	rsp = issue51EnterDungeon(t, h, peer, 2, 120101)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if got := r2WorldBalance(t, h, pid, 10); got != 30 {
		t.Fatalf("mode2 entry must not deduct, balance = %d, want 30", got)
	}

	rsp = issue51OpenDungeonBox(t, h, peer, 3, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if got := r2WorldBalance(t, h, pid, 10); got != 0 {
		t.Fatalf("first dungeon box open should deduct 30 stamina, balance = %d", got)
	}
	rsp, _ = issue51PickupDungeonBox(t, h, peer, 4, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if got := r2WorldBalance(t, h, pid, 20101); got != 1 {
		t.Fatalf("resource box should grant its RIP dungeon pool item 20101 once, balance = %d", got)
	}

	// 同轮重复开箱走防重不重复扣费
	//
	// A replayed open in the same run hits dedup without a second deduction
	rsp = issue51OpenDungeonBox(t, h, peer, 5, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_REPEAT_GET_REWARD")
	if got := r2WorldBalance(t, h, pid, 10); got != 0 {
		t.Fatalf("replayed open changed stamina balance to %d", got)
	}
}

// TestIssue51StaminaMode4FinishDeduct 验证通关成功模式在结算时扣券并发奖
//
// TestIssue51StaminaMode4FinishDeduct verifies the success-mode ticket deduction at settlement
func TestIssue51StaminaMode4FinishDeduct(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 51057
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	rsp := issue51EnterDungeon(t, h, peer, 1, 9600101)
	if got, _ := rsp["status"].(string); got != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("ticketless entry status = %v, want ITEM_NOT_ENOUGH", got)
	}

	issue51GrantBalance(t, h, pid, 6006, 1)
	rsp = issue51EnterDungeon(t, h, peer, 2, 9600101)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")

	h.engine.handleDungeonFinish(peer.sess, requestPacket(t, h, 1339, 3, map[string]any{}))
	rsp = readFrameWant(t, h, peer, 1340)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if got := r2WorldBalance(t, h, pid, 6006); got != 0 {
		t.Fatalf("successful finish should deduct the activity ticket, balance = %d", got)
	}
	if got := r2WorldBalance(t, h, pid, 6005); got != 50 {
		t.Fatalf("finish should grant RewardID pool item 6005 x50, balance = %d", got)
	}
}

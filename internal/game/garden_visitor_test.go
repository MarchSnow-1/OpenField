// 本文件覆盖访客在他人频道临时摆放家具的归属、越权收回、方案过滤与离场清理
// 测试沿用 r4_garden_test.go 的 example 会话与严格解码辅助函数
//
// This file covers visitor furniture placed temporarily in another player's channel: ownership, unauthorized take-out, scheme filtering, and leave cleanup
// Tests reuse the example sessions and strict decoding helpers from r4_garden_test.go
package game

import (
	"context"
	"strconv"
	"testing"

	"openfield/internal/store"
)

// gardenVisitorFixture 聚合访客家具测试需要的房主、访客与旁观者
//
// gardenVisitorFixture aggregates the owner, visitor, and observer used by visitor furniture tests
type gardenVisitorFixture struct {
	h        *worldTestHarness
	owner    r4GardenTestActor
	visitor  r4GardenTestActor
	observer r4GardenTestActor
}

// newGardenVisitorFixture 在房主频道创建三个 example 会话
//
// newGardenVisitorFixture creates three example sessions inside the owner's channel
func newGardenVisitorFixture(t *testing.T) *gardenVisitorFixture {
	t.Helper()
	h, owner, visitor, observer := r4NewGardenChannel(t)
	return &gardenVisitorFixture{h: h, owner: owner, visitor: visitor, observer: observer}
}

// handAndPlace 让指定玩家在房主频道手持并摆放一件家具，并按帧顺序消费频道广播
// itemID 为家具道具编号，返回摆放后的实例号
//
// handAndPlace has the given player hand and place one furniture item in the owner's channel and consumes the channel broadcasts in frame order
// itemID is the furniture item, and the placed instance ID is returned
func (f *gardenVisitorFixture) handAndPlace(t *testing.T, actor r4GardenTestActor, itemID uint32) int64 {
	t.Helper()
	handing := r4GardenSend(t, f.h, actor.peer, 2507, map[string]any{"itemId": itemID}, 2508)
	if got := r4GardenStatus(handing); got != "StatusCode_OK" {
		t.Fatalf("2508 status = %q body=%v", got, handing)
	}
	fid := r4GardenInt64(t, handing["furnitureId"])
	placed := r4GardenSend(t, f.h, actor.peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
		"pos":             map[string]any{"x": int32(1969), "z": int32(996)},
	}, 1682)
	if got := r4GardenStatus(placed); got != "StatusCode_OK" {
		t.Fatalf("1682 status = %q body=%v", got, placed)
	}
	// 1696 发给频道内全部会话，逐条读掉才能保持管道同步
	// 1696 goes to every session in the channel, so each frame is consumed to keep the pipes in step
	for _, peer := range []*worldTestPeer{f.owner.peer, f.visitor.peer, f.observer.peer} {
		readFrameWant(t, f.h, peer, 1696)
	}
	// 2614 只发给除操作者外的两名玩家，并在各自管道的 1696 之后写入
	// 2614 reaches only the two non-operator players and is written after their 1696 frame
	for _, peer := range []*worldTestPeer{f.owner.peer, f.visitor.peer, f.observer.peer} {
		if peer == actor.peer {
			continue
		}
		batch := readFrameWant(t, f.h, peer, 2614)
		if got := r4GardenStatus(batch); got != "StatusCode_OK" {
			t.Fatalf("2614 status = %q body=%v", got, batch)
		}
		if got := r4GardenUint32(t, batch["furniturePointNum"]); got == 0 {
			t.Fatalf("2614 furniturePointNum is zero: %v", batch)
		}
	}
	change := readFrameWant(t, f.h, actor.peer, 2312)
	info, ok := change["furnitureItemInfo"].(map[string]any)
	if !ok {
		t.Fatalf("2312 missing furnitureItemInfo: %v", change)
	}
	if got := r4GardenInt64(t, info["num"]); got != -1 {
		t.Fatalf("2312 num after placement = %d, want -1", got)
	}
	return fid
}

// TestGardenVisitorFurnitureRemovedOnLeave 验证访客离开频道后其在房主花园临时摆放的家具被清除、广播 1698 且背包不重复发放
//
// TestGardenVisitorFurnitureRemovedOnLeave verifies that leaving the channel clears the furniture a visitor placed in the owner's garden, broadcasts 1698, and grants no duplicate item
func TestGardenVisitorFurnitureRemovedOnLeave(t *testing.T) {
	t.Parallel()
	f := newGardenVisitorFixture(t)
	const visitorItemID uint32 = 5040004
	if _, _, err := f.h.engine.GrantItem(f.visitor.pid, visitorItemID, 2); err != nil {
		t.Fatalf("grant visitor example furniture: %v", err)
	}
	// 房主自己的一件家具必须留下来
	// One owner-owned furniture item must survive the cleanup
	const ownerItemID uint32 = 5040001
	if _, _, err := f.h.engine.GrantItem(f.owner.pid, ownerItemID, 1); err != nil {
		t.Fatalf("grant owner example furniture: %v", err)
	}
	ownerFID := f.handAndPlace(t, f.owner, ownerItemID)
	visitorFID := f.handAndPlace(t, f.visitor, visitorItemID)

	ownerState := f.h.engine.loadGarden(f.owner.pid)
	if len(ownerState.Furniture) != 2 {
		t.Fatalf("owner garden before leave = %+v, want two instances", ownerState.Furniture)
	}
	placerOf := func(fid int64) uint32 {
		for _, item := range ownerState.Furniture {
			if item.FurnitureID == fid {
				return item.PlacerPID
			}
		}
		t.Fatalf("owner garden missing instance %d: %+v", fid, ownerState.Furniture)
		return 0
	}
	if got := placerOf(visitorFID); got != f.visitor.pid {
		t.Fatalf("visitor furniture placer = %d, want %d", got, f.visitor.pid)
	}
	if got := placerOf(ownerFID); got != f.owner.pid {
		t.Fatalf("owner furniture placer = %d, want %d", got, f.owner.pid)
	}

	// 让离开者保持在线，才能验证离场清理下发的 2312 差量
	// Keep the leaving player online so the 2312 delta pushed by the cleanup can be verified
	f.h.engine.sessionsMu.Lock()
	f.h.engine.onlineByPID[f.visitor.pid] = f.visitor.peer.sess
	f.h.engine.sessionsMu.Unlock()
	t.Cleanup(func() {
		f.h.engine.sessionsMu.Lock()
		delete(f.h.engine.onlineByPID, f.visitor.pid)
		f.h.engine.sessionsMu.Unlock()
	})

	f.h.manager.ReleasePlayer(f.h.engine, DefaultHubSceneID, f.owner.pid, f.visitor.pid)

	notice := readFrameWant(t, f.h, f.observer.peer, 1698)
	if got := r4GardenInt64(t, notice["furniture_id"]); got != visitorFID {
		t.Fatalf("1698 furniture_id = %d, want %d", got, visitorFID)
	}
	if got := r4GardenUint32(t, notice["item_id"]); got != visitorItemID {
		t.Fatalf("1698 item_id = %d, want %d", got, visitorItemID)
	}
	// 房主与离开者同样收到同一条移除广播
	// The owner and the leaving player receive the same removal notice
	readFrameWant(t, f.h, f.owner.peer, 1698)
	readFrameWant(t, f.h, f.visitor.peer, 1698)
	change := readFrameWant(t, f.h, f.visitor.peer, 2312)
	info, ok := change["furnitureItemInfo"].(map[string]any)
	if !ok {
		t.Fatalf("2312 missing furnitureItemInfo: %v", change)
	}
	if got := r4GardenInt64(t, info["num"]); got != 1 {
		t.Fatalf("2312 num after leave cleanup = %d, want 1", got)
	}

	ownerState = f.h.engine.loadGarden(f.owner.pid)
	if len(ownerState.Furniture) != 1 || ownerState.Furniture[0].FurnitureID != ownerFID {
		t.Fatalf("owner garden after leave = %+v, want only instance %d", ownerState.Furniture, ownerFID)
	}
	// 摆放模型不扣背包，因此离场清理不得重复发放道具
	// The placement ledger never deducts from the pack, so the leave cleanup must not grant the item again
	if got := r4GardenPackBalance(t, f.h, f.visitor.pid, visitorItemID); got != 2 {
		t.Fatalf("visitor pack after leave = %d, want 2", got)
	}
	if got := len(f.h.engine.loadGarden(f.visitor.pid).Handing); got != 0 {
		t.Fatalf("visitor handing after leave = %d, want 0", got)
	}
}

// TestGardenLeaveCleanupSkipsOwnerChannel 验证玩家离开自己频道时不会清理自己的家具
//
// TestGardenLeaveCleanupSkipsOwnerChannel verifies that leaving one's own channel never clears one's own furniture
func TestGardenLeaveCleanupSkipsOwnerChannel(t *testing.T) {
	t.Parallel()
	f := newGardenVisitorFixture(t)
	const ownerItemID uint32 = 5040001
	if _, _, err := f.h.engine.GrantItem(f.owner.pid, ownerItemID, 1); err != nil {
		t.Fatalf("grant owner example furniture: %v", err)
	}
	ownerFID := f.handAndPlace(t, f.owner, ownerItemID)

	f.h.manager.ReleasePlayer(f.h.engine, DefaultHubSceneID, f.owner.pid, f.owner.pid)

	ownerState := f.h.engine.loadGarden(f.owner.pid)
	if len(ownerState.Furniture) != 1 || ownerState.Furniture[0].FurnitureID != ownerFID {
		t.Fatalf("owner garden after own-channel leave = %+v, want instance %d", ownerState.Furniture, ownerFID)
	}
}

// TestGardenVisitorCannotTakeOutOwnerFurniture 验证访客不能收回房主摆放的家具
//
// TestGardenVisitorCannotTakeOutOwnerFurniture verifies a visitor cannot take back owner-placed furniture
func TestGardenVisitorCannotTakeOutOwnerFurniture(t *testing.T) {
	t.Parallel()
	f := newGardenVisitorFixture(t)
	const ownerItemID uint32 = 5040001
	if _, _, err := f.h.engine.GrantItem(f.owner.pid, ownerItemID, 1); err != nil {
		t.Fatalf("grant owner example furniture: %v", err)
	}
	ownerFID := f.handAndPlace(t, f.owner, ownerItemID)

	rejected := r4GardenSend(t, f.h, f.visitor.peer, 1683, map[string]any{"furnitureId": strconv.FormatInt(ownerFID, 10)}, 1684)
	if got := r4GardenStatus(rejected); got != "StatusCode_BAD_REQ" {
		t.Fatalf("1684 status = %q body=%v, want BAD_REQ", got, rejected)
	}
	ownerState := f.h.engine.loadGarden(f.owner.pid)
	if len(ownerState.Furniture) != 1 || ownerState.Furniture[0].FurnitureID != ownerFID {
		t.Fatalf("owner garden after rejected take-out = %+v", ownerState.Furniture)
	}
	if got := len(f.h.engine.loadGarden(f.visitor.pid).Handing); got != 0 {
		t.Fatalf("visitor handing after rejected take-out = %d, want 0", got)
	}
	if got := len(f.h.engine.loadGarden(f.owner.pid).Handing); got != 0 {
		t.Fatalf("owner handing after rejected take-out = %d, want 0", got)
	}
}

// TestGardenOwnerCannotTakeOutVisitorFurniture 验证房主不能把访客的临时家具收进自己手里
//
// TestGardenOwnerCannotTakeOutVisitorFurniture verifies the owner cannot pull a visitor's temporary furniture into their own hand
func TestGardenOwnerCannotTakeOutVisitorFurniture(t *testing.T) {
	t.Parallel()
	f := newGardenVisitorFixture(t)
	const visitorItemID uint32 = 5040004
	if _, _, err := f.h.engine.GrantItem(f.visitor.pid, visitorItemID, 1); err != nil {
		t.Fatalf("grant visitor example furniture: %v", err)
	}
	visitorFID := f.handAndPlace(t, f.visitor, visitorItemID)

	rejected := r4GardenSend(t, f.h, f.owner.peer, 1683, map[string]any{"furnitureId": strconv.FormatInt(visitorFID, 10)}, 1684)
	if got := r4GardenStatus(rejected); got != "StatusCode_BAD_REQ" {
		t.Fatalf("1684 status = %q body=%v, want BAD_REQ", got, rejected)
	}
	ownerState := f.h.engine.loadGarden(f.owner.pid)
	if len(ownerState.Furniture) != 1 || ownerState.Furniture[0].FurnitureID != visitorFID || ownerState.Furniture[0].PlacerPID != f.visitor.pid {
		t.Fatalf("owner garden after rejected take-out = %+v", ownerState.Furniture)
	}
	if got := len(f.h.engine.loadGarden(f.owner.pid).Handing); got != 0 {
		t.Fatalf("owner handing after rejected take-out = %d, want 0", got)
	}
}

// TestGardenSchemeSaveSkipsVisitorFurniture 验证房主保存方案时不写入访客临时家具
//
// TestGardenSchemeSaveSkipsVisitorFurniture verifies the owner's saved scheme excludes visitor temporary furniture
func TestGardenSchemeSaveSkipsVisitorFurniture(t *testing.T) {
	t.Parallel()
	f := newGardenVisitorFixture(t)
	const ownerItemID uint32 = 5040001
	const visitorItemID uint32 = 5040004
	if _, _, err := f.h.engine.GrantItem(f.owner.pid, ownerItemID, 1); err != nil {
		t.Fatalf("grant owner example furniture: %v", err)
	}
	if _, _, err := f.h.engine.GrantItem(f.visitor.pid, visitorItemID, 1); err != nil {
		t.Fatalf("grant visitor example furniture: %v", err)
	}
	ownerFID := f.handAndPlace(t, f.owner, ownerItemID)
	f.handAndPlace(t, f.visitor, visitorItemID)

	const schemeID uint32 = 1
	saved := r4GardenSend(t, f.h, f.owner.peer, 2615, map[string]any{"scheme_id": schemeID}, 2616)
	if got := r4GardenStatus(saved); got != "StatusCode_OK" {
		t.Fatalf("2616 status = %q body=%v", got, saved)
	}
	scheme := f.h.engine.loadGarden(f.owner.pid).Schemes[schemeID]
	if len(scheme.Furniture) != 1 || scheme.Furniture[0].FurnitureID != ownerFID {
		t.Fatalf("scheme furniture = %+v, want only owner instance %d", scheme.Furniture, ownerFID)
	}
	for _, item := range scheme.Furniture {
		if item.PlacerPID != 0 && item.PlacerPID != f.owner.pid {
			t.Fatalf("scheme leaked visitor furniture: %+v", item)
		}
	}
}

// TestGardenSchemeApplyKeepsVisitorFurniture 验证应用方案不会吞掉访客临时摆放的家具
//
// TestGardenSchemeApplyKeepsVisitorFurniture verifies applying a scheme never swallows visitor temporary furniture
func TestGardenSchemeApplyKeepsVisitorFurniture(t *testing.T) {
	t.Parallel()
	f := newGardenVisitorFixture(t)
	const ownerItemID uint32 = 5040001
	const visitorItemID uint32 = 5040004
	if _, _, err := f.h.engine.GrantItem(f.owner.pid, ownerItemID, 1); err != nil {
		t.Fatalf("grant owner example furniture: %v", err)
	}
	if _, _, err := f.h.engine.GrantItem(f.visitor.pid, visitorItemID, 1); err != nil {
		t.Fatalf("grant visitor example furniture: %v", err)
	}
	f.handAndPlace(t, f.owner, ownerItemID)
	visitorFID := f.handAndPlace(t, f.visitor, visitorItemID)

	const schemeID uint32 = 1
	saved := r4GardenSend(t, f.h, f.owner.peer, 2615, map[string]any{"scheme_id": schemeID}, 2616)
	if got := r4GardenStatus(saved); got != "StatusCode_OK" {
		t.Fatalf("2616 status = %q body=%v", got, saved)
	}
	applied := r4GardenSend(t, f.h, f.owner.peer, 2617, map[string]any{"scheme_id": schemeID}, 2618)
	if got := r4GardenStatus(applied); got != "StatusCode_OK" {
		t.Fatalf("2618 status = %q body=%v", got, applied)
	}
	ownerState := f.h.engine.loadGarden(f.owner.pid)
	if len(ownerState.Furniture) != 2 {
		t.Fatalf("owner garden after applying scheme = %+v, want two instances", ownerState.Furniture)
	}
	found := false
	for _, item := range ownerState.Furniture {
		if item.FurnitureID == visitorFID && item.PlacerPID == f.visitor.pid {
			found = true
		}
	}
	if !found {
		t.Fatalf("visitor furniture lost after applying scheme: %+v", ownerState.Furniture)
	}
}

// gardenVisitorSaveProfile 写入 example 档案，供需要独立频道的用例使用
//
// gardenVisitorSaveProfile stores an example profile for cases that need a standalone channel
func gardenVisitorSaveProfile(t *testing.T, h *worldTestHarness, pid, channelID uint32) {
	t.Helper()
	if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1,
		SceneID: DefaultHubSceneID, ChannelID: channelID,
	}); err != nil {
		t.Fatalf("save example player %d: %v", pid, err)
	}
}

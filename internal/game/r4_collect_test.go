// 本文件验证箱庭收集物按真实配置分类、单次响应只回当前条目、重复请求不重复发奖且未知条目被拒绝
// 测试使用 example 玩家与内置配置，不依赖真实账号或开发机器绝对路径
//
// This file verifies configured diorama collection categories, single-entry responses, duplicate grant prevention, and unknown-entry rejection
// Tests use an example player and the bundled tables without real accounts or machine-specific absolute paths
package game

import (
	"strconv"
	"testing"

	"openfield/internal/gamedata"
)

// r4CollectTables 加载内置收集配置
//
// r4CollectTables loads the bundled collection configuration
func r4CollectTables(t *testing.T) *gamedata.Tables {
	t.Helper()
	tables := sharedClientTables(t)
	return tables
}

// r4CollectResponse 发送一次 1741 并读取 1742，返回严格 descriptor 往返后的响应
//
// r4CollectResponse sends one 1741 request and reads its 1742 response after a strict descriptor round trip
func r4CollectResponse(t *testing.T, h *worldTestHarness, peer *worldTestPeer, itemID, packetID uint32) map[string]any {
	t.Helper()
	h.engine.handleCollecting(peer.sess, requestPacket(t, h, 1741, packetID, map[string]any{"itemId": itemID}))
	return readFrameWant(t, h, peer, 1742)
}

// r4CollectGroup 读取单个 CollectionData 分类并校验类型与条目集合
//
// r4CollectGroup reads one CollectionData category and validates its type and entry set
func r4CollectGroup(t *testing.T, rsp map[string]any, wantType uint32, wantIDs ...uint32) map[string]any {
	t.Helper()
	collections, ok := rsp["collections"].([]any)
	if !ok || len(collections) != 1 {
		t.Fatalf("collections = %v, want exactly one category", rsp["collections"])
	}
	group, ok := collections[0].(map[string]any)
	if !ok {
		t.Fatalf("collection category is not an object: %v", collections[0])
	}
	if typ := readUint32Field(group, "type"); typ != wantType {
		t.Fatalf("collection type = %d, want %d", typ, wantType)
	}
	itemMap, ok := group["itemMap"].(map[string]any)
	if !ok || len(itemMap) != len(wantIDs) {
		t.Fatalf("itemMap = %v, want %d entries", itemMap, len(wantIDs))
	}
	for _, itemID := range wantIDs {
		entry, ok := itemMap[r4CollectID(itemID)].(map[string]any)
		if !ok || readUint32Field(entry, "itemId") != itemID {
			t.Fatalf("itemMap missing collection %d: %v", itemID, itemMap)
		}
	}
	return group
}

// r4CollectID 将收集物编号转为 protobuf JSON map 的字符串键
//
// r4CollectID formats a collection ID as the string key used by protobuf JSON maps
func r4CollectID(itemID uint32) string {
	return strconv.FormatUint(uint64(itemID), 10)
}

// TestR4CollectUsesConfiguredTypeAndDoesNotReplayHistory 验证水晶与磁带使用配置分类且新收集响应不回放历史条目
//
// TestR4CollectUsesConfiguredTypeAndDoesNotReplayHistory verifies crystal and tape categories and prevents historical entries from replaying in a new collection response
func TestR4CollectUsesConfiguredTypeAndDoesNotReplayHistory(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(r4CollectTables(t))
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)

	const crystalID uint32 = 10801090
	const tapeID uint32 = 10499002
	first := r4CollectResponse(t, h, peer, tapeID, 1)
	if first["status"] != "StatusCode_OK" {
		t.Fatalf("tape collection status = %v", first["status"])
	}
	r4CollectGroup(t, first, 4, tapeID)

	second := r4CollectResponse(t, h, peer, crystalID, 2)
	if second["status"] != "StatusCode_OK" {
		t.Fatalf("crystal collection status = %v", second["status"])
	}
	group := r4CollectGroup(t, second, 8, crystalID)
	if level := readUint32Field(group, "level"); level != 1 {
		t.Fatalf("crystal category level = %d, want 1", level)
	}
	st := h.engine.loadWorldState(10001)
	if !st.CollectedItems[crystalID] || !st.CollectedItems[tapeID] {
		t.Fatalf("collected state was not persisted: %v", st.CollectedItems)
	}
}

// TestR4CollectDuplicateReturnsOnlyRequestedItem 验证重复收集只回请求条目、不发奖且不改持久化状态
//
// TestR4CollectDuplicateReturnsOnlyRequestedItem verifies a duplicate returns only the requested entry, grants nothing, and leaves persisted state unchanged
func TestR4CollectDuplicateReturnsOnlyRequestedItem(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(r4CollectTables(t))
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)

	const itemID uint32 = 10801091
	r4CollectResponse(t, h, peer, itemID, 1)
	before := h.engine.loadInventory(10001)[itemID]
	repeat := r4CollectResponse(t, h, peer, itemID, 2)
	r4CollectGroup(t, repeat, 8, itemID)
	if items, _ := repeat["items"].([]any); len(items) != 0 {
		t.Fatalf("duplicate collection granted items: %v", repeat["items"])
	}
	if after := h.engine.loadInventory(10001)[itemID]; after != before {
		t.Fatalf("duplicate collection changed balance: %d -> %d", before, after)
	}
}

// TestR4CollectRejectsUnknownItemWithoutStateChange 验证未知收集物返回 CFG_NOT_FOUND 且不写状态或背包
//
// TestR4CollectRejectsUnknownItemWithoutStateChange verifies an unknown collection returns CFG_NOT_FOUND without changing state or inventory
func TestR4CollectRejectsUnknownItemWithoutStateChange(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(r4CollectTables(t))
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)

	const itemID uint32 = 999999999
	rsp := r4CollectResponse(t, h, peer, itemID, 1)
	if rsp["status"] != "StatusCode_CFG_NOT_FOUND" {
		t.Fatalf("unknown collection status = %v, want CFG_NOT_FOUND", rsp["status"])
	}
	if h.engine.loadWorldState(10001).CollectedItems[itemID] {
		t.Fatal("unknown collection was persisted")
	}
	if balance := h.engine.loadInventory(10001)[itemID]; balance != 0 {
		t.Fatalf("unknown collection granted balance %d", balance)
	}
}

// TestR4CollectionSnapshotSkipsUnconfiguredStoredItems 验证全量快照跳过未知历史条目且只按真实配置分类
//
// TestR4CollectionSnapshotSkipsUnconfiguredStoredItems verifies full snapshots skip unknown historical entries and use only configured categories
func TestR4CollectionSnapshotSkipsUnconfiguredStoredItems(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(r4CollectTables(t))
	st := h.engine.loadWorldState(10001)
	st.CollectedItems[10801092] = true
	st.CollectedItems[999999999] = true
	h.engine.saveWorldState(10001, st)

	collections := h.engine.buildPlayerCollectionsProto(10001)
	if len(collections) != 1 {
		t.Fatalf("full snapshot categories = %v, want one configured category", collections)
	}
	typ := readUint32Field(collections[0], "type")
	if typ != 8 {
		t.Fatalf("full snapshot type = %d, want 8", typ)
	}
	itemMap, _ := collections[0]["itemMap"].(map[string]any)
	if len(itemMap) != 1 || itemMap["10801092"] == nil {
		t.Fatalf("full snapshot itemMap = %v, want only configured item", itemMap)
	}
}

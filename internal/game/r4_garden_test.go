// 本文件对罗塔花园家具手持状态与每日点赞限额做回归测试
// 测试使用 net.Pipe 会话、临时 SQLite 与 example 通用占位数据，并按权威 descriptor 严格解码回包
//
// This file runs regression tests for Rota Garden handheld furniture state and the daily like limit
// Tests use net.Pipe sessions, a temporary SQLite database, generic example fixtures, and strict decoding through authoritative descriptors
package game

import (
	"context"
	"io"
	"strconv"
	"testing"
	"time"

	"openfield/internal/store"
)

// r4GardenPackBalance 返回 example 玩家背包中指定道具数量
//
// r4GardenPackBalance returns the item balance of the example player
func r4GardenPackBalance(t *testing.T, h *worldTestHarness, pid, itemID uint32) int64 {
	t.Helper()
	return h.engine.loadInventory(pid)[itemID]
}

// r4GardenSend 通过测试会话发送花园请求并读取指定响应
//
// r4GardenSend sends one garden request through the test session and reads the expected reply
func r4GardenSend(t *testing.T, h *worldTestHarness, peer *worldTestPeer, msgID uint32, fields map[string]any, rspID uint32) map[string]any {
	t.Helper()
	h.engine.OnPacket(peer.sess, requestPacket(t, h, msgID, 1, fields))
	return r4GardenReadUntil(t, h, peer, rspID)
}

// r4GardenReadUntil 读取指定消息编号的下一帧并跳过无关通知
//
// r4GardenReadUntil reads the next frame with the requested message ID and skips unrelated notices
func r4GardenReadUntil(t *testing.T, h *worldTestHarness, peer *worldTestPeer, rspID uint32) map[string]any {
	t.Helper()
	for i := 0; i < 6; i++ {
		gotID, body := readFrame(t, h, peer)
		if gotID == rspID {
			return body
		}
	}
	t.Fatalf("msg %d not received", rspID)
	return nil
}

// r4GardenReadNoNotice 顺序读取帧直到拿到 want，遇到 forbidden 立即失败
// 用于操作者一侧确认只发给其他玩家的广播不会回到自己手上
//
// r4GardenReadNoNotice reads frames in order until want arrives and fails immediately on forbidden
// It confirms that a notice reserved for other players never reaches the operator
func r4GardenReadNoNotice(t *testing.T, h *worldTestHarness, peer *worldTestPeer, want, forbidden uint32) map[string]any {
	t.Helper()
	for i := 0; i < 6; i++ {
		gotID, body := readFrame(t, h, peer)
		if gotID == forbidden {
			t.Fatalf("msg %d must not be sent to the operator, body=%v", forbidden, body)
		}
		if gotID == want {
			return body
		}
	}
	t.Fatalf("msg %d not received", want)
	return nil
}

// r4GardenStatus 返回响应帧中的状态码字符串
//
// r4GardenStatus returns the status string carried by a reply frame
func r4GardenStatus(body map[string]any) string {
	status, _ := body["status"].(string)
	return status
}

// r4GardenInt64 把严格解码后的数字字段转换为 int64
//
// r4GardenInt64 converts a strictly decoded numeric field to int64
func r4GardenInt64(t *testing.T, v any) int64 {
	t.Helper()
	switch x := v.(type) {
	case float64:
		return int64(x)
	case string:
		n, err := strconv.ParseInt(x, 10, 64)
		if err != nil {
			t.Fatalf("parse int64 %q: %v", x, err)
		}
		return n
	default:
		t.Fatalf("unexpected int64 value %T %v", v, v)
		return 0
	}
}

// r4GardenUint32 把严格解码后的数字字段转换为 uint32，proto3 会省略零值
//
// r4GardenUint32 converts a strictly decoded numeric field to uint32, with proto3 omitting zero values
func r4GardenUint32(t *testing.T, v any) uint32 {
	t.Helper()
	if v == nil {
		return 0
	}
	switch x := v.(type) {
	case float64:
		return uint32(x)
	case string:
		n, err := strconv.ParseUint(x, 10, 32)
		if err != nil {
			t.Fatalf("parse uint32 %q: %v", x, err)
		}
		return uint32(n)
	default:
		t.Fatalf("unexpected uint32 value %T %v", v, v)
		return 0
	}
}

// r4NewGardenPeer 创建花园测试玩家与会话，并写入 example 档案
//
// r4NewGardenPeer creates a garden test player with a session and stores an example profile
func r4NewGardenPeer(t *testing.T) (*worldTestHarness, *worldTestPeer, uint32) {
	t.Helper()
	h := newWorldTestHarness(t)
	const pid uint32 = 100020
	if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1,
		SceneID: DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save example player: %v", err)
	}
	peer := newWorldTestPeer(t, h, 1, pid, DefaultHubSceneID, 1)
	return h, peer, pid
}

// TestR4FurnitureHandingPlaceAndTakeBack 验证 2507 登记手持、1681 摆放、1683 回到手持与 2509 退包
//
// TestR4FurnitureHandingPlaceAndTakeBack verifies 2507 registration, 1681 placement, 1683 return to hand, and 2509 refund
func TestR4FurnitureHandingPlaceAndTakeBack(t *testing.T) {
	t.Parallel()
	h, peer, pid := r4NewGardenPeer(t)
	const itemID uint32 = 5040001
	if _, _, err := h.engine.GrantItem(pid, itemID, 2); err != nil {
		t.Fatalf("grant example furniture: %v", err)
	}

	handing := r4GardenSend(t, h, peer, 2507, map[string]any{"itemId": itemID}, 2508)
	if got := r4GardenStatus(handing); got != "StatusCode_OK" {
		t.Fatalf("2508 status = %q body=%v", got, handing)
	}
	fid := r4GardenInt64(t, handing["furnitureId"])
	if fid == 0 {
		t.Fatalf("2508 furnitureId is zero: %v", handing)
	}
	// 2507 只登记手持，背包保持拥有总数
	// 2507 only registers the handheld instance, so the pack keeps the owned total
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("pack after 2507 = %d, want 2", got)
	}

	place := map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
		"layerNum":        uint32(1),
		"pos":             map[string]any{"x": int32(1), "y": int32(2), "z": int32(3)},
		"rot":             map[string]any{"x": int32(4), "y": int32(5), "z": int32(6)},
	}
	placed := r4GardenSend(t, h, peer, 1681, place, 1682)
	if got := r4GardenStatus(placed); got != "StatusCode_OK" {
		t.Fatalf("1682 status = %q body=%v", got, placed)
	}
	if got := r4GardenUint32(t, placed["furnitureDetailsInfo"].(map[string]any)["furnitureItemId"]); got != itemID {
		t.Fatalf("1682 itemID = %d, want %d", got, itemID)
	}
	r4GardenReadUntil(t, h, peer, 1696)
	r4GardenReadUntil(t, h, peer, 2312)

	returned := r4GardenSend(t, h, peer, 1683, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 1684)
	if got := r4GardenStatus(returned); got != "StatusCode_OK" {
		t.Fatalf("1684 return status = %q", got)
	}
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("pack after 1683 = %d, want 2", got)
	}
	r4GardenReadNoNotice(t, h, peer, 2312, 1698)
	st := h.engine.loadGarden(pid)
	if len(st.Furniture) != 0 || len(st.Handing) != 1 || st.Handing[0].FurnitureID != fid {
		t.Fatalf("state after 1683 = %+v, want same instance in Handing", st)
	}

	// 客户端会用同一个实例号重新摆放，1681 必须能再次从 Handing 取出
	// The client reuses the same instance ID for placement, so 1681 must take it from Handing again
	rePlaced := r4GardenSend(t, h, peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
	}, 1682)
	if got := r4GardenStatus(rePlaced); got != "StatusCode_OK" {
		t.Fatalf("1682 after 1683 status = %q body=%v", got, rePlaced)
	}
	r4GardenReadUntil(t, h, peer, 1696)
	r4GardenReadUntil(t, h, peer, 2312)

	returned = r4GardenSend(t, h, peer, 1683, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 1684)
	if got := r4GardenStatus(returned); got != "StatusCode_OK" {
		t.Fatalf("second 1684 status = %q", got)
	}
	r4GardenReadNoNotice(t, h, peer, 2312, 1698)
	released := r4GardenSend(t, h, peer, 2509, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 2510)
	if got := r4GardenStatus(released); got != "StatusCode_OK" {
		t.Fatalf("2510 status = %q body=%v", got, released)
	}
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("pack after 2509 = %d, want 2", got)
	}
}

// TestR4FurnitureRejectUnknownAndOutOfStock 验证手持家具不足与未知编号被拒绝
//
// TestR4FurnitureRejectUnknownAndOutOfStock verifies insufficient stock and unknown furniture IDs are rejected
func TestR4FurnitureRejectUnknownAndOutOfStock(t *testing.T) {
	t.Parallel()
	h, peer, pid := r4NewGardenPeer(t)
	const itemID uint32 = 5040002

	empty := r4GardenSend(t, h, peer, 2507, map[string]any{"itemId": itemID}, 2508)
	if got := r4GardenStatus(empty); got != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("2508 status = %q, want ITEM_NOT_ENOUGH", got)
	}
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 0 {
		t.Fatalf("pack after rejected 2507 = %d, want 0", got)
	}

	unknown := r4GardenSend(t, h, peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     "999999",
	}, 1682)
	if got := r4GardenStatus(unknown); got != "StatusCode_FURNITURE_NOT_EXIST" {
		t.Fatalf("1682 status = %q, want FURNITURE_NOT_EXIST", got)
	}
}

// TestR4DailyLikeLimit 验证每日 20 次限额、累计展示数、日期重置与错误状态码
//
// TestR4DailyLikeLimit verifies the 20-like daily limit, cumulative display count, date reset, and error status
func TestR4DailyLikeLimit(t *testing.T) {
	t.Parallel()
	h, peer, pid := r4NewGardenPeer(t)
	h.engine.SetGardenLikeDateForTest(pid, time.Now().Format("2006-01-02"))
	for i := 0; i < 20; i++ {
		rsp := r4GardenSend(t, h, peer, 1693, map[string]any{}, 1694)
		if got := r4GardenStatus(rsp); got != "StatusCode_OK" {
			t.Fatalf("like %d status = %q", i+1, got)
		}
		if left := r4GardenUint32(t, rsp["leftLikeNums"]); left != uint32(19-i) {
			t.Fatalf("like %d leftLikeNums = %d, want %d", i+1, left, 19-i)
		}
	}
	over := r4GardenSend(t, h, peer, 1693, map[string]any{}, 1694)
	if got := r4GardenStatus(over); got != "StatusCode_TIPS_LIKES_NUM_LIMIT" {
		t.Fatalf("21st like status = %q, want TIPS_LIKES_NUM_LIMIT", got)
	}
	if left := r4GardenUint32(t, over["leftLikeNums"]); left != 0 {
		t.Fatalf("21st like leftLikeNums = %d, want 0", left)
	}

	info := r4GardenSend(t, h, peer, 1685, map[string]any{}, 1686)
	base, ok := info["gardenInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1686 missing gardenInfo: %v", info)
	}
	if got := r4GardenInt64(t, base["likesNum"]); got != 20 {
		t.Fatalf("likesNum = %d, want 20", got)
	}

	h.engine.SetGardenLikeDateForTest(pid, "example-past-date")
	rsp := r4GardenSend(t, h, peer, 1693, map[string]any{}, 1694)
	if got := r4GardenStatus(rsp); got != "StatusCode_OK" {
		t.Fatalf("like after date reset status = %q", got)
	}
	if left := r4GardenUint32(t, rsp["leftLikeNums"]); left != 19 {
		t.Fatalf("leftLikeNums after date reset = %d, want 19", left)
	}
	if got := h.engine.GardenLeftLikeNumFor(pid); got != 19 {
		t.Fatalf("GardenLeftLikeNumFor = %d, want 19", got)
	}
}

// TestR4FurnitureGardenInfoFlow 验证 2507 手持到 1681 摆放的家具数量递增，以及 1683 收回后的道具退还与数量递减
//
// TestR4FurnitureGardenInfoFlow verifies the furniture count grows from 2507 to 1681 and that 1683 refunds the item and decrements the count
func TestR4FurnitureGardenInfoFlow(t *testing.T) {
	t.Parallel()
	h, peer, pid := r4NewGardenPeer(t)
	const itemID uint32 = 5040001
	if _, _, err := h.engine.GrantItem(pid, itemID, 2); err != nil {
		t.Fatalf("grant example furniture: %v", err)
	}

	info := r4GardenSend(t, h, peer, 1685, map[string]any{}, 1686)
	base, ok := info["gardenInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1686 missing gardenInfo: %v", info)
	}
	if got := r4GardenUint32(t, base["furnitureNum"]); got != 0 {
		t.Fatalf("initial furnitureNum = %d, want 0", got)
	}

	handing := r4GardenSend(t, h, peer, 2507, map[string]any{"itemId": itemID}, 2508)
	if got := r4GardenStatus(handing); got != "StatusCode_OK" {
		t.Fatalf("2508 status = %q body=%v", got, handing)
	}
	fid := r4GardenInt64(t, handing["furnitureId"])
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("pack after 2507 = %d, want 2", got)
	}

	placed := r4GardenSend(t, h, peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
		"pos":             map[string]any{"x": int32(1885), "z": int32(1636)},
		"rot":             map[string]any{"y": int32(35948)},
	}, 1682)
	if got := r4GardenStatus(placed); got != "StatusCode_OK" {
		t.Fatalf("1682 status = %q body=%v", got, placed)
	}
	details, ok := placed["furnitureDetailsInfo"].(map[string]any)
	if !ok || len(details) == 0 {
		t.Fatalf("1682 furnitureDetailsInfo missing or empty: %v", placed)
	}
	if got := r4GardenInt64(t, details["furnitureId"]); got != fid {
		t.Fatalf("1682 furnitureId = %d, want %d", got, fid)
	}
	if got := r4GardenUint32(t, details["furnitureItemId"]); got != itemID {
		t.Fatalf("1682 furnitureItemId = %d, want %d", got, itemID)
	}
	pos, ok := details["pos"].(map[string]any)
	if !ok || r4GardenInt64(t, pos["x"]) != 1885 || r4GardenInt64(t, pos["z"]) != 1636 {
		t.Fatalf("1682 pos not persisted: %v", details)
	}
	rot, ok := details["rotation"].(map[string]any)
	if !ok || r4GardenInt64(t, rot["y"]) != 35948 {
		t.Fatalf("1682 rotation not persisted: %v", details)
	}
	r4GardenReadUntil(t, h, peer, 1696)
	r4GardenReadUntil(t, h, peer, 2312)

	info = r4GardenSend(t, h, peer, 1685, map[string]any{}, 1686)
	base, ok = info["gardenInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1686 missing gardenInfo after placement: %v", info)
	}
	if got := r4GardenUint32(t, base["furnitureNum"]); got != 1 {
		t.Fatalf("furnitureNum after placement = %d, want 1", got)
	}
	if got := r4GardenUint32(t, base["furnitureLimitNum"]); got != gardenFurnitureLimitNum {
		t.Fatalf("furnitureLimitNum = %d, want %d", got, gardenFurnitureLimitNum)
	}
	st := h.engine.loadGarden(pid)
	if len(st.Furniture) != 1 || len(st.Handing) != 0 {
		t.Fatalf("after placement furniture=%d handing=%d, want 1/0", len(st.Furniture), len(st.Handing))
	}

	// 1683 只把家具移回手持，背包数量保持不变
	// 1683 only moves furniture back to hand and leaves the pack count unchanged
	returned := r4GardenSend(t, h, peer, 1683, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 1684)
	if got := r4GardenStatus(returned); got != "StatusCode_OK" {
		t.Fatalf("1684 status = %q body=%v", got, returned)
	}
	r4GardenReadNoNotice(t, h, peer, 2312, 1698)
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("pack after 1683 = %d, want 2", got)
	}
	released := r4GardenSend(t, h, peer, 2509, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 2510)
	if got := r4GardenStatus(released); got != "StatusCode_OK" {
		t.Fatalf("2510 status = %q body=%v", got, released)
	}
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("pack after 2509 = %d, want 2", got)
	}
	info = r4GardenSend(t, h, peer, 1685, map[string]any{}, 1686)
	base, ok = info["gardenInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1686 missing gardenInfo after take-out: %v", info)
	}
	if got := r4GardenUint32(t, base["furnitureNum"]); got != 0 {
		t.Fatalf("furnitureNum after take-out = %d, want 0", got)
	}
}

// TestR4FurnitureWrongIdKeepsState 验证错误实例号被 1681 与 1683 拒绝后背包和花园状态不变
//
// TestR4FurnitureWrongIdKeepsState verifies that 1681 and 1683 reject unknown IDs without changing the pack or garden state
func TestR4FurnitureWrongIdKeepsState(t *testing.T) {
	t.Parallel()
	h, peer, pid := r4NewGardenPeer(t)
	const itemID uint32 = 5040001
	if _, _, err := h.engine.GrantItem(pid, itemID, 2); err != nil {
		t.Fatalf("grant example furniture: %v", err)
	}
	handing := r4GardenSend(t, h, peer, 2507, map[string]any{"itemId": itemID}, 2508)
	fid := r4GardenInt64(t, handing["furnitureId"])

	unknown := r4GardenSend(t, h, peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     "999999",
	}, 1682)
	if got := r4GardenStatus(unknown); got != "StatusCode_FURNITURE_NOT_EXIST" {
		t.Fatalf("1682 status = %q, want FURNITURE_NOT_EXIST", got)
	}
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("pack after rejected 1681 = %d, want 2", got)
	}

	rejected := r4GardenSend(t, h, peer, 1683, map[string]any{"furnitureId": "999999"}, 1684)
	if got := r4GardenStatus(rejected); got != "StatusCode_FURNITURE_NOT_EXIST" {
		t.Fatalf("1684 status = %q, want FURNITURE_NOT_EXIST", got)
	}
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("pack after rejected 1683 = %d, want 2", got)
	}
	st := h.engine.loadGarden(pid)
	if len(st.Furniture) != 0 || len(st.Handing) != 1 || st.Handing[0].FurnitureID != fid {
		t.Fatalf("state after rejected requests = %+v", st)
	}
	info := r4GardenSend(t, h, peer, 1685, map[string]any{}, 1686)
	base := info["gardenInfo"].(map[string]any)
	if got := r4GardenUint32(t, base["furnitureNum"]); got != 0 {
		t.Fatalf("furnitureNum after rejected requests = %d, want 0", got)
	}

	// 错误请求之后真实实例仍可正常摆放与收回
	// The real instance can still be placed and taken out after the rejected requests
	placed := r4GardenSend(t, h, peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
	}, 1682)
	if got := r4GardenStatus(placed); got != "StatusCode_OK" {
		t.Fatalf("1682 status after rejected requests = %q", got)
	}
	r4GardenReadUntil(t, h, peer, 1696)
	r4GardenReadUntil(t, h, peer, 2312)
	returned := r4GardenSend(t, h, peer, 1683, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 1684)
	if got := r4GardenStatus(returned); got != "StatusCode_OK" {
		t.Fatalf("1684 status after rejected requests = %q", got)
	}
	r4GardenReadNoNotice(t, h, peer, 2312, 1698)
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("pack after 1683 = %d, want 2", got)
	}
	released := r4GardenSend(t, h, peer, 2509, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 2510)
	if got := r4GardenStatus(released); got != "StatusCode_OK" {
		t.Fatalf("2510 status = %q body=%v", got, released)
	}
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("pack after 2509 = %d, want 2", got)
	}
}

// TestR4FurnitureLimitRejectsPlacement 验证摆放数量达到上限时 1681 拒绝手持实例且不改变任何状态
//
// TestR4FurnitureLimitRejectsPlacement verifies that 1681 rejects a handheld instance at the cap without changing any state
func TestR4FurnitureLimitRejectsPlacement(t *testing.T) {
	t.Parallel()
	h, peer, pid := r4NewGardenPeer(t)
	const itemID uint32 = 5040003
	// 预置家具换成另一种道具，避免本次取出的持有量校验被已摆放数量吃掉
	// The seeded furniture uses another item so the owned-count check for this take-out is not consumed by pre-placed entries
	const seededItemID uint32 = 5040005
	st := h.engine.loadGarden(pid)
	for i := uint32(0); i < gardenFurnitureLimitNum; i++ {
		st.Furniture = append(st.Furniture, GardenFurnitureItem{
			FurnitureID:     int64(2000 + i),
			FurnitureItemID: seededItemID,
		})
	}
	h.engine.saveGarden(pid, st)
	if _, _, err := h.engine.GrantItem(pid, itemID, 1); err != nil {
		t.Fatalf("grant example furniture: %v", err)
	}

	handing := r4GardenSend(t, h, peer, 2507, map[string]any{"itemId": itemID}, 2508)
	if got := r4GardenStatus(handing); got != "StatusCode_OK" {
		t.Fatalf("2508 status = %q body=%v", got, handing)
	}
	fid := r4GardenInt64(t, handing["furnitureId"])
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 1 {
		t.Fatalf("pack after 2507 = %d, want 1", got)
	}

	overLimit := r4GardenSend(t, h, peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
	}, 1682)
	if got := r4GardenStatus(overLimit); got != "StatusCode_FurnitureNumLimit" {
		t.Fatalf("1682 status = %q body=%v", got, overLimit)
	}
	st = h.engine.loadGarden(pid)
	if len(st.Furniture) != int(gardenFurnitureLimitNum) || len(st.Handing) != 1 || st.Handing[0].FurnitureID != fid {
		t.Fatalf("state after limit rejection: furniture=%d handing=%d", len(st.Furniture), len(st.Handing))
	}
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 1 {
		t.Fatalf("pack after limit rejection = %d, want 1", got)
	}
	info := r4GardenSend(t, h, peer, 1685, map[string]any{}, 1686)
	base := info["gardenInfo"].(map[string]any)
	if got := r4GardenUint32(t, base["furnitureNum"]); got != gardenFurnitureLimitNum {
		t.Fatalf("furnitureNum after limit rejection = %d, want %d", got, gardenFurnitureLimitNum)
	}
}

// TestR4FurnitureChangeNotices 验证 2507→1681→1683→2509 全链路的背包数量与 2312 差量负载
// 客户端按「保留计数 - num」计算可选数量，因此这里用模拟计数器验证全程不会出现负数或双重扣减
//
// TestR4FurnitureChangeNotices verifies the pack count and the 2312 deltas across the 2507→1681→1683→2509 chain
// The client derives the selectable count from "reserved count - num", so a simulated counter proves the chain never goes negative and never deducts twice
func TestR4FurnitureChangeNotices(t *testing.T) {
	t.Parallel()
	h, peer, pid := r4NewGardenPeer(t)
	const itemID uint32 = 5040001
	if _, _, err := h.engine.GrantItem(pid, itemID, 2); err != nil {
		t.Fatalf("grant example furniture: %v", err)
	}
	// reserved 模拟客户端的 _FurnitureItemInfo[itemID]，从 1006 快照开始按 2312 的差量变化
	// reserved mirrors the client's _FurnitureItemInfo[itemID], starting from the 1006 snapshot and moving by 2312 deltas
	reserved := int64(0)
	applyDelta := func(stage string) int64 {
		t.Helper()
		change := r4GardenReadNoNotice(t, h, peer, 2312, 1698)
		info, ok := change["furnitureItemInfo"].(map[string]any)
		if !ok {
			t.Fatalf("%s: 2312 missing furnitureItemInfo: %v", stage, change)
		}
		if got := r4GardenUint32(t, info["itemId"]); got != itemID {
			t.Fatalf("%s: 2312 itemId = %d, want %d", stage, got, itemID)
		}
		num := r4GardenInt64(t, info["num"])
		reserved -= num
		if reserved < 0 {
			t.Fatalf("%s: client reserved count went negative: %d (num=%d)", stage, reserved, num)
		}
		return num
	}
	wantSelectable := func(stage string, want int64) {
		t.Helper()
		pack := r4GardenPackBalance(t, h, pid, itemID)
		if got := pack - reserved; got != want {
			t.Fatalf("%s: selectable = pack %d - reserved %d = %d, want %d", stage, pack, reserved, got, want)
		}
	}

	handing := r4GardenSend(t, h, peer, 2507, map[string]any{"itemId": itemID}, 2508)
	if got := r4GardenStatus(handing); got != "StatusCode_OK" {
		t.Fatalf("2508 status = %q body=%v", got, handing)
	}
	fid := r4GardenInt64(t, handing["furnitureId"])
	// 2507 只改手持归属，已摆放数量不变，因此不发 2312
	// 2507 only moves the instance into the hand and leaves the placed count alone, so it sends no 2312
	wantSelectable("after 2507", 2)

	placed := r4GardenSend(t, h, peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
		"pos":             map[string]any{"x": int32(1885), "z": int32(1636)},
		"rot":             map[string]any{"y": int32(35948)},
	}, 1682)
	if got := r4GardenStatus(placed); got != "StatusCode_OK" {
		t.Fatalf("1682 status = %q body=%v", got, placed)
	}
	update := r4GardenReadUntil(t, h, peer, 1696)
	details, ok := update["furniture_info"].(map[string]any)
	if !ok {
		t.Fatalf("1696 missing furniture_info: %v", update)
	}
	pos, ok := details["pos"].(map[string]any)
	if !ok || r4GardenInt64(t, pos["x"]) != 1885 || r4GardenInt64(t, pos["z"]) != 1636 {
		t.Fatalf("1696 pos mismatch: %v", details)
	}
	rot, ok := details["rotation"].(map[string]any)
	if !ok || r4GardenInt64(t, rot["y"]) != 35948 {
		t.Fatalf("1696 rotation mismatch: %v", details)
	}
	if got := applyDelta("after 1681"); got != -1 {
		t.Fatalf("2312 after 1681 num = %d, want -1 so the client adds one placed instance", got)
	}
	wantSelectable("after 1681", 1)

	returned := r4GardenSend(t, h, peer, 1683, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 1684)
	if got := r4GardenStatus(returned); got != "StatusCode_OK" {
		t.Fatalf("1684 status = %q body=%v", got, returned)
	}
	if got := applyDelta("after 1683"); got != 1 {
		t.Fatalf("2312 after 1683 num = %d, want 1 so the client drops one placed instance", got)
	}
	wantSelectable("after 1683", 2)

	// 客户端在 1683 成功后复用同一实例号重新摆放
	// The client reuses the same instance ID after a successful 1683
	rePlaced := r4GardenSend(t, h, peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
	}, 1682)
	if got := r4GardenStatus(rePlaced); got != "StatusCode_OK" {
		t.Fatalf("1682 after 1683 status = %q body=%v", got, rePlaced)
	}
	r4GardenReadUntil(t, h, peer, 1696)
	applyDelta("after second 1681")
	wantSelectable("after second 1681", 1)

	returned = r4GardenSend(t, h, peer, 1683, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 1684)
	if got := r4GardenStatus(returned); got != "StatusCode_OK" {
		t.Fatalf("second 1684 status = %q", got)
	}
	applyDelta("after second 1683")
	released := r4GardenSend(t, h, peer, 2509, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 2510)
	if got := r4GardenStatus(released); got != "StatusCode_OK" {
		t.Fatalf("2510 status = %q body=%v", got, released)
	}
	// 2509 只把实例放回背包，背包本来就是拥有总数，因此不再发 2312
	// 2509 only returns the instance to the pack, which already holds the owned total, so it sends no 2312
	wantSelectable("after 2509", 2)
}

// TestR4FurnitureHandingMapInSceneData 验证 1016 的手持家具映射在 2507 后出现、1681 后清空
//
// TestR4FurnitureHandingMapInSceneData verifies the 1016 handheld furniture map appears after 2507 and clears after 1681
func TestR4FurnitureHandingMapInSceneData(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const pid uint32 = 100020
	const itemID uint32 = 5040001
	if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1,
		SceneID: DefaultHubSceneID, ChannelID: pid,
	}); err != nil {
		t.Fatalf("save example player: %v", err)
	}
	peer := newWorldTestPeer(t, h, 1, pid, DefaultHubSceneID, pid)
	if _, _, err := h.engine.GrantItem(pid, itemID, 1); err != nil {
		t.Fatalf("grant example furniture: %v", err)
	}

	snapshotGarden := func() map[string]any {
		t.Helper()
		snapshot := h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, DefaultHubSceneID, pid, nil, nil)
		joined := assertCollectionRoundTrip(t, h, 1016, map[string]any{"status": "StatusCode_OK", "data": snapshot})
		data, ok := joined["data"].(map[string]any)
		if !ok {
			t.Fatalf("1016 missing data: %v", joined)
		}
		garden, ok := data["sceneGardenData"].(map[string]any)
		if !ok {
			t.Fatalf("1016 missing sceneGardenData: %v", data)
		}
		return garden
	}
	handingMapOf := func(garden map[string]any) map[string]any {
		t.Helper()
		handing, ok := garden["playerHandingFurnitureInfoMap"].(map[string]any)
		// proto3 会省略空 map，摆放清空手持后该字段可能不再出现
		// proto3 omits empty maps, so the field may disappear after placement clears handheld state
		if !ok {
			return map[string]any{}
		}
		return handing
	}

	handing := r4GardenSend(t, h, peer, 2507, map[string]any{"itemId": itemID}, 2508)
	if got := r4GardenStatus(handing); got != "StatusCode_OK" {
		t.Fatalf("2508 status = %q body=%v", got, handing)
	}
	fid := r4GardenInt64(t, handing["furnitureId"])

	handingMap := handingMapOf(snapshotGarden())
	entry, ok := handingMap[strconv.FormatInt(fid, 10)].(map[string]any)
	if !ok {
		t.Fatalf("1016 handing map missing instance %d: %v", fid, handingMap)
	}
	if got := r4GardenUint32(t, entry["playerId"]); got != pid {
		t.Fatalf("1016 handing playerId = %d, want %d", got, pid)
	}
	info, ok := entry["furnitureInfo"].(map[string]any)
	if !ok || r4GardenUint32(t, info["furnitureItemId"]) != itemID {
		t.Fatalf("1016 handing furnitureInfo mismatch: %v", entry)
	}

	placed := r4GardenSend(t, h, peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
	}, 1682)
	if got := r4GardenStatus(placed); got != "StatusCode_OK" {
		t.Fatalf("1682 status = %q body=%v", got, placed)
	}
	r4GardenReadUntil(t, h, peer, 1696)
	r4GardenReadUntil(t, h, peer, 2312)
	handingMap = handingMapOf(snapshotGarden())
	if len(handingMap) != 0 {
		t.Fatalf("1016 handing map after placement = %v, want empty", handingMap)
	}
}

// r4GardenTestActor 保存一名测试玩家及其场景会话
//
// r4GardenTestActor holds one test player and its scene session
type r4GardenTestActor struct {
	pid  uint32
	peer *worldTestPeer
}

// r4NewGardenChannel 创建房主、访客与第三名玩家的 example 频道会话
//
// r4NewGardenChannel creates the owner, visitor, and third-player example channel sessions
func r4NewGardenChannel(t *testing.T) (*worldTestHarness, r4GardenTestActor, r4GardenTestActor, r4GardenTestActor) {
	t.Helper()
	h := newWorldTestHarness(t)
	const ownerPID uint32 = 10001
	newActor := func(id uint64, pid uint32) r4GardenTestActor {
		if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
			PlayerID: pid, PlayerName: "example", Level: 1,
			SceneID: DefaultHubSceneID, ChannelID: ownerPID,
		}); err != nil {
			t.Fatalf("save example player %d: %v", pid, err)
		}
		return r4GardenTestActor{pid: pid, peer: newWorldTestPeer(t, h, id, pid, DefaultHubSceneID, ownerPID)}
	}
	return h, newActor(1, ownerPID), newActor(2, 10002), newActor(3, 10003)
}

// r4DiscardPeerFrames 吞掉非当前操作者收到的广播帧，避免 net.Pipe 写入阻塞
//
// r4DiscardPeerFrames drains broadcast frames for non-operators so net.Pipe writes cannot block
func r4DiscardPeerFrames(p *worldTestPeer) {
	go func() { _, _ = io.Copy(io.Discard, p.client) }()
}

// r4VisitorPlace 让访客在房主频道手持并摆放一件 example 家具，返回实例号
//
// r4VisitorPlace has the visitor hand and place one example furniture item in the owner's channel
func r4VisitorPlace(t *testing.T, h *worldTestHarness, owner, visitor r4GardenTestActor) int64 {
	t.Helper()
	const itemID uint32 = 5040004
	if _, _, err := h.engine.GrantItem(visitor.pid, itemID, 2); err != nil {
		t.Fatalf("grant visitor example furniture: %v", err)
	}
	handing := r4GardenSend(t, h, visitor.peer, 2507, map[string]any{"itemId": itemID}, 2508)
	if got := r4GardenStatus(handing); got != "StatusCode_OK" {
		t.Fatalf("2508 status = %q body=%v", got, handing)
	}
	fid := r4GardenInt64(t, handing["furnitureId"])
	placed := r4GardenSend(t, h, visitor.peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
		"pos":             map[string]any{"x": int32(1969), "z": int32(996)},
		"rot":             map[string]any{"y": int32(27748)},
	}, 1682)
	if got := r4GardenStatus(placed); got != "StatusCode_OK" {
		t.Fatalf("1682 status = %q body=%v", got, placed)
	}
	r4GardenReadUntil(t, h, visitor.peer, 1696)
	r4GardenReadUntil(t, h, visitor.peer, 2312)
	_ = owner
	return fid
}

// TestR4VisitorFurnitureOwnership 验证访客摆放的家具写入房主花园而非访客自己的花园
//
// TestR4VisitorFurnitureOwnership verifies that visitor placement writes to the owner's garden rather than the visitor's
func TestR4VisitorFurnitureOwnership(t *testing.T) {
	t.Parallel()
	h, owner, visitor, observer := r4NewGardenChannel(t)
	r4DiscardPeerFrames(owner.peer)
	r4DiscardPeerFrames(observer.peer)
	fid := r4VisitorPlace(t, h, owner, visitor)

	ownerState := h.engine.loadGarden(owner.pid)
	if len(ownerState.Furniture) != 1 || ownerState.Furniture[0].FurnitureID != fid {
		t.Fatalf("owner garden furniture = %+v, want instance %d", ownerState.Furniture, fid)
	}
	visitorState := h.engine.loadGarden(visitor.pid)
	if len(visitorState.Furniture) != 0 || len(visitorState.Handing) != 0 {
		t.Fatalf("visitor garden should be empty after placement: %+v", visitorState)
	}
	info := r4GardenSend(t, h, visitor.peer, 1685, map[string]any{}, 1686)
	base := info["gardenInfo"].(map[string]any)
	if got := r4GardenUint32(t, base["furnitureNum"]); got != 1 {
		t.Fatalf("1686 furnitureNum = %d, want 1", got)
	}
}

// TestR4VisitorFurnitureOwnerSnapshot 验证房主频道内其他玩家从 1016.f7 能看到访客摆放的家具，且 f1 不含该实例
//
// TestR4VisitorFurnitureOwnerSnapshot verifies that another player in the owner's channel sees visitor furniture in 1016 f7 and not f1
func TestR4VisitorFurnitureOwnerSnapshot(t *testing.T) {
	t.Parallel()
	h, owner, visitor, observer := r4NewGardenChannel(t)
	r4DiscardPeerFrames(owner.peer)
	r4DiscardPeerFrames(observer.peer)
	fid := r4VisitorPlace(t, h, owner, visitor)

	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, observer.peer.sess, DefaultHubSceneID, owner.pid, nil, nil)
	joined := assertCollectionRoundTrip(t, h, 1016, map[string]any{"status": "StatusCode_OK", "data": snapshot})
	data := joined["data"].(map[string]any)
	garden := data["sceneGardenData"].(map[string]any)
	key := strconv.FormatInt(fid, 10)
	// f1 只保留房主自己摆放的家具，本例只有访客实例，空 map 可能被 proto3 省略
	// f1 keeps only owner-placed furniture; this case has just the visitor instance, so proto3 may omit the empty map
	if f1, ok := garden["gardenFurnitureInfoMap"].(map[string]any); ok {
		if _, leaked := f1[key]; leaked {
			t.Fatalf("1016 f1 must exclude visitor furniture %d: %v", fid, f1)
		}
	}
	// f7 按实例号记录访客摆放的家具，value 同时带摆放者与完整家具信息
	// f7 lists visitor furniture keyed by instance ID, with the placer and full furniture info in the value
	f7, ok := garden["otherPlayerFurnitureInfoMap"].(map[string]any)
	if !ok {
		t.Fatalf("1016 missing otherPlayerFurnitureInfoMap: %v", garden)
	}
	entry, ok := f7[key].(map[string]any)
	if !ok {
		t.Fatalf("1016 f7 missing visitor furniture %d: %v", fid, f7)
	}
	if got := r4GardenUint32(t, entry["playerId"]); got != visitor.pid {
		t.Fatalf("1016 f7 playerId = %d, want %d", got, visitor.pid)
	}
	info, ok := entry["furnitureInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1016 f7 missing furnitureInfo: %v", entry)
	}
	if got := r4GardenUint32(t, info["furnitureItemId"]); got != 5040004 {
		t.Fatalf("1016 f7 furnitureItemId = %d, want 5040004", got)
	}
	if got := info["furnitureId"]; got != key {
		t.Fatalf("1016 f7 furnitureId = %v, want %s", got, key)
	}
	// f6 覆盖全部已摆放实例，包括访客临时摆放的这一件
	// f6 covers every placed instance, including the visitor's temporary furniture
	f6, ok := garden["furniturePlayerMap"].(map[string]any)
	if !ok {
		t.Fatalf("1016 missing furniturePlayerMap: %v", garden)
	}
	if got := r4GardenUint32(t, f6[key]); got != visitor.pid {
		t.Fatalf("1016 f6[%s] = %d, want %d", key, got, visitor.pid)
	}
}

// TestR4VisitorFurnitureTakeOut 验证访客从房主花园收回家具后实例回到自己手持，2509 才退款
//
// TestR4VisitorFurnitureTakeOut verifies that take-out returns the instance to the visitor's hand and only 2509 refunds the item
func TestR4VisitorFurnitureTakeOut(t *testing.T) {
	t.Parallel()
	h, owner, visitor, observer := r4NewGardenChannel(t)
	r4DiscardPeerFrames(owner.peer)
	r4DiscardPeerFrames(observer.peer)
	fid := r4VisitorPlace(t, h, owner, visitor)

	returned := r4GardenSend(t, h, visitor.peer, 1683, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 1684)
	if got := r4GardenStatus(returned); got != "StatusCode_OK" {
		t.Fatalf("1684 status = %q body=%v", got, returned)
	}
	r4GardenReadNoNotice(t, h, visitor.peer, 2312, 1698)
	ownerState := h.engine.loadGarden(owner.pid)
	if len(ownerState.Furniture) != 0 {
		t.Fatalf("owner garden after take-out = %+v, want empty", ownerState.Furniture)
	}
	visitorState := h.engine.loadGarden(visitor.pid)
	if len(visitorState.Handing) != 1 || visitorState.Handing[0].FurnitureID != fid {
		t.Fatalf("visitor handing after take-out = %+v, want instance %d", visitorState.Handing, fid)
	}
	if got := r4GardenPackBalance(t, h, visitor.pid, 5040004); got != 2 {
		t.Fatalf("visitor pack after take-out = %d, want 2", got)
	}
	if got := r4GardenPackBalance(t, h, owner.pid, 5040004); got != 0 {
		t.Fatalf("owner pack after take-out = %d, want 0", got)
	}
	released := r4GardenSend(t, h, visitor.peer, 2509, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 2510)
	if got := r4GardenStatus(released); got != "StatusCode_OK" {
		t.Fatalf("2510 status = %q body=%v", got, released)
	}
	if got := r4GardenPackBalance(t, h, visitor.pid, 5040004); got != 2 {
		t.Fatalf("visitor pack after 2509 = %d, want 2", got)
	}
	info := r4GardenSend(t, h, visitor.peer, 1685, map[string]any{}, 1686)
	base := info["gardenInfo"].(map[string]any)
	if got := r4GardenUint32(t, base["furnitureNum"]); got != 0 {
		t.Fatalf("1686 furnitureNum after take-out = %d, want 0", got)
	}
}

// TestR4OwnerChannelPlacementUnchanged 验证在自己频道摆放与收回仍按操作者自己的花园处理
//
// TestR4OwnerChannelPlacementUnchanged verifies that own-channel placement and take-out still use the operator's garden
func TestR4OwnerChannelPlacementUnchanged(t *testing.T) {
	t.Parallel()
	h, peer, pid := r4NewGardenPeer(t)
	const itemID uint32 = 5040004
	if _, _, err := h.engine.GrantItem(pid, itemID, 2); err != nil {
		t.Fatalf("grant example furniture: %v", err)
	}
	handing := r4GardenSend(t, h, peer, 2507, map[string]any{"itemId": itemID}, 2508)
	fid := r4GardenInt64(t, handing["furnitureId"])
	placed := r4GardenSend(t, h, peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
	}, 1682)
	if got := r4GardenStatus(placed); got != "StatusCode_OK" {
		t.Fatalf("1682 status = %q body=%v", got, placed)
	}
	r4GardenReadUntil(t, h, peer, 1696)
	r4GardenReadUntil(t, h, peer, 2312)
	st := h.engine.loadGarden(pid)
	if len(st.Furniture) != 1 || len(st.Handing) != 0 {
		t.Fatalf("own garden after placement = %+v", st)
	}
	returned := r4GardenSend(t, h, peer, 1683, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 1684)
	if got := r4GardenStatus(returned); got != "StatusCode_OK" {
		t.Fatalf("1684 status = %q body=%v", got, returned)
	}
	r4GardenReadNoNotice(t, h, peer, 2312, 1698)
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("own pack after take-out = %d, want 2", got)
	}
	released := r4GardenSend(t, h, peer, 2509, map[string]any{"furnitureId": strconv.FormatInt(fid, 10)}, 2510)
	if got := r4GardenStatus(released); got != "StatusCode_OK" {
		t.Fatalf("2510 status = %q body=%v", got, released)
	}
	if got := r4GardenPackBalance(t, h, pid, itemID); got != 2 {
		t.Fatalf("own pack after 2509 = %d, want 2", got)
	}
}

// TestR4PublicChannelGardenFallback 验证频道解析不到主人时花园状态回退到操作者自己
//
// TestR4PublicChannelGardenFallback verifies that unresolvable channels fall back to the operator's own garden
func TestR4PublicChannelGardenFallback(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const pid uint32 = 100020
	const itemID uint32 = 5040004
	const publicChannel uint32 = 1
	if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1,
		SceneID: DefaultHubSceneID, ChannelID: publicChannel,
	}); err != nil {
		t.Fatalf("save example player: %v", err)
	}
	peer := newWorldTestPeer(t, h, 1, pid, DefaultHubSceneID, publicChannel)
	if _, _, err := h.engine.GrantItem(pid, itemID, 2); err != nil {
		t.Fatalf("grant example furniture: %v", err)
	}
	handing := r4GardenSend(t, h, peer, 2507, map[string]any{"itemId": itemID}, 2508)
	fid := r4GardenInt64(t, handing["furnitureId"])
	st := h.engine.loadGarden(pid)
	if len(st.Handing) != 1 || st.Handing[0].HandingOwnerPID != pid {
		t.Fatalf("public channel handing = %+v, want owner %d", st.Handing, pid)
	}
	placed := r4GardenSend(t, h, peer, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
	}, 1682)
	if got := r4GardenStatus(placed); got != "StatusCode_OK" {
		t.Fatalf("1682 status = %q body=%v", got, placed)
	}
	r4GardenReadUntil(t, h, peer, 1696)
	r4GardenReadUntil(t, h, peer, 2312)
	st = h.engine.loadGarden(pid)
	if len(st.Furniture) != 1 || len(st.Handing) != 0 {
		t.Fatalf("public channel garden = %+v, want one furniture", st)
	}
	info := r4GardenSend(t, h, peer, 1685, map[string]any{}, 1686)
	base := info["gardenInfo"].(map[string]any)
	if got := r4GardenUint32(t, base["furnitureNum"]); got != 1 {
		t.Fatalf("1686 furnitureNum = %d, want 1", got)
	}
}

// TestR4HandingCannotCrossGardens 验证在 A 频道手持的实例不能摆到 B 频道
//
// TestR4HandingCannotCrossGardens verifies that an instance held in channel A cannot be placed in channel B
func TestR4HandingCannotCrossGardens(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const ownerPID uint32 = 10001
	const otherOwnerPID uint32 = 10004
	const visitorPID uint32 = 10002
	const itemID uint32 = 5040004
	for _, pid := range []uint32{ownerPID, otherOwnerPID, visitorPID} {
		if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
			PlayerID: pid, PlayerName: "example", Level: 1,
			SceneID: DefaultHubSceneID, ChannelID: ownerPID,
		}); err != nil {
			t.Fatalf("save example player %d: %v", pid, err)
		}
	}
	visitor := newWorldTestPeer(t, h, 1, visitorPID, DefaultHubSceneID, ownerPID)
	if _, _, err := h.engine.GrantItem(visitorPID, itemID, 1); err != nil {
		t.Fatalf("grant example furniture: %v", err)
	}
	handing := r4GardenSend(t, h, visitor, 2507, map[string]any{"itemId": itemID}, 2508)
	fid := r4GardenInt64(t, handing["furnitureId"])

	// 会话频道切换到另一个玩家，花园主人解析结果随之改变
	// The session channel changes to another player, so the resolved garden owner changes as well
	visitor.sess.SetLocation(DefaultHubSceneID, otherOwnerPID)
	rejected := r4GardenSend(t, h, visitor, 1681, map[string]any{
		"furnitureItemId": itemID,
		"furnitureId":     strconv.FormatInt(fid, 10),
	}, 1682)
	if got := r4GardenStatus(rejected); got != "StatusCode_BAD_REQ" {
		t.Fatalf("1682 cross-channel status = %q body=%v", got, rejected)
	}
	if got := len(h.engine.loadGarden(ownerPID).Furniture); got != 0 {
		t.Fatalf("owner garden furniture = %d, want 0", got)
	}
	if got := len(h.engine.loadGarden(otherOwnerPID).Furniture); got != 0 {
		t.Fatalf("other garden furniture = %d, want 0", got)
	}
	st := h.engine.loadGarden(visitorPID)
	if len(st.Handing) != 1 || st.Handing[0].FurnitureID != fid {
		t.Fatalf("handing after cross-channel rejection = %+v", st.Handing)
	}
}

// TestR4FurnitureInstanceIDPerGarden 验证实例号由目标花园分配，两个花园各自的同名编号不互相覆盖
//
// TestR4FurnitureInstanceIDPerGarden verifies that instance IDs come from the target garden so same-numbered items in different gardens do not overwrite each other
func TestR4FurnitureInstanceIDPerGarden(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const gardenA uint32 = 10001
	const gardenB uint32 = 10004
	const visitorPID uint32 = 10002
	const itemID uint32 = 5040004
	for _, pid := range []uint32{gardenA, gardenB, visitorPID} {
		if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
			PlayerID: pid, PlayerName: "example", Level: 1,
			SceneID: DefaultHubSceneID, ChannelID: gardenA,
		}); err != nil {
			t.Fatalf("save example player %d: %v", pid, err)
		}
	}
	seed := func(ownerPID, existingItemID uint32) {
		st := h.engine.loadGarden(ownerPID)
		st.NextFurnitureID = 1003
		st.Furniture = append(st.Furniture, GardenFurnitureItem{FurnitureID: 1003, FurnitureItemID: existingItemID})
		h.engine.saveGarden(ownerPID, st)
	}
	seed(gardenA, 5040001)
	seed(gardenB, 5040002)

	visitor := newWorldTestPeer(t, h, 1, visitorPID, DefaultHubSceneID, gardenA)
	if _, _, err := h.engine.GrantItem(visitorPID, itemID, 3); err != nil {
		t.Fatalf("grant example furniture: %v", err)
	}

	placeInto := func(ownerPID uint32) int64 {
		t.Helper()
		handing := r4GardenSend(t, h, visitor, 2507, map[string]any{"itemId": itemID}, 2508)
		fid := r4GardenInt64(t, handing["furnitureId"])
		placed := r4GardenSend(t, h, visitor, 1681, map[string]any{
			"furnitureItemId": itemID,
			"furnitureId":     strconv.FormatInt(fid, 10),
		}, 1682)
		if got := r4GardenStatus(placed); got != "StatusCode_OK" {
			t.Fatalf("1682 status = %q body=%v", got, placed)
		}
		r4GardenReadUntil(t, h, visitor, 1696)
		r4GardenReadUntil(t, h, visitor, 2312)
		return fid
	}

	fidA := placeInto(gardenA)
	if fidA != 1004 {
		t.Fatalf("garden A allocated id = %d, want 1004", fidA)
	}
	stA := h.engine.loadGarden(gardenA)
	if len(stA.Furniture) != 2 || stA.Furniture[0].FurnitureID != 1003 || stA.Furniture[0].FurnitureItemID != 5040001 {
		t.Fatalf("garden A after placement = %+v, want original 1003 preserved", stA.Furniture)
	}
	stB := h.engine.loadGarden(gardenB)
	if len(stB.Furniture) != 1 || stB.Furniture[0].FurnitureItemID != 5040002 {
		t.Fatalf("garden B unexpectedly changed: %+v", stB.Furniture)
	}

	visitor.sess.SetLocation(DefaultHubSceneID, gardenB)
	fidB := placeInto(gardenB)
	if fidB != 1004 {
		t.Fatalf("garden B allocated id = %d, want 1004", fidB)
	}
	stA = h.engine.loadGarden(gardenA)
	if len(stA.Furniture) != 2 || stA.Furniture[0].FurnitureID != 1003 || stA.Furniture[0].FurnitureItemID != 5040001 {
		t.Fatalf("garden A after second placement = %+v, want original 1003 preserved", stA.Furniture)
	}
	stB = h.engine.loadGarden(gardenB)
	if len(stB.Furniture) != 2 || stB.Furniture[0].FurnitureID != 1003 || stB.Furniture[0].FurnitureItemID != 5040002 {
		t.Fatalf("garden B after second placement = %+v, want original 1003 preserved", stB.Furniture)
	}
}

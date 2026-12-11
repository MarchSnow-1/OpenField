// 本文件用真实静态表与协议描述符回归跨性别时装药水的使用、持久化、1880 通知、1006 重建与到期清理
//
// This file regresses cross-gender fashion phial use, persistence, 1880 notice, 1006 rebuild, and expiry cleanup against real tables and descriptors
package game

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"testing"
	"time"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
	"openfield/internal/protocol"
)

// fashionPhialReadUntil 读取帧直到目标编号，跳过背包与登录阶段的其他通知
//
// fashionPhialReadUntil reads frames until the target ID, skipping other pack and login notices
func fashionPhialReadUntil(t *testing.T, env *inventoryTestEnv, peer *inventoryTestPeer, msgID uint32, maxFrames int) map[string]any {
	t.Helper()
	for i := 0; i < maxFrames; i++ {
		id, body := readInventoryFrame(t, env, peer)
		if id == msgID {
			return body
		}
	}
	t.Fatalf("msg %d not received within %d frames", msgID, maxFrames)
	return nil
}

// fashionPhialFirstBuff 从 player_buffs 载荷中取出第一条 GLOBAL Buff
//
// fashionPhialFirstBuff extracts the first GLOBAL buff from a player_buffs payload
func fashionPhialFirstBuff(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	systems, ok := body["player_buffs"].([]any)
	if !ok || len(systems) == 0 {
		t.Fatalf("player_buffs missing: %v", body)
	}
	system, ok := systems[0].(map[string]any)
	if !ok {
		t.Fatalf("player_buffs[0] shape invalid: %v", systems[0])
	}
	list, ok := system["buffLst"].([]any)
	if !ok || len(list) == 0 {
		t.Fatalf("buffLst missing: %v", system)
	}
	buff, ok := list[0].(map[string]any)
	if !ok {
		t.Fatalf("buffLst[0] shape invalid: %v", list[0])
	}
	return buff
}

// TestFashionPhialUsePersistsAndRestoresOnLogin 验证使用 Roseheart 后扣道具、持久化、1880 通知与重登 1006 恢复
//
// TestFashionPhialUsePersistsAndRestoresOnLogin verifies Roseheart use deducts the item, persists state, pushes 1880, and restores through 1006 after relogin
func TestFashionPhialUsePersistsAndRestoresOnLogin(t *testing.T) {
	t.Parallel()
	env := newInventoryTestEnv(t)
	const pid, itemID, wantBuffID = uint32(91001), uint32(495), uint32(491)
	env.e.loadOrCreateProfile(pid, "example")
	if _, _, err := env.e.GrantItem(pid, itemID, 1); err != nil {
		t.Fatalf("seed phial: %v", err)
	}
	peer := newInventoryTestPeer(t, env, 1, pid, DefaultHubSceneID, 1)

	before := time.Now()
	env.e.handleItemUse(peer.sess, itemUsePacket(t, env, itemID, 1, 0))
	useRsp := fashionPhialReadUntil(t, env, peer, 1960, 8)
	if useRsp["status"] != "StatusCode_OK" {
		t.Fatalf("1960 status = %v", useRsp["status"])
	}
	notice := fashionPhialReadUntil(t, env, peer, 1880, 8)
	buff := fashionPhialFirstBuff(t, notice)
	if got := fashionPhialInt64(t, buff["buffId"]); got != int64(wantBuffID) {
		t.Fatalf("1880 buffId = %d, want %d", got, wantBuffID)
	}
	endTime := fashionPhialInt64(t, buff["endTime"])
	if got, min := endTime-before.Unix(), int64((15*24*time.Hour)/time.Second); got < min {
		t.Fatalf("1880 endTime remaining = %d, want >= %d", got, min)
	}
	if endTime >= 1_000_000_000_000 {
		t.Fatalf("1880 endTime = %d, want 10-digit Unix seconds (milliseconds overflow client DateTime)", endTime)
	}
	if got := inventoryBalance(t, env, pid, itemID); got != 0 {
		t.Fatalf("phial balance after use = %d, want 0", got)
	}
	charSex := env.e.characterSex(DefaultStarterCharID)
	opposite := charSex%2 + 1
	activePreset := map[string]any{
		"presetIndex": uint32(0),
		"clothes":     testFashionItemBySexType(t, env.tables, opposite, 2),
		"hair":        testFashionItemBySexType(t, env.tables, opposite, 1),
	}
	if !env.e.fashionPresetAllowed(pid, DefaultStarterCharID, activePreset, time.Now()) {
		t.Fatal("cross-gender preset must be allowed while the phial is active")
	}
	scenePlayer := env.e.buildLiveScenePlayer(peer.sess)
	globalBuffIDs, ok := scenePlayer["globalBuffIds"].([]uint32)
	if !ok || !testHasUint32(globalBuffIDs, wantBuffID) || !testHasUint32(globalBuffIDs, crossGenderSceneBaseBuffID) {
		t.Fatalf("1016 globalBuffIds = %v, want base %d and phial %d", scenePlayer["globalBuffIds"], crossGenderSceneBaseBuffID, wantBuffID)
	}

	raw, err := env.st.GetArchiveKV(context.Background(), pid, fashionPhialNamespace, fashionPhialKey)
	if err != nil || raw == "" {
		t.Fatalf("persisted phial state missing: %q err=%v", raw, err)
	}
	var state fashionPhialState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatalf("decode persisted phial state: %v", err)
	}
	if len(state.Buffs) != 1 || state.Buffs[0].BuffID != wantBuffID || state.Buffs[0].ExpiresAt == 0 {
		t.Fatalf("persisted phial state = %+v", state.Buffs)
	}
	if state.Buffs[0].TargetSex != gamedata.FashionSexMale {
		t.Fatalf("persisted target sex = %d, want %d", state.Buffs[0].TargetSex, gamedata.FashionSexMale)
	}

	env.e.Close()
	relogin := &inventoryTestEnv{reg: env.reg, tables: env.tables, st: env.st}
	relogin.e = NewTestEngine(t, testConfig(t), relogin.reg, nil, relogin.st)
	relogin.e.SetTables(relogin.tables)
	peer2 := newInventoryTestPeer(t, relogin, 2, pid, DefaultHubSceneID, 1)
	relogin.e.handlePlayerMainData(peer2.sess, netx.Packet{Head: protocol.PacketHead{MsgID: 1005, PacketID: 1}})
	mainData := fashionPhialReadUntil(t, relogin, peer2, 1006, 40)
	buff = fashionPhialFirstBuff(t, mainData)
	if got := fashionPhialInt64(t, buff["buffId"]); got != int64(wantBuffID) {
		t.Fatalf("1006 buffId after relogin = %d, want %d", got, wantBuffID)
	}
	if endTime := fashionPhialInt64(t, buff["endTime"]); endTime <= time.Now().Unix() || endTime >= 1_000_000_000_000 {
		t.Fatalf("1006 endTime = %d, want future 10-digit Unix seconds", endTime)
	}
}

// TestFashionPhialLegacyBuffIDMigratesOnLoad 验证旧存档中的 ItemID 伪 Buff 会在加载时改写为真实 GlobalBuff
//
// TestFashionPhialLegacyBuffIDMigratesOnLoad verifies legacy saves that stored the ItemID as buffId are rewritten to the real GlobalBuff on load
func TestFashionPhialLegacyBuffIDMigratesOnLoad(t *testing.T) {
	t.Parallel()
	env := newInventoryTestEnv(t)
	const pid, itemID = uint32(91003), uint32(495)
	env.e.loadOrCreateProfile(pid, "example")
	raw, _ := json.Marshal(fashionPhialState{Buffs: []FashionPhialBuff{{
		ItemID: itemID, BuffID: itemID, TargetSex: gamedata.FashionSexMale, ExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
	}}})
	if err := env.st.SetArchiveKV(context.Background(), pid, fashionPhialNamespace, fashionPhialKey, string(raw)); err != nil {
		t.Fatalf("seed legacy phial state: %v", err)
	}

	buffs := env.e.loadFashionPhialBuffs(pid)
	if len(buffs) != 1 || buffs[0].BuffID != 491 {
		t.Fatalf("loaded legacy buffs = %+v, want one buff with real GlobalBuff 491", buffs)
	}
	if buffs[0].TargetSex != gamedata.FashionSexMale {
		t.Fatalf("loaded legacy target sex = %d, want %d", buffs[0].TargetSex, gamedata.FashionSexMale)
	}
}

// fashionPhialInt64 兼容 protojson 对 32/64 位整数采用数值或字符串的两种表示
//
// fashionPhialInt64 accepts both numeric and string representations that protojson uses for 32-bit and 64-bit integers
func fashionPhialInt64(t *testing.T, value any) int64 {
	t.Helper()
	switch v := value.(type) {
	case float64:
		return int64(v)
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			t.Fatalf("parse int %q: %v", v, err)
		}
		return n
	default:
		t.Fatalf("unexpected integer type %T", value)
		return 0
	}
}

// TestFashionPhialExpiryRestoresDefaultOutfit 验证到期后清除药水并把异性服装与发型恢复为角色默认值
//
// TestFashionPhialExpiryRestoresDefaultOutfit verifies expiry removes the buff and restores opposite-gender clothes and hair to character defaults
func TestFashionPhialExpiryRestoresDefaultOutfit(t *testing.T) {
	t.Parallel()
	env := newInventoryTestEnv(t)
	const pid, itemID = uint32(91002), uint32(495)
	env.e.loadOrCreateProfile(pid, "example")
	charSex := env.e.characterSex(DefaultStarterCharID)
	if charSex == 0 {
		t.Fatal("starter character sex missing from static tables")
	}
	opposite := charSex%2 + 1
	maleClothes := testFashionItemBySexType(t, env.tables, opposite, 2)
	maleHair := testFashionItemBySexType(t, env.tables, opposite, 1)

	env.e.invMu.Lock()
	roster := env.e.loadCharacters(pid)
	ch := roster[DefaultStarterCharID]
	ch.OutfitPresets[0]["clothes"] = maleClothes
	ch.OutfitPresets[0]["hair"] = maleHair
	roster[DefaultStarterCharID] = ch
	if err := env.e.saveCharacters(pid, roster); err != nil {
		env.e.invMu.Unlock()
		t.Fatalf("seed cross-gender outfit: %v", err)
	}
	env.e.invMu.Unlock()

	if env.e.fashionPresetAllowed(pid, DefaultStarterCharID, ch.OutfitPresets[0], time.Now()) {
		t.Fatal("cross-gender preset must be rejected while no phial is active")
	}
	raw, _ := json.Marshal(fashionPhialState{Buffs: []FashionPhialBuff{{
		ItemID: itemID, BuffID: 491, TargetSex: charSex%2 + 1, ExpiresAt: time.Now().Add(-time.Minute).UnixMilli(),
	}}})
	if err := env.st.SetArchiveKV(context.Background(), pid, fashionPhialNamespace, fashionPhialKey, string(raw)); err != nil {
		t.Fatalf("seed expired phial state: %v", err)
	}
	// 清空内存缓存模拟重启后从存档首次加载，验证过期状态确实由落盘数据驱动
	//
	// Drop the in-memory cache to simulate a restart's first load from storage, proving expiry is driven by persisted state
	env.e.fashionPhialMu.Lock()
	delete(env.e.fashionPhials, pid)
	env.e.fashionPhialMu.Unlock()

	if !env.e.pruneExpiredFashionPhialsFor(pid, time.Now()) {
		t.Fatal("expired phial must be pruned")
	}
	roster = env.e.loadCharacters(pid)
	preset := roster[DefaultStarterCharID].OutfitPresets[0]
	if got := readUint32Field(preset, "clothes"); got == maleClothes {
		t.Fatalf("opposite-gender clothes %d survived expiry", got)
	}
	if got := readUint32Field(preset, "hair"); got == maleHair {
		t.Fatalf("opposite-gender hair %d survived expiry", got)
	}
	if got := env.e.activeFashionPhialBuffs(pid, time.Now()); len(got) != 0 {
		t.Fatalf("active phials after expiry = %+v", got)
	}
	if got := env.e.buildPlayerBuffsProto(pid, time.Now()); len(got) != 1 {
		t.Fatalf("player_buffs after expiry = %+v", got)
	} else if _, present := got[0]["buffLst"]; present {
		t.Fatalf("expired player_buffs still carries buffLst: %+v", got)
	}
}

// TestFashionPhialDirectionRestrictsPreset 验证相反方向的药水不会放行异性时装
//
// TestFashionPhialDirectionRestrictsPreset verifies a phial for the opposite direction does not permit cross-gender fashion
func TestFashionPhialDirectionRestrictsPreset(t *testing.T) {
	t.Parallel()
	env := newInventoryTestEnv(t)
	const pid = uint32(91003)
	env.e.loadOrCreateProfile(pid, "example")
	charSex := env.e.characterSex(DefaultStarterCharID)
	if charSex == 0 {
		t.Fatal("starter character sex missing from static tables")
	}
	opposite := charSex%2 + 1
	oppositeSex := int32(opposite)
	wrongItemID := uint32(495)
	if charSex == 2 {
		wrongItemID = 485
	}
	if _, ok, err := env.e.activateFashionPhial(pid, wrongItemID, 1, time.Now()); !ok || err != nil {
		t.Fatalf("activate direction fixture: ok=%v err=%v", ok, err)
	}
	preset := map[string]any{
		"presetIndex": uint32(0),
		"clothes":     testFashionItemBySexType(t, env.tables, oppositeSex, 2),
		"hair":        testFashionItemBySexType(t, env.tables, oppositeSex, 1),
	}
	if env.e.fashionPresetAllowed(pid, DefaultStarterCharID, preset, time.Now()) {
		t.Fatalf("phial targeting sex %d must not allow outfit sex %d", charSex, oppositeSex)
	}
}

// testFashionItemBySexType 从真实时装表里按性别与类型取一个道具编号，供跨性别预设断言使用
//
// testFashionItemBySexType picks one item ID by sex and type from the real fashion table for cross-gender preset assertions
func testFashionItemBySexType(t *testing.T, tables *gamedata.Tables, sex, fashionType int32) uint32 {
	t.Helper()
	ids := make([]uint32, 0, len(tables.Fashions))
	for id := range tables.Fashions {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		def := tables.Fashions[id]
		if def.SexType == sex && def.FashionType == fashionType && def.ItemID != 0 {
			return def.ItemID
		}
	}
	t.Fatalf("no fashion item for sex=%d type=%d", sex, fashionType)
	return 0
}

// testHasUint32 判断切片中是否包含目标值
//
// testHasUint32 reports whether the slice contains the target value
func testHasUint32(values []uint32, target uint32) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// 本文件对纪念章 MASTER 付费解锁商店购买后的刷新通知与持久化字段做回归测试
// 购买成功时服务端必须推送 2128 CharacterBpBuyNotice，并将角色 isUnlockPayment 与 progression 的 CharAchievePaid 同步持久化
// 1480 角色纪念章列表随后应读到同一份付费解锁状态
//
// This file regression-tests the refresh notice and persisted fields for memorial MASTER paid unlock shop purchases
// A successful purchase must push 2128 CharacterBpBuyNotice and persist both the character's isUnlockPayment and the progression CharAchievePaid
// The 1480 character achievement list must then read the same paid unlock state
package game_test

import (
	"encoding/json"
	"strconv"
	"testing"

	"openfield/internal/game"
	"openfield/internal/gamedata"
)

// TestShopBuyMemorialMasterUnlockPushesCharacterBpBuyNotice 验证 MASTER 解锁购买成功后推送 2128 并持久化解锁字段
//
// TestShopBuyMemorialMasterUnlockPushesCharacterBpBuyNotice verifies that a successful MASTER unlock purchase pushes 2128 and persists the unlock field
func TestShopBuyMemorialMasterUnlockPushesCharacterBpBuyNotice(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)

	const exampleShopID = uint32(1101001)
	const examplePoolID = uint32(990202)
	shop := tables.Shops[400]
	shop.ID = exampleShopID
	shop.GridID = exampleShopID
	shop.ShopType = 7
	tables.Shops[exampleShopID] = shop
	tables.ShopGrids[exampleShopID] = []gamedata.ShopGridDef{{
		GridID: 1, Index: 1, ShopPoolID: examplePoolID, BuyMaxCount: 1,
	}}
	tables.ShopPools[examplePoolID] = []gamedata.ShopPoolItemDef{{
		ItemID: 0, ItemNum: 0, Index: 1, CurrencyID: 102, Price: 5,
	}}

	pid := uint32(3101)
	c := seedGachaShopPlayer(t, reg, e, st, pid)
	seedGachaShopBalance(t, e, pid, 102, 10)
	c.drain()

	e.OnPacket(c.sess, c.packet(1677, map[string]any{
		"shopId": exampleShopID, "gridId": uint32(1), "buyTimes": 1,
	}))

	var buyFrame, noticeFrame mpFrame
	foundBuy, foundNotice := false, false
	for i := 0; i < 8; i++ {
		frame := c.readFrame()
		switch frame.msgID {
		case 1678:
			buyFrame, foundBuy = frame, true
		case 2128:
			noticeFrame, foundNotice = frame, true
		}
		if foundBuy && foundNotice {
			break
		}
	}
	if !foundBuy {
		t.Fatal("missing 1678 purchase response")
	}
	if statusOf(buyFrame) != "StatusCode_OK" {
		t.Fatalf("1678 status = %q, want StatusCode_OK", statusOf(buyFrame))
	}
	if !foundNotice {
		t.Fatal("missing 2128 CharacterBpBuyNotice after MASTER unlock purchase")
	}
	if statusOf(noticeFrame) != "StatusCode_OK" {
		t.Fatalf("2128 status = %q, want StatusCode_OK", statusOf(noticeFrame))
	}
	charID, ok := noticeFrame.body["characterId"].(float64)
	if !ok || uint32(charID) != game.DefaultStarterCharID {
		t.Fatalf("2128 characterId = %v, want %d", noticeFrame.body["characterId"], game.DefaultStarterCharID)
	}

	raw, err := st.GetArchiveKV(t.Context(), pid, "characters", "roster_json")
	if err != nil {
		t.Fatalf("read roster: %v", err)
	}
	var roster []map[string]any
	if err := json.Unmarshal([]byte(raw), &roster); err != nil {
		t.Fatalf("decode roster: %v", err)
	}
	found := false
	for _, ch := range roster {
		if id, _ := ch["character_id"].(float64); uint32(id) == game.DefaultStarterCharID {
			if v, _ := ch["is_unlock_payment"].(bool); v {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("character %d isUnlockPayment not persisted after purchase: %s", game.DefaultStarterCharID, raw)
	}

	// 购买成功后 progression 账本须同步付费标记，避免 1480 仍读旧账本返回未解锁
	// The progression ledger must receive the paid flag so 1480 cannot read a stale ledger and report locked
	progRaw, err := st.GetArchiveKV(t.Context(), pid, "progression", "state_json")
	if err != nil {
		t.Fatalf("read progression: %v", err)
	}
	var progState map[string]any
	if err := json.Unmarshal([]byte(progRaw), &progState); err != nil {
		t.Fatalf("decode progression: %v", err)
	}
	key := strconv.FormatUint(uint64(game.DefaultStarterCharID), 10)
	if paid, ok := progState["char_achieve_paid"].(map[string]any); !ok || paid[key] != true {
		t.Fatalf("CharAchievePaid[%s] not persisted after purchase: %s", key, progRaw)
	}

	e.OnPacket(c.sess, c.packet(1479, map[string]any{"characterId": game.DefaultStarterCharID}))
	achieveRsp := c.readUntil(1480)
	if statusOf(achieveRsp) != "StatusCode_OK" {
		t.Fatalf("1480 status = %q, want StatusCode_OK", statusOf(achieveRsp))
	}
	if unlocked, _ := achieveRsp.body["isUnlockedPayment"].(bool); !unlocked {
		t.Fatalf("1480 isUnlockedPayment = %v, want true after MASTER unlock purchase", achieveRsp.body["isUnlockedPayment"])
	}
}

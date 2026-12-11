// 本文件验证海报与角色卡抽卡附加奖励按 GlobalConfig 品质档位发放，缺表或非法值时回退默认值
// This file verifies that poster and character gacha bonuses follow the quality tiers in GlobalConfig and fall back when the table is missing or malformed
package game

import (
	"context"
	"path/filepath"
	"testing"

	"openfield/internal/gamedata"
	"openfield/internal/store"
)

// gachaBonusTestEngine 建立带临时 SQLite 与独立静态表的引擎，避免测试写入污染共享表
// gachaBonusTestEngine builds an engine on a temporary SQLite database with private tables so test writes do not pollute shared tables
func gachaBonusTestEngine(t *testing.T) (*Engine, *gamedata.Tables, store.Store) {
	t.Helper()
	tables := freshClientTables(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := NewTestEngine(t, testConfig(t), nil, nil, st)
	e.SetTables(tables)
	return e, tables, st
}

// gachaBonusSeedPlayer 创建用于发放奖励的 example 玩家档案
// gachaBonusSeedPlayer creates an example player profile used for reward grants
func gachaBonusSeedPlayer(t *testing.T, st store.Store, pid uint32) {
	t.Helper()
	if err := st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1, SceneID: DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save player: %v", err)
	}
}

// gachaBonusPosterItemID 找到静态表中编号最小的海报道具，用于触发海报附加奖励分支
// gachaBonusPosterItemID finds the smallest poster item ID in the tables to trigger the poster bonus branch
func gachaBonusPosterItemID(t *testing.T, tables *gamedata.Tables) uint32 {
	t.Helper()
	found := uint32(0)
	for id := range tables.Items {
		if tables.ItemTagForID(id) == "EBagItemTag_Poster" && (found == 0 || id < found) {
			found = id
		}
	}
	if found == 0 {
		t.Skip("no poster item in loaded tables")
	}
	return found
}

// gachaBonusCharacterItemID 找到编号最小的角色模板与其道具编号，用于触发角色卡附加奖励分支
// gachaBonusCharacterItemID finds the smallest character template ID and its item ID to trigger the card bonus branch
func gachaBonusCharacterItemID(t *testing.T, tables *gamedata.Tables) (uint32, uint32) {
	t.Helper()
	foundID, foundItem := uint32(0), uint32(0)
	for id, def := range tables.Characters {
		if def.ItemID != 0 && tables.ItemTagForID(def.ItemID) == "EBagItemTag_Card" && (foundID == 0 || id < foundID) {
			foundID, foundItem = id, def.ItemID
		}
	}
	if foundID == 0 {
		t.Skip("no character item in loaded tables")
	}
	return foundID, foundItem
}

// gachaBonusExtra 读取指定 extras 条目的道具编号与数量字符串
// gachaBonusExtra reads the item ID and count string of one extras entry
func gachaBonusExtra(t *testing.T, result map[string]any, index int, wantID uint32, wantCount string) {
	t.Helper()
	extras, ok := result["extras"].([]map[string]any)
	if !ok || len(extras) <= index {
		t.Fatalf("extras = %v, want at least %d entries", result["extras"], index+1)
	}
	if got := extras[index]["itemId"]; got != wantID {
		t.Fatalf("extras[%d].itemId = %v, want %d", index, got, wantID)
	}
	base, ok := extras[index]["baseItem"].(map[string]any)
	if !ok {
		t.Fatalf("extras[%d].baseItem = %v, want map", index, extras[index]["baseItem"])
	}
	if got := base["num"]; got != wantCount {
		t.Fatalf("extras[%d].num = %v, want %s", index, got, wantCount)
	}
}

// gachaBonusAssertGrant 确认附加奖励真实入包，与回包extras保持一致
// gachaBonusAssertGrant confirms that the bonus reaches inventory and matches the response extras
func gachaBonusAssertGrant(t *testing.T, e *Engine, pid, itemID uint32, want int64) {
	t.Helper()
	if got := e.loadInventory(pid)[itemID]; got != want {
		t.Fatalf("inventory item %d = %d, want %d", itemID, got, want)
	}
}

func TestGachaPosterBonusFollowsGlobalConfig(t *testing.T) {
	t.Parallel()
	t.Run("configured quality", func(t *testing.T) {
		e, tables, _ := gachaBonusTestEngine(t)
		posterID := gachaBonusPosterItemID(t, tables)
		pid := uint32(4101)
		gachaBonusSeedPlayer(t, e.store, pid)
		topKey := gachaRewardKey(gachaPosterRewardKeyPrefix, gachaTopQuality)
		midKey := gachaRewardKey(gachaPosterRewardKeyPrefix, 3)
		tables.GlobalConfig[topKey] = "999:7"
		tables.GlobalConfig[midKey] = "998:6"

		top := e.grantAndBuildGachaResult(pid, 4001, posterID, gachaTopQuality, 1)
		gachaBonusExtra(t, top, 0, 999, "7")
		gachaBonusExtra(t, top, 1, 107, "500")
		gachaBonusAssertGrant(t, e, pid, 999, 7)

		mid := e.grantAndBuildGachaResult(pid, 4001, posterID, 3, 2)
		gachaBonusExtra(t, mid, 0, 998, "6")
		gachaBonusExtra(t, mid, 1, 107, "50")
		gachaBonusAssertGrant(t, e, pid, 998, 6)
	})

	t.Run("missing key falls back", func(t *testing.T) {
		e, tables, _ := gachaBonusTestEngine(t)
		posterID := gachaBonusPosterItemID(t, tables)
		pid := uint32(4102)
		gachaBonusSeedPlayer(t, e.store, pid)
		delete(tables.GlobalConfig, gachaRewardKey(gachaPosterRewardKeyPrefix, gachaTopQuality))
		delete(tables.GlobalConfig, gachaRewardKey(gachaPosterRewardKeyPrefix, 3))

		top := e.grantAndBuildGachaResult(pid, 4001, posterID, gachaTopQuality, 1)
		gachaBonusExtra(t, top, 0, 111, "20")
		gachaBonusExtra(t, top, 1, 107, "500")
		mid := e.grantAndBuildGachaResult(pid, 4001, posterID, 3, 2)
		gachaBonusExtra(t, mid, 0, 112, "15")
		gachaBonusExtra(t, mid, 1, 107, "50")
	})

	t.Run("malformed value falls back", func(t *testing.T) {
		e, tables, _ := gachaBonusTestEngine(t)
		posterID := gachaBonusPosterItemID(t, tables)
		pid := uint32(4103)
		gachaBonusSeedPlayer(t, e.store, pid)
		key := gachaRewardKey(gachaPosterRewardKeyPrefix, gachaTopQuality)
		tables.GlobalConfig[key] = "999:not-a-number"

		result := e.grantAndBuildGachaResult(pid, 4001, posterID, gachaTopQuality, 1)
		gachaBonusExtra(t, result, 0, 111, "20")
		gachaBonusExtra(t, result, 1, 107, "500")
	})
}

func TestGachaCharacterBonusFollowsGlobalConfig(t *testing.T) {
	t.Parallel()
	t.Run("quality tier", func(t *testing.T) {
		e, tables, _ := gachaBonusTestEngine(t)
		_, cardID := gachaBonusCharacterItemID(t, tables)
		pid := uint32(4201)
		gachaBonusSeedPlayer(t, e.store, pid)
		tables.GlobalConfig[gachaRewardKey(gachaCharacterRewardKeyPrefix, 3)] = "997:5"
		tables.GlobalConfig[gachaRewardKey(gachaCharacterRewardKeyPrefix, gachaTopQuality)] = "996:9"

		result := e.grantAndBuildGachaResult(pid, 4002, cardID, 3, 1)
		gachaBonusExtra(t, result, 0, 997, "5")
		gachaBonusExtra(t, result, 1, 107, "500")
		gachaBonusAssertGrant(t, e, pid, 997, 5)

		top := e.grantAndBuildGachaResult(pid, 4002, cardID, gachaTopQuality, 2)
		gachaBonusExtra(t, top, 0, 996, "9")
		gachaBonusAssertGrant(t, e, pid, 996, 9)
	})

	t.Run("full star tier", func(t *testing.T) {
		e, tables, _ := gachaBonusTestEngine(t)
		charID, cardID := gachaBonusCharacterItemID(t, tables)
		pid := uint32(4202)
		gachaBonusSeedPlayer(t, e.store, pid)
		_, maxStar := e.charStarCost(charID, 1)
		if maxStar == 0 {
			t.Fatal("character star table returned no maximum")
		}
		if err := e.saveCharacters(pid, map[uint32]CharacterState{
			charID: {CharacterID: charID, Level: 1, Star: maxStar},
		}); err != nil {
			t.Fatalf("seed full star character: %v", err)
		}
		tables.GlobalConfig[gachaRewardKey(gachaFullStarCharacterRewardKeyPrefix, 3)] = "995:8"
		tables.GlobalConfig[gachaRewardKey(gachaFullStarCharacterRewardKeyPrefix, gachaTopQuality)] = "994:11"
		tables.GlobalConfig[gachaRewardKey(gachaCharacterRewardKeyPrefix, 3)] = "997:99"

		result := e.grantAndBuildGachaResult(pid, 4002, cardID, 3, 1)
		gachaBonusExtra(t, result, 0, 995, "8")
		gachaBonusAssertGrant(t, e, pid, 995, 8)
		top := e.grantAndBuildGachaResult(pid, 4002, cardID, gachaTopQuality, 2)
		gachaBonusExtra(t, top, 0, 994, "11")
	})

	t.Run("missing key falls back", func(t *testing.T) {
		e, tables, _ := gachaBonusTestEngine(t)
		_, cardID := gachaBonusCharacterItemID(t, tables)
		pid := uint32(4203)
		gachaBonusSeedPlayer(t, e.store, pid)
		delete(tables.GlobalConfig, gachaRewardKey(gachaCharacterRewardKeyPrefix, 3))
		delete(tables.GlobalConfig, gachaRewardKey(gachaFullStarCharacterRewardKeyPrefix, 3))

		result := e.grantAndBuildGachaResult(pid, 4002, cardID, 3, 1)
		gachaBonusExtra(t, result, 0, 111, "3")
		gachaBonusExtra(t, result, 1, 107, "500")
	})

	t.Run("non-digit quality clamps to configured top tier", func(t *testing.T) {
		e, tables, _ := gachaBonusTestEngine(t)
		posterID := gachaBonusPosterItemID(t, tables)
		pid := uint32(4204)
		gachaBonusSeedPlayer(t, e.store, pid)
		tables.GlobalConfig[gachaRewardKey(gachaPosterRewardKeyPrefix, gachaTopQuality)] = "999:7"

		result := e.grantAndBuildGachaResult(pid, 4001, posterID, 9, 1)
		gachaBonusExtra(t, result, 0, 999, "7")
	})
}

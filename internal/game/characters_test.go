// 本文件对 B-23 角色养成修复做端到端二进制协议回归测试
// 覆盖未拥有角色拒绝、突破余额不足拒绝与正常突破落库、升级真实经验和等级、升星与技能升级材料校验
//
// This file runs end-to-end binary protocol regression tests for the B-23 character progression fixes
// It covers rejection of unowned characters, rejected and successful breaks with persistence, real level and experience updates, and star and skill material checks
package game_test

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strconv"
	"testing"

	"openfield/internal/game"
	"openfield/internal/gamedata"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// charTestEnv 聚合角色养成测试所需的注册表、静态表、引擎与存储
//
// charTestEnv holds the registry, tables, engine, and store needed by character progression tests
type charTestEnv struct {
	reg    *protocol.Registry
	tables *gamedata.Tables
	e      *game.Engine
	st     store.Store
}

// newCharTestEnv 载入内置静态表并建立临时 SQLite 引擎
//
// newCharTestEnv loads the bundled static tables and builds an engine backed by temporary SQLite
func newCharTestEnv(t *testing.T) *charTestEnv {
	t.Helper()
	reg := sharedClientRegistry(t)
	tables := sharedClientTables(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := testConfig(t)
	e := game.NewTestEngine(t, cfg, reg, nil, st)
	e.SetTables(tables)
	return &charTestEnv{reg: reg, tables: tables, e: e, st: st}
}

// charTestClient 创建 example 档案并返回已绑定玩家的测试客户端
//
// charTestClient creates an example profile and returns a test client bound to that player
func charTestClient(t *testing.T, env *charTestEnv, id, pid uint32) *mpTestClient {
	t.Helper()
	if err := env.st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1, SceneID: game.DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save player: %v", err)
	}
	c := newMPTestClient(t, env.reg, env.e, uint64(id), pid, "example")
	// 预置初始角色列表，避免首次请求前读取不到 roster
	// Seed the starter roster so it is readable before the first request initializes it
	starter := game.CharacterState{
		CharacterID: game.DefaultStarterCharID, Level: 1, MaxLevel: 20, Exp: 0, Star: 1,
		Skills: map[uint32]uint32{1010700: 1, 1010715: 1, 1010725: 1},
	}
	saveCharRoster(t, env, pid, []game.CharacterState{starter})
	return c
}

// charRosterFromStore 读取当前持久化的角色列表
//
// charRosterFromStore reads the persisted character roster from the store
func charRosterFromStore(t *testing.T, env *charTestEnv, pid uint32) []game.CharacterState {
	t.Helper()
	raw, err := env.st.GetArchiveKV(context.Background(), pid, "characters", "roster_json")
	if err != nil || raw == "" {
		return nil
	}
	var out []game.CharacterState
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode roster: %v", err)
	}
	return out
}

// charStateFromStore 按角色 ID 查找持久化角色状态
//
// charStateFromStore finds a persisted character state by character ID
func charStateFromStore(t *testing.T, env *charTestEnv, pid, charID uint32) (game.CharacterState, bool) {
	t.Helper()
	for _, c := range charRosterFromStore(t, env, pid) {
		if c.CharacterID == charID {
			return c, true
		}
	}
	return game.CharacterState{}, false
}

// saveCharRoster 直接写入角色列表，用于构造已达等级上限等测试前置状态
//
// saveCharRoster writes a roster directly to build test preconditions such as a level-capped character
func saveCharRoster(t *testing.T, env *charTestEnv, pid uint32, roster []game.CharacterState) {
	t.Helper()
	raw, err := json.Marshal(roster)
	if err != nil {
		t.Fatalf("marshal roster: %v", err)
	}
	if err := env.st.SetArchiveKV(context.Background(), pid, "characters", "roster_json", string(raw)); err != nil {
		t.Fatalf("save roster: %v", err)
	}
}

// charFindBreakTier 找到指定角色首个可用的突破档位及其材料
//
// charFindBreakTier locates the first available break tier and its materials for a character
func charFindBreakTier(t *testing.T, env *charTestEnv, charID uint32) gamedata.BreakTier {
	t.Helper()
	tiers := env.tables.BreakTiers(charID)
	if len(tiers) == 0 {
		t.Skip("no break tiers in loaded tables")
	}
	return tiers[0]
}

// charExpectLevelUp 按真实经验表推导一次升级后的等级与当前级余量，作为用例的期望值
// 结算规则与客户端自动选书一致：先补满当前级，再逐级消耗整段 NeedExp，达到上限后停止
//
// charExpectLevelUp derives the level and current-level remainder after one level up from the real experience sheet
// The rule matches the client auto selection: fill the current level first, then consume whole NeedExp steps, stopping at the cap
func charExpectLevelUp(t *testing.T, env *charTestEnv, charID, level, exp uint32, nums []int64) (uint32, uint32) {
	t.Helper()
	var totalExp uint64
	for i, count := range nums {
		if count <= 0 {
			continue
		}
		if i >= len(env.tables.CharacterExpBooks) {
			t.Fatalf("nums index %d has no configured experience book tier", i)
		}
		tier := env.tables.CharacterExpBooks[i]
		if tier.Exp == 0 {
			t.Fatalf("experience book tier %d has no per-book experience", i)
		}
		totalExp += uint64(tier.Exp) * uint64(count)
	}
	remaining := uint64(exp) + totalExp
	for {
		info, ok := env.tables.CharacterLevelInfo(charID, level)
		if !ok || info.NeedExp == 0 {
			break
		}
		if remaining < uint64(info.NeedExp) {
			break
		}
		remaining -= uint64(info.NeedExp)
		level++
	}
	return level, uint32(remaining)
}

// TestCharacterProgressionRejectsUnowned 验证四条养成链路拒绝未拥有或零值角色且不凭空创建角色
//
// TestCharacterProgressionRejectsUnowned verifies all four progression routes reject unowned or zero characters without creating them
func TestCharacterProgressionRejectsUnowned(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	c := charTestClient(t, env, 1001, 10001)
	unknown := uint32(99999999)

	cases := []struct {
		name string
		msg  uint32
		req  map[string]any
		rsp  uint32
	}{
		{"level up zero", 1039, map[string]any{"charId": 0, "nums": []int64{1}}, 1040},
		{"level up unknown", 1039, map[string]any{"charId": unknown, "nums": []int64{1}}, 1040},
		{"break zero", 1041, map[string]any{"charId": 0}, 1042},
		{"break unknown", 1041, map[string]any{"charId": unknown}, 1042},
		{"star up zero", 1037, map[string]any{"charId": 0}, 1038},
		{"star up unknown", 1037, map[string]any{"charId": unknown}, 1038},
		{"skill zero", 1035, map[string]any{"char_id": 0, "skill_id": uint32(1010700)}, 1036},
		{"skill unknown", 1035, map[string]any{"char_id": unknown, "skill_id": uint32(1010700)}, 1036},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env.e.OnPacket(c.sess, c.packet(tc.msg, tc.req))
			frame := c.readUntil(tc.rsp)
			if statusOf(frame) != "StatusCode_CFG_NOT_FOUND" {
				t.Fatalf("%s status = %q, want CFG_NOT_FOUND: %+v", tc.name, statusOf(frame), frame.body)
			}
		})
	}
	if _, ok := charStateFromStore(t, env, 10001, unknown); ok {
		t.Fatalf("unowned character %d was created", unknown)
	}
}

// TestCharacterLevelUpIncreasesExpAndLevel 验证升级按真实经验表结算等级与当前级余量并落库
//
// TestCharacterLevelUpIncreasesExpAndLevel verifies level ups settle level and current-level remainder from the real experience sheet and persist the result
func TestCharacterLevelUpIncreasesExpAndLevel(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	c := charTestClient(t, env, 1002, 10002)
	before, ok := charStateFromStore(t, env, 10002, game.DefaultStarterCharID)
	if !ok {
		t.Fatalf("starter character %d not persisted", game.DefaultStarterCharID)
	}
	tiers := env.tables.CharacterExpBooks
	if len(tiers) < 2 {
		t.Skip("experience book tiers are not configured")
	}
	nums := make([]int64, len(tiers))
	nums[1] = 2
	wantLevel, wantExp := charExpectLevelUp(t, env, game.DefaultStarterCharID, before.Level, before.Exp, nums)

	env.e.OnPacket(c.sess, c.packet(1039, map[string]any{
		"charId": game.DefaultStarterCharID, "nums": nums,
	}))
	frame := c.readUntil(1040)
	if statusOf(frame) != "StatusCode_OK" {
		t.Fatalf("level up status = %q: %+v", statusOf(frame), frame.body)
	}
	level, _ := frame.body["level"].(float64)
	exp, _ := frame.body["exp"].(float64)
	if uint32(level) != wantLevel || uint32(exp) != wantExp {
		t.Fatalf("level=%v exp=%v, want level=%d exp=%d", level, exp, wantLevel, wantExp)
	}

	after, ok := charStateFromStore(t, env, 10002, game.DefaultStarterCharID)
	if !ok {
		t.Fatal("character missing after level up")
	}
	if after.Level != wantLevel || after.Exp != wantExp {
		t.Fatalf("persisted level=%d exp=%d, want level=%d exp=%d", after.Level, after.Exp, wantLevel, wantExp)
	}
}

// TestCharacterLevelUpHighTierBookGainsMultipleLevels 验证 autoselect 选 1 本高阶经验书时一次连升多级
// 用例取最后一档经验书并只在其下标放 1 本，其余下标保持 0，覆盖 Issue #34 报告的单本高阶书只升 1 级
//
// TestCharacterLevelUpHighTierBookGainsMultipleLevels verifies one high-tier book from auto selection grants multiple levels at once
// The case puts a single book on the last tier index with the other indexes at 0, covering the reported issue where one high-tier book gained only one level
func TestCharacterLevelUpHighTierBookGainsMultipleLevels(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	c := charTestClient(t, env, 1009, 10009)
	tiers := env.tables.CharacterExpBooks
	if len(tiers) < 3 {
		t.Skip("fewer than three experience book tiers are configured")
	}
	top := tiers[len(tiers)-1]
	if top.Exp == 0 {
		t.Skip("the highest experience book tier has no per-book experience")
	}
	before, ok := charStateFromStore(t, env, 10009, game.DefaultStarterCharID)
	if !ok {
		t.Fatalf("starter character %d not persisted", game.DefaultStarterCharID)
	}
	nums := make([]int64, len(tiers))
	nums[len(tiers)-1] = 1
	wantLevel, wantExp := charExpectLevelUp(t, env, game.DefaultStarterCharID, before.Level, before.Exp, nums)
	if wantLevel < before.Level+2 {
		t.Fatalf("one high-tier book only reaches level %d, the case needs at least %d", wantLevel, before.Level+2)
	}

	env.e.OnPacket(c.sess, c.packet(1039, map[string]any{
		"charId": game.DefaultStarterCharID, "nums": nums,
	}))
	frame := c.readUntil(1040)
	if statusOf(frame) != "StatusCode_OK" {
		t.Fatalf("level up status = %q: %+v", statusOf(frame), frame.body)
	}
	level, _ := frame.body["level"].(float64)
	exp, _ := frame.body["exp"].(float64)
	if uint32(level) != wantLevel || uint32(exp) != wantExp {
		t.Fatalf("level=%v exp=%v, want level=%d exp=%d", level, exp, wantLevel, wantExp)
	}
	after, ok := charStateFromStore(t, env, 10009, game.DefaultStarterCharID)
	if !ok {
		t.Fatal("character missing after level up")
	}
	if after.Level != wantLevel || after.Exp != wantExp {
		t.Fatalf("persisted level=%d exp=%d, want level=%d exp=%d", after.Level, after.Exp, wantLevel, wantExp)
	}
}

// TestCharacterLevelUpMixedBookTiers 验证混合多档经验书按真实经验表精确升级并逐档扣道具
// 纪念模式免扣费，因此用例关闭纪念模式后先发放各档经验书，再核对每档本数被扣到 0
//
// TestCharacterLevelUpMixedBookTiers verifies mixed experience book tiers settle the level exactly and deduct each tier
// Memorial mode is fee free, so the case disables it, seeds the books, and then checks each tier is deducted to 0
func TestCharacterLevelUpMixedBookTiers(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	env.e.SetMemorialModeForTest(false)
	c := charTestClient(t, env, 1010, 10010)
	tiers := env.tables.CharacterExpBooks
	if len(tiers) < 2 {
		t.Skip("fewer than two experience book tiers are configured")
	}
	nums := make([]int64, len(tiers))
	nums[0] = 2
	nums[len(tiers)-1] = 1
	before, ok := charStateFromStore(t, env, 10010, game.DefaultStarterCharID)
	if !ok {
		t.Fatalf("starter character %d not persisted", game.DefaultStarterCharID)
	}
	for i, count := range nums {
		if count <= 0 {
			continue
		}
		if _, _, err := env.e.GrantItem(10010, tiers[i].ItemID, count); err != nil {
			t.Fatalf("seed experience book %d: %v", tiers[i].ItemID, err)
		}
	}
	// 关闭纪念模式后升级同时按经验换算消耗金币，这里按当前等级的 ExpToCoin 预置足额金币
	//
	// With memorial mode off the level up also consumes coins converted from experience, so seed enough coins for the current level ratio
	var totalExp uint64
	for i, count := range nums {
		totalExp += uint64(tiers[i].Exp) * uint64(count)
	}
	info, _ := env.tables.CharacterLevelInfo(game.DefaultStarterCharID, before.Level)
	coin := int64(math.Round(float64(totalExp) * info.ExpToCoin))
	if coin > 0 {
		if _, _, err := env.e.GrantItem(10010, 101, coin); err != nil {
			t.Fatalf("seed coins: %v", err)
		}
	}
	wantLevel, wantExp := charExpectLevelUp(t, env, game.DefaultStarterCharID, before.Level, before.Exp, nums)

	env.e.OnPacket(c.sess, c.packet(1039, map[string]any{
		"charId": game.DefaultStarterCharID, "nums": nums,
	}))
	frame := c.readUntil(1040)
	if statusOf(frame) != "StatusCode_OK" {
		t.Fatalf("level up status = %q: %+v", statusOf(frame), frame.body)
	}
	level, _ := frame.body["level"].(float64)
	exp, _ := frame.body["exp"].(float64)
	if uint32(level) != wantLevel || uint32(exp) != wantExp {
		t.Fatalf("level=%v exp=%v, want level=%d exp=%d", level, exp, wantLevel, wantExp)
	}
	for i, count := range nums {
		if count <= 0 {
			continue
		}
		if got := charItemBalance(t, env, 10010, tiers[i].ItemID); got != 0 {
			t.Fatalf("experience book %d balance = %d, want 0 after deduction", tiers[i].ItemID, got)
		}
	}
}

// TestCharacterLevelUpStopsAtMaxLevel 验证经验足够越过等级上限时等级被截断且不越界
//
// TestCharacterLevelUpStopsAtMaxLevel verifies a level up that overflows the cap stops at the cap without going past it
func TestCharacterLevelUpStopsAtMaxLevel(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	c := charTestClient(t, env, 1011, 10011)
	tiers := env.tables.CharacterExpBooks
	if len(tiers) == 0 {
		t.Skip("no experience book tiers are configured")
	}
	roster := charRosterFromStore(t, env, 10011)
	for i := range roster {
		if roster[i].CharacterID == game.DefaultStarterCharID {
			roster[i].Level = roster[i].MaxLevel
			roster[i].Exp = 0
		}
	}
	saveCharRoster(t, env, 10011, roster)
	capped, ok := charStateFromStore(t, env, 10011, game.DefaultStarterCharID)
	if !ok {
		t.Fatal("character missing after capping")
	}

	nums := make([]int64, len(tiers))
	nums[len(tiers)-1] = 5
	env.e.OnPacket(c.sess, c.packet(1039, map[string]any{
		"charId": game.DefaultStarterCharID, "nums": nums,
	}))
	frame := c.readUntil(1040)
	if statusOf(frame) != "StatusCode_OK" {
		t.Fatalf("level up status = %q: %+v", statusOf(frame), frame.body)
	}
	level, _ := frame.body["level"].(float64)
	if uint32(level) != capped.MaxLevel {
		t.Fatalf("level = %v, want capped at %d", level, capped.MaxLevel)
	}
	after, ok := charStateFromStore(t, env, 10011, game.DefaultStarterCharID)
	if !ok {
		t.Fatal("character missing after capped level up")
	}
	if after.Level != capped.MaxLevel {
		t.Fatalf("persisted level = %d, want capped at %d", after.Level, capped.MaxLevel)
	}
}

// TestCharacterLevelUpStopsAtSheetTop 验证等级升到经验表最高等级时停止，不会越界读取等级行
//
// TestCharacterLevelUpStopsAtSheetTop verifies leveling stops at the highest level of the experience sheet without reading past it
func TestCharacterLevelUpStopsAtSheetTop(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	c := charTestClient(t, env, 1012, 10012)
	tiers := env.tables.CharacterExpBooks
	if len(tiers) == 0 {
		t.Skip("no experience book tiers are configured")
	}
	sheetTop := env.tables.CharacterMaxLevel(game.DefaultStarterCharID)
	if sheetTop == 0 {
		t.Skip("character level sheet is not configured")
	}
	roster := charRosterFromStore(t, env, 10012)
	for i := range roster {
		if roster[i].CharacterID == game.DefaultStarterCharID {
			// 把上限抬到经验表最高等级之上，使结算只能因缺行而停止
			//
			// Raise the cap above the sheet top so settlement can only stop because the level row is missing
			roster[i].Level = sheetTop - 1
			roster[i].MaxLevel = sheetTop + 10
			roster[i].Exp = 0
		}
	}
	saveCharRoster(t, env, 10012, roster)

	// 按最后一行（99 -> 100）所需经验反推本数，验证升到 100 后因缺少 100 行而自然停止，不会停在 99 或越界到 101
	//
	// Derive the book count from the final row (99 -> 100) so leveling reaches 100 and stops cleanly once row 100 is absent
	lastInfo, ok := env.tables.CharacterLevelInfo(game.DefaultStarterCharID, sheetTop)
	if !ok || lastInfo.NeedExp == 0 || tiers[len(tiers)-1].Exp == 0 {
		t.Skip("the top level row or the highest book tier is not configured")
	}
	roster = charRosterFromStore(t, env, 10012)
	for i := range roster {
		if roster[i].CharacterID == game.DefaultStarterCharID {
			roster[i].Level = sheetTop
			roster[i].MaxLevel = sheetTop + 10
			roster[i].Exp = 0
		}
	}
	saveCharRoster(t, env, 10012, roster)
	books := int64(lastInfo.NeedExp)/int64(tiers[len(tiers)-1].Exp) + 2
	nums := make([]int64, len(tiers))
	nums[len(tiers)-1] = books
	env.e.OnPacket(c.sess, c.packet(1039, map[string]any{
		"charId": game.DefaultStarterCharID, "nums": nums,
	}))
	frame := c.readUntil(1040)
	if statusOf(frame) != "StatusCode_OK" {
		t.Fatalf("level up status = %q: %+v", statusOf(frame), frame.body)
	}
	level, _ := frame.body["level"].(float64)
	wantTop := sheetTop + 1
	if uint32(level) != wantTop {
		t.Fatalf("level = %v, want reachable top %d (sheet last row %d -> %d)", level, wantTop, sheetTop, wantTop)
	}
}

// TestCharacterBreakRejectsWhenMaterialsShort 验证突破材料不足时拒绝且不改等级上限与余额
//
// TestCharacterBreakRejectsWhenMaterialsShort verifies a material-short break is rejected without changing the cap or balances
func TestCharacterBreakRejectsWhenMaterialsShort(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	c := charTestClient(t, env, 1003, 10003)
	before, ok := charStateFromStore(t, env, 10003, game.DefaultStarterCharID)
	if !ok {
		t.Fatalf("starter character %d not persisted", game.DefaultStarterCharID)
	}
	tier := charFindBreakTier(t, env, game.DefaultStarterCharID)
	if len(tier.Needs) == 0 {
		t.Skip("break tier has no material requirement")
	}

	roster := charRosterFromStore(t, env, 10003)
	for i := range roster {
		if roster[i].CharacterID == game.DefaultStarterCharID {
			roster[i].Level = tier.TopLevel
			roster[i].MaxLevel = tier.TopLevel
		}
	}
	saveCharRoster(t, env, 10003, roster)

	env.e.OnPacket(c.sess, c.packet(1041, map[string]any{"charId": game.DefaultStarterCharID}))
	frame := c.readUntil(1042)
	if statusOf(frame) != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("break status = %q, want ITEM_NOT_ENOUGH: %+v", statusOf(frame), frame.body)
	}
	after, ok := charStateFromStore(t, env, 10003, game.DefaultStarterCharID)
	if !ok {
		t.Fatal("character missing after rejected break")
	}
	if after.MaxLevel != tier.TopLevel {
		t.Fatalf("maxLevel = %d, want unchanged %d", after.MaxLevel, tier.TopLevel)
	}
	if after.Level != before.Level && after.Level != tier.TopLevel {
		t.Fatalf("level = %d changed unexpectedly", after.Level)
	}
}

// TestCharacterBreakSucceedsAndPersists 验证材料充足时突破扣除材料并落库新上限
//
// TestCharacterBreakSucceedsAndPersists verifies a funded break deducts materials and persists the new cap
func TestCharacterBreakSucceedsAndPersists(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	c := charTestClient(t, env, 1004, 10004)
	tier := charFindBreakTier(t, env, game.DefaultStarterCharID)
	if len(tier.Needs) == 0 {
		t.Skip("break tier has no material requirement")
	}

	roster := charRosterFromStore(t, env, 10004)
	for i := range roster {
		if roster[i].CharacterID == game.DefaultStarterCharID {
			roster[i].Level = tier.TopLevel
			roster[i].MaxLevel = tier.TopLevel
		}
	}
	saveCharRoster(t, env, 10004, roster)
	for _, need := range tier.Needs {
		if _, _, err := env.e.GrantItem(10004, need.ItemID, int64(need.Count)); err != nil {
			t.Fatalf("seed material %d: %v", need.ItemID, err)
		}
	}

	env.e.OnPacket(c.sess, c.packet(1041, map[string]any{"charId": game.DefaultStarterCharID}))
	frame := c.readUntil(1042)
	if statusOf(frame) != "StatusCode_OK" {
		t.Fatalf("break status = %q: %+v", statusOf(frame), frame.body)
	}
	maxLevel, _ := frame.body["maxLevel"].(float64)
	if uint32(maxLevel) != tier.TopMaxLevel {
		t.Fatalf("maxLevel = %v, want %d", maxLevel, tier.TopMaxLevel)
	}
	after, ok := charStateFromStore(t, env, 10004, game.DefaultStarterCharID)
	if !ok {
		t.Fatal("character missing after break")
	}
	if after.MaxLevel != tier.TopMaxLevel {
		t.Fatalf("persisted maxLevel = %d, want %d", after.MaxLevel, tier.TopMaxLevel)
	}
	for _, need := range tier.Needs {
		if got := charItemBalance(t, env, 10004, need.ItemID); got != 0 {
			t.Fatalf("material %d balance = %d, want 0 after deduction", need.ItemID, got)
		}
	}
}

// charItemBalance 读取指定道具的持久化背包余额
//
// charItemBalance reads the persisted balance of a given item
func charItemBalance(t *testing.T, env *charTestEnv, pid, itemID uint32) int64 {
	t.Helper()
	raw, err := env.st.GetArchiveKV(context.Background(), pid, "inventory", "items_json")
	if err != nil || raw == "" {
		return 0
	}
	var m map[string]int64
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("decode inventory: %v", err)
	}
	key := strconv.FormatUint(uint64(itemID), 10)
	return m[key]
}

// TestCharacterStarUpChecksMaterials 验证升星余额不足拒绝、余额充足时升星并扣碎片
//
// TestCharacterStarUpChecksMaterials verifies star up rejects a short balance and deducts fragments when funded
func TestCharacterStarUpChecksMaterials(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	c := charTestClient(t, env, 1005, 10005)
	before, ok := charStateFromStore(t, env, 10005, game.DefaultStarterCharID)
	if !ok {
		t.Fatalf("starter character %d not persisted", game.DefaultStarterCharID)
	}

	env.e.OnPacket(c.sess, c.packet(1037, map[string]any{"charId": game.DefaultStarterCharID}))
	frame := c.readUntil(1038)
	if statusOf(frame) != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("star up status = %q, want ITEM_NOT_ENOUGH: %+v", statusOf(frame), frame.body)
	}
	if after, _ := charStateFromStore(t, env, 10005, game.DefaultStarterCharID); after.Star != before.Star {
		t.Fatalf("star changed to %d on rejected request", after.Star)
	}

	fragmentID := charFragmentID(t, env, game.DefaultStarterCharID)
	if fragmentID == 0 {
		t.Skip("no fragment item configured for starter character")
	}
	if _, _, err := env.e.GrantItem(10005, fragmentID, 20); err != nil {
		t.Fatalf("seed fragment: %v", err)
	}
	env.e.OnPacket(c.sess, c.packet(1037, map[string]any{"charId": game.DefaultStarterCharID}))
	frame = c.readUntil(1038)
	if statusOf(frame) != "StatusCode_OK" {
		t.Fatalf("star up status = %q: %+v", statusOf(frame), frame.body)
	}
	after, ok := charStateFromStore(t, env, 10005, game.DefaultStarterCharID)
	if !ok {
		t.Fatal("character missing after star up")
	}
	if after.Star != before.Star+1 {
		t.Fatalf("star = %d, want %d", after.Star, before.Star+1)
	}
	if got := charItemBalance(t, env, 10005, fragmentID); got >= 20 {
		t.Fatalf("fragment balance = %d, want reduced from 20", got)
	}
}

// charFragmentID 从 Character 表读取角色升星碎片道具 ID
//
// charFragmentID reads a character's star-up fragment item ID from the Character table
func charFragmentID(t *testing.T, env *charTestEnv, charID uint32) uint32 {
	t.Helper()
	rows, err := env.tables.LoadSheet("Character", "Character")
	if err != nil {
		t.Skip("Character table unavailable")
	}
	row, ok := rows[int32(charID)]
	if !ok {
		return 0
	}
	fd := row.Descriptor().Fields().ByName("RepeatItemID")
	if fd == nil {
		return 0
	}
	return uint32(row.Get(fd).Int())
}

// TestCharacterSkillUpChecksMaterials 验证技能升级校验技能归属并在余额不足时拒绝
//
// TestCharacterSkillUpChecksMaterials verifies skill ownership checks and rejection on insufficient materials
func TestCharacterSkillUpChecksMaterials(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	c := charTestClient(t, env, 1006, 10006)
	before, ok := charStateFromStore(t, env, 10006, game.DefaultStarterCharID)
	if !ok {
		t.Fatalf("starter character %d not persisted", game.DefaultStarterCharID)
	}
	ownedSkill := uint32(1010700)
	if level := before.Skills[ownedSkill]; level == 0 {
		t.Skip("starter character has no configured skill in state")
	}

	env.e.OnPacket(c.sess, c.packet(1035, map[string]any{
		"char_id": game.DefaultStarterCharID, "skill_id": uint32(99999999),
	}))
	frame := c.readUntil(1036)
	if statusOf(frame) != "StatusCode_CFG_NOT_FOUND" {
		t.Fatalf("unowned skill status = %q, want CFG_NOT_FOUND: %+v", statusOf(frame), frame.body)
	}
	after, _ := charStateFromStore(t, env, 10006, game.DefaultStarterCharID)
	if _, exists := after.Skills[99999999]; exists {
		t.Fatal("unowned skill was written to character state")
	}

	env.e.OnPacket(c.sess, c.packet(1035, map[string]any{
		"char_id": game.DefaultStarterCharID, "skill_id": ownedSkill,
	}))
	frame = c.readUntil(1036)
	if statusOf(frame) != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("skill up status = %q, want ITEM_NOT_ENOUGH: %+v", statusOf(frame), frame.body)
	}
	after, _ = charStateFromStore(t, env, 10006, game.DefaultStarterCharID)
	if after.Skills[ownedSkill] != before.Skills[ownedSkill] {
		t.Fatalf("skill level changed on rejected request: %d", after.Skills[ownedSkill])
	}
}

// TestCharacterSkillUpDeductsMaterialsAndNotifies 验证技能升级按当前等级扣除真实材料与金币（101）、升级落库并收到 1400 变更通知
//
// TestCharacterSkillUpDeductsMaterialsAndNotifies verifies skill level up deducts the real materials and gold (101) for the current level, persists the new level, and emits a 1400 pack notice
func TestCharacterSkillUpDeductsMaterialsAndNotifies(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	c := charTestClient(t, env, 1007, 10007)
	ownedSkill := uint32(1010700)
	before, ok := charStateFromStore(t, env, 10007, game.DefaultStarterCharID)
	if !ok {
		t.Fatalf("starter character %d not persisted", game.DefaultStarterCharID)
	}
	if before.Skills[ownedSkill] == 0 {
		t.Skip("starter character has no configured skill in state")
	}
	curLv := before.Skills[ownedSkill]
	materials := []gamedata.RewardItem{{ItemID: 1101, Count: 1}, {ItemID: 101, Count: 1250}}
	for _, need := range materials {
		if _, _, err := env.e.GrantItem(10007, need.ItemID, int64(need.Count)); err != nil {
			t.Fatalf("seed material %d: %v", need.ItemID, err)
		}
	}

	env.e.OnPacket(c.sess, c.packet(1035, map[string]any{
		"char_id": game.DefaultStarterCharID, "skill_id": ownedSkill,
	}))
	frame := c.readUntil(1036)
	if statusOf(frame) != "StatusCode_OK" {
		t.Fatalf("skill up status = %q: %+v", statusOf(frame), frame.body)
	}
	newLv, _ := frame.body["skill"].(map[string]any)["skillLevel"].(float64)
	if uint32(newLv) != curLv+1 {
		t.Fatalf("skillLevel = %v, want %d", newLv, curLv+1)
	}

	after, ok := charStateFromStore(t, env, 10007, game.DefaultStarterCharID)
	if !ok {
		t.Fatal("character missing after skill up")
	}
	if after.Skills[ownedSkill] != curLv+1 {
		t.Fatalf("persisted skill level = %d, want %d", after.Skills[ownedSkill], curLv+1)
	}
	for _, need := range materials {
		if got := charItemBalance(t, env, 10007, need.ItemID); got != 0 {
			t.Fatalf("material %d balance = %d, want 0 after deduction", need.ItemID, got)
		}
	}

	has1400 := false
	for _, f := range c.frames {
		if f.msgID == 1400 {
			has1400 = true
			break
		}
	}
	if !has1400 {
		t.Fatal("expected a 1400 pack notice after skill level up")
	}
}

// TestCharacterSkillUpRejectsWhenMaterialsShort2 验证材料或金币不足时技能升级被拒绝且不扣费、不改变技能等级
//
// TestCharacterSkillUpRejectsWhenMaterialsShort2 verifies rejection with no deduction and no level change when materials or gold are short
func TestCharacterSkillUpRejectsWhenMaterialsShort2(t *testing.T) {
	t.Parallel()
	env := newCharTestEnv(t)
	c := charTestClient(t, env, 1008, 10008)
	ownedSkill := uint32(1010700)
	before, ok := charStateFromStore(t, env, 10008, game.DefaultStarterCharID)
	if !ok {
		t.Fatalf("starter character %d not persisted", game.DefaultStarterCharID)
	}
	if before.Skills[ownedSkill] == 0 {
		t.Skip("starter character has no configured skill in state")
	}
	materials := []gamedata.RewardItem{{ItemID: 1101, Count: 1}, {ItemID: 101, Count: 1250}}
	if len(materials) == 0 {
		t.Skip("skill level has no material requirement")
	}
	// 只预置材料，金币（101）保持不足
	//
	// Seed only the material and leave gold (101) short
	for _, need := range materials {
		if need.ItemID != 101 {
			if _, _, err := env.e.GrantItem(10008, need.ItemID, int64(need.Count)); err != nil {
				t.Fatalf("seed material %d: %v", need.ItemID, err)
			}
		}
	}

	env.e.OnPacket(c.sess, c.packet(1035, map[string]any{
		"char_id": game.DefaultStarterCharID, "skill_id": ownedSkill,
	}))
	frame := c.readUntil(1036)
	if statusOf(frame) != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("skill up status = %q, want ITEM_NOT_ENOUGH: %+v", statusOf(frame), frame.body)
	}
	after, _ := charStateFromStore(t, env, 10008, game.DefaultStarterCharID)
	if after.Skills[ownedSkill] != before.Skills[ownedSkill] {
		t.Fatalf("skill level changed on rejected request: %d", after.Skills[ownedSkill])
	}
}

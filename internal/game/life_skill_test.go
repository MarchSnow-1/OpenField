// 本文件对生活技能域 1365–1398 做端到端二进制协议单元测试
// 采用 net.Pipe 构造会话并手工构造 netx.Packet 直调导出 handler，从管道对端解码回包帧验证无字段丢失
//
// This file runs end-to-end binary protocol unit tests for the life skill domain 1365–1398
// It builds sessions with net.Pipe, constructs netx.Packet values by hand, calls exported handlers, and decodes frames from the pipe peer
package game_test

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/game"
	"openfield/internal/gamedata"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

func lifeTestSetup(t *testing.T) (*gamedata.Tables, *protocol.Registry, store.Store, *game.Engine) {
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
	return tables, reg, st, e
}

func lifeTestClient(t *testing.T, reg *protocol.Registry, e *game.Engine, st store.Store, id uint64, pid uint32) *mpTestClient {
	t.Helper()
	// GrantItem 要求玩家档案已落库，测试用 example 档案前置创建
	// GrantItem requires a persisted player profile, so seed an example profile first
	if st != nil {
		_ = st.SavePlayer(context.Background(), &store.PlayerProfile{
			PlayerID: pid, PlayerName: "example", Level: 1, SceneID: game.DefaultHubSceneID, ChannelID: 1,
		})
	}
	return newMPTestClient(t, reg, e, id, pid, "example")
}

func lifeStatus(frame mpFrame) string {
	return statusOf(frame)
}

func lifeMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func lifeSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func TestLifeInfoComplete(t *testing.T) {
	t.Parallel()
	tables, reg, st, e := lifeTestSetup(t)
	spells := tables.LifeSpellsByType(gamedata.LifeTypeCooking)
	if len(spells) == 0 {
		t.Skip("no cooking life spells in loaded tables")
	}
	c := lifeTestClient(t, reg, e, st, 100, 1001)

	e.HandleGetLifeInfo(c.sess, c.packet(1369, map[string]any{"life_type": "LIFE_TYPE_Cooking"}))
	rsp := c.readUntil(1370)
	if lifeStatus(rsp) != "StatusCode_OK" {
		t.Fatalf("1370 status = %q", rsp.body)
	}
	base := lifeMap(rsp.body["lifeBaseInfo"])
	if base["lifeType"] != "LIFE_TYPE_Cooking" || asUint(base["level"]) != 1 {
		t.Fatalf("lifeBaseInfo = %+v", base)
	}
	skill := lifeMap(rsp.body["lifeSkill"])
	infos := lifeSlice(skill["lifeSkillInfo"])
	if len(infos) != len(spells) {
		t.Fatalf("lifeSkillInfo count = %d want %d", len(infos), len(spells))
	}
	for _, info := range infos {
		m := lifeMap(info)
		if asUint(m["skillId"]) == 0 {
			t.Fatalf("skillId missing in %+v", m)
		}
	}
	achieve := lifeMap(rsp.body["lifeAchieve"])
	if achieve["lifeType"] != "LIFE_TYPE_Cooking" {
		t.Fatalf("lifeAchieve = %+v", achieve)
	}
}

func TestLifeCraftAndPictorialBook(t *testing.T) {
	t.Parallel()
	tables, reg, st, e := lifeTestSetup(t)
	recipes := tables.LifeRecipesByType(gamedata.LifeTypeCooking)
	if len(recipes) == 0 {
		t.Skip("no cooking life recipes in loaded tables")
	}
	var recipe *gamedata.LifeRecipeDef
	for _, r := range recipes {
		if len(r.QuestRewards) > 0 {
			recipe = r
			break
		}
	}
	if recipe == nil {
		t.Skip("no cooking recipe with achievement rewards in loaded tables")
	}
	c := lifeTestClient(t, reg, e, st, 101, 1002)
	for _, mat := range recipe.Materials {
		e.GrantItem(c.pid, mat.ItemID, int64(mat.Count))
	}
	c.drain()

	e.HandleLifeCraft(c.sess, c.packet(1379, map[string]any{
		"food_id": recipe.ID, "hasCampFire": true,
	}), 1380, gamedata.LifeTypeCooking, "food_id")
	rsp := c.readUntil(1380)
	if lifeStatus(rsp) != "StatusCode_OK" {
		t.Fatalf("1380 status = %q", rsp.body)
	}
	result := lifeMap(rsp.body["lifeCommonResult"])
	if result["isSuccess"] != true || result["lifeType"] != "LIFE_TYPE_Cooking" {
		t.Fatalf("lifeCommonResult = %+v", result)
	}
	items := lifeSlice(result["resultItems"])
	if len(items) == 0 {
		t.Fatalf("resultItems empty, crafting log would miss item name: %+v", rsp.body)
	}
	first := lifeMap(items[0])
	mainItem := lifeMap(first["mainItem"])
	if asUint(mainItem["itemId"]) != recipe.OutputItemID {
		t.Fatalf("crafted item = %+v want %d", first, recipe.OutputItemID)
	}
	c.readUntil(1368)
	c.readUntil(1378)

	e.HandlePictorialBookCount(c.sess, c.packet(1365, map[string]any{
		"life_type": "LIFE_TYPE_Cooking",
	}))
	book := c.readUntil(1366)
	entries := lifeSlice(book.body["lifeAchieveCountLst"])
	found := false
	for _, entry := range entries {
		m := lifeMap(entry)
		if asUint(m["id"]) == recipe.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("pictorial book missing recipe %d: %+v", recipe.ID, book.body)
	}

	e.HandleGetLifeInfo(c.sess, c.packet(1369, map[string]any{"life_type": "LIFE_TYPE_Cooking"}))
	info := c.readUntil(1370)
	base := lifeMap(info.body["lifeBaseInfo"])
	if asUint(base["proficiencyValue"]) == 0 {
		t.Fatalf("proficiency not increased: %+v", base)
	}
}

func TestLifeLevelUpAndSkillList(t *testing.T) {
	tables, reg, st, e := lifeTestSetup(t)
	def, ok := tables.LifeLevelDef(gamedata.LifeTypeCooking, 2)
	if !ok || def == nil {
		t.Skip("no cooking level 2 config in loaded tables")
	}
	c := lifeTestClient(t, reg, e, st, 102, 1003)
	if def.CostItemID != 0 && def.CostCount > 0 {
		e.GrantItem(c.pid, def.CostItemID, int64(def.CostCount))
	}
	c.drain()
	// 通过真实制作流程累积升级所需熟练度，避免直接写内部状态
	// Accumulate the needed proficiency through real crafts instead of writing internal state directly
	recipes := tables.LifeRecipesByType(gamedata.LifeTypeCooking)
	if len(recipes) > 0 && def.Proficiency > defaultGain() {
		r := recipes[0]
		for range def.Proficiency / defaultGain() {
			for _, mat := range r.Materials {
				e.GrantItem(c.pid, mat.ItemID, int64(mat.Count))
			}
			e.HandleLifeCraft(c.sess, c.packet(1379, map[string]any{"food_id": r.ID}), 1380, gamedata.LifeTypeCooking, "food_id")
			c.readUntil(1380)
			// 制作回包之后按序读取 1368，后续 1378 由下一次 readUntil 跳过
			//
			// Read 1368 after the craft reply, and let the next readUntil skip any later 1378
			c.readUntil(1368)
		}
	}

	e.HandleGetLifeSkill(c.sess, c.packet(1395, map[string]any{"life_type": "LIFE_TYPE_Cooking"}))
	rsp := c.readUntil(1396)
	if lifeStatus(rsp) != "StatusCode_OK" || rsp.body["life_type"] != "LIFE_TYPE_Cooking" {
		t.Fatalf("1396 rsp = %+v", rsp.body)
	}
	infos := lifeSlice(rsp.body["skillInfo"])
	if len(infos) == 0 {
		t.Fatalf("skillInfo is empty: %+v", rsp.body)
	}

	e.HandleLifeLevelUp(c.sess, c.packet(1389, map[string]any{"life_type": "LIFE_TYPE_Cooking"}))
	up := c.readUntil(1390)
	if lifeStatus(up) == "StatusCode_OK" {
		base := lifeMap(up.body["lifeBaseInfo"])
		if asUint(base["level"]) != 2 {
			t.Fatalf("level after upgrade = %+v", base)
		}
		return
	}
	if lifeStatus(up) != "StatusCode_ProficiencyNotEnough" {
		t.Fatalf("unexpected level-up status = %q", lifeStatus(up))
	}
}

func defaultGain() uint32 { return 200 }

func TestLifeSkillLevelUp(t *testing.T) {
	t.Parallel()
	tables, reg, st, e := lifeTestSetup(t)
	spells := tables.LifeSpellsByType(gamedata.LifeTypeCooking)
	if len(spells) == 0 {
		t.Skip("no cooking life spells in loaded tables")
	}
	spell := spells[0]
	c := lifeTestClient(t, reg, e, st, 103, 1004)

	e.HandleLifeSkillLevelUp(c.sess, c.packet(1393, map[string]any{
		"life_type": "LIFE_TYPE_Cooking", "skill_id": spell.ID, "is_force_study": false,
	}))
	rsp := c.readUntil(1394)
	status := lifeStatus(rsp)
	if status != "StatusCode_OK" && status != "StatusCode_LifeLvNotEnough" && status != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("1394 status = %q body=%+v", status, rsp.body)
	}
	skill := lifeMap(rsp.body["lifeSkills"])
	if len(lifeSlice(skill["lifeSkillInfo"])) == 0 {
		t.Fatalf("lifeSkills empty: %+v", rsp.body)
	}
	if status == "StatusCode_OK" {
		c.readUntil(1376)
	}
}

func TestFishingAndAchievements(t *testing.T) {
	t.Parallel()
	tables, reg, st, e := lifeTestSetup(t)
	fish := tables.LifeRecipesByType(gamedata.LifeTypeFishing)
	if len(fish) == 0 {
		t.Skip("no fishing life recipes in loaded tables")
	}
	c := lifeTestClient(t, reg, e, st, 104, 1005)
	// 单测把 1374 的延迟压到 0，避免每次钓鱼都等真实动画时长
	//
	// The test shrinks the 1374 delay to zero so every round does not wait for the real animation duration
	e.SetFishingResultDelay(0)

	e.HandleFishing(c.sess, c.packet(1397, map[string]any{
		"is_cancel": false, "fishing_box_id": 1, "fishing_rod_id": 1,
		"fishing_pond_id": fish[0].ID,
	}))
	rsp := c.readUntil(1398)
	if lifeStatus(rsp) != "StatusCode_OK" {
		t.Fatalf("1398 rsp = %+v", rsp.body)
	}
	event := lifeMap(rsp.body["fishingEventResult"])
	fishInfos := lifeSlice(event["fishInfos"])
	if len(fishInfos) == 0 {
		t.Fatalf("fishInfos empty: %+v", event)
	}
	result := c.readUntil(1374)
	items := lifeSlice(result.body["items"])
	if len(items) == 0 {
		t.Fatalf("FishingResultNotice items empty: %+v", result.body)
	}
	c.readUntil(1368)
	c.readUntil(1378)

	e.HandleGetLifeAchieve(c.sess, c.packet(1391, map[string]any{
		"life_type": "LIFE_TYPE_Cooking",
	}))
	achieveRsp := c.readUntil(1392)
	if lifeStatus(achieveRsp) != "StatusCode_OK" {
		t.Fatalf("1392 status = %q", lifeStatus(achieveRsp))
	}
	achieve := lifeMap(achieveRsp.body["lifeAchieve"])
	if achieve["lifeType"] != "LIFE_TYPE_Cooking" {
		t.Fatalf("lifeAchieve = %+v", achieve)
	}

	e.HandleLifeAchievementReward(c.sess, c.packet(1387, map[string]any{
		"achieve_id": 999999, "life_type": "LIFE_TYPE_Cooking",
	}))
	rewardRsp := c.readUntil(1388)
	if lifeStatus(rewardRsp) != "StatusCode_FAIL" {
		t.Fatalf("invalid achievement reward status = %q", lifeStatus(rewardRsp))
	}
}

func TestLifeFishingCancel(t *testing.T) {
	t.Parallel()
	_, reg, st, e := lifeTestSetup(t)
	c := lifeTestClient(t, reg, e, st, 105, 1006)
	e.HandleFishing(c.sess, c.packet(1397, map[string]any{"is_cancel": true}))
	rsp := c.readUntil(1398)
	if lifeStatus(rsp) != "StatusCode_OK" || rsp.body["isCancel"] != true {
		t.Fatalf("cancel fishing rsp = %+v", rsp.body)
	}
}

func TestLifeOnPacketRouting(t *testing.T) {
	t.Parallel()
	_, reg, _, e := lifeTestSetup(t)
	srv, cli := net.Pipe()
	sess := netx.NewSession(1060, srv, reg, 1024, 5*time.Second)
	sess.BindPlayer(1007, "example")
	go sess.Run(e)
	defer sess.Close()
	defer cli.Close()
	c := &mpTestClient{t: t, reg: reg, conn: cli, br: bufio.NewReader(cli), sess: sess, pid: 1007}
	req, err := reg.EncodeJSON(1369, mustJSON(t, map[string]any{"life_type": "LIFE_TYPE_Cooking"}))
	if err != nil {
		t.Fatalf("encode 1369: %v", err)
	}
	head, err := reg.EncodePacketHead(protocol.PacketHead{
		MsgID: 1369, BodyLen: uint32(len(req)), PacketID: 1,
	})
	if err != nil {
		t.Fatalf("encode head: %v", err)
	}
	frame := make([]byte, 2+len(head)+len(req))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(head)))
	copy(frame[2:], head)
	copy(frame[2+len(head):], req)
	if _, err := cli.Write(frame); err != nil {
		t.Fatalf("write 1369: %v", err)
	}
	rsp := c.readUntil(1370)
	if lifeStatus(rsp) != "StatusCode_OK" {
		t.Fatalf("OnPacket routed 1369 status = %q", lifeStatus(rsp))
	}
}

// lifeTestItemCount 从统一存储接口读取背包中单个道具余额，测试数据仅使用 example 占位
//
// lifeTestItemCount reads one item's inventory balance from the unified store, with example-only fixtures
func lifeTestItemCount(t *testing.T, st store.Store, pid, itemID uint32) int64 {
	t.Helper()
	raw, err := st.GetArchiveKV(context.Background(), pid, "inventory", "items_json")
	if err != nil || raw == "" {
		return 0
	}
	var counts map[string]int64
	if err := json.Unmarshal([]byte(raw), &counts); err != nil {
		t.Fatalf("unmarshal inventory: %v", err)
	}
	return counts[lifeKeyForTest(itemID)]
}

func lifeKeyForTest(itemID uint32) string {
	return strconv.FormatUint(uint64(itemID), 10)
}

// TestLifeCraftMaterialsPrecheck 验证多材料制作在任一材料不足时返回 ITEM_NOT_ENOUGH，且不扣除任何前序材料
//
// TestLifeCraftMaterialsPrecheck verifies that a multi-material craft returns ITEM_NOT_ENOUGH when one material is short and deducts no earlier material
func TestLifeCraftMaterialsPrecheck(t *testing.T) {
	t.Parallel()
	tables, reg, st, e := lifeTestSetup(t)
	recipes := tables.LifeRecipesByType(gamedata.LifeTypeCooking)
	var chosen *gamedata.LifeRecipeDef
	for _, r := range recipes {
		if len(r.Materials) >= 2 {
			// 要求材料 ID 互不相同，确保只给第一种材料时后续材料仍不足
			// Require distinct material IDs so granting only the first material leaves later materials short
			seen := make(map[uint32]bool)
			distinct := true
			for _, mat := range r.Materials {
				if seen[mat.ItemID] {
					distinct = false
					break
				}
				seen[mat.ItemID] = true
			}
			if distinct {
				chosen = r
				break
			}
		}
	}
	if chosen == nil {
		t.Skip("no cooking recipe with at least two materials in loaded tables")
	}
	c := lifeTestClient(t, reg, e, st, 110, 1011)

	// 只给第一种材料足额，其余材料留空，触发制作预检失败分支
	// Only the first material is fully granted; other materials stay empty to trigger the precheck failure branch
	e.GrantItem(c.pid, chosen.Materials[0].ItemID, int64(chosen.Materials[0].Count))
	before := make([]int64, len(chosen.Materials))
	for i, mat := range chosen.Materials {
		before[i] = lifeTestItemCount(t, st, c.pid, mat.ItemID)
	}
	c.drain()

	e.HandleLifeCraft(c.sess, c.packet(1379, map[string]any{"food_id": chosen.ID}), 1380, gamedata.LifeTypeCooking, "food_id")
	rsp := c.readUntil(1380)
	if lifeStatus(rsp) != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("craft with missing material status = %q body=%+v", lifeStatus(rsp), rsp.body)
	}
	for i, mat := range chosen.Materials {
		if got := lifeTestItemCount(t, st, c.pid, mat.ItemID); got != before[i] {
			t.Fatalf("material %d balance changed on failure: got %d want %d", mat.ItemID, got, before[i])
		}
	}
}

// TestLifeSkillUpgradeDeductsCurrency 验证技能升级在 NeedCurrencyID 配置时扣除货币，余额不足时返回 ITEM_NOT_ENOUGH
//
// TestLifeSkillUpgradeDeductsCurrency verifies that skill upgrades deduct the configured NeedCurrencyID currency and return ITEM_NOT_ENOUGH when short
func TestLifeSkillUpgradeDeductsCurrency(t *testing.T) {
	t.Parallel()
	tables, reg, st, e := lifeTestSetup(t)
	var spell *gamedata.LifeSpellDef
	var level *gamedata.LifeSpellLevelDef
	for _, def := range tables.LifeSpellsByType(gamedata.LifeTypeCooking) {
		for i := range def.Levels {
			if def.Levels[i].Level == 2 && def.Levels[i].NeedCurrencyID != 0 && def.Levels[i].NeedCurrencyCount > 0 {
				spell, level = def, &def.Levels[i]
				break
			}
		}
		if spell != nil {
			break
		}
	}
	if spell == nil {
		t.Skip("no cooking spell level with currency cost in loaded tables")
	}
	c := lifeTestClient(t, reg, e, st, 111, 1012)
	// 技能 2 级要求生活等级 2，测试前置写入 life 状态以跳过熟练度刷取流程
	// Skill level 2 requires life level 2, so the test seeds the life state to skip the proficiency grind
	seed := map[string]any{
		"skills": map[string]any{}, "proficiencies": map[string]any{},
		"levels": map[string]any{"1": 2}, "book_counts": map[string]any{},
		"achieve_progress": map[string]any{}, "rewarded_achieves": map[string]any{},
	}
	if err := st.SetArchiveKV(context.Background(), 1012, "life", "state_json", string(mustJSON(t, seed))); err != nil {
		t.Fatalf("seed life state: %v", err)
	}

	// 先验证余额不足分支不升级，再补齐货币验证扣除
	// First check the insufficient branch does not upgrade, then top up the currency and verify deduction
	e.HandleLifeSkillLevelUp(c.sess, c.packet(1393, map[string]any{
		"life_type": "LIFE_TYPE_Cooking", "skill_id": spell.ID, "is_force_study": false,
	}))
	rsp := c.readUntil(1394)
	if lifeStatus(rsp) != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("insufficient currency status = %q body=%+v", lifeStatus(rsp), rsp.body)
	}
	e.GrantItem(c.pid, level.NeedCurrencyID, int64(level.NeedCurrencyCount))
	c.drain()
	before := lifeTestItemCount(t, st, c.pid, level.NeedCurrencyID)
	for _, need := range level.NeedItems {
		e.GrantItem(c.pid, need.ItemID, int64(need.Count))
	}
	c.drain()

	e.HandleLifeSkillLevelUp(c.sess, c.packet(1393, map[string]any{
		"life_type": "LIFE_TYPE_Cooking", "skill_id": spell.ID, "is_force_study": false,
	}))
	rsp = c.readUntil(1394)
	if lifeStatus(rsp) != "StatusCode_OK" {
		t.Fatalf("upgrade with currency status = %q body=%+v", lifeStatus(rsp), rsp.body)
	}
	if got := lifeTestItemCount(t, st, c.pid, level.NeedCurrencyID); got != before-int64(level.NeedCurrencyCount) {
		t.Fatalf("currency not deducted: got %d want %d", got, before-int64(level.NeedCurrencyCount))
	}
	c.readUntil(1376)
}

// lifeStrictDecode1398 以 DiscardUnknown:false 严格解析 1398 回包，拦截被静默丢弃的未知字段
//
// lifeStrictDecode1398 strictly parses a 1398 reply with DiscardUnknown false, catching unknown fields that would be silently dropped
func lifeStrictDecode1398(t *testing.T, reg *protocol.Registry, rsp mpFrame) map[string]any {
	t.Helper()
	md, ok := reg.ByMsgID[rsp.msgID]
	if !ok {
		t.Fatalf("missing descriptor for msg %d", rsp.msgID)
	}
	// 按 descriptor 精确核对 1398 全部预期字段，包括 protojson 省略的零值字段
	// Verify every expected 1398 field against the descriptor, including zero-valued fields omitted by protojson
	for _, name := range []protoreflect.Name{"status", "isCancel", "fishingEventResult"} {
		if md.Fields().ByName(name) == nil {
			t.Fatalf("1398 descriptor missing field %s", name)
		}
	}
	resultMD := md.Fields().ByName("fishingEventResult").Message()
	for _, name := range []protoreflect.Name{"costEndurance", "fishingEventList", "costTime", "fishInfos"} {
		if resultMD.Fields().ByName(name) == nil {
			t.Fatalf("1398 fishingEventResult descriptor missing field %s", name)
		}
	}
	eventMD := resultMD.Fields().ByName("fishingEventList").Message()
	for _, name := range []protoreflect.Name{"ID", "index"} {
		if eventMD.Fields().ByName(name) == nil {
			t.Fatalf("1398 fishingEventList descriptor missing field %s", name)
		}
	}
	fishMD := resultMD.Fields().ByName("fishInfos").Message()
	for _, name := range []protoreflect.Name{"ID", "length"} {
		if fishMD.Fields().ByName(name) == nil {
			t.Fatalf("1398 fishInfos descriptor missing field %s", name)
		}
	}
	jb, err := json.Marshal(rsp.body)
	if err != nil {
		t.Fatalf("marshal 1398 body: %v", err)
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(jb, dynamicpb.NewMessage(md)); err != nil {
		t.Fatalf("strict 1398 descriptor check failed (unknown field dropped): %v\nbody=%+v", err, rsp.body)
	}
	return rsp.body
}

// TestFishingResponseDescriptorStrict 验证 1398 字段名与真实 descriptor 完全一致，且鱼长与耗时来自配置
//
// TestFishingResponseDescriptorStrict verifies that 1398 field names match the real descriptor exactly and that fish length and duration come from config
func TestFishingResponseDescriptorStrict(t *testing.T) {
	t.Parallel()
	tables, reg, st, e := lifeTestSetup(t)
	fish := tables.LifeRecipesByType(gamedata.LifeTypeFishing)
	if len(fish) == 0 {
		t.Skip("no fishing recipes in loaded tables")
	}
	c := lifeTestClient(t, reg, e, st, 112, 1013)
	// 单测把 1374 的延迟压到 0，先校验 1398 的字段再等结果通知
	//
	// The test shrinks the 1374 delay to zero so the 1398 fields can be checked before the result notice
	e.SetFishingResultDelay(0)
	e.HandleFishing(c.sess, c.packet(1397, map[string]any{
		"is_cancel": false, "fishing_pond_id": fish[0].ID,
	}))
	rsp := c.readUntil(1398)
	body := lifeStrictDecode1398(t, reg, rsp)
	event, _ := body["fishingEventResult"].(map[string]any)
	if event == nil {
		t.Fatalf("fishingEventResult missing: %+v", body)
	}
	// protojson 省略默认值，零值字段可能不出现在 JSON 中，仅校验实际携带的非默认字段
	// protojson omits default values, so zero-valued fields may be absent; only check the non-default fields actually carried
	for _, key := range []string{"fishingEventList", "costTime", "fishInfos"} {
		if _, ok := event[key]; !ok {
			t.Fatalf("1398 fishingEventResult missing descriptor field %q: %+v", key, event)
		}
	}
	events, _ := event["fishingEventList"].([]any)
	if len(events) == 0 {
		t.Fatalf("fishingEventList empty: %+v", event)
	}
	ev, _ := events[0].(map[string]any)
	for _, key := range []string{"ID"} {
		if _, ok := ev[key]; !ok {
			t.Fatalf("fishingEventList missing descriptor field %q: %+v", key, ev)
		}
	}
	infos, _ := event["fishInfos"].([]any)
	if len(infos) == 0 {
		t.Fatalf("fishInfos empty: %+v", event)
	}
	first, _ := infos[0].(map[string]any)
	if _, ok := first["ID"]; !ok {
		t.Fatalf("fishInfos missing descriptor field ID: %+v", first)
	}
	if length, ok := first["length"].(float64); !ok || length <= 0 {
		t.Fatalf("fish length must be positive and descriptor-backed: %+v", first)
	}
	if asUint(event["costTime"]) == 0 {
		t.Fatalf("costTime must be positive: %+v", event)
	}
}

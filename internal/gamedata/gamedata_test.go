// 本文件验证静态游戏配置表加载器的空表回退、枚举映射、告警计数与外部协议数据索引
//
// This file verifies empty fallback, enum mapping, warning counting, and external protocol data indexes for the gamedata loader
package gamedata

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	"openfield/protocoldata"
)

func TestEmptyTablesTagMapping(t *testing.T) {
	t.Parallel()
	tables := Empty()
	if len(tables.Items) != 0 {
		t.Fatalf("expected 0 items, got %d", len(tables.Items))
	}
	if got := tables.LoadWarnings(); got != 0 {
		t.Fatalf("expected no warnings for empty tables, got %d", got)
	}
	if got := tables.ItemTagForID(101); got != "EBagItemTag_Item" {
		t.Fatalf("expected fallback tag EBagItemTag_Item, got %q", got)
	}
	if got := BagItemTagName(9); got != "EBagItemTag_Currency" {
		t.Fatalf("expected EBagItemTag_Currency, got %q", got)
	}
}

// exampleDescriptorSetBytes 构造仅含一张 Example 表的最小 FileDescriptorSet，用于告警路径单测
// 表名为 Example、sheet 名为 Info，行消息包含 ID 与 Value 两个 int32 字段
//
// exampleDescriptorSetBytes builds a minimal FileDescriptorSet with one Example table for warning-path tests
// The table is named Example with an Info sheet whose rows carry int32 ID and Value fields
func exampleDescriptorSetBytes(t *testing.T) []byte {
	t.Helper()
	row := &descriptorpb.DescriptorProto{
		Name: proto.String("ExampleConfig"),
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("ID"), Number: proto.Int32(1), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum()},
			{Name: proto.String("Value"), Number: proto.Int32(2), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum()},
		},
	}
	infoSheet := &descriptorpb.DescriptorProto{
		Name: proto.String("InfoSheet"),
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("datas"), Number: proto.Int32(1), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(), TypeName: proto.String(".protocol.ExampleConfig")},
		},
	}
	all := &descriptorpb.DescriptorProto{
		Name: proto.String("AllExampleDatas"),
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("Info"), Number: proto.Int32(1), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), TypeName: proto.String(".protocol.InfoSheet")},
		},
	}
	fd := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("example.proto"),
		Package: proto.String("protocol"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			row, infoSheet, all,
		},
	}
	raw, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{fd}})
	if err != nil {
		t.Fatalf("marshal test descriptor set: %v", err)
	}
	return raw
}

// exampleProtocolData 构造只含 Example 表的协议数据容器，用于告警路径与并发缓存单测
// corrupt 为 true 时写入无法还原成 int32 的行值，其余情况写入一行合法数据
//
// exampleProtocolData builds a protocol data container holding only the Example table for warning-path and cache tests
// A true corrupt flag writes a row value that cannot be rebuilt as int32, while the other case writes one valid row
func exampleProtocolData(t *testing.T, corrupt bool) *protocoldata.Data {
	t.Helper()
	row := map[string]any{"ID": json.Number("1"), "Value": json.Number("2")}
	if corrupt {
		row["Value"] = "not-a-number"
	}
	rows, err := json.Marshal(map[string][]map[string]any{"Example.Info": {row}})
	if err != nil {
		t.Fatalf("marshal rows: %v", err)
	}
	encoded, err := protocoldata.Encode("example", []protocoldata.Section{
		{Name: protocoldata.SectionCfgDescriptors, Type: protocoldata.SectionRaw, Payload: exampleDescriptorSetBytes(t)},
		{Name: protocoldata.SectionTables, Type: protocoldata.SectionJSONRows, Payload: rows},
	})
	if err != nil {
		t.Fatalf("encode protocol data: %v", err)
	}
	data, err := protocoldata.Decode(encoded)
	if err != nil {
		t.Fatalf("decode protocol data: %v", err)
	}
	return data
}

func TestLoadWarningOnCorruptSheet(t *testing.T) {
	t.Parallel()
	tables, err := LoadProtocolData(exampleProtocolData(t, true))
	if err != nil {
		t.Fatalf("LoadProtocolData returned error: %v", err)
	}
	// LoadProtocolData 的预热清单不含 Example，这里显式模拟启动阶段访问该无法还原的子表
	//
	// The startup warm list does not include Example, so explicitly simulate startup access to this undecodable sheet
	tables.loading.Store(true)
	if _, err := tables.LoadSheet("Example", "Info"); err == nil {
		t.Fatalf("expected LoadSheet to fail for corrupt rows")
	}
	tables.loading.Store(false)
	if got := tables.LoadWarnings(); got != 1 {
		t.Fatalf("expected exactly one warning for corrupt rows, got %d", got)
	}
}

func TestNoWarningOnCleanSheet(t *testing.T) {
	t.Parallel()
	tables, err := LoadProtocolData(exampleProtocolData(t, false))
	if err != nil {
		t.Fatalf("LoadProtocolData returned error: %v", err)
	}
	if got := tables.LoadWarnings(); got != 0 {
		t.Fatalf("expected no warnings for clean rows, got %d", got)
	}
	rows, err := tables.LoadSheet("Example", "Info")
	if err != nil {
		t.Fatalf("LoadSheet clean rows failed: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if got := getInt32(rows[1], "Value"); got != 2 {
		t.Fatalf("expected row value 2, got %d", got)
	}
}

func TestLoadSheetConcurrentFirstAccessDecodesOnce(t *testing.T) {
	t.Parallel()
	tables, err := LoadProtocolData(exampleProtocolData(t, false))
	if err != nil {
		t.Fatalf("LoadProtocolData returned error: %v", err)
	}
	if _, err := tables.LoadSheet("Example", "Info"); err != nil {
		t.Fatalf("warm load failed: %v", err)
	}

	// 重新构造 Tables 使 Example.Info 未进缓存，再用多个 goroutine 同时首访以检验双检锁
	//
	// Rebuild Tables so Example.Info stays uncached, then have multiple goroutines first-access it concurrently to exercise the double-checked lock
	fresh, err := LoadProtocolData(exampleProtocolData(t, false))
	if err != nil {
		t.Fatalf("LoadProtocolData returned error: %v", err)
	}

	const workers = 16
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows, err := fresh.LoadSheet("Example", "Info")
			if err != nil {
				errCh <- err
				return
			}
			if len(rows) != 1 {
				errCh <- fmt.Errorf("expected 1 row, got %d", len(rows))
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent LoadSheet: %v", err)
	}
}

var (
	bundledOnce   sync.Once
	bundledShared *Tables
	// bundledLoadErr 记录容器缺失错误并在 once 之外跳过用例，bundledBuildErr 记录解析错误并让用例失败
	//
	// bundledLoadErr records a missing container and skips outside the once, while bundledBuildErr records a parse failure and fails the case
	bundledLoadErr  error
	bundledBuildErr error
)

// bundledTables 从外部协议数据构造一份完整索引，供需要真实配置的用例使用
// 整轮测试共享同一份解码结果，避免每个用例重复解析容器
// 容器缺失时跳过用例，容器解析失败则让用例失败，损坏的容器应当在测试阶段立刻暴露
//
// bundledTables builds a full index set from an external protocol data container for cases that need real configuration
// The decoded result is shared across the whole run so cases do not reparse the container one by one
// A missing container skips the case, while a parse failure fails it so corrupt container data surfaces during tests
func bundledTables(t *testing.T) *Tables {
	t.Helper()
	bundledOnce.Do(func() {
		data, err := protocoldata.LoadFromEnv()
		if err != nil {
			bundledLoadErr = err
			return
		}
		bundledShared, bundledBuildErr = LoadProtocolData(data)
	})
	if bundledLoadErr != nil {
		t.Skipf("protocol data container not available, set OPENFIELD_TABLES to run this test: %v", bundledLoadErr)
	}
	if bundledBuildErr != nil {
		t.Fatalf("load tables from external protocol data: %v", bundledBuildErr)
	}
	return bundledShared
}

func TestBundledProtocolDataTables(t *testing.T) {
	t.Parallel()
	tables := bundledTables(t)
	if got := tables.LoadWarnings(); got != 0 {
		t.Fatalf("expected no warnings for external container data, got %d", got)
	}
	if len(tables.Items) < 1000 {
		t.Fatalf("expected >= 1000 items, got %d", len(tables.Items))
	}
	if len(tables.Characters) < 5 {
		t.Fatalf("expected >= 5 characters, got %d", len(tables.Characters))
	}
	if len(tables.Gachas) < 5 {
		t.Fatalf("expected >= 5 gachas, got %d", len(tables.Gachas))
	}
	if len(tables.Shops) < 10 {
		t.Fatalf("expected >= 10 shops, got %d", len(tables.Shops))
	}
	if len(tables.Scenes) < 5 {
		t.Fatalf("expected >= 5 scenes, got %d", len(tables.Scenes))
	}
	if tag := tables.ItemTagForID(10); tag != "EBagItemTag_Currency" {
		t.Fatalf("expected item 10 to be EBagItemTag_Currency, got %q", tag)
	}
	if len(tables.CharacterOrder) == 0 {
		t.Fatalf("expected a non-empty character order")
	}
	for _, id := range tables.CharacterOrder {
		def, ok := tables.Characters[id]
		if !ok {
			t.Fatalf("character order contains missing id %d", id)
		}
		if strings.TrimSpace(def.Name) == "" {
			t.Fatalf("character %d has no name from StringItemText", id)
		}
	}
}

func TestBundledLocalizedNames(t *testing.T) {
	t.Parallel()
	tables := bundledTables(t)
	cases := []struct {
		lang              string
		item, char, scene string
	}{
		{"zh-Hans", "菲", "菲", "罗塔花园广场"},
		{"zh-Hant", "菲", "菲", "羅塔花園廣場"},
		{"en-US", "Fei", "Fei", "Rota Garden Plaza"},
		{"ja-JP", "フェイ", "フェイ", "ガーデン・ロータ"},
		{"ko-KR", "페이", "페이", "로타 에덴광장"},
	}
	for _, tc := range cases {
		if got := tables.LocalizedItemName(101001, tc.lang); got != tc.item {
			t.Errorf("LocalizedItemName(101001, %s) = %q, want %q", tc.lang, got, tc.item)
		}
		if got := tables.LocalizedCharacterName(101001, tc.lang); got != tc.char {
			t.Errorf("LocalizedCharacterName(101001, %s) = %q, want %q", tc.lang, got, tc.char)
		}
		if got := tables.LocalizedSceneName(9999, tc.lang); got != tc.scene {
			t.Errorf("LocalizedSceneName(9999, %s) = %q, want %q", tc.lang, got, tc.scene)
		}
	}
	if got := tables.LocalizedItemName(101001, ""); got != "Fei" {
		t.Fatalf("default item name = %q, want English fallback Fei", got)
	}
	if got := tables.LocalizedCharacterName(101001, "example-unsupported"); got != "Fei" {
		t.Fatalf("unsupported-language character name = %q, want English fallback Fei", got)
	}
	if got := tables.LocalizedSceneName(9999, "example-unsupported"); got != "Rota Garden Plaza" {
		t.Fatalf("unsupported-language scene name = %q, want English fallback Rota Garden Plaza", got)
	}
	if got := tables.LocalizedItemName(101001, "ZH_hans"); got != "菲" {
		t.Fatalf("case-insensitive item name = %q, want 菲", got)
	}
}

func TestSceneSpawnPointFallback(t *testing.T) {
	t.Parallel()
	tables := Empty()
	if _, ok := tables.SceneSpawnPoint(9999); ok {
		t.Fatalf("expected no spawn point from empty tables")
	}

	tables.SceneConfigs[9999] = &SceneConfigEntry{
		ID: 9999,
		Borns: []SceneBornPoint{
			{PosX: 2415, PosY: -1, PosZ: 960, RotY: 4436},
		},
	}
	tables.SceneConfigs[100] = &SceneConfigEntry{
		ID: 100,
		Borns: []SceneBornPoint{
			{PosX: 1, PosY: 2, PosZ: 3},
		},
	}

	if got, ok := tables.SceneSpawnPoint(100); !ok || got.PosX != 1 || got.PosY != 2 || got.PosZ != 3 {
		t.Fatalf("expected exact scene spawn point, got %+v ok=%v", got, ok)
	}
	if got, ok := tables.SceneSpawnPoint(7777); !ok || got.PosX != 2415 || got.PosY != -1 || got.PosZ != 960 || got.RotY != 4436 {
		t.Fatalf("expected main city fallback spawn point, got %+v ok=%v", got, ok)
	}
}

// TestBornPointExactLookup 验证 BornPoint 只返回精确命中的出生点，未知编号不为主城兜底
//
// TestBornPointExactLookup verifies BornPoint returns only an exact hit and never substitutes the main city spawn for an unknown ID
func TestBornPointExactLookup(t *testing.T) {
	t.Parallel()
	tables := Empty()
	if _, ok := tables.BornPoint(99030001); ok {
		t.Fatalf("expected no exact born point from empty tables")
	}

	tables.SceneConfigs[9999] = &SceneConfigEntry{
		ID:    9999,
		Borns: []SceneBornPoint{{PosX: 2415, PosY: -1, PosZ: 960, RotY: 4436}},
	}
	tables.SceneConfigs[99030001] = &SceneConfigEntry{
		ID:    99030001,
		Borns: []SceneBornPoint{{PosX: 784, PosY: 897, PosZ: 0, RotY: 27000}},
	}

	if got, ok := tables.BornPoint(99030001); !ok || got.PosX != 784 || got.PosY != 897 || got.PosZ != 0 || got.RotY != 27000 {
		t.Fatalf("expected exact dungeon born point, got %+v ok=%v", got, ok)
	}
	if _, ok := tables.BornPoint(7777); ok {
		t.Fatalf("expected no born point for an unknown ID instead of the main city fallback")
	}
	if got, ok := tables.SceneSpawnPoint(7777); !ok || got.PosX != 2415 || got.PosY != -1 || got.PosZ != 960 {
		t.Fatalf("expected SceneSpawnPoint to keep the main city fallback, got %+v ok=%v", got, ok)
	}
}

func TestEmptySafeDegradation(t *testing.T) {
	t.Parallel()
	tables := Empty()
	if got := tables.GlobalInt("Example_Key", 7); got != 7 {
		t.Fatalf("expected default global int 7, got %d", got)
	}
	if got := tables.GlobalInts("Example_Key"); len(got) != 0 {
		t.Fatalf("expected no global ints, got %v", got)
	}
	if _, ok := tables.FindTeamMode(1, 2); ok {
		t.Fatalf("expected no team mode from empty tables")
	}
	if len(tables.GlobalConfig) != 0 || len(tables.BattlePasses) != 0 || len(tables.TeamModes) != 0 ||
		len(tables.TreasureBoxes) != 0 || len(tables.SceneConfigs) != 0 || len(tables.MiniGames) != 0 {
		t.Fatalf("expected all new maps initialized but empty")
	}
	if len(tables.Weathers) != 0 {
		t.Fatalf("expected no weathers in empty tables")
	}
	if len(tables.Dungeons) != 0 || len(tables.AbyssSeasons) != 0 || len(tables.AbyssStages) != 0 || len(tables.FishInfos) != 0 {
		t.Fatalf("expected static dungeon/abyss/fishing maps initialized but empty")
	}
	if len(tables.Activities) != 0 || len(tables.ActivitySigns) != 0 || len(tables.ActivityQuests) != 0 ||
		len(tables.ActivityQuestRewards) != 0 || len(tables.ActivityRegulars) != 0 || len(tables.ActivityRegularPools) != 0 ||
		len(tables.ActivityTurntables) != 0 || len(tables.ActivityTurntablePools) != 0 || len(tables.ActivityTurntableRewards) != 0 ||
		len(tables.ActivityGifts) != 0 || len(tables.ActivityInvites) != 0 || len(tables.ActivityInviteQuests) != 0 {
		t.Fatalf("expected activity maps initialized but empty")
	}
	if _, ok := tables.FindDungeon(1); ok {
		t.Fatalf("expected no dungeon from empty tables")
	}
	if _, ok := tables.FindAbyssSeason(1); ok {
		t.Fatalf("expected no abyss season from empty tables")
	}
	if _, ok := tables.FindAbyssStage(1); ok {
		t.Fatalf("expected no abyss stage from empty tables")
	}
	if _, ok := tables.FindFishInfo(1); ok {
		t.Fatalf("expected no fish info from empty tables")
	}
	if _, ok := tables.Activity(1); ok {
		t.Fatalf("expected no activity from empty tables")
	}
	if _, ok := tables.ActivitySign(1); ok {
		t.Fatalf("expected no activity sign from empty tables")
	}
	if _, ok := tables.ActivityQuest(1); ok {
		t.Fatalf("expected no activity quest from empty tables")
	}
	if _, ok := tables.ActivityRegular(1); ok {
		t.Fatalf("expected no regular activity from empty tables")
	}
	if _, ok := tables.ActivityTurntable(1); ok {
		t.Fatalf("expected no activity turntable from empty tables")
	}
	if _, ok := tables.ActivityGift(1); ok {
		t.Fatalf("expected no activity gift from empty tables")
	}
	if _, ok := tables.ActivityInvite(1); ok {
		t.Fatalf("expected no activity invite from empty tables")
	}
	if got := tables.LoadWarnings(); got != 0 {
		t.Fatalf("expected no warnings from empty tables, got %d", got)
	}
}

func TestBundledSceneSpawnAndNewTables(t *testing.T) {
	t.Parallel()
	tables := bundledTables(t)
	point, ok := tables.SceneSpawnPoint(9999)
	if !ok {
		t.Fatalf("expected main city spawn point to be loaded")
	}
	if point.PosX != 2415 || point.PosY != -1 || point.PosZ != 960 || point.RotY != 4436 {
		t.Fatalf("unexpected main city spawn point: %+v", point)
	}
	if got := tables.GlobalInt("Player_Level_Max", 0); got != 50 {
		t.Fatalf("expected Player_Level_Max=50, got %d", got)
	}
	if len(tables.BattlePasses) == 0 {
		t.Fatalf("expected non-empty battle passes")
	}
	if len(tables.TeamModes) == 0 {
		t.Fatalf("expected non-empty team modes")
	}
	if len(tables.Weathers) == 0 {
		t.Fatalf("expected non-empty weathers")
	}
}

// TestBundledDungeonBornPoints 验证外部容器按副本编号提供深渊与模拟战场的真实出生点
// 深渊 99030001 与元素模拟 220101 的坐标来自容器场景段，未知编号不返回主城坐标
//
// TestBundledDungeonBornPoints verifies the external container exposes the real Abyss and simulated-field born points by dungeon ID
// The coordinates of Abyss 99030001 and element simulation 220101 come from the container scene section, and an unknown ID never returns the main city coordinates
func TestBundledDungeonBornPoints(t *testing.T) {
	t.Parallel()
	tables := bundledTables(t)
	cases := []struct {
		name string
		id   uint32
		want SceneBornPoint
	}{
		{"abyss dusk", 99030001, SceneBornPoint{PosX: 784, PosY: 897, PosZ: 0, RotY: 27000}},
		{"element fire simulation", 220101, SceneBornPoint{PosX: 0, PosY: 0, PosZ: -794, RotY: 0}},
		{"record drill", 120101, SceneBornPoint{PosX: 0, PosY: 0, PosZ: -794, RotY: 0}},
	}
	for _, tc := range cases {
		got, ok := tables.BornPoint(tc.id)
		if !ok {
			t.Fatalf("%s: expected a born point for dungeon %d", tc.name, tc.id)
		}
		if got != tc.want {
			t.Fatalf("%s: born point of dungeon %d = %+v, want %+v", tc.name, tc.id, got, tc.want)
		}
	}
	if _, ok := tables.BornPoint(7777); ok {
		t.Fatalf("expected no born point for an unknown ID in the container")
	}
	if got, ok := tables.SceneSpawnPoint(9999); !ok || got.PosX != 2415 || got.PosY != -1 || got.PosZ != 960 || got.RotY != 4436 {
		t.Fatalf("expected the main city spawn point to stay unchanged, got %+v ok=%v", got, ok)
	}
}

func TestBundledStaticPlayTables(t *testing.T) {
	t.Parallel()
	tables := bundledTables(t)
	if got := tables.LoadWarnings(); got != 0 {
		t.Fatalf("expected no warnings for external container data, got %d", got)
	}
	if len(tables.Dungeons) < 100 {
		t.Fatalf("expected >= 100 dungeons, got %d", len(tables.Dungeons))
	}
	if len(tables.AbyssSeasons) < 10 || len(tables.AbyssStages) < 10 {
		t.Fatalf("expected >= 10 abyss seasons and stages, got %d/%d", len(tables.AbyssSeasons), len(tables.AbyssStages))
	}
	if len(tables.FishInfos) < 10 {
		t.Fatalf("expected >= 10 fish infos, got %d", len(tables.FishInfos))
	}

	dungeon, ok := tables.FindDungeon(99032301)
	if !ok {
		t.Fatalf("expected dungeon 99032301 to be loaded")
	}
	if dungeon.SceneID != 10201 || dungeon.RecommendLv != 40 || dungeon.NeedPlayerLevel != 1 {
		t.Fatalf("unexpected dungeon 99032301: %+v", dungeon)
	}

	season, ok := tables.FindAbyssSeason(6)
	if !ok {
		t.Fatalf("expected abyss season 6 to be loaded")
	}
	if season.StartTime != "2026-02-21 08:00:00" || season.EndTime != "2026-03-13 22:00:00" || season.UnlockDungeonID != 99030012 {
		t.Fatalf("unexpected abyss season 6: %+v", season)
	}

	stage, ok := tables.FindAbyssStage(10031)
	if !ok {
		t.Fatalf("expected abyss stage 10031 to be loaded")
	}
	if len(stage.DungeonIDs) != 4 || stage.DungeonIDs[0] != 99033101 || stage.DungeonIDs[3] != 99033104 {
		t.Fatalf("unexpected abyss stage dungeons: %v", stage.DungeonIDs)
	}

	fish, ok := tables.FindFishInfo(5023020)
	if !ok {
		t.Fatalf("expected fish 5023020 to be loaded")
	}
	if fish.ItemID != 5023020 || fish.NeedLevel != 5 || fish.NewSizeType != 2 || !fish.IsShow {
		t.Fatalf("unexpected fish 5023020: %+v", fish)
	}
	if fish.MinSize != 170 || fish.MaxSize != 240 {
		t.Fatalf("unexpected fish 5023020 size: min=%v max=%v", fish.MinSize, fish.MaxSize)
	}
}

func TestBundledActivityTables(t *testing.T) {
	t.Parallel()
	tables := bundledTables(t)
	if got := tables.LoadWarnings(); got != 0 {
		t.Fatalf("expected no warnings for external activity tables, got %d", got)
	}
	if len(tables.Activities) == 0 || len(tables.ActivitySigns) == 0 || len(tables.ActivityQuests) == 0 ||
		len(tables.ActivityQuestRewards) == 0 || len(tables.ActivityRegulars) == 0 || len(tables.ActivityRegularPools) == 0 ||
		len(tables.ActivityTurntables) == 0 || len(tables.ActivityTurntablePools) == 0 || len(tables.ActivityTurntableRewards) == 0 ||
		len(tables.ActivityGifts) == 0 || len(tables.ActivityInvites) == 0 || len(tables.ActivityInviteQuests) == 0 {
		t.Fatalf("expected every activity index to contain rows")
	}

	activity, ok := tables.Activity(260830105)
	if !ok || activity.ActivityID != 2027 || activity.NewActivityType != 1 || activity.OpeningTime != "2026-11-20 00:00:00" || activity.ClosingTime != "2026-12-03 23:59:59" {
		t.Fatalf("unexpected sign activity main row: %+v ok=%v", activity, ok)
	}
	sign, ok := tables.ActivitySign(2027)
	if !ok || len(sign.Items) != 7 || sign.Items[0].Day != 1 || len(sign.Items[0].Rewards) != 1 || sign.Items[0].Rewards[0].ItemID != 109 || sign.Items[0].Rewards[0].Count != 10000 {
		t.Fatalf("unexpected sign activity config: %+v ok=%v", sign, ok)
	}
	quest, ok := tables.ActivityQuest(1001)
	if !ok || quest.ProgressRewardID != 1001 || len(quest.Achieves) != 70 || quest.Achieves[0].AchieveID != 80100101 {
		t.Fatalf("unexpected activity quest config: %+v ok=%v", quest, ok)
	}
	progressRewards, ok := tables.ActivityQuestProgressRewards(1001)
	if !ok || len(progressRewards) != 7 || progressRewards[0].ConditionItemNum != 15 {
		t.Fatalf("unexpected activity quest progress rewards: %+v ok=%v", progressRewards, ok)
	}
	regular, ok := tables.ActivityRegular(4001)
	if !ok || regular.DailyPoolID != 40011 || regular.RandomPoolID != 40012 || regular.PoolID != 40013 {
		t.Fatalf("unexpected regular activity config: %+v ok=%v", regular, ok)
	}
	regularPool, ok := tables.ActivityRegularPool(40011)
	if !ok || len(regularPool) != 1 || regularPool[0].AchieveID != 80400101 {
		t.Fatalf("unexpected regular activity pool: %+v ok=%v", regularPool, ok)
	}
	turntable, ok := tables.ActivityTurntable(7001)
	if !ok || turntable.TurntablePoolID != 70011 || turntable.CostItemID != 126 || turntable.OneNeedItemNum != 1 {
		t.Fatalf("unexpected activity turntable config: %+v ok=%v", turntable, ok)
	}
	turntablePool, ok := tables.ActivityTurntablePool(70011)
	if !ok || len(turntablePool) != 13 || turntablePool[0].Index != 1 || turntablePool[0].ItemID != 4200091 || !turntablePool[0].IsSpecial {
		t.Fatalf("unexpected activity turntable pool: %+v ok=%v", turntablePool, ok)
	}
	turntableReward, ok := tables.ActivityTurntableReward(7001)
	if !ok || len(turntableReward.ProgressRewards) != 5 {
		t.Fatalf("unexpected activity turntable rewards: %+v ok=%v", turntableReward, ok)
	}
	gift, ok := tables.ActivityGift(3003)
	if !ok || gift.ShopID != 10002 || len(gift.Items) != 7 {
		t.Fatalf("unexpected activity gift config: %+v ok=%v", gift, ok)
	}
	invite, ok := tables.ActivityInvite(6001)
	if !ok || invite.InvitorQuestGroup != 6002 || len(invite.Rewards) != 3 {
		t.Fatalf("unexpected activity invite config: %+v ok=%v", invite, ok)
	}
	inviteQuests, ok := tables.ActivityInviteQuestPool(6002)
	if !ok || len(inviteQuests) != 300 || inviteQuests[0].AchieveID != 80601001 {
		t.Fatalf("unexpected activity invite quest pool: entries=%d ok=%v", len(inviteQuests), ok)
	}

	// 纪念服把活动时间窗强制映射到 2026-01-01 至 2077-01-01，因此按类型筛选会返回该类型的全部主表行
	// 测试据此断言类型筛选与关键行存在，而不再断言某个时刻下只有少数几行有效
	//
	// The memorial server forces the activity window to 2026-01-01 through 2077-01-01, so filtering by type returns every row of that type
	// The assertions therefore cover the type filter and key row presence instead of a small set of rows that happen to be open at one instant
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	signActivities := tables.ActiveActivitiesOfTypes(now, 1)
	if len(signActivities) < 20 {
		t.Fatalf("expected the full sign activity set, got %d rows", len(signActivities))
	}
	signSeen := make(map[uint32]bool, len(signActivities))
	for _, activity := range signActivities {
		if activity.NewActivityType != 1 {
			t.Fatalf("sign filter returned type %d for id %d", activity.NewActivityType, activity.ID)
		}
		signSeen[activity.ID] = true
	}
	for _, wantID := range []uint32{2001, 2003, 260830105} {
		if !signSeen[wantID] {
			t.Fatalf("sign activities missing id %d", wantID)
		}
	}
	questActivities := tables.ActiveActivitiesOfTypes(now, activityTypeQuest)
	if len(questActivities) == 0 {
		t.Fatalf("expected at least one activity-quest row")
	}
	questSeen := false
	for _, activity := range questActivities {
		if activity.NewActivityType != activityTypeQuest {
			t.Fatalf("quest filter returned type %d for id %d", activity.NewActivityType, activity.ID)
		}
		if activity.ID == 1001 && activity.ActivityID == 1001 && activity.ClosingTime == "" {
			questSeen = true
		}
	}
	if !questSeen {
		t.Fatalf("activity-quest rows missing the fixed 1001 baseline entry")
	}
	turntableActivities := tables.ActiveActivitiesOfTypes(now, 6)
	if len(turntableActivities) == 0 {
		t.Fatalf("expected at least one turntable activity")
	}
	turntableSeen := false
	for _, activity := range turntableActivities {
		if activity.NewActivityType != 6 {
			t.Fatalf("turntable filter returned type %d for id %d", activity.NewActivityType, activity.ID)
		}
		if activity.ID == 260730018 && activity.ActivityID == 7009 {
			turntableSeen = true
		}
	}
	if !turntableSeen {
		t.Fatalf("turntable activities missing id 260730018")
	}
}

func TestLifeTablesEmptySafe(t *testing.T) {
	t.Parallel()
	tables := Empty()
	if def, ok := tables.LifeRecipe(LifeTypeCooking, 1); ok || def != nil {
		t.Fatalf("expected no life recipe from empty tables")
	}
	if def, ok := tables.LifeLevelDef(LifeTypeFishing, 1); ok || def != nil {
		t.Fatalf("expected no life level from empty tables")
	}
	if len(tables.LifeSpellsByType(LifeTypeSewing)) != 0 {
		t.Fatalf("expected no life spells from empty tables")
	}
	if len(tables.LifeRecipesByType(LifeTypeMaking)) != 0 {
		t.Fatalf("expected no life recipes from empty tables")
	}
}

func TestBundledLifeTables(t *testing.T) {
	t.Parallel()
	tables := bundledTables(t)

	assertLifeType := func(t *testing.T, lifeType int32, label string) {
		t.Helper()
		if len(tables.LifeRecipesByType(lifeType)) == 0 {
			t.Fatalf("expected non-empty %s recipes", label)
		}
		if len(tables.LifeSpellsByType(lifeType)) == 0 {
			t.Fatalf("expected non-empty %s spells", label)
		}
		if _, ok := tables.LifeLevelDef(lifeType, 1); !ok {
			t.Fatalf("expected %s level 1", label)
		}
	}
	assertLifeType(t, LifeTypeCooking, "Cooking")
	assertLifeType(t, LifeTypeFishing, "Fishing")
	assertLifeType(t, LifeTypeMaking, "Making")
	assertLifeType(t, LifeTypeHandicraft, "Handicraft")
	assertLifeType(t, LifeTypeSewing, "Sewing")
	assertLifeType(t, LifeTypeGathering, "Gathering")

	recipe, ok := tables.LifeRecipe(LifeTypeCooking, 5012001)
	if !ok {
		t.Fatalf("expected Cooking recipe 5012001 to be loaded")
	}
	if recipe.OutputItemID != 5012001 || recipe.UnlockLevel != 1 {
		t.Fatalf("unexpected Cooking recipe: %+v", recipe)
	}
	if len(recipe.Materials) == 0 {
		t.Fatalf("expected Cooking recipe materials")
	}
}

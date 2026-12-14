// 本文件验证六张生活等级表的等级成就条件解析，覆盖等级连续性、条件字段完整性与关键等级的目标次数
// 用例从外部协议数据读取，成就 ID 与目标次数以表内值为准
//
// This file verifies level-achievement condition parsing for the six life level tables, covering level continuity, condition field completeness, and key target counts
// The cases read an external protocol data container, and achievement IDs and target counts follow the table values
package gamedata

import "testing"

func lifeLevelQuestsByID(t *testing.T, tables *Tables, lifeType int32, level uint32) map[uint32]LifeLevelQuestDef {
	t.Helper()
	def, ok := tables.LifeLevelDef(lifeType, level)
	if !ok || def == nil {
		t.Fatalf("lifeType %d level %d config missing", lifeType, level)
	}
	out := make(map[uint32]LifeLevelQuestDef, len(def.Quests))
	for _, quest := range def.Quests {
		out[quest.AchieveConditionID] = quest
	}
	return out
}

func TestLifeLevelQuestsParsed(t *testing.T) {
	t.Parallel()
	tables := bundledTables(t)
	lifeTypes := []int32{LifeTypeCooking, LifeTypeFishing, LifeTypeMaking, LifeTypeHandicraft, LifeTypeSewing, LifeTypeGathering}
	for _, lifeType := range lifeTypes {
		defs := tables.LifeLevelDefs(lifeType)
		if len(defs) == 0 {
			t.Fatalf("lifeType %d has no level config", lifeType)
		}
		if defs[0].Level != 1 {
			t.Fatalf("lifeType %d first level = %d want 1", lifeType, defs[0].Level)
		}
		for i := 1; i < len(defs); i++ {
			if defs[i].Level <= defs[i-1].Level {
				t.Fatalf("lifeType %d levels not ascending: %d after %d", lifeType, defs[i].Level, defs[i-1].Level)
			}
		}
		// 采集表没有等级成就条件，其余五张表必须解析出条件，否则等级面板没有进度可显示
		//
		// The gathering table has no level-achievement condition, while the other five tables must yield conditions or the level panel has no progress to show
		total := 0
		for _, def := range defs {
			total += len(def.Quests)
			for _, quest := range def.Quests {
				if quest.AchieveConditionID == 0 {
					t.Fatalf("lifeType %d level %d has a condition without achievement ID", lifeType, def.Level)
				}
				cond, ok := tables.Achieves[quest.AchieveConditionID]
				if !ok {
					t.Fatalf("lifeType %d level %d condition %d has no Achieve row", lifeType, def.Level, quest.AchieveConditionID)
				}
				if cond.CondType == 0 {
					t.Fatalf("lifeType %d condition %d has no condition type", lifeType, quest.AchieveConditionID)
				}
				if quest.CompleteLimit == 0 {
					t.Fatalf("lifeType %d condition %d has no CompleteLimit", lifeType, quest.AchieveConditionID)
				}
			}
		}
		if lifeType != LifeTypeGathering && total == 0 {
			t.Fatalf("lifeType %d parsed no level-achievement condition", lifeType)
		}
	}
}

func TestLifeLevelQuestsTargets(t *testing.T) {
	t.Parallel()
	tables := bundledTables(t)
	cases := []struct {
		lifeType int32
		level    uint32
		want     map[uint32]uint32
	}{
		{LifeTypeCooking, 1, map[uint32]uint32{100110101: 20, 100110102: 10, 100110103: 15, 100110104: 15}},
		{LifeTypeFishing, 1, map[uint32]uint32{100210101: 20, 100210102: 20, 100210103: 20, 100210104: 20, 100210105: 10, 100210106: 10}},
	}
	for _, c := range cases {
		got := lifeLevelQuestsByID(t, tables, c.lifeType, c.level)
		for id, limit := range c.want {
			quest, ok := got[id]
			if !ok {
				t.Fatalf("lifeType %d level %d missing condition %d", c.lifeType, c.level, id)
			}
			if quest.CompleteLimit != limit {
				t.Fatalf("lifeType %d condition %d CompleteLimit = %d want %d", c.lifeType, id, quest.CompleteLimit, limit)
			}
			if quest.Proficiency == 0 {
				t.Fatalf("lifeType %d condition %d has no Proficiency", c.lifeType, id)
			}
		}
	}
}

func TestLifeLevelQuestsMissingConditionSkipped(t *testing.T) {
	t.Parallel()
	empty := Empty()
	empty.LifeLevels[LifeTypeCooking] = make(map[uint32]*LifeLevelDef)
	// 直接构造解析后的形态，loadLifeLevels 会跳过空 AchieveConditionID 的条件，查询侧因此只看到空列表
	//
	// Build the parsed shape directly, since loadLifeLevels skips conditions with an empty achievement ID and the query side therefore sees an empty list
	empty.LifeLevels[LifeTypeCooking][1] = &LifeLevelDef{ID: 1, LifeType: LifeTypeCooking, Level: 1}
	if defs := empty.LifeLevelDefs(LifeTypeCooking); len(defs) != 1 || len(defs[0].Quests) != 0 {
		t.Fatalf("unexpected level config: %+v", defs)
	}
	if defs := empty.LifeLevelDefsUpTo(LifeTypeCooking, 0); len(defs) != 0 {
		t.Fatalf("level cap 0 must return no level config, got %d", len(defs))
	}
	if defs := empty.LifeLevelDefsUpTo(LifeTypeCooking, 1); len(defs) != 1 {
		t.Fatalf("level cap 1 must return one level config, got %d", len(defs))
	}
	if defs := empty.LifeLevelDefsUpTo(LifeTypeFishing, 1); len(defs) != 0 {
		t.Fatalf("lifeType without level config must return nothing, got %d", len(defs))
	}
}

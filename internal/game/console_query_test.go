// 本文件验证控制台静态表查询接口的角色可见性、关键词过滤与道具全量分页顺序
// 测试直接构造内存 Tables，不依赖外部协议数据容器
//
// This file verifies character visibility, keyword filtering, and full item pagination order for the console static-table queries
// Tests build in-memory Tables directly and do not depend on an external protocol data container
package game

import (
	"testing"

	"openfield/internal/gamedata"
)

func TestListCharactersAndItemsForConsole(t *testing.T) {
	t.Parallel()
	tables := gamedata.Empty()
	tables.Characters[1] = gamedata.CharacterDef{ID: 1, Name: "ExampleAlpha", IsShow: true}
	tables.Characters[2] = gamedata.CharacterDef{ID: 2, Name: "ExampleBeta", IsShow: true}
	tables.Characters[3] = gamedata.CharacterDef{ID: 3, Name: "ExampleHidden", IsShow: false}
	tables.CharacterOrder = []uint32{1, 2, 3}
	tables.Items[7] = gamedata.ItemDef{ID: 7, Name: "ExampleSword", BagItemTag: 10}
	tables.Items[5] = gamedata.ItemDef{ID: 5, Name: "ExampleCoin", BagItemTag: 9}
	e := &Engine{tables: tables}

	characters := e.ListCharacters("", "")
	if len(characters) != 3 || characters[0].ID != 1 || characters[1].ID != 2 || characters[2].ID != 3 {
		t.Fatalf("characters = %+v, want IDs 1, 2, and 3", characters)
	}
	filtered := e.ListCharacters("beta", "")
	if len(filtered) != 1 || filtered[0].ID != 2 {
		t.Fatalf("filtered characters = %+v, want ID 2", filtered)
	}

	items := e.ListItems("", "")
	if len(items) != 2 || items[0].ID != 5 || items[1].ID != 7 {
		t.Fatalf("items = %+v, want ascending IDs 5 and 7", items)
	}
	currency := e.ListItems("currency", "")
	if len(currency) != 1 || currency[0].ID != 5 {
		t.Fatalf("currency items = %+v, want ID 5", currency)
	}
}

func TestLocalizedConsoleQueries(t *testing.T) {
	t.Parallel()
	e := &Engine{tables: sharedClientTables(t)}

	zhScenes := e.ListScenes("罗塔花园广场", "zh-Hans")
	if len(zhScenes) != 1 || zhScenes[0].ID != 9999 || zhScenes[0].DisplayName != "罗塔花园广场" {
		t.Fatalf("zh-Hans scene query = %+v, want 9999 罗塔花园广场", zhScenes)
	}
	if got := e.ListScenes("Rota Garden Plaza", "zh-Hans"); len(got) != 0 {
		t.Fatalf("zh-Hans scene search must not match the English name: %+v", got)
	}
	enScenes := e.ListScenes("Rota Garden Plaza", "en-US")
	if len(enScenes) != 1 || enScenes[0].ID != 9999 {
		t.Fatalf("en-US scene query = %+v, want 9999", enScenes)
	}

	zhCharacters := e.ListCharacters("菲", "zh-Hans")
	if !containsCharacter(zhCharacters, 101001, "菲") {
		t.Fatalf("zh-Hans character query = %+v, want 101001 菲", zhCharacters)
	}
	enCharacters := e.ListCharacters("Fei", "en-US")
	if !containsCharacter(enCharacters, 101001, "Fei") {
		t.Fatalf("en-US character query = %+v, want 101001 Fei", enCharacters)
	}

	zhItems := e.ListItems("菲", "zh-Hans")
	if !containsItem(zhItems, 101001, "菲") {
		t.Fatalf("zh-Hans item query = %+v, want 101001 菲", zhItems)
	}
	enItems := e.ListItems("Fei", "en-US")
	if !containsItem(enItems, 101001, "Fei") {
		t.Fatalf("en-US item query = %+v, want 101001 Fei", enItems)
	}
}

func containsCharacter(rows []CharacterSummary, id uint32, name string) bool {
	for _, row := range rows {
		if row.ID == id && row.Name == name {
			return true
		}
	}
	return false
}

func containsItem(rows []ItemSummary, id uint32, name string) bool {
	for _, row := range rows {
		if row.ID == id && row.Name == name {
			return true
		}
	}
	return false
}

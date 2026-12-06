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
	tables := gamedata.Empty()
	tables.Characters[1] = gamedata.CharacterDef{ID: 1, Name: "ExampleAlpha", IsShow: true}
	tables.Characters[2] = gamedata.CharacterDef{ID: 2, Name: "ExampleBeta", IsShow: true}
	tables.Characters[3] = gamedata.CharacterDef{ID: 3, Name: "ExampleHidden", IsShow: false}
	tables.CharacterOrder = []uint32{1, 2, 3}
	tables.Items[7] = gamedata.ItemDef{ID: 7, Name: "ExampleSword", BagItemTag: 10}
	tables.Items[5] = gamedata.ItemDef{ID: 5, Name: "ExampleCoin", BagItemTag: 9}
	e := &Engine{tables: tables}

	characters := e.ListCharacters("")
	if len(characters) != 2 || characters[0].ID != 1 || characters[1].ID != 2 {
		t.Fatalf("visible characters = %+v, want IDs 1 and 2", characters)
	}
	filtered := e.ListCharacters("beta")
	if len(filtered) != 1 || filtered[0].ID != 2 {
		t.Fatalf("filtered characters = %+v, want ID 2", filtered)
	}

	items := e.ListItems("")
	if len(items) != 2 || items[0].ID != 5 || items[1].ID != 7 {
		t.Fatalf("items = %+v, want ascending IDs 5 and 7", items)
	}
	currency := e.ListItems("currency")
	if len(currency) != 1 || currency[0].ID != 5 {
		t.Fatalf("currency items = %+v, want ID 5", currency)
	}
}

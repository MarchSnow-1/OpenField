// 本文件对 1397 钓鱼请求做回归测试，校验 1398 事件列表引用 Fishing.FishingEvent 配置并覆盖完整钓鱼闭环
//
// This file regression-tests the 1397 fishing request, checking that the 1398 event list references Fishing.FishingEvent config and covers the full fishing loop
package game_test

import (
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"

	"openfield/internal/gamedata"
)

// TestFishingEventListFromConfig 校验事件 ID 与 Index 来自同一条钓鱼事件配置，并完成整轮钓鱼
// 测试使用不匹配任何配方的钓点，验证回包事件列表仍引用有效配置行
//
// TestFishingEventListFromConfig checks that the event ID and Index come from the same configured row and completes a whole round
// The test uses a pond that matches no recipe to verify the reply's event list still references a valid configured row
func TestFishingEventListFromConfig(t *testing.T) {
	t.Parallel()
	tables, reg, st, e := lifeTestSetup(t)
	fish := tables.LifeRecipesByType(gamedata.LifeTypeFishing)
	if len(fish) == 0 {
		t.Skip("no fishing life recipes in loaded tables")
	}
	rows, err := tables.LoadSheet("Fishing", "FishingEvent")
	if err != nil || len(rows) == 0 {
		t.Skip("no fishing events in loaded tables")
	}
	c := lifeTestClient(t, reg, e, st, 113, 1014)
	e.SetFishingResultDelay(0)
	if _, _, err := e.GrantItem(c.pid, 5021001, 1); err != nil {
		t.Fatalf("grant bait 5021001: %v", err)
	}

	e.HandleFishing(c.sess, c.packet(1397, map[string]any{
		"is_cancel": false, "fishing_box_id": 5021001, "fishing_rod_id": 1006001, "fishing_pond_id": 1001,
	}))
	frame := c.readUntil(1398)
	body := lifeStrictDecode1398(t, reg, frame)
	if lifeStatus(frame) != "StatusCode_OK" {
		t.Fatalf("1398 rsp = %+v", body)
	}
	if isCancel, ok := body["isCancel"]; ok && isCancel != false {
		t.Fatalf("1398 isCancel = %v want false", isCancel)
	}
	result := lifeMap(body["fishingEventResult"])
	events := lifeSlice(result["fishingEventList"])
	if len(events) != 1 {
		t.Fatalf("fishingEventList must carry one configured event: %+v", result)
	}
	event := lifeMap(events[0])
	eventID, eventIndex := asUint(event["ID"]), asUint(event["index"])
	if eventID == 0 || eventIndex == 0 {
		t.Fatalf("fishing event ID and index must be positive: %+v", event)
	}

	// 事件 ID 必须能查到配置行，Index 必须是该行内的真实条目编号
	//
	// The event ID must resolve to a configured row and the Index must name a real item in that row
	matched := false
	for rowID, row := range rows {
		if rowID <= 0 || uint32(rowID) != eventID || row == nil {
			continue
		}
		itemsField := row.Descriptor().Fields().ByName(protoreflect.Name("FishingEventItems"))
		if itemsField == nil || !itemsField.IsList() {
			continue
		}
		items := row.Get(itemsField).List()
		for i := 0; i < items.Len(); i++ {
			item := items.Get(i).Message()
			indexField := item.Descriptor().Fields().ByName(protoreflect.Name("Index"))
			if indexField != nil && indexField.Kind() == protoreflect.Int32Kind && uint32(item.Get(indexField).Int()) == eventIndex {
				matched = true
			}
		}
	}
	if !matched {
		t.Fatalf("fishing event %d index %d is not a configured FishingEventItems entry", eventID, eventIndex)
	}
	for _, def := range fish {
		if def.ID == eventID || def.OutputItemID == eventID {
			t.Fatalf("fishing event ID must not be a fish or recipe ID: %d", eventID)
		}
	}

	infos := lifeSlice(result["fishInfos"])
	if len(infos) == 0 {
		t.Fatalf("fishInfos empty: %+v", result)
	}
	fishID := asUint(lifeMap(infos[0])["ID"])
	caught := c.readUntil(1374)
	if lifeStatus(caught) != "StatusCode_OK" {
		t.Fatalf("1374 status = %q body = %+v", lifeStatus(caught), caught.body)
	}
	granted := false
	for _, item := range lifeSlice(caught.body["items"]) {
		if asUint(lifeMap(lifeMap(item)["mainItem"])["itemId"]) == fishID {
			granted = true
		}
	}
	if !granted {
		t.Fatalf("1374 did not grant fish %d: %+v", fishID, caught.body)
	}
	proficiency := c.readUntil(1368)
	if lifeStatus(proficiency) != "StatusCode_OK" || asUint(lifeMap(proficiency.body["lifeProficiency"])["proficiencyValue"]) == 0 {
		t.Fatalf("1368 proficiency notice invalid: %+v", proficiency.body)
	}
	achievement := c.readUntil(1378)
	if lifeStatus(achievement) != "StatusCode_OK" {
		t.Fatalf("1378 status = %q body = %+v", lifeStatus(achievement), achievement.body)
	}
}

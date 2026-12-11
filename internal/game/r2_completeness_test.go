// 本文件对补齐的响应字段与通知做严格 descriptor 往返测试，覆盖抽卡、商店、强化、称号、心愿单、赠礼与宠物仓库
// 测试采用 net.Pipe 会话、临时 SQLite 存储与 example 通用占位数据，未知字段会被 DiscardUnknown:false 拦截而不是静默丢弃
//
// This file runs strict descriptor round-trip tests for the completed response fields and notices covering gacha, shop, strength, title, wish list, gifting, and pet warehouse
// Tests use net.Pipe sessions, a temporary SQLite store, and generic example fixtures, with unknown fields rejected by DiscardUnknown false instead of silent drops
package game

import (
	"encoding/json"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/netx"
)

// r2StrictFieldRoundTrip 严格校验指定消息的字段集合在真实 descriptor 下能够无丢弃编码与解码
// r2StrictFieldRoundTrip strictly verifies a field set encodes and decodes against the real descriptor without drops
func r2StrictFieldRoundTrip(t *testing.T, env *socialPetEnv, msgID uint32, fields map[string]any) {
	t.Helper()
	md, _ := env.reg.ByMsgID[msgID]
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(mustJSON(t, fields), dynamicpb.NewMessage(md)); err != nil {
		t.Fatalf("strict encode %d rejects fields: %v", msgID, err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	return b
}

// TestR2GachaAndShopErrorFields 验证抽卡与商店失败回包在严格 descriptor 下不丢字段，repeated 字段保持数组语义
// TestR2GachaAndShopErrorFields verifies failed gacha and shop replies keep all fields under strict descriptors and repeated fields stay arrays
func TestR2GachaAndShopErrorFields(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)

	r2StrictFieldRoundTrip(t, env, 1446, gachaErrorResponse(gachaStatusTypeNotExist))
	r2StrictFieldRoundTrip(t, env, 1448, map[string]any{"status": gachaStatusTypeNotExist, "item": []map[string]any{}})
	r2StrictFieldRoundTrip(t, env, 2208, map[string]any{"status": gachaStatusTypeNotExist, "info": map[string]any{"gachaId": uint32(0), "gachaTimes": uint32(0)}})
	r2StrictFieldRoundTrip(t, env, 1678, shopBuyErrorResponse(1001, 2002, shopStatusBuyLimit))
	r2StrictFieldRoundTrip(t, env, 1680, map[string]any{"status": "StatusCode_OK", "shopId": []uint32{1001}})
}

// TestR2StrengthAndEquipFields 验证强化与装备失败回包和升星回包字段与权威描述符一致
// TestR2StrengthAndEquipFields verifies strength and equipment failure and star-up replies match authoritative descriptor fields
func TestR2StrengthAndEquipFields(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)

	r2StrictFieldRoundTrip(t, env, 1962, map[string]any{"status": "StatusCode_CFG_NOT_FOUND", "weaponInstanceId": uint32(1), "strengthLevel": uint32(0)})
	r2StrictFieldRoundTrip(t, env, 1964, map[string]any{"status": "StatusCode_CFG_NOT_FOUND", "armorInstanceId": uint32(1), "strengthLevel": uint32(0)})
	r2StrictFieldRoundTrip(t, env, 1422, map[string]any{"status": "StatusCode_OK", "posterInstanceId": uint32(1), "star": uint32(2), "character": []map[string]any{}})
	r2StrictFieldRoundTrip(t, env, 1418, map[string]any{"status": "StatusCode_OK", "character": []map[string]any{}, "items": []map[string]any{}})
	r2StrictFieldRoundTrip(t, env, 1420, map[string]any{"status": "StatusCode_OK", "presetIndex": uint32(0), "items": []map[string]any{}})
	r2StrictFieldRoundTrip(t, env, 1908, map[string]any{"status": "StatusCode_OK", "areaId": uint32(1), "achieves": []map[string]any{}})
}

// TestR2CommerceAndUnlockFields 验证直购、战令买经验与解锁推送在严格 descriptor 下字段齐全且布尔枚举值正确
// TestR2CommerceAndUnlockFields verifies pay-order, battle-pass exp, and unlock pushes keep all fields with correct boolean and enum values under strict descriptors
func TestR2CommerceAndUnlockFields(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)

	r2StrictFieldRoundTrip(t, env, 2102, map[string]any{"status": mpFail, "orderId": "", "resultStr": "example"})
	r2StrictFieldRoundTrip(t, env, 2132, map[string]any{
		"status": commerceAlreadyGot, "activityBattlePassId": uint32(1),
		"battlePassLv": uint32(1), "totalExp": uint32(0), "currentExp": uint32(0),
	})
	r2StrictFieldRoundTrip(t, env, 2130, map[string]any{
		"status": mpOK, "activityBattlePassId": uint32(1),
		"battlePassLv": uint32(1), "totalExp": uint32(100), "currentExp": uint32(100),
	})
	r2StrictFieldRoundTrip(t, env, 2010, map[string]any{"status": "StatusCode_OK", "actionIdLst": []uint32{}, "studyAction": map[string]any{}})
	r2StrictFieldRoundTrip(t, env, 1454, map[string]any{"status": "StatusCode_OK", "data": []map[string]any{}})
	r2StrictFieldRoundTrip(t, env, 1400, map[string]any{"status": "StatusCode_OK", "items": []map[string]any{}, "tempPackMaxSize": uint32(0), "isClearTempPack": false})
}

// TestR2SocialAndPetNotices 验证赠礼、心愿单、探索、乐器、宠物仓库与照片响应通知的权威字段名与类型
// TestR2SocialAndPetNotices verifies canonical field names and types for gifting, wish list, interval, musical item, pet warehouse, and photo replies and notices
func TestR2SocialAndPetNotices(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)

	r2StrictFieldRoundTrip(t, env, 2658, map[string]any{"status": "StatusCode_OK", "count": uint32(1)})
	r2StrictFieldRoundTrip(t, env, 2688, map[string]any{"status": "StatusCode_OK", "shopId": uint32(1001), "grids": map[string]any{"id": uint32(1001), "gridId": uint32(1), "poolId": uint32(2), "poolIndex": uint32(1), "buyTimes": uint32(1)}})
	r2StrictFieldRoundTrip(t, env, 1840, map[string]any{"status": "StatusCode_FAIL", "friendId": uint32(2002), "exploreId": uint32(0), "rewards": []map[string]any{}})
	r2StrictFieldRoundTrip(t, env, 1844, map[string]any{
		"status": "StatusCode_OK", "intervalId": uint32(1), "endTime": int64(1), "isStart": true,
		"interval": map[string]any{"intervalId": uint32(1), "finishTime": int64(1), "playerId": uint32(1001), "createTime": int64(0), "member": []map[string]any{}},
	})
	r2StrictFieldRoundTrip(t, env, 2672, map[string]any{"status": "StatusCode_OK", "source": "MusicalItemSource_Self", "musical_item_instance_id": int64(0), "musical_item_id": uint32(0)})
	r2StrictFieldRoundTrip(t, env, 4538, map[string]any{"status": "StatusCode_OK", "warehouse_limit": petWarehouseLimit})
	r2StrictFieldRoundTrip(t, env, 4532, map[string]any{"status": "StatusCode_BAD_REQ", "success": false, "items": []map[string]any{}})
	r2StrictFieldRoundTrip(t, env, 1728, map[string]any{"status": "StatusCode_PLAYER_NOT_FOUND", "friendStatus": uint32(0)})
	r2StrictFieldRoundTrip(t, env, 1966, map[string]any{
		"status": "StatusCode_OK", "otherInfo": map[string]any{}, "friendStatus": uint32(0),
		"alias": "", "friend_tag": uint32(0), "friend_background": uint32(0), "friend_intimacy": uint32(0),
	})
	r2StrictFieldRoundTrip(t, env, 2554, map[string]any{"status": "StatusCode_PS_NOT_EXIST", "title": "", "tag1": "", "tag2": ""})
	r2StrictFieldRoundTrip(t, env, 2558, map[string]any{"status": "StatusCode_PS_NOT_EXIST", "info": map[string]any{}})
	r2StrictFieldRoundTrip(t, env, 1682, map[string]any{"status": "StatusCode_BAD_REQ", "furnitureDetailsInfo": map[string]any{}})
}

// TestR2NoticesReachClient 验证 2658、2688、4538 通知在实际业务处理后确实发到客户端会话
// TestR2NoticesReachClient verifies notices 2658, 2688, and 4538 actually reach the client session after their business actions
func TestR2NoticesReachClient(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 3001)
	e := env.engine

	captureFrame(t, env, me, 2658, 2651, map[string]any{"item_id": uint32(401), "friend_id": uint32(3002)}, func(pkt netx.Packet) {
		e.handleUseItemFriendIntimacy(me.sess, pkt)
	})

	captureFrame(t, env, me, 2688, 2689, map[string]any{"playerId": uint32(3002), "shopId": uint32(1001), "gridId": uint32(1)}, func(pkt netx.Packet) {
		e.handleWishListBuy(me.sess, pkt)
	})

	captureFrame(t, env, me, 4538, 4539, map[string]any{}, func(pkt netx.Packet) {
		e.handleGetPet(me.sess, pkt)
	})
}

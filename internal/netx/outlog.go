// 本文件定义默认模式的出站报文日志规则，与 internal/game/keylog.go 的入站白名单概念对齐
// 默认只记录非 StatusCode_OK 的错误响应，以及关键业务请求对应的响应，周期通知与高频同步一律跳过
//
// This file defines default-mode outbound packet logging rules, aligned in concept with the inbound allow-list in internal/game/keylog.go
// By default only responses whose status is not StatusCode_OK and responses to key business requests are logged, while periodic notices and high-frequency sync frames are skipped
package netx

import "encoding/json"

// outlogExcludedMsgIDs 是默认模式跳过的高频与周期报文
// 1008 心跳回包、1204/1206/1208 场景同步、2204 客户端日志回包沿用原有的排除表
// 1016 场景数据、1352 十秒一次的时间偏移、2308 周期泛型场景回包按实测刷量来源新增排除
//
// outlogExcludedMsgIDs holds the high-frequency and periodic frames skipped in default mode
// 1008 heartbeat replies, 1204/1206/1208 scene sync, and 2204 client-log replies come from the original exclusion list
// 1016 scene data, 1352 ten-second time offsets, and 2308 periodic generic scene replies are excluded because observed logs show they dominate volume
var outlogExcludedMsgIDs = map[uint32]struct{}{
	1008: {}, // PlayerPingRsp
	1016: {}, // SceneDataNotice
	1204: {}, // ScenePlayerInfoNotice
	1206: {}, // ScenePlayerChangeNotice
	1208: {}, // SceneTimeSyncNotice
	1352: {}, // PlayerTimeOffsetNotice
	2204: {}, // ClientLogAuthRsp
	2308: {}, // GenericSceneBRsp
}

// outlogKeyMsgIDs 是默认模式只输出 msg 与 status 的关键业务响应集合
// 本集合与 internal/game/keylog.go 的入站 keyLogMsgIDs 一一对应，响应编号按相邻编号推导
// 登录 1001/1003 对应 1002/1004，退出 1009 对应 1010，其余请求按请求编号加一推导
// 关键业务响应保留一行状态便于回溯结果，但不拼接 body 以避免大载荷重新引入日志与格式化开销
//
// outlogKeyMsgIDs is the set of key business responses logged with only msg and status in default mode
// It maps one-to-one to the inbound keyLogMsgIDs in internal/game/keylog.go, with response IDs derived from adjacent IDs
// Logins 1001/1003 map to 1002/1004 and logout 1009 maps to 1010, while other requests map to request ID plus one
// One status line is kept for traceability, but the body is omitted so large payloads do not reintroduce logging and formatting cost
var outlogKeyMsgIDs = map[uint32]struct{}{
	// 登录与退出 / Login and logout
	1002: {}, // VerifyLoginTokenRsp
	1004: {}, // PlayerLoginRsp
	1010: {}, // PlayerOfflineRsp

	// 场景与世界切换 / Scene and world switches
	1202: {}, // ChangeSceneChannelRsp
	1526: {}, // UnlockWorldLevelRsp
	1528: {}, // ChangeWorldLevelRsp
	2316: {}, // TransmitSceneRsp
	2512: {}, // SceneTransmitRsp

	// 聊天 / Chat
	1930: {}, // ChangeChatChannelRsp（与请求同号 / same ID as the request）
	1934: {}, // SendChatMsgRsp

	// 开箱与采集 / Chest opening and gathering
	1744: {}, // CollectionRewardRsp
	1746: {}, // TreasureBoxOpenRsp
	1748: {}, // TreasureBoxPickupRsp
	1750: {}, // PickupRsp
	1752: {}, // GatherRsp
	4522: {}, // TreasureDigRsp

	// 商店与抽卡 / Shop and gacha
	1446: {}, // GachaRsp
	1448: {}, // GachaFullPickRsp
	1678: {}, // ShopBuyRsp
	2102: {}, // CreatePayOrderRsp
	2532: {}, // BuyGameCoinRsp
	2636: {}, // ActivityTurntableDrawRsp
	2690: {}, // WishListBuyRsp
	4544: {}, // ChooseGachaRsp

	// 任务与领奖 / Tasks and rewards
	1388: {}, // GetLifeAchievementRewardRsp
	1426: {}, // PosterIllustrationRewardRsp
	1482: {}, // GetCharacterAchievementAwardRsp
	1486: {}, // GetCharacterAchievementBadgeAwardRsp
	1532: {}, // PlayerLevelRewardRsp
	1724: {}, // AcceptQuestRsp
	1726: {}, // ClaimQuestRewardRsp
	1756: {}, // GetAchieveGroupAwardRsp
	1760: {}, // GetOneAchieveAwardRsp
	1954: {}, // CharacterDeadRsp
	2152: {}, // UseRedemptionCodeRsp
	2310: {}, // MonthCardRewardRsp
	3002: {}, // InheritCodeUseRsp
	4514: {}, // RecallCodeUseRsp

	// 好友写操作 / Friend write operations
	1730: {}, // FriendAddRsp
	1732: {}, // FriendDelRsp
	1734: {}, // FriendBlackRsp
	1736: {}, // FriendHandleRsp
	2652: {}, // UseItemFriendIntimacyRsp
}

// outlogDecision 描述一条出站日志在默认模式下的输出方式
// outlogDecision describes how one outbound log line is rendered in default mode
type outlogDecision struct {
	emit   bool
	body   bool
	status string
}

// decideOutlog 根据 msgID 与序列化 JSON 决定默认模式的输出方式
// 状态码只在 JSON 顶层 status 字段上判定，避免嵌套消息中的同名字段造成误判
// 周期排除优先于错误响应，错误响应优先于关键业务响应
//
// decideOutlog decides how to render an outbound line in default mode from msgID and serialized JSON
// The status check reads only the top-level status field so a nested field with the same name cannot trigger a false decision
// Periodic exclusions take precedence over error responses, and error responses take precedence over key business responses
func decideOutlog(msgID uint32, jb []byte) outlogDecision {
	if _, excluded := outlogExcludedMsgIDs[msgID]; excluded {
		return outlogDecision{}
	}
	status := topLevelStatus(jb)
	if status != "" && status != "StatusCode_OK" {
		return outlogDecision{emit: true, body: true, status: status}
	}
	if _, key := outlogKeyMsgIDs[msgID]; key {
		return outlogDecision{emit: true, status: status}
	}
	return outlogDecision{}
}

// topLevelStatus 从序列化 JSON 中读取顶层 status 字段，缺失或非字符串时返回空串
// topLevelStatus reads the top-level status field from serialized JSON and returns an empty string when it is missing or not a string
func topLevelStatus(jb []byte) string {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(jb, &obj); err != nil {
		return ""
	}
	raw, ok := obj["status"]
	if !ok {
		return ""
	}
	var status string
	if err := json.Unmarshal(raw, &status); err != nil {
		return ""
	}
	return status
}

// 本文件定义默认报文日志的关键业务白名单，让默认模式只记录能人工回溯玩家行为的请求
// 白名单判定发生在载荷反序列化与 JSON 格式化之前，未入选报文在这些路径上没有额外开销
//
// This file defines the allow-list of key business packets for default-mode logging, keeping only requests whose player actions can be traced afterward
// The membership check runs before payload decoding and JSON formatting so unlisted packets add no work on those paths
package game

// keyLogMsgIDs 是默认模式记录的关键业务请求集合，debug 模式下所有报文仍走全量日志
// 登录与退出标记玩家会话的开始和结束，便于回溯谁在何时上线或下线
// 场景与世界切换记录玩家进入场景、频道与世界等级的动作，这些动作决定后续行为发生的上下文
// 聊天相关请求记录发言内容与聊天频道的切换，是玩家社交行为的直接证据
// 开箱与采集记录玩家从世界获取资源的关键动作，可用于核对收获来源
// 商店与抽卡记录消耗和获得高价物品的行为，是经济补偿与玩家争议排查的重点
// 任务与领奖记录奖励的实际领取与兑换动作，可核对玩家收益的发放依据
// 好友写操作记录好友关系的增删与处理，属于影响他人可见状态的变更
//
// 1851 MonsterDeadReq 已评估但排除，战斗场景中的击杀属于高频行为，默认记录会重新引入全局日志锁竞争
// 1967 SendActionReq 已评估但排除，表情动作属于展示类行为，不适合作为默认记录的关键业务事件
// 1007 PlayerPingReq、1203 PlayerSceneRecordReq 与 2203 客户端日志上报属于周期同步与高频通道，默认模式同样不记录
//
// keyLogMsgIDs is the set of key business requests logged in default mode, while debug mode still logs every packet in full
// Login and logout mark the start and end of a player session, so one can trace who came online or went offline
// Scene and world switches record entries into scenes, channels, and world levels, which set the context for later actions
// Chat requests record message text and chat-channel switches, giving direct evidence of social behavior
// Chest opening and gathering record the key actions that take resources from the world and explain where loot came from
// Shop and gacha requests record spending and high-value item gains, which matter for economic repairs and player disputes
// Task and reward requests record the actual claims and redemptions, providing evidence for granted benefits
// Friend write operations record additions, removals, and responses that change state visible to other players
//
// 1851 MonsterDeadReq was evaluated and excluded because kills are frequent in combat and default logging would bring back global log lock contention
// 1967 SendActionReq was evaluated and excluded because emotes are presentation events rather than key business behavior
// 1007 PlayerPingReq, 1203 PlayerSceneRecordReq, and 2203 client log uploads are periodic or high-volume channels and are also skipped in default mode
var keyLogMsgIDs = map[uint32]struct{}{
	// 登录与退出
	// Login and logout
	1001: {}, // VerifyLoginTokenReq
	1003: {}, // PlayerLoginReq
	1009: {}, // PlayerOfflineReq

	// 场景与世界切换
	// Scene and world switches
	1201: {}, // ChangeSceneChannelReq
	1525: {}, // UnlockWorldLevelReq
	1527: {}, // ChangeWorldLevelReq
	2315: {}, // TransmitSceneReq
	2511: {}, // SceneTransmitReq

	// 聊天
	// Chat
	1930: {}, // ChangeChatChannelReq
	1933: {}, // SendChatMsgReq

	// 开箱与采集
	// Chest opening and gathering
	1743: {}, // CollectionRewardReq
	1745: {}, // TreasureBoxOpenReq
	1747: {}, // TreasureBoxPickupReq
	1749: {}, // PickupReq
	1751: {}, // GatherReq
	4521: {}, // TreasureDigReq

	// 商店与抽卡
	// Shop and gacha
	1445: {}, // GachaReq
	1447: {}, // GachaFullPickReq
	1677: {}, // ShopBuyReq
	2101: {}, // CreatePayOrderReq
	2531: {}, // BuyGameCoinReq
	2635: {}, // ActivityTurntableDrawReq
	2689: {}, // WishListBuyReq
	4543: {}, // ChooseGachaReq

	// 任务与领奖
	// Tasks and rewards
	1387: {}, // GetLifeAchievementRewardReq
	1425: {}, // PosterIllustrationRewardReq
	1481: {}, // GetCharacterAchievementAwardReq
	1485: {}, // GetCharacterAchievementBadgeAwardReq
	1531: {}, // PlayerLevelRewardReq
	1723: {}, // AcceptQuestReq
	1725: {}, // ClaimQuestRewardReq
	1755: {}, // GetAchieveGroupAwardReq
	1759: {}, // GetOneAchieveAwardReq
	1953: {}, // CharacterDeadReq
	2151: {}, // UseRedemptionCodeReq
	2309: {}, // MonthCardRewardReq
	3001: {}, // InheritCodeUseReq
	4513: {}, // RecallCodeUseReq

	// 好友写操作
	// Friend write operations
	1729: {}, // FriendAddReq
	1731: {}, // FriendDelReq
	1733: {}, // FriendBlackReq
	1735: {}, // FriendHandleReq
	2651: {}, // UseItemFriendIntimacyReq
}

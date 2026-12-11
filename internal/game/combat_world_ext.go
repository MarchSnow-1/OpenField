// 本文件实现大世界挑战、解谜、旗标战斗、遭遇战、副本扩展、临时背包、武器铭文、装备分解、角色复活、通用游戏/场景消息、玩家传送与考古寻宝协议
// 所有持久化进度统一以 JSON 存入 player_kv（namespace="world_ext"），保证 SQLite 与 MySQL 一致
//
// This file implements world challenges, riddles, flag battles, encounters, dungeon extensions, temp pack, weapon inscriptions, equipment disassembly, character revive, generic game/scene messages, player teleportation, and archaeology treasure handlers
// Persisted state is stored as JSON in player_kv (namespace="world_ext") via store.Store for SQLite/MySQL parity
package game

import (
	"context"
	"encoding/json"
	"log"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const (
	worldExtNamespace = "world_ext"
	worldExtKey       = "state_json"

	// 语音播放互斥窗口为三秒
	//
	// The voice playback mutex window is three seconds
	voicePlaybackDurationMillis int64 = 3000

	// challengeStarMigrationVersion 是挑战星级迁移的规则版本，重算口径变化时递增即可在下次登录重跑
	//
	// challengeStarMigrationVersion is the rule version of the challenge star migration, and a bump re-runs it on the next login after the rule changes
	challengeStarMigrationVersion uint32 = 1
)

// effectiveVoicePlaybackMillis 返回当前引擎生效的语音播放窗口毫秒数
// 单测可通过引擎上的覆盖值把窗口缩到毫秒级，覆盖值非正时使用生产默认三秒
//
// effectiveVoicePlaybackMillis returns the voice playback window in milliseconds in effect for this engine
// Tests can shrink the window through the engine override, and a non-positive value keeps the three-second production default
func (e *Engine) effectiveVoicePlaybackMillis() int64 {
	if e != nil {
		if v := e.voicePlaybackMs.Load(); v > 0 {
			return v
		}
	}
	return voicePlaybackDurationMillis
}

// riddleConfigRewards 按谜题 ID 从 Riddle 表读取奖励池 ID
// 首通用 RewardPoolID，重复完成用 RepeatRewardPoolID，两者都经 PoolRewards 展开为配置物品
//
// riddleConfigRewards reads the reward pool IDs from the Riddle table by riddle ID
// First clears use RewardPoolID and repeats use RepeatRewardPoolID, both expanded into config items by PoolRewards
func (e *Engine) riddleConfigRewards(rid uint32, firstClear bool) []gamedata.RewardItem {
	field := "RepeatRewardPoolID"
	if firstClear {
		field = "RewardPoolID"
	}
	poolID, ok := e.configInt32("Riddle", "Riddle", int32(rid), field)
	if !ok {
		log.Printf("[game] riddle %d has no %s config", rid, field)
		return nil
	}
	return e.configPoolRewards(uint32(poolID), "Riddle")
}

// archaeologyAchieveConfigRewards 按考古成就 ID 从 ArchaeologyAchieve.Items 读取奖励池 ID
// 该字段单层命中 RewardItemPool，PoolRewards 的回退分支正好覆盖这种配置
//
// archaeologyAchieveConfigRewards reads the reward pool ID from ArchaeologyAchieve.Items by achievement ID
// The field hits a single-level RewardItemPool, which the PoolRewards fallback covers
func (e *Engine) archaeologyAchieveConfigRewards(aid uint32) []gamedata.RewardItem {
	if e.tables == nil || aid == 0 {
		log.Printf("[game] archaeology achieve config unavailable for %d", aid)
		return nil
	}
	rows, err := e.tables.LoadSheet("ArchaeologyAchieve", "ArchaeologyAchieve")
	if err != nil {
		log.Printf("[game] load ArchaeologyAchieve for %d failed: %v", aid, err)
		return nil
	}
	for _, row := range rows {
		for _, sub := range configList(row, "Items") {
			achieveID, ok := messageInt32(sub, "AchieveID")
			if !ok || uint32(achieveID) != aid {
				continue
			}
			poolID, ok := messageInt32(sub, "RewardID")
			if !ok {
				log.Printf("[game] archaeology achieve %d has no RewardID", aid)
				return nil
			}
			return e.configPoolRewards(uint32(poolID), "ArchaeologyAchieve")
		}
	}
	log.Printf("[game] archaeology achieve %d has no configured reward row", aid)
	return nil
}

// WorldExtState 保存挑战最优用时、解谜、旗标战斗、遭遇战、景点语音与语音播放状态、武器铭文与考古领奖状态
//
// WorldExtState stores challenge best times, riddles, flag battles, encounters, voice regions and playback state, weapon inscriptions, and archaeology reward state
type WorldExtState struct {
	ChallengeBestTimes map[uint32]uint32 `json:"challenge_best_times"`
	ChallengeStars     map[uint32]uint32 `json:"challenge_stars"`
	RiddleStates       map[uint32]string `json:"riddle_states"`
	FlagBattleStates   map[uint32]string `json:"flag_battle_states"`
	FlagBattleTimes    map[uint32]uint32 `json:"flag_battle_times"`
	EncounterStates    map[uint32]string `json:"encounter_states"`
	DynamicBoxSeq      uint32            `json:"dynamic_box_seq"`
	VoiceRegions       map[uint32]bool   `json:"voice_regions"`
	// 当前语音编号与播放截止时间用于同一玩家的播放互斥，截止时间使用 Unix 毫秒
	//
	// The current voice ID and playback deadline enforce per-player playback mutexing, with the deadline expressed in Unix milliseconds
	VoicePlayingID     uint32            `json:"voice_playing_id"`
	VoicePlayingUntil  int64             `json:"voice_playing_until"`
	WeaponInscriptions map[uint32]uint32 `json:"weapon_inscriptions"`
	// 铭文等级按武器实例号记录，与 WeaponInscriptions 的键一致，未镶嵌升级流程时取配置最低等级
	//
	// Inscription levels are keyed by weapon instance, matching WeaponInscriptions, and use the lowest configured level when no upgrade is recorded
	InscriptionLevels map[uint32]uint32 `json:"inscription_levels"`
	// 1347 的 START/END 之间按 Unix 毫秒记录副本用时起点，重登后仍可从存档恢复
	//
	// The 1347 START/END pair records the dungeon timer origin in Unix milliseconds so it survives a reconnect
	DungeonOperateStart     int64             `json:"dungeon_operate_start"`
	DungeonOperateDungeonID uint32            `json:"dungeon_operate_dungeon_id"`
	GatherWeapons           map[uint32]uint32 `json:"gather_weapons"`
	TreasureRewards         map[uint32]bool   `json:"treasure_rewards"`
	// SceneOpenedBoxes 记录场景宝箱的已开状态，键为 sceneID:index
	// 旧 TreasureRewards 保留给图鉴与考古领奖，本字段才是 1016 场景宝箱回显的数据源
	//
	// SceneOpenedBoxes records opened scene boxes keyed by sceneID:index
	// Legacy TreasureRewards stays with illustration and archaeology rewards, while this field feeds the 1016 treasure box snapshot
	SceneOpenedBoxes        map[string]bool   `json:"scene_opened_boxes"`
	SceneBoxRefreshTimes    map[string]int64  `json:"scene_box_refresh_times"`
	TreasureAchieves        map[uint32]bool   `json:"treasure_achieves"`
	TreasureDigs            map[uint32]bool   `json:"treasure_digs"`
	DungeonTaskClaimed      map[uint32]bool   `json:"dungeon_task_claimed"`
	DungeonStarClaimed      map[uint32]bool   `json:"dungeon_star_claimed"`
	ChallengeRewarded       map[uint32]bool   `json:"challenge_rewarded"`
	// ChallengeStarVersion 记录已执行的挑战星级迁移版本，低于常量时在登录读档时重算
	//
	// ChallengeStarVersion records the applied challenge star migration version and is recomputed on login while it stays below the constant
	ChallengeStarVersion uint32 `json:"challenge_star_version"`
}

func (e *Engine) loadWorldExt(pid uint32) WorldExtState {
	st := WorldExtState{
		ChallengeBestTimes: make(map[uint32]uint32),
		ChallengeStars:     make(map[uint32]uint32),
		RiddleStates:       make(map[uint32]string),
		FlagBattleStates:   make(map[uint32]string),
		FlagBattleTimes:    make(map[uint32]uint32),
		EncounterStates:    make(map[uint32]string),
		VoiceRegions:       make(map[uint32]bool),
		WeaponInscriptions: make(map[uint32]uint32),
		InscriptionLevels:  make(map[uint32]uint32),
		GatherWeapons:      make(map[uint32]uint32),
		TreasureRewards:    make(map[uint32]bool),
		SceneOpenedBoxes:   make(map[string]bool),
		SceneBoxRefreshTimes: make(map[string]int64),
		TreasureAchieves:   make(map[uint32]bool),
		TreasureDigs:       make(map[uint32]bool),
		DungeonTaskClaimed: make(map[uint32]bool),
		DungeonStarClaimed: make(map[uint32]bool),
		ChallengeRewarded:  make(map[uint32]bool),
	}
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, worldExtNamespace, worldExtKey); err == nil && raw != "" {
			if err := json.Unmarshal([]byte(raw), &st); err == nil {
				if st.ChallengeBestTimes == nil {
					st.ChallengeBestTimes = make(map[uint32]uint32)
				}
				if st.ChallengeStars == nil {
					st.ChallengeStars = make(map[uint32]uint32)
				}
				if st.RiddleStates == nil {
					st.RiddleStates = make(map[uint32]string)
				}
				if st.FlagBattleStates == nil {
					st.FlagBattleStates = make(map[uint32]string)
				}
				if st.FlagBattleTimes == nil {
					st.FlagBattleTimes = make(map[uint32]uint32)
				}
				if st.EncounterStates == nil {
					st.EncounterStates = make(map[uint32]string)
				}
				if st.VoiceRegions == nil {
					st.VoiceRegions = make(map[uint32]bool)
				}
				if st.WeaponInscriptions == nil {
					st.WeaponInscriptions = make(map[uint32]uint32)
				}
				if st.InscriptionLevels == nil {
					st.InscriptionLevels = make(map[uint32]uint32)
				}
				if st.GatherWeapons == nil {
					st.GatherWeapons = make(map[uint32]uint32)
				}
				if st.TreasureRewards == nil {
					st.TreasureRewards = make(map[uint32]bool)
				}
				if st.SceneOpenedBoxes == nil {
					st.SceneOpenedBoxes = make(map[string]bool)
				}
				if st.SceneBoxRefreshTimes == nil {
					st.SceneBoxRefreshTimes = make(map[string]int64)
				}
				// 旧存档的宝箱刷新时间是秒级，客户端按毫秒解析
				// 秒级同时表示该箱在旧流程里已经发货，读取时先补拾取账本再归一单位
				// Legacy archives stored treasure refresh times in seconds while the client parses milliseconds
				// A second-level value also means the box was already granted by the old flow, so register the pickup ledger before normalizing the unit
				for key, ts := range st.SceneBoxRefreshTimes {
					if ts > 0 && ts < exploreMilliThreshold {
						e.migrateLegacyTreasurePickKey(pid, key)
					}
					if normalized := normalizeTreasureRefreshUnixMilli(ts); normalized != ts {
						st.SceneBoxRefreshTimes[key] = normalized
					}
				}
				if st.TreasureAchieves == nil {
					st.TreasureAchieves = make(map[uint32]bool)
				}
				if st.TreasureDigs == nil {
					st.TreasureDigs = make(map[uint32]bool)
				}
				if st.DungeonTaskClaimed == nil {
					st.DungeonTaskClaimed = make(map[uint32]bool)
				}
				if st.DungeonStarClaimed == nil {
					st.DungeonStarClaimed = make(map[uint32]bool)
				}
				if st.ChallengeRewarded == nil {
					st.ChallengeRewarded = make(map[uint32]bool)
				}
			}
		}
	}
	return st
}

func (e *Engine) saveWorldExt(pid uint32, st WorldExtState) {
	if e.store == nil || pid == 0 {
		return
	}
	if raw, err := json.Marshal(st); err == nil {
		_ = e.store.SetArchiveKV(context.Background(), pid, worldExtNamespace, worldExtKey, string(raw))
	}
}

// normalizeTreasureRefreshUnixMilli 把旧存档的秒级宝箱刷新时间提升为毫秒
// 时间戳小于毫秒阈值时视为 Unix 秒，非正值按零处理，已是毫秒的值保持原样
//
// normalizeTreasureRefreshUnixMilli upgrades second-level treasure refresh times from older archives to milliseconds
// Values below the millisecond threshold are treated as Unix seconds, non-positive values become zero, and existing millisecond values stay unchanged
func normalizeTreasureRefreshUnixMilli(ts int64) int64 {
	if ts <= 0 {
		return 0
	}
	if ts < exploreMilliThreshold {
		return ts * 1000
	}
	return ts
}

// sceneOpenedBoxKey 用场景编号与场景内索引构造场景宝箱状态键
// 客户端配置中同一 BoxID 会跨场景或多个索引复用，因此不能用 BoxID 单独标识一个箱体实例
//
// sceneOpenedBoxKey builds the opened-box key from the scene ID and the scene-local index
// Client config reuses one BoxID across scenes and indices, so the box ID alone cannot identify one box instance
func sceneOpenedBoxKey(sceneID, index uint32) string {
	return strconv.FormatUint(uint64(sceneID), 10) + ":" + strconv.FormatUint(uint64(index), 10)
}

// markSceneBoxOpened 在 WorldExt 中登记场景宝箱已开状态与下次刷新时间并落盘，调用方需持有 invMu
// 该账本与 1016 快照共用同一把键，避免开箱账本和回显账本再次分裂
//
// markSceneBoxOpened records one opened scene box and its next refresh time in WorldExt, with the caller holding invMu
// The snapshot reads the same key so the claim ledger and the display ledger cannot drift apart again
func (e *Engine) markSceneBoxOpened(pid, sceneID, index uint32, nextRefreshTime int64) {
	st := e.loadWorldExt(pid)
	key := sceneOpenedBoxKey(sceneID, index)
	st.SceneOpenedBoxes[key] = true
	st.SceneBoxRefreshTimes[key] = nextRefreshTime
	e.saveWorldExt(pid, st)
}

// dungeonOpenedBoxKey 用副本编号、进入轮次与副本内索引构造副本宝箱状态键
// 进入轮次入键使每次进入副本都是新的实例窗口，箱子在新一轮进入时恢复可开状态
//
// dungeonOpenedBoxKey builds the dungeon opened-box key from the dungeon ID, enter round, and dungeon-local index
// The enter round in the key makes each entry a fresh instance window, so boxes become openable again on a new entry
func dungeonOpenedBoxKey(dungeonID, enterCount, index uint32) string {
	return "dungeon:" + strconv.FormatUint(uint64(dungeonID), 10) + ":" + strconv.FormatUint(uint64(enterCount), 10) + ":" + strconv.FormatUint(uint64(index), 10)
}

// markDungeonBoxOpened 在 WorldExt 中按副本实例键登记宝箱已开状态与下次刷新时间并落盘，调用方需持有 invMu
// 副本键与场景键分开存放，避免副本内索引污染大世界场景快照的已开状态
//
// markDungeonBoxOpened records one opened dungeon box by its instance key with the next refresh time in WorldExt, with the caller holding invMu
// Dungeon keys stay separate from scene keys so dungeon-local indices never leak opened state into the overworld snapshot
func (e *Engine) markDungeonBoxOpened(pid uint32, key string, nextRefreshTime int64) {
	st := e.loadWorldExt(pid)
	st.SceneOpenedBoxes[key] = true
	st.SceneBoxRefreshTimes[key] = nextRefreshTime
	e.saveWorldExt(pid, st)
}

// configStarTimers 从指定子表读取 StarTimer1/2/3，并要求三个秒级阈值按 1>2>3 递减排列
// 任一阈值缺失、非正数或顺序异常都按无有效配置处理，避免拿错档位误判星级
//
// configStarTimers reads StarTimer1/2/3 from the given sheet and requires the three second-based thresholds to descend as 1>2>3
// Missing, non-positive, or misordered values count as no usable config so a bad row cannot misjudge the star
func (e *Engine) configStarTimers(pkg, sheet string, id uint32, source string) (uint32, uint32, uint32, bool) {
	t1, ok1 := e.configInt32(pkg, sheet, int32(id), "StarTimer1")
	t2, ok2 := e.configInt32(pkg, sheet, int32(id), "StarTimer2")
	t3, ok3 := e.configInt32(pkg, sheet, int32(id), "StarTimer3")
	if !ok1 || !ok2 || !ok3 {
		log.Printf("[game] %s %d has no complete StarTimer1/2/3 config", source, id)
		return 0, 0, 0, false
	}
	if t2 <= t3 || t1 <= t2 {
		log.Printf("[game] %s %d has invalid StarTimer order %d/%d/%d", source, id, t1, t2, t3)
		return 0, 0, 0, false
	}
	return uint32(t1), uint32(t2), uint32(t3), true
}

// starFromTimers 按用时与三档阈值计算一星到三星，用时与阈值必须使用同一单位，慢于最宽松阈值仍保留一星
// 没有用时或阈值不可用时回退三星，让缺少配置的存档保持旧结果
//
// starFromTimers maps elapsed time against three descending thresholds to one through three stars, requiring the same unit on both sides, and keeps one star beyond the loosest threshold
// Missing elapsed time or unusable thresholds fall back to three stars so archives without config keep the previous result
func starFromTimers(useTime uint32, t1, t2, t3 uint32) uint32 {
	if useTime == 0 || t1 == 0 || t2 == 0 || t3 == 0 {
		return 3
	}
	switch {
	case useTime <= t3:
		return 3
	case useTime <= t2:
		return 2
	default:
		return 1
	}
}

// secondsToMillis 把秒级阈值换算为毫秒，超出 uint32 表示范围时饱和到最大值
// 饱和只发生在阈值大于约 49 天时，此时任何毫秒用时都低于最宽松档，星级仍为三星
//
// secondsToMillis converts a second-based threshold to milliseconds and saturates at the uint32 maximum
// Saturation only happens for thresholds beyond roughly 49 days, where every millisecond elapsed time stays under the loosest tier and the star remains three
func secondsToMillis(seconds uint32) uint32 {
	if uint64(seconds)*1000 > uint64(^uint32(0)) {
		return ^uint32(0)
	}
	return seconds * 1000
}

// challengeStarFromBest 按毫秒最佳用时与 Challenge 表阈值重算挑战星级，第二个返回值报告配置是否可用
// 用时为零、表或行缺失、阈值非法时返回 false，调用方据此保留原值而不是套用三星回退
//
// challengeStarFromBest recomputes the challenge star from the millisecond best time and Challenge thresholds, reporting whether config was usable
// Zero elapsed time, a missing table or row, or invalid thresholds return false so callers keep the stored value instead of applying the three-star fallback
func (e *Engine) challengeStarFromBest(cid, useTime uint32) (uint32, bool) {
	if e.tables == nil || cid == 0 || useTime == 0 {
		return 0, false
	}
	t1, t2, t3, ok := e.configStarTimers("Challenge", "Challenge", cid, "challenge")
	if !ok {
		return 0, false
	}
	return starFromTimers(useTime, secondsToMillis(t1), secondsToMillis(t2), secondsToMillis(t3)), true
}

// challengeStar 按 Challenge 表的三星用时门槛和本次请求用时计算挑战星级
// 客户端上报的 useTime 为毫秒而表中 StarTimer1/2/3 为秒，因此先把阈值换算成毫秒再比较，与客户端 get_Star 的判定一致
// 表、行或用时缺失时回退三星，与旧行为保持一致
//
// challengeStar derives the challenge star from the three time thresholds in the Challenge table and the request elapsed time
// The client reports useTime in milliseconds while StarTimer1/2/3 are seconds, so the thresholds are converted to milliseconds first, matching the client get_Star rule
// Missing table, row, or elapsed time falls back to three stars to keep the previous result
func (e *Engine) challengeStar(cid, useTime uint32) uint32 {
	if star, ok := e.challengeStarFromBest(cid, useTime); ok {
		return star
	}
	return 3
}

// dungeonStar 按 Dungeon 表的三星用时门槛和副本实际耗时计算星级
// 调用方传入的 consumeTime 为整数秒，与表中的秒级阈值同单位，因此这里不换算
// 超过 uint32 表示范围的耗时按最慢一星处理，无有效配置时回退三星
//
// dungeonStar derives the dungeon star from the three time thresholds in the Dungeon table and the measured elapsed time
// The caller passes consumeTime as whole seconds, matching the second-based thresholds in the table, so no conversion happens here
// Elapsed time beyond the uint32 range is treated as the slowest one-star result, while unusable config falls back to three stars
func (e *Engine) dungeonStar(did uint32, consumeTime uint64) uint32 {
	if e.tables == nil || did == 0 {
		return 3
	}
	t1, t2, t3, ok := e.configStarTimers("Dungeon", "Dungeon", did, "dungeon")
	if !ok {
		return 3
	}
	if consumeTime > uint64(^uint32(0)) {
		return 1
	}
	return starFromTimers(uint32(consumeTime), t1, t2, t3)
}

// migrateChallengeStarsOnLogin 在登录读档时按毫秒最佳用时重算挑战星级，只提升不降低
// 旧版本把毫秒用时与秒级阈值比较，存档星级可能偏低；同一字段在用时为零或阈值缺失时也写入过三星回退，因此不能用覆盖
// 版本号达到常量后直接跳过，重复登录或存档回滚都只会再执行同一确定性计算，阈值口径变化时递增常量即可重跑
//
// migrateChallengeStarsOnLogin recomputes challenge stars from millisecond best times on login and only raises them
// Older builds compared millisecond elapsed time with second thresholds, so stored stars may be too low; the same field also received the three-star fallback for zero time or missing config, so overwriting is unsafe
// It skips once the stored version reaches the constant, and repeated logins or archive rollbacks only re-run the same deterministic computation, while a constant bump re-runs it after threshold changes
func (e *Engine) migrateChallengeStarsOnLogin(pid uint32) {
	if pid == 0 || e.store == nil {
		return
	}
	e.invMu.Lock()
	defer e.invMu.Unlock()
	st := e.loadWorldExt(pid)
	if st.ChallengeStarVersion >= challengeStarMigrationVersion {
		return
	}
	ids := make([]uint32, 0, len(st.ChallengeBestTimes))
	for cid, useTime := range st.ChallengeBestTimes {
		if useTime > 0 {
			ids = append(ids, cid)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	raised := 0
	for _, cid := range ids {
		star, ok := e.challengeStarFromBest(cid, st.ChallengeBestTimes[cid])
		if !ok {
			continue
		}
		prev := st.ChallengeStars[cid]
		if prev >= star {
			continue
		}
		st.ChallengeStars[cid] = star
		raised++
		log.Printf("[game] migrate challenge star pid=%d id=%d use_ms=%d star=%d -> %d", pid, cid, st.ChallengeBestTimes[cid], prev, star)
	}
	st.ChallengeStarVersion = challengeStarMigrationVersion
	e.saveWorldExt(pid, st)
	log.Printf("[game] migrate challenge stars pid=%d version=%d raised=%d", pid, challengeStarMigrationVersion, raised)
}

// inscriptionConfigLevels 从 Inscription.Inscription.InscriptionGroupInfo 读取铭文配置的全部等级并升序返回
// 请求携带物品号时沿用 itemDetailInscriptionID 解析真实配置主键，表、行或等级列表缺失都返回空列表
//
// inscriptionConfigLevels reads every configured level from Inscription.Inscription.InscriptionGroupInfo in ascending order
// Item-number inputs reuse itemDetailInscriptionID to resolve the config key, and a missing table, row, or level list returns an empty list
func (e *Engine) inscriptionConfigLevels(iid uint32) []uint32 {
	if e.tables == nil || iid == 0 {
		return nil
	}
	key, ok := e.itemDetailInscriptionID(iid)
	if !ok {
		return nil
	}
	rows, err := e.tables.LoadSheet("Inscription", "Inscription")
	if err != nil {
		return nil
	}
	row, ok := rows[int32(key)]
	if !ok {
		return nil
	}
	seen := make(map[uint32]bool)
	levels := make([]uint32, 0, 1)
	for _, group := range configList(row, "InscriptionGroupInfo") {
		lv, ok := messageInt32(group, "Level")
		if !ok {
			continue
		}
		if seen[uint32(lv)] {
			continue
		}
		seen[uint32(lv)] = true
		levels = append(levels, uint32(lv))
	}
	sort.Slice(levels, func(i, j int) bool { return levels[i] < levels[j] })
	return levels
}

// inscriptionLevel 结合持久化等级与铭文配置返回可展示的真实等级
// 已存等级命中配置时原样返回，低于下限取最低档，高于上限取最高档，配置缺失时沿用已存等级或回退一级
//
// inscriptionLevel combines the persisted level with inscription config to return the level shown to the client
// A persisted level present in config is returned as is, out-of-range values clamp to the lowest or highest tier, and missing config keeps the persisted value or falls back to level one
func (e *Engine) inscriptionLevel(iid, persisted uint32) uint32 {
	levels := e.inscriptionConfigLevels(iid)
	if len(levels) == 0 {
		if persisted > 0 {
			return persisted
		}
		return 1
	}
	if persisted <= levels[0] {
		return levels[0]
	}
	if persisted >= levels[len(levels)-1] {
		return levels[len(levels)-1]
	}
	for _, lv := range levels {
		if lv == persisted {
			return lv
		}
	}
	return levels[0]
}

// dungeonOperateType 把 1347 的 operateType 枚举解析为 START=0 与 END=1，并报告是否识别成功
// protojson 会把枚举解成字符串，因此同时接受 operateType 与 operate_type 两种键以及带类型前缀的写法，无法识别时不动计时状态
//
// dungeonOperateType parses the 1347 operateType enum into START=0 and END=1 and reports whether it was recognized
// protojson decodes enums as strings, so case variants and type-prefixed names are accepted, and an unknown value leaves the timer state untouched
func dungeonOperateType(req map[string]any) (uint32, bool) {
	raw, ok := req["operateType"]
	if !ok {
		raw = req["operate_type"]
	}
	// START 是枚举零值，protojson 会省略该字段，因此缺键等价于 START
	//
	// START is the zero enum value and protojson omits it, so a missing key is equivalent to START
	if raw == nil {
		return 0, true
	}
	switch v := raw.(type) {
	case string:
		s := strings.ToLower(v)
		switch {
		case strings.HasSuffix(s, "end"):
			return 1, true
		case strings.HasSuffix(s, "start"):
			return 0, true
		}
	case float64:
		if v == 0 || v == 1 {
			return uint32(v), true
		}
	case uint32:
		if v == 0 || v == 1 {
			return v, true
		}
	}
	return 0, false
}

// handleChallengeFriendRank 回 1302 好友挑战排行，rankInfo 带好友成绩，selfChallenge 带本玩家成绩
// 客户端启动时用 StarTimer1×1000 填充占位用时，收到 challengeInfos 后按其中的 useTime 覆盖，两者同为毫秒
// 官服抓包里 rankInfo 是好友条目而 selfChallenge 才是本人，因此本玩家不进入 rankInfo
//
// handleChallengeFriendRank answers the 1302 friend challenge rank with friend entries in rankInfo and the caller's own results in selfChallenge
// The client seeds placeholder times from StarTimer1×1000 and overwrites them with the useTime values in challengeInfos, which are milliseconds as well
// Official captures keep the caller out of rankInfo because the caller's results travel in selfChallenge
func (e *Engine) handleChallengeFriendRank(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadWorldExt(pid)
	_ = sess.SendJSON(1302, pkt.Head.PacketID, map[string]any{
		"status":        "StatusCode_OK",
		"rankInfo":      e.buildChallengeFriendRankInfo(pid),
		"selfChallenge": buildPlayerChallengeCache(pid, st.ChallengeBestTimes),
	})
}

// buildChallengeFriendRankInfo 用好友列表与各自最佳用时构造 1302.rankInfo，只收录至少有一条成绩的好友
// 条目形状与官服约定一致为 ChallengeFriendRankInfo{playerInfo, challenge}，其中 challenge.player_id 与 playerInfo.playerId 相同
// 好友档案查不到时跳过该好友，不为它新建档案，避免只读回包路径写入新账号
//
// buildChallengeFriendRankInfo builds 1302.rankInfo from the friend list and each friend's best times, keeping only friends with at least one result
// An entry matches the official ChallengeFriendRankInfo{playerInfo, challenge} shape where challenge.player_id equals playerInfo.playerId
// A friend without a stored profile is skipped rather than created, so this read path never writes new accounts
func (e *Engine) buildChallengeFriendRankInfo(pid uint32) []map[string]any {
	out := make([]map[string]any, 0)
	if e.store == nil || pid == 0 {
		return out
	}
	friends := e.loadSocialExt(pid).Friends
	ids := make([]uint32, 0, len(friends))
	for fid := range friends {
		if fid == 0 || fid == pid {
			continue
		}
		ids = append(ids, fid)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, fid := range ids {
		bestTimes := e.loadWorldExt(fid).ChallengeBestTimes
		if !hasChallengeBestTime(bestTimes) {
			continue
		}
		prof, err := e.store.GetPlayer(context.Background(), fid)
		if err != nil || prof == nil {
			continue
		}
		out = append(out, map[string]any{
			"playerInfo": e.buildPlayerBrief(prof),
			"challenge":  buildPlayerChallengeCache(fid, bestTimes),
		})
	}
	return out
}

// hasChallengeBestTime 报告最佳用时表里是否存在正数成绩
// 只有星级没有用时的挑战不写入 challenge_infos，因此这类条目不算作有成绩
//
// hasChallengeBestTime reports whether the best-time map holds any positive result
// A challenge with only a star and no time carries no challenge_infos entry, so it does not count as a result here
func hasChallengeBestTime(bestTimes map[uint32]uint32) bool {
	for _, useTime := range bestTimes {
		if useTime > 0 {
			return true
		}
	}
	return false
}

// buildPlayerChallengeCache 构造 PlayerChallengeCache，challengeInfos 按挑战编号升序且只收录正数最佳用时
// useTime 保持存档中的毫秒原值，客户端自行除以 1000 显示；没有最佳用时的挑战不写入，让客户端保留自己的占位值
//
// buildPlayerChallengeCache builds a PlayerChallengeCache whose challengeInfos are sorted by challenge ID and hold positive best times only
// useTime keeps the stored millisecond value because the client divides it by 1000 for display, and challenges without a best time are omitted so the client keeps its placeholder
func buildPlayerChallengeCache(pid uint32, bestTimes map[uint32]uint32) map[string]any {
	ids := make([]uint32, 0, len(bestTimes))
	for cid, useTime := range bestTimes {
		if useTime > 0 {
			ids = append(ids, cid)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	infos := make([]map[string]any, 0, len(ids))
	for _, cid := range ids {
		infos = append(infos, map[string]any{
			"challenge_id": cid,
			"use_time":     bestTimes[cid],
		})
	}
	return map[string]any{
		"player_id":       pid,
		"challenge_infos": infos,
	}
}

func (e *Engine) handleChallengeStateUpdate(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	cid := readUint32Field(req, "challenge_id")
	if cid == 0 {
		cid = readUint32Field(req, "challengeId")
	}
	useTime := readUint32Field(req, "use_time")
	if useTime == 0 {
		useTime = readUint32Field(req, "useTime")
	}
	bState, _ := req["battle_state"].(string)
	if bState == "" {
		bState, _ = req["battleState"].(string)
	}

	var bestTime uint32 = useTime
	var star uint32
	var boxIdx uint32
	var firstClear bool
	replyState := bState

	// Fail 与 Reset 不写最佳用时、星级与首通宝箱，只把挑战点从 Opening 复原
	// 客户端对这两态的响应分支为空，改发 Finish 且用时为零可让它走 SetState(0)，同时零用时不会被判定为通关
	//
	// Fail and Reset record neither best times, stars, nor the first-clear box, and only restore the challenge point from Opening
	// The client leaves both response branches empty, so replying with Finish and a zero time makes it call SetState(0) without treating the run as a clear
	switch bState {
	case "Fail", "Reset":
		replyState = "Finish"
		bestTime = 0
	}

	// 挑战 Finish 只在首次通过时刷新成绩与宝箱索引
	// Challenge 表没有奖励字段，客户端不展示固定金币，因此这里不铸造物品
	//
	// Challenge Finish refreshes scores and the box index only on the first clear
	// The Challenge table has no reward field and the client does not display fixed gold, so no item is minted
	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	if cid != 0 && bState == "Finish" {
		if prev, ok := st.ChallengeBestTimes[cid]; ok && prev > 0 && (useTime == 0 || prev < useTime) {
			bestTime = prev
		} else if useTime > 0 {
			st.ChallengeBestTimes[cid] = useTime
			bestTime = useTime
		}
		star = e.challengeStar(cid, useTime)
		if st.ChallengeStars[cid] < star {
			st.ChallengeStars[cid] = star
		} else {
			star = st.ChallengeStars[cid]
		}
		if !st.ChallengeRewarded[cid] {
			st.ChallengeRewarded[cid] = true
			firstClear = true
			st.DynamicBoxSeq++
			boxIdx = st.DynamicBoxSeq
		}
		e.saveWorldExt(pid, st)
	}
	e.invMu.Unlock()

	if firstClear && star > 0 {
		log.Printf("[game] challenge %d has no configured reward field", cid)
	}

	cdata := map[string]any{
		"challengeId": cid,
		"useTime":     bestTime,
	}
	if bState != "" {
		cdata["state"] = replyState
	}
	if star > 0 {
		cdata["star"] = star
	}
	out := map[string]any{
		"status":         "StatusCode_OK",
		"challenge_data": cdata,
	}
	if boxIdx > 0 {
		out["dynamicTreasureBoxBaseInfo"] = map[string]any{
			"boxId": uint32(300000),
			"index": boxIdx,
		}
	}
	_ = sess.SendJSON(1322, pkt.Head.PacketID, out)
}

func (e *Engine) handleRiddleStateUpdate(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	rid := readUint32Field(req, "riddle_id")
	if rid == 0 {
		rid = readUint32Field(req, "riddleId")
	}
	bState, _ := req["battle_state"].(string)
	if bState == "" {
		bState, _ = req["battleState"].(string)
	}
	isWin, _ := req["is_win"].(bool)
	if !isWin {
		isWin, _ = req["isWin"].(bool)
	}

	var boxIdx uint32
	firstClear := false

	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	if rid != 0 {
		if bState == "Finish" && isWin {
			if st.RiddleStates[rid] != "Finish" {
				firstClear = true
			}
			st.DynamicBoxSeq++
			boxIdx = st.DynamicBoxSeq
		}
		if bState != "" {
			st.RiddleStates[rid] = bState
		}
		e.saveWorldExt(pid, st)
	}
	e.invMu.Unlock()

	rdata := map[string]any{
		"riddleId": rid,
		"isWin":    isWin,
	}
	if bState != "" {
		rdata["state"] = bState
	}
	out := map[string]any{
		"status":      "StatusCode_OK",
		"riddle_data": rdata,
	}
	if boxIdx > 0 {
		out["dynamicTreasureBoxBaseInfo"] = map[string]any{
			"boxId": rid,
			"index": boxIdx,
		}
	}
	_ = sess.SendJSON(1324, pkt.Head.PacketID, out)

	if isWin {
		_ = e.grantConfigRewards(pid, e.riddleConfigRewards(rid, firstClear))
	}
}

func (e *Engine) handleFlagBattleStateUpdate(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	bid := readUint32Field(req, "battle_id")
	if bid == 0 {
		bid = readUint32Field(req, "battleId")
	}
	bState, _ := req["battle_state"].(string)
	if bState == "" {
		bState, _ = req["battleState"].(string)
	}
	missionType := req["mission_type"]
	if missionType == nil {
		missionType = req["missionType"]
	}
	if mtStr, ok := missionType.(string); ok && mtStr == "EMissionType_ScenicSpot" {
		bState = "Finish"
	}

	var finishTimes uint32
	var boxIdx uint32
	firstClear := false

	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	if bid != 0 {
		if bState == "Finish" {
			if st.FlagBattleTimes[bid] == 0 {
				firstClear = true
				st.DynamicBoxSeq++
				boxIdx = st.DynamicBoxSeq
			}
			st.FlagBattleTimes[bid]++
		}
		finishTimes = st.FlagBattleTimes[bid]
		if bState != "" {
			st.FlagBattleStates[bid] = bState
		}
		e.saveWorldExt(pid, st)
	}
	e.invMu.Unlock()

	bdata := map[string]any{
		"battleId":    bid,
		"finishTimes": finishTimes,
	}
	if bState != "" {
		bdata["state"] = bState
	}
	if missionType != nil {
		bdata["type"] = missionType
	} else if bid != 0 {
		owners := combatSceneOwnersFor(e)
		bdata["type"] = flagMissionTypeValue(owners.flagTypes[bid])
	}
	out := map[string]any{
		"status":      "StatusCode_OK",
		"battle_data": bdata,
	}
	if boxIdx > 0 {
		out["dynamicTreasureBoxBaseInfo"] = map[string]any{
			"boxId": uint32(300000),
			"index": boxIdx,
		}
	}
	_ = sess.SendJSON(1326, pkt.Head.PacketID, out)

	if firstClear && bState == "Finish" {
		log.Printf("[game] flag battle %d has no configured reward field", bid)
	}
}

func (e *Engine) handleBattleEncounterStateUpdate(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	eid := readUint32Field(req, "battle_id")
	if eid == 0 {
		eid = readUint32Field(req, "encounter_id")
	}
	bState, _ := req["battle_state"].(string)
	if bState == "" {
		bState, _ = req["battleState"].(string)
	}

	var boxIdx uint32
	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	if eid != 0 && bState != "" {
		if bState == "Finish" {
			st.DynamicBoxSeq++
			boxIdx = st.DynamicBoxSeq
		}
		st.EncounterStates[eid] = bState
		e.saveWorldExt(pid, st)
	}
	e.invMu.Unlock()

	edata := map[string]any{"battleId": eid}
	if bState != "" {
		edata["state"] = bState
	}
	out := map[string]any{
		"status":    "StatusCode_OK",
		"encounter": edata,
	}
	if boxIdx > 0 {
		edata["boxId"] = uint32(300000)
		out["dynamicTreasureBoxBaseInfo"] = map[string]any{
			"boxId": uint32(300000),
			"index": boxIdx,
		}
	}
	_ = sess.SendJSON(1328, pkt.Head.PacketID, out)
}

func (e *Engine) handleBattleEncounterInfo(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	st := e.loadWorldExt(pid)
	var list []map[string]any
	if rawIDs, ok := req["encounter_ids"].([]any); ok {
		for _, v := range rawIDs {
			if f, ok := v.(float64); ok && f > 0 {
				eid := uint32(f)
				item := map[string]any{"battleId": eid}
				if bState := st.EncounterStates[eid]; bState != "" {
					item["state"] = bState
				}
				list = append(list, item)
			}
		}
	}
	_ = sess.SendJSON(1330, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"encounters": list,
	})
}

func (e *Engine) handleDungeonRepeatEnter(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	ws := e.loadWorldState(pid)
	did := ws.ActiveDungeonID
	if v := readUint32Field(req, "dungeon_id"); v != 0 {
		did = v
	}
	team := e.loadTeam(pid)
	if c := readUint32Field(req, "char1"); c != 0 {
		team.Char1 = c
	}
	if c := readUint32Field(req, "char2"); c != 0 {
		team.Char2 = c
	}
	if c := readUint32Field(req, "char3"); c != 0 {
		team.Char3 = c
	}
	pos, rot := dungeonTransformFromReq(req)
	// 1331 不携带落点，重复进入同样按副本配置取出生点，避免整队回到坐标原点
	//
	// 1331 carries no transform, so a repeated entry also resolves the configured spawn instead of putting the team at the origin
	pos, rot = e.dungeonSpawnPoint(did, pos, rot)
	_ = sess.SendJSON(1332, pkt.Head.PacketID, map[string]any{
		"status":               "StatusCode_OK",
		"team":                 e.buildDungeonSceneTeam(pid, team, pos, rot),
		"dungeon_data":         e.buildDungeonDataProto(pid, did, team, pos, rot),
		"treasureBoxes":        e.buildDungeonTreasureBoxSnapshot(pid, did),
		"gatherLimits":         dungeonGatherLimits(),
		"currentGatherGroupId": uint32(0),
	})
}

func (e *Engine) handleDungeonTaskFinishReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	did := readUint32Field(req, "dungeon_id")

	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	already := st.DungeonTaskClaimed[did]
	if did != 0 && !already {
		st.DungeonTaskClaimed[did] = true
		e.saveWorldExt(pid, st)
	}
	e.invMu.Unlock()

	var rewards []map[string]any
	if !already && did != 0 {
		rewards = e.grantConfigRewards(pid, e.dungeonConfigRewards(pid, did, "DungeonTaskFinishReward"))
	}
	_ = sess.SendJSON(1344, pkt.Head.PacketID, map[string]any{
		"status":  "StatusCode_OK",
		"rewards": rewards,
	})
}

func (e *Engine) handleDungeonStarReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	did := readUint32Field(req, "dungeon_id")

	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	already := st.DungeonStarClaimed[did]
	if did != 0 && !already {
		st.DungeonStarClaimed[did] = true
		e.saveWorldExt(pid, st)
	}
	e.invMu.Unlock()

	var rewards []map[string]any
	if !already && did != 0 {
		rewards = e.grantConfigRewards(pid, e.dungeonConfigRewards(pid, did, "DungeonStarReward"))
	}
	_ = sess.SendJSON(1346, pkt.Head.PacketID, map[string]any{
		"status":  "StatusCode_OK",
		"rewards": rewards,
	})
}

func (e *Engine) handleDungeonOperate(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	var consumeTime uint64
	star := uint32(3)
	// 1347 的 START 记录当前副本的计时起点，END 才按实际耗时与 Dungeon 表阈值结算星级
	// 没有起点或无法识别 operateType 时保持旧的 0/3 回退，避免误报耗时
	//
	// 1347 START records the timer origin of the active dungeon, and END settles the star from measured elapsed time and Dungeon thresholds
	// Without a recorded origin or with an unknown operateType, the previous 0/3 fallback keeps the reply harmless
	if op, ok := dungeonOperateType(req); ok {
		e.invMu.Lock()
		st := e.loadWorldExt(pid)
		did := e.loadWorldState(pid).ActiveDungeonID
		if did == 0 {
			did = st.DungeonOperateDungeonID
		}
		if op == 0 {
			st.DungeonOperateDungeonID = did
			st.DungeonOperateStart = time.Now().UnixMilli()
			e.saveWorldExt(pid, st)
		} else if st.DungeonOperateStart > 0 && st.DungeonOperateDungeonID != 0 {
			elapsed := time.Now().UnixMilli() - st.DungeonOperateStart
			if elapsed > 0 {
				consumeTime = uint64(elapsed / 1000)
			}
			st.DungeonOperateStart = 0
			st.DungeonOperateDungeonID = 0
			e.saveWorldExt(pid, st)
			star = e.dungeonStar(did, consumeTime)
		}
		e.invMu.Unlock()
	}
	_ = sess.SendJSON(1348, pkt.Head.PacketID, map[string]any{
		"status":      "StatusCode_OK",
		"consumeTime": consumeTime,
		"star":        star,
	})
}

func (e *Engine) handleTempPackSimple(sess *netx.Session, pkt netx.Packet, rspID uint32) {
	_ = sess.SendJSON(rspID, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
	})
}

func (e *Engine) handleWeaponInscriptionInlaid(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	wid := readUint32Field(req, "weaponInstanceId")
	iid := readUint32Field(req, "inscriptionId")

	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	bag := e.loadEquipBag(pid)
	if wid != 0 && iid != 0 {
		if old, ok := st.WeaponInscriptions[wid]; ok && old != iid {
			st.InscriptionLevels[wid] = 0
		}
		st.WeaponInscriptions[wid] = iid
		st.InscriptionLevels[wid] = e.inscriptionLevel(iid, st.InscriptionLevels[wid])
		e.saveWorldExt(pid, st)
	}
	e.invMu.Unlock()

	weaponInstances := make([]map[string]any, 0, len(bag.Weapons))
	for _, w := range bag.Weapons {
		wm := w.toProtoMap()
		if inlaid, ok := st.WeaponInscriptions[w.InstanceID]; ok && inlaid != 0 {
			wm["inscription1"] = inlaid
		}
		weaponInstances = append(weaponInstances, wm)
	}
	inscriptionIDs := make([]uint32, 0, len(st.WeaponInscriptions))
	for weaponID := range st.WeaponInscriptions {
		inscriptionIDs = append(inscriptionIDs, weaponID)
	}
	sort.Slice(inscriptionIDs, func(i, j int) bool { return inscriptionIDs[i] < inscriptionIDs[j] })
	inscriptions := make([]map[string]any, 0, len(inscriptionIDs))
	items := make([]map[string]any, 0, len(inscriptionIDs))
	for _, weaponID := range inscriptionIDs {
		inscriptionID := st.WeaponInscriptions[weaponID]
		level := e.inscriptionLevel(inscriptionID, st.InscriptionLevels[weaponID])
		inscriptions = append(inscriptions, map[string]any{
			"inscriptionId":    inscriptionID,
			"weaponInstanceId": weaponID,
			"level":            level,
		})
		items = append(items, map[string]any{
			"mainItem": map[string]any{
				"itemId":  inscriptionID,
				"itemTag": "EBagItemTag_Inscription",
				"inscription": map[string]any{
					"inscriptionId":    inscriptionID,
					"weaponInstanceId": weaponID,
					"level":            level,
				},
			},
		})
	}

	// 1702 按协议回填武器实例、铭文与道具列表，避免只回 status 导致客户端铭文面板拿不到数据
	//
	// WeaponInscriptionInlaidRsp fills weapon instances, inscriptions, and items per protocol so the inscription panel is not left empty
	_ = sess.SendJSON(1702, pkt.Head.PacketID, map[string]any{
		"status":          "StatusCode_OK",
		"weaponInstances": weaponInstances,
		"inscriptions":    inscriptions,
		"items":           items,
	})
}

func (e *Engine) handleWeaponInscriptionRemove(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	wid := readUint32Field(req, "weaponInstanceId")

	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	delete(st.WeaponInscriptions, wid)
	delete(st.InscriptionLevels, wid)
	e.saveWorldExt(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1704, pkt.Head.PacketID, map[string]any{
		"status":           "StatusCode_OK",
		"weaponInstanceId": wid,
	})
}

func (e *Engine) handleCollectVoiceRegion(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	vid := readUint32Field(req, "voiceId")

	out := map[string]any{"status": "StatusCode_OK"}

	// 同一玩家的收集进度与播放状态在玩家锁内串行更新，内层 invMu 继续保护共享的世界扩展状态
	// 播放窗口内的请求只记录收集进度并返回 OK，省略 voiceId 以避免客户端中断当前语音
	//
	// Collection progress and playback state serialize under the player lock for one player, while the inner invMu continues protecting shared world-extension state
	// Requests inside the playback window only record collection progress and return OK, omitting voiceId so the client does not interrupt the current voice
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	if vid != 0 {
		st.VoiceRegions[vid] = true
		now := time.Now().UnixMilli()
		if now >= st.VoicePlayingUntil {
			out["voiceId"] = vid
			st.VoicePlayingID = vid
			st.VoicePlayingUntil = now + e.effectiveVoicePlaybackMillis()
		}
		e.saveWorldExt(pid, st)
	}
	e.invMu.Unlock()

	_ = sess.SendJSON(1952, pkt.Head.PacketID, out)
}

func (e *Engine) handleCharacterDead(sess *netx.Session, pkt netx.Packet) {
	_ = sess.SendJSON(1954, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
}

func (e *Engine) handleCharacterGatherWeaponUpdate(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	cid := readUint32Field(req, "character_id")
	wid := readUint32Field(req, "weapon_id")

	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	if cid != 0 {
		st.GatherWeapons[cid] = wid
		e.saveWorldExt(pid, st)
	}
	e.invMu.Unlock()

	_ = sess.SendJSON(1956, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	e.broadcastGatherWeaponSceneUpdate(sess, cid, wid)
}

// broadcastGatherWeaponSceneUpdate 把新装备的采集工具实例号写入角色场景快照并向同频道他人广播 1208 装备更新
// 1016 快照只在进入场景时生成，切换捕虫网、斧头、矿锤或鱼竿时不会重发，因此需要增量同步 SceneCharacter.gatherWeapon
// 客户端在 1208.player_id 等于接收者本人时会跳过整个 switch，所以这里只发给同频道其他会话
//
// broadcastGatherWeaponSceneUpdate writes the newly equipped gather weapon instance ID into the live scene snapshot and broadcasts a 1208 equip update to channel peers
// The 1016 snapshot is built on scene entry only, so switching the insect net, logging axe, mining hammer, or fishing rod needs an incremental SceneCharacter.gatherWeapon update
// The client skips the whole 1208 switch when player_id matches the receiver, so the notice goes only to other sessions in the channel
func (e *Engine) broadcastGatherWeaponSceneUpdate(sess *netx.Session, charID, weaponID uint32) {
	if e.scenes == nil || sess == nil || charID == 0 {
		return
	}
	pid, _ := sess.PlayerInfo()
	sceneID, channelID := sess.Location()
	if pid == 0 || sceneID == 0 {
		return
	}
	peers := e.scenes.Peers(sceneID, channelID, sess.ID())
	if len(peers) == 0 {
		return
	}

	sp := e.buildLiveScenePlayer(sess)
	team, ok := sp["team"].(map[string]any)
	if !ok {
		return
	}
	// 按快照当前渲染的角色定位槽位，live 状态中的角色优先于编队首位
	// The slot is located by the character rendered in the snapshot, and the live state character takes priority over the first team slot
	slot := "char1"
	if live, ok := e.scenes.GetLiveState(sess.ID()); ok && live.CharID != 0 {
		charID = live.CharID
	}
	for _, key := range []string{"char1", "char2", "char3"} {
		c, ok := team[key].(map[string]any)
		if ok && readUint32Field(c, "char_id") == charID {
			slot = key
			break
		}
	}
	c, ok := team[slot].(map[string]any)
	if !ok {
		return
	}
	c["gatherWeapon"] = weaponID

	e.scenes.BroadcastSceneAction(peers, pid, []map[string]any{
		{
			"action_type": "SceneActionType_UPDATE_EQUIP",
			"player":      sp,
		},
	})
}

// disassembleRewardsForWeapon 按真实配置链计算武器分解奖励，链路任一环缺失时返回空并记录告警
// 配置链：Weapon.Weapon.WeaponPropertyID -> Weapon.WeaponProperty.WeaponPropertyGroupInfo 按等级命中 DisassembleID -> Weapon.WeaponDisassemble.WeaponDisassembleItem
//
// disassembleRewardsForWeapon resolves weapon disassembly rewards from the real config chain and logs when any link is missing
// Chain: Weapon.Weapon.WeaponPropertyID -> Weapon.WeaponProperty.WeaponPropertyGroupInfo matched by level for DisassembleID -> Weapon.WeaponDisassemble.WeaponDisassembleItem
func (e *Engine) disassembleRewardsForWeapon(weaponID, level uint32) []gamedata.RewardItem {
	if e.tables == nil {
		log.Printf("[game] disassemble has no instance-to-config mapping for weapon %d", weaponID)
		return nil
	}
	weaponRows, err := e.tables.LoadSheet("Weapon", "Weapon")
	if err != nil {
		log.Printf("[game] disassemble weapon %d load Weapon sheet failed: %v", weaponID, err)
		return nil
	}
	weaponRow, ok := weaponRows[int32(weaponID)]
	if !ok {
		log.Printf("[game] disassemble weapon %d missing Weapon row", weaponID)
		return nil
	}
	propID := uint32(dynamicInt32(weaponRow, "WeaponPropertyID"))
	if propID == 0 {
		log.Printf("[game] disassemble weapon %d missing WeaponPropertyID", weaponID)
		return nil
	}
	propRows, err := e.tables.LoadSheet("Weapon", "WeaponProperty")
	if err != nil {
		log.Printf("[game] disassemble weapon %d load WeaponProperty failed: %v", weaponID, err)
		return nil
	}
	propRow, ok := propRows[int32(propID)]
	if !ok {
		log.Printf("[game] disassemble weapon %d missing WeaponProperty %d", weaponID, propID)
		return nil
	}
	var disassembleID uint32
	for _, group := range configList(propRow, "WeaponPropertyGroupInfo") {
		minLevel, _ := messageInt32(group, "MinLevel")
		maxLevel, _ := messageInt32(group, "MaxLevel")
		if minLevel <= 0 || maxLevel <= 0 {
			continue
		}
		if level >= uint32(minLevel) && level <= uint32(maxLevel) {
			id, _ := messageInt32(group, "DisassembleID")
			disassembleID = uint32(id)
			break
		}
	}
	if disassembleID == 0 {
		log.Printf("[game] disassemble weapon %d level %d missing DisassembleID in WeaponProperty %d", weaponID, level, propID)
		return nil
	}
	disRows, err := e.tables.LoadSheet("Weapon", "WeaponDisassemble")
	if err != nil {
		log.Printf("[game] disassemble weapon %d load WeaponDisassemble failed: %v", weaponID, err)
		return nil
	}
	disRow, ok := disRows[int32(disassembleID)]
	if !ok {
		log.Printf("[game] disassemble weapon %d missing WeaponDisassemble %d", weaponID, disassembleID)
		return nil
	}
	return e.rollDisassembleItems(configList(disRow, "WeaponDisassembleItem"), "weapon", weaponID, disassembleID)
}

// disassembleRewardsForArmor 按真实配置链计算护甲/模组分解奖励，链路任一环缺失时返回空并记录告警
// 配置链：Armor.Armor.ArmorPropertyID -> Armor.ArmorProperty.ArmorPropertyGroupInfo 按等级命中 DisassembleID -> Armor.ArmorDisassemble.ArmorDisassembleItem
//
// disassembleRewardsForArmor resolves armor/module disassembly rewards from the real config chain and logs when any link is missing
// Chain: Armor.Armor.ArmorPropertyID -> Armor.ArmorProperty.ArmorPropertyGroupInfo matched by level for DisassembleID -> Armor.ArmorDisassemble.ArmorDisassembleItem
func (e *Engine) disassembleRewardsForArmor(armorID, level uint32) []gamedata.RewardItem {
	if e.tables == nil {
		log.Printf("[game] disassemble has no instance-to-config mapping for armor %d", armorID)
		return nil
	}
	armorRows, err := e.tables.LoadSheet("Armor", "Armor")
	if err != nil {
		log.Printf("[game] disassemble armor %d load Armor sheet failed: %v", armorID, err)
		return nil
	}
	armorRow, ok := armorRows[int32(armorID)]
	if !ok {
		log.Printf("[game] disassemble armor %d missing Armor row", armorID)
		return nil
	}
	propID := uint32(dynamicInt32(armorRow, "ArmorPropertyID"))
	if propID == 0 {
		log.Printf("[game] disassemble armor %d missing ArmorPropertyID", armorID)
		return nil
	}
	propRows, err := e.tables.LoadSheet("Armor", "ArmorProperty")
	if err != nil {
		log.Printf("[game] disassemble armor %d load ArmorProperty failed: %v", armorID, err)
		return nil
	}
	propRow, ok := propRows[int32(propID)]
	if !ok {
		log.Printf("[game] disassemble armor %d missing ArmorProperty %d", armorID, propID)
		return nil
	}
	var disassembleID uint32
	for _, group := range configList(propRow, "ArmorPropertyGroupInfo") {
		minLevel, _ := messageInt32(group, "MinLevel")
		maxLevel, _ := messageInt32(group, "MaxLevel")
		if minLevel <= 0 || maxLevel <= 0 {
			continue
		}
		if level >= uint32(minLevel) && level <= uint32(maxLevel) {
			id, _ := messageInt32(group, "DisassembleID")
			disassembleID = uint32(id)
			break
		}
	}
	if disassembleID == 0 {
		log.Printf("[game] disassemble armor %d level %d missing DisassembleID in ArmorProperty %d", armorID, level, propID)
		return nil
	}
	disRows, err := e.tables.LoadSheet("Armor", "ArmorDisassemble")
	if err != nil {
		log.Printf("[game] disassemble armor %d load ArmorDisassemble failed: %v", armorID, err)
		return nil
	}
	disRow, ok := disRows[int32(disassembleID)]
	if !ok {
		log.Printf("[game] disassemble armor %d missing ArmorDisassemble %d", armorID, disassembleID)
		return nil
	}
	return e.rollDisassembleItems(configList(disRow, "ArmorDisassembleItem"), "armor", armorID, disassembleID)
}

// rollDisassembleItems 按分解条目概率与数量区间生成奖励，ItemRate>=1 必得，rate<1 按概率判定
//
// rollDisassembleItems rolls disassembly reward entries; ItemRate>=1 is guaranteed, rate<1 is a probability gate
func (e *Engine) rollDisassembleItems(items []protoreflect.Message, kind string, configID, disassembleID uint32) []gamedata.RewardItem {
	out := make([]gamedata.RewardItem, 0, len(items))
	for _, item := range items {
		itemID, _ := messageInt32(item, "ItemID")
		minCount, _ := messageInt32(item, "ItemMinCount")
		maxCount, _ := messageInt32(item, "ItemMaxCount")
		if itemID <= 0 || minCount <= 0 || maxCount < minCount {
			continue
		}
		rate := float64(1)
		if fd := item.Descriptor().Fields().ByName("ItemRate"); fd != nil {
			rate = item.Get(fd).Float()
		}
		if rate <= 0 {
			continue
		}
		if rate < 1 && rand.Float64() >= rate {
			continue
		}
		count := minCount
		if maxCount > minCount {
			count += int32(rand.Intn(int(maxCount-minCount) + 1))
		}
		if count <= 0 {
			continue
		}
		out = append(out, gamedata.RewardItem{ItemID: uint32(itemID), Count: uint32(count)})
	}
	if len(out) == 0 {
		log.Printf("[game] disassemble %s %d disassemble %d produced no reward items", kind, configID, disassembleID)
	}
	return out
}

func (e *Engine) handleEquipDisassemble(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	var weaponIDs, armorIDs []uint32
	if raw, ok := req["weaponIds"].([]any); ok {
		for _, v := range raw {
			if f, ok := v.(float64); ok && f > 0 {
				weaponIDs = append(weaponIDs, uint32(f))
			}
		}
	}
	if raw, ok := req["armorIds"].([]any); ok {
		for _, v := range raw {
			if f, ok := v.(float64); ok && f > 0 {
				armorIDs = append(armorIDs, uint32(f))
			}
		}
	}

	// 分解必须在装备包中真实移除请求实例，且仅对玩家持有、未锁定且存在的实例发放配置奖励
	// 穿戴中实例允许分解，服务端同步清理角色预设与外观引用；只要请求里含无效实例就整单拒绝
	//
	// Disassembly removes requested instances from the equipment bag and grants config rewards only for instances the player owns, that are unlocked, and that exist
	// Worn instances may be disassembled and the server clears character preset and appearance references; any invalid instance rejects the whole request
	status := "StatusCode_OK"
	var items []map[string]any
	var disassembledWeapons, disassembledArmors []uint32
	var rewards []gamedata.RewardItem

	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	weaponIndex := make(map[uint32]int, len(bag.Weapons))
	for i, w := range bag.Weapons {
		weaponIndex[w.InstanceID] = i
	}
	armorIndex := make(map[uint32]int, len(bag.Armors))
	for i, a := range bag.Armors {
		armorIndex[a.InstanceID] = i
	}

	valid := len(weaponIDs) > 0 || len(armorIDs) > 0
	if valid {
		seen := make(map[uint32]bool, len(weaponIDs)+len(armorIDs))
		for _, id := range weaponIDs {
			if seen[id] {
				valid = false
				break
			}
			seen[id] = true
			idx, ok := weaponIndex[id]
			if !ok || bag.Weapons[idx].IsLock {
				valid = false
				break
			}
		}
		if valid {
			for _, id := range armorIDs {
				if seen[id] {
					valid = false
					break
				}
				seen[id] = true
				idx, ok := armorIndex[id]
				if !ok || bag.Armors[idx].IsLock {
					valid = false
					break
				}
			}
		}
	}

	if valid {
		disassembledWeapons = append([]uint32(nil), weaponIDs...)
		disassembledArmors = append([]uint32(nil), armorIDs...)
		removeWeapon := make(map[uint32]bool, len(weaponIDs))
		for _, id := range weaponIDs {
			removeWeapon[id] = true
			if idx, ok := weaponIndex[id]; ok {
				w := bag.Weapons[idx]
				rewards = append(rewards, e.disassembleRewardsForWeapon(w.WeaponID, w.Level)...)
			}
		}
		removeArmor := make(map[uint32]bool, len(armorIDs))
		for _, id := range armorIDs {
			removeArmor[id] = true
			if idx, ok := armorIndex[id]; ok {
				a := bag.Armors[idx]
				rewards = append(rewards, e.disassembleRewardsForArmor(a.ArmorID, a.Level)...)
			}
		}

		keptWeapons := bag.Weapons[:0]
		for _, w := range bag.Weapons {
			if !removeWeapon[w.InstanceID] {
				keptWeapons = append(keptWeapons, w)
			}
		}
		keptArmors := bag.Armors[:0]
		for _, a := range bag.Armors {
			if !removeArmor[a.InstanceID] {
				keptArmors = append(keptArmors, a)
			}
		}
		bag.Weapons = keptWeapons
		bag.Armors = keptArmors
		e.saveEquipBag(pid, bag)

		roster := e.loadCharacters(pid)
		rosterChanged := false
		for charID, ch := range roster {
			changed := false
			for i, p := range ch.EquipmentPresets {
				if p == nil {
					continue
				}
				pChanged := false
				if removeWeapon[readUint32Field(p, "weapon")] {
					p["weapon"] = uint32(0)
					pChanged = true
				}
				if armors, ok := p["armors"].([]any); ok {
					for j, av := range armors {
						am, ok := av.(map[string]any)
						if !ok {
							continue
						}
						if removeArmor[readUint32Field(am, "armorId")] {
							am["armorId"] = uint32(0)
							armors[j] = am
							pChanged = true
						}
					}
					if pChanged {
						p["armors"] = armors
					}
				}
				if pChanged {
					ch.EquipmentPresets[i] = p
					changed = true
				}
			}
			for _, slot := range toolAppearanceSlots {
				if inst := slot.get(ch); inst != 0 && removeWeapon[inst] {
					slot.set(&ch, 0)
					changed = true
				}
			}
			if changed {
				roster[charID] = ch
				rosterChanged = true
			}
		}
		if rosterChanged {
			_ = e.saveCharacters(pid, roster)
		}

		if len(removeWeapon) > 0 {
			st := e.loadWorldExt(pid)
			insChanged := false
			for wid := range removeWeapon {
				if _, ok := st.WeaponInscriptions[wid]; ok {
					delete(st.WeaponInscriptions, wid)
					delete(st.InscriptionLevels, wid)
					insChanged = true
				}
			}
			if insChanged {
				e.saveWorldExt(pid, st)
			}
		}
	}
	e.invMu.Unlock()

	if !valid {
		status = "StatusCode_PARTIAL_EQUIP_DISASSEMBLE_FAILED"
		disassembledWeapons = []uint32{}
		disassembledArmors = []uint32{}
		items = []map[string]any{}
	} else {
		if len(rewards) > 0 {
			items = e.grantConfigRewards(pid, rewards)
		}
		if len(disassembledWeapons) == 0 {
			disassembledWeapons = []uint32{}
		}
		if len(disassembledArmors) == 0 {
			disassembledArmors = []uint32{}
		}
		if items == nil {
			items = []map[string]any{}
		}
	}

	_ = sess.SendJSON(1958, pkt.Head.PacketID, map[string]any{
		"status":    status,
		"items":     items,
		"character": e.buildPlayerCharactersProto(pid),
		"weaponIds": disassembledWeapons,
		"armorIds":  disassembledArmors,
	})
}

func (e *Engine) handleCharacterRevive(sess *netx.Session, pkt netx.Packet) {
	_ = sess.SendJSON(2214, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
}

func (e *Engine) handleTransmitScene(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	targetID := readUint32Field(req, "friend_id")
	if targetSess, ok := e.getOnlineSession(targetID); ok && targetSess != nil {
		tp, _ := targetSess.PlayerInfo()
		prof := e.loadOrCreateProfile(tp, "")
		_ = sess.SendJSON(2316, pkt.Head.PacketID, map[string]any{
			"status":     "StatusCode_OK",
			"scene_id":   prof.SceneID,
			"channel_id": prof.ChannelID,
		})
		return
	}
	_ = sess.SendJSON(2316, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"scene_id":   DefaultHubSceneID,
		"channel_id": uint32(1),
	})
}

func (e *Engine) handleSceneTransmit(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	targetID := readUint32Field(req, "player_id")
	if targetSess, ok := e.getOnlineSession(targetID); ok && targetSess != nil {
		tp, _ := targetSess.PlayerInfo()
		prof := e.loadOrCreateProfile(tp, "")
		_ = sess.SendJSON(2512, pkt.Head.PacketID, map[string]any{
			"status":        "StatusCode_OK",
			"scene_id":      prof.SceneID,
			"channel_id":    prof.ChannelID,
			"channel_label": prof.ChannelID,
		})
		return
	}
	_ = sess.SendJSON(2512, pkt.Head.PacketID, map[string]any{
		"status":        "StatusCode_OK",
		"scene_id":      DefaultHubSceneID,
		"channel_id":    uint32(1),
		"channel_label": uint32(1),
	})
}

// treasureIDConfigured 校验 treasure_id 是否存在于本地 Treasure.Treasure 配置表
// 表缺失时按无配置处理，拒绝任意伪造的宝藏 ID 发钱
//
// treasureIDConfigured checks whether a treasure_id exists in the local Treasure.Treasure table
// Missing table data is treated as no configuration, so forged treasure IDs are rejected
func (e *Engine) treasureIDConfigured(tid uint32) bool {
	if e.tables == nil || tid == 0 {
		return false
	}
	rows, err := e.tables.LoadSheet("Treasure", "Treasure")
	if err != nil {
		return false
	}
	_, ok := rows[int32(tid)]
	return ok
}

// achieveIDConfigured 校验 achieve_id 是否存在于本地 ArchaeologyAchieve 配置表
// 表缺失时按无配置处理，伪造成就 ID 不能发奖
//
// achieveIDConfigured checks whether an achieve_id exists in the local ArchaeologyAchieve table
// Missing table data is treated as no configuration, so forged achievement IDs cannot grant rewards
func (e *Engine) achieveIDConfigured(aid uint32) bool {
	if e.tables == nil || aid == 0 {
		return false
	}
	rows, err := e.tables.LoadSheet("ArchaeologyAchieve", "ArchaeologyAchieve")
	if err != nil {
		return false
	}
	_, ok := rows[int32(aid)]
	return ok
}

func (e *Engine) handleTreasureDig(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	tid := readUint32Field(req, "treasure_id")

	// 挖掘奖励必须在配置表存在且按宝藏实例去重，重复请求返回 REPEAT_GET_REWARD 不再发钱
	// 校验与账本登记在同一 invMu 临界区，避免并发请求各自通过检查
	//
	// Dig rewards require a configured treasure and dedup by treasure instance, with repeats returning REPEAT_GET_REWARD and no grant
	// Validation and claim registration share one invMu critical section so concurrent requests cannot each pass the check
	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	if !e.treasureIDConfigured(tid) || st.TreasureDigs[tid] {
		e.invMu.Unlock()
		_ = sess.SendJSON(4522, pkt.Head.PacketID, map[string]any{
			"status":      "StatusCode_REPEAT_GET_REWARD",
			"treasure_id": tid,
			"success":     false,
		})
		return
	}
	st.TreasureDigs[tid] = true
	e.saveWorldExt(pid, st)
	e.invMu.Unlock()

	log.Printf("[game] treasure dig %d has no configured reward field", tid)
	_ = sess.SendJSON(4522, pkt.Head.PacketID, map[string]any{
		"status":      "StatusCode_OK",
		"treasure_id": tid,
		"rewards":     []map[string]any{},
		"success":     true,
	})
}

func (e *Engine) handleTreasureIllustrationInfo(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadWorldExt(pid)
	ids := make([]uint32, 0, len(st.TreasureRewards))
	for id := range st.TreasureRewards {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	_ = sess.SendJSON(4524, pkt.Head.PacketID, map[string]any{
		"status":          "StatusCode_OK",
		"treasure_reward": ids,
	})
}

func (e *Engine) handleTreasureIllustrationReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	id := readUint32Field(req, "id")
	atype, _ := req["archaeology_type"].(string)

	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	already := st.TreasureRewards[id] || !e.treasureIDConfigured(id)
	if id != 0 && !already {
		st.TreasureRewards[id] = true
		e.saveWorldExt(pid, st)
	}
	e.invMu.Unlock()

	var rewards []map[string]any
	if !already && id != 0 {
		log.Printf("[game] treasure illustration %d has no configured reward field", id)
	}
	out := map[string]any{
		"status":  "StatusCode_OK",
		"id":      id,
		"rewards": rewards,
	}
	if atype != "" {
		out["archaeology_type"] = atype
	}
	_ = sess.SendJSON(4526, pkt.Head.PacketID, out)
}

func (e *Engine) handleGetTreasureAchieveReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	aid := readUint32Field(req, "achieve_id")

	e.invMu.Lock()
	st := e.loadWorldExt(pid)
	already := st.TreasureAchieves[aid] || !e.achieveIDConfigured(aid)
	if aid != 0 && !already {
		st.TreasureAchieves[aid] = true
		e.saveWorldExt(pid, st)
	}
	ids := make([]uint32, 0, len(st.TreasureAchieves))
	for k := range st.TreasureAchieves {
		ids = append(ids, k)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	e.invMu.Unlock()

	var items []map[string]any
	if !already && aid != 0 {
		items = e.grantConfigRewards(pid, e.archaeologyAchieveConfigRewards(aid))
	}
	_ = sess.SendJSON(4528, pkt.Head.PacketID, map[string]any{
		"status":               "StatusCode_OK",
		"items":                items,
		"rewarded_achieve_ids": ids,
	})
}

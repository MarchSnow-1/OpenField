// 本文件实现深渊（Abyss）与 BossRush 挑战、编队、排行榜与任务领奖协议
// 状态以 JSON 持久化到 player_kv（namespace="abyss_bossrush"），保持 SQLite 与 MySQL 一致
//
// This file implements Abyss and BossRush challenge, team, leaderboard, and quest reward handlers
// State is persisted as JSON in player_kv (namespace="abyss_bossrush") via store.Store for SQLite/MySQL parity
package game

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/netx"
)

const (
	abyssNamespace = "abyss_bossrush"
	abyssStoreKey  = "state_json"

	// bossRushMaxCharacters 限制单次入关上报的角色数量，防止超长列表堆积
	//
	// bossRushMaxCharacters caps the character list reported for one stage entry so oversized lists cannot accumulate
	bossRushMaxCharacters = 4
)

// AbyssBossRushState 保存深渊赛季领奖、编队与 BossRush 阶段最佳分数记录
//
// AbyssBossRushState stores Abyss claimed rewards/teams and BossRush stage/best score records
type AbyssBossRushState struct {
	AbyssClaimed          map[uint32]bool             `json:"abyss_claimed"`
	AbyssTeams            map[uint32]TeamState        `json:"abyss_teams"`
	AbyssTeamDungeons     map[uint32]uint32           `json:"abyss_team_dungeons"`
	BossRushStage         int32                       `json:"boss_rush_stage"`
	BossRushBestScore     uint64                      `json:"boss_rush_best_score"`
	BossRushClaimed       map[uint32]bool             `json:"boss_rush_claimed"`
	BossRushStageStats    map[int32]BossRushStageStat `json:"boss_rush_stage_stats"`
	BossRushCharacters    []uint32                    `json:"boss_rush_characters"`
	BossRushBattleStarted bool                        `json:"boss_rush_battle_started"`
	BossRushBattleTime    int64                       `json:"boss_rush_battle_time"`
}

// BossRushStageStat 保存单个 BossRush 阶段的最佳成绩、通关状态与总消耗时间
//
// BossRushStageStat stores the best score, pass state, and total consume time of one BossRush stage
type BossRushStageStat struct {
	BestScore        uint64 `json:"best_score"`
	IsPassed         bool   `json:"is_passed"`
	TotalScore       uint64 `json:"total_score"`
	TotalDamageHP    uint64 `json:"total_damage_hp"`
	TotalConsumeTime int64  `json:"total_consume_time"`
}

// readUint64Field 读取 protojson 编码为 JSON 字符串的 uint64 字段
// descriptor 中的 uint64 字段经 protojson 编码后是十进制字符串，直接断言 float64 恒失败导致伤害恒为零
// 同时也兼容数字形式与引擎内部直接构造的 uint64 值，其他类型返回零
//
// readUint64Field reads a uint64 field encoded as a JSON string by protojson
// uint64 fields in the descriptor become decimal strings, so a float64 type assertion always fails and leaves damage at zero
// Numeric JSON values and in-process uint64 values are also accepted, while other types return zero
func readUint64Field(m map[string]any, key string) uint64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case string:
		if n, err := strconv.ParseUint(v, 10, 64); err == nil {
			return n
		}
	case float64:
		if v > 0 {
			return uint64(v)
		}
	case uint64:
		return v
	case int64:
		if v > 0 {
			return uint64(v)
		}
	}
	return 0
}

func (e *Engine) loadAbyssState(pid uint32) AbyssBossRushState {
	st := AbyssBossRushState{
		AbyssClaimed:       make(map[uint32]bool),
		AbyssTeams:         make(map[uint32]TeamState),
		AbyssTeamDungeons:  make(map[uint32]uint32),
		BossRushClaimed:    make(map[uint32]bool),
		BossRushStageStats: make(map[int32]BossRushStageStat),
	}
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, abyssNamespace, abyssStoreKey); err == nil && raw != "" {
			if err := json.Unmarshal([]byte(raw), &st); err == nil {
				if st.AbyssClaimed == nil {
					st.AbyssClaimed = make(map[uint32]bool)
				}
				if st.AbyssTeams == nil {
					st.AbyssTeams = make(map[uint32]TeamState)
				}
				if st.AbyssTeamDungeons == nil {
					st.AbyssTeamDungeons = make(map[uint32]uint32)
				}
				if st.BossRushClaimed == nil {
					st.BossRushClaimed = make(map[uint32]bool)
				}
				if st.BossRushStageStats == nil {
					st.BossRushStageStats = make(map[int32]BossRushStageStat)
				}
			}
		}
	}
	return st
}

func (e *Engine) saveAbyssState(pid uint32, st AbyssBossRushState) {
	if e.store == nil || pid == 0 {
		return
	}
	if raw, err := json.Marshal(st); err == nil {
		_ = e.store.SetArchiveKV(context.Background(), pid, abyssNamespace, abyssStoreKey, string(raw))
	}
}

// abyssTableInt32 从动态配置行读取 int32 字段，字段不存在时返回零值
//
// abyssTableInt32 reads an int32 field from a dynamic config row and returns zero when the field is absent
func abyssTableInt32(row *dynamicpb.Message, name protoreflect.Name) int32 {
	if row == nil {
		return 0
	}
	fd := row.Descriptor().Fields().ByName(name)
	if fd == nil {
		return 0
	}
	return int32(row.Get(fd).Int())
}

// abyssTableString 从动态配置行读取字符串字段，字段不存在时返回空字符串
//
// abyssTableString reads a string field from a dynamic config row and returns an empty string when the field is absent
func abyssTableString(row *dynamicpb.Message, name protoreflect.Name) string {
	if row == nil {
		return ""
	}
	fd := row.Descriptor().Fields().ByName(name)
	if fd == nil {
		return ""
	}
	return row.Get(fd).String()
}

// abyssTableRows 按行 ID 升序返回动态表行，保证赛季与阶段遍历顺序稳定
//
// abyssTableRows returns dynamic table rows sorted by row ID so season and stage iteration stays deterministic
func abyssTableRows(rows map[int32]*dynamicpb.Message) []*dynamicpb.Message {
	ids := make([]int32, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]*dynamicpb.Message, 0, len(ids))
	for _, id := range ids {
		if row := rows[id]; row != nil {
			out = append(out, row)
		}
	}
	return out
}

// bossRushStageDef 保存 BossRushStage 表中单个阶段的配置摘要
//
// bossRushStageDef stores the configuration summary of one stage from the BossRushStage sheet
type bossRushStageDef struct {
	DungeonID uint32
	BeginDay  int32
	MaxHP     uint32
}

// abyssTableRowsOfMessage 读取动态表行中指定名称为 name 的 repeated message 子列表
//
// abyssTableRowsOfMessage reads a repeated message sublist with the given name from a dynamic table row
func abyssTableRowsOfMessage(row *dynamicpb.Message, name protoreflect.Name) []*dynamicpb.Message {
	if row == nil {
		return nil
	}
	fd := row.Descriptor().Fields().ByName(name)
	if fd == nil || !fd.IsList() {
		return nil
	}
	list := row.Get(fd).List()
	out := make([]*dynamicpb.Message, 0, list.Len())
	for i := 0; i < list.Len(); i++ {
		if sub, ok := list.Get(i).Message().(*dynamicpb.Message); ok {
			out = append(out, sub)
		}
	}
	return out
}

// achieveGroupRewardPoolID 在成就分组子表中按 AchieveID 定位 RewardID
// 行或子表字段缺失以及 AchieveID 未命中时返回 0，由调用方决定回退策略
//
// achieveGroupRewardPoolID resolves RewardID by AchieveID inside an achievement group row
// It returns 0 for a missing row, missing sublist, or unmatched AchieveID so callers can choose the fallback
func achieveGroupRewardPoolID(row *dynamicpb.Message, listName protoreflect.Name, achieveID uint32) uint32 {
	if row == nil || achieveID == 0 {
		return 0
	}
	for _, sub := range abyssTableRowsOfMessage(row, listName) {
		if uint32(abyssTableInt32(sub, "AchieveID")) == achieveID {
			return uint32(abyssTableInt32(sub, "RewardID"))
		}
	}
	return 0
}

// abyssSeasonAchieveGroupID 从 AbyssSeason 行读取 SeasonAchieve 字段得到成就分组行 ID
// 表、赛季行或字段缺失时返回 0
//
// abyssSeasonAchieveGroupID reads the SeasonAchieve field of an AbyssSeason row as the achievement group row ID
// It returns 0 when the table, season row, or field is missing
func (e *Engine) abyssSeasonAchieveGroupID(seasonID uint32) int32 {
	if e.tables == nil || seasonID == 0 {
		return 0
	}
	rows, err := e.tables.LoadSheet("Abyss", "AbyssSeason")
	if err != nil {
		return 0
	}
	row := rows[int32(seasonID)]
	if row == nil {
		return 0
	}
	return abyssTableInt32(row, "SeasonAchieve")
}

// abyssQuestRewardPoolID 按 2113 请求的赛季与条件编号查 Abyss.SeasonAchieve 的 RewardID
// 请求赛季号与当前生效赛季依次经 AbyssSeason.SeasonAchieve 映射，并兼容直接传分组行 ID 的客户端
// 表、行、字段缺失或条件未命中时返回 0，由调用方回退固定奖励
//
// abyssQuestRewardPoolID resolves the RewardID from Abyss.SeasonAchieve for a 2113 request
// The request season and the active season are mapped through AbyssSeason.SeasonAchieve in turn, and a direct group row ID is also accepted
// A missing table, row, field, or unmatched condition returns 0 so callers can fall back to a fixed reward
func (e *Engine) abyssQuestRewardPoolID(seasonID, conditionID uint32) uint32 {
	if e.tables == nil || conditionID == 0 {
		return 0
	}
	rows, err := e.tables.LoadSheet("Abyss", "SeasonAchieve")
	if err != nil {
		return 0
	}
	for _, sid := range []uint32{seasonID, e.currentAbyssSeasonID(time.Now())} {
		if sid == 0 {
			continue
		}
		if groupID := e.abyssSeasonAchieveGroupID(sid); groupID > 0 {
			if poolID := achieveGroupRewardPoolID(rows[groupID], "SeasonAchieveGroupInfo", conditionID); poolID > 0 {
				return poolID
			}
		}
		if poolID := achieveGroupRewardPoolID(rows[int32(sid)], "SeasonAchieveGroupInfo", conditionID); poolID > 0 {
			return poolID
		}
	}
	return 0
}

// bossRushQuestRewardPoolID 按 2717 请求的赛季与成就编号查 BossRush.BossRushAchieve 的 RewardID
// 表、赛季行、字段缺失或成就未命中时返回 0，由调用方回退固定奖励
//
// bossRushQuestRewardPoolID resolves the RewardID from BossRush.BossRushAchieve for a 2717 request
// It returns 0 for a missing table, season row, field, or unmatched achieve so callers can fall back to a fixed reward
func (e *Engine) bossRushQuestRewardPoolID(seasonID, achieveID uint32) uint32 {
	if e.tables == nil || seasonID == 0 || achieveID == 0 {
		return 0
	}
	rows, err := e.tables.LoadSheet("BossRush", "BossRushAchieve")
	if err != nil {
		return 0
	}
	return achieveGroupRewardPoolID(rows[int32(seasonID)], "BossRushAchieveGroupInfo", achieveID)
}

// bossRushCurrentSeason 按当前时间从 BossRushSeason 表选出生效赛季配置
// 表中 1001 与 1002 两行均无匹配时返回零值，由调用方以请求赛季号兜底
//
// bossRushCurrentSeason picks the active BossRushSeason row by current time
// It returns a zero value when neither row 1001 nor 1002 matches, leaving callers to fall back to the requested season
func (e *Engine) bossRushCurrentSeason(now time.Time) (id int32, row *dynamicpb.Message) {
	if e.tables == nil {
		return 0, nil
	}
	rows, err := e.tables.LoadSheet("BossRush", "BossRushSeason")
	if err != nil {
		return 0, nil
	}
	const layout = "2006-01-02 15:04:05"
	for _, candidate := range abyssTableRows(rows) {
		start, err1 := time.ParseInLocation(layout, abyssTableString(candidate, "StartTime"), time.Local)
		end, err2 := time.ParseInLocation(layout, abyssTableString(candidate, "EndTime"), time.Local)
		if err1 == nil && err2 == nil && !now.Before(start) && !now.After(end) {
			return abyssTableInt32(candidate, "ID"), candidate
		}
	}
	return 0, nil
}

// bossRushStageDefs 按赛季 ID 查 BossRushStage 表并返回按 BeginDay 排序的阶段配置
//
// bossRushStageDefs looks up BossRushStage by season ID and returns stage configs sorted by BeginDay
func (e *Engine) bossRushStageDefs(seasonID uint32) []bossRushStageDef {
	if e.tables == nil || seasonID == 0 {
		return nil
	}
	rows, err := e.tables.LoadSheet("BossRush", "BossRushStage")
	if err != nil {
		return nil
	}
	defs := []bossRushStageDef{}
	for _, row := range abyssTableRows(rows) {
		if uint32(abyssTableInt32(row, "ID")) != seasonID {
			continue
		}
		for _, sub := range abyssTableRowsOfMessage(row, "BossRushStageGroupInfo") {
			defs = append(defs, bossRushStageDef{
				DungeonID: uint32(abyssTableInt32(sub, "DungeonID")),
				BeginDay:  abyssTableInt32(sub, "BeginDay"),
				MaxHP:     uint32(abyssTableInt32(sub, "MaxHP")),
			})
		}
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i].BeginDay < defs[j].BeginDay })
	return defs
}

// bossRushTimeValue 解析 BossRushSeason 配置中的时间字符串，无效时返回零值
//
// bossRushTimeValue parses a time string from BossRushSeason config and returns zero when invalid
func bossRushTimeValue(row *dynamicpb.Message, name protoreflect.Name) int64 {
	const layout = "2006-01-02 15:04:05"
	t, err := time.ParseInLocation(layout, abyssTableString(row, name), time.Local)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// buildBossRushStageInfoProto 按 BossRushStageInfo 真实字段构造阶段快照
//
// buildBossRushStageInfoProto builds a stage snapshot using real BossRushStageInfo fields
func buildBossRushStageInfoProto(index int32, stat BossRushStageStat, characters []uint32) map[string]any {
	teamChars := characters
	if teamChars == nil {
		teamChars = []uint32{}
	}
	return map[string]any{
		"stage_index":        index,
		"best_score":         stat.BestScore,
		"is_passed":          stat.IsPassed,
		"total_score":        stat.TotalScore,
		"total_damage_hp":    stat.TotalDamageHP,
		"total_consume_time": stat.TotalConsumeTime,
		"teams": []map[string]any{
			{
				"characters":         teamChars,
				"total_damage_hp":    stat.TotalDamageHP,
				"total_consume_time": stat.TotalConsumeTime,
			},
		},
	}
}

// currentAbyssSeasonID 返回内置 2026 赛季区间中当前生效的深渊赛季编号
// 超出全部区间时回退 9000001 常驻赛季，供无静态表或加载失败时使用
//
// currentAbyssSeasonID returns the active Abyss season ID from built-in 2026 intervals
// It returns the permanent 9000001 season beyond all intervals, serving as the no-table fallback
func currentAbyssSeasonID(now time.Time) uint32 {
	const layout = "2006-01-02 15:04:05"
	intervals := []struct {
		id         uint32
		start, end string
	}{
		{4, "2026-01-08 08:00:00", "2026-01-30 22:00:00"},
		{5, "2026-01-31 08:00:00", "2026-02-20 22:00:00"},
		{6, "2026-02-21 08:00:00", "2026-03-13 22:00:00"},
		{7, "2026-03-14 08:00:00", "2026-04-03 22:00:00"},
		{8, "2026-04-04 08:00:00", "2026-04-24 22:00:00"},
		{9, "2026-04-25 08:00:00", "2026-05-15 22:00:00"},
		{10, "2026-05-16 08:00:00", "2026-06-05 22:00:00"},
		{11, "2026-06-06 08:00:00", "2026-06-26 22:00:00"},
		{12, "2026-06-27 08:00:00", "2026-07-17 22:00:00"},
		{13, "2026-07-18 08:00:00", "2026-08-07 22:00:00"},
		{14, "2026-08-08 08:00:00", "2026-08-28 22:00:00"},
		{15, "2026-08-29 08:00:00", "2026-09-18 22:00:00"},
		{16, "2026-09-19 08:00:00", "2026-10-09 22:00:00"},
		{17, "2026-10-10 08:00:00", "2026-10-30 22:00:00"},
		{18, "2026-10-31 08:00:00", "2026-11-20 22:00:00"},
		{19, "2026-11-21 08:00:00", "2026-12-11 22:00:00"},
		{20, "2026-12-12 08:00:00", "2027-01-01 22:00:00"},
	}
	for _, itv := range intervals {
		start, err1 := time.ParseInLocation(layout, itv.start, time.Local)
		end, err2 := time.ParseInLocation(layout, itv.end, time.Local)
		if err1 == nil && err2 == nil && !now.Before(start) && !now.After(end) {
			return itv.id
		}
	}
	return 9000001
}

// currentAbyssSeasonID 返回当前生效的深渊赛季编号，优先从 Abyss.bytes 的 AbyssSeasonConfigure 动态读取赛季区间
// 无静态表或加载失败时回退内置 2026 赛季区间，超出全部区间时回退 9000001 常驻赛季
//
// currentAbyssSeasonID returns the active Abyss season ID, reading intervals from Abyss.bytes AbyssSeasonConfigure when available
// It falls back to built-in 2026 intervals without tables, and returns the permanent 9000001 season beyond all intervals
func (e *Engine) currentAbyssSeasonID(now time.Time) uint32 {
	const layout = "2006-01-02 15:04:05"
	if e.tables != nil {
		if rows, err := e.tables.LoadSheet("Abyss", "AbyssSeason"); err == nil {
			for _, row := range abyssTableRows(rows) {
				id := abyssTableInt32(row, "ID")
				start, end := abyssTableString(row, "StartTime"), abyssTableString(row, "EndTime")
				t1, err1 := time.ParseInLocation(layout, start, time.Local)
				t2, err2 := time.ParseInLocation(layout, end, time.Local)
				if id > 0 && err1 == nil && err2 == nil && !now.Before(t1) && !now.After(t2) {
					return uint32(id)
				}
			}
		}
	}
	return currentAbyssSeasonID(now)
}

func (e *Engine) handleAbyssInfo(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	seasonID := e.currentAbyssSeasonID(time.Now())
	st := e.loadAbyssState(pid)

	infoBySeason := make(map[string]any)
	dungeonInfo := make(map[string]any)
	for teamIndex, tm := range st.AbyssTeams {
		if tm.Char1 == 0 {
			continue
		}
		dungeonID := st.AbyssTeamDungeons[teamIndex]
		if dungeonID == 0 {
			dungeonID = teamIndex
		}
		entry := map[string]any{
			"dungeonId": dungeonID,
			"abyssTeams": []map[string]any{
				{"char1": tm.Char1, "char2": tm.Char2, "char3": tm.Char3},
			},
		}
		dungeonInfo[strconv.FormatUint(uint64(dungeonID), 10)] = entry
	}
	season := map[string]any{
		"seasonId":       seasonID,
		"dungeonInfo":    dungeonInfo,
		"dungeonInfo_50": map[string]any{},
		"dungeonInfo_0":  map[string]any{},
	}
	infoBySeason[strconv.FormatUint(uint64(seasonID), 10)] = season

	_ = sess.SendJSON(2112, pkt.Head.PacketID, map[string]any{
		"status":             "StatusCode_OK",
		"inProgressSeasonId": seasonID,
		"abyssInfo": map[string]any{
			"playerId":   pid,
			"seasonInfo": infoBySeason,
		},
	})
}

func (e *Engine) handleAbyssQuestReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	seasonID := readUint32Field(req, "seasonId")
	cid := readUint32Field(req, "conditionId")

	e.invMu.Lock()
	st := e.loadAbyssState(pid)
	already := st.AbyssClaimed[cid]
	if cid != 0 && !already {
		st.AbyssClaimed[cid] = true
		e.saveAbyssState(pid, st)
	}
	e.invMu.Unlock()

	var rewards []map[string]any
	if !already && cid != 0 {
		if poolID := e.abyssQuestRewardPoolID(seasonID, cid); poolID > 0 {
			rewards = e.grantConfigRewards(pid, e.configPoolRewards(poolID, "AbyssQuestReward"))
		} else {
			_, _, _ = e.GrantItem(pid, 102, 100)
			rewards = append(rewards, e.buildSinglePackItem(102, 100))
		}
	}
	_ = sess.SendJSON(2114, pkt.Head.PacketID, map[string]any{
		"status":  "StatusCode_OK",
		"rewards": rewards,
	})
}

func (e *Engine) handleAbyssTeamUpdate(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	idx := readUint32Field(req, "teamIndex")
	dungeonID := readUint32Field(req, "dungeonId")
	if tm, ok := req["abyssTeam"].(map[string]any); ok {
		e.invMu.Lock()
		st := e.loadAbyssState(pid)
		st.AbyssTeams[idx] = TeamState{
			Char1: readUint32Field(tm, "char1"),
			Char2: readUint32Field(tm, "char2"),
			Char3: readUint32Field(tm, "char3"),
		}
		if dungeonID != 0 {
			st.AbyssTeamDungeons[idx] = dungeonID
		}
		e.saveAbyssState(pid, st)
		e.invMu.Unlock()
	}
	_ = sess.SendJSON(2116, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
	})
}

func (e *Engine) handleAbyssTeamSwitch(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadAbyssState(pid)
	team := TeamState{Char1: DefaultStarterCharID}
	if tm, ok := st.AbyssTeams[0]; ok && tm.Char1 != 0 {
		team = tm
	}
	pos, rot := ResolveDefaultSpawn(DefaultHubSceneID)
	teamProto := e.buildDungeonSceneTeam(pid, team, pos, rot)
	_ = sess.SendJSON(2118, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"team":   teamProto,
	})
}

func (e *Engine) handleAbyssFriendRank(sess *netx.Session, pkt netx.Packet) {
	_ = sess.SendJSON(2120, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"rankList": []map[string]any{},
	})
}

func (e *Engine) handleAbyssAllServerRank(sess *netx.Session, pkt netx.Packet) {
	_ = sess.SendJSON(2662, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"rankList": []map[string]any{},
	})
}

func (e *Engine) handleBossRushInfo(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	sid := readUint32Field(req, "season_id")
	st := e.loadAbyssState(pid)
	seasonID, seasonRow := e.bossRushCurrentSeason(time.Now())
	if seasonID != 0 {
		sid = uint32(seasonID)
	} else if e.tables != nil {
		if rows, err := e.tables.LoadSheet("BossRush", "BossRushSeason"); err == nil {
			seasonRow = rows[int32(sid)]
		}
	}
	used := st.BossRushCharacters
	if used == nil {
		used = []uint32{}
	}
	stageInfos := []map[string]any{}
	for _, def := range e.bossRushStageDefs(sid) {
		idx := def.BeginDay - 1
		stageInfos = append(stageInfos, buildBossRushStageInfoProto(idx, st.BossRushStageStats[idx], used))
	}
	if len(stageInfos) == 0 && st.BossRushStage != 0 {
		stageInfos = append(stageInfos, buildBossRushStageInfoProto(st.BossRushStage, st.BossRushStageStats[st.BossRushStage], used))
	}
	startTime, endTime, showRankTime, challengeEndTime := int64(0), int64(0), int64(0), int64(0)
	if seasonRow != nil {
		startTime = bossRushTimeValue(seasonRow, "StartTime")
		endTime = bossRushTimeValue(seasonRow, "EndTime")
		showRankTime = bossRushTimeValue(seasonRow, "ShowRankTime")
		if battleTime := abyssTableInt32(seasonRow, "BattleTime"); battleTime > 0 {
			challengeEndTime = startTime + int64(battleTime)
		}
	}
	_ = sess.SendJSON(2702, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"info": map[string]any{
			"season_id":           sid,
			"best_total_score":    st.BossRushBestScore,
			"total_rank_ratio":    uint32(100),
			"current_stage_index": st.BossRushStage,
			"stage_infos":         stageInfos,
			"start_time":          startTime,
			"end_time":            endTime,
			"show_rank_time":      showRankTime,
			"challenge_end_time":  challengeEndTime,
			"used_characters":     used,
		},
	})
}

func (e *Engine) handleBossRushStartChallenge(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	sid := readUint32Field(req, "season_id")
	if seasonID, _ := e.bossRushCurrentSeason(time.Now()); seasonID != 0 {
		sid = uint32(seasonID)
	}
	stageIdx := int32(0)
	if v, ok := req["stage_index"].(float64); ok {
		stageIdx = int32(v)
	}

	e.invMu.Lock()
	st := e.loadAbyssState(pid)
	st.BossRushStage = stageIdx
	e.saveAbyssState(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(2704, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"season_id":  sid,
		"stage_info": buildBossRushStageInfoProto(stageIdx, st.BossRushStageStats[stageIdx], st.BossRushCharacters),
	})
}

func (e *Engine) handleBossRushEnterStage(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	sid := readUint32Field(req, "season_id")
	if seasonID, _ := e.bossRushCurrentSeason(time.Now()); seasonID != 0 {
		sid = uint32(seasonID)
	}
	st := e.loadAbyssState(pid)
	// characters 是 repeated uint32 可选字段，客户端省略时 protojson 不输出该键
	// 因此这里必须用逗号-ok 形式取切片，否则直接断言会 panic 并打崩进程
	// 入关按本次上报列表覆盖历史值并去重，避免重复入关不断追加脏角色
	//
	// characters is an optional repeated uint32 field that protojson omits when the client sends none
	// The comma-ok form is required here because a bare type assertion would panic and crash the process
	// Entering a stage overwrites the history with the reported list and dedups it so repeated entries cannot accumulate stale characters
	characters := make([]uint32, 0, 4)
	seenChars := make(map[uint32]bool, 4)
	if rawChars, ok := req["characters"].([]any); ok {
		for _, v := range rawChars {
			var charID uint32
			switch n := v.(type) {
			case float64:
				charID = uint32(n)
			case uint32:
				charID = n
			}
			if charID != 0 && !seenChars[charID] && len(characters) < bossRushMaxCharacters {
				seenChars[charID] = true
				characters = append(characters, charID)
			}
		}
	}
	e.invMu.Lock()
	st = e.loadAbyssState(pid)
	st.BossRushCharacters = characters
	e.saveAbyssState(pid, st)
	e.invMu.Unlock()
	monsters := []map[string]any{}
	triggerID := uint32(0)
	defs := e.bossRushStageDefs(sid)
	if st.BossRushStage >= 0 && int(st.BossRushStage) < len(defs) {
		def := defs[st.BossRushStage]
		triggerID = def.DungeonID
		if def.MaxHP > 0 {
			monsters = append(monsters, map[string]any{
				"monster_id": triggerID,
				"remain_hp":  def.MaxHP,
			})
		}
	}
	_ = sess.SendJSON(2706, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"season_id": sid,
		"battle_info": map[string]any{
			"stage_index": st.BossRushStage,
			"trigger_id":  triggerID,
			"monsters":    monsters,
		},
	})
}

func (e *Engine) handleBossRushStartBattle(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	sid := readUint32Field(req, "season_id")
	now := time.Now().Unix()
	e.invMu.Lock()
	st := e.loadAbyssState(pid)
	st.BossRushBattleStarted = true
	st.BossRushBattleTime = now
	e.saveAbyssState(pid, st)
	e.invMu.Unlock()
	_ = sess.SendJSON(2708, pkt.Head.PacketID, map[string]any{
		"status":            "StatusCode_OK",
		"season_id":         sid,
		"stage_index":       st.BossRushStage,
		"battle_start_time": now,
	})
}

func (e *Engine) handleBossRushLeaveStage(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	// total_damage_hp 在 descriptor 中是 uint64，protojson 编码为字符串，需用 readUint64Field 解析
	// 未解析出有效伤害时按零处理，不再因为 float64 断言失败而丢弃真实伤害
	//
	// total_damage_hp is uint64 in the descriptor and encoded as a JSON string, so readUint64Field is required
	// A missing or invalid value stays at zero instead of dropping real damage through a failed float64 assertion
	dmg := readUint64Field(req, "total_damage_hp")
	win, _ := req["win"].(bool)

	e.invMu.Lock()
	st := e.loadAbyssState(pid)
	// 离开阶段必须存在由服务端记录的进行中战斗，重复上报只刷新成绩不再累积战斗时长
	// 未开启战斗的请求返回 BAD_REQ，避免伪造伤害直接改写最佳成绩
	//
	// Leaving a stage requires a server-recorded battle in progress, and replays refresh the score without accumulating battle time
	// Requests without a started battle return BAD_REQ so forged damage cannot overwrite the best score
	if !st.BossRushBattleStarted {
		e.invMu.Unlock()
		_ = sess.SendJSON(2710, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_BAD_REQ",
		})
		return
	}
	st.BossRushBattleStarted = false
	if dmg > st.BossRushBestScore {
		st.BossRushBestScore = dmg
	}
	idx := st.BossRushStage
	stat := st.BossRushStageStats[idx]
	if dmg > stat.BestScore {
		stat.BestScore = dmg
	}
	stat.TotalDamageHP = dmg
	if win {
		stat.IsPassed = true
	}
	if st.BossRushBattleTime > 0 {
		stat.TotalConsumeTime = time.Now().Unix() - st.BossRushBattleTime
	}
	stat.TotalScore = stat.BestScore
	st.BossRushStageStats[idx] = stat
	e.saveAbyssState(pid, st)
	best := st.BossRushBestScore
	e.invMu.Unlock()

	_ = sess.SendJSON(2710, pkt.Head.PacketID, map[string]any{
		"status":           "StatusCode_OK",
		"stage_best_score": dmg,
		"best_total_score": best,
		"total_rank_ratio": uint32(100),
	})
}

func (e *Engine) handleBossRushFriendRank(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	sid := readUint32Field(req, "season_id")
	_ = sess.SendJSON(2712, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"season_id": sid,
		"rank_info": []map[string]any{},
	})
}

func (e *Engine) handleBossRushFriendDetail(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	targetID := readUint32Field(req, "player_id")
	_ = sess.SendJSON(2714, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"player_id": targetID,
		"details":   []map[string]any{},
	})
}

func (e *Engine) handleBossRushTerminateChallenge(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	sid := readUint32Field(req, "season_id")
	_ = sess.SendJSON(2716, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"season_id": sid,
	})
}

func (e *Engine) handleBossRushQuestReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	sid := readUint32Field(req, "season_id")
	aid := readUint32Field(req, "achieve_id")

	e.invMu.Lock()
	st := e.loadAbyssState(pid)
	already := st.BossRushClaimed[aid]
	if aid != 0 && !already {
		st.BossRushClaimed[aid] = true
		e.saveAbyssState(pid, st)
	}
	e.invMu.Unlock()

	var rewards []map[string]any
	if !already && aid != 0 {
		if poolID := e.bossRushQuestRewardPoolID(sid, aid); poolID > 0 {
			rewards = e.grantConfigRewards(pid, e.configPoolRewards(poolID, "BossRushQuestReward"))
		} else {
			_, _, _ = e.GrantItem(pid, 102, 100)
			rewards = append(rewards, e.buildSinglePackItem(102, 100))
		}
	}
	_ = sess.SendJSON(2718, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"season_id":  sid,
		"achieve_id": aid,
		"rewards":    rewards,
	})
}

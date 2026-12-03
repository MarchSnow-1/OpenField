// 本文件实现 OpenField 多人联机域的队伍、信标与玩法房间状态机
// 所有会话态保存在进程内结构中，按请求 opcode 回包并向相关会话推送对应通知
//
// This file implements the OpenField multiplayer domain state machine for teams, beacons, and play rooms
// Session state is kept in process-local structures and handlers reply by request opcode while pushing notices to relevant sessions
package game

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"openfield/internal/netx"
)

// MP 状态码字符串与枚举值按协议枚举名书写
// MP status strings and enum values use protocol enum names
const (
	mpOK                   = "StatusCode_OK"
	mpBadReq               = "StatusCode_BAD_REQ"
	mpFail                 = "StatusCode_FAIL"
	mpNotInTeam            = "StatusCode_MP_NOT_IN_TEAM"
	mpAlreadyInTeam        = "StatusCode_MP_ALREADY_IN_TEAM"
	mpTeamNotLeader        = "StatusCode_MP_TEAM_NOT_LEADER"
	mpTeamFull             = "StatusCode_MP_TEAM_FULL"
	mpTeamNotExist         = "StatusCode_MP_TEAM_NOT_EXIST"
	mpInviteeInTeam        = "StatusCode_MP_INVITEE_IN_TEAM"
	mpLeaderCannotQuit     = "StatusCode_MP_LEADER_CANNOT_QUIT"
	mpTeamNameEmpty        = "StatusCode_MP_TEAM_NAME_EMPTY"
	mpTeamNameTooLong      = "StatusCode_MP_TEAM_NAME_TOO_LONG"
	mpTeamNamePureDigit    = "StatusCode_MP_TEAM_NAME_PURE_DIGIT"
	mpTeamNameUnchanged    = "StatusCode_MP_TEAM_NAME_UNCHANGED"
	mpInvalidTeamType      = "StatusCode_MP_INVALID_TEAM_TYPE"
	mpCannotChangeMode     = "StatusCode_MP_CANNOT_CHANGE_MODE"
	mpMemberNotEnough      = "StatusCode_MP_TEAM_MEMBER_NOT_ENOUGH"
	mpTeamNotReady         = "StatusCode_MP_TEAM_NOT_READY"
	mpNotInMainCity        = "StatusCode_NOT_IN_MAIN_CITY"
	mpBeaconNotExist       = "StatusCode_MP_BEACON_NOT_EXIST"
	mpBeaconDuplicated     = "StatusCode_MP_BEACON_DUPLICATED"
	mpBeaconCannotMove     = "StatusCode_MP_BEACON_CANNOT_MOVE"
	mpBeaconCannotRetrieve = "StatusCode_MP_BEACON_CANNOT_RETRIEVE"
	mpPlayerNotInRoom      = "StatusCode_MP_PLAYER_NOT_IN_ROOM"
)

// MP 信标动作与状态的数值按协议枚举定义，Retrive 拼写按协议字段书写
// Beacon action and status numbers follow the protocol enum and the Retrive spelling follows the protocol field
const (
	mpBeaconActionNone   uint32 = 0
	mpBeaconActionPlace  uint32 = 1
	mpBeaconActionMove   uint32 = 2
	mpBeaconActionRetive uint32 = 3
	mpBeaconActionCallIn uint32 = 4

	mpBeaconUnplaced  uint32 = 0
	mpBeaconPlaced    uint32 = 1
	mpBeaconMoving    uint32 = 2
	mpBeaconCallingIn uint32 = 3
	mpBeaconStarted   uint32 = 4
)

// MPPlayRoomEvent_GameFinish 的事件数值，收到该事件时服务端自动结算并结束房间
// The MPPlayRoomEvent_GameFinish value triggers automatic settlement and room teardown on the server
const mpPlayRoomEventGameFinish uint32 = 3

// mpRoomRewardItemID 与 mpRoomRewardNum 定义 2514 结算时实际入包的通用奖励道具与数量
// mpRoomRewardItemID and mpRoomRewardNum define the generic reward item and amount granted at 2514 settlement
const (
	mpRoomRewardItemID uint32 = 101
	mpRoomRewardNum    int64  = 100
)

// TeamModeLimits 为静态表回调，按模式与子模式返回队伍人数上下限
// TeamModeLimits is a static-table callback returning team member limits for a mode and submode pair
type TeamModeLimits func(modeID, subModeID uint32) (uint32, uint32)

// MPMember 描述队伍内单个玩家的角色编号与准备状态
// MPMember describes one player's character ID and ready state inside a team
type MPMember struct {
	PlayerID uint32
	CharID   uint32
	Ready    bool
}

// MPGameModeInfoState 保存队伍当前选择的多人玩法模式信息
// MPGameModeInfoState keeps the multiplayer mode information selected by a team
type MPGameModeInfoState struct {
	ModeID     uint32
	SubModeID  uint32
	GameMode   int32
	GameplayID uint32
}

// MPBeaconState 描述放置在场景频道中的信标及其成员准备态
// MPBeaconState describes a beacon placed in a scene channel and the ready state of its members
type MPBeaconState struct {
	BeaconID  uint32
	OwnerID   uint32
	TeamID    uint32
	Name      string
	Status    uint32
	Position  ScenePos
	Rotation  SceneRot
	SceneID   uint32
	ChannelID uint32
	ModeInfo  MPGameModeInfoState
	Members   map[uint32]bool
	CanStart  bool
}

// MPRoomState 描述开局后创建的玩法房间与房主、准备与结算状态
// MPRoomState describes a play room created at game start with its host, readiness, and settlement state
type MPRoomState struct {
	RoomID     uint32
	TeamID     uint32
	HostID     uint32
	GameplayID uint32
	PlayMode   int32
	ModeInfo   MPGameModeInfoState
	Members    map[uint32]bool
	StartTime  int64
	Settled    bool
}

// MPTeam 描述一支联机队伍的编号、模式、成员限制、信标与房间
// MPTeam describes a multiplayer team with its ID, mode, member limits, beacon, and room
type MPTeam struct {
	TeamID     uint32
	Name       string
	LeaderID   uint32
	ModeInfo   MPGameModeInfoState
	MinMembers uint32
	MaxMembers uint32
	Members    map[uint32]*MPMember
	Beacon     *MPBeaconState
	Room       *MPRoomState
	// SettledRoom 保存最近一次已结算房间，供结算后的 2515 与 2517 继续查询与退出
	// SettledRoom keeps the most recently settled room so 2515 and 2517 still work after settlement
	SettledRoom *MPRoomState
	// settledRooms 是本队伍按房间编号记录的结算账本，同一房间只发放一次奖励
	// settledRooms is this team's per-room settlement ledger so one room grants rewards only once
	settledRooms map[uint32]bool
}

// MPManager 集中维护全部队伍、玩家到队伍的索引与自增编号，并暴露人数限制回调供静态表接入
// MPManager centralizes all teams, the player-to-team index, monotonically increasing IDs, and a limits callback for static tables
type MPManager struct {
	mu             sync.RWMutex
	teams          map[uint32]*MPTeam
	byPID          map[uint32]uint32
	nextTeamID     atomic.Uint32
	nextRoomID     atomic.Uint32
	TeamModeLimits TeamModeLimits
}

// NewMPManager 创建空的联机队伍管理器
// NewMPManager creates an empty multiplayer team manager
func NewMPManager() *MPManager {
	return &MPManager{
		teams: make(map[uint32]*MPTeam),
		byPID: make(map[uint32]uint32),
	}
}

func readStringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func readBoolField(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	if b, ok := m[key].(bool); ok {
		return b
	}
	return false
}

func mpUint32Key(v uint32) string {
	return strconv.FormatUint(uint64(v), 10)
}

func mpTeamModeInfo(mode MPGameModeInfoState) map[string]any {
	return map[string]any{
		"mode_id":     mode.ModeID,
		"sub_mode_id": mode.SubModeID,
		"game_mode":   mpPlayModeName(mode.GameMode),
		"gameplay_id": mode.GameplayID,
	}
}

func mpPlayModeName(mode int32) string {
	switch mode {
	case 1:
		return "EMultiplayerPlayMode_DestroyObject"
	case 2:
		return "EMultiplayerPlayMode_MagicPlatform"
	case 3:
		return "EMultiplayerPlayMode_SinkObject"
	case 4:
		return "EMultiplayerPlayMode_Landlord"
	case 5:
		return "EMultiplayerPlayMode_Collapse"
	default:
		return "EMultiplayerPlayMode_None"
	}
}

func mpBeaconStatusName(status uint32) string {
	switch status {
	case mpBeaconPlaced:
		return "MPBeaconStatus_PLACED"
	case mpBeaconMoving:
		return "MPBeaconStatus_MOVING"
	case mpBeaconCallingIn:
		return "MPBeaconStatus_CALLING_IN"
	case mpBeaconStarted:
		return "MPBeaconStatus_STARTED"
	default:
		return "MPBeaconStatus_UNPLACED"
	}
}

func mpActionValue(v any) uint32 {
	switch x := v.(type) {
	case string:
		switch x {
		case "MPBeaconAction_PLACE":
			return mpBeaconActionPlace
		case "MPBeaconAction_MOVE":
			return mpBeaconActionMove
		case "MPBeaconAction_RETRIVE":
			return mpBeaconActionRetive
		case "MPBeaconAction_CALL_IN":
			return mpBeaconActionCallIn
		default:
			return mpBeaconActionNone
		}
	case float64:
		return uint32(x)
	case int:
		return uint32(x)
	default:
		return mpBeaconActionNone
	}
}

func mpEventValue(v any) uint32 {
	switch x := v.(type) {
	case string:
		if strings.HasSuffix(x, "GameFinish") {
			return mpPlayRoomEventGameFinish
		}
		return 0
	case float64:
		return uint32(x)
	case int:
		return uint32(x)
	default:
		return 0
	}
}

func mpVec3(p ScenePos) map[string]any {
	return map[string]any{"x": p.X, "y": p.Y, "z": p.Z, "decimalPlaces": uint32(0)}
}

func mpRot3(r SceneRot) map[string]any {
	return map[string]any{"x": r.X, "y": r.Y, "z": r.Z, "decimalPlaces": uint32(0)}
}

func mpTeamBase(team *MPTeam) map[string]any {
	return map[string]any{
		"mode_info":       mpTeamModeInfo(team.ModeInfo),
		"team_id":         team.TeamID,
		"team_name":       team.Name,
		"current_members": uint32(len(team.Members)),
		"max_members":     team.MaxMembers,
	}
}

func mpPlayerBrief(e *Engine, pid uint32, charID uint32) map[string]any {
	brief := map[string]any{
		"playerId":    pid,
		"characterId": charID,
		"isOnline":    true,
	}
	if e != nil && e.store != nil {
		if profile, err := e.store.GetPlayer(context.Background(), pid); err == nil && profile != nil {
			brief["nickName"] = profile.PlayerName
			brief["level"] = profile.Level
			brief["head"] = profile.Head
			brief["sign"] = profile.Sign
			brief["birthday"] = profile.Birthday
			brief["phoneBackground"] = profile.PhoneBackground
			brief["phoneCase"] = profile.PhoneCase
			brief["createTime"] = uint32(profile.RegisterTime)
			brief["lastLoginTime"] = profile.RegisterTime
		}
	}
	return brief
}

func mpTeamDetail(e *Engine, team *MPTeam) map[string]any {
	members := make(map[string]any, len(team.Members))
	for pid, m := range team.Members {
		members[mpUint32Key(pid)] = map[string]any{
			"player_id": pid,
			"player_info": map[string]any{
				"character": map[string]any{"characterId": m.CharID},
			},
			"player_brief": mpPlayerBrief(e, pid, m.CharID),
		}
	}
	return map[string]any{
		"base": mpTeamBase(team),
		"members": map[string]any{
			"leader":  team.LeaderID,
			"members": members,
		},
	}
}

func mpMemberNotice(e *Engine, team *MPTeam) map[string]any {
	members := make(map[string]any, len(team.Members))
	for pid, m := range team.Members {
		members[mpUint32Key(pid)] = map[string]any{
			"player_id": pid,
			"player_info": map[string]any{
				"character": map[string]any{"characterId": m.CharID},
			},
			"player_brief": mpPlayerBrief(e, pid, m.CharID),
		}
	}
	return map[string]any{
		"members": map[string]any{
			"leader":  team.LeaderID,
			"members": members,
		},
	}
}

func mpBeaconProto(b *MPBeaconState) map[string]any {
	members := make(map[string]any, len(b.Members))
	for pid, ready := range b.Members {
		members[mpUint32Key(pid)] = ready
	}
	return map[string]any{
		"owner_id":      b.OwnerID,
		"name":          b.Name,
		"status":        mpBeaconStatusName(b.Status),
		"position":      mpVec3(b.Position),
		"rotation":      mpRot3(b.Rotation),
		"channel_label": b.ChannelID,
		"scene_id":      b.SceneID,
		"mode_info":     mpTeamModeInfo(b.ModeInfo),
		"members":       members,
		"can_start":     b.CanStart,
	}
}

// mpTeamCanStart 判断队伍是否满足开局条件，人数达到下限且全员已准备时才为 true
// 放置信标与成员准备两条路径共用同一判定，避免两处规则出现分歧
//
// mpTeamCanStart reports whether the team may start, requiring the minimum member count and every member ready
// Beacon placement and member readiness share this check so the two paths cannot disagree
func mpTeamCanStart(team *MPTeam) bool {
	if team == nil || uint32(len(team.Members)) < team.MinMembers {
		return false
	}
	for _, member := range team.Members {
		if !member.Ready {
			return false
		}
	}
	return true
}

// mpSyncBeaconMembers 在持锁状态下按队伍成员重建信标的成员表，并写入每位成员当前的准备状态
// 客户端把该表当作全量快照渲染信标人数，因此放置信标与队伍成员变化后都需要刷新一次
//
// mpSyncBeaconMembers rebuilds the beacon member map from the roster with each member's readiness while the lock is held
// The client renders the beacon member count from this map as a full snapshot, so placement and roster changes both refresh it
func mpSyncBeaconMembers(team *MPTeam) {
	if team == nil || team.Beacon == nil {
		return
	}
	members := make(map[uint32]bool, len(team.Members))
	for pid, member := range team.Members {
		members[pid] = member.Ready
	}
	team.Beacon.Members = members
}

func mpRoomInfo(room *MPRoomState) map[string]any {
	return map[string]any{
		"is_ready":        false,
		"game_start_time": room.StartTime,
		"destroy_object":  map[string]any{"remain_object_list": []int32{}},
		"magic_platform":  map[string]any{"show_platform_list": []int32{}, "finished_player_list": []uint32{}},
		"sink_object":     map[string]any{"sides": []any{}, "projectile_count": uint32(0)},
	}
}

// mpRankInfo 按玩法模式构造 2514 结算所需的排行榜字段
// 客户端读取 star 与当前模式对应的条目列表，其它模式的列表无需下发
// 服务端尚未记录局内得分，因此条目按房间成员生成并保留零值计数
//
// mpRankInfo builds the rank payload that 2514 settlement needs for the selected play mode
// The client reads star and the entry list matching the current mode, so other mode lists are omitted
// In-room scores are not persisted yet, so entries are generated from the room roster with zero counters
func mpRankInfo(room *MPRoomState, pids []uint32) map[string]any {
	rank := map[string]any{"star": int32(1)}
	destroyList := make([]any, 0, len(pids))
	platformList := make([]any, 0, len(pids))
	collapseList := make([]any, 0, len(pids))
	for _, pid := range pids {
		destroyList = append(destroyList, map[string]any{"player_id": pid, "count": uint32(0)})
		platformList = append(platformList, map[string]any{"player_id": pid, "time": int64(0)})
		collapseList = append(collapseList, map[string]any{"player_id": pid, "count": uint32(0)})
	}
	switch room.PlayMode {
	case 1:
		rank["destroy_object"] = destroyList
	case 2:
		rank["magic_platform"] = platformList
	case 3:
		rank["sink_object"] = map[string]any{"sides": []any{}}
	case 5:
		rank["collapse_object"] = collapseList
	}
	return rank
}

func (mp *MPManager) teamMemberPIDs(team *MPTeam) []uint32 {
	if team == nil {
		return nil
	}
	out := make([]uint32, 0, len(team.Members))
	for pid := range team.Members {
		out = append(out, pid)
	}
	return out
}

func sendMPNotice(e *Engine, pid uint32, msgID uint32, body map[string]any) {
	if pid == 0 {
		return
	}
	if sess, ok := e.getOnlineSession(pid); ok && sess != nil {
		_ = sess.SendJSON(msgID, 0, body)
	}
}

// BindMPSession 将在线会话登记到引擎的 PlayerID 索引，供 MP 与 Generic 通知按玩家编号投递
// BindMPSession registers an online session in the engine's PlayerID index for MP and Generic notice delivery
func (e *Engine) BindMPSession(pid uint32, sess *netx.Session) {
	if e == nil || pid == 0 || sess == nil {
		return
	}
	e.sessionsMu.Lock()
	e.onlineByPID[pid] = sess
	e.sessionsMu.Unlock()
}

func sendMPNotices(e *Engine, pids []uint32, msgID uint32, body map[string]any, excludePID uint32) {
	seen := make(map[uint64]bool, len(pids))
	for _, pid := range pids {
		if pid == 0 || pid == excludePID {
			continue
		}
		sess, ok := e.getOnlineSession(pid)
		if !ok || sess == nil || seen[sess.ID()] {
			continue
		}
		seen[sess.ID()] = true
		_ = sess.SendJSON(msgID, 0, body)
	}
}

// sendMPNotInTeamNotice 在玩家不在队伍时回推 2456 并回填原请求号与包号
// 客户端按 msg_id 与 packet_id 把通知对应到未完成的队伍请求，字段语义沿用场景域 1988 的重试约定
//
// sendMPNotInTeamNotice pushes 2456 when the player has no team and echoes the original request and packet IDs
// The client matches the notice to its pending team request through those IDs, following the scene-domain 1988 retry convention
func sendMPNotInTeamNotice(sess *netx.Session, pkt netx.Packet) {
	if sess == nil {
		return
	}
	_ = sess.SendJSON(2456, 0, map[string]any{
		"status":    mpNotInTeam,
		"msg_id":    pkt.Head.MsgID,
		"packet_id": pkt.Head.PacketID,
	})
}

// broadcastMPRoomDismiss 向队伍成员广播 2467 房间解散通知
// 解散、队长断线或最后一人退房导致房间回收时调用，退出者可由 excludePID 排除
//
// broadcastMPRoomDismiss pushes the 2467 room dismissal notice to team members
// It is called when dismissal, leader disconnect, or the last exit reclaims a room, with an optional excluded leaver
func (mp *MPManager) broadcastMPRoomDismiss(e *Engine, pids []uint32, teamID uint32, excludePID uint32) {
	sendMPNotices(e, pids, 2467, map[string]any{
		"status":  mpOK,
		"team_id": teamID,
	}, excludePID)
}

// sendMPTeamBeaconNotice 把 2418 队伍信标通知发给队伍成员，成员编号由调用方在持锁时取好
// 通知里的信标快照已带全量成员表，客户端据此刷新队伍信标标题与人数
//
// sendMPTeamBeaconNotice sends the 2418 team beacon notice to team members captured by the caller under the lock
// The beacon snapshot already carries the full member map so the client refreshes the team beacon title and count
func (mp *MPManager) sendMPTeamBeaconNotice(e *Engine, pids []uint32, body map[string]any, excludePID uint32) {
	sendMPNotices(e, pids, 2418, body, excludePID)
}

// sendMPSceneBeaconNotice 把 2424 场景信标通知发给信标所在频道的非队员会话
// 队员客户端由 2418 维护本队信标，再把 2424 发给他们会让同一信标在场上出现两个标题
//
// sendMPSceneBeaconNotice sends the 2424 scene beacon notice to non-member sessions in the beacon channel
// Member clients keep their own beacon through 2418, so a second 2424 would draw two titles for the same beacon
func (mp *MPManager) sendMPSceneBeaconNotice(e *Engine, teamPIDs []uint32, beacon *MPBeaconState, body map[string]any, excludePID uint32) {
	if beacon == nil {
		return
	}
	members := make(map[uint32]bool, len(teamPIDs))
	for _, pid := range teamPIDs {
		members[pid] = true
	}
	for _, peer := range e.scenes.Peers(beacon.SceneID, beacon.ChannelID, 0) {
		pid, _ := peer.PlayerInfo()
		if pid == 0 || pid == excludePID || members[pid] {
			continue
		}
		_ = peer.SendJSON(2424, 0, body)
	}
}

// removeMPBeaconNotices 广播信标撤除，2418 清掉队伍信标状态，2424 墓碑按 owner_id 让场景信标消失
// 队伍解散或队长断线后队伍记录已被删除，因此成员名单与信标快照都由调用方在删除前取好
//
// removeMPBeaconNotices broadcasts beacon removal, where 2418 clears the team beacon state and the 2424 tombstone removes the scene beacon by owner_id
// The team record is already gone after dismissal or leader disconnect, so callers capture the roster and beacon before deletion
func (mp *MPManager) removeMPBeaconNotices(e *Engine, teamPIDs []uint32, teamID uint32, beacon *MPBeaconState) {
	if beacon == nil {
		return
	}
	sendMPNotices(e, teamPIDs, 2418, map[string]any{
		"status": mpOK, "beacon": map[string]any{}, "team_id": teamID,
	}, 0)
	mp.sendMPSceneBeaconNotice(e, teamPIDs, beacon, map[string]any{
		"status": mpOK,
		"beacons": map[string]any{
			mpUint32Key(beacon.OwnerID): map[string]any{"owner_id": uint32(0)},
		},
	}, 0)
}

func readVector3(m map[string]any, key string) ScenePos {
	raw, ok := m[key].(map[string]any)
	if !ok {
		return ScenePos{}
	}
	return ScenePos{
		X: int32(readInt64Field(raw, "x")),
		Y: int32(readInt64Field(raw, "y")),
		Z: int32(readInt64Field(raw, "z")),
	}
}

func readVector3Rot(m map[string]any, key string) SceneRot {
	p := readVector3(m, key)
	return SceneRot{X: p.X, Y: p.Y, Z: p.Z}
}

func (mp *MPManager) teamOfLocked(pid uint32) (*MPTeam, bool) {
	teamID, ok := mp.byPID[pid]
	if !ok {
		return nil, false
	}
	team, ok := mp.teams[teamID]
	if !ok || team == nil {
		return nil, false
	}
	return team, true
}

// ensureTeamMaps 在持锁状态下补齐队伍的成员表与结算账本，避免 nil map 写入 panic
// 建队与入队路径都调用该方法，使未准备成员同样被真实成员列表覆盖
//
// ensureTeamMaps initializes a team's member map and settlement ledger while the lock is held to avoid nil-map writes
// Team creation and join paths both call it so members who have not readied up are still tracked in the real member list
func (mp *MPManager) ensureTeamMaps(team *MPTeam) {
	if team.Members == nil {
		team.Members = make(map[uint32]*MPMember)
	}
	if team.settledRooms == nil {
		team.settledRooms = make(map[uint32]bool)
	}
}

// AreTeammates 判断两名玩家是否在同一支 MP 队伍或同一个玩法房间内
// 供 1201 跟随频道校验使用，任一方不在队伍或队伍已解散时返回 false
//
// AreTeammates reports whether two players share one MP team or one play room
// It backs the 1201 channel-follow check and returns false when either player has no team or the team was dissolved
func (mp *MPManager) AreTeammates(a, b uint32) bool {
	if a == 0 || b == 0 || a == b {
		return false
	}
	mp.mu.RLock()
	defer mp.mu.RUnlock()
	ta, oka := mp.teamOfLocked(a)
	tb, okb := mp.teamOfLocked(b)
	if !oka || !okb || ta.TeamID != tb.TeamID {
		return false
	}
	return true
}

// HandlePlayerDisconnect 在玩家连接断开时将其移出 MP 队伍与房间并广播对应通知
// 队长断线时解散整支队伍，普通成员断线时仅移除本人，房间无人时一并回收
//
// HandlePlayerDisconnect removes a disconnected player from the MP team and room and broadcasts the matching notices
// A leader disconnect dissolves the whole team while an ordinary member disconnect removes only that member, reclaiming the room when no one remains
func (mp *MPManager) HandlePlayerDisconnect(e *Engine, pid uint32) {
	if pid == 0 {
		return
	}
	mp.mu.Lock()
	team, ok := mp.teamOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		return
	}
	teamID := team.TeamID
	pids := mp.teamMemberPIDs(team)
	hadRoom := team.Room != nil || team.SettledRoom != nil
	roomReclaimed := false
	beacon := team.Beacon
	dissolved := team.LeaderID == pid
	if dissolved {
		for _, memberPID := range pids {
			delete(mp.byPID, memberPID)
		}
		delete(mp.teams, teamID)
	} else {
		delete(team.Members, pid)
		delete(mp.byPID, pid)
		mpSyncBeaconMembers(team)
		if team.Room != nil {
			delete(team.Room.Members, pid)
			if len(team.Room.Members) == 0 {
				team.Room = nil
				roomReclaimed = true
			}
		}
		if team.SettledRoom != nil {
			delete(team.SettledRoom.Members, pid)
			if len(team.SettledRoom.Members) == 0 {
				team.SettledRoom = nil
				roomReclaimed = true
			}
		}
	}
	remaining := mp.teamMemberPIDs(team)
	memberNotice := mpMemberNotice(e, team)
	mp.mu.Unlock()

	sendMPNotices(e, remaining, 2458, memberNotice, 0)
	sendMPNotices(e, pids, 2453, map[string]any{"status": mpOK}, pid)
	if dissolved {
		// 队长断线会解散整支队伍，信标按解散前的快照撤除，频道内其他玩家才不会继续看到它
		//
		// A leader disconnect dissolves the whole team, and the beacon is removed from the captured snapshot so other channel players stop seeing it
		mp.removeMPBeaconNotices(e, pids, teamID, beacon)
	}
	if hadRoom || roomReclaimed {
		mp.broadcastMPRoomDismiss(e, pids, teamID, pid)
	}
}

// HandleTeamCreate 处理 2406 建队请求，校验队名并回 2407 与 2458
// HandleTeamCreate handles the 2406 team creation request and replies with 2407 and 2458
func (mp *MPManager) HandleTeamCreate(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	name := strings.TrimSpace(readStringField(req, "team_name"))
	if name == "" {
		_ = sess.SendJSON(2407, pkt.Head.PacketID, map[string]any{
			"status": mpTeamNameEmpty, "team_detail": map[string]any{},
		})
		return
	}
	if utf8.RuneCountInString(name) > 32 {
		_ = sess.SendJSON(2407, pkt.Head.PacketID, map[string]any{
			"status": mpTeamNameTooLong, "team_detail": map[string]any{},
		})
		return
	}
	if !mpNameHasNonDigit(name) {
		_ = sess.SendJSON(2407, pkt.Head.PacketID, map[string]any{
			"status": mpTeamNamePureDigit, "team_detail": map[string]any{},
		})
		return
	}

	modeID := readUint32Field(req, "mode_id")
	subModeID := readUint32Field(req, "sub_mode_id")
	if !mpModeExists(e, modeID, subModeID) && (modeID != 0 || subModeID != 0) {
		_ = sess.SendJSON(2407, pkt.Head.PacketID, map[string]any{
			"status": mpInvalidTeamType, "team_detail": map[string]any{},
		})
		return
	}

	minMembers, maxMembers := uint32(1), uint32(4)
	if mp.TeamModeLimits != nil {
		minMembers, maxMembers = mp.TeamModeLimits(modeID, subModeID)
	}
	if minMembers == 0 {
		minMembers = 1
	}
	if maxMembers == 0 {
		maxMembers = 4
	}
	if minMembers > maxMembers {
		minMembers = maxMembers
	}

	mp.mu.Lock()
	if _, exists := mp.byPID[pid]; exists {
		mp.mu.Unlock()
		_ = sess.SendJSON(2407, pkt.Head.PacketID, map[string]any{
			"status": mpAlreadyInTeam, "team_detail": map[string]any{},
		})
		return
	}
	teamID := mp.nextTeamID.Add(1)
	charID := readUint32Field(req, "character_id")
	team := &MPTeam{
		TeamID:     teamID,
		Name:       name,
		LeaderID:   pid,
		ModeInfo:   mpModeFor(e, modeID, subModeID),
		MinMembers: minMembers,
		MaxMembers: maxMembers,
	}
	mp.ensureTeamMaps(team)
	team.Members[pid] = &MPMember{PlayerID: pid, CharID: charID}
	mp.teams[teamID] = team
	mp.byPID[pid] = teamID
	detail := mpTeamDetail(e, team)
	pids := mp.teamMemberPIDs(team)
	mp.mu.Unlock()

	_ = sess.SendJSON(2407, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "team_detail": detail,
	})
	sendMPNotices(e, pids, 2458, mpMemberNotice(e, team), 0)
}

func mpNameHasNonDigit(name string) bool {
	for _, r := range name {
		if r < '0' || r > '9' {
			return true
		}
	}
	return false
}

func mpModeExists(e *Engine, modeID, subModeID uint32) bool {
	if e == nil || e.tables == nil || modeID == 0 && subModeID == 0 {
		return false
	}
	def, ok := e.tables.FindTeamMode(modeID, subModeID)
	return ok && def != nil
}

func mpModeFor(e *Engine, modeID, subModeID uint32) MPGameModeInfoState {
	mode := MPGameModeInfoState{ModeID: modeID, SubModeID: subModeID}
	if e != nil && e.tables != nil {
		if def, ok := e.tables.FindTeamMode(modeID, subModeID); ok && def != nil {
			mode.GameMode = def.PlayMode
			mode.GameplayID = def.GameplayID
			if mode.ModeID == 0 {
				mode.ModeID = def.ModeID
			}
			if mode.SubModeID == 0 {
				mode.SubModeID = def.SubModeID
			}
		}
	}
	return mode
}

// HandleSwapCharacter 处理 2412 换角色请求并回 2413
// HandleSwapCharacter handles the 2412 character swap request and replies with 2413
func (mp *MPManager) HandleSwapCharacter(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	charID := readUint32Field(req, "character_id")
	mp.mu.Lock()
	team, ok := mp.teamOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		_ = sess.SendJSON(2413, pkt.Head.PacketID, map[string]any{"status": mpNotInTeam})
		sendMPNotInTeamNotice(sess, pkt)
		return
	}
	if m := team.Members[pid]; m != nil {
		m.CharID = charID
	}
	mp.mu.Unlock()
	_ = sess.SendJSON(2413, pkt.Head.PacketID, map[string]any{
		"status":   mpOK,
		"new_info": map[string]any{"character": map[string]any{"characterId": charID}},
	})
}

// HandleGameModeChange 处理 2419 换模式请求，回 2420 并向队伍推 2421
// HandleGameModeChange handles the 2419 mode change request and replies with 2420 and pushes 2421
func (mp *MPManager) HandleGameModeChange(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	modeID := readUint32Field(req, "mode_id")
	subModeID := readUint32Field(req, "sub_mode_id")
	mp.mu.Lock()
	team, ok := mp.teamOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		_ = sess.SendJSON(2420, pkt.Head.PacketID, map[string]any{"status": mpNotInTeam})
		sendMPNotInTeamNotice(sess, pkt)
		return
	}
	if team.LeaderID != pid {
		mp.mu.Unlock()
		_ = sess.SendJSON(2420, pkt.Head.PacketID, map[string]any{"status": mpTeamNotLeader})
		return
	}
	if team.Room != nil {
		mp.mu.Unlock()
		_ = sess.SendJSON(2420, pkt.Head.PacketID, map[string]any{"status": mpCannotChangeMode})
		return
	}
	team.ModeInfo = mpModeFor(e, modeID, subModeID)
	if mp.TeamModeLimits != nil {
		minMembers, maxMembers := mp.TeamModeLimits(modeID, subModeID)
		if minMembers > 0 && maxMembers > 0 && minMembers <= maxMembers {
			team.MinMembers, team.MaxMembers = minMembers, maxMembers
		}
	}
	notice := map[string]any{
		"status": mpOK, "team_id": team.TeamID, "game_mode": mpTeamModeInfo(team.ModeInfo),
	}
	pids := mp.teamMemberPIDs(team)
	mp.mu.Unlock()
	_ = sess.SendJSON(2420, pkt.Head.PacketID, notice)
	sendMPNotices(e, pids, 2421, notice, pid)
}

// HandleTeamInfo 处理 2422 查看他人队伍请求并回 2423
// HandleTeamInfo handles the 2422 team inspection request and replies with 2423
func (mp *MPManager) HandleTeamInfo(e *Engine, sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	targetID := readUint32Field(req, "team_id")
	mp.mu.RLock()
	team := mp.teams[targetID]
	var detail map[string]any
	if team != nil {
		detail = mpTeamDetail(e, team)
	}
	mp.mu.RUnlock()
	if detail == nil {
		_ = sess.SendJSON(2423, pkt.Head.PacketID, map[string]any{
			"status": mpTeamNotExist, "team_detail": map[string]any{},
		})
		return
	}
	_ = sess.SendJSON(2423, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "team_detail": detail,
	})
}

// HandleTeamRename 处理 2441 改名请求，回 2442 并推 2460
// HandleTeamRename handles the 2441 rename request and replies with 2442 and pushes 2460
func (mp *MPManager) HandleTeamRename(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	newName := strings.TrimSpace(readStringField(req, "new_name"))
	if newName == "" {
		_ = sess.SendJSON(2442, pkt.Head.PacketID, map[string]any{"status": mpBadReq})
		return
	}
	mp.mu.Lock()
	team, ok := mp.teamOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		_ = sess.SendJSON(2442, pkt.Head.PacketID, map[string]any{"status": mpNotInTeam})
		sendMPNotInTeamNotice(sess, pkt)
		return
	}
	if team.LeaderID != pid {
		mp.mu.Unlock()
		_ = sess.SendJSON(2442, pkt.Head.PacketID, map[string]any{"status": mpTeamNotLeader})
		return
	}
	if team.Name == newName {
		mp.mu.Unlock()
		_ = sess.SendJSON(2442, pkt.Head.PacketID, map[string]any{
			"status": mpTeamNameUnchanged, "new_name": newName, "team_id": team.TeamID,
		})
		return
	}
	team.Name = newName
	notice := map[string]any{"status": mpOK, "team_id": team.TeamID, "team_name": newName}
	pids := mp.teamMemberPIDs(team)
	mp.mu.Unlock()
	_ = sess.SendJSON(2442, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "new_name": newName, "team_id": notice["team_id"],
	})
	sendMPNotices(e, pids, 2460, notice, 0)
}

// HandleBeaconAction 处理 2414 信标动作请求，回 2415 并广播 2418 与 2424
// 2418 只发给队伍成员，2424 只发给信标频道内的非队员，同一玩家因此只会看到一份信标
//
// HandleBeaconAction handles the 2414 beacon action request and replies with 2415 while broadcasting 2418 and 2424
// 2418 goes to team members only and 2424 to non-member peers in the beacon channel, so one player renders one beacon
func (mp *MPManager) HandleBeaconAction(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	sceneID, channelID := sess.Location()
	req := e.decodeReqMap(pkt)
	action := mpActionValue(req["action"])
	if sceneID != DefaultHubSceneID {
		_ = sess.SendJSON(2415, pkt.Head.PacketID, map[string]any{
			"status": mpNotInMainCity, "team_id": uint32(0),
		})
		return
	}

	mp.mu.Lock()
	team, inTeam := mp.teamOfLocked(pid)
	if !inTeam {
		mp.mu.Unlock()
		_ = sess.SendJSON(2415, pkt.Head.PacketID, map[string]any{
			"status": mpNotInTeam, "team_id": uint32(0),
		})
		sendMPNotInTeamNotice(sess, pkt)
		return
	}
	if team.LeaderID != pid {
		mp.mu.Unlock()
		_ = sess.SendJSON(2415, pkt.Head.PacketID, map[string]any{
			"status": mpTeamNotLeader, "team_id": team.TeamID,
		})
		return
	}

	retrieved := false
	var retrievedBeacon *MPBeaconState
	switch action {
	case mpBeaconActionPlace:
		position := readVector3(req, "position")
		rotation := readVector3Rot(req, "rotation")
		if team.Beacon != nil {
			// 客户端在召集与收回之间会重新发 PLACE 来挪动已放置的信标，按重新放置刷新坐标与状态，不再回重复错误
			// 对局已经开始时信标由房间占用，此时再次放置才算真正的重复放置，仍回重复状态
			//
			// The client re-sends PLACE to move a placed beacon between calling in and taking it back, so an existing beacon is refreshed instead of rejected
			// Once a match has started the beacon belongs to the room, where another placement really is a duplicate and keeps the duplicate status
			if team.Beacon.Status == mpBeaconStarted {
				mp.mu.Unlock()
				_ = sess.SendJSON(2415, pkt.Head.PacketID, map[string]any{
					"status": mpBeaconDuplicated, "team_id": team.TeamID,
				})
				return
			}
			team.Beacon.Position = position
			team.Beacon.Rotation = rotation
			team.Beacon.Status = mpBeaconPlaced
			team.Beacon.SceneID = sceneID
			team.Beacon.ChannelID = channelID
			team.Beacon.Name = team.Name
			team.Beacon.ModeInfo = team.ModeInfo
			mpSyncBeaconMembers(team)
			team.Beacon.CanStart = mpTeamCanStart(team)
			break
		}
		team.Beacon = &MPBeaconState{
			OwnerID: pid, TeamID: team.TeamID, Name: team.Name,
			Status: mpBeaconPlaced, Position: position,
			Rotation: rotation, SceneID: sceneID,
			ChannelID: channelID, ModeInfo: team.ModeInfo,
			Members: make(map[uint32]bool),
		}
		mpSyncBeaconMembers(team)
		team.Beacon.CanStart = mpTeamCanStart(team)
	case mpBeaconActionMove, mpBeaconActionCallIn:
		if team.Beacon == nil {
			mp.mu.Unlock()
			_ = sess.SendJSON(2415, pkt.Head.PacketID, map[string]any{
				"status": mpBeaconNotExist, "team_id": team.TeamID,
			})
			return
		}
		if team.Beacon.Status == mpBeaconStarted {
			mp.mu.Unlock()
			_ = sess.SendJSON(2415, pkt.Head.PacketID, map[string]any{
				"status": mpBeaconCannotMove, "team_id": team.TeamID,
			})
			return
		}
		if action == mpBeaconActionMove {
			team.Beacon.Position = readVector3(req, "position")
			team.Beacon.Rotation = readVector3Rot(req, "rotation")
			team.Beacon.Status = mpBeaconMoving
		} else {
			team.Beacon.Status = mpBeaconCallingIn
		}
		// 移动与召集同样发出全量成员表，客户端在 CallingIn 状态下按该表推导可开局人数
		//
		// Moving and calling in also carry the full member map, which the client uses to derive the startable count in CallingIn
		mpSyncBeaconMembers(team)
	case mpBeaconActionRetive:
		if team.Beacon == nil {
			mp.mu.Unlock()
			_ = sess.SendJSON(2415, pkt.Head.PacketID, map[string]any{
				"status": mpBeaconNotExist, "team_id": team.TeamID,
			})
			return
		}
		if len(team.Members) > 1 {
			mp.mu.Unlock()
			_ = sess.SendJSON(2415, pkt.Head.PacketID, map[string]any{
				"status": mpBeaconCannotRetrieve, "team_id": team.TeamID,
			})
			return
		}
		retrieved = true
		retrievedBeacon = &MPBeaconState{
			OwnerID: team.Beacon.OwnerID, SceneID: team.Beacon.SceneID,
			ChannelID: team.Beacon.ChannelID,
		}
		team.Beacon = nil
	default:
		mp.mu.Unlock()
		_ = sess.SendJSON(2415, pkt.Head.PacketID, map[string]any{
			"status": mpBadReq, "team_id": team.TeamID,
		})
		return
	}

	var beaconProto map[string]any
	if team.Beacon != nil {
		beaconProto = mpBeaconProto(team.Beacon)
	}
	beacon := team.Beacon
	teamID := team.TeamID
	pids := mp.teamMemberPIDs(team)
	mp.mu.Unlock()

	rsp := map[string]any{"status": mpOK, "team_id": teamID}
	if beaconProto != nil {
		rsp["beacon"] = beaconProto
	}
	_ = sess.SendJSON(2415, pkt.Head.PacketID, rsp)
	if retrieved {
		mp.sendMPTeamBeaconNotice(e, pids, map[string]any{
			"status": mpOK, "beacon": map[string]any{}, "team_id": teamID,
		}, 0)
		mp.sendMPSceneBeaconNotice(e, pids, retrievedBeacon, map[string]any{
			"status": mpOK,
			"beacons": map[string]any{
				mpUint32Key(retrievedBeacon.OwnerID): map[string]any{"owner_id": uint32(0)},
			},
		}, 0)
		return
	}
	if beaconProto == nil {
		return
	}
	notice := map[string]any{"status": mpOK, "beacon": beaconProto, "team_id": teamID}
	mp.sendMPTeamBeaconNotice(e, pids, notice, 0)
	beacons := map[string]any{mpUint32Key(beacon.OwnerID): beaconProto}
	mp.sendMPSceneBeaconNotice(e, pids, beacon, map[string]any{
		"status": mpOK, "beacons": beacons,
	}, 0)
}

// BeaconsInChannel 返回指定场景频道内的全部信标协议结构供 1016 填充 m_p_beacons
// BeaconsInChannel returns all beacon protocol maps in a scene channel for 1016 m_p_beacons
func (mp *MPManager) BeaconsInChannel(sceneID, chanID uint32) []map[string]any {
	mp.mu.RLock()
	defer mp.mu.RUnlock()
	out := make([]map[string]any, 0)
	for _, team := range mp.teams {
		b := team.Beacon
		if b == nil || b.SceneID != sceneID || b.ChannelID != chanID {
			continue
		}
		out = append(out, mpBeaconProto(b))
	}
	return out
}

// HandleTeamInvite 处理 2443 邀请请求，回 2444 并向被邀请者推 2454
// HandleTeamInvite handles the 2443 invite request and replies with 2444 while pushing 2454 to the target
func (mp *MPManager) HandleTeamInvite(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	targetID := readUint32Field(req, "target_id")
	mp.mu.Lock()
	team, ok := mp.teamOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		_ = sess.SendJSON(2444, pkt.Head.PacketID, map[string]any{"status": mpNotInTeam})
		sendMPNotInTeamNotice(sess, pkt)
		return
	}
	if team.LeaderID != pid {
		mp.mu.Unlock()
		_ = sess.SendJSON(2444, pkt.Head.PacketID, map[string]any{"status": mpTeamNotLeader})
		return
	}
	if len(team.Members) >= int(team.MaxMembers) {
		mp.mu.Unlock()
		_ = sess.SendJSON(2444, pkt.Head.PacketID, map[string]any{"status": mpTeamFull})
		return
	}
	if _, already := mp.byPID[targetID]; already {
		mp.mu.Unlock()
		_ = sess.SendJSON(2444, pkt.Head.PacketID, map[string]any{"status": mpInviteeInTeam})
		return
	}
	notice := map[string]any{
		"status": mpOK, "inviter": pid, "team_base": mpTeamBase(team),
	}
	mp.mu.Unlock()
	_ = sess.SendJSON(2444, pkt.Head.PacketID, map[string]any{"status": mpOK})
	sendMPNotice(e, targetID, 2454, notice)
}

// HandleTeamJoin 处理 2445 加入请求，回 2446 并推 2458 与 2462
// HandleTeamJoin handles the 2445 join request and replies with 2446 while pushing 2458 and 2462
func (mp *MPManager) HandleTeamJoin(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	teamID := readUint32Field(req, "team_id")
	charID := readUint32Field(req, "character_id")
	mp.mu.Lock()
	if _, already := mp.byPID[pid]; already {
		mp.mu.Unlock()
		_ = sess.SendJSON(2446, pkt.Head.PacketID, map[string]any{
			"status": mpAlreadyInTeam, "team_detail": map[string]any{},
		})
		return
	}
	team := mp.teams[teamID]
	if team == nil {
		mp.mu.Unlock()
		_ = sess.SendJSON(2446, pkt.Head.PacketID, map[string]any{
			"status": mpTeamNotExist, "team_detail": map[string]any{},
		})
		return
	}
	if len(team.Members) >= int(team.MaxMembers) {
		mp.mu.Unlock()
		_ = sess.SendJSON(2446, pkt.Head.PacketID, map[string]any{
			"status": mpTeamFull, "team_detail": map[string]any{},
		})
		return
	}
	mp.ensureTeamMaps(team)
	team.Members[pid] = &MPMember{PlayerID: pid, CharID: charID}
	mp.byPID[pid] = teamID
	mpSyncBeaconMembers(team)
	detail := mpTeamDetail(e, team)
	pids := mp.teamMemberPIDs(team)
	memberNotice := mpMemberNotice(e, team)
	// 2462 是全量快照，队伍已有信标时把信标完整带出，新成员才能看到当前人数与状态
	//
	// 2462 is a full snapshot, so an existing team beacon is carried along for the new member to see the current count and status
	beacon := map[string]any{}
	if team.Beacon != nil {
		beacon = mpBeaconProto(team.Beacon)
	}
	fullNotice := map[string]any{
		"status": mpOK, "m_p_team": detail,
		"m_p_room": mpRoomInfo(&MPRoomState{}), "beacon": beacon,
	}
	mp.mu.Unlock()
	_ = sess.SendJSON(2446, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "team_detail": detail,
	})
	sendMPNotices(e, pids, 2458, memberNotice, 0)
	_ = sess.SendJSON(2462, 0, fullNotice)
}

// HandleTeamQuit 处理 2447 退队请求，回 2448 并推 2458
// HandleTeamQuit handles the 2447 quit request and replies with 2448 while pushing 2458
func (mp *MPManager) HandleTeamQuit(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	mp.mu.Lock()
	team, ok := mp.teamOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		_ = sess.SendJSON(2448, pkt.Head.PacketID, map[string]any{"status": mpNotInTeam})
		sendMPNotInTeamNotice(sess, pkt)
		return
	}
	if team.LeaderID == pid {
		mp.mu.Unlock()
		_ = sess.SendJSON(2448, pkt.Head.PacketID, map[string]any{
			"status": mpLeaderCannotQuit, "team_id": team.TeamID,
		})
		return
	}
	teamID := team.TeamID
	delete(team.Members, pid)
	delete(mp.byPID, pid)
	mpSyncBeaconMembers(team)
	pids := mp.teamMemberPIDs(team)
	memberNotice := mpMemberNotice(e, team)
	mp.mu.Unlock()
	_ = sess.SendJSON(2448, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "team_id": teamID,
	})
	sendMPNotices(e, pids, 2458, memberNotice, 0)
}

// HandleTeamKick 处理 2449 踢人请求，回 2450 并向被踢者推 2455、向队伍推 2458
// HandleTeamKick handles the 2449 kick request and replies with 2450 while pushing 2455 and 2458
func (mp *MPManager) HandleTeamKick(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	targetID := readUint32Field(req, "target_id")
	mp.mu.Lock()
	team, ok := mp.teamOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		_ = sess.SendJSON(2450, pkt.Head.PacketID, map[string]any{"status": mpNotInTeam})
		sendMPNotInTeamNotice(sess, pkt)
		return
	}
	if team.LeaderID != pid {
		mp.mu.Unlock()
		_ = sess.SendJSON(2450, pkt.Head.PacketID, map[string]any{"status": mpTeamNotLeader})
		return
	}
	if _, member := team.Members[targetID]; !member {
		mp.mu.Unlock()
		_ = sess.SendJSON(2450, pkt.Head.PacketID, map[string]any{"status": mpNotInTeam})
		return
	}
	teamID := team.TeamID
	delete(team.Members, targetID)
	delete(mp.byPID, targetID)
	mpSyncBeaconMembers(team)
	pids := mp.teamMemberPIDs(team)
	memberNotice := mpMemberNotice(e, team)
	mp.mu.Unlock()
	_ = sess.SendJSON(2450, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "target_id": targetID,
	})
	sendMPNotice(e, targetID, 2455, map[string]any{"status": mpOK, "team_id": teamID})
	sendMPNotices(e, pids, 2458, memberNotice, 0)
}

// HandleTeamDismiss 处理 2451 解散请求，回 2452 并向原成员推 2453
// HandleTeamDismiss handles the 2451 dismissal request and replies with 2452 while pushing 2453
func (mp *MPManager) HandleTeamDismiss(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	mp.mu.Lock()
	team, ok := mp.teamOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		_ = sess.SendJSON(2452, pkt.Head.PacketID, map[string]any{"status": mpNotInTeam})
		return
	}
	if team.LeaderID != pid {
		mp.mu.Unlock()
		_ = sess.SendJSON(2452, pkt.Head.PacketID, map[string]any{"status": mpTeamNotLeader})
		return
	}
	teamID := team.TeamID
	pids := mp.teamMemberPIDs(team)
	hadRoom := team.Room != nil || team.SettledRoom != nil
	beacon := team.Beacon
	for _, memberPID := range pids {
		delete(mp.byPID, memberPID)
	}
	delete(mp.teams, teamID)
	mp.mu.Unlock()
	_ = sess.SendJSON(2452, pkt.Head.PacketID, map[string]any{"status": mpOK})
	sendMPNotices(e, pids, 2453, map[string]any{"status": mpOK}, 0)
	// 解散后队伍记录已删除，信标不会随队伍回收，必须按解散前的快照向原队员与频道内其他玩家广播撤除
	//
	// The team record is gone after dismissal, so the beacon is broadcast as removed from the captured snapshot to former members and other channel players
	mp.removeMPBeaconNotices(e, pids, teamID, beacon)
	if hadRoom {
		mp.broadcastMPRoomDismiss(e, pids, teamID, 0)
	}
}

// SetMemberReady 更新指定玩家的准备状态并在满足条件时推送 2430，供 2469 与 Generic 2305 复用
// SetMemberReady updates a player's ready state and pushes 2430 when conditions hold, shared by 2469 and Generic 2305
func (mp *MPManager) SetMemberReady(e *Engine, pid uint32, ready bool) bool {
	mp.mu.Lock()
	team, ok := mp.teamOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		return false
	}
	mp.ensureTeamMaps(team)
	member := team.Members[pid]
	if member == nil {
		mp.mu.Unlock()
		return false
	}
	if team.Room != nil || team.SettledRoom != nil {
		mp.mu.Unlock()
		return false
	}
	member.Ready = ready
	mpSyncBeaconMembers(team)
	canStart := mpTeamCanStart(team)
	pids := mp.teamMemberPIDs(team)
	memberNotice := mpMemberNotice(e, team)
	teamID := team.TeamID
	// 2430 的 team_id 在客户端直接作为信标字典键，字典以信标 owner_id 为键，因此优先填拥有者玩家编号
	// 有信标时只在可开局状态翻转后推送，避免重复刷新信标标题
	//
	// The client uses 2430 team_id directly as a beacon dictionary key, and that dictionary is keyed by owner_id, so the owner player ID takes priority
	// With a beacon present the notice is only pushed when the can-start state flips, avoiding repeated title refreshes
	beaconKey := teamID
	notifyCanStart := canStart
	if team.Beacon != nil {
		notifyCanStart = team.Beacon.CanStart != canStart
		team.Beacon.CanStart = canStart
		beaconKey = team.Beacon.OwnerID
	}
	mp.mu.Unlock()

	sendMPNotices(e, pids, 2458, memberNotice, 0)
	if notifyCanStart {
		sendMPNotices(e, pids, 2430, map[string]any{
			"status": mpOK, "team_id": beaconKey, "can_start": canStart,
		}, 0)
	}
	return true
}

// HandleBeaconReady 处理 2469 准备请求并回 2470
// HandleBeaconReady handles the 2469 ready request and replies with 2470
func (mp *MPManager) HandleBeaconReady(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	ready := readBoolField(req, "is_ready")
	if mp.SetMemberReady(e, pid, ready) {
		_ = sess.SendJSON(2470, pkt.Head.PacketID, map[string]any{"status": mpOK})
		return
	}
	_ = sess.SendJSON(2470, pkt.Head.PacketID, map[string]any{"status": mpNotInTeam})
	sendMPNotInTeamNotice(sess, pkt)
}

// HandleGameStart 处理 2431 开局请求，服务端强制校验队长、人数与全员准备后建房推 2465/2468
// HandleGameStart handles the 2431 start request and creates a room only after server-side checks, then pushes 2465 and 2468
func (mp *MPManager) HandleGameStart(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	mp.mu.Lock()
	team, ok := mp.teamOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		_ = sess.SendJSON(2432, pkt.Head.PacketID, map[string]any{"status": mpNotInTeam})
		sendMPNotInTeamNotice(sess, pkt)
		return
	}
	if team.LeaderID != pid {
		mp.mu.Unlock()
		_ = sess.SendJSON(2432, pkt.Head.PacketID, map[string]any{"status": mpTeamNotLeader})
		return
	}
	// 队伍已有进行中或已结算但未全员退出的房间时拒绝再次开局，阻断「准备→开局→结算→再准备→再开局」的重复领奖循环
	// 结算后的房间转存为 SettledRoom 并由 HandleRoomExit 或断线清理回收，回收前队伍不能再开新局
	//
	// A team with an active or settled-but-not-fully-exited room cannot start again, blocking the ready-start-settle-ready-start reward loop
	// A settled room moves to SettledRoom and is reclaimed by HandleRoomExit or disconnect cleanup before the team may start again
	if team.Room != nil || team.SettledRoom != nil {
		mp.mu.Unlock()
		_ = sess.SendJSON(2432, pkt.Head.PacketID, map[string]any{"status": mpFail})
		return
	}
	count := uint32(len(team.Members))
	if count < team.MinMembers {
		mp.mu.Unlock()
		_ = sess.SendJSON(2432, pkt.Head.PacketID, map[string]any{"status": mpMemberNotEnough})
		return
	}
	if count > team.MaxMembers {
		mp.mu.Unlock()
		_ = sess.SendJSON(2432, pkt.Head.PacketID, map[string]any{"status": mpTeamFull})
		return
	}
	for _, m := range team.Members {
		if !m.Ready {
			mp.mu.Unlock()
			_ = sess.SendJSON(2432, pkt.Head.PacketID, map[string]any{"status": mpTeamNotReady})
			return
		}
	}
	room := &MPRoomState{
		RoomID:     mp.nextRoomID.Add(1),
		TeamID:     team.TeamID,
		HostID:     pid,
		GameplayID: team.ModeInfo.GameplayID,
		PlayMode:   team.ModeInfo.GameMode,
		ModeInfo:   team.ModeInfo,
		StartTime:  time.Now().UnixMilli(),
	}
	// 建房间时按真实队伍成员初始化 Members，未发送 2505 的成员同样计入房间
	// 退房回收因此按真实成员列表判定，不会因为 Members 为空而提前拆房
	//
	// Initialize Members from the real team roster at room creation so members who never send 2505 are still counted
	// Room reclamation therefore follows the real member list and cannot tear down early because Members stayed empty
	room.Members = make(map[uint32]bool, len(team.Members))
	for memberPID := range team.Members {
		room.Members[memberPID] = false
	}
	mp.ensureTeamMaps(team)
	team.Room = room
	if team.Beacon != nil {
		team.Beacon.Status = mpBeaconStarted
	}
	teamID := team.TeamID
	roomID := room.RoomID
	roomProto := mpRoomInfo(room)
	modeProto := mpTeamModeInfo(team.ModeInfo)
	pids := mp.teamMemberPIDs(team)
	mp.mu.Unlock()

	_ = sess.SendJSON(2432, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "team_id": teamID,
	})
	sendMPNotices(e, pids, 2465, map[string]any{
		"status": mpOK, "room_id": roomID,
	}, 0)
	enter := map[string]any{
		"room_info": roomProto, "game_mode_info": modeProto,
	}
	for _, memberPID := range pids {
		sendMPNotice(e, memberPID, 2468, enter)
	}
	// 开局后主动下发 2304 gid=1 的剩余时长，客户端 OnSetDuration 依赖 Params[0].IntValue 才能显示倒计时
	// 没有这条推送时客户端只会在主动查询时拿到时长，进入房间后倒计时不会自启动
	//
	// The remaining duration is pushed right after the match starts because the client OnSetDuration reads Params[0].IntValue
	// Without this push the client only learns the duration when it actively queries, so the in-room countdown never starts
	mp.PushGenericRoomDurationNotice(e, team, room, genericRoomDurationSeconds, time.Now())
}

func (mp *MPManager) roomOfLocked(pid uint32) (*MPTeam, *MPRoomState, bool) {
	team, ok := mp.teamOfLocked(pid)
	if !ok {
		return nil, nil, false
	}
	if team.Room != nil {
		return team, team.Room, true
	}
	// 结算后 team.Room 已清空，2515 查询与 2517 退出仍通过最近结算房间继续服务
	// 写操作在各自 handler 中用 room.Settled 显式拒绝，避免对结算房间再次发奖
	//
	// After settlement team.Room is cleared, while 2515 queries and 2517 exits still use the last settled room
	// Write handlers reject a settled room explicitly through room.Settled so rewards cannot be granted twice
	if team.SettledRoom != nil {
		if _, member := team.SettledRoom.Members[pid]; member {
			return team, team.SettledRoom, true
		}
	}
	return nil, nil, false
}

// HandleRoomReady 处理 2505 房间准备请求并回 2506
// HandleRoomReady handles the 2505 room ready request and replies with 2506
func (mp *MPManager) HandleRoomReady(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	ready := readBoolField(req, "ready")
	mp.mu.Lock()
	_, room, ok := mp.roomOfLocked(pid)
	if !ok || room.Settled {
		mp.mu.Unlock()
		_ = sess.SendJSON(2506, pkt.Head.PacketID, map[string]any{"status": mpPlayerNotInRoom})
		return
	}
	if room.Members == nil {
		room.Members = make(map[uint32]bool)
	}
	room.Members[pid] = ready
	mp.mu.Unlock()
	_ = sess.SendJSON(2506, pkt.Head.PacketID, map[string]any{"status": mpOK})
}

// HandleRoomEvent 处理 2501 局内事件，回 2502 并广播 2504，收到 GameFinish 时自动结算
// HandleRoomEvent handles the 2501 in-room event request and replies with 2502 while broadcasting 2504
func (mp *MPManager) HandleRoomEvent(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	mp.mu.Lock()
	team, room, ok := mp.roomOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		_ = sess.SendJSON(2502, pkt.Head.PacketID, map[string]any{"status": mpPlayerNotInRoom})
		return
	}
	// 已结算房间仍接受局内事件广播，settleRoom 内的结算账本会拦住重复发奖
	// 这样重复 GameFinish 的 2502/2504 行为保持不变，只有奖励发放被抑制
	//
	// A settled room still accepts in-room event broadcasts and settleRoom's ledger blocks duplicate grants
	// Repeated GameFinish keeps its 2502/2504 behavior while the reward grant is suppressed
	alreadySettled := room.Settled

	// 锁内只收集待发事件与成员列表，网络写全部移到解锁之后，避免慢客户端阻塞整个房间
	//
	// Collect events and member IDs under the lock and defer all network writes until after unlock so a slow client cannot block the whole room
	rawEvents, _ := req["events"].([]any)
	events := make([]any, 0, len(rawEvents))
	finished := false
	for _, item := range rawEvents {
		event, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if readUint32Field(event, "player_id") == 0 {
			event["player_id"] = pid
		}
		if mpEventValue(event["event_type"]) == mpPlayRoomEventGameFinish {
			finished = true
		}
		events = append(events, event)
	}
	pids := mp.teamMemberPIDs(team)
	mp.mu.Unlock()

	_ = sess.SendJSON(2502, pkt.Head.PacketID, map[string]any{"status": mpOK})
	sendMPNotices(e, pids, 2504, map[string]any{
		"status": mpOK, "events": events,
	}, pid)
	if !finished || alreadySettled {
		return
	}
	mp.settleRoom(e, team, room)
}

func (mp *MPManager) settleRoom(e *Engine, team *MPTeam, room *MPRoomState) {
	mp.mu.Lock()
	mp.ensureTeamMaps(team)
	// 房间结算标记与队伍结算账本双重校验，同一房间编号只进入发奖流程一次
	// 结算后从 team.Room 摘除房间并转存 SettledRoom，后续 2515 与 2517 仍可查询与退出
	//
	// Both the room flag and the team's settlement ledger are checked so one room ID enters the grant flow only once
	// The room is detached from team.Room and kept as SettledRoom so 2515 and 2517 still work afterwards
	if room.Settled || team.settledRooms[room.RoomID] {
		mp.mu.Unlock()
		return
	}
	room.Settled = true
	team.settledRooms[room.RoomID] = true
	if team.Room == room {
		team.Room = nil
	}
	team.SettledRoom = room
	pids := mp.teamMemberPIDs(team)
	mp.mu.Unlock()

	// 逐个成员真实发奖，只有发放成功才计入本房间的奖励清单
	//
	// Grant the reward to every member for real and only include successful grants in the room's reward list
	rewards := make([]any, 0, len(pids))
	for _, memberPID := range pids {
		if memberPID == 0 {
			continue
		}
		if _, _, err := e.GrantItem(memberPID, mpRoomRewardItemID, mpRoomRewardNum); err != nil {
			continue
		}
		rewards = append(rewards, e.buildSinglePackItem(mpRoomRewardItemID, mpRoomRewardNum))
	}

	notice := map[string]any{
		"status":       mpOK,
		"rank":         mpRankInfo(room, pids),
		"rewards":      rewards,
		"extraRewards": []any{},
	}
	for _, memberPID := range pids {
		sendMPNotice(e, memberPID, 2514, notice)
	}
}

// HandleRoomRewardInfo 处理 2515 奖励信息查询并回 2516
// HandleRoomRewardInfo handles the 2515 reward information query and replies with 2516
func (mp *MPManager) HandleRoomRewardInfo(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	mp.mu.RLock()
	_, _, ok := mp.roomOfLocked(pid)
	mp.mu.RUnlock()
	if !ok {
		_ = sess.SendJSON(2516, pkt.Head.PacketID, map[string]any{"status": mpPlayerNotInRoom})
		return
	}
	_ = sess.SendJSON(2516, pkt.Head.PacketID, map[string]any{
		"status":                  mpOK,
		"score_day_remain":        uint32(3),
		"score_week_remain":       uint32(10),
		"extra_bonus_day_remain":  uint32(1),
		"extra_bonus_week_remain": uint32(3),
		"extra_mag_day_remain":    uint32(1),
		"extra_mag_week_remain":   uint32(3),
	})
}

// HandleRoomExit 处理 2517 退房请求，回 2518 并向其他成员推 2519
// 退出时清除房间准备态与信标准备态，房间无人时回收房间并复位信标以便再次开局
//
// HandleRoomExit handles the 2517 room exit request and replies with 2518 while pushing 2519
// Exiting clears the room and beacon readiness entries, and an empty room is reclaimed with its beacon reset for a fresh start
func (mp *MPManager) HandleRoomExit(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	mp.mu.Lock()
	team, room, ok := mp.roomOfLocked(pid)
	if !ok {
		mp.mu.Unlock()
		_ = sess.SendJSON(2518, pkt.Head.PacketID, map[string]any{"status": mpPlayerNotInRoom})
		return
	}
	teamID := team.TeamID
	delete(room.Members, pid)
	if member := team.Members[pid]; member != nil {
		member.Ready = false
	}
	if team.Beacon != nil {
		delete(team.Beacon.Members, pid)
	}
	// 房间内无成员时回收房间与最近结算房间并复位信标状态，随后队伍才允许再次开局
	// 所有成员退出同时重置准备态，避免下一局直接继承上一局的 Ready 标记
	//
	// Reclaim the room and the last settled room and reset the beacon when no member remains, after which the team may start again
	// A full exit also resets readiness so the next round cannot inherit the previous round's Ready flags
	roomDismissed := false
	if len(room.Members) == 0 {
		roomDismissed = true
		if team.Room == room {
			team.Room = nil
		}
		if team.SettledRoom == room {
			team.SettledRoom = nil
		}
		for _, m := range team.Members {
			m.Ready = false
		}
		if team.Beacon != nil {
			team.Beacon.Status = mpBeaconPlaced
			// 房间回收后按队伍成员重建成员表，此后再移动或召集时成员表不会为空，客户端人数显示与队伍一致
			//
			// The member map is rebuilt from the roster after reclamation so a move or call-in that follows this branch carries a non-empty map and a matching count
			mpSyncBeaconMembers(team)
		}
	}
	pids := mp.teamMemberPIDs(team)
	mp.mu.Unlock()
	_ = sess.SendJSON(2518, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "team_id": teamID,
	})
	sendMPNotices(e, pids, 2519, map[string]any{
		"status": mpOK, "team_id": teamID, "player_id": pid,
	}, pid)
	if roomDismissed {
		mp.broadcastMPRoomDismiss(e, pids, teamID, pid)
	}
}

// genericDurationParam 构造 2304 房间时长通知的整型 CommonParam，客户端 OnSetDuration 按 IntValue 读取剩余秒数
// 因此首参的类型标签必须是 COMMON_PARAM_TYPE_INT，写成布尔或字符串会让客户端读到零值
//
// genericDurationParam builds the integer CommonParam for the 2304 room-duration notice, where OnSetDuration reads remaining seconds from IntValue
// The first parameter must therefore carry COMMON_PARAM_TYPE_INT, since a boolean or string tag makes the client read a zero value
func genericDurationParam(remainSeconds int64) map[string]any {
	return map[string]any{
		"param_type": "COMMON_PARAM_TYPE_INT",
		"int_value":  remainSeconds,
	}
}

// genericReadyParam 构造 2306 信标准备态通知的布尔 CommonParam，客户端 UpdateReadyStateRsp 在 Status==OK 后读 BoolValue
// 因此首参的类型标签必须是 COMMON_PARAM_TYPE_BOOL，沿用整型标签会让准备态被客户端忽略
//
// genericReadyParam builds the boolean CommonParam for the 2306 beacon-ready notice, where UpdateReadyStateRsp reads BoolValue after Status==OK
// The first parameter must therefore carry COMMON_PARAM_TYPE_BOOL, since an integer tag makes the client ignore the readiness value
func genericReadyParam(ready bool) map[string]any {
	return map[string]any{
		"param_type": "COMMON_PARAM_TYPE_BOOL",
		"bool_value": ready,
	}
}

// GenericDurationParams 返回 2304 时长通知的 Params 切片，供 replyGeneric 直接回填
// 返回值是单元素切片，客户端 OnSetDuration 可以直接读取 Params[0].IntValue
//
// GenericDurationParams returns the Params slice for the 2304 duration notice so replyGeneric can fill it directly
// The result holds one element so the client's OnSetDuration can read Params[0].IntValue immediately
func GenericDurationParams(remainSeconds int64) []map[string]any {
	return []map[string]any{genericDurationParam(remainSeconds)}
}

// GenericReadyParams 返回 2306 准备态回包的 Params 切片，供 replyGeneric 直接回填
// 返回值是单元素布尔参数，客户端 UpdateReadyStateRsp 可以直接读取 Params[0].BoolValue
//
// GenericReadyParams returns the Params slice for the 2306 ready reply so replyGeneric can fill it directly
// The result holds one boolean parameter so the client's UpdateReadyStateRsp can read Params[0].BoolValue immediately
func GenericReadyParams(ready bool) []map[string]any {
	return []map[string]any{genericReadyParam(ready)}
}

// GenericDurationRspBody 构造 2304 GenericGameBRsp 的完整载荷，gid=1 由服务端主动推送给房间成员
// 状态固定为 OK 且 Params[0].IntValue 携带剩余秒数，使 OnSetDuration 能直接更新倒计时
//
// GenericDurationRspBody builds the full 2304 GenericGameBRsp payload, with gid=1 pushed by the server to room members
// Status is fixed to OK and Params[0].IntValue carries the remaining seconds so OnSetDuration can update the countdown directly
func GenericDurationRspBody(remainSeconds int64) map[string]any {
	return map[string]any{
		"status":         mpOK,
		"generic_msg_id": genericMsgDuration,
		"params":         GenericDurationParams(remainSeconds),
	}
}

// GenericReadyRspBody 构造 2306 GenericSceneARsp 的完整载荷，gid=3 回给发起准备请求的玩家
// 状态固定为 OK 且 Params[0].BoolValue 携带准备态，使 UpdateReadyStateRsp 能直接刷新成员状态
//
// GenericReadyRspBody builds the full 2306 GenericSceneARsp payload for the player who sent the ready request with gid=3
// Status is fixed to OK and Params[0].BoolValue carries the readiness so UpdateReadyStateRsp can refresh the member state directly
func GenericReadyRspBody(ready bool) map[string]any {
	return map[string]any{
		"status":         mpOK,
		"generic_msg_id": genericMsgBeaconReady,
		"params":         GenericReadyParams(ready),
	}
}

// PushGenericDurationNotice 向队伍成员逐人推送 2304 房间时长通知，供开局与局内事件路径调用
// 成员编号先取队伍快照再逐个走现有 MP 通知通道，空队伍与在线会话缺失时不会产生任何帧
//
// PushGenericDurationNotice pushes the 2304 room-duration notice to team members for the game-start and in-room event paths
// It snapshots member IDs first and reuses the existing MP notice path, so an empty team or missing online session emits no frames
func (mp *MPManager) PushGenericDurationNotice(e *Engine, team *MPTeam, remainSeconds int64) {
	if team == nil {
		return
	}
	mp.mu.RLock()
	pids := mp.teamMemberPIDs(team)
	mp.mu.RUnlock()
	body := GenericDurationRspBody(remainSeconds)
	for _, pid := range pids {
		sendMPNotice(e, pid, genericRspGameB, body)
	}
}

// roomDurationRemainSeconds 按房间开始时间与总时长计算剩余秒数，时间倒退或从未来开始时按满时长处理
// 已超过总时长时返回零，避免客户端倒计时进入负数
//
// roomDurationRemainSeconds computes remaining seconds from room start time and total duration, treating a future start as a full duration
// An elapsed duration beyond the total returns zero so the client countdown never goes negative
func roomDurationRemainSeconds(room *MPRoomState, totalSeconds int64, now time.Time) int64 {
	if room == nil || totalSeconds <= 0 {
		return 0
	}
	elapsed := (now.UnixMilli() - room.StartTime) / 1000
	if elapsed < 0 {
		elapsed = 0
	}
	remain := totalSeconds - elapsed
	if remain < 0 {
		return 0
	}
	return remain
}

// PushGenericRoomDurationNotice 按房间开始时间向队伍成员推送 2304 剩余时长通知
// 房间或队伍为空时不产生任何帧，总时长非正数时同样跳过
//
// PushGenericRoomDurationNotice pushes the 2304 remaining-duration notice to team members based on the room start time
// A nil room or team emits no frames, and a non-positive total duration is skipped as well
func (mp *MPManager) PushGenericRoomDurationNotice(e *Engine, team *MPTeam, room *MPRoomState, totalSeconds int64, now time.Time) {
	if team == nil || room == nil || totalSeconds <= 0 {
		return
	}
	mp.PushGenericDurationNotice(e, team, roomDurationRemainSeconds(room, totalSeconds, now))
}

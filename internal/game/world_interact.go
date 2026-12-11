// 本文件实现大世界交互物状态机：椅子与载具座位互斥与座位变更广播、篝火近距限制与广播、月影点摆放、情绪月亮防重、动作学习、天气切换、断线清理与 1016 全量快照组装
// 1016 的区域、收集物与宝箱按当前 sceneId 从配置表种子化，再叠加玩家存档状态，使未触碰过的交互点也能出现在进场快照里
// 全部状态按 SceneKey 区分频道并驻留内存，处理器接收 *Engine 以便由 engine.go 直接挂载调用
//
// This file implements the world interaction state machine: chair and vehicle seat exclusivity with seat change broadcasts, campfire proximity and broadcasts, moon spot placement, emotion moon dedup, action study, weather changes, disconnect cleanup, and full 1016 snapshot assembly
// 1016 areas, collections, and treasure boxes are seeded from config by the current scene ID and then overlaid with saved player state, so untouched interaction points also appear in the entry snapshot
// State is kept in memory per SceneKey channel; every handler accepts *Engine so engine.go can mount them directly
package game

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
	"openfield/internal/store"
)

// WorldInteractManager 维护按频道隔离的大世界交互物状态，chair/vehicle 座位、篝火、月影点与天气都按 SceneKey 归档
//
// WorldInteractManager holds channel-isolated world interaction state, with chair/vehicle seats, campfires, moon spots, and weather grouped by SceneKey
type WorldInteractManager struct {
	mu             sync.RWMutex
	chairs         map[SceneKey]map[chairSeatKey]uint32
	vehicles       map[SceneKey]map[vehicleSeatKey]uint32
	campFires      map[SceneKey]map[uint32]*WorldCampFire
	moonSpots      map[SceneKey]map[uint32]*WorldMoonSpot
	weather        map[SceneKey]int32
	emotionMoons   map[uint32]map[uint32]bool
	nextCampFireID uint32
	nextMoonSpotID uint32
	nextInstanceID uint32
	studiedActions map[uint32]map[uint32]bool
}

// chairSeatKey 标识单把椅子上的单个座位
//
// chairSeatKey identifies one seat on one chair instance
type chairSeatKey struct {
	ChairID int64
	SeatID  int32
}

// vehicleSeatKey 标识单个载具上的单个座位
//
// vehicleSeatKey identifies one seat on one vehicle instance
type vehicleSeatKey struct {
	VehicleID uint32
	SeatID    int32
}

// WorldCampFire 保存篝火的位置、朝向、归属与创建时间，toProtoMap 直接产出 1914/1916/1016 所需结构
//
// WorldCampFire stores campfire transform, owner, and creation time; toProtoMap emits the payload shared by 1914, 1916, and 1016
type WorldCampFire struct {
	ID        uint32
	Owner     uint32
	Pos       map[string]any
	Rot       map[string]any
	ActionID  uint32
	PlaceTime int64
}

func (c *WorldCampFire) toProtoMap() map[string]any {
	return map[string]any{
		"id":        c.ID,
		"playerId":  c.Owner,
		"pos":       c.Pos,
		"rot":       c.Rot,
		"placeTime": c.PlaceTime,
		"actionId":  c.ActionID,
	}
}

// WorldMoonSpot 保存月影点实例数据，toProtoMap 产出 2744/2746/1016 所需结构
//
// WorldMoonSpot stores one moon spot instance; toProtoMap emits the payload shared by 2744, 2746, and 1016
type WorldMoonSpot struct {
	ID         uint32
	InstanceID uint32
	Owner      uint32
	Pos        map[string]any
	Rot        map[string]any
	CreateTime int64
}

func (s *WorldMoonSpot) toProtoMap() map[string]any {
	return map[string]any{
		"id":          s.ID,
		"instance_id": s.InstanceID,
		"pos":         s.Pos,
		"rot":         s.Rot,
		"create_time": s.CreateTime,
	}
}

// NewWorldInteractManager 创建空的大世界交互物状态机
//
// NewWorldInteractManager creates an empty world interaction state machine
func NewWorldInteractManager() *WorldInteractManager {
	return &WorldInteractManager{
		chairs:         make(map[SceneKey]map[chairSeatKey]uint32),
		vehicles:       make(map[SceneKey]map[vehicleSeatKey]uint32),
		campFires:      make(map[SceneKey]map[uint32]*WorldCampFire),
		moonSpots:      make(map[SceneKey]map[uint32]*WorldMoonSpot),
		weather:        make(map[SceneKey]int32),
		emotionMoons:   make(map[uint32]map[uint32]bool),
		nextCampFireID: 1,
		nextMoonSpotID: 1,
		nextInstanceID: 1,
		studiedActions: make(map[uint32]map[uint32]bool),
	}
}

// broadcastWorldNotice 将通知发给同频道全部会话，频道无人时回退发给 sess
//
// broadcastWorldNotice sends a notice to every session in the same channel and falls back to sess when the channel is empty
func (m *WorldInteractManager) broadcastWorldNotice(e *Engine, sess *netx.Session, msgID uint32, payload map[string]any) {
	sceneID, channelID := sess.Location()
	peers := e.scenes.Peers(sceneID, channelID, 0)
	if len(peers) == 0 {
		_ = sess.SendJSON(msgID, 0, payload)
		return
	}
	for _, peer := range peers {
		_ = peer.SendJSON(msgID, 0, payload)
	}
}

// chairSeatRelease 记录一次椅子座位释放的座位号与原占用者，供解锁后广播 1802 使用
//
// chairSeatRelease records a released chair seat and its previous holder for the 1802 notice sent after unlocking
type chairSeatRelease struct {
	Seat  chairSeatKey
	Owner uint32
}

// vehicleSeatRelease 记录一次载具座位释放的座位号与原占用者，供解锁后广播 2766 使用
//
// vehicleSeatRelease records a released vehicle seat and its previous holder for the 2766 notice sent after unlocking
type vehicleSeatRelease struct {
	Seat  vehicleSeatKey
	Owner uint32
}

// dropChairSeatsLocked 在持锁状态下删除符合条件的椅子座位并返回被删座位
// owner 非 0 时只删该玩家的座位，onlyChair 非 nil 时只删该椅子的座位，keep 命中的座位保留；频道桶清空后同时删掉频道键
//
// dropChairSeatsLocked removes matching chair seats while locked and returns what was removed
// A non-zero owner limits removal to that player, onlyChair limits it to one chair, and the seat named by keep is preserved; the channel key is dropped once the bucket empties
func (m *WorldInteractManager) dropChairSeatsLocked(key SceneKey, owner uint32, onlyChair *int64, keep *chairSeatKey) []chairSeatRelease {
	bucket := m.chairs[key]
	if bucket == nil {
		return nil
	}
	released := make([]chairSeatRelease, 0)
	for seat, holder := range bucket {
		if owner != 0 && holder != owner {
			continue
		}
		if onlyChair != nil && seat.ChairID != *onlyChair {
			continue
		}
		if keep != nil && seat == *keep {
			continue
		}
		delete(bucket, seat)
		released = append(released, chairSeatRelease{Seat: seat, Owner: holder})
	}
	if len(bucket) == 0 {
		delete(m.chairs, key)
	}
	sort.Slice(released, func(i, j int) bool {
		if released[i].Seat.ChairID != released[j].Seat.ChairID {
			return released[i].Seat.ChairID < released[j].Seat.ChairID
		}
		return released[i].Seat.SeatID < released[j].Seat.SeatID
	})
	return released
}

// dropVehicleSeatsLocked 在持锁状态下删除符合条件的载具座位并返回被删座位
// owner 非 0 时只删该玩家的座位，onlyVehicle 非 nil 时只删该载具的座位，keep 命中的座位保留；频道桶清空后同时删掉频道键
//
// dropVehicleSeatsLocked removes matching vehicle seats while locked and returns what was removed
// A non-zero owner limits removal to that player, onlyVehicle limits it to one vehicle, and the seat named by keep is preserved; the channel key is dropped once the bucket empties
func (m *WorldInteractManager) dropVehicleSeatsLocked(key SceneKey, owner uint32, onlyVehicle *uint32, keep *vehicleSeatKey) []vehicleSeatRelease {
	bucket := m.vehicles[key]
	if bucket == nil {
		return nil
	}
	released := make([]vehicleSeatRelease, 0)
	for seat, holder := range bucket {
		if owner != 0 && holder != owner {
			continue
		}
		if onlyVehicle != nil && seat.VehicleID != *onlyVehicle {
			continue
		}
		if keep != nil && seat == *keep {
			continue
		}
		delete(bucket, seat)
		released = append(released, vehicleSeatRelease{Seat: seat, Owner: holder})
	}
	if len(bucket) == 0 {
		delete(m.vehicles, key)
	}
	sort.Slice(released, func(i, j int) bool {
		if released[i].Seat.VehicleID != released[j].Seat.VehicleID {
			return released[i].Seat.VehicleID < released[j].Seat.VehicleID
		}
		return released[i].Seat.SeatID < released[j].Seat.SeatID
	})
	return released
}

// sendChairSeatState 向给定会话推送 1802 座位状态，packetID 固定为 0 表示服务端主动下发
// 调用方需先释放 m.mu，避免持锁做网络 I/O
//
// sendChairSeatState pushes a 1802 seat state to the given sessions with packetID 0 for a server-initiated notice
// Callers must release m.mu first so no network I/O happens under the lock
func (m *WorldInteractManager) sendChairSeatState(peers []*netx.Session, playerID uint32, seat chairSeatKey, isSit bool) {
	notice := map[string]any{
		"status":   "StatusCode_OK",
		"playerId": playerID,
		"chairId":  seat.ChairID,
		"seatId":   seat.SeatID,
		"isSit":    isSit,
	}
	for _, peer := range peers {
		if peer == nil {
			continue
		}
		_ = peer.SendJSON(1802, 0, notice)
	}
}

// sendVehicleSeatState 向给定会话推送 2766 载具座位状态，packetID 固定为 0 表示服务端主动下发
// 载具 ID 为 uint32，字段名与客户端 2766 期望保持一致
//
// sendVehicleSeatState pushes a 2766 vehicle seat state to the given sessions with packetID 0 for a server-initiated notice
// Vehicle IDs are uint32 and the field layout matches what the client expects from 2766
func (m *WorldInteractManager) sendVehicleSeatState(peers []*netx.Session, playerID uint32, seat vehicleSeatKey, isSit bool) {
	notice := map[string]any{
		"status":   "StatusCode_OK",
		"playerId": playerID,
		"chairId":  seat.VehicleID,
		"seatId":   seat.SeatID,
		"isSit":    isSit,
	}
	for _, peer := range peers {
		if peer == nil {
			continue
		}
		_ = peer.SendJSON(2766, 0, notice)
	}
}

// sendSitActionCancel 向同频道其他玩家推送 1970，通知观看端取消该玩家的交互动作姿态
// 载荷只使用 proto 已定义的 status/actionId/fromPlayerId/fromPlayerName，actionId 取 0 与既有 1970 取消包一致
//
// sendSitActionCancel pushes 1970 to other channel peers so viewers drop the player's interaction pose
// The payload only uses the status, actionId, fromPlayerId, and fromPlayerName fields defined by the proto, with actionId 0 matching the existing 1970 cancel notice
func (m *WorldInteractManager) sendSitActionCancel(peers []*netx.Session, pid uint32, name string) {
	if name == "" {
		name = fmt.Sprintf("Player_%d", pid)
	}
	notice := map[string]any{
		"status":         "StatusCode_OK",
		"actionId":       uint32(0),
		"fromPlayerId":   pid,
		"fromPlayerName": name,
	}
	for _, peer := range peers {
		if peer == nil {
			continue
		}
		_ = peer.SendJSON(1970, 0, notice)
	}
}

// HandleSitChair 处理 1801 SceneSitChairReq 并回 1802，座位被他人占用时返回 StatusCode_ChairSeatTaken
// 同一频道内一个玩家只保留一处座位，坐下成功时先释放旧椅子与旧载具座位，再向同频道其他玩家广播 1802 isSit=true
// 失败包携带 isSit=false 且不改动已有占用，同时向其他玩家广播 1970 取消该玩家的交互动作姿态
// 起身按 chairId 清理该玩家在这把椅子上的全部座位，回包与广播都使用真正释放的 seatId
//
// HandleSitChair handles 1801 SceneSitChairReq and replies 1802, returning StatusCode_ChairSeatTaken when another player holds the seat
// A player keeps a single seat per channel, so a successful sit first releases the old chair seat and any vehicle seat, then broadcasts 1802 with isSit=true to the other channel peers
// A failure replies with isSit=false without touching existing occupancy and broadcasts 1970 so viewers drop the player's interaction pose
// Stand-up clears every seat this player holds on the chair and both the reply and the notice carry the seat IDs that were actually released
func (m *WorldInteractManager) HandleSitChair(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, name := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	chairID := readInt64Field(req, "chairId")
	seatID := int32(readInt64Field(req, "seatId"))
	isSit, _ := req["isSit"].(bool)
	sceneID, channelID := sess.Location()
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	seat := chairSeatKey{ChairID: chairID, SeatID: seatID}
	status := "StatusCode_OK"
	// 需要广播的座位变更都在持锁期间收集，网络发送统一放到解锁之后
	//
	// Seat changes to broadcast are collected while locked, and every network send happens after unlocking
	chairChanges := make([]chairSeatRelease, 0)
	vehicleChanges := make([]vehicleSeatRelease, 0)

	m.mu.Lock()
	bucket := m.chairs[key]
	if isSit {
		if bucket == nil {
			bucket = make(map[chairSeatKey]uint32)
			m.chairs[key] = bucket
		}
		if owner := bucket[seat]; owner != 0 && owner != pid {
			status = "StatusCode_ChairSeatTaken"
		} else {
			chairChanges = m.dropChairSeatsLocked(key, pid, nil, &seat)
			vehicleChanges = m.dropVehicleSeatsLocked(key, pid, nil, nil)
			bucket = m.chairs[key]
			if bucket == nil {
				bucket = make(map[chairSeatKey]uint32)
				m.chairs[key] = bucket
			}
			bucket[seat] = pid
		}
	} else {
		// 起身允许客户端 seatId 与实际占用不一致，按 chairId 清理该玩家在这把椅子上的全部座位
		//
		// Stand-up tolerates a mismatched seatId and clears every seat this player holds on that chair
		chairChanges = m.dropChairSeatsLocked(key, pid, &chairID, nil)
	}
	m.mu.Unlock()

	peers := e.scenes.Peers(sceneID, channelID, sess.ID())
	if status != "StatusCode_OK" {
		_ = sess.SendJSON(1802, pkt.Head.PacketID, map[string]any{
			"status":   status,
			"playerId": pid,
			"chairId":  chairID,
			"seatId":   seatID,
			"isSit":    false,
		})
		m.sendSitActionCancel(peers, pid, name)
		return
	}
	rspSeatID := seatID
	if !isSit && len(chairChanges) > 0 {
		rspSeatID = chairChanges[0].Seat.SeatID
	}
	_ = sess.SendJSON(1802, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"playerId": pid,
		"chairId":  chairID,
		"seatId":   rspSeatID,
		"isSit":    isSit,
	})
	for _, rel := range chairChanges {
		m.sendChairSeatState(peers, rel.Owner, rel.Seat, false)
	}
	for _, rel := range vehicleChanges {
		m.sendVehicleSeatState(peers, rel.Owner, rel.Seat, false)
	}
	if isSit {
		m.sendChairSeatState(peers, pid, seat, true)
	}
}

// HandleSitVehicle 处理 2765 SceneSitVehicleReq 并回 2766，座位被他人占用时返回 StatusCode_ChairSeatTaken
// 载具 ID 为 uint32，与椅子的 int64 编码分开存储，两者在频道内共用同一份唯一性约束
// 坐下成功与起身都向同频道其他玩家广播 2766，换载具或换到椅子上时先释放旧载具座位并广播 2766 isSit=false
//
// HandleSitVehicle handles 2765 SceneSitVehicleReq and replies 2766, returning StatusCode_ChairSeatTaken when another player holds the seat
// Vehicle IDs are uint32 and stored separately from the int64 chair encoding, while both share the same per-channel uniqueness rule
// Sitting and standing both broadcast 2766 to the other channel peers, and switching vehicles or chairs releases the old vehicle seat with a 2766 isSit=false notice
func (m *WorldInteractManager) HandleSitVehicle(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	vehicleID := readUint32Field(req, "chairId")
	seatID := int32(readInt64Field(req, "seatId"))
	isSit, _ := req["isSit"].(bool)
	sceneID, channelID := sess.Location()
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	seat := vehicleSeatKey{VehicleID: vehicleID, SeatID: seatID}
	status := "StatusCode_OK"
	vehicleChanges := make([]vehicleSeatRelease, 0)
	chairChanges := make([]chairSeatRelease, 0)

	m.mu.Lock()
	bucket := m.vehicles[key]
	if isSit {
		if bucket == nil {
			bucket = make(map[vehicleSeatKey]uint32)
			m.vehicles[key] = bucket
		}
		if owner := bucket[seat]; owner != 0 && owner != pid {
			status = "StatusCode_ChairSeatTaken"
		} else {
			vehicleChanges = m.dropVehicleSeatsLocked(key, pid, nil, &seat)
			chairChanges = m.dropChairSeatsLocked(key, pid, nil, nil)
			bucket = m.vehicles[key]
			if bucket == nil {
				bucket = make(map[vehicleSeatKey]uint32)
				m.vehicles[key] = bucket
			}
			bucket[seat] = pid
		}
	} else {
		// 起身允许客户端 seatId 与实际占用不一致，按载具 ID 清理该玩家在这台载具上的全部座位
		//
		// Stand-up tolerates a mismatched seatId and clears every seat this player holds on that vehicle
		vehicleChanges = m.dropVehicleSeatsLocked(key, pid, &vehicleID, nil)
	}
	m.mu.Unlock()

	rspSeatID := seatID
	if !isSit && len(vehicleChanges) > 0 {
		rspSeatID = vehicleChanges[0].Seat.SeatID
	}
	_ = sess.SendJSON(2766, pkt.Head.PacketID, map[string]any{
		"status":   status,
		"playerId": pid,
		"chairId":  vehicleID,
		"seatId":   rspSeatID,
		"isSit":    status == "StatusCode_OK" && isSit,
	})
	if status != "StatusCode_OK" {
		return
	}
	peers := e.scenes.Peers(sceneID, channelID, sess.ID())
	for _, rel := range vehicleChanges {
		m.sendVehicleSeatState(peers, rel.Owner, rel.Seat, false)
	}
	for _, rel := range chairChanges {
		m.sendChairSeatState(peers, rel.Owner, rel.Seat, false)
	}
	if isSit {
		m.sendVehicleSeatState(peers, pid, seat, true)
	}
}

// HandlePlaceCampFire 处理 1913 PlaceCampFireReq 并回 1914，成功后广播 1916 PlaceCampFireNotice
// 与同频道现有篝火水平距离平方小于 40000 时返回 StatusCode_CAMP_FIRE_TOO_CLOSE
//
// HandlePlaceCampFire handles 1913 PlaceCampFireReq, replies 1914, and broadcasts 1916 PlaceCampFireNotice on success
// It returns StatusCode_CAMP_FIRE_TOO_CLOSE when the horizontal squared distance to an existing campfire in the channel is below 40000
func (m *WorldInteractManager) HandlePlaceCampFire(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	pos, _ := req["pos"].(map[string]any)
	rot, _ := req["rot"].(map[string]any)
	actionID := readUint32Field(req, "actionId")
	sceneID, channelID := sess.Location()
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}

	m.mu.Lock()
	bucket := m.campFires[key]
	if m.tooCloseLocked(bucket, pos) {
		m.mu.Unlock()
		_ = sess.SendJSON(1914, pkt.Head.PacketID, map[string]any{"status": "StatusCode_CAMP_FIRE_TOO_CLOSE"})
		return
	}
	if bucket == nil {
		bucket = make(map[uint32]*WorldCampFire)
		m.campFires[key] = bucket
	}
	cf := &WorldCampFire{
		ID:        m.nextCampFireID,
		Owner:     pid,
		Pos:       pos,
		Rot:       rot,
		ActionID:  actionID,
		PlaceTime: time.Now().Unix(),
	}
	m.nextCampFireID++
	bucket[cf.ID] = cf
	m.mu.Unlock()

	_ = sess.SendJSON(1914, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"campFire": cf.toProtoMap(),
	})
	m.broadcastWorldNotice(e, sess, 1916, map[string]any{
		"status":    "StatusCode_OK",
		"campFires": []map[string]any{cf.toProtoMap()},
	})
}

// tooCloseLocked 在持锁状态下检查新篝火与同频道现存篝火的水平距离平方
// 坐标按 1/100 米定点，40000 即 2 米的平方，缺少有效坐标时不拦截
//
// tooCloseLocked checks a new campfire's horizontal squared distance against existing campfires in the channel while locked
// Coordinates use 1/100-metre fixed point, so 40000 is the square of 2 metres; missing coordinates are not rejected
func (m *WorldInteractManager) tooCloseLocked(bucket map[uint32]*WorldCampFire, pos map[string]any) bool {
	if pos == nil {
		return false
	}
	x := readInt64Field(pos, "x")
	z := readInt64Field(pos, "z")
	for _, cf := range bucket {
		if cf == nil || cf.Pos == nil {
			continue
		}
		dx := readInt64Field(cf.Pos, "x") - x
		dz := readInt64Field(cf.Pos, "z") - z
		if dx*dx+dz*dz < 40000 {
			return true
		}
	}
	return false
}

// HandleRemoveCampFire 处理 1923 RemoveCampFireReq 并回 1924，成功后广播 1926 RemoveCampFireNotice
// 仅篝火归属者可以移除该篝火
//
// HandleRemoveCampFire handles 1923 RemoveCampFireReq, replies 1924, and broadcasts 1926 RemoveCampFireNotice on success
// Only the campfire owner may remove the campfire
func (m *WorldInteractManager) HandleRemoveCampFire(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	fireID := readUint32Field(req, "campFireId")
	sceneID, channelID := sess.Location()
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}

	m.mu.Lock()
	cf := m.campFires[key][fireID]
	if cf == nil || cf.Owner != pid {
		m.mu.Unlock()
		_ = sess.SendJSON(1924, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FURNITURE_NOT_EXIST"})
		return
	}
	delete(m.campFires[key], fireID)
	if len(m.campFires[key]) == 0 {
		delete(m.campFires, key)
	}
	m.mu.Unlock()

	_ = sess.SendJSON(1924, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	m.broadcastWorldNotice(e, sess, 1926, map[string]any{
		"status":     "StatusCode_OK",
		"campFireId": []uint32{fireID},
	})
}

// readMoonSpotOperate 解析 2743.operate 枚举，protojson 会将其编码为 OperateType_Place 等名称字符串
// 同时兼容客户端直接使用数字 1/2/3 的请求，未知名称按 Invalid 返回
//
// readMoonSpotOperate parses the 2743.operate enum, which protojson encodes as names such as OperateType_Place
// It also accepts numeric 1/2/3 requests and maps unknown names to Invalid
func readMoonSpotOperate(v any) uint32 {
	if n := readUint32Field(map[string]any{"v": v}, "v"); n != 0 {
		return n
	}
	name, _ := v.(string)
	switch name {
	case "OperateType_Place":
		return 1
	case "OperateType_Remove":
		return 2
	case "OperateType_Move":
		return 3
	default:
		return 0
	}
}

// HandlePlaceMoonSpot 处理 2743 PlaceMoonSpotReq 并回 2744，按 Place/Remove/Move 更新月影点表后广播 2746 并推空载荷 2580
// 2580 是失效信号，真实点位数据由 1016.moonSpots 提供，因此不在 2580 中携带数据
//
// HandlePlaceMoonSpot handles 2743 PlaceMoonSpotReq, replies 2744, updates moon spots for Place/Remove/Move, broadcasts 2746, and pushes an empty 2580
// 2580 is an invalidation signal and real spot data lives in 1016.moonSpots, so no payload is attached to 2580
func (m *WorldInteractManager) HandlePlaceMoonSpot(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	operate := readMoonSpotOperate(req["operate"])
	data, _ := req["data"].(map[string]any)
	sceneID, channelID := sess.Location()
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	status := "StatusCode_OK"
	operateName := "OperateType_Place"
	var noticeData map[string]any

	m.mu.Lock()
	bucket := m.moonSpots[key]
	switch operate {
	case 1:
		if bucket == nil {
			bucket = make(map[uint32]*WorldMoonSpot)
			m.moonSpots[key] = bucket
		}
		if len(bucket) >= 30 {
			status = "StatusCode_FurnitureNumLimit"
			break
		}
		pos, _ := data["pos"].(map[string]any)
		rot, _ := data["rot"].(map[string]any)
		spot := &WorldMoonSpot{
			ID:         m.nextMoonSpotID,
			InstanceID: m.nextInstanceID,
			Owner:      pid,
			Pos:        pos,
			Rot:        rot,
			CreateTime: time.Now().Unix(),
		}
		m.nextMoonSpotID++
		m.nextInstanceID++
		bucket[spot.InstanceID] = spot
		noticeData = spot.toProtoMap()
	case 2:
		instanceID := readUint32Field(data, "instance_id")
		if spot := bucket[instanceID]; spot != nil {
			noticeData = spot.toProtoMap()
			delete(bucket, instanceID)
		}
		operateName = "OperateType_Remove"
	case 3:
		instanceID := readUint32Field(data, "instance_id")
		if spot := bucket[instanceID]; spot != nil && spot.Owner == pid {
			if p, ok := data["pos"].(map[string]any); ok {
				spot.Pos = p
			}
			noticeData = spot.toProtoMap()
		} else {
			status = "StatusCode_FURNITURE_NOT_EXIST"
		}
		operateName = "OperateType_Move"
	default:
		status = "StatusCode_BAD_REQ"
		operateName = "OperateType_Invalid"
	}
	if bucket != nil && len(bucket) == 0 {
		delete(m.moonSpots, key)
	}
	m.mu.Unlock()

	_ = sess.SendJSON(2744, pkt.Head.PacketID, map[string]any{"status": status})
	if status != "StatusCode_OK" {
		return
	}
	m.broadcastWorldNotice(e, sess, 2746, map[string]any{
		"status":    "StatusCode_OK",
		"operate":   operateName,
		"data":      noticeData,
		"player_id": pid,
	})
	m.broadcastWorldNotice(e, sess, 2580, map[string]any{"status": "StatusCode_OK"})
}

// HandleEmotionMoonInteract 处理 2581 EmotionMoonInteractReq 并回 2582，重复交互返回 StatusCode_ALREADY_COLLECTED
// 描述符中 2582.info 为单个 EmotionMoonInfo，因此首次交互返回该月亮的 interacted=true，场景全量态由 1016 与 2578 提供
//
// HandleEmotionMoonInteract handles 2581 EmotionMoonInteractReq and replies 2582, returning StatusCode_ALREADY_COLLECTED on duplicate interaction
// The descriptor defines 2582.info as a single EmotionMoonInfo, so the first interaction returns that moon with interacted=true; full scene state lives in 1016 and 2578
func (m *WorldInteractManager) HandleEmotionMoonInteract(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	moonID := readUint32Field(req, "emotionMoonId")

	m.mu.Lock()
	byMoon := m.emotionMoons[pid]
	if byMoon == nil {
		byMoon = make(map[uint32]bool)
		m.emotionMoons[pid] = byMoon
	}
	if byMoon[moonID] {
		m.mu.Unlock()
		_ = sess.SendJSON(2582, pkt.Head.PacketID, map[string]any{"status": "StatusCode_ALREADY_COLLECTED"})
		return
	}
	byMoon[moonID] = true
	m.mu.Unlock()

	_ = sess.SendJSON(2582, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"info":   map[string]any{"moonId": moonID, "interacted": true},
	})
}

// HandleActionStudy 处理 2209 ActionStudyReq 并回 2210，解锁动作后广播 2212 ActionStudyNotice
// 已解锁的动作返回 StatusCode_HasUnlocked，不重复广播
//
// HandleActionStudy handles 2209 ActionStudyReq and replies 2210, broadcasting 2212 ActionStudyNotice after a new unlock
// An already-unlocked action returns StatusCode_HasUnlocked without another broadcast
func (m *WorldInteractManager) HandleActionStudy(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, name := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	targetPID := readUint32Field(req, "playerId")
	actionID := readUint32Field(req, "actionId")
	if targetPID == 0 {
		targetPID = pid
	}
	status := "StatusCode_OK"

	m.mu.Lock()
	byPlayer := m.studiedActions[targetPID]
	if byPlayer == nil {
		byPlayer = make(map[uint32]bool)
		m.studiedActions[targetPID] = byPlayer
	}
	if byPlayer[actionID] {
		status = "StatusCode_HasUnlocked"
	} else {
		byPlayer[actionID] = true
	}
	m.mu.Unlock()

	_ = sess.SendJSON(2210, pkt.Head.PacketID, map[string]any{"status": status})
	if status != "StatusCode_OK" {
		return
	}
	m.broadcastWorldNotice(e, sess, 2212, map[string]any{
		"status":   "StatusCode_OK",
		"playerId": targetPID,
		"name":     name,
		"actionId": actionID,
	})
}

// SetWeather 更新指定频道的天气并广播 1918 SceneWeatherChangeNotice
// w 取 0 表示 WeatherType_SUNNY，取 1 表示 WeatherType_RAINY，其它值按晴天处理
//
// SetWeather updates the channel weather and broadcasts 1918 SceneWeatherChangeNotice
// w=0 means WeatherType_SUNNY and w=1 means WeatherType_RAINY; other values fall back to sunny
func (m *WorldInteractManager) SetWeather(e *Engine, sceneID, channelID uint32, w int32) {
	if w != 0 && w != 1 {
		w = 0
	}
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	m.mu.Lock()
	m.weather[key] = w
	m.mu.Unlock()

	weatherName := "WeatherType_SUNNY"
	if w == 1 {
		weatherName = "WeatherType_RAINY"
	}
	notice := map[string]any{
		"status":      "StatusCode_OK",
		"weatherType": weatherName,
	}
	for _, peer := range e.scenes.Peers(sceneID, channelID, 0) {
		_ = peer.SendJSON(1918, 0, notice)
	}
}

// ReleasePlayer 清理玩家占用的椅子与载具座位并移除其篝火，同时向同频道广播 1802、2766 与 1926
// 座位广播逐条携带 isSit=false 与真正释放的 seatId，只有确实存在占用时才发送，全部发送都在释放 m.mu 之后进行
// 仅清理指定频道内属于 pid 的状态，换频道或断线时都可直接调用
//
// ReleasePlayer clears seats held by the player and removes their campfires, broadcasting 1802, 2766, and 1926 to the channel
// Each seat notice carries isSit=false with the seat ID that was actually released, notices are sent only when something was occupied, and every send happens after m.mu is released
// It only touches state in the target channel and can be called on channel switch or disconnect
func (m *WorldInteractManager) ReleasePlayer(e *Engine, sceneID, channelID, pid uint32) {
	if pid == 0 {
		return
	}
	// 离开频道时一并清理该玩家在本频道花园里临时摆放的家具
	// Leaving the channel also clears the furniture this player placed temporarily in the channel's garden
	e.cleanupVisitorFurnitureOnLeave(sceneID, channelID, pid)
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	removed := make([]uint32, 0)

	m.mu.Lock()
	releasedChairs := m.dropChairSeatsLocked(key, pid, nil, nil)
	releasedVehicles := m.dropVehicleSeatsLocked(key, pid, nil, nil)
	for id, cf := range m.campFires[key] {
		if cf != nil && cf.Owner == pid {
			delete(m.campFires[key], id)
			removed = append(removed, id)
		}
	}
	if bucket := m.campFires[key]; len(bucket) == 0 {
		delete(m.campFires, key)
	}
	m.mu.Unlock()

	if len(releasedChairs) == 0 && len(releasedVehicles) == 0 && len(removed) == 0 {
		return
	}
	peers := e.scenes.Peers(sceneID, channelID, 0)
	for _, rel := range releasedChairs {
		m.sendChairSeatState(peers, rel.Owner, rel.Seat, false)
	}
	for _, rel := range releasedVehicles {
		m.sendVehicleSeatState(peers, rel.Owner, rel.Seat, false)
	}
	if len(removed) == 0 {
		return
	}
	sort.Slice(removed, func(i, j int) bool { return removed[i] < removed[j] })
	notice := map[string]any{
		"status":     "StatusCode_OK",
		"campFireId": removed,
	}
	for _, peer := range peers {
		_ = peer.SendJSON(1926, 0, notice)
	}
}

// ReleaseChairByID 清理指定椅子上的全部座位并向同频道玩家广播 1802 isSit=false，供家具移除 1683 调用
// channelID 按 uint64 传入，超出 uint32 范围时没有频道可以匹配，直接返回且不发送任何广播
//
// ReleaseChairByID clears every seat on the given chair and broadcasts 1802 with isSit=false to the channel, serving furniture removal 1683
// channelID is passed as uint64; a value outside the uint32 range cannot match any channel, so the call returns without broadcasting
func (m *WorldInteractManager) ReleaseChairByID(e *Engine, sceneID uint32, channelID uint64, chairID int64) {
	if channelID > math.MaxUint32 {
		return
	}
	ch := uint32(channelID)
	key := SceneKey{SceneID: sceneID, ChannelID: ch}

	m.mu.Lock()
	released := m.dropChairSeatsLocked(key, 0, &chairID, nil)
	m.mu.Unlock()
	if len(released) == 0 {
		return
	}
	peers := e.scenes.Peers(sceneID, ch, 0)
	for _, rel := range released {
		m.sendChairSeatState(peers, rel.Owner, rel.Seat, false)
	}
}

// resolveGardenOwnerPID 解析 1016 花园数据的房主 UID，供 sceneGardenData 与 placedCharacters/roomDecorList 共用
// 好友花园广场以 channelID 作为房主 UID，创角引导场景 100 在频道无房主时回退到查看者自身，公共频道返回 0
//
// resolveGardenOwnerPID resolves the garden owner UID shared by 1016 sceneGardenData, placedCharacters, and roomDecorList
// A friend's garden plaza uses channelID as the owner UID, guide scene 100 falls back to the viewer when no owner is found, and public channels return 0
func (m *WorldInteractManager) resolveGardenOwnerPID(e *Engine, viewerPID, sceneID, channelID uint32) uint32 {
	if e.store == nil {
		return 0
	}
	if channelID != 0 {
		if prof, err := e.store.GetPlayer(context.Background(), channelID); err == nil && prof != nil {
			return prof.PlayerID
		}
	}
	if sceneID == 100 && viewerPID != 0 {
		if prof, err := e.store.GetPlayer(context.Background(), viewerPID); err == nil && prof != nil {
			return prof.PlayerID
		}
	}
	return 0
}

// findChannelFurnitureItem 在会话所属频道对应的花园里按实例号查找已摆放家具
// 他人频道读频道房主的花园，公共频道先按操作者回退再遍历同频道玩家的花园，因此房主、访客与公共频道玩家摆放的乐器都能被解析
// 同一实例号在单个花园内唯一，查不到时返回 nil，调用方会把实例号当作物品号处理
//
// findChannelFurnitureItem finds a placed furniture instance in the garden tied to the session channel
// Another player's channel reads the channel owner's garden, while a public channel falls back to the operator and then scans every channel peer, so instruments placed by the owner, visitors, and public channel players are all resolvable
// An instance ID is unique inside one garden, and a miss returns nil so the caller treats the instance ID as the item ID
func (m *WorldInteractManager) findChannelFurnitureItem(e *Engine, sess *netx.Session, operatorPID uint32, instID int64) *GardenFurnitureItem {
	if e == nil || sess == nil || instID <= 0 {
		return nil
	}
	lookup := func(pid uint32) *GardenFurnitureItem {
		if pid == 0 {
			return nil
		}
		for _, f := range e.loadGarden(pid).Furniture {
			if f.FurnitureID == instID {
				item := f
				return &item
			}
		}
		return nil
	}
	ownerPID := e.gardenOwnerForSession(sess, operatorPID)
	if found := lookup(ownerPID); found != nil {
		return found
	}
	sceneID, channelID := sess.Location()
	for _, peer := range e.scenes.Peers(sceneID, channelID, 0) {
		if peer == nil {
			continue
		}
		peerPID, _ := peer.PlayerInfo()
		if peerPID == 0 || peerPID == ownerPID {
			continue
		}
		if found := lookup(peerPID); found != nil {
			return found
		}
	}
	return nil
}

// buildSceneGardenData 按频道主人 UID 组装 1016.sceneGardenData
// 进入好友花园广场时 channelID 即主人 UID，公共频道或无对应玩家时返回空对象
//
// buildSceneGardenData assembles 1016.sceneGardenData from the channel owner UID
// When entering a friend's garden plaza the channelID is the owner UID, and public channels or unknown owners yield an empty object
func (m *WorldInteractManager) buildSceneGardenData(e *Engine, viewerPID, sceneID, channelID uint32, playerCount int) map[string]any {
	ownerPID := m.resolveGardenOwnerPID(e, viewerPID, sceneID, channelID)
	if ownerPID == 0 {
		return map[string]any{}
	}
	var owner *store.PlayerProfile
	if prof, err := e.store.GetPlayer(context.Background(), ownerPID); err == nil && prof != nil {
		owner = prof
	}
	if owner == nil {
		return map[string]any{}
	}

	garden := e.loadGarden(owner.PlayerID)
	furnitureMap := make(map[string]any, len(garden.Furniture))
	furniturePlayerMap := make(map[string]uint32, len(garden.Furniture))
	otherFurnitureMap := make(map[string]any)
	for _, f := range garden.Furniture {
		key := strconv.FormatInt(f.FurnitureID, 10)
		placerPID := gardenPlacerPID(f, owner.PlayerID)
		furniturePlayerMap[key] = placerPID
		// 1016 按摆放者拆分：房主的家具进入 f1，访客临时摆放的家具进入 f7
		// 1016 splits furniture by placer: owner-placed items go into f1 and visitor-placed items go into f7
		if placerPID != owner.PlayerID {
			otherFurnitureMap[key] = map[string]any{
				"playerId":      placerPID,
				"furnitureInfo": f.toProtoMap(),
			}
			continue
		}
		entry := map[string]any{
			"furnitureId":     strconv.FormatInt(f.FurnitureID, 10),
			"furnitureItemId": f.FurnitureItemID,
			"layerNum":        f.LayerNum,
		}
		if f.Pos != nil {
			entry["pos"] = f.Pos
		}
		if f.Rot != nil {
			entry["rotation"] = f.Rot
		}
		furnitureMap[key] = entry
	}
	// 手持实例按所属玩家下发，主人与频道内在线玩家的手持状态都要带 playerId
	// map 的键是目标花园分配的实例号，只在同一个花园内唯一；不同花园可以复用相同编号，身份以 playerId 与 furnitureInfo 为准
	//
	// Handheld instances are grouped by owner, and both the garden owner and online channel peers carry their playerId
	// The map key is an ID allocated by the target garden and is unique only within that garden; different gardens may reuse IDs, so identity comes from playerId and furnitureInfo
	handingMap := make(map[string]any)
	seenHandingPID := make(map[uint32]bool)
	addHanding := func(pid uint32) {
		if pid == 0 || seenHandingPID[pid] {
			return
		}
		seenHandingPID[pid] = true
		for _, f := range e.loadGarden(pid).Handing {
			handingMap[strconv.FormatInt(f.FurnitureID, 10)] = map[string]any{
				"playerId":      pid,
				"furnitureInfo": f.toProtoMap(),
			}
		}
	}
	addHanding(owner.PlayerID)
	for _, peer := range e.scenes.Peers(sceneID, channelID, 0) {
		peerPID, _ := peer.PlayerInfo()
		addHanding(peerPID)
	}
	leftLikeNum := e.GardenLeftLikeNumFor(viewerPID)
	return map[string]any{
		"gardenFurnitureInfoMap":        furnitureMap,
		"furniturePlayerMap":            furniturePlayerMap,
		"otherPlayerFurnitureInfoMap":   otherFurnitureMap,
		"playerHandingFurnitureInfoMap": handingMap,
		"likesNum":                      garden.LikeNums,
		"accessPlayerNum":               int64(playerCount),
		"leftLikeNum":                   leftLikeNum,
		"gardenName":                    owner.PlayerName,
		"furnitureCurrentPointNum":      uint32(len(garden.Furniture)),
	}
}

// serverSceneTimeZone 与 1004.server_time_zone 的 28800 秒保持一致
// 客户端把 tod_time 解释为服务器时区的当日秒数，必须先切到该时区再读取时分秒
//
// serverSceneTimeZone matches the 28800-second server_time_zone carried by 1004
// Clients interpret tod_time as seconds since midnight in the server zone, so the clock must be converted before reading hours
var serverSceneTimeZone = time.FixedZone("UTC+8", 8*60*60)

// sceneTimeOfDaySeconds 返回指定时刻在服务器时区的当日秒数
// 使用本地钟面时间而不是 Unix 取模，避免 UTC 跨日时把日界线前后八小时算成前一天
//
// sceneTimeOfDaySeconds returns the seconds since midnight at the given instant in the server zone
// It reads the wall clock instead of a Unix modulo so the eight hours around the UTC day boundary stay on the correct server day
func sceneTimeOfDaySeconds(now time.Time) uint32 {
	local := now.In(serverSceneTimeZone)
	return uint32(local.Hour()*3600 + local.Minute()*60 + local.Second())
}

// BuildSceneDataSnapshot 组装完整 1016 SceneData 载荷
// 必填与常用字段全部填充，大世界与箱庭探索场景额外带区域、挑战、谜题、旗标与副本快照，重进时据此恢复进度
//
// BuildSceneDataSnapshot assembles the full 1016 SceneData payload
// All required and commonly used fields are filled; overworld and pocket-world exploration scenes additionally carry area, challenge, riddle, flag, and dungeon snapshots so progress is restored on re-entry
func (m *WorldInteractManager) BuildSceneDataSnapshot(e *Engine, sess *netx.Session, sceneID, channelID uint32, players []map[string]any, beacons []map[string]any) map[string]any {
	pid, _ := sess.PlayerInfo()
	if players == nil {
		players = []map[string]any{}
	}
	if beacons == nil {
		beacons = []map[string]any{}
	}
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	weatherName := "WeatherType_SUNNY"

	m.mu.RLock()
	weather := m.weather[key]
	if weather == 1 {
		weatherName = "WeatherType_RAINY"
	}
	chairs := make([]map[string]any, 0)
	for seat, owner := range m.chairs[key] {
		chairs = append(chairs, map[string]any{
			"chairId":  seat.ChairID,
			"seatId":   seat.SeatID,
			"playerId": owner,
		})
	}
	// seatInfo 在 descriptor 中是 map<int32,uint32>，protojson 只接受座位号十进制字符串作为键的 JSON 对象
	// 同一载具的多个座位先聚合成一张映射再输出，避免每个座位重复生成一条 VehicleInfo
	// seatInfo is a map<int32,uint32> in the descriptor, so protojson only accepts a JSON object keyed by decimal seat numbers
	// Seats of one vehicle are merged into a single map before emission instead of one VehicleInfo per seat
	vehicles := make([]map[string]any, 0, len(m.vehicles[key]))
	seatsByVehicle := make(map[uint32]map[string]uint32)
	for seat, owner := range m.vehicles[key] {
		if seatsByVehicle[seat.VehicleID] == nil {
			seatsByVehicle[seat.VehicleID] = make(map[string]uint32)
		}
		seatsByVehicle[seat.VehicleID][strconv.FormatInt(int64(seat.SeatID), 10)] = owner
	}
	for vehicleID, seats := range seatsByVehicle {
		vehicles = append(vehicles, map[string]any{
			"chairId":  vehicleID,
			"seatInfo": seats,
		})
	}
	campFires := make([]map[string]any, 0, len(m.campFires[key]))
	for _, cf := range m.campFires[key] {
		if cf != nil {
			campFires = append(campFires, cf.toProtoMap())
		}
	}
	moonSpots := make([]map[string]any, 0, len(m.moonSpots[key]))
	for _, spot := range m.moonSpots[key] {
		if spot != nil {
			moonSpots = append(moonSpots, spot.toProtoMap())
		}
	}
	m.mu.RUnlock()

	collections := m.buildSceneCollectionsSnapshot(e, pid, sceneID)
	// 1016 采集上限按当前场景的 GatherRuleID 与工具类型配置生成，未加载配置时回退到内置默认规则
	// The 1016 gather limits follow the scene's GatherRuleID and configured tool types, falling back to bundled defaults when config is absent
	gatherLimits := e.sceneGatherLimits(sceneID)
	// placedCharacters 与 roomDecorList 同属场景快照，和 sceneGardenData 一样按房主读取
	// 访问他人家园时若读查看者自身状态会展示错误摆放，因此统一使用解析出的房主 UID
	// 入驻角色同时下发完整 outfitPreset 与坐席，避免进场快照只显示光头
	// placedCharacters and roomDecorList belong to the same scene snapshot as sceneGardenData and are read from the owner
	// Reading the viewer's own state while visiting another home would show the wrong decorations, so the resolved owner UID is used consistently
	// Each placed character carries a full outfitPreset and seat so the snapshot does not show a bare head
	placedCharacters := make([]map[string]any, 0)
	roomDecorList := make([]map[string]any, 0)
	gardenOwnerPID := m.resolveGardenOwnerPID(e, pid, sceneID, channelID)
	if gst := e.loadGarden(gardenOwnerPID); len(gst.PlacedChars) > 0 || len(gst.RoomDecors) > 0 {
		placedCharacters = e.buildGardenPlacedCharactersProto(gardenOwnerPID, gst)
		roomDecorList = append(roomDecorList, gst.RoomDecors...)
	}

	data := map[string]any{
		"sceneId":          sceneID,
		"channelId":        channelID,
		"channel_label":    channelID,
		"players":          players,
		"tod_time":         sceneTimeOfDaySeconds(time.Now()),
		"weatherType":      weatherName,
		"collections":      collections,
		"gatherLimits":     gatherLimits,
		"sceneGardenData":  m.buildSceneGardenData(e, pid, sceneID, channelID, len(players)),
		"chairInfoList":    chairs,
		"vehicleInfoList":  vehicles,
		"campFires":        campFires,
		"moonSpots":        moonSpots,
		"m_p_beacons":      beacons,
		"placedCharacters": placedCharacters,
		"roomDecorList":    roomDecorList,
	}
	if isWorldCombatSnapshotScene(e, sceneID) {
		data["areas"] = m.buildWorldAreaSnapshot(e, pid, sceneID)
		challenges, riddles, flags, flagIDs := m.buildWorldCombatSnapshot(e, pid, sceneID)
		data["challenges"] = challenges
		data["riddles"] = riddles
		data["flags"] = flags
		data["flagIds"] = flagIDs
		data["treasureBoxes"] = m.buildSceneTreasureBoxSnapshot(e, pid, sceneID)
		data["dungeons"] = m.buildWorldDungeonSnapshot(e, pid)
	}
	return data
}

// isWorldCombatSnapshotScene 判断场景是否下发 1016 探索进度字段
// Scene.Scene 的 NewSceneType 为 1 的大世界与为 3 的箱庭探索场景共用挑战、谜题、旗标与副本进度，雪花球等箱庭重进时也要带这些字段
// 配置表未加载时按内置场景编号兜底，避免空表测试与启动早期丢掉 1..5 和 1001..1003 的状态
//
// isWorldCombatSnapshotScene reports whether a scene carries the 1016 exploration progress fields
// Overworld scenes with NewSceneType 1 and pocket-world exploration scenes with NewSceneType 3 share challenge, riddle, flag, and dungeon progress, so re-entering scenes such as the snow-globe scene also carries these fields
// When the config table is unavailable, built-in scene IDs keep the fallback so tests with empty tables and early startup still restore 1..5 and 1001..1003 state
func isWorldCombatSnapshotScene(e *Engine, sceneID uint32) bool {
	if sceneID >= 1 && sceneID <= 6 || sceneID == 100 || sceneID >= 1000 && sceneID <= 1003 {
		return true
	}
	if e != nil && e.tables != nil {
		if scene, ok := e.tables.Scenes[sceneID]; ok {
			return scene.SceneType == 1 || scene.SceneType == 3
		}
	}
	return false
}

// sceneSeedConfig 保存按 sceneId 预扫描的场景只读种子：区域 ID 与收集物 ID 到分类的映射
//
// sceneSeedConfig holds read-only seeds pre-scanned per scene ID: area IDs and a map from collectible ID to category
type sceneSeedConfig struct {
	areas       []uint32
	collections map[uint32]uint32
}

// sceneSeedKey 用表实例与场景 ID 作为缓存键，测试里替换静态表时不会拿到别的表的种子
//
// sceneSeedKey keys the cache by table instance and scene ID so replacing static tables in tests cannot reuse another table's seeds
type sceneSeedKey struct {
	tables  *gamedata.Tables
	sceneID uint32
}

var sceneSeedCache struct {
	sync.RWMutex
	byKey map[sceneSeedKey]sceneSeedConfig
}

// sceneSeedConfigFor 返回指定场景的种子配置，首次访问扫表后按表实例与场景 ID 缓存
//
// sceneSeedConfigFor returns the seed config for a scene and caches the first table scan by table instance and scene ID
func sceneSeedConfigFor(e *Engine, sceneID uint32) sceneSeedConfig {
	if e == nil || e.tables == nil || sceneID == 0 {
		return sceneSeedConfig{}
	}
	key := sceneSeedKey{tables: e.tables, sceneID: sceneID}
	sceneSeedCache.RLock()
	cached, ok := sceneSeedCache.byKey[key]
	sceneSeedCache.RUnlock()
	if ok {
		return cached
	}
	cfg := scanSceneSeedConfig(e, sceneID)
	sceneSeedCache.Lock()
	if sceneSeedCache.byKey == nil {
		sceneSeedCache.byKey = make(map[sceneSeedKey]sceneSeedConfig)
	}
	sceneSeedCache.byKey[key] = cfg
	sceneSeedCache.Unlock()
	return cfg
}

// scanSceneSeedConfig 从 Scene.AreaID 出发读取 Area.AreaData 与 Area.AreaRelationData
// 收集物分类取 CollectionItem.CollectionItem.NewCollectionType，配置缺失时跳过该条目
//
// scanSceneSeedConfig starts from Scene.AreaID and reads Area.AreaData plus Area.AreaRelationData
// Collectible categories come from CollectionItem.CollectionItem.NewCollectionType, and entries without config are skipped
func scanSceneSeedConfig(e *Engine, sceneID uint32) sceneSeedConfig {
	cfg := sceneSeedConfig{}
	areaCfgID, ok := e.configInt32("Scene", "Scene", int32(sceneID), "AreaID")
	if !ok {
		return cfg
	}
	areaRows, err := e.tables.LoadSheet("Area", "AreaData")
	if err != nil {
		return cfg
	}
	areaRow := areaRows[areaCfgID]
	if areaRow == nil {
		return cfg
	}
	areaSet := make(map[uint32]bool)
	for _, sub := range configList(areaRow, "AreaDataGroup") {
		if areaID, ok := messageInt32(sub, "AreaID"); ok {
			areaSet[uint32(areaID)] = true
		}
	}
	for areaID := range areaSet {
		cfg.areas = append(cfg.areas, areaID)
	}
	sort.Slice(cfg.areas, func(i, j int) bool { return cfg.areas[i] < cfg.areas[j] })

	collections := make(map[uint32]uint32)
	relationRows, err := e.tables.LoadSheet("Area", "AreaRelationData")
	if err == nil {
		for _, areaID := range cfg.areas {
			row := relationRows[int32(areaID)]
			if row == nil {
				continue
			}
			for _, sub := range configList(row, "AreaRelationDataGroup") {
				fields := sub.Descriptor().Fields()
				for i := 0; i < fields.Len(); i++ {
					fd := fields.Get(i)
					if !strings.HasPrefix(string(fd.Name()), "Collect") {
						continue
					}
					if fd.Kind() != protoreflect.Int32Kind && fd.Kind() != protoreflect.Uint32Kind {
						continue
					}
					itemID := uint32(sub.Get(fd).Int())
					if itemID == 0 {
						continue
					}
					typ, ok := e.configInt32("CollectionItem", "CollectionItem", int32(itemID), "NewCollectionType")
					if ok {
						collections[itemID] = uint32(typ)
					}
				}
			}
		}
	}
	cfg.collections = collections
	return cfg
}

// buildWorldAreaSnapshot 按当前场景的配置区域种子化 1016.areas，并用玩家已有存档覆盖
// MemorialMode 下未存档区域默认下发 Unlock/lv5 但不写盘，显式 1901/1903 写入的存档状态始终优先
// 非 MemorialMode 下未存档区域保持 Close/lv0，配置外的已存档区域只保留归属当前场景的条目
//
// buildWorldAreaSnapshot seeds 1016.areas from the current scene's configured areas and overlays saved player state
// In MemorialMode unsaved areas default to Unlock/level 5 without writing to disk, while explicit 1901/1903 archive state always wins
// Outside MemorialMode unsaved areas stay at Close/level 0, and out-of-config saved areas are emitted only when their configured owner matches the current scene
func (m *WorldInteractManager) buildWorldAreaSnapshot(e *Engine, pid, sceneID uint32) []map[string]any {
	saved := e.loadAreas(pid)
	configAreas := sceneSeedConfigFor(e, sceneID).areas
	memorial := e.cfg == nil || e.cfg.Server.MemorialMode
	seen := make(map[uint32]bool, len(configAreas))
	out := make([]map[string]any, 0, len(configAreas)+len(saved))
	for _, areaID := range configAreas {
		seen[areaID] = true
		progress, ok := saved[areaID]
		if !ok && memorial {
			progress = AreaProgress{Unlocked: true, Level: 5}
		}
		out = append(out, progress.toProto(areaID))
	}
	extra := make([]uint32, 0)
	for areaID := range saved {
		if !seen[areaID] {
			extra = append(extra, areaID)
		}
	}
	sort.Slice(extra, func(i, j int) bool { return extra[i] < extra[j] })
	if len(extra) > 0 {
		owners := areaSceneOwners(e)
		for _, areaID := range extra {
			if !owners[areaID][sceneID] {
				continue
			}
			out = append(out, saved[areaID].toProto(areaID))
		}
	}
	return out
}

// areaSceneOwners 从静态配置反查区域编号所属的场景集合
// 场景行的 AreaID 指向 Area.AreaData 分组，同一分组中的 AreaID 都归属该场景
// 配置缺失时返回空映射，调用方据此不追加配置外区域
//
// areaSceneOwners reverse-maps area IDs to the set of scenes owning them from static config
// A scene row's AreaID points to an Area.AreaData group, and every AreaID in that group belongs to the scene
// Without config the mapping stays empty so callers skip out-of-config saved areas
func areaSceneOwners(e *Engine) map[uint32]map[uint32]bool {
	owners := make(map[uint32]map[uint32]bool)
	if e == nil || e.tables == nil {
		return owners
	}
	rows, err := e.tables.LoadSheet("Area", "AreaData")
	if err != nil {
		return owners
	}
	scenesByGroup := make(map[uint32][]uint32)
	for _, sc := range e.tables.Scenes {
		if sc.AreaID == 0 {
			continue
		}
		scenesByGroup[sc.AreaID] = append(scenesByGroup[sc.AreaID], sc.ID)
	}
	for groupID, row := range rows {
		sceneIDs := scenesByGroup[uint32(groupID)]
		if len(sceneIDs) == 0 {
			continue
		}
		for _, sub := range configList(row, "AreaDataGroup") {
			id, ok := messageInt32(sub, "AreaID")
			if !ok || id <= 0 {
				continue
			}
			areaID := uint32(id)
			if owners[areaID] == nil {
				owners[areaID] = make(map[uint32]bool)
			}
			for _, sceneID := range sceneIDs {
				owners[areaID][sceneID] = true
			}
		}
	}
	return owners
}

// buildSceneCollectionsSnapshot 按当前场景的全部配置收集物构造 1016.collections
// 已收集项标 Reward，其余标 NotReward，配置外但已收集的条目也保留，避免历史进度在快照中消失
// 分类 level 取该分类已收集数量，exp 沿用现有快照的零值
//
// buildSceneCollectionsSnapshot builds 1016.collections from every configured collectible in the current scene
// Collected items are marked Reward and the rest NotReward; collected items outside the config are kept so historical progress stays visible
// Category level is the collected count in that category and exp keeps the zero value used by the existing snapshot
func (m *WorldInteractManager) buildSceneCollectionsSnapshot(e *Engine, pid, sceneID uint32) []map[string]any {
	seeds := sceneSeedConfigFor(e, sceneID).collections
	st := e.loadWorldState(pid)
	items := make(map[uint32]uint32, len(seeds))
	for itemID, typ := range seeds {
		items[itemID] = typ
	}
	for itemID := range st.CollectedItems {
		if _, ok := items[itemID]; ok {
			continue
		}
		if typ, ok := e.collectionTypeOfItem(itemID); ok {
			items[itemID] = typ
		}
	}
	ids := make([]uint32, 0, len(items))
	for itemID := range items {
		ids = append(ids, itemID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	byType := make(map[uint32]map[string]any)
	collectedByType := make(map[uint32]uint32)
	for _, itemID := range ids {
		typ := items[itemID]
		status := "NotReward"
		if st.CollectedItems[itemID] {
			status = "Reward"
			collectedByType[typ]++
		}
		if byType[typ] == nil {
			byType[typ] = make(map[string]any)
		}
		byType[typ][strconv.FormatUint(uint64(itemID), 10)] = map[string]any{
			"itemId": itemID,
			"status": status,
		}
	}
	types := make([]uint32, 0, len(byType))
	for typ := range byType {
		types = append(types, typ)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	out := make([]map[string]any, 0, len(types))
	for _, typ := range types {
		out = append(out, map[string]any{
			"type":    typ,
			"itemMap": byType[typ],
			"level":   collectedByType[typ],
			"exp":     uint32(0),
		})
	}
	return out
}

// sceneTreasureBoxSeed 描述场景中一个配置宝箱的编号与索引
//
// sceneTreasureBoxSeed describes one configured scene treasure box by ID and index
type sceneTreasureBoxSeed struct {
	BoxID uint32
	Index uint32
}

var sceneTreasureBoxCache struct {
	mu        sync.Mutex
	loaded    bool
	byScene   map[uint32][]sceneTreasureBoxSeed
	byDungeon map[uint32][]sceneTreasureBoxSeed
}

// ensureSceneTreasureBoxSeedsLoaded 首次访问时加载一次客户端场景配置的宝箱种子
//
// ensureSceneTreasureBoxSeedsLoaded loads the client scene config treasure seeds once on first access
func ensureSceneTreasureBoxSeedsLoaded() {
	sceneTreasureBoxCache.mu.Lock()
	defer sceneTreasureBoxCache.mu.Unlock()
	if sceneTreasureBoxCache.loaded {
		return
	}
	sceneTreasureBoxCache.byScene, sceneTreasureBoxCache.byDungeon = loadSceneTreasureBoxSeeds()
	sceneTreasureBoxCache.loaded = true
}

// sceneTreasureBoxesFor 返回指定场景的配置宝箱种子，首次访问只加载一次客户端场景配置
//
// sceneTreasureBoxesFor returns configured treasure box seeds for a scene and loads the client scene config once on first access
func sceneTreasureBoxesFor(sceneID uint32) []sceneTreasureBoxSeed {
	ensureSceneTreasureBoxSeedsLoaded()
	return sceneTreasureBoxCache.byScene[sceneID]
}

// dungeonTreasureBoxesFor 返回指定副本的配置宝箱种子，首次访问只加载一次客户端场景配置
// 副本宝箱种子来自 ScenesConfigAsset 的 Dungeons 段，文件缺失时为空，调用方保持现有回退行为
//
// dungeonTreasureBoxesFor returns configured treasure box seeds for a dungeon and loads the client scene config once on first access
// Dungeon seeds come from the Dungeons section of ScenesConfigAsset and stay empty without the asset file, leaving callers on their existing fallback path
func dungeonTreasureBoxesFor(dungeonID uint32) []sceneTreasureBoxSeed {
	ensureSceneTreasureBoxSeedsLoaded()
	return sceneTreasureBoxCache.byDungeon[dungeonID]
}

// dungeonTreasureBoxIDFor 在当前副本种子中按副本内索引反查宝箱配置编号
// 副本内索引与大世界场景内索引各自独立，反查必须限定在当前副本的种子集合内
//
// dungeonTreasureBoxIDFor resolves the box config ID by the dungeon-local index of the current dungeon
// Dungeon-local indices are independent from scene-local ones, so the lookup stays inside the current dungeon seed set
func dungeonTreasureBoxIDFor(dungeonID, index uint32) (uint32, bool) {
	for _, seed := range dungeonTreasureBoxesFor(dungeonID) {
		if seed.Index == index {
			return seed.BoxID, true
		}
	}
	return 0, false
}

// sceneTreasureBoxIDFor 在当前场景种子中按场景内索引反查宝箱配置编号
// 请求只携带场景内索引，反查结果用于确认该索引在当前场景有对应箱体配置
//
// sceneTreasureBoxIDFor resolves the box config ID by the scene-local index of the current scene
// The request only carries a scene-local index, and the lookup confirms that the index maps to a configured box
func sceneTreasureBoxIDFor(sceneID, index uint32) (uint32, bool) {
	for _, seed := range sceneTreasureBoxesFor(sceneID) {
		if seed.Index == index {
			return seed.BoxID, true
		}
	}
	return 0, false
}

// sceneTreasureBoxEmptyWarn 记录已经告警过的空种子场景，避免每次进场都刷同一条日志
//
// sceneTreasureBoxEmptyWarn tracks scenes already warned about empty seeds so repeated entry does not spam the log
var sceneTreasureBoxEmptyWarn sync.Map

// treasureInfoSeed 把资产中的单条宝箱信息解析为种子，Index 缺省时按零处理
//
// treasureInfoSeed converts one asset treasure entry into a seed, treating a missing Index as zero
func treasureInfoSeed(id, index int32) (sceneTreasureBoxSeed, bool) {
	if id <= 0 {
		return sceneTreasureBoxSeed{}, false
	}
	seed := sceneTreasureBoxSeed{BoxID: uint32(id)}
	if index > 0 {
		seed.Index = uint32(index)
	}
	return seed, true
}

// loadSceneTreasureBoxSeeds 从工作目录向上查找客户端 ScenesConfigAsset.json 并解析宝箱索引
// 大世界场景取 Scenes 段，副本取 Dungeons 段，两者都只解析 CollectionTreasureInfos
// 文件不存在时场景退回到内置种子、副本种子保持为空，保证未携带客户端配置的环境也能进场快照
//
// loadSceneTreasureBoxSeeds walks up from the working directory to find the client ScenesConfigAsset.json and parses treasure box indexes
// Scenes come from the Scenes section and dungeons from the Dungeons section, both via CollectionTreasureInfos
// A missing file falls back to built-in scene seeds with empty dungeon seeds, so entry snapshots still work without the client config
func loadSceneTreasureBoxSeeds() (map[uint32][]sceneTreasureBoxSeed, map[uint32][]sceneTreasureBoxSeed) {
	seeds := builtinSceneTreasureBoxSeeds()
	raw, ok := readSceneConfigAsset()
	if !ok {
		return seeds, nil
	}
	fromAsset, fromDungeons, parsed := parseSceneTreasureBoxAsset(raw)
	if !parsed {
		return seeds, nil
	}
	if len(fromAsset) == 0 {
		return seeds, fromDungeons
	}
	return fromAsset, fromDungeons
}

// parseSceneTreasureBoxAsset 解析 ScenesConfigAsset.json 的 Scenes 与 Dungeons 宝箱索引
// 解析失败时返回空结果与 false，调用方据此回退内置场景种子
//
// parseSceneTreasureBoxAsset parses treasure box indexes from the Scenes and Dungeons sections of ScenesConfigAsset.json
// A parse failure returns empty results with false so callers fall back to the built-in scene seeds
func parseSceneTreasureBoxAsset(raw []byte) (map[uint32][]sceneTreasureBoxSeed, map[uint32][]sceneTreasureBoxSeed, bool) {
	type treasureInfo struct {
		ID    int32 `json:"ID"`
		Index int32 `json:"Index"`
	}
	var asset struct {
		Scenes []struct {
			ID                      uint32         `json:"ID"`
			SceneID                 uint32         `json:"SceneId"`
			CollectionTreasureInfos []treasureInfo `json:"CollectionTreasureInfos"`
		} `json:"Scenes"`
		Dungeons []struct {
			ID                      uint32         `json:"ID"`
			CollectionTreasureInfos []treasureInfo `json:"CollectionTreasureInfos"`
		} `json:"Dungeons"`
	}
	if err := json.Unmarshal(raw, &asset); err != nil {
		return nil, nil, false
	}
	fromAsset := make(map[uint32][]sceneTreasureBoxSeed)
	for _, scene := range asset.Scenes {
		sceneID := scene.ID
		if sceneID == 0 {
			sceneID = scene.SceneID
		}
		if sceneID == 0 {
			continue
		}
		for _, info := range scene.CollectionTreasureInfos {
			if seed, valid := treasureInfoSeed(info.ID, info.Index); valid {
				fromAsset[sceneID] = append(fromAsset[sceneID], seed)
			}
		}
	}
	fromDungeons := make(map[uint32][]sceneTreasureBoxSeed)
	for _, dungeon := range asset.Dungeons {
		if dungeon.ID == 0 {
			continue
		}
		for _, info := range dungeon.CollectionTreasureInfos {
			if seed, valid := treasureInfoSeed(info.ID, info.Index); valid {
				fromDungeons[dungeon.ID] = append(fromDungeons[dungeon.ID], seed)
			}
		}
	}
	return fromAsset, fromDungeons, true
}

// readSceneConfigAsset 从当前目录及若干级父目录查找场景配置
//
// readSceneConfigAsset looks for the scene config in the working directory and a few parent directories
func readSceneConfigAsset() ([]byte, bool) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, false
	}
	rel := filepath.Join("data", "client", "config", "ScenesConfigAsset.json")
	for i := 0; i < 6; i++ {
		path := filepath.Join(dir, rel)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			raw, err := os.ReadFile(path)
			return raw, err == nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return nil, false
}

// builtinSceneTreasureBoxSeeds 提供未携带客户端配置时的大世界与星愿学院宝箱种子
// 读到配置文件时由其完整内容覆盖本兜底表
//
// builtinSceneTreasureBoxSeeds provides overworld and Star Wish Academy treasure box seeds when the client config is absent
// The file, when available, replaces this fallback table with its full content
func builtinSceneTreasureBoxSeeds() map[uint32][]sceneTreasureBoxSeed {
	return map[uint32][]sceneTreasureBoxSeed{
		1:    builtinFieldTreasureBoxSeeds(),
		1003: {{BoxID: 153001}, {BoxID: 153002, Index: 1}},
	}
}

// builtinFieldTreasureBoxSeeds 按配置的索引顺序展开大世界场景 1 的 134 个宝箱
//
// builtinFieldTreasureBoxSeeds expands the 134 treasure boxes of overworld scene 1 in configured index order
func builtinFieldTreasureBoxSeeds() []sceneTreasureBoxSeed {
	out := make([]sceneTreasureBoxSeed, 0, 134)
	for i := uint32(0); i < 8; i++ {
		out = append(out, sceneTreasureBoxSeed{BoxID: 101001 + i, Index: i})
	}
	for i := uint32(0); i < 4; i++ {
		out = append(out, sceneTreasureBoxSeed{BoxID: 101101 + i, Index: 8 + i})
	}
	runs := []struct {
		start uint32
		count uint32
		boxID uint32
	}{
		{12, 16, 10101},
		{28, 8, 10102},
		{36, 15, 10103},
		{51, 15, 10104},
		{66, 20, 10105},
		{86, 13, 10106},
		{99, 10, 10107},
		{109, 9, 10108},
		{118, 16, 10109},
	}
	for _, run := range runs {
		for i := uint32(0); i < run.count; i++ {
			out = append(out, sceneTreasureBoxSeed{BoxID: run.boxID, Index: run.start + i})
		}
	}
	return out
}

// sceneTreasureBoxType 把宝箱配置的 NewTreasureBoxType 映射为 1016 的 ETreasureBoxType 名称
// 配置缺失或取值不在已知范围内时按普通宝箱下发
//
// sceneTreasureBoxType maps the configured NewTreasureBoxType to the 1016 ETreasureBoxType name
// Missing config or an unknown value falls back to the normal treasure box type
func sceneTreasureBoxType(e *Engine, boxID uint32) string {
	raw, ok := e.configInt32("TreasureBox", "TreasureBox", int32(boxID), "NewTreasureBoxType")
	if !ok {
		return "ETreasureBoxType_Normal"
	}
	switch raw {
	case 2:
		return "ETreasureBoxType_Encounter"
	case 3:
		return "ETreasureBoxType_Riddle"
	case 4:
		return "ETreasureBoxType_Game"
	default:
		return "ETreasureBoxType_Normal"
	}
}

// buildSceneTreasureBoxSnapshot 按当前场景的配置宝箱种子构造 1016.treasureBoxes，并合并玩家已开状态
// 已开标 TreasureBoxState_Open，未开箱省略 state 让客户端按 descriptor 默认的 Close 处理
// 场景宝箱只认 SceneOpenedBoxes 的 sceneID:index 账本，TreasureRewards 不参与场景快照
// 已开箱回填持久化的 nextRefreshTime 且 rewards 留空，避免进场时被客户端塞进待领列表
//
// buildSceneTreasureBoxSnapshot builds 1016.treasureBoxes from the current scene's configured seeds and merges saved open state
// Opened boxes carry TreasureBoxState_Open while unopened boxes omit state so the client uses the descriptor's Close default
// The snapshot only reads the sceneID:index ledger in SceneOpenedBoxes, and TreasureRewards never feeds the scene snapshot
// Opened boxes also carry the persisted nextRefreshTime with no rewards so entry snapshots do not populate the client pending list
func (m *WorldInteractManager) buildSceneTreasureBoxSnapshot(e *Engine, pid, sceneID uint32) []map[string]any {
	st := e.loadWorldExt(pid)
	seeds := sceneTreasureBoxesFor(sceneID)
	if len(seeds) == 0 {
		if _, warned := sceneTreasureBoxEmptyWarn.LoadOrStore(sceneID, true); !warned {
			log.Printf("[game] warn: scene %d has no treasure box seed, 1016 cannot return opened state; client scene config is required", sceneID)
		}
	}
	out := make([]map[string]any, 0, len(seeds))
	for _, seed := range seeds {
		entry := map[string]any{
			"boxId": seed.BoxID,
			"index": seed.Index,
			"type":  sceneTreasureBoxType(e, seed.BoxID),
		}
		key := sceneOpenedBoxKey(sceneID, seed.Index)
		if st.SceneOpenedBoxes[key] {
			entry["state"] = "TreasureBoxState_Open"
			entry["nextRefreshTime"] = st.SceneBoxRefreshTimes[key]
		}
		out = append(out, entry)
	}
	return out
}

// buildDungeonTreasureBoxSnapshot 按副本种子构造 1332/1336 的 treasureBoxes，并合并本次副本实例的已开状态
// 已开标 TreasureBoxState_Open 并回填持久化的 nextRefreshTime，未开箱省略 state 让客户端按 descriptor 默认的 Close 处理
// 副本种子来自客户端场景配置的 Dungeons 段，配置缺失时为空列表，客户端不创建副本静态宝箱模型
//
// buildDungeonTreasureBoxSnapshot builds the 1332/1336 treasureBoxes from dungeon seeds and merges opened state of the current dungeon instance
// Opened boxes carry TreasureBoxState_Open with the persisted nextRefreshTime, while unopened boxes omit state so the client uses the descriptor Close default
// Dungeon seeds come from the Dungeons section of the client scene config, and a missing config yields an empty list with no static dungeon box models on the client
func (e *Engine) buildDungeonTreasureBoxSnapshot(pid, dungeonID uint32) []map[string]any {
	st := e.loadWorldExt(pid)
	enterCount := e.loadWorldState(pid).DungeonEnterCounts[dungeonID]
	seeds := dungeonTreasureBoxesFor(dungeonID)
	out := make([]map[string]any, 0, len(seeds))
	for _, seed := range seeds {
		entry := map[string]any{
			"boxId": seed.BoxID,
			"index": seed.Index,
			"type":  sceneTreasureBoxType(e, seed.BoxID),
		}
		key := dungeonOpenedBoxKey(dungeonID, enterCount, seed.Index)
		if st.SceneOpenedBoxes[key] {
			entry["state"] = "TreasureBoxState_Open"
			entry["nextRefreshTime"] = st.SceneBoxRefreshTimes[key]
		}
		out = append(out, entry)
	}
	return out
}

// buildWorldCombatSnapshot 复用 e.loadWorldExt 构造挑战、谜题与旗标快照，只下发归属当前 sceneID 的进度
// 三类编号都按 combatSceneOwnersFor 的配置反查过滤，解析不到归属的编号丢弃并打日志
// 旗标 ID 另外取自已加载的 Flag 配置表，保持 1016.flagIds 与客户端解锁列表一致
//
// buildWorldCombatSnapshot reuses e.loadWorldExt to build snapshots and emits only progress owned by the current sceneID
// All three ID kinds are filtered through the config reverse lookup, and IDs without an owner are dropped with a log line
// Flag IDs additionally come from the loaded Flag config so 1016.flagIds matches the client unlock list
func (m *WorldInteractManager) buildWorldCombatSnapshot(e *Engine, pid, sceneID uint32) ([]map[string]any, []map[string]any, []map[string]any, []uint32) {
	st := e.loadWorldExt(pid)
	owners := combatSceneOwnersFor(e)
	challenges := make([]map[string]any, 0, len(st.ChallengeBestTimes)+len(st.ChallengeStars))
	seenChallenge := make(map[uint32]bool)
	for cid, useTime := range st.ChallengeBestTimes {
		seenChallenge[cid] = true
		if !owners.challenges[cid][sceneID] {
			logCombatSnapshotDrop("challenge", pid, sceneID, cid)
			continue
		}
		challenges = append(challenges, map[string]any{
			"challengeId": cid,
			"useTime":     useTime,
			"star":        st.ChallengeStars[cid],
			"state":       "Finish",
		})
	}
	for cid, star := range st.ChallengeStars {
		if seenChallenge[cid] {
			continue
		}
		if !owners.challenges[cid][sceneID] {
			logCombatSnapshotDrop("challenge", pid, sceneID, cid)
			continue
		}
		challenges = append(challenges, map[string]any{
			"challengeId": cid,
			"star":        star,
			"state":       "Finish",
		})
	}

	riddles := make([]map[string]any, 0, len(st.RiddleStates))
	for rid, rstate := range st.RiddleStates {
		if !owners.riddles[rid][sceneID] {
			logCombatSnapshotDrop("riddle", pid, sceneID, rid)
			continue
		}
		riddles = append(riddles, map[string]any{
			"riddleId": rid,
			"state":    rstate,
			"isWin":    rstate == "Finish",
		})
	}

	flags := make([]map[string]any, 0, len(st.FlagBattleStates))
	for bid, fstate := range st.FlagBattleStates {
		if !owners.flags[bid][sceneID] {
			logCombatSnapshotDrop("flag", pid, sceneID, bid)
			continue
		}
		flags = append(flags, map[string]any{
			"battleId":    bid,
			"state":       fstate,
			"type":        flagMissionTypeValue(owners.flagTypes[bid]),
			"finishTimes": st.FlagBattleTimes[bid],
		})
	}
	flagIDs := []uint32{}
	if e.tables != nil {
		flagIDs = append(flagIDs, e.tables.FlagIDs...)
	}

	return challenges, riddles, flags, flagIDs
}

// buildWorldDungeonSnapshot 复用 e.loadWorldState 构造 1016.dungeons，条目为完整 DungeonData
// 进入、退出与通关次数及最近通关时间随快照下发，客户端据 finishTimes 判定通关并在重登后保持后继副本解锁状态
//
// buildWorldDungeonSnapshot reuses e.loadWorldState to build 1016.dungeons with full DungeonData entries
// Enter, exit, and finish counts plus the last finish time ride along in the snapshot, and the client reads finishTimes to mark clears and keep successor dungeons unlocked across relogins
func (m *WorldInteractManager) buildWorldDungeonSnapshot(e *Engine, pid uint32) []map[string]any {
	ws := e.loadWorldState(pid)
	if ws.ActiveDungeonID == 0 && len(ws.DungeonEnterCounts) == 0 && len(ws.DungeonFinishCounts) == 0 {
		return []map[string]any{}
	}
	seen := make(map[uint32]bool)
	ids := make([]uint32, 0, len(ws.DungeonEnterCounts)+len(ws.DungeonFinishCounts)+1)
	for dungeonID := range ws.DungeonEnterCounts {
		seen[dungeonID] = true
		ids = append(ids, dungeonID)
	}
	for dungeonID := range ws.DungeonFinishCounts {
		if !seen[dungeonID] {
			seen[dungeonID] = true
			ids = append(ids, dungeonID)
		}
	}
	if ws.ActiveDungeonID != 0 && !seen[ws.ActiveDungeonID] {
		ids = append(ids, ws.ActiveDungeonID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	team := e.loadTeam(pid)
	dungeons := make([]map[string]any, 0, len(ids))
	for _, dungeonID := range ids {
		dungeons = append(dungeons, dungeonDataProtoFromState(ws, dungeonID, team, ScenePos{}, SceneRot{}))
	}
	return dungeons
}

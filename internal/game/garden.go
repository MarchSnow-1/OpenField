// 本文件实现罗塔花园家园系统：家具摆放与收回、点赞、隐私开关、手持家具、方案保存/切换/重命名、角色入驻与房间装饰
// 全部家园布局与方案以 JSON 持久化到统一存储接口的 player_kv（namespace="garden"）
//
// This file implements the Rota Garden housing system: furniture placement/removal, likes, access status, handheld furniture, layout schemes, character placement, and room decor
// Garden layout and scheme states are persisted as JSON in player_kv (namespace="garden") via store.Store
package game

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"time"

	"openfield/internal/netx"
	"openfield/internal/store"
)

const (
	gardenNamespace = "garden"
	gardenStoreKey  = "state_json"

	// 家园单玩家可摆放家具的基础数量上限，对应 GardenBaseInfo.furnitureLimitNum
	// The baseline cap on furniture a single player may place, matching GardenBaseInfo.furnitureLimitNum
	gardenFurnitureLimitNum uint32 = 100

	// 密码有效期基础时长，单位是秒，切换密码时据此计算 password_expire_time
	// The baseline password validity window in seconds, used to derive password_expire_time when the password changes
	gardenPasswordValidSeconds int64 = 7 * 24 * 60 * 60

	// 花园广场每日点赞上限，用于限制单个玩家每天的点赞次数
	// The daily garden like cap applied to one player's likes per day
	gardenDailyLikeLimit int64 = 20

	// 花园点赞超限状态，取自权威 StatusCode 枚举 StatusCode_TIPS_LIKES_NUM_LIMIT
	// The over-limit status is the authoritative StatusCode_TIPS_LIKES_NUM_LIMIT enum value
	gardenLikeLimitStatus = "StatusCode_TIPS_LIKES_NUM_LIMIT"
)

// GardenFurnitureItem 描述家园中摆放的单件家具实例
//
// GardenFurnitureItem describes one placed furniture instance in a player's garden
type GardenFurnitureItem struct {
	FurnitureID     int64          `json:"furniture_id"`
	FurnitureItemID uint32         `json:"furniture_item_id"`
	LayerNum        uint32         `json:"layer_num"`
	Pos             map[string]any `json:"pos"`
	Rot             map[string]any `json:"rot"`
	HandingOwnerPID uint32         `json:"handing_owner_pid,omitempty"`
	// 摆放者玩家编号，零值表示房主本人，用于兼容没有该字段的旧存档
	// The placing player's ID, with zero meaning the garden owner so legacy saves without the field stay valid
	PlacerPID uint32 `json:"placer_pid,omitempty"`
}

// gardenPlacerPID 返回家具记录的摆放者，旧存档的零值按房主本人处理
//
// gardenPlacerPID returns the placer recorded on one furniture entry and maps the legacy zero value to the garden owner
func gardenPlacerPID(item GardenFurnitureItem, ownerPID uint32) uint32 {
	if item.PlacerPID == 0 {
		return ownerPID
	}
	return item.PlacerPID
}

func (f GardenFurnitureItem) toProtoMap() map[string]any {
	m := map[string]any{
		"furnitureId":     strconv.FormatInt(f.FurnitureID, 10),
		"furnitureItemId": f.FurnitureItemID,
		"layerNum":        f.LayerNum,
	}
	if f.Pos != nil {
		m["pos"] = f.Pos
	}
	if f.Rot != nil {
		m["rotation"] = f.Rot
	}
	return m
}

// GardenScheme 保存一套家具布局方案
//
// GardenScheme stores one saved furniture layout scheme
type GardenScheme struct {
	SchemeID  uint32                `json:"scheme_id"`
	Name      string                `json:"name"`
	Furniture []GardenFurnitureItem `json:"furniture"`
}

// GardenLikeRecord 保存一条家园点赞记录，供 2206 GardenLikeRecordRsp.record 使用
//
// GardenLikeRecord stores one garden like entry used by 2206 GardenLikeRecordRsp.record
type GardenLikeRecord struct {
	PlayerID        uint32 `json:"player_id"`
	Name            string `json:"name"`
	Head            uint32 `json:"head"`
	LikeNum         uint32 `json:"like_num"`
	Sign            string `json:"sign"`
	TeamLeaderBadge uint32 `json:"team_leader_badge"`
	Time            int64  `json:"time"`
}

// toProtoMap 构造与 GardenLikeRecordInfo 描述符一致的 protojson 字段
//
// toProtoMap builds protojson fields consistent with the GardenLikeRecordInfo descriptor
func (r GardenLikeRecord) toProtoMap() map[string]any {
	return map[string]any{
		"playerId":          r.PlayerID,
		"name":              r.Name,
		"head":              r.Head,
		"like_num":          r.LikeNum,
		"sign":              r.Sign,
		"team_leader_badge": r.TeamLeaderBadge,
	}
}

// GardenPlacedCharacter 描述一位入驻花园的角色及其坐席定位
//
// 放置请求带有的家具实例号与座位号不能只留在即时通知里，否则进场快照无法还原坐席
//
// This struct records one character placed in a garden together with its seat location
// The furniture instance and seat from the request are persisted so a later scene snapshot can restore the seat
type GardenPlacedCharacter struct {
	CharacterID uint32 `json:"character_id"`
	FurnitureID int64  `json:"furniture_id"`
	SeatID      int32  `json:"seat_id"`
	// 放置者玩家编号，外观按该玩家的角色档案读取；零值按花园房主处理
	// The placing player whose roster supplies the outfit; zero means the garden owner
	PlacerPID uint32 `json:"placer_pid,omitempty"`
}

// GardenState 聚合玩家家园的全部持久化数据
//
// GardenState holds all persisted Rota Garden housing state for a player
type GardenState struct {
	NextFurnitureID    int64                            `json:"next_furniture_id"`
	IsOpen             bool                             `json:"is_open"`
	Password           string                           `json:"password"`
	PasswordExpireTime int64                            `json:"password_expire_time"`
	LikeNums           int64                            `json:"like_nums"`
	DailyLikeCount     int64                            `json:"daily_like_count"`
	DailyLikeDate      string                           `json:"daily_like_date"`
	AccessNum          int64                            `json:"access_num"`
	Furniture          []GardenFurnitureItem            `json:"furniture"`
	Handing            []GardenFurnitureItem            `json:"handing"`
	Schemes            map[uint32]GardenScheme          `json:"schemes"`
	PlacedChars        map[uint32]bool                  `json:"placed_chars"`
	PlacedCharDetails  map[uint32]GardenPlacedCharacter `json:"placed_char_details"`
	RoomDecors         []map[string]any                 `json:"room_decors"`
	LikeRecords        []GardenLikeRecord               `json:"like_records"`
}

func (e *Engine) loadGarden(pid uint32) GardenState {
	st := GardenState{
		NextFurnitureID:   1000,
		IsOpen:            true,
		Schemes:           make(map[uint32]GardenScheme),
		PlacedChars:       make(map[uint32]bool),
		PlacedCharDetails: make(map[uint32]GardenPlacedCharacter),
	}
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, gardenNamespace, gardenStoreKey); err == nil && raw != "" {
			if err := json.Unmarshal([]byte(raw), &st); err == nil {
				if st.NextFurnitureID < 1000 {
					st.NextFurnitureID = 1000
				}
				if st.Schemes == nil {
					st.Schemes = make(map[uint32]GardenScheme)
				}
				if st.PlacedChars == nil {
					st.PlacedChars = make(map[uint32]bool)
				}
				if st.PlacedCharDetails == nil {
					st.PlacedCharDetails = make(map[uint32]GardenPlacedCharacter)
				}
			}
		}
	}
	return st
}

func (e *Engine) saveGarden(pid uint32, st GardenState) {
	if e.store == nil || pid == 0 {
		return
	}
	if raw, err := json.Marshal(st); err == nil {
		_ = e.store.SetArchiveKV(context.Background(), pid, gardenNamespace, gardenStoreKey, string(raw))
	}
}

// broadcastGardenNotice 将家园通知发给同频道全部在线会话
// 频道内没有其他会话时回退发给请求的 sess，保证单人场景仍能收到布局变更通知
//
// broadcastGardenNotice sends a garden notice to every online session in the same scene channel
// It falls back to the requesting sess when the channel has no peers so single-player scenes still receive layout changes
func (e *Engine) broadcastGardenNotice(sess *netx.Session, msgID uint32, payload map[string]any) {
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

// 家具道具账目口径
// Furniture item ledger rules
//
// 已摆放数量由 1006 快照与 2312 差量共同表示，背包数量保持拥有总数
// 手持与摆放都不扣背包，放回背包也不退还道具
// 已摆放数量只在新增摆放与收回时变化，2507 与 2509 不改变该值
// 2312 只在已摆放数量真正变化时发送，1681 传 -1，1683 传 +1，离场清理按件传 +k
// 上述口径保证可用数量为背包数量减去已摆放与手持数量时不会出现负值
// 服务端只按该账本更新计数并记录家具实例
//
// The placed count is represented by the 1006 snapshot plus 2312 deltas, while the pack count stays the owned total
// Handheld registration and placement leave the pack unchanged, and returning to the pack grants no item
// The placed count changes only on placement and removal, while 2507 and 2509 leave it untouched
// A 2312 is sent only when the placed count really changes: 1681 sends -1, 1683 sends +1, and leave cleanup sends +k per instance
// This ledger keeps the available count non-negative when it is computed as pack minus placed minus held
// The server updates counts and furniture instances according to this ledger

// pushFurnitureItemPlacedDelta 向操作者推送已摆放数量的差量，正数表示客户端应当减少该值
//
// pushFurnitureItemPlacedDelta sends the operator a placed-count delta, where a positive num asks the client to subtract
func (e *Engine) pushFurnitureItemPlacedDelta(sess *netx.Session, itemID uint32, num int64) {
	if sess == nil || itemID == 0 || num == 0 {
		return
	}
	_ = sess.SendJSON(2312, 0, map[string]any{
		"status": "StatusCode_OK",
		"furnitureItemInfo": map[string]any{
			"itemId": itemID,
			"num":    num,
		},
	})
}

// gardenPlacedCountBy 统计目标花园中某玩家摆放的指定家具数量，零值摆放者按房主本人计入
//
// gardenPlacedCountBy counts the given furniture item placed in one garden by one player, with a legacy zero placer counted as the owner
func gardenPlacedCountBy(items []GardenFurnitureItem, ownerPID, placerPID, itemID uint32) int {
	count := 0
	for _, item := range items {
		if item.FurnitureItemID != itemID {
			continue
		}
		if gardenPlacerPID(item, ownerPID) == placerPID {
			count++
		}
	}
	return count
}

// gardenHandingCountBy 统计玩家手持列表中指定家具的数量
//
// gardenHandingCountBy counts one furniture item held in the player's handheld list
func gardenHandingCountBy(items []GardenFurnitureItem, itemID uint32) int {
	count := 0
	for _, item := range items {
		if item.FurnitureItemID == itemID {
			count++
		}
	}
	return count
}

// lockGardenPlayers 按分片号固定顺序锁住操作者与花园主人，按玩家维度串行化花园状态读写
// lockGardenPlayers locks the operator and garden owner in shard order to serialize garden state reads and writes
func (e *Engine) lockGardenPlayers(operatorPID, ownerPID uint32) {
	if e.playerLocks == nil {
		return
	}
	e.playerLocks.LockPair(operatorPID, ownerPID)
}

// unlockGardenPlayers 以加锁的逆序释放操作者与花园主人的玩家锁
// unlockGardenPlayers releases the operator and garden owner locks in reverse acquisition order
func (e *Engine) unlockGardenPlayers(operatorPID, ownerPID uint32) {
	if e.playerLocks == nil {
		return
	}
	e.playerLocks.UnlockPair(operatorPID, ownerPID)
}

// gardenOwnerForSession 解析会话所在频道对应的花园主人，公共频道解析不到玩家时回退到操作者
// gardenOwnerForSession resolves the garden owner from the session channel and falls back to the operator on public channels
func (e *Engine) gardenOwnerForSession(sess *netx.Session, operatorPID uint32) uint32 {
	sceneID, channelID := sess.Location()
	ownerPID := e.worldInteract.resolveGardenOwnerPID(e, operatorPID, sceneID, channelID)
	if ownerPID == 0 {
		return operatorPID
	}
	return ownerPID
}

func readInt64Field(m map[string]any, key string) int64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int64(v)
	case string:
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	case int64:
		return v
	}
	return 0
}

func (e *Engine) handlePlaceFurniture(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	itemID := readUint32Field(req, "furnitureItemId")
	furnID := readInt64Field(req, "furnitureId")
	layer := readUint32Field(req, "layerNum")
	pos, _ := req["pos"].(map[string]any)
	rot, _ := req["rot"].(map[string]any)

	// 摆放请求必须带非零家具物品编号，proto3 会省略全零 Vector3 因此缺省坐标按原点处理
	// A placement request must carry a nonzero item ID, while an absent Vector3 is treated as the origin because proto3 omits all-zero values
	if itemID == 0 {
		_ = sess.SendJSON(1682, pkt.Head.PacketID, map[string]any{"status": "StatusCode_BAD_REQ", "furnitureDetailsInfo": map[string]any{}})
		return
	}

	// 家具记录写入频道对应的花园，手持状态仍留在操作者自己的花园
	// Furniture is written to the channel's garden while handheld state stays in the operator's own garden
	ownerPID := e.gardenOwnerForSession(sess, pid)
	e.lockGardenPlayers(pid, ownerPID)
	defer e.unlockGardenPlayers(pid, ownerPID)
	e.invMu.Lock()
	ownerState := e.loadGarden(ownerPID)
	operatorState := &ownerState
	if ownerPID != pid {
		held := e.loadGarden(pid)
		operatorState = &held
	}
	item := GardenFurnitureItem{
		FurnitureID:     furnID,
		FurnitureItemID: itemID,
		LayerNum:        layer,
		Pos:             pos,
		Rot:             rot,
		PlacerPID:       pid,
	}
	// 只有新增摆放才改变已摆放数量，仅更新 transform 时不改变客户端的保留计数
	// Only a new placement changes the placed count, while a transform-only update leaves the client's reserved count alone
	placedCountChanged := false
	if furnID == 0 {
		// 兼容旧客户端直接提交零编号的新建路径，该路径仍只按目标花园的容量上限校验
		// 该路径不经过手持登记，因此也不参与「背包数量 - 已摆放数量」的持有量校验
		//
		// The legacy zero-ID creation path stays supported and still checks only the target garden's capacity cap
		// It never goes through handheld registration, so it takes no part in the owned-count check of pack minus placed
		if uint32(len(ownerState.Furniture)) >= gardenFurnitureLimitNum {
			e.invMu.Unlock()
			_ = sess.SendJSON(1682, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FurnitureNumLimit", "furnitureDetailsInfo": map[string]any{}})
			return
		}
		ownerState.NextFurnitureID++
		furnID = ownerState.NextFurnitureID
		item.FurnitureID = furnID
		ownerState.Furniture = append(ownerState.Furniture, item)
		e.saveGarden(ownerPID, ownerState)
		placedCountChanged = true
	} else {
		placed := -1
		for i := range ownerState.Furniture {
			if ownerState.Furniture[i].FurnitureID == furnID {
				placed = i
				break
			}
		}
		if placed >= 0 {
			// 已摆放家具只更新transform，不允许借同一编号替换家具类型
			// Placed furniture only updates its transform, preventing an ID from being reused for a different item type
			if ownerState.Furniture[placed].FurnitureItemID != itemID {
				e.invMu.Unlock()
				_ = sess.SendJSON(1682, pkt.Head.PacketID, map[string]any{"status": "StatusCode_BAD_REQ", "furnitureDetailsInfo": map[string]any{}})
				return
			}
			item.HandingOwnerPID = ownerState.Furniture[placed].HandingOwnerPID
			// 移动已摆放家具时保留原摆放者，避免访客借同一编号把房主的家具算成自己的
			// Moving placed furniture keeps the original placer so a visitor cannot claim the owner's furniture through the same instance ID
			item.PlacerPID = ownerState.Furniture[placed].PlacerPID
			ownerState.Furniture[placed] = item
			e.saveGarden(ownerPID, ownerState)
		} else {
			handing := -1
			for i := range operatorState.Handing {
				if operatorState.Handing[i].FurnitureID == furnID {
					handing = i
					break
				}
			}
			if handing < 0 {
				e.invMu.Unlock()
				_ = sess.SendJSON(1682, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FURNITURE_NOT_EXIST", "furnitureDetailsInfo": map[string]any{}})
				return
			}
			if operatorState.Handing[handing].FurnitureItemID != itemID {
				e.invMu.Unlock()
				_ = sess.SendJSON(1682, pkt.Head.PacketID, map[string]any{"status": "StatusCode_BAD_REQ", "furnitureDetailsInfo": map[string]any{}})
				return
			}
			// 手持实例记录了拾取时的花园归属，旧数据零值按操作者自己的花园处理
			// A handheld instance records its pickup garden, and legacy zero values are treated as the operator's own garden
			heldOwner := operatorState.Handing[handing].HandingOwnerPID
			if heldOwner == 0 {
				heldOwner = pid
			}
			if heldOwner != ownerPID {
				e.invMu.Unlock()
				_ = sess.SendJSON(1682, pkt.Head.PacketID, map[string]any{"status": "StatusCode_BAD_REQ", "furnitureDetailsInfo": map[string]any{}})
				return
			}
			if uint32(len(ownerState.Furniture)) >= gardenFurnitureLimitNum {
				e.invMu.Unlock()
				_ = sess.SendJSON(1682, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FurnitureNumLimit", "furnitureDetailsInfo": map[string]any{}})
				return
			}
			item.HandingOwnerPID = heldOwner
			operatorState.Handing = append(operatorState.Handing[:handing], operatorState.Handing[handing+1:]...)
			ownerState.Furniture = append(ownerState.Furniture, item)
			placedCountChanged = true
			if ownerPID == pid {
				e.saveGarden(pid, ownerState)
			} else {
				e.saveGarden(ownerPID, ownerState)
				e.saveGarden(pid, *operatorState)
			}
		}
	}
	e.invMu.Unlock()

	sceneID, channelID := sess.Location()
	protoItem := item.toProtoMap()
	_ = sess.SendJSON(1682, pkt.Head.PacketID, map[string]any{
		"status":               "StatusCode_OK",
		"furnitureDetailsInfo": protoItem,
	})
	// 1696 与 2614 在同一个频道遍历里按序写入，保证其他玩家先看到更新再拿到完整批次
	// 1696 and 2614 are written in one channel pass so peers receive the update before the full batch
	update := map[string]any{
		"status":         "StatusCode_OK",
		"furniture_info": protoItem,
	}
	batch := map[string]any{
		"status":             "StatusCode_OK",
		"player_id":          pid,
		"furniturePointNum":  uint32(len(ownerState.Furniture)),
		"new_furniture_list": []map[string]any{protoItem},
	}
	channelPeers := e.scenes.Peers(sceneID, channelID, 0)
	if len(channelPeers) == 0 {
		_ = sess.SendJSON(1696, 0, update)
	}
	for _, peer := range channelPeers {
		_ = peer.SendJSON(1696, 0, update)
		// 移除广播只发给同频道其他玩家，1684 与 2312 仍发给操作者
		// The removal notice goes only to channel peers, while 1684 and 2312 still reach the operator
		if peer.ID() != sess.ID() {
			_ = peer.SendJSON(2614, 0, batch)
		}
	}
	// 已摆放数量 +1，客户端按 `当前值 - num` 计算，因此这里传 -1
	// The placed count grows by one and the client computes `current - num`, so this delta is -1
	if placedCountChanged {
		e.pushFurnitureItemPlacedDelta(sess, itemID, -1)
		// 每次成功新增摆放推进一次家具摆放成就，事件参数为空表示匹配 129 类型的全部条件
		//
		// Every successful new placement advances the furniture achievement once, and empty event params match every condition of type 129
		e.advanceAchievements(sess, pid, achieveCondPlacingFurniture0, nil, 1)
	}
}

func (e *Engine) handleTakeOutFurniture(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	furnID := readInt64Field(req, "furnitureId")

	// 1683 把实例从房主花园移回操作者手持，保留实例号且不改变背包数量
	// 权限：访客只能收回自己摆放的家具，房主只能收回属于房主的家具，避免误把对方的临时家具收进自己手里
	//
	// 1683 moves the instance from the owner's garden back to the operator's hand, keeping the ID and leaving the pack untouched
	// Permissions: a visitor may only take back what they placed themselves and the owner may only take back owner-owned furniture, so neither side can pull the other's temporary furniture into their own hand
	ownerPID := e.gardenOwnerForSession(sess, pid)
	e.lockGardenPlayers(pid, ownerPID)
	defer e.unlockGardenPlayers(pid, ownerPID)
	e.invMu.Lock()
	ownerState := e.loadGarden(ownerPID)
	removedIndex := -1
	for i := range ownerState.Furniture {
		if ownerState.Furniture[i].FurnitureID == furnID {
			removedIndex = i
			break
		}
	}
	if furnID == 0 || removedIndex < 0 {
		e.invMu.Unlock()
		_ = sess.SendJSON(1684, pkt.Head.PacketID, map[string]any{
			"status":      "StatusCode_FURNITURE_NOT_EXIST",
			"furnitureId": strconv.FormatInt(furnID, 10),
		})
		return
	}
	removed := ownerState.Furniture[removedIndex]
	if gardenPlacerPID(removed, ownerPID) != pid {
		e.invMu.Unlock()
		_ = sess.SendJSON(1684, pkt.Head.PacketID, map[string]any{
			"status":      "StatusCode_BAD_REQ",
			"furnitureId": strconv.FormatInt(furnID, 10),
		})
		return
	}
	ownerState.Furniture = append(ownerState.Furniture[:removedIndex], ownerState.Furniture[removedIndex+1:]...)
	operatorState := &ownerState
	if ownerPID != pid {
		held := e.loadGarden(pid)
		operatorState = &held
	}
	operatorState.Handing = append(operatorState.Handing, GardenFurnitureItem{
		FurnitureID:     removed.FurnitureID,
		FurnitureItemID: removed.FurnitureItemID,
		LayerNum:        removed.LayerNum,
		Pos:             removed.Pos,
		Rot:             removed.Rot,
		HandingOwnerPID: ownerPID,
	})
	if ownerPID == pid {
		e.saveGarden(pid, ownerState)
	} else {
		e.saveGarden(ownerPID, ownerState)
		e.saveGarden(pid, *operatorState)
	}
	e.invMu.Unlock()

	_ = sess.SendJSON(1684, pkt.Head.PacketID, map[string]any{
		"status":      "StatusCode_OK",
		"furnitureId": strconv.FormatInt(furnID, 10),
	})
	// 1698 会让客户端按实例号 Destroy 本地 HomeItem，操作者刚搬起的手持物也会被误删
	// 因此移除广播只发给同频道其他玩家，1684 与 2312 仍照常发给操作者
	//
	// 1698 makes the client destroy the HomeItem with the matching instance ID, including the operator's freshly lifted handheld item
	// The removal notice therefore goes only to channel peers, while 1684 and 2312 still reach the operator
	sceneID, channelID := sess.Location()
	notice := map[string]any{
		"status":       "StatusCode_OK",
		"furniture_id": strconv.FormatInt(furnID, 10),
		"item_id":      removed.FurnitureItemID,
	}
	for _, peer := range e.scenes.Peers(sceneID, channelID, sess.ID()) {
		_ = peer.SendJSON(1698, 0, notice)
	}
	// 已摆放数量 -1，客户端按 `当前值 - num` 计算，因此这里传 +1
	// The placed count shrinks by one and the client computes `current - num`, so this delta is +1
	e.pushFurnitureItemPlacedDelta(sess, removed.FurnitureItemID, 1)
}

func (e *Engine) handleGetGardenInfo(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	// 花园信息统计频道对应的花园，公共频道回退到操作者自己
	// Garden info counts the channel's garden and falls back to the operator on public channels
	ownerPID := e.gardenOwnerForSession(sess, pid)
	e.lockGardenPlayers(pid, ownerPID)
	st := e.loadGarden(ownerPID)
	e.unlockGardenPlayers(pid, ownerPID)
	_ = sess.SendJSON(1686, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"gardenInfo": map[string]any{
			"likesNum":             strconv.FormatInt(st.LikeNums, 10),
			"accessNum":            strconv.FormatInt(st.AccessNum, 10),
			"furnitureNum":         uint32(len(st.Furniture)),
			"furnitureLimitNum":    gardenFurnitureLimitNum,
			"isOpen":               st.IsOpen,
			"password":             st.Password,
			"password_expire_time": strconv.FormatInt(st.PasswordExpireTime, 10),
		},
	})
}

func (e *Engine) handleSwitchGardenStatus(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	isOpen, _ := req["isOpen"].(bool)
	password, _ := req["password"].(string)

	e.invMu.Lock()
	st := e.loadGarden(pid)
	st.IsOpen = isOpen
	st.Password = password
	// 设置新密码时刷新过期时间，未设置密码时保持为零值
	// A new password refreshes the expiry time, while clearing the password leaves it at zero
	if password != "" {
		st.PasswordExpireTime = time.Now().Unix() + gardenPasswordValidSeconds
	} else {
		st.PasswordExpireTime = 0
	}
	e.saveGarden(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1688, pkt.Head.PacketID, map[string]any{
		"status":               "StatusCode_OK",
		"isOpen":               isOpen,
		"password":             password,
		"password_expire_time": strconv.FormatInt(st.PasswordExpireTime, 10),
	})
}

func (e *Engine) handleDoLikes(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	// 今日已用次数、累计点赞数和点赞记录在同一把玩家锁内读改写
	// Daily usage, cumulative likes, and like records share one player lock for a read-modify-write cycle
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	e.invMu.Lock()
	st := e.loadGarden(pid)
	today := time.Now().Format("2006-01-02")
	if st.DailyLikeDate != today {
		st.DailyLikeDate = today
		st.DailyLikeCount = 0
	}
	if st.DailyLikeCount >= gardenDailyLikeLimit {
		e.invMu.Unlock()
		_ = sess.SendJSON(1694, pkt.Head.PacketID, map[string]any{
			"status":       gardenLikeLimitStatus,
			"leftLikeNums": uint32(0),
			"likeNums":     strconv.FormatInt(st.LikeNums, 10),
		})
		return
	}
	st.DailyLikeCount++
	st.LikeNums++

	var profile *store.PlayerProfile
	if e.store != nil {
		profile, _ = e.store.GetPlayer(context.Background(), pid)
	}
	name := "example"
	if profile != nil && profile.PlayerName != "" {
		name = profile.PlayerName
	}
	st.LikeRecords = append(st.LikeRecords, GardenLikeRecord{
		PlayerID: pid,
		Name:     name,
		LikeNum:  1,
		Time:     time.Now().Unix(),
	})
	likes := st.LikeNums
	left := gardenDailyLikeLimit - st.DailyLikeCount
	e.saveGarden(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1694, pkt.Head.PacketID, map[string]any{
		"status":       "StatusCode_OK",
		"leftLikeNums": uint32(left),
		"likeNums":     strconv.FormatInt(likes, 10),
	})
}

// GardenLeftLikeNumFor 返回该玩家按服务器本地日期计算的今日剩余点赞次数
// 日期与 player_login/last_login_date 使用相同口径，存储不可用或日期已过时按新的一天处理
//
// GardenLeftLikeNumFor returns the viewer's remaining likes for the current server-local day
// The date follows the same server-local convention as player_login/last_login_date, with missing storage or expired dates treated as a new day
func (e *Engine) GardenLeftLikeNumFor(pid uint32) uint32 {
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	e.invMu.Lock()
	st := e.loadGarden(pid)
	e.invMu.Unlock()
	if st.DailyLikeDate != time.Now().Format("2006-01-02") {
		return uint32(gardenDailyLikeLimit)
	}
	if st.DailyLikeCount <= 0 {
		return uint32(gardenDailyLikeLimit)
	}
	if st.DailyLikeCount >= gardenDailyLikeLimit {
		return 0
	}
	return uint32(gardenDailyLikeLimit - st.DailyLikeCount)
}

// SetGardenLikeDateForTest 允许测试固定点赞日期以验证跨天重置
//
// SetGardenLikeDateForTest pins the like date in tests so date reset can be verified
func (e *Engine) SetGardenLikeDateForTest(pid uint32, date string) {
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	e.invMu.Lock()
	st := e.loadGarden(pid)
	st.DailyLikeDate = date
	e.saveGarden(pid, st)
	e.invMu.Unlock()
}

func (e *Engine) handleGardenLikeRecord(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadGarden(pid)
	record := make([]map[string]any, 0, len(st.LikeRecords))
	for _, r := range st.LikeRecords {
		record = append(record, r.toProtoMap())
	}
	_ = sess.SendJSON(2206, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"record": record,
	})
}

func (e *Engine) handleHandingFurniture(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	itemID := readUint32Field(req, "itemId")
	if itemID == 0 {
		_ = sess.SendJSON(2508, pkt.Head.PacketID, map[string]any{"status": "StatusCode_BAD_REQ", "furnitureId": "0"})
		return
	}

	// 2507 的实例号从目标花园分配，避免不同玩家的计数器产生撞号
	// 手持实例仍存在操作者自己的花园里但记录目标花园，登记本身不扣背包
	// 可用数量 = 背包数量 - 本花园里自己已摆放的数量 - 自己手持的数量，背包不减少所以必须在这里挡住超出持有量的重复取出
	//
	// 2507 allocates instance IDs from the target garden so separate player counters cannot collide
	// The handheld entry stays in the operator's garden but records the target garden, and registration never deducts from the pack
	// The available count is the pack count minus what the player already placed in this garden minus what they hold, so this check stops repeated take-out beyond the owned total
	ownerPID := e.gardenOwnerForSession(sess, pid)
	e.lockGardenPlayers(pid, ownerPID)
	defer e.unlockGardenPlayers(pid, ownerPID)
	e.invMu.Lock()
	ownerState := e.loadGarden(ownerPID)
	operatorState := &ownerState
	if ownerPID != pid {
		held := e.loadGarden(pid)
		operatorState = &held
	}
	owned := e.loadInventory(pid)[itemID]
	placedByMe := int64(gardenPlacedCountBy(ownerState.Furniture, ownerPID, pid, itemID))
	heldByMe := int64(gardenHandingCountBy(operatorState.Handing, itemID))
	if owned-placedByMe-heldByMe <= 0 {
		e.invMu.Unlock()
		_ = sess.SendJSON(2508, pkt.Head.PacketID, map[string]any{"status": statusItemNotEnough, "furnitureId": "0"})
		return
	}
	ownerState.NextFurnitureID++
	fid := ownerState.NextFurnitureID
	operatorState.Handing = append(operatorState.Handing, GardenFurnitureItem{
		FurnitureID:     fid,
		FurnitureItemID: itemID,
		HandingOwnerPID: ownerPID,
	})
	if ownerPID == pid {
		e.saveGarden(pid, ownerState)
	} else {
		e.saveGarden(ownerPID, ownerState)
		e.saveGarden(pid, *operatorState)
	}
	e.invMu.Unlock()

	_ = sess.SendJSON(2508, pkt.Head.PacketID, map[string]any{
		"status":      "StatusCode_OK",
		"furnitureId": strconv.FormatInt(fid, 10),
	})
}

func (e *Engine) handleTakeOutHandingFurniture(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	fid := readInt64Field(req, "furnitureId")

	// 2509 只把实例从手持移回背包，摆放模型里背包数量从未减少，所以这里不再发放道具
	// 找不到编号时拒绝且不改变任何状态
	//
	// 2509 only moves the instance from the hand back to the pack, and the pack count never shrank under the placement ledger, so no item is granted here
	// Unknown IDs are rejected without changing any state
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	e.invMu.Lock()
	st := e.loadGarden(pid)
	removedIndex := -1
	for i := range st.Handing {
		if st.Handing[i].FurnitureID == fid {
			removedIndex = i
			break
		}
	}
	if fid == 0 || removedIndex < 0 {
		e.invMu.Unlock()
		_ = sess.SendJSON(2510, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FURNITURE_NOT_EXIST", "furnitureId": strconv.FormatInt(fid, 10)})
		return
	}
	st.Handing = append(st.Handing[:removedIndex], st.Handing[removedIndex+1:]...)
	e.saveGarden(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(2510, pkt.Head.PacketID, map[string]any{
		"status":      "StatusCode_OK",
		"furnitureId": strconv.FormatInt(fid, 10),
	})
}

func (e *Engine) handleGardenFurnitureRemoveAll(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	e.invMu.Lock()
	st := e.loadGarden(pid)
	st.Furniture = nil
	e.saveGarden(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(2612, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	e.broadcastGardenNotice(sess, 2614, map[string]any{
		"status":             "StatusCode_OK",
		"player_id":          pid,
		"furniturePointNum":  uint32(0),
		"new_furniture_list": []map[string]any{},
	})
}

func (e *Engine) handleGardenFurnitureSave(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	schemeID := readUint32Field(req, "scheme_id")

	e.invMu.Lock()
	st := e.loadGarden(pid)
	sc := st.Schemes[schemeID]
	sc.SchemeID = schemeID
	// 方案只保存房主自己的家具，访客临时摆放的家具不能写进房主的方案
	// The scheme keeps only the owner's own furniture, and visitor-placed furniture never enters the owner's scheme
	sc.Furniture = make([]GardenFurnitureItem, 0, len(st.Furniture))
	for _, item := range st.Furniture {
		if gardenPlacerPID(item, pid) != pid {
			continue
		}
		sc.Furniture = append(sc.Furniture, item)
	}
	st.Schemes[schemeID] = sc
	e.saveGarden(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(2616, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"scheme_id": schemeID,
	})
}

func (e *Engine) handleGardenFurnitureApplyScheme(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	schemeID := readUint32Field(req, "scheme_id")

	e.invMu.Lock()
	st := e.loadGarden(pid)
	sc := st.Schemes[schemeID]
	// 应用方案只替换房主自己的家具，访客临时摆放的家具原样保留，避免切换方案吞掉访客的家具
	// Applying a scheme only replaces the owner's own furniture, while visitor-placed furniture is kept so a scheme switch cannot swallow a visitor's item
	applied := append([]GardenFurnitureItem(nil), sc.Furniture...)
	for _, item := range st.Furniture {
		if gardenPlacerPID(item, pid) == pid {
			continue
		}
		applied = append(applied, item)
	}
	st.Furniture = applied
	e.saveGarden(pid, st)
	e.invMu.Unlock()

	list := make([]map[string]any, 0, len(st.Furniture))
	for _, f := range st.Furniture {
		list = append(list, f.toProtoMap())
	}
	_ = sess.SendJSON(2618, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"scheme_id": schemeID,
	})
	e.broadcastGardenNotice(sess, 2614, map[string]any{
		"status":             "StatusCode_OK",
		"player_id":          pid,
		"furniturePointNum":  uint32(len(list)),
		"new_furniture_list": list,
	})
}

func (e *Engine) handleGardenSchemeFurnitureList(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	schemeID := readUint32Field(req, "scheme_id")

	st := e.loadGarden(pid)
	sc := st.Schemes[schemeID]
	ids := make([]uint32, 0, len(sc.Furniture))
	for _, f := range sc.Furniture {
		ids = append(ids, f.FurnitureItemID)
	}
	_ = sess.SendJSON(2620, pkt.Head.PacketID, map[string]any{
		"status":          "StatusCode_OK",
		"scheme_id":       schemeID,
		"furnitureItemId": ids,
	})
}

func (e *Engine) handleGardenFurnitureSchemeSetName(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	schemeID := readUint32Field(req, "scheme_id")
	name, _ := req["name"].(string)

	e.invMu.Lock()
	st := e.loadGarden(pid)
	sc := st.Schemes[schemeID]
	sc.SchemeID = schemeID
	sc.Name = name
	st.Schemes[schemeID] = sc
	e.saveGarden(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(2622, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"scheme_id": schemeID,
		"name":      name,
	})
}

func (e *Engine) handleGardenFurnitureScheme(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadGarden(pid)
	schemes := make(map[string]any, len(st.Schemes))
	for id, sc := range st.Schemes {
		schemes[strconv.FormatUint(uint64(id), 10)] = sc.Name
	}
	_ = sess.SendJSON(2624, pkt.Head.PacketID, map[string]any{
		"status":  "StatusCode_OK",
		"schemes": schemes,
	})
}

// buildGardenPlacedCharacterProto 把入驻记录转换成 ScenePlacedCharacter 载荷
// 外观复用 1016 玩家同步使用的 buildSceneOutfitPreset，角色不在档案中时按静态配置生成默认外观
// 客户端收到带完整外观的 character 后才能通过 UpdateFashion 渲染头发、身体与时装
//
// buildGardenPlacedCharacterProto converts one placement record into a ScenePlacedCharacter payload
// The outfit reuses buildSceneOutfitPreset from 1016 player sync and falls back to static-config defaults when the character is missing
// The client needs that complete outfit to render hair, body, and fashion through UpdateFashion
func (e *Engine) buildGardenPlacedCharacterProto(ownerPID uint32, rec GardenPlacedCharacter) map[string]any {
	if rec.CharacterID == 0 {
		return nil
	}
	lookPID := rec.PlacerPID
	if lookPID == 0 {
		lookPID = ownerPID
	}
	ch, owned := e.loadCharacters(lookPID)[rec.CharacterID]
	if !owned {
		ch = e.defaultCharacterState(rec.CharacterID)
	}
	return map[string]any{
		"character_id": rec.CharacterID,
		"outfitPreset": e.buildSceneOutfitPreset(lookPID, ch),
		"furniture_id": strconv.FormatInt(rec.FurnitureID, 10),
		"seat_id":      rec.SeatID,
	}
}

// buildGardenPlacedCharactersProto 构造 1016.placedCharacters 全量快照
// 旧存档只有 placed_chars 布尔集合，这里按角色编号补齐默认外观与零值坐席
//
// buildGardenPlacedCharactersProto builds the full 1016.placedCharacters snapshot
// Legacy saves only carry the placed_chars boolean set, so each ID gets a default outfit and zero seat here
func (e *Engine) buildGardenPlacedCharactersProto(ownerPID uint32, st GardenState) []map[string]any {
	ids := make([]uint32, 0, len(st.PlacedChars))
	for charID, placed := range st.PlacedChars {
		if placed && charID != 0 {
			ids = append(ids, charID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]map[string]any, 0, len(ids))
	for _, charID := range ids {
		rec, ok := st.PlacedCharDetails[charID]
		if !ok || rec.CharacterID == 0 {
			rec = GardenPlacedCharacter{CharacterID: charID}
		}
		if entry := e.buildGardenPlacedCharacterProto(ownerPID, rec); entry != nil {
			out = append(out, entry)
		}
	}
	return out
}

func (e *Engine) handleGardenPlaceCharacter(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	charID := readUint32Field(req, "character_id")
	furnID := readInt64Field(req, "furniture_id")
	seatID := int32(readInt64Field(req, "seat_id"))
	isRemove, _ := req["is_remove"].(bool)
	rec := GardenPlacedCharacter{
		CharacterID: charID,
		FurnitureID: furnID,
		SeatID:      seatID,
		PlacerPID:   pid,
	}

	e.invMu.Lock()
	st := e.loadGarden(pid)
	if isRemove {
		delete(st.PlacedChars, charID)
		delete(st.PlacedCharDetails, charID)
	} else if charID != 0 {
		st.PlacedChars[charID] = true
		st.PlacedCharDetails[charID] = rec
	}
	e.saveGarden(pid, st)
	e.invMu.Unlock()

	// 2626 GardenPlaceCharacterRsp 的权威描述符没有外观字段，外观由 2628 与 1016 下发
	// The authoritative 2626 GardenPlaceCharacterRsp descriptor has no appearance field, so appearance is delivered through 2628 and 1016
	_ = sess.SendJSON(2626, pkt.Head.PacketID, map[string]any{
		"status":       "StatusCode_OK",
		"character_id": charID,
		"furniture_id": strconv.FormatInt(furnID, 10),
		"seat_id":      seatID,
		"is_remove":    isRemove,
	})
	notice := map[string]any{"status": "StatusCode_OK"}
	if isRemove {
		notice["remove_character_id"] = charID
	} else if character := e.buildGardenPlacedCharacterProto(pid, rec); character != nil {
		notice["character"] = character
	}
	e.broadcastGardenNotice(sess, 2628, notice)
}

func (e *Engine) handleSetRoomDecor(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	var decors []map[string]any
	if list, ok := req["decor_list"].([]any); ok {
		for _, d := range list {
			if dm, ok := d.(map[string]any); ok {
				decors = append(decors, dm)
			}
		}
	}

	e.invMu.Lock()
	st := e.loadGarden(pid)
	st.RoomDecors = decors
	e.saveGarden(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(2748, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	e.broadcastGardenNotice(sess, 2750, map[string]any{
		"status":     "StatusCode_OK",
		"decor_list": decors,
	})
}

// cleanupVisitorFurnitureOnLeave 在玩家离开频道时移除其在该频道花园里临时摆放的家具
// 频道解析不到房主或房主就是离开者时直接返回，移除后按件向该频道广播 1698
// 摆放模型里家具道具在摆放时并未从背包扣除，因此这里只删除记录，不再重复发放道具
// 离开时仍留在 Handing 里的实例保留不动，2509 在任何频道都能把它放回背包
//
// cleanupVisitorFurnitureOnLeave removes the furniture a player placed temporarily in a channel's garden when that player leaves
// It returns when the channel resolves to no owner or to the leaving player, and broadcasts one 1698 per removed instance afterwards
// Placement never deducted the item from the pack, so the cleanup only deletes records and never grants an item a second time
// Instances still held in Handing stay untouched, and 2509 can return them to the pack from any channel
func (e *Engine) cleanupVisitorFurnitureOnLeave(sceneID, channelID, pid uint32) {
	if pid == 0 {
		return
	}
	ownerPID := e.worldInteract.resolveGardenOwnerPID(e, pid, sceneID, channelID)
	if ownerPID == 0 || ownerPID == pid {
		return
	}
	e.lockGardenPlayers(pid, ownerPID)
	e.invMu.Lock()
	ownerState := e.loadGarden(ownerPID)
	removed := make([]GardenFurnitureItem, 0)
	kept := make([]GardenFurnitureItem, 0, len(ownerState.Furniture))
	for _, item := range ownerState.Furniture {
		if item.PlacerPID == pid {
			removed = append(removed, item)
			continue
		}
		kept = append(kept, item)
	}
	if len(removed) == 0 {
		e.invMu.Unlock()
		e.unlockGardenPlayers(pid, ownerPID)
		return
	}
	ownerState.Furniture = kept
	e.saveGarden(ownerPID, ownerState)
	e.invMu.Unlock()
	e.unlockGardenPlayers(pid, ownerPID)

	// 先解锁再广播与推送，持锁期间不写会话
	// Broadcast and push only after both locks are released so no session write happens under a lock
	peers := e.scenes.Peers(sceneID, channelID, 0)
	for _, item := range removed {
		notice := map[string]any{
			"status":       "StatusCode_OK",
			"furniture_id": strconv.FormatInt(item.FurnitureID, 10),
			"item_id":      item.FurnitureItemID,
		}
		for _, peer := range peers {
			_ = peer.SendJSON(1698, 0, notice)
		}
	}
	// 已摆放数量按件减少，离开者仍在线时同步客户端的保留计数
	// The placed count shrinks per instance, and the leaving player's reserved count is synchronized while they are still online
	sess, online := e.getOnlineSession(pid)
	if !online || sess == nil {
		return
	}
	perItem := make(map[uint32]int64, len(removed))
	order := make([]uint32, 0, len(removed))
	for _, item := range removed {
		if _, seen := perItem[item.FurnitureItemID]; !seen {
			order = append(order, item.FurnitureItemID)
		}
		perItem[item.FurnitureItemID]++
	}
	for _, itemID := range order {
		e.pushFurnitureItemPlacedDelta(sess, itemID, perItem[itemID])
	}
}

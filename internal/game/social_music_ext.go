// 本文件实现好友关系操作、亲密度赠礼、篝火、私聊记录、乐器演奏与心愿单协议
// 间隙探索（Interval）的状态机在 world_dungeon.go，本文件只保留好友列表供其推送好友间隙变化
// 状态以 JSON 持久化到 player_kv（namespace="social_ext"），保证 SQLite 与 MySQL 一致
//
// This file implements friend relationship actions, intimacy gifting, campfires, private chat history, musical performance, and wish list handlers
// The interval exploration state machine lives in world_dungeon.go, and this file only keeps the friend list it uses to push gap changes
// State is persisted as JSON in player_kv (namespace="social_ext") via store.Store for SQLite/MySQL parity
package game

import (
	"context"
	"encoding/json"
	"time"

	"openfield/internal/netx"
)

const (
	socialExtNamespace = "social_ext"
	socialExtKey       = "state_json"
)

// WishListEntry 保存玩家心愿单中的单个商店格子记录
//
// WishListEntry stores one shop grid item in a player's wish list
type WishListEntry struct {
	ShopID uint32 `json:"shop_id"`
	GridID uint32 `json:"grid_id"`
	PoolID uint32 `json:"pool_id"`
}

// SocialExtState 保存好友列表、黑名单、亲密度、篝火、当前乐器与心愿单
//
// SocialExtState stores friend/block lists, intimacy, campfires, equipped instrument, and wish list
type SocialExtState struct {
	Friends          map[uint32]bool   `json:"friends"`
	Applies          map[uint32]bool   `json:"applies"`
	SentApplies      map[uint32]bool   `json:"sent_applies"`
	Blocked          map[uint32]bool   `json:"blocked"`
	Intimacy         map[uint32]uint32 `json:"intimacy"`
	NextCampFireID   uint32            `json:"next_campfire_id"`
	MusicalInstID    int64             `json:"musical_inst_id"`
	WishList         []WishListEntry   `json:"wish_list"`
	WeekSendCount    uint32            `json:"week_send_count"`
	IntimacyGiftDay  string            `json:"intimacy_gift_day"`
	IntimacyGiftSent uint32            `json:"intimacy_gift_sent"`
}

func (e *Engine) loadSocialExt(pid uint32) SocialExtState {
	st := SocialExtState{
		Friends:        make(map[uint32]bool),
		Applies:        make(map[uint32]bool),
		SentApplies:    make(map[uint32]bool),
		Blocked:        make(map[uint32]bool),
		Intimacy:       make(map[uint32]uint32),
		NextCampFireID: 1,
	}
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, socialExtNamespace, socialExtKey); err == nil && raw != "" {
			if err := json.Unmarshal([]byte(raw), &st); err == nil {
				if st.Friends == nil {
					st.Friends = make(map[uint32]bool)
				}
				if st.Applies == nil {
					st.Applies = make(map[uint32]bool)
				}
				if st.SentApplies == nil {
					st.SentApplies = make(map[uint32]bool)
				}
				if st.Blocked == nil {
					st.Blocked = make(map[uint32]bool)
				}
				if st.Intimacy == nil {
					st.Intimacy = make(map[uint32]uint32)
				}
				if st.NextCampFireID == 0 {
					st.NextCampFireID = 1
				}
			}
		}
	}
	return st
}

func (e *Engine) saveSocialExt(pid uint32, st SocialExtState) {
	if e.store == nil || pid == 0 {
		return
	}
	if raw, err := json.Marshal(st); err == nil {
		_ = e.store.SetArchiveKV(context.Background(), pid, socialExtNamespace, socialExtKey, string(raw))
	}
}

func (e *Engine) handleFriendAdd(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	tid := readUint32Field(req, "player_id")
	if tid == 0 || tid == pid {
		_ = sess.SendJSON(1730, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FRIEND_ADD_FAIL"})
		return
	}
	// 虚拟好友不接受申请也不写好友存档，直接回成功并补发一条接受通知，让客户端立即显示为好友
	//
	// The virtual friend accepts no real apply and writes no friend archive, so the reply reports success and an accept notice makes the client show it as a friend at once
	if isVirtualFriendPID(tid) {
		_ = sess.SendJSON(1730, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
		_ = sess.SendJSON(1738, 0, map[string]any{
			"status":         "StatusCode_OK",
			"type":           "FriendHandleType_ADD",
			"targetPlayerId": VirtualFriendPID,
		})
		e.sendVirtualFriendMessage(sess, pid, e.chatConsoleText("chat_console_contact_added"))
		return
	}

	e.invMu.Lock()
	mySt := e.loadSocialExt(pid)
	targetSt := e.loadSocialExt(tid)
	if targetSt.Blocked[pid] {
		e.invMu.Unlock()
		_ = sess.SendJSON(1730, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FRIEND_BLACK"})
		return
	}
	if targetSt.Friends[pid] {
		e.invMu.Unlock()
		_ = sess.SendJSON(1730, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FRIEND_EXIST"})
		return
	}
	if targetSt.Applies[pid] {
		e.invMu.Unlock()
		_ = sess.SendJSON(1730, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FRIEND_APPLY_EXIST"})
		return
	}
	targetSt.Applies[pid] = true
	mySt.SentApplies[tid] = true
	e.saveSocialExt(pid, mySt)
	e.saveSocialExt(tid, targetSt)
	e.invMu.Unlock()

	_ = sess.SendJSON(1730, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	if targetSess, ok := e.getOnlineSession(tid); ok && targetSess != nil {
		_ = targetSess.SendJSON(1738, 0, map[string]any{
			"status":         "StatusCode_OK",
			"type":           "FriendHandleType_APPLY",
			"targetPlayerId": pid,
		})
	}
}

func (e *Engine) handleFriendDel(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	tid := readUint32Field(req, "player_id")
	// 虚拟好友是内置只读联系人，删除请求返回失败并补一条说明，好友列表下次刷新仍会保留它
	//
	// The virtual friend is a built-in read-only contact, so a delete request fails with an explanation and the next friend list refresh still keeps it
	if isVirtualFriendPID(tid) {
		_ = sess.SendJSON(1732, pkt.Head.PacketID, map[string]any{"status": "StatusCode_BAD_REQ"})
		e.sendVirtualFriendMessage(sess, pid, e.chatConsoleText("chat_console_contact_locked"))
		return
	}
	e.invMu.Lock()
	st := e.loadSocialExt(pid)
	delete(st.Friends, tid)
	delete(st.SentApplies, tid)
	delete(st.Applies, tid)
	e.saveSocialExt(pid, st)
	if tid != 0 {
		tst := e.loadSocialExt(tid)
		delete(tst.Friends, pid)
		delete(tst.SentApplies, pid)
		delete(tst.Applies, pid)
		e.saveSocialExt(tid, tst)
	}
	e.invMu.Unlock()
	_ = sess.SendJSON(1732, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
}

func (e *Engine) handleFriendBlack(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	tid := readUint32Field(req, "player_id")
	isRemove, _ := req["isRemove"].(bool)
	// 虚拟好友不在黑名单中，拉黑请求返回失败并补一条说明，取消拉黑按成功处理且不写存档
	//
	// The virtual friend is never in the block list, so blocking it fails with an explanation while unblocking succeeds without any archive write
	if isVirtualFriendPID(tid) {
		status := "StatusCode_BAD_REQ"
		if isRemove {
			status = "StatusCode_OK"
		} else {
			e.sendVirtualFriendMessage(sess, pid, e.chatConsoleText("chat_console_contact_locked"))
		}
		_ = sess.SendJSON(1734, pkt.Head.PacketID, map[string]any{"status": status})
		return
	}
	e.invMu.Lock()
	st := e.loadSocialExt(pid)
	if isRemove {
		delete(st.Blocked, tid)
	} else if tid != 0 {
		st.Blocked[tid] = true
		delete(st.Friends, tid)
		delete(st.Applies, tid)
		delete(st.SentApplies, tid)
		tst := e.loadSocialExt(tid)
		delete(tst.Friends, pid)
		delete(tst.Applies, pid)
		delete(tst.SentApplies, pid)
		e.saveSocialExt(tid, tst)
	}
	e.saveSocialExt(pid, st)
	e.invMu.Unlock()
	_ = sess.SendJSON(1734, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
}

func (e *Engine) handleFriendHandle(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	tid := readUint32Field(req, "player_id")
	isAgree, _ := req["isAgree"].(bool)

	// 伪造发往虚拟好友的处理请求不写好友存档，直接回成功，避免把虚拟编号持久化成真实好友
	//
	// A crafted handle request aimed at the virtual friend writes no friend archive and replies success, so the virtual ID never becomes a persisted friend
	if isVirtualFriendPID(tid) {
		_ = sess.SendJSON(1736, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
		return
	}

	e.invMu.Lock()
	st := e.loadSocialExt(pid)
	delete(st.Applies, tid)
	delete(st.SentApplies, tid)
	if isAgree && tid != 0 {
		st.Friends[tid] = true
		tst := e.loadSocialExt(tid)
		delete(tst.Applies, pid)
		delete(tst.SentApplies, pid)
		tst.Friends[pid] = true
		e.saveSocialExt(tid, tst)
	}
	e.saveSocialExt(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1736, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	if isAgree && tid != 0 {
		if targetSess, ok := e.getOnlineSession(tid); ok && targetSess != nil {
			_ = targetSess.SendJSON(1738, 0, map[string]any{
				"status":         "StatusCode_OK",
				"type":           "FriendHandleType_ADD",
				"targetPlayerId": pid,
			})
		}
	}
}

func (e *Engine) handleSetFriendExtInfo(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	out := map[string]any{
		"status":   "StatusCode_OK",
		"playerId": readUint32Field(req, "playerId"),
	}
	if d, ok := req["data"]; ok {
		out["data"] = d
	}
	_ = sess.SendJSON(1782, pkt.Head.PacketID, out)
}

func (e *Engine) handlePrivateChatMsgRecord(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	targetPID := readUint32Field(req, "targetPlayerId")
	e.chatMu.RLock()
	recs := append([]map[string]any(nil), e.privChatHist[privateChatKey(pid, targetPID)]...)
	e.chatMu.RUnlock()
	if recs == nil {
		recs = []map[string]any{}
	}
	_ = sess.SendJSON(2014, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"msgRecord": recs,
	})
}

func (e *Engine) handleUseItemFriendIntimacy(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	itemID := readUint32Field(req, "item_id")
	fid := readUint32Field(req, "friend_id")
	if itemID == 0 || fid == 0 {
		_ = sess.SendJSON(2652, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_BAD_REQ", "friend_id": fid, "intimacy": uint32(0),
		})
		return
	}
	// 虚拟好友没有可累计的亲密度，赠礼请求直接拒绝且不消耗道具，避免在存档里留下虚拟编号
	//
	// The virtual friend has no intimacy to accumulate, so a gift request is rejected without consuming the item and leaves no virtual ID in storage
	if isVirtualFriendPID(fid) {
		_ = sess.SendJSON(2652, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_BAD_REQ", "friend_id": fid, "intimacy": uint32(0),
		})
		return
	}
	if itemID != 0 {
		_, _ = e.ConsumeItem(pid, itemID, 1)
	}
	e.invMu.Lock()
	st := e.loadSocialExt(pid)
	st.Intimacy[fid] += 10
	val := st.Intimacy[fid]
	today := time.Now().Format("2006-01-02")
	if st.IntimacyGiftDay != today {
		st.IntimacyGiftDay = today
		st.IntimacyGiftSent = 0
	}
	st.IntimacyGiftSent++
	dayCount := st.IntimacyGiftSent
	e.saveSocialExt(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(2652, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"friend_id": fid,
		"intimacy":  val,
	})
	// 赠礼成功后向本人推送当日赠礼次数，供客户端限制每日赠礼入口
	// A successful gift pushes today's gift count to the buyer so the client can gate the daily gift entry
	_ = sess.SendJSON(2658, 0, map[string]any{"status": "StatusCode_OK", "count": dayCount})
}

func (e *Engine) broadcastMusicalSync(sess *netx.Session, pid uint32, playerPayload map[string]any) {
	sceneID, channelID := sess.Location()
	if sceneID == 0 {
		return
	}
	if _, ok := playerPayload["player_id"]; !ok && len(playerPayload) > 0 {
		playerPayload["player_id"] = pid
	}
	notice := map[string]any{
		"status": "StatusCode_OK",
		"data": []map[string]any{
			{
				"player_id": pid,
				"serverData": []map[string]any{
					{
						"action_type": "SceneActionType_UPDATE_MUSICAL_ITEM",
						"player":      playerPayload,
					},
				},
			},
		},
	}
	peers := e.scenes.Peers(sceneID, channelID, 0)
	for _, peer := range peers {
		_ = peer.SendJSON(1208, 0, notice)
	}
}

// musicalItemSourceName 把乐器来源枚举归一化为协议枚举名
// protojson 请求通常带枚举名字符串，这里同时兼容客户端直接提交数字 0/1 的情况
//
// musicalItemSourceName normalizes the musical item source enum to its protocol name
// Requests normally carry the enum name under protojson, while numeric 0/1 values are accepted as well
func musicalItemSourceName(v any) string {
	switch n := v.(type) {
	case string:
		if n == "MusicalItemSource_Furniture" || n == "Furniture" || n == "1" {
			return "MusicalItemSource_Furniture"
		}
	case float64:
		if n == 1 {
			return "MusicalItemSource_Furniture"
		}
	case int:
		if n == 1 {
			return "MusicalItemSource_Furniture"
		}
	case uint32:
		if n == 1 {
			return "MusicalItemSource_Furniture"
		}
	}
	return "MusicalItemSource_Self"
}

func (e *Engine) handleChangeMusicalItem(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	instID := readInt64Field(req, "musical_item_instance_id")
	if instID == 0 {
		instID = readInt64Field(req, "musicalItemInstanceId")
	}
	sourceName := musicalItemSourceName(req["source"])
	var musicalItemID uint32
	if instID > 0 {
		musicalItemID = uint32(instID)
		// 家具来源携带的是频道内摆放实例的编号，真实乐器物品号要从频道对应的花园读取
		// 他人频道读房主花园，公共频道回退到操作者并遍历同频道玩家，避免按操作者自己的花园查找而挡掉访客
		// A furniture source carries the instance ID placed in the channel, so the real item ID comes from the channel garden
		// Another player's channel reads the owner's garden, and a public channel falls back to the operator while scanning peers, so visitors are not blocked by an operator-only lookup
		if sourceName == "MusicalItemSource_Furniture" {
			if item := e.worldInteract.findChannelFurnitureItem(e, sess, pid, instID); item != nil {
				musicalItemID = item.FurnitureItemID
			}
		}
	}

	e.invMu.Lock()
	st := e.loadSocialExt(pid)
	st.MusicalInstID = instID
	e.saveSocialExt(pid, st)
	e.invMu.Unlock()

	e.scenes.SetMusicalItem(sess.ID(), musicalItemID, instID, sourceName)

	out := map[string]any{
		"status":                   "StatusCode_OK",
		"source":                   sourceName,
		"musical_item_instance_id": instID,
		"musical_item_id":          musicalItemID,
	}
	_ = sess.SendJSON(2672, pkt.Head.PacketID, out)

	playerPayload := map[string]any{}
	if instID != 0 {
		playerPayload["player_id"] = pid
		playerPayload["musical_item_id"] = musicalItemID
		playerPayload["musical_item_instance_id"] = instID
		playerPayload["musical_item_source"] = sourceName
	}
	e.broadcastMusicalSync(sess, pid, playerPayload)
}

func (e *Engine) handlePlayMusicNote(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	noteID := readUint32Field(req, "music_note_id")
	if noteID == 0 {
		noteID = readUint32Field(req, "musicNoteId")
	}
	startTime := time.Now().UnixMilli()

	_ = sess.SendJSON(2674, pkt.Head.PacketID, map[string]any{
		"status":        "StatusCode_OK",
		"player_id":     pid,
		"music_note_id": noteID,
		"start_time":    startTime,
	})

	e.scenes.SetPlayingMusicNote(sess.ID(), noteID, startTime)

	playerPayload := map[string]any{}
	if live, ok := e.scenes.GetLiveState(sess.ID()); ok && live.MusicalItemInstID != 0 {
		playerPayload["musical_item_id"] = live.MusicalItemID
		playerPayload["musical_item_instance_id"] = live.MusicalItemInstID
		if live.MusicalItemSource != nil {
			playerPayload["musical_item_source"] = live.MusicalItemSource
		}
	}
	if noteID != 0 {
		playerPayload["playing_music_note"] = map[string]any{
			"music_note_id": noteID,
			"start_time":    startTime,
		}
	}
	e.broadcastMusicalSync(sess, pid, playerPayload)
}

func (e *Engine) handleWishListOperate(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	op, _ := req["operateType"].(string)
	shopID := readUint32Field(req, "shopId")
	gridID := readUint32Field(req, "gridId")

	e.invMu.Lock()
	st := e.loadSocialExt(pid)
	if op == "WishListOperateType_Delete" || op == "WishListOperateType_Remove" {
		filtered := st.WishList[:0]
		for _, w := range st.WishList {
			if w.ShopID != shopID || w.GridID != gridID {
				filtered = append(filtered, w)
			}
		}
		st.WishList = filtered
	} else if shopID != 0 {
		exists := false
		for _, w := range st.WishList {
			if w.ShopID == shopID && w.GridID == gridID {
				exists = true
				break
			}
		}
		if !exists {
			st.WishList = append(st.WishList, WishListEntry{ShopID: shopID, GridID: gridID})
		}
	}
	e.saveSocialExt(pid, st)
	e.invMu.Unlock()

	out := map[string]any{
		"status": "StatusCode_OK",
		"shopId": shopID,
		"gridId": gridID,
	}
	if op != "" {
		out["operateType"] = op
	}
	_ = sess.SendJSON(2682, pkt.Head.PacketID, out)
}

func (e *Engine) handleWishListByShopID(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadSocialExt(pid)
	_ = sess.SendJSON(2684, pkt.Head.PacketID, map[string]any{
		"status":        "StatusCode_OK",
		"info":          []map[string]any{},
		"weekSendCount": st.WeekSendCount,
	})
}

func (e *Engine) handleWishListByFriendID(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	targetID := readUint32Field(req, "playerId")
	if targetID == 0 {
		targetID = pid
	}
	st := e.loadSocialExt(targetID)
	list := make([]map[string]any, 0, len(st.WishList))
	for _, w := range st.WishList {
		list = append(list, map[string]any{
			"shopId": w.ShopID,
			"gridId": w.GridID,
			"poolId": w.PoolID,
		})
	}
	_ = sess.SendJSON(2686, pkt.Head.PacketID, map[string]any{
		"status":        "StatusCode_OK",
		"playerId":      targetID,
		"wishList":      list,
		"weekSendCount": st.WeekSendCount,
	})
}

func (e *Engine) handleWishListBuy(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	targetID := readUint32Field(req, "playerId")
	shopID := readUint32Field(req, "shopId")
	grid, _ := req["grids"].(map[string]any)
	if grid == nil {
		grid = map[string]any{
			"id":        shopID,
			"gridId":    readUint32Field(req, "gridId"),
			"poolId":    uint32(0),
			"poolIndex": uint32(0),
			"buyTimes":  uint32(0),
		}
	}
	e.invMu.Lock()
	st := e.loadSocialExt(pid)
	st.WeekSendCount++
	cnt := st.WeekSendCount
	e.saveSocialExt(pid, st)
	e.invMu.Unlock()

	out := map[string]any{
		"status":        "StatusCode_OK",
		"playerId":      targetID,
		"weekSendCount": cnt,
	}
	if info, ok := req["info"]; ok {
		out["info"] = info
	}
	_ = sess.SendJSON(2690, pkt.Head.PacketID, out)
	// 代买成功后向本人推送心愿单购买通知，回传商店编号与格子集合供客户端刷新展示
	// A successful wish-list purchase pushes a notice to the buyer with the shop ID and grids so the client can refresh display
	_ = sess.SendJSON(2688, 0, map[string]any{
		"status": "StatusCode_OK",
		"shopId": shopID,
		"grids":  grid,
	})
}

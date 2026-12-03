// 本文件实现玩家个人资料扩展（手机壁纸/手机壳/隐私开关）、世界等级管理、队长等级奖励、玩家能力与能力徽章协议
// 扩展状态持久化到统一存储接口的 player_kv（namespace="profile_ext"），兼容 SQLite 与 MySQL
//
// This file implements extended player profile settings (phone wallpaper/case/privacy), world level, captain level rewards, player abilities, and ability badges
// Extended state is persisted in player_kv (namespace="profile_ext") via store.Store for SQLite/MySQL portability
package game

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const (
	profileExtNamespace = "profile_ext"
	profileExtKey       = "state_json"
)

// ProfileExtState 保存玩家扩展资料、世界等级、已领等级奖励与能力等级
//
// ProfileExtState stores extended player preferences, world levels, claimed level rewards, and ability levels
type ProfileExtState struct {
	IsHideBirthday       bool                `json:"is_hide_birthday"`
	HideValue            uint32              `json:"hide_value"`
	WorldLevel           uint32              `json:"world_level"`
	UnlockWorldLevels    []uint32            `json:"unlock_world_levels"`
	RewardedLevels       []uint32            `json:"rewarded_levels"`
	Abilities            map[uint32]uint32   `json:"abilities"`
	ActiveBadgeBoxes     map[string]bool     `json:"active_badge_boxes"`
	BadgeActiveBoxes     map[uint32][]uint32 `json:"badge_active_boxes"`
	BadgePageRewarded    map[uint32]bool     `json:"badge_page_rewarded"`
	BadgeAchieveRewarded []uint32            `json:"badge_achieve_rewarded"`
}

func (e *Engine) loadProfileExt(pid uint32) ProfileExtState {
	maxWL := e.maxWorldLevel()
	allWLs := make([]uint32, 0, maxWL)
	for i := uint32(1); i <= maxWL; i++ {
		allWLs = append(allWLs, i)
	}
	st := ProfileExtState{
		WorldLevel:        maxWL,
		UnlockWorldLevels: allWLs,
		Abilities:         make(map[uint32]uint32),
		ActiveBadgeBoxes:  make(map[string]bool),
		BadgeActiveBoxes:  make(map[uint32][]uint32),
		BadgePageRewarded: make(map[uint32]bool),
	}
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, profileExtNamespace, profileExtKey); err == nil && raw != "" {
			if err := json.Unmarshal([]byte(raw), &st); err == nil {
				if st.WorldLevel == 0 || st.WorldLevel > maxWL {
					st.WorldLevel = maxWL
				}
				if len(st.UnlockWorldLevels) != len(allWLs) {
					st.UnlockWorldLevels = allWLs
				}
				if st.Abilities == nil {
					st.Abilities = make(map[uint32]uint32)
				}
				if st.ActiveBadgeBoxes == nil {
					st.ActiveBadgeBoxes = make(map[string]bool)
				}
				if st.BadgeActiveBoxes == nil {
					st.BadgeActiveBoxes = make(map[uint32][]uint32)
				}
				if st.BadgePageRewarded == nil {
					st.BadgePageRewarded = make(map[uint32]bool)
				}
			}
		}
	}
	return st
}

func (e *Engine) saveProfileExt(pid uint32, st ProfileExtState) error {
	if e.store == nil || pid == 0 {
		return nil
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return e.store.SetArchiveKV(context.Background(), pid, profileExtNamespace, profileExtKey, string(raw))
}

func (e *Engine) handleChangePhoneBackground(sess *netx.Session, pkt netx.Packet) {
	pid, name := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	bg := readUint32Field(req, "phoneBackground")
	profile := e.loadOrCreateProfile(pid, name)
	profile.PhoneBackground = bg
	if e.store != nil {
		_ = e.store.SavePlayer(context.Background(), profile)
	}
	_ = sess.SendJSON(1518, pkt.Head.PacketID, map[string]any{
		"status":          "StatusCode_OK",
		"phoneBackground": profile.PhoneBackground,
	})
}

func (e *Engine) handleChangePhoneCase(sess *netx.Session, pkt netx.Packet) {
	pid, name := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	pc := readUint32Field(req, "phoneCase")
	profile := e.loadOrCreateProfile(pid, name)
	profile.PhoneCase = pc
	if e.store != nil {
		_ = e.store.SavePlayer(context.Background(), profile)
	}
	_ = sess.SendJSON(1540, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"phoneCase": profile.PhoneCase,
	})
}

func (e *Engine) handleChangeIsHideBirthday(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	e.invMu.Lock()
	st := e.loadProfileExt(pid)
	st.IsHideBirthday = !st.IsHideBirthday
	e.saveProfileExt(pid, st)
	e.invMu.Unlock()
	_ = sess.SendJSON(2314, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
}

func (e *Engine) handleChangeHideType(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	e.invMu.Lock()
	st := e.loadProfileExt(pid)
	if v := readHideType(req["hide_type"]); v > 0 {
		st.HideValue ^= 1 << v
	}
	val := st.HideValue
	e.saveProfileExt(pid, st)
	e.invMu.Unlock()
	_ = sess.SendJSON(2318, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"hide_value": val,
	})
}

// readHideType 解析 2317.hide_type 枚举，protojson 会编码为 HideType_SIGN_Type 等名称字符串
// 同时兼容客户端直接使用数字 1/2/4 的请求，未知名称与零值返回 0 表示不改变隐私开关
//
// readHideType parses the 2317.hide_type enum, which protojson encodes as names such as HideType_SIGN_Type
// It also accepts numeric 1/2/4 requests and maps unknown names and zero to 0, meaning no privacy bit changes
func readHideType(v any) uint32 {
	if n := readUint32Field(map[string]any{"v": v}, "v"); n != 0 {
		return n
	}
	name, _ := v.(string)
	switch name {
	case "HideType_Account_Type":
		return 1
	case "HideType_SIGN_Type":
		return 2
	case "HideType_Abyss_Rank_Type":
		return 4
	default:
		return 0
	}
}

func (e *Engine) handleWorldLevelAchieveList(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadProfileExt(pid)
	var achieves []map[string]any
	if e.tables != nil {
		achieves = make([]map[string]any, 0, len(e.tables.WorldLevelAchieves))
		for _, aid := range e.tables.WorldLevelAchieves {
			achieves = append(achieves, map[string]any{
				"achieveId": aid,
				"count":     uint32(1),
			})
		}
	}
	_ = sess.SendJSON(1524, pkt.Head.PacketID, map[string]any{
		"status":            "StatusCode_OK",
		"achieves":          achieves,
		"unlockWorldLevels": st.UnlockWorldLevels,
	})
}

func (e *Engine) handleUnlockWorldLevel(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	wl := readUint32Field(req, "world_level")
	if wl == 0 {
		wl = 1
	}
	e.invMu.Lock()
	st := e.loadProfileExt(pid)
	exists := false
	for _, v := range st.UnlockWorldLevels {
		if v == wl {
			exists = true
			break
		}
	}
	if !exists {
		st.UnlockWorldLevels = append(st.UnlockWorldLevels, wl)
		sort.Slice(st.UnlockWorldLevels, func(i, j int) bool { return st.UnlockWorldLevels[i] < st.UnlockWorldLevels[j] })
	}
	st.WorldLevel = wl
	e.saveProfileExt(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1526, pkt.Head.PacketID, map[string]any{
		"status":      "StatusCode_OK",
		"world_level": wl,
	})
}

func (e *Engine) handleChangeWorldLevel(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	wl := readUint32Field(req, "world_level")
	if wl == 0 {
		wl = 1
	}
	e.invMu.Lock()
	st := e.loadProfileExt(pid)
	st.WorldLevel = wl
	e.saveProfileExt(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1528, pkt.Head.PacketID, map[string]any{
		"status":      "StatusCode_OK",
		"world_level": wl,
	})
}

func (e *Engine) handlePlayerLevelReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	lv := readUint32Field(req, "level")

	// 先读玩家真实等级，拒绝零值与超过真实等级的领奖请求，避免伪造等级逐档刷奖
	// Read the persisted real level first and reject zero or above-level claims so forged levels cannot farm rewards tier by tier
	actualLevel := uint32(0)
	if e.store != nil {
		if p, err := e.store.GetPlayer(context.Background(), pid); err == nil {
			actualLevel = p.Level
		}
	}
	if lv == 0 || lv > actualLevel {
		_ = sess.SendJSON(1532, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_Lv_Not_Enough",
			"level":  lv,
		})
		return
	}

	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	st := e.loadProfileExt(pid)
	for _, v := range st.RewardedLevels {
		if v == lv {
			_ = sess.SendJSON(1532, pkt.Head.PacketID, map[string]any{
				"status": "StatusCode_REPEAT_GET_REWARD",
				"level":  lv,
			})
			return
		}
	}
	// 发货成功才写入已领档位并落盘，写盘失败时撤销本次发货记录对应的内存状态
	// Grant rewards before recording the claimed tier, and leave the ledger untouched when persistence fails
	const rewardItemID, rewardCount = uint32(102), int64(100)
	if _, _, err := e.GrantItem(pid, rewardItemID, rewardCount); err != nil {
		_ = sess.SendJSON(1532, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_SYS_ERR",
			"level":  lv,
		})
		return
	}
	st.RewardedLevels = append(st.RewardedLevels, lv)
	sort.Slice(st.RewardedLevels, func(i, j int) bool { return st.RewardedLevels[i] < st.RewardedLevels[j] })
	if err := e.saveProfileExt(pid, st); err != nil {
		_ = sess.SendJSON(1532, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_SYS_ERR",
			"level":  lv,
		})
		return
	}
	_ = sess.SendJSON(1532, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"level":  lv,
		"items":  []map[string]any{e.buildSinglePackItem(rewardItemID, rewardCount)},
	})
}

func (e *Engine) handlePlayerAbilityList(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadProfileExt(pid)
	list := make([]map[string]any, 0, len(st.Abilities))
	for id, lv := range st.Abilities {
		list = append(list, map[string]any{
			"abilityId": id,
			"level":     lv,
		})
	}
	_ = sess.SendJSON(1612, pkt.Head.PacketID, map[string]any{
		"status":      "StatusCode_OK",
		"abilityList": list,
	})
}

func (e *Engine) handlePlayerAbilityLevelUp(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	aid := readUint32Field(req, "abilityId")

	e.invMu.Lock()
	st := e.loadProfileExt(pid)
	curLv := st.Abilities[aid]
	e.invMu.Unlock()
	newLv := curLv + 1

	var costItemID, prevRewardID, newRewardID uint32
	var costCount int64
	if e.tables != nil && len(e.tables.AbilityLevels) > 0 {
		levels, ok := e.tables.AbilityLevels[aid]
		if !ok {
			_ = sess.SendJSON(1614, pkt.Head.PacketID, map[string]any{
				"status": "StatusCode_CFG_NOT_FOUND",
			})
			return
		}
		cfg, ok := levels[newLv]
		if !ok {
			_ = sess.SendJSON(1614, pkt.Head.PacketID, map[string]any{
				"status": "StatusCode_ABILITY_LEVEL_LIMIT",
				"ability": map[string]any{
					"abilityId": aid,
					"level":     curLv,
				},
			})
			return
		}
		costItemID = cfg.CostItemID
		costCount = int64(cfg.CostCount)
		newRewardID = cfg.RewardItemID
		if prevCfg, ok := levels[curLv]; ok {
			prevRewardID = prevCfg.RewardItemID
		}
	}

	if costItemID != 0 && costCount > 0 {
		if ok, err := e.ConsumeItem(pid, costItemID, costCount); !ok || err != nil {
			_ = sess.SendJSON(1614, pkt.Head.PacketID, map[string]any{
				"status": "StatusCode_ITEM_NOT_ENOUGH",
				"ability": map[string]any{
					"abilityId": aid,
					"level":     curLv,
				},
			})
			return
		}
	}
	if prevRewardID != 0 {
		_, _ = e.ConsumeItem(pid, prevRewardID, 1)
	}

	e.invMu.Lock()
	st = e.loadProfileExt(pid)
	st.Abilities[aid] = newLv
	e.saveProfileExt(pid, st)
	e.invMu.Unlock()

	var items []map[string]any
	if newRewardID != 0 {
		_, _, _ = e.GrantItem(pid, newRewardID, 1)
		items = append(items, e.buildSinglePackItem(newRewardID, 1))
	}

	e.notifyAbilityUnlock(sess, aid)
	_ = sess.SendJSON(1614, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"ability": map[string]any{
			"abilityId": aid,
			"level":     newLv,
		},
		"items": items,
	})
}

// notifyAbilityUnlock 在能力升级成功后下发 1616，abilityId 使用 AbilityLevels 表的键
// 客户端把该 ID 作为配置字典键并刷新父节点红点，随后的 1614 回包写入新等级
//
// notifyAbilityUnlock pushes 1616 after a successful ability upgrade with abilityId taken from the AbilityLevels table key
// The client treats the ID as a config dictionary key and refreshes the parent red dot, while the following 1614 reply carries the new level
func (e *Engine) notifyAbilityUnlock(sess *netx.Session, abilityID uint32) {
	if sess == nil || abilityID == 0 {
		return
	}
	_ = sess.SendJSON(1616, 0, map[string]any{
		"status":    "StatusCode_OK",
		"abilityId": abilityID,
	})
}

func (e *Engine) badgeSceneOrder() []uint32 {
	if e.tables != nil && len(e.tables.BadgeAreaOrder) > 0 {
		return e.tables.BadgeAreaOrder
	}
	return []uint32{1, 2, 3, 4, 5, 1001, 1002, 1003}
}

func (e *Engine) handleAbilityBadgeList(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	sceneID := readUint32Field(req, "sceneId")
	if sceneID == 0 {
		sceneID = readUint32Field(req, "scene_id")
	}

	st := e.loadProfileExt(pid)
	sceneOrder := e.badgeSceneOrder()
	pages := make([]map[string]any, 0, len(sceneOrder))
	appendPage := func(sid uint32) {
		active := st.BadgeActiveBoxes[sid]
		if active == nil {
			active = []uint32{}
		}
		pages = append(pages, map[string]any{
			"page":         sid,
			"isReward":     st.BadgePageRewarded[sid],
			"activeBoxIds": active,
		})
	}
	if sceneID != 0 {
		for _, sid := range sceneOrder {
			if sid == sceneID {
				appendPage(sid)
				break
			}
		}
	} else {
		for _, sid := range sceneOrder {
			appendPage(sid)
		}
	}

	var achieves []map[string]any
	if e.tables != nil && len(e.tables.BadgeUnlockAchieves) > 0 {
		achieves = make([]map[string]any, 0, len(e.tables.BadgeUnlockAchieves))
		for _, aid := range e.tables.BadgeUnlockAchieves {
			cnt := uint32(1)
			if cond, ok := e.tables.Achieves[aid]; ok && cond.CountParam > 0 {
				cnt = cond.CountParam
			}
			achieves = append(achieves, map[string]any{
				"achieveId": aid,
				"count":     strconv.FormatUint(uint64(cnt), 10),
			})
		}
	}

	rewarded := st.BadgeAchieveRewarded
	if rewarded == nil {
		rewarded = []uint32{}
	}

	_ = sess.SendJSON(1632, pkt.Head.PacketID, map[string]any{
		"status":                       "StatusCode_OK",
		"abilityBadgePages":            pages,
		"abilityBadgeAchieves":         achieves,
		"abilityBadgeRewardAchieveIds": rewarded,
	})
}

func (e *Engine) handleAbilityBadgePageBoxActive(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	page := readUint32Field(req, "page")
	boxID := readUint32Field(req, "boxId")

	e.invMu.Lock()
	st := e.loadProfileExt(pid)
	for _, existing := range st.BadgeActiveBoxes[page] {
		if existing == boxID {
			e.invMu.Unlock()
			_ = sess.SendJSON(1634, pkt.Head.PacketID, map[string]any{
				"status": "StatusCode_OK",
				"page":   page,
				"boxId":  boxID,
			})
			return
		}
	}
	e.invMu.Unlock()

	var costItemID uint32
	var costCount int64
	if e.tables != nil {
		if nodes, ok := e.tables.BadgeNodes[page]; ok {
			if node, ok := nodes[boxID]; ok {
				costItemID = node.CostItemID
				costCount = int64(node.CostCount)
			}
		}
	}

	if costItemID != 0 && costCount > 0 {
		if ok, err := e.ConsumeItem(pid, costItemID, costCount); !ok || err != nil {
			_ = sess.SendJSON(1634, pkt.Head.PacketID, map[string]any{
				"status": "StatusCode_ITEM_NOT_ENOUGH",
				"page":   page,
				"boxId":  boxID,
			})
			return
		}
	}

	e.invMu.Lock()
	st = e.loadProfileExt(pid)
	st.BadgeActiveBoxes[page] = append(st.BadgeActiveBoxes[page], boxID)
	e.saveProfileExt(pid, st)
	e.invMu.Unlock()

	var granted []map[string]any
	if e.tables != nil {
		for _, rw := range e.tables.LaplaceTreeNodes[gamedata.LaplaceTreeNode{Page: page, Box: boxID}] {
			if rw.ItemID != 0 && rw.Count > 0 {
				_, _, _ = e.GrantItem(pid, rw.ItemID, int64(rw.Count))
				granted = append(granted, e.buildSinglePackItem(rw.ItemID, int64(rw.Count)))
			}
		}
	}

	_ = sess.SendJSON(1634, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"page":   page,
		"boxId":  boxID,
		"items":  granted,
	})
}

func (e *Engine) handleAbilityBadgePageReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	page := readUint32Field(req, "page")

	e.invMu.Lock()
	st := e.loadProfileExt(pid)
	if st.BadgePageRewarded[page] {
		e.invMu.Unlock()
		_ = sess.SendJSON(1636, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_ABILITY_BADGE_PAGE_REWARDED",
			"page":   page,
		})
		return
	}
	st.BadgePageRewarded[page] = true
	e.saveProfileExt(pid, st)
	e.invMu.Unlock()

	_, _, _ = e.GrantItem(pid, 110, 10)
	_ = sess.SendJSON(1636, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"page":   page,
		"items":  []map[string]any{e.buildSinglePackItem(110, 10)},
	})
}

func (e *Engine) handleAbilityBadgeAchieveReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)

	rawIDs, _ := req["achieveIds"].([]any)
	reqIDs := make([]uint32, 0, len(rawIDs))
	for _, v := range rawIDs {
		if f, ok := v.(float64); ok && f > 0 {
			reqIDs = append(reqIDs, uint32(f))
		}
	}

	e.invMu.Lock()
	st := e.loadProfileExt(pid)
	claimedSet := make(map[uint32]bool, len(st.BadgeAchieveRewarded))
	for _, id := range st.BadgeAchieveRewarded {
		claimedSet[id] = true
	}
	var newlyClaimed []uint32
	var grantIDs []uint32
	for _, aid := range reqIDs {
		if claimedSet[aid] {
			continue
		}
		var itemID uint32
		if e.tables != nil {
			itemID = e.tables.BadgeAchieveItem[aid]
		}
		if itemID == 0 {
			continue
		}
		claimedSet[aid] = true
		st.BadgeAchieveRewarded = append(st.BadgeAchieveRewarded, aid)
		newlyClaimed = append(newlyClaimed, aid)
		grantIDs = append(grantIDs, itemID)
	}
	if len(newlyClaimed) > 0 {
		e.saveProfileExt(pid, st)
	}
	e.invMu.Unlock()

	if len(newlyClaimed) == 0 {
		_ = sess.SendJSON(1638, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_ABILITY_BADGE_ACHIEVE_REWARDED",
		})
		return
	}

	granted := make([]map[string]any, 0, len(grantIDs))
	for _, itemID := range grantIDs {
		_, _, _ = e.GrantItem(pid, itemID, 1)
		granted = append(granted, e.buildSinglePackItem(itemID, 1))
	}

	_ = sess.SendJSON(1638, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"achieveIds": newlyClaimed,
		"items":      granted,
	})
}

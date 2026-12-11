// 本文件实现 OpenField 的背包道具持久化、在线玩家查询、道具发放（实时推送 1400 PackNotice）与场景传送管理接口
// 背包数据以 JSON 映射存入统一存储接口的 player_kv（namespace="inventory"），同时兼容 SQLite 与 MySQL 而无需变更表结构
//
// This file implements bag item persistence, online player listing, item granting (with live 1400 PackNotice push), and scene teleport helpers
// Inventory balances are stored as a JSON map in player_kv (namespace="inventory") through the unified store.Store interface for SQLite/MySQL portability
package game

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const (
	inventoryNamespace = "inventory"
	inventoryKey       = "items_json"
)

// OnlinePlayerInfo 描述控制台查询返回的在线玩家摘要信息
//
// OnlinePlayerInfo describes a summary of a currently online player for console inspection
type OnlinePlayerInfo struct {
	SessionID  uint64
	PlayerID   uint32
	PlayerName string
	SceneID    uint32
	ChannelID  uint32
	RemoteAddr string
}

// AccountSummary 描述控制台可查看的账号摘要信息
//
// AccountSummary describes a registered account summary for the server console
type AccountSummary struct {
	UID         uint32
	Username    string
	HasPassword bool
	Online      bool
}

func (e *Engine) registerOnlineSession(pid uint32, sess *netx.Session) {
	if pid == 0 {
		return
	}
	e.sessionsMu.Lock()
	prev := e.onlineByPID[pid]
	e.onlineByPID[pid] = sess
	e.sessionsMu.Unlock()

	// 同账号重复登录时踢下旧会话并广播离开场景，防止双开同号同时在线
	//
	// Kick the previous session when the same account logs in again to prevent duplicate concurrent logins
	if prev != nil && prev != sess {
		log.Printf("[game] kicking previous session=%d for duplicate login on pid=%d (new session=%d)", prev.ID(), pid, sess.ID())
		e.kickSession(prev, pid, "PlayerOfflineReason_ANOTHER_LOGIN")
	}
}

func (e *Engine) kickSession(target *netx.Session, pid uint32, reason string) {
	if target == nil {
		return
	}
	peers := e.scenes.Leave(target)
	// 与登录顶号路径保持一致：先解散多人动作、释放世界交互物，再广播离开事件
	//
	// Mirror the login takeover path by dissolving multiplayer actions and releasing world interactions before broadcasting the leave event
	oldScene, oldCh := target.Location()
	e.cancelMultiActionPartners(target, pid, oldScene, oldCh)
	e.worldInteract.ReleasePlayer(e, oldScene, oldCh, pid)
	e.scenes.BroadcastSceneAction(peers, pid, []map[string]any{
		{"action_type": "SceneActionType_LEAVE"},
	})
	_ = target.SendJSON(1010, 0, map[string]any{
		"status": "StatusCode_OK",
		"reason": reason,
	})
	// 冲刷已入队的 1010 后再关闭连接，保证客户端先收到下线原因
	//
	// Flush queued frames such as 1010 before closing so the client receives the offline reason
	target.FlushAndClose(500 * time.Millisecond)
}

// KickPlayer 主动踢下指定 UID 的在线会话
//
// KickPlayer disconnects an online player session with the given offline reason
func (e *Engine) KickPlayer(pid uint32, reason string) bool {
	if pid == 0 {
		return false
	}
	e.sessionsMu.Lock()
	prev, ok := e.onlineByPID[pid]
	if ok {
		delete(e.onlineByPID, pid)
	}
	e.sessionsMu.Unlock()
	if !ok || prev == nil {
		return false
	}
	e.kickSession(prev, pid, reason)
	return true
}

// CreateAccount 通过控制台创建带密码校验的合法账号
//
// CreateAccount creates a registered account with password verification from the console
func (e *Engine) CreateAccount(username, password string) (uint32, error) {
	acc, err := e.tokens.Register(username, password)
	if err != nil {
		return 0, err
	}
	return acc.UID, nil
}

// DeleteAccount 按 UID 删除指定账号并踢下其在线会话
//
// DeleteAccount deletes an account by UID and kicks any active session for that UID
func (e *Engine) DeleteAccount(uid uint32) (string, bool, error) {
	acc, err := e.tokens.DeleteAccountByUID(uid)
	if err != nil {
		return "", false, err
	}
	kicked := e.KickPlayer(uid, "PlayerOfflineReason_KICK")
	return acc.Username, kicked, nil
}

// ChangeAccountPassword 按 UID 修改账号密码、作废旧令牌并踢下在线会话
//
// ChangeAccountPassword updates an account password by UID, invalidates its old token, and kicks any active session
func (e *Engine) ChangeAccountPassword(uid uint32, newPassword string) (string, bool, error) {
	acc, err := e.tokens.ChangePasswordByUID(uid, newPassword)
	if err != nil {
		return "", false, err
	}
	kicked := e.KickPlayer(uid, "PlayerOfflineReason_KICK")
	return acc.Username, kicked, nil
}

// ListAccounts 返回所有已注册账号及在线状态摘要
//
// ListAccounts returns all registered accounts along with their online status
func (e *Engine) ListAccounts() ([]AccountSummary, error) {
	list, err := e.tokens.ListAccounts()
	if err != nil {
		return nil, err
	}
	e.sessionsMu.RLock()
	out := make([]AccountSummary, 0, len(list))
	for _, a := range list {
		_, online := e.onlineByPID[a.UID]
		out = append(out, AccountSummary{
			UID:         a.UID,
			Username:    a.Username,
			HasPassword: a.PasswordHash != "",
			Online:      online,
		})
	}
	e.sessionsMu.RUnlock()
	return out, nil
}

func (e *Engine) unregisterOnlineSession(pid uint32, sess *netx.Session) {
	if pid == 0 {
		return
	}
	e.sessionsMu.Lock()
	if cur, ok := e.onlineByPID[pid]; ok && cur == sess {
		delete(e.onlineByPID, pid)
	}
	e.sessionsMu.Unlock()
}

func (e *Engine) getOnlineSession(pid uint32) (*netx.Session, bool) {
	e.sessionsMu.RLock()
	sess, ok := e.onlineByPID[pid]
	e.sessionsMu.RUnlock()
	return sess, ok
}

// OnlinePlayers 返回按 PlayerID 升序排列的全部当前在线玩家摘要
//
// OnlinePlayers returns all currently connected authenticated players sorted by PlayerID
func (e *Engine) OnlinePlayers() []OnlinePlayerInfo {
	e.sessionsMu.RLock()
	list := make([]OnlinePlayerInfo, 0, len(e.onlineByPID))
	for pid, sess := range e.onlineByPID {
		_, name := sess.PlayerInfo()
		sc, ch := sess.Location()
		list = append(list, OnlinePlayerInfo{
			SessionID:  sess.ID(),
			PlayerID:   pid,
			PlayerName: name,
			SceneID:    sc,
			ChannelID:  ch,
			RemoteAddr: sess.RemoteAddr(),
		})
	}
	e.sessionsMu.RUnlock()
	sort.Slice(list, func(i, j int) bool { return list[i].PlayerID < list[j].PlayerID })
	return list
}

func (e *Engine) loadInventory(pid uint32) map[uint32]int64 {
	inv := make(map[uint32]int64)
	if e.store == nil || pid == 0 {
		return inv
	}
	raw, err := e.store.GetArchiveKV(context.Background(), pid, inventoryNamespace, inventoryKey)
	if err != nil || raw == "" {
		return inv
	}
	var strMap map[string]int64
	if err := json.Unmarshal([]byte(raw), &strMap); err != nil {
		return inv
	}
	for k, v := range strMap {
		if id, err := strconv.ParseUint(k, 10, 32); err == nil && v > 0 {
			inv[uint32(id)] = v
		}
	}
	return inv
}

func (e *Engine) saveInventory(pid uint32, inv map[uint32]int64) error {
	if e.store == nil || pid == 0 {
		return nil
	}
	strMap := make(map[string]int64, len(inv))
	for id, num := range inv {
		if num > 0 {
			strMap[strconv.FormatUint(uint64(id), 10)] = num
		}
	}
	raw, err := json.Marshal(strMap)
	if err != nil {
		return err
	}
	return e.store.SetArchiveKV(context.Background(), pid, inventoryNamespace, inventoryKey, string(raw))
}

func (e *Engine) buildPackNoticeItems(inv map[uint32]int64) []map[string]any {
	return e.buildPackNoticeItemsWithDye(inv, nil)
}

func (e *Engine) buildPackNoticeItemsForPlayer(pid uint32, inv map[uint32]int64) []map[string]any {
	st := e.loadDyeState(pid)
	return e.buildPackNoticeItemsWithDye(inv, &st)
}

func (e *Engine) buildPackNoticeItemsWithDye(inv map[uint32]int64, dyeState *OutfitDyeState) []map[string]any {
	if len(inv) == 0 {
		return nil
	}
	ids := make([]uint32, 0, len(inv))
	for id, num := range inv {
		if num > 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	items := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		items = append(items, e.buildSinglePackItemWithDye(id, inv[id], dyeState))
	}
	return items
}

func buildOutfitDyeSchemes(itemID uint32, dyeState *OutfitDyeState) []map[string]any {
	maxIdx := uint32(0)
	var byIdx map[uint32][]DyeRGBColor
	if dyeState != nil && dyeState.Schemes != nil {
		if m, ok := dyeState.Schemes[itemID]; ok && len(m) > 0 {
			byIdx = m
			for idx := range m {
				if idx > maxIdx {
					maxIdx = idx
				}
			}
		}
	}
	schemes := make([]map[string]any, maxIdx+1)
	for i := uint32(0); i <= maxIdx; i++ {
		entry := map[string]any{"isUnLock": true}
		if byIdx != nil {
			if colors := byIdx[i]; len(colors) > 0 {
				cList := make([]map[string]any, 0, len(colors))
				for _, c := range colors {
					cList = append(cList, c.toProtoMap())
				}
				entry["colors"] = cList
			}
		}
		schemes[i] = entry
	}
	return schemes
}

func (e *Engine) buildSinglePackItem(itemID uint32, totalNum int64) map[string]any {
	return e.buildSinglePackItemWithDye(itemID, totalNum, nil)
}

func (e *Engine) buildSinglePackItemWithDye(itemID uint32, totalNum int64, dyeState *OutfitDyeState) map[string]any {
	tag := ""
	if e.tables != nil {
		tag = e.tables.ItemTagForID(itemID)
	}
	if tag == "EBagItemTag_Fashion" {
		return map[string]any{
			"mainItem": map[string]any{
				"itemId":  itemID,
				"itemTag": tag,
				"outfit": map[string]any{
					"outfitId":   itemID,
					"dyeSchemes": buildOutfitDyeSchemes(itemID, dyeState),
				},
			},
		}
	}

	mainItem := map[string]any{"itemId": itemID}
	if tag != "" {
		mainItem["itemTag"] = tag
	}

	// 专属分支只使用静态配置可证实的编号，当前调用没有玩家实例上下文时省略实例号并告警
	// Specialized branches use only IDs proven by static configuration and omit instance IDs with a warning when player instance context is unavailable
	switch tag {
	case "EBagItemTag_Weapon":
		weaponID, ok := e.itemDetailWeaponID(itemID)
		if !ok {
			log.Printf("[game] skip weapon detail for item %d: Weapon configuration not found", itemID)
			return map[string]any{"mainItem": mainItem}
		}
		mainItem["weapon"] = map[string]any{"weaponId": weaponID}
		e.logMissingItemInstance(tag, itemID)
	case "EBagItemTag_Armor":
		armorID, ok := e.itemDetailArmorID(itemID)
		if !ok {
			log.Printf("[game] skip armor detail for item %d: Armor configuration not found", itemID)
			return map[string]any{"mainItem": mainItem}
		}
		mainItem["armor"] = map[string]any{"armorId": armorID}
		e.logMissingItemInstance(tag, itemID)
	case "EBagItemTag_Poster":
		posterID, ok := e.itemDetailPosterID(itemID)
		if !ok {
			log.Printf("[game] skip poster detail for item %d: Poster configuration not found", itemID)
			return map[string]any{"mainItem": mainItem}
		}
		mainItem["poster"] = map[string]any{"posterId": posterID}
		e.logMissingItemInstance(tag, itemID)
	case "EBagItemTag_Card":
		charID, ok := e.itemDetailCharacterID(itemID)
		if !ok {
			log.Printf("[game] skip character detail for item %d: Character configuration not found", itemID)
			return map[string]any{"mainItem": mainItem}
		}
		mainItem["character"] = map[string]any{"characterId": charID}
	case "EBagItemTag_Inscription":
		inscriptionID, ok := e.itemDetailInscriptionID(itemID)
		if !ok {
			log.Printf("[game] skip inscription detail for item %d: Inscription configuration not found", itemID)
			return map[string]any{"mainItem": mainItem}
		}
		mainItem["inscription"] = map[string]any{"inscriptionId": inscriptionID}
		e.logMissingItemInstance(tag, itemID)
	case "EBagItemTag_TreasureMap":
		if !e.itemDetailTreasureConfigured(itemID) {
			log.Printf("[game] skip treasure detail for item %d: Treasure configuration not found", itemID)
			return map[string]any{"mainItem": mainItem}
		}
		mainItem["treasure"] = map[string]any{"itemId": itemID}
		e.logMissingItemInstance(tag, itemID)
	case "EBagItemTag_Pet":
		if !e.itemDetailPetConfigured(itemID) {
			log.Printf("[game] skip pet detail for item %d: Pet configuration not found", itemID)
			return map[string]any{"mainItem": mainItem}
		}
		mainItem["pet"] = map[string]any{"itemId": itemID}
		e.logMissingItemInstance(tag, itemID)
	default:
		mainItem["baseItem"] = map[string]any{
			"itemId": itemID,
			"num":    strconv.FormatInt(totalNum, 10),
		}
	}
	return map[string]any{
		"mainItem": mainItem,
	}
}

// logMissingItemInstance 记录缺少玩家实例上下文的专属分支，提示调用方在需要真实实例时切换到玩家感知构造器
//
// logMissingItemInstance reports a specialized branch without player instance context so callers can choose the player-aware builder when a real instance is required
func (e *Engine) logMissingItemInstance(tag string, itemID uint32) {
	log.Printf("[game] item detail item=%d tag=%s omits instance id because no persisted player instance context is available", itemID, tag)
}

// itemDetailWeaponID 从 Weapon 配置索引解析武器编号，同时接受配置主键与 ItemID 作为输入
//
// itemDetailWeaponID resolves a weapon configuration ID from the Weapon indexes, accepting either the configuration key or ItemID
func (e *Engine) itemDetailWeaponID(itemID uint32) (uint32, bool) {
	if e.tables == nil || itemID == 0 {
		return 0, false
	}
	if def, ok := e.tables.Weapons[itemID]; ok && def.ID != 0 {
		return def.ID, true
	}
	if def, ok := e.tables.WeaponByItemID[itemID]; ok && def.ID != 0 {
		return def.ID, true
	}
	return 0, false
}

// itemDetailArmorID 从 Armor 配置索引解析护甲编号，同时接受配置主键与 ItemID 作为输入
//
// itemDetailArmorID resolves an armor configuration ID from the Armor indexes, accepting either the configuration key or ItemID
func (e *Engine) itemDetailArmorID(itemID uint32) (uint32, bool) {
	if e.tables == nil || itemID == 0 {
		return 0, false
	}
	if def, ok := e.tables.Armors[itemID]; ok && def.ID != 0 {
		return def.ID, true
	}
	if def, ok := e.tables.ArmorByItemID[itemID]; ok && def.ID != 0 {
		return def.ID, true
	}
	return 0, false
}

// itemDetailPosterID 从 Poster.Poster 解析映象编号，优先使用已建立的索引再回退到真实配置行
//
// itemDetailPosterID resolves a poster ID from Poster.Poster, using the existing index before falling back to real configuration rows
func (e *Engine) itemDetailPosterID(itemID uint32) (uint32, bool) {
	if e.tables == nil || itemID == 0 {
		return 0, false
	}
	if e.tables.Posters[itemID] {
		return itemID, true
	}
	rows, err := e.tables.LoadSheet("Poster", "Poster")
	if err != nil {
		return 0, false
	}
	for id, row := range rows {
		if id > 0 && uint32(charDynamicInt32(row, "ItemID")) == itemID {
			return uint32(id), true
		}
	}
	return 0, false
}

// itemDetailCharacterID 从 Character 配置解析角色编号，同时接受角色主键与角色卡 ItemID
//
// itemDetailCharacterID resolves a character ID from Character configuration, accepting either the character key or card ItemID
func (e *Engine) itemDetailCharacterID(itemID uint32) (uint32, bool) {
	if e.tables == nil || itemID == 0 {
		return 0, false
	}
	if _, ok := e.tables.Characters[itemID]; ok {
		return itemID, true
	}
	for charID, def := range e.tables.Characters {
		if def.ItemID == itemID {
			return charID, true
		}
	}
	return 0, false
}

// itemDetailInscriptionID 从 Inscription.Inscription 解析铭文编号，未命中主键时检查真实 ItemID 字段
//
// itemDetailInscriptionID resolves an inscription ID from Inscription.Inscription, checking the real ItemID field when the key does not match
func (e *Engine) itemDetailInscriptionID(itemID uint32) (uint32, bool) {
	if e.tables == nil || itemID == 0 {
		return 0, false
	}
	rows, err := e.tables.LoadSheet("Inscription", "Inscription")
	if err != nil {
		return 0, false
	}
	if _, ok := rows[int32(itemID)]; ok {
		return itemID, true
	}
	for id, row := range rows {
		if id > 0 && uint32(charDynamicInt32(row, "ItemID")) == itemID {
			return uint32(id), true
		}
	}
	return 0, false
}

// itemDetailTreasureConfigured 确认宝藏地图编号存在于 Treasure.Treasure 配置
//
// itemDetailTreasureConfigured confirms that a treasure map ID exists in Treasure.Treasure configuration
func (e *Engine) itemDetailTreasureConfigured(itemID uint32) bool {
	if e.tables == nil || itemID == 0 {
		return false
	}
	rows, err := e.tables.LoadSheet("Treasure", "Treasure")
	if err != nil {
		return false
	}
	_, ok := rows[int32(itemID)]
	return ok
}

// itemDetailPetConfigured 确认宠物道具编号存在于 Pet.Pet 配置
//
// itemDetailPetConfigured confirms that a pet item ID exists in Pet.Pet configuration
func (e *Engine) itemDetailPetConfigured(itemID uint32) bool {
	if e.tables == nil || itemID == 0 {
		return false
	}
	rows, err := e.tables.LoadSheet("Pet", "Pet")
	if err != nil {
		return false
	}
	_, ok := rows[int32(itemID)]
	return ok
}

// buildPackItemForPlayer 在已知玩家时使用已持久化的真实装备或宠物实例构造 ItemDetail
// 缺少实例时回退到无实例上下文构造器
// 该函数只读取既有实例且不分配新编号
// 调用方应在实例发放后且玩家编号已知时使用
//
// buildPackItemForPlayer builds ItemDetail from persisted equipment or pet instances when the player is known
// It falls back to the context-free builder when no instance exists
// It only reads existing instances and does not allocate IDs
// New callers should use it after granting and only when the player ID is known
func (e *Engine) buildPackItemForPlayer(pid, itemID uint32, totalNum int64) map[string]any {
	if e.tables == nil || pid == 0 {
		return e.buildSinglePackItem(itemID, totalNum)
	}
	tag := e.tables.ItemTagForID(itemID)
	switch tag {
	case "EBagItemTag_Weapon":
		weaponID, ok := e.itemDetailWeaponID(itemID)
		if !ok {
			return e.buildSinglePackItem(itemID, totalNum)
		}
		e.invMu.Lock()
		bag := e.loadEquipBag(pid)
		e.invMu.Unlock()
		for i := len(bag.Weapons) - 1; i >= 0; i-- {
			if bag.Weapons[i].WeaponID == weaponID {
				return map[string]any{"mainItem": map[string]any{
					"itemId": itemID, "itemTag": tag, "weapon": bag.Weapons[i].toProtoMap(),
				}}
			}
		}
	case "EBagItemTag_Armor":
		armorID, ok := e.itemDetailArmorID(itemID)
		if !ok {
			return e.buildSinglePackItem(itemID, totalNum)
		}
		e.invMu.Lock()
		bag := e.loadEquipBag(pid)
		e.invMu.Unlock()
		for i := len(bag.Armors) - 1; i >= 0; i-- {
			if bag.Armors[i].ArmorID == armorID {
				return map[string]any{"mainItem": map[string]any{
					"itemId": itemID, "itemTag": tag, "armor": bag.Armors[i].toProtoMap(),
				}}
			}
		}
	case "EBagItemTag_Poster":
		posterID, ok := e.itemDetailPosterID(itemID)
		if !ok {
			return e.buildSinglePackItem(itemID, totalNum)
		}
		e.invMu.Lock()
		bag := e.loadEquipBag(pid)
		e.invMu.Unlock()
		for i := len(bag.Posters) - 1; i >= 0; i-- {
			if bag.Posters[i].PosterID == posterID {
				return map[string]any{"mainItem": map[string]any{
					"itemId": itemID, "itemTag": tag, "poster": bag.Posters[i].toProtoMap(),
				}}
			}
		}
	case "EBagItemTag_Pet":
		if !e.itemDetailPetConfigured(itemID) {
			return e.buildSinglePackItem(itemID, totalNum)
		}
		e.invMu.Lock()
		st := e.loadLifeSocial(pid)
		e.invMu.Unlock()
		for i := len(st.Pets) - 1; i >= 0; i-- {
			if st.Pets[i].ItemID == itemID {
				return map[string]any{"mainItem": map[string]any{
					"itemId": itemID, "itemTag": tag, "pet": st.Pets[i].toProtoMap(),
				}}
			}
		}
	}
	return e.buildSinglePackItem(itemID, totalNum)
}

// ConsumeItem 从指定玩家背包扣除指定数量道具并持久化；余额不足时返回 false 且不修改余额
//
// ConsumeItem deducts count of itemID from playerID's persisted inventory, returning false without mutating balance when insufficient
func (e *Engine) ConsumeItem(playerID, itemID uint32, count int64) (bool, error) {
	if playerID == 0 || itemID == 0 || count <= 0 {
		return false, nil
	}
	e.invMu.Lock()
	inv := e.loadInventory(playerID)
	cur := inv[itemID]
	if cur < count {
		e.invMu.Unlock()
		return false, nil
	}
	newTotal := cur - count
	if newTotal == 0 {
		delete(inv, itemID)
	} else {
		inv[itemID] = newTotal
	}
	err := e.saveInventory(playerID, inv)
	e.invMu.Unlock()
	if err != nil {
		return false, err
	}
	if sess, online := e.getOnlineSession(playerID); online {
		_ = sess.SendJSON(1400, 0, map[string]any{
			"status":          "StatusCode_OK",
			"tempPackMaxSize": 50,
			"items": []map[string]any{
				e.buildSinglePackItem(itemID, newTotal),
			},
		})
	}
	return true, nil
}

// GrantItem 向指定玩家发放指定数量的道具并持久化；若对应道具关联了角色则同步解锁角色，在线时立即推送 1400 PackNotice
//
// GrantItem adds count of itemID to playerID's persisted inventory, unlocks any linked character, and pushes a live 1400 PackNotice when online
func (e *Engine) GrantItem(playerID, itemID uint32, count int64) (int64, bool, error) {
	if playerID == 0 {
		return 0, false, errors.New("invalid player_id 0")
	}
	if itemID == 0 {
		return 0, false, errors.New("invalid item_id 0")
	}
	if count <= 0 {
		return 0, false, errors.New("count must be positive")
	}
	if e.store != nil {
		if _, err := e.store.GetPlayer(context.Background(), playerID); err != nil {
			return 0, false, fmt.Errorf("player %d not found in store: %w", playerID, err)
		}
	}

	e.invMu.Lock()
	inv := e.loadInventory(playerID)
	newTotal := inv[itemID] + count
	inv[itemID] = newTotal
	err := e.saveInventory(playerID, inv)
	e.invMu.Unlock()
	if err != nil {
		return 0, false, fmt.Errorf("save inventory: %w", err)
	}

	if e.tables != nil {
		for charID, chDef := range e.tables.Characters {
			if chDef.ItemID == itemID || charID == itemID {
				e.EnsureCharacter(playerID, charID)
				break
			}
		}
	}

	packItems := []map[string]any{e.buildSinglePackItem(itemID, newTotal)}
	if details, ok := e.grantEquipmentInstancesIfApplicable(playerID, itemID, count); ok && len(details) > 0 {
		packItems = details
	}

	sess, online := e.getOnlineSession(playerID)
	if online {
		_ = sess.SendJSON(1400, 0, map[string]any{
			"status":          "StatusCode_OK",
			"tempPackMaxSize": 50,
			"items":           packItems,
		})
	}
	return newTotal, online, nil
}

// grantItemCountOnly 只累加背包计数并落库，不创建装备实例、不解锁角色、也不推送 1400
// 宝箱拾取的装备实例已在开箱时分配并由调用方在拾取时入袋，走完整 GrantItem 会再生成一批实例号不一致的副本
//
// grantItemCountOnly only adds to the inventory count and persists it, without creating equipment instances, unlocking characters, or pushing 1400
// Treasure pickup equipment instances were allocated at open time and bagged by the caller at pickup, so the full GrantItem would create a second set of instances with mismatched IDs
func (e *Engine) grantItemCountOnly(playerID, itemID uint32, count int64) (int64, error) {
	if playerID == 0 || itemID == 0 || count <= 0 {
		return 0, fmt.Errorf("invalid grant count for player %d item %d", playerID, itemID)
	}
	e.invMu.Lock()
	inv := e.loadInventory(playerID)
	newTotal := inv[itemID] + count
	inv[itemID] = newTotal
	err := e.saveInventory(playerID, inv)
	e.invMu.Unlock()
	if err != nil {
		return 0, fmt.Errorf("save inventory: %w", err)
	}
	return newTotal, nil
}

// GrantItemsBatch 批量向指定玩家发放多件可堆叠道具并单次落库，在线时按 250 件分片推送 1400 PackNotice
//
// GrantItemsBatch grants multiple stackable items to playerID in one persistence write and pushes chunked 1400 PackNotice packets when online
func (e *Engine) GrantItemsBatch(playerID uint32, grants []MailRewardItem) error {
	return e.grantItemsBatchFiltered(playerID, grants, nil)
}

// grantItemsBatchFiltered 与 GrantItemsBatch 行为一致，但只推送 pushAllowed 接受的道具
// pushAllowed 为 nil 时全部推送，传入过滤器可在发放装备类道具时跳过依赖实例号的推送分支
//
// grantItemsBatchFiltered behaves like GrantItemsBatch but only pushes entries that pushAllowed accepts
// A nil pushAllowed pushes everything, while a filter lets equipment grants skip branches that depend on instance IDs
func (e *Engine) grantItemsBatchFiltered(playerID uint32, grants []MailRewardItem, pushAllowed func(uint32) bool) error {
	if playerID == 0 || len(grants) == 0 {
		return nil
	}
	e.invMu.Lock()
	inv := e.loadInventory(playerID)
	updatedIDs := make([]uint32, 0, len(grants))
	seen := make(map[uint32]bool, len(grants))
	for _, g := range grants {
		if g.ItemID == 0 || g.Count <= 0 {
			continue
		}
		inv[g.ItemID] += g.Count
		if !seen[g.ItemID] {
			seen[g.ItemID] = true
			updatedIDs = append(updatedIDs, g.ItemID)
		}
	}
	err := e.saveInventory(playerID, inv)
	e.invMu.Unlock()
	if err != nil {
		return err
	}

	// 落库成功后再按推送过滤裁剪，保证过滤只影响下发范围而不影响背包余额
	//
	// Prune the push list only after persistence succeeds so the filter affects only the pushed entries, not the stored balances
	if pushAllowed != nil {
		kept := updatedIDs[:0]
		for _, id := range updatedIDs {
			if pushAllowed(id) {
				kept = append(kept, id)
			}
		}
		updatedIDs = kept
	}

	if sess, online := e.getOnlineSession(playerID); online {
		items := make([]map[string]any, 0, len(updatedIDs))
		for _, id := range updatedIDs {
			items = append(items, e.buildSinglePackItem(id, inv[id]))
		}
		e.pushPackNoticeItems(sess, items)
	}
	return nil
}

// pushPackNoticeItems 按每帧最多 packNoticeChunk 件下发 1400 PackNotice，每帧都带相同的状态与临时背包上限
// items 为空时不发送帧，需要保持登录时序的调用方自行补发一帧空包
//
// pushPackNoticeItems sends 1400 PackNotice in frames of at most packNoticeChunk items, each carrying the same status and temporary pack size
// An empty slice sends nothing, so callers that must preserve login ordering emit one empty frame themselves
func (e *Engine) pushPackNoticeItems(sess *netx.Session, items []map[string]any) {
	const packNoticeChunk = 250
	for start := 0; start < len(items); start += packNoticeChunk {
		end := start + packNoticeChunk
		if end > len(items) {
			end = len(items)
		}
		_ = sess.SendJSON(1400, 0, map[string]any{
			"status":          "StatusCode_OK",
			"tempPackMaxSize": 50,
			"items":           items[start:end],
		})
	}
}

// GrantAllItems 向指定玩家发放全部配置道具各 count 件，单次落库并返回发放的道具种类数
// 在线推送只包含不依赖实例号的标签，避免装备类道具以缺少实例数据的形态下发到客户端
//
// GrantAllItems grants every configured item at count each in a single persistence write and returns how many item kinds were granted
// The online push carries only tags that do not depend on instance IDs, keeping equipment items out when instance data is unavailable
func (e *Engine) GrantAllItems(playerID uint32, count int64) (int, error) {
	if playerID == 0 || count <= 0 {
		return 0, errors.New("invalid player_id or count")
	}
	if e.tables == nil || len(e.tables.Items) == 0 {
		return 0, errors.New("item table not loaded")
	}

	ids := make([]uint32, 0, len(e.tables.Items))
	for id := range e.tables.Items {
		if id != 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	grants := make([]MailRewardItem, 0, len(ids))
	for _, id := range ids {
		grants = append(grants, MailRewardItem{ItemID: id, Count: count})
	}
	if err := e.grantItemsBatchFiltered(playerID, grants, e.itemDetailPushSafe); err != nil {
		return 0, err
	}
	return len(grants), nil
}

// itemDetailPushSafe 判断某道具能否只凭静态配置安全地推送 1400
// 装备类标签在客户端按玩家实例号索引，缺少实例号时不下发，避免客户端读到不完整的道具详情
//
// itemDetailPushSafe reports whether an item can be pushed through 1400 from static configuration alone
// Equipment tags are indexed by player instance IDs on the client, so they stay out of the push to avoid incomplete detail data
func (e *Engine) itemDetailPushSafe(itemID uint32) bool {
	if e.tables == nil {
		return false
	}
	switch e.tables.ItemTagForID(itemID) {
	case "EBagItemTag_Weapon", "EBagItemTag_Armor", "EBagItemTag_Poster",
		"EBagItemTag_Card", "EBagItemTag_Inscription", "EBagItemTag_TreasureMap", "EBagItemTag_Pet":
		return false
	default:
		return true
	}
}

// itemSweepMaxCount 是 1355 单次请求允许的最大扫荡次数，防止客户端传入超大 count 放大产出
//
// itemSweepMaxCount caps the sweep count accepted by 1355 so oversized client counts cannot amplify output
const itemSweepMaxCount uint32 = 9999

// handleItemSweep 处理 1355 快速获取材料，先查表校验道具与档位再按真实体力扣费发货
// 只有配置表存在该道具且体力扣除成功时才发放 Num×count 个道具，否则返回对应失败状态且不产出
//
// handleItemSweep handles 1355 quick material obtaining by validating the item and tier in the static table before charging vitality and granting rewards
// Items are granted only when the item exists in the table and vitality deduction succeeds, otherwise a matching failure status is returned without output
func (e *Engine) handleItemSweep(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	itemID := readUint32Field(req, "item_id")
	count := readUint32Field(req, "count")
	if count == 0 || count > itemSweepMaxCount {
		_ = sess.SendJSON(1356, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_BAD_REQ",
		})
		return
	}

	level := uint32(1)
	if e.store != nil {
		if p, err := e.store.GetPlayer(context.Background(), pid); err == nil && p.Level > 0 {
			level = p.Level
		}
	}

	perSweep, vitality, ok := uint32(0), uint32(0), false
	if e.tables != nil {
		perSweep, vitality, ok = e.tables.QuickRewardNum(itemID, level)
	}
	if !ok || perSweep == 0 {
		_ = sess.SendJSON(1356, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_CFG_NOT_FOUND",
		})
		return
	}

	total := int64(perSweep) * int64(count)
	cost := int64(vitality) * int64(count)
	if vitality > 0 {
		if charged, err := e.ConsumeItem(pid, vitalityBuyItemID, cost); !charged || err != nil {
			_ = sess.SendJSON(1356, pkt.Head.PacketID, map[string]any{
				"status": "StatusCode_ITEM_NOT_ENOUGH",
			})
			return
		}
	}
	if _, _, err := e.GrantItem(pid, itemID, total); err != nil {
		_ = sess.SendJSON(1356, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_SYS_ERR",
		})
		return
	}
	log.Printf("[game] ItemSweep pid=%d item=%d count=%d perSweep=%d total=%d vitality=%d", pid, itemID, count, perSweep, total, vitality)

	_ = sess.SendJSON(1356, pkt.Head.PacketID, map[string]any{
		"status":  "StatusCode_OK",
		"rewards": []map[string]any{e.buildSinglePackItem(itemID, total)},
	})
}

func (e *Engine) handleItemUse(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	itemID := readUint32Field(req, "itemId")
	num := readUint32Field(req, "num")
	if num == 0 {
		num = 1
	}
	chooseItemID := readUint32Field(req, "chooseItemId")
	_, isFashionPhial := e.tables.FashionPhial(itemID)

	// 自选奖励只允许从所使用道具的候选池中挑选，拒绝客户端传入的任意道具 ID
	//
	// Optional rewards must come from the used item's candidate pool, rejecting arbitrary item IDs sent by the client
	if chooseItemID != 0 {
		legal, ok := e.itemUseChoiceCandidates(itemID)
		if !ok || !legal[chooseItemID] {
			log.Printf("[game] ItemUse pid=%d item=%d choose=%d rejected: not in candidate pool", pid, itemID, chooseItemID)
			_ = sess.SendJSON(1960, pkt.Head.PacketID, map[string]any{
				"status": "StatusCode_CFG_NOT_FOUND",
			})
			return
		}
	}

	// 先尝试按礼包展开；非礼包道具只扣除不产出，避免凭空发放
	//
	// Try expanding as a gift bag first; non-gift items are only consumed without fabricated output
	var gained []map[string]any
	rewards, isGift := e.tables.GiftBagRewards(itemID)
	if ok, err := e.ConsumeItem(pid, itemID, int64(num)); !ok || err != nil {
		log.Printf("[game] ItemUse pid=%d item=%d num=%d rejected: insufficient balance", pid, itemID, num)
		_ = sess.SendJSON(1960, pkt.Head.PacketID, map[string]any{"status": "StatusCode_ITEM_NOT_ENOUGH"})
		return
	}
	if chooseItemID != 0 {
		rewards = []gamedata.RewardItem{{ItemID: chooseItemID, Count: 1}}
		isGift = true
	}
	for _, r := range rewards {
		qty := int64(r.Count) * int64(num)
		if total, _, err := e.GrantItem(pid, r.ItemID, qty); err == nil {
			_ = total
			gained = append(gained, e.buildSinglePackItem(r.ItemID, qty))
		}
	}
	if isFashionPhial {
		if _, ok, err := e.activateFashionPhial(pid, itemID, int64(num), time.Now()); !ok || err != nil {
			log.Printf("[game] ItemUse pid=%d item=%d activate fashion phial failed: ok=%v err=%v", pid, itemID, ok, err)
		}
	}
	log.Printf("[game] ItemUse pid=%d item=%d num=%d gift=%v rewards=%d", pid, itemID, num, isGift, len(gained))
	_ = sess.SendJSON(1960, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"items":  gained,
	})
	if isFashionPhial {
		e.notifyFashionPhialUpdate(sess, pid, time.Now())
	}
}

// itemUseChoiceCandidates 汇总指定道具可作为自选奖励的候选 ID 集合与是否属于合法自选箱
// 候选集来自礼包映射的奖励池与宝箱配置关联池，两处都查不到时视为非自选箱并返回 ok=false
//
// itemUseChoiceCandidates collects candidate IDs that the item may grant as an optional reward and whether it is a legal choice box
// Candidates come from the gift bag's reward pools and the treasure box's linked pool; with neither source present the item is not a choice box and ok=false
func (e *Engine) itemUseChoiceCandidates(itemID uint32) (map[uint32]bool, bool) {
	if e.tables == nil || itemID == 0 {
		return nil, false
	}
	legal := make(map[uint32]bool)
	addRewards := func(rewards []gamedata.RewardItem) {
		for _, r := range rewards {
			if r.ItemID != 0 {
				legal[r.ItemID] = true
			}
		}
	}
	// 礼包候选池沿用 GiftBagRewards 的 RelateID 回退查表逻辑，与正常开箱奖励保持一致
	//
	// Gift bag candidates reuse the RelateID fallback of GiftBagRewards to stay consistent with normal opening rewards
	if rewards, ok := e.tables.GiftBagRewards(itemID); ok {
		addRewards(rewards)
	}
	if box, found := e.tables.TreasureBoxes[itemID]; found && box.RewardPoolID != 0 {
		addRewards(e.tables.PoolRewards(box.RewardPoolID))
	}
	if len(legal) == 0 {
		return nil, false
	}
	return legal, true
}

// SceneSummary 描述可供控制台查询与传送的世界/场景摘要
//
// SceneSummary describes a world/scene entry for console listing and teleport lookup
type SceneSummary struct {
	ID          uint32
	SceneName   string
	DisplayName string
	AreaID      uint32
}

// ItemSummary 描述可供控制台查询的道具摘要信息
//
// ItemSummary describes an item entry for console search and help listings
type ItemSummary struct {
	ID      uint32
	Name    string
	Tag     string
	Quality uint32
}

// CharacterSummary 描述可供控制台分页查询的角色摘要信息
//
// CharacterSummary describes a character entry for console pagination
type CharacterSummary struct {
	ID   uint32
	Name string
}

// ListScenes 返回按 ID 升序排列的可用世界/场景列表；keyword 非空时按 ID、场景代码名或指定语言名称过滤
//
// ListScenes returns available worlds/scenes sorted by ID, optionally filtered by keyword against ID, SceneName, or the requested-language name
func (e *Engine) ListScenes(keyword, lang string) []SceneSummary {
	kw := strings.ToLower(strings.TrimSpace(keyword))
	var list []SceneSummary

	if e.tables != nil && len(e.tables.Scenes) > 0 {
		for _, sc := range e.tables.Scenes {
			list = append(list, SceneSummary{
				ID:          sc.ID,
				SceneName:   sc.SceneName,
				DisplayName: e.tables.LocalizedSceneName(sc.ID, lang),
				AreaID:      sc.AreaID,
			})
		}
	} else {
		list = []SceneSummary{
			{ID: DefaultGuideSceneID, SceneName: "SceneGuide", DisplayName: "新手引导"},
			{ID: DefaultHubSceneID, SceneName: "RotaPlaza", DisplayName: "罗塔花园广场"},
		}
	}

	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	if kw == "" {
		return list
	}
	filtered := make([]SceneSummary, 0, len(list))
	for _, sc := range list {
		if strings.Contains(strconv.FormatUint(uint64(sc.ID), 10), kw) ||
			strings.Contains(strings.ToLower(sc.SceneName), kw) ||
			strings.Contains(strings.ToLower(sc.DisplayName), kw) {
			filtered = append(filtered, sc)
		}
	}
	return filtered
}

// ListCharacters 返回按 CharacterOrder 升序排列的已展示角色；keyword 非空时按 ID 或指定语言名称过滤
// 默认只返回 IsShow 为 true 的角色，隐藏角色不进入控制台列表
//
// ListCharacters returns shown characters in CharacterOrder order, optionally filtered by ID or the requested-language name
// Only entries whose IsShow is true are returned, so hidden characters stay out of the console list
func (e *Engine) ListCharacters(keyword, lang string) []CharacterSummary {
	kw := strings.ToLower(strings.TrimSpace(keyword))
	if e.tables == nil {
		return nil
	}
	out := make([]CharacterSummary, 0, len(e.tables.CharacterOrder))
	for _, id := range e.tables.CharacterOrder {
		def, ok := e.tables.Characters[id]
		if !ok || !def.IsShow {
			continue
		}
		name := e.tables.LocalizedCharacterName(def.ID, lang)
		if kw != "" &&
			!strings.Contains(strconv.FormatUint(uint64(def.ID), 10), kw) &&
			!strings.Contains(strings.ToLower(name), kw) {
			continue
		}
		out = append(out, CharacterSummary{ID: def.ID, Name: name})
	}
	return out
}

// ResolveScene 按数字 ID 或名称关键词解析目标世界/场景
//
// ResolveScene resolves a target world/scene by numeric ID or case-insensitive name match
func (e *Engine) ResolveScene(query string) (SceneSummary, bool) {
	q := strings.TrimSpace(query)
	if q == "" {
		return SceneSummary{}, false
	}
	if id64, err := strconv.ParseUint(q, 10, 32); err == nil && id64 > 0 {
		id := uint32(id64)
		if e.tables != nil {
			if sc, ok := e.tables.Scenes[id]; ok {
				return SceneSummary{
					ID:          sc.ID,
					SceneName:   sc.SceneName,
					DisplayName: sc.DisplayName,
					AreaID:      sc.AreaID,
				}, true
			}
		}
		return SceneSummary{ID: id}, true
	}
	matches := e.ListScenes(q, "")
	if len(matches) == 0 {
		return SceneSummary{}, false
	}
	ql := strings.ToLower(q)
	for _, m := range matches {
		if strings.ToLower(m.SceneName) == ql || strings.ToLower(m.DisplayName) == ql {
			return m, true
		}
	}
	return matches[0], true
}

// SearchItems 按关键词或道具分类（如 currency、weapon、fashion、material）检索静态表道具
//
// SearchItems searches loaded static items by ID, name, or bag tag keyword (e.g. currency, weapon, fashion, material)
func (e *Engine) SearchItems(keyword string, limit int) []ItemSummary {
	if limit <= 0 {
		limit = 20
	}
	kw := strings.ToLower(strings.TrimSpace(keyword))
	if e.tables == nil || len(e.tables.Items) == 0 {
		return nil
	}

	ids := make([]uint32, 0, len(e.tables.Items))
	for id := range e.tables.Items {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	out := make([]ItemSummary, 0, limit)
	for _, id := range ids {
		def := e.tables.Items[id]
		if kw == "" {
			if def.BagItemTag != 9 && def.BagItemTag != 35 && def.BagItemTag != 32 {
				continue
			}
		} else if !itemMatchesKeyword(def, def.Name, kw) {
			continue
		}
		out = append(out, itemSummary(def, def.Name))
		if len(out) >= limit {
			break
		}
	}
	return out
}

// ListItems 返回按 ID 升序排列的全部道具；keyword 非空时按 ID、指定语言名称或标签过滤
//
// ListItems returns every item in ascending ID order, optionally filtered by ID, the requested-language name, or tag
func (e *Engine) ListItems(keyword, lang string) []ItemSummary {
	if e.tables == nil || len(e.tables.Items) == 0 {
		return nil
	}
	kw := strings.ToLower(strings.TrimSpace(keyword))
	ids := make([]uint32, 0, len(e.tables.Items))
	for id := range e.tables.Items {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	out := make([]ItemSummary, 0, len(ids))
	for _, id := range ids {
		def := e.tables.Items[id]
		name := e.tables.LocalizedItemName(def.ID, lang)
		if kw != "" && !itemMatchesKeyword(def, name, kw) {
			continue
		}
		out = append(out, itemSummary(def, name))
	}
	return out
}

// itemSummary 把静态道具定义转换为控制台展示摘要
//
// itemSummary converts a static item definition into the console summary
func itemSummary(def gamedata.ItemDef, name string) ItemSummary {
	return ItemSummary{
		ID:      def.ID,
		Name:    name,
		Tag:     strings.TrimPrefix(gamedata.BagItemTagName(def.BagItemTag), "EBagItemTag_"),
		Quality: def.Quality,
	}
}

// itemMatchesKeyword 判断道具是否匹配 ID、展示名称或标签关键词，关键词已转为小写
//
// itemMatchesKeyword reports whether an item matches a lowercased ID, display name, or tag keyword
func itemMatchesKeyword(def gamedata.ItemDef, name, kw string) bool {
	tagFull := gamedata.BagItemTagName(def.BagItemTag)
	tagShort := strings.TrimPrefix(tagFull, "EBagItemTag_")
	return strings.Contains(strconv.FormatUint(uint64(def.ID), 10), kw) ||
		strings.Contains(strings.ToLower(name), kw) ||
		strings.Contains(strings.ToLower(tagShort), kw) ||
		strings.Contains(strings.ToLower(tagFull), kw)
}

// TeleportWorld 将指定在线玩家传送至目标世界（保持当前频道不变，缺省为频道 1）
//
// TeleportWorld teleports an online player to sceneID while preserving their current channel (default 1)
func (e *Engine) TeleportWorld(playerID, sceneID uint32) error {
	sess, ok := e.getOnlineSession(playerID)
	if !ok {
		return fmt.Errorf("player %d is not online", playerID)
	}
	_, curCh := sess.Location()
	if curCh == 0 {
		curCh = 1
	}
	return e.TeleportPlayer(playerID, sceneID, curCh)
}

// TeleportChannel 保持指定在线玩家当前所在世界不变，仅切换至目标频道
//
// TeleportChannel switches an online player to channelID while staying in their current world
func (e *Engine) TeleportChannel(playerID, channelID uint32) error {
	sess, ok := e.getOnlineSession(playerID)
	if !ok {
		return fmt.Errorf("player %d is not online", playerID)
	}
	if channelID == 0 {
		return errors.New("channel_id must be positive")
	}
	curScene, _ := sess.Location()
	if curScene == 0 {
		curScene = DefaultHubSceneID
	}
	return e.TeleportPlayer(playerID, curScene, channelID)
}

// TeleportPlayer 将指定在线玩家切换至目标世界与频道，先下发 1202 ChangeSceneChannelRsp 再推送 1016 SceneDataNotice 并持久化
//
// TeleportPlayer moves an online player to sceneID and channelID, sending 1202 ChangeSceneChannelRsp before 1016 SceneDataNotice and persisting location
func (e *Engine) TeleportPlayer(playerID, sceneID, channelID uint32) error {
	sess, ok := e.getOnlineSession(playerID)
	if !ok {
		return fmt.Errorf("player %d is not online", playerID)
	}
	if channelID == 0 {
		channelID = 1
	}
	oldPeers := e.scenes.Leave(sess)
	if len(oldPeers) > 0 {
		leaveNotice := map[string]any{
			"status": "StatusCode_OK",
			"data": []map[string]any{
				{
					"player_id": playerID,
					"serverData": []map[string]any{
						{"action_type": "SceneActionType_LEAVE"},
					},
				},
			},
		}
		for _, peer := range oldPeers {
			_ = peer.SendJSON(1208, 0, leaveNotice)
		}
	}
	if e.store != nil {
		_, name := sess.PlayerInfo()
		profile := e.loadOrCreateProfile(playerID, name)
		profile.SceneID = sceneID
		profile.ChannelID = channelID
		_ = e.store.SavePlayer(context.Background(), profile)
	}
	log.Printf("[game] TeleportPlayer pid=%d -> scene=%d ch=%d", playerID, sceneID, channelID)
	_ = sess.SendJSON(1202, 0, map[string]any{
		"status":        "StatusCode_OK",
		"scene_id":      sceneID,
		"channel_id":    channelID,
		"channel_label": channelID,
	})
	e.enterSceneAndBroadcast(sess, sceneID, channelID)
	return nil
}

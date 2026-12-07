// 本文件实现跨性别时装药水的持久化状态、登录与场景下发、到期清理以及换装校验
// 状态按玩家保存在 player_kv 的 buffs 命名空间，重启后从存档重建，到期扫描只清理已失效档位
//
// This file implements persisted cross-gender fashion phial state, login and scene delivery, expiry cleanup, and outfit validation
// State is stored per player in the buffs namespace of player_kv, rebuilt from storage after a restart, and the expiry scan removes only elapsed tiers
package game

import (
	"context"
	"encoding/json"
	"log"
	"sort"
	"time"

	"openfield/internal/netx"
)

const (
	fashionPhialNamespace = "buffs"
	fashionPhialKey       = "cross_gender_fashion_json"

	crossGenderSceneBaseBuffID uint32 = 1000
)

// ExpiresAt 为零表示该档位没有到期时间
//
// A zero ExpiresAt means the tier has no expiry
type FashionPhialBuff struct {
	ItemID    uint32 `json:"itemId"`
	BuffID    uint32 `json:"buffId"`
	TargetSex int32  `json:"targetSex"`
	ExpiresAt int64  `json:"expiresAt"`
}

// 数组允许不同时长档位并存
//
// An array lets distinct duration tiers coexist
type fashionPhialState struct {
	Buffs []FashionPhialBuff `json:"buffs"`
}

// 调用方必须持有 fashionPhialMu
// 缓存未命中时从存档解码，非法条目与重复 Buff 编号会在返回前被归一
//
// The caller must hold fashionPhialMu
// A cache miss decodes storage, and invalid entries plus duplicate buff IDs are normalized before returning
func (e *Engine) loadFashionPhialBuffsLocked(pid uint32) []FashionPhialBuff {
	if e.fashionPhials == nil {
		e.fashionPhials = make(map[uint32][]FashionPhialBuff)
	}
	if buffs, ok := e.fashionPhials[pid]; ok {
		return cloneFashionPhialBuffs(buffs)
	}
	var state fashionPhialState
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, fashionPhialNamespace, fashionPhialKey); err == nil && raw != "" {
			_ = json.Unmarshal([]byte(raw), &state)
		}
	}
	buffs := normalizeFashionPhialBuffs(e.migrateFashionPhialBuffIDs(state.Buffs))
	e.fashionPhials[pid] = cloneFashionPhialBuffs(buffs)
	return buffs
}

// 按道具编号重新解析真实 GlobalBuff 编号，兼容旧存档在该字段写入 ItemID 的数据
// 静态表缺失对应道具时保留原条目，避免把无法识别的数据静默丢弃
//
// Re-resolves the real GlobalBuff ID from the item ID for legacy saves that stored the item ID in that field
// Entries whose item is absent from static tables keep their original value instead of being silently dropped
func (e *Engine) migrateFashionPhialBuffIDs(buffs []FashionPhialBuff) []FashionPhialBuff {
	if e.tables == nil || len(buffs) == 0 {
		return buffs
	}
	for i := range buffs {
		def, ok := e.tables.FashionPhial(buffs[i].ItemID)
		if !ok {
			continue
		}
		buffs[i].BuffID = def.BuffID
		buffs[i].TargetSex = def.TargetSex
	}
	return buffs
}

// 调用方必须持有 fashionPhialMu
// 写库失败时返回错误，缓存仍保留本次结果以便在线玩家在重试前继续生效
//
// The caller must hold fashionPhialMu
// A storage failure returns the error while the cache keeps the new state so an online player remains effective until a retry
func (e *Engine) saveFashionPhialBuffsLocked(pid uint32, buffs []FashionPhialBuff) error {
	buffs = normalizeFashionPhialBuffs(buffs)
	e.fashionPhials[pid] = cloneFashionPhialBuffs(buffs)
	if e.store == nil || pid == 0 {
		return nil
	}
	raw, err := json.Marshal(fashionPhialState{Buffs: buffs})
	if err != nil {
		return err
	}
	return e.store.SetArchiveKV(context.Background(), pid, fashionPhialNamespace, fashionPhialKey, string(raw))
}

// 复制列表，避免调用方与缓存共享底层数组
//
// Copies the list so callers do not share its backing array with the cache
func cloneFashionPhialBuffs(buffs []FashionPhialBuff) []FashionPhialBuff {
	if len(buffs) == 0 {
		return nil
	}
	out := make([]FashionPhialBuff, len(buffs))
	copy(out, buffs)
	return out
}

// 丢弃空编号并按 Buff 编号去重，保留较晚的到期时间
// 零到期时间表示无期限，与任何有期限条目合并时保留零值
//
// Drops empty IDs and deduplicates by buff ID, keeping the later expiry
// A zero expiry means unlimited and survives any merge with a limited entry
func normalizeFashionPhialBuffs(buffs []FashionPhialBuff) []FashionPhialBuff {
	out := make([]FashionPhialBuff, 0, len(buffs))
	index := make(map[uint32]int, len(buffs))
	for _, buff := range buffs {
		if buff.BuffID == 0 {
			continue
		}
		if pos, ok := index[buff.BuffID]; ok {
			if out[pos].TargetSex == 0 {
				out[pos].TargetSex = buff.TargetSex
			}
			if out[pos].ExpiresAt == 0 || buff.ExpiresAt == 0 {
				out[pos].ExpiresAt = 0
			} else if buff.ExpiresAt > out[pos].ExpiresAt {
				out[pos].ExpiresAt = buff.ExpiresAt
			}
			continue
		}
		index[buff.BuffID] = len(out)
		out = append(out, buff)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].BuffID < out[j].BuffID })
	return out
}

func (e *Engine) loadFashionPhialBuffs(pid uint32) []FashionPhialBuff {
	e.fashionPhialMu.Lock()
	defer e.fashionPhialMu.Unlock()
	return e.loadFashionPhialBuffsLocked(pid)
}

func (e *Engine) activeFashionPhialBuffs(pid uint32, now time.Time) []FashionPhialBuff {
	buffs := e.loadFashionPhialBuffs(pid)
	active := make([]FashionPhialBuff, 0, len(buffs))
	nowMs := now.UnixMilli()
	for _, buff := range buffs {
		if buff.ExpiresAt == 0 || buff.ExpiresAt > nowMs {
			active = append(active, buff)
		}
	}
	return active
}

// 同一 Buff 编号的剩余时间会累加
// 静态表无法识别该道具时返回 false，调用方据此保持普通道具路径
//
// Extends the remaining time of the same buff ID
// It returns false when the static tables do not recognize the item, letting the caller keep the regular item path
func (e *Engine) activateFashionPhial(pid, itemID uint32, count int64, now time.Time) (FashionPhialBuff, bool, error) {
	if e.tables == nil || count <= 0 {
		return FashionPhialBuff{}, false, nil
	}
	def, ok := e.tables.FashionPhial(itemID)
	if !ok {
		return FashionPhialBuff{}, false, nil
	}
	e.fashionPhialMu.Lock()
	defer e.fashionPhialMu.Unlock()
	buffs := e.loadFashionPhialBuffsLocked(pid)
	active := FashionPhialBuff{ItemID: def.ItemID, BuffID: def.BuffID, TargetSex: def.TargetSex}
	for _, existing := range buffs {
		if existing.BuffID != def.BuffID {
			continue
		}
		active.ExpiresAt = existing.ExpiresAt
		break
	}
	if def.Duration <= 0 {
		active.ExpiresAt = 0
	} else {
		base := now
		if active.ExpiresAt > now.UnixMilli() {
			base = time.UnixMilli(active.ExpiresAt)
		}
		active.ExpiresAt = base.Add(def.Duration * time.Duration(count)).UnixMilli()
	}
	replaced := false
	for i, existing := range buffs {
		if existing.BuffID != def.BuffID {
			continue
		}
		buffs[i] = active
		replaced = true
		break
	}
	if !replaced {
		buffs = append(buffs, active)
	}
	err := e.saveFashionPhialBuffsLocked(pid, buffs)
	return active, true, err
}

// 返回是否发生移除，调用方据此决定是否补发通知
//
// It reports whether anything was removed so the caller can decide whether to push a notice
func (e *Engine) pruneExpiredFashionPhialsFor(pid uint32, now time.Time) bool {
	nowMs := now.UnixMilli()
	e.fashionPhialMu.Lock()
	buffs := e.loadFashionPhialBuffsLocked(pid)
	kept := make([]FashionPhialBuff, 0, len(buffs))
	for _, buff := range buffs {
		if buff.ExpiresAt == 0 || buff.ExpiresAt > nowMs {
			kept = append(kept, buff)
		}
	}
	changed := len(kept) != len(buffs)
	allowedSexes := fashionPhialTargetSexes(kept)
	if changed {
		if err := e.saveFashionPhialBuffsLocked(pid, kept); err != nil {
			log.Printf("[game] persist expired fashion phials pid=%d failed: %v", pid, err)
		}
	}
	e.fashionPhialMu.Unlock()
	if changed {
		e.sanitizeExpiredFashionOutfits(pid, allowedSexes)
	}
	return changed
}

// 过期后清理对应角色的异性服装与发型，同时刷新同频道其他玩家看到的场景快照
//
// Expiry cleans the affected character's opposite-gender clothes and hair and refreshes the scene snapshot seen by peers
func (e *Engine) expireFashionPhials(now time.Time) {
	e.fashionPhialMu.Lock()
	pids := make([]uint32, 0, len(e.fashionPhials))
	for pid := range e.fashionPhials {
		pids = append(pids, pid)
	}
	e.fashionPhialMu.Unlock()
	sort.Slice(pids, func(i, j int) bool { return pids[i] < pids[j] })
	for _, pid := range pids {
		if !e.pruneExpiredFashionPhialsFor(pid, now) {
			continue
		}
		sess, online := e.getOnlineSession(pid)
		if !online {
			continue
		}
		e.notifyFashionPhialUpdate(sess, pid, now)
		e.broadcastScenePlayerUpdate(sess, "SceneActionType_UPDATE_FASHION")
		log.Printf("[game] fashion phial expired pid=%d", pid)
	}
}

// allowedSexes 是仍生效药水允许穿着的目标性别集合，空集合表示只允许角色本性别
//
// allowedSexes holds the target sexes still permitted by active phials, and an empty set permits only the character's own sex
func (e *Engine) sanitizeExpiredFashionOutfits(pid uint32, allowedSexes map[int32]bool) {
	if e.tables == nil || pid == 0 {
		return
	}
	e.invMu.Lock()
	roster := e.loadCharacters(pid)
	changed := false
	for charID, ch := range roster {
		charSex := e.characterSex(charID)
		if charSex == 0 {
			continue
		}
		defaults := make(map[uint32]map[string]any)
		for _, preset := range e.defaultCharacterState(charID).OutfitPresets {
			defaults[readUint32Field(preset, "presetIndex")] = preset
		}
		for i, preset := range ch.OutfitPresets {
			if preset == nil {
				continue
			}
			index := readUint32Field(preset, "presetIndex")
			for _, field := range []string{"clothes", "hair"} {
				itemID := readUint32Field(preset, field)
				sex := e.fashionSex(itemID)
				if itemID == 0 || sex == 0 || sex == charSex || allowedSexes[sex] {
					continue
				}
				replacement := uint32(0)
				if def := defaults[index]; def != nil {
					replacement = readUint32Field(def, field)
					if replacement != 0 {
						replacementSex := e.fashionSex(replacement)
						if replacementSex != 0 && replacementSex != charSex && !allowedSexes[replacementSex] {
							replacement = 0
						}
					}
				}
				if replacement == itemID {
					continue
				}
				preset[field] = replacement
				changed = true
			}
			ch.OutfitPresets[i] = preset
		}
		roster[charID] = ch
	}
	if changed {
		_ = e.saveCharacters(pid, roster)
	}
	e.invMu.Unlock()
}

// 对应方向的药水生效时允许该目标性别的服装与发型，否则按 FashionInfo.NewSexType 对照角色性别
//
// A phial for the target direction allows clothes and hair of that sex, otherwise FashionInfo.NewSexType is compared with the character sex
func (e *Engine) fashionPresetAllowed(pid, charID uint32, preset map[string]any, now time.Time) bool {
	if preset == nil || e.tables == nil {
		return true
	}
	charSex := e.characterSex(charID)
	if charSex == 0 {
		return true
	}
	allowedSexes := e.activeFashionTargetSexes(pid, now)
	for _, field := range []string{"clothes", "hair"} {
		itemID := readUint32Field(preset, field)
		if itemID == 0 {
			continue
		}
		if sex := e.fashionSex(itemID); sex != 0 && sex != charSex && !allowedSexes[sex] {
			return false
		}
	}
	return true
}

func (e *Engine) activeFashionTargetSexes(pid uint32, now time.Time) map[int32]bool {
	return fashionPhialTargetSexes(e.activeFashionPhialBuffs(pid, now))
}

func fashionPhialTargetSexes(buffs []FashionPhialBuff) map[int32]bool {
	out := make(map[int32]bool, len(buffs))
	for _, buff := range buffs {
		if buff.TargetSex != 0 {
			out[buff.TargetSex] = true
		}
	}
	return out
}

// 缺失配置时返回零，表示无法判断角色性别
//
// Returns zero when the definition is unavailable, marking the character sex as unknown
func (e *Engine) characterSex(charID uint32) int32 {
	if e.tables == nil {
		return 0
	}
	if def, ok := e.tables.Characters[charID]; ok {
		return def.SexType
	}
	return 0
}

// 缺失配置时返回零，对应中性或未知条目
//
// Returns zero for unisex or unknown entries when the definition is missing
func (e *Engine) fashionSex(itemID uint32) int32 {
	if e.tables == nil {
		return 0
	}
	if def, ok := e.tables.FashionByItemID[itemID]; ok {
		return def.SexType
	}
	return 0
}

// 没有生效药水时保留一个空 GLOBAL 系统条目，与客户端读取习惯一致
//
// Without an active phial it keeps one empty GLOBAL system entry matching the client's read path
func (e *Engine) buildPlayerBuffsProto(pid uint32, now time.Time) []map[string]any {
	entry := map[string]any{"systemType": "BuffSystemType_GLOBAL"}
	active := e.activeFashionPhialBuffs(pid, now)
	if len(active) > 0 {
		list := make([]map[string]any, 0, len(active))
		for _, buff := range active {
			item := map[string]any{"buffId": buff.BuffID}
			if buff.ExpiresAt > 0 {
				// 客户端 PlayerBuffData.UpdateTime 经 ServerTimeStamp2DateTime 按 10 位 Unix 秒解析（毫秒接口是 ServerTimeMilliStamp2DataTime），传毫秒会超出 DateTime.MaxValue 导致 1006 解析异常
				//
				// Client PlayerBuffData.UpdateTime parses Buff.endTime as 10-digit Unix seconds via ServerTimeStamp2DateTime (milliseconds use ServerTimeMilliStamp2DataTime); passing milliseconds overflows DateTime.MaxValue and breaks 1006 parsing
				item["endTime"] = buff.ExpiresAt / int64(time.Second/time.Millisecond)
			}
			list = append(list, item)
		}
		entry["buffLst"] = list
	}
	return []map[string]any{entry}
}

func (e *Engine) notifyFashionPhialUpdate(sess *netx.Session, pid uint32, now time.Time) {
	if sess == nil || pid == 0 {
		return
	}
	_ = sess.SendJSON(1880, 0, map[string]any{
		"status":       "StatusCode_OK",
		"player_buffs": e.buildPlayerBuffsProto(pid, now),
	})
}

func (e *Engine) sceneGlobalBuffIDs(pid uint32, now time.Time) []uint32 {
	ids := []uint32{crossGenderSceneBaseBuffID}
	seen := map[uint32]bool{crossGenderSceneBaseBuffID: true}
	for _, buff := range e.activeFashionPhialBuffs(pid, now) {
		if buff.BuffID == 0 || seen[buff.BuffID] {
			continue
		}
		seen[buff.BuffID] = true
		ids = append(ids, buff.BuffID)
	}
	return ids
}

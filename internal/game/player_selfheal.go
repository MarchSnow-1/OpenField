// 本文件提供登录读档时的轻量自检，把异常频道号与脱节的武器装备引用纠正到可解析状态
// 自检只在确有改动时写回存储，并打印带 repair 标记的日志便于排查历史存档
//
// This file provides light self-checks on login save loads, correcting abnormal channel IDs and inconsistent weapon references
// Each check writes back only when it actually changes state and logs a repair marker for tracing legacy saves
package game

import (
	"context"
	"log"
	"sort"

	"openfield/internal/store"
)

const (
	// maxPublicChannelID 表示公共频道号的轻量判定上界
	// 源码没有频道号上限常量，单测使用的公共频道不超过 777，玩家编号普遍大于公共频道号
	//
	// maxPublicChannelID is a lightweight upper bound for public channel IDs
	// The source has no channel cap constant, test public channels stay at 777 or below, and player IDs are typically larger
	maxPublicChannelID uint32 = 1000
)

// isHomeGardenScene 判断场景是否属于允许频道号等于房主 UID 的家园场景
// 引导场景 100 与罗塔花园广场 9999 都按房主 UID 解析频道房主，其余场景按公共频道处理
//
// isHomeGardenScene reports whether a scene allows a channel ID equal to the garden owner UID
// Guide scene 100 and Rota Plaza 9999 both resolve channel owners by player UID, while other scenes use public channels
func isHomeGardenScene(sceneID uint32) bool {
	return sceneID == DefaultGuideSceneID || sceneID == DefaultHubSceneID
}

// repairPlayerDataOnLogin 在 1005 主数据组装前修正主档频道号、角色武器预设引用与 world_ext 残留
// 非家园场景的频道号等于玩家编号或超出公共频道上界时回落到 1，家园场景保留房主频道
// 武器预设与装备表脱节时优先按角色已穿戴武器对齐预设，其次把空闲武器实例归还角色
//
// repairPlayerDataOnLogin corrects the profile channel, weapon preset references, and world_ext residue before 1005 assembly
// Outside home scenes a channel equal to the player ID or above the public channel bound falls back to 1, while home scenes keep owner channels
// A weapon reference detached from the equipment bag is aligned to a worn weapon first, or to an unclaimed weapon instance when available
func (e *Engine) repairPlayerDataOnLogin(pid uint32, profile *store.PlayerProfile) {
	if pid == 0 || profile == nil {
		return
	}
	if !isHomeGardenScene(profile.SceneID) &&
		profile.ChannelID != 0 &&
		(profile.ChannelID == pid || profile.ChannelID > maxPublicChannelID) {
		from := profile.ChannelID
		profile.ChannelID = 1
		if e.store != nil {
			_ = e.store.SavePlayer(context.Background(), profile)
		}
		log.Printf("[game] repair login channel pid=%d scene=%d channel=%d -> 1", pid, profile.SceneID, from)
	}
	e.repairLoginStateOnLoad(pid)
}

// activePresetWeapon 读取角色在用装备预设的武器实例号，预设不存在时返回 0
// 先按 presetIndex 字段定位，再按切片下标兜底，兼容只写入字段或只保存切片顺序的老存档
//
// activePresetWeapon reads the weapon instance ID from a character's active equipment preset, returning 0 when no preset exists
// It locates the preset by presetIndex first and falls back to the slice position to support legacy saves storing either form
func activePresetWeapon(ch CharacterState) uint32 {
	idx := ch.InUseEquipmentPresetIndex
	for _, p := range ch.EquipmentPresets {
		if readUint32Field(p, "presetIndex") == idx {
			return readUint32Field(p, "weapon")
		}
	}
	if idx < uint32(len(ch.EquipmentPresets)) {
		return readUint32Field(ch.EquipmentPresets[idx], "weapon")
	}
	return 0
}

// setActivePresetWeapon 把武器实例号写入角色在用装备预设，已一致时返回 false
// 定位方式与 activePresetWeapon 相同，nil 预设先补成空映射再写入
//
// setActivePresetWeapon writes a weapon instance ID into the active equipment preset and returns false when it already matches
// It uses the same lookup order as activePresetWeapon and replaces a nil preset with an empty map before writing
func setActivePresetWeapon(ch *CharacterState, instID uint32) bool {
	idx := ch.InUseEquipmentPresetIndex
	for i, p := range ch.EquipmentPresets {
		if readUint32Field(p, "presetIndex") != idx && uint32(i) != idx {
			continue
		}
		if readUint32Field(p, "weapon") == instID {
			return false
		}
		if p == nil {
			p = map[string]any{}
		}
		p["weapon"] = instID
		ch.EquipmentPresets[i] = p
		return true
	}
	return false
}

// findWeaponInstance 按实例号查找背包中的武器及其下标，未命中时下标为 -1
//
// findWeaponInstance looks up a weapon by instance ID in the bag and returns its index, or -1 on a miss
func findWeaponInstance(bag EquipBagState, instID uint32) (int, WeaponState) {
	for i, w := range bag.Weapons {
		if w.InstanceID == instID {
			return i, w
		}
	}
	return -1, WeaponState{}
}

// repairLoginWeaponReferences 对齐登录读档时发现的武器预设与 wearer_id 脱节
// 角色已穿戴武器而预设指向缺失或他人实例时改写预设，预设指向空闲实例且无其他角色引用时补写 wearer_id
// 两条分支都不新增装备实例，且只在确有改动时落盘
//
// repairLoginWeaponReferences aligns weapon presets with wearer IDs discovered during a login load
// When a character already wears a weapon but the preset points to a missing or foreign instance, the preset is rewritten
// When the preset points to an unclaimed instance no other character references, wearer_id is filled in
// Neither branch creates equipment instances and both persist only on an actual change
func (e *Engine) repairLoginWeaponReferences(pid uint32) {
	e.invMu.Lock()
	defer e.invMu.Unlock()

	bag := e.loadEquipBag(pid)
	roster := e.loadCharacters(pid)
	referencedBy := make(map[uint32]uint32, len(roster))
	charIDs := make([]uint32, 0, len(roster))
	for charID, ch := range roster {
		charIDs = append(charIDs, charID)
		if instID := activePresetWeapon(ch); instID != 0 {
			referencedBy[instID] = charID
		}
	}
	sort.Slice(charIDs, func(i, j int) bool { return charIDs[i] < charIDs[j] })

	bagChanged := false
	rosterChanged := false
	for _, charID := range charIDs {
		ch := roster[charID]
		instID := activePresetWeapon(ch)
		if instID == 0 {
			continue
		}
		idx, weapon := findWeaponInstance(bag, instID)
		if idx >= 0 && weapon.WearerID == charID {
			continue
		}
		if worn := wornWeaponForCharacter(bag, charID); worn != 0 {
			if setActivePresetWeapon(&ch, worn) {
				roster[charID] = ch
				rosterChanged = true
				log.Printf("[game] repair login weapon preset pid=%d char=%d preset=%d weapon=%d -> %d",
					pid, charID, ch.InUseEquipmentPresetIndex, instID, worn)
			}
			continue
		}
		if idx < 0 || weapon.WearerID != 0 {
			continue
		}
		if owner, ok := referencedBy[instID]; ok && owner != charID {
			continue
		}
		bag.Weapons[idx].WearerID = charID
		bagChanged = true
		log.Printf("[game] repair login weapon wearer pid=%d char=%d weapon=%d wearer=0 -> %d", pid, charID, instID, charID)
	}
	if bagChanged {
		e.saveEquipBag(pid, bag)
	}
	if rosterChanged {
		_ = e.saveCharacters(pid, roster)
	}
}

// repairLoginStateOnLoad 在同一登录入口里先清理 world_ext 残留，再迁移旧挑战星级与越界染色保底计数，最后对齐武器预设
// 四段检查按固定顺序执行，每段都只在确有改动时写回对应存档
//
// repairLoginStateOnLoad clears world_ext residue, migrates legacy challenge stars and out-of-range dye pity counters, then aligns weapon presets from one login entry
// The four checks run in a fixed order and each persists only when it actually changes state
func (e *Engine) repairLoginStateOnLoad(pid uint32) {
	e.repairWorldExtSceneState(pid)
	e.migrateChallengeStarsOnLogin(pid)
	e.migrateDyePityOnLogin(pid)
	e.repairLoginWeaponReferences(pid)
}

// repairWorldExtSceneState 清理 world_ext 里配置中根本不存在的谜题与旗标编号，以及采集武器值为 0 的残留
// 跨场景但配置合法的进度保持原状，快照组装时才按当前场景过滤，玩家回到原场景仍能看到原进度
// 表或子表缺失时跳过按配置的清理，避免把全部进度当成无效编号
//
// repairWorldExtSceneState drops riddle and flag IDs absent from config plus zero-valued gather weapons from world_ext
// Legally configured progress from other scenes stays intact because filtering happens at snapshot assembly and the player can return to that scene
// Config-based cleanup is skipped when tables or sheets are missing so a full archive is not treated as invalid IDs
func (e *Engine) repairWorldExtSceneState(pid uint32) {
	if pid == 0 || e.store == nil {
		return
	}
	owners := combatSceneOwnersFor(e)
	st := e.loadWorldExt(pid)
	changed := false

	if len(owners.riddles) > 0 {
		for rid := range st.RiddleStates {
			if owners.riddles[rid] != nil {
				continue
			}
			delete(st.RiddleStates, rid)
			log.Printf("[game] repair login world_ext riddle pid=%d id=%d -> dropped", pid, rid)
			changed = true
		}
	}
	if len(owners.flags) > 0 {
		for bid := range st.FlagBattleStates {
			if owners.flags[bid] != nil {
				continue
			}
			delete(st.FlagBattleStates, bid)
			delete(st.FlagBattleTimes, bid)
			log.Printf("[game] repair login world_ext flag pid=%d id=%d -> dropped", pid, bid)
			changed = true
		}
	}
	for weaponID, value := range st.GatherWeapons {
		if value != 0 {
			continue
		}
		delete(st.GatherWeapons, weaponID)
		log.Printf("[game] repair login world_ext gather weapon pid=%d id=%d -> dropped", pid, weaponID)
		changed = true
	}
	if changed {
		e.saveWorldExt(pid, st)
	}
}

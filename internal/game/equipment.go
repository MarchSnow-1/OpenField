// 本文件实现武器、护甲与映象（Poster）独立实例的创建、分页查询、穿戴、强化、锁定与升星逻辑
// 装备实例以 JSON 存入统一存储接口的 player_kv（namespace="equipment"），并与角色装备预设联动
//
// This file implements creation, paginated queries, equipping, strengthening, locking, and star-up for Weapon, Armor, and Poster instances
// Equipment instances are persisted as JSON in player_kv (namespace="equipment") and synchronized with character equipment presets
package game

import (
	"context"
	"encoding/json"
	"log"
	"sort"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/netx"
)

const (
	equipNamespace = "equipment"
	equipStoreKey  = "instances_json"
)

// WeaponState 记录玩家拥有的单个武器实例属性
//
// WeaponState stores runtime state for a single owned weapon instance
type WeaponState struct {
	WeaponID      uint32 `json:"weapon_id"`
	InstanceID    uint32 `json:"instance_id"`
	WearerID      uint32 `json:"wearer_id"`
	Level         uint32 `json:"level"`
	StrengthLevel uint32 `json:"strength_level"`
	Star          uint32 `json:"star"`
	Durability    uint32 `json:"durability"`
	IsLock        bool   `json:"is_lock"`
}

// ArmorState 记录玩家拥有的单个护甲实例属性
//
// ArmorState stores runtime state for a single owned armor instance
type ArmorState struct {
	ArmorID       uint32 `json:"armor_id"`
	InstanceID    uint32 `json:"instance_id"`
	WearerID      uint32 `json:"wearer_id"`
	Level         uint32 `json:"level"`
	StrengthLevel uint32 `json:"strength_level"`
	IsLock        bool   `json:"is_lock"`
}

// PosterState 记录玩家拥有的单个映象（Poster）实例属性
//
// PosterState stores runtime state for a single owned poster instance
type PosterState struct {
	PosterID   uint32 `json:"poster_id"`
	InstanceID uint32 `json:"instance_id"`
	WearerID   uint32 `json:"wearer_id"`
	Star       uint32 `json:"star"`
}

// EquipBagState 聚合玩家全部装备实例及自增实例 ID 分配器
//
// EquipBagState holds all equipment instances and the monotonic instance ID allocator for one player
type EquipBagState struct {
	NextID  uint32        `json:"next_id"`
	Weapons []WeaponState `json:"weapons"`
	Armors  []ArmorState  `json:"armors"`
	Posters []PosterState `json:"posters"`
}

func (w WeaponState) toProtoMap() map[string]any {
	return map[string]any{
		"weaponId":      w.WeaponID,
		"instanceId":    w.InstanceID,
		"wearerId":      w.WearerID,
		"level":         w.Level,
		"strengthLevel": w.StrengthLevel,
		"star":          w.Star,
		"durability":    w.Durability,
		"isLock":        w.IsLock,
	}
}

func (a ArmorState) toProtoMap() map[string]any {
	return map[string]any{
		"armorId":       a.ArmorID,
		"instanceId":    a.InstanceID,
		"wearerId":      a.WearerID,
		"level":         a.Level,
		"strengthLevel": a.StrengthLevel,
		"isLock":        a.IsLock,
	}
}

func (p PosterState) toProtoMap() map[string]any {
	return map[string]any{
		"posterId":   p.PosterID,
		"instanceId": p.InstanceID,
		"wearerId":   p.WearerID,
		"star":       p.Star,
	}
}

func (e *Engine) loadEquipBag(pid uint32) EquipBagState {
	bag := EquipBagState{NextID: 100}
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, equipNamespace, equipStoreKey); err == nil && raw != "" {
			if err := json.Unmarshal([]byte(raw), &bag); err == nil {
				if bag.NextID == 0 {
					bag.NextID = 100
				}
				var maxID uint32
				for _, w := range bag.Weapons {
					if w.InstanceID > maxID {
						maxID = w.InstanceID
					}
				}
				for _, a := range bag.Armors {
					if a.InstanceID > maxID {
						maxID = a.InstanceID
					}
				}
				for _, p := range bag.Posters {
					if p.InstanceID > maxID {
						maxID = p.InstanceID
					}
				}
				// NextID 表示最近已分配的实例号，加载时只拉齐到当前最大实例号，避免纯删除后保存再分配时跳号
				//
				// NextID tracks the last allocated instance ID; clamp it to the current maximum on load so delete-then-allocate cycles do not skip IDs
				if bag.NextID < maxID {
					bag.NextID = maxID
				}
			}
		}
	}
	return bag
}

func (e *Engine) saveEquipBag(pid uint32, bag EquipBagState) {
	if e.store == nil || pid == 0 {
		return
	}
	if raw, err := json.Marshal(bag); err == nil {
		_ = e.store.SetArchiveKV(context.Background(), pid, equipNamespace, equipStoreKey, string(raw))
	}
}

// 生活工具武器类型取自 pb.EWeaponType，静态 Weapon 表的 NewWeaponType 列直接保存这些取值
//
// Life tool weapon types come from pb.EWeaponType and are stored directly in the NewWeaponType column of the static Weapon sheet
const (
	toolWeaponTypeLoggingAxe   int32 = 5
	toolWeaponTypeMiningHammer int32 = 6
	toolWeaponTypeInsectNet    int32 = 7
	toolWeaponTypeFishingRod   int32 = 18
)

// toolAppearanceSlot 把一类生活工具映射到角色外观字段与 CharacterState 中对应的持久化成员
//
// toolAppearanceSlot maps one life tool category to its character appearance field and persisted CharacterState member
type toolAppearanceSlot struct {
	weaponType      int32
	appearanceField string
	get             func(CharacterState) uint32
	set             func(*CharacterState, uint32)
}

// toolAppearanceSlots 四类工具按固定顺序处理，补齐结果与背包 map 的遍历顺序无关
//
// toolAppearanceSlots handles the four tools in a fixed order so backfill results do not depend on map iteration order
var toolAppearanceSlots = []toolAppearanceSlot{
	{toolWeaponTypeLoggingAxe, "loggingAxeInstanceId",
		func(c CharacterState) uint32 { return c.LoggingAxeInstanceID },
		func(c *CharacterState, id uint32) { c.LoggingAxeInstanceID = id }},
	{toolWeaponTypeMiningHammer, "miningHammerInstanceId",
		func(c CharacterState) uint32 { return c.MiningHammerInstanceID },
		func(c *CharacterState, id uint32) { c.MiningHammerInstanceID = id }},
	{toolWeaponTypeInsectNet, "insectNetInstanceId",
		func(c CharacterState) uint32 { return c.InsectNetInstanceID },
		func(c *CharacterState, id uint32) { c.InsectNetInstanceID = id }},
	{toolWeaponTypeFishingRod, "fishingRodInstanceId",
		func(c CharacterState) uint32 { return c.FishingRodInstanceID },
		func(c *CharacterState, id uint32) { c.FishingRodInstanceID = id }},
}

// isLifeToolWeaponType 判断静态武器类型是否属于需要回填外观的四类生活工具
//
// isLifeToolWeaponType reports whether a static weapon type is one of the four life tools synced to appearance
func isLifeToolWeaponType(weaponType int32) bool {
	for _, slot := range toolAppearanceSlots {
		if slot.weaponType == weaponType {
			return true
		}
	}
	return false
}

// weaponToolType 读取武器静态定义中的 EWeaponType 取值，表或配置缺失时返回 0
//
// weaponToolType returns the EWeaponType from a static weapon definition, or 0 when the table or row is missing
func (e *Engine) weaponToolType(weaponID uint32) int32 {
	if e.tables == nil {
		return 0
	}
	if def, ok := e.tables.Weapons[weaponID]; ok {
		return def.WeaponType
	}
	return 0
}

// setPresetZeroWeapon 把武器实例号写入角色 presetIndex=0 的武器槽，已写入同一实例时返回 false
//
// setPresetZeroWeapon writes the weapon instance ID into the character's presetIndex=0 weapon slot, returning false when already set
func setPresetZeroWeapon(ch *CharacterState, instID uint32) bool {
	for i, p := range ch.EquipmentPresets {
		if readUint32Field(p, "presetIndex") != 0 {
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
	ch.EquipmentPresets = append([]map[string]any{{"presetIndex": uint32(0), "weapon": instID}}, ch.EquipmentPresets...)
	return true
}

// ensureWeaponForCharacter 确保角色拥有一把指定配置的武器实例，优先复用同配置且尚未穿戴的实例
// 返回的实例号在新增或改绑时才需要由调用方持久化武器库
//
// ensureWeaponForCharacter makes sure a character owns one instance of the configured weapon, reusing an unworn instance first
// The caller persists the bag only when a new instance is created or an existing one is rebound
func (e *Engine) ensureWeaponForCharacter(bag *EquipBagState, weaponID, charID uint32) uint32 {
	for i := range bag.Weapons {
		if bag.Weapons[i].WeaponID == weaponID && bag.Weapons[i].WearerID == charID {
			return bag.Weapons[i].InstanceID
		}
	}
	for i := range bag.Weapons {
		if bag.Weapons[i].WeaponID == weaponID && bag.Weapons[i].WearerID == 0 {
			bag.Weapons[i].WearerID = charID
			return bag.Weapons[i].InstanceID
		}
	}
	bag.NextID++
	instID := bag.NextID
	var durability uint32
	if e.tables != nil {
		if def, ok := e.tables.Weapons[weaponID]; ok {
			durability = def.Durability
		}
	}
	bag.Weapons = append(bag.Weapons, WeaponState{
		WeaponID: weaponID, InstanceID: instID, WearerID: charID,
		Level: 1, Star: 1, Durability: durability,
	})
	return instID
}

// weaponByInstance 按实例号查找武器实例
//
// weaponByInstance looks up a weapon instance by its instance ID
func weaponByInstance(bag EquipBagState, instID uint32) (WeaponState, bool) {
	for _, w := range bag.Weapons {
		if w.InstanceID == instID {
			return w, true
		}
	}
	return WeaponState{}, false
}

// presetZeroWeapon 读取角色 presetIndex=0 武器槽的实例号
//
// presetZeroWeapon reads the weapon instance ID in the character's presetIndex=0 slot
func presetZeroWeapon(ch CharacterState) uint32 {
	for _, p := range ch.EquipmentPresets {
		if readUint32Field(p, "presetIndex") == 0 {
			return readUint32Field(p, "weapon")
		}
	}
	return 0
}

// wornWeaponForCharacter 取角色穿戴中的最小武器实例号，未穿戴时返回 0
//
// wornWeaponForCharacter returns the smallest worn weapon instance ID for a character, or 0 when none is worn
func wornWeaponForCharacter(bag EquipBagState, charID uint32) uint32 {
	var best uint32
	for _, w := range bag.Weapons {
		if w.WearerID != charID {
			continue
		}
		if best == 0 || w.InstanceID < best {
			best = w.InstanceID
		}
	}
	return best
}

// ensureDefaultEquipment 在读取装备或角色快照时幂等补齐默认武器与生活工具武器实例
// 仅新角色（无装备预设）创建默认武器；已有预设且武器槽为空时视为主动空槽，不重建；悬空引用且无穿戴时清零
// 老存档可能只有背包道具而没有对应武器实例，本函数按静态表补齐实例、写回角色预设与外观字段并持久化
// 调用方不持有 invMu，函数内部统一加锁，重复调用不会新增重复实例或改变既有实例号
// 返回的角色表就是本次补齐后已持久化的快照，供调用方直接构造回包以避免二次读取的时间差
//
// ensureDefaultEquipment idempotently backfills the default weapon and life tool instances when equipment or character snapshots are read
// It creates a default weapon only for new characters with no equipment presets; an existing empty weapon slot is intentional and is not rebuilt; dangling references with no wearer are cleared
// Old saves may hold the item without the weapon instance, so this function creates instances from static data and persists the preset and appearance fields
// Callers must not hold invMu because the function takes it, and repeated calls add no duplicate instances or change existing instance IDs
// It returns the persisted roster snapshot so callers can build replies without a second, racy read
func (e *Engine) ensureDefaultEquipment(pid uint32) map[uint32]CharacterState {
	if pid == 0 {
		return nil
	}
	e.invMu.Lock()
	defer e.invMu.Unlock()

	bag := e.loadEquipBag(pid)
	roster := e.loadCharacters(pid)
	bagChanged := false
	rosterChanged := false

	for charID, ch := range roster {
		if worn := wornWeaponForCharacter(bag, charID); worn != 0 {
			// 角色已穿戴武器时只修正指向错误实例的预设，不再额外生成默认武器
			// A character already wearing a weapon only gets a stale preset repaired, without creating another default weapon
			if w, ok := weaponByInstance(bag, presetZeroWeapon(ch)); !ok || w.WearerID != charID {
				if setPresetZeroWeapon(&ch, worn) {
					roster[charID] = ch
					rosterChanged = true
				}
			}
			continue
		}
		presetWeapon := presetZeroWeapon(ch)
		if len(ch.EquipmentPresets) > 0 {
			if presetWeapon == 0 {
				// 已有预设且武器槽为空表示玩家主动空槽，不重建默认武器
				// An existing preset with an empty weapon slot is an intentional empty slot and must not be rebuilt
				continue
			}
			if _, ok := weaponByInstance(bag, presetWeapon); !ok {
				// 预设指向不存在实例且角色未穿戴武器，清空悬空引用
				// The preset points to a missing instance and the character wears no weapon, so clear the dangling reference
				if setPresetZeroWeapon(&ch, 0) {
					roster[charID] = ch
					rosterChanged = true
				}
				continue
			}
			// 预设引用的实例仍存在但未被该角色穿戴，保留现状避免误改
			// The referenced instance still exists but is not worn by this character; leave it unchanged to avoid unintended edits
			continue
		}
		if e.tables == nil {
			continue
		}
		def, ok := e.tables.Characters[charID]
		if !ok || def.DefaultWeaponID == 0 {
			continue
		}
		if _, ok := e.tables.Weapons[def.DefaultWeaponID]; !ok {
			continue
		}
		instID := e.ensureWeaponForCharacter(&bag, def.DefaultWeaponID, charID)
		bagChanged = true
		if setPresetZeroWeapon(&ch, instID) {
			roster[charID] = ch
			rosterChanged = true
		}
	}

	inv := e.loadInventory(pid)
	for itemID, count := range inv {
		if count <= 0 || e.tables == nil {
			continue
		}
		def, ok := e.tables.WeaponByItemID[itemID]
		if !ok || def.ID == 0 || !isLifeToolWeaponType(def.WeaponType) {
			continue
		}
		exists := false
		for _, w := range bag.Weapons {
			if w.WeaponID == def.ID {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		bag.NextID++
		bag.Weapons = append(bag.Weapons, WeaponState{
			WeaponID: def.ID, InstanceID: bag.NextID,
			Level: 1, Star: 1, Durability: def.Durability,
		})
		bagChanged = true
	}

	for _, slot := range toolAppearanceSlots {
		var best uint32
		var bestWeaponID uint32
		hasBest := false
		for _, w := range bag.Weapons {
			if e.weaponToolType(w.WeaponID) != slot.weaponType {
				continue
			}
			if !hasBest || w.WeaponID < bestWeaponID || (w.WeaponID == bestWeaponID && w.InstanceID < best) {
				bestWeaponID = w.WeaponID
				best = w.InstanceID
				hasBest = true
			}
		}
		for charID, ch := range roster {
			cur := slot.get(ch)
			if best == 0 {
				if cur == 0 {
					continue
				}
				slot.set(&ch, 0)
				roster[charID] = ch
				rosterChanged = true
				continue
			}
			if cur == best {
				continue
			}
			if w, ok := weaponByInstance(bag, cur); ok && e.weaponToolType(w.WeaponID) == slot.weaponType && w.WeaponID == bestWeaponID {
				continue
			}
			slot.set(&ch, best)
			roster[charID] = ch
			rosterChanged = true
		}
	}

	if bagChanged {
		e.saveEquipBag(pid, bag)
	}
	if rosterChanged {
		_ = e.saveCharacters(pid, roster)
	}
	return roster
}

// equipmentInstanceKind 区分武器、护甲与映象三类按实例发放的装备
//
// equipmentInstanceKind distinguishes the weapon, armor, and poster instance kinds
type equipmentInstanceKind int

const (
	equipmentKindNone equipmentInstanceKind = iota
	equipmentKindWeapon
	equipmentKindArmor
	equipmentKindPoster
)

// equipmentKindForItem 按静态配置判断道具是否对应武器、护甲或映象，并返回配置编号
// 配置主键可直接命中三类索引，经道具编号反查时使用配置编号作为实例的配置编号
//
// equipmentKindForItem reports whether an item maps to a weapon, armor, or poster in static configuration and returns the configuration ID
// Configuration keys hit the three indexes directly, while item-ID lookups use the resolved configuration ID as the instance configuration ID
func (e *Engine) equipmentKindForItem(itemID uint32) (equipmentInstanceKind, uint32) {
	if e.tables == nil {
		return equipmentKindNone, 0
	}
	if _, ok := e.tables.Weapons[itemID]; ok {
		return equipmentKindWeapon, itemID
	}
	if w, ok := e.tables.WeaponByItemID[itemID]; ok && w.ID != 0 {
		return equipmentKindWeapon, w.ID
	}
	if _, ok := e.tables.Armors[itemID]; ok {
		return equipmentKindArmor, itemID
	}
	if a, ok := e.tables.ArmorByItemID[itemID]; ok && a.ID != 0 {
		return equipmentKindArmor, a.ID
	}
	if e.tables.Posters[itemID] {
		return equipmentKindPoster, itemID
	}
	return equipmentKindNone, 0
}

// allocateEquipmentInstances 为 count 件装备分配实例号并生成初始实例状态，但不把实例加入装备袋
// 只推进并落库实例号水位，实例本体由调用方暂存，入袋走 appendEquipmentInstances
// 宝箱开箱回包要在拾取入袋前展示装备实例号，客户端按实例号索引装备条目，缺实例号的条目会被丢弃且不弹领奖窗
//
// allocateEquipmentInstances allocates instance IDs for count equipment items and builds their initial states without adding them to the equipment bag
// Only the instance-ID watermark advances and persists; the caller stages the instances and bags them later through appendEquipmentInstances
// The treasure open reply must show equipment instance IDs before pickup credits the bag, and the client indexes equipment entries by instance ID, so entries without one get dropped and no reward popup appears
func (e *Engine) allocateEquipmentInstances(pid, itemID uint32, count int64) (equipmentInstanceKind, uint32, []WeaponState, []ArmorState, []PosterState, bool) {
	if count <= 0 {
		return equipmentKindNone, 0, nil, nil, nil, false
	}
	if count > 50 {
		count = 50
	}
	kind, cfgID := e.equipmentKindForItem(itemID)
	if kind == equipmentKindNone {
		return equipmentKindNone, 0, nil, nil, nil, false
	}

	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	var weapons []WeaponState
	var armors []ArmorState
	var posters []PosterState
	for i := int64(0); i < count; i++ {
		bag.NextID++
		instID := bag.NextID
		switch kind {
		case equipmentKindWeapon:
			weapons = append(weapons, WeaponState{
				WeaponID:   cfgID,
				InstanceID: instID,
				Level:      1,
				Star:       1,
				Durability: 100,
			})
		case equipmentKindArmor:
			armors = append(armors, ArmorState{
				ArmorID:    cfgID,
				InstanceID: instID,
				Level:      1,
			})
		case equipmentKindPoster:
			posters = append(posters, PosterState{
				PosterID:   cfgID,
				InstanceID: instID,
				Star:       1,
			})
		}
	}
	e.saveEquipBag(pid, bag)
	e.invMu.Unlock()
	return kind, cfgID, weapons, armors, posters, true
}

// appendEquipmentInstances 把已分配实例号的装备实例加入玩家装备袋并落库
//
// appendEquipmentInstances adds equipment instances whose IDs were already allocated to the player equipment bag and persists it
func (e *Engine) appendEquipmentInstances(pid uint32, weapons []WeaponState, armors []ArmorState, posters []PosterState) {
	if len(weapons) == 0 && len(armors) == 0 && len(posters) == 0 {
		return
	}
	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	bag.Weapons = append(bag.Weapons, weapons...)
	bag.Armors = append(bag.Armors, armors...)
	bag.Posters = append(bag.Posters, posters...)
	e.saveEquipBag(pid, bag)
	e.invMu.Unlock()
}

// grantEquipmentInstancesIfApplicable 判断道具是否对应武器、护甲或映象；若是则生成对应数量实例并返回最新的 ItemDetail 列表
//
// grantEquipmentInstancesIfApplicable checks if itemID is a weapon, armor, or poster; if so, creates instances and returns ItemDetail maps
func (e *Engine) grantEquipmentInstancesIfApplicable(pid, itemID uint32, count int64) ([]map[string]any, bool) {
	kind, cfgID, weapons, armors, posters, ok := e.allocateEquipmentInstances(pid, itemID, count)
	if !ok {
		return nil, false
	}
	e.appendEquipmentInstances(pid, weapons, armors, posters)

	details := make([]map[string]any, 0, len(weapons)+len(armors)+len(posters))
	switch kind {
	case equipmentKindWeapon:
		for _, w := range weapons {
			details = append(details, map[string]any{
				"mainItem": map[string]any{
					"itemId":  cfgID,
					"itemTag": "EBagItemTag_Weapon",
					"weapon":  w.toProtoMap(),
				},
			})
		}
	case equipmentKindArmor:
		for _, a := range armors {
			details = append(details, map[string]any{
				"mainItem": map[string]any{
					"itemId":  cfgID,
					"itemTag": "EBagItemTag_Armor",
					"armor":   a.toProtoMap(),
				},
			})
		}
	case equipmentKindPoster:
		for _, p := range posters {
			details = append(details, map[string]any{
				"mainItem": map[string]any{
					"itemId":  cfgID,
					"itemTag": "EBagItemTag_Poster",
					"poster":  p.toProtoMap(),
				},
			})
		}
	}
	return details, true
}

func sliceBounds(total int, startIdx, endIdx uint32) (int, int) {
	if total == 0 {
		return 0, 0
	}
	s := int(startIdx)
	if s < 0 {
		s = 0
	}
	if s > total {
		s = total
	}
	e := int(endIdx)
	if e <= 0 || e > total {
		e = total
	}
	if e < s {
		e = s
	}
	return s, e
}

func (e *Engine) handleGetWeapon(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	startIdx := readUint32Field(req, "startIndex")
	endIdx := readUint32Field(req, "endIndex")

	e.ensureDefaultEquipment(pid)

	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	e.invMu.Unlock()

	s, end := sliceBounds(len(bag.Weapons), startIdx, endIdx)
	out := make([]map[string]any, 0, end-s)
	for _, w := range bag.Weapons[s:end] {
		out = append(out, w.toProtoMap())
	}
	_ = sess.SendJSON(1402, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"weapons":  out,
		"totalNum": uint32(len(bag.Weapons)),
		"endIndex": uint32(end),
	})
}

func (e *Engine) handleGetArmor(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	startIdx := readUint32Field(req, "startIndex")
	endIdx := readUint32Field(req, "endIndex")

	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	e.invMu.Unlock()

	s, end := sliceBounds(len(bag.Armors), startIdx, endIdx)
	out := make([]map[string]any, 0, end-s)
	for _, a := range bag.Armors[s:end] {
		out = append(out, a.toProtoMap())
	}
	_ = sess.SendJSON(1404, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"armors":   out,
		"totalNum": uint32(len(bag.Armors)),
		"endIndex": uint32(end),
	})
}

func (e *Engine) handleGetPoster(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	startIdx := readUint32Field(req, "startIndex")
	endIdx := readUint32Field(req, "endIndex")

	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	e.invMu.Unlock()

	s, end := sliceBounds(len(bag.Posters), startIdx, endIdx)
	out := make([]map[string]any, 0, end-s)
	for _, p := range bag.Posters[s:end] {
		out = append(out, p.toProtoMap())
	}
	_ = sess.SendJSON(1406, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"posters":  out,
		"totalNum": uint32(len(bag.Posters)),
		"endIndex": uint32(end),
	})
}

func (e *Engine) handleGetAllCharacterEquip(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	e.invMu.Unlock()

	items := make([]map[string]any, 0)
	for _, w := range bag.Weapons {
		if w.WearerID != 0 {
			items = append(items, map[string]any{"mainItem": map[string]any{"itemId": w.WeaponID, "itemTag": "EBagItemTag_Weapon", "weapon": w.toProtoMap()}})
		}
	}
	for _, a := range bag.Armors {
		if a.WearerID != 0 {
			items = append(items, map[string]any{"mainItem": map[string]any{"itemId": a.ArmorID, "itemTag": "EBagItemTag_Armor", "armor": a.toProtoMap()}})
		}
	}
	for _, p := range bag.Posters {
		if p.WearerID != 0 {
			items = append(items, map[string]any{"mainItem": map[string]any{"itemId": p.PosterID, "itemTag": "EBagItemTag_Poster", "poster": p.toProtoMap()}})
		}
	}
	_ = sess.SendJSON(1416, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"items":  items,
	})
}

func (e *Engine) handleLockEquip(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	instID := readUint32Field(req, "instanceId")

	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	for i := range bag.Weapons {
		if bag.Weapons[i].InstanceID == instID {
			bag.Weapons[i].IsLock = !bag.Weapons[i].IsLock
		}
	}
	for i := range bag.Armors {
		if bag.Armors[i].InstanceID == instID {
			bag.Armors[i].IsLock = !bag.Armors[i].IsLock
		}
	}
	e.saveEquipBag(pid, bag)
	e.invMu.Unlock()

	_ = sess.SendJSON(1428, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
}

// strengthCost 描述强化一级所需的一项材料及其数量
//
// strengthCost describes one material and its count required for a single strengthening level
type strengthCost struct {
	itemID uint32
	count  int64
}

// dynamicInt32 读取静态表行中的整型字段，字段缺失时返回 0
//
// dynamicInt32 reads an integer field from a static table row and returns 0 when the field is absent
func dynamicInt32(row *dynamicpb.Message, name protoreflect.Name) int32 {
	fd := row.Descriptor().Fields().ByName(name)
	if fd == nil {
		return 0
	}
	return int32(row.Get(fd).Int())
}

// strengthCostRow 从强化等级行中读取全部消耗项，字段名由武器与护甲表分别传入
//
// strengthCostRow reads all cost entries from one strengthening level row, with field names supplied per table
func strengthCostRow(levelRow *dynamicpb.Message, costField protoreflect.Name) []strengthCost {
	fd := levelRow.Descriptor().Fields().ByName(costField)
	if fd == nil || !fd.IsList() {
		return nil
	}
	list := levelRow.Get(fd).List()
	costs := make([]strengthCost, 0, list.Len())
	for i := 0; i < list.Len(); i++ {
		costRow, ok := list.Get(i).Message().(*dynamicpb.Message)
		if !ok {
			continue
		}
		itemID := uint32(dynamicInt32(costRow, "NeedItemID"))
		count := int64(dynamicInt32(costRow, "NeedItemCount"))
		if itemID != 0 && count > 0 {
			costs = append(costs, strengthCost{itemID: itemID, count: count})
		}
	}
	return costs
}

// weaponStrengthCost 按武器实例对应的强化组与目标等级读取消耗，配置缺失时返回 ok=false
//
// weaponStrengthCost resolves the cost for one weapon group and target level, returning ok=false when config is missing
func (e *Engine) weaponStrengthCost(cfgID, targetLevel uint32) ([]strengthCost, bool) {
	if e.tables == nil {
		return nil, false
	}
	groupRows, err := e.tables.LoadSheet("Weapon", "WeaponStrengthen")
	if err != nil {
		return nil, false
	}
	group, ok := groupRows[int32(cfgID)]
	if !ok {
		return nil, false
	}
	fd := group.Descriptor().Fields().ByName("WeaponStrengthenGroupInfo")
	if fd == nil || !fd.IsList() {
		return nil, false
	}
	list := group.Get(fd).List()
	for i := 0; i < list.Len(); i++ {
		levelRow, ok := list.Get(i).Message().(*dynamicpb.Message)
		if !ok || uint32(dynamicInt32(levelRow, "Level")) != targetLevel {
			continue
		}
		return strengthCostRow(levelRow, "WeaponStrengthNeedItem"), true
	}
	return nil, false
}

// armorStrengthCost 按护甲实例对应的强化组与目标等级读取消耗，配置缺失时返回 ok=false
//
// armorStrengthCost resolves the cost for one armor group and target level, returning ok=false when config is missing
func (e *Engine) armorStrengthCost(cfgID, targetLevel uint32) ([]strengthCost, bool) {
	if e.tables == nil {
		return nil, false
	}
	groupRows, err := e.tables.LoadSheet("Armor", "ArmorStrengthen")
	if err != nil {
		return nil, false
	}
	group, ok := groupRows[int32(cfgID)]
	if !ok {
		return nil, false
	}
	fd := group.Descriptor().Fields().ByName("ArmorStrengthenGroupInfo")
	if fd == nil || !fd.IsList() {
		return nil, false
	}
	list := group.Get(fd).List()
	for i := 0; i < list.Len(); i++ {
		levelRow, ok := list.Get(i).Message().(*dynamicpb.Message)
		if !ok || uint32(dynamicInt32(levelRow, "Level")) != targetLevel {
			continue
		}
		return strengthCostRow(levelRow, "ArmorStrengthNeedItem"), true
	}
	return nil, false
}

// weaponStrengthConfigID 读取武器实例对应静态表中的强化组 ID
//
// weaponStrengthConfigID returns the strengthening group ID from the static weapon definition
func (e *Engine) weaponStrengthConfigID(weaponID uint32) (uint32, bool) {
	if e.tables == nil {
		return 0, false
	}
	rows, err := e.tables.LoadSheet("Weapon", "Weapon")
	if err != nil {
		return 0, false
	}
	row, ok := rows[int32(weaponID)]
	if !ok {
		return 0, false
	}
	groupID := dynamicInt32(row, "RollSpellGroupID")
	return uint32(groupID) * 100, groupID > 0
}

// armorStrengthConfigID 读取护甲实例对应静态表中的强化组 ID
//
// armorStrengthConfigID returns the strengthening group ID from the static armor definition
func (e *Engine) armorStrengthConfigID(armorID uint32) (uint32, bool) {
	if e.tables == nil {
		return 0, false
	}
	rows, err := e.tables.LoadSheet("Armor", "Armor")
	if err != nil {
		return 0, false
	}
	row, ok := rows[int32(armorID)]
	if !ok {
		return 0, false
	}
	groupID := dynamicInt32(row, "ArmorPropertyID")
	return uint32(groupID), groupID > 0
}

// consumeStrengthCosts 逐项扣除强化材料，任一项余额不足或扣费失败时返回 false
//
// consumeStrengthCosts deducts each strengthening material, returning false when any balance is insufficient or a deduction fails
func (e *Engine) consumeStrengthCosts(pid uint32, costs []strengthCost) bool {
	for _, cost := range costs {
		ok, err := e.ConsumeItem(pid, cost.itemID, cost.count)
		if !ok || err != nil {
			return false
		}
	}
	return true
}

func (e *Engine) handleWeaponStrength(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	instID := readUint32Field(req, "weaponInstanceId")

	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	found := false
	var weaponID, curLv uint32
	for i := range bag.Weapons {
		if bag.Weapons[i].InstanceID == instID {
			found = true
			weaponID = bag.Weapons[i].WeaponID
			curLv = bag.Weapons[i].StrengthLevel
			break
		}
	}
	e.invMu.Unlock()
	if !found {
		_ = sess.SendJSON(1962, pkt.Head.PacketID, map[string]any{"status": "StatusCode_CFG_NOT_FOUND", "weaponInstanceId": instID, "strengthLevel": uint32(0)})
		return
	}

	cfgID, ok := e.weaponStrengthConfigID(weaponID)
	if !ok {
		_ = sess.SendJSON(1962, pkt.Head.PacketID, map[string]any{"status": "StatusCode_CFG_NOT_FOUND", "weaponInstanceId": instID, "strengthLevel": curLv})
		return
	}
	costs, ok := e.weaponStrengthCost(cfgID, curLv+1)
	if !ok {
		_ = sess.SendJSON(1962, pkt.Head.PacketID, map[string]any{"status": "StatusCode_CFG_NOT_FOUND", "weaponInstanceId": instID, "strengthLevel": curLv})
		return
	}
	if !e.consumeStrengthCosts(pid, costs) {
		_ = sess.SendJSON(1962, pkt.Head.PacketID, map[string]any{
			"status":           "StatusCode_ITEM_NOT_ENOUGH",
			"weaponInstanceId": instID,
			"strengthLevel":    curLv,
		})
		return
	}

	e.invMu.Lock()
	bag = e.loadEquipBag(pid)
	newLv := curLv
	for i := range bag.Weapons {
		if bag.Weapons[i].InstanceID == instID {
			bag.Weapons[i].StrengthLevel++
			newLv = bag.Weapons[i].StrengthLevel
			break
		}
	}
	e.saveEquipBag(pid, bag)
	e.invMu.Unlock()

	_ = sess.SendJSON(1962, pkt.Head.PacketID, map[string]any{
		"status":           "StatusCode_OK",
		"weaponInstanceId": instID,
		"strengthLevel":    newLv,
	})
}

func (e *Engine) handleArmorStrength(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	instID := readUint32Field(req, "armorInstanceId")

	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	found := false
	var armorID, curLv uint32
	for i := range bag.Armors {
		if bag.Armors[i].InstanceID == instID {
			found = true
			armorID = bag.Armors[i].ArmorID
			curLv = bag.Armors[i].StrengthLevel
			break
		}
	}
	e.invMu.Unlock()
	if !found {
		_ = sess.SendJSON(1964, pkt.Head.PacketID, map[string]any{"status": "StatusCode_CFG_NOT_FOUND", "armorInstanceId": instID, "strengthLevel": uint32(0)})
		return
	}

	cfgID, ok := e.armorStrengthConfigID(armorID)
	if !ok {
		_ = sess.SendJSON(1964, pkt.Head.PacketID, map[string]any{"status": "StatusCode_CFG_NOT_FOUND", "armorInstanceId": instID, "strengthLevel": curLv})
		return
	}
	costs, ok := e.armorStrengthCost(cfgID, curLv+1)
	if !ok {
		_ = sess.SendJSON(1964, pkt.Head.PacketID, map[string]any{"status": "StatusCode_CFG_NOT_FOUND", "armorInstanceId": instID, "strengthLevel": curLv})
		return
	}
	if !e.consumeStrengthCosts(pid, costs) {
		_ = sess.SendJSON(1964, pkt.Head.PacketID, map[string]any{
			"status":          "StatusCode_ITEM_NOT_ENOUGH",
			"armorInstanceId": instID,
			"strengthLevel":   curLv,
		})
		return
	}

	e.invMu.Lock()
	bag = e.loadEquipBag(pid)
	newLv := curLv
	for i := range bag.Armors {
		if bag.Armors[i].InstanceID == instID {
			bag.Armors[i].StrengthLevel++
			newLv = bag.Armors[i].StrengthLevel
			break
		}
	}
	e.saveEquipBag(pid, bag)
	e.invMu.Unlock()

	_ = sess.SendJSON(1964, pkt.Head.PacketID, map[string]any{
		"status":          "StatusCode_OK",
		"armorInstanceId": instID,
		"strengthLevel":   newLv,
	})
}

func (e *Engine) handlePosterStarUp(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	instID := readUint32Field(req, "posterInstanceId")

	var costIDs []uint32
	if rawList, ok := req["costPosterInstanceId"].([]any); ok {
		for _, v := range rawList {
			if n, ok := v.(float64); ok && n > 0 {
				costIDs = append(costIDs, uint32(n))
			}
		}
	}
	costSet := make(map[uint32]bool, len(costIDs))
	for _, cid := range costIDs {
		costSet[cid] = true
	}

	var newStar uint32 = 1
	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	kept := make([]PosterState, 0, len(bag.Posters))
	for _, p := range bag.Posters {
		if p.InstanceID == instID {
			if p.Star < 5 {
				p.Star++
			}
			newStar = p.Star
			kept = append(kept, p)
			continue
		}
		if !costSet[p.InstanceID] {
			kept = append(kept, p)
		}
	}
	bag.Posters = kept
	e.saveEquipBag(pid, bag)
	e.invMu.Unlock()

	log.Printf("[game] PosterStarUp pid=%d posterInst=%d newStar=%d consumed=%d", pid, instID, newStar, len(costIDs))
	_ = sess.SendJSON(1422, pkt.Head.PacketID, map[string]any{
		"status":               "StatusCode_OK",
		"posterInstanceId":     instID,
		"costPosterInstanceId": costIDs,
		"star":                 newStar,
		"character":            []map[string]any{},
	})
}

func (e *Engine) handleCharacterEquipUpdate(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	charID := readUint32Field(req, "charId")
	if charID == 0 {
		charID = DefaultStarterCharID
	}
	preset, _ := req["equipmentPreset"].(map[string]any)
	if preset == nil {
		preset = map[string]any{"presetIndex": uint32(0)}
	}
	presetIdx := readUint32Field(preset, "presetIndex")

	// 收集本预设内所有穿戴中的装备实例 ID 并同步更新 wearerId
	//
	// Collect equipped instance IDs from the preset and update wearerId on instances
	weaponInst := readUint32Field(preset, "weapon")
	armorInsts := map[uint32]bool{}
	if armors, ok := preset["armors"].([]any); ok {
		for _, a := range armors {
			if am, ok := a.(map[string]any); ok {
				if aid := readUint32Field(am, "armorId"); aid != 0 {
					armorInsts[aid] = true
				}
			}
		}
	}
	posterInsts := map[uint32]bool{}
	if posters, ok := preset["posters"].([]any); ok {
		for _, p := range posters {
			if pm, ok := p.(map[string]any); ok {
				if pidVal := readUint32Field(pm, "posterId"); pidVal != 0 {
					posterInsts[pidVal] = true
				}
			}
		}
	}

	e.invMu.Lock()
	bag := e.loadEquipBag(pid)
	for i := range bag.Weapons {
		if bag.Weapons[i].WearerID == charID {
			bag.Weapons[i].WearerID = 0
		}
		if weaponInst != 0 && bag.Weapons[i].InstanceID == weaponInst {
			bag.Weapons[i].WearerID = charID
		}
	}
	for i := range bag.Armors {
		if bag.Armors[i].WearerID == charID {
			bag.Armors[i].WearerID = 0
		}
		if armorInsts[bag.Armors[i].InstanceID] {
			bag.Armors[i].WearerID = charID
		}
	}
	for i := range bag.Posters {
		if bag.Posters[i].WearerID == charID {
			bag.Posters[i].WearerID = 0
		}
		if posterInsts[bag.Posters[i].InstanceID] {
			bag.Posters[i].WearerID = charID
		}
	}
	e.saveEquipBag(pid, bag)

	roster := e.loadCharacters(pid)
	ch, ok := roster[charID]
	if !ok {
		ch = e.defaultCharacterState(charID)
	}
	replaced := false
	for i, existing := range ch.EquipmentPresets {
		if readUint32Field(existing, "presetIndex") == presetIdx {
			ch.EquipmentPresets[i] = preset
			replaced = true
			break
		}
	}
	if !replaced {
		ch.EquipmentPresets = append(ch.EquipmentPresets, preset)
	}
	sort.Slice(ch.EquipmentPresets, func(i, j int) bool {
		return readUint32Field(ch.EquipmentPresets[i], "presetIndex") < readUint32Field(ch.EquipmentPresets[j], "presetIndex")
	})
	roster[charID] = ch
	_ = e.saveCharacters(pid, roster)
	e.invMu.Unlock()

	_ = sess.SendJSON(1418, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"character": []map[string]any{ch.toProtoMap()},
		"items":     []map[string]any{},
	})
	e.broadcastScenePlayerUpdateIfCharacter(sess, "SceneActionType_UPDATE_EQUIP", charID)
}

func (e *Engine) handleCharacterEquipPresetSwitch(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	charID := readUint32Field(req, "charId")
	idx := readUint32Field(req, "presetIndex")
	if charID == 0 {
		charID = DefaultStarterCharID
	}

	e.invMu.Lock()
	roster := e.loadCharacters(pid)
	ch, ok := roster[charID]
	if !ok {
		ch = e.defaultCharacterState(charID)
	}
	ch.InUseEquipmentPresetIndex = idx
	roster[charID] = ch
	_ = e.saveCharacters(pid, roster)

	// 切换预设后把穿戴关系同步到新预设的武器实例，避免下次登录自修复时按旧 wearer_id 改回上一套武器
	// After switching presets, align the wearer relation with the new preset's weapon instance so the next login repair does not restore the previous weapon from the stale wearer ID
	bag := e.loadEquipBag(pid)
	presetWeapon := activePresetWeapon(ch)
	for i := range bag.Weapons {
		if bag.Weapons[i].WearerID == charID {
			bag.Weapons[i].WearerID = 0
		}
		if presetWeapon != 0 && bag.Weapons[i].InstanceID == presetWeapon {
			bag.Weapons[i].WearerID = charID
		}
	}
	e.saveEquipBag(pid, bag)
	e.invMu.Unlock()

	_ = sess.SendJSON(1420, pkt.Head.PacketID, map[string]any{
		"status":      "StatusCode_OK",
		"presetIndex": idx,
		"items":       []map[string]any{},
	})
	e.broadcastScenePlayerUpdateIfCharacter(sess, "SceneActionType_UPDATE_EQUIP", charID)
}

// sceneWeaponForCharacter 解析场景快照应展示的武器配置 ID 与星级
// 优先读取在用装备预设指向的武器实例，再回退到该角色实际穿戴实例、角色静态默认武器，最后使用内置初始武器
// 武器实例号只用于在 EquipBagState.Weapons 中查实例，返回的 weaponID 才是 SceneCharacter.weaponId 所需的配置 ID
//
// sceneWeaponForCharacter resolves the weapon config ID and star a scene snapshot should render
// It prefers the weapon instance referenced by the active equipment preset, then the instance actually worn by the character, then the character's static default weapon, and finally the bundled starter weapon
// The instance ID is only used to look up EquipBagState.Weapons, while the returned weaponID is the config ID required by SceneCharacter.weaponId
func (e *Engine) sceneWeaponForCharacter(bag EquipBagState, ch CharacterState) (uint32, uint32) {
	if instID := activePresetWeapon(ch); instID != 0 {
		if w, ok := weaponByInstance(bag, instID); ok && w.WeaponID != 0 {
			return w.WeaponID, sceneWeaponStar(w.Star)
		}
	}
	if instID := wornWeaponForCharacter(bag, ch.CharacterID); instID != 0 {
		if w, ok := weaponByInstance(bag, instID); ok && w.WeaponID != 0 {
			return w.WeaponID, sceneWeaponStar(w.Star)
		}
	}
	if e.tables != nil {
		if def, ok := e.tables.Characters[ch.CharacterID]; ok && def.DefaultWeaponID != 0 {
			return def.DefaultWeaponID, 1
		}
	}
	return DefaultStarterWeaponID, 1
}

// sceneWeaponStar 把缺失的实例星级归一为 1，避免老存档的零值让客户端显示无星武器
//
// sceneWeaponStar normalizes a missing instance star to 1 so legacy zero values do not render a starless weapon
func sceneWeaponStar(star uint32) uint32 {
	if star == 0 {
		return 1
	}
	return star
}

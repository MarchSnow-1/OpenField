// 本文件实现 OpenField 的角色列表持久化、编队管理、角色养成（升级/突破/升星/技能）与时装预设处理器
// 角色和编队数据以 JSON 存入统一存储接口的 player_kv（namespace="characters"），避免频繁修改关系表结构
//
// This file implements character roster persistence, team updates, character progression (level/break/star/skill), and outfit preset handlers
// Character and team state are persisted as JSON in player_kv (namespace="characters") via store.Store for schema flexibility
package game

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const (
	charNamespace = "characters"
	charRosterKey = "roster_json"
	charTeamKey   = "team_json"

	// 角色养成回包状态字面量取自 net_full_descriptor_set.bytes 的 StatusCode 枚举名
	//
	// Character progression status literals use the StatusCode enum names from net_full_descriptor_set.bytes
	charStatusOK        = "StatusCode_OK"
	charStatusNotFound  = "StatusCode_CFG_NOT_FOUND"
	charStatusItemShort = "StatusCode_ITEM_NOT_ENOUGH"

	// 角色升级表不可用时每本经验书给出的保底经验值，用于纪念模式下的本地体验
	//
	// Fallback experience per book when the level table is unavailable, keeping local play usable in memorial mode
	defaultCharBookExp uint32 = 1000

	// 经验书档位不可用时按背包中已拥有的经验书兜底，档位顺序取 Item 表中 NewBagItemTag 为 19 的道具编号升序
	//
	// When the tier config is unavailable, owned experience books in the bag are used as a fallback ordered by ascending NewBagItemTag 19 item IDs
	charExpBookTag int32 = 19

	// 角色升级按经验换算消耗的游戏币道具编号，与买游戏币发放的通用游戏币一致
	//
	// The game-coin item consumed by experience-based level ups, matching the generic game coin granted by the buy request
	charLevelUpCoinItemID uint32 = 101

	// 技能等级上限在没有 SpellInfo 配置时使用的保底值
	//
	// Fallback skill level cap when no SpellInfo configuration is present
	defaultSkillMaxLevel uint32 = 20
)

func charDynamicInt32(row *dynamicpb.Message, name string) int32 {
	if row == nil {
		return 0
	}
	fd := row.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || fd.IsList() {
		return 0
	}
	switch fd.Kind() {
	case protoreflect.Int32Kind, protoreflect.Int64Kind,
		protoreflect.Uint32Kind, protoreflect.Uint64Kind:
		return int32(row.Get(fd).Int())
	default:
		return 0
	}
}

func charDynamicInt32List(row *dynamicpb.Message, name string) []int32 {
	if row == nil {
		return nil
	}
	fd := row.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || !fd.IsList() {
		return nil
	}
	switch fd.Kind() {
	case protoreflect.Int32Kind, protoreflect.Int64Kind,
		protoreflect.Uint32Kind, protoreflect.Uint64Kind:
	default:
		return nil
	}
	list := row.Get(fd).List()
	out := make([]int32, 0, list.Len())
	for i := 0; i < list.Len(); i++ {
		out = append(out, int32(list.Get(i).Int()))
	}
	return out
}

func charDynamicRows(row *dynamicpb.Message, name string) []*dynamicpb.Message {
	if row == nil {
		return nil
	}
	fd := row.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || !fd.IsList() || fd.Kind() != protoreflect.MessageKind {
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

// consumeCharMaterials 先聚合材料需求并核对余额，全部满足后逐个扣除
// 任一项不足时直接返回 false 且不改动背包，调用方据此拒绝本次养成
//
// consumeCharMaterials aggregates material needs, checks balances, then deducts each item
// It returns false without touching the inventory when any balance is short, so the caller rejects the upgrade
func (e *Engine) consumeCharMaterials(pid uint32, needs []gamedata.RewardItem) bool {
	merged := make(map[uint32]int64)
	for _, need := range needs {
		if need.ItemID != 0 && need.Count > 0 {
			merged[need.ItemID] += int64(need.Count)
		}
	}
	if len(merged) == 0 {
		return true
	}
	inv := e.loadInventory(pid)
	for itemID, count := range merged {
		if inv[itemID] < count {
			return false
		}
	}
	for itemID, count := range merged {
		ok, err := e.ConsumeItem(pid, itemID, count)
		if !ok || err != nil {
			return false
		}
	}
	return true
}

func (e *Engine) charMaterialDetail(itemID uint32, count uint32) map[string]any {
	return e.buildSinglePackItem(itemID, int64(count))
}

type CharacterState struct {
	CharacterID               uint32            `json:"character_id"`
	Level                     uint32            `json:"level"`
	MaxLevel                  uint32            `json:"max_level"`
	Exp                       uint32            `json:"exp"`
	Star                      uint32            `json:"star"`
	InUseEquipmentPresetIndex uint32            `json:"in_use_equipment_preset_index"`
	EquipmentPresets          []map[string]any  `json:"equipment_presets"`
	InUseOutfitPresetIndex    uint32            `json:"in_use_outfit_preset_index"`
	OutfitPresets             []map[string]any  `json:"outfit_presets"`
	Skills                    map[uint32]uint32 `json:"skills"`
	FishingRodInstanceID      uint32            `json:"fishing_rod_instance_id"`
	InsectNetInstanceID       uint32            `json:"insect_net_instance_id"`
	LoggingAxeInstanceID      uint32            `json:"logging_axe_instance_id"`
	MiningHammerInstanceID    uint32            `json:"mining_hammer_instance_id"`
	// 纪念章 MASTER 付费解锁标记，持久化后客户端按此字段解锁 MASTER 栏
	//
	// Paid unlock flag for the memorial MASTER tab, persisted so the client unlocks the MASTER tab from this field
	IsUnlockPayment bool `json:"is_unlock_payment"`
}

type TeamState struct {
	Char1 uint32 `json:"char1"`
	Char2 uint32 `json:"char2"`
	Char3 uint32 `json:"char3"`
}

// 控制台添加角色的错误分类，供调用方按语言渲染未知账号与未知角色编号
//
// Error classes for console character grants, letting callers render unknown accounts and unknown character IDs in their own language
var (
	ErrAccountNotFound    = errors.New("account not found")
	ErrUnknownCharacterID = errors.New("unknown character id")
)

type CharacterGrantError struct {
	UID        uint32
	UnknownIDs []uint32
	Cause      error
}

func (err *CharacterGrantError) Error() string {
	if errors.Is(err.Cause, ErrAccountNotFound) {
		return fmt.Sprintf("account uid=%d not found", err.UID)
	}
	return fmt.Sprintf("unknown character ids %v for uid=%d", err.UnknownIDs, err.UID)
}

func (err *CharacterGrantError) Unwrap() error {
	return err.Cause
}

type CharacterGrantResult struct {
	Added   []uint32
	Skipped []uint32
}

func (e *Engine) defaultCharacterState(charID uint32) CharacterState {
	clothes := DefaultStarterClothesID
	hair := DefaultStarterHairID
	var hat, orn uint32
	skills := map[uint32]uint32{}

	if charID == DefaultStarterCharID {
		// 初始主角保留默认服装、发型与技能编号，避免客户端网格加载失败
		//
		// Keep the default clothes, hair, and skills for the starter character so Unity renders the mesh reliably
		skills[1010700] = 1
		skills[1010715] = 1
		skills[1010725] = 1
	} else if e.tables != nil {
		if def, ok := e.tables.Characters[charID]; ok {
			if def.ClothID != 0 {
				clothes = def.ClothID
			}
			if def.HairID != 0 {
				hair = def.HairID
			}
			hat = def.HatID
			orn = def.OrnID
			for _, sid := range def.SpellIDs {
				skills[sid] = 1
			}
		}
	}

	presets := make([]map[string]any, 0, 3)
	for i := uint32(0); i < 3; i++ {
		p := map[string]any{
			"presetIndex":    i,
			"clothes":        clothes,
			"hair":           hair,
			"outfitHideInfo": map[string]any{},
		}
		if hat != 0 {
			p["hat"] = hat
		}
		if orn != 0 {
			p["ornament"] = orn
		}
		presets = append(presets, p)
	}

	maxLevel := uint32(20)
	if e.tables != nil {
		if lv := e.tables.InitialMaxLevel(charID); lv > 0 {
			maxLevel = lv
		}
	}

	return CharacterState{
		CharacterID:            charID,
		Level:                  1,
		MaxLevel:               maxLevel,
		Exp:                    0,
		Star:                   1,
		InUseOutfitPresetIndex: 0,
		OutfitPresets:          presets,
		Skills:                 skills,
	}
}

// normalizeOutfitHideInfo 把任意来源的隐藏开关整理成同时包含 hideOrn 与 hideBraid 的完整映射
// 缺失的键按 false 补齐，非布尔值与缺失输入同样按 false 处理，使回包字段集合不随存档形态变化
//
// normalizeOutfitHideInfo turns a hide-toggle source of any shape into a full map carrying both hideOrn and hideBraid
// Missing keys fall back to false, and non-boolean or nil input is treated the same way so reply field sets never depend on save shape
func normalizeOutfitHideInfo(raw any) map[string]any {
	out := map[string]any{
		"hideOrn":   false,
		"hideBraid": false,
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return out
	}
	if b, ok := m["hideOrn"].(bool); ok {
		out["hideOrn"] = b
	}
	if b, ok := m["hideBraid"].(bool); ok {
		out["hideBraid"] = b
	}
	return out
}

// outfitHideInfoFromPreset 读取预设中的隐藏开关，优先取 outfitHideInfo，其次兼容只写入 hideInfo 的历史形态
//
// outfitHideInfoFromPreset reads the hide toggles of one preset, preferring outfitHideInfo and falling back to a legacy hideInfo-only shape
func outfitHideInfoFromPreset(preset map[string]any) any {
	if preset == nil {
		return nil
	}
	if raw, ok := preset["outfitHideInfo"]; ok && raw != nil {
		return raw
	}
	return preset["hideInfo"]
}

// applyOutfitHideInfo 把归一化后的隐藏开关写入预设，只改写 outfitHideInfo 并保留其余字段
//
// applyOutfitHideInfo writes the normalized hide toggles into a preset, touching only outfitHideInfo and leaving other fields intact
func applyOutfitHideInfo(preset map[string]any, raw any) {
	if preset == nil {
		return
	}
	preset["outfitHideInfo"] = normalizeOutfitHideInfo(raw)
}

// findOutfitPresetIndex 返回 presetIndex 等于 idx 的预设下标，未命中时返回 -1
//
// findOutfitPresetIndex returns the slice index of the preset whose presetIndex equals idx, or -1 when no slot matches
func findOutfitPresetIndex(presets []map[string]any, idx uint32) int {
	for i, p := range presets {
		if readUint32Field(p, "presetIndex") == idx {
			return i
		}
	}
	return -1
}

// ensureOutfitPreset 返回可写的在用时装预设，槽位缺失时补出该槽并追加到末尾
// 补槽的服装与发型取自当前实际生效的外观，因此切换隐藏开关不会顺带改变角色外观
// 调用方需持有 invMu 并在修改后保存角色表；返回的下标指向角色的 OutfitPresets 切片
//
// ensureOutfitPreset returns a writable active outfit preset, appending the missing slot when the active index has no slot
// A created slot copies the appearance currently in effect, so toggling a hide switch never changes the character's look
// Callers must hold invMu and persist the roster after writing; the returned index points into the character's OutfitPresets slice
func (e *Engine) ensureOutfitPreset(ch *CharacterState) (int, map[string]any) {
	if ch == nil {
		return -1, nil
	}
	idx := ch.InUseOutfitPresetIndex
	if i := findOutfitPresetIndex(ch.OutfitPresets, idx); i >= 0 {
		if ch.OutfitPresets[i] == nil {
			ch.OutfitPresets[i] = map[string]any{"presetIndex": idx}
		}
		return i, ch.OutfitPresets[i]
	}

	// 生效外观优先取场景同步会回落的第一个槽位，两者都缺失时退回该角色的默认外观
	//
	// The appearance in effect comes from the first slot that scene sync falls back to, and from the character defaults when no slot exists
	var source map[string]any
	if len(ch.OutfitPresets) > 0 {
		source = ch.OutfitPresets[0]
	}
	if source == nil {
		for _, def := range e.defaultCharacterState(ch.CharacterID).OutfitPresets {
			if readUint32Field(def, "presetIndex") == idx {
				source = def
				break
			}
		}
	}
	if source == nil {
		source = map[string]any{}
	}

	preset := map[string]any{"presetIndex": idx}
	for _, key := range []string{"clothes", "hair", "hat", "ornament",
		"hatDyeSchemeIndex", "hairDyeSchemeIndex", "clothesDyeSchemeIndex", "ornamentDyeSchemeIndex"} {
		if v, ok := source[key]; ok {
			preset[key] = v
		}
	}
	if _, ok := preset["clothes"]; !ok {
		preset["clothes"] = DefaultStarterClothesID
	}
	if _, ok := preset["hair"]; !ok {
		preset["hair"] = DefaultStarterHairID
	}
	applyOutfitHideInfo(preset, outfitHideInfoFromPreset(source))
	ch.OutfitPresets = append(ch.OutfitPresets, preset)
	return len(ch.OutfitPresets) - 1, preset
}

// mergeOutfitPreset 把请求预设合并进目标槽位，未携带 outfitHideInfo 时沿用该槽已有隐藏开关
// 其余字段仍按请求整槽覆盖，携带了 outfitHideInfo 的请求以请求值归一化后写入
//
// mergeOutfitPreset merges a request preset into a slot, keeping the slot's existing hide toggles when the request carries none
// Remaining fields are still overwritten as a whole slot, and a request carrying outfitHideInfo writes its normalized value
func mergeOutfitPreset(target map[string]any, incoming map[string]any) {
	if target == nil || incoming == nil {
		return
	}
	var hideRaw any
	hideProvided := false
	for _, key := range []string{"outfitHideInfo", "hideInfo"} {
		if raw, ok := incoming[key]; ok && raw != nil {
			hideRaw = raw
			hideProvided = true
			break
		}
	}
	for k, v := range incoming {
		if k == "outfitHideInfo" || k == "hideInfo" {
			continue
		}
		target[k] = v
	}
	if !hideProvided {
		hideRaw = outfitHideInfoFromPreset(target)
	}
	applyOutfitHideInfo(target, hideRaw)
}

func (c CharacterState) toProtoMap() map[string]any {
	skillList := make([]map[string]any, 0, len(c.Skills))
	sids := make([]uint32, 0, len(c.Skills))
	for sid := range c.Skills {
		sids = append(sids, sid)
	}
	sort.Slice(sids, func(i, j int) bool { return sids[i] < sids[j] })
	for _, sid := range sids {
		skillList = append(skillList, map[string]any{
			"skillId":    sid,
			"skillLevel": c.Skills[sid],
		})
	}
	if len(skillList) == 0 {
		skillList = []map[string]any{
			{"skillId": uint32(1010700), "skillLevel": uint32(1)},
			{"skillId": uint32(1010715), "skillLevel": uint32(1)},
			{"skillId": uint32(1010725), "skillLevel": uint32(1)},
		}
	}

	presets := make([]map[string]any, 0, 3)
	for _, p := range c.OutfitPresets {
		cp := make(map[string]any, len(p)+1)
		for k, v := range p {
			cp[k] = v
		}
		// 隐藏开关在回包中始终补成显式的两个布尔值，旧存档的空对象与单字段写入因此得到统一形态
		//
		// Hide toggles are always emitted as two explicit booleans, so empty objects and partial writes in old saves share one shape
		applyOutfitHideInfo(cp, outfitHideInfoFromPreset(p))
		presets = append(presets, cp)
	}
	for uint32(len(presets)) < 3 {
		presets = append(presets, map[string]any{
			"presetIndex":    uint32(len(presets)),
			"clothes":        DefaultStarterClothesID,
			"hair":           DefaultStarterHairID,
			"outfitHideInfo": normalizeOutfitHideInfo(nil),
		})
	}

	// 老存档可能只保存了部分装备预设，补齐到三槽时必须保留已有槽位的武器实例号
	//
	// Old saves may persist only part of the equipment presets, so padding to three slots must keep the weapon instance IDs already stored
	equipPresets := make([]map[string]any, 0, 3)
	for _, p := range c.EquipmentPresets {
		cp := make(map[string]any, len(p))
		for k, v := range p {
			cp[k] = v
		}
		equipPresets = append(equipPresets, cp)
	}
	for uint32(len(equipPresets)) < 3 {
		equipPresets = append(equipPresets, map[string]any{"presetIndex": uint32(len(equipPresets))})
	}

	appearance := map[string]any{
		"badge":      5000,
		"umbrellaId": 4050,
	}
	for _, slot := range toolAppearanceSlots {
		if id := slot.get(c); id != 0 {
			appearance[slot.appearanceField] = id
		}
	}

	return map[string]any{
		"characterId":               c.CharacterID,
		"level":                     c.Level,
		"maxLevel":                  c.MaxLevel,
		"exp":                       c.Exp,
		"star":                      c.Star,
		"inUseEquipmentPresetIndex": c.InUseEquipmentPresetIndex,
		"inUseOutfitPresetIndex":    c.InUseOutfitPresetIndex,
		"equipmentPresets":          equipPresets,
		"outfitPresets":             presets,
		"characterAppearance":       appearance,
		"characterSkillList":        skillList,
		"isUnlockPayment":           c.IsUnlockPayment,
	}
}

// 该通知只携带角色编号，客户端收到后将对应角色的 isUnlockPayment 置为 true 并刷新界面
//
// The notice carries only the character ID, and the client sets that character's isUnlockPayment to true and refreshes the UI on receipt
func (e *Engine) notifyCharacterUnlockPayment(sess *netx.Session, charID uint32) {
	if sess == nil || charID == 0 {
		return
	}
	_ = sess.SendJSON(2128, 0, map[string]any{
		"status":      "StatusCode_OK",
		"characterId": charID,
	})
}

func (e *Engine) loadCharacters(pid uint32) map[uint32]CharacterState {
	roster := make(map[uint32]CharacterState)
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, charNamespace, charRosterKey); err == nil && raw != "" {
			var list []CharacterState
			if err := json.Unmarshal([]byte(raw), &list); err == nil {
				for _, c := range list {
					if c.CharacterID != 0 {
						if c.Skills == nil {
							c.Skills = map[uint32]uint32{}
						}
						roster[c.CharacterID] = c
					}
				}
			}
		}
	}
	if _, ok := roster[DefaultStarterCharID]; !ok {
		roster[DefaultStarterCharID] = e.defaultCharacterState(DefaultStarterCharID)
		_ = e.saveCharacters(pid, roster)
	}
	return roster
}

func (e *Engine) saveCharacters(pid uint32, roster map[uint32]CharacterState) error {
	if e.store == nil || pid == 0 {
		return nil
	}
	list := make([]CharacterState, 0, len(roster))
	for _, c := range roster {
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CharacterID < list[j].CharacterID })
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return e.store.SetArchiveKV(context.Background(), pid, charNamespace, charRosterKey, string(raw))
}

func (e *Engine) EnsureCharacter(pid, charID uint32) bool {
	if pid == 0 || charID == 0 {
		return false
	}
	e.invMu.Lock()
	defer e.invMu.Unlock()
	roster := e.loadCharacters(pid)
	if _, exists := roster[charID]; exists {
		return false
	}
	roster[charID] = e.defaultCharacterState(charID)
	_ = e.saveCharacters(pid, roster)
	return true
}

// 已拥有的角色跳过并保留等级、星级、突破与技能；缺失角色复用 defaultCharacterState 生成默认外观与技能
// 命令不向在线客户端推送角色列表，新增角色在目标下次登录的 1006 中随完整角色列表下发
//
// Owned characters are skipped with their level, star, break, and skills preserved, and missing ones reuse defaultCharacterState
// The command pushes no roster update, so added characters appear in the full 1006 roster on the next login
func (e *Engine) GrantCharacters(uid uint32, charIDs []uint32) (CharacterGrantResult, error) {
	result := CharacterGrantResult{Added: []uint32{}, Skipped: []uint32{}}
	if uid == 0 {
		return result, &CharacterGrantError{UID: uid, Cause: ErrAccountNotFound}
	}
	if e.tokens == nil {
		return result, &CharacterGrantError{UID: uid, Cause: ErrAccountNotFound}
	}
	exists, err := e.tokens.AccountExistsByUID(uid)
	if err != nil {
		return result, fmt.Errorf("check account uid=%d: %w", uid, err)
	}
	if !exists {
		return result, &CharacterGrantError{UID: uid, Cause: ErrAccountNotFound}
	}

	ids := uniqueSortedIDs(charIDs)
	if len(ids) == 0 {
		return result, errors.New("no character ids")
	}
	unknown := make([]uint32, 0)
	for _, charID := range ids {
		if e.tables == nil {
			unknown = append(unknown, charID)
			continue
		}
		if _, ok := e.tables.Characters[charID]; !ok {
			unknown = append(unknown, charID)
		}
	}
	if len(unknown) > 0 {
		return result, &CharacterGrantError{UID: uid, UnknownIDs: unknown, Cause: ErrUnknownCharacterID}
	}

	e.invMu.Lock()
	roster := e.loadCharacters(uid)
	for _, charID := range ids {
		if _, owned := roster[charID]; owned {
			result.Skipped = append(result.Skipped, charID)
			continue
		}
		roster[charID] = e.defaultCharacterState(charID)
		result.Added = append(result.Added, charID)
	}
	var saveErr error
	if len(result.Added) > 0 {
		saveErr = e.saveCharacters(uid, roster)
	}
	e.invMu.Unlock()
	if saveErr != nil {
		return CharacterGrantResult{Added: []uint32{}, Skipped: result.Skipped}, fmt.Errorf("save characters: %w", saveErr)
	}

	return result, nil
}

// uniqueSortedIDs 去重并按升序返回角色编号，保证汇总与写入顺序稳定
//
// uniqueSortedIDs removes duplicates and returns character IDs in ascending order for stable summaries and writes
func uniqueSortedIDs(ids []uint32) []uint32 {
	seen := make(map[uint32]struct{}, len(ids))
	out := make([]uint32, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// 角色不存在时按静态配置创建默认状态，避免解锁标记写入空角色
//
// It creates the default state from static config when the character is missing so the unlock flag is not lost on an absent character
func (e *Engine) MarkCharacterUnlockPaymentByCharID(pid, charID uint32) error {
	if pid == 0 || charID == 0 {
		return nil
	}
	e.invMu.Lock()
	defer e.invMu.Unlock()
	roster := e.loadCharacters(pid)
	ch, ok := roster[charID]
	if !ok {
		ch = e.defaultCharacterState(charID)
	}
	ch.IsUnlockPayment = true
	roster[charID] = ch
	return e.saveCharacters(pid, roster)
}

func (e *Engine) MarkCharacterUnlockPaymentByShopID(pid, shopID uint32) error {
	if shopID < 1000000 {
		return nil
	}
	return e.MarkCharacterUnlockPaymentByCharID(pid, shopID-1000000)
}

// 为兼容不同调用命名提供别名
//
// Aliases kept for callers that use alternate method names
func (e *Engine) UnlockCharacterPayment(pid, charID uint32) error {
	return e.MarkCharacterUnlockPaymentByCharID(pid, charID)
}
func (e *Engine) SetCharacterUnlockPayment(pid, charID uint32) error {
	return e.MarkCharacterUnlockPaymentByCharID(pid, charID)
}
func (e *Engine) SetCharacterIsUnlockPayment(pid, charID uint32) error {
	return e.MarkCharacterUnlockPaymentByCharID(pid, charID)
}
func (e *Engine) UnlockCharacterPaymentByShop(pid, shopID uint32) error {
	return e.MarkCharacterUnlockPaymentByShopID(pid, shopID)
}
func (e *Engine) SetCharacterUnlockPaymentByShop(pid, shopID uint32) error {
	return e.MarkCharacterUnlockPaymentByShopID(pid, shopID)
}
func (e *Engine) MarkCharacterUnlockPayment(pid, charID uint32) error {
	return e.MarkCharacterUnlockPaymentByCharID(pid, charID)
}
func (e *Engine) MarkCharacterUnlockPaymentByShop(pid, shopID uint32) error {
	return e.MarkCharacterUnlockPaymentByShopID(pid, shopID)
}

// 额外别名，覆盖不同调用命名习惯
//
// Extra aliases covering alternate caller naming habits
func (e *Engine) MarkCharacterUnlockPaymentByCharIDAlias(pid, charID uint32) error {
	return e.MarkCharacterUnlockPaymentByCharID(pid, charID)
}
func (e *Engine) MarkCharacterUnlockPaymentByShopIDAlias(pid, shopID uint32) error {
	return e.MarkCharacterUnlockPaymentByShopID(pid, shopID)
}
func (e *Engine) SetCharacterUnlockPaymentByCharID(pid, charID uint32) error {
	return e.MarkCharacterUnlockPaymentByCharID(pid, charID)
}
func (e *Engine) SetCharacterUnlockPaymentByShopID(pid, shopID uint32) error {
	return e.MarkCharacterUnlockPaymentByShopID(pid, shopID)
}
func (e *Engine) UnlockCharacterPaymentByCharID(pid, charID uint32) error {
	return e.MarkCharacterUnlockPaymentByCharID(pid, charID)
}
func (e *Engine) UnlockCharacterPaymentByShopID(pid, shopID uint32) error {
	return e.MarkCharacterUnlockPaymentByShopID(pid, shopID)
}

func (e *Engine) buildPlayerCharactersProto(pid uint32) []map[string]any {
	roster := e.ensureDefaultEquipment(pid)
	if roster == nil {
		roster = e.loadCharacters(pid)
	}
	ids := make([]uint32, 0, len(roster))
	for id := range roster {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, roster[id].toProtoMap())
	}
	return out
}

func (e *Engine) loadTeam(pid uint32) TeamState {
	team := TeamState{Char1: DefaultStarterCharID}
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, charNamespace, charTeamKey); err == nil && raw != "" {
			var saved TeamState
			if err := json.Unmarshal([]byte(raw), &saved); err == nil && saved.Char1 != 0 {
				return saved
			}
		}
	}
	return team
}

func (e *Engine) saveTeam(pid uint32, team TeamState) error {
	if e.store == nil || pid == 0 {
		return nil
	}
	raw, err := json.Marshal(team)
	if err != nil {
		return err
	}
	return e.store.SetArchiveKV(context.Background(), pid, charNamespace, charTeamKey, string(raw))
}

func (e *Engine) handleUpdateTeam(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	team := TeamState{
		Char1: readUint32Field(req, "char1"),
		Char2: readUint32Field(req, "char2"),
		Char3: readUint32Field(req, "char3"),
	}
	if team.Char1 == 0 {
		team.Char1 = DefaultStarterCharID
	}
	_ = e.saveTeam(pid, team)
	_ = sess.SendJSON(1642, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	e.broadcastScenePlayerUpdate(sess, "SceneActionType_UPDATE_TEAM")
}

func (e *Engine) handleCharacterLevelUp(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	charID := readUint32Field(req, "charId")
	nums := charLevelUpNums(req)

	reject := func(status string, level uint32, exp uint32) {
		_ = sess.SendJSON(1040, pkt.Head.PacketID, map[string]any{
			"status": status, "charId": charID, "level": level, "exp": exp,
		})
	}
	if charID == 0 {
		reject(charStatusNotFound, 0, 0)
		return
	}

	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	e.invMu.Lock()
	roster := e.loadCharacters(pid)
	ch, ok := roster[charID]
	if !ok {
		e.invMu.Unlock()
		reject(charStatusNotFound, 0, 0)
		return
	}
	level, maxLevel, exp := ch.Level, ch.MaxLevel, ch.Exp
	e.invMu.Unlock()

	if level >= maxLevel {
		_ = sess.SendJSON(1040, pkt.Head.PacketID, map[string]any{
			"status": charStatusOK, "charId": charID, "level": level, "exp": exp,
		})
		return
	}

	// 按 nums 下标映射到各档经验书，统计总经验与各档本数后再统一扣除
	// 映射与单本经验都取自真实配置，配置缺失时才退回到保底经验
	//
	// Map each nums index onto its experience book tier, accumulate total experience and per-tier counts, then deduct once
	// Both the mapping and per-book experience come from real configuration, falling back to the default only when it is absent
	books, totalExp := e.charLevelUpBooks(charID, nums)
	needs := e.charLevelUpMaterials(charID, level, books, totalExp)
	if len(needs) > 0 && !e.consumeCharMaterials(pid, needs) {
		reject(charStatusItemShort, level, exp)
		return
	}

	e.invMu.Lock()
	roster = e.loadCharacters(pid)
	ch, ok = roster[charID]
	if !ok {
		e.invMu.Unlock()
		reject(charStatusNotFound, 0, 0)
		return
	}
	// 经验按当前等级余量逐级结算，达到等级上限后停止升级并保留当前级已有经验
	//
	// Experience settles level by level from the current level remainder, and the current-level experience is kept once the cap is reached
	ch.Level, ch.Exp = e.applyCharacterExp(charID, ch.Level, ch.MaxLevel, ch.Exp, totalExp)
	roster[charID] = ch
	saveErr := e.saveCharacters(pid, roster)
	e.invMu.Unlock()
	if saveErr != nil {
		reject(charStatusOK, 0, 0)
		return
	}

	_ = sess.SendJSON(1040, pkt.Head.PacketID, map[string]any{
		"status": charStatusOK,
		"charId": ch.CharacterID,
		"level":  ch.Level,
		"exp":    ch.Exp,
	})
	e.notifyCharacterLevelExp(sess, ch)
}

// 载荷只带发生变化的角色，level 与 exp 都是新绝对值，客户端自行计算结算增量
//
// The payload carries only the changed character, with level and exp as new absolute values for the client to derive the delta
func (e *Engine) notifyCharacterLevelExp(sess *netx.Session, ch CharacterState) {
	if sess == nil || ch.CharacterID == 0 {
		return
	}
	_ = sess.SendJSON(1044, 0, map[string]any{
		"status": "StatusCode_OK",
		"charLevels": []map[string]any{
			{
				"characterId": ch.CharacterID,
				"level":       ch.Level,
				"exp":         ch.Exp,
			},
		},
	})
}

// 下标缺失或非正数的位置记 0，保持后续档位映射不受前面空洞影响
//
// A missing or non-positive entry becomes 0 so a gap never shifts the tiers that follow it
func charLevelUpNums(req map[string]any) []int64 {
	raw, ok := req["nums"].([]any)
	if !ok {
		return nil
	}
	nums := make([]int64, len(raw))
	for i, v := range raw {
		switch n := v.(type) {
		case float64:
			if n > 0 {
				nums[i] = int64(n)
			}
		case string:
			if parsed, err := strconv.ParseInt(n, 10, 64); err == nil && parsed > 0 {
				nums[i] = parsed
			}
		case int64:
			if n > 0 {
				nums[i] = n
			}
		}
	}
	return nums
}

// 档位顺序与单本经验来自 CharacterExpBooks，配置缺失时按请求自带道具与保底经验兜底
//
// Tier order and per-book experience come from CharacterExpBooks, falling back to the request item and default experience when absent
func (e *Engine) charLevelUpBooks(charID uint32, nums []int64) ([]gamedata.RewardItem, uint64) {
	total := int64(0)
	for _, n := range nums {
		total += n
	}
	// 未带任何本数时按一本处理，保持无容器单测与旧客户端请求仍能升级
	//
	// A request without any book counts as one book, keeping container-less tests and older clients able to level up
	if total <= 0 {
		nums = []int64{1}
	}

	tiers := e.charExpBookTiers(charID)
	var books []gamedata.RewardItem
	var totalExp uint64
	for i, count := range nums {
		if count <= 0 {
			continue
		}
		tier := gamedata.CharacterExpBook{Exp: defaultCharBookExp}
		if i < len(tiers) {
			tier = tiers[i]
		}
		if tier.Exp == 0 {
			tier.Exp = defaultCharBookExp
		}
		if tier.ItemID != 0 {
			books = append(books, gamedata.RewardItem{ItemID: tier.ItemID, Count: uint32(count)})
		}
		totalExp += uint64(tier.Exp) * uint64(count)
	}
	return books, totalExp
}

// charExpBookTiers 返回角色经验书档位，配置缺失时按 Item 表中的经验书编号升序兜底
//
// charExpBookTiers returns the character experience book tiers, falling back to ascending experience book IDs from the Item table when unconfigured
func (e *Engine) charExpBookTiers(charID uint32) []gamedata.CharacterExpBook {
	if e.tables == nil {
		return nil
	}
	if len(e.tables.CharacterExpBooks) > 0 {
		return e.tables.CharacterExpBooks
	}
	// 缺少 CharacterLevelUpNeedItem 时按道具表兜底，单本经验仍取 Item.RelateID
	//
	// Without CharacterLevelUpNeedItem the item table is the fallback, still taking per-book experience from Item.RelateID
	rows, err := e.tables.LoadSheet("Item", "Item")
	if err != nil {
		return nil
	}
	ids := make([]int32, 0, len(rows))
	for id, row := range rows {
		if id > 0 && charDynamicInt32(row, "NewBagItemTag") == charExpBookTag {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	tiers := make([]gamedata.CharacterExpBook, 0, len(ids))
	for _, id := range ids {
		tier := gamedata.CharacterExpBook{ItemID: uint32(id)}
		if exp := charDynamicInt32(rows[id], "RelateID"); exp > 0 {
			tier.Exp = uint32(exp)
		}
		tiers = append(tiers, tier)
	}
	return tiers
}

// 金币按当前等级行的 ExpToCoin 换算，与客户端自动选书时的预算口径一致
// 纪念模式沿用免扣费约定，保证本地体验与无容器单测仍可升级
//
// Coins use ExpToCoin from the current level row, matching the budget the client applies when auto selecting books
// Memorial mode keeps its fee-free convention so local play and container-less tests can still level up
func (e *Engine) charLevelUpMaterials(charID, level uint32, books []gamedata.RewardItem, totalExp uint64) []gamedata.RewardItem {
	if e.cfg == nil || e.cfg.Server.MemorialMode {
		return nil
	}
	needs := make([]gamedata.RewardItem, 0, len(books)+1)
	needs = append(needs, books...)
	if coin := e.charLevelUpCoin(charID, level, totalExp); coin > 0 {
		needs = append(needs, gamedata.RewardItem{ItemID: charLevelUpCoinItemID, Count: coin})
	}
	return needs
}

// charLevelUpCoin 按当前等级行的 ExpToCoin 把经验换算成金币，比例缺失时返回 0
//
// charLevelUpCoin converts experience into coins with ExpToCoin from the current level row, returning 0 when the ratio is absent
func (e *Engine) charLevelUpCoin(charID, level uint32, totalExp uint64) uint32 {
	if totalExp == 0 || e.tables == nil {
		return 0
	}
	info, ok := e.tables.CharacterLevelInfo(charID, level)
	if !ok || info.ExpToCoin <= 0 {
		return 0
	}
	coin := math.Round(float64(totalExp) * info.ExpToCoin)
	if coin <= 0 {
		return 0
	}
	if coin > float64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(coin)
}

// 达到 MaxLevel 或等级表缺失时停止升级，未消耗完的经验留在当前级
//
// It stops at MaxLevel or when the level sheet is absent, leaving unused experience on the current level
func (e *Engine) applyCharacterExp(charID, level, maxLevel, exp uint32, addExp uint64) (uint32, uint32) {
	if maxLevel == 0 {
		maxLevel = level
	}
	// Character.Level 的每一行表示从 level 升到 level+1 所需经验（例如 99 行用于 99->100）；达到最高级（100）后无对应行，charNeedExp 返回 false 自然停止
	//
	// Each row in Character.Level defines the EXP needed to advance from level to level+1 (e.g. row 99 advances 99->100); once at the top level (100), charNeedExp returns false and stops naturally
	remaining := uint64(exp) + addExp
	for level < maxLevel {
		need, ok := e.charNeedExp(charID, level)
		if !ok || need == 0 {
			break
		}
		if remaining < uint64(need) {
			break
		}
		remaining -= uint64(need)
		level++
	}
	if remaining > uint64(^uint32(0)) {
		remaining = uint64(^uint32(0))
	}
	return level, uint32(remaining)
}

func (e *Engine) charNeedExp(charID, level uint32) (uint32, bool) {
	if e.tables == nil {
		return 0, false
	}
	info, ok := e.tables.CharacterLevelInfo(charID, level)
	if !ok || info.NeedExp == 0 {
		return 0, false
	}
	return info.NeedExp, true
}

func (e *Engine) charMaxSheetLevel(charID uint32) uint32 {
	if e.tables == nil {
		return 0
	}
	return e.tables.CharacterMaxLevel(charID)
}

func (e *Engine) handleCharacterLevelBreak(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	charID := readUint32Field(req, "charId")
	reject := func(status string) {
		_ = sess.SendJSON(1042, pkt.Head.PacketID, map[string]any{
			"status": status, "charId": charID, "level": 0, "exp": 0, "maxLevel": 0,
		})
	}
	if charID == 0 {
		reject(charStatusNotFound)
		return
	}

	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	e.invMu.Lock()
	roster := e.loadCharacters(pid)
	ch, ok := roster[charID]
	if !ok {
		e.invMu.Unlock()
		reject(charStatusNotFound)
		return
	}

	// 按 LevelRule 表突破：等级需到达当前上限，突破后上限提升到该档位的 TopMaxLevel
	// 先校验材料余额再扣除，全部成功后才提升 MaxLevel 并落库
	//
	// Break per the LevelRule table: the level must reach the current cap, and the cap rises to the tier TopMaxLevel
	// Materials are checked and deducted first, and only a full success raises MaxLevel and persists the roster
	var target uint32
	var needs []gamedata.RewardItem
	if e.tables != nil {
		for _, tier := range e.tables.BreakTiers(charID) {
			if tier.TopLevel == ch.MaxLevel && tier.TopMaxLevel > ch.MaxLevel && ch.Level >= ch.MaxLevel {
				target = tier.TopMaxLevel
				needs = tier.Needs
				break
			}
		}
	}
	if target == 0 {
		e.invMu.Unlock()
		_ = sess.SendJSON(1042, pkt.Head.PacketID, map[string]any{
			"status": charStatusOK, "charId": ch.CharacterID,
			"level": ch.Level, "exp": ch.Exp, "maxLevel": ch.MaxLevel,
		})
		return
	}
	// 扣费在 invMu 之外进行，ConsumeItem 内部会自行加 invMu
	// 余额不足时立即拒绝，MaxLevel 保持原值
	// Deduction runs outside invMu because ConsumeItem takes invMu internally
	// A short balance rejects the request and leaves MaxLevel unchanged
	e.invMu.Unlock()
	if !e.consumeCharMaterials(pid, needs) {
		reject(charStatusItemShort)
		return
	}
	e.invMu.Lock()
	roster = e.loadCharacters(pid)
	ch, ok = roster[charID]
	if !ok {
		e.invMu.Unlock()
		reject(charStatusNotFound)
		return
	}
	// 重新校验突破档位仍匹配，避免并发请求在链路上重复抬升上限
	// The tier is rechecked so concurrent requests cannot raise the cap twice on the wire
	stillValid := false
	if e.tables != nil {
		for _, tier := range e.tables.BreakTiers(charID) {
			if tier.TopLevel == ch.MaxLevel && tier.TopMaxLevel == target {
				stillValid = true
				break
			}
		}
	}
	if stillValid {
		ch.MaxLevel = target
		roster[charID] = ch
	}
	saveErr := e.saveCharacters(pid, roster)
	e.invMu.Unlock()
	if saveErr != nil {
		reject(charStatusOK)
		return
	}
	log.Printf("[game] CharacterLevelBreak pid=%d char=%d level=%d maxLevel=%d", pid, charID, ch.Level, ch.MaxLevel)

	_ = sess.SendJSON(1042, pkt.Head.PacketID, map[string]any{
		"status":   charStatusOK,
		"charId":   ch.CharacterID,
		"level":    ch.Level,
		"exp":      ch.Exp,
		"maxLevel": ch.MaxLevel,
	})
}

// 星级上限取表内 StarInfo 的最大 Star，表不可用时回退到 6 星与 1 片
// 角色没有 StarEffectID 配置时按 Character 表 ID 兜底查行
//
// The cap is the largest Star in StarInfo, falling back to 6 stars and 1 fragment when the table is missing
// It falls back to the Character table ID when StarEffectID is absent from the character definition
func (e *Engine) charStarCost(charID, star uint32) (count uint32, maxStar uint32) {
	count, maxStar = 1, 6
	if e.tables == nil {
		return
	}
	rows, err := e.tables.LoadSheet("Character", "CharacterStar")
	if err != nil || len(rows) == 0 {
		return
	}
	starRuleID := int32(charID)
	if charRows, err := e.tables.LoadSheet("Character", "Character"); err == nil {
		if def, ok := charRows[int32(charID)]; ok {
			if v := charDynamicInt32(def, "StarEffectID"); v > 0 {
				starRuleID = v
			}
		}
	}
	row, ok := rows[starRuleID]
	if !ok {
		return
	}
	foundMax := false
	for _, info := range charDynamicRows(row, "StarInfo") {
		s := uint32(charDynamicInt32(info, "Star"))
		if s > maxStar || !foundMax {
			maxStar, foundMax = s, true
		}
		if s == star {
			if need := charDynamicInt32(info, "ItemNum"); need > 0 {
				count = uint32(need)
			}
		}
	}
	return
}

func (e *Engine) charRepeatItemID(charID uint32) uint32 {
	if e.tables == nil {
		return 0
	}
	if rows, err := e.tables.LoadSheet("Character", "Character"); err == nil {
		if def, ok := rows[int32(charID)]; ok {
			if v := charDynamicInt32(def, "RepeatItemID"); v > 0 {
				return uint32(v)
			}
		}
	}
	return 0
}

func (e *Engine) handleCharacterStarUp(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	charID := readUint32Field(req, "charId")
	reject := func(status string, star uint32) {
		_ = sess.SendJSON(1038, pkt.Head.PacketID, map[string]any{
			"status": status, "charId": charID, "star": star, "items": []any{},
		})
	}
	if charID == 0 {
		reject(charStatusNotFound, 0)
		return
	}

	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	e.invMu.Lock()
	roster := e.loadCharacters(pid)
	ch, ok := roster[charID]
	if !ok {
		e.invMu.Unlock()
		reject(charStatusNotFound, 0)
		return
	}
	star := ch.Star
	e.invMu.Unlock()

	need, cap := e.charStarCost(charID, star)
	if star >= cap {
		_ = sess.SendJSON(1038, pkt.Head.PacketID, map[string]any{
			"status": charStatusOK, "charId": charID, "star": star, "items": []any{},
		})
		return
	}
	fragmentID := e.charRepeatItemID(charID)
	if fragmentID == 0 || need == 0 {
		reject(charStatusNotFound, star)
		return
	}
	needs := []gamedata.RewardItem{{ItemID: fragmentID, Count: need}}
	if !e.consumeCharMaterials(pid, needs) {
		reject(charStatusItemShort, star)
		return
	}

	e.invMu.Lock()
	roster = e.loadCharacters(pid)
	ch, ok = roster[charID]
	if !ok {
		e.invMu.Unlock()
		reject(charStatusNotFound, 0)
		return
	}
	ch.Star++
	roster[charID] = ch
	saveErr := e.saveCharacters(pid, roster)
	e.invMu.Unlock()
	if saveErr != nil {
		reject(charStatusOK, star)
		return
	}

	_ = sess.SendJSON(1038, pkt.Head.PacketID, map[string]any{
		"status": charStatusOK,
		"charId": ch.CharacterID,
		"star":   ch.Star,
		"items":  []map[string]any{e.charMaterialDetail(fragmentID, need)},
	})
}

// CostID 为 0 时视为无消耗，返回空切片；否则从 Spell.SpellLevelUpInfo 按 CostID 读取并解析 SpellLevelUpInfoItem 的 ItemID 与 Num 并行数组
// 配置缺失或目标等级超出范围时返回 nil，调用方据此拒绝升级；不再回退到最小 ID 行
//
// A zero CostID means no cost and returns an empty slice; otherwise Spell.SpellLevelUpInfo is read by CostID and its SpellLevelUpInfoItem ItemID and Num parallel arrays are parsed
// It returns nil when the configuration is missing or the target level is out of range, so the caller rejects the upgrade; it never falls back to the smallest ID row
func (e *Engine) charSkillMaterials(skillID uint32, curLv uint32) []gamedata.RewardItem {
	if e.tables == nil {
		return nil
	}
	rows, err := e.tables.LoadSheet("Spell", "SpellInfo")
	if err != nil || len(rows) == 0 {
		return nil
	}
	row, ok := rows[int32(skillID)]
	if !ok {
		return nil
	}
	var costID int32
	foundLevel := false
	for _, sub := range charDynamicRows(row, "SpellConfigureItems") {
		if charDynamicInt32(sub, "Level") == int32(curLv) {
			costID = charDynamicInt32(sub, "CostID")
			foundLevel = true
			break
		}
	}
	if !foundLevel {
		return nil
	}
	if costID == 0 {
		return []gamedata.RewardItem{}
	}
	lrows, err := e.tables.LoadSheet("Spell", "SpellLevelUpInfo")
	if err != nil || len(lrows) == 0 {
		return nil
	}
	lrow, ok := lrows[costID]
	if !ok || lrow == nil {
		return nil
	}
	var out []gamedata.RewardItem
	for _, sub := range charDynamicRows(lrow, "SpellLevelUpInfoItem") {
		ids := charDynamicInt32List(sub, "ItemID")
		nums := charDynamicInt32List(sub, "Num")
		for i, id := range ids {
			if i >= len(nums) || id <= 0 || nums[i] <= 0 {
				continue
			}
			out = append(out, gamedata.RewardItem{ItemID: uint32(id), Count: uint32(nums[i])})
		}
	}
	if out == nil {
		out = []gamedata.RewardItem{}
	}
	return out
}

func (e *Engine) charOwnsSkill(charID, skillID uint32) bool {
	if e.tables == nil {
		return false
	}
	if def, ok := e.tables.Characters[charID]; ok {
		for _, id := range def.SpellIDs {
			if id == skillID {
				return true
			}
		}
	}
	if rows, err := e.tables.LoadSheet("Character", "Character"); err == nil {
		if def, ok := rows[int32(charID)]; ok {
			for _, name := range []string{"SpellIDs", "ExSpellIDs", "HandSpellID"} {
				for _, id := range charDynamicInt32List(def, name) {
					if uint32(id) == skillID {
						return true
					}
				}
			}
		}
	}
	return false
}

func (e *Engine) handleCharacterSkillLevelUp(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	charID := readUint32Field(req, "char_id")
	skillID := readUint32Field(req, "skill_id")
	reject := func(status string, level uint32) {
		_ = sess.SendJSON(1036, pkt.Head.PacketID, map[string]any{
			"status": status, "char_id": charID,
			"skill": map[string]any{"skillId": skillID, "skillLevel": level},
			"items": []any{},
		})
	}
	if charID == 0 || skillID == 0 {
		reject(charStatusNotFound, 0)
		return
	}

	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	e.invMu.Lock()
	roster := e.loadCharacters(pid)
	ch, ok := roster[charID]
	if !ok {
		e.invMu.Unlock()
		reject(charStatusNotFound, 0)
		return
	}
	curLv := ch.Skills[skillID]
	e.invMu.Unlock()

	// 技能必须属于角色配置，且当前等级未超过保底上限
	// 纪念模式下角色配置未加载时允许已有技能继续升级
	// The skill must belong to the character config and stay below the fallback cap
	// Already-owned skills may keep leveling in memorial mode when the character table is absent
	if e.tables != nil && len(e.tables.Characters) > 0 && !e.charOwnsSkill(charID, skillID) && curLv == 0 {
		reject(charStatusNotFound, curLv)
		return
	}
	if curLv >= defaultSkillMaxLevel {
		reject(charStatusOK, curLv)
		return
	}
	needs := e.charSkillMaterials(skillID, curLv)
	if e.tables != nil && len(e.tables.Characters) > 0 && needs == nil {
		reject(charStatusNotFound, curLv)
		return
	}
	if len(needs) > 0 && !e.consumeCharMaterials(pid, needs) {
		reject(charStatusItemShort, curLv)
		return
	}

	e.invMu.Lock()
	roster = e.loadCharacters(pid)
	ch, ok = roster[charID]
	if !ok {
		e.invMu.Unlock()
		reject(charStatusNotFound, 0)
		return
	}
	if ch.Skills == nil {
		ch.Skills = map[uint32]uint32{}
	}
	ch.Skills[skillID]++
	newLv := ch.Skills[skillID]
	roster[charID] = ch
	saveErr := e.saveCharacters(pid, roster)
	e.invMu.Unlock()
	if saveErr != nil {
		reject(charStatusOK, curLv)
		return
	}

	items := make([]map[string]any, 0, len(needs))
	for _, need := range needs {
		items = append(items, e.charMaterialDetail(need.ItemID, need.Count))
	}
	_ = sess.SendJSON(1036, pkt.Head.PacketID, map[string]any{
		"status":  charStatusOK,
		"char_id": ch.CharacterID,
		"skill": map[string]any{
			"skillId":    skillID,
			"skillLevel": newLv,
		},
		"items": items,
	})
}

func (e *Engine) handleOutfitPresetUpdate(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	charID := readUint32Field(req, "charId")
	if charID == 0 {
		charID = DefaultStarterCharID
	}
	preset, _ := req["preset"].(map[string]any)
	if preset == nil {
		preset = map[string]any{"presetIndex": uint32(0)}
	}
	presetIdx := readUint32Field(preset, "presetIndex")
	// 只有对应方向的跨性别药水生效时才放行该目标性别的服装与发型
	//
	// Permit clothes and hair of a target sex only while a phial for that direction is active
	if !e.fashionPresetAllowed(pid, charID, preset, time.Now()) {
		_ = sess.SendJSON(1658, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_CFG_NOT_FOUND",
		})
		return
	}

	e.invMu.Lock()
	roster := e.loadCharacters(pid)
	ch, ok := roster[charID]
	if !ok {
		ch = e.defaultCharacterState(charID)
	}
	// 保存预设时按槽合并而不是整槽替换：请求未携带 outfitHideInfo 时沿用该槽已有隐藏开关
	// 否则客户端换装保存会把刚通过 1661 落盘的隐藏开关抹掉，随后 1650 与 1208 让双马尾重新出现
	//
	// Saving a preset merges into the slot instead of replacing it: a request without outfitHideInfo keeps the slot's existing hide toggles
	// Otherwise a client outfit save wipes the toggles just persisted by 1661, and the following 1650 and 1208 bring the pigtails back
	if i := findOutfitPresetIndex(ch.OutfitPresets, presetIdx); i >= 0 {
		if ch.OutfitPresets[i] == nil {
			ch.OutfitPresets[i] = map[string]any{"presetIndex": presetIdx}
		}
		mergeOutfitPreset(ch.OutfitPresets[i], preset)
		preset = ch.OutfitPresets[i]
	} else {
		merged := map[string]any{}
		mergeOutfitPreset(merged, preset)
		ch.OutfitPresets = append(ch.OutfitPresets, merged)
		preset = merged
	}
	roster[charID] = ch
	_ = e.saveCharacters(pid, roster)
	e.invMu.Unlock()

	_ = sess.SendJSON(1658, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"charId": charID,
		"preset": preset,
	})
	e.notifyOutfitPresetUpdate(sess, pid)
	e.broadcastScenePlayerUpdate(sess, "SceneActionType_UPDATE_FASHION")
}

func (e *Engine) handleOutfitPresetSwitch(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	charID := readUint32Field(req, "charId")
	idx := readUint32Field(req, "usePresetIndex")
	if charID == 0 {
		charID = DefaultStarterCharID
	}

	e.invMu.Lock()
	roster := e.loadCharacters(pid)
	ch, ok := roster[charID]
	if !ok {
		ch = e.defaultCharacterState(charID)
	}
	ch.InUseOutfitPresetIndex = idx
	// 切到尚未保存过的槽位时补出该槽，避免场景同步因找不到生效槽位而回落到 0 号槽的旧外观
	//
	// Switching to a slot that was never saved creates it, so scene sync never falls back to the stale appearance of slot zero
	_, _ = e.ensureOutfitPreset(&ch)
	roster[charID] = ch
	_ = e.saveCharacters(pid, roster)
	e.invMu.Unlock()

	_ = sess.SendJSON(1660, pkt.Head.PacketID, map[string]any{
		"status":         "StatusCode_OK",
		"charId":         charID,
		"usePresetIndex": idx,
	})
	e.notifyOutfitPresetUpdate(sess, pid)
	e.broadcastScenePlayerUpdate(sess, "SceneActionType_UPDATE_FASHION")
}

func (e *Engine) handleOutfitHideSwitch(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	charID := readUint32Field(req, "charId")
	if charID == 0 {
		charID = DefaultStarterCharID
	}
	// 请求未携带 hideInfo 时按两个开关均为 false 处理，使回包与落盘字段集合保持完整
	//
	// A request without hideInfo is treated as both toggles off, keeping reply and persisted field sets complete
	hideInfo := normalizeOutfitHideInfo(req["hideInfo"])

	e.invMu.Lock()
	roster := e.loadCharacters(pid)
	ch, ok := roster[charID]
	if !ok {
		ch = e.defaultCharacterState(charID)
	}
	// 空预设或缺少在用槽位时按默认外观补出该槽，隐藏开关因此不会静默丢失
	//
	// An empty preset list or a missing active slot is backfilled from the default appearance so the toggles are never dropped silently
	if i, preset := e.ensureOutfitPreset(&ch); i >= 0 {
		applyOutfitHideInfo(preset, hideInfo)
	}
	roster[charID] = ch
	_ = e.saveCharacters(pid, roster)
	e.invMu.Unlock()

	_ = sess.SendJSON(1662, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"charId":   charID,
		"hideInfo": hideInfo,
	})
	e.notifyOutfitPresetUpdate(sess, pid)
	e.broadcastScenePlayerUpdate(sess, "SceneActionType_UPDATE_FASHION")
}

// 客户端读取 characterId 与 outfitPresets，不读取 inUseOutfitPresetIndex，因此载荷不包含该字段
//
// The client reads characterId and outfitPresets while ignoring inUseOutfitPresetIndex, so the payload leaves that field out
func (e *Engine) notifyOutfitPresetUpdate(sess *netx.Session, pid uint32) {
	if sess == nil || pid == 0 {
		return
	}
	roster := e.loadCharacters(pid)
	ids := make([]uint32, 0, len(roster))
	for id := range roster {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	chars := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		proto := roster[id].toProtoMap()
		chars = append(chars, map[string]any{
			"characterId":   id,
			"outfitPresets": proto["outfitPresets"],
		})
	}
	_ = sess.SendJSON(1650, 0, map[string]any{
		"status": "StatusCode_OK",
		"chars":  chars,
	})
}

func (e *Engine) buildSceneOutfitPreset(pid uint32, ch CharacterState) map[string]any {
	var preset map[string]any
	for _, p := range ch.OutfitPresets {
		if readUint32Field(p, "presetIndex") == ch.InUseOutfitPresetIndex {
			preset = p
			break
		}
	}
	if preset == nil && len(ch.OutfitPresets) > 0 {
		preset = ch.OutfitPresets[0]
	}

	readPart := func(camel, snake string) uint32 {
		if v := readUint32Field(preset, camel); v != 0 {
			return v
		}
		return readUint32Field(preset, snake)
	}

	dyeState := e.loadDyeState(pid)
	buildDye := func(itemID uint32, schemeKeyCamel, schemeKeySnake string) map[string]any {
		schemeIdx := readUint32Field(preset, schemeKeyCamel)
		if schemeIdx == 0 {
			schemeIdx = readUint32Field(preset, schemeKeySnake)
		}
		out := map[string]any{
			"isUnLock": true,
		}
		if itemID != 0 {
			if byIdx, ok := dyeState.Schemes[itemID]; ok {
				if colors := byIdx[schemeIdx]; len(colors) > 0 {
					cList := make([]map[string]any, 0, len(colors))
					for _, c := range colors {
						cList = append(cList, c.toProtoMap())
					}
					out["colors"] = cList
				}
			}
		}
		return out
	}

	out := map[string]any{}
	type partSpec struct {
		camel, snake           string
		dyeField               string
		schemeCamel, schemeSnk string
	}
	parts := []partSpec{
		{"hat", "hat", "hatDyeScheme", "hatDyeSchemeIndex", "hat_dye_scheme_index"},
		{"hair", "hair", "hairDyeScheme", "hairDyeSchemeIndex", "hair_dye_scheme_index"},
		{"clothes", "clothes", "clothDyeScheme", "clothDyeSchemeIndex", "cloth_dye_scheme_index"},
		{"ornament", "ornament", "ornDyeScheme", "ornDyeSchemeIndex", "orn_dye_scheme_index"},
		{"pendTop", "pend_top", "pendTopDyeScheme", "pendTopDyeSchemeIndex", "pend_top_dye_scheme_index"},
		{"pendChest", "pend_chest", "pendChestDyeScheme", "pendChestDyeSchemeIndex", "pend_chest_dye_scheme_index"},
		{"pendPelvis", "pend_pelvis", "pendPelvisDyeScheme", "pendPelvisDyeSchemeIndex", "pend_pelvis_dye_scheme_index"},
		{"pendUpFace", "pend_up_face", "pendUpFaceDyeScheme", "pendUpFaceDyeSchemeIndex", "pend_up_face_dye_scheme_index"},
		{"pendDownFace", "pend_down_face", "pendDownFaceDyeScheme", "pendDownFaceDyeSchemeIndex", "pend_down_face_dye_scheme_index"},
		{"pendLeftHand", "pend_left_hand", "pendLeftHandDyeScheme", "pendLeftHandDyeSchemeIndex", "pend_left_hand_dye_scheme_index"},
		{"pendRightHand", "pend_right_hand", "pendRightHandDyeScheme", "pendRightHandDyeSchemeIndex", "pend_right_hand_dye_scheme_index"},
		{"pendLeftFoot", "pend_left_foot", "pendLeftFootDyeScheme", "pendLeftFootDyeSchemeIndex", "pend_left_foot_dye_scheme_index"},
		{"pendRightFoot", "pend_right_foot", "pendRightFootDyeScheme", "pendRightFootDyeSchemeIndex", "pend_right_foot_dye_scheme_index"},
	}
	for _, ps := range parts {
		if id := readPart(ps.camel, ps.snake); id != 0 {
			out[ps.camel] = id
			out[ps.dyeField] = buildDye(id, ps.schemeCamel, ps.schemeSnk)
		}
	}
	if _, ok := out["clothes"]; !ok {
		out["clothes"] = DefaultStarterClothesID
		out["clothDyeScheme"] = map[string]any{"isUnLock": true}
	}
	if _, ok := out["hair"]; !ok {
		out["hair"] = DefaultStarterHairID
		out["hairDyeScheme"] = map[string]any{"isUnLock": true}
	}
	// 场景外观同样下发归一化的隐藏开关，缺失时补成两个 false，客户端按完整结构覆盖本地状态
	//
	// Scene appearance also carries normalized hide toggles, filled with two false values when absent, so the client overwrites local state with a complete shape
	out["hideInfo"] = normalizeOutfitHideInfo(outfitHideInfoFromPreset(preset))
	return out
}

func (e *Engine) broadcastScenePlayerUpdate(sess *netx.Session, actionType string) {
	if sess == nil || e.scenes == nil {
		return
	}
	e.sendScenePlayerUpdate(sess, actionType, e.buildLiveScenePlayer(sess))
}

// 装备处理器可以修改编队中非出战角色，此时场景外观未变化，跳过 1208 可避免无意义的全量快照
//
// An equipment handler may modify a non-active team member, whose appearance is not on screen, so skipping 1208 avoids a redundant full snapshot
func (e *Engine) broadcastScenePlayerUpdateIfCharacter(sess *netx.Session, actionType string, charID uint32) {
	if sess == nil || e.scenes == nil || charID == 0 {
		return
	}
	sp := e.buildLiveScenePlayer(sess)
	team, ok := sp["team"].(map[string]any)
	if !ok {
		return
	}
	char1, ok := team["char1"].(map[string]any)
	if !ok || readUint32Field(char1, "char_id") != charID {
		return
	}
	e.sendScenePlayerUpdate(sess, actionType, sp)
}

func (e *Engine) sendScenePlayerUpdate(sess *netx.Session, actionType string, sp map[string]any) {
	pid, _ := sess.PlayerInfo()
	sceneID, channelID := sess.Location()
	if pid == 0 || sceneID == 0 {
		return
	}
	peers := e.scenes.Peers(sceneID, channelID, sess.ID())
	if len(peers) == 0 {
		return
	}
	notice := map[string]any{
		"status": "StatusCode_OK",
		"data": []map[string]any{
			{
				"player_id": pid,
				"serverData": []map[string]any{
					{
						"action_type": actionType,
						"player":      sp,
					},
				},
			},
		},
	}
	for _, peer := range peers {
		_ = peer.SendJSON(1208, 0, notice)
	}
}

func (e *Engine) handleUnlockHeadList(sess *netx.Session, pkt netx.Packet) {
	heads := []uint32{9005}
	if e.tables != nil && len(e.tables.Heads) > 0 {
		heads = e.tables.Heads
	}
	_ = sess.SendJSON(1530, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"heads":  heads,
	})
}

func readUint32Field(m map[string]any, key string) uint32 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		if v > 0 {
			return uint32(v)
		}
	case uint32:
		return v
	case int:
		if v > 0 {
			return uint32(v)
		}
	}
	return 0
}

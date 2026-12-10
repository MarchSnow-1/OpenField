// 本文件实现时装染色全链路协议（1645–1656）：方案槽位解锁、选染剂、随机取色、染色与保存
// 染色结果按请求语义分三种来源：specifyColor 指定的自定义颜色、固定染色剂的静态表颜色、普通染色剂的随机颜色
// 染色保底进度与各时装各槽位的保存色板持久化在 player_kv（namespace="outfit_dye"）
//
// This file implements outfit dyeing handlers (1645-1656): scheme slot unlock, colorant selection, random color, dye, and save
// A dye result comes from one of three sources per request semantics: the specifyColor custom color, a fixed colorant's static table color, or a random color for ordinary colorants
// Dye pity counts and per-outfit scheme palettes are persisted in player_kv (namespace="outfit_dye")
package game

import (
	"context"
	"encoding/json"
	"log"
	"math/rand"
	"sort"

	"google.golang.org/protobuf/reflect/protoreflect"

	"openfield/internal/netx"
)

const (
	dyeNamespace = "outfit_dye"
	dyeStoreKey  = "state_json"

	// GlobalConfig 中染色方案解锁的键：单价按“道具编号:数量”解析，方案数即最大可解锁索引
	//
	// GlobalConfig keys for dye scheme unlocking: the price is parsed as "item_id:count" and the count is the maximum unlockable index
	dyePriceConfigKey = "Fashion_ColoringPlan_Price"
	dyeCountConfigKey = "Fashion_ColoringPlan_Count"

	// GlobalConfig 中染色保底次数的键：客户端保底进度条按该值显示“n/5”，服务端据此判定保底触发
	//
	// GlobalConfig key for the dye pity threshold: the client pity gauge shows "n/5" from it and the server triggers pity at the same value
	dyeGuaranteeConfigKey = "Fashion_DyeStuff_Num"

	// 表缺失或配置非法时的回退值：上限 13、道具 401、按索引计费
	//
	// Fallback values when the table is missing or invalid: limit 13, item 401, and index-based cost
	dyeFallbackMaxSchemeIndex = 13
	dyeFallbackUnlockItemID   = 401

	// 保底阈值在表缺失或配置非法时回退到 5，与客户端 UpdateGuaranteeValue 的默认展示一致
	//
	// The pity threshold falls back to 5 when the table or value is unavailable, matching what the client UpdateGuaranteeValue shows by default
	dyeFallbackGuaranteeThreshold = 5
)

// DyeRGBColor 记录染色部位的 RGB 数值
//
// DyeRGBColor stores RGB color values for one outfit dye position
type DyeRGBColor struct {
	Pos   uint32 `json:"pos"`
	Red   uint32 `json:"red"`
	Green uint32 `json:"green"`
	Blue  uint32 `json:"blue"`
}

func (c DyeRGBColor) toProtoMap() map[string]any {
	return map[string]any{
		"pos":   c.Pos,
		"red":   c.Red,
		"green": c.Green,
		"blue":  c.Blue,
	}
}

// OutfitDyeState 保存玩家的染色保底计数、待保存颜色与各时装染色方案
//
// OutfitDyeState stores a player's dye pity counter, pending dye color, and saved outfit dye schemes
type OutfitDyeState struct {
	GuaranteeCount   uint32                              `json:"guarantee_count"`
	SelectedColorant uint32                              `json:"selected_colorant"`
	PendingColor     DyeRGBColor                         `json:"pending_color"`
	PendingOutfitID  uint32                              `json:"pending_outfit_id"`
	PendingScheme    uint32                              `json:"pending_scheme"`
	PendingColors    map[uint32]map[uint32][]DyeRGBColor `json:"pending_colors"`
	UnlockedSchemes  map[uint32]map[uint32]bool          `json:"unlocked_schemes"`
	Schemes          map[uint32]map[uint32][]DyeRGBColor `json:"schemes"`
}

func (e *Engine) loadDyeState(pid uint32) OutfitDyeState {
	st := OutfitDyeState{
		Schemes:         make(map[uint32]map[uint32][]DyeRGBColor),
		PendingColors:   make(map[uint32]map[uint32][]DyeRGBColor),
		UnlockedSchemes: make(map[uint32]map[uint32]bool),
	}
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, dyeNamespace, dyeStoreKey); err == nil && raw != "" {
			if err := json.Unmarshal([]byte(raw), &st); err == nil {
				if st.Schemes == nil {
					st.Schemes = make(map[uint32]map[uint32][]DyeRGBColor)
				}
				if st.PendingColors == nil {
					st.PendingColors = make(map[uint32]map[uint32][]DyeRGBColor)
				}
				if st.UnlockedSchemes == nil {
					st.UnlockedSchemes = make(map[uint32]map[uint32]bool)
				}
			}
		}
	}
	return st
}

func (e *Engine) saveDyeState(pid uint32, st OutfitDyeState) {
	if e.store == nil || pid == 0 {
		return
	}
	if raw, err := json.Marshal(st); err == nil {
		_ = e.store.SetArchiveKV(context.Background(), pid, dyeNamespace, dyeStoreKey, string(raw))
	}
}

// dyeTableColor 从已加载的 DyeStuff.DyeData 表读取指定色号对应的 RGB 值
// 表中仅保存新染色类型（NewDyeType=1）和基础项（ID=401），超出范围或无表时返回 false 交由调用方回退
//
// dyeTableColor reads the RGB triple of one colorant ID from the loaded DyeStuff.DyeData table
// The table carries new dye types (NewDyeType=1) and a base row (ID=401); out-of-range or missing tables return false so callers fall back
func (e *Engine) dyeTableColor(id uint32) (DyeRGBColor, bool) {
	if e.tables == nil || id == 0 {
		return DyeRGBColor{}, false
	}
	rows, err := e.tables.LoadSheet("DyeStuff", "DyeData")
	if err != nil {
		return DyeRGBColor{}, false
	}
	row := rows[int32(id)]
	if row == nil {
		return DyeRGBColor{}, false
	}
	get := func(name protoreflect.Name) uint32 {
		fd := row.Descriptor().Fields().ByName(name)
		if fd == nil {
			return 0
		}
		v := int32(row.Get(fd).Int())
		if v < 0 || v > 255 {
			return 0
		}
		return uint32(v)
	}
	return DyeRGBColor{
		Red: get("ColorR"), Green: get("ColorG"), Blue: get("ColorB"),
	}, true
}

// dyeTableFixedColor 读取固定染色剂在 DyeStuff.DyeData 中的目标颜色
// 仅当该行 NewDyeType 为 1 时按固定染色剂处理，缺失的颜色分量按 0 处理，因此纯黑染色剂返回 0,0,0 且 ok 为真
//
// dyeTableFixedColor reads the target color of a fixed colorant from the DyeStuff.DyeData table
// A row counts as a fixed colorant only when its NewDyeType is 1, and absent color components read as 0, so a pure black colorant returns 0,0,0 with ok true
func (e *Engine) dyeTableFixedColor(id uint32) (DyeRGBColor, bool) {
	if e == nil || e.tables == nil || id == 0 {
		return DyeRGBColor{}, false
	}
	rows, err := e.tables.LoadSheet("DyeStuff", "DyeData")
	if err != nil {
		return DyeRGBColor{}, false
	}
	row := rows[int32(id)]
	if row == nil {
		return DyeRGBColor{}, false
	}
	fd := row.Descriptor().Fields().ByName("NewDyeType")
	if fd == nil || row.Get(fd).Int() != 1 {
		return DyeRGBColor{}, false
	}
	return e.dyeTableColor(id)
}

// dyeClampColorByte 把颜色分量收敛到 0..255，越界值取上限 255
// 客户端按 0..255 发送颜色分量，越界输入来自异常报文，收敛后仍写入合法色值
//
// dyeClampColorByte confines a color component to 0..255 and clamps out-of-range values to 255
// The client sends components in 0..255, and an out-of-range value only comes from a malformed packet, which still persists as a legal color
func dyeClampColorByte(v uint32) uint32 {
	if v > 255 {
		return 255
	}
	return v
}

// dyeRequestedColor 解析一次染色请求的目标颜色
// specifyColor 存在时按客户端指定颜色处理，纯黑 0,0,0 同样有效，因此不会回落到随机取色
// 未指定颜色且所选染剂为固定染色剂时取静态表颜色，两者都不满足时 ok 为假交由随机分支
//
// dyeRequestedColor resolves the target color of one dye request
// A present specifyColor is treated as the client-specified color and pure black 0,0,0 stays valid, so it never falls back to a random draw
// Without a specified color a fixed colorant uses its static table color, and anything else returns ok false so the random branch runs
func (e *Engine) dyeRequestedColor(req map[string]any, colorantID uint32) (DyeRGBColor, bool) {
	if spec, ok := req["specifyColor"].(map[string]any); ok {
		return DyeRGBColor{
			Red:   dyeClampColorByte(readUint32Field(spec, "red")),
			Green: dyeClampColorByte(readUint32Field(spec, "green")),
			Blue:  dyeClampColorByte(readUint32Field(spec, "blue")),
		}, true
	}
	if fixed, ok := e.dyeTableFixedColor(colorantID); ok {
		return fixed, true
	}
	return DyeRGBColor{}, false
}

// applyCopiedDyeScheme 把照片抄作业带回的染色方案写入玩家存档
// outfitID 为 0、颜色列表为空或方案索引超过 GlobalConfig 上限时返回 false，调用方按非法请求处理
// 颜色按 Pos 去重后写入对应方案，并清掉同一方案的未保存颜色，避免后续 1655 保存覆盖抄作业结果
//
// applyCopiedDyeScheme writes a dye scheme copied from a photo into the player archive
// It returns false when the outfit ID is zero, the color list is empty, or the scheme index exceeds the GlobalConfig limit, so callers treat it as a bad request
// Colors are merged by Pos into the target scheme, and pending colors of the same scheme are cleared so a later 1655 save cannot overwrite the copied result
func (e *Engine) applyCopiedDyeScheme(pid, outfitID, schemeIndex uint32, colors []DyeRGBColor) bool {
	if e == nil || pid == 0 || outfitID == 0 || len(colors) == 0 {
		return false
	}
	if schemeIndex > e.dyeUnlockConfigFor().maxIndex {
		return false
	}
	merged := make([]DyeRGBColor, 0, len(colors))
	for _, color := range colors {
		color.Red = dyeClampColorByte(color.Red)
		color.Green = dyeClampColorByte(color.Green)
		color.Blue = dyeClampColorByte(color.Blue)
		replaced := false
		for i := range merged {
			if merged[i].Pos == color.Pos {
				merged[i] = color
				replaced = true
				break
			}
		}
		if !replaced {
			merged = append(merged, color)
		}
	}
	e.invMu.Lock()
	defer e.invMu.Unlock()
	st := e.loadDyeState(pid)
	if st.Schemes[outfitID] == nil {
		st.Schemes[outfitID] = make(map[uint32][]DyeRGBColor)
	}
	st.Schemes[outfitID][schemeIndex] = merged
	if st.PendingOutfitID == outfitID && st.PendingScheme == schemeIndex {
		st.PendingColor = DyeRGBColor{}
		st.PendingOutfitID = 0
		st.PendingScheme = 0
		delete(st.PendingColors[outfitID], schemeIndex)
	}
	e.saveDyeState(pid, st)
	return true
}

// dyeTableColors 返回全部合法色号的 RGB 列表，供随机染色与保底从真实色板中抽取
// 无表时返回空列表，调用方使用确定性合法 RGB 回退
//
// dyeTableColors returns every valid colorant RGB triple for random dye and pity draws
// It returns an empty list without a table, so callers use a deterministic legal RGB fallback
func (e *Engine) dyeTableColors() []DyeRGBColor {
	if e.tables == nil {
		return nil
	}
	rows, err := e.tables.LoadSheet("DyeStuff", "DyeData")
	if err != nil {
		return nil
	}
	ids := make([]int32, 0, len(rows))
	for id, row := range rows {
		if row != nil && id > 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	colors := make([]DyeRGBColor, 0, len(ids))
	for _, id := range ids {
		if color, ok := e.dyeTableColor(uint32(id)); ok {
			color.Pos = 0
			colors = append(colors, color)
		}
	}
	return colors
}

// dyeRandomColor 从已加载色板中按染剂与进度序号取色，无表时回退到确定性合法 RGB 范围
// 回退值由 index 与 addRate 决定，处于 0..255 且可复现，避免伪造随机字节
//
// dyeRandomColor picks a palette color from the colorant and progress index, falling back to a deterministic legal RGB without a table
// The fallback derives from index and addRate, stays in 0..255, and is reproducible instead of forging random bytes
func (e *Engine) dyeRandomColor(index uint32, addRate uint32) DyeRGBColor {
	colors := e.dyeTableColors()
	if len(colors) > 0 {
		pos := int(index + addRate)
		if pos < 0 || pos >= len(colors) {
			pos = int(rand.Intn(len(colors)))
		}
		return colors[pos%len(colors)]
	}
	return DyeRGBColor{
		Red:   (index*37 + addRate*11) % 256,
		Green: (index*91 + addRate*17) % 256,
		Blue:  (index*53 + addRate*29) % 256,
	}
}

// dyeSelectedColor 取客户端选中的那一项颜色，selectedIndex 为 1647 的 addRateColorIndex
// 客户端染色界面把选中的序号随请求下发，服务端按同一序号映射到 DyeStuff.DyeData 行，因此同一序号始终对应同一颜色
// 色板缺失时用序号生成确定性合法 RGB，保证保底分支不会退化为随机字节
//
// dyeSelectedColor returns the entry the client selected, where selectedIndex is addRateColorIndex from 1647
// The client sends the index picked in the dye UI and the server maps it onto the same DyeStuff.DyeData order, so one index always maps to one color
// Without a palette the index derives a deterministic legal RGB, keeping the pity branch off random bytes
func (e *Engine) dyeSelectedColor(selectedIndex uint32) DyeRGBColor {
	colors := e.dyeTableColors()
	if len(colors) > 0 {
		return colors[int(selectedIndex%uint32(len(colors)))]
	}
	return DyeRGBColor{
		Red:   (selectedIndex*37 + 11) % 256,
		Green: (selectedIndex*91 + 17) % 256,
		Blue:  (selectedIndex*53 + 29) % 256,
	}
}

// dyeGuaranteeThresholdFor 读取染色保底次数，表缺失或数值非法时回退到 5
// 客户端 UpdateGuaranteeValue 用同一个键绘制「n/5」保底进度条，服务端据此判定保底触发，两侧阈值保持一致
//
// dyeGuaranteeThresholdFor reads the dye pity threshold, falling back to 5 when the table or value is unavailable
// The client UpdateGuaranteeValue draws its "n/5" pity gauge from the same key, and the server triggers pity at that value so both sides agree
func (e *Engine) dyeGuaranteeThresholdFor() uint32 {
	if e == nil || e.tables == nil {
		return dyeFallbackGuaranteeThreshold
	}
	count := e.tables.GlobalInt(dyeGuaranteeConfigKey, dyeFallbackGuaranteeThreshold)
	if count <= 0 || count > int64(^uint32(0)) {
		return dyeFallbackGuaranteeThreshold
	}
	return uint32(count)
}

// DyePendingSchemeFor1006 导出供 1006 组装 unSaveOutfitDyeScheme 的未保存方案
// descriptor 中 unSaveOutfitDyeScheme 为单个 UnSaveOutfitDyeScheme 消息，取最近一次染色位置组装，无未保存颜色时返回空 map
//
// DyePendingSchemeFor1006 exposes the unsaved schemes used by opcode 1006 to fill unSaveOutfitDyeScheme
// The descriptor carries a single UnSaveOutfitDyeScheme message, so the latest pending position is used and an empty map means no pending color
func (e *Engine) DyePendingSchemeFor1006(pid uint32) map[string]any {
	st := e.loadDyeState(pid)
	if st.PendingColor.Red == 0 && st.PendingColor.Green == 0 && st.PendingColor.Blue == 0 {
		return map[string]any{}
	}
	return map[string]any{
		"outfitId":    st.PendingOutfitID,
		"color":       st.PendingColor.toProtoMap(),
		"schemeIndex": st.PendingScheme,
		"pos":         st.PendingColor.Pos,
		"dyeItemId":   st.SelectedColorant,
	}
}

// DyePityFor1006 导出供 1006 组装 totalGuaranteeDyeNum 的保底计数
// 下发值不超过当前保底阈值，旧存档遗留的越界计数不会让客户端进度条超出「n/5」范围
//
// DyePityFor1006 exposes the pity counter used by opcode 1006 to fill totalGuaranteeDyeNum
// The value never exceeds the current pity threshold, so a legacy counter cannot push the client "n/5" gauge past its range
func (e *Engine) DyePityFor1006(pid uint32) uint32 {
	return e.clampDyePity(e.loadDyeState(pid).GuaranteeCount)
}

// clampDyePity 把保底计数收敛到 0..当前阈值，越界值按 0 处理
// 越界只可能来自旧存档，重置为 0 让客户端从空进度条重新累计，与登录迁移的结果一致
//
// clampDyePity confines the pity counter to 0..the current threshold and treats an out-of-range value as 0
// Only a legacy archive can exceed the range, and resetting it to 0 restarts the client gauge from empty exactly like the login migration does
func (e *Engine) clampDyePity(count uint32) uint32 {
	threshold := e.dyeGuaranteeThresholdFor()
	if count > threshold {
		return 0
	}
	return count
}

// migrateDyePityOnLogin 在登录读档时把超过当前保底阈值的旧计数重置为 0
// 阈值改为 5 之前的存档可能记录到 10，进度条按 5 展示会越界，因此登录时统一收敛并落库
// 只在确有改动时写回，重复登录保持幂等；整段读改写放在 invMu 内，与染色 handler 共用同一把锁
//
// migrateDyePityOnLogin resets a legacy pity counter above the current threshold to 0 on login
// Archives written before the threshold became 5 may hold up to 10, which overflows the 5-step gauge, so login converges them and persists the result
// It writes back only when something changes, stays idempotent across repeated logins, and runs the whole read-modify-write under invMu, the same lock the dye handlers use
func (e *Engine) migrateDyePityOnLogin(pid uint32) {
	if pid == 0 || e.store == nil {
		return
	}
	threshold := e.dyeGuaranteeThresholdFor()
	e.invMu.Lock()
	defer e.invMu.Unlock()
	st := e.loadDyeState(pid)
	if st.GuaranteeCount <= threshold {
		return
	}
	from := st.GuaranteeCount
	st.GuaranteeCount = 0
	e.saveDyeState(pid, st)
	log.Printf("[game] migrate dye pity pid=%d count=%d threshold=%d -> 0", pid, from, threshold)
}

// dyeUnlockConfig 汇总染色方案解锁的最大索引与花费
//
// dyeUnlockConfig collects the maximum index and cost for outfit dye scheme unlocking
type dyeUnlockConfig struct {
	// 最大可解锁方案索引，0 号为默认方案
	//
	// Maximum unlockable scheme index; zero is the default scheme
	maxIndex uint32
	// 解锁消耗的道具编号
	//
	// Item ID consumed on unlock
	itemID uint32
	// 配置的固定单价，byIndex 为真时忽略该值
	//
	// Configured fixed price, ignored when byIndex is true
	cost int64
	// 表缺失或配置非法时按索引计费
	//
	// Charge by index when the table is missing or invalid
	byIndex bool
}

// dyeUnlockConfigFor 从 GlobalConfig 读取方案上限与解锁单价
// 表缺失、键缺失或数值非法时回退到上限 13、道具 401 并按索引计费
//
// dyeUnlockConfigFor reads the scheme limit and unlock price from GlobalConfig
// A missing table, missing key, or invalid value falls back to limit 13, item 401, and index-based cost
func (e *Engine) dyeUnlockConfigFor() dyeUnlockConfig {
	cfg := dyeUnlockConfig{
		maxIndex: dyeFallbackMaxSchemeIndex,
		itemID:   dyeFallbackUnlockItemID,
		byIndex:  true,
	}
	if e == nil || e.tables == nil {
		return cfg
	}
	if count := e.tables.GlobalInt(dyeCountConfigKey, dyeFallbackMaxSchemeIndex); count > 0 && count <= int64(^uint32(0)) {
		cfg.maxIndex = uint32(count)
	}
	if values := e.tables.GlobalInts(dyePriceConfigKey); len(values) >= 2 && values[0] > 0 && values[0] <= int64(^uint32(0)) && values[1] > 0 {
		cfg.itemID = uint32(values[0])
		cfg.cost = values[1]
		cfg.byIndex = false
	}
	return cfg
}

// handleOutfitDyeUnlockIndex 处理 1645 OutfitDyeUnlockIndexReq，真实持久化已解锁索引并扣通用染色剂
// 上限与单价来自 GlobalConfig，表缺失时回退默认值；重复解锁回 HAS_UNLOCKED，索引越界回 OUTFIT_SCHEME_INDEX_NOT_UNLOCK，染色剂不足或扣费出错回 ITEM_NOT_ENOUGH 且不落库
//
// handleOutfitDyeUnlockIndex handles 1645 OutfitDyeUnlockIndexReq by persisting the unlocked index and consuming the configured item
// The limit and price come from GlobalConfig with default values when the table is missing; duplicate unlock replies HAS_UNLOCKED, out-of-range index replies OUTFIT_SCHEME_INDEX_NOT_UNLOCK, and insufficient or failed consumption replies ITEM_NOT_ENOUGH without persisting
func (e *Engine) handleOutfitDyeUnlockIndex(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	outfitID := readUint32Field(req, "outfitId")
	index := readUint32Field(req, "index")
	cfg := e.dyeUnlockConfigFor()
	status := "StatusCode_OK"
	if outfitID == 0 || index > cfg.maxIndex {
		status = "StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK"
	} else {
		st := e.loadDyeState(pid)
		if st.UnlockedSchemes[outfitID][index] {
			status = "StatusCode_OUTFIT_SCHEME_INDEX_HAS_UNLOCKED"
		} else {
			// 0 号方案为默认免费槽，其余槽位按配置单价扣费，无表时按索引扣费
			//
			// Scheme zero is the free default; other slots use the configured price, or the index-based cost without a table
			cost := int64(0)
			if index > 0 {
				cost = cfg.cost
				if cfg.byIndex {
					cost = int64(index)
				}
			}
			if cost > 0 {
				ok, err := e.ConsumeItem(pid, cfg.itemID, cost)
				if !ok || err != nil {
					status = "StatusCode_ITEM_NOT_ENOUGH"
				}
			}
			if status == "StatusCode_OK" {
				e.invMu.Lock()
				st = e.loadDyeState(pid)
				if st.UnlockedSchemes[outfitID] == nil {
					st.UnlockedSchemes[outfitID] = make(map[uint32]bool)
				}
				st.UnlockedSchemes[outfitID][index] = true
				e.saveDyeState(pid, st)
				e.invMu.Unlock()
			}
		}
	}
	_ = sess.SendJSON(1646, pkt.Head.PacketID, map[string]any{"status": status})
}

func generateSwirlParams() (uint32, []float64) {
	picID := uint32(rand.Intn(4) + 1)
	params := make([]float64, 64)
	for i := 0; i < 16; i++ {
		base := i * 4
		params[base+0] = rand.Float64()*0.6 + 0.2
		params[base+1] = rand.Float64()*0.6 + 0.2
		params[base+2] = rand.Float64()*0.6 + 0.2
		v := rand.Float64()*0.6 + 0.2
		if rand.Intn(2) == 0 {
			v = -v
		}
		params[base+3] = v
	}
	return picID, params
}

func (e *Engine) handleOutfitColorantSelect(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	colorant := readUint32Field(req, "colorantItemId")

	e.invMu.Lock()
	st := e.loadDyeState(pid)
	st.SelectedColorant = colorant
	e.saveDyeState(pid, st)
	e.invMu.Unlock()

	// 生成 16 组共 64 个旋涡噪声参数与贴图 ID（1..4），供客户端渲染染色转盘
	//
	// Generate 16x4=64 swirl noise parameters and texture ID (1..4) so the client renders the dye wheel UI properly
	picID, params := generateSwirlParams()
	_ = sess.SendJSON(1652, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"param": map[string]any{
			"uvy":       0.0,
			"isDye":     false,
			"pictureId": picID,
			"params":    params,
		},
	})
}

func (e *Engine) handleOutfitRandomColor(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	outfitID := readUint32Field(req, "outfitId")
	addRate := readUint32Field(req, "uvy")

	e.invMu.Lock()
	st := e.loadDyeState(pid)
	// 固定染色剂直接产出静态表颜色，普通染色剂才从已选染剂或色板中随机取值
	// 取色始终落在 DyeStuff.DyeData 的合法色值内，避免用 rand.Intn(256) 伪造非法色值
	//
	// A fixed colorant yields its static table color directly, and only an ordinary colorant draws randomly from the selected colorant or the loaded palette
	// The draw always lands on a legal DyeStuff.DyeData value, avoiding forged rand.Intn(256) values
	color, fixed := e.dyeTableFixedColor(st.SelectedColorant)
	if !fixed {
		color = e.dyeRandomColor(st.SelectedColorant, addRate)
	}
	color.Pos = 0
	st.PendingColor = color
	st.PendingOutfitID = outfitID
	st.PendingScheme = 0
	if st.PendingColors[outfitID] == nil {
		st.PendingColors[outfitID] = make(map[uint32][]DyeRGBColor)
	}
	st.PendingColors[outfitID][0] = []DyeRGBColor{color}
	e.saveDyeState(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1654, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"outfitId": outfitID,
		"posColor": color.toProtoMap(),
	})
}

func (e *Engine) handleOutfitDye(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	outfitID := readUint32Field(req, "outfitId")
	pos := readUint32Field(req, "pos")
	schemeIdx := readUint32Field(req, "schemeIndex")
	addRateColorIndex := readUint32Field(req, "addRateColorIndex")

	e.invMu.Lock()
	st := e.loadDyeState(pid)
	// 指定颜色与固定染色剂产出确定结果，普通染色剂保持原有的随机取色与保底逻辑
	// 保底计数照常自增与清零，但只覆盖随机分支的颜色，因此使用星石选色或固定染色剂时结果不会被保底色替换
	//
	// Specified colors and fixed colorants produce a deterministic result, while an ordinary colorant keeps the existing random draw and pity logic
	// The pity counter still increments and resets as before but only overrides the random branch color, so a starstone custom color or fixed colorant is never replaced by the pity color
	color, deterministic := e.dyeRequestedColor(req, st.SelectedColorant)
	if !deterministic {
		color = e.dyeRandomColor(st.SelectedColorant, addRateColorIndex)
	}
	color.Pos = pos
	// 保底阈值取自 GlobalConfig，与客户端保底进度条使用同一个键
	// 判定发生在自增之前：计数先累计到阈值即进度条满「n/5」，紧随其后的那一次染色才必定产出选中颜色
	//
	// The pity threshold comes from GlobalConfig, the same key the client pity gauge uses
	// The check runs before the increment, so the counter first fills the "n/5" gauge and only the dye right after it is guaranteed to yield the selected color
	threshold := e.dyeGuaranteeThresholdFor()
	if st.GuaranteeCount >= threshold {
		st.GuaranteeCount = 0
		// 保底只在随机分支生效，取用户选中的那一项色板颜色，避免覆盖指定颜色或固定染色剂颜色
		//
		// Pity only applies to the random branch and takes the palette color the user selected, so it never overrides a specified or fixed colorant color
		if !deterministic {
			color = e.dyeSelectedColor(addRateColorIndex)
			color.Pos = pos
		}
	} else {
		st.GuaranteeCount++
	}
	st.PendingColor = color
	st.PendingOutfitID = outfitID
	st.PendingScheme = schemeIdx
	if st.PendingColors[outfitID] == nil {
		st.PendingColors[outfitID] = make(map[uint32][]DyeRGBColor)
	}
	list := st.PendingColors[outfitID][schemeIdx]
	updated := false
	for i := range list {
		if list[i].Pos == pos {
			list[i] = color
			updated = true
			break
		}
	}
	if !updated {
		list = append(list, color)
	}
	st.PendingColors[outfitID][schemeIdx] = list
	cnt := st.GuaranteeCount
	e.saveDyeState(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1648, pkt.Head.PacketID, map[string]any{
		"status":               "StatusCode_OK",
		"outfitId":             outfitID,
		"posColor":             color.toProtoMap(),
		"totalGuaranteeDyeNum": e.clampDyePity(cnt),
	})
}

func (e *Engine) handleOutFitDyeSave(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	outfitID := readUint32Field(req, "outfitId")
	schemeIdx := readUint32Field(req, "schemeIndex")
	pos := readUint32Field(req, "pos")
	saveFlag, _ := req["isSaveDyeResult"].(bool)

	e.invMu.Lock()
	st := e.loadDyeState(pid)
	color := st.PendingColor
	color.Pos = pos
	status := "StatusCode_OK"
	// 0 号方案在登录背包中默认已解锁，无需先经过 1645 解锁；非 0 号方案仍需已解锁才能保存
	//
	// Scheme 0 is unlocked by default in the login bag and needs no prior 1645 unlock, while non-zero schemes still require unlocking before saving
	if saveFlag && (outfitID == 0 || (schemeIdx != 0 && !st.UnlockedSchemes[outfitID][schemeIdx])) {
		status = "StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK"
	}
	if status == "StatusCode_OK" && saveFlag {
		if st.Schemes[outfitID] == nil {
			st.Schemes[outfitID] = make(map[uint32][]DyeRGBColor)
		}
		list := st.Schemes[outfitID][schemeIdx]
		updated := false
		for i := range list {
			if list[i].Pos == pos {
				list[i] = color
				updated = true
				break
			}
		}
		if !updated {
			list = append(list, color)
		}
		st.Schemes[outfitID][schemeIdx] = list
		delete(st.PendingColors[outfitID], schemeIdx)
		if st.PendingOutfitID == outfitID && st.PendingScheme == schemeIdx {
			st.PendingColor = DyeRGBColor{}
			st.PendingOutfitID = 0
			st.PendingScheme = 0
		}
		e.saveDyeState(pid, st)
	}
	e.invMu.Unlock()

	_ = sess.SendJSON(1656, pkt.Head.PacketID, map[string]any{
		"status":          status,
		"schemeIndex":     schemeIdx,
		"posColor":        color.toProtoMap(),
		"items":           []map[string]any{},
		"isSaveDyeResult": saveFlag,
	})
	if status == "StatusCode_OK" && saveFlag {
		_ = sess.SendJSON(1400, 0, map[string]any{
			"status": "StatusCode_OK",
			"items":  []map[string]any{e.buildSinglePackItemWithDye(outfitID, 1, &st)},
		})
		e.notifyOutfitPresetUpdate(sess, pid)
		e.broadcastScenePlayerUpdate(sess, "SceneActionType_UPDATE_FASHION")
	}
}

// 本文件实现时装染色全链路协议（1645–1656）：方案槽位解锁、选染剂、随机取色、染色与保存
// 染色保底进度与各时装各槽位的保存色板持久化在 player_kv（namespace="outfit_dye"）
//
// This file implements outfit dyeing handlers (1645-1656): scheme slot unlock, colorant selection, random color, dye, and save
// Dye pity counts and per-outfit scheme palettes are persisted in player_kv (namespace="outfit_dye")
package game

import (
	"context"
	"encoding/json"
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

	// 表缺失或配置非法时的回退值：上限 13、道具 401、按索引计费
	//
	// Fallback values when the table is missing or invalid: limit 13, item 401, and index-based cost
	dyeFallbackMaxSchemeIndex = 13
	dyeFallbackUnlockItemID   = 401

	// 保底阈值含义为第 10 次染色触发保底并清零，计数在每次染色后先自增再判断
	//
	// The pity threshold means the tenth dye triggers pity and resets the counter, which increments before the check
	dyeGuaranteeThreshold = 10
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

// dyeRandomColor 从已加载色板中随机取色，无表时回退到确定性合法 RGB 范围
// 回退值由 index 与 addRate 决定，处于 0..255 且可复现，避免伪造随机字节
//
// dyeRandomColor picks a random color from the loaded palette, falling back to deterministic legal RGB without a table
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
//
// DyePityFor1006 exposes the pity counter used by opcode 1006 to fill totalGuaranteeDyeNum
func (e *Engine) DyePityFor1006(pid uint32) uint32 {
	return e.loadDyeState(pid).GuaranteeCount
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
	// 随机取色从已选染剂或色板中取值，避免用 rand.Intn(256) 伪造非法色值
	//
	// Random color comes from the selected colorant or the loaded palette, avoiding forged rand.Intn(256) values
	color := e.dyeRandomColor(st.SelectedColorant, addRate)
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

	color := e.dyeRandomColor(stSelectedColorant(e, pid), addRateColorIndex)
	color.Pos = pos
	if spec, ok := req["specifyColor"].(map[string]any); ok {
		r := readUint32Field(spec, "red")
		g := readUint32Field(spec, "green")
		b := readUint32Field(spec, "blue")
		if r != 0 || g != 0 || b != 0 {
			color.Red, color.Green, color.Blue = r, g, b
		}
	}

	e.invMu.Lock()
	st := e.loadDyeState(pid)
	st.GuaranteeCount++
	if st.GuaranteeCount >= dyeGuaranteeThreshold {
		st.GuaranteeCount = 0
		// 保底取色来自真实色板，避免保底色也由随机数伪造
		//
		// Pity color also comes from the real palette so it is not forged by random bytes
		if colors := e.dyeTableColors(); len(colors) > 0 {
			pick := colors[int(addRateColorIndex)%len(colors)]
			color.Red, color.Green, color.Blue = pick.Red, pick.Green, pick.Blue
		}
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
		"totalGuaranteeDyeNum": cnt,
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

// stSelectedColorant 读取当前选中的染剂 ID，读取失败时返回 0 以触发色板回退
//
// stSelectedColorant reads the currently selected colorant ID and returns zero to trigger palette fallback on failure
func stSelectedColorant(e *Engine, pid uint32) uint32 {
	if e == nil || e.store == nil || pid == 0 {
		return 0
	}
	return e.loadDyeState(pid).SelectedColorant
}

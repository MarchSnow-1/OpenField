// 本文件实现“默认全解锁”：1006 快照下发全部功能解锁，登录增量推送只补表情、互动动作、旗标与祈愿树等快照未覆盖的数据
// 这些外观道具只在登录推送中虚拟下发而不写入数据库，因此不会膨胀玩家存档，且随配置表更新自动生效
// 101000000 段功能解锁标记由 1006 快照初始化，登录背包不再重发，避免客户端把二段跳与广场开伞误判为新解锁并弹窗
//
// This file implements unlock-all by default: snapshot 1006 carries every function unlock while the login burst only adds expressions, actions, flags, and bless-tree data not covered by snapshots
// Cosmetic items are only virtually pushed in the login burst and never written to storage, keeping saves small and following table updates automatically
// The 101000000-range function-unlock markers are initialized by the 1006 snapshot and skipped in the login pack so the client does not mistake double jump and plaza umbrella for fresh unlocks
package game

import (
	"log"
	"sort"
	"strconv"
	"time"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const cosmeticPackChunk = 250
const blessTreeTimeLayout = "2006-01-02 15:04:05"

// isFunctionUnlockMarker 判断道具是否为 101000000 段功能解锁标记
// 这类道具由 1006 unlockFunctions 快照静默初始化，登录 1400 重发会让客户端弹出 Feature Unlocked 提示
//
// isFunctionUnlockMarker reports whether an item is a 101000000-range function-unlock marker
// Such items are initialized silently by the 1006 unlockFunctions snapshot, and resending them in login 1400 pops Feature Unlocked tips
func isFunctionUnlockMarker(id uint32) bool {
	return id >= 101000000 && id < 101000100
}

// allUnlockFunctions 返回全部功能解锁 ID，配置表缺失时回退到最小大厅集合
//
// allUnlockFunctions returns every function unlock ID, falling back to a minimal hub set when tables are missing
func (e *Engine) allUnlockFunctions() []uint32 {
	if e.tables != nil && len(e.tables.UnlockFunctions) > 0 {
		out := make([]uint32, 0, len(e.tables.UnlockFunctions))
		for _, id := range e.tables.UnlockFunctions {
			// 全部 PlayerUnlock ID 都由 1006 快照初始化，客户端走 InitFunction 不弹新功能提示
			// 二段跳（101000000）与广场开伞（101000005）也在其中，因此登录背包不再需要重发对应解锁道具
			//
			// Every PlayerUnlock ID is initialized by the 1006 snapshot through InitFunction without new-feature tips
			// Double jump (101000000) and plaza umbrella (101000005) are included, so the login pack no longer needs to resend their unlock items
			out = append(out, id)
		}
		if len(out) > 0 {
			return out
		}
	}
	return []uint32{
		100000003, 100000006, 100000009, 100000021, 100000023,
		100000030, 100000031, 100000042, 100000043, 100000044,
		100000045, 100000046, 100000047,
		101000000, 101000001, 101000002, 101000003, 101000004, 101000005,
	}
}

// blessTreeOpen 按配置时间窗判断祈愿树在给定时点是否开放，时间字符串无法解析时跳过该树
//
// blessTreeOpen checks one tree against its configured time window and skips it when either timestamp cannot be parsed
func blessTreeOpen(def gamedata.BlessTreeDef, now time.Time) bool {
	start, startErr := time.ParseInLocation(blessTreeTimeLayout, def.OpeningTime, time.Local)
	end, endErr := time.ParseInLocation(blessTreeTimeLayout, def.ClosingTime, time.Local)
	if startErr != nil || endErr != nil {
		log.Printf("[game] bless tree %d skipped for invalid time window: opening=%q closing=%q", def.ID, def.OpeningTime, def.ClosingTime)
		return false
	}
	return !now.Before(start) && !now.After(end)
}

// blessTreeUnlockNode 从主表与子表取出一次 2587 的真实配置，查不到配置时返回失败由调用方拒绝
//
// blessTreeUnlockNode resolves one 2587 request from the main sheet and info sheet, letting the caller reject missing configs
func blessTreeUnlockNode(t *gamedata.Tables, defID, treeID uint32) (gamedata.BlessTreeDef, gamedata.BlessTreeNodeDef, bool) {
	var zeroDef gamedata.BlessTreeDef
	var zeroNode gamedata.BlessTreeNodeDef
	if t == nil {
		return zeroDef, zeroNode, false
	}
	def, ok := t.BlessTrees[defID]
	if !ok {
		log.Printf("[game] bless tree %d has no main sheet config, unlock rejected", defID)
		return zeroDef, zeroNode, false
	}
	node, ok := t.BlessTreeNodes[def.InfoID][treeID]
	if !ok || node.BoxID == 0 || node.CostItemID == 0 || node.CostCount == 0 || node.RewardItemID == 0 || node.RewardItemCount == 0 {
		log.Printf("[game] bless tree %d node %d has no complete cost or reward config, unlock rejected", defID, treeID)
		return zeroDef, zeroNode, false
	}
	return def, node, true
}

// blessTreeNoticeState 仅为开放中的树补种配置里的根节点，并按 2584 的 map 结构返回完整快照
//
// blessTreeNoticeState seeds configured root nodes only for open trees and returns the full 2584 map snapshot
func (e *Engine) blessTreeNoticeState(pid uint32, now time.Time) map[string]any {
	if e.tables == nil || len(e.tables.BlessTrees) == 0 {
		return map[string]any{}
	}
	e.invMu.Lock()
	defer e.invMu.Unlock()
	st := e.loadWorldState(pid)
	changed := false
	trees := make(map[string]any, len(e.tables.BlessTreeIDs))
	for _, id := range e.tables.BlessTreeIDs {
		def := e.tables.BlessTrees[id]
		if !blessTreeOpen(def, now) {
			continue
		}
		if len(def.RootBoxIDs) == 0 {
			log.Printf("[game] bless tree %d has no configured root node, skipped", id)
			continue
		}
		unlocked := append([]uint32(nil), st.BlessTreeNodes[id]...)
		known := make(map[uint32]bool, len(unlocked))
		for _, boxID := range unlocked {
			known[boxID] = true
		}
		for _, root := range def.RootBoxIDs {
			if !known[root] {
				unlocked = append(unlocked, root)
				known[root] = true
				changed = true
			}
		}
		sort.Slice(unlocked, func(i, j int) bool { return unlocked[i] < unlocked[j] })
		st.BlessTreeNodes[id] = unlocked
		trees[strconv.FormatUint(uint64(id), 10)] = map[string]any{"treeIds": unlocked}
	}
	if changed {
		e.saveWorldState(pid, st)
	}
	return trees
}

// pushUnlockAll 在 1006 之后推送表情、互动动作、旗标解锁通知，以及全部外观道具
//
// pushUnlockAll pushes expression, action, and flag unlock notices plus all cosmetic items right after 1006
func (e *Engine) pushUnlockAll(sess *netx.Session) {
	// 1940 无论是否有表情数据都发送
	//
	// 1940 is sent even when the expression list is empty
	exprs := []uint32(nil)
	if e.tables != nil {
		exprs = e.tables.ExpressionIDs
	}
	_ = sess.SendJSON(1940, 0, map[string]any{
		"status":       "StatusCode_OK",
		"expressionId": exprs,
	})
	// 1006 的 unlockFunctions 快照已下发同一份 PlayerUnlock ID 列表，登录阶段不再补发 1600 增量通知
	// 客户端处理 1600 时会以 isUpdate=true 调用 UpdateFunction 并弹新功能解锁图标提示，每次登录重发会重复触发该提示
	// 运行期新增功能如需弹提示，应由对应解锁业务路径单独发送 1600，登录快照本身已启用全部功能
	//
	// The 1006 unlockFunctions snapshot already carries the same PlayerUnlock ID list, so login no longer sends the 1600 incremental notice
	// The client calls UpdateFunction with isUpdate=true for 1600 and shows the new-function icon tip, so resending it on login repeats that tip
	// A runtime unlock that needs the tip should send 1600 from its own business path, while the login snapshot already enables every function
	if e.tables == nil {
		return
	}
	if len(e.tables.ActionIDs) > 0 {
		_ = sess.SendJSON(2010, 0, map[string]any{
			"status":      "StatusCode_OK",
			"actionIdLst": e.tables.ActionIDs,
			"studyAction": map[string]any{},
		})
	}
	if len(e.tables.FlagIDs) > 0 {
		_ = sess.SendJSON(1580, 0, map[string]any{
			"status":  "StatusCode_OK",
			"flagIds": e.tables.FlagIDs,
		})
	}
	if len(e.tables.BlessTrees) > 0 {
		pid, _ := sess.PlayerInfo()
		_ = sess.SendJSON(2584, 0, map[string]any{
			"status": "StatusCode_OK",
			"tress":  e.blessTreeNoticeState(pid, time.Now()),
		})
		_ = sess.SendJSON(1454, 0, map[string]any{
			"status": "StatusCode_OK",
			"data":   []map[string]any{},
		})
	}

	ids := e.tables.CosmeticItemIDs
	if len(e.tables.BadgeAreas) > 0 {
		seen := make(map[uint32]bool)
		extra := make([]uint32, 0, len(e.tables.BadgeAreas))
		for _, area := range e.tables.BadgeAreas {
			if area.UnlockItemID != 0 && !seen[area.UnlockItemID] {
				seen[area.UnlockItemID] = true
				extra = append(extra, area.UnlockItemID)
			}
		}
		if len(extra) > 0 {
			combined := make([]uint32, 0, len(extra)+len(ids))
			combined = append(combined, extra...)
			combined = append(combined, ids...)
			ids = combined
		}
	}
	pid, _ := sess.PlayerInfo()
	dyeState := e.loadDyeState(pid)
	for start := 0; start < len(ids); start += cosmeticPackChunk {
		end := start + cosmeticPackChunk
		if end > len(ids) {
			end = len(ids)
		}
		items := make([]map[string]any, 0, end-start)
		for _, id := range ids[start:end] {
			items = append(items, e.buildSinglePackItemWithDye(id, 1, &dyeState))
		}
		_ = sess.SendJSON(1400, 0, map[string]any{
			"status":          "StatusCode_OK",
			"items":           items,
			"tempPackMaxSize": uint32(0),
			"isClearTempPack": false,
		})
	}
	log.Printf("[game] login unlock burst sent: snapshotFunctions=%d expressions=%d actions=%d flags=%d cosmetics=%d",
		len(e.tables.UnlockFunctions), len(e.tables.ExpressionIDs), len(e.tables.ActionIDs), len(e.tables.FlagIDs), len(ids))
}

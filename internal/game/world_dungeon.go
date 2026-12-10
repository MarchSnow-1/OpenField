// 本文件实现世界探索与副本核心玩法：采集、宝箱、收集品、打怪掉落、探索派遣、挑战/谜题/副本进出结算、月石收集与祈愿树
// 世界收集与探索进度以 JSON 持久化到统一存储接口的 player_kv（namespace="world"）
//
// This file implements world exploration and dungeon gameplay: gathering, treasure boxes, collectibles, monster drops, expeditions, challenges/dungeons, moon collection, and bless tree
// World collection and expedition progress are persisted as JSON in player_kv (namespace="world") via store.Store
package game

import (
	"context"
	"encoding/json"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
	"openfield/protocoldata"
)

const (
	worldNamespace = "world"
	worldStoreKey  = "state_json"
)

// configInt32 从静态表行读取整数字段，表、行或字段缺失时返回 ok=false
// 该方法只用于奖励配置取值，调用方据此跳过发奖并记录日志，不构造替代数值
//
// configInt32 reads an integer field from a static table row and returns ok=false when the table, row, or field is absent
// Reward lookup uses it so callers skip the grant and log instead of substituting a number
func (e *Engine) configInt32(pkg, sheet string, id int32, name string) (int32, bool) {
	if e.tables == nil || id <= 0 {
		return 0, false
	}
	rows, err := e.tables.LoadSheet(pkg, sheet)
	if err != nil {
		return 0, false
	}
	row, ok := rows[id]
	if !ok {
		return 0, false
	}
	fd := row.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || (fd.Kind() != protoreflect.Int32Kind && fd.Kind() != protoreflect.Uint32Kind) {
		return 0, false
	}
	v := int32(row.Get(fd).Int())
	return v, v > 0
}

// configList 读取静态表行中的 repeated message 字段，字段缺失时返回空列表
// 用于遍历 ExploreAreaItem、RewardPoolGroup 等客户端配置数组
//
// configList reads a repeated message field from a static table row and returns an empty list when absent
// It is used to walk client config arrays such as ExploreAreaItem and RewardPoolGroup
func configList(row protoreflect.Message, name string) []protoreflect.Message {
	fd := row.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || !fd.IsList() || fd.Kind() != protoreflect.MessageKind {
		return nil
	}
	list := row.Get(fd).List()
	out := make([]protoreflect.Message, 0, list.Len())
	for i := 0; i < list.Len(); i++ {
		out = append(out, list.Get(i).Message())
	}
	return out
}

// gatherTypeByReward 按采集请求的 Reward 在 Gather.Gather 的 GatherGroupInfo 子项中查找 NewGatherType
// 表、行或字段缺失以及类型非法时返回 fallback，使 1752 回包仍带有合法的采集工具类型
//
// gatherTypeByReward resolves NewGatherType from the Gather.Gather group matching the request Reward
// Missing tables, rows, fields, or invalid kinds return fallback so the 1752 reply still carries a valid tool type
func (e *Engine) gatherTypeByReward(rewardID uint32, fallback uint32) uint32 {
	if e.tables == nil || rewardID == 0 {
		return fallback
	}
	rows, err := e.tables.LoadSheet("Gather", "Gather")
	if err != nil {
		return fallback
	}
	for _, row := range rows {
		for _, group := range configList(row, "GatherGroupInfo") {
			rw, ok := messageInt32(group, "Reward")
			if !ok || uint32(rw) != rewardID {
				continue
			}
			fd := group.Descriptor().Fields().ByName(protoreflect.Name("NewGatherType"))
			if fd == nil || (fd.Kind() != protoreflect.Int32Kind && fd.Kind() != protoreflect.Uint32Kind) {
				return fallback
			}
			if !group.Has(fd) {
				return fallback
			}
			typ := group.Get(fd).Int()
			if typ < 0 {
				return fallback
			}
			return uint32(typ)
		}
	}
	return fallback
}

// gatherTypeQuotaFields 把采集工具类型映射到 Gather.GatherRule 与 Scene.GatherNumber 中的配额字段
// 映射依据为 LifeGather.LifeGatherItem 的 NewGatherType 与 Gather.Gather 的 Path；采集花束没有对应工具类型，因此 FlowerNum 不在此列
//
// gatherTypeQuotaFields maps tool types to quota fields in Gather.GatherRule and Scene.GatherNumber
// The mapping follows NewGatherType in LifeGather.LifeGatherItem and Path in Gather.Gather; flower gathering has no tool type, so FlowerNum is skipped
var gatherTypeQuotaFields = []struct {
	gatherType uint32
	numField   string
	luckyField string
}{
	{1, "WoodNum", "LuckyFinishwoodNum"},
	{2, "StoneNum", "LuckyFinishstoneNum"},
	{3, "ButterflyNum", "LuckyFinishbutterflyNum"},
	{4, "WaterNum", "LuckyFinishwaterNum"},
	{5, "PickNum", "LuckyFinishpickNum"},
}

// gatherTypesFromConfig 收集 Gather.Gather 中实际使用的 NewGatherType 并升序去重
// 表、行或字段缺失时返回空列表，让调用方按自身规则降级
//
// gatherTypesFromConfig collects and sorts the NewGatherType values actually used by Gather.Gather
// Missing tables, rows, or fields return an empty list so callers can apply their own fallback
func gatherTypesFromConfig(tables *gamedata.Tables) []uint32 {
	if tables == nil {
		return nil
	}
	rows, err := tables.LoadSheet("Gather", "Gather")
	if err != nil {
		return nil
	}
	seen := make(map[uint32]bool)
	for _, row := range rows {
		for _, group := range configList(row, "GatherGroupInfo") {
			fd := group.Descriptor().Fields().ByName(protoreflect.Name("NewGatherType"))
			if fd == nil || (fd.Kind() != protoreflect.Int32Kind && fd.Kind() != protoreflect.Uint32Kind) || !group.Has(fd) {
				continue
			}
			if typ := group.Get(fd).Int(); typ > 0 {
				seen[uint32(typ)] = true
			}
		}
	}
	types := make([]uint32, 0, len(seen))
	for typ := range seen {
		types = append(types, typ)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	return types
}

// gatherRuleForScene 返回场景对应的采集配额行，优先取 Scene.GatherRuleID 指向的 Gather.GatherRule，其次取 Scene.GatherNumber，最后退回 Gather.GatherRule 的默认行
// 任一级缺失都会继续下一级，全部缺失时返回 nil
//
// gatherRuleForScene returns the quota row for a scene, preferring Gather.GatherRule referenced by Scene.GatherRuleID, then Scene.GatherNumber, and finally the default Gather.GatherRule row
// Each missing level falls through to the next, and nil is returned when none exists
func gatherRuleForScene(tables *gamedata.Tables, sceneID uint32) protoreflect.Message {
	if tables == nil {
		return nil
	}
	if sceneRows, err := tables.LoadSheet("Scene", "Scene"); err == nil {
		if scene := sceneRows[int32(sceneID)]; scene != nil {
			if ruleID, ok := messageInt32(scene, "GatherRuleID"); ok {
				if rows, err := tables.LoadSheet("Gather", "GatherRule"); err == nil {
					if rule := rows[int32(ruleID)]; rule != nil {
						return rule
					}
				}
			}
		}
	}
	if rows, err := tables.LoadSheet("Scene", "GatherNumber"); err == nil {
		if row := rows[int32(sceneID)]; row != nil {
			return row
		}
	}
	if rows, err := tables.LoadSheet("Gather", "GatherRule"); err == nil {
		return rows[0]
	}
	return nil
}

// buildGatherLimits 按配置中的采集工具类型与配额行生成 GatherLimit 列表
// gatherNum 表示当日已使用次数，当前服务端没有按玩家累计采集次数，因此下发 0；配额与幸运配额取自规则行，规则行缺失时对应值为 0
//
// buildGatherLimits builds a GatherLimit list from configured tool types and one quota row
// gatherNum is today's used count; the server does not track per-player counts yet, so it sends 0, and quotas come from the rule row or stay zero when that row is absent
func buildGatherLimits(tables *gamedata.Tables, rule protoreflect.Message) []map[string]any {
	types := gatherTypesFromConfig(tables)
	limits := make([]map[string]any, 0, len(types))
	for _, typ := range types {
		var num, lucky uint32
		for _, field := range gatherTypeQuotaFields {
			if field.gatherType != typ {
				continue
			}
			if rule != nil {
				if v, ok := messageInt32(rule, field.numField); ok {
					num = uint32(v)
				}
				if v, ok := messageInt32(rule, field.luckyField); ok {
					lucky = uint32(v)
				}
			}
			break
		}
		limits = append(limits, map[string]any{
			"gatherType":          typ,
			"gatherNum":           uint32(0),
			"gatherLimitNum":      num,
			"luckyGatherLimitNum": lucky,
		})
	}
	return limits
}

var defaultGatherOnce sync.Once
var defaultGatherTablesValue *gamedata.Tables

// sharedProtocolData 保存启动期加载的协议数据，供没有引擎上下文的辅助函数读取
//
// sharedProtocolData keeps the protocol data loaded at startup so helpers without an engine context can read it
var (
	sharedProtocolDataMu sync.RWMutex
	sharedProtocolData   *protocoldata.Data
)

// SetSharedProtocolData 记录启动期加载的协议数据，供 defaultGatherTables 一类无引擎上下文的路径使用
// 传入 nil 时后续读取返回 nil，调用方按无配置降级
//
// SetSharedProtocolData records the protocol data loaded at startup for context-free paths such as defaultGatherTables
// Passing nil makes later reads return nil so callers degrade as if no configuration existed
func SetSharedProtocolData(data *protocoldata.Data) {
	sharedProtocolDataMu.Lock()
	sharedProtocolData = data
	sharedProtocolDataMu.Unlock()
}

// currentSharedProtocolData 返回启动期记录的协议数据，未设置时返回 nil
//
// currentSharedProtocolData returns the protocol data recorded at startup and nil when none was set
func currentSharedProtocolData() *protocoldata.Data {
	sharedProtocolDataMu.RLock()
	defer sharedProtocolDataMu.RUnlock()
	return sharedProtocolData
}

// defaultGatherTables 用启动期加载的协议数据构造静态表，供没有引擎上下文的 dungeonGatherLimits 使用
// 未提供协议数据时返回 nil，首次成功构造后复用同一份结果
//
// defaultGatherTables builds static tables from the protocol data loaded at startup for dungeonGatherLimits, which has no engine context
// It returns nil when no protocol data was provided and reuses one result after the first successful build
func defaultGatherTables() *gamedata.Tables {
	defaultGatherOnce.Do(func() {
		data := currentSharedProtocolData()
		if data == nil {
			return
		}
		defaultGatherTablesValue, _ = gamedata.LoadProtocolData(data)
	})
	return defaultGatherTablesValue
}

// sceneGatherLimits 按场景采集规则生成 1016 与副本响应共用的采集上限列表
// 引擎表中有配置时使用场景规则，没有可用配置时退回内置表的默认规则
//
// sceneGatherLimits builds the gather-limit list shared by 1016 and dungeon responses from the scene rule
// It uses the scene rule when engine tables carry config and falls back to bundled default rules when no config is available
func (e *Engine) sceneGatherLimits(sceneID uint32) []map[string]any {
	if e != nil && e.tables != nil {
		if limits := buildGatherLimits(e.tables, gatherRuleForScene(e.tables, sceneID)); len(limits) > 0 {
			return limits
		}
	}
	return dungeonGatherLimits()
}

// messageInt32 从 repeated 子消息读取整数字段，字段缺失或非正数时返回 ok=false
//
// messageInt32 reads an integer field from a repeated sub-message and returns ok=false when absent or non-positive
func messageInt32(msg protoreflect.Message, name string) (int32, bool) {
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || (fd.Kind() != protoreflect.Int32Kind && fd.Kind() != protoreflect.Uint32Kind) {
		return 0, false
	}
	v := int32(msg.Get(fd).Int())
	return v, v > 0
}

// configPoolRewards 按奖励池 ID 展开客户端配置奖励，配置缺失或展开为空时记录日志并返回空列表
// 数量取配置区间的最小值，使本地结果可预期，随机池只给出确定的保底内容
//
// configPoolRewards expands a reward pool ID from client config and logs an empty result when config is missing
// Counts use the configured minimum so local results stay predictable and random pools yield their deterministic baseline
func (e *Engine) configPoolRewards(poolID uint32, source string) []gamedata.RewardItem {
	if e.tables == nil || poolID == 0 {
		log.Printf("[game] reward config unavailable for %s pool %d", source, poolID)
		return nil
	}
	rewards := e.tables.PoolRewards(poolID)
	if len(rewards) == 0 {
		log.Printf("[game] reward config empty for %s pool %d", source, poolID)
		return nil
	}
	return rewards
}

// grantConfigRewards 逐项发放配置奖励并构造回包条目，空列表表示本次没有可发内容
// 所有条目来自客户端配置，不再由服务端拼出固定物品与数量
//
// grantConfigRewards grants each config reward and builds response entries while an empty list means nothing was granted
// Every entry comes from client config so the server no longer stitches together fixed items and counts
func (e *Engine) grantConfigRewards(pid uint32, rewards []gamedata.RewardItem) []map[string]any {
	out := make([]map[string]any, 0, len(rewards))
	for _, rw := range rewards {
		if rw.ItemID == 0 || rw.Count == 0 {
			continue
		}
		_, _, _ = e.GrantItem(pid, rw.ItemID, int64(rw.Count))
		out = append(out, e.buildSinglePackItem(rw.ItemID, int64(rw.Count)))
	}
	return out
}

// buildConfigRewardItems 只把配置奖励构造成回包条目，不调用 GrantItem 发货
// 1747 的拾取请求只用于客户端展示奖励弹窗，物品已在 1745 开箱时发放
//
// buildConfigRewardItems builds response entries from config rewards without calling GrantItem
// The 1747 pickup request only drives the client reward popup, while the items were granted by the 1745 open
func (e *Engine) buildConfigRewardItems(rewards []gamedata.RewardItem) []map[string]any {
	out := make([]map[string]any, 0, len(rewards))
	for _, rw := range rewards {
		if rw.ItemID == 0 || rw.Count == 0 {
			continue
		}
		out = append(out, e.buildSinglePackItem(rw.ItemID, int64(rw.Count)))
	}
	return out
}

// buildTreasureRewardItems 按协议约定形态构造宝箱物品条目
// 1746 的暂存区条目都带 PackType_TempStorageArea，1748 的临时背包条目除货币外带 PackType_TempPack
// 货币类物品在 1748 不带 packType，避免客户端把它当成待拾取实体
// 临时背包条目按非货币物品顺序填 mainItem.tempPackIndex，按非货币条目从 1 递增编号
//
// buildTreasureRewardItems builds treasure box entries in the expected protocol reply shape
// The 1746 staging entries all carry PackType_TempStorageArea while the 1748 pack entries carry PackType_TempPack except for currency
// Currency entries in 1748 omit packType so the client does not treat them as pending entities
// Temp pack entries fill mainItem.tempPackIndex by non-currency order starting from 1
func (e *Engine) buildTreasureRewardItems(rewards []gamedata.RewardItem, packType string) []map[string]any {
	out := make([]map[string]any, 0, len(rewards))
	tempIndex := uint32(0)
	for _, rw := range rewards {
		if rw.ItemID == 0 || rw.Count == 0 {
			continue
		}
		entry := e.buildSinglePackItem(rw.ItemID, int64(rw.Count))
		tag := ""
		if e.tables != nil {
			tag = e.tables.ItemTagForID(rw.ItemID)
		}
		isCurrency := tag == "EBagItemTag_Currency"
		if packType != "" && !(packType == "PackType_TempPack" && isCurrency) {
			entry["packType"] = packType
		}
		if packType == "PackType_TempPack" && !isCurrency {
			tempIndex++
			if mainItem, ok := entry["mainItem"].(map[string]any); ok {
				mainItem["tempPackIndex"] = tempIndex
			}
		}
		out = append(out, entry)
	}
	return out
}

// dungeonConfigRewards 按副本 ID 从 Dungeon.Dungeon.RewardID 展开结算奖励
// 该字段指向 Reward.RewardPool 两级池，星级与任务领奖也复用它
//
// dungeonConfigRewards expands settlement rewards from Dungeon.Dungeon.RewardID by dungeon ID
// The field points into the two-level Reward.RewardPool, and star and task claims reuse it
func (e *Engine) dungeonConfigRewards(did uint32, source string) []gamedata.RewardItem {
	poolID, ok := e.configInt32("Dungeon", "Dungeon", int32(did), "RewardID")
	if !ok {
		log.Printf("[game] dungeon %d has no RewardID for %s", did, source)
		return nil
	}
	return e.configPoolRewards(uint32(poolID), source)
}

// collectionConfigReward 从收集物所属 CollectionItem 子表读取奖励物品 ID
// 客户端只用该字段显示奖励文字，表中没有数量字段，因此按单件发放且不走奖励池展开
//
// collectionConfigReward reads the reward item ID from the CollectionItem subsheet owning the collectible
// The client only uses the field for reward text and the table has no count field, so it grants one item without pool expansion
func (e *Engine) collectionConfigReward(itemID uint32) []gamedata.RewardItem {
	if e.tables == nil || itemID == 0 {
		log.Printf("[game] collection reward config unavailable for item %d", itemID)
		return nil
	}
	for _, sheet := range []string{"CollectionItemBook", "CollectionItemFile", "CollectionItemData", "CollectionItemItem", "CollectionItemPortal", "CollectionItemTape", "CollectItemPhotoItem"} {
		rows, err := e.tables.LoadSheet("CollectionItem", sheet)
		if err != nil {
			continue
		}
		_, ok := rows[int32(itemID)]
		if !ok {
			continue
		}
		rewardID, ok := e.configInt32("CollectionItem", sheet, int32(itemID), "RewardID")
		if !ok {
			log.Printf("[game] collection item %d in %s has no RewardID", itemID, sheet)
			return nil
		}
		return []gamedata.RewardItem{{ItemID: uint32(rewardID), Count: 1}}
	}
	log.Printf("[game] collection item %d has no configured reward row", itemID)
	return nil
}

// exploreConfigRewards 从 Explore 表读取派遣奖励物品 ID 列表
// 配置子项只有 RewarItemID 而没有数量字段，因此按单件发放
//
// exploreConfigRewards reads the expedition reward item IDs from the Explore table
// The config sub-items carry only RewarItemID with no count field, so each entry grants one item
func (e *Engine) exploreConfigRewards(eid uint32, isActivity bool) []gamedata.RewardItem {
	if e.tables == nil || eid == 0 {
		log.Printf("[game] explore reward config unavailable for eid %d", eid)
		return nil
	}
	sheet, field := "ExploreArea", "ExploreAreaItem"
	if isActivity {
		sheet, field = "ExploreActivity", "ExploreActivityItem"
	}
	rows, err := e.tables.LoadSheet("Explore", sheet)
	if err != nil {
		log.Printf("[game] load %s for eid %d failed: %v", sheet, eid, err)
		return nil
	}
	row, ok := rows[int32(eid)]
	if !ok {
		log.Printf("[game] eid %d has no %s config", eid, sheet)
		return nil
	}
	var out []gamedata.RewardItem
	for _, sub := range configList(row, field) {
		itemID, ok := messageInt32(sub, "RewarItemID")
		if ok {
			out = append(out, gamedata.RewardItem{ItemID: uint32(itemID), Count: 1})
		}
	}
	if len(out) == 0 {
		log.Printf("[game] eid %d has no configured %s rewards", eid, field)
	}
	return out
}

// moonConfigReward 按月亮编号从 MoonStone.StoneUnlockData 读取直接物品与数量
// 配置子项同时带 ItemID 与 ItemCount，按 BoxID 命中后逐项发放
//
// moonConfigReward reads direct items and counts from MoonStone.StoneUnlockData by moon ID
// The config sub-items carry both ItemID and ItemCount, so a BoxID match grants them as configured
func (e *Engine) moonConfigReward(mid uint32) []gamedata.RewardItem {
	if e.tables == nil || mid == 0 {
		log.Printf("[game] moon reward config unavailable for moon %d", mid)
		return nil
	}
	rows, err := e.tables.LoadSheet("MoonStone", "StoneUnlockData")
	if err != nil {
		log.Printf("[game] load StoneUnlockData for moon %d failed: %v", mid, err)
		return nil
	}
	var out []gamedata.RewardItem
	for _, row := range rows {
		for _, sub := range configList(row, "StoneUnlockDataGroupInfo") {
			boxID, ok := messageInt32(sub, "BoxID")
			if !ok || uint32(boxID) != mid {
				continue
			}
			itemID, ok1 := messageInt32(sub, "ItemID")
			count, ok2 := messageInt32(sub, "ItemCount")
			if ok1 && ok2 {
				out = append(out, gamedata.RewardItem{ItemID: uint32(itemID), Count: uint32(count)})
			}
		}
	}
	if len(out) == 0 {
		// 雪花球场景的月影点编号不在奖励表中，命中已配置月影点时按默认月亮碎片发奖
		// 编号需同时命中 CollectionItem.CollectionItem 的 type 10 行与 1105 段，避免把任意编号当成合法月亮
		//
		// Snow-globe moon spot IDs are absent from the reward table and receive the default moon shard instead
		// An ID must match a type 10 CollectionItem row in the 1105 range so arbitrary IDs are not accepted as moons
		if e.isSnowGlobeMoonSpot(mid) {
			log.Printf("[game] moon %d falls back to the default moon shard reward", mid)
			return []gamedata.RewardItem{{ItemID: gamedata.MoonShardItemID, Count: 1}}
		}
		log.Printf("[game] moon %d has no configured StoneUnlockData reward", mid)
	}
	return out
}

// isSnowGlobeMoonSpot 判断编号是否为已配置的月影点
// 客户端把月影点归入 CollectionItem.CollectionItem 的 type 10 分组，编号段为 1100xxxx 与 1105xxxx
//
// isSnowGlobeMoonSpot reports whether an ID is a configured moon spot
// The client groups moon spots under CollectionItem.CollectionItem type 10 with IDs in the 1100xxxx and 1105xxxx ranges
func (e *Engine) isSnowGlobeMoonSpot(mid uint32) bool {
	if e.tables == nil {
		return false
	}
	prefix := mid / 10000
	if prefix != 1100 && prefix != 1105 {
		return false
	}
	typ, ok := e.collectionTypeOfItem(mid)
	return ok && typ == 10
}

// exploreCollectConfigReward 读取派遣采集奖励，只有活动派遣配置了 SpecialRewardItemID
// 普通派遣在 ExploreArea 表中没有对应奖励字段，因此返回空列表并记日志
//
// exploreCollectConfigReward reads expedition collect rewards, and only activity expeditions configure SpecialRewardItemID
// Normal expeditions have no matching reward field in ExploreArea, so the result is empty and logged
func (e *Engine) exploreCollectConfigReward(eid uint32, isActivity bool) []gamedata.RewardItem {
	if e.tables == nil || eid == 0 {
		log.Printf("[game] explore collect config unavailable for eid %d", eid)
		return nil
	}
	if !isActivity {
		log.Printf("[game] normal explore %d has no collect reward field", eid)
		return nil
	}
	itemID, ok := e.configInt32("Explore", "ExploreActivity", int32(eid), "SpecialRewardItemID")
	if !ok {
		log.Printf("[game] activity explore %d has no SpecialRewardItemID", eid)
		return nil
	}
	return []gamedata.RewardItem{{ItemID: uint32(itemID), Count: 1}}
}

// ExploreEntry 记录单个探索派遣任务的开始时间、轮次、加速标记、收集物与领奖状态
// StartTime 与 FinishTime 均为 Unix 毫秒，与客户端 PlayerExploreInfo.startTime 的解析单位一致
//
// ExploreEntry stores the start time, round, quick-finish flag, collectibles and claim state for one expedition slot
// StartTime and FinishTime are Unix milliseconds, matching the unit the client uses for PlayerExploreInfo.startTime
type ExploreEntry struct {
	ExploreID      uint32   `json:"explore_id"`
	StartTime      int64    `json:"start_time"`
	FinishTime     int64    `json:"finish_time"`
	Times          uint32   `json:"times"`
	IsQuickFinish  bool     `json:"is_quick_finish"`
	IsActivity     bool     `json:"is_activity"`
	CollectItemIDs []uint32 `json:"collect_item_ids"`
	CollectReward  bool     `json:"collect_reward"`
}

// exploreMilliThreshold 用于区分存档中的 Unix 秒与 Unix 毫秒时间戳
// 当前年份的秒时间戳约为 1.8e9，毫秒时间戳约为 1.8e12，取 1e11 作为两者之间的数量级分界
// 早于 1973 年的毫秒时间戳也会低于该阈值，但探索存档不会出现这个时间范围
//
// exploreMilliThreshold distinguishes Unix seconds from Unix milliseconds in stored archives
// Current second timestamps are around 1.8e9 and millisecond timestamps around 1.8e12, so 1e11 sits between the two magnitudes
// Millisecond timestamps before 1973 also fall below the threshold, but expedition archives do not cover that range
const exploreMilliThreshold int64 = 100_000_000_000

// defaultExploreNeedTimeSec 是配置表缺失时的调查时长兜底值
// 该值取当前配置中普通探索点 10102 的 1800 秒，仅在无法读取 Explore 表时使用
//
// defaultExploreNeedTimeSec is the fallback investigation duration when the config table is unavailable
// It uses the 1800 seconds configured for normal expedition point 10102 and applies only when the Explore table cannot be read
const defaultExploreNeedTimeSec int64 = 1800

// normalizeExploreUnixMilli 把旧存档里的秒级探索时间提升为毫秒
// 非正时间戳按未开始处理，已是毫秒量级的时间戳保持原值
//
// normalizeExploreUnixMilli upgrades second-level expedition timestamps from older archives to milliseconds
// Non-positive timestamps stay as not started, while values already in the millisecond range keep their value
func normalizeExploreUnixMilli(ts int64) int64 {
	if ts <= 0 {
		return 0
	}
	if ts < exploreMilliThreshold {
		return ts * 1000
	}
	return ts
}

// exploreNeedTimeSec 按 exploreId 读取 Explore 表中的调查时长秒数
// 活动派遣读 ExploreActivity.NeedTime，普通派遣读 ExploreArea.NeedTime，配置缺失时返回兜底值
//
// exploreNeedTimeSec reads the investigation duration in seconds from the Explore table by exploreId
// Activity expeditions use ExploreActivity.NeedTime, normal expeditions use ExploreArea.NeedTime, and missing rows return the fallback
func (e *Engine) exploreNeedTimeSec(eid uint32, isActivity bool) int64 {
	if eid == 0 || e.tables == nil {
		return defaultExploreNeedTimeSec
	}
	sheetName := "ExploreArea"
	if isActivity {
		sheetName = "ExploreActivity"
	}
	rows, err := e.tables.LoadSheet("Explore", sheetName)
	if err != nil {
		return defaultExploreNeedTimeSec
	}
	row := rows[int32(eid)]
	if row == nil {
		return defaultExploreNeedTimeSec
	}
	fd := row.Descriptor().Fields().ByName("NeedTime")
	if fd == nil {
		return defaultExploreNeedTimeSec
	}
	need := int64(row.Get(fd).Int())
	if need <= 0 {
		return defaultExploreNeedTimeSec
	}
	return need
}

// WorldState 聚合玩家世界探索、收集、副本进度与祈愿树状态
//
// WorldState holds persisted collectibles, opened boxes, expeditions, moon stones, and bless trees
type WorldState struct {
	CollectedItems      map[uint32]bool         `json:"collected_items"`
	RewardedCollections map[uint32]bool         `json:"rewarded_collections"`
	CollectedMoons      map[uint32]bool         `json:"collected_moons"`
	Explores            map[uint32]ExploreEntry `json:"explores"`
	ClaimedBoxes        map[string]bool         `json:"claimed_boxes"`
	ActiveDungeonID     uint32                  `json:"active_dungeon_id"`
	ReturnSceneID       uint32                  `json:"return_scene_id"`
	ReturnChannelID     uint32                  `json:"return_channel_id"`
	BlessTreeNodes      map[uint32][]uint32     `json:"bless_tree_nodes"`
	SceneProgressMap    map[uint32]uint32       `json:"scene_progress_map"`
	DungeonEnterCounts  map[uint32]uint32       `json:"dungeon_enter_counts"`
	DynBoxSeq           uint32                  `json:"dyn_box_seq"`
	Interval            IntervalState           `json:"interval"`
	IntervalClosed      IntervalState           `json:"interval_closed"`
	IntervalDone        uint32                  `json:"interval_done"`
}

// migrateLegacyTreasurePickKey 按场景与索引补登记箱子粒度的拾取账本
// 键来自 scene_opened_boxes 的 scene:index，旧秒级刷新时间表示该箱已按旧流程发货
//
// migrateLegacyTreasurePickKey registers a box-scoped pickup key from the scene and index of a scene ledger entry
// The key comes from scene_opened_boxes as scene:index, and a second-level refresh time means the box was already granted by the old flow
func (e *Engine) migrateLegacyTreasurePickKey(pid uint32, key string) {
	parts := strings.Split(key, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return
	}
	st := e.loadWorldState(pid)
	newKey := "pick:" + parts[0] + ":" + parts[1]
	if st.ClaimedBoxes[newKey] {
		return
	}
	st.ClaimedBoxes[newKey] = true
	e.saveWorldState(pid, st)
}

func (e *Engine) loadWorldState(pid uint32) WorldState {
	st := WorldState{
		CollectedItems:      make(map[uint32]bool),
		RewardedCollections: make(map[uint32]bool),
		CollectedMoons:      make(map[uint32]bool),
		Explores:            make(map[uint32]ExploreEntry),
		ClaimedBoxes:        make(map[string]bool),
		ReturnSceneID:       DefaultHubSceneID,
		BlessTreeNodes:      make(map[uint32][]uint32),
		SceneProgressMap:    make(map[uint32]uint32),
		DungeonEnterCounts:  make(map[uint32]uint32),
	}
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, worldNamespace, worldStoreKey); err == nil && raw != "" {
			if err := json.Unmarshal([]byte(raw), &st); err == nil {
				if st.CollectedItems == nil {
					st.CollectedItems = make(map[uint32]bool)
				}
				if st.RewardedCollections == nil {
					st.RewardedCollections = make(map[uint32]bool)
				}
				if st.CollectedMoons == nil {
					st.CollectedMoons = make(map[uint32]bool)
				}
				if st.Explores == nil {
					st.Explores = make(map[uint32]ExploreEntry)
				}
				// 读取存档时把秒级探索时间归一为毫秒，使协议下发与服务端判定使用同一单位
				// 未改变的条目保持原样，避免每次读取都触发无意义的持久化写入
				//
				// Normalize second-level expedition timestamps to milliseconds while archives are loaded
				// Unchanged entries stay untouched so plain reads do not cause needless persistence writes
				for id, ex := range st.Explores {
					start := normalizeExploreUnixMilli(ex.StartTime)
					finish := normalizeExploreUnixMilli(ex.FinishTime)
					if start != ex.StartTime || finish != ex.FinishTime {
						ex.StartTime = start
						ex.FinishTime = finish
						st.Explores[id] = ex
					}
				}
				if st.ClaimedBoxes == nil {
					st.ClaimedBoxes = make(map[string]bool)
				}
				// 兜底迁移：旧拾取键带箱型、地点与 pickIndex，补登记按箱子粒度的键避免同一箱二次发货
				// Fallback migration: legacy pickup keys carry box type, location, and pickIndex, so register the box-scoped key to prevent a second grant
				legacyPickKeys := make([]string, 0)
				for key, claimed := range st.ClaimedBoxes {
					if !claimed || !strings.HasPrefix(key, "pick:") {
						continue
					}
					parts := strings.Split(key, ":")
					if len(parts) <= 3 {
						continue
					}
					legacyPickKeys = append(legacyPickKeys, "pick:"+parts[1]+":"+parts[3])
				}
				for _, key := range legacyPickKeys {
					st.ClaimedBoxes[key] = true
				}
				if st.BlessTreeNodes == nil {
					st.BlessTreeNodes = make(map[uint32][]uint32)
				}
				if st.SceneProgressMap == nil {
					st.SceneProgressMap = make(map[uint32]uint32)
				}
				if st.DungeonEnterCounts == nil {
					st.DungeonEnterCounts = make(map[uint32]uint32)
				}
				// DungeonEnterCounts 为空且 SceneProgressMap 有数据时，把进入次数迁移到 DungeonEnterCounts
				// 迁移后保留原有进入次数
				//
				// When DungeonEnterCounts is empty and SceneProgressMap has data, enter counts are migrated into DungeonEnterCounts
				// The migration preserves the original enter counts
				// 只迁移不属于大世界场景 1~5 的条目，避免把真实场景进度误判为副本进入次数
				// 迁移范围限于非大世界场景的条目
				//
				// Only entries outside big-world scenes 1-5 are migrated
				// The migration scope is limited to non-big-world scenes
				if len(st.DungeonEnterCounts) == 0 {
					migrated := false
					for scID, proc := range st.SceneProgressMap {
						if scID >= 1 && scID <= 5 {
							continue
						}
						if !migrated {
							if st.DungeonEnterCounts == nil {
								st.DungeonEnterCounts = make(map[uint32]uint32)
							}
							migrated = true
						}
						st.DungeonEnterCounts[scID] = proc
						delete(st.SceneProgressMap, scID)
					}
				}
				if st.ReturnSceneID == 0 {
					st.ReturnSceneID = DefaultHubSceneID
				}
			}
		}
	}
	return st
}

// buildExploreInfoProto 按 PlayerExploreInfo 的真实 descriptor 字段构造派遣快照
// startTime 是协议使用的派遣开始时间，客户端据此和配置时长推算结束时间
//
// buildExploreInfoProto builds an expedition snapshot using real PlayerExploreInfo descriptor fields
// startTime is the expedition start time the client uses with configured duration to derive the deadline
func buildExploreInfoProto(ex ExploreEntry) map[string]any {
	ids := ex.CollectItemIDs
	if ids == nil {
		ids = []uint32{}
	}
	return map[string]any{
		"exploreId":     ex.ExploreID,
		"times":         ex.Times,
		"startTime":     normalizeExploreUnixMilli(ex.StartTime),
		"isQuickFinish": ex.IsQuickFinish,
		"collectItemId": ids,
		"collectReward": ex.CollectReward,
	}
}

// claimOnce 在 WorldState 的 ClaimedBoxes 中原子登记一次性领奖键
// 已登记时返回 false 且状态不变，调用方据此拒绝重复发奖
//
// claimOnce atomically registers a one-shot reward key in WorldState.ClaimedBoxes
// It returns false without changing state when the key is already registered, so callers can reject duplicate grants
func (e *Engine) claimOnce(pid uint32, key string) bool {
	e.invMu.Lock()
	defer e.invMu.Unlock()
	return e.claimOnceLocked(pid, key)
}

// claimOnceLocked 在调用方已持有 invMu 的前提下登记一次性领奖键
// 供需要把前置校验与领奖登记放在同一临界区的处理器使用，避免检查与写入之间插入并发请求
//
// claimOnceLocked registers a one-shot claim key while the caller already holds invMu
// Handlers that need their precondition check and claim registration in one critical section use it so concurrent requests cannot slip between check and write
func (e *Engine) claimOnceLocked(pid uint32, key string) bool {
	st := e.loadWorldState(pid)
	if st.ClaimedBoxes[key] {
		return false
	}
	st.ClaimedBoxes[key] = true
	e.saveWorldState(pid, st)
	return true
}

// claimMarkedLocked 把一次性领奖键登记到调用方已经载入的 WorldState 快照上
// 调用方负责在修改完快照后统一落库，避免同一临界区内多次读取覆盖先前的领奖登记
//
// claimMarkedLocked registers a one-shot claim key on a WorldState snapshot already loaded by the caller
// The caller persists the snapshot after its own mutations so multiple reads in one critical section cannot overwrite an earlier claim
func claimMarkedLocked(st *WorldState, key string) bool {
	if st.ClaimedBoxes[key] {
		return false
	}
	st.ClaimedBoxes[key] = true
	return true
}

// consumeItemLocked 在调用方已持有 invMu 的前提下扣除背包道具
// ConsumeItem 自身会再次获取 invMu，因此祈愿树这类已持锁的关键区必须走本辅助函数
// 余额不足时返回 false 且不落库，成功时更新背包并同步在线会话的 PackNotice
//
// consumeItemLocked deducts an inventory item while the caller already holds invMu
// ConsumeItem acquires invMu itself, so critical sections that already hold the lock must use this helper
// An insufficient balance returns false without persisting, while success updates the bag and pushes a PackNotice to an online session
func (e *Engine) consumeItemLocked(pid, itemID uint32, count int64) bool {
	if pid == 0 || itemID == 0 || count <= 0 {
		return false
	}
	inv := e.loadInventory(pid)
	cur := inv[itemID]
	if cur < count {
		return false
	}
	newTotal := cur - count
	if newTotal == 0 {
		delete(inv, itemID)
	} else {
		inv[itemID] = newTotal
	}
	if err := e.saveInventory(pid, inv); err != nil {
		return false
	}
	if sess, online := e.getOnlineSession(pid); online {
		_ = sess.SendJSON(1400, 0, map[string]any{
			"status":          "StatusCode_OK",
			"tempPackMaxSize": 50,
			"items":           []map[string]any{e.buildSinglePackItem(itemID, newTotal)},
		})
	}
	return true
}

// enumFieldName 读取 protojson 编码的枚举字段字符串名，缺省枚举值编码为零数字而省略
// 返回空串表示该字段未显式上报，调用方据此区分缺省枚举与未知枚举名
//
// enumFieldName reads the protojson string name of an enum field, while the default enum value is omitted as zero
// An empty result means the field was not explicitly reported, letting callers distinguish the default enum from an unknown enum name
func enumFieldName(m map[string]any, key string) string {
	if name, ok := m[key].(string); ok {
		return name
	}
	return ""
}

// boxDedupKey 用报文字段真实名称与类型构造宝箱防重键
// boxType 与 loc_type 都是枚举，protojson 编码为字符串名；索引字段为 uint32，编码为 JSON 数字
// 用场景编号、枚举名与索引共同入键可让不同场景、箱型与地点落到不同键上
// 键格式包含场景编号后，旧存档中的无场景编号记录不再命中，老玩家可对同一箱再领一次
//
// boxDedupKey builds a treasure box dedup key from the real protobuf field names and types
// boxType and loc_type are enums encoded as protojson string names, while index fields are uint32 numbers
// The scene ID, enum names, and indices keep boxes in different scenes, types, and locations on distinct keys
// With the scene ID in the format, older records without it stop matching and players may claim one box once more
func boxDedupKey(prefix string, sceneID uint32, req map[string]any, indexKey string, extraKey string, extra int64) string {
	boxType := enumFieldName(req, "boxType")
	locType := enumFieldName(req, "loc_type")
	return prefix + ":" + strconv.FormatUint(uint64(sceneID), 10) + ":" + boxType + ":" + strconv.FormatUint(uint64(readUint32Field(req, indexKey)), 10) + ":" + locType + ":" + strconv.FormatInt(extra, 10)
}

func (e *Engine) saveWorldState(pid uint32, st WorldState) {
	if e.store == nil || pid == 0 {
		return
	}
	if raw, err := json.Marshal(st); err == nil {
		_ = e.store.SetArchiveKV(context.Background(), pid, worldNamespace, worldStoreKey, string(raw))
	}
}

// collectionTypeOfItem 从 CollectionItem.bytes 的 NewCollectionType 字段读取真实收集分类
// 请求 itemId 可以是条目 ID 或 Item.RelateID，二者都必须命中配置后才返回分类
//
// collectionTypeOfItem reads the real category from CollectionItem.bytes NewCollectionType
// Both the entry ID and Item.RelateID are accepted, and either must resolve to a configured row
func (e *Engine) collectionTypeOfItem(itemID uint32) (uint32, bool) {
	if e.tables == nil || itemID == 0 {
		return 0, false
	}
	rows, err := e.tables.LoadSheet("CollectionItem", "CollectionItem")
	if err != nil {
		log.Printf("[game] warn: load CollectionItem for item %d failed: %v", itemID, err)
		return 0, false
	}
	if row, ok := rows[int32(itemID)]; ok {
		typ := uint32(row.Get(row.Descriptor().Fields().ByName("NewCollectionType")).Int())
		if typ != 0 {
			return typ, true
		}
	}
	if item, ok := e.tables.Items[itemID]; ok && item.RelateID != 0 {
		if row, ok := rows[int32(item.RelateID)]; ok {
			typ := uint32(row.Get(row.Descriptor().Fields().ByName("NewCollectionType")).Int())
			if typ != 0 {
				return typ, true
			}
		}
	}
	return 0, false
}

// buildPlayerCollectionsProto 按真实 CollectionData 结构组装玩家全部收集物分类快照
// 每个分类的 itemMap 以已收集 itemId 为键，status 取 RewardStatus 名称，level 取该分类已收集数量，exp 固定为零
//
// buildPlayerCollectionsProto assembles the player's full collection categories using the real CollectionData layout
// Each category's itemMap is keyed by collected item IDs with RewardStatus names, level is the collected count, and exp stays zero
func (e *Engine) buildPlayerCollectionsProto(pid uint32) []map[string]any {
	st := e.loadWorldState(pid)
	byType := make(map[uint32]map[string]any)
	ids := make([]uint32, 0, len(st.CollectedItems))
	for itemID := range st.CollectedItems {
		ids = append(ids, itemID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, itemID := range ids {
		typ, ok := e.collectionTypeOfItem(itemID)
		if !ok {
			log.Printf("[game] warn: skip unconfigured collected item %d", itemID)
			continue
		}
		bucket, ok := byType[typ]
		if !ok {
			bucket = make(map[string]any)
			byType[typ] = bucket
		}
		status := "NotReward"
		if st.RewardedCollections[itemID] {
			status = "Reward"
		}
		bucket[strconv.FormatUint(uint64(itemID), 10)] = map[string]any{
			"itemId": itemID,
			"status": status,
		}
	}
	types := make([]uint32, 0, len(byType))
	for typ := range byType {
		types = append(types, typ)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	out := make([]map[string]any, 0, len(types))
	for _, typ := range types {
		bucket := byType[typ]
		out = append(out, map[string]any{
			"type":    typ,
			"itemMap": bucket,
			"level":   uint32(len(bucket)),
			"exp":     uint32(0),
		})
	}
	return out
}

func (e *Engine) handleCollecting(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	itemID := readUint32Field(req, "itemId")
	typ, configured := e.collectionTypeOfItem(itemID)
	if !configured {
		log.Printf("[game] warn: reject unconfigured collection item %d for player %d", itemID, pid)
		_ = sess.SendJSON(1742, pkt.Head.PacketID, map[string]any{"status": "StatusCode_CFG_NOT_FOUND"})
		return
	}

	var rewards []map[string]any
	e.invMu.Lock()
	st := e.loadWorldState(pid)
	alreadyCollected := st.CollectedItems[itemID]
	if !alreadyCollected {
		st.CollectedItems[itemID] = true
		e.saveWorldState(pid, st)
	}
	e.invMu.Unlock()
	if !alreadyCollected {
		_, _, _ = e.GrantItem(pid, itemID, 1)
		rewards = append(rewards, e.buildSinglePackItem(itemID, 1))
	}
	level := uint32(0)
	for collectedID := range st.CollectedItems {
		if collectedType, ok := e.collectionTypeOfItem(collectedID); ok && collectedType == typ {
			level++
		}
	}
	collections := collectionTypeSnapshot(typ, itemID, st.RewardedCollections[itemID], level)
	_ = sess.SendJSON(1742, pkt.Head.PacketID, map[string]any{
		"status":      "StatusCode_OK",
		"collections": collections,
		"items":       rewards,
	})
}

// collectionTypeSnapshot 为单次收集响应构造当前分类的增量快照，避免把历史收集项重新当作新收集通知
// level 使用调用方统计的该分类当前已收集数量，重复请求只返回请求条目且不改变持久化状态
//
// collectionTypeSnapshot builds an incremental snapshot for one collection response so historical entries are not replayed as new notices
// level uses the caller's current category count, while a repeated request returns only the requested entry without changing persisted state
func collectionTypeSnapshot(typ, itemID uint32, rewarded bool, level uint32) []map[string]any {
	status := "NotReward"
	if rewarded {
		status = "Reward"
	}
	return []map[string]any{{
		"type":    typ,
		"level":   level,
		"exp":     uint32(0),
		"itemMap": map[string]any{strconv.FormatUint(uint64(itemID), 10): map[string]any{"itemId": itemID, "status": status}},
	}}
}

func (e *Engine) handleCollectionReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	itemID := readUint32Field(req, "itemId")

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	if itemID == 0 || !st.CollectedItems[itemID] {
		e.invMu.Unlock()
		_ = sess.SendJSON(1744, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_NOT_COLLECTED",
		})
		return
	}
	if st.RewardedCollections[itemID] {
		e.invMu.Unlock()
		_ = sess.SendJSON(1744, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_REPEAT_GET_REWARD",
		})
		return
	}
	st.RewardedCollections[itemID] = true
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	// 收集奖励物品来自所属 CollectionItem 子表的 RewardID，该字段是物品 ID 而不是池 ID
	// 配置查不到时只记录日志并回空 items，领取状态照常落库以保持响应结构稳定
	//
	// The reward item comes from RewardID on the owning CollectionItem subsheet, which is an item ID rather than a pool ID
	// Missing config only logs and returns empty items while the claim state persists to keep the response shape stable
	granted := e.grantConfigRewards(pid, e.collectionConfigReward(itemID))
	_ = sess.SendJSON(1744, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"items":  granted,
		"collectionRewardData": map[string]any{
			"itemId": itemID,
			"status": "Reward",
		},
	})
}

func (e *Engine) handleGetCollectItemIds(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadWorldState(pid)
	seen := make(map[uint32]bool, len(st.CollectedItems)+4)
	for id := range st.CollectedItems {
		seen[id] = true
	}
	if e.tables != nil {
		for _, area := range e.tables.BadgeAreas {
			if area.UnlockItemID != 0 {
				seen[area.UnlockItemID] = true
			}
		}
	}
	ids := make([]uint32, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	_ = sess.SendJSON(1998, pkt.Head.PacketID, map[string]any{
		"status":  "StatusCode_OK",
		"itemIds": ids,
	})
}

// treasureBoxRewardPoolID 按请求索引与箱型从静态表定位宝箱奖励池
// 索引直接命中 TreasureBoxes 且奖励池非空时使用该池，场景内索引或动态箱缺少实例映射时回退到配置中编号最小的有效池
// 回退池同样来自 TreasureBox 静态表，因此奖励物品与数量仍由配置给出，不构造替代数值
//
// treasureBoxRewardPoolID resolves a treasure box reward pool from the request index and box type via static tables
// A direct TreasureBoxes hit with a non-empty pool wins, while scene-local indices and dynamic boxes without an instance mapping fall back to the smallest configured pool with rewards
// The fallback pool also comes from the TreasureBox table, so items and counts stay config-driven instead of being invented
func (e *Engine) treasureBoxRewardPoolID(req map[string]any, indexKey, source string) uint32 {
	if e.tables == nil {
		log.Printf("[game] treasure box reward config unavailable for %s", source)
		return 0
	}
	idx := readUint32Field(req, indexKey)
	if idx == 0 {
		log.Printf("[game] %s has no treasure box index", source)
		return 0
	}
	if box, ok := e.tables.TreasureBoxes[idx]; ok && box != nil && box.RewardPoolID != 0 {
		if rewards := e.tables.PoolRewards(box.RewardPoolID); len(rewards) > 0 {
			return box.RewardPoolID
		}
	}
	// 大世界请求携带的是场景内索引而非宝箱配置 ID，动态箱也没有独立实例表可查
	// 此时退到静态表中编号最小且奖励池非空的宝箱，保证发放内容仍全部来自配置
	//
	// World requests carry a scene-local index rather than a box config ID, and dynamic boxes have no separate instance table
	// In that case fall back to the smallest configured box with a non-empty pool so every granted item still comes from config
	minID := uint32(0)
	for id, box := range e.tables.TreasureBoxes {
		if box == nil || box.RewardPoolID == 0 || (minID != 0 && id >= minID) {
			continue
		}
		if len(e.tables.PoolRewards(box.RewardPoolID)) == 0 {
			continue
		}
		minID = id
	}
	if minID == 0 {
		log.Printf("[game] %s has no configured treasure box reward pool", source)
		return 0
	}
	return e.tables.TreasureBoxes[minID].RewardPoolID
}

// treasureBoxConfigRewards 从请求索引定位宝箱奖励池并展开为配置奖励
// 返回空列表表示当前静态表没有可发内容，调用方保持 StatusCode_OK 与空 items
//
// treasureBoxConfigRewards resolves the box reward pool from the request index and expands it into config rewards
// An empty list means no box reward is configured, so callers keep StatusCode_OK with empty items
func (e *Engine) treasureBoxConfigRewards(req map[string]any, indexKey, source string) []gamedata.RewardItem {
	return e.configPoolRewards(e.treasureBoxRewardPoolID(req, indexKey, source), source)
}

func (e *Engine) handleTreasureBoxOpen(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	sceneID, _ := sess.Location()
	index := readUint32Field(req, "treasureBoxIndex")
	key := boxDedupKey("open", sceneID, req, "treasureBoxIndex", "", 0)
	if !e.claimOnce(pid, key) {
		_ = sess.SendJSON(1746, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_REPEAT_GET_REWARD",
		})
		return
	}
	// 开箱成功后立即写场景宝箱账本，1016 快照从同一份账本回显 Open 状态
	// 种子缺失时仍按场景与索引登记，等配置补齐后即可回显，并打一条日志说明原因
	//
	// A successful open writes the scene box ledger at once so the 1016 snapshot reads the same Open state
	// A missing seed still records the scene and index so the state appears once config is supplied, with a log explaining why
	if _, ok := sceneTreasureBoxIDFor(sceneID, index); !ok {
		log.Printf("[game] warn: scene %d index %d has no treasure box seed, open state is recorded but cannot be displayed", sceneID, index)
	}
	// 客户端用 DateTimeUtils.ServerTimeMilliStamp2DataTime 解析该字段，必须回毫秒而非秒
	// The client parses this field with DateTimeUtils.ServerTimeMilliStamp2DataTime, so it must carry milliseconds and not seconds
	nextRefreshTime := time.Now().Add(24 * time.Hour).UnixMilli()
	e.invMu.Lock()
	e.markSceneBoxOpened(pid, sceneID, index, nextRefreshTime)
	e.invMu.Unlock()
	// 官服 1746 只把奖励放进暂存区，不带 packType 的 1748 之前不入包
	// 这里按真实回包形态返回条目，真实发货推迟到 1747 拾取时执行
	//
	// The official 1746 reply only stages rewards and does not credit the bag until the 1748 pickup
	// Entries are built in the official shape and the actual grant happens in the 1747 pickup handler
	items := e.buildTreasureRewardItems(e.treasureBoxConfigRewards(req, "treasureBoxIndex", "TreasureBoxOpen"), "PackType_TempStorageArea")
	_ = sess.SendJSON(1746, pkt.Head.PacketID, map[string]any{
		"status":          "StatusCode_OK",
		"items":           items,
		"nextRefreshTime": nextRefreshTime,
	})
}

func (e *Engine) handleTreasureBoxPickup(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	sceneID, _ := sess.Location()
	index := readUint32Field(req, "boxIndex")
	// 校验必须早于 claimOnce，未开箱的拾取不能先占掉账本键
	// The open-state check must run before claimOnce so an unopened pickup cannot occupy the ledger key
	if !e.loadWorldExt(pid).SceneOpenedBoxes[sceneOpenedBoxKey(sceneID, index)] {
		_ = sess.SendJSON(1748, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_REPEAT_GET_REWARD",
		})
		return
	}
	// 防重键按箱子粒度，pickIndex 不入键，避免改包客户端换索引重复领
	// The dedup key is box scoped and excludes pickIndex so a modified client cannot replay with new indices
	key := "pick:" + strconv.FormatUint(uint64(sceneID), 10) + ":" + strconv.FormatUint(uint64(index), 10)
	if !e.claimOnce(pid, key) {
		_ = sess.SendJSON(1748, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_REPEAT_GET_REWARD",
		})
		return
	}
	// 官服在 1748 一侧真正入包，回包条目与 1400 使用 PackType_TempPack，货币条目不带 packType
	// 开箱账本已经写明该箱可领，拾取账本只负责让同一箱不重复发奖
	//
	// The official flow credits the bag on 1748, and both the reply and 1400 use PackType_TempPack while currency entries omit packType
	// The scene ledger already marks the box as opened, and the pickup ledger only prevents a second grant
	rewards := e.treasureBoxConfigRewards(req, "boxIndex", "TreasureBoxPickup")
	for _, rw := range rewards {
		if rw.ItemID == 0 || rw.Count == 0 {
			continue
		}
		_, _, _ = e.GrantItem(pid, rw.ItemID, int64(rw.Count))
	}
	items := e.buildTreasureRewardItems(rewards, "PackType_TempPack")
	_ = sess.SendJSON(1748, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"items":  items,
	})
}

func (e *Engine) handlePickup(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	sceneID, _ := sess.Location()
	idx := readUint32Field(req, "dropItemIndex")
	pickIdx := readUint32Field(req, "pickIndex")
	key := "drop:" + strconv.FormatUint(uint64(sceneID), 10) + ":" + strconv.FormatUint(uint64(idx), 10) + ":" + strconv.FormatUint(uint64(pickIdx), 10)
	if !e.claimOnce(pid, key) {
		_ = sess.SendJSON(1750, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_REPEAT_GET_REWARD",
		})
		return
	}
	// 怪物掉落拾取复用宝箱配置奖励逻辑，按掉落实例索引定位奖励池并发放配置物品
	// 1750 描述符同样只有 status 与 items 两个字段
	//
	// Monster drop pickup reuses the treasure box config reward logic, resolving the pool by drop instance index
	// The 1750 descriptor likewise carries only status and items
	granted := e.grantConfigRewards(pid, e.treasureBoxConfigRewards(req, "dropItemIndex", "Pickup"))
	_ = sess.SendJSON(1750, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"items":  granted,
	})
}

func (e *Engine) handleGather(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	var idx, rewardID uint32
	if gi, ok := req["gatherItem"].(map[string]any); ok {
		idx = readUint32Field(gi, "Index")
		if idx == 0 {
			idx = readUint32Field(gi, "index")
		}
		rewardID = readUint32Field(gi, "Reward")
		if rewardID == 0 {
			rewardID = readUint32Field(gi, "reward")
		}
	}

	// 采集奖励物品与数量完全来自 Gather 配置，配置缺失时不再使用固定金币兜底
	//
	// Gather rewards come entirely from the Gather table and missing config no longer falls back to fixed gold
	var configured []gamedata.RewardItem
	if e.tables != nil && rewardID != 0 {
		if rw, ok := e.tables.GatherRewards[rewardID]; ok && rw.ItemID != 0 {
			configured = []gamedata.RewardItem{{ItemID: rw.ItemID, Count: rw.Count}}
		}
	}
	if len(configured) == 0 {
		log.Printf("[game] gather reward %d has no configured item", rewardID)
	}

	// 采集奖励按索引与奖励配置登记一次性领取，缺少有效实例标识时拒绝发放
	// 重复上报同一采集物会命中账本并返回 REPEAT_GET_REWARD，不再铸造道具
	//
	// Gather rewards are claimed once per gather instance index and reward config, and requests without a valid instance are rejected
	// Replaying the same gather instance hits the claim ledger and returns REPEAT_GET_REWARD without minting items
	claimKey := "gather:" + strconv.FormatUint(uint64(idx), 10) + ":" + strconv.FormatUint(uint64(rewardID), 10)
	if idx == 0 || !e.claimOnce(pid, claimKey) {
		_ = sess.SendJSON(1752, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_REPEAT_GET_REWARD",
		})
		return
	}
	granted := e.grantConfigRewards(pid, configured)

	sc, _ := sess.Location()
	if sc == 0 {
		sc = DefaultHubSceneID
	}
	for _, item := range granted {
		item["packType"] = "PackType_TempPack"
	}

	// 采集工具类型按 Gather.Gather 中 Reward 对应行的 NewGatherType 回填，配置缺失时沿用采矿锤默认值
	// The tool type comes from NewGatherType of the Gather.Gather row matching Reward, falling back to the mining hammer default when config is missing
	gatherType := e.gatherTypeByReward(rewardID, 2)
	_ = sess.SendJSON(1752, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"index":     idx,
		"items":     granted,
		"itemLevel": uint32(1),
		"groupGatherLimit": map[string]any{
			"gatherLimit": map[string]any{
				"gatherType":     gatherType,
				"gatherNum":      uint32(1),
				"gatherLimitNum": uint32(999),
			},
		},
		"sceneGatherLimit": map[string]any{
			"sceneId": sc,
			"gatherLimits": []map[string]any{
				{
					"gatherType":     gatherType,
					"gatherNum":      uint32(1),
					"gatherLimitNum": uint32(999),
				},
			},
		},
	})

	// 采集回包之后再按配置推进生活采集等级成就，只推送本次发生变化的条目
	//
	// Gathering level achievements advance from config after the reply, pushing only the entries that changed
	e.pushGatherLifeAchieves(sess, pid, configured)
}

func (e *Engine) handleGamePlayReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	rewardID := readUint32Field(req, "rewardId")

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	st.DynBoxSeq++
	seq := st.DynBoxSeq
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1452, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"dynamicTreasureBoxInfo": map[string]any{
			"boxId": rewardID + 2000,
			"index": seq,
		},
	})
}

func (e *Engine) handleMonsterDead(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	idx := readUint32Field(req, "monsterIndex")
	_ = sess.SendJSON(1852, pkt.Head.PacketID, map[string]any{
		"status":       "StatusCode_OK",
		"monsterIndex": idx,
	})
}

func (e *Engine) handleSceneProcessList(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadWorldState(pid)
	// 先把真实存档中的场景进度复制到响应列表，避免后续 MemorialMode 回填污染持久化状态
	// MemorialMode 仅在响应中补全大世界探索场景的完成度，不写回存档
	// process 是探索点数而非百分比，因此回填值取足够覆盖 100% 的 10000 点
	//
	// Copy persisted scene progress into the response list first so the MemorialMode backfill never pollutes persisted state
	// MemorialMode only fills in completion for big-world exploration scenes in the response without writing them back to the archive
	// process is exploration points rather than a percentage, so the backfill uses 10000 points, enough to cover 100%
	procByScene := make(map[uint32]uint32, len(st.SceneProgressMap))
	for scID, proc := range st.SceneProgressMap {
		procByScene[scID] = proc
	}
	if e.cfg != nil && e.cfg.Server.MemorialMode {
		for _, scID := range []uint32{1, 2, 3, 4, 5, 1001, 1002, 1003} {
			if cur, ok := procByScene[scID]; !ok || cur < 10000 {
				procByScene[scID] = 10000
			}
		}
	}
	ids := make([]uint32, 0, len(procByScene))
	for scID := range procByScene {
		ids = append(ids, scID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	list := make([]map[string]any, 0, len(ids))
	for _, scID := range ids {
		list = append(list, map[string]any{
			"sceneId": scID,
			"process": procByScene[scID],
		})
	}
	_ = sess.SendJSON(1872, pkt.Head.PacketID, map[string]any{
		"status":           "StatusCode_OK",
		"sceneProcessList": list,
	})
}

func (e *Engine) handleExploreInit(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadWorldState(pid)
	var normal, act []map[string]any
	ids := make([]uint32, 0, len(st.Explores))
	for id := range st.Explores {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		ex := st.Explores[id]
		m := buildExploreInfoProto(ex)
		if ex.IsActivity {
			act = append(act, m)
		} else {
			normal = append(normal, m)
		}
	}
	_ = sess.SendJSON(1820, pkt.Head.PacketID, map[string]any{
		"status":          "StatusCode_OK",
		"explore":         normal,
		"activityExplore": act,
	})
}

func (e *Engine) handleExploreStart(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	eid := readUint32Field(req, "exploreId")
	isAct, _ := req["isActivity"].(bool)
	now := time.Now().UnixMilli()
	// 调查时长来自 Explore 配置，按秒配置后换算为毫秒存入协议与存档
	// 配置缺失时由 exploreNeedTimeSec 返回兜底值，避免队伍卡在零时长状态
	//
	// The investigation duration comes from the Explore table in seconds and is stored as milliseconds in state and protocol
	// exploreNeedTimeSec returns a fallback when the row is absent so the squad never gets stuck at zero duration
	finish := now + e.exploreNeedTimeSec(eid, isAct)*int64(time.Second/time.Millisecond)

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	entry := ExploreEntry{
		ExploreID:  eid,
		StartTime:  now,
		FinishTime: finish,
		Times:      1,
		IsActivity: isAct,
	}
	if prev, ok := st.Explores[eid]; ok {
		entry.Times = prev.Times + 1
		entry.CollectItemIDs = prev.CollectItemIDs
	}
	st.Explores[eid] = entry
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1822, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"isActivity": isAct,
		"explore":    buildExploreInfoProto(entry),
	})
}

func (e *Engine) handleExploreQuickFinish(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	eid := readUint32Field(req, "exploreId")
	isAct, _ := req["isActivity"].(bool)
	nowMilli := time.Now().UnixMilli()

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	entry, ok := st.Explores[eid]
	if eid == 0 || !ok || entry.ExploreID == 0 {
		e.invMu.Unlock()
		_ = sess.SendJSON(1824, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_EXPLORE_NOT_EXISTS",
		})
		return
	}
	// 加速只允许作用于服务端仍在进行的派遣，已结束或已领取的派遣不能再次加速
	// 同一 eid 可被反复加速时会把 FinishTime 拉到当前时间，从而绕过 1825 的时间校验
	//
	// Quick finish applies only to an expedition still in progress on the server, not to one already finished or claimed
	// Allowing repeated quick finishes on one eid would keep moving FinishTime to now and bypass the 1825 time check
	if entry.CollectReward || (entry.FinishTime > 0 && entry.FinishTime <= nowMilli) {
		e.invMu.Unlock()
		_ = sess.SendJSON(1824, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_EXPLORE_NOT_EXISTS",
		})
		return
	}
	entry.FinishTime = nowMilli
	entry.IsQuickFinish = true
	entry.IsActivity = isAct
	st.Explores[eid] = entry
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1824, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"isActivity": isAct,
		"explore":    buildExploreInfoProto(entry),
	})
}

func (e *Engine) handleExploreReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	eid := readUint32Field(req, "exploreId")
	isAct, _ := req["isActivity"].(bool)

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	entry, ok := st.Explores[eid]
	if eid == 0 || !ok || entry.ExploreID == 0 {
		e.invMu.Unlock()
		_ = sess.SendJSON(1826, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_EXPLORE_NOT_EXISTS",
		})
		return
	}
	// 完成门槛按开始时间加配置时长推导
	// 加速完成的派遣带有 IsQuickFinish 标记，未到配置时长也允许领取
	//
	// The deadline is derived from the start time plus configured duration
	// Expeditions completed through quick finish carry IsQuickFinish and may be claimed before the configured duration
	needMilli := e.exploreNeedTimeSec(eid, entry.IsActivity) * int64(time.Second/time.Millisecond)
	if entry.StartTime <= 0 || (!entry.IsQuickFinish && time.Now().UnixMilli() < entry.StartTime+needMilli) {
		e.invMu.Unlock()
		_ = sess.SendJSON(1826, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_EXPLORE_NOT_FINISH",
		})
		return
	}
	delete(st.Explores, eid)
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	// 主奖励按 eid 登记一次性账本，与 1830 采集领奖共享同一实例编号
	// 1825 删除派遣记录后第二次请求会命中 NOT_EXISTS，账本同时防止重建同名派遣后重复发奖
	//
	// The main reward records a one-shot claim on the eid, sharing one instance number with the 1830 collect reward
	// The 1825 handler deletes the expedition so a second request hits NOT_EXISTS, while the ledger also prevents a rebuilt eid from paying twice
	e.invMu.Lock()
	st = e.loadWorldState(pid)
	claimed := claimMarkedLocked(&st, "explore-reward:"+strconv.FormatUint(uint64(eid), 10))
	e.saveWorldState(pid, st)
	e.invMu.Unlock()
	if !claimed {
		_ = sess.SendJSON(1826, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_REPEAT_GET_REWARD",
		})
		return
	}

	granted := e.grantConfigRewards(pid, e.exploreConfigRewards(eid, entry.IsActivity))

	// 调查结算后按配置发现一处间隙，把间隙编号回给客户端并推送 1832
	// 已有间隙时保留原记录，避免一次调查覆盖玩家还没领奖的间隙
	// 超过发现保留时间的间隙先清空，否则它会占着唯一槽位让后续调查一直发现不了新间隙
	//
	// A settled investigation discovers one configured gap, returns its ID, and pushes 1832
	// An existing record is kept so one investigation does not replace a gap the player has not claimed
	// A gap past its discovery retention is cleared first, otherwise it holds the only slot and later investigations discover nothing
	nowMilli := time.Now().UnixMilli()
	e.invMu.Lock()
	st = e.loadWorldState(pid)
	changed := false
	if st.Interval.intervalExpired(nowMilli) {
		st.Interval = IntervalState{}
		changed = true
	}
	discovered := false
	if st.Interval.IntervalID == 0 {
		discovered = e.discoverIntervalLocked(&st, nowMilli, eid, entry.IsActivity)
		if !discovered {
			log.Printf("[game] explore %d cannot discover an interval without config", eid)
		}
		changed = changed || discovered
	}
	if changed {
		e.saveWorldState(pid, st)
	}
	intervalID := st.Interval.IntervalID
	e.invMu.Unlock()
	if discovered {
		e.pushIntervalNotice(pid, intervalID, 0)
	}

	_ = sess.SendJSON(1826, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"isActivity": isAct,
		"exploreId":  eid,
		"explore":    buildExploreInfoProto(entry),
		"rewardItem": granted,
		"intervalId": intervalID,
	})
}

func (e *Engine) handleExploreCancel(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	eid := readUint32Field(req, "exploreId")
	isAct, _ := req["isActivity"].(bool)

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	entry := st.Explores[eid]
	delete(st.Explores, eid)
	e.invMu.Unlock()
	e.saveWorldState(pid, st)

	_ = sess.SendJSON(1828, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"isActivity": isAct,
		"exploreId":  eid,
		"explore":    buildExploreInfoProto(entry),
	})
}

func (e *Engine) handleExploreCollectReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	eid := readUint32Field(req, "exploreId")
	isAct, _ := req["isActivity"].(bool)

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	entry, ok := st.Explores[eid]
	if eid == 0 || !ok || entry.ExploreID == 0 {
		e.invMu.Unlock()
		_ = sess.SendJSON(1830, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_EXPLORE_NOT_EXISTS",
		})
		return
	}
	if entry.CollectReward {
		e.invMu.Unlock()
		_ = sess.SendJSON(1830, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_REPEAT_GET_REWARD",
		})
		return
	}
	// 采集奖励与 1825 主奖励共用同一个 eid，已结算的派遣不能再领取采集奖励
	// 此处复用 ClaimedBoxes 账本记录实例领取状态，两次都按 Explore 配置的物品列表发放
	//
	// The collect reward shares one eid with the 1825 main reward, so a settled expedition cannot claim it again
	// The ClaimedBoxes ledger records the instance claim here and both paths use the Explore configured item list
	if !claimMarkedLocked(&st, "explore-collect:"+strconv.FormatUint(uint64(eid), 10)) {
		e.invMu.Unlock()
		_ = sess.SendJSON(1830, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_REPEAT_GET_REWARD",
		})
		return
	}
	entry.CollectReward = true
	if entry.StartTime == 0 {
		entry.StartTime = time.Now().UnixMilli()
	}
	if entry.Times == 0 {
		entry.Times = 1
	}
	st.Explores[eid] = entry
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	granted := e.grantConfigRewards(pid, e.exploreCollectConfigReward(eid, entry.IsActivity))
	_ = sess.SendJSON(1830, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"isActivity": isAct,
		"exploreId":  eid,
		"explore":    buildExploreInfoProto(entry),
		"rewardItem": granted,
	})
}

// 间隙探索（Interval）的状态码，与客户端 StatusCode 枚举名一致
// 1832 是状态变化通知，1833/1837/1839 是开始、立即完成与领奖请求，1841/1843 是好友与本人间隙快照请求
//
// Status codes for gap exploration (Interval) that match the client StatusCode enum names
// 1832 carries state changes, 1833/1837/1839 are start, quick finish, and reward requests, and 1841/1843 request the friend and self gap snapshots
const (
	intervalStatusOK            = "StatusCode_OK"
	intervalStatusNotExists     = "StatusCode_INTERVAL_NOT_EXISTS"
	intervalStatusNotFinish     = "StatusCode_INTERVAL_NOT_FINISH"
	intervalStatusRewardIsGet   = "StatusCode_Interval_Reward_Is_Get"
	intervalStatusInProgress    = "StatusCode_EXPLORE_IN_PROGRESS"
	intervalStatusItemNotEnough = "StatusCode_ITEM_NOT_ENOUGH"
	intervalStatusBadReq        = "StatusCode_BAD_REQ"
)

// intervalSecondMilli 是秒与毫秒的换算系数，配置表时长字段以秒为单位
//
// intervalSecondMilli converts seconds to milliseconds, the unit used by the configured duration fields
const intervalSecondMilli int64 = int64(time.Second / time.Millisecond)

// intervalReduceTimeKey 是好友加入间隙时缩短时长的全局配置键，配置值按分钟解释
//
// intervalReduceTimeKey is the global config key shortening a gap when a friend joins, interpreted as minutes
const intervalReduceTimeKey = "Explore_InterVal_ReduceTime"

// intervalConfig 保存 ExploreInterval 一行配置的时长、保留时间、成员上限与消耗
//
// intervalConfig holds the duration, retention, member cap, and costs of one ExploreInterval row
type intervalConfig struct {
	ID                 uint32
	TimeSec            int64
	RetentionSec       int64
	NeedItemID         uint32
	QuickNeedItem      uint32
	QuickNeedItemCount int64
	MemberCount        uint32
}

// IntervalMemberState 记录加入间隙的玩家编号、显示信息、加入时间与本人领奖状态
//
// IntervalMemberState records a joined player's ID, display info, join time, and own claim state
type IntervalMemberState struct {
	PlayerID uint32 `json:"player_id"`
	NickName string `json:"nick_name"`
	Head     uint32 `json:"head"`
	JoinTime int64  `json:"join_time"`
	IsReward bool   `json:"is_reward"`
}

// IntervalState 保存一次间隙探索从发现、进行到领奖的完整状态
// CreateTime、ExpireTime、StartTime 与 FinishTime 均为 Unix 毫秒，与客户端 IntervalInfo 的时间单位一致
//
// IntervalState stores one gap exploration from discovery through progress to the claim
// CreateTime, ExpireTime, StartTime, and FinishTime are Unix milliseconds, matching the client IntervalInfo time unit
type IntervalState struct {
	IntervalID       uint32                `json:"interval_id"`
	SourceExploreID  uint32                `json:"source_explore_id"`
	SourceIsActivity bool                  `json:"source_is_activity"`
	CreateTime       int64                 `json:"create_time"`
	ExpireTime       int64                 `json:"expire_time"`
	StartTime        int64                 `json:"start_time"`
	FinishTime       int64                 `json:"finish_time"`
	IsStart          bool                  `json:"is_start"`
	IsQuickFinish    bool                  `json:"is_quick_finish"`
	Members          []IntervalMemberState `json:"members"`
}

// intervalConfigs 按编号升序读出全部间隙配置，表缺失或没有有效行时返回空列表
// 没有有效行时调用方跳过发现流程，不构造替代数值
//
// intervalConfigs reads every gap configuration in ID order and returns an empty list when the table is missing or has no usable row
// Callers skip the discovery flow on an empty list instead of substituting numbers
func (e *Engine) intervalConfigs() []intervalConfig {
	if e.tables == nil {
		return nil
	}
	rows, err := e.tables.LoadSheet("Explore", "ExploreInterval")
	if err != nil || len(rows) == 0 {
		return nil
	}
	ids := make([]int, 0, len(rows))
	for id := range rows {
		if id > 0 {
			ids = append(ids, int(id))
		}
	}
	sort.Ints(ids)
	out := make([]intervalConfig, 0, len(ids))
	for _, id := range ids {
		cfg := intervalConfig{ID: uint32(id)}
		if v, ok := e.configInt32("Explore", "ExploreInterval", int32(id), "Time"); ok {
			cfg.TimeSec = int64(v)
		}
		if v, ok := e.configInt32("Explore", "ExploreInterval", int32(id), "RetentionTime"); ok {
			cfg.RetentionSec = int64(v)
		}
		if v, ok := e.configInt32("Explore", "ExploreInterval", int32(id), "NeedItemID"); ok {
			cfg.NeedItemID = uint32(v)
		}
		if v, ok := e.configInt32("Explore", "ExploreInterval", int32(id), "QuickNeedItem"); ok {
			cfg.QuickNeedItem = uint32(v)
		}
		if v, ok := e.configInt32("Explore", "ExploreInterval", int32(id), "QuickNeedItemCount"); ok {
			cfg.QuickNeedItemCount = int64(v)
		}
		if v, ok := e.configInt32("Explore", "ExploreInterval", int32(id), "MemberCount"); ok {
			cfg.MemberCount = uint32(v)
		}
		if cfg.TimeSec <= 0 {
			continue
		}
		out = append(out, cfg)
	}
	return out
}

// intervalConfigByID 按间隙编号取配置行，行不存在时返回 ok=false
//
// intervalConfigByID returns the configured row for one gap ID and reports ok=false when the row is absent
func (e *Engine) intervalConfigByID(id uint32) (intervalConfig, bool) {
	for _, cfg := range e.intervalConfigs() {
		if cfg.ID == id {
			return cfg, true
		}
	}
	return intervalConfig{}, false
}

// intervalMemberProfile 读取玩家昵称与名片头像编号，资料缺失时返回空昵称与零头像
// 头像经 normalizeDisplayFields 归一，避免好友间隙成员列表回落到白色问号占位图
//
// intervalMemberProfile reads a player's nickname and card head ID, returning an empty nickname and zero head when the profile is missing
// The head goes through normalizeDisplayFields so the gap member list does not fall back to a question-mark placeholder
func (e *Engine) intervalMemberProfile(pid uint32) (string, uint32) {
	if e.store == nil || pid == 0 {
		return "", 0
	}
	p, err := e.store.GetPlayer(context.Background(), pid)
	if err != nil || p == nil {
		return "", 0
	}
	head, _, _ := normalizeDisplayFields(p.Head, p.PhoneBackground, p.PhoneCase)
	return p.PlayerName, head
}

// intervalExpired 判断未开始的间隙是否超过发现保留时间
// 已开始的间隙只按 FinishTime 判定，不再受保留时间影响
//
// intervalExpired reports whether an unstarted gap passed its discovery retention deadline
// A started gap is judged by FinishTime only and is no longer affected by that deadline
func (st IntervalState) intervalExpired(now int64) bool {
	if st.IntervalID == 0 || st.IsStart {
		return false
	}
	return st.ExpireTime > 0 && now > st.ExpireTime
}

// intervalMemberIndex 返回玩家在成员列表中的下标，未加入时返回 -1
//
// intervalMemberIndex returns the player's index in the member list, or -1 when the player did not join
func (st IntervalState) intervalMemberIndex(pid uint32) int {
	for i, m := range st.Members {
		if m.PlayerID == pid {
			return i
		}
	}
	return -1
}

// discoverIntervalLocked 在没有可领奖间隙时按完成轮次选一条配置登记为已发现间隙
// 发现记录带上源调查点，领奖时据此展开 Explore 配置奖励，配置缺失时返回 false 且不修改状态
//
// discoverIntervalLocked registers a discovered gap from the configured rows when no claimable gap exists, rotating by completion round
// The record keeps the source investigation so the claim expands the configured Explore rewards, and missing config returns false without touching state
func (e *Engine) discoverIntervalLocked(st *WorldState, now int64, sourceExploreID uint32, isActivity bool) bool {
	configs := e.intervalConfigs()
	if len(configs) == 0 {
		return false
	}
	cfg := configs[int(st.IntervalDone)%len(configs)]
	expire := int64(0)
	if cfg.RetentionSec > 0 {
		expire = now + cfg.RetentionSec*intervalSecondMilli
	}
	st.Interval = IntervalState{
		IntervalID:       cfg.ID,
		SourceExploreID:  sourceExploreID,
		SourceIsActivity: isActivity,
		CreateTime:       now,
		ExpireTime:       expire,
	}
	return true
}

// clearIntervalLocked 清空当前间隙并把领奖前的记录移到最近完成槽位
// 最近完成槽位让已加入的好友还能领取本人那份奖励，同时让本人面板立即回到无间隙状态
//
// clearIntervalLocked clears the current gap and moves the pre-claim record into the last-completed slot
// The slot lets joined friends still claim their own share while the owner panel returns to the no-gap state right away
func clearIntervalLocked(st *WorldState) {
	if st.Interval.IntervalID == 0 {
		return
	}
	st.IntervalClosed = st.Interval
	st.IntervalDone++
	st.Interval = IntervalState{}
}

// intervalInfoProto 按 IntervalInfo 的真实描述符构造间隙快照
// member 使用 FriendIntervalInfo 的字段名，无人加入时仍输出空数组
//
// intervalInfoProto builds a gap snapshot with the real IntervalInfo descriptor fields
// Members use FriendIntervalInfo names and stay an empty array when nobody joined
func (e *Engine) intervalInfoProto(ownerPID uint32, st IntervalState) map[string]any {
	members := make([]map[string]any, 0, len(st.Members))
	for _, m := range st.Members {
		members = append(members, map[string]any{
			"playerId": m.PlayerID,
			"nickName": m.NickName,
			"head":     m.Head,
			"joinTime": m.JoinTime,
			"isReward": m.IsReward,
		})
	}
	return map[string]any{
		"intervalId": st.IntervalID,
		"finishTime": st.FinishTime,
		"playerId":   ownerPID,
		"createTime": st.CreateTime,
		"member":     members,
	}
}

// pushIntervalNotice 把 1832 间隙变化通知发给本人和在线好友
// 调用方在释放 invMu 之后调用，避免持锁发包
//
// pushIntervalNotice sends the 1832 gap change notice to the player and online friends
// Callers invoke it after releasing invMu so no packet is sent while holding the lock
func (e *Engine) pushIntervalNotice(pid, intervalID uint32, finishTime int64) {
	payload := map[string]any{
		"status":     intervalStatusOK,
		"playerId":   pid,
		"intervalId": intervalID,
		"finishTime": finishTime,
	}
	if sess, ok := e.getOnlineSession(pid); ok {
		_ = sess.SendJSON(1832, 0, payload)
	}
	friends := e.loadSocialExt(pid).Friends
	if len(friends) == 0 {
		return
	}
	ids := make([]int, 0, len(friends))
	for fid := range friends {
		ids = append(ids, int(fid))
	}
	sort.Ints(ids)
	for _, fid := range ids {
		fsess, ok := e.getOnlineSession(uint32(fid))
		if !ok {
			continue
		}
		_ = fsess.SendJSON(1832, 0, payload)
	}
}

// intervalRewardItems 返回间隙领奖用的配置奖励，源调查点缺失时不发奖并记录日志
// ExploreInterval 没有奖励列，因此复用源调查点的 ExploreAreaItem 配置，避免在代码里写死物品与数量
//
// intervalRewardItems returns the configured reward of a gap claim and grants nothing with a log when the source investigation is missing
// ExploreInterval has no reward column, so the source investigation ExploreAreaItem config is reused instead of hardcoding item IDs and counts in code
func (e *Engine) intervalRewardItems(st IntervalState) []gamedata.RewardItem {
	if st.SourceExploreID == 0 {
		log.Printf("[game] interval %d has no source explore for its reward", st.IntervalID)
		return nil
	}
	return e.exploreConfigRewards(st.SourceExploreID, st.SourceIsActivity)
}

// handleIntervalStart 处理 1833 间隙开始请求，按配置扣除体力并写入服务端结束时间
// 开始时间与结束时间均由服务端计算，客户端后续请求无法把结束时间提前
//
// handleIntervalStart handles the 1833 gap start request, charging the configured vitality and writing the server deadline
// Both the start time and the deadline come from the server, so later client requests cannot pull the deadline forward
func (e *Engine) handleIntervalStart(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	now := time.Now().UnixMilli()

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	cur := st.Interval
	if cur.IntervalID == 0 || cur.intervalExpired(now) {
		if cur.IntervalID > 0 {
			st.Interval = IntervalState{}
			e.saveWorldState(pid, st)
		}
		e.invMu.Unlock()
		_ = sess.SendJSON(1834, pkt.Head.PacketID, map[string]any{"status": intervalStatusNotExists})
		return
	}
	if cur.IsStart {
		e.invMu.Unlock()
		_ = sess.SendJSON(1834, pkt.Head.PacketID, map[string]any{"status": intervalStatusInProgress})
		return
	}
	cfg, ok := e.intervalConfigByID(cur.IntervalID)
	if !ok {
		e.invMu.Unlock()
		_ = sess.SendJSON(1834, pkt.Head.PacketID, map[string]any{"status": intervalStatusNotExists})
		return
	}
	e.invMu.Unlock()

	// 开始时按配置扣一件 NeedItemID，配置行没有该消耗的数量字段所以固定扣一件
	// 体力不足时不写开始状态，客户端保持发现面板
	//
	// Starting charges one NeedItemID because the config row has no count field for it
	// A short balance writes no start state and leaves the client on the discovery panel
	if cfg.NeedItemID != 0 {
		consumed, err := e.ConsumeItem(pid, cfg.NeedItemID, 1)
		if err != nil || !consumed {
			_ = sess.SendJSON(1834, pkt.Head.PacketID, map[string]any{"status": intervalStatusItemNotEnough})
			return
		}
	}

	e.invMu.Lock()
	st = e.loadWorldState(pid)
	cur = st.Interval
	if cur.IntervalID != cfg.ID || cur.IsStart {
		started := cur.IntervalID == cfg.ID && cur.IsStart
		e.invMu.Unlock()
		if cfg.NeedItemID != 0 {
			if _, _, refundErr := e.GrantItem(pid, cfg.NeedItemID, 1); refundErr != nil {
				log.Printf("[game] interval start refund item %d for player %d failed: %v", cfg.NeedItemID, pid, refundErr)
			}
		}
		status := intervalStatusNotExists
		if started {
			status = intervalStatusInProgress
		}
		_ = sess.SendJSON(1834, pkt.Head.PacketID, map[string]any{"status": status})
		return
	}
	start := time.Now().UnixMilli()
	cur.IsStart = true
	cur.StartTime = start
	cur.FinishTime = start + cfg.TimeSec*intervalSecondMilli
	cur.IsQuickFinish = false
	st.Interval = cur
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1834, pkt.Head.PacketID, map[string]any{
		"status":     intervalStatusOK,
		"exploreId":  cfg.ID,
		"finishTime": cur.FinishTime,
	})
	e.pushIntervalNotice(pid, cfg.ID, cur.FinishTime)
}

// handleIntervalQuick 处理 1837 立即完成请求，按配置扣除星石后把结束时间压到当前时刻
// 扣费在写状态之前，状态在扣费后已被改动时退还消耗并拒绝本次请求
//
// handleIntervalQuick handles the 1837 quick finish request, charging the configured star stones before pulling the deadline to now
// The charge happens before the state write, and a state changed after the charge refunds it and rejects the request
func (e *Engine) handleIntervalQuick(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	now := time.Now().UnixMilli()

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	cur := st.Interval
	if cur.IntervalID == 0 || !cur.IsStart {
		e.invMu.Unlock()
		_ = sess.SendJSON(1838, pkt.Head.PacketID, map[string]any{"status": intervalStatusNotExists})
		return
	}
	cfg, ok := e.intervalConfigByID(cur.IntervalID)
	if !ok {
		e.invMu.Unlock()
		_ = sess.SendJSON(1838, pkt.Head.PacketID, map[string]any{"status": intervalStatusNotExists})
		return
	}
	if now >= cur.FinishTime {
		e.invMu.Unlock()
		_ = sess.SendJSON(1838, pkt.Head.PacketID, map[string]any{
			"status":     intervalStatusOK,
			"exploreId":  cur.IntervalID,
			"finishTime": cur.FinishTime,
		})
		return
	}
	e.invMu.Unlock()

	if cfg.QuickNeedItem != 0 && cfg.QuickNeedItemCount > 0 {
		consumed, err := e.ConsumeItem(pid, cfg.QuickNeedItem, cfg.QuickNeedItemCount)
		if err != nil || !consumed {
			_ = sess.SendJSON(1838, pkt.Head.PacketID, map[string]any{"status": intervalStatusItemNotEnough})
			return
		}
	}

	e.invMu.Lock()
	st = e.loadWorldState(pid)
	cur = st.Interval
	alreadyFinished := cur.IntervalID == cfg.ID && cur.IsStart && time.Now().UnixMilli() >= cur.FinishTime
	if cur.IntervalID != cfg.ID || !cur.IsStart || alreadyFinished {
		e.invMu.Unlock()
		if cfg.QuickNeedItem != 0 && cfg.QuickNeedItemCount > 0 {
			if _, _, refundErr := e.GrantItem(pid, cfg.QuickNeedItem, cfg.QuickNeedItemCount); refundErr != nil {
				log.Printf("[game] interval quick refund item %d for player %d failed: %v", cfg.QuickNeedItem, pid, refundErr)
			}
		}
		if alreadyFinished {
			_ = sess.SendJSON(1838, pkt.Head.PacketID, map[string]any{
				"status":     intervalStatusOK,
				"exploreId":  cur.IntervalID,
				"finishTime": cur.FinishTime,
			})
			return
		}
		_ = sess.SendJSON(1838, pkt.Head.PacketID, map[string]any{"status": intervalStatusNotExists})
		return
	}
	finish := time.Now().UnixMilli()
	if finish < cur.StartTime {
		finish = cur.StartTime
	}
	cur.IsQuickFinish = true
	cur.FinishTime = finish
	st.Interval = cur
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1838, pkt.Head.PacketID, map[string]any{
		"status":     intervalStatusOK,
		"exploreId":  cur.IntervalID,
		"finishTime": cur.FinishTime,
	})
	e.pushIntervalNotice(pid, cur.IntervalID, cur.FinishTime)
}

// parseIntervalParam 解析 1835/1839 的 intervalParam 字符串，返回间隙编号与发现时间
// 客户端按「编号:发现时间」拼装该字符串，缺少分隔符时整串按编号解析，解析失败返回两个零值
//
// parseIntervalParam parses the 1835/1839 intervalParam string into the gap ID and discovery time
// The client joins them as ID:createTime, a missing separator parses the whole string as the ID, and a failed parse returns two zeros
func parseIntervalParam(req map[string]any) (uint32, int64) {
	raw, _ := req["intervalParam"].(string)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, 0
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ':' || r == ',' || r == '#' })
	if len(parts) == 0 {
		return 0, 0
	}
	id, err := strconv.ParseUint(parts[0], 10, 32)
	if err != nil {
		return 0, 0
	}
	created := int64(0)
	if len(parts) > 1 {
		if v, err := strconv.ParseInt(parts[1], 10, 64); err == nil {
			created = normalizeExploreUnixMilli(v)
		}
	}
	return uint32(id), created
}

// handleIntervalJoin 处理 1835 好友间隙加入请求，把加入者写进房主成员表并按全局配置缩短房主结束时间
// 加入只影响房主那次间隙，加入者自己的间隙状态保持不变
//
// handleIntervalJoin handles the 1835 friend gap join request, appending the joiner to the owner member list and shortening the owner deadline by the global config
// Joining only affects the owner's current gap, and the joiner's own gap state stays unchanged
func (e *Engine) handleIntervalJoin(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	ownerPID := readUint32Field(req, "friendId")
	paramID, paramCreate := parseIntervalParam(req)
	if ownerPID == 0 || ownerPID == pid {
		_ = sess.SendJSON(1836, pkt.Head.PacketID, map[string]any{"status": intervalStatusBadReq})
		return
	}
	now := time.Now().UnixMilli()
	reduceMin := int64(0)
	if e.tables != nil {
		reduceMin = e.tables.GlobalInt(intervalReduceTimeKey, 0)
	}
	// 玩家资料在进入临界区前读取，避免持锁期间做存储查询
	//
	// The player profile is read before entering the critical section so no store query runs while holding the lock
	nickName, head := e.intervalMemberProfile(pid)

	e.invMu.Lock()
	ownerSt := e.loadWorldState(ownerPID)
	cur := ownerSt.Interval
	joined := cur.intervalMemberIndex(pid)
	cfg, hasCfg := e.intervalConfigByID(cur.IntervalID)
	switch {
	case !e.loadSocialExt(ownerPID).Friends[pid]:
		e.invMu.Unlock()
		_ = sess.SendJSON(1836, pkt.Head.PacketID, map[string]any{"status": intervalStatusBadReq})
		return
	case cur.IntervalID == 0 || !cur.IsStart:
		e.invMu.Unlock()
		_ = sess.SendJSON(1836, pkt.Head.PacketID, map[string]any{"status": intervalStatusNotExists})
		return
	case now >= cur.FinishTime:
		e.invMu.Unlock()
		_ = sess.SendJSON(1836, pkt.Head.PacketID, map[string]any{"status": intervalStatusNotExists})
		return
	case paramID != 0 && paramID != cur.IntervalID:
		e.invMu.Unlock()
		_ = sess.SendJSON(1836, pkt.Head.PacketID, map[string]any{"status": intervalStatusNotExists})
		return
	case paramCreate != 0 && paramCreate != cur.CreateTime:
		e.invMu.Unlock()
		_ = sess.SendJSON(1836, pkt.Head.PacketID, map[string]any{"status": intervalStatusNotExists})
		return
	case joined >= 0:
		e.invMu.Unlock()
		_ = sess.SendJSON(1836, pkt.Head.PacketID, map[string]any{"status": intervalStatusBadReq})
		return
	case hasCfg && cfg.MemberCount > 0 && uint32(len(cur.Members)) >= cfg.MemberCount:
		e.invMu.Unlock()
		_ = sess.SendJSON(1836, pkt.Head.PacketID, map[string]any{"status": intervalStatusBadReq})
		return
	}
	cur.Members = append(cur.Members, IntervalMemberState{
		PlayerID: pid,
		NickName: nickName,
		Head:     head,
		JoinTime: now,
	})
	if reduceMin > 0 {
		shortened := cur.FinishTime - reduceMin*60*intervalSecondMilli
		if shortened < now {
			shortened = now
		}
		cur.FinishTime = shortened
	}
	ownerSt.Interval = cur
	e.saveWorldState(ownerPID, ownerSt)
	e.invMu.Unlock()

	_ = sess.SendJSON(1836, pkt.Head.PacketID, map[string]any{
		"status":     intervalStatusOK,
		"friendId":   strconv.FormatUint(uint64(ownerPID), 10),
		"exploreId":  cur.IntervalID,
		"finishTime": cur.FinishTime,
	})
	e.pushIntervalNotice(ownerPID, cur.IntervalID, cur.FinishTime)
}

// intervalFriendReward 处理好友间隙的成员领奖，房主进行中的间隙与最近完成槽位都可作为领奖来源
// 成员表按 playerId 定位领奖人，已领过时返回重复领奖
//
// intervalFriendReward handles a member claim on a friend's gap, accepting either the owner's running gap or the last-completed slot
// The member list is looked up by playerId and an already rewarded member gets the repeat-claim status
func (e *Engine) intervalFriendReward(sess *netx.Session, pkt netx.Packet, pid, ownerPID uint32, now int64) {
	e.invMu.Lock()
	if !e.loadSocialExt(ownerPID).Friends[pid] {
		e.invMu.Unlock()
		_ = sess.SendJSON(1840, pkt.Head.PacketID, map[string]any{
			"status":    intervalStatusNotExists,
			"friendId":  ownerPID,
			"exploreId": uint32(0),
			"rewards":   []map[string]any{},
		})
		return
	}
	ownerSt := e.loadWorldState(ownerPID)
	source := ownerSt.Interval
	idx := source.intervalMemberIndex(pid)
	usingClosed := false
	if idx < 0 || !source.IsStart || source.IntervalID == 0 {
		source = ownerSt.IntervalClosed
		idx = source.intervalMemberIndex(pid)
		usingClosed = true
	}
	fail := ""
	switch {
	case source.IntervalID == 0 || idx < 0:
		fail = intervalStatusNotExists
	case usingClosed && source.ExpireTime > 0 && now > source.ExpireTime:
		fail = intervalStatusNotExists
	case source.Members[idx].IsReward:
		fail = intervalStatusRewardIsGet
	case now < source.FinishTime:
		fail = intervalStatusNotFinish
	}
	if fail != "" {
		e.invMu.Unlock()
		_ = sess.SendJSON(1840, pkt.Head.PacketID, map[string]any{
			"status":    fail,
			"friendId":  ownerPID,
			"exploreId": source.IntervalID,
			"rewards":   []map[string]any{},
		})
		return
	}
	rewards := e.intervalRewardItems(source)
	exploreID := source.IntervalID
	if usingClosed {
		ownerSt.IntervalClosed.Members[idx].IsReward = true
	} else {
		ownerSt.Interval.Members[idx].IsReward = true
	}
	e.saveWorldState(ownerPID, ownerSt)
	e.invMu.Unlock()

	granted := e.grantConfigRewards(pid, rewards)
	_ = sess.SendJSON(1840, pkt.Head.PacketID, map[string]any{
		"status":    intervalStatusOK,
		"friendId":  ownerPID,
		"exploreId": exploreID,
		"rewards":   granted,
	})
	e.pushIntervalNotice(ownerPID, exploreID, source.FinishTime)
}

// handleIntervalReward 处理 1839 间隙领奖请求，本人与好友成员分别校验各自的探索状态
// 本人领奖成功后清空当前间隙并推送 1832，好友领奖只把成员表里本人的领奖标记置位
//
// handleIntervalReward handles the 1839 gap reward request, validating the owner and friend-member states separately
// A successful owner claim clears the current gap and pushes 1832, while a friend claim only marks that member as rewarded
func (e *Engine) handleIntervalReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	friendID := readUint32Field(req, "friendId")
	now := time.Now().UnixMilli()
	if friendID != 0 && friendID != pid {
		e.intervalFriendReward(sess, pkt, pid, friendID, now)
		return
	}

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	if st.Interval.intervalExpired(now) {
		st.Interval = IntervalState{}
		e.saveWorldState(pid, st)
	}
	cur := st.Interval
	fail := ""
	switch {
	case cur.IntervalID == 0 || !cur.IsStart:
		fail = intervalStatusNotExists
	case now < cur.FinishTime:
		fail = intervalStatusNotFinish
	}
	if fail != "" {
		e.invMu.Unlock()
		_ = sess.SendJSON(1840, pkt.Head.PacketID, map[string]any{
			"status":    fail,
			"friendId":  friendID,
			"exploreId": cur.IntervalID,
			"rewards":   []map[string]any{},
		})
		return
	}
	exploreID := cur.IntervalID
	rewards := e.intervalRewardItems(cur)
	clearIntervalLocked(&st)
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	granted := e.grantConfigRewards(pid, rewards)
	_ = sess.SendJSON(1840, pkt.Head.PacketID, map[string]any{
		"status":    intervalStatusOK,
		"friendId":  friendID,
		"exploreId": exploreID,
		"rewards":   granted,
	})
	e.pushIntervalNotice(pid, 0, 0)
}

// handleFriendIntervalInit 处理 1841 好友间隙快照请求，friendInfos 是进行中的好友间隙，joinInfos 是本人已加入且未领奖的间隙
// 两份列表都按好友编号升序输出，好友不在线时其间隙仍按持久化状态输出
//
// handleFriendIntervalInit handles the 1841 friend gap snapshot, with friendInfos for running friend gaps and joinInfos for joined gaps still owed to the player
// Both lists come out in ascending friend-ID order, and an offline friend's gap still comes from the persisted state
func (e *Engine) handleFriendIntervalInit(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	now := time.Now().UnixMilli()
	friends := e.loadSocialExt(pid).Friends
	ids := make([]int, 0, len(friends))
	for fid := range friends {
		ids = append(ids, int(fid))
	}
	sort.Ints(ids)
	friendInfos := make([]map[string]any, 0, len(ids))
	joinInfos := make([]map[string]any, 0, len(ids))
	for _, rawID := range ids {
		fid := uint32(rawID)
		e.invMu.Lock()
		st := e.loadWorldState(fid)
		e.invMu.Unlock()
		cur := st.Interval
		if cur.IntervalID > 0 && cur.IsStart && now < cur.FinishTime {
			friendInfos = append(friendInfos, e.intervalInfoProto(fid, cur))
			if idx := cur.intervalMemberIndex(pid); idx >= 0 && !cur.Members[idx].IsReward {
				joinInfos = append(joinInfos, e.intervalInfoProto(fid, cur))
			}
			continue
		}
		closed := st.IntervalClosed
		if idx := closed.intervalMemberIndex(pid); closed.IntervalID > 0 && (closed.ExpireTime == 0 || now <= closed.ExpireTime) && idx >= 0 && !closed.Members[idx].IsReward {
			joinInfos = append(joinInfos, e.intervalInfoProto(fid, closed))
		}
	}
	_ = sess.SendJSON(1842, pkt.Head.PacketID, map[string]any{
		"status":      intervalStatusOK,
		"friendInfos": friendInfos,
		"joinInfos":   joinInfos,
	})
}

// handleSelfIntervalInit 处理 1843 本人间隙快照请求，发现态下发发现时间，进行态下发结束时间
// 客户端按 isStart 选择发现面板或进行面板，interval 内的成员表与发现时间用于渲染两个面板
//
// handleSelfIntervalInit handles the 1843 self gap snapshot, reporting the discovery time before the start and the deadline afterwards
// The client picks the discovery or progress panel by isStart, and the member list plus discovery time render both panels
func (e *Engine) handleSelfIntervalInit(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	now := time.Now().UnixMilli()

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	cur := st.Interval
	if cur.intervalExpired(now) {
		st.Interval = IntervalState{}
		cur = IntervalState{}
		e.saveWorldState(pid, st)
	}
	e.invMu.Unlock()

	// 发现态的 endTime 在客户端被当作发现时间使用，进行态的 endTime 是本次探索的结束时间
	// 没有间隙时 intervalId 回 0，客户端据此收起间隙面板而不是渲染预制体默认文案
	//
	// endTime carries the discovery time before the start and the exploration deadline afterwards
	// With no gap the intervalId is 0 so the client hides the gap panel instead of rendering the prefab default text
	endTime := cur.CreateTime
	if cur.IsStart {
		endTime = cur.FinishTime
	}
	out := map[string]any{
		"status":     intervalStatusOK,
		"intervalId": cur.IntervalID,
		"endTime":    endTime,
		"isStart":    cur.IsStart,
	}
	if cur.IntervalID > 0 {
		out["interval"] = e.intervalInfoProto(pid, cur)
	}
	_ = sess.SendJSON(1844, pkt.Head.PacketID, out)
}

// buildDungeonSceneTeam 构造副本响应所需的完整 SceneTeam
// 复用 BuildScenePlayerAt 产出的 SceneCharacter，再补齐等级、星级、时装预设与实际武器配置，保证三个槽位都不会是空对象
//
// buildDungeonSceneTeam builds the full SceneTeam required by dungeon responses
// It reuses SceneCharacter from BuildScenePlayerAt and enriches level, star, outfit, and the actual weapon config so no slot is left empty
func (e *Engine) buildDungeonSceneTeam(pid uint32, team TeamState, pos ScenePos, rot SceneRot) map[string]any {
	if team.Char1 == 0 {
		team.Char1 = DefaultStarterCharID
	}
	roster := e.loadCharacters(pid)
	bag := e.loadEquipBag(pid)
	out := map[string]any{}
	for slot, charID := range map[string]uint32{"char1": team.Char1, "char2": team.Char2, "char3": team.Char3} {
		if charID == 0 {
			continue
		}
		ch, ok := roster[charID]
		if !ok {
			ch = e.defaultCharacterState(charID)
		}
		weaponID, weaponStar := e.sceneWeaponForCharacter(bag, ch)
		sp := BuildScenePlayerAt(pid, "example", charID, weaponID, weaponStar, pos, true, rot, true)
		teamMap, ok := sp["team"].(map[string]any)
		if !ok {
			continue
		}
		character, ok := teamMap["char1"].(map[string]any)
		if !ok {
			continue
		}
		if ch.Level > 0 {
			character["charLv"] = ch.Level
		}
		if ch.Star > 0 {
			character["charStar"] = ch.Star
		}
		character["outfitPreset"] = e.buildSceneOutfitPreset(pid, ch)
		out[slot] = character
	}
	return out
}

// buildDungeonDataProto 按 DungeonData 完整结构构造副本进度快照
// char1/2/3、进入次数、最近进入时间与请求落点均按协议字段填写，缺失的进度项保留零值
//
// buildDungeonDataProto builds a DungeonData snapshot with all descriptor fields
// Team slots, enter counts, last enter time, and requested transform are filled in, while unused progress stays at zero
func (e *Engine) buildDungeonDataProto(did uint32, team TeamState, pos ScenePos, rot SceneRot, enterTimes uint32) map[string]any {
	return map[string]any{
		"dungeonId":     did,
		"enterTimes":    enterTimes,
		"char1":         team.Char1,
		"char2":         team.Char2,
		"char3":         team.Char3,
		"lastEnterTime": time.Now().Unix(),
		"coins":         []uint32{},
		"monsters":      []uint32{},
		"pos":           map[string]any{"x": pos.X, "y": pos.Y, "z": pos.Z},
		"rot":           map[string]any{"x": rot.X, "y": rot.Y, "z": rot.Z},
	}
}

// dungeonTransformFromReq 从 1331/1335 请求中读取定点落点与朝向
// 请求未携带有效坐标时返回零值，由调用方决定是否回退到场景出生点
//
// dungeonTransformFromReq reads fixed-point transform from 1331/1335 requests
// It returns zero values when the request carries no valid transform, leaving the fallback decision to callers
func dungeonTransformFromReq(req map[string]any) (ScenePos, SceneRot) {
	var pos ScenePos
	var rot SceneRot
	if pm, ok := req["Pos"].(map[string]any); ok {
		pos = ScenePos{
			X: int32(readInt64Field(pm, "x")),
			Y: int32(readInt64Field(pm, "y")),
			Z: int32(readInt64Field(pm, "z")),
		}
	}
	if rm, ok := req["Rot"].(map[string]any); ok {
		rot = SceneRot{
			X: int32(readInt64Field(rm, "x")),
			Y: int32(readInt64Field(rm, "y")),
			Z: int32(readInt64Field(rm, "z")),
		}
	}
	return pos, rot
}

// dungeonSpawnPoint 按副本编号取容器场景行的 Born[0]，容器没有该副本时沿用请求携带的落点
// 副本进场不能回退主城坐标，否则玩家会以开放世界坐标出现在副本场景里
//
// dungeonSpawnPoint resolves Born[0] of the container scene row for a dungeon and keeps the requested transform when the container has no such dungeon
// A dungeon must not fall back to the main city coordinates, or the player would appear in the dungeon scene at an open-field position
func (e *Engine) dungeonSpawnPoint(dungeonID uint32, reqPos ScenePos, reqRot SceneRot) (ScenePos, SceneRot) {
	if e != nil && e.tables != nil {
		if born, ok := e.tables.BornPoint(dungeonID); ok {
			return ScenePos{X: born.PosX, Y: born.PosY, Z: born.PosZ}, SceneRot{X: born.RotX, Y: born.RotY, Z: born.RotZ}
		}
	}
	return reqPos, reqRot
}

// dungeonGatherLimits 返回副本响应通用的采集上限列表
// 列表由 Gather.Gather 中配置的工具类型与 Gather.GatherRule 的默认配额生成，不再写死单一采矿锤类型
//
// dungeonGatherLimits returns the shared gather-limit list for dungeon responses
// The list uses tool types configured in Gather.Gather and default quotas from Gather.GatherRule instead of a fixed mining hammer type
func dungeonGatherLimits() []map[string]any {
	tables := defaultGatherTables()
	var rule protoreflect.Message
	if rows, err := tables.LoadSheet("Gather", "GatherRule"); err == nil {
		rule = rows[0]
	}
	return buildGatherLimits(tables, rule)
}

func (e *Engine) handleDungeonView(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	did := readUint32Field(req, "dungeon_id")
	st := e.loadWorldState(pid)
	_ = sess.SendJSON(1334, pkt.Head.PacketID, map[string]any{
		"status":       "StatusCode_OK",
		"dungeon_data": e.buildDungeonDataProto(did, e.loadTeam(pid), ScenePos{}, SceneRot{}, st.DungeonEnterCounts[did]),
	})
}

func (e *Engine) handleDungeonEnter(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	did := readUint32Field(req, "dungeon_id")
	team := e.loadTeam(pid)
	if c := readUint32Field(req, "char1"); c != 0 {
		team.Char1 = c
	}
	if c := readUint32Field(req, "char2"); c != 0 {
		team.Char2 = c
	}
	if c := readUint32Field(req, "char3"); c != 0 {
		team.Char3 = c
	}
	pos, rot := dungeonTransformFromReq(req)
	// 1335 的落点是玩家当前开放世界坐标，副本出生点必须取副本配置，容器缺失时才保留请求落点
	//
	// The 1335 transform is the player's current open-field position, so the dungeon spawn must come from the dungeon configuration and only falls back to the request when the container lacks it
	pos, rot = e.dungeonSpawnPoint(did, pos, rot)
	curScene, curChannel := sess.Location()
	if curScene == 0 {
		curScene = DefaultHubSceneID
	}
	if curChannel == 0 {
		curChannel = 1
	}

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	st.ActiveDungeonID = did
	st.ReturnSceneID = curScene
	st.ReturnChannelID = curChannel
	st.DungeonEnterCounts[did] = st.DungeonEnterCounts[did] + 1
	enterTimes := st.DungeonEnterCounts[did]
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	// 副本采集上限按 Dungeon.SceneID 对应的场景规则下发，配置缺失时由 sceneGatherLimits 回退到内置默认规则
	// Dungeon gather limits follow the scene rule referenced by Dungeon.SceneID, falling back to bundled defaults when config is absent
	sceneID := uint32(0)
	if e.tables != nil {
		if rows, err := e.tables.LoadSheet("Dungeon", "Dungeon"); err == nil {
			if row := rows[int32(did)]; row != nil {
				if v, ok := messageInt32(row, "SceneID"); ok {
					sceneID = uint32(v)
				}
			}
		}
	}
	gatherLimits := e.sceneGatherLimits(sceneID)
	sceneTeam := e.buildDungeonSceneTeam(pid, team, pos, rot)
	_ = sess.SendJSON(1336, pkt.Head.PacketID, map[string]any{
		"status":               "StatusCode_OK",
		"team":                 sceneTeam,
		"dungeon_data":         e.buildDungeonDataProto(did, team, pos, rot, enterTimes),
		"treasureBoxes":        []map[string]any{},
		"gatherLimits":         gatherLimits,
		"currentGatherGroupId": uint32(0),
	})
}

func (e *Engine) handleDungeonExit(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	e.invMu.Lock()
	st := e.loadWorldState(pid)
	retScene := st.ReturnSceneID
	if retScene == 0 {
		retScene = DefaultHubSceneID
	}
	st.ActiveDungeonID = 0
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(1338, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"scene_id": retScene,
	})
	retChannel := st.ReturnChannelID
	if retChannel == 0 {
		retChannel = 1
	}
	e.enterSceneAndBroadcast(sess, retScene, retChannel)
}

func (e *Engine) handleDungeonFinish(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	e.invMu.Lock()
	st := e.loadWorldState(pid)
	did := st.ActiveDungeonID
	// 结算前必须确有进行中的副本，重复结算同一副本实例由 claimOnce 账本拦截
	// 校验与账本登记放在同一临界区，避免并发结算各领一次 101/102
	//
	// Settlement requires an active dungeon instance, and the claimOnce ledger blocks a second settlement of the same instance
	// The check and claim registration share one critical section so concurrent settlements cannot each grant 101/102
	claimKey := "dungeon-finish:" + strconv.FormatUint(uint64(did), 10) + ":" + strconv.FormatUint(uint64(st.DungeonEnterCounts[did]), 10)
	if did == 0 || !claimMarkedLocked(&st, claimKey) {
		e.invMu.Unlock()
		_ = sess.SendJSON(1340, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_BAD_REQ",
		})
		return
	}
	retScene := st.ReturnSceneID
	if retScene == 0 {
		retScene = DefaultHubSceneID
	}
	st.ActiveDungeonID = 0
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	granted := e.grantConfigRewards(pid, e.dungeonConfigRewards(did, "DungeonFinish"))
	_ = sess.SendJSON(1340, pkt.Head.PacketID, map[string]any{
		"status":       "StatusCode_OK",
		"scene_id":     retScene,
		"dungeon_data": e.buildDungeonDataProto(did, e.loadTeam(pid), ScenePos{}, SceneRot{}, st.DungeonEnterCounts[did]),
		"rewards":      granted,
	})
	retChannel := st.ReturnChannelID
	if retChannel == 0 {
		retChannel = 1
	}
	e.enterSceneAndBroadcast(sess, retScene, retChannel)
}

func (e *Engine) handleDungeonSweep(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	did := readUint32Field(req, "dungeon_id")
	// 扫荡只结算玩家当前进行的副本，并按副本实例与进入轮次去重
	// 未进入副本或用伪造副本 ID 请求时不发奖
	//
	// Sweep settles only the dungeon the player is currently in and dedups by instance and enter round
	// Requests without an active dungeon or with a forged dungeon ID grant nothing
	e.invMu.Lock()
	st := e.loadWorldState(pid)
	activeID := st.ActiveDungeonID
	claimKey := "dungeon-sweep:" + strconv.FormatUint(uint64(activeID), 10) + ":" + strconv.FormatUint(uint64(st.DungeonEnterCounts[activeID]), 10)
	if activeID == 0 || (did != 0 && did != activeID) || !claimMarkedLocked(&st, claimKey) {
		e.invMu.Unlock()
		_ = sess.SendJSON(1354, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_BAD_REQ",
		})
		return
	}
	st.ActiveDungeonID = 0
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	granted := e.grantConfigRewards(pid, e.dungeonConfigRewards(activeID, "DungeonSweep"))
	_ = sess.SendJSON(1354, pkt.Head.PacketID, map[string]any{
		"status":  "StatusCode_OK",
		"rewards": granted,
	})
}

func (e *Engine) handleCollectCoin(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	idx := readUint32Field(req, "coinIndex")
	// 副本内掉币按 coinIndex 与副本实例去重，离开副本后不再补领
	// 无有效副本或无有效币实例标识时拒绝，避免循环发包铸币
	//
	// Coin drops are deduped by coinIndex and the active dungeon instance and cannot be claimed after leaving
	// Requests without an active dungeon or a valid coin index are rejected so packet loops cannot mint currency
	e.invMu.Lock()
	st := e.loadWorldState(pid)
	did := st.ActiveDungeonID
	claimKey := "coin:" + strconv.FormatUint(uint64(did), 10) + ":" + strconv.FormatUint(uint64(idx), 10)
	if did == 0 || idx == 0 || !claimMarkedLocked(&st, claimKey) {
		e.invMu.Unlock()
		_ = sess.SendJSON(1342, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_BAD_REQ",
		})
		return
	}
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	log.Printf("[game] dungeon coin %d has no configured reward field", idx)
	_ = sess.SendJSON(1342, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"coinIndex": idx,
		"rewards":   []map[string]any{},
	})
}

func (e *Engine) handleCollectMoon(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	mid := readUint32Field(req, "moonId")

	if mid == 0 {
		_ = sess.SendJSON(2576, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_BAD_REQ",
		})
		return
	}

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	if st.CollectedMoons[mid] {
		e.invMu.Unlock()
		_ = sess.SendJSON(2576, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_REPEAT_GET_REWARD",
		})
		return
	}
	// 月亮编号需在 MoonStone.StoneUnlockData 有奖励行，或命中雪花球场景已配置的月影点；其余编号不落库也不发奖
	// A moon must either have a MoonStone.StoneUnlockData reward row or be a configured snow-globe moon spot, otherwise it neither persists nor grants
	rewards := e.moonConfigReward(mid)
	if len(rewards) == 0 {
		e.invMu.Unlock()
		_ = sess.SendJSON(2576, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_CFG_NOT_FOUND",
		})
		return
	}
	st.CollectedMoons[mid] = true
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	granted := e.grantConfigRewards(pid, rewards)
	_ = sess.SendJSON(2576, pkt.Head.PacketID, map[string]any{
		"status":  "StatusCode_OK",
		"moonId":  mid,
		"rewards": granted,
	})
}

func (e *Engine) handleGetCollectMoonInfo(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	scID := readUint32Field(req, "sceneId")
	st := e.loadWorldState(pid)
	ids := make([]uint32, 0, len(st.CollectedMoons))
	for id := range st.CollectedMoons {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	_ = sess.SendJSON(2578, pkt.Head.PacketID, map[string]any{
		"status":           "StatusCode_OK",
		"sceneId":          scID,
		"collectedMoonIds": ids,
	})
}

func (e *Engine) handleBlessTree(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	defID := readUint32Field(req, "defId")

	// 2585 只从主表与子表取真实根节点，配置缺失时下发空列表并记录日志
	//
	// 2585 only reads real root nodes from the main and info sheets, logging and sending an empty list when config is missing
	nodes := []uint32(nil)
	if e.tables == nil {
		log.Printf("[game] bless tree tables unavailable, list %d skipped", defID)
	} else if def, ok := e.tables.BlessTrees[defID]; !ok {
		log.Printf("[game] bless tree %d has no main sheet config, list skipped", defID)
	} else if len(def.RootBoxIDs) == 0 {
		log.Printf("[game] bless tree %d has no configured root node, list skipped", defID)
	} else {
		nodes = append(nodes, def.RootBoxIDs...)
		sort.Slice(nodes, func(i, j int) bool { return nodes[i] < nodes[j] })
	}

	e.invMu.Lock()
	st := e.loadWorldState(pid)
	if len(nodes) > 0 {
		merged := append([]uint32(nil), st.BlessTreeNodes[defID]...)
		known := make(map[uint32]bool, len(merged))
		for _, boxID := range merged {
			known[boxID] = true
		}
		changed := false
		for _, root := range nodes {
			if !known[root] {
				merged = append(merged, root)
				known[root] = true
				changed = true
			}
		}
		sort.Slice(merged, func(i, j int) bool { return merged[i] < merged[j] })
		st.BlessTreeNodes[defID] = merged
		nodes = merged
		if changed {
			e.saveWorldState(pid, st)
		}
	}
	e.invMu.Unlock()

	_ = sess.SendJSON(2586, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"defId":  defID,
		"tress": map[string]any{
			"treeIds": nodes,
		},
	})
}

func (e *Engine) handleBlessTreeUnlock(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	defID := readUint32Field(req, "defId")
	treeID := readUint32Field(req, "treeId")

	// 查不到主表或节点配置时直接拒绝，不再用硬编码奖励兜底
	//
	// Reject requests without a main sheet or node config instead of falling back to hardcoded rewards
	def, node, ok := blessTreeUnlockNode(e.tables, defID, treeID)
	if !ok {
		_ = sess.SendJSON(2588, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_BAD_REQ",
			"defId":  defID,
			"treeId": treeID,
		})
		return
	}

	// 存在性检查、扣费、节点写入与领奖账本必须在同一 invMu 临界区内完成
	// 扣费使用 consumeItemLocked，避免 ConsumeItem 自锁 invMu 造成死锁
	// 时间窗校验在扣费之前，过期或未开始的树不会消耗祈愿石
	// 并发的两次 2587 只有一次能通过账本与节点检查，另一次按已存在或余额不足拒绝
	//
	// Existence check, deduction, node write, and the claim ledger must share one invMu critical section
	// Deduction uses consumeItemLocked to avoid the deadlock from ConsumeItem acquiring invMu again
	// The time window check runs before deduction so expired or future trees never spend blessing stones
	// Of two concurrent 2587 requests only one passes the ledger and node checks; the other is rejected as existing or short on balance
	e.invMu.Lock()
	st := e.loadWorldState(pid)
	nodes := st.BlessTreeNodes[defID]
	alreadyClaimed := !claimMarkedLocked(&st, "bless-tree:"+strconv.FormatUint(uint64(defID), 10)+":"+strconv.FormatUint(uint64(treeID), 10))
	exists := treeID == 0 || alreadyClaimed
	for _, id := range nodes {
		if id == treeID {
			exists = true
			break
		}
	}
	if exists {
		e.invMu.Unlock()
		_ = sess.SendJSON(2588, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_PLAYER_BLESS_TREE_EXIST",
			"defId":  defID,
			"treeId": treeID,
		})
		return
	}
	if int64(e.loadInventory(pid)[node.CostItemID]) < int64(node.CostCount) {
		e.invMu.Unlock()
		_ = sess.SendJSON(2588, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_ITEM_NOT_ENOUGH",
			"defId":  defID,
			"treeId": treeID,
		})
		return
	}
	if !blessTreeOpen(def, time.Now()) {
		e.invMu.Unlock()
		_ = sess.SendJSON(2588, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_BAD_REQ",
			"defId":  defID,
			"treeId": treeID,
		})
		return
	}
	if !e.consumeItemLocked(pid, node.CostItemID, int64(node.CostCount)) {
		e.invMu.Unlock()
		_ = sess.SendJSON(2588, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_ITEM_NOT_ENOUGH",
			"defId":  defID,
			"treeId": treeID,
		})
		return
	}
	st.BlessTreeNodes[defID] = append(st.BlessTreeNodes[defID], treeID)
	e.saveWorldState(pid, st)
	e.invMu.Unlock()

	_, _, _ = e.GrantItem(pid, node.RewardItemID, int64(node.RewardItemCount))
	rewards := []map[string]any{e.buildSinglePackItem(node.RewardItemID, int64(node.RewardItemCount))}

	_ = sess.SendJSON(2588, pkt.Head.PacketID, map[string]any{
		"status":  "StatusCode_OK",
		"defId":   defID,
		"treeId":  treeID,
		"rewards": rewards,
	})
}

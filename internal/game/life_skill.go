// 本文件实现生活技能域 1365–1398 的完整服务端逻辑，覆盖图鉴、信息、制作、成就、升级、技能与钓鱼
// 玩家生活状态以 JSON 存入统一存储接口的 player_kv（namespace="life"），全部回包字段取自协议描述集
//
// This file implements the full life skill domain 1365–1398 covering pictorial books, info, crafting, achievements, upgrades, skills, and fishing
// Player life state is persisted as JSON in player_kv (namespace="life") through the unified store, and every response field follows the descriptor set
package game

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"sync"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const (
	lifeStateNamespace = "life"
	lifeStateStoreKey  = "state_json"
)

// 生活技能状态码字符串取自协议描述集，覆盖熟练度不足、等级上限与配置缺失分支
// Life skill status strings come from the descriptor set and cover insufficient proficiency, level caps, and missing config
const (
	lifeOK             = "StatusCode_OK"
	lifeFail           = "StatusCode_FAIL"
	lifeBadReq         = "StatusCode_BAD_REQ"
	lifeCfgNotFound    = "StatusCode_CFG_NOT_FOUND"
	lifeItemNotEnough  = "StatusCode_ITEM_NOT_ENOUGH"
	lifeSkillNotExist  = "StatusCode_PlayerLifeSkillNotExist"
	lifeLevelNotEnough = "StatusCode_LifeLvNotEnough"
	lifeProficiencyLow = "StatusCode_ProficiencyNotEnough"
	lifeSkillMaxLv     = "StatusCode_LifeSkillMaxLv"
	lifeMaxLv          = "StatusCode_LifeMaxLv"
	lifeAlreadyGot     = "StatusCode_AlreadyGotReward"
	lifeSysErr         = "StatusCode_SYS_ERR"
)

// 默认熟练度增益在配方表未配置 ProficiencyGain 时使用，保证制作后进度可见
// The default proficiency gain applies when a recipe has no configured ProficiencyGain so crafting progress stays visible
const defaultProficiencyGain uint32 = 200

// 图鉴成就以 BookCounts 为权威进度，等级成就以 LevelAchieveCounts 为权威进度，AchieveProgress 仅保留用于兼容既有存档
// BookCounts is authoritative for pictorial-book achievements, LevelAchieveCounts for level achievements, and AchieveProgress remains only for saved-state compatibility
type LifePlayerState struct {
	Skills             map[string]map[uint32]uint32 `json:"skills"`
	Proficiencies      map[string]uint32            `json:"proficiencies"`
	Levels             map[string]uint32            `json:"levels"`
	BookCounts         map[string]uint32            `json:"book_counts"`
	LevelAchieveCounts map[uint32]uint32            `json:"level_achieve_counts"`
	AchieveProgress    map[uint32]uint32            `json:"achieve_progress"`
	RewardedAchieves   map[uint32]bool              `json:"rewarded_achieves"`
}

func lifeKey(lifeType int32) string {
	return strconv.FormatInt(int64(lifeType), 10)
}

func lifeKeyU32(v uint32) string {
	return strconv.FormatUint(uint64(v), 10)
}

func lifeBookKey(lifeType int32, recipeID uint32) string {
	return lifeKey(lifeType) + ":" + lifeKeyU32(recipeID)
}

func lifeTypeEnumName(lifeType int32) string {
	switch lifeType {
	case gamedata.LifeTypeCooking:
		return "LIFE_TYPE_Cooking"
	case gamedata.LifeTypeFishing:
		return "LIFE_TYPE_Fishing"
	case gamedata.LifeTypeMaking:
		return "LIFE_TYPE_Making"
	case gamedata.LifeTypeHandicraft:
		return "LIFE_TYPE_Handicraft"
	case gamedata.LifeTypeSewing:
		return "LIFE_TYPE_Sewing"
	case gamedata.LifeTypeGathering:
		return "LIFE_TYPE_Gathering"
	default:
		return "LIFE_TYPE_NONE"
	}
}

func readLifeType(v any) int32 {
	switch x := v.(type) {
	case string:
		switch x {
		case "LIFE_TYPE_Cooking":
			return gamedata.LifeTypeCooking
		case "LIFE_TYPE_Fishing":
			return gamedata.LifeTypeFishing
		case "LIFE_TYPE_Making":
			return gamedata.LifeTypeMaking
		case "LIFE_TYPE_Handicraft":
			return gamedata.LifeTypeHandicraft
		case "LIFE_TYPE_Sewing":
			return gamedata.LifeTypeSewing
		case "LIFE_TYPE_Gathering":
			return gamedata.LifeTypeGathering
		default:
			return 0
		}
	case float64:
		return int32(x)
	case int:
		return int32(x)
	default:
		return 0
	}
}

func newLifePlayerState() LifePlayerState {
	return LifePlayerState{
		Skills:             make(map[string]map[uint32]uint32),
		Proficiencies:      make(map[string]uint32),
		Levels:             make(map[string]uint32),
		BookCounts:         make(map[string]uint32),
		LevelAchieveCounts: make(map[uint32]uint32),
		AchieveProgress:    make(map[uint32]uint32),
		RewardedAchieves:   make(map[uint32]bool),
	}
}

func (e *Engine) loadLifeState(pid uint32) LifePlayerState {
	st := newLifePlayerState()
	if e == nil || e.store == nil || pid == 0 {
		return st
	}
	raw, err := e.store.GetArchiveKV(context.Background(), pid, lifeStateNamespace, lifeStateStoreKey)
	if err != nil || raw == "" {
		return st
	}
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return newLifePlayerState()
	}
	if st.Skills == nil {
		st.Skills = make(map[string]map[uint32]uint32)
	}
	if st.Proficiencies == nil {
		st.Proficiencies = make(map[string]uint32)
	}
	if st.Levels == nil {
		st.Levels = make(map[string]uint32)
	}
	if st.BookCounts == nil {
		st.BookCounts = make(map[string]uint32)
	}
	// 旧存档没有 level_achieve_counts 字段，这里补空表，既有图鉴与领奖进度保持原值
	//
	// Older saves have no level_achieve_counts field, so an empty map is added while existing book and claim progress keeps its values
	if st.LevelAchieveCounts == nil {
		st.LevelAchieveCounts = make(map[uint32]uint32)
	}
	if st.AchieveProgress == nil {
		st.AchieveProgress = make(map[uint32]uint32)
	}
	if st.RewardedAchieves == nil {
		st.RewardedAchieves = make(map[uint32]bool)
	}
	return st
}

func (e *Engine) saveLifeState(pid uint32, st LifePlayerState) error {
	if e == nil || e.store == nil || pid == 0 {
		return errors.New("life state storage is unavailable")
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return e.store.SetArchiveKV(context.Background(), pid, lifeStateNamespace, lifeStateStoreKey, string(raw))
}

// 同步旧成就进度字段，读取与领奖仍只使用 BookCounts 派生值
// Synchronizes the legacy field while reads and claims continue to use values derived from BookCounts
func (st *LifePlayerState) updateLifeAchieveProgress(lifeType int32, recipeID uint32) {
	if st == nil {
		return
	}
	if st.BookCounts == nil {
		st.BookCounts = make(map[string]uint32)
	}
	if st.Proficiencies == nil {
		st.Proficiencies = make(map[string]uint32)
	}
	if st.AchieveProgress == nil {
		st.AchieveProgress = make(map[uint32]uint32)
	}
	st.BookCounts[lifeBookKey(lifeType, recipeID)]++
}

func (e *Engine) lifeLevel(pid uint32, st LifePlayerState, lifeType int32) uint32 {
	lv := st.Levels[lifeKey(lifeType)]
	if lv == 0 {
		return 1
	}
	return lv
}

func (e *Engine) ensureLifeSkills(st *LifePlayerState, lifeType int32) bool {
	key := lifeKey(lifeType)
	if st.Skills[key] == nil {
		st.Skills[key] = make(map[uint32]uint32)
	}
	changed := false
	spells := []*gamedata.LifeSpellDef(nil)
	if e != nil && e.tables != nil {
		spells = e.tables.LifeSpellsByType(lifeType)
	}
	for _, def := range spells {
		if def == nil || def.ID == 0 {
			continue
		}
		if _, ok := st.Skills[key][def.ID]; ok {
			continue
		}
		lv := uint32(1)
		if len(def.Levels) > 0 {
			lv = def.Levels[0].Level
			if lv == 0 {
				lv = 1
			}
		}
		st.Skills[key][def.ID] = lv
		changed = true
	}
	return changed
}

func (e *Engine) lifeBaseInfoProto(pid uint32, st LifePlayerState, lifeType int32) map[string]any {
	return map[string]any{
		"lifeType":         lifeTypeEnumName(lifeType),
		"proficiencyValue": st.Proficiencies[lifeKey(lifeType)],
		"level":            e.lifeLevel(pid, st, lifeType),
	}
}

// lifeSkillInfo 按技能 ID 升序输出，避免 Map 顺序抖动
// lifeSkillInfo is sorted by skill ID to avoid map order jitter
func (e *Engine) lifeSkillProto(st LifePlayerState, lifeType int32) map[string]any {
	e.ensureLifeSkills(&st, lifeType)
	byID := st.Skills[lifeKey(lifeType)]
	ids := make([]uint32, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	sortUint32(ids)
	infos := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		infos = append(infos, map[string]any{
			"skillId": id, "lv": byID[id], "startStudyTime": int64(0),
		})
	}
	return map[string]any{
		"lifeType": lifeTypeEnumName(lifeType), "lifeSkillInfo": infos,
	}
}

type lifeAchieveLink struct {
	recipeID  uint32
	rewardID  uint32
	condition gamedata.AchieveCond
}

// 生活等级成就用到的 EAchieveCondition 条件类型只用于按条件类型分派
// 成就 ID 与目标次数按 Achieve 配置表取值
//
// EAchieveCondition values used by life level achievements only dispatch by condition type
// Achievement IDs and target counts are read from the Achieve table
const (
	lifeCondCookingDish     uint32 = 20
	lifeCondCookingTool     uint32 = 21
	lifeCondCookingSuccess  uint32 = 22
	lifeCondCookingFail     uint32 = 23
	lifeCondCookingSkill    uint32 = 24
	lifeCondEatFood         uint32 = 75
	lifeCondFishingSuccess  uint32 = 26
	lifeCondFishingFail     uint32 = 27
	lifeCondFishingDish     uint32 = 28
	lifeCondFishingSkill    uint32 = 29
	lifeCondFishingWhere    uint32 = 30
	lifeCondFishingSize     uint32 = 31
	lifeCondHandicraftOK    uint32 = 46
	lifeCondMakeOK          uint32 = 47
	lifeCondSpinOK          uint32 = 48
	lifeCondHandicraftTry   uint32 = 49
	lifeCondMakeTry         uint32 = 50
	lifeCondSpinTry         uint32 = 51
	lifeCondHandicraftSkill uint32 = 52
	lifeCondMakeSkill       uint32 = 53
	lifeCondSpinSkill       uint32 = 54
	lifeCondHandicraftDish  uint32 = 55
	lifeCondMakeDish        uint32 = 56
	lifeCondSpinDish        uint32 = 57
	lifeCondGatherToolFirst uint32 = 61
	lifeCondGatherToolLast  uint32 = 66
	lifeCondGatherGainFirst uint32 = 67
	lifeCondGatherGainLast  uint32 = 72
)

// recipeID 与 outputID 同时参与匹配，因为不同职业的等级条件参数分别指向配方行 ID 或产出道具 ID
//
// Both recipeID and outputID take part in matching because level-condition params point at recipe row IDs or output item IDs depending on the profession
type lifeAchieveEvent struct {
	lifeType  int32
	success   bool
	recipeID  uint32
	outputID  uint32
	cookTool  uint32
	pondID    uint32
	fishSize  uint32
	usedSkill bool
	gainItems []uint32
}

type lifeAchieveDelta struct {
	AchieveID uint32
	Count     uint32
}

func lifeParam(cond gamedata.AchieveCond, i int) uint32 {
	if i < 0 || i >= len(cond.Params) {
		return 0
	}
	return cond.Params[i]
}

func lifeContainsU32(list []uint32, want uint32) bool {
	if want == 0 {
		return false
	}
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// 道具类条件同时接受配方行 ID 与产出道具 ID，配置成任一种都能命中
//
// Item conditions accept both the recipe row ID and the output item ID so either configuration resolves
func lifeCondMatch(cond gamedata.AchieveCond, evt lifeAchieveEvent) bool {
	first := lifeParam(cond, 0)
	itemHit := func() bool {
		return first != 0 && (first == evt.recipeID || first == evt.outputID)
	}
	// 采集类条件是按区间定义的连续类型，先用区间判断，再进入按类型的精确分派
	//
	// Gather conditions are contiguous ranges of condition types, so the ranges are checked before the exact per-type dispatch
	if cond.CondType >= lifeCondGatherToolFirst && cond.CondType <= lifeCondGatherToolLast {
		// 采集请求不带工具类型，工具类条件保持 0 进度
		//
		// Gather requests carry no tool type, so tool conditions stay at zero progress
		return false
	}
	if cond.CondType >= lifeCondGatherGainFirst && cond.CondType <= lifeCondGatherGainLast {
		return evt.lifeType == gamedata.LifeTypeGathering && lifeContainsU32(evt.gainItems, first)
	}
	switch cond.CondType {
	case lifeCondCookingDish:
		return evt.lifeType == gamedata.LifeTypeCooking && itemHit()
	case lifeCondCookingTool:
		return evt.lifeType == gamedata.LifeTypeCooking && first != 0 && first == evt.cookTool
	case lifeCondCookingSuccess:
		return evt.lifeType == gamedata.LifeTypeCooking && evt.success
	case lifeCondCookingFail:
		return evt.lifeType == gamedata.LifeTypeCooking && !evt.success
	case lifeCondCookingSkill:
		return evt.lifeType == gamedata.LifeTypeCooking && evt.usedSkill
	case lifeCondEatFood:
		// 生活域没有进食请求，该条件保持 0 进度
		//
		// The life domain has no eating request, so this condition stays at zero progress
		return false
	case lifeCondFishingSuccess:
		return evt.lifeType == gamedata.LifeTypeFishing && evt.success
	case lifeCondFishingFail:
		return evt.lifeType == gamedata.LifeTypeFishing && !evt.success
	case lifeCondFishingDish:
		return evt.lifeType == gamedata.LifeTypeFishing && itemHit()
	case lifeCondFishingSkill:
		return evt.lifeType == gamedata.LifeTypeFishing && evt.usedSkill
	case lifeCondFishingWhere:
		return evt.lifeType == gamedata.LifeTypeFishing && first != 0 && first == evt.pondID
	case lifeCondFishingSize:
		// 参数为空时按任意尺寸类型计次，配置了参数时只认匹配的尺寸类型
		//
		// Without a param any size type counts, while a configured param only matches that size type
		return evt.lifeType == gamedata.LifeTypeFishing && (first == 0 || first == evt.fishSize)
	case lifeCondHandicraftOK:
		return evt.lifeType == gamedata.LifeTypeHandicraft && evt.success
	case lifeCondMakeOK:
		return evt.lifeType == gamedata.LifeTypeMaking && evt.success
	case lifeCondSpinOK:
		return evt.lifeType == gamedata.LifeTypeSewing && evt.success
	case lifeCondHandicraftTry:
		return evt.lifeType == gamedata.LifeTypeHandicraft
	case lifeCondMakeTry:
		return evt.lifeType == gamedata.LifeTypeMaking
	case lifeCondSpinTry:
		return evt.lifeType == gamedata.LifeTypeSewing
	case lifeCondHandicraftSkill:
		return evt.lifeType == gamedata.LifeTypeHandicraft && evt.usedSkill
	case lifeCondMakeSkill:
		return evt.lifeType == gamedata.LifeTypeMaking && evt.usedSkill
	case lifeCondSpinSkill:
		return evt.lifeType == gamedata.LifeTypeSewing && evt.usedSkill
	case lifeCondHandicraftDish:
		return evt.lifeType == gamedata.LifeTypeHandicraft && itemHit()
	case lifeCondMakeDish:
		return evt.lifeType == gamedata.LifeTypeMaking && itemHit()
	case lifeCondSpinDish:
		return evt.lifeType == gamedata.LifeTypeSewing && itemHit()
	default:
		return false
	}
}

// 成就 ID 直接取 CookFoodQuestRewards 等生活表的 AchieveConditionID，条件参数继续对应该配方 ID
// Achievement IDs come directly from life reward fields such as CookFoodQuestRewards, whose condition parameters still identify recipe IDs
func (e *Engine) lifeAchieveLinks(lifeType int32) map[uint32]lifeAchieveLink {
	links := make(map[uint32]lifeAchieveLink)
	if e == nil || e.tables == nil {
		return links
	}
	for _, def := range e.tables.LifeRecipesByType(lifeType) {
		if def == nil || def.LifeType != lifeType {
			continue
		}
		for _, reward := range def.QuestRewards {
			achieveID := reward.AchieveConditionID
			if achieveID == 0 {
				continue
			}
			condition, ok := e.tables.Achieves[achieveID]
			if !ok {
				log.Printf("[game] life achievement config missing: lifeType=%d recipe=%d achieve=%d", lifeType, def.ID, achieveID)
				continue
			}
			if _, exists := links[achieveID]; exists {
				continue
			}
			links[achieveID] = lifeAchieveLink{recipeID: def.ID, rewardID: reward.RewardID, condition: condition}
		}
	}
	return links
}

func (e *Engine) lifeRewardedAchieveIDs(st LifePlayerState, lifeType int32) []uint32 {
	links := e.lifeAchieveLinks(lifeType)
	rewarded := make([]uint32, 0, len(st.RewardedAchieves))
	for id, got := range st.RewardedAchieves {
		if !got {
			continue
		}
		if _, ok := links[id]; ok {
			rewarded = append(rewarded, id)
		}
	}
	sortUint32(rewarded)
	return rewarded
}

// 图鉴成就取自 BookCounts 与领奖账本，等级成就取自各等级表的条件列表且未开始的条件回填 0，客户端据此渲染 0/CompleteLimit
//
// Pictorial-book entries come from BookCounts and the claim ledger, while level entries come from the level tables' condition lists with untouched ones reported as 0 so the client can render 0/CompleteLimit
func (e *Engine) lifeAchieveProto(st LifePlayerState, lifeType int32) map[string]any {
	counts := make(map[uint32]uint32)
	links := e.lifeAchieveLinks(lifeType)
	for id, link := range links {
		count := st.BookCounts[lifeBookKey(lifeType, link.recipeID)]
		if count == 0 && !st.RewardedAchieves[id] {
			continue
		}
		counts[id] = count
	}
	if e != nil && e.tables != nil {
		for _, def := range e.tables.LifeLevelDefs(lifeType) {
			for _, quest := range def.Quests {
				id := quest.AchieveConditionID
				if id == 0 {
					continue
				}
				if _, exists := counts[id]; exists {
					continue
				}
				counts[id] = st.LevelAchieveCounts[id]
			}
		}
	}
	ids := make([]uint32, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	sortUint32(ids)
	achieves := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		achieves = append(achieves, map[string]any{
			"achieveId": id, "count": uint64(counts[id]),
		})
	}
	return map[string]any{
		"lifeType":                 lifeTypeEnumName(lifeType),
		"lifeAchieve":              achieves,
		"rewardedLifeAchieveIdLst": e.lifeRewardedAchieveIDs(st, lifeType),
	}
}

// 按成就 ID 升序排列并去掉重复 ID，保持重复推送的字段顺序稳定
// Sorts by achievement ID ascending and drops duplicate IDs so repeated pushes keep a stable field order
func sortLifeAchieveDeltas(deltas []lifeAchieveDelta) []lifeAchieveDelta {
	if len(deltas) == 0 {
		return nil
	}
	out := make([]lifeAchieveDelta, 0, len(deltas))
	seen := make(map[uint32]bool, len(deltas))
	for _, d := range deltas {
		if d.AchieveID == 0 || seen[d.AchieveID] {
			continue
		}
		seen[d.AchieveID] = true
		out = append(out, d)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j-1].AchieveID > out[j].AchieveID; j-- {
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out
}

// 只有 oldCount < CountParam 且 newCount > oldCount 时才返回，达标后的档位不再进入增量列表，客户端因此不会重复弹完成提示
//
// An entry is returned only while oldCount < CountParam and newCount > oldCount, so a tier that already reached the target does not re-enter the delta list and the client cannot replay its completion toast
func (e *Engine) lifeBookAchieveDelta(st LifePlayerState, lifeType int32, recipeID uint32, oldCount, newCount uint32) []lifeAchieveDelta {
	if newCount <= oldCount {
		return nil
	}
	links := e.lifeAchieveLinks(lifeType)
	deltas := make([]lifeAchieveDelta, 0, len(links))
	for id, link := range links {
		if link.recipeID != recipeID || id == 0 {
			continue
		}
		if oldCount >= link.condition.CountParam {
			continue
		}
		deltas = append(deltas, lifeAchieveDelta{AchieveID: id, Count: newCount})
	}
	return sortLifeAchieveDeltas(deltas)
}

// 只遍历已解锁等级（1 级到当前等级）的条件，进度封顶于 CompleteLimit；已满额的条件不再累加也不再进入增量列表
// 条件达到 CompleteLimit 的那一刻按配置的 Proficiency 增加一次熟练度，与配方 ProficiencyGain 分开计算，避免每次操作重复累加
//
// It walks the conditions of unlocked levels (level 1 through the current level) and caps progress at CompleteLimit, so a full condition neither accumulates nor re-enters the delta list
// The moment a condition reaches CompleteLimit its configured Proficiency is granted once, separate from the recipe ProficiencyGain, so it does not accumulate per operation
func (e *Engine) advanceLifeLevelAchieves(st *LifePlayerState, evt lifeAchieveEvent) []lifeAchieveDelta {
	if e == nil || e.tables == nil || st == nil || evt.lifeType <= 0 {
		return nil
	}
	if st.LevelAchieveCounts == nil {
		st.LevelAchieveCounts = make(map[uint32]uint32)
	}
	level := st.Levels[lifeKey(evt.lifeType)]
	if level == 0 {
		level = 1
	}
	deltas := make([]lifeAchieveDelta, 0, 4)
	seen := make(map[uint32]bool)
	for _, def := range e.tables.LifeLevelDefsUpTo(evt.lifeType, level) {
		for _, quest := range def.Quests {
			id := quest.AchieveConditionID
			if id == 0 || seen[id] {
				continue
			}
			seen[id] = true
			cond, ok := e.tables.Achieves[id]
			if !ok {
				continue
			}
			if !lifeCondMatch(cond, evt) {
				continue
			}
			limit := quest.CompleteLimit
			if limit == 0 {
				limit = cond.CountParam
			}
			if limit == 0 {
				continue
			}
			old := st.LevelAchieveCounts[id]
			if old >= limit {
				continue
			}
			next := old + 1
			if next > limit {
				next = limit
			}
			st.LevelAchieveCounts[id] = next
			deltas = append(deltas, lifeAchieveDelta{AchieveID: id, Count: next})
			if next >= limit && quest.Proficiency > 0 {
				if st.Proficiencies == nil {
					st.Proficiencies = make(map[string]uint32)
				}
				st.Proficiencies[lifeKey(evt.lifeType)] += quest.Proficiency
			}
		}
	}
	return sortLifeAchieveDeltas(deltas)
}

func sortUint32(ids []uint32) {
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j-1] > ids[j]; j-- {
			ids[j-1], ids[j] = ids[j], ids[j-1]
		}
	}
}

// 余额从统一存储接口的背包 KV 读取，与 ConsumeItem 使用的键和 JSON 结构一致
// The balance is read from the same inventory KV key and JSON shape that ConsumeItem uses through the unified store
func (e *Engine) lifeItemBalance(pid uint32, itemID uint32) int64 {
	if e == nil || e.store == nil || pid == 0 || itemID == 0 {
		return 0
	}
	raw, err := e.store.GetArchiveKV(context.Background(), pid, inventoryNamespace, inventoryKey)
	if err != nil || raw == "" {
		return 0
	}
	var counts map[string]int64
	if err := json.Unmarshal([]byte(raw), &counts); err != nil {
		return 0
	}
	return counts[strconv.FormatUint(uint64(itemID), 10)]
}

// Deltas 只包含本次发生有效变化的条目，为空时 HandleLifeCraft 不再发 1378
//
// Deltas only holds entries that actually changed, and an empty list makes HandleLifeCraft skip the 1378 push entirely
type lifeCraftResult struct {
	ItemID uint32
	OK     bool
	Status string
	Deltas []lifeAchieveDelta
}

func lifeEventForRecipe(lifeType int32, def *gamedata.LifeRecipeDef, success bool) lifeAchieveEvent {
	evt := lifeAchieveEvent{lifeType: lifeType, success: success}
	if def != nil {
		evt.recipeID = def.ID
		evt.outputID = def.OutputItemID
		evt.cookTool = def.CookToolType
		evt.fishSize = def.FishSizeType
	}
	return evt
}

// 该分支不扣材料、不产出道具也不改图鉴计数，只有匹配的条件会累计，进度变化在返回前写入存档
//
// This branch consumes nothing, grants no item and leaves book counts untouched, so only matching conditions accumulate and the change is saved before returning
func (e *Engine) failLifeCraft(pid uint32, st *LifePlayerState, lifeType int32, def *gamedata.LifeRecipeDef) lifeCraftResult {
	deltas := e.advanceLifeLevelAchieves(st, lifeEventForRecipe(lifeType, def, false))
	if len(deltas) == 0 {
		return lifeCraftResult{Status: lifeItemNotEnough}
	}
	if err := e.saveLifeState(pid, *st); err != nil {
		log.Printf("[game] save life craft failure progress failed: pid=%d lifeType=%d recipe=%d err=%v", pid, lifeType, def.ID, err)
		return lifeCraftResult{Status: lifeSysErr}
	}
	return lifeCraftResult{Status: lifeItemNotEnough, Deltas: deltas}
}

// 图鉴进度由 BookCounts 的配方累计次数派生，等级成就进度记在 LevelAchieveCounts，旧 AchieveProgress 字段仅同步保留用于兼容既有存档
//
// Book progress derives from cumulative BookCounts, level progress is stored in LevelAchieveCounts, and the legacy AchieveProgress field is updated only for saved-state compatibility
func (e *Engine) craftLifeRecipe(pid uint32, st *LifePlayerState, lifeType int32, recipeID uint32) lifeCraftResult {
	def, ok := e.tables.LifeRecipe(lifeType, recipeID)
	if !ok || def == nil {
		return lifeCraftResult{Status: lifeCfgNotFound}
	}
	if level := e.lifeLevel(pid, *st, lifeType); level < def.UnlockLevel {
		return lifeCraftResult{Status: lifeLevelNotEnough}
	}
	// 制作前先按道具汇总材料需求，确认背包余额足够覆盖全部材料后再逐一扣除
	// 任一材料不足时直接返回，使失败分支不会扣除任何前序材料
	// Before crafting, aggregate material needs by item and confirm the inventory covers every material, then deduct each item
	// When any material is short, return immediately so the failure branch does not deduct earlier materials
	needed := make(map[uint32]int64)
	for _, mat := range def.Materials {
		if mat.ItemID == 0 || mat.Count == 0 {
			continue
		}
		needed[mat.ItemID] += int64(mat.Count)
	}
	for itemID, count := range needed {
		if e.lifeItemBalance(pid, itemID) < count {
			return e.failLifeCraft(pid, st, lifeType, def)
		}
	}
	for itemID, count := range needed {
		if ok, err := e.ConsumeItem(pid, itemID, count); !ok || err != nil {
			return e.failLifeCraft(pid, st, lifeType, def)
		}
	}
	outItemID := def.OutputItemID
	if outItemID == 0 {
		outItemID = recipeID
	}
	if _, _, err := e.GrantItem(pid, outItemID, 1); err != nil {
		return lifeCraftResult{Status: lifeSysErr}
	}

	key := lifeKey(lifeType)
	bookKey := lifeBookKey(lifeType, recipeID)
	oldCount := st.BookCounts[bookKey]
	st.updateLifeAchieveProgress(lifeType, recipeID)
	newCount := oldCount + 1
	gain := def.ProficiencyGain
	if gain == 0 {
		gain = defaultProficiencyGain
	}
	st.Proficiencies[key] += gain
	for _, reward := range def.QuestRewards {
		if reward.AchieveConditionID != 0 {
			st.AchieveProgress[reward.AchieveConditionID] = st.BookCounts[lifeBookKey(lifeType, recipeID)]
		}
	}
	evt := lifeEventForRecipe(lifeType, def, true)
	evt.outputID = outItemID
	deltas := e.lifeBookAchieveDelta(*st, lifeType, recipeID, oldCount, newCount)
	deltas = append(deltas, e.advanceLifeLevelAchieves(st, evt)...)
	deltas = sortLifeAchieveDeltas(deltas)
	if err := e.saveLifeState(pid, *st); err != nil {
		log.Printf("[game] save life craft failed: pid=%d lifeType=%d recipe=%d err=%v", pid, lifeType, recipeID, err)
		return lifeCraftResult{Status: lifeSysErr}
	}
	return lifeCraftResult{ItemID: outItemID, OK: true, Status: lifeOK, Deltas: deltas}
}

func (e *Engine) pushLifeProficiency(sess *netx.Session, lifeType int32, proficiency uint32) {
	_ = sess.SendJSON(1368, 0, map[string]any{
		"status": lifeOK,
		"lifeProficiency": map[string]any{
			"lifeType": lifeTypeEnumName(lifeType), "proficiencyValue": proficiency,
		},
	})
}

// 全量重发会让客户端对已达标的图鉴档位重复弹完成提示，因此这里严格按增量列表构造 lifeAchieve
//
// A full-list resend makes the client replay its completion toast for tiers already at target, so lifeAchieve is built strictly from the delta list
func (e *Engine) pushLifeAchieves(sess *netx.Session, st LifePlayerState, lifeType int32, deltas []lifeAchieveDelta) {
	deltas = sortLifeAchieveDeltas(deltas)
	if len(deltas) == 0 {
		return
	}
	achieves := make([]map[string]any, 0, len(deltas))
	for _, d := range deltas {
		achieves = append(achieves, map[string]any{
			"achieveId": d.AchieveID, "count": uint64(d.Count),
		})
	}
	_ = sess.SendJSON(1378, 0, map[string]any{
		"status": lifeOK, "lifeAchieves": []any{map[string]any{
			"lifeType":                 lifeTypeEnumName(lifeType),
			"lifeAchieve":              achieves,
			"rewardedLifeAchieveIdLst": e.lifeRewardedAchieveIDs(st, lifeType),
		}},
	})
}

// 采集请求不带工具类型，只有按产出道具配置的条件会前进；配置里没有采集等级条件时本函数不产生任何推送
//
// Gather requests carry no tool type, so only conditions configured by output item advance; with no gathering level conditions configured this function pushes nothing
func (e *Engine) pushGatherLifeAchieves(sess *netx.Session, pid uint32, rewards []gamedata.RewardItem) {
	if e == nil || sess == nil || pid == 0 || len(rewards) == 0 {
		return
	}
	items := make([]uint32, 0, len(rewards))
	for _, rw := range rewards {
		if rw.ItemID != 0 {
			items = append(items, rw.ItemID)
		}
	}
	if len(items) == 0 {
		return
	}
	st := e.loadLifeState(pid)
	deltas := e.advanceLifeLevelAchieves(&st, lifeAchieveEvent{
		lifeType: gamedata.LifeTypeGathering, success: true, gainItems: items,
	})
	if len(deltas) == 0 {
		return
	}
	if err := e.saveLifeState(pid, st); err != nil {
		log.Printf("[game] save life gather progress failed: pid=%d err=%v", pid, err)
		return
	}
	e.pushLifeLevelTaskConditions(sess, st, gamedata.LifeTypeGathering, deltas)
	e.pushLifeAchieves(sess, st, gamedata.LifeTypeGathering, deltas)
}

func lifeLevelTaskLimit(quest gamedata.LifeLevelQuestDef, cond gamedata.AchieveCond) uint32 {
	if quest.CompleteLimit > 0 {
		return quest.CompleteLimit
	}
	return cond.CountParam
}

func lifeLevelTaskStatus(count, limit uint32) string {
	if limit > 0 && count >= limit {
		return "QuestStatus_Completed"
	}
	return "QuestStatus_InProgress"
}

// 客户端生活面板的任务详情按任务条件集合渲染次数，因此 CompleteCount 与条件 progress 都带当前次数
//
// The client life panel renders its task detail from the quest condition set, so both CompleteCount and the condition progress carry the current count
func lifeLevelTaskQuest(conditionID uint32, count, limit uint32) map[string]any {
	status := lifeLevelTaskStatus(count, limit)
	return map[string]any{
		"questId":       conditionID,
		"status":        status,
		"completeCount": count,
		"bonusTimes":    uint32(0),
		"conditions": []map[string]any{{
			"conditionId": conditionID,
			"status":      status,
			"progress":    count,
		}},
	}
}

// 汇总已解锁等级的成就条件，供快照与增量共用同一来源
//
// Collects unlocked level conditions so the snapshot and the delta share one source
func (e *Engine) lifeLevelTaskConditionSet(st LifePlayerState, lifeType int32) map[uint32]gamedata.LifeLevelQuestDef {
	set := make(map[uint32]gamedata.LifeLevelQuestDef)
	if e == nil || e.tables == nil {
		return set
	}
	level := st.Levels[lifeKey(lifeType)]
	if level == 0 {
		level = 1
	}
	for _, def := range e.tables.LifeLevelDefsUpTo(lifeType, level) {
		for _, quest := range def.Quests {
			if quest.AchieveConditionID == 0 {
				continue
			}
			if _, exists := set[quest.AchieveConditionID]; exists {
				continue
			}
			set[quest.AchieveConditionID] = quest
		}
	}
	return set
}

// 两种入口都按 ID 升序输出，保证客户端每次收到的顺序一致
//
// Both entry points emit in ascending ID order, so the field order is stable for the same set of conditions
func (e *Engine) lifeLevelTaskQuests(st LifePlayerState, lifeType int32, conditionIDs []uint32) []map[string]any {
	set := e.lifeLevelTaskConditionSet(st, lifeType)
	if len(set) == 0 || e.tables == nil {
		return nil
	}
	ids := conditionIDs
	if ids == nil {
		ids = make([]uint32, 0, len(set))
		for id := range set {
			ids = append(ids, id)
		}
		sortUint32(ids)
	}
	quests := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		quest, ok := set[id]
		if !ok {
			continue
		}
		cond, ok := e.tables.Achieves[id]
		if !ok {
			continue
		}
		quests = append(quests, lifeLevelTaskQuest(id, st.LevelAchieveCounts[id], lifeLevelTaskLimit(quest, cond)))
	}
	return quests
}

func (e *Engine) lifeLevelTaskChangedIDs(st LifePlayerState, lifeType int32, deltas []lifeAchieveDelta) []uint32 {
	if len(deltas) == 0 {
		return nil
	}
	set := e.lifeLevelTaskConditionSet(st, lifeType)
	ids := make([]uint32, 0, len(deltas))
	for _, d := range deltas {
		if _, ok := set[d.AchieveID]; ok {
			ids = append(ids, d.AchieveID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	sortUint32(ids)
	return ids
}

// 客户端生活面板的任务详情次数来自任务条件集合，1378 只覆盖成就条目，两条通道各自负责各自的界面
//
// The life task detail reads the quest condition set while 1378 covers achievement entries, so each channel feeds its own panel
func (e *Engine) pushLifeLevelTaskConditions(sess *netx.Session, st LifePlayerState, lifeType int32, deltas []lifeAchieveDelta) {
	if e == nil || sess == nil {
		return
	}
	ids := e.lifeLevelTaskChangedIDs(st, lifeType, deltas)
	if len(ids) == 0 {
		return
	}
	quests := e.lifeLevelTaskQuests(st, lifeType, ids)
	if len(quests) == 0 {
		return
	}
	_ = sess.SendJSON(1718, 0, map[string]any{
		"status": lifeOK, "quests": quests,
	})
}

// 客户端重开面板只读本地条件集合，因此查询响应之后补一次 1718 才能显示登录前累积的次数
//
// A reopened panel only reads the local condition set, so one 1718 after the query reply is required to show counts accumulated before this login
func (e *Engine) pushLifeLevelTaskSnapshot(sess *netx.Session, st LifePlayerState, lifeType int32) {
	if e == nil || sess == nil {
		return
	}
	quests := e.lifeLevelTaskQuests(st, lifeType, nil)
	if len(quests) == 0 {
		return
	}
	_ = sess.SendJSON(1718, 0, map[string]any{
		"status": lifeOK, "quests": quests,
	})
}

func (e *Engine) HandlePictorialBookCount(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	lifeType := readLifeType(req["life_type"])
	st := e.loadLifeState(pid)
	entries := make([]map[string]any, 0)
	prefix := lifeKey(lifeType) + ":"
	for key, count := range st.BookCounts {
		if len(key) <= len(prefix) || key[:len(prefix)] != prefix {
			continue
		}
		id, err := strconv.ParseUint(key[len(prefix):], 10, 32)
		if err != nil {
			continue
		}
		entries = append(entries, map[string]any{"id": uint32(id), "count": uint64(count)})
	}
	sortBookEntries(entries)
	_ = sess.SendJSON(1366, pkt.Head.PacketID, map[string]any{
		"status": lifeOK, "lifeAchieveCountLst": entries,
	})
}

func sortBookEntries(entries []map[string]any) {
	for i := 1; i < len(entries); i++ {
		for j := i; j > 0 && lifeIDValue(entries[j-1]["id"]) > lifeIDValue(entries[j]["id"]); j-- {
			entries[j-1], entries[j] = entries[j], entries[j-1]
		}
	}
}

func lifeIDValue(v any) uint32 {
	switch x := v.(type) {
	case uint32:
		return x
	case float64:
		return uint32(x)
	case string:
		n, _ := strconv.ParseUint(x, 10, 32)
		return uint32(n)
	default:
		return 0
	}
}

func (e *Engine) HandleGetLifeInfo(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	lifeType := readLifeType(req["life_type"])
	st := e.loadLifeState(pid)
	if e.ensureLifeSkills(&st, lifeType) {
		if err := e.saveLifeState(pid, st); err != nil {
			log.Printf("[game] save initial life skills failed: pid=%d err=%v", pid, err)
		}
	}
	_ = sess.SendJSON(1370, pkt.Head.PacketID, map[string]any{
		"status":       lifeOK,
		"lifeBaseInfo": e.lifeBaseInfoProto(pid, st, lifeType),
		"lifeSkill":    e.lifeSkillProto(st, lifeType),
		"lifeAchieve":  e.lifeAchieveProto(st, lifeType),
	})
	e.pushLifeLevelTaskSnapshot(sess, st, lifeType)
}

func (e *Engine) HandleLifeCraft(sess *netx.Session, pkt netx.Packet, rspID uint32, lifeType int32, recipeKey string) {
	pid, _ := sess.PlayerInfo()
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	req := e.decodeReqMap(pkt)
	recipeID := readUint32Field(req, recipeKey)
	st := e.loadLifeState(pid)
	res := e.craftLifeRecipe(pid, &st, lifeType, recipeID)
	if !res.OK {
		_ = sess.SendJSON(rspID, pkt.Head.PacketID, map[string]any{
			"status": res.Status, "lifeCommonResult": map[string]any{
				"resultItems": []any{}, "isSuccess": false, "lifeType": lifeTypeEnumName(lifeType),
			},
		})
		// 材料不足的失败尝试同样会推进失败类等级成就，进度变化需要随 1378 下发
		//
		// A failed attempt for missing materials still advances failure-type level achievements, so the progress change ships with 1378
		e.pushLifeLevelTaskConditions(sess, st, lifeType, res.Deltas)
		e.pushLifeAchieves(sess, st, lifeType, res.Deltas)
		return
	}
	items := []any{e.buildSinglePackItem(res.ItemID, 1)}
	_ = sess.SendJSON(rspID, pkt.Head.PacketID, map[string]any{
		"status": lifeOK,
		"lifeCommonResult": map[string]any{
			"resultItems": items, "isSuccess": true, "lifeType": lifeTypeEnumName(lifeType),
			"skillReturnItems": []any{}, "isLuckyReturn": false,
		},
	})
	e.pushLifeProficiency(sess, lifeType, st.Proficiencies[lifeKey(lifeType)])
	e.pushLifeLevelTaskConditions(sess, st, lifeType, res.Deltas)
	e.pushLifeAchieves(sess, st, lifeType, res.Deltas)
}

// 先确认奖励池存在于 RewardPool，再展开为确定性保底物品并逐项校验道具配置
// 生活奖励使用数量区间的最小值，避免把固定配置解释为概率抽奖，任一配置缺失时整笔拒绝
// Confirms the pool exists in RewardPool before expanding deterministic baseline items and validating every item
// Life rewards use the minimum configured count rather than treating fixed ranges as random draws, and any missing entry rejects the whole claim
func (e *Engine) lifeAchievementRewards(rewardID uint32) ([]gamedata.RewardItem, bool) {
	if e == nil || e.tables == nil || rewardID == 0 {
		return nil, false
	}
	poolRows, err := e.tables.LoadSheet("Reward", "RewardPool")
	if err != nil {
		return nil, false
	}
	if _, ok := poolRows[int32(rewardID)]; !ok {
		return nil, false
	}
	rewards := e.tables.PoolRewards(rewardID)
	if len(rewards) == 0 {
		return nil, false
	}
	for _, reward := range rewards {
		if reward.ItemID == 0 || reward.Count == 0 {
			return nil, false
		}
		if _, ok := e.tables.Items[reward.ItemID]; !ok {
			return nil, false
		}
	}
	return rewards, true
}

// 在玩家锁内先持久化领取标记再批量发货
// Persists the claim before batch grants under the player lock
func (e *Engine) HandleLifeAchievementReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	req := e.decodeReqMap(pkt)
	achieveID := readUint32Field(req, "achieve_id")
	lifeType := readLifeType(req["life_type"])
	reply := func(status string, items []any, rewarded []uint32) {
		_ = sess.SendJSON(1388, pkt.Head.PacketID, map[string]any{
			"status": status, "items": items, "rewarded_achieve_ids": rewarded,
		})
	}
	st := e.loadLifeState(pid)
	link, ok := e.lifeAchieveLinks(lifeType)[achieveID]
	if !ok || achieveID == 0 {
		reply(lifeFail, []any{}, []uint32{})
		return
	}
	if st.RewardedAchieves[achieveID] {
		reply(lifeAlreadyGot, []any{}, []uint32{achieveID})
		return
	}
	progress := st.BookCounts[lifeBookKey(lifeType, link.recipeID)]
	if progress < link.condition.CountParam {
		reply(lifeFail, []any{}, []uint32{})
		return
	}
	rewards, ok := e.lifeAchievementRewards(link.rewardID)
	if !ok {
		reply(lifeCfgNotFound, []any{}, []uint32{})
		return
	}
	grants := make([]MailRewardItem, 0, len(rewards))
	for _, reward := range rewards {
		grants = append(grants, MailRewardItem{ItemID: reward.ItemID, Count: int64(reward.Count)})
	}
	st.RewardedAchieves[achieveID] = true
	if err := e.saveLifeState(pid, st); err != nil {
		st.RewardedAchieves[achieveID] = false
		reply(lifeSysErr, []any{}, []uint32{})
		return
	}
	if err := e.GrantItemsBatch(pid, grants); err != nil {
		st.RewardedAchieves[achieveID] = false
		if rollbackErr := e.saveLifeState(pid, st); rollbackErr != nil {
			log.Printf("[game] rollback life achievement claim failed: pid=%d achieve=%d err=%v", pid, achieveID, rollbackErr)
		}
		reply(lifeSysErr, []any{}, []uint32{})
		return
	}
	items := make([]any, 0, len(rewards))
	for _, reward := range rewards {
		items = append(items, e.buildSinglePackItem(reward.ItemID, int64(reward.Count)))
	}
	reply(lifeOK, items, []uint32{achieveID})
}

func (e *Engine) HandleLifeLevelUp(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	req := e.decodeReqMap(pkt)
	lifeType := readLifeType(req["life_type"])
	st := e.loadLifeState(pid)
	curLevel := e.lifeLevel(pid, st, lifeType)
	nextDef, ok := e.tables.LifeLevelDef(lifeType, curLevel+1)
	if !ok || nextDef == nil {
		_ = sess.SendJSON(1390, pkt.Head.PacketID, map[string]any{
			"status": lifeMaxLv, "lifeBaseInfo": e.lifeBaseInfoProto(pid, st, lifeType),
		})
		return
	}
	if st.Proficiencies[lifeKey(lifeType)] < nextDef.Proficiency {
		_ = sess.SendJSON(1390, pkt.Head.PacketID, map[string]any{
			"status": lifeProficiencyLow, "lifeBaseInfo": e.lifeBaseInfoProto(pid, st, lifeType),
		})
		return
	}
	if nextDef.CostItemID != 0 && nextDef.CostCount > 0 {
		if ok, _ := e.ConsumeItem(pid, nextDef.CostItemID, int64(nextDef.CostCount)); !ok {
			_ = sess.SendJSON(1390, pkt.Head.PacketID, map[string]any{
				"status": lifeItemNotEnough, "lifeBaseInfo": e.lifeBaseInfoProto(pid, st, lifeType),
			})
			return
		}
	}
	st.Levels[lifeKey(lifeType)] = curLevel + 1
	if err := e.saveLifeState(pid, st); err != nil {
		log.Printf("[game] save life level failed: pid=%d lifeType=%d err=%v", pid, lifeType, err)
		_ = sess.SendJSON(1390, pkt.Head.PacketID, map[string]any{
			"status": lifeSysErr, "lifeBaseInfo": e.lifeBaseInfoProto(pid, st, lifeType),
		})
		return
	}
	_ = sess.SendJSON(1390, pkt.Head.PacketID, map[string]any{
		"status": lifeOK, "lifeBaseInfo": e.lifeBaseInfoProto(pid, st, lifeType),
	})
}

func (e *Engine) HandleGetLifeAchieve(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	lifeType := readLifeType(req["life_type"])
	st := e.loadLifeState(pid)
	_ = sess.SendJSON(1392, pkt.Head.PacketID, map[string]any{
		"status": lifeOK, "lifeAchieve": e.lifeAchieveProto(st, lifeType),
	})
	e.pushLifeLevelTaskSnapshot(sess, st, lifeType)
}

func (e *Engine) HandleLifeSkillLevelUp(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	req := e.decodeReqMap(pkt)
	lifeType := readLifeType(req["life_type"])
	skillID := readUint32Field(req, "skill_id")
	st := e.loadLifeState(pid)
	e.ensureLifeSkills(&st, lifeType)
	skills := st.Skills[lifeKey(lifeType)]
	curLevel, exists := skills[skillID]
	if !exists {
		_ = sess.SendJSON(1394, pkt.Head.PacketID, map[string]any{
			"status": lifeSkillNotExist, "lifeSkills": e.lifeSkillProto(st, lifeType),
			"items": []any{}, "is_force_study": false,
		})
		return
	}
	var def *gamedata.LifeSpellDef
	if e.tables != nil {
		for _, d := range e.tables.LifeSpellsByType(lifeType) {
			if d != nil && d.ID == skillID {
				def = d
				break
			}
		}
	}
	if def == nil || curLevel >= def.MaxLevel {
		_ = sess.SendJSON(1394, pkt.Head.PacketID, map[string]any{
			"status": lifeSkillMaxLv, "lifeSkills": e.lifeSkillProto(st, lifeType),
			"items": []any{}, "is_force_study": false,
		})
		return
	}
	if st.Levels[lifeKey(lifeType)] == 0 {
		st.Levels[lifeKey(lifeType)] = 1
	}
	nextLevel := curLevel + 1
	for _, levelDef := range def.Levels {
		if levelDef.Level != nextLevel {
			continue
		}
		if st.Levels[lifeKey(lifeType)] < levelDef.NeedLifeLevel {
			_ = sess.SendJSON(1394, pkt.Head.PacketID, map[string]any{
				"status": lifeLevelNotEnough, "lifeSkills": e.lifeSkillProto(st, lifeType),
				"items": []any{}, "is_force_study": false,
			})
			return
		}
		// 升级先核对货币与 NeedItems 的余额，全部满足后再扣除，失败分支保持背包不变
		// 货币项由 NeedCurrencyID 指定，与 NeedItems 分开预检，避免扣费中途失败留下不一致余额
		// Upgrades check the currency and NeedItems balances before deducting anything, leaving the inventory intact on failure
		// The currency named by NeedCurrencyID is prechecked separately from NeedItems so a mid-way deduction cannot leave a mismatched balance
		needs := make(map[uint32]int64)
		if levelDef.NeedCurrencyID != 0 && levelDef.NeedCurrencyCount > 0 {
			needs[levelDef.NeedCurrencyID] += int64(levelDef.NeedCurrencyCount)
		}
		for _, need := range levelDef.NeedItems {
			if need.ItemID == 0 || need.Count == 0 {
				continue
			}
			needs[need.ItemID] += int64(need.Count)
		}
		enough := true
		for itemID, count := range needs {
			if e.lifeItemBalance(pid, itemID) < count {
				enough = false
				break
			}
		}
		if !enough {
			_ = sess.SendJSON(1394, pkt.Head.PacketID, map[string]any{
				"status": lifeItemNotEnough, "lifeSkills": e.lifeSkillProto(st, lifeType),
				"items": []any{}, "is_force_study": false,
			})
			return
		}
		for itemID, count := range needs {
			if ok, err := e.ConsumeItem(pid, itemID, count); !ok || err != nil {
				_ = sess.SendJSON(1394, pkt.Head.PacketID, map[string]any{
					"status": lifeItemNotEnough, "lifeSkills": e.lifeSkillProto(st, lifeType),
					"items": []any{}, "is_force_study": false,
				})
				return
			}
		}
		break
	}
	skills[skillID] = nextLevel
	if err := e.saveLifeState(pid, st); err != nil {
		log.Printf("[game] save life skill failed: pid=%d lifeType=%d skill=%d err=%v", pid, lifeType, skillID, err)
		_ = sess.SendJSON(1394, pkt.Head.PacketID, map[string]any{
			"status": lifeSysErr, "lifeSkills": e.lifeSkillProto(st, lifeType),
			"items": []any{}, "is_force_study": readBoolField(req, "is_force_study"),
		})
		return
	}
	skillProto := e.lifeSkillProto(st, lifeType)
	_ = sess.SendJSON(1394, pkt.Head.PacketID, map[string]any{
		"status": lifeOK, "lifeSkills": skillProto,
		"items": []any{}, "is_force_study": readBoolField(req, "is_force_study"),
	})
	_ = sess.SendJSON(1376, 0, map[string]any{
		"status": lifeOK, "lifeSkills": []any{skillProto}, "items": []any{},
	})
}

func (e *Engine) HandleGetLifeSkill(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	lifeType := readLifeType(req["life_type"])
	st := e.loadLifeState(pid)
	if e.ensureLifeSkills(&st, lifeType) {
		if err := e.saveLifeState(pid, st); err != nil {
			log.Printf("[game] save initial life skills failed: pid=%d err=%v", pid, err)
		}
	}
	byID := st.Skills[lifeKey(lifeType)]
	ids := make([]uint32, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	sortUint32(ids)
	infos := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		infos = append(infos, map[string]any{
			"skillId": id, "lv": byID[id], "startStudyTime": int64(0),
		})
	}
	_ = sess.SendJSON(1396, pkt.Head.PacketID, map[string]any{
		"status": lifeOK, "life_type": lifeTypeEnumName(lifeType), "skillInfo": infos,
	})
}

// 长度由鱼 ID 派生，同一条鱼在同一表中长度稳定，有尺寸区间时结果落在配置范围内
// The length is derived from the fish ID so one fish keeps a stable length, staying within the configured range when a range exists
func (e *Engine) fishingLength(fishID uint32) float32 {
	if e == nil || e.tables == nil {
		return 1
	}
	rows, err := e.tables.LoadSheet("Fishing", "FishingInfo")
	if err != nil {
		return 1
	}
	row := rows[int32(fishID)]
	if row == nil {
		return 1
	}
	md := row.Descriptor()
	minField := md.Fields().ByName(protoreflect.Name("MinSize"))
	maxField := md.Fields().ByName(protoreflect.Name("MaxSize"))
	if minField == nil || maxField == nil {
		return 1
	}
	// MinSize/MaxSize 在描述集中为 float 类型，按浮点读取后再生成鱼长
	// MinSize/MaxSize are float fields in the descriptor, so read them as floats before deriving the length
	minSize := float32(row.Get(minField).Float())
	maxSize := float32(row.Get(maxField).Float())
	if minSize <= 0 || maxSize < minSize {
		return 1
	}
	return minSize + float32(fishID%uint32(int32(maxSize-minSize)+1))
}

// ID 与 Index 来自同一条 FishingEventItems 配置
//
// ID and Index come from the same FishingEventItems entry
type fishingEventRef struct {
	id    uint32
	index uint32
}

// 取配置编号最小的事件及其最小的正 Index，表中没有可用条目时返回 nil 让回包带空事件列表，不再伪造鱼或配方 ID
//
// It selects the lowest event ID with its lowest positive item Index, and returns nil when no configured entry is usable so the reply carries an empty list instead of a forged fish or recipe ID
func (e *Engine) fishingEventForRound() *fishingEventRef {
	if e == nil || e.tables == nil {
		return nil
	}
	rows, err := e.tables.LoadSheet("Fishing", "FishingEvent")
	if err != nil {
		return nil
	}
	var best *fishingEventRef
	for rowID, row := range rows {
		if rowID <= 0 || row == nil || (best != nil && uint32(rowID) >= best.id) {
			continue
		}
		itemsField := row.Descriptor().Fields().ByName(protoreflect.Name("FishingEventItems"))
		if itemsField == nil || !itemsField.IsList() {
			continue
		}
		items := row.Get(itemsField).List()
		var bestIndex uint32
		for i := 0; i < items.Len(); i++ {
			item := items.Get(i).Message()
			indexField := item.Descriptor().Fields().ByName(protoreflect.Name("Index"))
			if indexField == nil || indexField.Kind() != protoreflect.Int32Kind {
				continue
			}
			index := uint32(item.Get(indexField).Int())
			if index == 0 || (bestIndex != 0 && index >= bestIndex) {
				continue
			}
			bestIndex = index
		}
		if bestIndex == 0 {
			continue
		}
		best = &fishingEventRef{id: uint32(rowID), index: bestIndex}
	}
	return best
}

// 钓鱼结果最短耗时，配置未给出 NeedTime 时用它保证客户端播完一轮钓鱼动画
//
// The minimum fishing duration, used when the recipe NeedTime is absent so the client plays a full fishing round
const fishingMinCostTime uint32 = 3

// 只有该分类的道具才会被当作鱼饵扣除
//
// Only items in this category are deducted as bait
const lifeBaitItemTag = "EBagItemTag_Baitbox"

// 取消时关闭 cancel 阻止待下发结果发货
//
// Closing cancel stops the pending result delivery
type fishingPendingResult struct {
	cancel chan struct{}
}

// 延迟覆盖保存在引擎实例上，测试之间互不干扰，不再使用包级全局
//
// The delay override lives on the engine instance so tests stay isolated from each other instead of sharing a package global
var (
	fishingResultMu      sync.Mutex
	fishingResultPending = make(map[*Engine]map[uint32]*fishingPendingResult)
)

func (e *Engine) SetFishingResultDelay(d time.Duration) {
	if d <= 0 {
		e.fishingDelayOverride.Store(-1)
		return
	}
	e.fishingDelayOverride.Store(int64(d))
}

func (e *Engine) fishingResultDelay(costTime uint32) time.Duration {
	if v := e.fishingDelayOverride.Load(); v != 0 {
		if v < 0 {
			return 0
		}
		return time.Duration(v)
	}
	if costTime < fishingMinCostTime {
		costTime = fishingMinCostTime
	}
	return time.Duration(costTime) * time.Second
}

func (e *Engine) fishingCostTime(needTime uint32) uint32 {
	if needTime >= fishingMinCostTime {
		return needTime
	}
	return fishingMinCostTime
}

func (e *Engine) fishingBaitItem(itemID uint32) bool {
	if e == nil || e.tables == nil || itemID == 0 {
		return false
	}
	if _, ok := e.tables.Items[itemID]; !ok {
		return false
	}
	return e.tables.ItemTagForID(itemID) == lifeBaitItemTag
}

// 只有登记项仍是本次任务时才返回 true
//
// Returns true only when the registration is still this task
func (e *Engine) takeFishingPending(pid uint32, pending *fishingPendingResult) bool {
	fishingResultMu.Lock()
	defer fishingResultMu.Unlock()
	byPID := fishingResultPending[e]
	if byPID == nil || byPID[pid] != pending {
		return false
	}
	delete(byPID, pid)
	if len(byPID) == 0 {
		delete(fishingResultPending, e)
	}
	return true
}

func (e *Engine) cancelFishingResult(pid uint32) bool {
	fishingResultMu.Lock()
	defer fishingResultMu.Unlock()
	byPID := fishingResultPending[e]
	if byPID == nil {
		return false
	}
	pending, ok := byPID[pid]
	if !ok {
		return false
	}
	delete(byPID, pid)
	if len(byPID) == 0 {
		delete(fishingResultPending, e)
	}
	close(pending.cancel)
	return true
}

// 在玩家锁外启动可取消的下发，到期后才真正发货
//
// Starts one cancellable delivery outside the player lock and grants only when the delay elapses
func (e *Engine) scheduleFishingResult(pid uint32, lifeType int32, chosen *gamedata.LifeRecipeDef, outItemID, pondID, costTime uint32) {
	e.fishingLifeMu.Lock()
	if e.fishingClosing {
		e.fishingLifeMu.Unlock()
		return
	}
	e.fishingWG.Add(1)
	pending := &fishingPendingResult{cancel: make(chan struct{})}
	fishingResultMu.Lock()
	if fishingResultPending[e] == nil {
		fishingResultPending[e] = make(map[uint32]*fishingPendingResult)
	}
	fishingResultPending[e][pid] = pending
	fishingResultMu.Unlock()
	e.fishingLifeMu.Unlock()

	delay := e.fishingResultDelay(costTime)
	go func() {
		defer e.fishingWG.Done()
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-pending.cancel:
			return
		}
		// 先摘除登记再发货，使取消与发货只有一方生效
		//
		// Deregister before granting so cancellation and delivery cannot both take effect
		if !e.takeFishingPending(pid, pending) {
			return
		}
		e.finishFishingResult(pid, lifeType, chosen, outItemID, pondID)
	}()
}

// cancelFishingWork 停止本引擎尚未下发的钓鱼结果，供 Close 在存储关闭前调用
// 已从登记中摘除的任务仍由各自协程收尾，调用方通过 fishingWG 等待它们退出
//
// cancelFishingWork stops pending fishing results for this engine and is called by Close before the store closes
// Tasks already removed from the registry finish in their own goroutines, which callers wait for through fishingWG
func (e *Engine) cancelFishingWork() {
	e.fishingLifeMu.Lock()
	e.fishingClosing = true
	e.fishingLifeMu.Unlock()
	fishingResultMu.Lock()
	defer fishingResultMu.Unlock()
	byPID := fishingResultPending[e]
	for pid, pending := range byPID {
		close(pending.cancel)
		delete(byPID, pid)
	}
	delete(fishingResultPending, e)
}

func (e *Engine) finishFishingResult(pid uint32, lifeType int32, chosen *gamedata.LifeRecipeDef, outItemID, pondID uint32) {
	sess, online := e.getOnlineSession(pid)
	if !online || sess == nil {
		log.Printf("[game] skip fishing result: pid=%d recipe=%d offline", pid, chosen.ID)
		return
	}
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	st := e.loadLifeState(pid)
	if _, _, err := e.GrantItem(pid, outItemID, 1); err != nil {
		log.Printf("[game] grant fishing item failed: pid=%d item=%d err=%v", pid, outItemID, err)
		return
	}
	bookKey := lifeBookKey(lifeType, chosen.ID)
	oldCount := st.BookCounts[bookKey]
	st.updateLifeAchieveProgress(lifeType, chosen.ID)
	newCount := oldCount + 1
	gain := chosen.ProficiencyGain
	if gain == 0 {
		gain = defaultProficiencyGain
	}
	st.Proficiencies[lifeKey(lifeType)] += gain
	for _, reward := range chosen.QuestRewards {
		if reward.AchieveConditionID != 0 {
			st.AchieveProgress[reward.AchieveConditionID] = st.BookCounts[lifeBookKey(lifeType, chosen.ID)]
		}
	}
	// 钓鱼协议没有成败字段，成功产出鱼类即视为成功，失败类条件因此保持既有进度
	// 事件带上的钓点与尺寸类型供条件按配置匹配，未配置参数的条件只按成功计次
	//
	// The fishing request carries no outcome field, so granting a fish counts as success and failure-type conditions keep their progress
	// The event carries the pond and size type so conditions can match by config, while conditions without params count every success
	fishEvt := lifeAchieveEvent{
		lifeType: lifeType, success: true, recipeID: chosen.ID, outputID: outItemID,
		cookTool: chosen.CookToolType, pondID: pondID, fishSize: chosen.FishSizeType,
	}
	deltas := e.lifeBookAchieveDelta(st, lifeType, chosen.ID, oldCount, newCount)
	deltas = append(deltas, e.advanceLifeLevelAchieves(&st, fishEvt)...)
	deltas = sortLifeAchieveDeltas(deltas)
	if err := e.saveLifeState(pid, st); err != nil {
		log.Printf("[game] save life fishing failed: pid=%d recipe=%d err=%v", pid, chosen.ID, err)
		return
	}
	_ = sess.SendJSON(1374, 0, map[string]any{
		"status": lifeOK, "items": []any{e.buildSinglePackItem(outItemID, 1)},
	})
	e.pushLifeProficiency(sess, lifeType, st.Proficiencies[lifeKey(lifeType)])
	e.pushLifeLevelTaskConditions(sess, st, lifeType, deltas)
	e.pushLifeAchieves(sess, st, lifeType, deltas)
}

// result 为空时回填空的过程结构
//
// Fills an empty process structure when result is nil
func (e *Engine) sendFishingRsp(sess *netx.Session, pkt netx.Packet, status string, isCancel bool, result map[string]any) {
	if sess == nil {
		return
	}
	if result == nil {
		result = map[string]any{
			"costEndurance": uint32(0), "fishingEventList": []any{},
			"costTime": uint32(0), "fishInfos": []any{},
		}
	}
	_ = sess.SendJSON(1398, pkt.Head.PacketID, map[string]any{
		"status": status, "isCancel": isCancel, "fishingEventResult": result,
	})
}

// 首次请求只回 1398 并按 costTime 登记定时任务，鱼饵在请求阶段校验并扣除；取消或再次发起会先撤销待下发结果
//
// The first request only replies 1398 and registers a timer from costTime, bait is validated and deducted up front, and a cancel or a new request revokes the pending result first
func (e *Engine) HandleFishing(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	if readBoolField(req, "is_cancel") {
		// 取消先撤销待下发结果，保证取消之后不会再发鱼
		//
		// Cancellation revokes the pending result first so no fish is granted after the cancel
		e.cancelFishingResult(pid)
		e.sendFishingRsp(sess, pkt, lifeOK, true, nil)
		return
	}
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	// 再次发起钓鱼视为放弃上一次，先撤销旧结果再走新流程
	//
	// A new fishing request supersedes the previous one, so the old pending result is revoked before the new flow
	e.cancelFishingResult(pid)

	lifeType := int32(gamedata.LifeTypeFishing)
	recipes := e.tables.LifeRecipesByType(lifeType)
	if len(recipes) == 0 {
		e.sendFishingRsp(sess, pkt, lifeCfgNotFound, false, nil)
		return
	}
	// 鱼饵只在请求阶段扣除，余额不足时整次钓鱼作废，既不产出鱼类也不登记结果
	//
	// Bait is deducted up front, and an insufficient balance voids the whole round without granting a fish or registering a result
	if baitID := readUint32Field(req, "fishing_box_id"); e.fishingBaitItem(baitID) {
		if e.lifeItemBalance(pid, baitID) < 1 {
			e.sendFishingRsp(sess, pkt, lifeItemNotEnough, false, nil)
			return
		}
		if ok, err := e.ConsumeItem(pid, baitID, 1); !ok || err != nil {
			e.sendFishingRsp(sess, pkt, lifeItemNotEnough, false, nil)
			return
		}
	} else if baitID != 0 {
		// 非鱼饵分类的编号不参与扣除，记一条日志便于排查客户端传参
		//
		// An ID outside the bait category is not deducted, and one log line keeps client argument issues traceable
		log.Printf("[game] fishing bait %d is not a configured bait item: pid=%d", baitID, pid)
	}
	pondID := readUint32Field(req, "fishing_pond_id")
	chosen := recipes[0]
	if pondID != 0 {
		for _, def := range recipes {
			if def.ID == pondID {
				chosen = def
				break
			}
		}
	}
	outItemID := chosen.OutputItemID
	if outItemID == 0 {
		outItemID = chosen.ID
	}
	costTime := e.fishingCostTime(chosen.NeedTime)
	// 1398 只承载过程信息，渔获由延迟后的 1374 下发；事件 ID 与 Index 必须来自 Fishing.FishingEvent 配置
	//
	// 1398 carries only the process data while the catch ships in the delayed 1374, and the event ID and Index must come from Fishing.FishingEvent config
	eventList := []any{}
	if ref := e.fishingEventForRound(); ref != nil {
		eventList = append(eventList, map[string]any{"ID": ref.id, "index": ref.index})
	}
	e.sendFishingRsp(sess, pkt, lifeOK, false, map[string]any{
		"costEndurance":    uint32(0),
		"fishingEventList": eventList,
		"costTime":         costTime,
		"fishInfos":        []any{map[string]any{"ID": outItemID, "length": e.fishingLength(outItemID)}},
	})
	e.scheduleFishingResult(pid, lifeType, chosen, outItemID, pondID, costTime)
}

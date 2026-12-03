// 本文件加载七张活动静态表并建立主表、玩法配置与奖励子表索引，供登录初始化快照按活动类型与配置 ID 取数
// 活动主表负责时间窗与玩法类型，玩法配置 ID 通过 ActivityID 关联，不能用主表行 ID 代替
//
// This file loads seven activity sheets and indexes their main rows, gameplay configs, and reward sub-sheets for login snapshots
// The main activity sheet supplies time windows and types, while gameplay configs join through ActivityID rather than the main row ID
package gamedata

import (
	"sort"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

const (
	activityTimeLayout = "2006-01-02 15:04:05"

	activityTypeQuest     int32 = 0
	activityTypeGift      int32 = 2
	activityTypeRegular   int32 = 4
	activityTypeSign      int32 = 1
	activityTypeTurntable int32 = 6

	// ActivityTypeBattlePass 是通行证活动的客户端 EActivityType 取值，登录快照据此筛选类型 3 主表行
	//
	// ActivityTypeBattlePass is the client EActivityType value for battle-pass activities, used to select type 3 main rows in login snapshots
	ActivityTypeBattlePass int32 = 3
)

var activityTableTimeZone = time.FixedZone("ActivityUTC8", 8*60*60)

// ActivityDef 描述 Activity.Activity 中的一条活动主记录及其开放时间窗
//
// ActivityDef describes one main activity row and its opening window from Activity.Activity
type ActivityDef struct {
	ID              uint32
	AnnouncedTime   string
	OpeningTime     string
	ClosingTime     string
	PhotoURL        string
	PCURL           string
	TextID          uint32
	IconID          uint32
	Index           uint32
	QuestID         uint32
	DialogID        uint32
	ActivityID      uint32
	NewActivityType int32
	Moments         []ActivityMomentDef
}

// ActivityMomentDef 描述活动地图显示的单个开放与关闭时间点
//
// ActivityMomentDef describes one map display opening and closing moment for an activity
type ActivityMomentDef struct {
	OpeningMoment string
	ClosingMoment string
}

// ActivitySignDef 描述一个签到活动的每日奖励配置
//
// ActivitySignDef describes the daily reward config for one sign-in activity
type ActivitySignDef struct {
	ID    uint32
	Items []ActivitySignDayDef
}

// ActivitySignDayDef 描述签到活动中的一天及其奖励道具
//
// ActivitySignDayDef describes one sign-in day and its reward items
type ActivitySignDayDef struct {
	Day     uint32
	Rewards []RewardItem
}

// ActivityQuestDef 描述一个活动任务的成就列表与进度奖励表 ID
//
// ActivityQuestDef describes one activity quest achievement list and its progress reward sheet ID
type ActivityQuestDef struct {
	ID               uint32
	ProgressRewardID uint32
	Achieves         []ActivityQuestAchieveDef
}

// ActivityQuestAchieveDef 描述活动任务中的单日成就与奖励
//
// ActivityQuestAchieveDef describes one daily achievement and its rewards in an activity quest
type ActivityQuestAchieveDef struct {
	Day       uint32
	AchieveID uint32
	Rewards   []RewardItem
}

// ActivityQuestProgressRewardDef 描述活动任务进度奖励的一项门槛与奖励
//
// ActivityQuestProgressRewardDef describes one progress threshold and reward in an activity quest
type ActivityQuestProgressRewardDef struct {
	Index            uint32
	ConditionItemID  uint32
	ConditionItemNum uint32
	RewardItemID     uint32
	RewardItemNum    uint32
}

// ActivityRegularDef 描述一个常规活动的日常、刷新、随机与固定奖池配置
//
// ActivityRegularDef describes the daily, refresh, random, and fixed pool config for one regular activity
type ActivityRegularDef struct {
	ID                 uint32
	DailyPoolID        uint32
	DailyRefreshPoolID uint32
	RandomPoolID       uint32
	PoolID             uint32
	NPCID              uint32
	NpcShopID          uint32
}

// ActivityRegularAchieveDef 描述常规活动奖池中的单个成就及其奖励
//
// ActivityRegularAchieveDef describes one achievement and its rewards inside a regular activity pool
type ActivityRegularAchieveDef struct {
	AchieveID uint32
	Days      uint32
	Rewards   []RewardItem
}

// ActivityTurntableDef 描述一个活动转盘的奖池、消耗与展示配置
//
// ActivityTurntableDef describes the pool, cost, and display config for one activity turntable
type ActivityTurntableDef struct {
	ID                  uint32
	TurntablePoolID     uint32
	TextID              uint32
	CostItemID          uint32
	ShowCharacter       uint32
	FirstOneNeedItemNum uint32
	OneNeedItemNum      uint32
	ShowBgIndex         uint32
	Reward5             uint32
	ShowFashions        []uint32
	NewTurntableType    int32
}

// ActivityTurntablePoolItemDef 描述转盘奖池中的单个奖品项
//
// ActivityTurntablePoolItemDef describes one prize entry inside a turntable pool
type ActivityTurntablePoolItemDef struct {
	Index     uint32
	ItemID    uint32
	ItemNum   uint32
	LimitNum  uint32
	Weight    uint32
	IsSpecial bool
}

// ActivityTurntableRewardDef 描述转盘累计奖励配置
//
// ActivityTurntableRewardDef describes the cumulative reward config for a turntable
type ActivityTurntableRewardDef struct {
	ID              uint32
	FinishItemID    uint32
	FinishItemNum   uint32
	ProgressRewards []ActivityTurntableProgressRewardDef
}

// ActivityTurntableProgressRewardDef 描述转盘累计奖励的一项门槛
//
// ActivityTurntableProgressRewardDef describes one cumulative reward threshold for a turntable
type ActivityTurntableProgressRewardDef struct {
	Index         uint32
	Num           uint32
	RewardItemID  uint32
	RewardItemNum uint32
}

// ActivityGiftDef 描述一个活动礼包的商店与成就奖励配置
//
// ActivityGiftDef describes the shop and achievement reward config for one activity gift
type ActivityGiftDef struct {
	ID     uint32
	ShopID uint32
	Items  []ActivityGiftAchieveDef
}

// ActivityGiftAchieveDef 描述活动礼包中的单个成就奖励
//
// ActivityGiftAchieveDef describes one achievement reward inside an activity gift
type ActivityGiftAchieveDef struct {
	AchieveID uint32
	Rewards   []RewardItem
}

// ActivityInviteDef 描述一个邀请活动的基础奖励配置
//
// ActivityInviteDef describes the base reward config for one invite activity
type ActivityInviteDef struct {
	ID                uint32
	InvitorQuestGroup uint32
	Rewards           []RewardItem
}

// ActivityInviteQuestDef 描述邀请活动任务链中的单个成就节点
//
// ActivityInviteQuestDef describes one achievement node in an invite activity quest chain
type ActivityInviteQuestDef struct {
	AchieveID  uint32
	CompleteID uint32
	Rewards    []RewardItem
}

func (t *Tables) loadActivityTables() {
	t.loadActivities()
	t.loadActivitySigns()
	t.loadActivityQuests()
	t.loadActivityRegulars()
	t.loadActivityTurntables()
	t.loadActivityGifts()
	t.loadActivityInvites()
}

func (t *Tables) loadActivities() {
	rows, err := t.LoadSheet("Activity", "Activity")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		def := ActivityDef{
			ID:              uint32(id),
			AnnouncedTime:   getString(row, "AnnouncedTime"),
			OpeningTime:     getString(row, "OpeningTime"),
			ClosingTime:     getString(row, "ClosingTime"),
			PhotoURL:        getString(row, "PhotoUrl"),
			PCURL:           getString(row, "PcUrl"),
			TextID:          uint32(getInt32(row, "TextID")),
			IconID:          uint32(getInt32(row, "IconID")),
			Index:           uint32(getInt32(row, "Index")),
			QuestID:         uint32(getInt32(row, "QuestID")),
			DialogID:        uint32(getInt32(row, "DialogID")),
			ActivityID:      uint32(getInt32(row, "ActivityID")),
			NewActivityType: getInt32(row, "NewActivityType"),
		}
		for _, moment := range t.listField(row, "Moments") {
			def.Moments = append(def.Moments, ActivityMomentDef{
				OpeningMoment: getString(moment, "OpeningMoment"),
				ClosingMoment: getString(moment, "ClosingMoment"),
			})
		}
		t.Activities[def.ID] = def
	}
}

func (t *Tables) loadActivitySigns() {
	rows, err := t.LoadSheet("ActivitySign", "ActivitySign")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		def := ActivitySignDef{ID: uint32(id)}
		for _, item := range t.listField(row, "ActivitySignItem") {
			def.Items = append(def.Items, ActivitySignDayDef{
				Day:     uint32(getInt32(item, "Days")),
				Rewards: t.activityRewardItems(item, "ActivitySignRewardItem"),
			})
		}
		sort.Slice(def.Items, func(i, j int) bool { return def.Items[i].Day < def.Items[j].Day })
		t.ActivitySigns[def.ID] = def
	}
}

func (t *Tables) loadActivityQuests() {
	if rows, err := t.LoadSheet("ActivityQuest", "ActivityQuest"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			def := ActivityQuestDef{
				ID:               uint32(id),
				ProgressRewardID: uint32(getInt32(row, "ActivityQuestRewardID")),
			}
			for _, item := range t.listField(row, "ActivityQuestAchieveItems") {
				def.Achieves = append(def.Achieves, ActivityQuestAchieveDef{
					Day:       uint32(getInt32(item, "Days")),
					AchieveID: uint32(getInt32(item, "AchieveID")),
					Rewards:   t.activityRewardItems(item, "ActivityQuestItem"),
				})
			}
			sort.Slice(def.Achieves, func(i, j int) bool {
				if def.Achieves[i].Day != def.Achieves[j].Day {
					return def.Achieves[i].Day < def.Achieves[j].Day
				}
				return def.Achieves[i].AchieveID < def.Achieves[j].AchieveID
			})
			t.ActivityQuests[def.ID] = def
		}
	}
	if rows, err := t.LoadSheet("ActivityQuest", "ActivityQuestReward"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			var rewards []ActivityQuestProgressRewardDef
			for _, item := range t.listField(row, "ActivityQuestRewardItem") {
				rewards = append(rewards, ActivityQuestProgressRewardDef{
					Index:            uint32(getInt32(item, "Index")),
					ConditionItemID:  uint32(getInt32(item, "ConditionItemID")),
					ConditionItemNum: uint32(getInt32(item, "ConditionItemNum")),
					RewardItemID:     uint32(getInt32(item, "RewardItemID")),
					RewardItemNum:    uint32(getInt32(item, "RewardItemNum")),
				})
			}
			sort.Slice(rewards, func(i, j int) bool { return rewards[i].Index < rewards[j].Index })
			t.ActivityQuestRewards[uint32(id)] = rewards
		}
	}
}

func (t *Tables) loadActivityRegulars() {
	if rows, err := t.LoadSheet("ActivityRegular", "ActivityRegular"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			t.ActivityRegulars[uint32(id)] = ActivityRegularDef{
				ID:                 uint32(id),
				DailyPoolID:        uint32(getInt32(row, "DailyPoolID")),
				DailyRefreshPoolID: uint32(getInt32(row, "DailyRefreshPoolID")),
				RandomPoolID:       uint32(getInt32(row, "RandomPoolID")),
				PoolID:             uint32(getInt32(row, "PoolID")),
				NPCID:              uint32(getInt32(row, "NPCID")),
				NpcShopID:          uint32(getInt32(row, "NpcShopID")),
			}
		}
	}
	if rows, err := t.LoadSheet("ActivityRegular", "ActivityRegularPool"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			var achieves []ActivityRegularAchieveDef
			for _, item := range t.listField(row, "ActivityRegularPoolItem") {
				achieves = append(achieves, ActivityRegularAchieveDef{
					AchieveID: uint32(getInt32(item, "AchieveID")),
					Days:      uint32(getInt32(item, "Days")),
					Rewards:   t.activityRewardItems(item, "ActivityRegularPoolRewardItem"),
				})
			}
			sort.Slice(achieves, func(i, j int) bool { return achieves[i].AchieveID < achieves[j].AchieveID })
			t.ActivityRegularPools[uint32(id)] = achieves
		}
	}
}

func (t *Tables) loadActivityTurntables() {
	if rows, err := t.LoadSheet("ActivityTurntable", "ActivityTurntable"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			t.ActivityTurntables[uint32(id)] = ActivityTurntableDef{
				ID:                  uint32(id),
				TurntablePoolID:     uint32(getInt32(row, "TurntablePoolID")),
				TextID:              uint32(getInt32(row, "TextID")),
				CostItemID:          uint32(getInt32(row, "CostItemID")),
				ShowCharacter:       uint32(getInt32(row, "ShowCharacter")),
				FirstOneNeedItemNum: uint32(getInt32(row, "FirstOneNeedItemNum")),
				OneNeedItemNum:      uint32(getInt32(row, "OneNeedItemNum")),
				ShowBgIndex:         uint32(getInt32(row, "ShowBgIndex")),
				Reward5:             uint32(getInt32(row, "Reward5")),
				ShowFashions:        getUint32List(row, "ShowFashions"),
				NewTurntableType:    getInt32(row, "NewTurntableType"),
			}
		}
	}
	if rows, err := t.LoadSheet("ActivityTurntable", "TurntablePool"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			var items []ActivityTurntablePoolItemDef
			for _, item := range t.listField(row, "TurntablePoolItem") {
				items = append(items, ActivityTurntablePoolItemDef{
					Index:     uint32(getInt32(item, "Index")),
					ItemID:    uint32(getInt32(item, "ItemID")),
					ItemNum:   uint32(getInt32(item, "ItemNum")),
					LimitNum:  uint32(getInt32(item, "LimitNum")),
					Weight:    uint32(getInt32(item, "Weight")),
					IsSpecial: getBool(item, "IsSpecial"),
				})
			}
			sort.Slice(items, func(i, j int) bool { return items[i].Index < items[j].Index })
			t.ActivityTurntablePools[uint32(id)] = items
		}
	}
	if rows, err := t.LoadSheet("ActivityTurntable", "TurntableReward"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			def := ActivityTurntableRewardDef{
				ID:            uint32(id),
				FinishItemID:  uint32(getInt32(row, "FinishItemID")),
				FinishItemNum: uint32(getInt32(row, "FinishItemNum")),
			}
			for _, item := range t.listField(row, "TurntableRewardPoolItem") {
				def.ProgressRewards = append(def.ProgressRewards, ActivityTurntableProgressRewardDef{
					Index:         uint32(getInt32(item, "Index")),
					Num:           uint32(getInt32(item, "Num")),
					RewardItemID:  uint32(getInt32(item, "RewardItemID")),
					RewardItemNum: uint32(getInt32(item, "RewardItemNum")),
				})
			}
			sort.Slice(def.ProgressRewards, func(i, j int) bool { return def.ProgressRewards[i].Index < def.ProgressRewards[j].Index })
			t.ActivityTurntableRewards[def.ID] = def
		}
	}
}

func (t *Tables) loadActivityGifts() {
	rows, err := t.LoadSheet("ActivityGift", "ActivityGift")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		def := ActivityGiftDef{ID: uint32(id), ShopID: uint32(getInt32(row, "ShopID"))}
		for _, item := range t.listField(row, "ActivityGiftItem") {
			def.Items = append(def.Items, ActivityGiftAchieveDef{
				AchieveID: uint32(getInt32(item, "AchieveID")),
				Rewards:   t.activityRewardItems(item, "AActivityGiftRewardItem"),
			})
		}
		sort.Slice(def.Items, func(i, j int) bool { return def.Items[i].AchieveID < def.Items[j].AchieveID })
		t.ActivityGifts[def.ID] = def
	}
}

func (t *Tables) loadActivityInvites() {
	if rows, err := t.LoadSheet("ActivityInvite", "ActivityInvite"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			t.ActivityInvites[uint32(id)] = ActivityInviteDef{
				ID:                uint32(id),
				InvitorQuestGroup: uint32(getInt32(row, "InvitorQuestGroup")),
				Rewards:           t.activityRewardItems(row, "ActivityInviteItem"),
			}
		}
	}
	if rows, err := t.LoadSheet("ActivityInvite", "ActivityInviteQuest"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			var quests []ActivityInviteQuestDef
			for _, item := range t.listField(row, "ActivityInviteQuestPoolItem") {
				quests = append(quests, ActivityInviteQuestDef{
					AchieveID:  uint32(getInt32(item, "AchieveID")),
					CompleteID: uint32(getInt32(item, "CompleteID")),
					Rewards:    t.activityRewardItems(item, "ActivityInvitePoolRewardItem"),
				})
			}
			sort.Slice(quests, func(i, j int) bool { return quests[i].AchieveID < quests[j].AchieveID })
			t.ActivityInviteQuests[uint32(id)] = quests
		}
	}
}

func (t *Tables) activityRewardItems(row *dynamicpb.Message, field string) []RewardItem {
	var rewards []RewardItem
	for _, item := range t.listField(row, protoreflect.Name(field)) {
		itemID := getInt32(item, "ItemID")
		count := getInt32(item, "ItemNum")
		if itemID <= 0 || count <= 0 {
			continue
		}
		rewards = append(rewards, RewardItem{ItemID: uint32(itemID), Count: uint32(count)})
	}
	return rewards
}

// Activity 返回指定主表 ID 的活动定义
//
// Activity returns the activity definition for one main sheet ID
func (t *Tables) Activity(id uint32) (ActivityDef, bool) {
	if t == nil {
		return ActivityDef{}, false
	}
	def, ok := t.Activities[id]
	return def, ok
}

// ActivitySign 返回指定签到活动配置
//
// ActivitySign returns the config for one sign-in activity
func (t *Tables) ActivitySign(id uint32) (ActivitySignDef, bool) {
	if t == nil {
		return ActivitySignDef{}, false
	}
	def, ok := t.ActivitySigns[id]
	return def, ok
}

// ActivityQuest 返回指定活动任务配置
//
// ActivityQuest returns the config for one activity quest
func (t *Tables) ActivityQuest(id uint32) (ActivityQuestDef, bool) {
	if t == nil {
		return ActivityQuestDef{}, false
	}
	def, ok := t.ActivityQuests[id]
	return def, ok
}

// ActivityQuestProgressRewards 返回指定活动任务进度奖励表
//
// ActivityQuestProgressRewards returns the progress reward sheet for one activity quest
func (t *Tables) ActivityQuestProgressRewards(id uint32) ([]ActivityQuestProgressRewardDef, bool) {
	if t == nil {
		return nil, false
	}
	rewards, ok := t.ActivityQuestRewards[id]
	return rewards, ok
}

// ActivityRegular 返回指定常规活动配置
//
// ActivityRegular returns the config for one regular activity
func (t *Tables) ActivityRegular(id uint32) (ActivityRegularDef, bool) {
	if t == nil {
		return ActivityRegularDef{}, false
	}
	def, ok := t.ActivityRegulars[id]
	return def, ok
}

// ActivityRegularPool 返回指定常规活动奖池
//
// ActivityRegularPool returns the achievement pool for one regular activity pool ID
func (t *Tables) ActivityRegularPool(id uint32) ([]ActivityRegularAchieveDef, bool) {
	if t == nil {
		return nil, false
	}
	pool, ok := t.ActivityRegularPools[id]
	return pool, ok
}

// ActivityTurntable 返回指定活动转盘配置
//
// ActivityTurntable returns the config for one activity turntable
func (t *Tables) ActivityTurntable(id uint32) (ActivityTurntableDef, bool) {
	if t == nil {
		return ActivityTurntableDef{}, false
	}
	def, ok := t.ActivityTurntables[id]
	return def, ok
}

// ActivityTurntablePool 返回指定转盘奖池
//
// ActivityTurntablePool returns the prize pool for one turntable pool ID
func (t *Tables) ActivityTurntablePool(id uint32) ([]ActivityTurntablePoolItemDef, bool) {
	if t == nil {
		return nil, false
	}
	pool, ok := t.ActivityTurntablePools[id]
	return pool, ok
}

// ActivityTurntableReward 返回指定转盘累计奖励配置
//
// ActivityTurntableReward returns the cumulative reward config for one turntable
func (t *Tables) ActivityTurntableReward(id uint32) (ActivityTurntableRewardDef, bool) {
	if t == nil {
		return ActivityTurntableRewardDef{}, false
	}
	def, ok := t.ActivityTurntableRewards[id]
	return def, ok
}

// ActivityGift 返回指定活动礼包配置
//
// ActivityGift returns the config for one activity gift
func (t *Tables) ActivityGift(id uint32) (ActivityGiftDef, bool) {
	if t == nil {
		return ActivityGiftDef{}, false
	}
	def, ok := t.ActivityGifts[id]
	return def, ok
}

// ActivityInvite 返回指定邀请活动配置
//
// ActivityInvite returns the config for one invite activity
func (t *Tables) ActivityInvite(id uint32) (ActivityInviteDef, bool) {
	if t == nil {
		return ActivityInviteDef{}, false
	}
	def, ok := t.ActivityInvites[id]
	return def, ok
}

// ActivityInviteQuestPool 返回指定邀请活动任务链
//
// ActivityInviteQuestPool returns the quest chain for one invite quest group ID
func (t *Tables) ActivityInviteQuestPool(id uint32) ([]ActivityInviteQuestDef, bool) {
	if t == nil {
		return nil, false
	}
	quests, ok := t.ActivityInviteQuests[id]
	return quests, ok
}

// ActiveActivities 返回在给定时间处于有效时间窗内的活动，并按主表 ID 升序排列
// 空开始或结束时间表示对应方向没有限制，非空时间格式错误的活动不纳入结果
//
// ActiveActivities returns activities inside their valid time window at the given time, sorted by main sheet ID
// Empty opening or closing bounds have no limit on that side, while malformed non-empty bounds are excluded
func (t *Tables) ActiveActivities(now time.Time) []ActivityDef {
	return t.ActiveActivitiesOfTypes(now)
}

// ActiveActivitiesOfTypes 返回在给定时间有效且匹配任一活动类型的主表记录
// 不传类型时返回全部有效活动，传入的类型按客户端 EActivityType 数值表示
//
// ActiveActivitiesOfTypes returns valid main rows matching any requested client EActivityType value at the given time
// An empty type list returns every valid activity
func (t *Tables) ActiveActivitiesOfTypes(now time.Time, types ...int32) []ActivityDef {
	if t == nil {
		return nil
	}
	allowed := make(map[int32]bool, len(types))
	for _, activityType := range types {
		allowed[activityType] = true
	}
	out := make([]ActivityDef, 0)
	for _, def := range t.Activities {
		if len(allowed) > 0 && !allowed[def.NewActivityType] {
			continue
		}
		if activityWindowContains(def, now) {
			out = append(out, def)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// activityForcedOpenFrom/To 是纪念服强制开放窗口，覆盖活动表自带的开闭时间
// 活动表里绝大多数排期落在停服日期之后，按表内时间判定会让玩家看不到这些内容
//
// activityForcedOpenFrom/To is the memorial server forced open window that overrides the persisted activity schedule
// Most rows are scheduled past the shutdown date, so judging by the persisted window would hide them from players
var (
	activityForcedOpenFrom = time.Date(2026, 1, 1, 0, 0, 0, 0, activityTableTimeZone)
	activityForcedOpenTo   = time.Date(2077, 1, 1, 0, 0, 0, 0, activityTableTimeZone)
)

// ActivityOpenWindowMillis 返回强制开放窗口的 Unix 毫秒上下界
// 活动快照下发该窗口而不是表内时间，使客户端显示的活动时间与筛选结果保持一致
//
// ActivityOpenWindowMillis returns the forced open window bounds in Unix milliseconds
// Activity snapshots carry this window instead of the persisted time so the displayed range matches the filtering result
func ActivityOpenWindowMillis() (openMS, closeMS int64) {
	return activityForcedOpenFrom.UnixMilli(), activityForcedOpenTo.UnixMilli()
}

// activityWindowContains 判定活动在给定时刻是否开放
// 纪念服忽略活动表自带的时间窗，统一按强制开放窗口判定，解析失败的表内时间不再参与筛选
//
// activityWindowContains reports whether an activity is open at the given instant
// The memorial server ignores the persisted window and judges by the forced window, so unparsable table times no longer filter anything
func activityWindowContains(_ ActivityDef, now time.Time) bool {
	return !now.Before(activityForcedOpenFrom) && !now.After(activityForcedOpenTo)
}

// ActivityTimeMillis 将活动表的 UTC+8 日期时间转换为 Unix 毫秒，空时间返回零值
// 官服活动时间戳按固定 UTC+8 解释，不使用部署主机所在时区
//
// ActivityTimeMillis converts a UTC+8 activity table timestamp to Unix milliseconds, returning zero for an empty value
// Official activity timestamps use a fixed UTC+8 offset rather than the deployment host time zone
func ActivityTimeMillis(value string) int64 {
	if value == "" {
		return 0
	}
	parsed, err := time.ParseInLocation(activityTimeLayout, value, activityTableTimeZone)
	if err != nil {
		return 0
	}
	return parsed.UnixMilli()
}

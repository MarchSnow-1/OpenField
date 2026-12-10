// 本文件实现生活技能（烹饪/制作/手工/缝纫/钓鱼）、宠物系统（捕捉/改名/分解/出战）、好友与名片查询以及场景社交交互协议
// 生活等级、宠物仓库与好友关系以 JSON 持久化到统一存储接口的 player_kv（namespace="life_social"）
//
// This file implements life skills (cooking/making/handicraft/sewing/fishing), pets (capture/rename/decompose/equip), friends/profile lookup, and scene social interactions
// Life levels, pet inventory, and friend lists are persisted as JSON in player_kv (namespace="life_social") via store.Store
package game

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"openfield/internal/netx"
	"openfield/internal/store"
)

const (
	lifeSocialNamespace = "life_social"
	lifeSocialStoreKey  = "state_json"

	// 宠物仓库容量上限用于 4538 PetWarehouseLimitNotice 的 warehouse_limit 字段
	// The pet warehouse capacity feeds the warehouse_limit field of the 4538 PetWarehouseLimitNotice
	petWarehouseLimit uint32 = 100

	// 宠物性格与资质编号取自 Pet.Nature 与 Pet.Completeness 子表，合法区间与默认模板编号与表内 ID 保持一致
	// 静态表缺失或没有合法行时使用默认模板编号，避免把 Rarity 或道具编号当成性格与资质编号下发
	//
	// Pet nature and completeness IDs come from the Pet.Nature and Pet.Completeness sheets, with ranges and defaults matching table IDs
	// When tables are missing or lack a legal row, default template IDs are used instead of sending rarity or item IDs as nature and completeness IDs
	petNatureIDMin           uint32 = 110
	petNatureIDMax           uint32 = 153
	defaultPetNatureID       uint32 = 110
	petCompletenessIDMin     uint32 = 100000
	petCompletenessIDMax     uint32 = 100050
	defaultPetCompletenessID uint32 = 100000

	// 玩家名片展示编号的默认值取自 Item.bytes 与 Head.bytes 中的基础项，零编号会让客户端按缺失资源回退到白色问号占位图
	// Default player-card display IDs come from base entries in Item.bytes and Head.bytes, because zero IDs make the client fall back to a white question-mark placeholder
	defaultDisplayHead            uint32 = 9005
	defaultDisplayBadge           uint32 = 5000
	defaultDisplayPhoneBackground uint32 = 8001
	defaultDisplayPhoneCase       uint32 = 7000
	defaultDisplayAvatarFrame     uint32 = 7247
)

// normalizeDisplayFields 为玩家名片展示编号补默认有效值，零编号会让客户端加载图标失败并渲染白色问号占位图
// normalizeDisplayFields fills valid defaults for player-card display IDs, because zero IDs make the client fail to load an icon and render a white question-mark placeholder
func normalizeDisplayFields(head, phoneBackground, phoneCase uint32) (uint32, uint32, uint32) {
	if head == 0 {
		head = defaultDisplayHead
	}
	if phoneBackground == 0 {
		phoneBackground = defaultDisplayPhoneBackground
	}
	if phoneCase == 0 {
		phoneCase = defaultDisplayPhoneCase
	}
	return head, phoneBackground, phoneCase
}

// PetIntegrityState 记录宠物单条资质数据，attr 为 PetAttribute 枚举名
//
// PetIntegrityState stores one pet attribute value, with attr holding a PetAttribute enum name
type PetIntegrityState struct {
	Attr  string `json:"attr"`
	Value uint32 `json:"value"`
}

// PetState 记录玩家拥有的单只宠物实例，字段与 4540 PetInstance 描述符逐一对应
//
// PetState stores one captured pet instance with fields mapped one-to-one to the 4540 PetInstance descriptor
type PetState struct {
	ItemID       uint32              `json:"item_id"`
	InstanceID   uint32              `json:"instance_id"`
	Name         string              `json:"name"`
	Level        uint32              `json:"level"`
	NatureID     uint32              `json:"nature_id"`
	SpecialColor bool                `json:"special_color"`
	IntegrityID  uint32              `json:"integrity_id"`
	Integrity    []PetIntegrityState `json:"integrity"`
	Star         uint32              `json:"star"`
	CatchSceneID uint32              `json:"catch_scene_id"`
	CatchAreaID  uint32              `json:"catch_area_id"`
	CatchTime    int64               `json:"catch_time"`
	Size         uint32              `json:"size"`
	Weight       uint32              `json:"weight"`
	BadgeID      uint32              `json:"badge_id"`
	BadgeIDs     []uint32            `json:"badge_ids"`
	PetID        uint32              `json:"pet_id"`
}

// toProtoMap 按描述符字段名构造 PetInstance 载荷，数组字段输出空数组而非 nil 以便 protojson 序列化
//
// toProtoMap builds a PetInstance payload using descriptor field names and emits empty arrays instead of nil for repeated fields
func (p PetState) toProtoMap() map[string]any {
	integrity := make([]map[string]any, 0, len(p.Integrity))
	for _, row := range p.Integrity {
		integrity = append(integrity, map[string]any{"attr": row.Attr, "value": row.Value})
	}
	badgeIDs := make([]uint32, 0, len(p.BadgeIDs))
	badgeIDs = append(badgeIDs, p.BadgeIDs...)
	return map[string]any{
		"itemId":       p.ItemID,
		"instance_id":  p.InstanceID,
		"name":         p.Name,
		"level":        p.Level,
		"natureId":     p.NatureID,
		"specialColor": p.SpecialColor,
		"integrityId":  p.IntegrityID,
		"integrity":    integrity,
		"star":         p.Star,
		"catchSceneId": p.CatchSceneID,
		"catchAreaId":  p.CatchAreaID,
		"catchTime":    p.CatchTime,
		"size":         p.Size,
		"weight":       p.Weight,
		"badgeId":      p.BadgeID,
		"badgeIds":     badgeIDs,
	}
}

// petConfigure 表示从 Pet.bytes 的 PetConfigure 行中提取的捕获与分解参数
//
// petConfigure holds capture and decompose parameters extracted from a PetConfigure row in Pet.bytes
type petConfigure struct {
	ItemID        uint32
	HP            uint32
	Attributes    []PetIntegrityState
	Rarity        uint32
	ReleaseReward []uint32
	SpecialColor  bool
}

// petAttributeNames 按 descriptor 中 PetAttribute 枚举顺序映射 PetConfigure 的六项基础属性
//
// petAttributeNames maps the six PetConfigure base attributes in PetAttribute enum order from the descriptor
var petAttributeNames = []string{
	"PetAttribute_HP", "PetAttribute_Pow", "PetAttribute_Str",
	"PetAttribute_Int", "PetAttribute_Dex", "PetAttribute_Luc",
}

// loadPetConfigure 按 MonsterID 在 Pet.bytes 中查找配置，未加载静态表或查不到时返回 ok=false
//
// loadPetConfigure looks up Pet.bytes configuration by MonsterID and returns ok=false when tables are unavailable or no row matches
func (e *Engine) loadPetConfigure(monsterID uint32) (petConfigure, bool) {
	cfg := petConfigure{}
	if e.tables == nil || monsterID == 0 {
		return cfg, false
	}
	rows, err := e.tables.LoadSheet("Pet", "Pet")
	if err != nil {
		return cfg, false
	}
	for _, row := range rows {
		fields := row.Descriptor().Fields()
		getI32 := func(name protoreflect.Name) int32 {
			fd := fields.ByName(name)
			if fd == nil || fd.Kind() != protoreflect.Int32Kind {
				return 0
			}
			return int32(row.Get(fd).Int())
		}
		if uint32(getI32("MonsterID")) != monsterID {
			continue
		}
		cfg.ItemID = uint32(getI32("ID"))
		cfg.Rarity = uint32(getI32("Rarity"))
		cfg.SpecialColor = getI32("NewSpecialFeature") != 0
		values := []int32{
			getI32("Hp"), getI32("Pow"), getI32("Str"),
			getI32("Int"), getI32("Dex"), getI32("Luc"),
		}
		for i, value := range values {
			if value > 0 && i < len(petAttributeNames) {
				cfg.Attributes = append(cfg.Attributes, PetIntegrityState{Attr: petAttributeNames[i], Value: uint32(value)})
			}
		}
		if fd := fields.ByName("ReleaseReward"); fd != nil && fd.IsList() && fd.Kind() == protoreflect.Int32Kind {
			list := row.Get(fd).List()
			for i := 0; i < list.Len(); i++ {
				if id := uint32(list.Get(i).Int()); id != 0 {
					cfg.ReleaseReward = append(cfg.ReleaseReward, id)
				}
			}
		}
		return cfg, cfg.ItemID != 0
	}
	return cfg, false
}

// loadPetTemplateID 从指定 Pet 子表读取合法区间内最小的模板编号，表缺失或没有合法行时返回回退编号
// 按最小编号读取让同一份静态表对所有新宠物给出确定结果，避免遍历 map 时结果不稳定
//
// loadPetTemplateID reads the smallest legal template ID in the given Pet sheet and returns the fallback when the table is missing or has no legal row
// Picking the smallest ID keeps the result deterministic for every new pet instead of depending on map iteration order
func (e *Engine) loadPetTemplateID(sheet string, minID, maxID, fallback uint32) uint32 {
	if e.tables == nil {
		return fallback
	}
	rows, err := e.tables.LoadSheet("Pet", sheet)
	if err != nil {
		return fallback
	}
	best := uint32(0)
	for id := range rows {
		if id < 0 {
			continue
		}
		idU32 := uint32(id)
		if idU32 < minID || idU32 > maxID {
			continue
		}
		if best == 0 || idU32 < best {
			best = idU32
		}
	}
	if best == 0 {
		return fallback
	}
	return best
}

// LifeSocialState 聚合玩家生活等级、宠物仓库、出战宠物与好友列表
//
// LifeSocialState holds persisted life skill levels, pets, active pet ID, and friend IDs
type LifeSocialState struct {
	LifeLevels  map[string]uint32 `json:"life_levels"`
	NextPetID   uint32            `json:"next_pet_id"`
	ActivePetID uint32            `json:"active_pet_id"`
	Pets        []PetState        `json:"pets"`
	Friends     []uint32          `json:"friends"`
	Blacklist   []uint32          `json:"blacklist"`
}

func (e *Engine) loadLifeSocial(pid uint32) LifeSocialState {
	st := LifeSocialState{
		LifeLevels: make(map[string]uint32),
		NextPetID:  100,
	}
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, lifeSocialNamespace, lifeSocialStoreKey); err == nil && raw != "" {
			if err := json.Unmarshal([]byte(raw), &st); err == nil {
				if st.LifeLevels == nil {
					st.LifeLevels = make(map[string]uint32)
				}
				if st.NextPetID < 100 {
					st.NextPetID = 100
				}
			}
		}
	}
	return st
}

func (e *Engine) saveLifeSocial(pid uint32, st LifeSocialState) {
	if e.store == nil || pid == 0 {
		return
	}
	if raw, err := json.Marshal(st); err == nil {
		_ = e.store.SetArchiveKV(context.Background(), pid, lifeSocialNamespace, lifeSocialStoreKey, string(raw))
	}
}

func (e *Engine) handlePetCapture(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	monsterID := readUint32Field(req, "monster_id")
	if monsterID == 0 {
		_ = sess.SendJSON(4532, pkt.Head.PacketID, map[string]any{
			"status":  "StatusCode_BAD_REQ",
			"success": false,
			"items":   []map[string]any{},
		})
		return
	}
	conf, ok := e.loadPetConfigure(monsterID)
	if !ok {
		_ = sess.SendJSON(4532, pkt.Head.PacketID, map[string]any{
			"status":  "StatusCode_CFG_NOT_FOUND",
			"success": false,
			"items":   []map[string]any{},
		})
		return
	}

	// 捕捉成功时按 Pet.bytes 配置初始化完整实例，并随 4532 返回空 items 占位
	// 静态表未加载或 MonsterID 无对应行时直接拒绝，避免凭空生成宠物
	// 性格与资质编号从 Pet.Nature 与 Pet.Completeness 子表读取合法模板 ID，表缺失时回退默认值
	//
	// A successful capture initializes the full instance from Pet.bytes and returns an empty items placeholder in 4532
	// When tables are unavailable or no row matches MonsterID, the capture is rejected instead of fabricating a pet
	// Nature and completeness IDs come from legal Pet.Nature and Pet.Completeness templates, falling back to defaults when tables are missing
	e.invMu.Lock()
	st := e.loadLifeSocial(pid)
	st.NextPetID++
	pet := PetState{
		ItemID:       conf.ItemID,
		InstanceID:   st.NextPetID,
		PetID:        monsterID,
		Name:         "Pet",
		Level:        1,
		NatureID:     e.loadPetTemplateID("Nature", petNatureIDMin, petNatureIDMax, defaultPetNatureID),
		SpecialColor: conf.SpecialColor,
		IntegrityID:  e.loadPetTemplateID("Completeness", petCompletenessIDMin, petCompletenessIDMax, defaultPetCompletenessID),
		Integrity:    conf.Attributes,
		Star:         conf.Rarity,
		CatchTime:    time.Now().UnixMilli(),
		BadgeID:      0,
	}
	if area := readUint32Field(req, "catch_area_id"); area != 0 {
		pet.CatchAreaID = area
	}
	st.Pets = append(st.Pets, pet)
	e.saveLifeSocial(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(4532, pkt.Head.PacketID, map[string]any{
		"status":  "StatusCode_OK",
		"success": true,
		"items":   []map[string]any{},
	})
	e.pushPetWarehouseLimit(sess)
}

// pushPetWarehouseLimit 向玩家推送宠物仓库容量上限通知，字段取自服务端统一常量
// pushPetWarehouseLimit sends the pet warehouse capacity notice to the player using the shared server-side constant
func (e *Engine) pushPetWarehouseLimit(sess *netx.Session) {
	_ = sess.SendJSON(4538, 0, map[string]any{
		"status":          "StatusCode_OK",
		"warehouse_limit": petWarehouseLimit,
	})
}

func (e *Engine) handlePetRename(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	instID := readUint32Field(req, "pet_instance_id")
	name, _ := req["name"].(string)

	e.invMu.Lock()
	st := e.loadLifeSocial(pid)
	for i := range st.Pets {
		if st.Pets[i].InstanceID == instID {
			st.Pets[i].Name = name
			break
		}
	}
	e.saveLifeSocial(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(4534, pkt.Head.PacketID, map[string]any{
		"status":          "StatusCode_OK",
		"pet_instance_id": instID,
		"name":            name,
	})
}

func (e *Engine) handlePetDecompose(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	rmSet := map[uint32]bool{}
	if list, ok := req["pet_instance_ids"].([]any); ok {
		for _, v := range list {
			if n, ok := v.(float64); ok && n > 0 {
				rmSet[uint32(n)] = true
			}
		}
	}

	// 只有仓库中真实存在的实例才被移除和结算奖励，重复编号按一次结算
	// 分解产出按 Pet.bytes 的 ReleaseReward 发放，未加载静态表时不发硬编码奖励
	//
	// Only instances actually present in the inventory are removed and rewarded, with duplicate IDs counted once
	// Decompose rewards follow Pet.bytes ReleaseReward and no hardcoded grant is made when tables are unavailable
	e.invMu.Lock()
	st := e.loadLifeSocial(pid)
	kept := make([]PetState, 0, len(st.Pets))
	removed := make([]PetState, 0, len(rmSet))
	removeIDs := make([]uint32, 0, len(rmSet))
	for _, p := range st.Pets {
		if rmSet[p.InstanceID] {
			removed = append(removed, p)
			removeIDs = append(removeIDs, p.InstanceID)
			delete(rmSet, p.InstanceID)
			if st.ActivePetID == p.InstanceID {
				st.ActivePetID = 0
			}
			continue
		}
		kept = append(kept, p)
	}
	st.Pets = kept
	e.saveLifeSocial(pid, st)
	e.invMu.Unlock()

	rewards := make([]map[string]any, 0)
	granted := map[uint32]int64{}
	for _, p := range removed {
		conf, ok := e.loadPetConfigure(p.PetID)
		if !ok {
			continue
		}
		for _, itemID := range conf.ReleaseReward {
			granted[itemID]++
		}
	}
	for itemID, count := range granted {
		if _, _, err := e.GrantItem(pid, itemID, count); err == nil {
			rewards = append(rewards, e.buildSinglePackItem(itemID, count))
		}
	}
	_ = sess.SendJSON(4536, pkt.Head.PacketID, map[string]any{
		"status":           "StatusCode_OK",
		"pet_instance_ids": removeIDs,
		"items":            rewards,
	})
}

func (e *Engine) handleGetPet(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	startIdx := readUint32Field(req, "startIndex")
	endIdx := readUint32Field(req, "endIndex")

	st := e.loadLifeSocial(pid)
	s, end := sliceBounds(len(st.Pets), startIdx, endIdx)
	out := make([]map[string]any, 0, end-s)
	for _, p := range st.Pets[s:end] {
		out = append(out, p.toProtoMap())
	}
	_ = sess.SendJSON(4540, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"pets":     out,
		"totalNum": uint32(len(st.Pets)),
		"endIndex": uint32(end),
	})
	e.pushPetWarehouseLimit(sess)
}

// PetInstanceFor1006 返回登录主数据下发的当前宠物实例编号
// 仅当该实例仍存在于宠物列表时返回，避免下发悬空编号让客户端取到空模型
//
// PetInstanceFor1006 returns the active pet instance id sent with the login main data
// It only returns an id that still exists in the pet list, so the client cannot be pointed at a missing model
func (e *Engine) PetInstanceFor1006(pid uint32) uint32 {
	st := e.loadLifeSocial(pid)
	if st.ActivePetID == 0 {
		return 0
	}
	for _, pet := range st.Pets {
		if pet.InstanceID == st.ActivePetID {
			return st.ActivePetID
		}
	}
	return 0
}

func (e *Engine) handleChangePet(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	instID := readUint32Field(req, "pet_instance_id")

	e.invMu.Lock()
	st := e.loadLifeSocial(pid)
	st.ActivePetID = instID
	e.saveLifeSocial(pid, st)
	e.invMu.Unlock()

	_ = sess.SendJSON(4542, pkt.Head.PacketID, map[string]any{
		"status":          "StatusCode_OK",
		"pet_instance_id": instID,
	})
}

// findStoredPlayer 按搜索词查找真实存在的玩家档案，纯数字先按玩家编号精确查找，未命中再按昵称或账号名匹配
//
// findStoredPlayer looks up a real persisted player profile, trying a numeric player ID first and then a nickname or username match
func (e *Engine) findStoredPlayer(args string) *store.PlayerProfile {
	if e.store == nil || args == "" {
		return nil
	}
	ctx := context.Background()
	if id, err := strconv.ParseUint(args, 10, 32); err == nil && id != 0 {
		if p, err := e.store.GetPlayer(ctx, uint32(id)); err == nil && p != nil {
			return p
		}
	}
	accounts, err := e.store.ListAccounts(ctx)
	if err != nil {
		return nil
	}
	want := strings.ToLower(strings.TrimSpace(args))
	for _, acc := range accounts {
		if acc == nil {
			continue
		}
		p, err := e.store.GetPlayer(ctx, acc.UID)
		if err != nil || p == nil {
			continue
		}
		if p.PlayerName != "" && strings.EqualFold(p.PlayerName, want) {
			return p
		}
		if acc.Username != "" && strings.EqualFold(acc.Username, want) {
			return p
		}
	}
	return nil
}

// buildPlayerBrief 用真实档案构造 PlayerBriefInfo，字段名与描述集保持一致，不包含伪造数据
//
// buildPlayerBrief builds a PlayerBriefInfo from a real profile using descriptor field names without fabricated data
func (e *Engine) buildPlayerBrief(p *store.PlayerProfile) map[string]any {
	_, online := e.getOnlineSession(p.PlayerID)
	charID := DefaultStarterCharID
	if team := e.loadTeam(p.PlayerID); team.Char1 != 0 {
		charID = team.Char1
	}
	head, phoneBackground, phoneCase := normalizeDisplayFields(p.Head, p.PhoneBackground, p.PhoneCase)
	return map[string]any{
		"playerId":        p.PlayerID,
		"nickName":        p.PlayerName,
		"level":           p.Level,
		"head":            head,
		"lastLoginTime":   strconv.FormatInt(p.RegisterTime, 10),
		"teamLeaderBadge": uint32(defaultDisplayBadge),
		"sex":             sexEnumName(p.Sex),
		"phoneBackground": phoneBackground,
		"isOnline":        online,
		"sign":            p.Sign,
		"characterId":     charID,
		"playerLabel":     p.PlayerID,
		"birthday":        p.Birthday,
		"avatar_frame":    uint32(defaultDisplayAvatarFrame),
		"phone_case":      phoneCase,
	}
}

// handleFriendSearch 处理 1727 好友搜索请求，仅返回真实存在的玩家，查不到时回未找到状态码且不附带假资料
//
// handleFriendSearch handles the 1727 friend search request, returning only real players and a not-found status without fabricated data
func (e *Engine) handleFriendSearch(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	args, _ := req["searchArgs"].(string)
	profile := e.findStoredPlayer(args)
	if profile == nil {
		_ = sess.SendJSON(1728, pkt.Head.PacketID, map[string]any{
			"status":       "StatusCode_PLAYER_NOT_FOUND",
			"friendStatus": uint32(0),
		})
		return
	}
	pid, _ := sess.PlayerInfo()
	mySt := e.loadSocialExt(pid)
	targetSt := e.loadSocialExt(profile.PlayerID)
	friendStatus := uint32(0)
	if mySt.Blocked[profile.PlayerID] || targetSt.Blocked[pid] {
		friendStatus = 3
	} else if mySt.Friends[profile.PlayerID] {
		friendStatus = 2
	} else if targetSt.Applies[pid] {
		friendStatus = 1
	}
	_ = sess.SendJSON(1728, pkt.Head.PacketID, map[string]any{
		"status":       "StatusCode_OK",
		"data":         e.buildPlayerBrief(profile),
		"friendStatus": friendStatus,
	})
}

// buildOtherPlayerInfo 用真实档案构造他人名片，isOnline 仅取自实时会话表，lastLoginTime 取自档案里的持久化时间
// 把 lastLoginTime 写成当前时间会让离线好友看起来刚登录，因此这里不生成伪造的活跃时间
//
// buildOtherPlayerInfo builds another player's card from real profile data, deriving isOnline only from the live session table and lastLoginTime from persisted profile time
// Writing the current time into lastLoginTime would make an offline friend look recently active, so no fabricated activity time is generated here
func (e *Engine) buildOtherPlayerInfo(targetPID uint32) map[string]any {
	// 内置虚拟好友使用固定资料，不读取也不创建玩家档案，避免打开名片时落库出虚假账号
	//
	// The built-in virtual friend uses fixed profile data and neither reads nor creates a player profile, so opening its card never persists a fake account
	if isVirtualFriendPID(targetPID) {
		return e.virtualFriendBrief()
	}
	prof := e.loadOrCreateProfile(targetPID, fmt.Sprintf("Player_%d", targetPID))
	_, online := e.getOnlineSession(targetPID)
	charID := DefaultStarterCharID
	if team := e.loadTeam(targetPID); team.Char1 != 0 {
		charID = team.Char1
	}
	head, phoneBackground, phoneCase := normalizeDisplayFields(prof.Head, prof.PhoneBackground, prof.PhoneCase)
	return map[string]any{
		"playerId":        prof.PlayerID,
		"nickName":        prof.PlayerName,
		"level":           prof.Level,
		"head":            head,
		"isOnline":        online,
		"lastLoginTime":   strconv.FormatInt(prof.RegisterTime, 10),
		"sex":             sexEnumName(prof.Sex),
		"teamLeaderBadge": uint32(defaultDisplayBadge),
		"phoneBackground": phoneBackground,
		"sign":            prof.Sign,
		"characterId":     charID,
		"createTime":      uint32(prof.RegisterTime),
		"playerLabel":     prof.PlayerID,
		"accountType":     int32(16666),
		"birthday":        prof.Birthday,
		"avatarFrame":     uint32(defaultDisplayAvatarFrame),
		"phoneCase":       phoneCase,
	}
}

func (e *Engine) handleFriendList(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	listType, _ := req["type"].(string)
	st := e.loadSocialExt(pid)

	// 好友申请列表合并收到的申请与发出的申请，发出的申请由 SentApplies 双向索引维护
	// 客户端用权威枚举 FriendListType_APPLY 查询全部申请，APPLY_MY 仅返回发出的申请
	//
	// The apply list merges incoming and outgoing requests, with outgoing ones tracked in SentApplies
	// Clients use the canonical FriendListType_APPLY enum for all requests and APPLY_MY for outgoing ones only
	var source map[uint32]bool
	injectVirtual := false
	switch listType {
	case "FriendListType_APPLY":
		source = make(map[uint32]bool, len(st.Applies)+len(st.SentApplies))
		for fid := range st.Applies {
			source[fid] = true
		}
		for fid := range st.SentApplies {
			source[fid] = true
		}
	case "FriendListType_APPLY_MY", "4":
		source = st.SentApplies
	case "FriendListType_BLACK":
		source = st.Blocked
	default:
		source = st.Friends
		// 内置虚拟好友在默认好友列表中排在最前，且不写入 social_ext，避免把虚拟编号持久化成真实好友关系
		//
		// The built-in virtual friend is listed first in the default friend list without touching social_ext, so the virtual ID never becomes a persisted friendship
		injectVirtual = true
	}

	ids := friendListIDs(source, injectVirtual)

	// FriendBriefInfo 的主体字段名为 info，亲密度字段名为 friend_intimacy
	// 写错的名称会被 EncodeJSON 的 DiscardUnknown 静默丢弃，导致好友列表空白
	//
	// FriendBriefInfo carries the brief profile under info and intimacy under friend_intimacy
	// Wrong names are silently dropped by EncodeJSON DiscardUnknown, leaving the friend list blank
	out := make([]map[string]any, 0, len(ids))
	for _, fid := range ids {
		out = append(out, map[string]any{
			"info":            e.buildOtherPlayerInfo(fid),
			"friend_intimacy": st.Intimacy[fid],
		})
	}
	_ = sess.SendJSON(1740, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"info":   out,
	})
}

func (e *Engine) handleOtherPlayerInfo(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	targetPID := readUint32Field(req, "playerId")

	// 虚拟好友的名片固定为好友状态，亲密度为 0，读取时既不查好友存档也不创建玩家档案
	//
	// The virtual friend's card is always in the friend state with zero intimacy, and this read path neither loads friend archives nor creates a player profile
	if isVirtualFriendPID(targetPID) {
		_ = sess.SendJSON(1966, pkt.Head.PacketID, map[string]any{
			"status":            "StatusCode_OK",
			"otherInfo":         e.virtualFriendBrief(),
			"friendStatus":      uint32(2),
			"alias":             "",
			"friend_tag":        uint32(0),
			"friend_background": uint32(0),
			"friend_intimacy":   uint32(0),
		})
		return
	}

	mySt := e.loadSocialExt(pid)
	targetSt := e.loadSocialExt(targetPID)
	friendStatus := uint32(0)
	if mySt.Blocked[targetPID] || targetSt.Blocked[pid] {
		friendStatus = 3
	} else if mySt.Friends[targetPID] {
		friendStatus = 2
	} else if targetSt.Applies[pid] {
		friendStatus = 1
	}

	// OtherPlayerInfoRsp 顶层亲密度的权威字段名为 friend_intimacy
	// 沿用与 descriptor 一致的字段名，避免不同 protojson 版本对驼峰写法的解析差异
	//
	// OtherPlayerInfoRsp carries top-level intimacy under friend_intimacy
	// Matching the descriptor name avoids protojson camelCase handling differences across versions
	_ = sess.SendJSON(1966, pkt.Head.PacketID, map[string]any{
		"status":            "StatusCode_OK",
		"otherInfo":         e.buildOtherPlayerInfo(targetPID),
		"friendStatus":      friendStatus,
		"alias":             "",
		"friend_tag":        uint32(0),
		"friend_background": uint32(0),
		"friend_intimacy":   mySt.Intimacy[targetPID],
	})
}

func (e *Engine) handleSceneInterActionPlayStatus(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	_ = sess.SendJSON(1920, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})

	sc, ch := sess.Location()
	// 1919.pushType 的 InterActionPushType_AddKeepingStatus(2) 表示持久姿态，缓存后供 1016.status 与晚入场 1922 使用
	// RemovingStatus(3)、id 为 0 及其他瞬时推送都清除缓存，避免旧姿态残留在后续场景快照中
	//
	// 1919.pushType value InterActionPushType_AddKeepingStatus(2) marks a persistent pose, cached for 1016.status and late-join 1922 replay
	// RemovingStatus(3), a zero status ID, and transient pushes all clear the cache so a stale pose never leaks into later snapshots
	status, _ := req["actionStatus"].(map[string]any)
	pushType := req["pushType"]
	if isKeepingActionStatusPushType(pushType) && readUint32Field(status, "id") != 0 {
		e.scenes.SetKeptActionStatus(sc, ch, pid, status, pushType)
	} else {
		e.scenes.ClearKeptActionStatus(sc, ch, pid)
	}
	peers := e.scenes.Peers(sc, ch, 0)
	if len(peers) > 0 {
		notice := map[string]any{
			"status":       "StatusCode_OK",
			"actionStatus": req["actionStatus"],
			"pushType":     req["pushType"],
			"playerId":     pid,
		}
		for _, peer := range peers {
			_ = peer.SendJSON(1922, 0, notice)
		}
	}
}

// isKeepingActionStatusPushType 判断 1919 的 pushType 是否为 AddKeepingStatus，兼容枚举名、数字字符串与数值三种编码
//
// isKeepingActionStatusPushType reports whether a 1919 pushType is AddKeepingStatus, accepting enum names, numeric strings, and numbers
func isKeepingActionStatusPushType(v any) bool {
	switch value := v.(type) {
	case string:
		return value == "2" || value == "InterActionPushType_AddKeepingStatus" || value == "AddKeepingStatus"
	case float64:
		return int(value) == 2
	case int:
		return value == 2
	case uint32:
		return value == 2
	}
	return false
}

func (e *Engine) handleClap(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	isCancel, _ := req["isCancel"].(bool)
	moveID := readUint32Field(req, "movementId")
	_ = sess.SendJSON(2000, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"movementId": moveID,
		"isCancel":   isCancel,
	})
}

func (e *Engine) handleThrowDice(sess *netx.Session, pkt netx.Packet) {
	_, name := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	diceID := readUint32Field(req, "diceId")
	pips := readUint32Field(req, "pips")
	_ = sess.SendJSON(2004, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	notice := map[string]any{
		"status":     "StatusCode_OK",
		"position":   req["position"],
		"pips":       pips,
		"playerName": name,
		"diceId":     diceID,
	}
	sceneID, channelID := sess.Location()
	peers := e.scenes.Peers(sceneID, channelID, 0)
	if len(peers) == 0 {
		_ = sess.SendJSON(2006, 0, notice)
		return
	}
	for _, peer := range peers {
		_ = peer.SendJSON(2006, 0, notice)
	}
}

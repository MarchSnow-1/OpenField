// 本文件把 1016 的挑战、谜题与旗标进度按当前场景归属反查配置
// 旗标战斗编号取 Flag.Flag 的 FlagGroupInfo.RelationID，场景归属取同一行的 SceneID
// 谜题与挑战的场景归属取资源路径的家族名，并与 Scene.SceneName 的 Assets/Scenes/<Family>/ 对齐
// 配置里查不到归属的编号不下发，登录自检据此只清理配置里不存在的编号
//
// This file reverse-maps 1016 challenge, riddle, and flag progress to owning scenes from config
// Flag battle IDs come from Flag.Flag FlagGroupInfo.RelationID, with the owner taken from the row SceneID
// Riddle and challenge owners come from the asset path family matched against Assets/Scenes/<Family>/ in Scene.SceneName
// IDs without a config owner are not emitted, and the login self-check uses the same map to drop only IDs absent from config
package game

import (
	"log"
	"strings"
	"sync"

	"google.golang.org/protobuf/reflect/protoreflect"

	"openfield/internal/gamedata"
)

// combatSceneOwners 保存三类进度编号到可下发场景集合的反查结果
// flags 的键是旗标战斗编号，riddles 与 challenges 的键是配置表主键
//
// combatSceneOwners holds reverse lookups from progress IDs to the scenes that may emit them
// Flags are keyed by flag battle ID while riddles and challenges use config row IDs
type combatSceneOwners struct {
	flags      map[uint32]map[uint32]bool
	flagTypes  map[uint32]int32
	riddles    map[uint32]map[uint32]bool
	challenges map[uint32]map[uint32]bool
}

var combatSceneOwnerCache struct {
	sync.RWMutex
	byTables map[*gamedata.Tables]combatSceneOwners
}

// combatSceneOwnersFor 返回当前静态表下三类进度的场景归属，首次访问扫表后按表实例缓存
// 表或子表缺失时返回空映射，调用方据此跳过对应编号并记录日志
//
// combatSceneOwnersFor returns scene ownership for the three progress kinds and caches the first scan by table instance
// Missing tables or sheets return empty maps so callers skip the matching IDs and log the drop
func combatSceneOwnersFor(e *Engine) combatSceneOwners {
	if e == nil || e.tables == nil {
		return combatSceneOwners{
			flags:      make(map[uint32]map[uint32]bool),
			flagTypes:  make(map[uint32]int32),
			riddles:    make(map[uint32]map[uint32]bool),
			challenges: make(map[uint32]map[uint32]bool),
		}
	}
	combatSceneOwnerCache.RLock()
	cached, ok := combatSceneOwnerCache.byTables[e.tables]
	combatSceneOwnerCache.RUnlock()
	if ok {
		return cached
	}
	owners := scanCombatSceneOwners(e.tables)
	combatSceneOwnerCache.Lock()
	if combatSceneOwnerCache.byTables == nil {
		combatSceneOwnerCache.byTables = make(map[*gamedata.Tables]combatSceneOwners)
	}
	combatSceneOwnerCache.byTables[e.tables] = owners
	combatSceneOwnerCache.Unlock()
	return owners
}

// scanCombatSceneOwners 从三张配置表构建编号到场景集合的反查映射
// Flag 行按 RelationID 关联旗标战斗编号，Challenge 优先用 SceneID 再用资源家族兜底，Riddle 只用资源家族
//
// scanCombatSceneOwners builds reverse maps from config rows to scene sets
// Flag rows link battle IDs through RelationID, Challenge prefers SceneID and falls back to the asset family, and Riddle relies on the asset family
func scanCombatSceneOwners(tables *gamedata.Tables) combatSceneOwners {
	owners := combatSceneOwners{
		flags:      make(map[uint32]map[uint32]bool),
		flagTypes:  make(map[uint32]int32),
		riddles:    make(map[uint32]map[uint32]bool),
		challenges: make(map[uint32]map[uint32]bool),
	}
	families := sceneAssetFamilies(tables)

	if rows, err := tables.LoadSheet("Flag", "Flag"); err == nil {
		for _, row := range rows {
			scene, ok := messageInt32(row, "SceneID")
			if !ok || scene <= 0 {
				continue
			}
			for _, sub := range configList(row, "FlagGroupInfo") {
				relation, ok := messageInt32(sub, "RelationID")
				if !ok || relation <= 0 {
					continue
				}
				battleID := uint32(relation)
				if owners.flags[battleID] == nil {
					owners.flags[battleID] = make(map[uint32]bool)
				}
				owners.flags[battleID][uint32(scene)] = true
				if mt, ok := messageInt32(sub, "NewMissionType"); ok && mt != 0 {
					owners.flagTypes[battleID] = mt
				} else if _, exists := owners.flagTypes[battleID]; !exists {
					owners.flagTypes[battleID] = 0
				}
			}
		}
	}

	if rows, err := tables.LoadSheet("Challenge", "Challenge"); err == nil {
		for id, row := range rows {
			scenes := make(map[uint32]bool)
			if scene, ok := messageInt32(row, "SceneID"); ok && scene > 0 {
				scenes[uint32(scene)] = true
			} else if asset, ok := messageStringField(row, "AssetFullName"); ok {
				for sceneID := range families[normalizedSceneAssetFamily(asset)] {
					scenes[sceneID] = true
				}
			}
			if len(scenes) > 0 {
				owners.challenges[uint32(id)] = scenes
			}
		}
	}

	if rows, err := tables.LoadSheet("Riddle", "Riddle"); err == nil {
		for id, row := range rows {
			asset, ok := messageStringField(row, "AssetFullName")
			if !ok {
				continue
			}
			scenes := make(map[uint32]bool)
			for sceneID := range families[normalizedSceneAssetFamily(asset)] {
				scenes[sceneID] = true
			}
			if len(scenes) > 0 {
				owners.riddles[uint32(id)] = scenes
			}
		}
	}
	return owners
}

// sceneAssetFamilies 从 Scene.SceneName 建立资源家族到场景集合的反查
// 路径段取 Assets/Scenes 下的第一层，文件名在下划线前的 Scene 前缀部分作为同一场景的别名
// 场景 6 的路径在 SceneBattle002 下而文件名为 SceneBattle003，两个家族都指向场景 6
//
// sceneAssetFamilies reverse-maps asset families to scene IDs from Scene.SceneName
// The first path segment under Assets/Scenes is the primary family, and the file-name prefix before an underscore adds a Scene-prefixed alias
// Scene 6 sits under SceneBattle002 but its file name starts with SceneBattle003, so both families point to scene 6
func sceneAssetFamilies(tables *gamedata.Tables) map[string]map[uint32]bool {
	families := make(map[string]map[uint32]bool)
	if tables == nil {
		return families
	}
	const prefix = "Assets/Scenes/"
	add := func(family string, sceneID uint32) {
		if family == "" {
			return
		}
		if families[family] == nil {
			families[family] = make(map[uint32]bool)
		}
		families[family][sceneID] = true
	}
	for sceneID, scene := range tables.Scenes {
		if !strings.HasPrefix(scene.SceneName, prefix) {
			continue
		}
		segments := strings.Split(strings.TrimPrefix(scene.SceneName, prefix), "/")
		if len(segments) == 0 || segments[0] == "" {
			continue
		}
		add(segments[0], sceneID)
		base := strings.TrimSuffix(segments[len(segments)-1], ".unity")
		if idx := strings.Index(base, "_"); idx > 0 {
			base = base[:idx]
		}
		if strings.HasPrefix(base, "Scene") {
			add(base, sceneID)
		}
	}
	return families
}

// normalizedSceneAssetFamily 从 Level/Riddle 或 Level/Challenge 资源路径取家族名并对齐场景命名
// TestSceneBattle00x 归一为 SceneBattle00x，SceneBattleChristmas 归一为 SceneChristmas
// 路径结构不符合预期时返回空字符串，调用方据此跳过该编号
//
// normalizedSceneAssetFamily extracts the family from a Level/Riddle or Level/Challenge asset path and aligns it with scene naming
// TestSceneBattle00x normalizes to SceneBattle00x and SceneBattleChristmas normalizes to SceneChristmas
// An unexpected path layout returns an empty string so callers skip the ID
func normalizedSceneAssetFamily(asset string) string {
	parts := strings.Split(asset, "/")
	if len(parts) < 3 || parts[0] != "Level" || (parts[1] != "Riddle" && parts[1] != "Challenge") {
		return ""
	}
	family := strings.TrimPrefix(parts[2], "Test")
	if strings.HasPrefix(family, "SceneBattle") {
		suffix := strings.TrimPrefix(family, "SceneBattle")
		if suffix != "" && !digitsOnly(suffix) {
			family = "Scene" + suffix
		}
	}
	return family
}

// digitsOnly 判断字符串是否全部由十进制数字组成，空串按 false 处理
//
// digitsOnly reports whether a string consists only of decimal digits, treating an empty string as false
func digitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// messageStringField 按字段名读取字符串标量，字段缺失或类型不符时返回 ok=false
//
// messageStringField reads a string scalar by field name and returns ok=false when the field is missing or has another kind
func messageStringField(msg protoreflect.Message, name string) (string, bool) {
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || fd.Kind() != protoreflect.StringKind {
		return "", false
	}
	return msg.Get(fd).String(), true
}

// logCombatSnapshotDrop 在进度编号解析不到当前场景归属时打印一条带上下文的日志
// kind 取 challenge、riddle 或 flag，日志只用于排查历史存档，不改动任何状态
//
// logCombatSnapshotDrop writes one contextual log line when a progress ID has no owner for the current scene
// The kind is challenge, riddle, or flag, and the line is for tracing legacy saves without changing state
func logCombatSnapshotDrop(kind string, pid, sceneID, id uint32) {
	log.Printf("[game] combat snapshot drop %s pid=%d scene=%d id=%d: no owner in config", kind, pid, sceneID, id)
}

// flagMissionTypeValue 把 FlagGroupInfo.NewMissionType 转为 1016/1326 协议使用的 EMissionType 枚举名
// 未知非零值直接返回数值，由 protojson 按枚举值编码
//
// flagMissionTypeValue maps FlagGroupInfo.NewMissionType to the EMissionType enum name used in 1016/1326
// Unknown non-zero values are returned as integers so protojson encodes them directly
func flagMissionTypeValue(mt int32) any {
	switch mt {
	case 0:
		return "EMissionType_NormalBattle"
	case 1:
		return "EMissionType_ScenicSpot"
	case 2:
		return "EMissionType_DefenderBattle"
	case 3:
		return "EMissionType_GuideBattle"
	default:
		return mt
	}
}

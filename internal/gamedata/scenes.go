// 本文件从协议数据容器的场景行集恢复场景与副本出生点，并为主城 9999 提供回退出生点
// 出生点类型定义在此处，容器场景段与运行期索引因此使用同一结构
//
// This file restores scene and dungeon spawn points from the scene rows of a protocol data container and provides a fallback spawn point for main city 9999
// The spawn point types are defined here, so the container scene section and the runtime indexes share one structure
package gamedata

import (
	"encoding/json"
	"math"
)

// SceneBornPoint 描述场景中的单个出生点，坐标与朝向按 100 倍定点整数保存
//
// SceneBornPoint describes one spawn point in a scene, with coordinates and rotation stored as fixed-point integers scaled by 100
type SceneBornPoint struct {
	PosX, PosY, PosZ int32
	RotX, RotY, RotZ int32
}

// SceneConfigEntry 描述单个场景的静态配置及其有序出生点列表
//
// SceneConfigEntry describes the static configuration of one scene and its ordered spawn point list
type SceneConfigEntry struct {
	ID    uint32
	Borns []SceneBornPoint
}

// MiniGameConfigEntry 描述单个小游戏配置及其所属场景
//
// MiniGameConfigEntry describes one mini game configuration and the scene it belongs to
type MiniGameConfigEntry struct {
	ID      uint32
	SceneID uint32
}

// ItemAmount 描述奖励配置中的单个道具与数量
//
// ItemAmount describes one item and quantity in a reward configuration
type ItemAmount struct {
	ItemID uint32
	Count  uint32
}

// loadSceneConfigs 从外部协议数据的场景行集填充 Tables 上的场景与小游戏索引
// 数据中没有场景行集时保持已有索引不变，调用方据此安全降级
//
// loadSceneConfigs fills the scene and mini game indexes on Tables from the container scene rows
// A container without scene rows leaves the indexes unchanged so callers degrade safely
func (t *Tables) loadSceneConfigs() {
	if t == nil || t.protocolData == nil {
		return
	}
	scenes, minis := t.protocolDataSceneAsset()
	t.applySceneAsset(scenes, minis)
}

// applySceneAsset 把解析后的场景与小游戏索引写回 Tables
//
// applySceneAsset copies parsed scene and mini game entries into Tables
func (t *Tables) applySceneAsset(scenes map[uint32]*SceneConfigEntry, minis map[uint32]*MiniGameConfigEntry) {
	for id, entry := range scenes {
		t.SceneConfigs[id] = entry
	}
	for id, entry := range minis {
		t.MiniGames[id] = entry
	}
}

// protocolDataSceneAsset 从容器场景行集还原场景与小游戏索引
// 出生点坐标与朝向直接使用行集中的定点整数，不再重复做百倍换算
//
// protocolDataSceneAsset rebuilds the scene and mini game indexes from the container scene rows
// Spawn coordinates and rotations use the fixed-point integers from the rows without another hundredfold scaling
func (t *Tables) protocolDataSceneAsset() (map[uint32]*SceneConfigEntry, map[uint32]*MiniGameConfigEntry) {
	scenes := make(map[uint32]*SceneConfigEntry)
	for _, row := range t.protocolData.SceneRows() {
		id := rowUint32(row, "ID")
		if id == 0 {
			continue
		}
		entry := &SceneConfigEntry{ID: id}
		borns, _ := row["Borns"].([]any)
		for _, item := range borns {
			born, ok := item.(map[string]any)
			if !ok {
				continue
			}
			entry.Borns = append(entry.Borns, SceneBornPoint{
				PosX: rowInt32(born, "PosX"),
				PosY: rowInt32(born, "PosY"),
				PosZ: rowInt32(born, "PosZ"),
				RotX: rowInt32(born, "RotX"),
				RotY: rowInt32(born, "RotY"),
				RotZ: rowInt32(born, "RotZ"),
			})
		}
		scenes[id] = entry
	}
	minis := make(map[uint32]*MiniGameConfigEntry)
	for _, row := range t.protocolData.MiniGameRows() {
		id := rowUint32(row, "ID")
		if id == 0 {
			continue
		}
		minis[id] = &MiniGameConfigEntry{ID: id, SceneID: rowUint32(row, "SceneID")}
	}
	return scenes, minis
}

// rowUint32 从行对象读取无符号整数字段，兼容 JSON 数字与已转换的整数类型
// 字段缺失、类型不符或值为负时返回零
//
// rowUint32 reads an unsigned integer field from a row object, accepting JSON numbers and converted integers
// It returns zero when the field is missing, has another type, or is negative
func rowUint32(row map[string]any, name string) uint32 {
	switch v := row[name].(type) {
	case json.Number:
		n, err := v.Int64()
		if err != nil || n < 0 {
			return 0
		}
		return uint32(n)
	case uint32:
		return v
	case uint64:
		return uint32(v)
	case int:
		if v < 0 {
			return 0
		}
		return uint32(v)
	case int32:
		if v < 0 {
			return 0
		}
		return uint32(v)
	case int64:
		if v < 0 {
			return 0
		}
		return uint32(v)
	case float64:
		if v < 0 || v != math.Trunc(v) {
			return 0
		}
		return uint32(v)
	default:
		return 0
	}
}

// rowInt32 从行对象读取有符号整数字段，兼容 JSON 数字与已转换的整数类型
// 字段缺失或类型不符时返回零
//
// rowInt32 reads a signed integer field from a row object, accepting JSON numbers and converted integers
// It returns zero when the field is missing or has another type
func rowInt32(row map[string]any, name string) int32 {
	switch v := row[name].(type) {
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return 0
		}
		return int32(n)
	case int32:
		return v
	case int:
		return int32(v)
	case int64:
		return int32(v)
	case uint32:
		return int32(v)
	case float64:
		if v != math.Trunc(v) {
			return 0
		}
		return int32(v)
	default:
		return 0
	}
}

// BornPoint 按编号精确返回场景或副本行集的第一个出生点，找不到时返回零值与 false
// 与 SceneSpawnPoint 不同，这里不回退到主城，副本因此能按副本编号取到自己的出生点而不会被主城坐标顶替
//
// BornPoint returns the first born point of the scene or dungeon row with the given ID, or a zero value and false when absent
// Unlike SceneSpawnPoint it does not fall back to the main city, so a dungeon resolves its own spawn by dungeon ID instead of inheriting the main city coordinates
func (t *Tables) BornPoint(id uint32) (SceneBornPoint, bool) {
	if t == nil {
		return SceneBornPoint{}, false
	}
	if entry := t.SceneConfigs[id]; entry != nil && len(entry.Borns) > 0 {
		return entry.Borns[0], true
	}
	return SceneBornPoint{}, false
}

// SceneSpawnPoint 返回指定场景的第一个出生点，找不到时回退到主城 9999 的第一个出生点
// 两者都不存在时返回零值与 false
//
// SceneSpawnPoint returns the first spawn point of the given scene, falling back to the first spawn point of main city 9999
// It returns a zero value and false when neither scene has a spawn point
func (t *Tables) SceneSpawnPoint(sceneID uint32) (SceneBornPoint, bool) {
	if point, ok := t.BornPoint(sceneID); ok {
		return point, true
	}
	return t.BornPoint(9999)
}

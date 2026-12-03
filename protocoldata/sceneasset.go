// 本文件解析客户端 ScenesConfigAsset.json 并把它转换成场景与小游戏行集
// 运行期索引与协议数据生成共用本文件的解析与行转换函数
//
// This file parses the client ScenesConfigAsset.json and converts it into scene and mini game row sets
// Runtime indexes and protocol data generation share the parse and row conversion functions in this file

package protocoldata

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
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

// sceneAssetRaw 描述 ScenesConfigAsset.json 顶层结构，字段同时兼容 Born 与 Borns 两种键名
//
// sceneAssetRaw describes the top-level structure of ScenesConfigAsset.json, accepting both Born and Borns key spellings
type sceneAssetRaw struct {
	Scenes        []sceneEntryRaw `json:"Scenes"`
	Dungeons      []sceneEntryRaw `json:"Dungeons"`
	MiniGameInfos []miniGameRaw   `json:"MiniGameInfos"`
}

// sceneEntryRaw 描述 JSON 中的单个场景或副本条目
//
// sceneEntryRaw describes one scene or dungeon entry in the JSON
type sceneEntryRaw struct {
	ID      uint32         `json:"ID"`
	SceneID uint32         `json:"SceneId"`
	Born    []bornPointRaw `json:"Born"`
	Borns   []bornPointRaw `json:"Borns"`
}

// bornPointRaw 描述 JSON 中出生点的位置与旋转分量
//
// bornPointRaw describes the position and rotation components of a spawn point in the JSON
type bornPointRaw struct {
	Position struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
		Z float64 `json:"z"`
	} `json:"Position"`
	Rotation struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
		Z float64 `json:"z"`
	} `json:"Rotation"`
}

// miniGameRaw 描述 JSON 中的单个小游戏条目
//
// miniGameRaw describes one mini game entry in the JSON
type miniGameRaw struct {
	ID      uint32 `json:"ID"`
	SceneID uint32 `json:"SceneId"`
}

// fixedPoint 将浮点分量按 100 倍缩小并四舍五入为定点整数
//
// fixedPoint scales a floating-point component by 100 and rounds it to a fixed-point integer
func fixedPoint(v float64) int32 {
	return int32(math.Round(v * 100))
}

func (b bornPointRaw) toBornPoint() SceneBornPoint {
	return SceneBornPoint{
		PosX: fixedPoint(b.Position.X),
		PosY: fixedPoint(b.Position.Y),
		PosZ: fixedPoint(b.Position.Z),
		RotX: fixedPoint(b.Rotation.X),
		RotY: fixedPoint(b.Rotation.Y),
		RotZ: fixedPoint(b.Rotation.Z),
	}
}

// ParseSceneAsset 解析客户端 ScenesConfigAsset.json 内容并返回场景索引与小游戏索引
// 副本与场景共用索引，场景条目优先保留以避免场景出生点被同名副本覆盖，ID 为零的条目跳过
// 协议数据的场景段与运行期索引共用此函数，两条路径因此遵循同一套合并规则
//
// ParseSceneAsset parses client ScenesConfigAsset.json content and returns the scene and mini game indexes
// Scenes and dungeons share one index where scene entries win and zero IDs are skipped
// The scene section of the protocol data and the runtime indexes share this function, so both follow the same merge rules
func ParseSceneAsset(raw []byte) (map[uint32]*SceneConfigEntry, map[uint32]*MiniGameConfigEntry, error) {
	var asset sceneAssetRaw
	if err := json.Unmarshal(raw, &asset); err != nil {
		return nil, nil, fmt.Errorf("parse scene asset: %w", err)
	}
	scenes := make(map[uint32]*SceneConfigEntry, len(asset.Scenes)+len(asset.Dungeons))
	for _, s := range asset.Scenes {
		id := s.ID
		if id == 0 {
			id = s.SceneID
		}
		if id == 0 {
			continue
		}
		borns := s.Born
		if len(borns) == 0 {
			borns = s.Borns
		}
		points := make([]SceneBornPoint, 0, len(borns))
		for _, b := range borns {
			points = append(points, b.toBornPoint())
		}
		scenes[id] = &SceneConfigEntry{ID: id, Borns: points}
	}
	for _, d := range asset.Dungeons {
		id := d.ID
		if id == 0 {
			id = d.SceneID
		}
		if id == 0 {
			continue
		}
		if _, exists := scenes[id]; exists {
			continue
		}
		borns := d.Born
		if len(borns) == 0 {
			borns = d.Borns
		}
		points := make([]SceneBornPoint, 0, len(borns))
		for _, b := range borns {
			points = append(points, b.toBornPoint())
		}
		scenes[id] = &SceneConfigEntry{ID: id, Borns: points}
	}
	minis := make(map[uint32]*MiniGameConfigEntry, len(asset.MiniGameInfos))
	for _, m := range asset.MiniGameInfos {
		if m.ID == 0 {
			continue
		}
		minis[m.ID] = &MiniGameConfigEntry{ID: m.ID, SceneID: m.SceneID}
	}
	return scenes, minis, nil
}

// SceneAssetRows 把场景与小游戏索引转换成场景段行集，行按 ID 升序输出以便两次生成逐字节可比
// 出生点坐标与朝向按 100 倍定点整数保存，即配置中的浮点值乘以 100 后四舍五入
//
// SceneAssetRows converts the scene and mini game indexes into scene section rows ordered by ID so two runs compare byte for byte
// Spawn coordinates and rotations are stored as fixed-point integers scaled by 100, meaning the float value times 100 rounded
func SceneAssetRows(scenes map[uint32]*SceneConfigEntry, minis map[uint32]*MiniGameConfigEntry) ([]map[string]any, []map[string]any) {
	sceneIDs := make([]uint32, 0, len(scenes))
	for id := range scenes {
		sceneIDs = append(sceneIDs, id)
	}
	sort.Slice(sceneIDs, func(i, j int) bool { return sceneIDs[i] < sceneIDs[j] })
	sceneRows := make([]map[string]any, 0, len(sceneIDs))
	for _, id := range sceneIDs {
		entry := scenes[id]
		if entry == nil {
			continue
		}
		borns := make([]map[string]any, 0, len(entry.Borns))
		for _, b := range entry.Borns {
			borns = append(borns, map[string]any{
				"PosX": b.PosX,
				"PosY": b.PosY,
				"PosZ": b.PosZ,
				"RotX": b.RotX,
				"RotY": b.RotY,
				"RotZ": b.RotZ,
			})
		}
		sceneRows = append(sceneRows, map[string]any{"ID": id, "Borns": borns})
	}
	miniIDs := make([]uint32, 0, len(minis))
	for id := range minis {
		miniIDs = append(miniIDs, id)
	}
	sort.Slice(miniIDs, func(i, j int) bool { return miniIDs[i] < miniIDs[j] })
	miniRows := make([]map[string]any, 0, len(miniIDs))
	for _, id := range miniIDs {
		entry := minis[id]
		if entry == nil {
			continue
		}
		miniRows = append(miniRows, map[string]any{"ID": id, "SceneID": entry.SceneID})
	}
	return sceneRows, miniRows
}

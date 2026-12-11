// 本文件验证 1336/1332 的副本出生点取自容器场景段，覆盖深渊、模拟战场与容器缺失时的回退
// 落点断言同时检查 team 槽位与 dungeon_data，避免只改其中一条返回路径
//
// This file verifies the 1336/1332 dungeon spawn comes from the container scene section, covering Abyss, simulated fields, and the fallback when the container is absent
// The spawn assertions cover both team slots and dungeon_data so a fix on only one response path cannot pass
package game

import (
	"strconv"
	"testing"

	"openfield/internal/gamedata"
)

// dungeonSpawnVec 把 ProtoJSON 的 x/y/z 对象读成三元素坐标，缺省分量按 0 处理
// ProtoJSON 省略零值字段，因此不能依赖三个键都出现
//
// dungeonSpawnVec reads an x/y/z object from ProtoJSON as a three-element vector and treats a missing component as zero
// ProtoJSON omits zero-valued fields, so the three keys may not all be present
func dungeonSpawnVec(m map[string]any) []float64 {
	read := func(v any) float64 {
		switch x := v.(type) {
		case float64:
			return x
		case string:
			f, _ := strconv.ParseFloat(x, 64)
			return f
		default:
			return 0
		}
	}
	return []float64{read(m["x"]), read(m["y"]), read(m["z"])}
}

// dungeonRspSpawn 读取副本响应 team.char1 的落点与朝向
//
// dungeonRspSpawn reads the position and rotation of team.char1 in a dungeon response
func dungeonRspSpawn(t *testing.T, body map[string]any) (ScenePos, SceneRot) {
	t.Helper()
	team, ok := body["team"].(map[string]any)
	if !ok {
		t.Fatalf("missing team in dungeon response: %v", body)
	}
	char1, ok := team["char1"].(map[string]any)
	if !ok {
		t.Fatalf("missing team.char1 in dungeon response: %v", team)
	}
	posMap, ok := char1["Pos"].(map[string]any)
	if !ok {
		t.Fatalf("missing team.char1.Pos in dungeon response: %v", char1)
	}
	rotMap, ok := char1["Rot"].(map[string]any)
	if !ok {
		t.Fatalf("missing team.char1.Rot in dungeon response: %v", char1)
	}
	posF := dungeonSpawnVec(posMap)
	rotF := dungeonSpawnVec(rotMap)
	if len(posF) != 3 || len(rotF) != 3 {
		t.Fatalf("unexpected transform shape: pos=%v rot=%v", posF, rotF)
	}
	return ScenePos{X: int32(posF[0]), Y: int32(posF[1]), Z: int32(posF[2])},
		SceneRot{X: int32(rotF[0]), Y: int32(rotF[1]), Z: int32(rotF[2])}
}

// assertDungeonRspSpawn 校验 team.char1 与 dungeon_data 使用同一个出生落点
//
// assertDungeonRspSpawn checks that team.char1 and dungeon_data share the same spawn transform
func assertDungeonRspSpawn(t *testing.T, body map[string]any, wantPos ScenePos, wantRot SceneRot) {
	t.Helper()
	pos, rot := dungeonRspSpawn(t, body)
	if pos != wantPos || rot != wantRot {
		t.Fatalf("unexpected team spawn: pos=%+v rot=%+v, want pos=%+v rot=%+v", pos, rot, wantPos, wantRot)
	}
	data, ok := body["dungeon_data"].(map[string]any)
	if !ok {
		t.Fatalf("missing dungeon_data in dungeon response: %v", body)
	}
	posMap, ok := data["pos"].(map[string]any)
	if !ok {
		t.Fatalf("missing dungeon_data.pos: %v", data)
	}
	rotMap, ok := data["rot"].(map[string]any)
	if !ok {
		t.Fatalf("missing dungeon_data.rot: %v", data)
	}
	posF := dungeonSpawnVec(posMap)
	rotF := dungeonSpawnVec(rotMap)
	if len(posF) != 3 || len(rotF) != 3 {
		t.Fatalf("unexpected dungeon_data transform shape: pos=%v rot=%v", posF, rotF)
	}
	dataPos := ScenePos{X: int32(posF[0]), Y: int32(posF[1]), Z: int32(posF[2])}
	dataRot := SceneRot{X: int32(rotF[0]), Y: int32(rotF[1]), Z: int32(rotF[2])}
	if dataPos != wantPos || dataRot != wantRot {
		t.Fatalf("unexpected dungeon_data spawn: pos=%+v rot=%+v, want pos=%+v rot=%+v", dataPos, dataRot, wantPos, wantRot)
	}
}

// TestDungeonEnterUsesConfiguredBornPoint 验证深渊与模拟战场进场改用副本配置的 Born[0] 而非请求携带的开放世界坐标
//
// TestDungeonEnterUsesConfiguredBornPoint verifies Abyss and simulated-field entry uses the configured Born[0] instead of the open-field transform carried by the request
func TestDungeonEnterUsesConfiguredBornPoint(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	// 220101 是消耗体力的资源副本，进本门禁要求余额达标
	//
	// Dungeon 220101 is a stamina-costing resource dungeon, so the entry gate requires a sufficient balance
	r2WorldSavePlayer(t, h, 10001)
	if _, _, err := h.engine.GrantItem(10001, 10, 30); err != nil {
		t.Fatalf("seed stamina: %v", err)
	}
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)

	cases := []struct {
		name      string
		dungeonID uint32
		wantPos   ScenePos
		wantRot   SceneRot
	}{
		{"abyss dusk", 99030001, ScenePos{X: 784, Y: 897, Z: 0}, SceneRot{Y: 27000}},
		{"element fire simulation", 220101, ScenePos{X: 0, Y: 0, Z: -794}, SceneRot{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			enter := requestPacket(t, h, 1335, 1, map[string]any{
				"char1":      uint32(101001),
				"dungeon_id": tc.dungeonID,
				"Pos":        map[string]any{"x": 2415, "y": -1, "z": 960},
				"Rot":        map[string]any{"y": 4436},
			})
			h.engine.handleDungeonEnter(peer.sess, enter)
			assertDungeonRspSpawn(t, readFrameWant(t, h, peer, 1336), tc.wantPos, tc.wantRot)
		})
	}
}

// TestDungeonRepeatEnterUsesConfiguredBornPoint 验证 1331 重复进入同样按副本配置出生
// 请求没有落点，若不查表整队会回到坐标原点
//
// TestDungeonRepeatEnterUsesConfiguredBornPoint verifies a 1331 repeated entry also spawns from the dungeon configuration
// The request carries no transform, so a team without a table lookup would return to the origin
func TestDungeonRepeatEnterUsesConfiguredBornPoint(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	const dungeonID uint32 = 99030001

	enter := requestPacket(t, h, 1335, 1, map[string]any{
		"char1":      uint32(101001),
		"dungeon_id": dungeonID,
	})
	h.engine.handleDungeonEnter(peer.sess, enter)
	readFrameWant(t, h, peer, 1336)

	repeat := requestPacket(t, h, 1331, 2, map[string]any{
		"char1":      uint32(101001),
		"dungeon_id": dungeonID,
	})
	h.engine.handleDungeonRepeatEnter(peer.sess, repeat)
	assertDungeonRspSpawn(t, readFrameWant(t, h, peer, 1332),
		ScenePos{X: 784, Y: 897, Z: 0}, SceneRot{Y: 27000})
}

// TestDungeonSpawnPointWithoutContainerKeepsRequest 验证容器没有副本出生点时沿用请求落点
// 旧客户端与无容器部署因此保持原有行为，不会突然整队落到原点
//
// TestDungeonSpawnPointWithoutContainerKeepsRequest verifies the requested transform is kept when the container has no dungeon spawn
// Old clients and container-less deployments therefore keep the previous behavior instead of suddenly placing the team at the origin
func TestDungeonSpawnPointWithoutContainerKeepsRequest(t *testing.T) {
	t.Parallel()
	e := &Engine{tables: gamedata.Empty()}
	reqPos := ScenePos{X: -3140, Y: 151, Z: -904}
	reqRot := SceneRot{Y: 11068}
	pos, rot := e.dungeonSpawnPoint(99030001, reqPos, reqRot)
	if pos != reqPos || rot != reqRot {
		t.Fatalf("expected the requested transform without container data, got pos=%+v rot=%+v", pos, rot)
	}
}

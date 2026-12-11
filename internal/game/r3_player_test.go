// 本文件为 player 域新增通知做严格 descriptor 往返与业务触发点测试
// 测试使用 example 通用占位数据、net.Pipe 会话与临时 SQLite 存储，未知字段按 DiscardUnknown:false 直接报错
//
// This file runs strict descriptor round-trip and business-trigger tests for the new player notices
// Tests use generic example fixtures, net.Pipe sessions, and a temporary SQLite store, with unknown fields rejected by DiscardUnknown false
package game

import (
	"context"
	"encoding/binary"
	"io"
	"strconv"
	"testing"
	"time"

	"github.com/golang/snappy"
	"openfield/internal/netx"
	"openfield/internal/protocol"
)

// r3Int64Field 把严格解码后的数字字段转换为 int64，protojson 会把 64 位整数编码为 JSON 字符串
//
// r3Int64Field converts a strictly decoded numeric field to int64 because protojson encodes 64-bit integers as JSON strings
func r3Int64Field(t *testing.T, v any) int64 {
	t.Helper()
	switch x := v.(type) {
	case float64:
		return int64(x)
	case string:
		n, err := strconv.ParseInt(x, 10, 64)
		if err != nil {
			t.Fatalf("parse int64 string %q: %v", x, err)
		}
		return n
	default:
		t.Fatalf("unexpected numeric value %T %v", v, v)
		return 0
	}
}

// TestR3PlayerNoticeFields 校验新增 player 通知的字段集合能被权威 descriptor 严格识别
// TestR3PlayerNoticeFields verifies the new player notice field sets are accepted by authoritative descriptors
func TestR3PlayerNoticeFields(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)

	r2StrictFieldRoundTrip(t, env, 1044, map[string]any{
		"status": "StatusCode_OK",
		"charLevels": []map[string]any{
			{"characterId": uint32(9001), "level": uint32(2), "exp": uint32(1000)},
		},
	})
	r2StrictFieldRoundTrip(t, env, 1352, map[string]any{
		"status": "StatusCode_OK", "player_time_offset": int64(0), "server_real_time": int64(1770000000123),
	})
	r2StrictFieldRoundTrip(t, env, 1520, map[string]any{
		"status": "StatusCode_OK", "level": uint32(50), "exp": uint32(12345),
	})
	r2StrictFieldRoundTrip(t, env, 1600, map[string]any{
		"status": "StatusCode_OK", "unlockFunctions": []uint32{100000003, 100000006},
	})
	r2StrictFieldRoundTrip(t, env, 1616, map[string]any{
		"status": "StatusCode_OK", "abilityId": uint32(7001),
	})
	r2StrictFieldRoundTrip(t, env, 1650, map[string]any{
		"status": "StatusCode_OK",
		"chars": []map[string]any{
			{
				"characterId": uint32(9001),
				"outfitPresets": []map[string]any{
					{"presetIndex": uint32(0), "clothes": uint32(1001), "hair": uint32(2001), "outfitHideInfo": map[string]any{}},
				},
			},
		},
	})
	r2StrictFieldRoundTrip(t, env, 1674, map[string]any{
		"status":     "StatusCode_OK",
		"appearance": map[string]any{"badge": uint32(5000), "umbrellaId": uint32(4050)},
	})
}

// TestR3LoginNoticesReachClient 验证登录阶段下发的 1006 快照、1520 与 1352 都带权威字段
// TestR3LoginNoticesReachClient verifies the login-stage 1006 snapshot, 1520, and 1352 notices carry authoritative fields
func TestR3LoginNoticesReachClient(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 3101)
	e := env.engine

	profile := e.loadOrCreateProfile(me.pid, "example")
	profile.Exp = 12345
	if err := e.store.SavePlayer(context.Background(), profile); err != nil {
		t.Fatalf("save example profile: %v", err)
	}

	noop := func(netx.Packet) {}
	// 1006 的 unlockFunctions 是登录阶段唯一的功能解锁快照，1600 增量通知只保留字段往返校验
	//
	// The 1006 unlockFunctions is the only function-unlock snapshot at login, and the 1600 notice stays covered by the descriptor test
	mainData := captureFrame(t, env, me, 1006, 1005, map[string]any{}, func(pkt netx.Packet) {
		e.handlePlayerMainData(me.sess, pkt)
	})
	ids, ok := mainData["unlockFunctions"].([]any)
	if !ok || len(ids) == 0 {
		t.Fatalf("1006 unlockFunctions missing: %v", mainData)
	}

	// 1520 的 exp 是新绝对值，客户端按绝对值写回而不是增量
	//
	// The 1520 exp is the new absolute value written back by the client rather than a delta
	levelNotice := captureFrame(t, env, me, 1520, 1005, map[string]any{}, noop)
	if r3Int64Field(t, levelNotice["level"]) <= 0 {
		t.Fatalf("1520 level missing: %v", levelNotice)
	}
	if r3Int64Field(t, levelNotice["exp"]) != 12345 {
		t.Fatalf("1520 exp should be absolute 12345: %v", levelNotice)
	}

	timeNotice := captureFrame(t, env, me, 1352, 1005, map[string]any{}, noop)
	if r3Int64Field(t, timeNotice["server_real_time"]) <= 0 {
		t.Fatalf("1352 server_real_time missing or nonpositive: %v", timeNotice)
	}
	if _, ok := timeNotice["player_time_offset"]; ok {
		t.Fatalf("1352 zero offset should be omitted by proto3: %v", timeNotice)
	}
}

// TestR3CharacterAndAbilityNoticesReachClient 验证角色升级和能力升级分别触发 1044 与 1616
// TestR3CharacterAndAbilityNoticesReachClient verifies character and ability upgrades trigger 1044 and 1616
func TestR3CharacterAndAbilityNoticesReachClient(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 3201)
	e := env.engine

	charExp := captureFrame(t, env, me, 1044, 1039, map[string]any{
		"charId": uint32(DefaultStarterCharID), "nums": []int64{1},
	}, func(pkt netx.Packet) {
		e.handleCharacterLevelUp(me.sess, pkt)
	})
	levels, ok := charExp["charLevels"].([]any)
	if !ok || len(levels) != 1 {
		t.Fatalf("1044 charLevels missing: %v", charExp)
	}
	info, ok := levels[0].(map[string]any)
	// proto3 省略零值，升级后余量经验为 0 时 exp 字段不会出现，因此只要求等级与角色编号存在
	//
	// proto3 omits zero values, so a zero remainder leaves no exp field; only the character ID and level must be present
	if !ok || info["characterId"] == nil || info["level"] == nil {
		t.Fatalf("1044 CharacterLevelInfo fields missing: %v", levels[0])
	}

	// 清空静态表走免扣费回退路径，让测试聚焦于能力升级成功后的通知触发
	//
	// Clear static tables to take the fee-free fallback so the test focuses on the notice after a successful upgrade
	e.tables = nil
	abilityNotice := captureFrame(t, env, me, 1616, 1613, map[string]any{
		"abilityId": uint32(7001),
	}, func(pkt netx.Packet) {
		e.handlePlayerAbilityLevelUp(me.sess, pkt)
	})
	if r3Int64Field(t, abilityNotice["abilityId"]) != 7001 {
		t.Fatalf("1616 abilityId mismatch: %v", abilityNotice)
	}
}

// TestR3OutfitAndAppearanceNoticesReachClient 验证换装与外观变更分别触发 1650 与 1674
// TestR3OutfitAndAppearanceNoticesReachClient verifies outfit and appearance changes trigger 1650 and 1674
func TestR3OutfitAndAppearanceNoticesReachClient(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 3301)
	e := env.engine

	outfitNotice := captureFrame(t, env, me, 1650, 1657, map[string]any{
		"charId": uint32(DefaultStarterCharID),
		"preset": map[string]any{"presetIndex": uint32(0), "clothes": uint32(1001)},
	}, func(pkt netx.Packet) {
		e.handleOutfitPresetUpdate(me.sess, pkt)
	})
	chars, ok := outfitNotice["chars"].([]any)
	if !ok || len(chars) == 0 {
		t.Fatalf("1650 chars missing: %v", outfitNotice)
	}
	char, ok := chars[0].(map[string]any)
	if !ok || char["characterId"] == nil {
		t.Fatalf("1650 characterId missing: %v", chars[0])
	}
	presets, ok := char["outfitPresets"].([]any)
	if !ok || len(presets) < 3 {
		t.Fatalf("1650 outfitPresets should be a full snapshot: %v", char)
	}
	if _, ok := char["inUseOutfitPresetIndex"]; ok {
		t.Fatalf("1650 should not carry inUseOutfitPresetIndex: %v", char)
	}

	appearanceNotice := captureFrame(t, env, me, 1674, 1671, map[string]any{
		"charId": uint32(DefaultStarterCharID),
		"appearance": map[string]any{
			"badge":      uint32(5001),
			"umbrellaId": uint32(0),
		},
	}, func(pkt netx.Packet) {
		e.handleUpdateCharacterAppearance(me.sess, pkt)
	})
	appearance, ok := appearanceNotice["appearance"].(map[string]any)
	if !ok {
		t.Fatalf("1674 appearance missing: %v", appearanceNotice)
	}
	if r3Int64Field(t, appearance["badge"]) != 5001 {
		t.Fatalf("1674 badge mismatch: %v", appearance)
	}
	if _, ok := appearance["umbrellaId"]; ok {
		t.Fatalf("1674 zero slot must be skipped: %v", appearance)
	}
}

// r3ReadLoginBurst 读取一次登录突发直到 1016 场景快照，返回见过的消息编号、关键载荷与全部 1400 背包载荷
// 以 1016 作为结束边界，避免读取超时被误判成增量 Notice 没有下发
//
// r3ReadLoginBurst reads one login burst through the 1016 scene snapshot and returns seen IDs, key payloads, and every 1400 pack payload
// The 1016 frame bounds the burst so a read timeout cannot be mistaken for a missing incremental notice
func r3ReadLoginBurst(t *testing.T, env *socialPetEnv, c *gomokuClient) (map[uint32]bool, map[uint32]map[string]any, []map[string]any) {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	seen := make(map[uint32]bool)
	bodies := make(map[uint32]map[string]any)
	var packs []map[string]any
	for i := 0; i < 120; i++ {
		var lb [2]byte
		if _, err := io.ReadFull(c.reader, lb[:]); err != nil {
			t.Fatalf("read login burst frame %d length: %v", i, err)
		}
		hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
		if _, err := io.ReadFull(c.reader, hb); err != nil {
			t.Fatalf("read login burst frame %d head: %v", i, err)
		}
		head, err := env.reg.DecodePacketHead(hb)
		if err != nil {
			t.Fatalf("decode login burst head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(c.reader, body); err != nil {
			t.Fatalf("read login burst frame %d body: %v", i, err)
		}
		if head.Flag&1 != 0 {
			body, err = snappy.Decode(nil, body)
			if err != nil {
				t.Fatalf("decompress login burst frame %d: %v", i, err)
			}
		}
		seen[head.MsgID] = true
		switch head.MsgID {
		case 1006, 1580, 1940, 2010:
			bodies[head.MsgID] = strictDecode(t, env.reg, head.MsgID, body)
		case 1400:
			packs = append(packs, strictDecode(t, env.reg, head.MsgID, body))
		}
		if head.MsgID == 1016 {
			return seen, bodies, packs
		}
	}
	t.Fatal("1016 scene snapshot not received in login burst")
	return nil, nil, nil
}

// TestLoginReusesUnlockSnapshotWithoutFunctionNotice 验证连续两次登录功能仍解锁且不再推 1600 增量弹窗 Notice
// 1006 快照承载功能解锁，1580 与 2010 仍保留各自快照未覆盖的旗标与动作状态
// 二段跳与广场开伞的解锁标记不会随登录 1400 背包重发，避免客户端每次登录弹 Feature Unlocked
//
// TestLoginReusesUnlockSnapshotWithoutFunctionNotice verifies two logins keep functions unlocked without pushing the 1600 popup notice
// The 1006 snapshot carries function unlocks, while 1580 and 2010 still carry flag and action state absent from snapshots
// Double jump and plaza umbrella unlock markers are not resent in login 1400 packs, so the client no longer pops Feature Unlocked on every login
func TestLoginReusesUnlockSnapshotWithoutFunctionNotice(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	tables := freshClientTables(t)
	tables.UnlockFunctions = []uint32{100000003, 100000006, 100000009, 101000000, 101000005}
	tables.ExpressionIDs = []uint32{6001, 6002}
	tables.ActionIDs = []uint32{7001, 7002}
	tables.FlagIDs = []uint32{5001, 5002}
	env.engine.SetTables(tables)
	me := env.addPetClient(t, 3302)
	login := netx.Packet{Head: protocol.PacketHead{MsgID: 1005, PacketID: 1}}
	// 直接写入存档模拟玩家已拥有的解锁道具，避免 GrantItem 在测试连接里先推两帧干扰登录突发读取
	//
	// Seed the inventory directly to simulate owned unlock markers, avoiding GrantItem packets that would pollute the login burst read
	seeded := env.engine.loadInventory(me.pid)
	seeded[101000000] = 1
	seeded[101000005] = 1
	if err := env.engine.saveInventory(me.pid, seeded); err != nil {
		t.Fatalf("seed unlock markers: %v", err)
	}

	for round := 1; round <= 2; round++ {
		env.engine.handlePlayerMainData(me.sess, login)
		seen, bodies, packs := r3ReadLoginBurst(t, env, me)
		if seen[1600] {
			t.Fatalf("login round %d still pushes 1600 function unlock notice: %v", round, seen)
		}
		for _, id := range []uint32{1006, 1580, 1940, 2010} {
			if !seen[id] {
				t.Fatalf("login round %d missing packet %d: %v", round, id, seen)
			}
		}
		functions, ok := bodies[1006]["unlockFunctions"].([]any)
		if !ok || len(functions) != len(tables.UnlockFunctions) {
			t.Fatalf("1006 unlockFunctions incomplete: %v", bodies[1006]["unlockFunctions"])
		}
		functionSet := make(map[float64]bool, len(functions))
		for _, v := range functions {
			if n, ok := v.(float64); ok {
				functionSet[n] = true
			}
		}
		for _, id := range []uint32{101000000, 101000005} {
			if !functionSet[float64(id)] {
				t.Fatalf("round %d missing function %d in 1006 snapshot: %v", round, id, functions)
			}
		}
		flags, ok := bodies[1580]["flagIds"].([]any)
		if !ok || len(flags) != len(tables.FlagIDs) {
			t.Fatalf("1580 flagIds incomplete: %v", bodies[1580]["flagIds"])
		}
		actions, ok := bodies[2010]["actionIdLst"].([]any)
		if !ok || len(actions) != len(tables.ActionIDs) {
			t.Fatalf("2010 actionIdLst incomplete: %v", bodies[2010]["actionIdLst"])
		}
		expressions, ok := bodies[1940]["expressionId"].([]any)
		if !ok || len(expressions) != len(tables.ExpressionIDs) {
			t.Fatalf("1940 expressionId incomplete: %v", bodies[1940]["expressionId"])
		}
		for _, pack := range packs {
			items, ok := pack["items"].([]any)
			if !ok {
				continue
			}
			for _, raw := range items {
				item, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				main, ok := item["mainItem"].(map[string]any)
				if !ok {
					continue
				}
				if id, ok := main["itemId"].(float64); ok && isFunctionUnlockMarker(uint32(id)) {
					t.Fatalf("round %d login 1400 still resends function unlock marker %d", round, uint32(id))
				}
			}
		}
	}
}

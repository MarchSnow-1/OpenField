// 本文件回归测试按账号 UID 添加角色的写入、跳过、整体拒绝、未知账号与在线目标不推送
// 测试使用临时 SQLite 与 example 通用占位值，不依赖真实账号、网络或外部数据库
//
// This file regression-tests account character grants: writes, skips, whole-request rejection, unknown accounts, and no push to online targets
// Tests use temporary SQLite and generic example fixtures, with no real account, network, or external database
package game_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"openfield/internal/dispatch"
	"openfield/internal/game"
	"openfield/internal/gamedata"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

type grantCharEnv struct {
	reg    *protocol.Registry
	tables *gamedata.Tables
	e      *game.Engine
	st     store.Store
	tokens *dispatch.TokenStore
}

func newGrantCharEnv(t *testing.T) *grantCharEnv {
	t.Helper()
	reg := sharedClientRegistry(t)
	tables := sharedClientTables(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	tokens := dispatch.NewTokenStore(st)
	e := game.NewTestEngine(t, testConfig(t), reg, tokens, st)
	e.SetTables(tables)
	return &grantCharEnv{reg: reg, tables: tables, e: e, st: st, tokens: tokens}
}

func newGrantCharAccount(t *testing.T, env *grantCharEnv) uint32 {
	t.Helper()
	acc, err := env.tokens.Register("example", "example-pass")
	if err != nil {
		t.Fatalf("register example account: %v", err)
	}
	if err := env.st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: acc.UID, PlayerName: "example", Level: 1, SceneID: game.DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save player: %v", err)
	}
	starter := game.CharacterState{
		CharacterID: game.DefaultStarterCharID, Level: 1, MaxLevel: 20, Exp: 0, Star: 1,
		Skills: map[uint32]uint32{1010700: 1, 1010715: 1, 1010725: 1},
	}
	saveGrantCharRoster(t, env.st, acc.UID, []game.CharacterState{starter})
	return acc.UID
}

func saveGrantCharRoster(t *testing.T, st store.Store, uid uint32, roster []game.CharacterState) {
	t.Helper()
	raw, err := json.Marshal(roster)
	if err != nil {
		t.Fatalf("marshal roster: %v", err)
	}
	if err := st.SetArchiveKV(context.Background(), uid, "characters", "roster_json", string(raw)); err != nil {
		t.Fatalf("save roster: %v", err)
	}
}

func grantCharStateFromStore(t *testing.T, st store.Store, uid, charID uint32) (game.CharacterState, bool) {
	t.Helper()
	raw, err := st.GetArchiveKV(context.Background(), uid, "characters", "roster_json")
	if err != nil || raw == "" {
		return game.CharacterState{}, false
	}
	var roster []game.CharacterState
	if err := json.Unmarshal([]byte(raw), &roster); err != nil {
		t.Fatalf("decode roster: %v", err)
	}
	for _, state := range roster {
		if state.CharacterID == charID {
			return state, true
		}
	}
	return game.CharacterState{}, false
}

func exampleGrantCharacterIDs(t *testing.T, tables *gamedata.Tables, count int) []uint32 {
	t.Helper()
	ids := make([]uint32, 0, len(tables.Characters))
	for id := range tables.Characters {
		if id != 0 && id != game.DefaultStarterCharID {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if len(ids) < count {
		t.Fatalf("character table has %d usable entries, need %d", len(ids), count)
	}
	return ids[:count]
}

func TestGrantCharactersAddsMissingCharacters(t *testing.T) {
	t.Parallel()
	env := newGrantCharEnv(t)
	uid := newGrantCharAccount(t, env)
	ids := exampleGrantCharacterIDs(t, env.tables, 2)

	result, err := env.e.GrantCharacters(uid, []uint32{ids[1], ids[0]})
	if err != nil {
		t.Fatalf("grant characters: %v", err)
	}
	if !reflect.DeepEqual(result.Added, []uint32{ids[0], ids[1]}) || len(result.Skipped) != 0 {
		t.Fatalf("unexpected grant result: %+v", result)
	}
	for _, id := range ids {
		state, ok := grantCharStateFromStore(t, env.st, uid, id)
		if !ok {
			t.Fatalf("character %d not persisted", id)
		}
		if state.Level != 1 || state.Star != 1 || len(state.OutfitPresets) != 3 {
			t.Fatalf("character %d defaults = %+v", id, state)
		}
	}
}

func TestGrantCharactersSkipsOwnedWithoutOverwriting(t *testing.T) {
	t.Parallel()
	env := newGrantCharEnv(t)
	uid := newGrantCharAccount(t, env)
	ids := exampleGrantCharacterIDs(t, env.tables, 2)
	owned := game.CharacterState{
		CharacterID: ids[0],
		Level:       7,
		MaxLevel:    40,
		Exp:         12,
		Star:        3,
		Skills:      map[uint32]uint32{1010700: 5},
		OutfitPresets: []map[string]any{
			{"presetIndex": uint32(0), "clothes": uint32(4011013)},
		},
	}
	saveGrantCharRoster(t, env.st, uid, []game.CharacterState{
		{CharacterID: game.DefaultStarterCharID, Level: 1, MaxLevel: 20, Star: 1, Skills: map[uint32]uint32{}},
		owned,
	})

	result, err := env.e.GrantCharacters(uid, []uint32{ids[0], ids[1]})
	if err != nil {
		t.Fatalf("grant characters: %v", err)
	}
	if !reflect.DeepEqual(result.Added, []uint32{ids[1]}) || !reflect.DeepEqual(result.Skipped, []uint32{ids[0]}) {
		t.Fatalf("unexpected grant result: %+v", result)
	}
	after, ok := grantCharStateFromStore(t, env.st, uid, ids[0])
	if !ok {
		t.Fatalf("owned character %d disappeared", ids[0])
	}
	if after.Level != owned.Level || after.MaxLevel != owned.MaxLevel || after.Exp != owned.Exp || after.Star != owned.Star ||
		!reflect.DeepEqual(after.Skills, owned.Skills) || len(after.OutfitPresets) != len(owned.OutfitPresets) {
		t.Fatalf("owned character progression changed:\n got %+v\nwant %+v", after, owned)
	}
}

func TestGrantCharactersRejectsInvalidRequestWithoutWriting(t *testing.T) {
	t.Parallel()
	env := newGrantCharEnv(t)
	uid := newGrantCharAccount(t, env)
	ids := exampleGrantCharacterIDs(t, env.tables, 1)
	before, err := env.st.GetArchiveKV(context.Background(), uid, "characters", "roster_json")
	if err != nil {
		t.Fatalf("read roster: %v", err)
	}

	_, grantErr := env.e.GrantCharacters(uid, []uint32{ids[0], 99999999})
	if !errors.Is(grantErr, game.ErrUnknownCharacterID) {
		t.Fatalf("err = %v, want ErrUnknownCharacterID", grantErr)
	}
	var typed *game.CharacterGrantError
	if !errors.As(grantErr, &typed) || !reflect.DeepEqual(typed.UnknownIDs, []uint32{99999999}) {
		t.Fatalf("unexpected typed error: %+v", grantErr)
	}
	after, err := env.st.GetArchiveKV(context.Background(), uid, "characters", "roster_json")
	if err != nil {
		t.Fatalf("read roster after rejection: %v", err)
	}
	if after != before {
		t.Fatalf("invalid request changed roster:\n before %s\n after  %s", before, after)
	}

	unknownUID := uint32(99999999)
	_, grantErr = env.e.GrantCharacters(unknownUID, ids)
	if !errors.Is(grantErr, game.ErrAccountNotFound) {
		t.Fatalf("unknown uid err = %v, want ErrAccountNotFound", grantErr)
	}
	raw, _ := env.st.GetArchiveKV(context.Background(), unknownUID, "characters", "roster_json")
	if raw != "" {
		t.Fatalf("unknown uid wrote roster: %s", raw)
	}
}

func TestGrantCharactersOnlineTargetReceivesNoPush(t *testing.T) {
	t.Parallel()
	env := newGrantCharEnv(t)
	uid := newGrantCharAccount(t, env)
	ids := exampleGrantCharacterIDs(t, env.tables, 1)
	client := newMPTestClient(t, env.reg, env.e, 501, uid, "example")

	result, err := env.e.GrantCharacters(uid, ids)
	if err != nil {
		t.Fatalf("grant characters: %v", err)
	}
	if !reflect.DeepEqual(result.Added, ids) {
		t.Fatalf("unexpected grant result: %+v", result)
	}
	_ = client.conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var headLen [2]byte
	if _, err := io.ReadFull(client.br, headLen[:]); err == nil {
		t.Fatalf("online target received a push after grant")
	} else if netErr, ok := err.(net.Error); !ok || !netErr.Timeout() {
		t.Fatalf("unexpected read error: %v", err)
	}
}

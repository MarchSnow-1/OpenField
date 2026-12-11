// 本文件验证控制台 help、give、online、tp（切世界/切频道）、ls、photo 与 quit 命令的参数校验、输出内容与调用行为
// 测试使用内存桩实现 Target 接口及 example 通用占位值，不依赖真实网络或外部数据库
//
// This file tests console help, give, online, tp (world/channel), ls, photo, and quit argument validation, output formatting, and target delegation
// Tests use an in-memory stub implementing Target with generic example fixtures
package console_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"openfield/internal/console"
	"openfield/internal/game"
)

type stubTarget struct {
	players       []game.OnlinePlayerInfo
	bag           map[uint32]map[uint32]int64
	lastTP        [3]uint32
	lastWorld     [2]uint32
	lastChannel   [2]uint32
	scenes        []game.SceneSummary
	characters    []game.CharacterSummary
	items         []game.ItemSummary
	sceneNames    map[string]map[uint32]string
	charNames     map[string]map[uint32]string
	itemNames     map[string]map[uint32]string
	photoResets   []uint32
	photoErr      error
	allGrants     [][2]int64
	charResult    game.CharacterGrantResult
	charErr       error
	charCalls     []grantCharCall
	muteCalls     []muteCall
	muteAsCalls   []muteAsCall
	muteRecord    game.MuteRecord
	muteErr       error
	unmuteCalls   []uint32
	unmuteAsCalls [][2]uint32
	unmuteOK      bool
	unmuteErr     error
}

type muteCall struct {
	uid      uint32
	duration time.Duration
	forever  bool
}

// muteAsCall 记录一次带操作者身份的控制台禁言调用
//
// muteAsCall records one actor-checked mute call made through the console target
type muteAsCall struct {
	actor    uint32
	uid      uint32
	duration time.Duration
	forever  bool
}

// grantCharCall 记录一次添加角色的控制台目标调用
//
// grantCharCall records one character grant call made through the console target
type grantCharCall struct {
	uid uint32
	ids []uint32
}

func (s *stubTarget) OnlinePlayers() []game.OnlinePlayerInfo {
	return s.players
}

func (s *stubTarget) GrantItem(playerID, itemID uint32, count int64) (int64, bool, error) {
	if s.bag[playerID] == nil {
		s.bag[playerID] = make(map[uint32]int64)
	}
	s.bag[playerID][itemID] += count
	return s.bag[playerID][itemID], true, nil
}

func (s *stubTarget) GrantAllItems(playerID uint32, count int64) (int, error) {
	if s.bag[playerID] == nil {
		s.bag[playerID] = make(map[uint32]int64)
	}
	// 用两个占位道具模拟全部道具发放，便于断言种类数与数量
	//
	// Two placeholder items stand in for the full grant so the test can assert both kinds and counts
	s.bag[playerID][101] += count
	s.bag[playerID][102] += count
	s.allGrants = append(s.allGrants, [2]int64{int64(playerID), count})
	return 2, nil
}

func (s *stubTarget) TeleportPlayer(playerID, sceneID, channelID uint32) error {
	s.lastTP = [3]uint32{playerID, sceneID, channelID}
	return nil
}

func (s *stubTarget) TeleportWorld(playerID, sceneID uint32) error {
	s.lastWorld = [2]uint32{playerID, sceneID}
	return nil
}

func (s *stubTarget) TeleportChannel(playerID, channelID uint32) error {
	s.lastChannel = [2]uint32{playerID, channelID}
	return nil
}

func (s *stubTarget) ListScenes(keyword, lang string) []game.SceneSummary {
	kw := strings.ToLower(keyword)
	var out []game.SceneSummary
	for _, sc := range s.scenes {
		sc.DisplayName = stubLocalizedName(s.sceneNames, sc.ID, lang, sc.DisplayName)
		if kw == "" || strings.Contains(strings.ToLower(sc.DisplayName), kw) ||
			strings.Contains(strings.ToLower(sc.SceneName), kw) ||
			strings.Contains(strconv.FormatUint(uint64(sc.ID), 10), kw) {
			out = append(out, sc)
		}
	}
	return out
}

func (s *stubTarget) ListCharacters(keyword, lang string) []game.CharacterSummary {
	kw := strings.ToLower(keyword)
	var out []game.CharacterSummary
	for _, ch := range s.characters {
		ch.Name = stubLocalizedName(s.charNames, ch.ID, lang, ch.Name)
		if kw == "" || strings.Contains(strings.ToLower(ch.Name), kw) ||
			strings.Contains(strconv.FormatUint(uint64(ch.ID), 10), kw) {
			out = append(out, ch)
		}
	}
	return out
}

func (s *stubTarget) ListItems(keyword, lang string) []game.ItemSummary {
	kw := strings.ToLower(keyword)
	var out []game.ItemSummary
	for _, it := range s.items {
		it.Name = stubLocalizedName(s.itemNames, it.ID, lang, it.Name)
		if kw == "" || strings.Contains(strings.ToLower(it.Name), kw) ||
			strings.Contains(strings.ToLower(it.Tag), kw) ||
			strings.Contains(strconv.FormatUint(uint64(it.ID), 10), kw) {
			out = append(out, it)
		}
	}
	return out
}

func stubLocalizedName(overrides map[string]map[uint32]string, id uint32, lang, fallback string) string {
	if names, ok := overrides[lang]; ok {
		if name, ok := names[id]; ok {
			return name
		}
	}
	return fallback
}

func (s *stubTarget) ResolveScene(query string) (game.SceneSummary, bool) {
	matches := s.ListScenes(query, "")
	if len(matches) == 0 {
		return game.SceneSummary{}, false
	}
	return matches[0], true
}

func (s *stubTarget) SearchItems(keyword string, limit int) []game.ItemSummary {
	return s.items
}

func (s *stubTarget) CreateAccount(username, password string) (uint32, error) {
	return 100002, nil
}

func (s *stubTarget) DeleteAccount(uid uint32) (string, bool, error) {
	return "example2", true, nil
}

func (s *stubTarget) ChangeAccountPassword(uid uint32, newPassword string) (string, bool, error) {
	return "example2", false, nil
}

func (s *stubTarget) ListAccounts() ([]game.AccountSummary, error) {
	return []game.AccountSummary{{UID: 100001, Username: "example", HasPassword: true, Online: true}}, nil
}

func (s *stubTarget) GrantCharacters(uid uint32, charIDs []uint32) (game.CharacterGrantResult, error) {
	s.charCalls = append(s.charCalls, grantCharCall{uid: uid, ids: append([]uint32(nil), charIDs...)})
	return s.charResult, s.charErr
}

func (s *stubTarget) ServerStats() game.ServerStats {
	return game.ServerStats{
		TargetTPS:      20,
		ActualTPS:      20.0,
		AvgTickMs:      0.12,
		MaxTickMs:      0.45,
		SyncInPerSec:   8.0,
		SyncOutPerSec:  8.0,
		PacketsPerSec:  12.5,
		OnlinePlayers:  len(s.players),
		ActiveChannels: 1,
		Goroutines:     16,
		HeapAllocMB:    18.5,
	}
}

func (s *stubTarget) ResetPhotoQuota(playerID uint32) error {
	if s.photoErr != nil {
		return s.photoErr
	}
	s.photoResets = append(s.photoResets, playerID)
	return nil
}

func (s *stubTarget) MutePlayer(_ context.Context, playerID uint32, duration time.Duration, forever bool) (game.MuteRecord, error) {
	s.muteCalls = append(s.muteCalls, muteCall{uid: playerID, duration: duration, forever: forever})
	return s.muteRecord, s.muteErr
}

func (s *stubTarget) MutePlayerAs(_ context.Context, actorUID, playerID uint32, duration time.Duration, forever bool) (game.MuteRecord, error) {
	s.muteAsCalls = append(s.muteAsCalls, muteAsCall{actor: actorUID, uid: playerID, duration: duration, forever: forever})
	return s.muteRecord, s.muteErr
}

func (s *stubTarget) UnmutePlayer(_ context.Context, playerID uint32) (bool, error) {
	s.unmuteCalls = append(s.unmuteCalls, playerID)
	return s.unmuteOK, s.unmuteErr
}

func (s *stubTarget) UnmutePlayerAs(_ context.Context, actorUID, playerID uint32) (bool, error) {
	s.unmuteAsCalls = append(s.unmuteAsCalls, [2]uint32{actorUID, playerID})
	return s.unmuteOK, s.unmuteErr
}

func TestConsoleHelpGiveAndQuit(t *testing.T) {
	t.Parallel()
	st := &stubTarget{
		players: []game.OnlinePlayerInfo{
			{SessionID: 1, PlayerID: 100001, PlayerName: "example", SceneID: 9999, ChannelID: 1, RemoteAddr: "127.0.0.1:50000"},
		},
		bag: make(map[uint32]map[uint32]int64),
		scenes: []game.SceneSummary{
			{ID: 1, SceneName: "ExampleWorld", DisplayName: "ExampleGarden"},
			{ID: 9999, SceneName: "ExampleHub", DisplayName: "ExamplePlaza"},
		},
		items: []game.ItemSummary{
			{ID: 101, Name: "ExampleCoin", Tag: "Currency"},
		},
	}
	c := console.New(st)

	out, quit := c.Execute("help")
	if quit || !strings.Contains(out, "tp world") || !strings.Contains(out, "tp channel") {
		t.Fatalf("unexpected help output: %q quit=%v", out, quit)
	}

	out, quit = c.Execute("help give")
	if quit || !strings.Contains(out, "ExampleCoin") {
		t.Fatalf("expected item list in help give output: %q", out)
	}

	out, quit = c.Execute("help tp")
	if quit || !strings.Contains(out, "ExamplePlaza") {
		t.Fatalf("expected scene list in help tp output: %q", out)
	}

	out, quit = c.Execute("ls scene")
	if quit || !strings.Contains(out, "9999") {
		t.Fatalf("unexpected scenes output: %q", out)
	}

	out, quit = c.Execute("ls item currency")
	if quit || !strings.Contains(out, "ExampleCoin") {
		t.Fatalf("unexpected items output: %q", out)
	}

	out, quit = c.Execute("give 100001 101 500")
	if quit || !strings.Contains(out, "new total=500") {
		t.Fatalf("unexpected give output: %q", out)
	}

	out, quit = c.Execute("give 100001 all 7")
	if quit || !strings.Contains(out, "2 item kinds x7") {
		t.Fatalf("unexpected give-all output: %q", out)
	}
	if len(st.allGrants) != 1 || st.allGrants[0] != [2]int64{100001, 7} {
		t.Fatalf("unexpected all-item grant call: %+v", st.allGrants)
	}

	out, quit = c.Execute("tp world 100001 ExampleGarden")
	if quit || st.lastWorld != [2]uint32{100001, 1} {
		t.Fatalf("unexpected tp world result: out=%q lastWorld=%v", out, st.lastWorld)
	}

	out, quit = c.Execute("tp channel 100001 3")
	if quit || st.lastChannel != [2]uint32{100001, 3} {
		t.Fatalf("unexpected tp channel result: out=%q lastChannel=%v", out, st.lastChannel)
	}

	out, quit = c.Execute("tp 100001 9999 2")
	if quit || st.lastTP != [3]uint32{100001, 9999, 2} {
		t.Fatalf("unexpected tp shorthand result: out=%q lastTP=%v", out, st.lastTP)
	}

	out, quit = c.Execute("account create example2 pass1234")
	if quit || !strings.Contains(out, "uid=100002") {
		t.Fatalf("unexpected account create output: %q", out)
	}
	out, quit = c.Execute("account change 100002 pass5678")
	if quit || !strings.Contains(out, "Changed password") {
		t.Fatalf("unexpected account change output: %q", out)
	}
	out, quit = c.Execute("account list")
	if quit || !strings.Contains(out, "example") {
		t.Fatalf("unexpected account list output: %q", out)
	}
	out, quit = c.Execute("account del 100002")
	if quit || !strings.Contains(out, "kicked active session") {
		t.Fatalf("unexpected account del output: %q", out)
	}

	_, quit = c.Execute("quit")
	if !quit {
		t.Fatal("expected quit=true")
	}
}

func TestConsolePhotoQuotaReset(t *testing.T) {
	t.Parallel()
	st := &stubTarget{}
	c := console.New(st)

	out, quit := c.Execute("help photo")
	if quit || !strings.Contains(out, "photo reset <uid|all>") {
		t.Fatalf("unexpected help photo output: %q quit=%v", out, quit)
	}

	out, quit = c.Execute("photo reset all")
	if quit || !strings.Contains(out, "all players") {
		t.Fatalf("unexpected photo reset all output: %q", out)
	}
	if len(st.photoResets) != 1 || st.photoResets[0] != 0 {
		t.Fatalf("photoResets = %v, want [0]", st.photoResets)
	}

	out, quit = c.Execute("photo reset 100001")
	if quit || !strings.Contains(out, "uid=100001") {
		t.Fatalf("unexpected photo reset uid output: %q", out)
	}
	if len(st.photoResets) != 2 || st.photoResets[1] != 100001 {
		t.Fatalf("photoResets = %v, want [0 100001]", st.photoResets)
	}

	out, quit = c.Execute("photoreset 100002")
	if quit || !strings.Contains(out, "uid=100002") {
		t.Fatalf("unexpected photoreset shorthand output: %q", out)
	}
	if len(st.photoResets) != 3 || st.photoResets[2] != 100002 {
		t.Fatalf("photoResets = %v, want [0 100001 100002]", st.photoResets)
	}

	for _, line := range []string{"photo", "photo reset", "photo clear all", "photoreset"} {
		before := len(st.photoResets)
		out, quit = c.Execute(line)
		if quit || !strings.Contains(out, "Usage:") {
			t.Fatalf("line %q: expected usage hint, got %q quit=%v", line, out, quit)
		}
		if len(st.photoResets) != before {
			t.Fatalf("line %q: target called unexpectedly: %v", line, st.photoResets)
		}
	}
	for _, line := range []string{"photo reset nope", "photo reset 0"} {
		before := len(st.photoResets)
		out, quit = c.Execute(line)
		if quit || !strings.Contains(out, "Invalid uid") {
			t.Fatalf("line %q: expected invalid uid hint, got %q quit=%v", line, out, quit)
		}
		if len(st.photoResets) != before {
			t.Fatalf("line %q: target called unexpectedly: %v", line, st.photoResets)
		}
	}
}

func TestConsoleGiveTypedItemCompatibility(t *testing.T) {
	t.Parallel()
	st := &stubTarget{
		players: []game.OnlinePlayerInfo{{PlayerID: 100001}},
		bag:     make(map[uint32]map[uint32]int64),
	}
	c := console.New(st)

	out, quit := c.Execute("give 100001 item 101 500")
	if quit || !strings.Contains(out, "new total=500") {
		t.Fatalf("unexpected typed item output: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("give 100001 101 2")
	if quit || !strings.Contains(out, "new total=502") {
		t.Fatalf("legacy numeric syntax should stay compatible: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("give all item all 7")
	if quit || !strings.Contains(out, "2 item kinds x7") {
		t.Fatalf("unexpected typed give-all output: %q quit=%v", out, quit)
	}
	if len(st.allGrants) != 1 || st.allGrants[0] != [2]int64{100001, 7} {
		t.Fatalf("unexpected typed give-all call: %+v", st.allGrants)
	}
	out, quit = c.Execute("give all all 7")
	if quit || !strings.Contains(out, "2 item kinds x7") {
		t.Fatalf("legacy give-all syntax should stay compatible: %q quit=%v", out, quit)
	}
	if len(st.allGrants) != 2 || st.allGrants[1] != [2]int64{100001, 7} {
		t.Fatalf("unexpected legacy give-all call: %+v", st.allGrants)
	}
}

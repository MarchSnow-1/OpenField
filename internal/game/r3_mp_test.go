// 本文件补充 MP 联机域缺失通知的回归测试，覆盖未入队提示、房间解散与登录握手上传请求
// 测试沿用 mp_room_test.go 的管道会话与帧解码辅助，通过真实 handler 与引擎分派路径驱动
//
// This file adds regression tests for the missing multiplayer notices, covering not-in-team, room dismissal, and the login upload request
// It reuses the pipe session and frame decoding helpers from mp_room_test.go and drives real handlers and the engine dispatch path
package game_test

import (
	"testing"

	"openfield/internal/game"
)

func TestR3MPNotInTeamNotice(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	c := newMPTestClient(t, reg, e, 31, 3101, "example_loner")

	mp.HandleTeamQuit(e, c.sess, c.packet(2447, map[string]any{}))
	if got := statusOf(c.readUntil(2448)); got != "StatusCode_MP_NOT_IN_TEAM" {
		t.Fatalf("quit status = %q", got)
	}
	notice := c.readUntil(2456)
	if statusOf(notice) != "StatusCode_MP_NOT_IN_TEAM" {
		t.Fatalf("2456 status = %q", statusOf(notice))
	}
	if asUint(notice.body["msg_id"]) != 2447 || asUint(notice.body["packet_id"]) != 1 {
		t.Fatalf("2456 ids = %+v", notice.body)
	}
}

func TestR3MPBeaconNoticeKeysUseOwner(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	c := newMPTestClient(t, reg, e, 37, 3701, "example_leader")
	c.sess.SetLocation(game.DefaultHubSceneID, 1)
	observer := newMPTestClient(t, reg, e, 38, 3702, "example_observer")
	mpJoinSceneChannel(t, e, observer, game.DefaultHubSceneID, 1)

	mp.HandleTeamCreate(e, c.sess, c.packet(2406, map[string]any{"team_name": "example_team"}))
	c.readUntil(2407)
	c.drain()
	observer.drain()

	mp.HandleBeaconAction(e, c.sess, c.packet(2414, map[string]any{
		"action":   "MPBeaconAction_PLACE",
		"position": map[string]any{"x": 1, "y": 2, "z": 3},
		"rotation": map[string]any{"x": 4, "y": 5, "z": 6},
	}))
	c.readUntil(2415)
	c.readUntil(2418)
	// 队长本人不再收到 2424，场景信标由同频道非队员接收
	//
	// The leader no longer receives 2424 and the scene beacon is delivered to non-member channel peers
	scene := observer.readUntil(2424)
	beacons, _ := scene.body["beacons"].(map[string]any)
	if _, ok := beacons["3701"]; !ok {
		t.Fatalf("2424 map key is not owner_id: %+v", scene.body)
	}
	c.drain()
	observer.drain()

	if !mp.SetMemberReady(e, 3701, true) {
		t.Fatal("SetMemberReady failed")
	}
	c.readUntil(2458)
	canStart := c.readUntil(2430)
	if asUint(canStart.body["team_id"]) != 3701 {
		t.Fatalf("2430 team_id should equal owner_id: %+v", canStart.body)
	}
	c.drain()

	mp.HandleBeaconAction(e, c.sess, c.packet(2414, map[string]any{
		"action": "MPBeaconAction_RETRIVE",
	}))
	c.readUntil(2415)
	cleared := c.readUntil(2418)
	if len(cleared.body["beacon"].(map[string]any)) != 0 {
		t.Fatalf("2418 beacon not cleared: %+v", cleared.body)
	}
	tombstone := observer.readUntil(2424)
	tombstones, _ := tombstone.body["beacons"].(map[string]any)
	value, _ := tombstones["3701"].(map[string]any)
	if asUint(value["owner_id"]) == 3701 {
		t.Fatalf("2424 tombstone owner_id should differ from key: %+v", tombstone.body)
	}
}

func TestR3MPRoomDismissOnTeamDismiss(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	leader := newMPTestClient(t, reg, e, 32, 3201, "example_leader")
	member := newMPTestClient(t, reg, e, 33, 3202, "example_member")

	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{
		"team_name": "example_team", "character_id": 101001,
	}))
	if got := statusOf(leader.readUntil(2407)); got != "StatusCode_OK" {
		t.Fatalf("create status = %q", got)
	}
	mp.HandleTeamJoin(e, member.sess, member.packet(2445, map[string]any{
		"team_id": 1, "character_id": 101002,
	}))
	if got := statusOf(member.readUntil(2446)); got != "StatusCode_OK" {
		t.Fatalf("join status = %q", got)
	}
	leader.drain()
	member.drain()

	if !mp.SetMemberReady(e, 3201, true) || !mp.SetMemberReady(e, 3202, true) {
		t.Fatal("SetMemberReady failed")
	}
	leader.drain()
	member.drain()

	mp.HandleGameStart(e, leader.sess, leader.packet(2431, map[string]any{}))
	if got := statusOf(leader.readUntil(2432)); got != "StatusCode_OK" {
		t.Fatalf("start status = %q", got)
	}
	leader.readUntil(2465)
	leader.readUntil(2468)
	member.readUntil(2465)
	member.readUntil(2468)
	leader.drain()
	member.drain()

	mp.HandleTeamDismiss(e, leader.sess, leader.packet(2451, map[string]any{}))
	leader.readUntil(2452)
	for _, c := range []*mpTestClient{leader, member} {
		c.readUntil(2453)
		notice := c.readUntil(2467)
		if statusOf(notice) != "StatusCode_OK" || asUint(notice.body["team_id"]) != 1 {
			t.Fatalf("2467 = %+v", notice.body)
		}
	}
}

func TestR3MPRoomDismissOnLastExit(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	leader := newMPTestClient(t, reg, e, 34, 3401, "example_leader")
	member := newMPTestClient(t, reg, e, 35, 3402, "example_member")

	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{
		"team_name": "example_team", "character_id": 101001,
	}))
	if got := statusOf(leader.readUntil(2407)); got != "StatusCode_OK" {
		t.Fatalf("create status = %q", got)
	}
	mp.HandleTeamJoin(e, member.sess, member.packet(2445, map[string]any{
		"team_id": 1, "character_id": 101002,
	}))
	member.readUntil(2446)
	leader.drain()
	member.drain()

	if !mp.SetMemberReady(e, 3401, true) || !mp.SetMemberReady(e, 3402, true) {
		t.Fatal("SetMemberReady failed")
	}
	leader.drain()
	member.drain()

	mp.HandleGameStart(e, leader.sess, leader.packet(2431, map[string]any{}))
	leader.readUntil(2432)
	leader.readUntil(2465)
	leader.readUntil(2468)
	member.readUntil(2465)
	member.readUntil(2468)
	leader.drain()
	member.drain()

	mp.HandleRoomExit(e, leader.sess, leader.packet(2517, map[string]any{}))
	leader.readUntil(2518)
	member.readUntil(2519)
	mp.HandleRoomExit(e, member.sess, member.packet(2517, map[string]any{}))
	member.readUntil(2518)
	notice := leader.readUntil(2467)
	if statusOf(notice) != "StatusCode_OK" || asUint(notice.body["team_id"]) != 1 {
		t.Fatalf("2467 = %+v", notice.body)
	}
}

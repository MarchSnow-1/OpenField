// 本文件对离线好友名片与「传送身边」1201 回包做回归测试，确保离线状态不被伪造成刚登录且失败码区分离线与权限
// 测试数据使用 example 通用占位编号，会话经 net.Pipe 绑定并按真实描述符严格编解码
//
// This file holds regression tests for offline friend cards and the 1201 teleport-beside reply, ensuring offline state is not faked as a recent login and that offline and permission failures use distinct codes
// Fixtures use generic example IDs, and sessions are bound over net.Pipe with strict descriptor encoding and decoding
package game

import (
	"context"
	"strconv"
	"testing"

	"openfield/internal/netx"
)

// TestFriendOfflineCardUsesPersistedLoginTime 验证离线好友 isOnline 为 false 且 lastLoginTime 取自档案时间而非当前时间
// TestFriendOfflineCardUsesPersistedLoginTime verifies an offline friend reports isOnline false and a persisted lastLoginTime instead of the current time
func TestFriendOfflineCardUsesPersistedLoginTime(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	requester := env.addPetClient(t, 4001)
	friendPID := uint32(4002)
	friend := env.addPetClient(t, friendPID)
	env.engine.unregisterOnlineSession(friendPID, friend.sess)

	profile, err := env.engine.store.GetPlayer(context.Background(), friendPID)
	if err != nil {
		t.Fatalf("get friend profile: %v", err)
	}
	want := strconv.FormatInt(profile.RegisterTime, 10)

	brief := env.engine.buildOtherPlayerInfo(friendPID)
	if brief["isOnline"] != false {
		t.Fatalf("offline friend isOnline = %v, want false", brief["isOnline"])
	}
	if got, _ := brief["lastLoginTime"].(string); got != want {
		t.Fatalf("lastLoginTime = %q, want persisted %q", got, want)
	}

	rsp := captureFrame(t, env, requester, 1966, 1965, map[string]any{"playerId": friendPID}, func(pkt netx.Packet) {
		env.engine.handleOtherPlayerInfo(requester.sess, pkt)
	})
	info, ok := rsp["otherInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1966 otherInfo must be a brief profile: %v", rsp)
	}
	// protojson 默认省略默认值，isOnline 为 false 时键会缺失，缺失与 false 都表示不在线
	// protojson omits default values, so isOnline false may be absent; absence and false both mean offline
	if got, present := info["isOnline"]; present && got != false {
		t.Fatalf("1966 isOnline = %v, want false", got)
	}
	if got, _ := info["lastLoginTime"].(string); got != want {
		t.Fatalf("1966 lastLoginTime = %q, want persisted %q", got, want)
	}
}

// TestFriendOfflineTeleportUsesChannelJoinStatus 验证对离线好友点击「传送身边」时 1202 使用专属失败码并回显目标编号
// TestFriendOfflineTeleportUsesChannelJoinStatus verifies the 1202 reply to teleporting beside an offline friend uses the dedicated status and echoes the target ID
func TestFriendOfflineTeleportUsesChannelJoinStatus(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	requester := env.addPetClient(t, 4101)
	friendPID := uint32(4102)
	friend := env.addPetClient(t, friendPID)
	st := env.engine.loadSocialExt(requester.pid)
	st.Friends[friendPID] = true
	env.engine.saveSocialExt(requester.pid, st)
	env.engine.unregisterOnlineSession(friendPID, friend.sess)

	rsp := captureFrame(t, env, requester, 1202, 1201, map[string]any{"target_player_label": friendPID}, func(pkt netx.Packet) {
		env.engine.handleChangeSceneChannel(requester.sess, pkt)
	})
	if got, _ := rsp["status"].(string); got != "StatusCode_CANT_JOIN_PLAYER_CURRENT_SCENE_CHANNEL" {
		t.Fatalf("offline teleport status = %v, want CANT_JOIN_PLAYER_CURRENT_SCENE_CHANNEL: %v", got, rsp)
	}
	if got, _ := rsp["target_player_id"].(float64); got != float64(friendPID) {
		t.Fatalf("target_player_id = %v, want %d", got, friendPID)
	}
}

// TestFriendTeleportRejectsNonFriendWithBadReq 验证在线但非好友非队友的目标仍维持 BAD_REQ，避免离线码覆盖权限失败
// TestFriendTeleportRejectsNonFriendWithBadReq verifies an online target without a friend or teammate relation still yields BAD_REQ instead of the offline status
func TestFriendTeleportRejectsNonFriendWithBadReq(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	requester := env.addPetClient(t, 4201)
	targetPID := uint32(4202)
	target := env.addPetClient(t, targetPID)
	requester.sess.SetLocation(9999, 4201)
	target.sess.SetLocation(9999, 4202)

	rsp := captureFrame(t, env, requester, 1202, 1201, map[string]any{"target_player_label": targetPID}, func(pkt netx.Packet) {
		env.engine.handleChangeSceneChannel(requester.sess, pkt)
	})
	if got, _ := rsp["status"].(string); got != "StatusCode_BAD_REQ" {
		t.Fatalf("non-friend teleport status = %v, want BAD_REQ: %v", got, rsp)
	}
	if got, _ := rsp["target_player_id"].(float64); got != float64(targetPID) {
		t.Fatalf("target_player_id = %v, want %d", got, targetPID)
	}
}

// TestFriendTeleportAllowsNeighborInSameChannel 验证同 scene+channel 的身边玩家无需好友关系也能跟随且 1202 回显目标编号
// TestFriendTeleportAllowsNeighborInSameChannel verifies a neighbor in the same scene and channel can follow without a friend relation and that 1202 echoes the target ID
func TestFriendTeleportAllowsNeighborInSameChannel(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	requester := env.addPetClient(t, 4301)
	targetPID := uint32(4302)
	target := env.addPetClient(t, targetPID)
	const sceneID, channelID = uint32(9999), uint32(4300)
	requester.sess.SetLocation(sceneID, channelID)
	target.sess.SetLocation(sceneID, channelID)

	if !env.engine.canFollowTarget(requester.pid, targetPID) {
		t.Fatalf("same scene+channel neighbor should be followable without a friend relation")
	}
	rsp := captureFrame(t, env, requester, 1202, 1201, map[string]any{"target_player_label": targetPID}, func(pkt netx.Packet) {
		env.engine.handleChangeSceneChannel(requester.sess, pkt)
	})
	if got, _ := rsp["status"].(string); got != "StatusCode_OK" {
		t.Fatalf("neighbor teleport status = %v, want OK: %v", got, rsp)
	}
	if got, _ := rsp["target_player_id"].(float64); got != float64(targetPID) {
		t.Fatalf("target_player_id = %v, want %d", got, targetPID)
	}
}

// 本文件验证 1208 时段对时帧的载荷形状与权威描述符兼容性
//
// This file verifies the payload shape and authoritative descriptor compatibility of the 1208 time-of-day sync frame
package game

import (
	"encoding/json"
	"testing"

	"openfield/internal/protocol"
)

// TestSceneTimeSyncNoticeShape 验证对时帧的编号、动作类型与时段值都能被协议正确编码解码
//
// TestSceneTimeSyncNoticeShape verifies the id, action type and time-of-day value all survive a protocol round trip
func TestSceneTimeSyncNoticeShape(t *testing.T) {
	t.Parallel()
	const (
		witnessPID = uint32(10002)
		todTime    = uint32(12345)
	)

	notice := buildSceneTimeSyncNotice(witnessPID, todTime)
	raw, err := json.Marshal(notice)
	if err != nil {
		t.Fatalf("marshal notice: %v", err)
	}

	// 用权威描述符编码再解码，确保字段名与枚举名都被协议接受
	//
	// Encode and decode through the authoritative descriptor so both field names and the enum name are accepted by the protocol
	reg := sharedClientRegistry(t)
	payload, err := reg.EncodeJSON(1208, raw)
	if err != nil {
		t.Fatalf("encode 1208: %v", err)
	}
	_, msg, _, err := reg.DecodeBody(1208, 0, payload)
	if err != nil {
		t.Fatalf("decode 1208: %v", err)
	}
	decodedRaw, err := protocol.MarshalJSON(msg)
	if err != nil {
		t.Fatalf("marshal decoded 1208: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(decodedRaw, &decoded); err != nil {
		t.Fatalf("unmarshal decoded 1208: %v", err)
	}

	data, ok := decoded["data"].([]any)
	if !ok || len(data) != 1 {
		t.Fatalf("1208 data = %v, want one entry", decoded["data"])
	}
	entry, ok := data[0].(map[string]any)
	if !ok {
		t.Fatalf("1208 data[0] has type %T", data[0])
	}
	if got, _ := entry["player_id"].(float64); uint32(got) != witnessPID {
		t.Fatalf("player_id = %v, want %d", entry["player_id"], witnessPID)
	}

	serverData, ok := entry["serverData"].([]any)
	if !ok || len(serverData) != 1 {
		t.Fatalf("serverData = %v, want one entry", entry["serverData"])
	}
	inner, ok := serverData[0].(map[string]any)
	if !ok {
		t.Fatalf("serverData[0] has type %T", serverData[0])
	}
	if inner["action_type"] != "SceneActionType_TOD_UPDATE" {
		t.Fatalf("action_type = %v, want SceneActionType_TOD_UPDATE", inner["action_type"])
	}
	if got, _ := inner["tod_time"].(float64); uint32(got) != todTime {
		t.Fatalf("tod_time = %v, want %d", inner["tod_time"], todTime)
	}
}

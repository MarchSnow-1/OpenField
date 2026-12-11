// 本文件回归测试 1203 移动同步帧中的 ping 字段在转发 1206 与频道快照前被钳制到 100 毫秒
// 高 RTT 发送者的原始 ping 不再把接收端回放缓冲放大到 1~2 秒，低 ping 则原样保留
//
// This file regression-tests that the ping field of a 1203 movement sync frame is clamped to 100 before 1206 forwarding and channel snapshotting
// A high-RTT sender's original ping no longer inflates the receiver replay buffer to 1-2 seconds while low pings stay unchanged
package game

import (
	"strconv"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
)

func sceneSyncPingFromRecord(t *testing.T, rec interface {
	Get(protoreflect.FieldDescriptor) protoreflect.Value
	Descriptor() protoreflect.MessageDescriptor
}) string {
	t.Helper()
	fd := rec.Descriptor().Fields().ByName("ping")
	if fd == nil {
		t.Fatal("rec has no ping field")
	}
	switch fd.Kind() {
	case protoreflect.StringKind:
		return rec.Get(fd).String()
	case protoreflect.Int64Kind, protoreflect.Int32Kind:
		return strconv.FormatInt(rec.Get(fd).Int(), 10)
	default:
		t.Fatalf("unexpected ping kind %v", fd.Kind())
		return ""
	}
}

func pingFrom1206Frame(t *testing.T, frame r2Frame) string {
	t.Helper()
	data, ok := frame.body["data"].([]any)
	if !ok {
		t.Fatalf("1206 data is not a list: %T", frame.body["data"])
	}
	for _, entry := range data {
		entryMap, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		records, ok := entryMap["data"].([]any)
		if !ok {
			continue
		}
		for _, record := range records {
			recordMap, ok := record.(map[string]any)
			if !ok {
				continue
			}
			if ping, ok := recordMap["ping"]; ok {
				switch v := ping.(type) {
				case string:
					return v
				case float64:
					return strconv.FormatInt(int64(v), 10)
				}
			}
		}
	}
	t.Fatalf("1206 frame has no ping: %+v", frame.body)
	return ""
}

func TestSceneSyncPingClamp(t *testing.T) {
	t.Parallel()
	h := newR2EngineHarness(t)
	sender := h.newR2Client(2001, "example-sender")
	receiver := h.newR2Client(2002, "example-receiver")
	sender.sess.SetLocation(DefaultHubSceneID, 1)
	receiver.sess.SetLocation(DefaultHubSceneID, 1)
	h.e.scenes.Join(sender.sess, DefaultHubSceneID, 1)
	h.e.scenes.Join(receiver.sess, DefaultHubSceneID, 1)

	for _, tc := range []struct {
		input string
		want  string
	}{
		{input: "950", want: "100"},
		{input: "45", want: "45"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			sender.dispatch(h.e, 1203, map[string]any{
				"data": map[string]any{"ping": tc.input},
			})

			snaps := h.e.scenes.PeerSnapshots(DefaultHubSceneID, 1, receiver.sess.ID())
			if len(snaps) == 0 {
				t.Fatal("sender snapshot was not cached")
			}
			if got := sceneSyncPingFromRecord(t, snaps[0].Record); got != tc.want {
				t.Fatalf("snapshot ping = %s, want %s", got, tc.want)
			}

			frame := receiver.readUntil(1206)
			if got := pingFrom1206Frame(t, frame); got != tc.want {
				t.Fatalf("forwarded 1206 ping = %s, want %s", got, tc.want)
			}
		})
	}
}

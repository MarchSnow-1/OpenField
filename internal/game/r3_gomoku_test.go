// 本文件校验联机五子棋 Notice 的字段齐全性、取值与发送时机
// 各通知帧使用 DiscardUnknown:false 的 protojson 严格解码，确保字段名和类型与描述符一致
//
// This file verifies online Gomoku notice field completeness, values, and send ordering
// Every notice frame is decoded with protojson DiscardUnknown:false so field names and types must match the descriptor
package game

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/protocol"
)

// r3StrictFrame 读取指定 MsgID 的下一帧并用 DiscardUnknown:false 严格解码
//
// r3StrictFrame reads the next frame for a MsgID and decodes it strictly with DiscardUnknown:false
func (c *gomokuClient) r3StrictFrame(t *testing.T, msgID uint32) (map[string]any, *dynamicpb.Message) {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var lb [2]byte
		if _, err := io.ReadFull(c.reader, lb[:]); err != nil {
			t.Fatalf("r3 read headLen waiting for %d: %v", msgID, err)
		}
		hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
		if _, err := io.ReadFull(c.reader, hb); err != nil {
			t.Fatalf("r3 read head waiting for %d: %v", msgID, err)
		}
		head, err := c.reg.DecodePacketHead(hb)
		if err != nil {
			t.Fatalf("r3 decode head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(c.reader, body); err != nil {
			t.Fatalf("r3 read body: %v", err)
		}
		if head.Flag&1 == 1 {
			body, err = snappy.Decode(nil, body)
			if err != nil {
				t.Fatalf("r3 snappy decode: %v", err)
			}
		}
		if head.MsgID != msgID {
			continue
		}
		md, ok := c.reg.ByMsgID[msgID]
		if !ok {
			t.Fatalf("r3 msg %d missing from descriptor", msgID)
		}
		_, decoded, _, err := c.reg.DecodeBody(msgID, 0, body)
		if err != nil {
			t.Fatalf("r3 decode body %d: %v", msgID, err)
		}
		if decoded == nil {
			t.Fatalf("r3 nil message for %d", msgID)
		}
		jb, err := protocol.MarshalJSON(decoded)
		if err != nil {
			t.Fatalf("r3 marshal json %d: %v", msgID, err)
		}
		strict := dynamicpb.NewMessage(md)
		if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(jb, strict); err != nil {
			t.Fatalf("r3 strict decode %d: %v", msgID, err)
		}
		var out map[string]any
		if err := json.Unmarshal(jb, &out); err != nil {
			t.Fatalf("r3 unmarshal json %d: %v", msgID, err)
		}
		return out, decoded
	}
}

// r3RequireFields 断言严格解码后的消息包含全部指定字段
//
// r3RequireFields asserts that a strictly decoded message carries every named field
func r3RequireFields(t *testing.T, msg protoreflect.Message, names ...string) {
	t.Helper()
	fields := msg.Descriptor().Fields()
	for _, name := range names {
		fd := fields.ByName(protoreflect.Name(name))
		if fd == nil {
			t.Fatalf("r3 field %s absent from descriptor", name)
		}
		if !msg.Has(fd) {
			t.Fatalf("r3 field %s not set in %s: %v", name, msg.Descriptor().Name(), msg)
		}
	}
}

// r3RequireAbsent 断言严格解码后的消息未携带指定字段
//
// r3RequireAbsent asserts that a strictly decoded message omits every named field
func r3RequireAbsent(t *testing.T, msg protoreflect.Message, names ...string) {
	t.Helper()
	fields := msg.Descriptor().Fields()
	for _, name := range names {
		fd := fields.ByName(protoreflect.Name(name))
		if fd == nil {
			continue
		}
		if msg.Has(fd) {
			t.Fatalf("r3 field %s should be absent in %s: %v", name, msg.Descriptor().Name(), msg)
		}
	}
}

// r3ExpectNoFrame 确认客户端在短时间内没有收到帧，用于验证服务端不主动下发棋盘
//
// r3ExpectNoFrame checks that a client receives no frame within a short window, proving the server does not push the board on its own
func (c *gomokuClient) r3ExpectNoFrame(t *testing.T) {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(120 * time.Millisecond))
	var lb [2]byte
	if _, err := io.ReadFull(c.reader, lb[:]); err == nil {
		t.Fatalf("r3 unexpected frame arrived before the client requested the board")
	}
	_ = c.conn.SetReadDeadline(time.Time{})
}

// TestGomokuNoticeContractStrict 校验各 Notice 的字段、取值与发送顺序
//
// TestGomokuNoticeContractStrict checks notice fields, values, and send order
func TestGomokuNoticeContractStrict(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	const boardID int64 = 9101
	first := env.addClient(t, 9101)
	second := env.addClient(t, 9102)

	env.call(t, first, 4602, map[string]any{"id": boardID, "coin_num": 0})
	expectStatus(t, first.response(t, 4603), "StatusCode_OK")
	env.call(t, second, 4602, map[string]any{"id": boardID, "coin_num": 0})
	expectStatus(t, second.response(t, 4603), "StatusCode_OK")

	// 4606 只读 status 与 first_player_id，双方名单字段不在通知内
	//
	// 4606 reads only status and first_player_id, so the two player-list fields stay out of the notice
	for _, c := range []*gomokuClient{first, second} {
		notice, strict := c.r3StrictFrame(t, 4606)
		r3RequireFields(t, strict, "status", "first_player_id")
		r3RequireAbsent(t, strict, "player1_id", "player2_id")
		if notice["status"] != "StatusCode_OK" || notice["first_player_id"] != "9101" {
			t.Fatalf("r3 4606 notice = %v", notice)
		}
	}

	// 配对完成后服务端等待客户端 4609，不主动下发 4610
	//
	// After pairing the server waits for the client 4609 instead of pushing 4610 on its own
	first.r3ExpectNoFrame(t)
	second.r3ExpectNoFrame(t)
	env.call(t, first, 4609, map[string]any{"id": boardID})
	boardRsp, boardStrict := first.r3StrictFrame(t, 4610)
	r3RequireFields(t, boardStrict, "status", "boardState")
	if boardRsp["boardState"] != gomokuStatusStart {
		t.Fatalf("r3 boardState = %v, want Start", boardRsp["boardState"])
	}

	watcher := env.addClient(t, 9103)
	env.call(t, watcher, 4604, map[string]any{"id": boardID})
	expectStatus(t, watcher.response(t, 4605), "StatusCode_OK")
	for _, c := range []*gomokuClient{first, second, watcher} {
		_, strict := c.r3StrictFrame(t, 4607)
		r3RequireFields(t, strict, "status")
		r3RequireAbsent(t, strict, "id")
	}

	env.call(t, first, 4617, map[string]any{"id": boardID})
	expectStatus(t, first.response(t, 4618), "StatusCode_OK")
	for _, c := range []*gomokuClient{first, second} {
		notice, strict := c.r3StrictFrame(t, 4619)
		r3RequireFields(t, strict, "first_player_id", "turn_deadline")
		r3RequireAbsent(t, strict, "id")
		if got, _ := notice["first_player_id"].(float64); got != 9101 {
			t.Fatalf("r3 4619 first_player_id = %v, want 9101", notice)
		}
		if got, _ := notice["turn_deadline"].(string); got == "" || got == "0" {
			t.Fatalf("r3 4619 turn_deadline = %v, want positive deadline", notice)
		}
	}

	env.call(t, first, 4611, map[string]any{"id": boardID, "row": 6, "col": 6})
	expectStatus(t, first.response(t, 4612), "StatusCode_OK")
	for _, c := range []*gomokuClient{first, second, watcher} {
		notice, decoded := c.r3StrictFrame(t, 4613)
		r3RequireFields(t, decoded, "row", "col", "chess", "next_player_id", "turn_deadline")
		r3RequireAbsent(t, decoded, "id")
		if got, _ := notice["chess"].(float64); got != 1 {
			t.Fatalf("r3 4613 chess = %v, want 1", notice)
		}
		if got, _ := notice["row"].(float64); got != 6 {
			t.Fatalf("r3 4613 row = %v, want 6", notice)
		}
		if got, _ := notice["col"].(float64); got != 6 {
			t.Fatalf("r3 4613 col = %v, want 6", notice)
		}
		// 未成五时 is_win 取默认假值，proto3 标量在链路上省略默认值，读取结果仍为假
		//
		// With no five in a row is_win keeps its default false, which proto3 omits on the wire while reads still return false
		winFD := decoded.Descriptor().Fields().ByName("is_win")
		if winFD == nil || decoded.Get(winFD).Bool() {
			t.Fatalf("r3 4613 is_win should read false before five in a row: %v", notice)
		}
	}

	env.call(t, second, 4614, map[string]any{"id": boardID})
	expectStatus(t, second.response(t, 4615), "StatusCode_OK")
	for _, c := range []*gomokuClient{first, second, watcher} {
		notice, strict := c.r3StrictFrame(t, 4616)
		r3RequireFields(t, strict, "player_id", "is_player")
		r3RequireAbsent(t, strict, "id")
		if got, _ := notice["player_id"].(float64); got != 9102 {
			t.Fatalf("r3 4616 player_id = %v, want 9102", notice)
		}
		if won, _ := notice["is_player"].(bool); !won {
			t.Fatalf("r3 4616 is_player = %v, want true", notice)
		}
	}
	for _, c := range []*gomokuClient{first, second} {
		expectStatus(t, c.response(t, 4620), "StatusCode_OK")
		notice, strict := c.r3StrictFrame(t, 4608)
		r3RequireFields(t, strict, "status", "winner_id", "over_reason")
		r3RequireAbsent(t, strict, "id")
		if notice["winner_id"] != "9101" {
			t.Fatalf("r3 4608 winner_id = %v, want 9101", notice)
		}
		if notice["over_reason"] != gomokuOverLeave {
			t.Fatalf("r3 4608 over_reason = %v, want Leave", notice)
		}
	}
}

// TestGomokuNoticeWinFlagStrict 验证五连获胜时 4613 在链路上携带 is_win=true 并完成结算
//
// TestGomokuNoticeWinFlagStrict verifies that a winning move puts is_win=true on the wire in 4613 and triggers settlement
func TestGomokuNoticeWinFlagStrict(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	const boardID int64 = 9104
	first := env.addClient(t, 9105)
	second := env.addClient(t, 9106)

	env.call(t, first, 4602, map[string]any{"id": boardID, "coin_num": 0})
	expectStatus(t, first.response(t, 4603), "StatusCode_OK")
	env.call(t, second, 4602, map[string]any{"id": boardID, "coin_num": 0})
	expectStatus(t, second.response(t, 4603), "StatusCode_OK")
	first.response(t, 4606)
	second.response(t, 4606)

	env.call(t, first, 4617, map[string]any{"id": boardID})
	expectStatus(t, first.response(t, 4618), "StatusCode_OK")
	first.response(t, 4619)
	second.response(t, 4619)

	moves := []struct {
		client   *gomokuClient
		row, col int
	}{
		{first, 6, 1}, {second, 9, 1},
		{first, 6, 2}, {second, 9, 2},
		{first, 6, 3}, {second, 9, 3},
		{first, 6, 4}, {second, 9, 4},
		{first, 6, 5},
	}
	for i, mv := range moves {
		env.call(t, mv.client, 4611, map[string]any{"id": boardID, "row": mv.row, "col": mv.col})
		expectStatus(t, mv.client.response(t, 4612), "StatusCode_OK")
		wantWin := i == len(moves)-1
		for _, c := range []*gomokuClient{first, second} {
			_, decoded := c.r3StrictFrame(t, 4613)
			r3RequireFields(t, decoded, "row", "col", "chess", "next_player_id", "turn_deadline")
			winFD := decoded.Descriptor().Fields().ByName("is_win")
			if winFD == nil {
				t.Fatalf("r3 move %d is_win absent from descriptor", i)
			}
			if wantWin {
				r3RequireFields(t, decoded, "is_win")
			}
			if got := decoded.Get(winFD).Bool(); got != wantWin {
				t.Fatalf("r3 move %d is_win = %v, want %v", i, got, wantWin)
			}
		}
	}
	for _, c := range []*gomokuClient{first, second} {
		expectStatus(t, c.response(t, 4620), "StatusCode_OK")
		expectStatus(t, c.response(t, 4608), "StatusCode_OK")
	}
}

// 本文件校验 2302/2304/2306/2308 GenericRsp 的 Params 字段类型与取值
// 全部载荷均用 DiscardUnknown:false 严格解码，字段名或类型标签写错会在测试中直接失败
//
// This file checks the Params field types and values of the 2302/2304/2306/2308 GenericRsp payloads
// Every payload is decoded with DiscardUnknown:false so a wrong field name or type tag fails the test immediately
package game

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/netx"
	"openfield/internal/protocol"
)

// r3GenericRegistry 返回整轮测试共享的协议注册表
//
// r3GenericRegistry returns the protocol registry shared across the whole test run
func r3GenericRegistry(t *testing.T) *protocol.Registry {
	t.Helper()
	return sharedClientRegistry(t)
}

// r3GenericStrict 把载荷 JSON 按真实描述符严格解码，未知字段不会被静默丢弃
//
// r3GenericStrict decodes a payload as JSON against the real descriptor and never drops unknown fields silently
func r3GenericStrict(t *testing.T, reg *protocol.Registry, msgID uint32, body map[string]any) *dynamicpb.Message {
	t.Helper()
	md, ok := reg.ByMsgID[msgID]
	if !ok {
		t.Fatalf("msg %d missing from descriptor", msgID)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal msg %d: %v", msgID, err)
	}
	msg := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(raw, msg); err != nil {
		t.Fatalf("strict decode msg %d: %v, body=%s", msgID, err, raw)
	}
	return msg
}

// r3GenericEnumName 读取指定枚举字段的名称，用于断言 StatusCode 与 CommonParamType
//
// r3GenericEnumName reads the name of an enum field to assert StatusCode and CommonParamType values
func r3GenericEnumName(t *testing.T, msg protoreflect.Message, field string) string {
	t.Helper()
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name(field))
	if fd == nil || fd.Kind() != protoreflect.EnumKind {
		t.Fatalf("%s is not an enum field", field)
	}
	if !msg.Has(fd) {
		t.Fatalf("enum field %s not set", field)
	}
	num := msg.Get(fd).Enum()
	value := fd.Enum().Values().ByNumber(num)
	if value == nil {
		t.Fatalf("enum field %s has unknown number %d", field, num)
	}
	return string(value.Name())
}

// r3GenericU32 读取指定的 uint32 字段，用于断言 generic_msg_id
//
// r3GenericU32 reads a uint32 field to assert the generic_msg_id value
func r3GenericU32(t *testing.T, msg protoreflect.Message, field string) uint32 {
	t.Helper()
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name(field))
	if fd == nil || fd.Kind() != protoreflect.Uint32Kind {
		t.Fatalf("%s is not a uint32 field", field)
	}
	if !msg.Has(fd) {
		t.Fatalf("uint32 field %s not set", field)
	}
	return uint32(msg.Get(fd).Uint())
}

// r3GenericParamAt 取 Params 中指定下标的 CommonParam 并校验数量
//
// r3GenericParamAt returns the CommonParam at the requested Params index and checks the list length
func r3GenericParamAt(t *testing.T, msg protoreflect.Message, index int) protoreflect.Message {
	t.Helper()
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name("params"))
	if fd == nil || fd.Kind() != protoreflect.MessageKind || !fd.IsList() {
		t.Fatalf("params is not a repeated message field")
	}
	list := msg.Get(fd).List()
	if list.Len() <= index {
		t.Fatalf("params len = %d want more than %d", list.Len(), index)
	}
	return list.Get(index).Message()
}

// r3GenericParamsLen 返回严格解码后的 Params 元素数量
//
// r3GenericParamsLen returns the number of Params entries after strict decoding
func r3GenericParamsLen(t *testing.T, msg protoreflect.Message) int {
	t.Helper()
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name("params"))
	if fd == nil || !fd.IsList() {
		t.Fatalf("params is not a repeated field")
	}
	return msg.Get(fd).List().Len()
}

// r3GenericParamScalar 读取 CommonParam 中指定标量字段的原始值
//
// r3GenericParamScalar reads the raw value of a named scalar field on a CommonParam
func r3GenericParamScalar(t *testing.T, param protoreflect.Message, field string) protoreflect.Value {
	t.Helper()
	fd := param.Descriptor().Fields().ByName(protoreflect.Name(field))
	if fd == nil {
		t.Fatalf("CommonParam field %s missing", field)
	}
	return param.Get(fd)
}

// TestR3Generic2304DurationIntValue 校验 2304 时长通知的 Params[0].IntValue 与 gid=1 在严格描述符下不丢字段
//
// TestR3Generic2304DurationIntValue verifies the 2304 duration notice keeps Params[0].IntValue and gid=1 under strict descriptors
func TestR3Generic2304DurationIntValue(t *testing.T) {
	t.Parallel()
	reg := r3GenericRegistry(t)
	msg := r3GenericStrict(t, reg, 2304, GenericDurationRspBody(2259124))
	if got := r3GenericEnumName(t, msg, "status"); got != mpOK {
		t.Fatalf("status = %q want %q", got, mpOK)
	}
	if got := r3GenericU32(t, msg, "generic_msg_id"); got != genericMsgDuration {
		t.Fatalf("generic_msg_id = %d want %d", got, genericMsgDuration)
	}
	if got := r3GenericParamsLen(t, msg); got != 1 {
		t.Fatalf("params len = %d want 1", got)
	}
	param := r3GenericParamAt(t, msg, 0)
	if got := r3GenericEnumName(t, param, "param_type"); got != "COMMON_PARAM_TYPE_INT" {
		t.Fatalf("param_type = %q want COMMON_PARAM_TYPE_INT", got)
	}
	if got := r3GenericParamScalar(t, param, "int_value").Int(); got != 2259124 {
		t.Fatalf("int_value = %d want 2259124", got)
	}
}

// TestR3Generic2306ReadyBoolValue 校验 2306 准备态回包的 Status==OK 与 Params[0].BoolValue 在严格描述符下无丢弃
//
// TestR3Generic2306ReadyBoolValue verifies the 2306 ready reply keeps Status==OK and Params[0].BoolValue under strict descriptors
func TestR3Generic2306ReadyBoolValue(t *testing.T) {
	t.Parallel()
	reg := r3GenericRegistry(t)
	for _, tc := range []struct {
		name  string
		ready bool
	}{
		{name: "ready", ready: true},
		{name: "not_ready", ready: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg := r3GenericStrict(t, reg, 2306, GenericReadyRspBody(tc.ready))
			if got := r3GenericEnumName(t, msg, "status"); got != mpOK {
				t.Fatalf("status = %q want %q", got, mpOK)
			}
			if got := r3GenericU32(t, msg, "generic_msg_id"); got != genericMsgBeaconReady {
				t.Fatalf("generic_msg_id = %d want %d", got, genericMsgBeaconReady)
			}
			if got := r3GenericParamsLen(t, msg); got != 1 {
				t.Fatalf("params len = %d want 1", got)
			}
			param := r3GenericParamAt(t, msg, 0)
			if got := r3GenericEnumName(t, param, "param_type"); got != "COMMON_PARAM_TYPE_BOOL" {
				t.Fatalf("param_type = %q want COMMON_PARAM_TYPE_BOOL", got)
			}
			if got := r3GenericParamScalar(t, param, "bool_value").Bool(); got != tc.ready {
				t.Fatalf("bool_value = %t want %t", got, tc.ready)
			}
		})
	}
}

// TestR3Generic2302IntParams 校验 2302 副本与偏好频道 gid 的 Params[0].IntValue 在严格描述符下可读
//
// TestR3Generic2302IntParams verifies the 2302 dungeon and preference-channel ids expose Params[0].IntValue under strict descriptors
func TestR3Generic2302IntParams(t *testing.T) {
	t.Parallel()
	reg := r3GenericRegistry(t)
	for _, tc := range []struct {
		name  string
		gid   uint32
		value int64
	}{
		{name: "dungeon_multi", gid: 2, value: 7},
		{name: "get_prefer_channel", gid: 8, value: 2259124},
		{name: "set_prefer_channel", gid: 9, value: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := GenericGameARspBody(mpOK, tc.gid, GenericGameAIntParams(tc.value))
			msg := r3GenericStrict(t, reg, 2302, body)
			if got := r3GenericEnumName(t, msg, "status"); got != mpOK {
				t.Fatalf("status = %q want %q", got, mpOK)
			}
			if got := r3GenericU32(t, msg, "generic_msg_id"); got != tc.gid {
				t.Fatalf("generic_msg_id = %d want %d", got, tc.gid)
			}
			if got := r3GenericParamsLen(t, msg); got != 1 {
				t.Fatalf("params len = %d want 1", got)
			}
			param := r3GenericParamAt(t, msg, 0)
			if got := r3GenericEnumName(t, param, "param_type"); got != "COMMON_PARAM_TYPE_INT" {
				t.Fatalf("param_type = %q want COMMON_PARAM_TYPE_INT", got)
			}
			if got := r3GenericParamScalar(t, param, "int_value").Int(); got != tc.value {
				t.Fatalf("int_value = %d want %d", got, tc.value)
			}
		})
	}
}

// TestR3Generic2308ParamsDispatch 校验 2308 通用回显与天气预报 Params 在严格描述符下字段齐全
//
// TestR3Generic2308ParamsDispatch verifies the 2308 echo and weather-forecast Params keep all fields under strict descriptors
func TestR3Generic2308ParamsDispatch(t *testing.T) {
	t.Parallel()
	reg := r3GenericRegistry(t)
	echo := []map[string]any{{
		"param_type":   "COMMON_PARAM_TYPE_STRING",
		"string_value": "example",
	}}
	echoMsg := r3GenericStrict(t, reg, 2308, GenericSceneBRspBody(mpOK, 4, echo))
	if got := r3GenericEnumName(t, echoMsg, "status"); got != mpOK {
		t.Fatalf("echo status = %q want %q", got, mpOK)
	}
	echoParam := r3GenericParamAt(t, echoMsg, 0)
	if got := r3GenericEnumName(t, echoParam, "param_type"); got != "COMMON_PARAM_TYPE_STRING" {
		t.Fatalf("echo param_type = %q want COMMON_PARAM_TYPE_STRING", got)
	}
	if got := r3GenericParamScalar(t, echoParam, "string_value").String(); got != "example" {
		t.Fatalf("echo string_value = %q want example", got)
	}

	now := time.Date(2026, time.January, 1, 6, 0, 0, 0, time.UTC)
	weatherMsg := r3GenericStrict(t, reg, 2308, GenericSceneBRspBody(mpOK, 4, GenericWeatherForecastParams(now)))
	if got := r3GenericU32(t, weatherMsg, "generic_msg_id"); got != 4 {
		t.Fatalf("weather generic_msg_id = %d want 4", got)
	}
	if got := r3GenericParamsLen(t, weatherMsg); got != 12 {
		t.Fatalf("weather params len = %d want 12", got)
	}
	first := r3GenericParamAt(t, weatherMsg, 0)
	if got := r3GenericParamScalar(t, first, "int_value").Int(); got != 6 {
		t.Fatalf("first weather hour = %d want 6", got)
	}
	if got := r3GenericParamScalar(t, first, "string_value").String(); got != "0" {
		t.Fatalf("first weather type = %q want 0", got)
	}
	last := r3GenericParamAt(t, weatherMsg, 11)
	if got := r3GenericParamScalar(t, last, "int_value").Int(); got != 17 {
		t.Fatalf("last weather hour = %d want 17", got)
	}
}

// r3GenericNoopHandler 在测试会话中丢弃上行包，仅用于验证服务端下行帧
//
// r3GenericNoopHandler drops inbound packets in test sessions and only serves outbound frame verification
type r3GenericNoopHandler struct{}

func (r3GenericNoopHandler) OnConnect(*netx.Session)             {}
func (r3GenericNoopHandler) OnPacket(*netx.Session, netx.Packet) {}
func (r3GenericNoopHandler) OnDisconnect(*netx.Session)          {}

// TestR3Generic2304DurationPushFrame 验证 PushGenericDurationNotice 真实发出 2304 帧且载荷可被严格解码
//
// TestR3Generic2304DurationPushFrame verifies PushGenericDurationNotice really emits a 2304 frame whose payload decodes strictly
func TestR3Generic2304DurationPushFrame(t *testing.T) {
	t.Parallel()
	reg := r3GenericRegistry(t)
	e := NewTestEngine(t, testConfig(t), reg, nil, nil)
	srv, cli := net.Pipe()
	defer cli.Close()
	sess := netx.NewSession(1, srv, reg, 1024, 3*time.Second)
	sess.BindPlayer(1, "example")
	go sess.Run(r3GenericNoopHandler{})
	defer sess.Close()
	e.BindMPSession(1, sess)

	team := &MPTeam{
		TeamID:  1,
		Members: map[uint32]*MPMember{1: {PlayerID: 1, CharID: 1}},
	}
	NewMPManager().PushGenericDurationNotice(e, team, 2259124)

	_ = cli.SetReadDeadline(time.Now().Add(3 * time.Second))
	var lb [2]byte
	if _, err := io.ReadFull(cli, lb[:]); err != nil {
		t.Fatalf("read head length: %v", err)
	}
	hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
	if _, err := io.ReadFull(cli, hb); err != nil {
		t.Fatalf("read head: %v", err)
	}
	head, err := reg.DecodePacketHead(hb)
	if err != nil {
		t.Fatalf("decode head: %v", err)
	}
	if head.MsgID != 2304 {
		t.Fatalf("msg id = %d want 2304", head.MsgID)
	}
	body := make([]byte, head.BodyLen)
	if _, err := io.ReadFull(cli, body); err != nil {
		t.Fatalf("read body: %v", err)
	}
	if head.Flag&1 == 1 {
		body, err = snappy.Decode(nil, body)
		if err != nil {
			t.Fatalf("snappy decode: %v", err)
		}
	}
	_, decoded, _, err := reg.DecodeBody(2304, 0, body)
	if err != nil {
		t.Fatalf("decode body: %v", err)
	}
	jb, err := protocol.MarshalJSON(decoded)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	strict := dynamicpb.NewMessage(reg.ByMsgID[2304])
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(jb, strict); err != nil {
		t.Fatalf("strict decode pushed frame: %v", err)
	}
	param := r3GenericParamAt(t, strict, 0)
	if got := r3GenericParamScalar(t, param, "int_value").Int(); got != 2259124 {
		t.Fatalf("pushed int_value = %d want 2259124", got)
	}
}

// TestR3Generic2304DurationRemainSeconds 校验按房间开始时间计算的剩余秒数在超时与未来开始时的边界行为
//
// TestR3Generic2304DurationRemainSeconds verifies remaining-second computation at the expired and future-start boundaries
func TestR3Generic2304DurationRemainSeconds(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.January, 1, 6, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		room  *MPRoomState
		total int64
		want  int64
	}{
		{name: "partial", room: &MPRoomState{StartTime: now.Add(-150 * time.Second).UnixMilli()}, total: 600, want: 450},
		{name: "expired", room: &MPRoomState{StartTime: now.Add(-900 * time.Second).UnixMilli()}, total: 600, want: 0},
		{name: "future_start", room: &MPRoomState{StartTime: now.Add(30 * time.Second).UnixMilli()}, total: 600, want: 600},
		{name: "nil_room", room: nil, total: 600, want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := roomDurationRemainSeconds(tc.room, tc.total, now); got != tc.want {
				t.Fatalf("remain = %d want %d", got, tc.want)
			}
		})
	}
}

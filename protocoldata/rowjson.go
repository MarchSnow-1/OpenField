// 本文件实现静态配置表行与 JSON 行对象之间的双向转换
// 行对象以 protobuf 字段名为键，使协议数据与 gamedata 现有的取值方式保持一致
//
// This file implements bidirectional conversion between static table rows and JSON row objects
// Row objects are keyed by protobuf field names so protocol data stays compatible with the existing gamedata accessors

package protocoldata

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// MessageToRow 把一行配置表消息转换成语义等价的 JSON 行对象
// 未赋值的隐式存在字段不会出现在结果中，读取端按默认值还原后的消息与原消息等价
//
// MessageToRow converts one config table row message into an equivalent JSON row object
// Fields without a value are omitted, and a reader restores them as defaults so the rebuilt message equals the original
func MessageToRow(msg protoreflect.Message) map[string]any {
	out := make(map[string]any, msg.Descriptor().Fields().Len())
	msg.Range(func(fd protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		out[string(fd.Name())] = fieldToJSON(fd, value)
		return true
	})
	return out
}

func fieldToJSON(fd protoreflect.FieldDescriptor, value protoreflect.Value) any {
	switch {
	case fd.IsMap():
		out := make(map[string]any, value.Map().Len())
		value.Map().Range(func(key protoreflect.MapKey, item protoreflect.Value) bool {
			out[fmt.Sprint(key.Value().Interface())] = valueToJSON(fd.MapValue(), item)
			return true
		})
		return out
	case fd.IsList():
		list := value.List()
		out := make([]any, 0, list.Len())
		for i := 0; i < list.Len(); i++ {
			out = append(out, valueToJSON(fd, list.Get(i)))
		}
		return out
	default:
		return valueToJSON(fd, value)
	}
}

func valueToJSON(fd protoreflect.FieldDescriptor, value protoreflect.Value) any {
	switch fd.Kind() {
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return MessageToRow(value.Message())
	case protoreflect.BoolKind:
		return value.Bool()
	case protoreflect.StringKind:
		return value.String()
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return value.Float()
	case protoreflect.EnumKind:
		return int64(value.Enum())
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return value.Int()
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return value.Uint()
	case protoreflect.BytesKind:
		return base64.StdEncoding.EncodeToString(value.Bytes())
	default:
		return nil
	}
}

// RowToMessage 按行消息描述符把 JSON 行对象还原成动态消息
// 行中不属于该描述符的字段会被跳过，新增字段不会让旧读取端失败
//
// RowToMessage rebuilds a dynamic message from a JSON row object using the row message descriptor
// Keys that the descriptor does not know are skipped, so an added field does not break an older reader
func RowToMessage(row map[string]any, md protoreflect.MessageDescriptor) (*dynamicpb.Message, error) {
	msg := dynamicpb.NewMessage(md)
	if err := fillMessage(msg, row); err != nil {
		return nil, err
	}
	return msg, nil
}

func fillMessage(msg protoreflect.Message, row map[string]any) error {
	fields := msg.Descriptor().Fields()
	for name, raw := range row {
		fd := fields.ByName(protoreflect.Name(name))
		if fd == nil {
			continue
		}
		if err := setField(msg, fd, raw); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func setField(msg protoreflect.Message, fd protoreflect.FieldDescriptor, raw any) error {
	switch {
	case fd.IsMap():
		return setMapField(msg, fd, raw)
	case fd.IsList():
		return setListField(msg, fd, raw)
	case fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind:
		obj, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("expect object, got %T", raw)
		}
		sub := msg.NewField(fd)
		if err := fillMessage(sub.Message(), obj); err != nil {
			return err
		}
		msg.Set(fd, sub)
		return nil
	}
	value, err := scalarValue(fd, raw)
	if err != nil {
		return err
	}
	msg.Set(fd, value)
	return nil
}

func setMapField(msg protoreflect.Message, fd protoreflect.FieldDescriptor, raw any) error {
	obj, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("expect object, got %T", raw)
	}
	values := msg.Mutable(fd).Map()
	for key, item := range obj {
		mapKey, err := mapKeyValue(fd.MapKey(), key)
		if err != nil {
			return err
		}
		if valueFd := fd.MapValue(); valueFd.Kind() == protoreflect.MessageKind || valueFd.Kind() == protoreflect.GroupKind {
			sub, ok := item.(map[string]any)
			if !ok {
				return fmt.Errorf("expect object for map value, got %T", item)
			}
			value := values.NewValue()
			if err := fillMessage(value.Message(), sub); err != nil {
				return err
			}
			values.Set(mapKey, value)
			continue
		}
		value, err := scalarValue(fd.MapValue(), item)
		if err != nil {
			return err
		}
		values.Set(mapKey, value)
	}
	return nil
}

func setListField(msg protoreflect.Message, fd protoreflect.FieldDescriptor, raw any) error {
	arr, ok := raw.([]any)
	if !ok {
		return fmt.Errorf("expect array, got %T", raw)
	}
	list := msg.Mutable(fd).List()
	for _, item := range arr {
		if fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind {
			obj, ok := item.(map[string]any)
			if !ok {
				return fmt.Errorf("expect object for list element, got %T", item)
			}
			element := list.NewElement()
			if err := fillMessage(element.Message(), obj); err != nil {
				return err
			}
			list.Append(element)
			continue
		}
		value, err := scalarValue(fd, item)
		if err != nil {
			return err
		}
		list.Append(value)
	}
	return nil
}

func scalarValue(fd protoreflect.FieldDescriptor, raw any) (protoreflect.Value, error) {
	switch fd.Kind() {
	case protoreflect.BoolKind:
		v, ok := raw.(bool)
		if !ok {
			return protoreflect.Value{}, fmt.Errorf("expect bool, got %T", raw)
		}
		return protoreflect.ValueOfBool(v), nil
	case protoreflect.StringKind:
		v, ok := raw.(string)
		if !ok {
			return protoreflect.Value{}, fmt.Errorf("expect string, got %T", raw)
		}
		return protoreflect.ValueOfString(v), nil
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		v, err := toInt64(raw)
		if err != nil {
			return protoreflect.Value{}, err
		}
		if v < math.MinInt32 || v > math.MaxInt32 {
			return protoreflect.Value{}, fmt.Errorf("value %d overflows int32", v)
		}
		return protoreflect.ValueOfInt32(int32(v)), nil
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		v, err := toInt64(raw)
		if err != nil {
			return protoreflect.Value{}, err
		}
		return protoreflect.ValueOfInt64(v), nil
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		v, err := toUint64(raw)
		if err != nil {
			return protoreflect.Value{}, err
		}
		if v > math.MaxUint32 {
			return protoreflect.Value{}, fmt.Errorf("value %d overflows uint32", v)
		}
		return protoreflect.ValueOfUint32(uint32(v)), nil
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		v, err := toUint64(raw)
		if err != nil {
			return protoreflect.Value{}, err
		}
		return protoreflect.ValueOfUint64(v), nil
	case protoreflect.FloatKind:
		v, err := toFloat64(raw)
		if err != nil {
			return protoreflect.Value{}, err
		}
		return protoreflect.ValueOfFloat32(float32(v)), nil
	case protoreflect.DoubleKind:
		v, err := toFloat64(raw)
		if err != nil {
			return protoreflect.Value{}, err
		}
		return protoreflect.ValueOfFloat64(v), nil
	case protoreflect.EnumKind:
		v, err := toInt64(raw)
		if err != nil {
			return protoreflect.Value{}, err
		}
		return protoreflect.ValueOfEnum(protoreflect.EnumNumber(v)), nil
	case protoreflect.BytesKind:
		v, ok := raw.(string)
		if !ok {
			return protoreflect.Value{}, fmt.Errorf("expect base64 string, got %T", raw)
		}
		decoded, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			return protoreflect.Value{}, fmt.Errorf("decode base64: %w", err)
		}
		return protoreflect.ValueOfBytes(decoded), nil
	default:
		return protoreflect.Value{}, fmt.Errorf("unsupported field kind %s", fd.Kind())
	}
}

func mapKeyValue(fd protoreflect.FieldDescriptor, key string) (protoreflect.MapKey, error) {
	switch fd.Kind() {
	case protoreflect.StringKind:
		return protoreflect.ValueOfString(key).MapKey(), nil
	case protoreflect.BoolKind:
		v, err := strconv.ParseBool(key)
		if err != nil {
			return protoreflect.MapKey{}, fmt.Errorf("parse map key %q: %w", key, err)
		}
		return protoreflect.ValueOfBool(v).MapKey(), nil
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		v, err := strconv.ParseInt(key, 10, 64)
		if err != nil || v < math.MinInt32 || v > math.MaxInt32 {
			return protoreflect.MapKey{}, fmt.Errorf("parse int32 map key %q", key)
		}
		return protoreflect.ValueOfInt32(int32(v)).MapKey(), nil
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		v, err := strconv.ParseUint(key, 10, 64)
		if err != nil || v > math.MaxUint32 {
			return protoreflect.MapKey{}, fmt.Errorf("parse uint32 map key %q", key)
		}
		return protoreflect.ValueOfUint32(uint32(v)).MapKey(), nil
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		v, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			return protoreflect.MapKey{}, fmt.Errorf("parse int64 map key %q: %w", key, err)
		}
		return protoreflect.ValueOfInt64(v).MapKey(), nil
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		v, err := strconv.ParseUint(key, 10, 64)
		if err != nil {
			return protoreflect.MapKey{}, fmt.Errorf("parse uint64 map key %q: %w", key, err)
		}
		return protoreflect.ValueOfUint64(v).MapKey(), nil
	default:
		return protoreflect.MapKey{}, fmt.Errorf("unsupported map key kind %s", fd.Kind())
	}
}

// toInt64 把 JSON 数字或已有整数类型统一转换为 int64
// json.Number 出现小数部分时返回错误，避免浮点截断悄悄改变配置值
//
// toInt64 normalizes a JSON number or an existing integer type to int64
// A json.Number with a fractional part makes it fail instead of silently truncating the configured value
func toInt64(raw any) (int64, error) {
	switch v := raw.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, nil
		}
		f, err := v.Float64()
		if err != nil || f != math.Trunc(f) || f < math.MinInt64 || f > math.MaxInt64 {
			return 0, fmt.Errorf("value %q is not an int64", v.String())
		}
		return int64(f), nil
	case int64:
		return v, nil
	case int32:
		return int64(v), nil
	case int:
		return int64(v), nil
	case uint64:
		if v > math.MaxInt64 {
			return 0, fmt.Errorf("value %d overflows int64", v)
		}
		return int64(v), nil
	case uint32:
		return int64(v), nil
	case float64:
		if v != math.Trunc(v) || v < math.MinInt64 || v > math.MaxInt64 {
			return 0, fmt.Errorf("value %v is not an integer", v)
		}
		return int64(v), nil
	case float32:
		return toInt64(float64(v))
	default:
		return 0, fmt.Errorf("expect integer, got %T", raw)
	}
}

func toUint64(raw any) (uint64, error) {
	switch v := raw.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			if n < 0 {
				return 0, fmt.Errorf("value %d is negative", n)
			}
			return uint64(n), nil
		}
		f, err := v.Float64()
		if err != nil || f != math.Trunc(f) || f < 0 || f > math.MaxUint64 {
			return 0, fmt.Errorf("value %q is not a uint64", v.String())
		}
		return uint64(f), nil
	case int64:
		if v < 0 {
			return 0, fmt.Errorf("value %d is negative", v)
		}
		return uint64(v), nil
	case uint64:
		return v, nil
	case int32:
		if v < 0 {
			return 0, fmt.Errorf("value %d is negative", v)
		}
		return uint64(v), nil
	case uint32:
		return uint64(v), nil
	case int:
		if v < 0 {
			return 0, fmt.Errorf("value %d is negative", v)
		}
		return uint64(v), nil
	case float64:
		if v != math.Trunc(v) || v < 0 || v > math.MaxUint64 {
			return 0, fmt.Errorf("value %v is not a uint64", v)
		}
		return uint64(v), nil
	case float32:
		return toUint64(float64(v))
	default:
		return 0, fmt.Errorf("expect integer, got %T", raw)
	}
}

func toFloat64(raw any) (float64, error) {
	switch v := raw.(type) {
	case json.Number:
		return v.Float64()
	case float64:
		return v, nil
	case float32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case int32:
		return float64(v), nil
	case int:
		return float64(v), nil
	case uint64:
		return float64(v), nil
	case uint32:
		return float64(v), nil
	default:
		return 0, fmt.Errorf("expect number, got %T", raw)
	}
}

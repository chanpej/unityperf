// Package webbridge calls a Wails service without Wails.
//
// The web viewer reuses the generated TypeScript bindings, which address a
// method by the hash of its full name. Deriving the same hash here means that
// new service methods reach the web viewer without any extra registration.
package webbridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"reflect"
)

// Bridge dispatches calls to the exported methods of one service.
type Bridge struct {
	methods map[uint32]method
}

type method struct {
	name string
	fn   reflect.Value
}

var errorType = reflect.TypeFor[error]()

// MethodID is the identifier used by the bindings generated with Wails.
func MethodID(fullName string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(fullName))
	return h.Sum32()
}

// New exposes the methods of service, a pointer to a named struct.
func New(service any) *Bridge {
	value := reflect.ValueOf(service)
	named := value.Type().Elem()
	b := &Bridge{methods: make(map[uint32]method)}
	for i := range value.NumMethod() {
		name := value.Type().Method(i).Name
		b.methods[MethodID(named.PkgPath()+"."+named.Name()+"."+name)] = method{name, value.Method(i)}
	}
	return b
}

// Has reports whether a method exists in this build.
func (b *Bridge) Has(id uint32) bool {
	_, ok := b.methods[id]
	return ok
}

// Call runs a method with a JSON array of arguments and returns its result as
// JSON, or null for methods that only return an error.
func (b *Bridge) Call(id uint32, args []byte) (result []byte, err error) {
	m, ok := b.methods[id]
	if !ok {
		return nil, errors.New("网页版不支持此功能，请使用 UnityPerf 桌面版")
	}
	defer func() {
		if reason := recover(); reason != nil {
			result, err = nil, fmt.Errorf("%s: %v", m.name, reason)
		}
	}()
	var raw []json.RawMessage
	if err := json.Unmarshal(args, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", m.name, err)
	}
	kind := m.fn.Type()
	if kind.IsVariadic() || len(raw) != kind.NumIn() {
		return nil, fmt.Errorf("%s: 需要 %d 个参数，收到 %d 个", m.name, kind.NumIn(), len(raw))
	}
	in := make([]reflect.Value, len(raw))
	for i, arg := range raw {
		value := reflect.New(kind.In(i))
		if err := json.Unmarshal(arg, value.Interface()); err != nil {
			return nil, fmt.Errorf("%s: 第 %d 个参数无效：%w", m.name, i+1, err)
		}
		in[i] = value.Elem()
	}
	var values []any
	for _, out := range m.fn.Call(in) {
		if out.Type() != errorType {
			values = append(values, out.Interface())
		} else if !out.IsNil() {
			return nil, out.Interface().(error)
		}
	}
	switch len(values) {
	case 0:
		return []byte("null"), nil
	case 1:
		return json.Marshal(values[0])
	default:
		return json.Marshal(values)
	}
}

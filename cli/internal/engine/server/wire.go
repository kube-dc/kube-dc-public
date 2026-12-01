package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// maxSafeInteger is the largest integer a JavaScript number holds exactly.
// The protocol keeps every integer on the wire at or below it.
const maxSafeInteger = 1<<53 - 1

var timeType = reflect.TypeFor[time.Time]()

// wireField is one JSON member of a struct, with embedded structs flattened
// the way encoding/json flattens them. The rules are those of the schema
// generator, so "required" means the same here as in the generated schema: a
// member without omitempty.
type wireField struct {
	index    []int
	name     string
	optional bool
	typ      reflect.Type
}

var wireFieldCache sync.Map // reflect.Type -> []wireField

func wireFields(t reflect.Type) []wireField {
	if cached, ok := wireFieldCache.Load(t); ok {
		return cached.([]wireField)
	}
	var out []wireField
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if f.Anonymous && tag == "" {
			if f.Type.Kind() != reflect.Struct {
				continue
			}
			for _, inner := range wireFields(f.Type) {
				inner.index = append([]int{i}, inner.index...)
				out = append(out, inner)
			}
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		out = append(out, wireField{index: []int{i}, name: name, typ: f.Type,
			optional: strings.Contains(","+opts+",", ",omitempty,")})
	}
	wireFieldCache.Store(t, out)
	return out
}

// outgoing returns v as it goes on the wire: a deep copy in which every
// required array or map that was nil is empty, so that it is sent as [] or {}
// and never as null, and every time is in UTC. It fails when v holds an
// integer JavaScript cannot represent exactly, or a value outside its enum:
// the generated TypeScript promises a front end neither can happen. Its
// errors name the member at fault and never repeat a value.
//
// The copy also means the server never writes into, or reads later from,
// memory the backend still owns.
func outgoing(v any) (any, error) {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return nil, nil
	}
	out, err := wireCopy(rv, true, "")
	if err != nil {
		return nil, err
	}
	return out.Interface(), nil
}

func wireCopy(v reflect.Value, required bool, path string) (reflect.Value, error) {
	t := v.Type()
	if t == timeType {
		return reflect.ValueOf(v.Interface().(time.Time).UTC()), nil
	}
	if values, ok := protocol.Enums[t]; ok {
		// An optional member that is empty is left out of the message.
		if s := v.String(); (s != "" || required) && !slices.Contains(values, s) {
			return v, fmt.Errorf("%s is not one of %s", path, strings.Join(values, ", "))
		}
		return v, nil
	}
	switch t.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return v, nil
		}
		elem, err := wireCopy(v.Elem(), true, path)
		if err != nil {
			return v, err
		}
		out := reflect.New(t.Elem())
		out.Elem().Set(elem)
		return out, nil
	case reflect.Struct:
		out := reflect.New(t).Elem()
		out.Set(v)
		for _, f := range wireFields(t) {
			fv, err := wireCopy(v.FieldByIndex(f.index), !f.optional, member(path, f.name))
			if err != nil {
				return v, err
			}
			out.FieldByIndex(f.index).Set(fv)
		}
		return out, nil
	case reflect.Slice:
		if v.IsNil() {
			if !required {
				return v, nil
			}
			return reflect.MakeSlice(t, 0, 0), nil
		}
		out := reflect.MakeSlice(t, v.Len(), v.Len())
		for i := range v.Len() {
			ev, err := wireCopy(v.Index(i), true, path+"["+strconv.Itoa(i)+"]")
			if err != nil {
				return v, err
			}
			out.Index(i).Set(ev)
		}
		return out, nil
	case reflect.Map:
		if v.IsNil() && !required {
			return v, nil
		}
		out := reflect.MakeMapWithSize(t, v.Len())
		for it := v.MapRange(); it.Next(); {
			ev, err := wireCopy(it.Value(), true, member(path, fmt.Sprint(it.Key())))
			if err != nil {
				return v, err
			}
			out.SetMapIndex(it.Key(), ev)
		}
		return out, nil
	case reflect.Int, reflect.Int64:
		if n := v.Int(); n > maxSafeInteger || n < -maxSafeInteger {
			return v, fmt.Errorf("%s is beyond 2^53, which a JavaScript number cannot hold exactly", path)
		}
	case reflect.Uint, reflect.Uint64:
		if n := v.Uint(); n > maxSafeInteger {
			return v, fmt.Errorf("%s is beyond 2^53, which a JavaScript number cannot hold exactly", path)
		}
	}
	return v, nil
}

func member(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// decodeInto reads raw into out, a pointer to one of the protocol's types,
// after checking that raw has the shape the type requires. what names the
// value in the error, for example "params".
//
// What is decoded is not raw but the object canonical rebuilt from it, which
// holds the checked members under their exact names and nothing else.
// encoding/json matches member names without regard to case and lets a later
// member overwrite an earlier one, so decoding raw itself would let
// {"format":"env","Format":"other"} pass the check as "env" and arrive as
// "other".
func decodeInto(raw json.RawMessage, out any, what string) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	checked, err := canonical(raw, reflect.TypeOf(out).Elem(), what)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(checked, out); err != nil {
		return fmt.Errorf("%s: %s", what, strings.TrimPrefix(err.Error(), "json: "))
	}
	return nil
}

// canonical checks raw against t and returns it with every object of a
// protocol type reduced to the members that type has, under their exact
// names.
//
// It reports what encoding/json accepts in silence: a required member that is
// missing or null, and a value outside its enum. Members the type does not
// know are left out, which is how the protocol says a reader treats them; a
// member that differs from a known one only by case is such a member.
func canonical(raw json.RawMessage, t reflect.Type, path string) (json.RawMessage, error) {
	raw = bytes.TrimSpace(raw)
	if t == timeType {
		return raw, nil
	}
	if values, ok := protocol.Enums[t]; ok {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("%s must be a string", path)
		}
		if !slices.Contains(values, s) {
			return nil, fmt.Errorf("%s must be one of %s", path, strings.Join(values, ", "))
		}
		return raw, nil
	}
	switch t.Kind() {
	case reflect.Pointer:
		return canonical(raw, t.Elem(), path)
	case reflect.Struct:
		var members map[string]json.RawMessage
		if len(raw) == 0 || raw[0] != '{' || json.Unmarshal(raw, &members) != nil {
			return nil, fmt.Errorf("%s must be an object", path)
		}
		var out bytes.Buffer
		out.WriteByte('{')
		for _, f := range wireFields(t) {
			value, present := members[f.name]
			null := string(bytes.TrimSpace(value)) == "null"
			switch {
			case !present && f.optional, null && f.optional:
				continue
			case !present:
				return nil, fmt.Errorf("%s is required", member(path, f.name))
			case null:
				return nil, fmt.Errorf("%s must not be null", member(path, f.name))
			}
			checked, err := canonical(value, f.typ, member(path, f.name))
			if err != nil {
				return nil, err
			}
			writeMember(&out, f.name, checked)
		}
		out.WriteByte('}')
		return out.Bytes(), nil
	case reflect.Slice:
		var items []json.RawMessage
		if len(raw) == 0 || raw[0] != '[' || json.Unmarshal(raw, &items) != nil {
			return nil, fmt.Errorf("%s must be an array", path)
		}
		var out bytes.Buffer
		out.WriteByte('[')
		for i, item := range items {
			if string(bytes.TrimSpace(item)) == "null" {
				return nil, fmt.Errorf("%s[%d] must not be null", path, i)
			}
			checked, err := canonical(item, t.Elem(), path+"["+strconv.Itoa(i)+"]")
			if err != nil {
				return nil, err
			}
			if i > 0 {
				out.WriteByte(',')
			}
			out.Write(checked)
		}
		out.WriteByte(']')
		return out.Bytes(), nil
	case reflect.Map:
		var entries map[string]json.RawMessage
		if len(raw) == 0 || raw[0] != '{' || json.Unmarshal(raw, &entries) != nil {
			return nil, fmt.Errorf("%s must be an object", path)
		}
		var out bytes.Buffer
		out.WriteByte('{')
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			checked, err := canonical(entries[key], t.Elem(), member(path, key))
			if err != nil {
				return nil, err
			}
			writeMember(&out, key, checked)
		}
		out.WriteByte('}')
		return out.Bytes(), nil
	}
	return raw, nil
}

// writeMember appends "name":value to an object that is being written.
func writeMember(out *bytes.Buffer, name string, value []byte) {
	if out.Len() > 1 {
		out.WriteByte(',')
	}
	quoted, _ := json.Marshal(name)
	out.Write(quoted)
	out.WriteByte(':')
	out.Write(value)
}

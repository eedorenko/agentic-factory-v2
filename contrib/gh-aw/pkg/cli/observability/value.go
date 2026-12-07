package observability

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// field is one key of an obj.
type field struct {
	Key   string
	Value any
}

// obj is a JSON object that keeps its keys in insertion order. Generated dashboards must be
// byte-for-byte stable, and Grafana's own exports keep the key order they were written in.
type obj []field

// kv builds an obj from alternating key and value arguments.
func kv(pairs ...any) obj {
	o := make(obj, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		key, ok := pairs[i].(string)
		if !ok {
			panic(fmt.Sprintf("observability: kv key %d is %T, not string", i, pairs[i]))
		}
		o = append(o, field{Key: key, Value: pairs[i+1]})
	}
	return o
}

func (o obj) get(key string) (any, bool) {
	for _, f := range o {
		if f.Key == key {
			return f.Value, true
		}
	}
	return nil, false
}

func (o obj) has(key string) bool {
	_, ok := o.get(key)
	return ok
}

func (o obj) keys() []string {
	keys := make([]string, len(o))
	for i, f := range o {
		keys[i] = f.Key
	}
	return keys
}

// set returns o with key set, replacing an existing value in place or appending.
func (o obj) set(key string, value any) obj {
	out := make(obj, len(o))
	copy(out, o)
	for i := range out {
		if out[i].Key == key {
			out[i].Value = value
			return out
		}
	}
	return append(out, field{Key: key, Value: value})
}

func (o obj) str(key string) (string, bool) {
	v, _ := o.get(key)
	s, ok := v.(string)
	return s, ok
}

func (o obj) list(key string) ([]any, bool) {
	v, _ := o.get(key)
	l, ok := v.([]any)
	return l, ok
}

func (o obj) mapping(key string) (obj, bool) {
	v, _ := o.get(key)
	m, ok := v.(obj)
	return m, ok
}

// jsNumber formats a number the way JavaScript's Number-to-string conversion does, which is
// what the committed golden files were produced with.
func jsNumber(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "null"
	}
	if f == 0 {
		return "0"
	}
	abs := math.Abs(f)
	if abs >= 1e21 || abs < 1e-6 {
		mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e")
		digits := strings.TrimLeft(exponent[1:], "0")
		if digits == "" {
			digits = "0"
		}
		sign := "+"
		if exponent[0] == '-' {
			sign = "-"
		}
		return mantissa + "e" + sign + digits
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// writeJSONString writes s as a JSON string without HTML escaping (as JSON.stringify does).
func writeJSONString(b *strings.Builder, s string) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		panic(err) // encoding a string cannot fail
	}
	b.Write(bytes.TrimRight(buf.Bytes(), "\n"))
}

func writeIndent(b *strings.Builder, depth int) {
	for range depth {
		b.WriteString("  ")
	}
}

func writeValue(b *strings.Builder, v any, depth int) error {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case string:
		writeJSONString(b, t)
	case int:
		b.WriteString(strconv.Itoa(t))
	case float64:
		b.WriteString(jsNumber(t))
	case obj:
		return writeObject(b, t, depth)
	case []any:
		return writeArray(b, t, depth)
	case []string:
		items := make([]any, len(t))
		for i, s := range t {
			items[i] = s
		}
		return writeArray(b, items, depth)
	default:
		return fmt.Errorf("cannot encode %T as JSON", v)
	}
	return nil
}

func writeObject(b *strings.Builder, o obj, depth int) error {
	if len(o) == 0 {
		b.WriteString("{}")
		return nil
	}
	b.WriteString("{\n")
	for i, f := range o {
		writeIndent(b, depth+1)
		writeJSONString(b, f.Key)
		b.WriteString(": ")
		if err := writeValue(b, f.Value, depth+1); err != nil {
			return err
		}
		if i < len(o)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	writeIndent(b, depth)
	b.WriteByte('}')
	return nil
}

func writeArray(b *strings.Builder, items []any, depth int) error {
	if len(items) == 0 {
		b.WriteString("[]")
		return nil
	}
	b.WriteString("[\n")
	for i, item := range items {
		writeIndent(b, depth+1)
		if err := writeValue(b, item, depth+1); err != nil {
			return err
		}
		if i < len(items)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	writeIndent(b, depth)
	b.WriteByte(']')
	return nil
}

// marshalIndent renders v as JSON with two-space indentation and a trailing newline, matching
// `JSON.stringify(v, null, 2) + "\n"`.
func marshalIndent(v any) (string, error) {
	var b strings.Builder
	if err := writeValue(&b, v, 0); err != nil {
		return "", err
	}
	b.WriteByte('\n')
	return b.String(), nil
}

// toPlain converts an obj tree to encoding/json-style maps and slices, for schema validation.
func toPlain(v any) any {
	switch t := v.(type) {
	case obj:
		m := make(map[string]any, len(t))
		for _, f := range t {
			m[f.Key] = toPlain(f.Value)
		}
		return m
	case []any:
		l := make([]any, len(t))
		for i, item := range t {
			l[i] = toPlain(item)
		}
		return l
	default:
		return v
	}
}

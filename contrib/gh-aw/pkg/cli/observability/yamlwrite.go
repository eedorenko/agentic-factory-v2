package observability

import (
	"regexp"
	"strings"
)

// A small YAML emitter for the ordered values of value.go. `extract` writes definition files with
// it, so the output needs no YAML library and has a fixed layout: block mappings and sequences,
// every string double quoted (a JSON string is a valid YAML double-quoted scalar), and short
// all-scalar sequences and mappings in flow style.

// maxFlowWidth bounds the text of a flow sequence or mapping; longer ones are written as blocks.
const maxFlowWidth = 100

var plainKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// reservedKeys are plain words that YAML 1.1 reads as booleans or null; they are quoted to be safe.
var reservedKeys = map[string]bool{"yes": true, "no": true, "true": true, "false": true, "on": true, "off": true, "null": true}

func yamlKey(key string) string {
	if plainKey.MatchString(key) && !reservedKeys[strings.ToLower(key)] {
		return key
	}
	return yamlString(key)
}

func yamlString(s string) string {
	var b strings.Builder
	writeJSONString(&b, s)
	return b.String()
}

func yamlScalar(v any) (string, bool) {
	switch t := v.(type) {
	case nil:
		return "null", true
	case bool:
		if t {
			return "true", true
		}
		return "false", true
	case string:
		return yamlString(t), true
	case float64:
		return jsNumber(t), true
	case int:
		return jsNumber(float64(t)), true
	}
	return "", false
}

func asList(v any) ([]any, bool) {
	switch t := v.(type) {
	case []any:
		return t, true
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out, true
	}
	return nil, false
}

// yamlInline renders v on one line when it is a scalar, an empty container, or a short
// container of scalars.
func yamlInline(v any) (string, bool) {
	if s, ok := yamlScalar(v); ok {
		return s, true
	}
	if o, ok := v.(obj); ok {
		if len(o) == 0 {
			return "{}", true
		}
		if len(o) > 4 {
			return "", false
		}
		parts := make([]string, len(o))
		for i, f := range o {
			s, ok := yamlScalar(f.Value)
			if !ok {
				return "", false
			}
			parts[i] = yamlKey(f.Key) + ": " + s
		}
		return flowText("{", parts, "}")
	}
	if l, ok := asList(v); ok {
		if len(l) == 0 {
			return "[]", true
		}
		parts := make([]string, len(l))
		for i, item := range l {
			s, ok := yamlScalar(item)
			if !ok {
				return "", false
			}
			parts[i] = s
		}
		return flowText("[", parts, "]")
	}
	return "", false
}

func flowText(open string, parts []string, closing string) (string, bool) {
	text := open + strings.Join(parts, ", ") + closing
	if len(text) > maxFlowWidth {
		return "", false
	}
	return text, true
}

func yamlPad(b *strings.Builder, indent int) {
	for range indent {
		b.WriteByte(' ')
	}
}

// writeYAMLMap writes o as a block mapping at indent. With inlineFirst the cursor already sits
// after a "- " marker, so the first key continues that line.
func writeYAMLMap(b *strings.Builder, o obj, indent int, inlineFirst bool) {
	for i, f := range o {
		if i > 0 || !inlineFirst {
			yamlPad(b, indent)
		}
		b.WriteString(yamlKey(f.Key))
		b.WriteByte(':')
		if text, ok := yamlInline(f.Value); ok {
			b.WriteByte(' ')
			b.WriteString(text)
			b.WriteByte('\n')
			continue
		}
		b.WriteByte('\n')
		writeYAMLBlock(b, f.Value, indent+2)
	}
}

func writeYAMLList(b *strings.Builder, items []any, indent int, inlineFirst bool) {
	for i, item := range items {
		if i > 0 || !inlineFirst {
			yamlPad(b, indent)
		}
		b.WriteByte('-')
		if text, ok := yamlInline(item); ok {
			b.WriteByte(' ')
			b.WriteString(text)
			b.WriteByte('\n')
			continue
		}
		b.WriteByte(' ')
		switch t := item.(type) {
		case obj:
			writeYAMLMap(b, t, indent+2, true)
		default:
			l, _ := asList(item)
			writeYAMLList(b, l, indent+2, true)
		}
	}
}

func writeYAMLBlock(b *strings.Builder, v any, indent int) {
	if o, ok := v.(obj); ok {
		writeYAMLMap(b, o, indent, false)
		return
	}
	if l, ok := asList(v); ok {
		writeYAMLList(b, l, indent, false)
	}
}

// marshalYAML renders a mapping as a YAML document.
func marshalYAML(o obj) string {
	var b strings.Builder
	writeYAMLMap(&b, o, 0, false)
	return b.String()
}

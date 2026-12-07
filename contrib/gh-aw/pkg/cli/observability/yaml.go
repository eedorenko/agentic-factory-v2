package observability

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// maxDefinitionBytes bounds a definition file. The shipped files are a few tens of kilobytes.
const maxDefinitionBytes = 1 << 20

// parseYAML parses one YAML document into ordered values: obj for mappings, []any for
// sequences, and string, float64, bool or nil for scalars. Definitions are data (OBS-027), so
// anchors, aliases, merge keys, explicit tags, duplicate keys and extra documents are errors.
func parseYAML(source []byte) (any, error) {
	if len(source) > maxDefinitionBytes {
		return nil, fmt.Errorf("file is larger than %d bytes", maxDefinitionBytes)
	}
	dec := yaml.NewDecoder(bytes.NewReader(source))
	var root yaml.Node
	if err := dec.Decode(&root); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, fmt.Errorf("invalid YAML: %w", err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err == nil {
		return nil, errors.New("invalid YAML: only one document is allowed")
	} else if !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("invalid YAML: %w", err)
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) != 1 {
		return nil, errors.New("invalid YAML: expected one document")
	}
	return convertNode(root.Content[0], "")
}

func nodeWhere(n *yaml.Node, path string) string {
	if path == "" {
		path = "/"
	}
	return fmt.Sprintf("line %d, column %d (%s)", n.Line, n.Column, path)
}

func convertNode(n *yaml.Node, path string) (any, error) {
	if n.Anchor != "" || n.Kind == yaml.AliasNode {
		return nil, fmt.Errorf("%s: anchors and aliases are not supported", nodeWhere(n, path))
	}
	if n.Style&yaml.TaggedStyle != 0 {
		return nil, fmt.Errorf("%s: explicit tags are not supported", nodeWhere(n, path))
	}
	switch n.Kind {
	case yaml.MappingNode:
		out := make(obj, 0, len(n.Content)/2)
		seen := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Kind != yaml.ScalarNode || k.ShortTag() == "!!merge" {
				return nil, fmt.Errorf("%s: only plain scalar keys are supported", nodeWhere(k, path))
			}
			if seen[k.Value] {
				return nil, fmt.Errorf("%s: duplicate key %q", nodeWhere(k, path), k.Value)
			}
			seen[k.Value] = true
			value, err := convertNode(v, path+"/"+k.Value)
			if err != nil {
				return nil, err
			}
			out = append(out, field{Key: k.Value, Value: value})
		}
		return out, nil
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for i, c := range n.Content {
			value, err := convertNode(c, path+"/"+strconv.Itoa(i))
			if err != nil {
				return nil, err
			}
			out = append(out, value)
		}
		return out, nil
	case yaml.ScalarNode:
		return convertScalar(n, path)
	default:
		return nil, fmt.Errorf("%s: unsupported YAML node", nodeWhere(n, path))
	}
}

func convertScalar(n *yaml.Node, path string) (any, error) {
	switch n.ShortTag() {
	case "!!null":
		return nil, nil
	case "!!bool":
		return n.Value == "true" || n.Value == "True" || n.Value == "TRUE", nil
	case "!!int", "!!float":
		text := strings.ReplaceAll(n.Value, "_", "")
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return f, nil
		}
		if i, err := strconv.ParseInt(text, 0, 64); err == nil {
			return float64(i), nil
		}
		switch strings.ToLower(text) {
		case ".inf", "+.inf", "-.inf", ".nan":
			return nil, fmt.Errorf("%s: %s is not a supported number", nodeWhere(n, path), n.Value)
		}
		return nil, fmt.Errorf("%s: cannot read %q as a number", nodeWhere(n, path), n.Value)
	case "!!str":
		return n.Value, nil
	default:
		return nil, fmt.Errorf("%s: unsupported value type %s", nodeWhere(n, path), n.ShortTag())
	}
}

package observability

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// maxDashboardBytes bounds one dashboard JSON file read by `extract`.
const maxDashboardBytes = 16 << 20

const maxJSONDepth = 200

// parseJSONOrdered parses one JSON document into ordered values: obj for objects, []any for
// arrays, and string, float64, bool or nil for scalars. Grafana exports keep the key order they
// were written in, and `extract` passes some of those objects through unchanged.
func parseJSONOrdered(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	v, err := readJSONValue(dec, 0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after the JSON document")
	}
	return v, nil
}

func readJSONValue(dec *json.Decoder, depth int) (any, error) {
	if depth > maxJSONDepth {
		return nil, errors.New("nesting is too deep")
	}
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	switch delim {
	case '{':
		out := obj{}
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, _ := keyTok.(string)
			value, err := readJSONValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			replaced := false
			for i := range out {
				if out[i].Key == key {
					out[i].Value, replaced = value, true
					break
				}
			}
			if !replaced {
				out = append(out, field{Key: key, Value: value})
			}
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return out, nil
	case '[':
		out := []any{}
		for dec.More() {
			value, err := readJSONValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, value)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return out, nil
	}
	return nil, fmt.Errorf("unexpected %q", delim)
}

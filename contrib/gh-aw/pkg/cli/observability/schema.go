package observability

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/github/gh-aw/observability/grafana"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// schemaFiles maps a definition file to its embedded JSON Schema (spec section 4.3).
var schemaFiles = []struct{ doc, name, path string }{
	{definitionsFile, "slis", "schemas/slis.schema.json"},
	{dashboardsFile, "dashboards", "schemas/dashboards.schema.json"},
}

func compileSchema(path string) (*jsonschema.Schema, string, error) {
	raw, err := grafana.Files.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, "", fmt.Errorf("parse %s: %w", path, err)
	}
	url := "https://github.com/github/gh-aw/" + path
	if m, ok := doc.(map[string]any); ok {
		if id, ok := m["$id"].(string); ok {
			url = id
		}
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource(url, doc); err != nil {
		return nil, "", fmt.Errorf("add %s: %w", path, err)
	}
	schema, err := compiler.Compile(url)
	if err != nil {
		return nil, "", fmt.Errorf("compile %s: %w", path, err)
	}
	return schema, url, nil
}

// schemaIssues validates each parsed document against its schema and returns every problem.
func schemaIssues(docs map[string]any) []Issue {
	var issues []Issue
	for _, s := range schemaFiles {
		schema, _, err := compileSchema(s.path)
		if err != nil {
			issues = append(issues, Issue{File: s.doc, Message: "cannot check schema: " + err.Error()})
			continue
		}
		verr := schema.Validate(toPlain(docs[s.doc]))
		if verr == nil {
			continue
		}
		var ve *jsonschema.ValidationError
		if !errors.As(verr, &ve) {
			issues = append(issues, Issue{File: s.doc, Message: "schema " + s.name + ".schema.json: " + verr.Error()})
			continue
		}
		seen := map[string]bool{}
		for _, leaf := range leafErrors(ve) {
			key := leaf.Path + "\x00" + leaf.Message
			if seen[key] {
				continue
			}
			seen[key] = true
			issues = append(issues, Issue{File: s.doc, Path: leaf.Path, Message: "schema " + s.name + ".schema.json: " + leaf.Message})
		}
	}
	return issues
}

type schemaLeaf struct{ Path, Message string }

var atPrefix = regexp.MustCompile(`^(?:- )?at '[^']*': `)

// ownMessage is the text of a leaf error without the "jsonschema validation failed" header and
// the "at '<path>': " prefix.
func ownMessage(err *jsonschema.ValidationError) string {
	text := strings.TrimSpace(err.Error())
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "jsonschema validation failed") {
			continue
		}
		return atPrefix.ReplaceAllString(l, "")
	}
	return text
}

// leafErrors flattens the cause tree to the errors a person can act on: the errors without causes.
func leafErrors(err *jsonschema.ValidationError) []schemaLeaf {
	if len(err.Causes) == 0 {
		return []schemaLeaf{{Path: pointer(err.InstanceLocation), Message: ownMessage(err)}}
	}
	var out []schemaLeaf
	for _, c := range err.Causes {
		out = append(out, leafErrors(c)...)
	}
	return out
}

// pointer renders an instance location as a JSON pointer, with "/" for the document root.
func pointer(location []string) string {
	if len(location) == 0 {
		return "/"
	}
	return "/" + strings.Join(location, "/")
}

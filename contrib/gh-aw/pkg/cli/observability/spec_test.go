//go:build !integration

package observability

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The spec is the contract: these tests keep its requirement ids, checklist and test matrix honest.

func readSpec(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "specs", "grafana-dashboards-spec.md"))
	require.NoError(t, err)
	return string(data)
}

func specSection(t *testing.T, spec, heading, next string) string {
	t.Helper()
	start := strings.Index(spec, heading)
	require.NotEqual(t, -1, start, "spec has %s", heading)
	if next == "" {
		return spec[start:]
	}
	end := strings.Index(spec[start:], next)
	require.NotEqual(t, -1, end, "spec has %s after %s", next, heading)
	return spec[start : start+end]
}

// testSources is the text of every Go test file of this package.
func testSources(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob("*_test.go")
	require.NoError(t, err)
	// The cobra layer is tested next to the command, one directory up.
	files = append(files, filepath.Join("..", "observability_command_test.go"))
	var b strings.Builder
	for _, f := range files {
		data, err := os.ReadFile(f)
		require.NoError(t, err)
		b.Write(data)
	}
	return b.String()
}

func TestSpecFollowsTheGhAwSpecFormat(t *testing.T) {
	t.Parallel()

	spec := readSpec(t)
	assert.Regexp(t, `^---\ntitle: .+\ndescription: .+\nsidebar:\n  order: \d+\n---\n`, spec)
	for _, field := range []string{"Version", "Status", "Editors", "Publication Date"} {
		assert.Regexp(t, `\*\*`+field+`\*\*: .+`, spec, field)
	}
	assert.Regexp(t, `\*\*Status\*\*: Working Draft`, spec)
	for _, h := range []string{"## Abstract", "## Status of This Document", "## Table of Contents", "## Change Log"} {
		assert.Contains(t, spec, h)
	}
	for i, name := range []string{"Introduction", "Conformance", "Terminology", "Data Model", "Processing Model", "Dashboard Specification",
		"Alert Rules", "Command Line Interface", "Security Considerations", "Compliance Testing", "References"} {
		assert.Contains(t, spec, "## "+strconv.Itoa(i+1)+". "+name, "section %d", i+1)
	}
}

func TestSpecRequirementIDsAreSequentialAndEachAppearsInTheChecklist(t *testing.T) {
	t.Parallel()

	spec := readSpec(t)
	defined := map[string]bool{}
	var ordered []string
	for _, m := range regexp.MustCompile(`(?m)^- \*\*(OBS-\d{3})\*\*:`).FindAllStringSubmatch(spec, -1) {
		assert.False(t, defined[m[1]], "duplicate requirement id %s", m[1])
		defined[m[1]] = true
		ordered = append(ordered, m[1])
	}
	assert.GreaterOrEqual(t, len(ordered), 25)
	checklist := specSection(t, spec, "### 10.2 Compliance Checklist", "## 11.")
	for _, id := range ordered {
		assert.Contains(t, checklist, "| "+id+" ", "%s is in the compliance checklist", id)
	}
	for n := 1; n <= len(defined); n++ {
		id := fmt.Sprintf("OBS-%03d", n)
		assert.True(t, defined[id], "requirement ids have no gaps (missing %s)", id)
	}
}

func TestSpecTestMatrixEveryListedTestExistsAndEveryChecklistTestIDIsDefined(t *testing.T) {
	t.Parallel()

	spec := readSpec(t)
	matrix := specSection(t, spec, "### 10.1 Test Requirements", "### 10.2")
	rows := regexp.MustCompile("(?m)^\\| (T-OBS-\\d{3}) \\| ([^|]+) \\| [^|]+ \\| `([^`]+)` \\|$").FindAllStringSubmatch(matrix, -1)
	assert.GreaterOrEqual(t, len(rows), 20, "matrix has test rows")
	sources := normalise(testSources(t))
	ids := map[string]bool{}
	for _, r := range rows {
		ids[r[1]] = true
		assert.Contains(t, sources, normalise(r[3]), "%s: no test name contains %q", r[1], r[3])
	}
	assert.Len(t, ids, len(rows), "test ids are unique")
	checklist := specSection(t, spec, "### 10.2 Compliance Checklist", "## 11.")
	for _, m := range regexp.MustCompile(`\| (T-OBS-\d{3}) \|`).FindAllStringSubmatch(checklist, -1) {
		assert.True(t, ids[m[1]], "checklist cites undefined %s", m[1])
	}
}

// normalise reduces text to lower-case letters and digits, so a test title in the spec matches
// the CamelCase Go test function that implements it.
func normalise(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		}
		return -1
	}, s)
}

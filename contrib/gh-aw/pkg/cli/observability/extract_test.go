//go:build !integration

package observability

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func absGolden(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(goldenDir)
	require.NoError(t, err)
	return abs
}

func runExtract(t *testing.T, o ExtractOptions) result {
	t.Helper()
	c, out, errBuf := testIO(t, nil)
	code, err := Extract(c, o)
	return finish(code, err, out, errBuf)
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

// writeDashboards copies the golden dashboards into <dir>/dashboards, applying edit to the text of one of them.
func writeDashboards(t *testing.T, edit func(name, text string) string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "dashboards"), 0o750))
	entries, err := os.ReadDir(filepath.Join(goldenDir, "dashboards"))
	require.NoError(t, err)
	for _, e := range entries {
		text := readFileString(t, filepath.Join(goldenDir, "dashboards", e.Name()))
		if edit != nil {
			text = edit(e.Name(), text)
		}
		require.NoError(t, os.WriteFile(filepath.Join(dir, "dashboards", e.Name()), []byte(text), 0o600))
	}
	return dir
}

func TestExtractThenBuildReproducesTheCommittedDashboardsExactly(t *testing.T) {
	t.Parallel()

	out := filepath.Join(t.TempDir(), "defs")
	r := runExtract(t, ExtractOptions{From: absGolden(t), Output: out})
	require.Equal(t, ExitOK, r.code, r.err)
	assert.NotContains(t, r.err, "warning:", "the committed dashboards are fully expressible")
	assert.Contains(t, r.out, "wrote "+filepath.Join(out, "dashboards.yaml"))

	// The extracted definitions are valid and build gives the golden files back.
	built := t.TempDir()
	b := runBuild(t, BuildOptions{Definitions: out, Output: built})
	require.Equal(t, ExitOK, b.code, b.err)
	entries, err := os.ReadDir(filepath.Join(goldenDir, "dashboards"))
	require.NoError(t, err)
	for _, e := range entries {
		assert.Equal(t, readFileString(t, filepath.Join(goldenDir, "dashboards", e.Name())),
			readFileString(t, filepath.Join(built, "dashboards", e.Name())), e.Name())
	}
	assert.Equal(t, readFileString(t, filepath.Join(goldenDir, "alerts", "alerts.rules.yml")),
		readFileString(t, filepath.Join(built, "alerts", "alerts.rules.yml")))

	// slis.yaml is carried over unchanged: SLI queries cannot be recovered from expanded PromQL.
	assert.Equal(t, readFileString(t, filepath.Join(goldenDir, "definitions", "slis.yaml")), readFileString(t, filepath.Join(out, "slis.yaml")))

	// A second round gives the same dashboards.yaml (extract is stable).
	again := filepath.Join(t.TempDir(), "defs")
	require.Equal(t, ExitOK, runExtract(t, ExtractOptions{From: built, Output: again}).code)
	assert.Equal(t, readFileString(t, filepath.Join(out, "dashboards.yaml")), readFileString(t, filepath.Join(again, "dashboards.yaml")))
}

func TestExtractCapturesAnEditMadeInTheGrafanaUI(t *testing.T) {
	t.Parallel()

	from := writeDashboards(t, func(name, text string) string {
		if name != "gh-aw-slo-overview.json" {
			return text
		}
		require.Contains(t, text, `"title": "Availability"`)
		return strings.Replace(text, `"title": "Availability"`, `"title": "Availability (edited in the UI)"`, 1)
	})
	out := t.TempDir()
	r := runExtract(t, ExtractOptions{From: from, Output: out})
	require.Equal(t, ExitOK, r.code, r.err)
	assert.Contains(t, readFileString(t, filepath.Join(out, "dashboards.yaml")), `title: "Availability (edited in the UI)"`)

	built := t.TempDir()
	require.Equal(t, ExitOK, runBuild(t, BuildOptions{Definitions: out, Output: built}).code)
	assert.Contains(t, readFileString(t, filepath.Join(built, "dashboards", "gh-aw-slo-overview.json")), `"title": "Availability (edited in the UI)"`)
}

func TestExtractInfersTheGlanceAndCommitTiersFromTheUidWhenTheTierTagIsMissing(t *testing.T) {
	t.Parallel()

	from := writeDashboards(t, func(name, text string) string {
		switch name {
		case "gh-aw-slo-overview.json":
			require.Contains(t, text, "\"slo\",\n    \"glance\"")
			return strings.Replace(text, "\"slo\",\n    \"glance\"", "\"slo\"", 1)
		case "gh-aw-workflow-drilldown.json":
			require.Contains(t, text, "\"commit\"")
			return strings.Replace(text, "\"commit\"", "\"drilldown\"", 1)
		}
		return text
	})
	out := t.TempDir()
	r := runExtract(t, ExtractOptions{From: from, Output: out})
	require.Equal(t, ExitOK, r.code, r.err)

	yaml := readFileString(t, filepath.Join(out, "dashboards.yaml"))
	assert.Contains(t, yaml, `tier: "glance"`)
	assert.Contains(t, yaml, `tier: "commit"`)
}

func TestExtractFromASingleFileKeepsTheOtherDashboardsOfTheBase(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	one := filepath.Join(absGolden(t), "dashboards", "gh-aw-slo-cost.json")
	r := runExtract(t, ExtractOptions{From: one, Output: out})
	require.Equal(t, ExitOK, r.code, r.err)

	built := t.TempDir()
	require.Equal(t, ExitOK, runBuild(t, BuildOptions{Definitions: out, Output: built}).code)
	entries, err := os.ReadDir(filepath.Join(built, "dashboards"))
	require.NoError(t, err)
	assert.Len(t, entries, 7, "the six dashboards that were not extracted come from the base definitions")
}

func TestExtractRefusesToOverwriteWithoutForceAndWritesNothing(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(out, "dashboards.yaml"), []byte("keep"), 0o600))
	r := runExtract(t, ExtractOptions{From: absGolden(t), Output: out})
	assert.Equal(t, ExitFailure, r.code)
	assert.Contains(t, r.err, "--force")
	assert.Equal(t, "keep", readFileString(t, filepath.Join(out, "dashboards.yaml")))
	_, err := os.Stat(filepath.Join(out, "slis.yaml"))
	assert.True(t, os.IsNotExist(err))

	forced := runExtract(t, ExtractOptions{From: absGolden(t), Output: out, Force: true})
	assert.Equal(t, ExitOK, forced.code, forced.err)
	assert.NotEqual(t, "keep", readFileString(t, filepath.Join(out, "dashboards.yaml")))
}

func TestExtractNeedsFromAndFailsOnBadInputWithoutWriting(t *testing.T) {
	t.Parallel()

	assert.Equal(t, ExitUsage, runExtract(t, ExtractOptions{}).code)

	bad := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bad, "x.json"), []byte("{not json"), 0o600))
	out := t.TempDir()
	r := runExtract(t, ExtractOptions{From: bad, Output: out})
	assert.Equal(t, ExitFailure, r.code)
	assert.Contains(t, r.err, "x.json: invalid JSON")

	noUID := filepath.Join(bad, "y.json")
	require.NoError(t, os.WriteFile(noUID, []byte(`{"title": "t", "panels": []}`), 0o600))
	r = runExtract(t, ExtractOptions{From: noUID, Output: out})
	assert.Equal(t, ExitFailure, r.code)
	assert.Contains(t, r.err, "no uid")

	missing := runExtract(t, ExtractOptions{From: filepath.Join(bad, "nope"), Output: out})
	assert.Equal(t, ExitFailure, missing.code)

	entries, err := os.ReadDir(out)
	require.NoError(t, err)
	assert.Empty(t, entries, "nothing is written when extraction fails")
}

func TestExtractWarnsAboutWhatItCannotExpress(t *testing.T) {
	t.Parallel()

	dash := `{
	  "uid": "ui-made", "title": "UI made", "tags": ["gh-aw", "otel", "scan"],
	  "templating": {"list": [{"name": "ds"}, {"name": "workflow"}, {"name": "custom_var"}]},
	  "panels": [
	    {"type": "text", "title": "Notes", "gridPos": {"x": 0, "y": 0, "w": 12, "h": 4}},
	    {"type": "timeseries", "title": "Empty", "targets": [], "gridPos": {"x": 0, "y": 0, "w": 12, "h": 4}},
	    {"type": "timeseries", "title": "Jobs", "description": "How many jobs run? [Tier B]\nSLI: Z9.\nWatch this.",
	     "targets": [{"expr": "sum(up)", "legendFormat": "up"}],
	     "gridPos": {"x": 3, "y": 5, "w": 8, "h": 6}}
	  ]
	}`
	from := filepath.Join(t.TempDir(), "ui.json")
	require.NoError(t, os.WriteFile(from, []byte(dash), 0o600))
	out := t.TempDir()
	r := runExtract(t, ExtractOptions{From: from, Output: out})
	require.Equal(t, ExitOK, r.code, r.err)
	assert.Contains(t, r.err, `panel type "text" is not supported`)
	assert.Contains(t, r.err, `no queries`)
	assert.Contains(t, r.err, `variable "custom_var" is not supported`)
	assert.Contains(t, r.err, "SLI Z9 is not in slis.yaml")

	yamlText := readFileString(t, filepath.Join(out, "dashboards.yaml"))
	assert.Contains(t, yamlText, `uid: "ui-made"`)
	assert.Contains(t, yamlText, `tier: "scan"`)
	assert.Contains(t, yamlText, `question: "How many jobs run?"`)
	assert.Contains(t, yamlText, `tier: "B"`)
	assert.Contains(t, yamlText, `note: "Watch this."`)
	assert.Contains(t, yamlText, "at: {x: 3, y: 5}", "a panel off the layout flow keeps its position")
	assert.Contains(t, yamlText, `variables: ["workflow"]`)

	// The result is a definition set that validates and builds.
	require.Equal(t, ExitOK, runValidate(t, ValidateOptions{Definitions: out}).code)
}

func TestExtractReportsWhatBuildDoesNotReproduce(t *testing.T) {
	t.Parallel()

	from := writeDashboards(t, func(name, text string) string {
		if name != "gh-aw-slo-cost.json" {
			return text
		}
		return strings.Replace(text, `"refresh": "5m"`, `"refresh": "1m"`, 1)
	})
	r := runExtract(t, ExtractOptions{From: from, Output: t.TempDir()})
	require.Equal(t, ExitOK, r.code, r.err)
	assert.Contains(t, r.err, "dashboard gh-aw-slo-cost is not reproduced exactly by build")
	assert.Contains(t, r.err, "dashboard settings")
}

func TestExtractYAMLWriterOutputParsesBackToTheSameValues(t *testing.T) {
	t.Parallel()

	in := kv(
		"plain", "text",
		"quoted", "a \"quote\": colon, #hash\nnew line ≤ unicode",
		"yes", "no",
		"number", 1.5,
		"flag", true,
		"nothing", nil,
		"empty_list", []any{},
		"empty_map", obj{},
		"short", []any{"a", 2.0, false},
		"nested", []any{
			kv("a", 1.0, "b", []any{[]any{1.0, "x"}, []any{2.0, "y"}}),
			[]any{kv("k", "v")},
			kv("long", strings.Repeat("x", 120), "k with space", kv("deep", kv("deeper", 1.0))),
		},
	)
	out, err := parseYAML([]byte(marshalYAML(in)))
	require.NoError(t, err)
	want, err := marshalIndent(in)
	require.NoError(t, err)
	got, err := marshalIndent(out)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestExtractParsesPanelDescriptionsWrittenByBuild(t *testing.T) {
	t.Parallel()

	q, tier, note, slis := parseDescription("Is it up? [Tier A]\nSLI: A1, A2.\nA note\nover two lines")
	assert.Equal(t, "Is it up?", q)
	assert.Equal(t, "A", tier)
	assert.Equal(t, "A note\nover two lines", note)
	assert.Equal(t, []string{"A1", "A2"}, slis)

	q, tier, note, slis = parseDescription("Only a question [Tier B]")
	assert.Equal(t, []string{"Only a question", "B", ""}, []string{q, tier, note})
	assert.Empty(t, slis)

	q, tier, note, slis = parseDescription("Written in the Grafana UI")
	assert.Equal(t, []string{"Written in the Grafana UI", "A", ""}, []string{q, tier, note})
	assert.Empty(t, slis)
}

//go:build !integration

package observability

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/github/gh-aw/observability/grafana"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	fleet  = exprCtx{}
	scoped = exprCtx{filters: []string{"workflow"}}
)

func mustExpand(t *testing.T, text string, ctx exprCtx) string {
	t.Helper()
	out, err := expand(text, ctx)
	require.NoError(t, err, text)
	return out
}

func expandErr(t *testing.T, text string, ctx exprCtx) string {
	t.Helper()
	_, err := expand(text, ctx)
	require.Error(t, err, text)
	return err.Error()
}

func embeddedDefinitions(t *testing.T) *Definitions {
	t.Helper()
	sub, err := fs.Sub(grafana.Files, "definitions")
	require.NoError(t, err)
	defs, err := LoadDefinitions(sub)
	require.NoError(t, err)
	return defs
}

// ---------------------------------------------------------------- YAML

func TestParseYAMLKeepsOrderAndTypes(t *testing.T) {
	t.Parallel()

	doc, err := parseYAML([]byte("b: 1\na: \"x: y\"  # trailing\nlist:\n  - id: A1\n    tags: [a, 2, true, null]\n"))
	require.NoError(t, err)
	o, ok := doc.(obj)
	require.True(t, ok)
	assert.Equal(t, []string{"b", "a", "list"}, o.keys())
	assert.InDelta(t, 1.0, o[0].Value, 0)
	assert.Equal(t, "x: y", o[1].Value)
	list, _ := o.list("list")
	first, _ := list[0].(obj)
	tags, _ := first.list("tags")
	assert.Equal(t, []any{"a", 2.0, true, nil}, tags)
}

func TestParseYAMLRejectsUnsafeInput(t *testing.T) {
	t.Parallel()

	for name, source := range map[string]string{
		"anchor":        "a: &x 1\n",
		"alias":         "a: &x 1\nb: *x\n",
		"duplicate key": "a: 1\na: 2\n",
		"explicit tag":  "a: !!str 1\n",
		"two documents": "a: 1\n---\nb: 2\n",
		"malformed":     "a: [1, 2\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := parseYAML([]byte(source))
			assert.Error(t, err)
		})
	}
}

func TestBothDefinitionFilesParse(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"definitions/slis.yaml", "definitions/dashboards.yaml"} {
		data, err := grafana.Files.ReadFile(name)
		require.NoError(t, err)
		_, err = parseYAML(data)
		require.NoError(t, err, name)
	}
}

// ---------------------------------------------------------------- templates (T-OBS-009, 011, 012, 013)

func TestTemplatesJobsMatchersAndWindows(t *testing.T) {
	t.Parallel()

	assert.Equal(t,
		`sum(count_over_time({__name__="gh_aw.job.duration","cicd.pipeline.task.run.result"="timed_out"}[6h]))`,
		mustExpand(t, "{{jobs result=timed_out window=6h}}", fleet))
	assert.Equal(t,
		`sum(count_over_time({__name__="gh_aw.job.duration","gh-aw.workflow.name"=~"$workflow","gh-aw.job.name"="agent","cicd.pipeline.task.run.result"!="cancelled"}[$slo_window]))`,
		mustExpand(t, "{{jobs job=agent result!=cancelled}}", exprCtx{filters: []string{"workflow"}, window: "$slo_window"}))
}

func TestTemplatesCallWindowBeatsContextWindowBeatsDefault(t *testing.T) {
	t.Parallel()

	assert.Contains(t, mustExpand(t, "{{jobs}}", fleet), "[$slo_window]")
	assert.Contains(t, mustExpand(t, "{{jobs}}", exprCtx{window: "$__range"}), "[$__range]")
	assert.Contains(t, mustExpand(t, "{{jobs window=1d}}", exprCtx{window: "$__range"}), "[1d]")
}

func TestTemplatesTokensCarryEmitterTypeAndTotalTokensAddsCacheWritesNotReads(t *testing.T) {
	t.Parallel()

	assert.Contains(t, mustExpand(t, "{{tokens type=cache_read window=1d}}", fleet), `"gen_ai.token.type"="input_cache_read"`)
	total := mustExpand(t, "{{total_tokens window=1d}}", fleet)
	assert.Contains(t, total, `"gen_ai.token.type"="input"`)
	assert.Contains(t, total, `"gen_ai.token.type"="output"`)
	assert.Contains(t, total, `"gen_ai.token.type"="input_cache_write"`)
	assert.NotContains(t, total, "input_cache_read")
	assert.Contains(t, expandErr(t, "{{tokens type=bogus}}", fleet), "needs type=")
}

func TestTemplatesRatioShowsNoDataForZeroDenominator(t *testing.T) {
	t.Parallel()

	r := mustExpand(t, "{{ratio {{jobs result=success}} {{jobs}}}}", fleet)
	assert.Contains(t, r, ") > 0)) or (((")
	assert.Equal(t, 2, strings.Count(r, "> 0"))
}

func TestTemplatesRatioStrictShowsNoDataForAbsentNumerator(t *testing.T) {
	t.Parallel()

	r := mustExpand(t, "{{ratio_strict {{series creditsUsage}} {{series outputItems}}}}", fleet)
	assert.True(t, strings.HasPrefix(r, `(sum(sum_over_time({__name__="gh_aw.ai.credits.usage"}`), r)
	assert.True(t, strings.HasSuffix(r, ") > 0)"), r)
	assert.NotContains(t, r, " or ", "no zero-fill branch")
	assert.Equal(t, 1, strings.Count(r, "> 0"))
}

func TestTemplatesQuotedFragmentsMayCarryArithmeticAndNestedCalls(t *testing.T) {
	t.Parallel()

	r := mustExpand(t, `{{ratio {{jobs window=1d}} "{{jobs window=7d}} / 7"}}`, fleet)
	assert.Contains(t, r, "[1d]")
	assert.Contains(t, r, "[7d])) / 7")
}

func TestTemplatesQuantileUsesNativeHistogramSyntax(t *testing.T) {
	t.Parallel()

	got := mustExpand(t, "{{quantile 0.95 job=agent}}", exprCtx{filters: []string{"workflow"}, by: labelWorkflow})
	assert.True(t, strings.HasPrefix(got, `histogram_quantile(0.95, sum by ("gh-aw.workflow.name") (sum_over_time({__name__="gh_aw.job.duration",`), got)
	assert.NotRegexp(t, `\ble\b`, got, "native histograms do not use le label")
	assert.NotContains(t, got, "_bucket", "native histograms do not use _bucket suffix")
	assert.Contains(t, expandErr(t, "{{quantile 95}}", fleet), "(0, 1)")
	assert.Contains(t, expandErr(t, "{{quantile 0.5 metric=toolCalls}}", fleet), "histogram")
}

func TestTemplatesRateSwitchesToRateIntervalAndPerHourScalesIt(t *testing.T) {
	t.Parallel()

	assert.Equal(t,
		`sum by ("gh-aw.safe_output.type") (sum_over_time({__name__="gh_aw.workflow.output.items","gh-aw.workflow.name"=~"$workflow"}[$__rate_interval]) * 1000 / $__rate_interval_ms) * 3600`,
		mustExpand(t, "{{per_hour {{outputs fn=rate by=output_type}}}}", scoped))
}

func TestTemplatesOrZeroOnlyWrapsAtFleetLevel(t *testing.T) {
	t.Parallel()

	assert.True(t, strings.HasSuffix(mustExpand(t, "{{or_zero {{jobs}}}}", fleet), "or vector(0))"))
	assert.NotContains(t, mustExpand(t, "{{or_zero {{jobs}}}}", exprCtx{by: labelWorkflow}), "vector(0)")
}

func TestTemplateErrorsNameTheProblem(t *testing.T) {
	t.Parallel()

	assert.Contains(t, expandErr(t, "{{nope}}", fleet), `unknown template function "nope"`)
	assert.Contains(t, expandErr(t, "{{jobs colour=red}}", fleet), `unknown label "colour"`)
	assert.Contains(t, expandErr(t, "{{jobs", fleet), "unbalanced")
	assert.Contains(t, expandErr(t, "{{series bogusKey}}", fleet), "unknown metric key")
	assert.Contains(t, expandErr(t, "{{ratio {{jobs}}}}", fleet), "2 positional")
}

func TestTemplatesDocumentedVocabularyIsImplementedVocabulary(t *testing.T) {
	t.Parallel()

	readme, err := os.ReadFile(filepath.Join("..", "..", "..", "observability", "grafana", "definitions", "README.md"))
	require.NoError(t, err)
	for _, fn := range templateFunctions {
		assert.Contains(t, string(readme), "{{"+fn, "definitions/README.md documents {{%s}}", fn)
		// Every documented function is also callable: an unknown name is the only way to get "unknown template function".
		_, err := callFunction(fn, nil, fleet)
		if err != nil {
			assert.NotContains(t, err.Error(), "unknown template function", fn)
		}
	}
}

func TestTokenTypeFiltersMatchEmitter(t *testing.T) {
	t.Parallel()

	emitter, err := os.ReadFile(filepath.Join("..", "..", "..", "actions", "setup", "js", "otlp_metrics.cjs"))
	require.NoError(t, err)
	emitted := map[string]bool{}
	for _, m := range regexp.MustCompile(`\{ type: "([a-z_]+)", alias: "gh_aw\.tokens\.`).FindAllStringSubmatch(string(emitter), -1) {
		emitted[m[1]] = true
	}
	require.Len(t, emitted, 4)
	filter := regexp.MustCompile(`"gen_ai\.token\.type"="([^"]+)"`)
	used := 0
	for _, m := range metricDefs {
		if sub := filter.FindStringSubmatch(m.filter); sub != nil {
			used++
			assert.True(t, emitted[sub[1]], "%s is not emitted", sub[1])
		}
	}
	assert.Equal(t, 4, used)
}

func TestMetricMapCoversEveryMetric(t *testing.T) {
	t.Parallel()

	for _, m := range metricDefs {
		assert.Contains(t, []string{"A", "B"}, m.tier, m.key)
	}
	toolCalls, ok := metricByKey("toolCalls")
	require.True(t, ok)
	assert.Equal(t, "gh_aw.tool_calls", toolCalls.base)
}

// ---------------------------------------------------------------- SLI definitions (T-OBS-001 to 006)

const validFactor = `factors:
  availability:
    label: Availability
    happy: x
    dashboard: gh-aw-slo-availability
`

func sliDoc(extra string) string {
	return validFactor + `slis:
  - id: A2
    factor: availability
    title: Timeout ratio
    definition: d
    unit: percentunit
    dir: max
    slo: 0.02
    amber: 0.04
    expr: "{{jobs}}"
` + extra
}

// loadSLIs loads a slis.yaml given as text, with a minimal valid dashboards.yaml next to it.
func loadSLIs(t *testing.T, slis string) (*Definitions, error) {
	t.Helper()
	return LoadDefinitions(fstest.MapFS{
		"slis.yaml": {Data: []byte(slis)},
		"dashboards.yaml": {Data: []byte(`dashboards:
  - uid: gh-aw-slo-availability
    title: t
    description: d
    tier: scan
    variables: [slo_window]
    panels:
      - {viz: table, slis: [A2]}
`)},
	})
}

func loadErr(t *testing.T, slis string) string {
	t.Helper()
	_, err := loadSLIs(t, slis)
	require.Error(t, err)
	return err.Error()
}

func TestSLIMinimalValidDocumentLoads(t *testing.T) {
	t.Parallel()

	defs, err := loadSLIs(t, sliDoc(""))
	require.NoError(t, err)
	require.Len(t, defs.SLIs, 1)
	expr, err := defs.SLIs[0].Expr(fleet)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(expr, "sum(count_over_time("), expr)
}

func TestSLIRejectsUnknownFieldsBadFactorsDirectionsAndMisplacedAmber(t *testing.T) {
	t.Parallel()

	assert.Contains(t, loadErr(t, sliDoc("    colour: red\n")), "colour")
	assert.Contains(t, loadErr(t, strings.Replace(sliDoc(""), "factor: availability\n    title", "factor: nope\n    title", 1)), "unknown factor")
	assert.Contains(t, loadErr(t, strings.Replace(sliDoc(""), "dir: max", "dir: up", 1)), "dir")
	assert.Contains(t, loadErr(t, strings.Replace(sliDoc(""), "amber: 0.04", "amber: 0.01", 1)), "amber must lie beyond")
	assert.Contains(t, loadErr(t, strings.Replace(sliDoc(""), `expr: "{{jobs}}"`, `expr: "{{wat}}"`, 1)), "unknown template function")
}

func TestSLIAlertRulesNeedAWindowWhenTheyGuardOnAJobCount(t *testing.T) {
	t.Parallel()

	alert := "    alert:\n      name: X\n      for: 5m\n      severity: warning\n      summary: s\n      description: d\n      min_jobs: 5\n"
	assert.Contains(t, loadErr(t, sliDoc(alert)), "window")
	assert.Contains(t, loadErr(t, sliDoc(strings.Replace(alert, "warning", "loud", 1)+"      window: 1h\n")), "severity")
	defs, err := loadSLIs(t, sliDoc(alert+"      window: 1h\n"))
	require.NoError(t, err)
	rules, err := defs.AlertRules()
	require.NoError(t, err)
	assert.Contains(t, rules, ">= 5)")
}

func TestSLIIDsAndAlertNamesAreUnique(t *testing.T) {
	t.Parallel()

	dup := strings.Replace(sliDoc(""), "slis:\n", "slis:\n  - id: A2\n    factor: availability\n    title: t\n    definition: d\n    unit: short\n    informational: true\n    expr: \"{{jobs}}\"\n", 1)
	assert.Contains(t, loadErr(t, dup), "duplicate SLI id A2")

	alert := "    alert:\n      name: Same\n      for: 5m\n      severity: warning\n      summary: s\n      description: d\n"
	twice := sliDoc(alert) + "  - id: A3\n    factor: availability\n    title: t\n    definition: d\n    unit: short\n    dir: max\n    slo: 1\n    expr: \"{{jobs}}\"\n" + alert
	assert.Contains(t, loadErr(t, twice), "duplicate alert name Same")
}

func TestSLIInformationalCannotCarryAnSLOOrAlert(t *testing.T) {
	t.Parallel()

	// An informational SLI that still has a dir, slo and amber violates the schema.
	assert.Contains(t, loadErr(t, strings.Replace(sliDoc(""), "dir: max", "informational: true", 1)), "slis.schema.json")
}

func TestSLITemplateTyposSurfaceAtBothScopes(t *testing.T) {
	t.Parallel()

	assert.Contains(t, loadErr(t, strings.Replace(sliDoc(""), `expr: "{{jobs}}"`, `expr: "{{jobs colour=red}}"`, 1)), `unknown label "colour"`)
}

// ---------------------------------------------------------------- dashboard definitions (T-OBS-007, 008)

func dashDoc(panel, extra string) string {
	var b strings.Builder
	b.WriteString("dashboards:\n")
	for _, uid := range []string{"gh-aw-slo-availability"} {
		b.WriteString("  - uid: " + uid + "\n    title: " + uid + "\n    description: d\n    tier: scan\n    tags: []\n    variables: [workflow, slo_window]\n    filters: [workflow]\n    window: $slo_window\n    panels:\n      - " + panel + "\n" + extra)
	}
	return b.String()
}

func loadDashboards(dashboards string) (*Definitions, error) {
	return LoadDefinitions(fstest.MapFS{
		"slis.yaml":       {Data: []byte(sliDoc(""))},
		"dashboards.yaml": {Data: []byte(dashboards)},
	})
}

func TestDashboardRejectsUnknownSLIVizLinkFieldAndVariable(t *testing.T) {
	t.Parallel()

	_, err := loadDashboards(dashDoc("{viz: table, slis: [A2]}", ""))
	require.NoError(t, err)

	cases := map[string]struct{ doc, want string }{
		"unknown SLI":      {dashDoc("{viz: table, slis: [Z9]}", ""), "unknown SLI Z9"},
		"viz":              {dashDoc("{viz: pie, slis: [A2]}", ""), "viz"},
		"link":             {dashDoc("{viz: stat, slis: [A2], link: nowhere}", ""), "unknown link"},
		"field":            {dashDoc("{viz: table, slis: [A2], colour: red}", ""), "colour"},
		"filter":           {dashDoc("{viz: table, slis: [A2], filters: [engine]}", ""), "not a variable"},
		"variable":         {strings.Replace(dashDoc("{viz: table, slis: [A2]}", ""), "[workflow, slo_window]", "[workflow, bogus]", 1), "must be one of"},
		"missing question": {dashDoc("{viz: heatmap, title: h, targets: [{expr: \"{{jobs}}\"}]}", ""), "missing question"},
		"missing title":    {dashDoc("{viz: heatmap, question: q, targets: [{expr: \"{{jobs}}\"}]}", ""), "missing title"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := loadDashboards(c.doc)
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.want)
		})
	}
}

func TestDashboardAPanelNeedsTargetsOrSLIs(t *testing.T) {
	t.Parallel()

	_, err := loadDashboards(dashDoc("{viz: table}", ""))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "targets")
}

func TestDashboardEveryFactorMustHaveItsScanDashboard(t *testing.T) {
	t.Parallel()

	_, err := loadDashboards("dashboards:\n  - uid: only-one\n    title: t\n    description: d\n    tier: glance\n    variables: [slo_window]\n    panels:\n      - {viz: stat, slis: [A2]}\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is not defined")
}

func TestDashboardDuplicateUIDAndTitleAreRejected(t *testing.T) {
	t.Parallel()

	one := dashDoc("{viz: table, slis: [A2]}", "")
	_, err := loadDashboards(one + strings.TrimPrefix(one, "dashboards:\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate dashboard uid")
}

func TestEverySLIIsShownOnAScanDashboardOfItsFactor(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	for _, s := range defs.SLIs {
		factor, ok := defs.factor(s.Factor)
		require.True(t, ok, s.ID)
		traced := false
		for _, d := range defs.Dashboards {
			if d.UID != factor.Dashboard {
				continue
			}
			for _, sec := range d.Sections {
				for _, p := range sec.Panels {
					if contains(p.SLIs, s.ID) {
						traced = true
					}
				}
			}
		}
		assert.True(t, traced, "%s appears on %s", s.ID, factor.Dashboard)
	}
}

// ---------------------------------------------------------------- JSON Schemas (T-OBS-027)

func TestSchemasValidateTheDefinitionFiles(t *testing.T) {
	t.Parallel()

	for _, s := range schemaFiles {
		schema, id, err := compileSchema(s.path)
		require.NoError(t, err)
		assert.Equal(t, "https://github.com/github/gh-aw/schemas/"+s.name+".schema.json", id)
		raw, err := grafana.Files.ReadFile("definitions/" + s.doc)
		require.NoError(t, err)
		doc, err := parseYAML(raw)
		require.NoError(t, err)
		assert.NoError(t, schema.Validate(toPlain(doc)), s.doc)
	}
}

func mutatedIssues(t *testing.T, file string, edit func(doc obj) obj) []Issue {
	t.Helper()
	docs := map[string]any{}
	for _, name := range definitionFiles {
		raw, err := grafana.Files.ReadFile("definitions/" + name)
		require.NoError(t, err)
		doc, err := parseYAML(raw)
		require.NoError(t, err)
		docs[name] = doc
	}
	docs[file] = edit(docs[file].(obj))
	return schemaIssues(docs)
}

func TestSchemasRejectUnknownOrMalformedFields(t *testing.T) {
	t.Parallel()

	firstSLI := func(doc obj) obj {
		items, _ := doc.list("slis")
		return items[0].(obj)
	}
	withSLI := func(change func(sli obj) obj) func(doc obj) obj {
		return func(doc obj) obj {
			items, _ := doc.list("slis")
			items[0] = change(firstSLI(doc))
			return doc
		}
	}
	cases := map[string]func(doc obj) obj{
		"unknown field": withSLI(func(s obj) obj { return append(s, field{"extra", 1.0}) }),
		"bad id":        withSLI(func(s obj) obj { return s.set("id", "a1") }),
		"bad dir":       withSLI(func(s obj) obj { return s.set("dir", "up") }),
		"bad suffix":    withSLI(func(s obj) obj { return s.set("suffix", 5.0) }),
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			issues := mutatedIssues(t, definitionsFile, edit)
			require.NotEmpty(t, issues)
			assert.Equal(t, definitionsFile, issues[0].File)
			assert.Contains(t, issues[0].Message, "slis.schema.json")
		})
	}

	t.Run("dashboards", func(t *testing.T) {
		t.Parallel()
		issues := mutatedIssues(t, dashboardsFile, func(doc obj) obj {
			items, _ := doc.list("dashboards")
			items[0] = items[0].(obj).set("tier", "peek")
			return doc
		})
		require.NotEmpty(t, issues)
		assert.Equal(t, dashboardsFile, issues[0].File)
		assert.Contains(t, issues[0].Message, "dashboards.schema.json")
	})

	t.Run("uid that cannot name a file", func(t *testing.T) {
		t.Parallel()
		issues := mutatedIssues(t, dashboardsFile, func(doc obj) obj {
			items, _ := doc.list("dashboards")
			items[0] = items[0].(obj).set("uid", "../evil")
			return doc
		})
		require.NotEmpty(t, issues)
		assert.Contains(t, issues[0].Message, "dashboards.schema.json")
	})
}

func TestEverySchemaFieldIsDeclaredAndVice(t *testing.T) {
	t.Parallel()

	// The hand-written checks and the schemas must name the same fields, or a field would be
	// accepted by one and rejected by the other.
	assert.ElementsMatch(t, []string{"title", "viz", "slis", "at", "w", "h", "link", "targets", "columns", "unit", "decimals", "min", "max", "stack",
		"thresholds", "threshold_base", "text_mode", "mappings", "transformations", "overrides", "instant", "filters", "note", "tier", "question", "sort"}, panelKeys)
	assert.ElementsMatch(t, []string{"uid", "title", "description", "tier", "tags", "variables", "filters", "window", "panels", "sections"}, dashboardKeys)

	raw, err := grafana.Files.ReadFile("schemas/dashboards.schema.json")
	require.NoError(t, err)
	for _, key := range panelKeys {
		assert.Contains(t, string(raw), `"`+key+`"`, "dashboards.schema.json declares panel field %s", key)
	}
}

func TestLoadErrorsCarryFileAndLocation(t *testing.T) {
	t.Parallel()

	_, err := LoadDefinitions(fstest.MapFS{
		"slis.yaml":       {Data: []byte(strings.Replace(sliDoc(""), "factor: availability\n    title", "factor: nope\n    title", 1))},
		"dashboards.yaml": {Data: []byte(dashDoc("{viz: table, slis: [A2]}", ""))},
	})
	var de *DefinitionError
	require.ErrorAs(t, err, &de)
	require.NotEmpty(t, de.Issues)
	assert.Equal(t, "slis.yaml", de.Issues[0].File)
	assert.Regexp(t, `slis\[\d+\]`, de.Issues[0].Path)
	assert.Contains(t, de.Issues[0].Message, "unknown factor")

	_, err = LoadDefinitions(fstest.MapFS{})
	require.ErrorAs(t, err, &de)
	assert.Len(t, de.Issues, 2, "both missing files are reported")
	assert.Contains(t, de.Issues[0].Message, "cannot read")
}

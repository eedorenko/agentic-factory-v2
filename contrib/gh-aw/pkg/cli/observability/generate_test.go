//go:build !integration

package observability

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goldenDir is the directory of the committed dashboards/ and alerts/ output.
var goldenDir = filepath.Join("..", "..", "..", "observability", "grafana")

const tierBRow = "Tier B: not emitted yet"

type renderedDashboard struct {
	def  *Dashboard
	json map[string]any
}

type flatPanel struct {
	panel map[string]any
	row   string
}

func (p flatPanel) str(key string) string {
	s, _ := p.panel[key].(string)
	return s
}

func (p flatPanel) targets() []map[string]any { return asMapList(p.panel["targets"]) }

func (p flatPanel) exprs() []string {
	var out []string
	for _, t := range p.targets() {
		out = append(out, t["expr"].(string))
	}
	return out
}

func (p flatPanel) defaults() map[string]any {
	fc, _ := p.panel["fieldConfig"].(map[string]any)
	d, _ := fc["defaults"].(map[string]any)
	return d
}

func (p flatPanel) options() map[string]any {
	o, _ := p.panel["options"].(map[string]any)
	return o
}

func renderAll(t *testing.T, defs *Definitions) []renderedDashboard {
	t.Helper()
	outputs, err := defs.Generate()
	require.NoError(t, err)
	var out []renderedDashboard
	for i, dash := range defs.Dashboards {
		var decoded map[string]any
		require.NoError(t, json.Unmarshal([]byte(outputs[i].Content), &decoded))
		out = append(out, renderedDashboard{def: dash, json: decoded})
	}
	return out
}

func (d renderedDashboard) panels() []flatPanel {
	var out []flatPanel
	for _, p := range asMapList(d.json["panels"]) {
		if p["type"] == "row" {
			for _, c := range asMapList(p["panels"]) {
				out = append(out, flatPanel{c, p["title"].(string)})
			}
			continue
		}
		out = append(out, flatPanel{p, ""})
	}
	return out
}

func (d renderedDashboard) variableNames() []string {
	templating, _ := d.json["templating"].(map[string]any)
	var names []string
	for _, v := range asMapList(templating["list"]) {
		names = append(names, v["name"].(string))
	}
	return names
}

func byUID(t *testing.T, all []renderedDashboard, uid string) renderedDashboard {
	t.Helper()
	for _, d := range all {
		if d.def.UID == uid {
			return d
		}
	}
	require.FailNow(t, "no dashboard "+uid)
	return renderedDashboard{}
}

// ---------------------------------------------------------------- golden files (T-OBS-010, T-OBS-032)

func TestCommittedDashboardJSONIsFresh(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	outputs, err := defs.Generate()
	require.NoError(t, err)

	entries, err := os.ReadDir(filepath.Join(goldenDir, "dashboards"))
	require.NoError(t, err)
	var onDisk []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			onDisk = append(onDisk, "dashboards/"+e.Name())
		}
	}
	var expected []string
	for _, o := range outputs {
		if strings.HasPrefix(o.Path, "dashboards/") {
			expected = append(expected, o.Path)
		}
	}
	sort.Strings(expected)
	assert.Equal(t, expected, onDisk)
	for _, o := range outputs {
		want, err := os.ReadFile(filepath.Join(goldenDir, filepath.FromSlash(o.Path)))
		require.NoError(t, err, o.Path)
		assert.Equal(t, string(want), o.Content, "%s is stale; run gh aw observability dashboards generate", o.Path)
	}
}

func TestGeneratorOutputIsDeterministic(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	first, err := defs.Generate()
	require.NoError(t, err)
	second, err := embeddedDefinitions(t).Generate()
	require.NoError(t, err)
	assert.Equal(t, first, second)
}

func TestSevenDashboardsWithUniqueUIDAndTitle(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	require.Len(t, defs.Dashboards, 7)
	var uids []string
	titles := map[string]bool{}
	for _, d := range defs.Dashboards {
		uids = append(uids, d.UID)
		titles[d.Title] = true
	}
	assert.Len(t, titles, 7)
	assert.ElementsMatch(t, []string{
		"gh-aw-slo-availability", "gh-aw-slo-cost", "gh-aw-slo-overview", "gh-aw-slo-quality",
		"gh-aw-slo-responsiveness", "gh-aw-slo-throughput", "gh-aw-workflow-drilldown",
	}, uids)
	for _, f := range defs.Factors {
		assert.Contains(t, uids, f.Dashboard)
	}
}

// ---------------------------------------------------------------- SLO table (T-OBS-003, T-OBS-015)

func TestSLITableEverySLIHasAFactorQueryAndACoherentSLO(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	assert.Len(t, defs.SLIs, 15)
	for _, s := range defs.SLIs {
		_, ok := defs.factor(s.Factor)
		assert.True(t, ok, "%s factor", s.ID)
		for _, ctx := range []exprCtx{fleet, {filters: []string{"workflow"}, by: labelWorkflow}} {
			expr, err := s.Expr(ctx)
			require.NoError(t, err, s.ID)
			assert.NotContains(t, expr, "{{", "%s leaves no unexpanded template", s.ID)
			assert.NotContains(t, expr, "}}", "%s leaves no unexpanded template", s.ID)
		}
		if s.Informational {
			continue
		}
		assert.Contains(t, []string{"min", "max"}, s.Dir, s.ID)
		if s.Amber != nil {
			if s.Dir == "min" {
				assert.Less(t, *s.Amber, s.SLO, "%s amber is beyond the SLO", s.ID)
			} else {
				assert.Greater(t, *s.Amber, s.SLO, "%s amber is beyond the SLO", s.ID)
			}
		}
	}
}

func TestSLOThresholdsFromTheSpec(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	want := map[string]struct {
		dir        string
		slo, amber float64
	}{
		"A2": {"max", 0.02, 0.04}, "R1": {"max", 1200, 1500}, "T1": {"min", 0.6, 0.4}, "T2": {"min", 0.5, 0.3},
		"Q1": {"min", 0.95, 0.9}, "Q2": {"min", 0.9, 0.8}, "Q3": {"max", 0.05, 0.1},
		"C1": {"max", 1.5, 2}, "C2": {"max", 2, 3}, "C3": {"min", 0.4, 0.2},
	}
	for id, w := range want {
		s, ok := defs.sli(id)
		require.True(t, ok, id)
		require.NotNil(t, s.Amber, id)
		assert.Equal(t, w.dir, s.Dir, id)
		assert.InDelta(t, w.slo, s.SLO, 0, id)
		assert.InDelta(t, w.amber, *s.Amber, 0, id)
	}
}

func TestThresholdStepsColourTheRightSideOfTheSLO(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	q1, _ := defs.sli("Q1")
	base, steps, ok := q1.thresholdSteps()
	require.True(t, ok)
	assert.Equal(t, "red", base)
	assert.Equal(t, []threshold{{0.9, "orange"}, {0.95, "green"}}, steps)

	q3, _ := defs.sli("Q3")
	base, steps, ok = q3.thresholdSteps()
	require.True(t, ok)
	assert.Equal(t, "green", base)
	require.Len(t, steps, 2)
	assert.Equal(t, "orange", steps[0].Color)
	assert.Greater(t, steps[0].Value, 0.05, "a value exactly at the SLO still counts as met")
	assert.Equal(t, "red", steps[1].Color)

	a4, _ := defs.sli("A4")
	_, steps, ok = a4.thresholdSteps()
	require.True(t, ok)
	assert.Equal(t, []threshold{{1, "red"}}, steps)

	a3, _ := defs.sli("A3")
	_, _, ok = a3.thresholdSteps()
	assert.False(t, ok, "informational SLIs have no thresholds")
}

// ---------------------------------------------------------------- dashboards (T-OBS-016 to 023)

func TestGlanceTelemetryBannerPlusFiveFactorStatPanels(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	glance := byUID(t, renderAll(t, defs), "gh-aw-slo-overview")
	panels := glance.panels()
	require.Len(t, panels, 6, "banner + 5 factor stats")

	var banner flatPanel
	var stats []flatPanel
	for _, p := range panels {
		if strings.HasPrefix(p.str("title"), "Telemetry health") {
			banner = p
			continue
		}
		stats = append(stats, p)
	}
	require.NotNil(t, banner.panel, "A4 banner")
	bannerGrid, _ := banner.panel["gridPos"].(map[string]any)
	assert.InDelta(t, 0.0, bannerGrid["y"], 0, "banner is row 0")

	require.Len(t, stats, len(defs.Factors))
	rows := map[float64]bool{}
	for i, f := range defs.Factors {
		p := stats[i]
		assert.Equal(t, f.Label, p.str("title"))
		assert.Equal(t, "stat", p.str("type"))
		grid, _ := p.panel["gridPos"].(map[string]any)
		rows[grid["y"].(float64)] = true
		assert.GreaterOrEqual(t, grid["y"], bannerGrid["h"], "factor row is below the banner")
		links, _ := p.defaults()["links"].([]any)
		require.NotEmpty(t, links, f.Label)
		assert.Contains(t, links[0].(map[string]any)["url"], f.Dashboard, "%s links to its scan dashboard", f.Label)
		targets := p.targets()
		require.Len(t, targets, 1, "%s: one query for the primary SLI", f.Label)
		assert.Contains(t, targets[0]["legendFormat"], "SLO", "%s: legend includes the SLO target", f.Label)
		thresholds, _ := p.defaults()["thresholds"].(map[string]any)
		assert.GreaterOrEqual(t, len(thresholds["steps"].([]any)), 2, "%s has colour thresholds", f.Label)
		assert.Equal(t, "value_and_name", p.options()["textMode"], f.Label)
	}
	assert.Len(t, rows, 1, "factor panels share one row")
}

var sliTrace = regexp.MustCompile(`SLI: ([A-Z0-9, ]+)\.`)

func TestScanEveryPanelTracesToSLIsOfItsOwnFactorAndTablesSortWorstFirst(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	all := renderAll(t, defs)
	for _, f := range defs.Factors {
		panels := byUID(t, all, f.Dashboard).panels()
		hasTable, hasSeries := false, false
		for _, p := range panels {
			switch p.str("type") {
			case "table":
				hasTable = true
			case "timeseries":
				for _, t := range p.targets() {
					legend, _ := t["legendFormat"].(string)
					if legend == "SLO" || regexp.MustCompile(`^[A-Z]\d `).MatchString(legend) {
						hasSeries = true
					}
				}
			}
			m := sliTrace.FindStringSubmatch(p.str("description"))
			require.NotNil(t, m, "%s/%s has no SLI trace", f.Dashboard, p.str("title"))
			for _, id := range strings.Split(m[1], ",") {
				s, ok := defs.sli(strings.TrimSpace(id))
				require.True(t, ok, "%s: unknown SLI %s", p.str("title"), id)
				assert.Equal(t, f.Key, s.Factor, "%s: SLI %s belongs to another factor", p.str("title"), s.ID)
			}
		}
		assert.True(t, hasTable, "%s has a per-workflow table", f.Dashboard)
		assert.True(t, hasSeries, "%s has an SLI vs SLO time series", f.Dashboard)
		for _, p := range panels {
			if !strings.Contains(p.str("title"), "SLIs per workflow") {
				continue
			}
			assert.Len(t, p.options()["sortBy"], 1, "%s table sorted", f.Dashboard)
			linked := false
			fc, _ := p.panel["fieldConfig"].(map[string]any)
			for _, o := range asMapList(fc["overrides"]) {
				for _, prop := range asMapList(o["properties"]) {
					if prop["id"] == "links" {
						linked = true
					}
				}
			}
			assert.True(t, linked, "%s workflow column links to the drilldown", f.Dashboard)
		}
	}
}

func TestScanSLIVsSLOSeriesDrawTheSLOAsADashedLine(t *testing.T) {
	t.Parallel()

	quality := byUID(t, renderAll(t, embeddedDefinitions(t)), "gh-aw-slo-quality")
	var q1 *flatPanel
	for _, p := range quality.panels() {
		if strings.HasPrefix(p.str("title"), "Q1 ") {
			q1 = &p
			break
		}
	}
	require.NotNil(t, q1)
	found := false
	for _, tg := range q1.targets() {
		if tg["expr"] == "vector(0.95)" && tg["legendFormat"] == "SLO" {
			found = true
		}
	}
	assert.True(t, found, "SLO target")
	fc, _ := q1.panel["fieldConfig"].(map[string]any)
	dashed := false
	for _, o := range asMapList(fc["overrides"]) {
		if m, _ := o["matcher"].(map[string]any); m["options"] == "SLO" {
			for _, prop := range asMapList(o["properties"]) {
				if prop["id"] == "custom.lineStyle" {
					dashed = true
				}
			}
		}
	}
	assert.True(t, dashed, "SLO override draws a dashed line")
}

func TestCommitDrilldownHasWorkflowJobModelVariablesAndLinksToActions(t *testing.T) {
	t.Parallel()

	d := byUID(t, renderAll(t, embeddedDefinitions(t)), "gh-aw-workflow-drilldown")
	for _, n := range []string{"workflow", "job", "model", "gh_repo"} {
		assert.Contains(t, d.variableNames(), n)
	}
	linked := false
	for _, l := range asMapList(d.json["links"]) {
		if l["url"] == "https://github.com/${gh_repo}/actions" {
			linked = true
		}
	}
	assert.True(t, linked)
	var exprs []string
	for _, p := range d.panels() {
		exprs = append(exprs, p.exprs()...)
	}
	joined := strings.Join(exprs, "\n")
	for _, needle := range []string{labelErrorType, "gh_aw_tool_status", "gh_aw_safe_output_type", "gh_aw_agent_turns"} {
		assert.Contains(t, joined, needle)
	}
}

func TestEveryDashboardCarriesTheGhAwTagAndADashboardsLink(t *testing.T) {
	t.Parallel()

	for _, d := range renderAll(t, embeddedDefinitions(t)) {
		assert.Contains(t, d.json["tags"], "gh-aw", d.def.UID)
		found := false
		for _, l := range asMapList(d.json["links"]) {
			if l["type"] == "dashboards" && contains(toStrings(l["tags"]), "gh-aw") {
				found = true
			}
		}
		assert.True(t, found, d.def.UID)
		actions := false
		for _, l := range asMapList(d.json["links"]) {
			if l["url"] == "https://github.com/${gh_repo}/actions" {
				actions = true
			}
		}
		assert.True(t, actions, "%s links to GitHub Actions via $gh_repo", d.def.UID)
	}
}

func toStrings(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestSLOWindowVariableIsDefinedWhereverItIsUsed(t *testing.T) {
	t.Parallel()

	for _, d := range renderAll(t, embeddedDefinitions(t)) {
		raw, err := json.Marshal(d.json["panels"])
		require.NoError(t, err)
		if !strings.Contains(string(raw), "$slo_window") {
			continue
		}
		templating, _ := d.json["templating"].(map[string]any)
		found := false
		for _, v := range asMapList(templating["list"]) {
			if v["name"] == "slo_window" && v["query"] == "7d" {
				found = true
			}
		}
		assert.True(t, found, d.def.UID)
	}
}

var (
	builtinVars  = []string{"__range", "__rate_interval", "__interval", "__field", "__data", "ds"}
	variableUse  = regexp.MustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)`)
	metricNameRe = regexp.MustCompile(`\b(?:gh_aw|gen_ai)_[a-z0-9_]+\b`)
	byClause     = regexp.MustCompile(`\bby \(([^)]*)\)`)
	quantileRe   = regexp.MustCompile(`histogram_quantile\([^,]+,\s*(.{0,40})`)
	rangeFuncRe  = regexp.MustCompile(`\b(?:increase|rate)\(([^()]*(?:\{[^}]*\})?[^()]*)\)`)
	quotedRe     = regexp.MustCompile(`"[^"]*"`)
)

func TestEveryDashboardPanelsAreWellFormed(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	known := map[string]string{}
	for _, m := range allMetricSeries() {
		known[m.name] = m.tier
	}
	labelNames := []string{"kind"}
	for _, a := range labelAliases {
		labelNames = append(labelNames, a.label)
	}

	for _, d := range renderAll(t, defs) {
		t.Run(d.def.UID, func(t *testing.T) {
			t.Parallel()

			// unique ids, no overlapping gridPos among visible panels, panels inside the grid
			var ids []float64
			top := asMapList(d.json["panels"])
			for _, p := range top {
				ids = append(ids, p["id"].(float64))
				for _, c := range asMapList(p["panels"]) {
					ids = append(ids, c["id"].(float64))
				}
			}
			seen := map[float64]bool{}
			for _, id := range ids {
				assert.False(t, seen[id], "duplicate panel id %v", id)
				seen[id] = true
			}
			for i := range top {
				a := top[i]["gridPos"].(map[string]any)
				for j := i + 1; j < len(top); j++ {
					b := top[j]["gridPos"].(map[string]any)
					overlap := a["x"].(float64) < b["x"].(float64)+b["w"].(float64) && b["x"].(float64) < a["x"].(float64)+a["w"].(float64) &&
						a["y"].(float64) < b["y"].(float64)+b["h"].(float64) && b["y"].(float64) < a["y"].(float64)+a["h"].(float64)
					assert.False(t, overlap, "%v overlaps %v", top[i]["title"], top[j]["title"])
				}
			}

			defined := d.variableNames()
			for _, p := range d.panels() {
				title := p.str("title")
				grid := p.panel["gridPos"].(map[string]any)
				assert.LessOrEqual(t, grid["x"].(float64)+grid["w"].(float64), 24.0, title)

				// description, unit, datasource variable, noValue
				assert.NotEmpty(t, p.str("description"), "%s has no description", title)
				assert.Regexp(t, `Tier [AB]`, p.str("description"), title)
				assert.NotEmpty(t, p.defaults()["unit"], "%s unit", title)
				assert.Equal(t, "No data", p.defaults()["noValue"], title)
				assert.Equal(t, "${ds}", p.panel["datasource"].(map[string]any)["uid"], title)
				for _, tg := range p.targets() {
					assert.Equal(t, "${ds}", tg["datasource"].(map[string]any)["uid"], title)
				}
				// null is never mapped to zero
				assert.NotContains(t, p.options(), "nullValueMode", title)
				assert.NotContains(t, p.defaults(), "nullValueMode", title)

				for _, expr := range p.exprs() {
					for _, m := range variableUse.FindAllStringSubmatch(expr, -1) {
						assert.True(t, contains(defined, m[1]) || contains(builtinVars, m[1]), "%s: undefined variable $%s", title, m[1])
					}
					checkMetrics(t, title, p.row, p.str("description"), expr, known)
					checkPromQL(t, title, expr, labelNames)
				}
			}
			templating, _ := d.json["templating"].(map[string]any)
			for _, v := range asMapList(templating["list"]) {
				if v["type"] != "query" {
					continue
				}
				for _, m := range variableUse.FindAllStringSubmatch(v["definition"].(string), -1) {
					assert.Contains(t, defined, m[1], "variable %v uses undefined $%s", v["name"], m[1])
				}
			}
			for _, name := range d.def.Variables {
				assert.True(t, contains(knownVariables(), name), "unknown variable %s", name)
			}
		})
	}
}

func checkMetrics(t *testing.T, title, row, description, expr string, known map[string]string) {
	t.Helper()
	labels := map[string]bool{}
	for _, a := range labelAliases {
		labels[a.label] = true
	}
	for _, n := range metricNameRe.FindAllString(expr, -1) {
		if labels[n] || strings.HasSuffix(n, "_name") || strings.HasSuffix(n, "_id") || strings.HasSuffix(n, "_type") || strings.HasSuffix(n, "_status") || strings.HasSuffix(n, "_model") {
			continue
		}
		tier, ok := known[n]
		assert.True(t, ok, "%s: unknown metric %s", title, n)
		for _, alias := range aliasNames {
			assert.False(t, strings.HasPrefix(n, alias), "%s: alias %s", title, n)
		}
		if tier == "B" {
			assert.Equal(t, tierBRow, row, "%s: tier B metric outside the tier B row", title)
		}
	}
	if row == tierBRow {
		assert.Contains(t, description, "Tier B")
	}
}

func checkPromQL(t *testing.T, title, expr string, labelNames []string) {
	t.Helper()
	stripped := quotedRe.ReplaceAllString(expr, `""`)
	for _, pair := range [][2]string{{"(", ")"}, {"[", "]"}, {"{", "}"}} {
		assert.Equal(t, strings.Count(stripped, pair[0]), strings.Count(stripped, pair[1]), "%s: unbalanced %s%s in %s", title, pair[0], pair[1], expr)
	}
	for _, m := range quantileRe.FindAllStringSubmatch(expr, -1) {
		assert.True(t, strings.HasPrefix(m[1], "sum by (le"), "%s: histogram_quantile must wrap sum by (le)", title)
	}
	for _, m := range byClause.FindAllStringSubmatch(expr, -1) {
		for _, l := range strings.Split(m[1], ",") {
			assert.Contains(t, labelNames, strings.TrimSpace(l), "%s: unknown label", title)
		}
	}
	assert.NotRegexp(t, `gh_aw_tool_status=~?"success"`, expr, "%s: tool status is ok or error, not success", title)
	for _, m := range rangeFuncRe.FindAllStringSubmatch(expr, -1) {
		assert.Regexp(t, `\[[^\]]+\]`, m[1], "%s: missing range in %s", title, m[0])
	}
}

func TestTierBRatioPanelsShowNoDataWhileTheirMetricIsNotEmitted(t *testing.T) {
	t.Parallel()

	found := false
	for _, d := range renderAll(t, embeddedDefinitions(t)) {
		for _, p := range d.panels() {
			if p.row != tierBRow || p.str("title") != "Credits per safe-output item" {
				continue
			}
			found = true
			for _, expr := range p.exprs() {
				assert.NotContains(t, expr, " or ", "no zero-fill branch")
				assert.True(t, strings.HasPrefix(expr, "(sum(increase(gh_aw_ai_credits_usage_total"), expr)
			}
			assert.Equal(t, "No data", p.defaults()["noValue"])
		}
	}
	assert.True(t, found, "credits per safe-output item panel exists")
}

func TestToolCallSuccessUsesStatusOk(t *testing.T) {
	t.Parallel()

	ok := false
	for _, d := range renderAll(t, embeddedDefinitions(t)) {
		for _, p := range d.panels() {
			for _, e := range p.exprs() {
				ok = ok || strings.Contains(e, `gh_aw_tool_status="ok"`)
			}
		}
	}
	assert.True(t, ok)
}

func TestInputCounterIsNeverUsedAsNonCacheInputWithoutSubtractingCache(t *testing.T) {
	t.Parallel()

	cost := byUID(t, renderAll(t, embeddedDefinitions(t)), "gh-aw-slo-cost")
	for _, p := range cost.panels() {
		if p.str("title") == "Tokens per hour by type" {
			assert.Regexp(t, `clamp_min\(.*input_cache_read`, p.exprs()[0])
			return
		}
	}
	assert.Fail(t, "Tokens per hour by type panel not found")
}

// ---------------------------------------------------------------- alert rules (T-OBS-024, 025, 014, 005)

func ruleBlock(t *testing.T, rules, name string) string {
	t.Helper()
	for _, b := range strings.Split(rules, "      - alert: ") {
		if strings.HasPrefix(b, name) {
			return b
		}
	}
	require.FailNow(t, "no rule "+name)
	return ""
}

func TestAlertsOneRulePerSLIAlertWithThresholdsFromTheTable(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	rules, err := defs.AlertRules()
	require.NoError(t, err)
	var names []string
	for _, s := range defs.SLIs {
		if s.Alert == nil {
			continue
		}
		names = append(names, s.Alert.Name)
		block := ruleBlock(t, rules, s.Alert.Name)
		assert.Contains(t, block, "sli: "+s.ID)
		cmp := ">"
		if s.Dir == "min" {
			cmp = "<"
		}
		assert.Contains(t, block, " "+cmp+" "+jsNumber(s.SLO), "%s uses the SLO threshold", s.Alert.Name)
		assert.NotContains(t, block, "$", "%s has no dashboard variables", s.Alert.Name)
	}
	assert.ElementsMatch(t, []string{
		"GhAwFleetSilent", "GhAwHighFailureRate", "GhAwHighIncompleteRate", "GhAwSlowAgentJobs", "GhAwTelemetryBroken", "GhAwTimedOutJobs", "GhAwTokenBurnSpike",
	}, names)
	assert.NotContains(t, rules, "gh_aw_ai_credits_usage_total", "no alerts on Tier B metrics")
}

func TestAlertRulesWhereAQuietFleetWouldMisfireRequireAMinimumJobCount(t *testing.T) {
	t.Parallel()

	defs := embeddedDefinitions(t)
	rules, err := defs.AlertRules()
	require.NoError(t, err)
	guarded := 0
	for _, s := range defs.SLIs {
		if s.Alert == nil || s.Alert.MinJobs == nil {
			continue
		}
		guarded++
		assert.Regexp(t, `>= \d+\)`, ruleBlock(t, rules, s.Alert.Name), "%s needs a job-count guard", s.Alert.Name)
	}
	assert.Positive(t, guarded)
}

func TestFleetQueriesCarryNoWorkflowFilter(t *testing.T) {
	t.Parallel()

	for _, s := range embeddedDefinitions(t).SLIs {
		expr, err := s.Expr(fleet)
		require.NoError(t, err)
		assert.NotContains(t, expr, "$workflow", s.ID)
	}
}

func TestCommittedAlertRulesAreFresh(t *testing.T) {
	t.Parallel()

	rules, err := embeddedDefinitions(t).AlertRules()
	require.NoError(t, err)
	want, err := os.ReadFile(filepath.Join(goldenDir, "alerts", "alerts.rules.yml"))
	require.NoError(t, err)
	assert.Equal(t, string(want), rules, "alerts.rules.yml is stale; run gh aw observability dashboards generate")
}

// ---------------------------------------------------------------- JSON encoding

func TestMarshalIndentMatchesJSStringify(t *testing.T) {
	t.Parallel()

	got, err := marshalIndent(kv("a", 1, "b", []any{}, "c", obj{}, "d", kv("e", 0.5, "f", nil), "g", "<&>\u00d7", "h", 1e-7, "i", 0.020000001))
	require.NoError(t, err)
	assert.Equal(t, "{\n  \"a\": 1,\n  \"b\": [],\n  \"c\": {},\n  \"d\": {\n    \"e\": 0.5,\n    \"f\": null\n  },\n  \"g\": \"<&>\u00d7\",\n  \"h\": 1e-7,\n  \"i\": 0.020000001\n}\n", got)
}

func TestJSNumberFormatting(t *testing.T) {
	t.Parallel()

	for in, want := range map[float64]string{0: "0", 1: "1", 0.1: "0.1", 1200: "1200", 1e21: "1e+21", 1.5e-7: "1.5e-7", -2.5: "-2.5", 0.000001: "0.000001"} {
		assert.Equal(t, want, jsNumber(in), "%v", in)
	}
}

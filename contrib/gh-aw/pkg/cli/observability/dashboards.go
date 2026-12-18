package observability

import (
	"fmt"
	"strings"
)

// Panel derivation (spec section 5.3): panels written with `targets` are taken as written;
// panels with only `slis` are derived from the SLI table.

var (
	panelVizes   = []string{"stat", "table", "timeseries", "heatmap", "bargauge", "piechart"}
	panelTiers   = []string{"A", "B"}
	fleetContext = exprCtx{}
)

const gridWidthDefault = 24

func navURL(uid string) string { return "/d/" + uid + "?${__url_time_range}&${__all_variables}" }

func (d *Definitions) scanLink(factorKey string) obj {
	f, _ := d.factor(factorKey)
	return kv("title", "Open "+f.Label+" scan", "url", navURL(f.Dashboard), "targetBlank", false)
}

func (d *Definitions) resolveLink(link, file, where string) (obj, error) {
	if link == "actions" {
		return actionsLink(), nil
	}
	if _, ok := d.factor(link); ok {
		return d.scanLink(link), nil
	}
	return nil, failf(file, where, "unknown link %q (use \"actions\" or a factor key)", link)
}

func (d *Definitions) fleetExpr(s *SLI) (string, error) { return s.Expr(fleetContext) }

func (d *Definitions) workflowExpr(s *SLI) (string, error) {
	return s.Expr(exprCtx{filters: []string{"workflow"}, by: labelWorkflow})
}

func (d *Definitions) scopedExpr(s *SLI) (string, error) {
	return s.Expr(exprCtx{filters: []string{"workflow"}})
}

// sortKey is a sortBy entry of a table: the column to sort by and the direction.
func sortKey(displayName string, desc bool) obj {
	return kv("displayName", displayName, "desc", desc)
}

func stepsToJSON(base string, steps []threshold) []any {
	out := []any{kv("color", base, "value", nil)}
	for _, s := range steps {
		out = append(out, kv("color", s.Color, "value", s.Value))
	}
	return out
}

// derivedTable is one row per workflow for the SLIs of a factor, cells coloured by SLO, worst first.
func (d *Definitions) derivedTable(p obj, slis []*SLI, ctx exprCtx, file, where string) (*Panel, error) {
	factorKey := slis[0].Factor
	for _, s := range slis {
		if s.Factor != factorKey {
			return nil, failf(file, where, "a table panel needs SLIs of one factor")
		}
	}
	factor, _ := d.factor(factorKey)

	type column struct {
		name string
		sli  *SLI
		unit string
	}
	var targets []target
	var columns []column
	for _, s := range slis {
		expr, err := d.workflowExpr(s)
		if err != nil {
			return nil, failf(file, where, "%s", err.Error())
		}
		targets = append(targets, target{Expr: expr})
		columns = append(columns, column{name: s.ID + " " + s.Title, sli: s})
	}
	agentRunsExpr, err := expand("{{jobs job=agent by=workflow}}", ctx)
	if err != nil {
		return nil, failf(file, where, "%s", err.Error())
	}
	targets = append(targets, target{Expr: agentRunsExpr})
	columns = append(columns, column{name: "Agent runs", unit: "short"})

	extras, _ := p.list("columns")
	for i, raw := range extras {
		c, _ := raw.(obj)
		at := fmt.Sprintf("%s columns[%d]", where, i)
		expr, err := expand(str(c, "expr"), ctx)
		if err != nil {
			return nil, failf(file, at, "%s", err.Error())
		}
		unit := "short"
		if u, ok := c.str("unit"); ok {
			unit = u
		}
		targets = append(targets, target{Expr: expr})
		columns = append(columns, column{name: str(c, "name"), unit: unit})
	}

	rename := obj{}
	for i, c := range columns {
		rename = append(rename, field{Key: "Value #" + string(rune('A'+i)), Value: c.name})
	}
	overrides := make([]any, 0, len(columns)+1)
	for _, c := range columns {
		unit := c.unit
		if c.sli != nil {
			unit = c.sli.grafanaUnit()
		}
		props := []any{kv("id", "unit", "value", unit)}
		if c.sli != nil && c.sli.Decimals != nil {
			props = append(props, kv("id", "decimals", "value", *c.sli.Decimals))
		}
		if c.sli != nil {
			if base, steps, ok := c.sli.thresholdSteps(); ok {
				props = append(props,
					kv("id", "thresholds", "value", kv("mode", "absolute", "steps", stepsToJSON(base, steps))),
					kv("id", "custom.cellOptions", "value", kv("type", "color-background")),
				)
			}
		}
		overrides = append(overrides, kv("matcher", kv("id", "byName", "options", c.name), "properties", props))
	}
	overrides = append(overrides, kv(
		"matcher", kv("id", "byName", "options", labelWorkflow),
		"properties", []any{kv("id", "links", "value", []any{kv(
			"title", "Drill down into this workflow",
			"url", `/d/`+drilldownUID+`?var-workflow=${__data.fields["`+labelWorkflow+`"]}&${__url_time_range}&var-ds=${ds}&var-gh_repo=${gh_repo}`,
		)})},
	))

	first := slis[0]
	title := fmt.Sprintf("%s SLIs per workflow (worst first, click a workflow to drill down)", factor.Label)
	return &Panel{
		Title: title, Viz: "table", Unit: "short", HasUnit: true,
		W: floatPtr(24), H: floatPtr(9),
		Question: fmt.Sprintf(`Which workflows are violating the %s SLOs? Each row is one workflow. SLI columns are coloured red/amber/green against the SLO target. "Agent runs" is the number of agent runs in the selected SLO window: low counts mean less statistical confidence. Click a workflow name to drill down.`, factor.Label),
		Instant:  boolPtr(true),
		Transformations: []any{
			kv("id", "merge", "options", obj{}),
			kv("id", "organize", "options", kv("excludeByName", kv("Time", true), "renameByName", rename)),
		},
		Overrides: overrides,
		SortBy:    sortKey(first.ID+" "+first.Title, first.Dir != "min"),
		Targets:   targets,
	}, nil
}

func floatPtr(f float64) *float64 { return &f }
func boolPtr(b bool) *bool        { return &b }

func dashedOverride(legend string, dash []any, color string) obj {
	return kv("matcher", kv("id", "byName", "options", legend), "properties", []any{
		kv("id", "custom.lineStyle", "value", kv("fill", "dash", "dash", dash)),
		kv("id", "color", "value", kv("mode", "fixed", "fixedColor", color)),
		kv("id", "custom.fillOpacity", "value", 0),
	})
}

// derivedSeries is the first SLI over time with its SLO (and amber) line; further SLIs are extra series.
func (d *Definitions) derivedSeries(slis []*SLI, file, where string) (*Panel, error) {
	s := slis[0]
	var targets []target
	for _, x := range slis {
		expr, err := d.scopedExpr(x)
		if err != nil {
			return nil, failf(file, where, "%s", err.Error())
		}
		legend := x.ID + " " + x.Title
		targets = append(targets, target{Expr: expr, Legend: &legend})
	}
	var overrides []any
	addLine := func(expr, legend string, dash []any, color string) {
		targets = append(targets, target{Expr: expr, Legend: &legend})
		overrides = append(overrides, dashedOverride(legend, dash, color))
	}
	if !s.Informational {
		addLine(fmt.Sprintf("vector(%s)", jsNumber(s.SLO)), "SLO", []any{10, 10}, "red")
	}
	if s.Amber != nil {
		addLine(fmt.Sprintf("vector(%s)", jsNumber(*s.Amber)), "Amber margin", []any{4, 6}, "orange")
	}
	amberNote := ""
	if s.Amber != nil {
		amberNote = ", orange dashed = amber warning margin"
	}
	return &Panel{
		Title: s.ID + " " + s.Title + " vs SLO", Viz: "timeseries", Unit: s.grafanaUnit(), HasUnit: true, Decimals: s.Decimals,
		W: floatPtr(12), H: floatPtr(8),
		Question:  fmt.Sprintf("%s %s: %s. %s Red dashed line = SLO threshold%s.", s.ID, s.Title, s.Definition, s.sloText(), amberNote),
		Overrides: overrides,
		Targets:   targets,
	}, nil
}

// derivedStat is one SLI as a coloured stat: the fleet value, SLO thresholds and a click-through to the scan dashboard.
func (d *Definitions) derivedStat(p obj, s *SLI, file, where string) (*Panel, error) {
	expr, err := d.fleetExpr(s)
	if err != nil {
		return nil, failf(file, where, "%s", err.Error())
	}
	factor, _ := d.factor(s.Factor)
	t := target{Expr: expr}
	if str(p, "text_mode") == "value_and_name" {
		legend := s.label()
		t.Legend = &legend
	}
	panel := &Panel{
		Title: factor.Label, Viz: "stat", Unit: s.grafanaUnit(), HasUnit: true, Decimals: s.Decimals,
		Links:    []obj{d.scanLink(s.Factor)},
		Question: fmt.Sprintf("%s %s: %s. %s Click to scan by workflow.", s.ID, s.Title, s.Definition, s.sloText()),
		Targets:  []target{t},
	}
	if base, steps, ok := s.thresholdSteps(); ok {
		panel.Thresholds, panel.ThresholdBase, panel.HasThresholds = steps, base, true
	}
	return panel, nil
}

var panelKeys = []string{
	"title", "viz", "slis", "at", "w", "h", "link", "targets", "columns", "unit", "decimals", "min", "max", "stack",
	"thresholds", "threshold_base", "text_mode", "mappings", "transformations", "overrides", "instant", "filters",
	"note", "tier", "question", "sort",
}

func (d *Definitions) buildPanel(dash obj, vars []string, raw obj, file, where string) (*Panel, error) {
	for _, k := range raw.keys() {
		if !contains(panelKeys, k) {
			return nil, failf(file, where, "unknown field %q", k)
		}
	}
	viz := str(raw, "viz")
	if !contains(panelVizes, viz) {
		return nil, failf(file, where, "viz must be one of %s", strings.Join(panelVizes, ", "))
	}
	var slis []*SLI
	for _, id := range strList(raw, "slis") {
		s, ok := d.sli(id)
		if !ok {
			return nil, failf(file, where, "unknown SLI %s", id)
		}
		slis = append(slis, s)
	}
	filters := strList(dash, "filters")
	if _, ok := raw.get("filters"); ok {
		filters = strList(raw, "filters")
	}
	for _, v := range filters {
		if !contains(filterVariables, v) {
			return nil, failf(file, where, "unknown filter variable %q", v)
		}
		if !contains(vars, v) {
			return nil, failf(file, where, "filter variable %q is not a variable of %s", v, str(dash, "uid"))
		}
	}
	ctx := exprCtx{filters: filters, window: str(dash, "window")}

	var panel *Panel
	targetsRaw, hasTargets := raw.list("targets")
	switch {
	case hasTargets:
		panel = &Panel{}
		for i, item := range targetsRaw {
			t, _ := item.(obj)
			at := fmt.Sprintf("%s targets[%d]", where, i)
			exprText, ok := t.str("expr")
			if !ok {
				return nil, failf(file, at, "missing expr")
			}
			expr, err := expand(exprText, ctx)
			if err != nil {
				return nil, failf(file, at, "%s", err.Error())
			}
			target := target{Expr: expr}
			if legend, ok := t.str("legend"); ok {
				target.Legend = &legend
			}
			panel.Targets = append(panel.Targets, target)
		}
	case len(slis) == 0:
		return nil, failf(file, where, "a panel needs `targets` or `slis`")
	case viz == "table":
		var err error
		if panel, err = d.derivedTable(raw, slis, ctx, file, where); err != nil {
			return nil, err
		}
	case viz == "timeseries":
		var err error
		if panel, err = d.derivedSeries(slis, file, where); err != nil {
			return nil, err
		}
	case viz == "stat" && len(slis) == 1:
		var err error
		if panel, err = d.derivedStat(raw, slis[0], file, where); err != nil {
			return nil, err
		}
	default:
		return nil, failf(file, where, "%s panels derived from SLIs need targets", viz)
	}
	if err := d.overlay(panel, raw, viz, file, where); err != nil {
		return nil, err
	}
	for _, s := range slis {
		panel.SLIs = append(panel.SLIs, s.ID)
	}
	return panel, nil
}

// overlay applies the fields written on the panel over what was derived.
func (d *Definitions) overlay(panel *Panel, raw obj, viz, file, where string) error {
	panel.Viz = viz
	if v, ok := raw.str("title"); ok {
		panel.Title = v
	}
	if v, ok := raw.str("unit"); ok {
		panel.Unit, panel.HasUnit = v, true
	}
	if v := optNum(raw, "decimals"); v != nil {
		panel.Decimals = v
	}
	if v := optNum(raw, "min"); v != nil {
		panel.Min = v
	}
	if v := optNum(raw, "max"); v != nil {
		panel.Max = v
	}
	if v, ok := raw.get("stack"); ok {
		if b, ok := v.(bool); ok {
			panel.Stack = &b
		}
	}
	if items, ok := raw.list("thresholds"); ok && len(items) > 0 {
		panel.Thresholds, panel.HasThresholds = nil, true
		for _, item := range items {
			pair, _ := item.([]any)
			value, _ := pair[0].(float64)
			color, _ := pair[1].(string)
			panel.Thresholds = append(panel.Thresholds, threshold{value, color})
		}
	}
	if v := str(raw, "threshold_base"); v != "" {
		panel.ThresholdBase = v
	}
	if v := str(raw, "text_mode"); v != "" {
		panel.TextMode = v
	}
	if v, ok := raw.list("mappings"); ok && len(v) > 0 {
		panel.Mappings = v
	}
	if v, ok := raw.list("transformations"); ok && len(v) > 0 {
		panel.Transformations = v
	}
	if v, ok := raw.list("overrides"); ok && len(v) > 0 {
		panel.Overrides = v
	}
	if v, ok := raw.get("instant"); ok {
		if b, ok := v.(bool); ok {
			panel.Instant = &b
		}
	}
	if v, ok := raw.mapping("sort"); ok {
		panel.SortBy = sortKey(str(v, "by"), flag(v, "desc"))
	}
	if v := str(raw, "note"); v != "" {
		panel.Note = v
	}
	if v := str(raw, "question"); v != "" {
		panel.Question = v
	}
	if at, ok := raw.mapping("at"); ok {
		x, _ := at.get("x")
		y, _ := at.get("y")
		xf, _ := x.(float64)
		yf, _ := y.(float64)
		panel.At = &position{xf, yf}
	}
	if v := optNum(raw, "w"); v != nil && *v != 0 {
		panel.W = v
	}
	if v := optNum(raw, "h"); v != nil && *v != 0 {
		panel.H = v
	}
	if link := str(raw, "link"); link != "" {
		resolved, err := d.resolveLink(link, file, where)
		if err != nil {
			return err
		}
		panel.Links = []obj{resolved}
	}
	panel.Tier = "A"
	if v := str(raw, "tier"); v != "" {
		panel.Tier = v
	}
	if panel.Question == "" {
		return failf(file, where, "missing question")
	}
	if panel.Title == "" {
		return failf(file, where, "missing title")
	}
	return nil
}

var (
	dashboardKeys = []string{"uid", "title", "description", "tier", "tags", "variables", "filters", "window", "panels", "sections"}
	sectionKeys   = []string{"title", "collapsed", "panels"}
	dashboardTier = []string{"glance", "scan", "commit"}
)

func knownVariables() []string {
	known := append([]string{}, filterVariables...)
	for _, t := range textboxVariables {
		known = append(known, t.name)
	}
	return known
}

func decodeDashboards(doc obj, defs *Definitions) error {
	file := dashboardsFile
	items, _ := doc.list("dashboards")
	known := knownVariables()
	for i, item := range items {
		raw, _ := item.(obj)
		where := fmt.Sprintf("dashboards[%d]", i)
		if uid := str(raw, "uid"); uid != "" {
			where += " (" + uid + ")"
		}
		for _, k := range raw.keys() {
			if !contains(dashboardKeys, k) {
				return failf(file, where, "unknown field %q", k)
			}
		}
		dash := &Dashboard{
			UID: str(raw, "uid"), Title: str(raw, "title"), Description: str(raw, "description"),
			Tier: str(raw, "tier"), Tags: strList(raw, "tags"), Variables: strList(raw, "variables"),
		}
		if !contains(dashboardTier, dash.Tier) {
			return failf(file, where, "tier must be one of %s", strings.Join(dashboardTier, ", "))
		}
		for _, v := range dash.Variables {
			if !contains(known, v) {
				return failf(file, where, "unknown variable %q", v)
			}
		}
		first := Section{}
		panels, _ := raw.list("panels")
		for j, p := range panels {
			po, _ := p.(obj)
			panel, err := defs.buildPanel(raw, dash.Variables, po, file, fmt.Sprintf("%s panels[%d]", where, j))
			if err != nil {
				return err
			}
			first.Panels = append(first.Panels, panel)
		}
		dash.Sections = append(dash.Sections, first)
		sections, _ := raw.list("sections")
		for k, s := range sections {
			so, _ := s.(obj)
			at := fmt.Sprintf("%s sections[%d]", where, k)
			for _, key := range so.keys() {
				if !contains(sectionKeys, key) {
					return failf(file, at, "unknown field %q", key)
				}
			}
			section := Section{Title: str(so, "title"), Collapsed: flag(so, "collapsed")}
			sp, _ := so.list("panels")
			for j, p := range sp {
				po, _ := p.(obj)
				panel, err := defs.buildPanel(raw, dash.Variables, po, file, fmt.Sprintf("%s.panels[%d]", at, j))
				if err != nil {
					return err
				}
				section.Panels = append(section.Panels, panel)
			}
			dash.Sections = append(dash.Sections, section)
		}
		defs.Dashboards = append(defs.Dashboards, dash)
	}
	for _, key := range []string{"uid", "title"} {
		seen := map[string]bool{}
		for _, d := range defs.Dashboards {
			v := d.UID
			if key == "title" {
				v = d.Title
			}
			if seen[v] {
				return failf(file, "", "duplicate dashboard %s %q", key, v)
			}
			seen[v] = true
		}
	}
	for _, f := range defs.Factors {
		found := false
		for _, d := range defs.Dashboards {
			if d.UID == f.Dashboard {
				found = true
			}
		}
		if !found {
			return failf(file, "", "factor dashboard %s is not defined", f.Dashboard)
		}
	}
	return nil
}

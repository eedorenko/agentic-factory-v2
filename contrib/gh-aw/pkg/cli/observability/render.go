package observability

import (
	"fmt"
	"strings"
)

// Rendering (spec section 5.4): the internal panel model becomes importable Grafana dashboard
// JSON, schema version 39. Key order is fixed so the output is byte-for-byte reproducible.

const gridWidth = gridWidthDefault

func datasourceRef() obj { return kv("type", "prometheus", "uid", "${ds}") }

func panelDescription(p *Panel) string {
	tag := " [Tier A]"
	if p.Tier == "B" {
		tag = " [Tier B]"
	}
	lines := []string{p.Question + tag}
	if len(p.SLIs) > 0 {
		lines = append(lines, "SLI: "+strings.Join(p.SLIs, ", ")+".")
	}
	if p.Note != "" {
		lines = append(lines, p.Note)
	}
	return strings.Join(lines, "\n")
}

func fieldConfig(p *Panel) obj {
	colorMode := "palette-classic"
	if p.Viz == "stat" && p.HasThresholds {
		colorMode = "thresholds"
	}
	var defaults obj
	if p.HasUnit {
		defaults = append(defaults, field{"unit", p.Unit})
	}
	// Missing is not zero: never map null to 0.
	defaults = append(defaults, field{"noValue", "No data"}, field{"color", kv("mode", colorMode)})
	if p.Min != nil {
		defaults = append(defaults, field{"min", *p.Min})
	}
	if p.Max != nil {
		defaults = append(defaults, field{"max", *p.Max})
	}
	if p.Decimals != nil {
		defaults = append(defaults, field{"decimals", *p.Decimals})
	}
	if p.HasThresholds {
		base := p.ThresholdBase
		if base == "" {
			base = "green"
		}
		defaults = append(defaults, field{"thresholds", kv("mode", "absolute", "steps", stepsToJSON(base, p.Thresholds))})
	}
	if p.Mappings != nil {
		defaults = append(defaults, field{"mappings", p.Mappings})
	}
	if len(p.Links) > 0 {
		links := make([]any, len(p.Links))
		for i, l := range p.Links {
			links[i] = l
		}
		defaults = append(defaults, field{"links", links})
	}
	if p.Viz == "timeseries" {
		fill := 8
		if p.Stack != nil && *p.Stack {
			fill = 20
		}
		custom := kv("drawStyle", "line", "lineWidth", 1, "fillOpacity", fill, "showPoints", "never", "spanNulls", false)
		if p.Stack != nil && *p.Stack {
			custom = append(custom, field{"stacking", kv("mode", "normal", "group", "A")})
		}
		defaults = append(defaults, field{"custom", custom})
	}
	return kv("defaults", defaults, "overrides", []any{})
}

func reduceOptions() obj {
	return kv("calcs", []any{"lastNotNull"}, "fields", "", "values", false)
}

func vizOptions(p *Panel) (obj, error) {
	switch p.Viz {
	case "stat":
		colorMode, graphMode, textMode := "none", "none", "auto"
		if p.HasThresholds {
			colorMode = "background"
		}
		if p.Sparkline {
			graphMode = "area"
		}
		if p.TextMode != "" {
			textMode = p.TextMode
		}
		return kv("reduceOptions", reduceOptions(), "colorMode", colorMode, "graphMode", graphMode, "textMode", textMode, "orientation", "auto"), nil
	case "bargauge":
		return kv("reduceOptions", reduceOptions(), "displayMode", "gradient", "orientation", "horizontal", "showUnfilled", true), nil
	case "piechart":
		return kv("reduceOptions", reduceOptions(), "pieType", "donut",
			"legend", kv("displayMode", "table", "placement", "right", "values", []any{"value"})), nil
	case "heatmap":
		axis := kv("axisPlacement", "left")
		if p.HasUnit {
			axis = append(axis, field{"unit", p.Unit})
		}
		return kv(
			"calculate", false,
			"cellGap", 1,
			"color", kv("mode", "scheme", "scheme", "Spectral", "scale", "exponential", "exponent", 0.5, "steps", 64, "reverse", false),
			"yAxis", axis,
			"legend", kv("show", true),
			"tooltip", kv("show", true, "yHistogram", false),
			"rowsFrame", kv("layout", "auto"),
		), nil
	case "table":
		sortBy := []any{}
		if p.SortBy != nil {
			sortBy = []any{p.SortBy}
		}
		return kv("showHeader", true, "cellHeight", "sm", "sortBy", sortBy), nil
	case "timeseries":
		return kv("legend", kv("displayMode", "list", "placement", "bottom", "showLegend", true), "tooltip", kv("mode", "multi", "sort", "desc")), nil
	}
	return nil, fmt.Errorf("unknown viz: %s", p.Viz)
}

func isInstantByDefault(p *Panel) bool {
	switch p.Viz {
	case "stat", "bargauge", "piechart", "table":
		return !p.Sparkline
	}
	return false
}

func renderPanel(p *Panel, id int, grid obj) (obj, error) {
	instant := isInstantByDefault(p)
	if p.Instant != nil {
		instant = *p.Instant
	}
	targets := make([]any, len(p.Targets))
	for i, t := range p.Targets {
		legend := "__auto"
		if t.Legend != nil {
			legend = *t.Legend
		}
		target := kv("datasource", datasourceRef(), "refId", string(rune('A'+i)), "expr", t.Expr, "legendFormat", legend, "instant", instant, "range", !instant)
		switch p.Viz {
		case "table":
			target = append(target, field{"format", "table"})
		case "heatmap":
			target = append(target, field{"format", "heatmap"})
		}
		targets[i] = target
	}
	options, err := vizOptions(p)
	if err != nil {
		return nil, err
	}
	fc := fieldConfig(p)
	if p.Overrides != nil {
		fc = fc.set("overrides", p.Overrides)
	}
	out := kv(
		"id", id,
		"type", p.Viz,
		"title", p.Title,
		"description", panelDescription(p),
		"datasource", datasourceRef(),
		"gridPos", grid,
		"targets", targets,
		"fieldConfig", fc,
		"options", options,
	)
	if p.Viz == "table" && p.Transformations != nil {
		out = append(out, field{"transformations", p.Transformations})
	}
	return out, nil
}

func gridPos(x, y, w, h float64) obj { return kv("x", x, "y", y, "w", w, "h", h) }

type layout struct {
	nextID int
}

// layoutRow flows panels left to right and wraps at the grid width. A panel with `at: {x, y}` is
// placed explicitly, relative to the section start, which the glance dashboard uses for its
// factor columns.
func (l *layout) layoutRow(panels []*Panel, startY float64) (built []any, nextY float64, err error) {
	y, x, rowHeight, fixedBottom := startY, 0.0, 0.0, 0.0
	for _, p := range panels {
		w, h := 12.0, 8.0
		if p.W != nil {
			w = *p.W
		}
		if p.H != nil {
			h = *p.H
		}
		id := l.nextID
		l.nextID++
		if p.At != nil {
			rendered, err := renderPanel(p, id, gridPos(p.At.X, startY+p.At.Y, w, h))
			if err != nil {
				return nil, 0, err
			}
			built = append(built, rendered)
			fixedBottom = max(fixedBottom, p.At.Y+h)
			continue
		}
		if x+w > gridWidth {
			y += rowHeight
			x, rowHeight = 0, 0
		}
		rendered, err := renderPanel(p, id, gridPos(x, y, w, h))
		if err != nil {
			return nil, 0, err
		}
		built = append(built, rendered)
		x += w
		rowHeight = max(rowHeight, h)
	}
	return built, max(y+rowHeight, startY+fixedBottom), nil
}

func rowPanel(title string, id int, y float64, collapsed bool, children []any) obj {
	nested := []any{}
	if collapsed {
		nested = children
	}
	return kv("id", id, "type", "row", "title", title, "collapsed", collapsed, "gridPos", gridPos(0, y, gridWidth, 1), "panels", nested)
}

func templating(d *Dashboard) obj {
	list := []any{kv(
		"name", "ds", "label", "Data source", "type", "datasource", "query", "prometheus",
		"current", obj{}, "hide", 0, "refresh", 1, "regex", "", "includeAll", false, "multi", false, "options", []any{},
	)}
	for _, v := range queryVariables() {
		if !contains(d.Variables, v.name) {
			continue
		}
		list = append(list, kv(
			"name", v.name, "label", v.label, "type", "query", "datasource", datasourceRef(),
			"definition", v.definition,
			"query", kv("query", v.definition, "refId", "var_"+v.name, "qryType", 1),
			"refresh", 2, "sort", 1, "includeAll", true, "allValue", ".*", "multi", true,
			"current", kv("selected", true, "text", []any{"All"}, "value", []any{"$__all"}),
			"options", []any{}, "regex", "", "hide", 0,
		))
	}
	for _, v := range textboxVariables {
		if !contains(d.Variables, v.name) {
			continue
		}
		list = append(list, kv(
			"name", v.name, "label", v.label, "type", "textbox", "query", v.def,
			"current", kv("text", v.def, "value", v.def),
			"options", []any{kv("selected", true, "text", v.def, "value", v.def)},
			"hide", 0,
		))
	}
	return kv("list", list)
}

// BuildDashboard renders one dashboard. A section without a title is laid out inline; a titled
// one gets a row header and may be collapsed.
func BuildDashboard(d *Dashboard) (obj, error) {
	l := &layout{nextID: 1}
	panels := []any{}
	y := 0.0
	for _, section := range d.Sections {
		if len(section.Panels) == 0 {
			continue
		}
		if section.Title == "" {
			built, next, err := l.layoutRow(section.Panels, y)
			if err != nil {
				return nil, err
			}
			panels = append(panels, built...)
			y = next
			continue
		}
		rowID := l.nextID
		l.nextID++
		children, next, err := l.layoutRow(section.Panels, y+1)
		if err != nil {
			return nil, err
		}
		panels = append(panels, rowPanel(section.Title, rowID, y, section.Collapsed, children))
		y++
		if !section.Collapsed {
			panels = append(panels, children...)
			y = next
		}
	}

	tags := []any{"gh-aw", "otel"}
	for _, t := range d.Tags {
		tags = append(tags, t)
	}
	actions := actionsLink().set("title", "GitHub Actions").set("url", "https://github.com/${gh_repo}/actions")
	actions = append(actions, field{"type", "link"}, field{"icon", "external link"})
	return kv(
		"uid", d.UID,
		"title", d.Title,
		"description", d.Description,
		"tags", tags,
		"schemaVersion", 39,
		"version", 1,
		"editable", true,
		"graphTooltip", 1,
		"timezone", "browser",
		"refresh", "5m",
		"time", kv("from", "now-7d", "to", "now"),
		"templating", templating(d),
		"annotations", kv("list", []any{}),
		"links", []any{
			kv("type", "dashboards", "title", "gh-aw dashboards", "tags", []any{"gh-aw"}, "asDropdown", true, "includeVars", true, "keepTime", true),
			actions,
		},
		"panels", panels,
	), nil
}

// Output is one generated file; Path is relative to the output directory.
type Output struct {
	Path    string
	Content string
}

// Generate renders every dashboard and the alert rule file, in a fixed order.
func (d *Definitions) Generate() ([]Output, error) {
	var outputs []Output
	for _, dash := range d.Dashboards {
		built, err := BuildDashboard(dash)
		if err != nil {
			return nil, fmt.Errorf("dashboard %s: %w", dash.UID, err)
		}
		content, err := marshalIndent(built)
		if err != nil {
			return nil, fmt.Errorf("dashboard %s: %w", dash.UID, err)
		}
		outputs = append(outputs, Output{Path: "dashboards/" + dash.UID + ".json", Content: content})
	}
	alerts, err := d.AlertRules()
	if err != nil {
		return nil, err
	}
	return append(outputs, Output{Path: "alerts/alerts.rules.yml", Content: alerts}), nil
}

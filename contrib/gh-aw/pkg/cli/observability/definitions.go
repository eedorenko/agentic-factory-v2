package observability

import (
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

// Issue is one problem found in a definition file.
type Issue struct {
	File    string `json:"file"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (i Issue) String() string {
	if i.File == "" {
		return i.Message
	}
	if i.Path == "" {
		return i.File + ": " + i.Message
	}
	return i.File + ": " + i.Path + ": " + i.Message
}

// DefinitionError carries every issue found, so `validate` can report them all.
type DefinitionError struct{ Issues []Issue }

func (e *DefinitionError) Error() string {
	if len(e.Issues) == 0 {
		return "invalid definitions"
	}
	return e.Issues[0].String()
}

func failf(file, path, format string, args ...any) error {
	return &DefinitionError{Issues: []Issue{{File: file, Path: path, Message: fmt.Sprintf(format, args...)}}}
}

// Factor is a happiness factor: what the consumers of the fleet expect.
type Factor struct {
	Key, Label, Happy, Dashboard string
}

// Alert is the optional alert rule of an SLI.
type Alert struct {
	Name, Window, For, Severity, Summary, Description string
	MinJobs                                           *float64
	MinJobsWhere                                      string
}

// SLI is a service level indicator with its SLO.
type SLI struct {
	ID, Factor, Title, Definition, Unit, Suffix string
	Decimals                                    *float64
	Dir                                         string // "min": higher is better; "max": lower is better
	SLO                                         float64
	Amber                                       *float64
	Integer, Informational                      bool
	Template                                    string
	Alert                                       *Alert
}

// Expr expands the SLI's query template for a scope.
func (s *SLI) Expr(ctx exprCtx) (string, error) { return expand(s.Template, ctx) }

// Definitions is a loaded, validated definition set.
type Definitions struct {
	Factors    []Factor
	SLIs       []*SLI
	Dashboards []*Dashboard
}

func (d *Definitions) factor(key string) (Factor, bool) {
	for _, f := range d.Factors {
		if f.Key == key {
			return f, true
		}
	}
	return Factor{}, false
}

func (d *Definitions) sli(id string) (*SLI, bool) {
	for _, s := range d.SLIs {
		if s.ID == id {
			return s, true
		}
	}
	return nil, false
}

// Dashboard is a dashboard definition with its panels resolved.
type Dashboard struct {
	UID, Title, Description, Tier string
	Tags                          []string
	Variables                     []string
	Sections                      []Section
}

// Section is a group of panels; the first section of a dashboard has no title and is laid out inline.
type Section struct {
	Title     string
	Collapsed bool
	Panels    []*Panel
}

type target struct {
	Expr   string
	Legend *string
}

type threshold struct {
	Value float64
	Color string
}

type position struct{ X, Y float64 }

// Panel is the internal panel model that render.go turns into Grafana JSON.
type Panel struct {
	Title, Viz, Question, Note, Tier string
	Unit, ThresholdBase, TextMode    string
	HasUnit                          bool
	Decimals, Min, Max               *float64
	Stack, Instant                   *bool
	Sparkline                        bool
	Thresholds                       []threshold
	HasThresholds                    bool
	Mappings, Transformations        []any
	Overrides                        []any
	At                               *position
	W, H                             *float64
	Links                            []obj
	SortBy                           obj
	Targets                          []target
	SLIs                             []string
}

const (
	definitionsFile = "slis.yaml"
	dashboardsFile  = "dashboards.yaml"
	drilldownUID    = "gh-aw-workflow-drilldown"
	glanceUID       = "gh-aw-slo-overview"
)

// Variables are the dashboard variables a definition may list.
var (
	filterVariables  = []string{"workflow", "job", "engine", "model", "result"}
	textboxVariables = []textboxVariable{
		{"slo_window", "SLO window (e.g. 7d)", "7d"},
		{"gh_repo", "GitHub repo (owner/name)", "github/gh-aw"},
		{"price_in", "Price: input (USD / 1M tokens)", "0"},
		{"price_out", "Price: output (USD / 1M tokens)", "0"},
		{"price_cache_read", "Price: cache read (USD / 1M tokens)", "0"},
		{"price_cache_write", "Price: cache write (USD / 1M tokens)", "0"},
	}
)

type textboxVariable struct{ name, label, def string }

type queryVariable struct{ name, label, definition string }

func queryVariables() []queryVariable {
	jobs, _ := metricByKey("jobDuration")
	agent, _ := metricByKey("agentDuration")
	jobRef := metricRef(jobs.base, "")
	jobFiltered := metricRef(jobs.base, fmt.Sprintf(`{%s=~"$workflow"}`, qlabel(labelWorkflow)))
	agentRef := metricRef(agent.base, "")
	return []queryVariable{
		{"workflow", "Workflow", fmt.Sprintf("label_values(%s, %s)", jobRef, qlabel(labelWorkflow))},
		{"job", "Job", fmt.Sprintf("label_values(%s, %s)", jobFiltered, qlabel(labelJob))},
		{"engine", "Engine", fmt.Sprintf("label_values(%s, %s)", jobRef, qlabel(labelEngine))},
		{"model", "Model", fmt.Sprintf("label_values(%s, %s)", agentRef, qlabel(labelModel))},
		{"result", "Job result", fmt.Sprintf("label_values(%s, %s)", jobRef, qlabel(labelResult))},
	}
}

// actionsLink is the link to the GitHub Actions run list of a workflow.
func actionsLink() obj {
	return kv(
		"title", "Open this workflow in GitHub Actions",
		"url", `https://github.com/${gh_repo}/actions?query=workflow:"${__field.labels.gh-aw.workflow.name}"`,
		"targetBlank", true,
	)
}

// LoadDefinitions reads slis.yaml and dashboards.yaml from fsys, validates them against their
// JSON Schemas and the cross-field rules of spec section 4, and resolves every panel. Schema
// problems of both files are reported together; the cross-field rules report the first problem.
func LoadDefinitions(fsys fs.FS) (*Definitions, error) {
	docs, err := readDocuments(fsys)
	if err != nil {
		return nil, err
	}
	return loadDocuments(docs)
}

// loadDocuments validates two parsed documents and resolves them into definitions.
func loadDocuments(docs map[string]any) (*Definitions, error) {
	if issues := schemaIssues(docs); len(issues) > 0 {
		return nil, &DefinitionError{Issues: issues}
	}
	defs := &Definitions{}
	if err := decodeSLIs(docs[definitionsFile].(obj), defs); err != nil {
		return nil, err
	}
	if err := decodeDashboards(docs[dashboardsFile].(obj), defs); err != nil {
		return nil, err
	}
	return defs, nil
}

// readDocuments reads and parses both files. Problems with either file are all reported.
func readDocuments(fsys fs.FS) (map[string]any, error) {
	docs := map[string]any{}
	var issues []Issue
	for _, name := range []string{definitionsFile, dashboardsFile} {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			reason := err.Error()
			var pathErr *fs.PathError
			if errors.As(err, &pathErr) {
				reason = pathErr.Err.Error()
			}
			issues = append(issues, Issue{File: name, Message: "cannot read: " + reason})
			continue
		}
		doc, err := parseYAML(data)
		if err != nil {
			issues = append(issues, Issue{File: name, Message: err.Error()})
			continue
		}
		if _, ok := doc.(obj); !ok {
			issues = append(issues, Issue{File: name, Message: "expected a mapping at the top level"})
			continue
		}
		docs[name] = doc
	}
	if len(issues) > 0 {
		return nil, &DefinitionError{Issues: issues}
	}
	return docs, nil
}

// ---------------------------------------------------------------- SLIs

func str(o obj, key string) string {
	s, _ := o.str(key)
	return s
}

func optNum(o obj, key string) *float64 {
	if v, ok := o.get(key); ok {
		if f, ok := v.(float64); ok {
			return &f
		}
	}
	return nil
}

func flag(o obj, key string) bool {
	v, _ := o.get(key)
	b, _ := v.(bool)
	return b
}

func strList(o obj, key string) []string {
	items, _ := o.list(key)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func decodeSLIs(doc obj, defs *Definitions) error {
	file := definitionsFile
	factors, _ := doc.mapping("factors")
	for _, f := range factors {
		fo, _ := f.Value.(obj)
		defs.Factors = append(defs.Factors, Factor{Key: f.Key, Label: str(fo, "label"), Happy: str(fo, "happy"), Dashboard: str(fo, "dashboard")})
	}
	items, _ := doc.list("slis")
	alertNames := map[string]bool{}
	for i, item := range items {
		raw, _ := item.(obj)
		id := str(raw, "id")
		where := fmt.Sprintf("slis[%d] (%s)", i, id)
		if defs.hasSLI(id) {
			return failf(file, "", "duplicate SLI id %s", id)
		}
		sli := &SLI{
			ID: id, Factor: str(raw, "factor"), Title: str(raw, "title"), Definition: str(raw, "definition"),
			Unit: str(raw, "unit"), Suffix: str(raw, "suffix"), Decimals: optNum(raw, "decimals"),
			Dir: str(raw, "dir"), Amber: optNum(raw, "amber"),
			Integer: flag(raw, "integer"), Informational: flag(raw, "informational"),
			Template: strings.TrimSpace(str(raw, "expr")),
		}
		if slo := optNum(raw, "slo"); slo != nil {
			sli.SLO = *slo
		}
		if _, ok := defs.factor(sli.Factor); !ok {
			return failf(file, where, "unknown factor %q", sli.Factor)
		}
		if !sli.Informational && sli.Amber != nil {
			beyond := *sli.Amber < sli.SLO
			if sli.Dir == "max" {
				beyond = *sli.Amber > sli.SLO
			}
			if !beyond {
				return failf(file, where, "amber must lie beyond the SLO (lower for dir min, higher for dir max)")
			}
		}
		if a, ok := raw.mapping("alert"); ok {
			alert := &Alert{
				Name: str(a, "name"), Window: str(a, "window"), For: str(a, "for"), Severity: str(a, "severity"),
				Summary: str(a, "summary"), Description: str(a, "description"), MinJobs: optNum(a, "min_jobs"), MinJobsWhere: str(a, "min_jobs_where"),
			}
			if alertNames[alert.Name] {
				return failf(file, "", "duplicate alert name %s", alert.Name)
			}
			alertNames[alert.Name] = true
			sli.Alert = alert
		}
		// Expanding at both scopes surfaces template typos at load time (OBS-005).
		for _, ctx := range []exprCtx{{}, {filters: []string{"workflow"}, by: labelWorkflow}} {
			if _, err := sli.Expr(ctx); err != nil {
				return failf(file, sli.ID+" expr", "%s", err.Error())
			}
		}
		defs.SLIs = append(defs.SLIs, sli)
	}
	return nil
}

func (d *Definitions) hasSLI(id string) bool {
	_, ok := d.sli(id)
	return ok
}

// ---------------------------------------------------------------- presentation helpers

func pct(v float64) string {
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(v*100, 'f', 2, 64), 64)
	return jsNumber(rounded) + "%"
}

func (s *SLI) format(v float64) string {
	switch s.Unit {
	case "percentunit":
		return pct(v)
	case "s":
		return jsNumber(v/60) + " min"
	}
	return jsNumber(v) + s.Suffix
}

func (s *SLI) op() string {
	if s.Dir == "min" {
		return "≥"
	}
	return "≤"
}

// sloText is the sentence that states the SLO, used in questions and alert descriptions.
func (s *SLI) sloText() string {
	if s.Informational {
		return "No SLO (informational)."
	}
	amber := ""
	if s.Amber != nil {
		amber = fmt.Sprintf(" (amber %s %s)", s.op(), s.format(*s.Amber))
	}
	return fmt.Sprintf("SLO: %s %s%s.", s.op(), s.format(s.SLO), amber)
}

// grafanaUnit is the Grafana unit of a value; the suffix makes `none` print as, say, "1.2×".
func (s *SLI) grafanaUnit() string {
	if s.Suffix != "" {
		return "suffix:" + s.Suffix
	}
	return s.Unit
}

// label is the legend shown under a stat value: the SLI name plus its SLO.
func (s *SLI) label() string {
	return fmt.Sprintf("%s (SLO %s %s)", s.Title, s.op(), s.format(s.SLO))
}

// above is the smallest step above a ceiling, so a value exactly at the SLO still counts as met.
func (s *SLI) above(v float64) float64 {
	if s.Integer {
		return v + 1
	}
	a := v
	if a < 0 {
		a = -a
	}
	return v + max(a*1e-9, 1e-9)
}

// thresholdSteps are the Grafana threshold steps: the base colour and (value, colour) pairs.
// It returns false for informational SLIs.
func (s *SLI) thresholdSteps() (base string, steps []threshold, ok bool) {
	if s.Informational {
		return "", nil, false
	}
	if s.Dir == "min" {
		if s.Amber != nil {
			steps = append(steps, threshold{*s.Amber, "orange"})
		}
		return "red", append(steps, threshold{s.SLO, "green"}), true
	}
	if s.Amber == nil {
		return "green", []threshold{{s.above(s.SLO), "red"}}, true
	}
	return "green", []threshold{{s.above(s.SLO), "orange"}, {s.above(*s.Amber), "red"}}, true
}

// ---------------------------------------------------------------- alert rules

// AlertRules renders the Prometheus rule file: one rule per SLI alert.
func (d *Definitions) AlertRules() (string, error) {
	var rules []string
	for _, s := range d.SLIs {
		if s.Alert == nil {
			continue
		}
		a := s.Alert
		guard := ""
		if a.MinJobs != nil {
			where := ""
			if a.MinJobsWhere != "" {
				where = " " + a.MinJobsWhere
			}
			jobs, err := expand(fmt.Sprintf("{{jobs%s window=%s}}", where, a.Window), exprCtx{})
			if err != nil {
				return "", fmt.Errorf("%s alert guard: %w", s.ID, err)
			}
			guard = fmt.Sprintf(" and on() (%s >= %s)", jobs, jsNumber(*a.MinJobs))
		}
		cmp := ">"
		if s.Dir == "min" {
			cmp = "<"
		}
		ctx := exprCtx{window: a.Window}
		fleet, err := s.Expr(ctx)
		if err != nil {
			return "", fmt.Errorf("%s alert: %w", s.ID, err)
		}
		expr := fmt.Sprintf("(%s) %s %s%s", fleet, cmp, jsNumber(s.SLO), guard)
		var summary, description strings.Builder
		writeJSONString(&summary, a.Summary)
		writeJSONString(&description, a.Description+" "+s.sloText())
		rules = append(rules, strings.Join([]string{
			"      - alert: " + a.Name,
			"        expr: |",
			"          " + expr,
			"        for: " + a.For,
			"        labels:",
			"          severity: " + a.Severity,
			"          sli: " + s.ID,
			"        annotations:",
			"          summary: " + summary.String(),
			"          description: " + description.String(),
		}, "\n"))
	}
	return strings.Join([]string{
		"# GENERATED by `gh aw observability dashboards build` from slis.yaml; do not edit by hand.",
		"# One rule per breached SLO. Thresholds come from the SLI table. Tier A metrics only.",
		"groups:",
		"  - name: gh-aw-slo",
		"    rules:",
		strings.Join(rules, "\n\n"),
		"",
	}, "\n"), nil
}

package observability

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

// DefaultExtractOutput is the default of `extract --output`.
const DefaultExtractOutput = "./observability/grafana/definitions"

// ExtractOptions are the flags of `extract`.
type ExtractOptions struct {
	From        string
	Definitions string
	Output      string
	Force       bool
}

const extractHeader = `# Dashboard structure extracted from Grafana dashboard JSON by ` + "`gh aw observability dashboards extract`" + `.
# Panels carry their PromQL as written (literal ` + "`expr`" + `); SLI derivation and {{template}} calls are not recovered.
# Structure: schemas/dashboards.schema.json. Dashboards that were not extracted are copied from the base definitions.

`

// Extract is the reverse of Build for dashboards: it reads Grafana dashboard JSON and writes
// slis.yaml and dashboards.yaml. slis.yaml is copied from the base definitions (the SLI queries
// cannot be recovered from expanded PromQL); dashboards.yaml takes the extracted dashboards in
// place of the base dashboards with the same uid.
func Extract(c IO, o ExtractOptions) (int, error) {
	if o.From == "" {
		return ExitUsage, usagef("--from is required")
	}
	outDisplay := orDefault(o.Output, DefaultExtractOutput)
	outDir := resolve(c.Env, outDisplay)
	if !o.Force {
		var existing []string
		for _, name := range definitionFiles {
			if _, err := os.Stat(filepath.Join(outDir, name)); err == nil {
				existing = append(existing, filepath.Join(outDisplay, name))
			}
		}
		if len(existing) > 0 {
			c.errf("refusing to overwrite %s; pass --force to replace", strings.Join(existing, ", "))
			return ExitFailure, nil
		}
	}

	fsys, err := DefinitionsFS(o.Definitions, c.Env)
	if err != nil {
		return ExitFailure, err
	}
	base, err := LoadDefinitions(fsys)
	if err != nil {
		reportError(c, err)
		return ExitFailure, nil
	}
	docs, err := readDocuments(fsys)
	if err != nil {
		reportError(c, err)
		return ExitFailure, nil
	}
	slisSource, err := fs.ReadFile(fsys, definitionsFile)
	if err != nil {
		c.errf("extract failed: %s", err)
		return ExitFailure, nil
	}
	sources, err := readDashboardSources(c, o.From)
	if err != nil {
		reportError(c, err)
		return ExitFailure, nil
	}

	x := &extractor{defs: base, warnf: func(format string, args ...any) { c.errf("warning: "+format, args...) }}
	var extracted []extractedDashboard
	seen := map[string]string{}
	for _, src := range sources {
		dash, err := x.dashboard(src.doc, src.where)
		if err != nil {
			reportError(c, err)
			return ExitFailure, nil
		}
		uid := str(dash, "uid")
		if first, dup := seen[uid]; dup {
			c.errf("%s: dashboard uid %s is already used by %s", src.where, uid, first)
			return ExitFailure, nil
		}
		seen[uid] = src.where
		extracted = append(extracted, extractedDashboard{uid: uid, yaml: dash, original: src.doc})
	}

	baseItems, _ := docs[dashboardsFile].(obj).list("dashboards")
	replacement := map[string]obj{}
	for _, e := range extracted {
		replacement[e.uid] = e.yaml
	}
	merged := make([]any, 0, len(baseItems)+len(extracted))
	used := map[string]bool{}
	for _, item := range baseItems {
		bo, _ := item.(obj)
		if rep, ok := replacement[str(bo, "uid")]; ok {
			merged = append(merged, rep)
			used[str(bo, "uid")] = true
			continue
		}
		merged = append(merged, item)
	}
	for _, e := range extracted {
		if !used[e.uid] {
			merged = append(merged, e.yaml)
		}
	}
	text := extractHeader + marshalYAML(kv("dashboards", merged))

	// Validate what would be written before writing anything (OBS-035 applies to extract too).
	parsed, err := parseYAML([]byte(text))
	if err != nil {
		c.errf("extract failed: %s", err)
		return ExitFailure, nil
	}
	defs, err := loadDocuments(map[string]any{definitionsFile: docs[definitionsFile], dashboardsFile: parsed})
	if err != nil {
		c.errf("the extracted definitions are not valid; nothing was written:")
		reportError(c, err)
		return ExitFailure, nil
	}
	for _, e := range extracted {
		for _, d := range defs.Dashboards {
			if d.UID != e.uid {
				continue
			}
			rebuilt, err := BuildDashboard(d)
			if err != nil {
				c.errf("extract failed: dashboard %s: %s", e.uid, err)
				return ExitFailure, nil
			}
			x.reportLoss(e.uid, e.original, rebuilt)
		}
	}

	if err := os.MkdirAll(outDir, constants.DirPermPublic); err != nil {
		c.errf("extract failed: %s", err)
		return ExitFailure, nil
	}
	for _, f := range []struct {
		name string
		data []byte
	}{{definitionsFile, slisSource}, {dashboardsFile, []byte(text)}} {
		if err := os.WriteFile(filepath.Join(outDir, f.name), f.data, constants.FilePermPublic); err != nil {
			c.errf("extract failed: %s", err)
			return ExitFailure, nil
		}
		c.outf("wrote %s", filepath.Join(outDisplay, f.name))
	}
	return ExitOK, nil
}

type extractedDashboard struct {
	uid      string
	yaml     obj
	original obj
}

type dashboardSource struct {
	where string
	doc   obj
}

// readDashboardSources reads one dashboard JSON file, or every *.json file of a directory (the
// dashboards/ subdirectory when there is one, as `build` writes them).
func readDashboardSources(c IO, from string) ([]dashboardSource, error) {
	path := resolve(c.Env, from)
	info, err := os.Stat(path)
	if err != nil {
		return nil, &DefinitionError{Issues: []Issue{{Message: from + ": " + err.Error()}}}
	}
	files := []string{path}
	if info.IsDir() {
		dir := path
		if sub, err := os.Stat(filepath.Join(path, "dashboards")); err == nil && sub.IsDir() {
			dir = filepath.Join(path, "dashboards")
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, &DefinitionError{Issues: []Issue{{Message: from + ": " + err.Error()}}}
		}
		files = nil
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
				files = append(files, filepath.Join(dir, e.Name()))
			}
		}
		sort.Strings(files)
		if len(files) == 0 {
			return nil, &DefinitionError{Issues: []Issue{{Message: from + ": no dashboard JSON files found"}}}
		}
	}
	var out []dashboardSource
	for _, file := range files {
		where := filepath.Base(file)
		fi, err := os.Stat(file)
		if err != nil {
			return nil, &DefinitionError{Issues: []Issue{{Message: where + ": " + err.Error()}}}
		}
		if fi.Size() > maxDashboardBytes {
			return nil, &DefinitionError{Issues: []Issue{{Message: fmt.Sprintf("%s: file is larger than %d bytes", where, maxDashboardBytes)}}}
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, &DefinitionError{Issues: []Issue{{Message: where + ": " + err.Error()}}}
		}
		v, err := parseJSONOrdered(data)
		if err != nil {
			return nil, &DefinitionError{Issues: []Issue{{Message: where + ": invalid JSON: " + err.Error()}}}
		}
		doc, ok := v.(obj)
		if !ok {
			return nil, &DefinitionError{Issues: []Issue{{Message: where + ": expected a dashboard object"}}}
		}
		out = append(out, dashboardSource{where: where, doc: doc})
	}
	return out, nil
}

// ---------------------------------------------------------------- dashboard JSON to definition

type extractor struct {
	defs  *Definitions // the factors and SLIs of the base definitions
	warnf func(format string, args ...any)
}

type extractedPanel struct {
	head, tail obj
	x, y, w, h float64
}

type extractedSection struct {
	title     string
	collapsed bool
	startY    float64
	panels    []obj
}

func numOf(o obj, key string) float64 {
	v, _ := o.get(key)
	f, _ := v.(float64)
	return f
}

func anyStrings(items []string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}

func sameJSON(a, b any) bool {
	left, err1 := marshalIndent(a)
	right, err2 := marshalIndent(b)
	return err1 == nil && err2 == nil && left == right
}

// dashboard converts one Grafana dashboard to its dashboards.yaml entry.
func (x *extractor) dashboard(src obj, where string) (obj, error) {
	uid := str(src, "uid")
	if uid == "" {
		return nil, failf(where, "", "the dashboard has no uid")
	}
	title := str(src, "title")
	if title == "" {
		title = uid
		x.warnf("dashboard %s: no title; using the uid", uid)
	}
	description := str(src, "description")
	if description == "" {
		description = title
		x.warnf("dashboard %s: no description; using the title", uid)
	}
	tags := strList(src, "tags")
	if len(tags) >= 2 && tags[0] == "gh-aw" && tags[1] == "otel" {
		tags = tags[2:] // build adds these two itself
	}

	sections := []extractedSection{{}}
	items, _ := src.list("panels")
	for _, item := range items {
		p, _ := item.(obj)
		if str(p, "type") != "row" {
			last := &sections[len(sections)-1]
			last.panels = append(last.panels, p)
			continue
		}
		sec := extractedSection{title: str(p, "title"), collapsed: flag(p, "collapsed"), startY: numOf(mappingOf(p, "gridPos"), "y") + 1}
		if sec.title == "" {
			sec.title = "Untitled row"
		}
		if sec.collapsed {
			children, _ := p.list("panels")
			for _, child := range children {
				co, _ := child.(obj)
				sec.panels = append(sec.panels, co)
			}
		}
		sections = append(sections, sec)
	}

	out := kv("uid", uid, "title", title, "description", description, "tier", x.tier(uid, tags))
	if len(tags) > 0 {
		out = append(out, field{"tags", anyStrings(tags)})
	}
	out = append(out, field{"variables", anyStrings(x.variables(src, uid))})
	first := x.sectionPanels(sections[0], uid)
	if len(first) == 0 {
		return nil, failf(where, "", "dashboard %s has no panel before its first row; the definition format needs at least one", uid)
	}
	out = append(out, field{"panels", first})
	var rest []any
	for _, sec := range sections[1:] {
		panels := x.sectionPanels(sec, uid)
		if len(panels) == 0 {
			x.warnf("dashboard %s: row %q has no usable panels and was dropped", uid, sec.title)
			continue
		}
		s := kv("title", sec.title)
		if sec.collapsed {
			s = append(s, field{"collapsed", true})
		}
		rest = append(rest, append(s, field{"panels", panels}))
	}
	if len(rest) > 0 {
		out = append(out, field{"sections", rest})
	}
	return out, nil
}

func mappingOf(o obj, key string) obj {
	m, _ := o.mapping(key)
	return m
}

// tier guesses the dashboard tier, which Grafana JSON does not carry: a tier word among the tags,
// else the glance and drilldown dashboards by uid; every other dashboard is a scan dashboard.
func (x *extractor) tier(uid string, tags []string) string {
	for _, t := range tags {
		if contains(dashboardTier, t) {
			return t
		}
	}
	switch uid {
	case glanceUID:
		return "glance"
	case drilldownUID:
		return "commit"
	}
	return "scan"
}

// variables lists the dashboard variables build can produce, in the order the JSON has them.
func (x *extractor) variables(src obj, uid string) []string {
	known := knownVariables()
	vars := []string{}
	list, _ := mappingOf(src, "templating").list("list")
	for _, item := range list {
		v, _ := item.(obj)
		name := str(v, "name")
		switch {
		case name == "ds" || name == "":
		case contains(known, name):
			if !contains(vars, name) {
				vars = append(vars, name)
			}
		default:
			x.warnf("dashboard %s: variable %q is not supported and was dropped", uid, name)
		}
	}
	return vars
}

// sectionPanels converts the panels of one section. Panels that follow build's own left-to-right
// flow carry no position; if any panel breaks the flow, every panel of the section gets an `at`.
func (x *extractor) sectionPanels(sec extractedSection, uid string) []any {
	var panels []extractedPanel
	for _, raw := range sec.panels {
		if p, ok := x.panel(raw, uid); ok {
			panels = append(panels, p)
		}
	}
	flow := true
	cx, cy, rowH := 0.0, sec.startY, 0.0
	for _, p := range panels {
		if cx+p.w > gridWidth {
			cy += rowH
			cx, rowH = 0, 0
		}
		if p.x != cx || p.y != cy {
			flow = false
			break
		}
		cx += p.w
		rowH = max(rowH, p.h)
	}
	out := make([]any, 0, len(panels))
	for _, p := range panels {
		item := append(obj{}, p.head...)
		if !flow {
			item = append(item, field{"at", kv("x", p.x, "y", p.y-sec.startY)})
		}
		if p.w != 12 {
			item = append(item, field{"w", p.w})
		}
		if p.h != 8 {
			item = append(item, field{"h", p.h})
		}
		out = append(out, append(item, p.tail...))
	}
	return out
}

var (
	tierTag = regexp.MustCompile(` \[Tier ([AB])\](?:\n|$)`)
	sliLine = regexp.MustCompile(`^SLI: ([A-Z][0-9]+(?:, [A-Z][0-9]+)*)\.$`)
)

// parseDescription splits a panel description written by build back into its parts:
// "<question> [Tier X]", an optional "SLI: A1, A2." line and the note.
func parseDescription(desc string) (question, tier, note string, slis []string) {
	loc := tierTag.FindStringSubmatchIndex(desc)
	if loc == nil {
		return desc, "A", "", nil
	}
	question, tier = desc[:loc[0]], desc[loc[2]:loc[3]]
	rest := desc[loc[1]:]
	if rest == "" {
		return question, tier, "", nil
	}
	lines := strings.SplitN(rest, "\n", 2)
	if m := sliLine.FindStringSubmatch(lines[0]); m != nil {
		slis = strings.Split(m[1], ", ")
		rest = ""
		if len(lines) == 2 {
			rest = lines[1]
		}
	}
	return question, tier, rest, slis
}

// panel converts one Grafana panel; it reports false for a panel the format cannot express.
func (x *extractor) panel(p obj, uid string) (extractedPanel, bool) {
	viz := str(p, "type")
	title := str(p, "title")
	label := fmt.Sprintf("dashboard %s panel %q", uid, title)
	if !contains(panelVizes, viz) {
		x.warnf("%s: panel type %q is not supported and the panel was skipped", label, viz)
		return extractedPanel{}, false
	}
	var targets []any
	items, _ := p.list("targets")
	for _, item := range items {
		t, _ := item.(obj)
		expr := str(t, "expr")
		if expr == "" {
			continue
		}
		target := kv("expr", expr)
		if legend, ok := t.str("legendFormat"); ok && legend != "__auto" {
			target = append(target, field{"legend", legend})
		}
		targets = append(targets, target)
	}
	if len(targets) == 0 {
		x.warnf("%s: no queries; the panel was skipped", label)
		return extractedPanel{}, false
	}
	if title == "" {
		title = "Untitled " + viz
	}
	desc := str(p, "description")
	question, tier, note, slis := parseDescription(desc)
	if question == "" {
		question = title
		if desc == "" {
			x.warnf("%s: no description; using the title as its question", label)
		}
	}
	var known []string
	for _, id := range slis {
		if x.defs.hasSLI(id) {
			known = append(known, id)
		} else {
			x.warnf("%s: SLI %s is not in slis.yaml and was dropped from the panel", label, id)
		}
	}

	head := kv("title", title, "question", question, "viz", viz)
	if len(known) > 0 {
		head = append(head, field{"slis", anyStrings(known)})
	}
	tail := obj{field{"targets", targets}}
	tail = x.fieldTail(tail, p, viz, label)
	if note != "" {
		tail = append(tail, field{"note", note})
	}
	if tier == "B" {
		tail = append(tail, field{"tier", "B"})
	}

	gp := mappingOf(p, "gridPos")
	w, h := numOf(gp, "w"), numOf(gp, "h")
	if w <= 0 {
		w = 12
	}
	if h <= 0 {
		h = 8
	}
	return extractedPanel{head: head, tail: tail, x: numOf(gp, "x"), y: numOf(gp, "y"), w: w, h: h}, true
}

// fieldTail appends the presentation fields of a panel that build can set.
func (x *extractor) fieldTail(tail obj, p obj, viz, label string) obj {
	defaults := mappingOf(mappingOf(p, "fieldConfig"), "defaults")
	options := mappingOf(p, "options")

	if l, ok := defaults.list("links"); ok && len(l) > 0 {
		if name := x.linkName(l); name != "" {
			tail = append(tail, field{"link", name})
		} else {
			x.warnf("%s: its links are not a factor scan link or the Actions link and were dropped", label)
		}
	}
	if unit, ok := defaults.str("unit"); ok {
		tail = append(tail, field{"unit", unit})
	}
	for _, key := range []string{"decimals", "min", "max"} {
		if v := optNum(defaults, key); v != nil {
			tail = append(tail, field{key, *v})
		}
	}
	if viz == "timeseries" {
		if st, ok := mappingOf(defaults, "custom").mapping("stacking"); ok && str(st, "mode") != "" && str(st, "mode") != "none" {
			tail = append(tail, field{"stack", true})
		}
	}
	if th, ok := defaults.mapping("thresholds"); ok {
		steps, _ := th.list("steps")
		var pairs []any
		for i, s := range steps {
			so, _ := s.(obj)
			if v, ok := so.get("value"); i > 0 && ok {
				if f, isNum := v.(float64); isNum {
					pairs = append(pairs, []any{f, str(so, "color")})
				}
			}
		}
		if len(pairs) > 0 {
			tail = append(tail, field{"thresholds", pairs})
			if first, _ := steps[0].(obj); str(first, "color") != "" && str(first, "color") != "green" {
				tail = append(tail, field{"threshold_base", str(first, "color")})
			}
		}
	}
	if viz == "stat" {
		if mode := str(options, "textMode"); mode != "" && mode != "auto" {
			tail = append(tail, field{"text_mode", mode})
		}
	}
	if l, ok := defaults.list("mappings"); ok && len(l) > 0 {
		tail = append(tail, field{"mappings", l})
	}
	if viz == "table" {
		if l, ok := p.list("transformations"); ok && len(l) > 0 {
			tail = append(tail, field{"transformations", l})
		}
	}
	if l, ok := mappingOf(p, "fieldConfig").list("overrides"); ok && len(l) > 0 {
		tail = append(tail, field{"overrides", l})
	}
	items, _ := p.list("targets")
	if len(items) > 0 {
		t, _ := items[0].(obj)
		if instant, ok := t.get("instant"); ok {
			if b, isBool := instant.(bool); isBool && b != isInstantByDefault(&Panel{Viz: viz}) {
				tail = append(tail, field{"instant", b})
			}
		}
	}
	if viz == "table" {
		sortBy, _ := options.list("sortBy")
		if len(sortBy) > 0 {
			so, _ := sortBy[0].(obj)
			if by := str(so, "displayName"); by != "" {
				tail = append(tail, field{"sort", kv("by", by, "desc", flag(so, "desc"))})
			}
		}
	}
	return tail
}

// linkName maps a panel link back to the `link` shorthand: `actions` or a factor key.
func (x *extractor) linkName(links []any) string {
	if len(links) != 1 {
		return ""
	}
	link, ok := links[0].(obj)
	if !ok {
		return ""
	}
	if sameJSON(link, actionsLink()) {
		return "actions"
	}
	for _, f := range x.defs.Factors {
		if sameJSON(link, x.defs.scanLink(f.Key)) {
			return f.Key
		}
	}
	return ""
}

// reportLoss warns when building the extracted definition does not give the dashboard back.
// Panel ids are renumbered by build, so they are not compared.
func (x *extractor) reportLoss(uid string, original, rebuilt obj) {
	before, _ := original.list("panels")
	after, _ := rebuilt.list("panels")
	var diff []string
	if len(before) != len(after) {
		diff = append(diff, fmt.Sprintf("panel count (%d became %d)", len(before), len(after)))
	} else {
		for i := range before {
			a, _ := before[i].(obj)
			b, _ := after[i].(obj)
			if !sameJSON(withoutIDs(a), withoutIDs(b)) {
				diff = append(diff, fmt.Sprintf("%q", str(a, "title")))
			}
		}
	}
	if !sameJSON(withoutKey(original, "panels"), withoutKey(rebuilt, "panels")) {
		diff = append(diff, "dashboard settings (variables, time range, refresh, links)")
	}
	if len(diff) > 0 {
		x.warnf("dashboard %s is not reproduced exactly by build; differs in: %s", uid, strings.Join(diff, ", "))
	}
}

func withoutKey(o obj, key string) obj {
	out := make(obj, 0, len(o))
	for _, f := range o {
		if f.Key != key {
			out = append(out, f)
		}
	}
	return out
}

// withoutIDs drops the id of a panel and of the panels nested in a row.
func withoutIDs(o obj) obj {
	out := make(obj, 0, len(o))
	for _, f := range o {
		switch {
		case f.Key == "id":
		case f.Key == "panels":
			nested, _ := f.Value.([]any)
			stripped := make([]any, len(nested))
			for i, n := range nested {
				if no, ok := n.(obj); ok {
					stripped[i] = withoutIDs(no)
				} else {
					stripped[i] = n
				}
			}
			out = append(out, field{Key: "panels", Value: stripped})
		default:
			out = append(out, f)
		}
	}
	return out
}

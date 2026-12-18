package observability

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// PromQL template expander for the `expr` fields in definitions/*.yaml (spec section 5.2).
//
// A template is PromQL text with `{{function arg ...}}` calls. Calls nest; arguments are
// whitespace-separated and are one of:
//
//	key=value, key!=value, key=~value, key!~value   a label matcher or an option
//	{{...}}                                          a nested call
//	"..."                                            a PromQL fragment (nested calls expand)
//	bare                                             a positional word (metric key, number, id)
//
// The reference of every function is in observability/grafana/definitions/README.md.

type metricDef struct {
	key    string
	base   string
	kind   string // "histogram" or "counter"
	tier   string // "A" is emitted by gh-aw today, "B" is defined in the OTEL spec but not emitted yet
	filter string // built-in label matcher, for example a token type
}

// metricDefs is the one name map: OTLP names as emitted by gh-aw (dots preserved, no unit
// suffixes, no _total). Dashboards use native histogram functions and {__name__="..."} selectors
// so the same build works with Azure Monitor Workspace and Prometheus 3.x (UTF-8 metrics).
// The order is the order of the Appendix A.1 listing.
var metricDefs = []metricDef{
	{"jobDuration", "gh_aw.job.duration", "histogram", "A", ""},
	{"jobErrors", "gh_aw.job.errors", "counter", "A", ""},
	{"agentTurns", "gh_aw.agent.turns", "histogram", "A", ""},
	{"agentDuration", "gen_ai.invoke_agent.duration", "histogram", "A", ""},
	{"toolCalls", "gh_aw.tool_calls", "counter", "A", ""},
	{"outputItems", "gh_aw.workflow.output.items", "counter", "A", ""},
	{"tokensInput", "gen_ai.client.token.usage", "counter", "A", `"gen_ai.token.type"="input"`},
	{"tokensOutput", "gen_ai.client.token.usage", "counter", "A", `"gen_ai.token.type"="output"`},
	{"tokensCacheRead", "gen_ai.client.token.usage", "counter", "A", `"gen_ai.token.type"="input_cache_read"`},
	{"tokensCacheWrite", "gen_ai.client.token.usage", "counter", "A", `"gen_ai.token.type"="input_cache_write"`},
	{"creditsLimitExceeded", "gh_aw.ai.credits.limit_exceeded", "counter", "A", ""},
	{"creditsRateLimit", "gh_aw.ai.credits.rate_limit_errors", "counter", "A", ""},
	{"otlpFailures", "gh_aw.otlp.export.failures", "counter", "A", ""},
	{"creditsUsage", "gh_aw.ai.credits.usage", "counter", "B", ""},
}

func metricByKey(key string) (metricDef, bool) {
	for _, m := range metricDefs {
		if m.key == key {
			return m, true
		}
	}
	return metricDef{}, false
}

// aliasNames exist only as aliases or compat series; summing them double-counts.
var aliasNames = []string{
	"gh_aw.run.duration",
	"gh_aw.safe_outputs",
	"gh_aw.tokens.input",
	"gh_aw.tokens.output",
	"gh_aw.tokens.cache_read",
	"gh_aw.tokens.cache_write",
}

const (
	labelWorkflow   = "gh-aw.workflow.name"
	labelJob        = "gh-aw.job.name"
	labelEngine     = "gh-aw.engine.id"
	labelModel      = "gen_ai.request.model"
	labelResult     = "cicd.pipeline.task.run.result"
	labelToolStatus = "gh-aw.tool.status"
	labelOutputType = "gh-aw.safe_output.type"
	labelErrorType  = "error.type"
	labelTokenType  = "gen_ai.token.type"
	labelLe         = "le"
)

// simpleIdentRe matches label names that are valid PromQL identifiers without quoting.
var simpleIdentRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// qlabel quotes a label name for PromQL when it contains dots, hyphens, or other non-identifier chars.
func qlabel(name string) string {
	if simpleIdentRe.MatchString(name) {
		return name
	}
	return `"` + name + `"`
}

// metricRef builds a PromQL metric reference. For OTLP names with dots it uses {__name__="...", sel};
// for simple names it uses name{sel}. sel must start with "{" or be empty.
func metricRef(name, sel string) string {
	if simpleIdentRe.MatchString(name) {
		return name + sel
	}
	if sel == "" {
		return `{__name__="` + name + `"}`
	}
	return `{__name__="` + name + `",` + sel[1:]
}

// labelAliases are the short names usable as matcher keys and in `by=`, in documentation order.
var labelAliases = []struct{ short, label string }{
	{"workflow", labelWorkflow},
	{"job", labelJob},
	{"engine", labelEngine},
	{"model", labelModel},
	{"result", labelResult},
	{"tool_status", labelToolStatus},
	{"output_type", labelOutputType},
	{"error_type", labelErrorType},
	{"token_type", labelTokenType},
	{"le", labelLe},
}

// metricSeries is one Prometheus series name a query may legitimately reference.
type metricSeries struct {
	name string
	tier string
}

// allMetricSeries lists every series name the dashboards may reference. With OTLP naming and
// native histograms there is one name per metric (no _bucket/_count/_sum expansion).
// Names shared by several keys (the token counter) appear once.
func allMetricSeries() []metricSeries {
	var out []metricSeries
	seen := map[string]bool{}
	for _, m := range metricDefs {
		if !seen[m.base] {
			seen[m.base] = true
			out = append(out, metricSeries{m.base, m.tier})
		}
	}
	return out
}

const (
	rateInterval  = "$__rate_interval"
	defaultWindow = "$slo_window"
)

// templateError reports a problem in a template; the message names it.
type templateError struct{ msg string }

func (e *templateError) Error() string { return e.msg }

func terrf(format string, args ...any) error {
	return &templateError{msg: fmt.Sprintf(format, args...)}
}

// exprCtx is supplied by the caller, not the template.
type exprCtx struct {
	filters []string // variable names whose `label=~"$variable"` matcher is added to every series; none at fleet level
	by      string   // label list to group by; "" is one fleet-wide value
	window  string   // window for functions that do not name one; "" means the $slo_window variable
}

var tokenTypes = []struct{ name, key string }{
	{"input", "tokensInput"},
	{"output", "tokensOutput"},
	{"cache_read", "tokensCacheRead"},
	{"cache_write", "tokensCacheWrite"},
}

func labelFor(name string) (string, error) {
	known := make([]string, len(labelAliases))
	for i, a := range labelAliases {
		if a.short == name {
			return a.label, nil
		}
		known[i] = a.short
	}
	return "", terrf("unknown label %q (known: %s)", name, strings.Join(known, ", "))
}

type tokenKind int

const (
	tokWord tokenKind = iota // key=value, a positional word
	tokCall                  // a nested {{...}} call, braces included
	tokText                  // a quoted PromQL fragment, quotes removed
)

type token struct {
	kind tokenKind
	text string
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

// tokenize splits the argument text of a call into tokens.
func tokenize(body string) ([]token, error) {
	var tokens []token
	i := 0
	for i < len(body) {
		if isSpace(body[i]) {
			i++
			continue
		}
		start := i
		switch {
		case strings.HasPrefix(body[i:], "{{"):
			depth := 0
			for i < len(body) {
				if strings.HasPrefix(body[i:], "{{") {
					depth++
					i += 2
				} else if strings.HasPrefix(body[i:], "}}") {
					depth--
					i += 2
					if depth == 0 {
						break
					}
				} else {
					i++
				}
			}
			if depth != 0 {
				return nil, terrf("unbalanced {{ }} in %q", body)
			}
			tokens = append(tokens, token{tokCall, body[start:i]})
		case body[i] == '"':
			i++
			for i < len(body) && body[i] != '"' {
				i++
			}
			if i >= len(body) {
				return nil, terrf("unterminated string in %q", body)
			}
			tokens = append(tokens, token{tokText, body[start+1 : i]})
			i++
		default:
			for i < len(body) && !isSpace(body[i]) {
				i++
			}
			tokens = append(tokens, token{tokWord, body[start:i]})
		}
	}
	return tokens, nil
}

var matcherPattern = regexp.MustCompile(`^([a-z_]+)(!=|=~|!~|=)(.*)$`)

type matcher struct{ key, op, value string }

type callArgs struct {
	pos      []token
	matchers []matcher
	opts     map[string]string
}

// parseArgs sorts tokens into options (key=value for a listed key), label matchers and positional arguments.
func parseArgs(tokens []token, options []string, positional int, name string) (callArgs, error) {
	out := callArgs{opts: map[string]string{}}
	for _, t := range tokens {
		var m []string
		if t.kind == tokWord {
			m = matcherPattern.FindStringSubmatch(t.text)
		}
		switch {
		case m != nil && m[2] == "=" && contains(options, m[1]):
			out.opts[m[1]] = m[3]
		case m != nil:
			out.matchers = append(out.matchers, matcher{m[1], m[2], m[3]})
		default:
			out.pos = append(out.pos, t)
		}
	}
	if len(out.pos) != positional {
		return out, terrf("{{%s}} takes %d positional argument(s), got %d", name, positional, len(out.pos))
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

// selector builds a selector from the dashboard filters, the call's own matchers and a metric's built-in filter.
// Label names with dots or hyphens are quoted for PromQL UTF-8 support.
func selector(ctx exprCtx, matchers []matcher, filter string) (string, error) {
	var parts []string
	for _, v := range ctx.filters {
		l, err := labelFor(v)
		if err != nil {
			return "", err
		}
		parts = append(parts, fmt.Sprintf(`%s=~"$%s"`, qlabel(l), v))
	}
	for _, m := range matchers {
		l, err := labelFor(m.key)
		if err != nil {
			return "", err
		}
		parts = append(parts, fmt.Sprintf(`%s%s"%s"`, qlabel(l), m.op, m.value))
	}
	if filter != "" {
		parts = append(parts, filter)
	}
	if len(parts) == 0 {
		return "", nil
	}
	return "{" + strings.Join(parts, ",") + "}", nil
}

func groupBy(ctx exprCtx, opts map[string]string) (string, error) {
	by, ok := opts["by"]
	if !ok {
		if ctx.by == "" {
			return "", nil
		}
		return qlabel(ctx.by), nil
	}
	if by == "none" {
		return "", nil
	}
	parts := strings.Split(by, ",")
	for i, p := range parts {
		l, err := labelFor(strings.TrimSpace(p))
		if err != nil {
			return "", err
		}
		parts[i] = qlabel(l)
	}
	return strings.Join(parts, ", "), nil
}

// windowOf picks the call's own window, then the context window, then default_window, then $slo_window.
func windowOf(ctx exprCtx, opts map[string]string) string {
	if w, ok := opts["window"]; ok {
		return w
	}
	if ctx.window != "" {
		return ctx.window
	}
	if w, ok := opts["default_window"]; ok {
		return w
	}
	return defaultWindow
}

func wrapSum(by, inner string) string {
	if by != "" {
		return "sum by (" + by + ") (" + inner + ")"
	}
	return "sum(" + inner + ")"
}

func checkFn(opts map[string]string) (string, error) {
	fn, ok := opts["fn"]
	if !ok {
		return "increase", nil
	}
	if fn != "increase" && fn != "rate" {
		return "", terrf("fn must be increase or rate, got %q", fn)
	}
	return fn, nil
}

var seriesOptions = []string{"window", "default_window", "by", "fn"}

// series is a summed counter delta or rate for one metric: sum by (...) (increase({__name__="metric",...}[window])).
// For histogram metrics with _count or _sum suffix, it wraps in native histogram_count/histogram_sum.
func series(ctx exprCtx, key, suffix string, matchers []matcher, opts map[string]string) (string, error) {
	def, ok := metricByKey(key)
	if !ok {
		return "", terrf("unknown metric key %q (see metricDefs in pkg/cli/observability/templates.go)", key)
	}
	fn, err := checkFn(opts)
	if err != nil {
		return "", err
	}
	window := windowOf(ctx, opts)
	if fn == "rate" {
		window = rateInterval
		if w, ok := opts["window"]; ok {
			window = w
		}
	}
	by, err := groupBy(ctx, opts)
	if err != nil {
		return "", err
	}
	sel, err := selector(ctx, matchers, def.filter)
	if err != nil {
		return "", err
	}
	ref := metricRef(def.base, sel)
	// Azure Managed Prometheus does not correctly handle increase() / rate() on OTLP
	// push metrics:
	//   - histogram_count(increase(native_histogram[w])) always returns 0
	//   - increase(counter[w]) returns 0 when delta values are constant (e.g. 1 per run)
	//   - rate(counter[w]) similarly undercounts
	// Use count_over_time / sum_over_time as workarounds: for OTLP push metrics each
	// sample corresponds to one observation, so these aggregations give correct totals.
	// For rate, sum_over_time / $__rate_interval_ms * 1000 gives a correct per-second rate.
	if def.kind == "histogram" && suffix == "_count" {
		inner := fmt.Sprintf("count_over_time(%s[%s])", ref, window)
		return wrapSum(by, inner), nil
	}
	if def.kind == "counter" && fn == "increase" {
		inner := fmt.Sprintf("sum_over_time(%s[%s])", ref, window)
		return wrapSum(by, inner), nil
	}
	if def.kind == "counter" && fn == "rate" {
		inner := fmt.Sprintf("sum_over_time(%s[%s]) * 1000 / $__rate_interval_ms", ref, window)
		return wrapSum(by, inner), nil
	}
	if def.kind == "histogram" && suffix == "_sum" {
		// histogram_sum(increase(...)) returns 0 on Azure; use sum_over_time.
		inner := fmt.Sprintf("histogram_sum(sum_over_time(%s[%s]))", ref, window)
		return wrapSum(by, inner), nil
	}
	inner := fmt.Sprintf("%s(%s[%s])", fn, ref, window)
	return wrapSum(by, inner), nil
}

// mergeFilter adds a metric's built-in filter (for example the token type) to a selector string.
func mergeFilter(key, sel string) string {
	def, _ := metricByKey(key)
	if def.filter == "" {
		return sel
	}
	if sel == "" {
		return "{" + def.filter + "}"
	}
	return strings.TrimSuffix(sel, "}") + ", " + def.filter + "}"
}

// inc is a counter delta over a window: `increase` for totals, `rate` for trends.
// For OTLP push counters, increase is replaced with sum_over_time (see series()).
func inc(key, sel, window, fn string) string {
	def, _ := metricByKey(key)
	ref := metricRef(def.base, mergeFilter(key, sel))
	if fn == "increase" {
		return fmt.Sprintf("sum_over_time(%s[%s])", ref, window)
	}
	if fn == "rate" {
		return fmt.Sprintf("sum_over_time(%s[%s]) * 1000 / $__rate_interval_ms", ref, window)
	}
	return fmt.Sprintf("%s(%s[%s])", fn, ref, window)
}

// costExpr: cost is linear in (input, cache_read - input, cache_write, output); `input` already
// includes cache reads. Terms are tagged with a `kind` label so `or` keeps all of them and a
// missing cache series just drops its own term.
func costExpr(sel, window, fn string) string {
	term := func(key, kind, price string) string {
		return fmt.Sprintf(`label_replace(%s * (%s), "kind", "%s", "", "")`, inc(key, sel, window, fn), price, kind)
	}
	terms := []string{
		term("tokensInput", "input", "$price_in"),
		term("tokensCacheRead", "cache_read", "$price_cache_read - $price_in"),
		term("tokensCacheWrite", "cache_write", "$price_cache_write"),
		term("tokensOutput", "output", "$price_out"),
	}
	hourly := ""
	if fn == "rate" {
		hourly = " * 3600"
	}
	return "sum (" + strings.Join(terms, " or ") + ") / 1e6" + hourly
}

// nonCacheInput is input tokens minus cache reads, floored at 0. The cache-read term defaults to 0 when absent.
func nonCacheInput(sel, window, fn string) string {
	s := func(key string) string { return "sum (" + inc(key, sel, window, fn) + ")" }
	return fmt.Sprintf("clamp_min(%s - (%s or vector(0)), 0)", s("tokensInput"), s("tokensCacheRead"))
}

func expandArg(t token, ctx exprCtx) (string, error) {
	if t.kind == tokWord {
		return t.text, nil
	}
	return expand(t.text, ctx)
}

// templateFunctions is the fixed vocabulary, in documentation order. A definition cannot add one.
var templateFunctions = []string{
	"series", "jobs", "outputs", "tool_calls", "tokens", "total_tokens", "non_cache_input", "cost",
	"quantile", "active_workflows", "otlp_failures", "ratio", "ratio_strict", "or_zero", "per_hour", "round",
}

// renameMatcherKey maps a function's friendly key (type, status) to its label alias.
func renameMatcherKey(matchers []matcher, from, to string) []matcher {
	out := make([]matcher, len(matchers))
	for i, m := range matchers {
		if m.key == from {
			m.key = to
		}
		out[i] = m
	}
	return out
}

func tokensCall(args []token, ctx exprCtx) (string, error) {
	p, err := parseArgs(args, append(append([]string{}, seriesOptions...), "type"), 0, "tokens")
	if err != nil {
		return "", err
	}
	key := ""
	names := make([]string, len(tokenTypes))
	for i, tt := range tokenTypes {
		names[i] = tt.name
		if tt.name == p.opts["type"] {
			key = tt.key
		}
	}
	if key == "" {
		return "", terrf("{{tokens}} needs type=%s", strings.Join(names, "|"))
	}
	return series(ctx, key, "", p.matchers, p.opts)
}

func callFunction(name string, args []token, ctx exprCtx) (string, error) {
	switch name {
	case "series":
		// {{series KEY [_suffix] [label=value ...] [fn=rate] [by=a,b|none] [window=W]}}
		var words, rest []token
		for _, t := range args {
			if t.kind == tokWord && !matcherPattern.MatchString(t.text) {
				words = append(words, t)
			} else {
				rest = append(rest, t)
			}
		}
		p, err := parseArgs(rest, seriesOptions, 0, "series")
		if err != nil {
			return "", err
		}
		if len(words) == 0 {
			return "", terrf("{{series}} needs a metric key")
		}
		suffix := ""
		if len(words) > 1 {
			suffix = words[1].text
		}
		if len(words) > 2 || (suffix != "" && !strings.HasPrefix(suffix, "_")) {
			texts := make([]string, len(words))
			for i, w := range words {
				texts[i] = w.text
			}
			return "", terrf("{{series %s}}: expected KEY [_suffix]", strings.Join(texts, " "))
		}
		return series(ctx, words[0].text, suffix, p.matchers, p.opts)
	case "jobs":
		// {{jobs [job=agent] [result!=cancelled] [window=W]}}: job completions.
		p, err := parseArgs(args, seriesOptions, 0, "jobs")
		if err != nil {
			return "", err
		}
		return series(ctx, "jobDuration", "_count", p.matchers, p.opts)
	case "outputs":
		// {{outputs [type=report_incomplete | type!=noop] [window=W]}}: safe-output items.
		p, err := parseArgs(args, seriesOptions, 0, "outputs")
		if err != nil {
			return "", err
		}
		return series(ctx, "outputItems", "", renameMatcherKey(p.matchers, "type", "output_type"), p.opts)
	case "tool_calls":
		// {{tool_calls [status=ok] [window=W]}}
		p, err := parseArgs(args, seriesOptions, 0, "tool_calls")
		if err != nil {
			return "", err
		}
		return series(ctx, "toolCalls", "", renameMatcherKey(p.matchers, "status", "tool_status"), p.opts)
	case "tokens":
		// {{tokens type=input|output|cache_read|cache_write [window=W]}}
		return tokensCall(args, ctx)
	case "total_tokens":
		return totalTokens(args, ctx)
	case "non_cache_input":
		// {{non_cache_input [fn=rate] [window=W]}}: input tokens minus cache reads, floored at 0.
		return tokenWindowFunction("non_cache_input", args, ctx, nonCacheInput)
	case "cost":
		// {{cost [fn=rate] [window=W]}}: estimated USD, tokens x the $price_* variables (per 1M tokens).
		// With fn=rate the result is per hour.
		return tokenWindowFunction("cost", args, ctx, costExpr)
	case "quantile":
		return quantileCall(args, ctx)
	case "active_workflows":
		// {{active_workflows window=W}}: workflows that completed at least one job in the window.
		p, err := parseArgs(args, []string{"window"}, 0, "active_workflows")
		if err != nil {
			return "", err
		}
		sel, err := selector(ctx, nil, "")
		if err != nil {
			return "", err
		}
		jobs, _ := metricByKey("jobDuration")
		ref := metricRef(jobs.base, sel)
		return fmt.Sprintf("count(sum by (%s) (count_over_time(%s[%s])) > 0) or vector(0)", qlabel(labelWorkflow), ref, windowOf(ctx, p.opts)), nil
	case "otlp_failures":
		// {{otlp_failures [default_window=1h]}}: OTLP export failures, never workflow-scoped.
		// Keep increase() here: the upstream metric counts span failures (expected noise from
		// sending traces to a metrics-only endpoint) alongside real metric failures. increase()
		// on Azure Managed Prometheus returns ~0 for constant-delta counters, which is the
		// desired result — it filters out the per-run span failure noise. If a genuine metric
		// export regression occurs, the failure count will spike and increase() will surface it.
		p, err := parseArgs(args, []string{"window", "default_window"}, 0, "otlp_failures")
		if err != nil {
			return "", err
		}
		failures, _ := metricByKey("otlpFailures")
		ref := metricRef(failures.base, "")
		return fmt.Sprintf("sum(increase(%s[%s]))", ref, windowOf(ctx, p.opts)), nil
	case "ratio", "ratio_strict":
		return ratioCall(name, args, ctx)
	case "or_zero":
		// {{or_zero EXPR}}: a counter-like value where "series absent" means 0 events (fleet level only).
		e, err := oneArg(name, args, ctx)
		if err != nil {
			return "", err
		}
		if ctx.by != "" {
			return "(" + e + ")", nil
		}
		return "((" + e + ") or vector(0))", nil
	case "per_hour":
		// {{per_hour EXPR}}: scales a per-second rate to per hour.
		e, err := oneArg(name, args, ctx)
		if err != nil {
			return "", err
		}
		return e + " * 3600", nil
	case "round":
		e, err := oneArg(name, args, ctx)
		if err != nil {
			return "", err
		}
		return "round(" + e + ")", nil
	}
	return "", terrf("unknown template function %q (known: %s)", name, strings.Join(templateFunctions, ", "))
}

func oneArg(name string, args []token, ctx exprCtx) (string, error) {
	p, err := parseArgs(args, nil, 1, name)
	if err != nil {
		return "", err
	}
	return expandArg(p.pos[0], ctx)
}

// ratioCall: ratio gives "No data" when DEN is 0 and a real 0 when NUM is absent and DEN is
// positive. ratio_strict gives "No data" when DEN is 0 or NUM is absent, so a metric that is not
// emitted never reads as a healthy 0.
func ratioCall(name string, args []token, ctx exprCtx) (string, error) {
	p, err := parseArgs(args, nil, 2, name)
	if err != nil {
		return "", err
	}
	num, err := expandArg(p.pos[0], ctx)
	if err != nil {
		return "", err
	}
	den, err := expandArg(p.pos[1], ctx)
	if err != nil {
		return "", err
	}
	if name == "ratio_strict" {
		return fmt.Sprintf("(%s) / ((%s) > 0)", num, den), nil
	}
	return fmt.Sprintf("((%s) / ((%s) > 0)) or (((%s) > 0) * 0)", num, den, den), nil
}

// totalTokens is input + output + cache writes. `input` already includes cache reads
// (gh-aw model_costs.cjs); a missing cache-write series counts as 0.
func totalTokens(args []token, ctx exprCtx) (string, error) {
	p, err := parseArgs(args, []string{"window", "by"}, 0, "total_tokens")
	if err != nil {
		return "", err
	}
	var extra []token
	for _, k := range []string{"window", "by"} {
		if v, ok := p.opts[k]; ok {
			extra = append(extra, token{tokWord, k + "=" + v})
		}
	}
	part := func(typ string) (string, error) {
		return tokensCall(append([]token{{tokWord, "type=" + typ}}, extra...), ctx)
	}
	input, err := part("input")
	if err != nil {
		return "", err
	}
	output, err := part("output")
	if err != nil {
		return "", err
	}
	cacheWrite, err := part("cache_write")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("(%s + %s + (%s or (%s * 0)))", input, output, cacheWrite, input), nil
}

func tokenWindowFunction(name string, args []token, ctx exprCtx, build func(sel, window, fn string) string) (string, error) {
	p, err := parseArgs(args, []string{"fn", "window"}, 0, name)
	if err != nil {
		return "", err
	}
	fn, err := checkFn(p.opts)
	if err != nil {
		return "", err
	}
	window := windowOf(ctx, nil)
	if fn == "rate" {
		window = rateInterval
	}
	if w, ok := p.opts["window"]; ok {
		window = w
	}
	sel, err := selector(ctx, nil, "")
	if err != nil {
		return "", err
	}
	return build(sel, window, fn), nil
}

// quantileCall: {{quantile PHI [metric=jobDuration|agentDuration|agentTurns] [fn=rate] [window=W] [by=...] [label=value ...]}}
// Uses native histogram syntax: histogram_quantile(phi, sum(...)(sum_over_time({__name__="...", ...}[window]))).
// Azure Managed Prometheus: increase() on native histograms returns NaN for some time
// series. sum_over_time() correctly merges OTLP delta histogram samples.
func quantileCall(args []token, ctx exprCtx) (string, error) {
	p, err := parseArgs(args, []string{"metric", "fn", "window", "by"}, 1, "quantile")
	if err != nil {
		return "", err
	}
	phiText := p.pos[0].text
	phi, perr := strconv.ParseFloat(phiText, 64)
	if perr != nil || !(phi > 0 && phi < 1) {
		return "", terrf("{{quantile}} needs a number in (0, 1), got %q", phiText)
	}
	key := "jobDuration"
	if k, ok := p.opts["metric"]; ok {
		key = k
	}
	def, ok := metricByKey(key)
	if !ok || def.kind != "histogram" {
		return "", terrf("{{quantile}} needs a histogram metric, got %q", key)
	}
	fn, err := checkFn(p.opts)
	if err != nil {
		return "", err
	}
	window := windowOf(ctx, p.opts)
	if fn == "rate" {
		window = rateInterval
		if w, ok := p.opts["window"]; ok {
			window = w
		}
	}
	by, err := groupBy(ctx, p.opts)
	if err != nil {
		return "", err
	}
	sel, err := selector(ctx, p.matchers, "")
	if err != nil {
		return "", err
	}
	ref := metricRef(def.base, sel)
	// Use sum_over_time instead of increase/rate for OTLP delta histograms (see series()).
	inner := fmt.Sprintf("sum_over_time(%s[%s])", ref, window)
	if by != "" {
		return fmt.Sprintf("histogram_quantile(%s, sum by (%s) (%s))", phiText, by, inner), nil
	}
	return fmt.Sprintf("histogram_quantile(%s, sum(%s))", phiText, inner), nil
}

// expand replaces every {{...}} call in text. Text outside calls is copied unchanged.
func expand(text string, ctx exprCtx) (string, error) {
	var out strings.Builder
	i := 0
	for i < len(text) {
		open := strings.Index(text[i:], "{{")
		if open < 0 {
			out.WriteString(text[i:])
			break
		}
		open += i
		out.WriteString(text[i:open])
		depth := 0
		j := open
		for j < len(text) {
			if strings.HasPrefix(text[j:], "{{") {
				depth++
				j += 2
			} else if strings.HasPrefix(text[j:], "}}") {
				depth--
				j += 2
				if depth == 0 {
					break
				}
			} else {
				j++
			}
		}
		if depth != 0 {
			return "", terrf("unbalanced {{ }} in %q", text)
		}
		body := strings.TrimSpace(text[open+2 : j-2])
		name, rest := body, ""
		if space := strings.IndexFunc(body, func(r rune) bool { return r < 128 && isSpace(byte(r)) }); space >= 0 {
			name, rest = body[:space], body[space:]
		}
		args, err := tokenize(rest)
		if err != nil {
			return "", err
		}
		expanded, err := callFunction(name, args, ctx)
		if err != nil {
			return "", err
		}
		out.WriteString(expanded)
		i = j
	}
	return out.String(), nil
}

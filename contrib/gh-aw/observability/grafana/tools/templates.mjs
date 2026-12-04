// PromQL template expander for the `expr` fields in definitions/*.yaml.
//
// A template is PromQL text with `{{function arg ...}}` calls. Calls nest; arguments are
// whitespace-separated and are one of:
//   key=value, key!=value, key=~value, key!~value   a label matcher or an option
//   {{...}}                                          a nested call
//   "..."                                            a PromQL fragment (nested calls expand)
//   bare                                             a positional word (metric key, number, id)
// The reference of every function is in definitions/README.md.
//
// Context (`ctx`) is supplied by the caller, not the template:
//   filters  variable names (workflow, job, model, ...) whose `label=~"$variable"` matcher is added to
//            every series; [] at fleet level
//   by       label list to group by ('' = one fleet-wide value)
//   window   window for functions that do not name one (default: the $slo_window variable)

// Prometheus names as produced by the OTLP -> Prometheus mapping (dots become `_`, unit suffixes
// are appended, counters get `_total`). Tier A = emitted by gh-aw today, Tier B = defined in the
// gh-aw OTEL spec but not emitted yet. This is the one name map: a collector-mapping fix is a
// one-line change here.
export const METRICS = {
  jobDuration: { base: 'gh_aw_job_duration_seconds', kind: 'histogram', tier: 'A' },
  jobErrors: { base: 'gh_aw_job_errors_total', kind: 'counter', tier: 'A' },
  agentTurns: { base: 'gh_aw_agent_turns', kind: 'histogram', tier: 'A' },
  agentDuration: { base: 'gen_ai_invoke_agent_duration_seconds', kind: 'histogram', tier: 'A' },
  toolCalls: { base: 'gh_aw_tool_calls_total', kind: 'counter', tier: 'A' },
  outputItems: { base: 'gh_aw_workflow_output_items_total', kind: 'counter', tier: 'A' },
  tokensInput: { base: 'gen_ai_client_token_usage_total', kind: 'counter', tier: 'A', filter: 'gen_ai_token_type="input"' },
  tokensOutput: { base: 'gen_ai_client_token_usage_total', kind: 'counter', tier: 'A', filter: 'gen_ai_token_type="output"' },
  tokensCacheRead: { base: 'gen_ai_client_token_usage_total', kind: 'counter', tier: 'A', filter: 'gen_ai_token_type="input_cache_read"' },
  tokensCacheWrite: { base: 'gen_ai_client_token_usage_total', kind: 'counter', tier: 'A', filter: 'gen_ai_token_type="input_cache_write"' },
  creditsLimitExceeded: { base: 'gh_aw_ai_credits_limit_exceeded_total', kind: 'counter', tier: 'A' },
  creditsRateLimit: { base: 'gh_aw_ai_credits_rate_limit_errors_total', kind: 'counter', tier: 'A' },
  otlpFailures: { base: 'gh_aw_otlp_export_failures_total', kind: 'counter', tier: 'A' },
  creditsUsage: { base: 'gh_aw_ai_credits_usage_total', kind: 'counter', tier: 'B' },
};

// Names that exist only as aliases or compat series; summing them double-counts.
export const ALIAS_NAMES = [
  'gh_aw_run_duration_seconds',
  'gh_aw_safe_outputs_total',
  'gen_ai_client_inference_usage_input_tokens_total',
  'gen_ai_client_inference_usage_output_tokens_total',
  'gen_ai_client_inference_usage_cache_read_input_tokens_total',
  'gen_ai_client_inference_usage_cache_write_input_tokens_total',
  'gh_aw_tokens_input_total',
  'gh_aw_tokens_output_total',
  'gh_aw_tokens_cache_read_total',
  'gh_aw_tokens_cache_write_total',
];

export const LABELS = {
  workflow: 'gh_aw_workflow_name',
  job: 'gh_aw_job_name',
  engine: 'gh_aw_engine_id',
  model: 'gen_ai_request_model',
  result: 'cicd_pipeline_task_run_result',
  toolStatus: 'gh_aw_tool_status',
  outputType: 'gh_aw_safe_output_type',
  errorType: 'error_type',
  tokenType: 'gen_ai_token_type',
  le: 'le',
};

// Series names a query may legitimately reference (histograms expand to _bucket/_count/_sum).
export function allMetricNames() {
  const names = new Map();
  for (const [key, def] of Object.entries(METRICS)) {
    const series = def.kind === 'histogram' ? ['_bucket', '_count', '_sum'].map((s) => def.base + s) : [def.base];
    for (const s of series) names.set(s, { key, tier: def.tier });
  }
  return names;
}

export const RATE = '$__rate_interval';

// Merge a metric's built-in filter (e.g. token type) into a selector string.
function mergeFilter(key, selector) {
  const filt = METRICS[key].filter;
  if (!filt) return selector;
  if (!selector) return `{${filt}}`;
  return selector.replace(/\}$/, `, ${filt}}`);
}

// Counter delta over a window: `increase` for totals, `rate` for trends (callers scale rate to per-hour).
const inc = (key, selector, range, fn = 'increase') => `${fn}(${METRICS[key].base}${mergeFilter(key, selector)}[${range}])`;
const by = (labels) => (labels ? ` by (${labels})` : '');
const sum = (expr, labels = '') => `sum${by(labels)} (${expr})`;

// Cost is linear in (input, cache_read - input, cache_write, output); `input` already includes
// cache reads. Terms are tagged with a `kind` label so `or` keeps all of them and a missing cache
// series just drops its own term.
function costExpr(selector, range, labels = '', fn = 'increase') {
  const term = (key, kind, price) =>
    `label_replace(${inc(key, selector, range, fn)} * (${price}), "kind", "${kind}", "", "")`;
  const terms = [
    term('tokensInput', 'input', '$price_in'),
    term('tokensCacheRead', 'cache_read', '$price_cache_read - $price_in'),
    term('tokensCacheWrite', 'cache_write', '$price_cache_write'),
    term('tokensOutput', 'output', '$price_out'),
  ];
  const hourly = fn === 'rate' ? ' * 3600' : '';
  return `sum${by(labels)} (${terms.join(' or ')}) / 1e6${hourly}`;
}

// Tokens excluding cache reads, for stacked token charts. The cache-read term defaults to 0 when absent.
function nonCacheInput(selector, range, fn = 'increase') {
  const s = (key) => sum(inc(key, selector, range, fn));
  return `clamp_min(${s('tokensInput')} - (${s('tokensCacheRead')} or vector(0)), 0)`;
}

export class TemplateError extends Error {}

export const DEFAULT_WINDOW = '$slo_window';

// Short names usable as matcher keys and in `by=`.
const LABEL_ALIASES = {
  workflow: LABELS.workflow,
  job: LABELS.job,
  engine: LABELS.engine,
  model: LABELS.model,
  result: LABELS.result,
  tool_status: LABELS.toolStatus,
  output_type: LABELS.outputType,
  error_type: LABELS.errorType,
  token_type: LABELS.tokenType,
  le: LABELS.le,
};

const TOKEN_TYPES = { input: 'tokensInput', output: 'tokensOutput', cache_read: 'tokensCacheRead', cache_write: 'tokensCacheWrite' };

const label = (name) => {
  if (!(name in LABEL_ALIASES)) throw new TemplateError(`unknown label "${name}" (known: ${Object.keys(LABEL_ALIASES).join(', ')})`);
  return LABEL_ALIASES[name];
};

// Splits `name arg arg ...` into a function name and argument tokens.
function tokenize(body) {
  const tokens = [];
  let i = 0;
  while (i < body.length) {
    if (/\s/.test(body[i])) { i++; continue; }
    let start = i;
    if (body.startsWith('{{', i)) {
      let depth = 0;
      for (; i < body.length; i++) {
        if (body.startsWith('{{', i)) { depth++; i++; } else if (body.startsWith('}}', i)) { depth--; i++; if (depth === 0) { i++; break; } }
      }
      if (depth !== 0) throw new TemplateError(`unbalanced {{ }} in "${body}"`);
      tokens.push({ kind: 'call', text: body.slice(start, i) });
    } else if (body[i] === '"') {
      i++;
      while (i < body.length && body[i] !== '"') i++;
      if (i >= body.length) throw new TemplateError(`unterminated string in "${body}"`);
      tokens.push({ kind: 'text', text: body.slice(start + 1, i) });
      i++;
    } else {
      while (i < body.length && !/\s/.test(body[i])) i++;
      tokens.push({ kind: 'word', text: body.slice(start, i) });
    }
  }
  return tokens;
}

const MATCHER = /^([a-z_]+)(!=|=~|!~|=)(.*)$/;

function parseArgs(tokens, { options = [], positional = 0, name }) {
  const out = { pos: [], matchers: [], opts: {} };
  for (const t of tokens) {
    const m = t.kind === 'word' ? MATCHER.exec(t.text) : null;
    if (m && options.includes(m[1]) && m[2] === '=') out.opts[m[1]] = m[3];
    else if (m) out.matchers.push({ key: m[1], op: m[2], value: m[3] });
    else out.pos.push(t);
  }
  if (out.pos.length !== positional) throw new TemplateError(`{{${name}}} takes ${positional} positional argument(s), got ${out.pos.length}`);
  return out;
}

const matcherText = ({ key, op, value }) => `${label(key)}${op}"${value}"`;

// Builds a selector from the dashboard filters, the call's own matchers and a metric's built-in filter.
function selector(ctx, matchers, filter) {
  const parts = [...(ctx.filters ?? []).map((v) => `${label(v)}=~"$${v}"`), ...matchers.map(matcherText), ...(filter ? [filter] : [])];
  return parts.length ? `{${parts.join(',')}}` : '';
}

function groupBy(ctx, opts) {
  if (opts.by === undefined) return ctx.by;
  if (opts.by === 'none') return '';
  return opts.by.split(',').map((l) => label(l.trim())).join(', ');
}

function windowOf(ctx, opts) {
  return opts.window ?? ctx.window ?? opts.default_window ?? DEFAULT_WINDOW;
}

const wrapSum = (by, inner) => (by ? `sum by (${by}) (${inner})` : `sum(${inner})`);

const SERIES_OPTIONS = ['window', 'default_window', 'by', 'fn'];

// A summed counter delta/rate for one metric: sum by (...) (increase(metric{...}[window])).
function series(ctx, key, suffix, matchers, opts) {
  const def = METRICS[key];
  if (!def) throw new TemplateError(`unknown metric key "${key}" (see METRICS in tools/templates.mjs)`);
  const fn = opts.fn ?? 'increase';
  if (!['increase', 'rate'].includes(fn)) throw new TemplateError(`fn must be increase or rate, got "${fn}"`);
  const name = def.base + suffix;
  const window = fn === 'rate' ? (opts.window ?? RATE) : windowOf(ctx, opts);
  return wrapSum(groupBy(ctx, opts), `${fn}(${name}${selector(ctx, matchers, def.filter)}[${window}])`);
}

function expandArg(token, ctx) {
  return token.kind === 'word' ? token.text : expand(token.text, ctx);
}

const FUNCTIONS = {
  // {{series KEY [_suffix] [label=value ...] [fn=rate] [by=a,b|none] [window=W]}}
  series(args, ctx) {
    const words = args.filter((t) => t.kind === 'word' && !MATCHER.test(t.text)).map((t) => t.text);
    const rest = args.filter((t) => !(t.kind === 'word' && !MATCHER.test(t.text)));
    const p = parseArgs(rest, { options: SERIES_OPTIONS, positional: 0, name: 'series' });
    if (!words.length) throw new TemplateError('{{series}} needs a metric key');
    const [key, suffix = ''] = words;
    if (words.length > 2 || (suffix && !suffix.startsWith('_'))) throw new TemplateError(`{{series ${words.join(' ')}}}: expected KEY [_suffix]`);
    return series(ctx, key, suffix, p.matchers, p.opts);
  },
  // {{jobs [job=agent] [result!=cancelled] [window=W]}}: job completions.
  jobs(args, ctx) {
    const p = parseArgs(args, { options: SERIES_OPTIONS, positional: 0, name: 'jobs' });
    return series(ctx, 'jobDuration', '_count', p.matchers, p.opts);
  },
  // {{outputs [type=report_incomplete | type!=noop] [window=W]}}: safe-output items.
  outputs(args, ctx) {
    const p = parseArgs(args, { options: SERIES_OPTIONS, positional: 0, name: 'outputs' });
    const matchers = p.matchers.map((m) => (m.key === 'type' ? { ...m, key: 'output_type' } : m));
    return series(ctx, 'outputItems', '', matchers, p.opts);
  },
  // {{tool_calls [status=ok] [window=W]}}
  tool_calls(args, ctx) {
    const p = parseArgs(args, { options: SERIES_OPTIONS, positional: 0, name: 'tool_calls' });
    const matchers = p.matchers.map((m) => (m.key === 'status' ? { ...m, key: 'tool_status' } : m));
    return series(ctx, 'toolCalls', '', matchers, p.opts);
  },
  // {{tokens type=input|output|cache_read|cache_write [window=W]}}
  tokens(args, ctx) {
    const p = parseArgs(args, { options: [...SERIES_OPTIONS, 'type'], positional: 0, name: 'tokens' });
    const key = TOKEN_TYPES[p.opts.type];
    if (!key) throw new TemplateError(`{{tokens}} needs type=${Object.keys(TOKEN_TYPES).join('|')}`);
    return series(ctx, key, '', p.matchers, p.opts);
  },
  // {{total_tokens [window=W] [by=...]}}: input + output + cache writes. `input` already includes cache
  // reads (gh-aw model_costs.cjs); a missing cache-write series counts as 0.
  total_tokens(args, ctx) {
    const p = parseArgs(args, { options: ['window', 'by'], positional: 0, name: 'total_tokens' });
    const extra = Object.entries(p.opts).map(([k, v]) => ({ kind: 'word', text: `${k}=${v}` }));
    const part = (type) => FUNCTIONS.tokens([{ kind: 'word', text: `type=${type}` }, ...extra], ctx);
    const input = part('input');
    return `(${input} + ${part('output')} + (${part('cache_write')} or (${input} * 0)))`;
  },
  // {{non_cache_input [fn=rate] [window=W]}}: input tokens minus cache reads, floored at 0.
  non_cache_input(args, ctx) {
    const p = parseArgs(args, { options: ['fn', 'window'], positional: 0, name: 'non_cache_input' });
    const fn = p.opts.fn ?? 'increase';
    return nonCacheInput(selector(ctx, [], ''), p.opts.window ?? (fn === 'rate' ? RATE : windowOf(ctx, {})), fn);
  },
  // {{cost [fn=rate] [window=W]}}: estimated USD, tokens x the $price_* variables (per 1M tokens).
  // With fn=rate the result is per hour.
  cost(args, ctx) {
    const p = parseArgs(args, { options: ['fn', 'window'], positional: 0, name: 'cost' });
    const fn = p.opts.fn ?? 'increase';
    return costExpr(selector(ctx, [], ''), p.opts.window ?? (fn === 'rate' ? RATE : windowOf(ctx, {})), '', fn);
  },
  // {{quantile PHI [metric=jobDuration|agentDuration|agentTurns] [fn=rate] [window=W] [by=...] [label=value ...]}}
  quantile(args, ctx) {
    const p = parseArgs(args, { options: ['metric', 'fn', 'window', 'by'], positional: 1, name: 'quantile' });
    const phi = p.pos[0].text;
    if (!(Number(phi) > 0 && Number(phi) < 1)) throw new TemplateError(`{{quantile}} needs a number in (0, 1), got "${phi}"`);
    const key = p.opts.metric ?? 'jobDuration';
    if (!METRICS[key] || METRICS[key].kind !== 'histogram') throw new TemplateError(`{{quantile}} needs a histogram metric, got "${key}"`);
    const fn = p.opts.fn ?? 'increase';
    if (!['increase', 'rate'].includes(fn)) throw new TemplateError(`fn must be increase or rate, got "${fn}"`);
    const window = fn === 'rate' ? (p.opts.window ?? RATE) : windowOf(ctx, p.opts);
    const by = groupBy(ctx, p.opts);
    const buckets = `${fn}(${METRICS[key].base}_bucket${selector(ctx, p.matchers, '')}[${window}])`;
    return `histogram_quantile(${phi}, sum by (${by ? `le, ${by}` : 'le'}) (${buckets}))`;
  },
  // {{active_workflows window=W}}: workflows that completed at least one job in the window.
  active_workflows(args, ctx) {
    const p = parseArgs(args, { options: ['window'], positional: 0, name: 'active_workflows' });
    const w = LABELS.workflow;
    return `count(sum by (${w}) (increase(${METRICS.jobDuration.base}_count${selector(ctx, [], '')}[${windowOf(ctx, p.opts)}])) > 0) or vector(0)`;
  },
  // {{otlp_failures [default_window=1h]}}: OTLP export failures, never workflow-scoped.
  otlp_failures(args, ctx) {
    const p = parseArgs(args, { options: ['window', 'default_window'], positional: 0, name: 'otlp_failures' });
    return `sum(increase(${METRICS.otlpFailures.base}[${windowOf(ctx, p.opts)}]))`;
  },
  // {{ratio NUM DEN}}: "No data" when DEN is 0, a real 0 when NUM is absent and DEN is positive.
  ratio(args, ctx) {
    const p = parseArgs(args, { positional: 2, name: 'ratio' });
    const [num, den] = p.pos.map((t) => expandArg(t, ctx));
    return `((${num}) / ((${den}) > 0)) or (((${den}) > 0) * 0)`;
  },
  // {{ratio_strict NUM DEN}}: "No data" when DEN is 0 or NUM is absent, so a metric that is not emitted never reads as a healthy 0.
  ratio_strict(args, ctx) {
    const p = parseArgs(args, { positional: 2, name: 'ratio_strict' });
    const [num, den] = p.pos.map((t) => expandArg(t, ctx));
    return `(${num}) / ((${den}) > 0)`;
  },
  // {{or_zero EXPR}}: a counter-like value where "series absent" means 0 events (fleet level only).
  or_zero(args, ctx) {
    const p = parseArgs(args, { positional: 1, name: 'or_zero' });
    const e = expandArg(p.pos[0], ctx);
    return ctx.by ? `(${e})` : `((${e}) or vector(0))`;
  },
  // {{per_hour EXPR}}: scales a per-second rate to per hour.
  per_hour(args, ctx) {
    const p = parseArgs(args, { positional: 1, name: 'per_hour' });
    return `${expandArg(p.pos[0], ctx)} * 3600`;
  },
  // {{round EXPR}}
  round(args, ctx) {
    const p = parseArgs(args, { positional: 1, name: 'round' });
    return `round(${expandArg(p.pos[0], ctx)})`;
  },
};

export const TEMPLATE_FUNCTIONS = Object.keys(FUNCTIONS);

// Expands every {{...}} call in `text`. Text outside calls is copied unchanged.
export function expand(text, ctx = {}) {
  let out = '';
  let i = 0;
  while (i < text.length) {
    const open = text.indexOf('{{', i);
    if (open < 0) { out += text.slice(i); break; }
    out += text.slice(i, open);
    let depth = 0;
    let j = open;
    for (; j < text.length; j++) {
      if (text.startsWith('{{', j)) { depth++; j++; } else if (text.startsWith('}}', j)) { depth--; j++; if (depth === 0) break; }
    }
    if (depth !== 0) throw new TemplateError(`unbalanced {{ }} in "${text}"`);
    const body = text.slice(open + 2, j - 1).trim();
    const space = body.search(/\s/);
    const name = space < 0 ? body : body.slice(0, space);
    const fn = FUNCTIONS[name];
    if (!fn) throw new TemplateError(`unknown template function "${name}" (known: ${TEMPLATE_FUNCTIONS.join(', ')})`);
    out += fn(tokenize(space < 0 ? '' : body.slice(space)), ctx);
    i = j + 1;
  }
  return out;
}

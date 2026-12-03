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
import { METRICS, LABELS, RATE, nonCacheInput, costExpr } from '../definitions/common.mjs';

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
  if (!def) throw new TemplateError(`unknown metric key "${key}" (see METRICS in definitions/common.mjs)`);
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

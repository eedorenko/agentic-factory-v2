// Loads definitions/slis.yaml and definitions/dashboards.yaml, validates them, and turns them into
// the internal panel model that generate.mjs renders as Grafana JSON; cli.mjs writes the result.
// This is the only module that knows the YAML schema (specs/grafana-dashboards-spec.md, section 4).
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { parseYaml } from './yaml-lite.mjs';
import { validateSchema } from './schema-lite.mjs';
import { expand, METRICS, LABELS } from './templates.mjs';

const here = dirname(fileURLToPath(import.meta.url));
export const DEFINITIONS_DIR = join(here, '..', 'definitions');
export const SCHEMAS_DIR = join(here, '..', 'schemas');

// `issues` is a list of { file, path, message } so callers (the `validate` command) can report every problem.
export class DefinitionError extends Error {
  constructor(message, issues = []) {
    super(message);
    this.name = 'DefinitionError';
    this.issues = issues;
  }
}

// ---------------------------------------------------------------- dashboard variables

export const VARIABLE_NAMES = ['workflow', 'job', 'engine', 'model', 'result'];

const jobCount = `${METRICS.jobDuration.base}_count`;

// Query variables. `definition` is a PromQL label_values() query, evaluated by Grafana.
export const VARIABLES = {
  workflow: { label: 'Workflow', definition: `label_values(${jobCount}, ${LABELS.workflow})` },
  job: { label: 'Job', definition: `label_values(${jobCount}{${LABELS.workflow}=~"$workflow"}, ${LABELS.job})` },
  engine: { label: 'Engine', definition: `label_values(${jobCount}, ${LABELS.engine})` },
  model: { label: 'Model', definition: `label_values(${METRICS.agentDuration.base}_count, ${LABELS.model})` },
  result: { label: 'Job result', definition: `label_values(${jobCount}, ${LABELS.result})` },
};

export const TEXTBOX_VARIABLES = {
  slo_window: { label: 'SLO window (e.g. 7d)', default: '7d' },
  gh_repo: { label: 'GitHub repo (owner/name)', default: 'github/gh-aw' },
  price_in: { label: 'Price: input (USD / 1M tokens)', default: '0' },
  price_out: { label: 'Price: output (USD / 1M tokens)', default: '0' },
  price_cache_read: { label: 'Price: cache read (USD / 1M tokens)', default: '0' },
  price_cache_write: { label: 'Price: cache write (USD / 1M tokens)', default: '0' },
};

export const ACTIONS_LINK = {
  title: 'Open this workflow in GitHub Actions',
  url: 'https://github.com/${gh_repo}/actions?query=workflow:"${__field.labels.gh_aw_workflow_name}"',
  targetBlank: true,
};

// `where` is "<file>" or "<file> <path inside the file>".
const fail = (where, message) => {
  const space = where.indexOf(' ');
  const file = space < 0 ? where : where.slice(0, space);
  throw new DefinitionError(`${where}: ${message}`, [{ file, path: space < 0 ? '' : where.slice(space + 1), message }]);
};

function checkKeys(obj, allowed, where) {
  if (obj === null || typeof obj !== 'object' || Array.isArray(obj)) fail(where, 'expected a mapping');
  for (const key of Object.keys(obj)) if (!allowed.includes(key)) fail(where, `unknown field "${key}"`);
}

// Structural validation against schemas/<name>.schema.json (spec section 4). Cross-field and cross-file rules follow in code.
function schemaIssues(name, doc, file) {
  const schema = JSON.parse(readFileSync(join(SCHEMAS_DIR, `${name}.schema.json`), 'utf8'));
  return validateSchema(schema, doc).map((e) => {
    const at = e.indexOf(': ');
    return { file, path: e.slice(0, at), message: `schema ${name}.schema.json: ${e.slice(at + 2)}` };
  });
}

function checkSchema(name, doc, file) {
  const issues = schemaIssues(name, doc, file);
  if (issues.length) throw new DefinitionError(`${file}: ${issues[0].path}: ${issues[0].message}`, issues);
}

const isNumber = (v) => typeof v === 'number' && Number.isFinite(v);

// ---------------------------------------------------------------- SLIs

const FACTOR_KEYS = ['label', 'happy', 'dashboard'];
const SLI_KEYS = ['id', 'factor', 'title', 'definition', 'unit', 'suffix', 'decimals', 'dir', 'slo', 'amber', 'integer', 'informational', 'expr', 'alert'];
const ALERT_KEYS = ['name', 'window', 'for', 'severity', 'summary', 'description', 'min_jobs', 'min_jobs_where'];
const SEVERITIES = ['info', 'warning', 'critical'];

function parseSource(source, file) {
  try {
    return parseYaml(source);
  } catch (e) {
    return fail(file, e.message);
  }
}

export function parseSlis(source, file = 'slis.yaml') {
  const doc = parseSource(source, file);
  checkKeys(doc, ['factors', 'slis'], file);
  if (!doc.factors || !Array.isArray(doc.slis)) fail(file, 'needs `factors` and `slis`');
  const factors = {};
  for (const [key, f] of Object.entries(doc.factors)) {
    checkKeys(f, FACTOR_KEYS, `${file} factors.${key}`);
    for (const k of FACTOR_KEYS) if (typeof f[k] !== 'string' || !f[k]) fail(`${file} factors.${key}`, `missing "${k}"`);
    factors[key] = f;
  }

  const slis = doc.slis.map((raw, i) => {
    const where = `${file} slis[${i}]${raw?.id ? ` (${raw.id})` : ''}`;
    checkKeys(raw, SLI_KEYS, where);
    if (!/^[A-Z]\d+$/.test(raw.id ?? '')) fail(where, 'id must be a letter and a number, like A2');
    if (!factors[raw.factor]) fail(where, `unknown factor "${raw.factor}"`);
    for (const k of ['title', 'definition', 'unit', 'expr']) if (typeof raw[k] !== 'string' || !raw[k]) fail(where, `missing "${k}"`);
    if (raw.informational) {
      for (const k of ['dir', 'slo', 'amber', 'alert']) if (raw[k] !== undefined) fail(where, `informational SLIs have no "${k}"`);
    } else {
      if (!['min', 'max'].includes(raw.dir)) fail(where, 'dir must be min or max');
      if (!isNumber(raw.slo)) fail(where, 'slo must be a number');
      if (raw.amber !== undefined) {
        if (!isNumber(raw.amber)) fail(where, 'amber must be a number');
        if (raw.dir === 'min' ? raw.amber >= raw.slo : raw.amber <= raw.slo) fail(where, 'amber must lie beyond the SLO (lower for dir min, higher for dir max)');
      }
    }
    if (raw.alert) {
      const a = raw.alert;
      checkKeys(a, ALERT_KEYS, `${where} alert`);
      for (const k of ['name', 'for', 'severity', 'summary', 'description']) if (typeof a[k] !== 'string' || !a[k]) fail(`${where} alert`, `missing "${k}"`);
      if (!SEVERITIES.includes(a.severity)) fail(`${where} alert`, `severity must be one of ${SEVERITIES.join(', ')}`);
      if (a.min_jobs !== undefined && !isNumber(a.min_jobs)) fail(`${where} alert`, 'min_jobs must be a number');
      if (a.min_jobs !== undefined && !a.window) fail(`${where} alert`, 'min_jobs needs a window');
    }
    const sli = {
      id: raw.id,
      factor: raw.factor,
      title: raw.title,
      definition: raw.definition,
      unit: raw.unit,
      suffix: raw.suffix,
      decimals: raw.decimals,
      dir: raw.dir,
      slo: raw.slo,
      amber: raw.amber,
      integer: Boolean(raw.integer),
      informational: Boolean(raw.informational),
      template: raw.expr.trim(),
      alert: raw.alert,
    };
    sli.expr = (ctx) => expand(sli.template, ctx);
    return sli;
  });

  const ids = slis.map((s) => s.id);
  const dup = ids.find((id, i) => ids.indexOf(id) !== i);
  if (dup) fail(file, `duplicate SLI id ${dup}`);
  const names = slis.filter((s) => s.alert).map((s) => s.alert.name);
  const dupName = names.find((n, i) => names.indexOf(n) !== i);
  if (dupName) fail(file, `duplicate alert name ${dupName}`);
  for (const s of slis) {
    // Expanding at both scopes surfaces template typos at load time.
    try {
      s.expr({ filters: [], by: '' });
      s.expr({ filters: ['workflow'], by: LABELS.workflow });
    } catch (e) {
      fail(`${file} ${s.id} expr`, e.message);
    }
  }
  checkSchema('slis', doc, file);
  return { factors, slis };
}

const readDefinition = (dir, name) => {
  try {
    return readFileSync(join(dir, name), 'utf8');
  } catch (e) {
    return fail(name, `cannot read ${join(dir, name)}: ${e.code ?? e.message}`);
  }
};

const modelOf = ({ factors, slis }) => ({ factors, slis, byId: new Map(slis.map((s) => [s.id, s])) });

// Loads and validates slis.yaml and dashboards.yaml from `dir`. Throws a DefinitionError whose
// `issues` lists every schema problem found (the first non-schema problem otherwise).
export function loadDefinitions(dir = DEFINITIONS_DIR) {
  const slis = parseSlis(readDefinition(dir, 'slis.yaml'));
  const model = modelOf(slis);
  const dashboards = parseDashboards(readDefinition(dir, 'dashboards.yaml'), 'dashboards.yaml', model);
  return { ...model, dashboards };
}

const DEFAULT_MODEL = modelOf(parseSlis(readDefinition(DEFINITIONS_DIR, 'slis.yaml')));

export const FACTORS = DEFAULT_MODEL.factors;
export const SLIS = DEFAULT_MODEL.slis;
export const SLI_BY_ID = DEFAULT_MODEL.byId;

// Fleet scope: no dashboard filter, one fleet-wide value. Workflow scope: the dashboard's $workflow filter.
export const fleetExpr = (sli, extra = {}) => sli.expr({ filters: [], by: '', ...extra });
export const workflowExpr = (sli) => sli.expr({ filters: ['workflow'], by: LABELS.workflow });
export const scopedExpr = (sli) => sli.expr({ filters: ['workflow'], by: '' });

const pct = (v) => `${+(v * 100).toFixed(2)}%`;
const fmt = (sli, v) => {
  if (sli.unit === 'percentunit') return pct(v);
  if (sli.unit === 's') return `${v / 60} min`;
  return `${v}${sli.suffix ?? ''}`;
};

export function sloText(sli) {
  if (sli.informational) return 'No SLO (informational).';
  const op = sli.dir === 'min' ? '≥' : '≤';
  const amber = sli.amber === undefined ? '' : ` (amber ${op} ${fmt(sli, sli.amber)})`;
  return `SLO: ${op} ${fmt(sli, sli.slo)}${amber}.`;
}

// Grafana unit for a value; the `suffix` makes `none` print as e.g. "1.2×".
export const sliUnit = (sli) => (sli.suffix ? `suffix:${sli.suffix}` : sli.unit);

// Legend shown under a stat value: SLI name plus its SLO.
export const sliLabel = (sli) => `${sli.title} (SLO ${sli.dir === 'min' ? '≥' : '≤'} ${fmt(sli, sli.slo)})`;

// Smallest step above a ceiling, so a value exactly at the SLO still counts as met.
const above = (sli, v) => (sli.integer ? v + 1 : v + Math.max(Math.abs(v) * 1e-9, 1e-9));

// Grafana threshold steps: { base colour, [[value, colour], ...] }; null for informational SLIs.
export function thresholdSteps(sli) {
  if (sli.informational) return null;
  if (sli.dir === 'min') {
    const steps = sli.amber === undefined ? [] : [[sli.amber, 'orange']];
    return { base: 'red', steps: [...steps, [sli.slo, 'green']] };
  }
  if (sli.amber === undefined) return { base: 'green', steps: [[above(sli, sli.slo), 'red']] };
  return { base: 'green', steps: [[above(sli, sli.slo), 'orange'], [above(sli, sli.amber), 'red']] };
}

// ---------------------------------------------------------------- alert rules

export function alertRulesYaml(slis = SLIS) {
  const rules = slis.filter((s) => s.alert).map((s) => {
    const a = s.alert;
    let guard = '';
    if (a.min_jobs !== undefined) {
      const where = a.min_jobs_where ? ` ${a.min_jobs_where}` : '';
      guard = ` and on() (${expand(`{{jobs${where} window=${a.window}}}`, { filters: [], by: '' })} >= ${a.min_jobs})`;
    }
    const cmp = `${s.dir === 'min' ? '<' : '>'} ${s.slo}`;
    const expr = `(${fleetExpr(s, a.window ? { window: a.window } : {})}) ${cmp}${guard}`;
    return [
      `      - alert: ${a.name}`,
      '        expr: |',
      `          ${expr}`,
      `        for: ${a.for}`,
      '        labels:',
      `          severity: ${a.severity}`,
      `          sli: ${s.id}`,
      '        annotations:',
      `          summary: ${JSON.stringify(a.summary)}`,
      `          description: ${JSON.stringify(`${a.description} ${sloText(s)}`)}`,
    ].join('\n');
  });
  return [
    '# GENERATED by `gh aw observability dashboards generate` from slis.yaml; do not edit by hand.',
    '# One rule per breached SLO. Thresholds come from the SLI table. Tier A metrics only.',
    'groups:',
    '  - name: gh-aw-slo',
    '    rules:',
    rules.join('\n\n'),
    '',
  ].join('\n');
}

// ---------------------------------------------------------------- dashboards

const TIERS = ['glance', 'scan', 'commit'];
const VIZ = ['stat', 'table', 'timeseries', 'heatmap', 'bargauge', 'piechart'];
const DASHBOARD_KEYS = ['uid', 'title', 'description', 'tier', 'tags', 'variables', 'filters', 'window', 'panels', 'sections'];
const SECTION_KEYS = ['title', 'collapsed', 'panels'];
const PANEL_KEYS = [
  'title', 'viz', 'slis', 'at', 'w', 'h', 'link', 'targets', 'columns', 'unit', 'decimals', 'min', 'max', 'stack',
  'thresholds', 'threshold_base', 'text_mode', 'mappings', 'transformations', 'overrides', 'instant', 'filters',
  'note', 'tier', 'question',
];
const FILTER_VARIABLES = ['workflow', 'job', 'engine', 'model', 'result'];
const DRILLDOWN_UID = 'gh-aw-workflow-drilldown';

const nav = (uid) => `/d/${uid}?\${__url_time_range}&\${__all_variables}`;
const scanLink = (factors, factor) => ({ title: `Open ${factors[factor].label} scan`, url: nav(factors[factor].dashboard), targetBlank: false });

function resolveLink(factors, link, where) {
  if (link === 'actions') return ACTIONS_LINK;
  if (factors[link]) return scanLink(factors, link);
  return fail(where, `unknown link "${link}" (use "actions" or a factor key)`);
}

const sliSteps = (sli) => {
  const t = thresholdSteps(sli);
  return t ? { thresholds: t.steps, thresholdBase: t.base } : {};
};

const JOBS_IN_WINDOW = (ctx) => expand('{{jobs result!=cancelled by=workflow}}', ctx);

// One row per workflow for the SLIs of a factor, cells coloured by SLO, worst first.
function derivedTable(p, slis, ctx, where, factors) {
  const factor = slis[0].factor;
  if (slis.some((s) => s.factor !== factor)) fail(where, 'a table panel needs SLIs of one factor');
  const extra = (p.columns ?? []).map((c, i) => {
    const at = `${where} columns[${i}]`;
    checkKeys(c, ['name', 'expr', 'unit'], at);
    try {
      return { name: c.name, expr: expand(c.expr, ctx), unit: c.unit ?? 'short' };
    } catch (e) {
      return fail(at, e.message);
    }
  });
  const targets = [...slis.map((s) => ({ expr: workflowExpr(s) })), { expr: JOBS_IN_WINDOW(ctx) }, ...extra.map((c) => ({ expr: c.expr }))];
  const columns = [
    ...slis.map((s) => ({ name: `${s.id} ${s.title}`, sli: s })),
    { name: 'Jobs in window', unit: 'short' },
    ...extra.map((c) => ({ name: c.name, unit: c.unit })),
  ];
  const rename = {};
  columns.forEach((c, i) => { rename[`Value #${String.fromCharCode(65 + i)}`] = c.name; });
  const overrides = columns.map((c) => {
    const props = [{ id: 'unit', value: c.sli ? sliUnit(c.sli) : c.unit }];
    if (c.sli?.decimals !== undefined) props.push({ id: 'decimals', value: c.sli.decimals });
    const t = c.sli && thresholdSteps(c.sli);
    if (t) {
      props.push({ id: 'thresholds', value: { mode: 'absolute', steps: [{ color: t.base, value: null }, ...t.steps.map(([value, color]) => ({ color, value }))] } });
      props.push({ id: 'custom.cellOptions', value: { type: 'color-background' } });
    }
    return { matcher: { id: 'byName', options: c.name }, properties: props };
  });
  const W = LABELS.workflow;
  overrides.push({
    matcher: { id: 'byName', options: W },
    properties: [{ id: 'links', value: [{ title: 'Drill down into this workflow', url: `/d/${DRILLDOWN_UID}?var-workflow=\${__data.fields.${W}}&\${__url_time_range}&var-ds=\${ds}&var-gh_repo=\${gh_repo}` }] }],
  });
  const first = slis[0];
  return {
    title: p.title ?? `${factors[factor].label} SLIs per workflow (worst first, click a workflow to drill down)`,
    viz: 'table',
    unit: 'short',
    w: 24,
    h: 9,
    question: `Which workflows are violating the ${factors[factor].label} SLOs? Each row is one workflow. SLI columns are coloured red/amber/green against the SLO target. "Jobs in window" is the number of runs in the selected SLO window: low counts mean less statistical confidence. Click a workflow name to drill down.`,
    instant: true,
    transformations: [
      { id: 'merge', options: {} },
      { id: 'organize', options: { excludeByName: { Time: true }, renameByName: rename } },
    ],
    overrides,
    sortBy: { displayName: `${first.id} ${first.title}`, desc: first.dir !== 'min' },
    targets,
  };
}

// The first SLI over time with its SLO (and amber) line; further SLIs are extra series.
function derivedSeries(slis) {
  const [s] = slis;
  const targets = slis.map((x) => ({ expr: scopedExpr(x), legend: `${x.id} ${x.title}` }));
  const overrides = [];
  const dashed = (legend, dash, color) => ({ matcher: { id: 'byName', options: legend }, properties: [{ id: 'custom.lineStyle', value: { fill: 'dash', dash } }, { id: 'color', value: { mode: 'fixed', fixedColor: color } }, { id: 'custom.fillOpacity', value: 0 }] });
  if (!s.informational) {
    targets.push({ expr: `vector(${s.slo})`, legend: 'SLO' });
    overrides.push(dashed('SLO', [10, 10], 'red'));
  }
  if (s.amber !== undefined) {
    targets.push({ expr: `vector(${s.amber})`, legend: 'Amber margin' });
    overrides.push(dashed('Amber margin', [4, 6], 'orange'));
  }
  return {
    title: `${s.id} ${s.title} vs SLO`,
    viz: 'timeseries',
    unit: sliUnit(s),
    decimals: s.decimals,
    w: 12,
    h: 8,
    question: `${s.id} ${s.title}: ${s.definition}. ${sloText(s)} Red dashed line = SLO threshold${s.amber !== undefined ? ', orange dashed = amber warning margin' : ''}.`,
    overrides,
    targets,
  };
}

// One SLI as a coloured stat: fleet value, SLO thresholds, click-through to the factor's scan dashboard.
function derivedStat(p, s, factors) {
  const named = p.text_mode === 'value_and_name';
  return {
    title: factors[s.factor].label,
    viz: 'stat',
    unit: sliUnit(s),
    decimals: s.decimals,
    ...sliSteps(s),
    textMode: p.text_mode,
    sparkline: false,
    link: scanLink(factors, s.factor),
    question: `${s.id} ${s.title}: ${s.definition}. ${sloText(s)} Click to scan by workflow.`,
    targets: [{ expr: fleetExpr(s), legend: named ? sliLabel(s) : undefined }],
  };
}

function buildPanel(dash, p, where, { factors, byId }) {
  checkKeys(p, PANEL_KEYS, where);
  if (!VIZ.includes(p.viz)) fail(where, `viz must be one of ${VIZ.join(', ')}`);
  const slis = (p.slis ?? []).map((id) => byId.get(id) ?? fail(where, `unknown SLI ${id}`));
  const filters = p.filters ?? dash.filters ?? [];
  for (const v of filters) {
    if (!FILTER_VARIABLES.includes(v)) fail(where, `unknown filter variable "${v}"`);
    if (!dash.variables.includes(v)) fail(where, `filter variable "${v}" is not a variable of ${dash.uid}`);
  }
  const ctx = { filters, by: '', window: dash.window };

  let base;
  if (p.targets) {
    base = {
      targets: p.targets.map((t, i) => {
        checkKeys(t, ['expr', 'legend'], `${where} targets[${i}]`);
        if (typeof t.expr !== 'string') fail(`${where} targets[${i}]`, 'missing expr');
        try {
          return { expr: expand(t.expr, ctx), legend: t.legend };
        } catch (e) {
          return fail(`${where} targets[${i}]`, e.message);
        }
      }),
    };
  } else if (!slis.length) {
    fail(where, 'a panel needs `targets` or `slis`');
  } else if (p.viz === 'table') {
    base = derivedTable(p, slis, ctx, where, factors);
  } else if (p.viz === 'timeseries') {
    base = derivedSeries(slis);
  } else if (p.viz === 'stat' && slis.length === 1) {
    base = derivedStat(p, slis[0], factors);
  } else {
    fail(where, `${p.viz} panels derived from SLIs need targets`);
  }

  const panel = {
    ...base,
    ...(p.title !== undefined ? { title: p.title } : {}),
    viz: p.viz,
    ...(p.unit !== undefined ? { unit: p.unit } : {}),
    ...(p.decimals !== undefined ? { decimals: p.decimals } : {}),
    ...(p.min !== undefined ? { min: p.min } : {}),
    ...(p.max !== undefined ? { max: p.max } : {}),
    ...(p.stack !== undefined ? { stack: p.stack } : {}),
    ...(p.thresholds ? { thresholds: p.thresholds } : {}),
    ...(p.threshold_base ? { thresholdBase: p.threshold_base } : {}),
    ...(p.text_mode ? { textMode: p.text_mode } : {}),
    ...(p.mappings ? { mappings: p.mappings } : {}),
    ...(p.transformations ? { transformations: p.transformations } : {}),
    ...(p.overrides ? { overrides: p.overrides } : {}),
    ...(p.instant !== undefined ? { instant: p.instant } : {}),
    ...(p.note ? { note: p.note } : {}),
    ...(p.question ? { question: p.question } : {}),
    ...(p.at ? { at: p.at } : {}),
    ...(p.w ? { w: p.w } : {}),
    ...(p.h ? { h: p.h } : {}),
    ...(p.link ? { link: resolveLink(factors, p.link, where) } : {}),
    tier: p.tier ?? 'A',
    slis: slis.map((s) => s.id),
  };
  if (!panel.question) fail(where, 'missing question');
  if (!panel.title) fail(where, 'missing title');
  if (panel.link) { panel.links = [panel.link]; delete panel.link; }
  return panel;
}

export function parseDashboards(source, file = 'dashboards.yaml', model = DEFAULT_MODEL) {
  const { factors } = model;
  const doc = parseSource(source, file);
  checkKeys(doc, ['dashboards'], file);
  if (!Array.isArray(doc.dashboards)) fail(file, 'needs a `dashboards` list');
  const known = new Set([...VARIABLE_NAMES, ...Object.keys(TEXTBOX_VARIABLES)]);
  const defs = doc.dashboards.map((d, i) => {
    const where = `${file} dashboards[${i}]${d?.uid ? ` (${d.uid})` : ''}`;
    checkKeys(d, DASHBOARD_KEYS, where);
    for (const k of ['uid', 'title', 'description']) if (typeof d[k] !== 'string' || !d[k]) fail(where, `missing "${k}"`);
    if (!TIERS.includes(d.tier)) fail(where, `tier must be one of ${TIERS.join(', ')}`);
    if (!Array.isArray(d.variables)) fail(where, 'missing "variables"');
    for (const v of d.variables) if (!known.has(v)) fail(where, `unknown variable "${v}"`);
    if (!Array.isArray(d.panels) || !d.panels.length) fail(where, 'missing "panels"');
    const sections = [{ panels: d.panels.map((p, j) => buildPanel(d, p, `${where} panels[${j}]`, model)) }];
    for (const [k, s] of (d.sections ?? []).entries()) {
      checkKeys(s, SECTION_KEYS, `${where} sections[${k}]`);
      sections.push({
        title: s.title,
        collapsed: Boolean(s.collapsed),
        panels: s.panels.map((p, j) => buildPanel(d, p, `${where} sections[${k}].panels[${j}]`, model)),
      });
    }
    return {
      uid: d.uid,
      title: d.title,
      description: d.description,
      tier: d.tier,
      tags: d.tags ?? [],
      variables: d.variables,
      sections,
    };
  });
  for (const key of ['uid', 'title']) {
    const vals = defs.map((d) => d[key]);
    const dup = vals.find((v, i) => vals.indexOf(v) !== i);
    if (dup) fail(file, `duplicate dashboard ${key} "${dup}"`);
  }
  for (const f of Object.values(factors)) if (!defs.some((d) => d.uid === f.dashboard)) fail(file, `factor dashboard ${f.dashboard} is not defined`);
  checkSchema('dashboards', doc, file);
  return defs;
}

export { DRILLDOWN_UID };

// Runs every validation stage for the definition set in `dir` without writing anything or touching the
// network (OBS-037). Schema problems of both files are all reported; otherwise the first problem found.
export function validateDefinitions(dir = DEFINITIONS_DIR) {
  const files = { slis: 'slis.yaml', dashboards: 'dashboards.yaml' };
  const sources = {};
  const issues = [];
  for (const [key, name] of Object.entries(files)) {
    try {
      sources[key] = readDefinition(dir, name);
    } catch (e) {
      issues.push(...e.issues);
    }
  }
  if (issues.length) return { issues };

  // Schema stage first, so a malformed file yields every structural error at once.
  const docs = {};
  for (const [key, name] of Object.entries(files)) {
    try {
      docs[key] = parseSource(sources[key], name);
    } catch (e) {
      issues.push(...e.issues);
      continue;
    }
    try {
      issues.push(...schemaIssues(key, docs[key], name));
    } catch (e) {
      issues.push({ file: name, path: '', message: `cannot check schema: ${e.message}` });
    }
  }
  if (issues.length) return { issues };

  try {
    const { slis, dashboards, factors } = loadDefinitions(dir);
    const panels = dashboards.reduce((n, d) => n + d.sections.reduce((m, s) => m + s.panels.length, 0), 0);
    return { issues, summary: { slis: slis.length, dashboards: dashboards.length, panels, factors: Object.keys(factors).length } };
  } catch (e) {
    if (!(e instanceof DefinitionError)) throw e;
    return { issues: e.issues.length ? e.issues : [{ file: '', path: '', message: e.message }] };
  }
}

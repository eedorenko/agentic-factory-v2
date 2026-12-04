import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { parseYaml, YamlError } from './yaml-lite.mjs';
import { expand, TemplateError, TEMPLATE_FUNCTIONS } from './templates.mjs';
import { parseSlis, parseDashboards, alertRulesYaml, DefinitionError, SLIS, FACTORS, DEFINITIONS_DIR, loadDefinitions } from './definitions.mjs';
import { join } from 'node:path';
import { validateSchema } from './schema-lite.mjs';

const FLEET = { filters: [], by: '' };
const SCOPED = { filters: ['workflow'], by: '' };

// ---------------------------------------------------------------- yaml-lite

test('yaml: scalars, nesting, sequences of mappings, flow collections and comments', () => {
  const doc = parseYaml([
    '# comment',
    'a: 1',
    'b: "two: 2"  # trailing comment',
    "c: 'it''s'",
    'd: [x, 1, true, null]',
    'e: {k: v, n: 0.5}',
    'list:',
    '  - id: A1',
    '    tags: [a, b]',
    '  - id: A2',
    '    nested:',
    '      deep: yes please',
    'plain:',
    '- one',
    '- two',
  ].join('\n'));
  assert.deepEqual(doc, {
    a: 1,
    b: 'two: 2',
    c: "it's",
    d: ['x', 1, true, null],
    e: { k: 'v', n: 0.5 },
    list: [{ id: 'A1', tags: ['a', 'b'] }, { id: 'A2', nested: { deep: 'yes please' } }],
    plain: ['one', 'two'],
  });
});

test('yaml: block scalars fold and keep newlines', () => {
  const doc = parseYaml(['folded: >-', '  one', '  two', '', '  three', 'literal: |', '  a', '  b', 'last: end'].join('\n'));
  assert.equal(doc.folded, 'one two\nthree');
  assert.equal(doc.literal, 'a\nb\n');
  assert.equal(doc.last, 'end');
});

test('yaml: values that look like comments or keys stay intact when quoted', () => {
  const doc = parseYaml('expr: "{{jobs result!=cancelled}} # not a comment"\nurl: "http://x/y"');
  assert.equal(doc.expr, '{{jobs result!=cancelled}} # not a comment');
  assert.equal(doc.url, 'http://x/y');
});

test('yaml: unsupported or malformed input fails loudly', () => {
  assert.throws(() => parseYaml('a: &anchor 1'), YamlError);
  assert.throws(() => parseYaml('a: 1\na: 2'), /duplicate key/);
  assert.throws(() => parseYaml('a:\n\t- b'), /tabs/);
  assert.throws(() => parseYaml('a: [1, 2'), YamlError);
  assert.throws(() => parseYaml('a: "open'), /unterminated/);
});

test('yaml: both definition files parse', () => {
  for (const f of ['slis.yaml', 'dashboards.yaml']) {
    const doc = parseYaml(readFileSync(join(DEFINITIONS_DIR, f), 'utf8'));
    assert.ok(Array.isArray(doc.slis ?? doc.dashboards), f);
  }
});

// ---------------------------------------------------------------- templates

test('templates: jobs, matchers and windows', () => {
  assert.equal(
    expand('{{jobs result=timed_out window=6h}}', FLEET),
    'sum(increase(gh_aw_job_duration_seconds_count{cicd_pipeline_task_run_result="timed_out"}[6h]))',
  );
  assert.equal(
    expand('{{jobs job=agent result!=cancelled}}', { ...SCOPED, window: '$slo_window' }),
    'sum(increase(gh_aw_job_duration_seconds_count{gh_aw_workflow_name=~"$workflow",gh_aw_job_name="agent",cicd_pipeline_task_run_result!="cancelled"}[$slo_window]))',
  );
});

test('templates: a call window beats the context window, which beats the default', () => {
  assert.match(expand('{{jobs}}', FLEET), /\[\$slo_window\]/);
  assert.match(expand('{{jobs}}', { ...FLEET, window: '$__range' }), /\[\$__range\]/);
  assert.match(expand('{{jobs window=1d}}', { ...FLEET, window: '$__range' }), /\[1d\]/);
});

test('templates: tokens carry the emitter token type; total_tokens adds cache writes, not cache reads', () => {
  assert.match(expand('{{tokens type=cache_read window=1d}}', FLEET), /gen_ai_token_type="input_cache_read"/);
  const total = expand('{{total_tokens window=1d}}', FLEET);
  assert.match(total, /gen_ai_token_type="input"/);
  assert.match(total, /gen_ai_token_type="output"/);
  assert.match(total, /gen_ai_token_type="input_cache_write"/);
  assert.ok(!total.includes('input_cache_read'));
  assert.throws(() => expand('{{tokens type=bogus}}', FLEET), TemplateError);
});

test('templates: ratio shows no data for a zero denominator and a real zero for a missing numerator', () => {
  const r = expand('{{ratio {{jobs result=success}} {{jobs}}}}', FLEET);
  assert.match(r, /\) > 0\)\) or \(\(\(/);
  assert.equal(r.split('> 0').length - 1, 2);
});

test('templates: ratio_strict shows no data for an absent numerator', () => {
  const r = expand('{{ratio_strict {{series creditsUsage}} {{series outputItems}}}}', FLEET);
  assert.match(r, /^\(sum\(increase\(gh_aw_ai_credits_usage_total/);
  assert.match(r, /\) > 0\)$/);
  assert.ok(!r.includes(' or '), 'no zero-fill branch');
  assert.equal(r.split('> 0').length - 1, 1);
});

test('templates: quoted fragments may carry arithmetic and nested calls', () => {
  const r = expand('{{ratio {{jobs window=1d}} "{{jobs window=7d}} / 7"}}', FLEET);
  assert.match(r, /\[1d\]/);
  assert.match(r, /\[7d\]\)\) \/ 7/);
});

test('templates: quantile wraps sum by (le) and groups by the context label', () => {
  assert.match(expand('{{quantile 0.95 job=agent}}', { ...SCOPED, by: 'gh_aw_workflow_name' }), /^histogram_quantile\(0\.95, sum by \(le, gh_aw_workflow_name\) \(increase\(gh_aw_job_duration_seconds_bucket\{/);
  assert.throws(() => expand('{{quantile 95}}', FLEET), /\(0, 1\)/);
  assert.throws(() => expand('{{quantile 0.5 metric=toolCalls}}', FLEET), /histogram/);
});

test('templates: fn=rate switches to the rate interval; per_hour scales it', () => {
  assert.equal(
    expand('{{per_hour {{outputs fn=rate by=output_type}}}}', SCOPED),
    'sum by (gh_aw_safe_output_type) (rate(gh_aw_workflow_output_items_total{gh_aw_workflow_name=~"$workflow"}[$__rate_interval])) * 3600',
  );
});

test('templates: or_zero only wraps at fleet level', () => {
  assert.match(expand('{{or_zero {{jobs}}}}', FLEET), /or vector\(0\)\)$/);
  assert.ok(!expand('{{or_zero {{jobs}}}}', { filters: [], by: 'gh_aw_workflow_name' }).includes('vector(0)'));
});

test('templates: errors name the problem', () => {
  assert.throws(() => expand('{{nope}}', FLEET), /unknown template function "nope"/);
  assert.throws(() => expand('{{jobs colour=red}}', FLEET), /unknown label "colour"/);
  assert.throws(() => expand('{{jobs', FLEET), /unbalanced/);
  assert.throws(() => expand('{{series bogusKey}}', FLEET), /unknown metric key/);
  assert.throws(() => expand('{{ratio {{jobs}}}}', FLEET), /2 positional/);
});

test('templates: the documented vocabulary is the implemented vocabulary', () => {
  const readme = readFileSync(join(DEFINITIONS_DIR, 'README.md'), 'utf8');
  for (const fn of TEMPLATE_FUNCTIONS) assert.ok(readme.includes(`{{${fn}`), `definitions/README.md documents {{${fn}}}`);
});

// ---------------------------------------------------------------- SLI schema validation

const sliDoc = (extra = '') => `factors:
  availability:
    label: Availability
    happy: x
    dashboard: gh-aw-slo-availability
slis:
  - id: A2
    factor: availability
    title: Timeout ratio
    definition: d
    unit: percentunit
    dir: max
    slo: 0.02
    amber: 0.04
    expr: "{{jobs}}"
${extra}`;

test('SLI schema: a minimal valid document loads', () => {
  const { slis } = parseSlis(sliDoc());
  assert.equal(slis.length, 1);
  assert.match(slis[0].expr({ filters: [], by: '' }), /^sum\(increase\(/);
});

test('SLI schema: rejects unknown fields, bad factors, bad directions and misplaced amber', () => {
  assert.throws(() => parseSlis(sliDoc('    colour: red\n')), /unknown field "colour"/);
  assert.throws(() => parseSlis(sliDoc().replace('factor: availability\n    title', 'factor: nope\n    title')), /unknown factor/);
  assert.throws(() => parseSlis(sliDoc().replace('dir: max', 'dir: up')), /dir must be/);
  assert.throws(() => parseSlis(sliDoc().replace('amber: 0.04', 'amber: 0.01')), /amber must lie beyond/);
  assert.throws(() => parseSlis(sliDoc().replace('expr: "{{jobs}}"', 'expr: "{{wat}}"')), /unknown template function/);
});

test('SLI schema: alert rules need a window when they guard on a job count', () => {
  const alert = '    alert:\n      name: X\n      for: 5m\n      severity: warning\n      summary: s\n      description: d\n      min_jobs: 5\n';
  assert.throws(() => parseSlis(sliDoc(alert)), /min_jobs needs a window/);
  assert.throws(() => parseSlis(sliDoc(alert.replace('warning', 'loud') + '      window: 1h\n')), /severity must be/);
  const ok = parseSlis(sliDoc(alert + '      window: 1h\n'));
  assert.match(alertRulesYaml(ok.slis), />= 5\)/);
});

test('SLI schema: ids and alert names are unique', () => {
  const dup = sliDoc().replace('slis:\n', 'slis:\n  - id: A2\n    factor: availability\n    title: t\n    definition: d\n    unit: short\n    informational: true\n    expr: "{{jobs}}"\n');
  assert.throws(() => parseSlis(dup), /duplicate SLI id A2/);
});

test('SLI schema: informational SLIs cannot carry an SLO or alert', () => {
  assert.throws(() => parseSlis(sliDoc().replace('dir: max', 'informational: true')), /informational SLIs have no "slo"/);
});

// ---------------------------------------------------------------- dashboard schema validation

const dashDoc = (panel, dash = '') => `dashboards:
${Object.values(FACTORS).map((f) => `  - uid: ${f.dashboard}
    title: ${f.dashboard}
    description: d
    tier: scan
    tags: []
    variables: [workflow, slo_window]
    filters: [workflow]
    window: $slo_window
    panels:
      - ${panel}
${dash}`).join('')}`;

test('dashboard schema: unknown SLI, viz, link, field and variable are rejected', () => {
  const good = '{viz: table, slis: [A2]}';
  assert.doesNotThrow(() => parseDashboards(dashDoc(good)));
  assert.throws(() => parseDashboards(dashDoc('{viz: table, slis: [ZZ9]}')), /unknown SLI ZZ9/);
  assert.throws(() => parseDashboards(dashDoc('{viz: pie, slis: [A2]}')), /viz must be/);
  assert.throws(() => parseDashboards(dashDoc('{viz: stat, slis: [A2], link: nowhere}')), /unknown link/);
  assert.throws(() => parseDashboards(dashDoc('{viz: table, slis: [A2], colour: red}')), /unknown field "colour"/);
  assert.throws(() => parseDashboards(dashDoc('{viz: table, slis: [A2], filters: [engine]}')), /not a variable/);
  assert.throws(() => parseDashboards(dashDoc(good).replace(/variables: \[workflow, slo_window\]/, 'variables: [workflow, bogus]')), /unknown variable "bogus"/);
});

test('dashboard schema: a panel needs targets or SLIs, a question and a title', () => {
  assert.throws(() => parseDashboards(dashDoc('{viz: table}')), /needs `targets` or `slis`/);
  assert.throws(() => parseDashboards(dashDoc('{viz: heatmap, title: h, slis: [A2], targets: [{expr: "{{jobs}}"}]}')), /missing question/);
  assert.throws(() => parseDashboards(dashDoc('{viz: heatmap, question: q, slis: [A2], targets: [{expr: "{{jobs}}"}]}')), /missing title/);
});

test('dashboard schema: every factor must have its scan dashboard', () => {
  const one = `dashboards:
  - uid: only-one
    title: t
    description: d
    tier: glance
    variables: [slo_window]
    panels:
      - {viz: stat, slis: [A2]}
`;
  assert.throws(() => parseDashboards(one), /factor dashboard .* is not defined/);
});

test('every SLI of the committed table is shown on a scan dashboard of its factor', () => {
  const dashboards = parseDashboards(readFileSync(join(DEFINITIONS_DIR, 'dashboards.yaml'), 'utf8'));
  for (const s of SLIS) {
    const scan = dashboards.find((d) => d.uid === FACTORS[s.factor].dashboard);
    const traced = scan.sections.flatMap((x) => x.panels).flatMap((p) => p.slis);
    assert.ok(traced.includes(s.id), `${s.id} appears on ${scan.uid}`);
  }
});

// ---------------------------------------------------------------- JSON Schemas

const schemaOf = (name) => JSON.parse(readFileSync(join(DEFINITIONS_DIR, '..', 'schemas', `${name}.schema.json`), 'utf8'));
const defsOf = (name) => parseYaml(readFileSync(join(DEFINITIONS_DIR, `${name}.yaml`), 'utf8'));

test('schemas validate the definition files and are Draft-07 documents with ids and versions', () => {
  for (const name of ['slis', 'dashboards']) {
    const schema = schemaOf(name);
    assert.equal(schema.$schema, 'http://json-schema.org/draft-07/schema#');
    assert.equal(schema.$id, `https://github.com/github/gh-aw/schemas/${name}.schema.json`);
    assert.match(schema.version, /^\d+\.\d+\.\d+$/);
    assert.deepEqual(validateSchema(schema, defsOf(name)), [], `${name}.yaml validates`);
  }
});

test('schemas validate: unknown or malformed fields in slis.yaml are rejected', () => {
  const schema = schemaOf('slis');
  const mutate = (fn) => { const d = structuredClone(defsOf('slis')); fn(d); return validateSchema(schema, d); };
  assert.match(mutate((d) => { d.slis[0].extra = 1; })[0], /unknown field "extra"/);
  assert.match(mutate((d) => { delete d.slis[0].slo; })[0], /missing "slo"/);
  assert.match(mutate((d) => { d.slis[0].id = 'a1'; })[0], /must match/);
  assert.match(mutate((d) => { d.slis[0].dir = 'up'; })[0], /must be one of/);
  assert.match(mutate((d) => { d.slis.find((s) => s.informational).slo = 1; })[0], /not allowed/);
  assert.match(mutate((d) => { d.slis.find((s) => s.alert?.min_jobs).alert.severity = 'fatal'; })[0], /must be one of/);
  assert.match(mutate((d) => { delete d.slis.find((s) => s.alert?.min_jobs).alert.window; })[0], /needs "window"/);
  assert.match(mutate((d) => { d.factors.availability.extra = 1; })[0], /unknown field/);
});

test('schemas validate: unknown or malformed fields in dashboards.yaml are rejected', () => {
  const schema = schemaOf('dashboards');
  const mutate = (fn) => { const d = structuredClone(defsOf('dashboards')); fn(d); return validateSchema(schema, d); };
  assert.match(mutate((d) => { d.dashboards[0].extra = 1; })[0], /unknown field "extra"/);
  assert.match(mutate((d) => { d.dashboards[1].panels[0].viz = 'gauge'; })[0], /must be one of/);
  assert.match(mutate((d) => { d.dashboards[0].tier = 'peek'; })[0], /must be one of/);
  assert.match(mutate((d) => { d.dashboards[1].variables.push('bogus'); })[0], /must be one of/);
  assert.match(mutate((d) => { delete d.dashboards[1].panels[0].slis; })[0], /matches none/);
  assert.match(mutate((d) => { d.dashboards[0].panels[1].w = 30; })[0], /must be <= 24/);
});

test('every field the loader accepts is declared in the schemas (and vice versa)', () => {
  const slis = schemaOf('slis').definitions;
  assert.deepEqual(Object.keys(slis.sli.properties).sort(), ['alert', 'amber', 'decimals', 'definition', 'dir', 'expr', 'factor', 'id', 'informational', 'integer', 'slo', 'suffix', 'title', 'unit']);
  assert.deepEqual(Object.keys(slis.alert.properties).sort(), ['description', 'for', 'min_jobs', 'min_jobs_where', 'name', 'severity', 'summary', 'window']);
  assert.deepEqual(Object.keys(slis.factor.properties).sort(), ['dashboard', 'happy', 'label']);
  const dash = schemaOf('dashboards').definitions;
  assert.deepEqual(Object.keys(dash.dashboard.properties).sort(), ['description', 'filters', 'panels', 'sections', 'tags', 'tier', 'title', 'uid', 'variables', 'window']);
  assert.deepEqual(Object.keys(dash.panel.properties).sort(), [
    'at', 'columns', 'decimals', 'filters', 'h', 'instant', 'link', 'mappings', 'max', 'min', 'note', 'overrides', 'question', 'slis', 'stack',
    'targets', 'text_mode', 'threshold_base', 'thresholds', 'tier', 'title', 'transformations', 'unit', 'viz', 'w',
  ]);
});

test('the loader rejects a definition that violates its schema even when the hand-written checks pass', () => {
  const doc = readFileSync(join(DEFINITIONS_DIR, 'slis.yaml'), 'utf8').replace('    suffix: "×"', '    suffix: 5');
  assert.throws(() => parseSlis(doc), /schema slis\.schema\.json/);
});

test('the schema rejects a dashboard uid that cannot name a file or a URL segment', () => {
  const doc = readFileSync(join(DEFINITIONS_DIR, 'dashboards.yaml'), 'utf8').replace('uid: gh-aw-slo-overview', 'uid: ../evil');
  assert.throws(() => parseDashboards(doc), /schema dashboards\.schema\.json/);
});

test('loadDefinitions reads a directory and DefinitionError carries file, path and message', () => {
  const { slis, dashboards } = loadDefinitions();
  assert.equal(slis.length, SLIS.length);
  assert.equal(dashboards.length, 7);
  const err = (() => { try { parseSlis(readFileSync(join(DEFINITIONS_DIR, 'slis.yaml'), 'utf8').replace('dir: max', 'dir: up')); } catch (e) { return e; } })();
  assert.ok(err instanceof DefinitionError);
  assert.equal(err.issues[0].file, 'slis.yaml');
  assert.match(err.issues[0].path, /slis\[\d+\]/);
  assert.match(err.issues[0].message, /dir must be/);
});

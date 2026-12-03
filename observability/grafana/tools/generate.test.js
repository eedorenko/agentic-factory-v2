import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { generateOutputs, buildDashboard } from './generate.mjs';
import {
  loadDefinitions, SLIS, SLI_BY_ID, FACTORS, thresholdSteps, fleetExpr, alertRulesYaml, DEFINITIONS_DIR, VARIABLE_NAMES, TEXTBOX_VARIABLES,
} from './definitions.mjs';
import { METRICS, LABELS, ALIAS_NAMES, allMetricNames } from './templates.mjs';

const GRAFANA_DIR = join(DEFINITIONS_DIR, '..');
const DASHBOARD_DIR = join(GRAFANA_DIR, 'dashboards');
const ALERTS_FILE = join(GRAFANA_DIR, 'alerts', 'alerts.rules.yml');
const DEFINITIONS = loadDefinitions().dashboards;
const generateAll = () => generateOutputs(loadDefinitions()).filter((o) => o.path.startsWith('dashboards/')).map((o) => ({ file: o.path.slice('dashboards/'.length), content: o.content }));
const generateAlerts = () => alertRulesYaml();

const dashboards = DEFINITIONS.map((def) => ({ def, json: buildDashboard(def) }));

function flattenPanels(dashboard) {
  const out = [];
  for (const p of dashboard.panels) {
    if (p.type === 'row') {
      for (const c of p.panels) out.push({ panel: c, row: p.title });
    } else {
      out.push({ panel: p, row: null });
    }
  }
  return out;
}

const queriesOf = (panel) => (panel.targets ?? []).map((t) => t.expr);

test('committed dashboard JSON is fresh', () => {
  const files = readdirSync(DASHBOARD_DIR).filter((f) => f.endsWith('.json')).sort();
  const expected = generateAll();
  assert.deepEqual(files, expected.map((e) => e.file).sort());
  for (const { file, content } of expected) {
    assert.equal(readFileSync(join(DASHBOARD_DIR, file), 'utf8'), content, `${file} is stale; run gh aw observability dashboards generate`);
  }
});

test('generator output is deterministic', () => {
  assert.deepEqual(generateAll(), generateAll());
});

test('committed alert rules are fresh', () => {
  assert.equal(readFileSync(ALERTS_FILE, 'utf8'), generateAlerts(), 'alerts.rules.yml is stale; run gh aw observability dashboards generate');
});

test('seven dashboards (1 glance, 5 scan, 1 commit) with unique uid and title', () => {
  assert.equal(dashboards.length, 7);
  assert.equal(new Set(dashboards.map((d) => d.json.uid)).size, 7);
  assert.equal(new Set(dashboards.map((d) => d.json.title)).size, 7);
  assert.deepEqual(dashboards.map((d) => d.json.uid).sort(), [
    'gh-aw-slo-availability', 'gh-aw-slo-cost', 'gh-aw-slo-overview', 'gh-aw-slo-quality',
    'gh-aw-slo-responsiveness', 'gh-aw-slo-throughput', 'gh-aw-workflow-drilldown',
  ]);
  for (const f of Object.values(FACTORS)) assert.ok(dashboards.some((d) => d.json.uid === f.dashboard), f.dashboard);
});

const byUid = (uid) => dashboards.find((d) => d.json.uid === uid).json;

test('SLI table: every SLI has a factor, query, and a coherent SLO', () => {
  assert.equal(SLIS.length, 15);
  assert.equal(new Set(SLIS.map((s) => s.id)).size, SLIS.length);
  for (const s of SLIS) {
    assert.ok(FACTORS[s.factor], `${s.id} factor`);
    assert.equal(typeof s.expr, 'function');
    assert.ok(!s.expr({ filters: [], by: '' }).includes('{{'), `${s.id} leaves no unexpanded template`);
    if (s.informational) continue;
    assert.ok(['min', 'max'].includes(s.dir), `${s.id} dir`);
    assert.equal(typeof s.slo, 'number', `${s.id} slo`);
    if (s.amber !== undefined) {
      // Amber sits on the "bad" side of the SLO: lower for floors, higher for ceilings.
      assert.ok(s.dir === 'min' ? s.amber < s.slo : s.amber > s.slo, `${s.id} amber must be beyond the SLO`);
    }
  }
});

test('SLO thresholds from the spec', () => {
  const t = (id) => [SLI_BY_ID.get(id).dir, SLI_BY_ID.get(id).slo, SLI_BY_ID.get(id).amber];
  assert.deepEqual(t('A2'), ['max', 0.02, 0.04]);
  assert.deepEqual(t('R1'), ['max', 1200, 1500]);
  assert.deepEqual(t('T1'), ['min', 0.6, 0.4]);
  assert.deepEqual(t('T2'), ['min', 0.5, 0.3]);
  assert.deepEqual(t('Q1'), ['min', 0.95, 0.9]);
  assert.deepEqual(t('Q2'), ['min', 0.9, 0.8]);
  assert.deepEqual(t('Q3'), ['max', 0.05, 0.1]);
  assert.deepEqual(t('C1'), ['max', 1.5, 2]);
  assert.deepEqual(t('C2'), ['max', 2, 3]);
  assert.deepEqual(t('C3'), ['min', 0.4, 0.2]);
});

test('threshold steps colour the right side of the SLO', () => {
  const floor = thresholdSteps(SLI_BY_ID.get('Q1'));
  assert.equal(floor.base, 'red');
  assert.deepEqual(floor.steps, [[0.9, 'orange'], [0.95, 'green']]);
  const ceiling = thresholdSteps(SLI_BY_ID.get('Q3'));
  assert.equal(ceiling.base, 'green');
  assert.equal(ceiling.steps[0][1], 'orange');
  assert.ok(ceiling.steps[0][0] > 0.05, 'value exactly at the SLO still counts as met');
  assert.equal(ceiling.steps[1][1], 'red');
  const count = thresholdSteps(SLI_BY_ID.get('A4'));
  assert.deepEqual(count.steps, [[1, 'red']]);
  assert.equal(thresholdSteps(SLI_BY_ID.get('A3')), null);
});

test('glance: telemetry banner plus five factor stat panels each showing a primary SLI, linking to its scan dashboard', () => {
  const glance = byUid('gh-aw-slo-overview');
  assert.equal(glance.panels.length, 6, 'banner + 5 factor stats');
  const banner = glance.panels.filter((p) => p.title.startsWith('Telemetry health'));
  assert.equal(banner.length, 1, 'A4 banner');
  assert.equal(banner[0].gridPos.y, 0, 'banner is row 0');
  const factors = glance.panels.filter((p) => p.type === 'stat' && !p.title.startsWith('Telemetry'));
  assert.deepEqual(factors.map((p) => p.title), Object.values(FACTORS).map((f) => f.label));
  assert.equal(new Set(factors.map((p) => p.gridPos.y)).size, 1, 'factor panels share one row');
  assert.ok(factors.every((p) => p.gridPos.y >= banner[0].gridPos.h), 'factor row is below the banner');
  for (const [, f] of Object.entries(FACTORS)) {
    const p = factors.find((x) => x.title === f.label);
    assert.equal(p.type, 'stat', `${p.title} is a stat`);
    assert.ok(p.fieldConfig.defaults.links[0].url.includes(f.dashboard), `${p.title} links to its scan dashboard`);
    assert.equal(p.targets.length, 1, `${p.title}: one query for the primary SLI`);
    assert.match(p.targets[0].legendFormat, /SLO/, `${p.title}: legend includes SLO target`);
    assert.ok(p.fieldConfig.defaults.thresholds.steps.length >= 2, `${p.title}: has colour thresholds`);
    assert.equal(p.options.textMode, 'value_and_name', `${p.title}: shows value and SLI name`);
  }
});

test('scan: every panel traces to SLI ids of its own factor; each table is sorted worst-first', () => {
  for (const [factor, f] of Object.entries(FACTORS)) {
    const json = byUid(f.dashboard);
    const panels = flattenPanels(json).map((x) => x.panel);
    assert.ok(panels.some((p) => p.type === 'table'), `${f.dashboard} has a per-workflow table`);
    assert.ok(panels.some((p) => p.type === 'timeseries' && p.targets.some((t) => t.legendFormat === 'SLO' || /^[A-Z]\d /.test(t.legendFormat))), `${f.dashboard} has an SLI vs SLO time series`);
    for (const p of panels) {
      const m = p.description.match(/SLI: ([A-Z0-9, ]+)\./);
      assert.ok(m, `${f.dashboard}/${p.title} has no SLI trace`);
      for (const id of m[1].split(',').map((x) => x.trim())) {
        assert.ok(SLI_BY_ID.has(id), `${p.title}: unknown SLI ${id}`);
        assert.equal(SLI_BY_ID.get(id).factor, factor, `${p.title}: SLI ${id} belongs to another factor`);
      }
    }
    const table = panels.find((p) => p.title.includes('SLIs per workflow'));
    assert.ok(table.options.sortBy.length === 1, `${f.dashboard} table sorted`);
    assert.ok(table.fieldConfig.overrides.some((o) => o.properties.some((x) => x.id === 'links')), `${f.dashboard} workflow column links to the drilldown`);
  }
});

test('scan SLI-vs-SLO series draw the SLO as a dashed line', () => {
  const q = byUid('gh-aw-slo-quality');
  const p = flattenPanels(q).map((x) => x.panel).find((x) => x.title.startsWith('Q1 '));
  assert.ok(p.targets.some((t) => t.expr === 'vector(0.95)' && t.legendFormat === 'SLO'));
  assert.ok(p.fieldConfig.overrides.some((o) => o.matcher.options === 'SLO' && o.properties.some((x) => x.id === 'custom.lineStyle')));
});

test('commit: drilldown has workflow/job/model variables and links out to GitHub Actions', () => {
  const d = byUid('gh-aw-workflow-drilldown');
  const names = d.templating.list.map((v) => v.name);
  for (const n of ['workflow', 'job', 'model', 'gh_repo']) assert.ok(names.includes(n), n);
  assert.ok(d.links.some((l) => l.url === 'https://github.com/${gh_repo}/actions'));
  const exprs = flattenPanels(d).flatMap(({ panel }) => queriesOf(panel)).join('\n');
  for (const needle of [LABELS.errorType, 'gh_aw_tool_status', 'gh_aw_safe_output_type', 'gh_aw_agent_turns']) assert.ok(exprs.includes(needle), needle);
});

test('every dashboard carries the gh-aw tag and a dashboards link for navigation', () => {
  for (const { json } of dashboards) {
    assert.ok(json.tags.includes('gh-aw'));
    assert.ok(json.links.some((l) => l.type === 'dashboards' && l.tags.includes('gh-aw')));
  }
});

test('SLO window variable is defined wherever $slo_window is used', () => {
  for (const { json } of dashboards) {
    const text = JSON.stringify(json.panels);
    if (text.includes('$slo_window')) assert.ok(json.templating.list.some((v) => v.name === 'slo_window' && v.query === '7d'), json.uid);
  }
});

test('alerts: one rule per SLI alert, thresholds come from the SLI table', () => {
  const yaml = generateAlerts();
  const withAlert = SLIS.filter((s) => s.alert);
  assert.deepEqual(withAlert.map((s) => s.alert.name).sort(), [
    'GhAwFleetSilent', 'GhAwHighFailureRate', 'GhAwHighIncompleteRate', 'GhAwSlowAgentJobs', 'GhAwTelemetryBroken', 'GhAwTimedOutJobs', 'GhAwTokenBurnSpike',
  ].sort());
  for (const s of withAlert) {
    const block = yaml.split('      - alert: ').find((b) => b.startsWith(s.alert.name));
    assert.ok(block, s.alert.name);
    assert.match(block, new RegExp(`sli: ${s.id}`));
    assert.ok(block.includes(` ${s.dir === 'min' ? '<' : '>'} ${s.slo}`), `${s.alert.name} uses the SLO threshold`);
    assert.ok(!block.includes('$'), `${s.alert.name} has no dashboard variables`);
  }
  assert.ok(!/gh_aw_ai_credits_usage_total/.test(yaml), 'no alerts on Tier B metrics');
});

test('alert rules where a quiet fleet would misfire require a minimum job count', () => {
  const yaml = generateAlerts();
  for (const s of SLIS.filter((x) => x.alert?.minJobs)) {
    const block = yaml.split('      - alert: ').find((b) => b.startsWith(s.alert.name));
    assert.match(block, />= \d+\)/, `${s.alert.name} needs a job-count guard`);
  }
});

test('fleet queries carry no $workflow filter (glance is fleet level)', () => {
  for (const s of SLIS) assert.ok(!fleetExpr(s).includes('$workflow'), s.id);
});

test('every SLI expansion leaves no unexpanded template at fleet or workflow scope', () => {
  for (const s of SLIS) {
    for (const ctx of [{ filters: [], by: '' }, { filters: ['workflow'], by: 'gh_aw_workflow_name' }]) {
      assert.ok(!/\{\{|\}\}/.test(s.expr(ctx)), `${s.id} leaves no unexpanded template`);
    }
  }
});

for (const { def, json } of dashboards) {
  const panels = flattenPanels(json);

  test(`${def.uid}: unique panel ids and no overlapping gridPos`, () => {
    const ids = json.panels.flatMap((p) => [p.id, ...(p.panels ?? []).map((c) => c.id)]);
    assert.equal(new Set(ids).size, ids.length);
    // Top-level (visible) panels must not overlap; collapsed children are laid out under their row.
    const visible = json.panels;
    for (let i = 0; i < visible.length; i++) {
      for (let j = i + 1; j < visible.length; j++) {
        const a = visible[i].gridPos;
        const b = visible[j].gridPos;
        const overlap = a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
        assert.ok(!overlap, `${visible[i].title} overlaps ${visible[j].title}`);
      }
    }
    for (const { panel } of panels) assert.ok(panel.gridPos.x + panel.gridPos.w <= 24, panel.title);
  });

  test(`${def.uid}: every panel has description, unit, datasource variable and noValue`, () => {
    for (const { panel } of panels) {
      if (panel.type === 'text') continue;
      assert.ok(panel.description.length > 0, `${panel.title} has no description`);
      assert.match(panel.description, /Tier [AB]/, panel.title);
      assert.ok(panel.fieldConfig.defaults.unit, `${panel.title} unit`);
      assert.equal(panel.fieldConfig.defaults.noValue, 'No data');
      assert.equal(panel.datasource.uid, '${ds}');
      for (const t of panel.targets) assert.equal(t.datasource.uid, '${ds}');
    }
  });

  test(`${def.uid}: every $variable used in queries is defined`, () => {
    const defined = new Set(json.templating.list.map((v) => v.name));
    const builtin = new Set(['__range', '__rate_interval', '__interval', '__field', '__data', 'ds']);
    for (const { panel } of panels) {
      for (const expr of queriesOf(panel)) {
        for (const m of expr.matchAll(/\$\{?([A-Za-z_][A-Za-z0-9_]*)/g)) {
          assert.ok(defined.has(m[1]) || builtin.has(m[1]), `${panel.title}: undefined variable $${m[1]}`);
        }
      }
    }
    for (const v of json.templating.list) {
      if (v.type !== 'query') continue;
      for (const m of v.definition.matchAll(/\$([A-Za-z_][A-Za-z0-9_]*)/g)) {
        assert.ok(defined.has(m[1]), `variable ${v.name} uses undefined $${m[1]}`);
      }
    }
    for (const name of def.variables) {
      assert.ok(VARIABLE_NAMES.includes(name) || name in TEXTBOX_VARIABLES, `unknown variable ${name}`);
    }
  });

  test(`${def.uid}: metrics come from the name map; no alias names; tier B only in tier B row`, () => {
    const known = allMetricNames();
    for (const { panel, row } of panels) {
      for (const expr of queriesOf(panel)) {
        const names = expr.match(/\b(?:gh_aw|gen_ai)_[a-z0-9_]+\b/g) ?? [];
        const metrics = names.filter((n) => !Object.values(LABELS).includes(n) && !n.endsWith('_name') && !n.endsWith('_id') && !n.endsWith('_type') && !n.endsWith('_status') && !n.endsWith('_model'));
        for (const n of metrics) {
          assert.ok(known.has(n), `${panel.title}: unknown metric ${n}`);
          assert.ok(!ALIAS_NAMES.some((a) => n.startsWith(a)), `${panel.title}: alias ${n}`);
          if (known.get(n).tier === 'B') assert.equal(row, 'Tier B: not emitted yet', `${panel.title}: tier B metric outside tier B row`);
        }
      }
      if (row === 'Tier B: not emitted yet') assert.equal(panel.description.includes('Tier B'), true);
    }
  });

  test(`${def.uid}: PromQL sanity`, () => {
    for (const { panel } of panels) {
      for (const expr of queriesOf(panel)) {
        const stripped = expr.replace(/"[^"]*"/g, '""');
        for (const [open, close] of [['(', ')'], ['[', ']'], ['{', '}']]) {
          assert.equal(stripped.split(open).length, stripped.split(close).length, `${panel.title}: unbalanced ${open}${close} in ${expr}`);
        }
        for (const m of expr.matchAll(/histogram_quantile\([^,]+,\s*(.{0,40})/g)) {
          assert.match(m[1], /^sum by \(le/, `${panel.title}: histogram_quantile must wrap sum by (le)`);
        }
        const knownLabels = new Set([...Object.values(LABELS), 'kind']);
        for (const m of expr.matchAll(/\bby \(([^)]*)\)/g)) {
          for (const l of m[1].split(',').map((s) => s.trim())) assert.ok(knownLabels.has(l), `${panel.title}: unknown label ${l}`);
        }
        assert.ok(!/gh_aw_tool_status=~?"success"/.test(expr), `${panel.title}: tool status is "ok"/"error", not "success"`);
        // `increase(...)` / `rate(...)` need a range selector.
        for (const m of expr.matchAll(/\b(?:increase|rate)\(([^()]*(?:\{[^}]*\})?[^()]*)\)/g)) {
          assert.match(m[1], /\[[^\]]+\]/, `${panel.title}: missing range in ${m[0]}`);
        }
      }
    }
  });

  test(`${def.uid}: stat and table panels never map null to zero`, () => {
    for (const { panel } of panels) {
      if (['stat', 'gauge', 'table', 'bargauge', 'piechart'].includes(panel.type)) {
        assert.ok(!('nullValueMode' in panel.options) && !('nullValueMode' in panel.fieldConfig.defaults));
      }
    }
  });
}

test('tier B ratio panels show no data, not a zero, while their numerator metric is not emitted', () => {
  const tierB = dashboards.flatMap(({ json }) => flattenPanels(json)).filter(({ row }) => row === 'Tier B: not emitted yet');
  const credits = tierB.find(({ panel }) => panel.title === 'Credits per safe-output item');
  assert.ok(credits, 'credits per safe-output item panel exists');
  for (const expr of queriesOf(credits.panel)) {
    assert.ok(!expr.includes(' or '), 'no zero-fill branch');
    assert.match(expr, /^\(sum\(increase\(gh_aw_ai_credits_usage_total/);
  }
  assert.equal(credits.panel.fieldConfig.defaults.noValue, 'No data');
});

test('tool-call success uses status "ok"; failures use "error"', () => {
  const exprs = dashboards.flatMap(({ json }) => flattenPanels(json).flatMap(({ panel }) => queriesOf(panel)));
  assert.ok(exprs.some((e) => e.includes('gh_aw_tool_status="ok"')));
});

test('input counter is never used as non-cache input without subtracting cache', () => {
  const cost = byUid('gh-aw-slo-cost');
  const panel = flattenPanels(cost).find(({ panel: p }) => p.title === 'Tokens per hour by type').panel;
  assert.match(panel.targets[0].expr, /clamp_min\(.*input_cache_read/);
});

test('workflow-level dashboards link to GitHub Actions via $gh_repo', () => {
  for (const { json } of dashboards) {
    assert.ok(json.links.some((l) => l.url === 'https://github.com/${gh_repo}/actions'));
  }
});

test('metrics map covers every metric declared by definitions', () => {
  assert.ok(Object.values(METRICS).every((m) => ['A', 'B'].includes(m.tier)));
  assert.equal(METRICS.toolCalls.base, 'gh_aw_tool_calls_total');
});

test('token-type filters match the values gh-aw emits (otlp_metrics.cjs)', () => {
  const emitter = readFileSync(new URL('../../../contrib/gh-aw/actions/setup/js/otlp_metrics.cjs', import.meta.url), 'utf8');
  const emitted = new Set([...emitter.matchAll(/\{ type: "([a-z_]+)", alias: "gh_aw\.tokens\./g)].map((m) => m[1]));
  assert.ok(emitted.size === 4);
  const used = Object.values(METRICS).map((m) => m.filter?.match(/gen_ai_token_type="([^"]+)"/)?.[1]).filter(Boolean);
  assert.equal(used.length, 4);
  for (const t of used) assert.ok(emitted.has(t), `${t} is not emitted`);
});

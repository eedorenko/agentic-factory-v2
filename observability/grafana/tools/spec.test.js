import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const spec = readFileSync(join(here, '..', '..', '..', 'specs', 'grafana-dashboards-spec.md'), 'utf8');
const testSources = ['definitions.test.js', 'generate.test.js'].map((f) => readFileSync(join(here, f), 'utf8')).join('\n');

const section = (heading, next) => {
  const start = spec.indexOf(heading);
  assert.ok(start >= 0, `spec has ${heading}`);
  const end = next ? spec.indexOf(next, start) : spec.length;
  return spec.slice(start, end);
};

test('spec follows the gh-aw spec format: frontmatter, metadata, abstract, status, numbered contents, change log', () => {
  assert.match(spec, /^---\ntitle: .+\ndescription: .+\nsidebar:\n  order: \d+\n---\n/);
  for (const field of ['Version', 'Status', 'Editors', 'Publication Date']) assert.match(spec, new RegExp(`\\*\\*${field}\\*\\*: .+`), field);
  assert.match(spec, /\*\*Status\*\*: Working Draft/);
  for (const h of ['## Abstract', '## Status of This Document', '## Table of Contents', '## Change Log']) assert.ok(spec.includes(h), h);
  const numbered = [
    'Introduction', 'Conformance', 'Terminology', 'Data Model', 'Processing Model', 'Dashboard Specification',
    'Alert Rules', 'Command Line Interface', 'Security Considerations', 'Compliance Testing', 'References',
  ];
  numbered.forEach((name, i) => assert.ok(spec.includes(`## ${i + 1}. ${name}`), `section ${i + 1} ${name}`));
});

test('spec table of contents links resolve to headings', () => {
  const toc = section('## Table of Contents', '---');
  for (const [, anchor] of toc.matchAll(/\]\(#([^)]+)\)/g)) {
    const found = [...spec.matchAll(/^#{2,3} (.+)$/gm)].some(([, title]) => title.toLowerCase().replace(/[^a-z0-9 -]/g, '').replace(/ /g, '-') === anchor);
    assert.ok(found, `#${anchor} has a heading`);
  }
});

test('spec requirement ids are stable, sequential and each appears in the compliance checklist', () => {
  const defined = [...spec.matchAll(/^- \*\*(OBS-\d{3})\*\*:/gm)].map((m) => m[1]);
  assert.ok(defined.length >= 25, 'normative requirements are defined');
  assert.equal(new Set(defined).size, defined.length, 'no duplicate requirement ids');
  const checklist = section('### 10.2 Compliance Checklist', '## 11.');
  for (const id of defined) assert.ok(checklist.includes(`| ${id} `), `${id} is in the compliance checklist`);
  const nums = [...new Set(defined)].map((id) => Number(id.slice(4))).sort((a, b) => a - b);
  nums.forEach((n, i) => assert.equal(n, i + 1, `requirement ids have no gaps (missing OBS-${String(i + 1).padStart(3, '0')})`));
});

test('spec test matrix: every listed test exists, and every checklist test id is defined', () => {
  const matrix = section('### 10.1 Test Requirements', '### 10.2');
  const rows = [...matrix.matchAll(/^\| (T-OBS-\d{3}) \| ([^|]+) \| [^|]+ \| `([^`]+)` \|$/gm)];
  assert.ok(rows.length >= 20, 'matrix has test rows');
  const ids = new Set();
  for (const [, id, , needle] of rows) {
    ids.add(id);
    assert.ok(testSources.includes(needle), `${id}: no test title contains "${needle}"`);
  }
  assert.equal(ids.size, rows.length, 'test ids are unique');
  const checklist = section('### 10.2 Compliance Checklist', '## 11.');
  for (const [, id] of checklist.matchAll(/\| (T-OBS-\d{3}) \|/g)) assert.ok(ids.has(id), `checklist cites undefined ${id}`);
});

test('spec compliance matrix covers every requirement it cites in section 10.1', () => {
  const matrix = section('### 10.1 Test Requirements', '### 10.2');
  const checklist = section('### 10.2 Compliance Checklist', '## 11.');
  for (const [, reqs] of matrix.matchAll(/^\| T-OBS-\d{3} \| ([^|]+) \|/gm)) {
    for (const id of reqs.split(',').map((s) => s.trim())) assert.ok(checklist.includes(`| ${id} `), `${id} cited by the matrix is in the checklist`);
  }
});

test('spec SLO table matches slis.yaml', async () => {
  const { SLIS } = await import('./definitions.mjs');
  const table = section('### 6.2 Happiness Factors, SLIs and SLOs', '### 6.3');
  for (const s of SLIS) assert.ok(table.includes(`${s.id} `), `${s.id} is in the spec's SLI table`);
  assert.equal(SLIS.length, [...table.matchAll(/\| [A-Z]\d [^|]+\|/g)].length, 'spec lists exactly the SLIs of slis.yaml');
});

test('spec alert table matches the alerts in slis.yaml', async () => {
  const { SLIS } = await import('./definitions.mjs');
  const alerts = section('## 7. Alert Rules', '## 8.');
  const named = SLIS.filter((s) => s.alert);
  for (const s of named) assert.match(alerts, new RegExp(`\`${s.alert.name}\` \\| ${s.id} \\|`), `${s.alert.name} row`);
  assert.equal([...alerts.matchAll(/^\| `GhAw/gm)].length, named.length);
});

test('spec frames observability as monitoring (in scope) and troubleshooting (out of scope), with all tiers in monitoring', () => {
  const intro = section('### 1.1 Purpose', '### 1.2');
  assert.match(intro, /two dimensions/);
  assert.match(intro, /\*\*Measuring and monitoring\*\*/);
  assert.match(intro, /\*\*Troubleshooting\*\*, done with \*\*logs and traces\*\*/);
  assert.match(intro, /covers the first dimension only/);
  assert.match(intro, /out of scope/);
  for (const tier of ['Glance', 'Scan', 'Commit']) assert.match(intro, new RegExp(`\\| \\*\\*${tier}\\*\\* \\| Monitoring \\|`), `${tier} is a monitoring tier`);
  assert.doesNotMatch(intro, /\| Troubleshooting \|/, 'no tier is mapped to troubleshooting');
  assert.ok(spec.includes('learn.microsoft.com/en-us/azure/iot-edge/how-to-observability'), 'Azure IoT Edge reference is cited');
  assert.match(intro, /happiness factors, SLIs and SLOs/);
});

test('spec scopes every command under `gh aw observability dashboards`', () => {
  for (const verb of ['generate', 'validate', 'import']) {
    assert.ok(!new RegExp(`gh aw observability ${verb}\\b`).test(spec), `no unscoped "gh aw observability ${verb}"`);
    assert.ok(spec.includes(`gh aw observability dashboards ${verb}`), `dashboards ${verb} is defined`);
  }
});

test('spec section 4.3 names both JSON Schemas, and the published schema files exist', async () => {
  const s43 = section('### 4.3 JSON Schemas', '## 5.');
  const { existsSync } = await import('node:fs');
  for (const name of ['slis.schema.json', 'dashboards.schema.json']) {
    assert.ok(s43.includes(`\`${name}\``), `${name} is named in section 4.3`);
    assert.ok(existsSync(join(here, '..', 'schemas', name)), `${name} is published`);
  }
  assert.ok(section('## 8.', '## 9.').includes('schemas/slis.schema.json'), 'section 8.6 lists the embedded schemas');
});

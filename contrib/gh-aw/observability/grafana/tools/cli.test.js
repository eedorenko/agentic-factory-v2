import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createServer } from 'node:http';
import { cpSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { run } from './cli.mjs';
import { DEFINITIONS_DIR } from './definitions.mjs';

const GRAFANA_DIR = join(DEFINITIONS_DIR, '..');
const tmp = () => mkdtempSync(join(tmpdir(), 'gh-aw-cli-'));

// Runs the command in-process; resolves to { code, out, err }.
async function cli(args, { env = {}, cwd } = {}) {
  let out = '';
  let err = '';
  const code = await run(args, {
    stdout: { write: (s) => { out += s; } },
    stderr: { write: (s) => { err += s; } },
    env,
    cwd: cwd ?? process.cwd(),
    timeoutMs: 2000,
  });
  return { code, out, err };
}

const snapshot = (dir) => {
  const files = {};
  const walk = (d, rel = '') => {
    for (const e of readdirSync(d, { withFileTypes: true })) {
      const p = join(d, e.name);
      if (e.isDirectory()) walk(p, `${rel}${e.name}/`);
      else files[`${rel}${e.name}`] = readFileSync(p, 'utf8');
    }
  };
  if (existsSync(dir)) walk(dir);
  return files;
};

// A definition set copied to a temp dir, with one file edited.
function customDefinitions(edit) {
  const dir = tmp();
  for (const f of ['slis.yaml', 'dashboards.yaml']) cpSync(join(DEFINITIONS_DIR, f), join(dir, f));
  if (edit) {
    const [file, from, to] = edit;
    writeFileSync(join(dir, file), readFileSync(join(dir, file), 'utf8').replace(from, to));
  }
  return dir;
}

// A stand-in for Grafana that records every request.
async function fakeGrafana({ failUid, token = 'secret-token-123', hostile = false } = {}) {
  const requests = [];
  const folders = [];
  const dashboards = new Map();
  const server = createServer((req, res) => {
    let body = '';
    req.on('data', (c) => { body += c; });
    req.on('end', () => {
      requests.push({ method: req.method, url: req.url, auth: req.headers.authorization, body });
      const send = (status, json) => { res.writeHead(status, { 'content-type': 'application/json' }); res.end(JSON.stringify(json)); };
      if (req.headers.authorization !== `Bearer ${token}`) return send(401, { message: 'unauthorized' });
      if (req.url.startsWith('/api/folders') && req.method === 'GET') return send(200, folders);
      if (req.url === '/api/folders' && req.method === 'POST') {
        const f = { uid: `f${folders.length + 1}`, title: JSON.parse(body).title };
        folders.push(f);
        return send(200, f);
      }
      if (req.url === '/api/dashboards/db') {
        const { dashboard, folderUid } = JSON.parse(body);
        if (dashboard.uid === failUid) return send(500, { message: hostile ? `bad token ${token}` : 'boom' });
        dashboards.set(dashboard.uid, { dashboard, folderUid });
        return send(200, { status: 'success', uid: dashboard.uid });
      }
      if (req.url === '/api/ds/query') {
        const { queries } = JSON.parse(body);
        if (queries[0].expr.includes('gh_aw_otlp_export_failures_total')) return send(200, { results: { A: { error: 'parse error' } } });
        if (queries[0].expr.includes('gh_aw_ai_credits_usage_total')) return send(200, { results: { A: { frames: [] } } });
        return send(200, { results: { A: { frames: [{ data: { values: [[1]] } }] } } });
      }
      if (req.url.startsWith('/api/datasources/proxy/uid/')) return send(200, { data: ['gh_aw_job_duration_seconds_count'] });
      return send(404, { message: 'not found' });
    });
  });
  await new Promise((r) => server.listen(0, '127.0.0.1', r));
  return { url: `http://127.0.0.1:${server.address().port}`, requests, folders, dashboards, close: () => new Promise((r) => server.close(r)) };
}

const importEnv = { GRAFANA_TOKEN: 'secret-token-123' };

test('cli: every invocation prints the experimental notice on stderr, never on stdout', async () => {
  for (const args of [['dashboards', 'validate'], ['dashboards', 'generate', '--check'], ['dashboards', 'import', '--dry-run'], ['dashboards'], ['dashboards', 'nope']]) {
    const { out, err } = await cli(args);
    assert.match(err, /^Experimental: gh aw observability/m, args.join(' '));
    assert.ok(!out.includes('Experimental: gh aw observability'), `${args.join(' ')} wrote the notice to stdout`);
  }
});

test('cli: the group and every subcommand help begin with "Experimental:"', async () => {
  const group = await cli(['dashboards', '--help']);
  assert.equal(group.code, 0);
  assert.match(group.out, /^Experimental:/);
  for (const cmd of ['generate', 'validate', 'import']) {
    const help = await cli(['dashboards', cmd, '--help']);
    assert.equal(help.code, 0, cmd);
    assert.match(help.out, /^Experimental:/, cmd);
    assert.match(group.out, new RegExp(`${cmd}\\s+Experimental:`), `group help lists ${cmd} as experimental`);
  }
  assert.match((await cli(['--help'])).err, /^Experimental: gh aw observability|Experimental: tools/m);
});

test('cli: dashboards provides exactly generate, validate and import; the observability group defines none directly', async () => {
  for (const verb of ['generate', 'validate', 'import']) {
    const direct = await cli([verb]);
    assert.equal(direct.code, 2, `unscoped ${verb} is a usage error`);
  }
  const unknown = await cli(['dashboards', 'publish']);
  assert.equal(unknown.code, 2);
  const group = await cli(['dashboards', '--help']);
  assert.deepEqual([...group.out.matchAll(/^  (\w+)\s+Experimental:/gm)].map((m) => m[1]), ['generate', 'validate', 'import']);
});

test('cli: exit codes are 0 on success, 1 on a definition or generation failure, 2 on a usage error', async () => {
  assert.equal((await cli(['dashboards', 'validate'])).code, 0);
  assert.equal((await cli(['dashboards', 'validate', '--definitions', customDefinitions(['slis.yaml', 'dir: max', 'dir: up'])])).code, 1);
  assert.equal((await cli(['dashboards', 'generate', '--definitions', customDefinitions(['slis.yaml', 'dir: max', 'dir: up']), '--output', tmp()])).code, 1);
  assert.equal((await cli(['dashboards', 'validate', '--bogus'])).code, 2);
  assert.equal((await cli(['dashboards', 'generate', '--force'])).code, 2);
  assert.equal((await cli(['dashboards', 'validate', '--definitions'])).code, 2);
  assert.equal((await cli(['dashboards', 'validate', '--definitions', join(tmp(), 'missing')])).code, 1);
});

test('cli: every subcommand accepts --definitions and the default is the embedded set', async () => {
  const dir = customDefinitions();
  assert.equal((await cli(['dashboards', 'validate', '--definitions', dir])).code, 0);
  assert.equal((await cli(['dashboards', 'generate', '--definitions', dir, '--output', tmp()])).code, 0);
  assert.equal((await cli(['dashboards', 'import', '--definitions', dir, '--dry-run'])).code, 0);
  const embedded = await cli(['dashboards', 'import', '--dry-run']);
  assert.equal(embedded.out.trim().split('\n').length, 7);
});

test('cli: generate output equals the committed golden files, and --check agrees', async () => {
  const out = tmp();
  assert.equal((await cli(['dashboards', 'generate', '--output', out])).code, 0);
  const generated = snapshot(out);
  const golden = { ...snapshot(join(GRAFANA_DIR, 'dashboards')), };
  const expected = Object.fromEntries(Object.entries(golden).map(([k, v]) => [`dashboards/${k}`, v]));
  expected['alerts/alerts.rules.yml'] = readFileSync(join(GRAFANA_DIR, 'alerts', 'alerts.rules.yml'), 'utf8');
  assert.deepEqual(generated, expected);
  const check = await cli(['dashboards', 'generate', '--check', '--output', GRAFANA_DIR]);
  assert.equal(check.code, 0, check.err);
});

test('cli: the default --output is module-relative, not the working directory', async () => {
  const cwd = tmp();
  const { code, err } = await cli(['dashboards', 'generate', '--check'], { cwd });
  assert.equal(code, 0, err);
  assert.deepEqual(snapshot(cwd), {});
});

test('cli: generate validates before writing and writes nothing when validation fails', async () => {
  const out = tmp();
  const { code } = await cli(['dashboards', 'generate', '--definitions', customDefinitions(['slis.yaml', 'dir: max', 'dir: up']), '--output', out]);
  assert.equal(code, 1);
  assert.deepEqual(snapshot(out), {});
});

test('cli: generate writes only its own files and deletes nothing; --check writes nothing', async () => {
  const out = tmp();
  mkdirSync(join(out, 'dashboards'));
  writeFileSync(join(out, 'dashboards', 'mine.json'), '{}');
  writeFileSync(join(out, 'notes.txt'), 'keep');
  await cli(['dashboards', 'generate', '--output', out]);
  assert.equal(readFileSync(join(out, 'dashboards', 'mine.json'), 'utf8'), '{}');
  assert.equal(readFileSync(join(out, 'notes.txt'), 'utf8'), 'keep');
  const before = snapshot(out);
  const check = await cli(['dashboards', 'generate', '--check', '--output', out]);
  assert.equal(check.code, 1);
  assert.match(check.err, /UNEXPECTED: dashboards\/mine\.json/);
  assert.deepEqual(snapshot(out), before);
  const empty = tmp();
  const missing = await cli(['dashboards', 'generate', '--check', '--output', empty]);
  assert.equal(missing.code, 1);
  assert.match(missing.err, /MISSING: dashboards\/gh-aw-slo-overview\.json/);
  assert.deepEqual(snapshot(empty), {});
});

test('cli: generate --check reports a stale file', async () => {
  const out = tmp();
  await cli(['dashboards', 'generate', '--output', out]);
  const file = join(out, 'alerts', 'alerts.rules.yml');
  writeFileSync(file, `${readFileSync(file, 'utf8')}# edited\n`);
  const check = await cli(['dashboards', 'generate', '--check', '--output', out]);
  assert.equal(check.code, 1);
  assert.match(check.err, /STALE: alerts\/alerts\.rules\.yml/);
});

test('cli: --init-definitions writes only slis.yaml and dashboards.yaml and never overwrites without --force', async () => {
  const dir = join(tmp(), 'defs');
  const first = await cli(['dashboards', 'generate', '--init-definitions', dir]);
  assert.equal(first.code, 0);
  assert.deepEqual(readdirSync(dir).sort(), ['dashboards.yaml', 'slis.yaml']);
  writeFileSync(join(dir, 'slis.yaml'), 'mine');
  const refused = await cli(['dashboards', 'generate', '--init-definitions', dir]);
  assert.equal(refused.code, 1);
  assert.equal(readFileSync(join(dir, 'slis.yaml'), 'utf8'), 'mine');
  assert.equal((await cli(['dashboards', 'generate', '--init-definitions', dir, '--force'])).code, 0);
  assert.equal(readFileSync(join(dir, 'slis.yaml'), 'utf8'), readFileSync(join(DEFINITIONS_DIR, 'slis.yaml'), 'utf8'));
  assert.equal((await cli(['dashboards', 'generate', '--init-definitions', dir, '--check'])).code, 2);
});

test('cli: validate is read-only, prints a summary, and reports every schema error in both files', async () => {
  const ok = await cli(['dashboards', 'validate']);
  assert.equal(ok.code, 0);
  assert.match(ok.out, /15 SLIs, 7 dashboards, 48 panels/);

  const dir = customDefinitions(['slis.yaml', 'dir: max', 'dir: up']);
  writeFileSync(join(dir, 'dashboards.yaml'), readFileSync(join(dir, 'dashboards.yaml'), 'utf8').replace('tier: glance', 'tier: nope'));
  const before = snapshot(dir);
  const bad = await cli(['dashboards', 'validate', '--definitions', dir]);
  assert.equal(bad.code, 1);
  assert.match(bad.err, /^slis\.yaml: .+schema slis\.schema\.json/m);
  assert.match(bad.err, /^dashboards\.yaml: .+schema dashboards\.schema\.json/m);
  assert.deepEqual(snapshot(dir), before, 'validate wrote nothing');

  const json = await cli(['dashboards', 'validate', '--definitions', dir, '--json']);
  assert.equal(json.code, 1);
  const issues = JSON.parse(json.out);
  assert.ok(issues.length >= 2);
  for (const i of issues) assert.deepEqual(Object.keys(i).sort(), ['file', 'message', 'path']);
  assert.equal(JSON.parse((await cli(['dashboards', 'validate', '--json'])).out).length, 0);
});

test('cli: validate rejects cross-field errors with file and location, and a template typo at both scopes', async () => {
  const dir = customDefinitions(['slis.yaml', 'expr: "{{quantile 0.95 job=agent}}"', 'expr: "{{wat}}"']);
  const r = await cli(['dashboards', 'validate', '--definitions', dir]);
  assert.equal(r.code, 1);
  assert.match(r.err, /^slis\.yaml: .*unknown template function "wat"/m);
  const missingFile = await cli(['dashboards', 'validate', '--definitions', tmp()]);
  assert.equal(missingFile.code, 1);
  assert.match(missingFile.err, /^slis\.yaml: .*cannot read/m);
});

test('cli: import --dry-run lists uid, title and folder and makes no network request', async () => {
  const grafana = await fakeGrafana();
  try {
    const r = await cli(['dashboards', 'import', '--url', grafana.url, '--datasource-uid', 'prom', '--folder', 'Ops', '--dry-run'], { env: importEnv });
    assert.equal(r.code, 0);
    assert.match(r.out, /^gh-aw-slo-overview\tgh-aw \/ SLO Overview\tOps$/m);
    assert.equal(grafana.requests.length, 0);
  } finally { await grafana.close(); }
});

test('cli: import creates the folder, imports every dashboard, points $ds at the data source, and is idempotent', async () => {
  const grafana = await fakeGrafana();
  try {
    const args = ['dashboards', 'import', '--url', grafana.url, '--datasource-uid', 'prom-uid'];
    const first = await cli(args, { env: importEnv });
    assert.equal(first.code, 0, first.err + first.out);
    assert.equal(grafana.dashboards.size, 7);
    assert.deepEqual(grafana.folders.map((f) => f.title), ['gh-aw']);
    for (const { dashboard, folderUid } of grafana.dashboards.values()) {
      assert.equal(folderUid, 'f1');
      assert.deepEqual(dashboard.templating.list.find((v) => v.name === 'ds').current, { text: 'prom-uid', value: 'prom-uid' });
    }
    assert.equal(first.out.trim().split('\n').length, 7, 'one result line per dashboard');
    assert.match(first.out, new RegExp(`OK +gh-aw / SLO Overview -> ${grafana.url}/d/gh-aw-slo-overview`));
    const snapshotAfterFirst = JSON.stringify([...grafana.dashboards]);
    const second = await cli(args, { env: importEnv });
    assert.equal(second.code, 0);
    assert.equal(JSON.stringify([...grafana.dashboards]), snapshotAfterFirst);
    assert.equal(grafana.folders.length, 1, 'the folder is reused');
    const writes = grafana.requests.filter((r) => r.method !== 'GET');
    assert.ok(writes.every((r) => r.url === '/api/folders' || r.url === '/api/dashboards/db'), 'only the folder and dashboards are written');
    assert.ok(grafana.requests.filter((r) => r.url === '/api/dashboards/db').every((r) => JSON.parse(r.body).overwrite === true));
  } finally { await grafana.close(); }
});

test('cli: import reads GRAFANA_TOKEN from the environment only and never prints it', async () => {
  const grafana = await fakeGrafana({ failUid: 'gh-aw-slo-cost', hostile: true });
  try {
    const noFlag = await cli(['dashboards', 'import', '--url', grafana.url, '--datasource-uid', 'p', '--token', 'x'], { env: importEnv });
    assert.equal(noFlag.code, 2);
    const noToken = await cli(['dashboards', 'import', '--url', grafana.url, '--datasource-uid', 'p'], { env: {} });
    assert.equal(noToken.code, 2);
    assert.equal(grafana.requests.length, 0);
    const failing = await cli(['dashboards', 'import', '--url', grafana.url, '--datasource-uid', 'p'], { env: importEnv });
    assert.equal(failing.code, 1);
    for (const text of [failing.out, failing.err, noFlag.err, noToken.err]) {
      assert.ok(!text.includes('secret-token-123'), 'token leaked');
      assert.ok(!/authorization|bearer/i.test(text), 'Authorization header leaked');
    }
    assert.match(failing.out, /FAILED +gh-aw \/ SLO Cost efficiency/);
  } finally { await grafana.close(); }
});

test('cli: import validates and generates before the first request, and makes none when that fails', async () => {
  const grafana = await fakeGrafana();
  try {
    const bad = customDefinitions(['slis.yaml', 'dir: max', 'dir: up']);
    const r = await cli(['dashboards', 'import', '--url', grafana.url, '--datasource-uid', 'p', '--definitions', bad], { env: importEnv });
    assert.equal(r.code, 1);
    const emptyFrom = await cli(['dashboards', 'import', '--url', grafana.url, '--datasource-uid', 'p', '--from', tmp()], { env: importEnv });
    assert.equal(emptyFrom.code, 1);
    const from = tmp();
    mkdirSync(join(from, 'dashboards'));
    writeFileSync(join(from, 'dashboards', 'x.json'), '{not json');
    const notJson = await cli(['dashboards', 'import', '--url', grafana.url, '--datasource-uid', 'p', '--from', from], { env: importEnv });
    assert.equal(notJson.code, 1);
    assert.match(notJson.err, /x\.json: not valid JSON/);
    assert.equal(grafana.requests.length, 0);
  } finally { await grafana.close(); }
});

test('cli: import --from imports the dashboards/*.json files of a directory instead of generating', async () => {
  const grafana = await fakeGrafana();
  try {
    const from = tmp();
    cpSync(join(GRAFANA_DIR, 'dashboards'), join(from, 'dashboards'), { recursive: true });
    for (const f of readdirSync(join(from, 'dashboards')).slice(1)) rmSync(join(from, 'dashboards', f));
    const r = await cli(['dashboards', 'import', '--url', grafana.url, '--datasource-uid', 'p', '--from', from], { env: importEnv });
    assert.equal(r.code, 0);
    assert.equal(grafana.dashboards.size, 1);
    assert.equal((await cli(['dashboards', 'import', '--from', from, '--definitions', from, '--dry-run'])).code, 2);
  } finally { await grafana.close(); }
});

test('cli: import contacts only the --url host, refuses non-loopback http, and attempts every dashboard', async () => {
  const refused = await cli(['dashboards', 'import', '--url', 'http://grafana.example.com', '--datasource-uid', 'p'], { env: importEnv });
  assert.equal(refused.code, 2);
  assert.match(refused.err, /allow-insecure-http/);
  assert.equal((await cli(['dashboards', 'import', '--url', 'ftp://x', '--datasource-uid', 'p'], { env: importEnv })).code, 2);
  assert.equal((await cli(['dashboards', 'import', '--url', 'https://user:pw@x', '--datasource-uid', 'p'], { env: importEnv })).code, 2);

  const grafana = await fakeGrafana({ failUid: 'gh-aw-slo-availability' });
  try {
    const r = await cli(['dashboards', 'import', '--url', grafana.url, '--datasource-uid', 'p'], { env: importEnv });
    assert.equal(r.code, 1, 'exit 1 if any dashboard failed');
    assert.equal(grafana.dashboards.size, 6, 'the other dashboards were still attempted');
    assert.equal(r.out.trim().split('\n').filter((l) => l.startsWith('FAILED')).length, 1);
    assert.equal(r.out.trim().split('\n').length, 7);
    assert.ok(grafana.requests.every((q) => q.url.startsWith('/api/')), 'only the Grafana API is contacted');
  } finally { await grafana.close(); }
});

test('cli: import applies a request timeout', async () => {
  const server = createServer(() => {});
  await new Promise((r) => server.listen(0, '127.0.0.1', r));
  try {
    const url = `http://127.0.0.1:${server.address().port}`;
    const started = Date.now();
    const r = await cli(['dashboards', 'import', '--url', url, '--datasource-uid', 'p'], { env: importEnv });
    assert.equal(r.code, 1);
    assert.match(r.err, /timed out/);
    assert.ok(Date.now() - started < 10000);
  } finally {
    server.closeAllConnections();
    await new Promise((r) => server.close(r));
  }
});

test('cli: import --verify exits 1 on a query ERROR, does not treat NO DATA as an error, and writes nothing extra', async () => {
  const grafana = await fakeGrafana();
  try {
    const r = await cli(['dashboards', 'import', '--url', grafana.url, '--datasource-uid', 'p', '--verify'], { env: importEnv });
    assert.equal(r.code, 1);
    assert.match(r.out, /^ERROR .*telemetry/im);
    assert.match(r.out, /NO DATA +B .*\(expected: Tier B\)/);
    assert.match(r.out, /Summary: \d+ OK, \d+ NO DATA, [1-9]\d* ERROR/);
    assert.match(r.out, /present +A +gh_aw_job_duration_seconds_count/);
    const writes = grafana.requests.filter((q) => q.method !== 'GET' && !['/api/ds/query', '/api/folders', '/api/dashboards/db'].includes(q.url));
    assert.deepEqual(writes, []);
  } finally { await grafana.close(); }
  assert.equal((await cli(['dashboards', 'import', '--dry-run', '--verify'])).code, 2);
});

test('smoke-test: refuses plain http to a non-loopback host unless --allow-insecure-http is passed', () => {
  const script = new URL('./smoke-test.mjs', import.meta.url).pathname;
  const env = { PATH: process.env.PATH, GRAFANA_URL: 'http://grafana.example.invalid', GRAFANA_TOKEN: 'secret-token', PROM_DS_UID: 'p' };
  const r = spawnSync(process.execPath, [script, '--no-import'], { env, encoding: 'utf8', timeout: 10000 });
  assert.equal(r.status, 1);
  assert.match(r.stderr, /refusing plain http to grafana\.example\.invalid/);
  assert.ok(!r.stderr.includes('secret-token') && !r.stdout.includes('secret-token'));
});

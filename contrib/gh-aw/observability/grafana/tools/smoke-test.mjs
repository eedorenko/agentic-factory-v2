// Human-run smoke test against a live Grafana and Prometheus. Imports the committed dashboards into a
// test folder and runs every panel and variable query through Grafana's /api/ds/query. It is a
// validation tool, not part of `gh aw observability dashboards`, which provides the same check as
// `dashboards import --verify`.
//
//   GRAFANA_URL=https://<host> GRAFANA_TOKEN=<service-account-token> PROM_DS_UID=<uid> \
//     node observability/grafana/tools/smoke-test.mjs [--no-import] [--folder "gh-aw (test)"] [--allow-insecure-http]
//
// Plain http is accepted only for loopback hosts unless --allow-insecure-http is passed, so the
// token never crosses a cleartext link to a remote host by default. Exit code is non-zero when a
// query returns ERROR; NO DATA is reported but is not an error. Zero dependencies; Node 18+.
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const DASH_DIR = join(dirname(fileURLToPath(import.meta.url)), '..', 'dashboards');
const LOOPBACK = /^(localhost|127(\.\d{1,3}){3}|\[?::1\]?)$/i;
const TIMEOUT_MS = 30000;

const { GRAFANA_URL, GRAFANA_TOKEN, PROM_DS_UID } = process.env;
const args = process.argv.slice(2);
const folderTitle = args.includes('--folder') ? args[args.indexOf('--folder') + 1] : 'gh-aw (test)';

if (!GRAFANA_URL || !GRAFANA_TOKEN || !PROM_DS_UID) {
  console.error('Set GRAFANA_URL, GRAFANA_TOKEN and PROM_DS_UID.');
  process.exit(2);
}

function baseUrl(raw) {
  let url;
  try { url = new URL(raw); } catch { throw new Error('GRAFANA_URL is not a valid URL'); }
  if (!['http:', 'https:'].includes(url.protocol)) throw new Error('GRAFANA_URL must be an http or https URL');
  if (url.username || url.password) throw new Error('GRAFANA_URL must not contain credentials');
  if (url.protocol === 'http:' && !LOOPBACK.test(url.hostname) && !args.includes('--allow-insecure-http')) {
    throw new Error(`refusing plain http to ${url.host}; use https or pass --allow-insecure-http`);
  }
  return `${url.origin}${url.pathname}`.replace(/\/+$/, '');
}

const redact = (text) => String(text).split(GRAFANA_TOKEN).join('***');

async function api(base, path, init = {}) {
  let res;
  try {
    res = await fetch(base + path, {
      ...init,
      redirect: 'manual',
      signal: AbortSignal.timeout(TIMEOUT_MS),
      headers: { Authorization: `Bearer ${GRAFANA_TOKEN}`, 'Content-Type': 'application/json', 'ngrok-skip-browser-warning': '1' },
    });
  } catch (e) {
    throw new Error(redact(`${init.method ?? 'GET'} ${path}: ${e.name === 'TimeoutError' ? 'timed out' : (e.cause?.code ?? e.message)}`));
  }
  const text = await res.text();
  if (res.status >= 300) throw new Error(redact(`${init.method ?? 'GET'} ${path} -> ${res.status}: ${text.slice(0, 200).replace(/\s+/g, ' ')}`));
  try { return JSON.parse(text); } catch { return text; }
}

const substitute = (expr) => expr
  .replace(/\$\{?__range\}?/g, '7d')
  .replace(/\$\{?__rate_interval\}?/g, '5m')
  .replace(/\$\{?slo_window\}?/g, '7d')
  .replace(/\$\{?price_[a-z_]+\}?/g, '0')
  .replace(/\$\{?(workflow|job|engine|model|result)\}?/g, '.*');

async function runQuery(base, expr) {
  const now = Date.now();
  const body = {
    from: String(now - 7 * 24 * 3600 * 1000),
    to: String(now),
    queries: [{ refId: 'A', datasource: { type: 'prometheus', uid: PROM_DS_UID }, expr: substitute(expr), instant: true, range: false, intervalMs: 60000, maxDataPoints: 100 }],
  };
  try {
    const r = (await api(base, '/api/ds/query', { method: 'POST', body: JSON.stringify(body) })).results?.A;
    if (r?.error) return { status: 'ERROR', detail: String(r.error).slice(0, 200) };
    const frames = r?.frames ?? [];
    const rows = frames.reduce((n, f) => n + (f.data?.values?.[0]?.length ?? 0), 0);
    return rows > 0 ? { status: 'OK', detail: `${frames.length} series` } : { status: 'NO DATA', detail: '' };
  } catch (e) {
    return { status: 'ERROR', detail: e.message };
  }
}

try {
  const base = baseUrl(GRAFANA_URL);
  const dashboards = readdirSync(DASH_DIR).filter((f) => f.endsWith('.json')).sort().map((f) => JSON.parse(readFileSync(join(DASH_DIR, f), 'utf8')));

  if (!args.includes('--no-import')) {
    const folders = await api(base, '/api/folders?limit=1000');
    const found = Array.isArray(folders) ? folders.find((f) => f.title === folderTitle) : undefined;
    const folderUid = found?.uid ?? (await api(base, '/api/folders', { method: 'POST', body: JSON.stringify({ title: folderTitle }) })).uid;
    for (const d of dashboards) {
      const dashboard = structuredClone(d);
      const ds = dashboard.templating.list.find((v) => v.name === 'ds');
      if (ds) ds.current = { text: PROM_DS_UID, value: PROM_DS_UID };
      await api(base, '/api/dashboards/db', { method: 'POST', body: JSON.stringify({ dashboard, folderUid, overwrite: true, message: 'smoke-test' }) });
      console.log(`imported ${d.title} -> ${base}/d/${d.uid}`);
    }
  }

  const rows = [];
  for (const d of dashboards) {
    for (const v of d.templating.list.filter((x) => x.type === 'query')) {
      const m = v.definition.match(/label_values\(([^,]+(?:\{[^}]*\})?),\s*([a-z_]+)\)/);
      const r = m ? await runQuery(base, `count by (${m[2]}) (${m[1]})`) : { status: 'ERROR', detail: `cannot parse ${v.definition}` };
      rows.push({ dashboard: d.title, panel: `variable $${v.name}`, tier: '-', ...r });
    }
    for (const p of d.panels.flatMap((x) => (x.type === 'row' ? x.panels : [x]))) {
      const tier = /Tier B/.test(p.description ?? '') ? 'B' : 'A';
      for (const t of p.targets ?? []) {
        rows.push({ dashboard: d.title, panel: p.title + (p.targets.length > 1 ? ` [${t.refId}]` : ''), tier, ...(await runQuery(base, t.expr)) });
      }
    }
  }

  console.log('\nStatus   Tier  Dashboard / Panel');
  for (const r of rows) {
    console.log(`${r.status.padEnd(8)} ${r.tier.padEnd(5)} ${r.dashboard} / ${r.panel}${r.detail ? ` - ${r.detail}` : ''}${r.status === 'NO DATA' && r.tier === 'B' ? ' (expected: Tier B)' : ''}`);
  }
  const count = (s) => rows.filter((r) => r.status === s).length;
  console.log(`\nSummary: ${count('OK')} OK, ${count('NO DATA')} NO DATA, ${count('ERROR')} ERROR`);
  process.exit(count('ERROR') ? 1 : 0);
} catch (e) {
  console.error(redact(e.message));
  process.exit(1);
}

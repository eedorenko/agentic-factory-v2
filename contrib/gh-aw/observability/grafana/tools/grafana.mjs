// Minimal Grafana HTTP client for `dashboards import` (spec section 8.4 and 8.5).
// Contacts only the host of the base URL, applies a request timeout, never follows redirects, and
// keeps the token out of every message it produces (OBS-038, OBS-041).
import { allMetricNames } from './templates.mjs';

export class GrafanaError extends Error {}

const LOOPBACK = /^(localhost|127(\.\d{1,3}){3}|\[?::1\]?)$/i;

// Returns the base URL without a trailing slash, or throws GrafanaError for a URL the command refuses.
export function checkBaseUrl(raw, { allowInsecureHttp = false } = {}) {
  let url;
  try {
    url = new URL(raw);
  } catch {
    throw new GrafanaError('--url is not a valid URL');
  }
  if (!['http:', 'https:'].includes(url.protocol)) throw new GrafanaError('--url must be an http or https URL');
  if (url.username || url.password) throw new GrafanaError('--url must not contain credentials');
  if (url.protocol === 'http:' && !LOOPBACK.test(url.hostname) && !allowInsecureHttp) {
    throw new GrafanaError(`refusing plain http to ${url.host}; use https or pass --allow-insecure-http`);
  }
  return `${url.origin}${url.pathname}`.replace(/\/+$/, '');
}

export function createClient({ baseUrl, token, timeoutMs = 30000 }) {
  const redact = (text) => (token ? String(text).split(token).join('***') : String(text));

  async function api(path, init = {}) {
    let res;
    try {
      res = await fetch(baseUrl + path, {
        ...init,
        redirect: 'manual',
        signal: AbortSignal.timeout(timeoutMs),
        headers: {
          Authorization: `Bearer ${token}`,
          'Content-Type': 'application/json',
          // Lets requests through the ngrok interstitial.
          'ngrok-skip-browser-warning': '1',
        },
      });
    } catch (e) {
      const reason = e.name === 'TimeoutError' ? `timed out after ${timeoutMs} ms` : (e.cause?.code ?? e.message);
      throw new GrafanaError(redact(`${init.method ?? 'GET'} ${path}: ${reason}`));
    }
    const text = await res.text();
    if (res.status >= 300) {
      const detail = res.status < 400 ? 'unexpected redirect (not followed)' : text.slice(0, 200).replace(/\s+/g, ' ');
      throw new GrafanaError(redact(`${init.method ?? 'GET'} ${path} -> ${res.status}: ${detail}`));
    }
    try {
      return JSON.parse(text);
    } catch {
      return text;
    }
  }

  return { api, baseUrl };
}

export async function ensureFolder(client, title) {
  const folders = await client.api('/api/folders?limit=1000');
  const found = Array.isArray(folders) ? folders.find((f) => f.title === title) : undefined;
  if (found) return found.uid;
  return (await client.api('/api/folders', { method: 'POST', body: JSON.stringify({ title }) })).uid;
}

// The dashboard with its `ds` variable pointing at the chosen Prometheus data source.
export function withDatasource(dashboard, datasourceUid) {
  const copy = structuredClone(dashboard);
  const ds = copy.templating?.list?.find((v) => v.name === 'ds');
  if (ds) ds.current = { text: datasourceUid, value: datasourceUid };
  return copy;
}

// Overwrites by uid, so a second run with the same inputs leaves Grafana unchanged (OBS-039).
export async function importDashboard(client, dashboard, { folderUid, datasourceUid }) {
  await client.api('/api/dashboards/db', {
    method: 'POST',
    body: JSON.stringify({ dashboard: withDatasource(dashboard, datasourceUid), folderUid, overwrite: true, message: 'gh aw observability dashboards import' }),
  });
  return `${client.baseUrl}/d/${dashboard.uid}`;
}

// ---------------------------------------------------------------- verify (section 8.5)

// Substitute dashboard variables so queries can run outside the dashboard UI.
export function substituteVariables(expr) {
  return expr
    .replace(/\$\{?__range\}?/g, '7d')
    .replace(/\$\{?__rate_interval\}?/g, '5m')
    .replace(/\$\{?slo_window\}?/g, '7d')
    .replace(/\$\{?price_[a-z_]+\}?/g, '0')
    .replace(/\$\{?(workflow|job|engine|model|result)\}?/g, '.*');
}

export async function runQuery(client, datasourceUid, expr) {
  const now = Date.now();
  const body = {
    from: String(now - 7 * 24 * 3600 * 1000),
    to: String(now),
    queries: [{ refId: 'A', datasource: { type: 'prometheus', uid: datasourceUid }, expr: substituteVariables(expr), instant: true, range: false, intervalMs: 60000, maxDataPoints: 100 }],
  };
  try {
    const res = await client.api('/api/ds/query', { method: 'POST', body: JSON.stringify(body) });
    const r = res.results?.A;
    if (r?.error) return { status: 'ERROR', detail: String(r.error).slice(0, 200) };
    const frames = r?.frames ?? [];
    const rows = frames.reduce((n, f) => n + (f.data?.values?.[0]?.length ?? 0), 0);
    return rows > 0 ? { status: 'OK', detail: `${frames.length} series` } : { status: 'NO DATA', detail: '' };
  } catch (e) {
    return { status: 'ERROR', detail: e.message };
  }
}

// Runs every variable and panel query of the dashboards; resolves to one row per query.
export async function verifyQueries(client, datasourceUid, dashboards) {
  const rows = [];
  for (const dashboard of dashboards) {
    for (const v of dashboard.templating.list.filter((x) => x.type === 'query')) {
      // label_values(metric{...}, label) -> series selector query on the metric
      const m = v.definition.match(/label_values\(([^,]+(?:\{[^}]*\})?),\s*([a-z_]+)\)/);
      const r = m ? await runQuery(client, datasourceUid, `count by (${m[2]}) (${m[1]})`) : { status: 'ERROR', detail: `cannot parse ${v.definition}` };
      rows.push({ dashboard: dashboard.title, panel: `variable $${v.name}`, tier: '-', ...r });
    }
    const panels = dashboard.panels.flatMap((p) => (p.type === 'row' ? p.panels : [p]));
    for (const p of panels) {
      const tier = /Tier B/.test(p.description ?? '') ? 'B' : 'A';
      for (const t of p.targets ?? []) {
        const r = await runQuery(client, datasourceUid, t.expr);
        rows.push({ dashboard: dashboard.title, panel: p.title + (p.targets.length > 1 ? ` [${t.refId}]` : ''), tier, ...r });
      }
    }
  }
  return rows;
}

export const formatRows = (rows) => [
  'Status   Tier  Dashboard / Panel',
  ...rows.map((r) => `${r.status.padEnd(8)} ${r.tier.padEnd(5)} ${r.dashboard} / ${r.panel}${r.detail ? ` - ${r.detail}` : ''}${r.status === 'NO DATA' && r.tier === 'B' ? ' (expected: Tier B)' : ''}`),
];

export const summarize = (rows) => {
  const s = { ok: 0, 'NO DATA': 0, ERROR: 0 };
  for (const r of rows) s[r.status === 'OK' ? 'ok' : r.status]++;
  return `Summary: ${s.ok} OK, ${s['NO DATA']} NO DATA, ${s.ERROR} ERROR`;
};

// Metric names (Appendix A.1) present in the data source; null when the list cannot be read.
export async function metricNameCheck(client, datasourceUid) {
  let present;
  try {
    const res = await client.api(`/api/datasources/proxy/uid/${encodeURIComponent(datasourceUid)}/api/v1/label/__name__/values`);
    present = (res.data ?? []).filter((n) => /^(gh_aw_|gen_ai_)/.test(n));
  } catch {
    return null;
  }
  const known = allMetricNames();
  return {
    lines: [...known].map(([n, { tier }]) => `${present.includes(n) ? 'present' : 'MISSING'}  ${tier}  ${n}`),
    extra: present.filter((n) => !known.has(n)),
  };
}

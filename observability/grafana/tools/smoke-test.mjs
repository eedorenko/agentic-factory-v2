// Human-run smoke test against a live Grafana and Prometheus. Imports the committed dashboards into a
// test folder and runs every panel and variable query through Grafana's /api/ds/query.
// It is a thin wrapper over the same code as `dashboards import --verify` (grafana.mjs).
//
//   GRAFANA_URL=https://<host> GRAFANA_TOKEN=<service-account-token> PROM_DS_UID=<uid> \
//     node observability/grafana/tools/smoke-test.mjs [--no-import] [--folder "gh-aw (test)"] [--allow-insecure-http]
//
// Plain http is accepted only for loopback hosts unless --allow-insecure-http is passed, so the
// token never crosses a cleartext link to a remote host by default.
//
// Exit code is non-zero when any query returns an ERROR. NO DATA is reported but is not an
// error (Tier B panels are expected to have none). Zero dependencies; Node 18+.
import { readFileSync, readdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  GrafanaError, checkBaseUrl, createClient, ensureFolder, importDashboard, verifyQueries, formatRows, summarize, metricNameCheck,
} from './grafana.mjs';

const DASH_DIR = join(dirname(fileURLToPath(import.meta.url)), '..', 'dashboards');

const { GRAFANA_URL, GRAFANA_TOKEN, PROM_DS_UID } = process.env;
const args = process.argv.slice(2);
const folderTitle = args.includes('--folder') ? args[args.indexOf('--folder') + 1] : 'gh-aw (test)';
const doImport = !args.includes('--no-import');

if (!GRAFANA_URL || !GRAFANA_TOKEN || !PROM_DS_UID) {
  console.error('Set GRAFANA_URL, GRAFANA_TOKEN and PROM_DS_UID.');
  process.exit(2);
}

try {
  const client = createClient({ baseUrl: checkBaseUrl(GRAFANA_URL, { allowInsecureHttp: args.includes('--allow-insecure-http') }), token: GRAFANA_TOKEN });
  const dashboards = readdirSync(DASH_DIR).filter((f) => f.endsWith('.json')).sort().map((f) => JSON.parse(readFileSync(join(DASH_DIR, f), 'utf8')));

  if (doImport) {
    const folderUid = await ensureFolder(client, folderTitle);
    for (const d of dashboards) console.log(`imported ${d.title} -> ${await importDashboard(client, d, { folderUid, datasourceUid: PROM_DS_UID })}`);
  }

  const rows = await verifyQueries(client, PROM_DS_UID, dashboards);
  console.log(`\n${formatRows(rows).join('\n')}`);
  const names = await metricNameCheck(client, PROM_DS_UID);
  if (names) {
    console.log('\nName map check (metrics expected by the dashboards):');
    for (const l of names.lines) console.log(l);
    if (names.extra.length) console.log(`\nOther gh_aw_* / gen_ai_* series in Prometheus (not used): ${names.extra.join(', ')}`);
  }
  console.log(`\n${summarize(rows)}`);
  process.exit(rows.some((r) => r.status === 'ERROR') ? 1 : 0);
} catch (e) {
  if (!(e instanceof GrafanaError)) throw e;
  console.error(e.message);
  process.exit(1);
}

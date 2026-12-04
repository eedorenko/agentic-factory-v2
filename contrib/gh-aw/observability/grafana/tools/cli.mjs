// Reference implementation of `gh aw observability dashboards` (specs/grafana-dashboards-spec.md, section 8).
// The Go command in gh-aw is compared against this one (OBS-034). Invoked here as:
//
//   node observability/grafana/tools/cli.mjs dashboards generate [--definitions <dir>] [--output <dir>] [--check]
//   node observability/grafana/tools/cli.mjs dashboards generate --init-definitions <dir> [--force]
//   node observability/grafana/tools/cli.mjs dashboards validate [--definitions <dir>] [--json]
//   GRAFANA_TOKEN=... node observability/grafana/tools/cli.mjs dashboards import --url <url> --datasource-uid <uid> [...]
//
// A leading `observability` word is accepted, so the arguments after `gh aw` work unchanged.
// Exit codes: 0 success, 1 validation, generation or import failure, 2 usage error (OBS-033).
import { parseArgs } from 'node:util';
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync, copyFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { DEFINITIONS_DIR, DefinitionError, loadDefinitions, validateDefinitions } from './definitions.mjs';
import { generateOutputs } from './generate.mjs';
import {
  GrafanaError, checkBaseUrl, createClient, ensureFolder, importDashboard, verifyQueries, formatRows, summarize, metricNameCheck,
} from './grafana.mjs';

// Resolved from this module, not the working directory, so the prototype never writes outside its own tree.
const DEFAULT_OUTPUT = resolve(DEFINITIONS_DIR, '..');
const DEFAULT_FOLDER = 'gh-aw';
const DEFINITION_FILES = ['slis.yaml', 'dashboards.yaml'];

class UsageError extends Error {}

const GROUP_HELP = `Experimental: tools for observing gh-aw workflows.

Usage: gh aw observability <topic> ...

Topics:
  dashboards   Experimental: build and publish Grafana dashboards and alert rules
`;

const DASHBOARDS_HELP = `Experimental: build and publish Grafana dashboards and alert rules from SLI definitions.

Usage: gh aw observability dashboards <command> [flags]

Commands:
  generate   Experimental: build dashboards and alert rules from definitions
  validate   Experimental: check definitions without writing anything
  import     Experimental: push generated dashboards to a Grafana instance

Every command accepts --definitions <dir> (default: the embedded definition set).
Exit codes: 0 success, 1 validation, generation or import failure, 2 usage error.
`;

const HELP = {
  generate: `Experimental: build dashboards and alert rules from definitions.

Usage:
  gh aw observability dashboards generate [--definitions <dir>] [--output <dir>] [--check]
  gh aw observability dashboards generate --init-definitions <dir> [--force]

Flags:
  --definitions <dir>       Directory containing slis.yaml and dashboards.yaml (default: embedded set)
  --output <dir>            Directory for dashboards/*.json and alerts/alerts.rules.yml (default: the observability/grafana directory containing this tool)
  --check                   Write nothing; exit 1 if a generated file differs, is missing or is unexpected
  --init-definitions <dir>  Write the embedded slis.yaml and dashboards.yaml into <dir>, then exit
  --force                   With --init-definitions, overwrite existing files
`,
  validate: `Experimental: check definitions without writing anything.

Usage: gh aw observability dashboards validate [--definitions <dir>] [--json]

Flags:
  --definitions <dir>  Directory containing slis.yaml and dashboards.yaml (default: embedded set)
  --json               Print errors as a JSON array of {file, path, message} on standard output
`,
  import: `Experimental: push generated dashboards to a Grafana instance.

Usage:
  GRAFANA_TOKEN=<service-account-token> \\
  gh aw observability dashboards import --url <grafana-url> --datasource-uid <uid> \\
    [--folder <title>] [--definitions <dir>] [--from <dir>] [--dry-run] [--verify] [--allow-insecure-http]

Flags:
  --url <url>              Grafana base URL (default: $GRAFANA_URL)
  --datasource-uid <uid>   UID of the Prometheus data source (default: $PROM_DS_UID)
  --folder <title>         Folder to import into, created if absent (default: ${DEFAULT_FOLDER})
  --definitions <dir>      Directory containing slis.yaml and dashboards.yaml (default: embedded set)
  --from <dir>             Import the dashboards/*.json files already in <dir> instead of generating
  --dry-run                Print each dashboard uid, title and target folder; make no network request
  --verify                 After import, run every panel and variable query and report OK, NO DATA or ERROR
  --allow-insecure-http    Permit a non-loopback http:// URL

The token is read from the GRAFANA_TOKEN environment variable only.
`,
};

const OPTIONS = {
  generate: {
    definitions: { type: 'string' },
    output: { type: 'string' },
    check: { type: 'boolean' },
    'init-definitions': { type: 'string' },
    force: { type: 'boolean' },
  },
  validate: { definitions: { type: 'string' }, json: { type: 'boolean' } },
  import: {
    url: { type: 'string' },
    'datasource-uid': { type: 'string' },
    folder: { type: 'string' },
    definitions: { type: 'string' },
    from: { type: 'string' },
    'dry-run': { type: 'boolean' },
    verify: { type: 'boolean' },
    'allow-insecure-http': { type: 'boolean' },
  },
};

const line = (text = '') => `${text}\n`;

function formatIssue({ file, path, message }) {
  return path ? `${file}: ${path}: ${message}` : `${file}: ${message}`;
}

const issuesOf = (e) => (e instanceof DefinitionError && e.issues.length ? e.issues : [{ file: '', path: '', message: e.message }]);

function reportDefinitionError(e, io) {
  for (const issue of issuesOf(e)) io.stderr.write(line(formatIssue(issue).replace(/^: /, '')));
}

// ---------------------------------------------------------------- generate

function initDefinitions(dir, force, io) {
  const target = resolve(io.cwd, dir);
  const existing = DEFINITION_FILES.filter((f) => existsSync(join(target, f)));
  if (existing.length && !force) {
    io.stderr.write(line(`refusing to overwrite ${existing.map((f) => join(dir, f)).join(', ')}; pass --force to replace`));
    return 1;
  }
  mkdirSync(target, { recursive: true });
  for (const f of DEFINITION_FILES) {
    copyFileSync(join(DEFINITIONS_DIR, f), join(target, f));
    io.stdout.write(line(`wrote ${join(dir, f)}`));
  }
  return 0;
}

const readIfExists = (path) => (existsSync(path) ? readFileSync(path, 'utf8') : undefined);

function generate(flags, io) {
  if (flags['init-definitions'] !== undefined) {
    if (flags.definitions !== undefined || flags.output !== undefined || flags.check) {
      throw new UsageError('--init-definitions cannot be combined with --definitions, --output or --check');
    }
    return initDefinitions(flags['init-definitions'], flags.force, io);
  }
  if (flags.force) throw new UsageError('--force only applies to --init-definitions');

  let definitions;
  try {
    definitions = loadDefinitions(flags.definitions === undefined ? DEFINITIONS_DIR : resolve(io.cwd, flags.definitions));
  } catch (e) {
    if (!(e instanceof DefinitionError)) throw e;
    reportDefinitionError(e, io);
    return 1;
  }
  const outputs = generateOutputs(definitions);
  const outDir = resolve(io.cwd, flags.output ?? DEFAULT_OUTPUT);

  if (flags.check) {
    const problems = [];
    for (const { path, content } of outputs) {
      const existing = readIfExists(join(outDir, path));
      if (existing === undefined) problems.push(`MISSING: ${path}`);
      else if (existing !== content) problems.push(`STALE: ${path}`);
    }
    const expected = new Set(outputs.map((o) => o.path));
    const dashDir = join(outDir, 'dashboards');
    for (const f of existsSync(dashDir) ? readdirSync(dashDir).filter((n) => n.endsWith('.json')).sort() : []) {
      if (!expected.has(`dashboards/${f}`)) problems.push(`UNEXPECTED: dashboards/${f}`);
    }
    if (problems.length) {
      for (const p of problems) io.stderr.write(line(p));
      io.stderr.write(line('Run `gh aw observability dashboards generate` to regenerate.'));
      return 1;
    }
    io.stdout.write(line('dashboards and alerts are up to date'));
    return 0;
  }

  for (const { path, content } of outputs) {
    const file = join(outDir, path);
    mkdirSync(join(file, '..'), { recursive: true });
    writeFileSync(file, content);
    io.stdout.write(line(`wrote ${path}`));
  }
  return 0;
}

// ---------------------------------------------------------------- validate

function validate(flags, io) {
  const dir = flags.definitions === undefined ? DEFINITIONS_DIR : resolve(io.cwd, flags.definitions);
  const { issues, summary } = validateDefinitions(dir);
  if (flags.json) {
    io.stdout.write(line(JSON.stringify(issues, null, 2)));
    return issues.length ? 1 : 0;
  }
  if (issues.length) {
    for (const issue of issues) io.stderr.write(line(formatIssue(issue)));
    return 1;
  }
  io.stdout.write(line(`definitions are valid: ${summary.slis} SLIs, ${summary.dashboards} dashboards, ${summary.panels} panels`));
  return 0;
}

// ---------------------------------------------------------------- import

// Dashboards for import: parsed from <from>/dashboards/*.json, or generated. Fails before any request.
function dashboardsToImport(flags, io) {
  if (flags.from !== undefined) {
    const dir = join(resolve(io.cwd, flags.from), 'dashboards');
    const files = existsSync(dir) ? readdirSync(dir).filter((n) => n.endsWith('.json')).sort() : [];
    if (!files.length) throw new DefinitionError(`${join(flags.from, 'dashboards')}: no dashboards/*.json files found`);
    return files.map((f) => {
      const where = join(flags.from, 'dashboards', f);
      let dashboard;
      try {
        dashboard = JSON.parse(readFileSync(join(dir, f), 'utf8'));
      } catch (e) {
        throw new DefinitionError(`${where}: not valid JSON (${e.message})`);
      }
      if (typeof dashboard?.uid !== 'string' || typeof dashboard?.title !== 'string' || !Array.isArray(dashboard?.panels)) {
        throw new DefinitionError(`${where}: not a Grafana dashboard (needs uid, title and panels)`);
      }
      return dashboard;
    });
  }
  const definitions = loadDefinitions(flags.definitions === undefined ? DEFINITIONS_DIR : resolve(io.cwd, flags.definitions));
  return generateOutputs(definitions).filter((o) => o.path.startsWith('dashboards/')).map((o) => JSON.parse(o.content));
}

async function importCommand(flags, io) {
  if (flags.from !== undefined && flags.definitions !== undefined) throw new UsageError('--from and --definitions cannot be combined');
  if (flags['dry-run'] && flags.verify) throw new UsageError('--verify needs network access and cannot be combined with --dry-run');
  const folder = flags.folder ?? DEFAULT_FOLDER;
  const rawUrl = flags.url ?? io.env.GRAFANA_URL;
  const datasourceUid = flags['datasource-uid'] ?? io.env.PROM_DS_UID;
  const token = io.env.GRAFANA_TOKEN;
  if (!flags['dry-run']) {
    if (!rawUrl) throw new UsageError('--url (or GRAFANA_URL) is required');
    if (!datasourceUid) throw new UsageError('--datasource-uid (or PROM_DS_UID) is required');
    if (!token) throw new UsageError('GRAFANA_TOKEN is required (environment variable only)');
  }
  let baseUrl;
  if (rawUrl) {
    try {
      baseUrl = checkBaseUrl(rawUrl, { allowInsecureHttp: flags['allow-insecure-http'] });
    } catch (e) {
      throw new UsageError(e.message);
    }
  }

  let dashboards;
  try {
    dashboards = dashboardsToImport(flags, io);
  } catch (e) {
    if (!(e instanceof DefinitionError)) throw e;
    reportDefinitionError(e, io);
    return 1;
  }

  if (flags['dry-run']) {
    for (const d of dashboards) io.stdout.write(line(`${d.uid}\t${d.title}\t${folder}`));
    return 0;
  }

  const client = createClient({ baseUrl, token, timeoutMs: io.timeoutMs });
  let folderUid;
  try {
    folderUid = await ensureFolder(client, folder);
  } catch (e) {
    if (!(e instanceof GrafanaError)) throw e;
    io.stderr.write(line(`folder "${folder}": ${e.message}`));
    return 1;
  }

  let failed = 0;
  for (const d of dashboards) {
    try {
      io.stdout.write(line(`OK      ${d.title} -> ${await importDashboard(client, d, { folderUid, datasourceUid })}`));
    } catch (e) {
      if (!(e instanceof GrafanaError)) throw e;
      failed++;
      io.stdout.write(line(`FAILED  ${d.title}: ${e.message}`));
    }
  }

  let verifyErrors = 0;
  if (flags.verify) {
    const rows = await verifyQueries(client, datasourceUid, dashboards);
    verifyErrors = rows.filter((r) => r.status === 'ERROR').length;
    io.stdout.write(line());
    for (const l of formatRows(rows)) io.stdout.write(line(l));
    const names = await metricNameCheck(client, datasourceUid);
    if (names) {
      io.stdout.write(line('\nMetric names expected by the dashboards:'));
      for (const l of names.lines) io.stdout.write(line(l));
      if (names.extra.length) io.stdout.write(line(`\nOther gh_aw_* / gen_ai_* series in the data source (not used): ${names.extra.join(', ')}`));
    }
    io.stdout.write(line(`\n${summarize(rows)}`));
  }
  return failed || verifyErrors ? 1 : 0;
}

// ---------------------------------------------------------------- entry

const COMMANDS = { generate, validate, import: importCommand };

// Runs the command and resolves to its exit code. `io` lets tests run it in-process.
export async function run(argv, io = {}) {
  io = { stdout: process.stdout, stderr: process.stderr, env: process.env, cwd: process.cwd(), ...io };
  const args = argv[0] === 'observability' ? argv.slice(1) : argv;
  const notice = (what) => io.stderr.write(line(`Experimental: gh aw observability ${what} may change without notice.`));
  const wantsHelp = args.some((a) => a === '--help' || a === '-h');
  const [group, command, ...rest] = args.filter((a) => a !== '--help' && a !== '-h');

  if (group === undefined) {
    notice('');
    io.stderr.write(line(GROUP_HELP));
    return wantsHelp ? 0 : 2;
  }
  if (group !== 'dashboards') {
    notice('');
    io.stderr.write(line(`unknown topic "${group}"\n\n${GROUP_HELP}`));
    return 2;
  }
  if (command === undefined) {
    notice('dashboards');
    (wantsHelp ? io.stdout : io.stderr).write(line(DASHBOARDS_HELP));
    return wantsHelp ? 0 : 2;
  }
  notice(`dashboards ${command}`);
  if (!COMMANDS[command]) {
    io.stderr.write(line(`unknown command "${command}"\n\n${DASHBOARDS_HELP}`));
    return 2;
  }
  if (wantsHelp) {
    io.stdout.write(line(HELP[command]));
    return 0;
  }

  try {
    let parsed;
    try {
      parsed = parseArgs({ args: rest, options: OPTIONS[command], allowPositionals: false, strict: true });
    } catch (e) {
      throw new UsageError(e.message);
    }
    return await COMMANDS[command](parsed.values, io);
  } catch (e) {
    if (e instanceof UsageError) {
      io.stderr.write(line(`${e.message}\n\n${HELP[command]}`));
      return 2;
    }
    io.stderr.write(line(`${command} failed: ${e.message}`));
    return 1;
  }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) process.exitCode = await run(process.argv.slice(2));

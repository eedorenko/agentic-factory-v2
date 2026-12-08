/**
 * Factory health status: tracks the last successful run per agent workflow
 * and flags workflows that have not succeeded within a threshold.
 *
 * CLI:
 *   node src/health.js check [file] [--now ISO]      print stale warnings
 *   node src/health.js record <workflow> [ISO] [file] print updated status JSON
 */

const fs = require('node:fs');
const path = require('node:path');

const WORKFLOWS = ['triager', 'executor', 'reviewer', 'architect', 'orchestrator'];
const STALE_THRESHOLD_MS = 24 * 60 * 60 * 1000;
const DEFAULT_STATUS_FILE = path.join(__dirname, '..', '.github', 'health', 'status.json');

function createStatus() {
  const workflows = {};
  for (const name of WORKFLOWS) {
    workflows[name] = { last_success: null };
  }
  return { threshold_hours: STALE_THRESHOLD_MS / 3600000, workflows };
}

function parseStatus(text) {
  const data = JSON.parse(text);
  if (!data || typeof data !== 'object' || typeof data.workflows !== 'object' || data.workflows === null) {
    throw new Error('Invalid health status: missing "workflows" object');
  }
  for (const [name, entry] of Object.entries(data.workflows)) {
    const ts = entry && entry.last_success;
    if (ts !== null && ts !== undefined && Number.isNaN(Date.parse(ts))) {
      throw new Error(`Invalid timestamp for workflow "${name}": ${ts}`);
    }
  }
  return data;
}

function toDate(value) {
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) {
    throw new Error(`Invalid timestamp: ${value}`);
  }
  return date;
}

function recordSuccess(status, workflow, now = new Date()) {
  if (!workflow) {
    throw new Error('Workflow name is required');
  }
  const timestamp = toDate(now).toISOString();
  return {
    ...status,
    workflows: {
      ...status.workflows,
      [workflow]: { ...(status.workflows[workflow] || {}), last_success: timestamp },
    },
  };
}

function findStale(status, now = new Date(), thresholdMs = STALE_THRESHOLD_MS) {
  const nowMs = toDate(now).getTime();
  const stale = [];
  for (const [workflow, entry] of Object.entries(status.workflows)) {
    const lastSuccess = entry ? entry.last_success : null;
    if (!lastSuccess) {
      stale.push({ workflow, last_success: null, age_hours: null });
      continue;
    }
    const ageMs = nowMs - Date.parse(lastSuccess);
    if (ageMs > thresholdMs) {
      stale.push({ workflow, last_success: lastSuccess, age_hours: Math.floor(ageMs / 3600000) });
    }
  }
  return stale;
}

function formatWarning(entry) {
  if (!entry.last_success) {
    return `WARNING: workflow "${entry.workflow}" has no recorded successful run`;
  }
  return `WARNING: workflow "${entry.workflow}" is stale: last success ${entry.last_success} (${entry.age_hours}h ago, threshold 24h)`;
}

function main(argv, out = console.log, err = console.error) {
  const [command, ...rest] = argv;
  const nowIdx = rest.indexOf('--now');
  let now = new Date();
  if (nowIdx !== -1) {
    now = toDate(rest[nowIdx + 1]);
    rest.splice(nowIdx, 2);
  }

  if (command === 'check') {
    const file = rest[0] || DEFAULT_STATUS_FILE;
    const status = parseStatus(fs.readFileSync(file, 'utf8'));
    const stale = findStale(status, now);
    for (const entry of stale) {
      err(formatWarning(entry));
    }
    if (stale.length === 0) {
      out('OK: all workflows succeeded within the last 24h');
    }
    return stale.length === 0 ? 0 : 1;
  }

  if (command === 'record') {
    const [workflow, when, file = DEFAULT_STATUS_FILE] = rest;
    const status = parseStatus(fs.readFileSync(file, 'utf8'));
    out(JSON.stringify(recordSuccess(status, workflow, when || now), null, 2));
    return 0;
  }

  err('Usage: node src/health.js check [file] [--now ISO] | record <workflow> [ISO] [file]');
  return 2;
}

if (require.main === module) {
  process.exitCode = main(process.argv.slice(2));
}

module.exports = {
  WORKFLOWS,
  STALE_THRESHOLD_MS,
  createStatus,
  parseStatus,
  recordSuccess,
  findStale,
  formatWarning,
  main,
};

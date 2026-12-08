const { describe, it } = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {
  WORKFLOWS,
  createStatus,
  parseStatus,
  recordSuccess,
  findStale,
  formatWarning,
  main,
} = require('./health');

const NOW = '2026-12-08T12:00:00.000Z';

describe('createStatus', () => {
  it('includes every agent workflow with a null timestamp', () => {
    const status = createStatus();
    assert.deepStrictEqual(Object.keys(status.workflows), WORKFLOWS);
    for (const name of WORKFLOWS) {
      assert.strictEqual(status.workflows[name].last_success, null);
    }
    assert.strictEqual(status.threshold_hours, 24);
  });
});

describe('parseStatus', () => {
  it('parses a valid status file', () => {
    const status = parseStatus(JSON.stringify(createStatus()));
    assert.strictEqual(status.workflows.triager.last_success, null);
  });

  it('rejects a file without workflows', () => {
    assert.throws(() => parseStatus('{}'), /missing "workflows"/);
  });

  it('rejects an invalid timestamp', () => {
    const text = JSON.stringify({ workflows: { triager: { last_success: 'yesterday' } } });
    assert.throws(() => parseStatus(text), /Invalid timestamp for workflow "triager"/);
  });
});

describe('recordSuccess', () => {
  it('sets the timestamp without mutating the input', () => {
    const status = createStatus();
    const updated = recordSuccess(status, 'orchestrator', NOW);
    assert.strictEqual(updated.workflows.orchestrator.last_success, NOW);
    assert.strictEqual(status.workflows.orchestrator.last_success, null);
    assert.strictEqual(updated.workflows.triager.last_success, null);
  });

  it('adds an unknown workflow', () => {
    const updated = recordSuccess(createStatus(), 'healer', NOW);
    assert.strictEqual(updated.workflows.healer.last_success, NOW);
  });

  it('requires a workflow name and valid time', () => {
    assert.throws(() => recordSuccess(createStatus(), '', NOW), /required/);
    assert.throws(() => recordSuccess(createStatus(), 'triager', 'nope'), /Invalid timestamp/);
  });
});

describe('findStale', () => {
  it('flags workflows older than 24h and those never run', () => {
    let status = createStatus();
    status = recordSuccess(status, 'triager', '2026-12-08T00:00:00Z'); // 12h
    status = recordSuccess(status, 'executor', '2026-12-07T11:00:00Z'); // 25h
    status = recordSuccess(status, 'reviewer', '2026-12-07T12:00:00Z'); // exactly 24h
    status = recordSuccess(status, 'architect', '2026-12-01T12:00:00Z'); // 7d
    const stale = findStale(status, NOW);
    assert.deepStrictEqual(stale, [
      { workflow: 'executor', last_success: '2026-12-07T11:00:00.000Z', age_hours: 25 },
      { workflow: 'architect', last_success: '2026-12-01T12:00:00.000Z', age_hours: 168 },
      { workflow: 'orchestrator', last_success: null, age_hours: null },
    ]);
  });

  it('returns nothing when all workflows are fresh', () => {
    let status = createStatus();
    for (const name of WORKFLOWS) {
      status = recordSuccess(status, name, '2026-12-08T11:00:00Z');
    }
    assert.deepStrictEqual(findStale(status, NOW), []);
  });
});

describe('formatWarning', () => {
  it('describes stale and never-run workflows', () => {
    assert.match(
      formatWarning({ workflow: 'executor', last_success: '2026-12-07T11:00:00.000Z', age_hours: 25 }),
      /^WARNING: workflow "executor" is stale: .*25h ago/,
    );
    assert.match(
      formatWarning({ workflow: 'architect', last_success: null, age_hours: null }),
      /no recorded successful run/,
    );
  });
});

describe('main (CLI)', () => {
  function tmpStatus(status) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'health-'));
    const file = path.join(dir, 'status.json');
    fs.writeFileSync(file, JSON.stringify(status));
    return file;
  }

  it('check returns 1 and warns about stale workflows', () => {
    const file = tmpStatus(recordSuccess(createStatus(), 'orchestrator', NOW));
    const errors = [];
    const code = main(['check', file, '--now', NOW], () => {}, (m) => errors.push(m));
    assert.strictEqual(code, 1);
    assert.strictEqual(errors.length, 4);
    assert.ok(errors.every((m) => m.startsWith('WARNING:')));
  });

  it('check returns 0 when healthy', () => {
    let status = createStatus();
    for (const name of WORKFLOWS) status = recordSuccess(status, name, NOW);
    const out = [];
    const code = main(['check', tmpStatus(status), '--now', NOW], (m) => out.push(m), () => {});
    assert.strictEqual(code, 0);
    assert.match(out[0], /^OK/);
  });

  it('record prints the updated status', () => {
    const file = tmpStatus(createStatus());
    const out = [];
    main(['record', 'orchestrator', NOW, file], (m) => out.push(m), () => {});
    assert.strictEqual(JSON.parse(out[0]).workflows.orchestrator.last_success, NOW);
  });

  it('prints usage for unknown commands', () => {
    const errors = [];
    assert.strictEqual(main(['bogus'], () => {}, (m) => errors.push(m)), 2);
    assert.match(errors[0], /Usage/);
  });
});

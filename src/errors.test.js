const { test } = require('node:test');
const assert = require('node:assert');
const { formatError } = require('./errors');

test('formatError includes step, reason, and next action', () => {
  const out = formatError({
    step: 'Gate check',
    reason: 'comment lacked an @executor mention',
    next: 're-run with @executor',
  });
  assert.strictEqual(
    out,
    '**Error:** Gate check\n**Why:** comment lacked an @executor mention\n**Next:** re-run with @executor'
  );
});

test('formatError trims whitespace', () => {
  const out = formatError({ step: ' a ', reason: ' b ', next: ' c ' });
  assert.strictEqual(out, '**Error:** a\n**Why:** b\n**Next:** c');
});

test('formatError rejects missing or blank fields', () => {
  assert.throws(() => formatError({ step: 'x', reason: '  ' }), /reason, next/);
  assert.throws(() => formatError(), /step, reason, next/);
});

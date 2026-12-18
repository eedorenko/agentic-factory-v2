/**
 * Formats actionable error comments for agent workflow failures.
 */

const FIELDS = ['step', 'reason', 'next'];

function formatError({ step, reason, next } = {}) {
  const input = { step, reason, next };
  const missing = FIELDS.filter((f) => typeof input[f] !== 'string' || input[f].trim() === '');
  if (missing.length > 0) {
    throw new Error(`formatError requires non-empty: ${missing.join(', ')}`);
  }
  return `**Error:** ${step.trim()}\n**Why:** ${reason.trim()}\n**Next:** ${next.trim()}`;
}

module.exports = { formatError };

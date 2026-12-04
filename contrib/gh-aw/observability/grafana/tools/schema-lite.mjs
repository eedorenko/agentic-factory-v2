// Minimal JSON Schema (draft-07 subset) validator, enough for observability/grafana/schemas/*.json.
// It exists so the repo stays dependency-free; the gh-aw Go implementation uses a full JSON Schema library.
const typeOf = (v) => (v === null ? 'null' : Array.isArray(v) ? 'array' : Number.isInteger(v) ? 'integer' : typeof v);
const isType = (v, t) => (t === 'number' ? typeof v === 'number' && Number.isFinite(v) : t === 'integer' ? Number.isInteger(v) : typeOf(v) === t);
const deepEqual = (a, b) => JSON.stringify(a) === JSON.stringify(b);

export function validateSchema(schema, value) {
  const root = schema;
  const errors = [];

  const resolve = (ref) => ref.slice(2).split('/').reduce((o, k) => o[k], root);

  function check(s, v, path) {
    if (s.$ref) return check(resolve(s.$ref), v, path);
    const out = [];
    const err = (m) => out.push(`${path || '/'}: ${m}`);

    if (s.type && !(Array.isArray(s.type) ? s.type : [s.type]).some((t) => isType(v, t))) {
      err(`expected ${s.type}, got ${typeOf(v)}`);
      return out;
    }
    if (s.enum && !s.enum.some((e) => deepEqual(e, v))) err(`must be one of ${s.enum.join(', ')}`);
    if (s.const !== undefined && !deepEqual(s.const, v)) err(`must be ${JSON.stringify(s.const)}`);
    if (typeof v === 'string') {
      if (s.minLength !== undefined && v.length < s.minLength) err('too short');
      if (s.pattern && !new RegExp(s.pattern).test(v)) err(`must match ${s.pattern}`);
    }
    if (typeof v === 'number') {
      if (s.minimum !== undefined && v < s.minimum) err(`must be >= ${s.minimum}`);
      if (s.maximum !== undefined && v > s.maximum) err(`must be <= ${s.maximum}`);
    }
    if (Array.isArray(v)) {
      if (s.minItems !== undefined && v.length < s.minItems) err(`needs at least ${s.minItems} items`);
      if (s.maxItems !== undefined && v.length > s.maxItems) err(`needs at most ${s.maxItems} items`);
      v.forEach((item, i) => {
        const itemSchema = Array.isArray(s.items) ? s.items[i] : s.items;
        if (itemSchema) out.push(...check(itemSchema, item, `${path}/${i}`));
      });
    }
    if (typeOf(v) === 'object') {
      const keys = Object.keys(v);
      if (s.minProperties !== undefined && keys.length < s.minProperties) err(`needs at least ${s.minProperties} properties`);
      for (const k of s.required ?? []) if (!(k in v)) err(`missing "${k}"`);
      for (const [k, deps] of Object.entries(s.dependencies ?? {})) {
        if (k in v) for (const d of deps) if (!(d in v)) err(`"${k}" needs "${d}"`);
      }
      for (const k of keys) {
        if (s.properties?.[k]) out.push(...check(s.properties[k], v[k], `${path}/${k}`));
        else if (s.additionalProperties === false) err(`unknown field "${k}"`);
        else if (typeof s.additionalProperties === 'object') out.push(...check(s.additionalProperties, v[k], `${path}/${k}`));
      }
    }
    if (s.anyOf && !s.anyOf.some((sub) => !check(sub, v, path).length)) err('matches none of the allowed shapes');
    if (s.not && !check(s.not, v, path).length) err('matches a shape that is not allowed');
    if (s.if) {
      const branch = !check(s.if, v, path).length ? s.then : s.else;
      if (branch) out.push(...check(branch, v, path));
    }
    return out;
  }

  errors.push(...check(schema, value, ''));
  return errors;
}

// A small, dependency-free parser for the YAML subset used by definitions/*.yaml.
// The files stay standard YAML (any YAML 1.2 parser reads them the same way), so the
// future `gh aw observability dashboards` CLI can read them with a real parser.
//
// Supported: block mappings and sequences, flow sequences/maps on one line, plain /
// 'single' / "double" quoted scalars, numbers, true/false/null, `#` comments, and the
// block scalars `|`, `|-`, `>`, `>-`. Anything else (anchors, aliases, tags, multi-line
// flow collections, multiple documents, tabs) fails loudly instead of parsing wrongly.

export class YamlError extends Error {
  constructor(message, line) {
    super(line ? `YAML line ${line}: ${message}` : `YAML: ${message}`);
    this.name = 'YamlError';
  }
}

const NUMBER = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?$/;

function plainScalar(text, line) {
  if (/^[&*!%@`]/.test(text)) throw new YamlError(`unsupported YAML syntax "${text[0]}"`, line);
  if (text === 'true') return true;
  if (text === 'false') return false;
  if (text === 'null' || text === '~' || text === '') return null;
  if (NUMBER.test(text)) return Number(text);
  return text;
}

function unquote(text, start, line) {
  const quote = text[start];
  let i = start + 1;
  let out = '';
  while (i < text.length) {
    const c = text[i];
    if (quote === "'") {
      if (c === "'" && text[i + 1] === "'") { out += "'"; i += 2; continue; }
      if (c === "'") return [out, i + 1];
    } else {
      if (c === '\\') {
        const next = text[i + 1];
        const simple = { n: '\n', t: '\t', '"': '"', '\\': '\\', '/': '/', r: '\r', b: '\b', f: '\f' };
        if (next === 'u') { out += String.fromCharCode(parseInt(text.slice(i + 2, i + 6), 16)); i += 6; continue; }
        if (!(next in simple)) throw new YamlError(`unsupported escape \\${next}`, line);
        out += simple[next];
        i += 2;
        continue;
      }
      if (c === '"') return [out, i + 1];
    }
    out += c;
    i++;
  }
  throw new YamlError('unterminated quoted string', line);
}

// Flow collections: [a, b] and {k: v}. Parsed by position so nesting and quoting work.
function flowValue(text, pos, line) {
  const skip = () => { while (text[pos] === ' ') pos++; };
  skip();
  const c = text[pos];
  if (c === '[') {
    const list = [];
    pos++;
    skip();
    if (text[pos] === ']') return [list, pos + 1];
    for (;;) {
      const [v, next] = flowValue(text, pos, line);
      list.push(v);
      pos = next;
      skip();
      if (text[pos] === ',') { pos++; continue; }
      if (text[pos] === ']') return [list, pos + 1];
      throw new YamlError('expected "," or "]" in flow sequence', line);
    }
  }
  if (c === '{') {
    const map = {};
    pos++;
    skip();
    if (text[pos] === '}') return [map, pos + 1];
    for (;;) {
      skip();
      let key;
      if (text[pos] === '"' || text[pos] === "'") {
        [key, pos] = unquote(text, pos, line);
      } else {
        const m = /^[^:,{}[\]]+/.exec(text.slice(pos));
        if (!m) throw new YamlError('expected a key in flow mapping', line);
        key = m[0].trim();
        pos += m[0].length;
      }
      skip();
      if (text[pos] !== ':') throw new YamlError('expected ":" in flow mapping', line);
      pos++;
      const [v, next] = flowValue(text, pos, line);
      map[key] = v;
      pos = next;
      skip();
      if (text[pos] === ',') { pos++; continue; }
      if (text[pos] === '}') return [map, pos + 1];
      throw new YamlError('expected "," or "}" in flow mapping', line);
    }
  }
  if (c === '"' || c === "'") return unquote(text, pos, line);
  const m = /^[^,\]}]*/.exec(text.slice(pos));
  const raw = m[0].replace(/\s+$/, '');
  if (/:(\s|$)/.test(raw)) throw new YamlError(`unexpected ":" in flow scalar "${raw}"`, line);
  return [plainScalar(raw, line), pos + m[0].length];
}

function stripComment(text) {
  let quote = null;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quote) {
      if (c === '\\' && quote === '"') i++;
      else if (c === quote) quote = null;
    } else if ((c === '"' || c === "'") && (i === 0 || /[\s[{,:]/.test(text[i - 1]))) quote = c;
    else if (c === '#' && (i === 0 || /\s/.test(text[i - 1]))) return text.slice(0, i).trimEnd();
  }
  return text.trimEnd();
}

function inlineValue(text, line) {
  const t = stripComment(text).trim();
  if (t[0] === '[' || t[0] === '{') {
    const [v, end] = flowValue(t, 0, line);
    if (t.slice(end).trim()) throw new YamlError(`unexpected text after flow collection: ${t.slice(end)}`, line);
    return v;
  }
  if (t[0] === '"' || t[0] === "'") {
    const [v, end] = unquote(t, 0, line);
    if (t.slice(end).trim()) throw new YamlError(`unexpected text after quoted string: ${t.slice(end)}`, line);
    return v;
  }
  return plainScalar(t, line);
}

// Splits "key: rest" for a block mapping entry; returns null when the text is not an entry.
function splitEntry(text, line) {
  let key;
  let rest;
  if (text[0] === '"' || text[0] === "'") {
    const [k, end] = unquote(text, 0, line);
    const after = text.slice(end);
    if (!/^\s*:(\s|$)/.test(after)) return null;
    key = k;
    rest = after.replace(/^\s*:/, '');
  } else {
    if (/^[[{|>&*!-]/.test(text) && !/^-[^\s]/.test(text)) return null;
    const m = /^([^:#]+?)\s*:(\s|$)/.exec(text);
    if (!m) return null;
    key = m[1];
    rest = text.slice(m[0].length - (m[2] ? 1 : 0));
  }
  return { key, rest: rest.trim() };
}

export function parseYaml(source) {
  if (/\t/.test(source.replace(/"(?:[^"\\]|\\.)*"|'[^']*'/g, ''))) throw new YamlError('tabs are not allowed; indent with spaces');
  const lines = source.replace(/\r\n/g, '\n').split('\n').map((raw, i) => {
    const text = raw.trimStart();
    return { raw, text, indent: raw.length - text.length, no: i + 1 };
  });
  let ptr = 0;

  const isSkippable = (l) => l.text === '' || l.text.startsWith('#');
  const skipBlank = () => { while (ptr < lines.length && isSkippable(lines[ptr])) ptr++; };
  const peek = () => { skipBlank(); return ptr < lines.length ? lines[ptr] : null; };

  function blockScalar(header, parentIndent, line) {
    const m = /^([|>])([+-]?)\s*(?:#.*)?$/.exec(header);
    if (!m || m[2] === '+') throw new YamlError(`unsupported block scalar header "${header}"`, line);
    const raws = [];
    let contentIndent = null;
    while (ptr < lines.length) {
      const l = lines[ptr];
      if (l.text === '') { raws.push(''); ptr++; continue; }
      if (l.indent <= parentIndent) break;
      contentIndent ??= l.indent;
      if (l.indent < contentIndent) throw new YamlError('inconsistent indentation in block scalar', l.no);
      raws.push(l.raw.slice(contentIndent));
      ptr++;
    }
    while (raws.length && raws[raws.length - 1] === '') raws.pop();
    let body;
    if (m[1] === '|') {
      body = raws.join('\n');
    } else {
      body = '';
      raws.forEach((r, i) => {
        if (i === 0) body = r;
        else if (r === '') body += '\n';
        else body += (raws[i - 1] === '' ? '' : ' ') + r;
      });
    }
    return m[2] === '-' ? body : `${body}\n`;
  }

  function nested(parentIndent, line) {
    const next = peek();
    if (!next || next.indent <= parentIndent) {
      // `key:` then a sequence at the same indentation is valid YAML.
      if (next && next.indent === parentIndent && /^-(\s|$)/.test(next.text)) return block(parentIndent);
      return null;
    }
    return block(next.indent);
  }

  function valueAfter(rest, parentIndent, line) {
    if (rest === '' || rest.startsWith('#')) return nested(parentIndent, line);
    if (/^[|>]/.test(rest)) return blockScalar(rest, parentIndent, line);
    return inlineValue(rest, line);
  }

  function block(indent) {
    const first = peek();
    if (/^-(\s|$)/.test(first.text)) return sequence(indent);
    if (splitEntry(first.text, first.no)) return mapping(indent);
    ptr++;
    return inlineValue(first.text, first.no);
  }

  function sequence(indent) {
    const list = [];
    for (;;) {
      const l = peek();
      if (!l || l.indent !== indent || !/^-(\s|$)/.test(l.text)) {
        if (l && l.indent > indent) throw new YamlError('unexpected indentation', l.no);
        return list;
      }
      const rest = l.text.slice(1).trimStart();
      if (rest === '' || rest.startsWith('#')) {
        ptr++;
        list.push(nested(indent, l.no));
        continue;
      }
      const offset = l.text.length - rest.length;
      if (splitEntry(rest, l.no)) {
        // "- key: value": the item is a mapping whose indentation is that of "key".
        lines[ptr] = { raw: ' '.repeat(indent + offset) + rest, text: rest, indent: indent + offset, no: l.no };
        list.push(mapping(indent + offset));
        continue;
      }
      ptr++;
      if (/^[|>]/.test(rest)) list.push(blockScalar(rest, indent, l.no));
      else list.push(inlineValue(rest, l.no));
    }
  }

  function mapping(indent) {
    const map = {};
    for (;;) {
      const l = peek();
      if (!l || l.indent !== indent) {
        if (l && l.indent > indent) throw new YamlError('unexpected indentation', l.no);
        return map;
      }
      if (/^-(\s|$)/.test(l.text)) return map;
      const entry = splitEntry(l.text, l.no);
      if (!entry) throw new YamlError(`expected "key: value", got "${l.text}"`, l.no);
      if (Object.hasOwn(map, entry.key)) throw new YamlError(`duplicate key "${entry.key}"`, l.no);
      ptr++;
      map[entry.key] = valueAfter(entry.rest, indent, l.no);
    }
  }

  const start = peek();
  if (!start) return null;
  if (start.text === '---') { ptr++; }
  const root = block(peek().indent);
  const trailing = peek();
  if (trailing) throw new YamlError(`unexpected content "${trailing.text}"`, trailing.no);
  return root;
}

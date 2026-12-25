// The head of a page: tags and other properties, between two lines of --- at its beginning, written as other programs do it.
//
//   ---
//   tags: [house, garden]
//   status: open
//   ---
//
// Only the simple things of that way of writing are understood: a word, a number, a date, a list of them. What is more than that is
// fixed: it is left exactly as it is. internal/page/head.go does the same; internal/page/testdata/heads.json holds both to it.

const HEAD = /^---[ \t]*\r?\n(?:[\s\S]*?\n)?---[ \t]*(?:\r?\n|$)/, LINE = /^([^\s#:\-[\]{}"'&*!|>%@`,?][^:]*?)[ \t]*:(?:[ \t]+(.*))?$/, ITEM = /^[ \t]*-(?:[ \t]+(.*))?$/, PAIR = /^[^\s"'{][^:]*:(?:\s|$)/;
const FIELD = /^\{\{[^{}]*\}\}/, QUOTE = /^[,[\]{}#&*!|>'"%@`]|^[-?:](\s|$)|:(\s|$)|\s#|^(?:null|~)$/i;
const same = (a, b) => a.toLowerCase() === b.toLowerCase(), spaced = (s) => s.trim().split(/\s+/).join(' ').trim();

export const isTags = (key) => /^tags?$/i.test(key);
/** Tags out of what was written: without the #, and none of them twice. */
export function cleanTags(list) {
  const out = [];
  for (const x of list) { const t = spaced(x.trim().replace(/^#+/, '')); if (t && !out.some((y) => same(y, t))) out.push(t); }
  return out;
}
/** A name one can give a property; "" if there is nothing left of it. */
export const propName = (s) => [...spaced(s.replace(/[:#\p{Cc}]/gu, ' ')).replace(/^[-[\]{}"'&*!|>%@`,? ]+/, '')].slice(0, 60).join('').trim();

/** What one value says; null if it is more than a value. */
function scalar(x) {
  const s = x.trim();
  if (!s || FIELD.test(s)) return s;
  if (s[0] === '"' || s[0] === "'") { const [v, rest] = quoted(s); return v === null || (rest.trim() && rest.trim()[0] !== '#') ? null : v; }
  if (/^[[\]{}&*!|>%@`,]/.test(s)) return null;
  const v = s.replace(/\s#.*$/, '').trim();
  return v === '~' || same(v, 'null') ? '' : v;
}
function quoted(s) {
  const q = s[0];
  let v = '';
  for (let i = 1; i < s.length; i++) {
    if (s[i] === q && q === "'" && s[i + 1] === q) { v += q; i++; } else if (s[i] === q) return [v.trim(), s.slice(i + 1)]; else if (s[i] === '\\' && q === '"' && i + 1 < s.length) { i++; v += /[ntr]/.test(s[i]) ? ' ' : s[i]; } else v += s[i];
  }
  return [null, ''];
}
/** [a, b]; null if there is more in it. */
function flow(x) {
  const out = [];
  let s = x.slice(1).trim();
  for (;;) {
    if (!s) return null;
    if (s[0] === ']') { const rest = s.slice(1).trim(); return !rest || rest[0] === '#' ? out : null; }
    let v;
    if (s[0] === '"' || s[0] === "'") { [v, s] = quoted(s); s = s.trim(); } else {
      const n = FIELD.exec(s)?.[0].length || 0, i = s.slice(n).search(/[,\]]/);
      if (i < 0) return null;
      v = scalar(s.slice(0, n + i)); s = s.slice(n + i);
      if (v !== null && PAIR.test(v)) return null;
    }
    if (v === null || !/^[,\]]/.test(s)) return null;
    if (v) out.push(v);
    if (s[0] === ',') s = s.slice(1).trim();
  }
}
function split(text) {
  const h = HEAD.exec(text)?.[0] || '';
  return { lines: h ? h.replace(/\n$/, '').replace(/\r/g, '').split('\n').slice(1, -1) : [], eol: /\r\n/.test(h) ? '\r\n' : '\n', rest: text.slice(h.length), has: !!h };
}
/** The properties of a page in their order: [{ key, values, list, fixed }]. Tags are always a list, however they are written. */
export const props = (text) => read(split(text).lines);
function read(lines) {
  const out = [];
  for (let i = 0; i < lines.length;) {
    const m = LINE.exec(lines[i]);
    if (!m) { i++; continue; }
    const p = { key: m[1], values: [], list: false, fixed: false, a: i }, more = [];
    for (i++; i < lines.length && lines[i].trim() && /^(?:[ \t]|-$|- )/.test(lines[i]); i++) more.push(lines[i]); // what belongs to it stands further in, or is a list
    p.b = i;
    let v = (m[2] || '').trim();
    if (v[0] === '#' && !isTags(p.key)) v = ''; // a note
    if (more.length) {
      p.list = p.block = true;
      p.fixed = !!v;
      for (const l of more) {
        if (l.trim()[0] === '#') continue;
        const x = ITEM.exec(l), t = (x?.[1] || '').trim(), s = x && scalar(t);
        if (s === null || (PAIR.test(t) && !FIELD.test(t))) { p.fixed = true; break; }
        if (s) p.values.push(s);
      }
      if (p.fixed) { p.list = false; p.values = [spaced(`${v} ${more.join(' ')}`)]; }
    } else if (v[0] === '[') {
      const list = flow(v);
      p.list = !!list; p.fixed = !list; p.values = list || [v];
    } else {
      const s = scalar(v);
      p.fixed = s === null;
      p.values = [s === null || (isTags(p.key) && !/^["']/.test(v)) ? v : s]; // "#a, #b" are two tags, not a note
    }
    if (isTags(p.key) && !p.fixed) { p.values = cleanTags(p.list ? p.values : p.values[0].split(',')); p.list = true; }
    if (!out.some((x) => x.key === p.key)) out.push(p); // the first one counts
  }
  return out;
}
/** A word as it can stand after a name. */
export const quote = (x) => written(x, false);
function written(x, list) {
  const v = spaced(x);
  if (FIELD.exec(v)?.[0].length === v.length) return v;
  return QUOTE.test(v) || (list && /[,[\]{}]/.test(v)) ? `"${v.replace(/[\\"]/g, '\\$&')}"` : v;
}
/** Gives a property another value, and leaves everything else as it is. values: null takes it out. One that is fixed isn't touched. */
export function setProp(text, key, values, list = isTags(key)) {
  const { lines, eol, rest, has } = split(text), old = read(lines).find((p) => p.key === key || (isTags(key) && isTags(p.key)));
  let now = [];
  if (old?.fixed) return text;
  if (!values || (isTags(key) && !values.length)) { if (!old) return text; } else if (!list) now = [`${key}: ${written(values[0], false)}`.trimEnd()]; else {
    const name = old?.key || key;
    now = old?.block && values.length ? [`${name}:`, ...values.map((v) => `  - ${written(v, false)}`)] : [`${name}: [${values.map((v) => written(v, true)).join(', ')}]`];
  }
  if (old) lines.splice(old.a, old.b - old.a, ...now); else lines.push(...now);
  if (!lines.join('').trim()) return rest.startsWith(eol) ? rest.slice(eol.length) : rest;
  return `---${eol}${[...lines, '---'].join(eol)}${eol}${has ? '' : eol}${rest}`;
}
/** Gives a property another name, in its place. */
export function renameProp(text, key, name) {
  const { lines, eol, rest } = split(text), old = read(lines).find((p) => p.key === key);
  if (!old || old.fixed) return text;
  lines[old.a] = lines[old.a].replace(key, () => name);
  return `---${eol}${[...lines, '---'].join(eol)}${eol}${rest}`;
}

/** What kind of thing a property is: text, number, date, check, link, list. */
export function kindOf({ values, list }) {
  const v = values[0] ?? '';
  return list ? 'list' : /^(true|false)$/i.test(v) ? 'check' : /^\d{4}-\d\d-\d\d$/.test(v) && !Number.isNaN(Date.parse(v)) ? 'date' : /^-?\d+(\.\d+)?$/.test(v) ? 'number' : /^https?:\/\/\S+$/i.test(v) ? 'link' : 'text';
}

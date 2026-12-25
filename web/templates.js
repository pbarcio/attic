// Pages that are made from another one. {{date}} and the like in it are filled in, and what it asks for is asked for.
//
//   {{title}} {{date}} {{time}} {{day}} {{month}} {{year}} {{yyyy-mm-dd}} {{name}}   are known
//   {{Place}}   {{When: date}}   {{State: open / done}}                             are asked for
import { schema, read, write } from './markdown.js';
import { quote } from './props.js';
import { h, dialog } from './lib.js';
import { me } from './app.js';

const M = schema.marks, FIELD = /\{\{\s*([^{}\n]{1,120}?)\s*\}\}/g;
export const KNOWN = { title: 'The title of the new page', date: 'Today’s date', time: 'The time', day: 'The day of the week', month: 'The month', year: 'The year', 'yyyy-mm-dd': 'Today’s date, to sort by', name: 'Your name' };
const known = (k, title) => {
  const now = new Date(), two = (n) => String(n).padStart(2, '0');
  switch (k.toLowerCase()) {
    case 'title': return title;
    case 'date': return now.toLocaleDateString([], { dateStyle: 'long' });
    case 'time': return now.toLocaleTimeString([], { timeStyle: 'short' });
    case 'day': return now.toLocaleDateString([], { weekday: 'long' });
    case 'month': return now.toLocaleDateString([], { month: 'long' });
    case 'year': return String(now.getFullYear());
    case 'yyyy-mm-dd': return `${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())}`;
    case 'name': return me.name || '';
    default: return undefined;
  }
};
/** What stands in code is left alone: other programs use such brackets, too. */
const plain = (n, parent) => n.isText && !parent.type.spec.code && !M.code.isInSet(n.marks);
/** Where fields are in a page: [from, to, name]. */
export function fieldsIn(doc) {
  const out = [];
  doc.descendants((n, pos, parent) => { if (plain(n, parent)) for (const m of n.text.matchAll(FIELD)) out.push([pos + m.index, pos + m.index + m[0].length, m[1]]); });
  return out;
}
/** What has to be asked for: [{ key, label, kind, options }], each only once. */
function questions(names) {
  const out = new Map();
  for (const raw of names) {
    const [, label, more = ''] = /^([^:]+?)\s*(?::\s*(.*))?$/s.exec(raw) || [null, raw];
    const key = label.toLowerCase();
    if (known(key, '') !== undefined || (out.has(key) && !more)) continue;
    const options = more.split('/').map((x) => x.trim()).filter(Boolean);
    out.set(key, { key, label, kind: /^date$/i.test(more) ? 'date' : options.length > 1 ? 'choice' : 'text', options });
  }
  return [...out.values()];
}
/** One line of the head: what is filled in may need quotes there. */
function inHead(s, value) {
  const is = s.replace(FIELD, (all, k) => value(k)?.replace(/["\\\n]/g, '') ?? all).trim();
  return is === s || /^["'[{]/.test(s) && !/^\{\{/.test(s) ? is : quote(is);
}
/** The text of a template with everything filled in. value(name, sorted) says what, sorted: a date as 2027-03-01; moved(href) writes a link or a picture as seen from the new page. */
export function filled(text, value, moved = (x) => x) {
  const page = read(text), { type } = page.doc, put = (s) => s.replace(FIELD, (all, k) => value(k) ?? all);
  const go = (n, parent) => {
    if (n.isText) {
      let s = plain(n, parent) ? put(n.text) : n.text, { marks } = n;
      const link = M.link.isInSet(marks);
      if (link) { const href = moved(link.attrs.href); if (href !== link.attrs.href) marks = M.link.create({ ...link.attrs, href }).addToSet(link.removeFromSet(marks)); }
      if (s === n.text && marks === n.marks) return n;
      return s ? schema.text(s, marks) : null;
    }
    if (n.type.name === 'image') { const src = moved(n.attrs.src); return src === n.attrs.src ? n : n.type.create({ ...n.attrs, src }, null, n.marks); }
    if (!n.childCount) return n;
    let same = true;
    const kids = [];
    n.forEach((k) => { const x = go(k, n); same &&= x === k; if (x) kids.push(x); });
    return same ? n : n.type.create(n.attrs, kids, n.marks);
  };
  const kids = [];
  page.doc.forEach((n) => kids.push(go(n, page.doc)));
  return write(type.create(null, kids), { ...page, head: page.head.replace(/^([ \t]*-[ \t]+|[^\n:]+:[ \t]*)([^\n]*)$/gm, (all, name, s) => (s.includes('{{') ? name + inHead(s, (k) => value(k, true)) : all)) });
}
/** What a template is called where it is offered: without what will be filled in. */
export const called = (name) => name.replace(FIELD, (_, k) => (known(k, '') === undefined ? `${k.replace(/:.*/, '')}` : '')).replace(/\s+/g, ' ').replace(/^[\s,:–-]+|[\s,:–-]+$/g, '') || name;
/** Asks for the title and for what the template wants to know. Gives { title, text }, or undefined. */
export function fromTemplate(name, text, moved) {
  const list = questions([...[...name.matchAll(FIELD)].map((m) => m[1]), ...fieldsIn(read(text).doc).map(([, , k]) => k), ...[...read(text).head.matchAll(FIELD)].map((m) => m[1])]);
  return dialog(`New page from “${called(name)}”`, (close) => {
    const inputs = list.map((q) => [q, q.kind === 'choice' ? h('select', q.options.map((x) => h('option', { value: x }, x))) : h('input', { type: q.kind === 'date' ? 'date' : 'text', autocomplete: 'off', maxlength: '500' })]);
    const value = (title) => (raw, sorted) => { const key = raw.split(':')[0].trim().toLowerCase(), k = known(sorted && key === 'date' ? 'yyyy-mm-dd' : key, title); if (k !== undefined) return k; const [q, el] = inputs.find(([x]) => x.key === key) || []; if (!q) return undefined; return q.kind === 'date' && !sorted ? (el.value ? new Date(`${el.value}T12:00`).toLocaleDateString([], { dateStyle: 'long' }) : '') : el.value.trim(); };
    const guess = () => name.replace(FIELD, (_, k) => value('')(k) ?? '').replace(/\s+/g, ' ').trim(), title = h('input', { value: guess(), autofocus: true, autocomplete: 'off', spellcheck: 'false', maxlength: '200' });
    let own = false;
    title.addEventListener('input', () => { own = true; });
    if (/\{\{/.test(name)) for (const [, el] of inputs) el.addEventListener('input', () => { if (!own) title.value = guess(); });
    setTimeout(() => title.select());
    return h('form', { onsubmit: (e) => { e.preventDefault(); const t = title.value.trim() || guess() || 'Untitled'; close({ title: t, text: filled(text, value(t), moved) }); } },
      h('label.field', h('span', 'Title'), title), inputs.map(([q, el]) => h('label.field', h('span', q.label), el)),
      h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', 'Create')));
  });
}

// Which pages, by their tags and properties, and in which order. Everything that is chosen is in the address, so it can be kept as a bookmark.
//
//   #/docs?tag=house|garden&is=status:open|due:~week&sort=-due
import { kindOf } from './props.js';
import { KINDS, shown } from './facts.js';
import { h, icon, menu, many, quick, ask, sure, put, toast } from './lib.js';

const low = (s) => s.toLowerCase(), natural = (a, b) => a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' });
const parts = (s) => (s || '').split('|').filter(Boolean), clean = (s) => { try { return decodeURIComponent(s); } catch { return s; } };
const WHEN = { '~past': 'Before today', '~today': 'Today', '~week': 'In the next 7 days', '~month': 'In the next 30 days' }, HAS = { '~any': 'Has one', '~none': 'Has none' };
const day = (n = 0) => { const d = new Date(); d.setDate(d.getDate() + n); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; };

/** What the address asks for. */
export function asked({ tag, is, sort }) {
  const s = { tags: parts(tag).map(clean), is: parts(is).map((x) => { const i = x.indexOf(':'); return [clean(x.slice(0, i)), clean(x.slice(i + 1))]; }).filter(([k]) => k), sort: clean(sort || '') };
  return { ...s, on: !!(s.tags.length || s.is.length || s.sort) };
}
const address = ({ tags, is, sort }) => ({ ...(tags.length && { tag: tags.map(encodeURIComponent).join('|') }), ...(is.length && { is: is.map((x) => x.map(encodeURIComponent).join(':')).join('|') }), ...(sort && { sort: encodeURIComponent(sort) }) });

/** What a page says about something: a list of words. */
const says = (n, name) => { const v = Object.entries(n.props || {}).find(([k]) => low(k) === low(name))?.[1]; return v === undefined ? [] : [v].flat().filter(Boolean); };
const tagged = (n, t) => (n.tags || []).some((x) => low(x) === low(t) || low(x).startsWith(`${low(t)}/`));
const fits = (n, name, v) => { const all = says(n, name); return v === '~any' ? all.length > 0 : v === '~none' ? !all.length : v === '~past' ? all.some((x) => x < day()) : v === '~today' ? all.includes(day()) : v === '~week' ? all.some((x) => x >= day() && x <= day(7)) : v === '~month' ? all.some((x) => x >= day() && x <= day(30)) : all.some((x) => low(x) === low(v)); };
/** The pages that are asked for: with all of the tags; of a property any of the values. */
export function sifted(all, s) {
  const names = [...new Set(s.is.map(([k]) => low(k)))], out = all.filter((n) => s.tags.every((t) => tagged(n, t)) && names.every((k) => s.is.some(([x, v]) => low(x) === k && fits(n, x, v)))), back = s.sort.startsWith('-'), by = back ? s.sort.slice(1) : s.sort;
  if (!by) return out.sort((a, b) => b.time - a.time);
  if (by === '~name') return out.sort((a, b) => (back ? -1 : 1) * natural(a.title, b.title));
  return out.sort((a, b) => { const x = says(a, by)[0], y = says(b, by)[0]; return x === undefined || y === undefined ? (x === undefined) - (y === undefined) || b.time - a.time : (back ? -1 : 1) * natural(x, y) || natural(a.title, b.title); });
}
/** All tags and properties of these pages, the frequent ones first. */
export function catalog(all) {
  const tags = new Map(), props = new Map(), count = (m, v) => { if (v.includes('{{')) return; const k = low(v), x = m.get(k) || [v, 0]; x[1]++; m.set(k, x); }, most = (m) => [...m.values()].sort((a, b) => b[1] - a[1] || natural(a[0], b[0]));
  for (const n of all) {
    for (const t of n.tags || []) count(tags, t);
    for (const [name, v] of Object.entries(n.props || {})) {
      const p = props.get(low(name)) || { name, pages: 0, kinds: new Map(), values: new Map() }, list = Array.isArray(v), k = kindOf({ values: [v].flat(), list });
      p.pages++; props.set(low(name), p);
      if (list || v) p.kinds.set(k, (p.kinds.get(k) || 0) + 1);
      for (const x of [v].flat()) if (x) count(p.values, x);
    }
  }
  return { tags: most(tags), props: [...props.values()].map((p) => ({ name: p.name, pages: p.pages, kind: [...p.kinds].sort((a, b) => b[1] - a[1])[0]?.[0] || 'text', values: most(p.values) })).sort((a, b) => b.pages - a.pages || natural(a.name, b.name)) };
}

const spoken = (v, kind) => WHEN[v] || HAS[v] || shown(v, kind);
/** What a card says about its page besides its title: tags, and what one has asked about. */
export function about(n, s = { is: [], sort: '' }) {
  const by = s.sort.replace(/^-/, ''), names = [...new Set([...s.is.map(([k]) => k), by].filter((x) => x && x !== '~name'))], facts = names.map((k) => [k, says(n, k)]).filter(([, v]) => v.length), tags = n.tags || [];
  return [facts.map(([k, v]) => h('small.told', `${k}: ${v.map((x) => shown(x, kindOf({ values: [x] }))).join(', ')}`)), tags.length > 0 && h('span.tgs', tags.slice(0, 3).map((t) => h('span.tg', t)), tags.length > 3 && h('span.tg', `+${tags.length - 3}`))];
}
/** The line above the pages. all: the pages there are; now: the ones that are shown; go(address) shows others. */
export function bar(all, now, s, go) {
  const { tags, props } = catalog(all);
  if (!tags.length && !props.length && !s.on) return null;
  const left = new Map(catalog(now).tags.map(([t, n]) => [low(t), n])), has = (t) => s.tags.some((x) => low(x) === low(t)), move = (more) => go(address({ ...s, ...more })), kind = (k) => props.find((p) => low(p.name) === low(k))?.kind;
  const flip = (t) => move({ tags: has(t) ? s.tags.filter((x) => low(x) !== low(t)) : [...s.tags, t] }), is = (k, v) => move({ is: s.is.some(([a, b]) => low(a) === low(k) && b === v) ? s.is.filter(([a, b]) => !(low(a) === low(k) && b === v)) : [...s.is, [k, v]] });
  const chip = (t, n) => h('button.tg.pick', { type: 'button', 'aria-pressed': String(has(t)), onclick: () => flip(t) }, t, has(t) ? icon('x') : h('i', String(n)));
  const others = tags.filter(([t]) => !has(t) && (!s.on || left.has(low(t)))).map(([t, n]) => [t, s.on ? left.get(low(t)) : n]), line = h('div.tgs.sift-tags'), draw = (most) => line.replaceChildren(...s.tags.map((t) => chip(t)), ...s.is.map(([k, v]) => h('button.tg.pick', { type: 'button', 'aria-pressed': 'true', onclick: () => is(k, v) }, `${k}: ${spoken(v, kind(k))}`, icon('x'))),
    ...others.slice(0, most).map(([t, n]) => chip(t, n)), ...(others.length > most ? [h('button.tg-more', { type: 'button', onclick: () => draw(1e9) }, `${others.length - most} more`)] : []));
  draw(14);
  const values = (at, p) => menu(at, [...(p.kind === 'date' ? Object.entries(WHEN) : p.kind === 'check' ? [['true', 'Yes'], ['false', 'No']] : p.values.slice(0, 25).map(([v, n]) => [v, `${shown(v, p.kind)}  (${n})`])).map(([v, text]) => [s.is.some(([a, b]) => low(a) === low(p.name) && b === v) ? 'check' : KINDS[p.kind][1], text, () => is(p.name, v)]), null, ['check', HAS['~any'], () => is(p.name, '~any')], ['x', HAS['~none'], () => is(p.name, '~none')]]);
  const sift = props.length > 0 && h('button.btn.ghost.small', { type: 'button', onclick: ({ currentTarget: at }) => menu(at, props.slice(0, 20).map((p) => [KINDS[p.kind][1], p.name, () => values(at, p)])) }, icon('filter'), 'Filter');
  const back = s.sort.startsWith('-'), by = s.sort.replace(/^-/, ''), called = !by ? 'Latest' : by === '~name' ? 'Name' : by;
  const order = h('button.btn.ghost.small', { type: 'button', onclick: ({ currentTarget: at }) => menu(at, [[by ? 'clock' : 'check', 'Latest first', () => move({ sort: '' })], ...[['~name', 'Name', 'text'], ...props.slice(0, 20).map((p) => [p.name, p.name, KINDS[p.kind][1]])].map(([k, text, pic]) => [by === k ? 'check' : pic, text, () => move({ sort: k })]), ...(by ? [null, ['sort', 'The other way round', () => move({ sort: back ? by : `-${by}` })]] : [])]) }, icon('sort'), `${called}${back ? ' ↓' : by ? ' ↑' : ''}`);
  const one = s.tags.length === 1 && !s.is.length && s.tags[0], change = async (to, said) => { const { pages } = await put('/api/tags', { from: one, to }); toast(`${said} ${many(pages, 'page')}`); go(address({ ...s, tags: to ? [to] : [] })); };
  const what = one && tags.some(([t]) => low(t) === low(one)) && quick(`the tag ${one}`, (at) => menu(at, [['edit', 'Rename the tag', async () => { const t = (await ask('Rename the tag', { label: 'On all pages that have it', value: one, yes: 'Rename' }))?.replace(/^#+/, '').trim(); if (t && t !== one) await change(t, 'Renamed on'); }], null, ['trash', 'Take it off all pages', async () => { if (await sure(`Take “${one}” off all pages?`, 'The pages stay, only the tag goes. What they were before is in their history.', 'Take it off', { danger: true })) await change('', 'Taken off'); }, true]]));
  return h('div.sift', { class: s.tags.length || s.is.length ? 'on' : '' }, line, h('div.btns', what, sift, order, (s.tags.length > 0 || s.is.length > 0) && h('button.btn.ghost.small', { type: 'button', onclick: () => go({}) }, 'Show all')));
}

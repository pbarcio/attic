// Finding and replacing in a page. Another press of the keys while it is open gives the browser's own search.
import * as P from '/vendor/prose.js';
import { h, icon, many, toast } from './lib.js';

const key = new P.PluginKey('find'), { Decoration, DecorationSet } = P;
const LEAF = '￼', none = { q: '', letters: false, words: false, hits: [], at: -1, set: DecorationSet.empty };

/** Where the words are: [from, to]. What isn't text (pictures, formulas) counts as one letter, so places stay right. */
export function places(doc, q, letters, words) {
  const out = [];
  if (!q) return out;
  const re = new RegExp(`${words ? '(?<![\\p{L}\\p{N}_])' : ''}${q.replace(/[\\^$.*+?()[\]{}|/-]/g, '\\$&')}${words ? '(?![\\p{L}\\p{N}_])' : ''}`, letters ? 'gu' : 'giu');
  doc.descendants((n, pos) => {
    if (!n.isTextblock) return true;
    const text = n.textBetween(0, n.content.size, null, LEAF);
    for (const m of text.matchAll(re)) out.push([pos + 1 + m.index, pos + 1 + m.index + m[0].length]);
    return false;
  });
  return out;
}
const draw = (doc, s) => DecorationSet.create(doc, s.hits.slice(0, 3000).map(([a, b], i) => Decoration.inline(a, b, { class: i === s.at ? 'hit now' : 'hit' })));

export const finder = () => new P.Plugin({ key, state: {
  init: () => none,
  apply(tr, was) {
    const m = tr.getMeta(key);
    if (!m && (!tr.docChanged || !was.q)) return was;
    const s = { ...was, ...m };
    if (!s.q) return none;
    if (m?.at === undefined || tr.docChanged) s.hits = places(tr.doc, s.q, s.letters, s.words);
    if (m?.near !== undefined) { s.at = s.hits.findIndex(([, b]) => b >= m.near); if (s.at < 0) s.at = s.hits.length ? 0 : -1; }
    s.at = Math.min(s.at, s.hits.length - 1);
    if (s.at < 0 && s.hits.length) s.at = 0;
    s.set = draw(tr.doc, s);
    return s;
  },
}, props: { decorations(state) { return this.getState(state).set; } } });

const bars = new WeakMap(); // editor -> its bar
/** Opens the bar. more: also for replacing. show(pos) makes a place visible (it may be in a part that is folded). */
export function find(view, { more = false, show } = {}) {
  const there = bars.get(view);
  if (there?.isConnected) { there.open(more); return; }
  const { from, to, empty } = view.state.selection, start = from, picked = empty ? '' : view.state.doc.textBetween(from, to, '\n', LEAF);
  const state = () => key.getState(view.state), say = (m) => view.dispatch(view.state.tr.setMeta(key, m));
  const q = h('input', { placeholder: 'Find', 'aria-label': 'Find in this page', autocomplete: 'off', spellcheck: 'false', autocapitalize: 'off', enterkeyhint: 'search', value: /[\n￼]/.test(picked) || picked.length > 100 ? '' : picked }), by = h('input', { placeholder: 'Replace with', 'aria-label': 'Replace with', autocomplete: 'off', autocapitalize: 'off' });
  const count = h('span.find-count', { role: 'status' }), flag = (text, name, what) => { const b = h('button.flag', { type: 'button', title: name, 'aria-label': name, 'aria-pressed': 'false', onclick: () => { const on = b.getAttribute('aria-pressed') !== 'true'; b.setAttribute('aria-pressed', String(on)); say({ [what]: on, near: hit()?.[0] ?? start }); told(true); } }, text); return b; };
  const hit = () => { const s = state(); return s.hits[s.at]; };
  const told = (go) => {
    const s = state(), n = s.hits.length, dead = !n;
    count.textContent = !s.q ? '' : n ? `${(s.at + 1).toLocaleString()} of ${n.toLocaleString()}` : 'Not found';
    count.classList.toggle('none', !!s.q && !n);
    for (const b of [one, all, prev, next]) b.disabled = dead;
    if (go && n) { show?.(hit()[0]); view.dom.querySelector('.hit.now')?.scrollIntoView({ block: 'center', behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' }); }
  };
  const step = (n) => { const s = state(); if (s.hits.length) { say({ at: (s.at + n + s.hits.length) % s.hits.length }); told(true); } };
  const put = (tr, [a, b]) => (by.value ? tr.insertText(by.value, a, b) : tr.delete(a, b));
  const replace = () => { const x = hit(); if (!x) return; view.dispatch(put(view.state.tr, x).setMeta(key, { near: x[0] + by.value.length })); told(true); };
  const replaceAll = () => {
    const { hits } = state(), n = hits.length;
    if (!n) return;
    const tr = view.state.tr;
    for (const x of [...hits].reverse()) put(tr, x); // from the end, so the places before it stay right
    view.dispatch(tr.setMeta(key, { near: 0 }));
    told();
    count.textContent = 'Replaced';
    count.classList.remove('none');
    toast(`${many(n, 'place')} replaced`, { undo: () => { P.undo(view.state, view.dispatch); if (!el.isConnected) return; told(); q.focus(); } });
  };
  const close = () => { const x = hit(); el.remove(); bars.delete(view); if (view.isDestroyed) return; const tr = view.state.tr.setMeta(key, { q: '' }); if (x && state().q) tr.setSelection(P.TextSelection.create(tr.doc, ...x)); view.dispatch(tr); view.focus(); };
  const btn = (pic, name, run) => h('button.icon-btn', { type: 'button', 'aria-label': name, title: name, onclick: run }, icon(pic));
  const prev = btn('left', 'The one before (Shift Enter)', () => step(-1)), next = btn('chev', 'The next one (Enter)', () => step(1));
  const one = h('button.btn.ghost.small', { type: 'button', onclick: replace }, 'Replace'), all = h('button.btn.ghost.small', { type: 'button', onclick: replaceAll }, 'All');
  const second = h('div.find-row', { hidden: !more }, by, one, all), turn = btn('edit', 'Replace, too', () => { second.hidden = !second.hidden; (second.hidden ? q : by).focus(); });
  const shut = btn('x', 'Close (Esc)', close);
  shut.classList.add('shut');
  const el = h('div.find', { role: 'search' }, h('div.find-row', q, count, flag('Aa', 'Capital letters count', 'letters'), flag('ab|', 'Only whole words', 'words'), prev, next, ...(view.editable ? [turn] : []), shut), second);
  let soon = 0;
  q.addEventListener('input', () => { clearTimeout(soon); soon = setTimeout(() => { say({ q: q.value, near: start }); told(true); }, 90); });
  el.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); }
    if (e.key === 'Enter' && e.target === q) { e.preventDefault(); clearTimeout(soon); if (state().q !== q.value) { say({ q: q.value, near: start }); told(true); } else step(e.shiftKey ? -1 : 1); }
    if (e.key === 'Enter' && e.target === by) { e.preventDefault(); if (e.metaKey || e.ctrlKey) replaceAll(); else replace(); }
  });
  el.open = (also) => { if (also) second.hidden = false; const i = also && q.value ? by : q; i.focus(); i.select(); };
  el.close = close;
  bars.set(view, el);
  (view.dom.closest('.md-cols, .doc-cols') || view.dom).before(el);
  told();
  if (q.value) { say({ q: q.value, near: start }); told(true); }
  el.open(more && !!q.value);
}
export const closeFind = (view) => { bars.get(view)?.remove(); bars.delete(view); };
export const finding = (view) => !!bars.get(view)?.contains(document.activeElement);

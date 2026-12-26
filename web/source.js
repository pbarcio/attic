// A page as the text it is in its file: with colors, line numbers, and the page itself beside it.
import * as P from '/vendor/prose.js';
import { read } from './markdown.js';
import { between } from './meet.js';
import { colors } from './code.js';
import { h, icon, oops, remember } from './lib.js';

const S = new P.Schema({ nodes: { doc: { content: 'line+' }, line: { content: 'text*', marks: '', code: true, parseDOM: [{ tag: 'div', preserveWhitespace: 'full' }, { tag: 'p', preserveWhitespace: 'full' }], toDOM: () => ['div', 0] }, text: {} } }), L = S.nodes.line;
const lines = (text) => P.Fragment.from(text.replace(/\r\n?/g, '\n').split('\n').map((l) => L.create(null, l ? S.text(l) : null)));
const all = (doc, end = '\n') => { const out = []; doc.forEach((n) => out.push(n.textContent)); return out.join(end); };

// ---- colors: line by line; what a line means depends on what is open above it ('' | 'head' | 'math' | a fence and its language)

const INLINE = /(?<esc>\\[!-/:-@[-`{-~])|(?<code>(`+)(?!`).+?(?<!`)\3(?!`))|(?<math>\$\$[^$]+\$\$|\$[^\s$](?:[^$]*[^\s$])?\$(?!\d))|(?<link>!?\[(?:[^\]\\]|\\.)*\])(?<to>\((?:<[^>]*>|[^\s)]*(?:\([^\s)]*\)[^\s)]*)*)(?:\s+"[^"]*")?\)|\[[^\]]*\])|(?<note>\[\^[^\]\s]+\]:?)|(?<url><?https?:\/\/[^\s<>)]+>?)|(?<tag><\/?[a-zA-Z][^>]*>|<!--.*?-->)|(?<strong>\*\*(?=\S).+?(?<=\S)\*\*|__(?=\S).+?(?<=\S)__)|(?<em>(?<![\w*])\*(?=[^\s*]).+?(?<=[^\s*])\*(?!\*)|(?<!\w)_(?=[^\s_]).+?(?<=[^\s_])_(?!\w))|(?<strike>~~.+?~~)|(?<mark>==(?=\S).+?(?<=\S)==)|(?<fill>\{\{[^{}]+\}\})/g;
const LOOK = { esc: 'm-sign', code: 'm-code', math: 'c-num', note: 'c-key', url: 'c-str', tag: 'c-kw', strike: 'm-strike', mark: 'm-mark', fill: 'c-var' };
function inline(s, from, out) {
  for (const m of s.matchAll(INLINE)) {
    const a = from + m.index, b = a + m[0].length, g = m.groups, k = Object.keys(g).find((x) => g[x] !== undefined);
    if (k === 'link') { out.push([a, a + g.link.length, 'c-key'], [a + g.link.length, b, 'c-str']); } else if (k === 'strong' || k === 'em') { out.push([a, b, `m-${k}`]); inline(m[0].slice(k === 'strong' ? 2 : 1, k === 'strong' ? -2 : -1), a + (k === 'strong' ? 2 : 1), out); } else out.push([a, b, LOOK[k]]);
  }
}
function line(s, open, first) { // → { parts: [[from, to, class]], open: for the next line, cls }
  const out = [], done = (next = open, cls = '') => ({ parts: out, open: next, cls });
  if (first && /^---\s*$/.test(s)) { out.push([0, s.length, 'm-sign']); return done('head'); }
  if (open === 'head') { if (/^---\s*$/.test(s)) { out.push([0, s.length, 'm-sign']); return done(''); } const m = /^([\w-]+:)(.*)/.exec(s); if (m) out.push([0, m[1].length, 'c-key'], [m[1].length, s.length, 'c-str']); return done(); }
  const f = /^([\s>]*(?:[-*+]\s+)?)(`{3,}|~{3,})(.*)$/.exec(s);
  if (open.startsWith('`') || open.startsWith('~')) {
    const mark = /^[`~]+/.exec(open)[0];
    if (f && f[2].startsWith(mark) && !f[3].trim()) { out.push([0, s.length, 'm-sign']); return done('', 'in-code'); }
    for (const [a, b, k] of colors(s, open.slice(mark.length))) out.push([a, b, `c-${k}`]);
    return done(open, 'in-code');
  }
  if (open === 'math') { out.push([0, s.length, /\$\$\s*$/.test(s) ? 'm-sign' : 'c-num']); return done(/\$\$\s*$/.test(s) ? '' : 'math'); }
  if (f && (f[2][0] === '~' || !f[3].includes('`'))) { out.push([f[1].length, f[1].length + f[2].length, 'm-sign'], [f[1].length + f[2].length, s.length, 'c-kw']); return done(f[2] + f[3].trim(), 'in-code'); }
  if (/^\s*\$\$/.test(s) && !/\$\$.*\$\$/.test(s)) { out.push([0, s.length, 'm-sign']); return done('math'); }
  if (/^\s{0,3}([-*_])(\s*\1){2,}\s*$/.test(s) || /^:::/.test(s)) { out.push([0, s.length, 'm-sign']); return done(); }
  const head = /^(\s{0,3}#{1,6})\s/.exec(s);
  if (head) { out.push([0, head[1].length, 'm-sign']); inline(s.slice(head[1].length), head[1].length, out); return done('', `m-h m-h${head[1].trim().length}`); }
  let at = 0;
  for (let m; (m = /^(\s*(?:>\s?|[-*+](?=\s|$)|\d{1,9}[.)](?=\s|$)))/.exec(s.slice(at))) && m[0]; at += m[0].length) out.push([at, at + m[0].length, 'm-sign']);
  const box = /^\s*(\[[ xX]\](?=\s|$)|\[![A-Za-z]+\][+-]?)/.exec(s.slice(at));
  if (box && at) { out.push([at, at + box[0].length, 'c-num']); at += box[0].length; }
  if (/^\s*\|/.test(s.slice(at))) { if (/^[\s|:-]+$/.test(s.slice(at))) { out.push([at, s.length, 'm-sign']); return done(); } for (const m of s.slice(at).matchAll(/(?<!\\)\|/g)) out.push([at + m.index, at + m.index + 1, 'm-sign']); }
  inline(s.slice(at), at, out);
  return done();
}
const seen = new WeakMap(); // line -> what came out, as long as the same is open above it
function paint(doc) {
  const out = [];
  let open = '';
  doc.forEach((n, pos, i) => {
    let was = seen.get(n);
    if (!was || was.under !== open || was.first !== !i) { was = { under: open, first: !i, ...line(n.textContent, open, !i) }; seen.set(n, was); }
    if (was.cls) out.push(P.Decoration.node(pos, pos + n.nodeSize, { class: was.cls }));
    for (const [a, b, k] of was.parts) if (b > a) out.push(P.Decoration.inline(pos + 1 + a, pos + 1 + b, { class: k }));
    open = was.open;
  });
  return P.DecorationSet.create(doc, out);
}
const painter = new P.Plugin({ state: { init: (_, s) => paint(s.doc), apply: (tr, old) => (tr.docChanged ? paint(tr.doc) : old) }, props: { decorations(s) { return this.getState(s); } } });

// ---- writing

const around = (sign, end = sign) => (state, go) => {
  const { from, to, $from, $to } = state.selection;
  if ($from.parent !== $to.parent) return true;
  const text = $from.parent.textBetween($from.parentOffset, $to.parentOffset), tr = state.tr, before = $from.parent.textContent.slice(0, $from.parentOffset), after = $from.parent.textContent.slice($to.parentOffset);
  if (before.endsWith(sign) && after.startsWith(end)) { tr.delete(to, to + end.length).delete(from - sign.length, from); go?.(tr); return true; }
  tr.insertText(end, to).insertText(sign, from);
  go?.(tr.setSelection(P.TextSelection.create(tr.doc, from + sign.length, from + sign.length + text.length)));
  return true;
};
const link = (state, go) => { const { from, to, $from, $to } = state.selection; if ($from.parent !== $to.parent) return true; const tr = state.tr.insertText(']()', to).insertText('[', from); go?.(tr.setSelection(P.TextSelection.create(tr.doc, from === to ? from + 1 : to + 3))); return true; };
/** Enter goes on with a list or a quote; on a point with nothing in it, it ends it. */
const enter = (state, go) => {
  const { $from, empty } = state.selection, s = $from.parent.textContent, m = /^(\s*(?:>\s?)*)((?:[-*+]|\d{1,9}[.)])\s+(?:\[[ xX]\]\s+)?)?/.exec(s), sign = m[0];
  if (!empty || !sign || $from.parentOffset < sign.length) return P.splitBlock(state, go);
  if (s === sign && s.trim()) { go?.(state.tr.delete($from.start(), $from.end())); return true; }
  const next = m[1] + (m[2] || '').replace(/^\d+/, (n) => +n + 1).replace(/\[[xX]\]/, '[ ]');
  const tr = state.tr.split($from.pos);
  go?.(tr.insertText(next, tr.selection.from).scrollIntoView());
  return true;
};
const indent = (by) => (state, go) => {
  const { $from, $to, empty } = state.selection, tr = state.tr, list = /^\s*([-*+]|\d+[.)])\s/;
  if (by > 0 && empty && !list.test($from.parent.textContent)) { go?.(tr.insertText('  ')); return true; }
  state.doc.forEach((n, pos, i) => { if (i < $from.index(0) || i > $to.index(0)) return; const at = tr.mapping.map(pos + 1); if (by > 0) { if (n.content.size) tr.insertText('  ', at); } else { const k = /^( {1,2}|\t)/.exec(n.textContent)?.[0].length; if (k) tr.delete(at, at + k); } });
  go?.(tr);
  return true;
};
const swap = (by) => (state, go) => {
  const i = state.selection.$from.index(0), j = state.selection.$to.index(0), { doc } = state, k = by < 0 ? i - 1 : j + 1;
  if (k < 0 || k >= doc.childCount) return true;
  const list = [...doc.children], [x] = list.splice(k, 1), by2 = by * (x.nodeSize);
  list.splice(by < 0 ? j : i, 0, x);
  const tr = state.tr.replaceWith(0, doc.content.size, list);
  go?.(tr.setSelection(P.TextSelection.create(tr.doc, state.selection.anchor + by2, state.selection.head + by2)).scrollIntoView());
  return true;
};
const twice = (state, go) => { const i = state.selection.$to.index(0), n = state.doc.child(i), end = state.selection.$to.after(1); go?.(state.tr.insert(end, n.copy(n.content)).scrollIntoView()); return true; };

/** options: text, row (the line the cursor is in), changed(), upload(file), page(doc) (makes the page to look at: what edit() gives), done(), more (plugins) */
export function source(options) {
  const { changed, upload, done } = options, el = h('div.md'), box = h('div.md-text'), side = h('div.md-page'), spot = h('span.md-spot');
  const crlf = /\r\n/.test(options.text) && !/[^\r]\n/.test(options.text), slice = (t) => new P.Slice(lines(t), 1, 1), text = () => all(view.state.doc, crlf ? '\r\n' : '\n');
  let shown = null, page = null, soon = 0, leader = box;
  const bring = async (files) => { for (const f of files) { try { const x = await upload(f); view.dispatch(view.state.tr.insertText(`${x.image ? '!' : ''}[${x.name.replace(/\.\w+$/, x.image ? '' : '$&').replace(/[[\]\\]/g, '\\$&')}](${x.href})`).scrollIntoView()); } catch (e) { oops(e); } } };
  const make = (t) => P.EditorState.create({ doc: S.nodes.doc.create(null, lines(t.replace(/^﻿/, ''))), plugins: [P.keymap({
    'Mod-z': P.undo, 'Shift-Mod-z': P.redo, 'Mod-y': P.redo, 'Mod-b': around('**'), 'Mod-i': around('*'), 'Mod-e': around('`'), 'Shift-Mod-x': around('~~'), 'Shift-Mod-h': around('=='), 'Mod-k': link, Enter: enter, 'Shift-Enter': P.splitBlock, 'Mod-Enter': P.splitBlock, Tab: indent(1), 'Shift-Tab': indent(-1), 'Alt-ArrowUp': swap(-1), 'Alt-ArrowDown': swap(1), 'Shift-Mod-d': twice,
  }), P.keymap(P.baseKeymap), P.history(), painter, ...(options.more || [])] });
  const where = () => { const { $head, from, to } = view.state.selection; spot.textContent = `Line ${($head.index(0) + 1).toLocaleString()}, column ${$head.parentOffset + 1}${from === to ? '' : ` · ${(view.state.doc.textBetween(from, to, '\n').length).toLocaleString()} chosen`}`; };
  const view = new P.EditorView(box, {
    state: make(options.text), attributes: { role: 'textbox', 'aria-multiline': 'true', 'aria-label': 'Markdown', spellcheck: 'false', autocapitalize: 'off', autocorrect: 'off' },
    dispatchTransaction(tr) { view.updateState(view.state.apply(tr)); where(); if (tr.docChanged) { if (!tr.getMeta('taken')) changed(); clearTimeout(soon); soon = setTimeout(draw, 300); } },
    clipboardTextParser: slice, clipboardTextSerializer: (s) => s.content.textBetween(0, s.content.size, '\n'),
    handlePaste(v, e) {
      const d = e.clipboardData, t = d?.getData('text/plain') || '', files = [...d?.files || []], { from, to, empty } = v.state.selection;
      if (!t && files.length) { bring(files); return true; }
      if (!t) return false;
      v.dispatch(/^https?:\/\/\S+$/.test(t.trim()) && !empty ? v.state.tr.insertText(`](${t.trim()})`, to).insertText('[', from) : v.state.tr.replaceSelection(slice(t)).scrollIntoView());
      return true;
    },
    handleDrop(v, e, s, moved) { const files = [...e.dataTransfer?.files || []]; if (moved || !files.length) return false; e.preventDefault(); bring(files); return true; },
  });
  function draw() {
    if (side.hidden || view.isDestroyed) return;
    page = read(all(view.state.doc));
    if (shown) shown.replace(page.doc); else { shown = options.page(page.doc); side.append(shown.el); }
    if (leader === box) follow();
  }
  /** Both sides show the same place: line by line on the left, block by block on the right. */
  const follow = () => {
    if (!shown || side.hidden || box.scrollHeight <= box.clientHeight + 2) return;
    const left = view.dom.children, right = shown.view.dom.children, rows = page.lines, top = (x) => x.offsetTop, n = Math.min(rows.length, right.length);
    if (!n) return;
    const y = (k) => (k < n ? top(right[k]) : side.scrollHeight), row = (k) => (k < n ? top(left[Math.min(rows[k], left.length - 1)]) : box.scrollHeight), [a, b, from, to] = leader === box ? [row, y, box, side] : [y, row, side, box], at = from.scrollTop;
    if (at + from.clientHeight >= from.scrollHeight - 2) { to.scrollTop = to.scrollHeight; return; }
    let k = 0;
    while (k < n - 1 && a(k + 1) <= at) k++;
    const f = Math.max(0, Math.min(1, (at - a(k)) / Math.max(1, a(k + 1) - a(k))));
    to.scrollTop = at < a(0) ? 0 : b(k) + f * (b(k + 1) - b(k));
  };
  for (const x of [box, side]) { x.addEventListener('scroll', () => { if (leader === x) follow(); }, { passive: true }); for (const e of ['pointerenter', 'wheel', 'touchstart', 'focusin']) x.addEventListener(e, () => { leader = x; }, { passive: true }); }
  const twin = h('button.btn.ghost.small.md-twin', { type: 'button', 'aria-pressed': 'true', onclick: () => { remember('beside', side.hidden ? '' : 'no'); beside(); view.focus(); } }, icon('columns'), 'The page beside it');
  const beside = () => { side.hidden = remember('beside') === 'no' || el.clientWidth < 780; twin.hidden = el.clientWidth < 780; twin.setAttribute('aria-pressed', String(!side.hidden)); el.classList.toggle('md-two', !side.hidden); draw(); };
  el.append(h('div.md-bar', spot, h('span.md-more'), twin, h('button.btn.ghost.small', { type: 'button', onclick: done }, icon('page'), 'Back to the page')), h('div.md-cols', box, side));
  const wide = new ResizeObserver(() => requestAnimationFrame(() => { if (!view.isDestroyed) beside(); }));
  wide.observe(el);
  where();
  const goTo = (row, top) => { const i = Math.max(0, Math.min(row, view.state.doc.childCount - 1)); let pos = 0; for (let k = 0; k < i; k++) pos += view.state.doc.child(k).nodeSize; view.dispatch(view.state.tr.setSelection(P.TextSelection.near(view.state.doc.resolve(pos + 1)))); view.focus(); const r = view.dom.children[i]?.getBoundingClientRect(); if (!r) return; if (el.classList.contains('md-two')) box.scrollTop = view.dom.children[i].offsetTop - 40; else scrollBy(0, r.top - (top ?? innerHeight / 3)); };
  /** Somebody else has changed the page: only what is different is changed, and the cursor stays. */
  const take = (t) => { const { tr } = view.state; between(view.state.doc, S.nodes.doc.create(null, lines(t.replace(/^\ufeff/, '')))).steps.forEach((s) => tr.step(s)); if (tr.docChanged) view.dispatch(tr.setMeta('taken', true).setMeta('addToHistory', false)); };
  return { el, view, text, take, row: () => view.state.selection.$head.index(0), set: (t) => { const row = view.state.selection.$head.index(0); view.updateState(make(t)); draw(); if (view.hasFocus()) goTo(row); }, goTo, destroy() { clearTimeout(soon); wide.disconnect(); shown?.destroy(); view.destroy(); el.remove(); } };
}

// Whole blocks of a page: the handle beside them, dragging them, and folding what stands under a heading.
import * as P from '/vendor/prose.js';
import { schema, toMarkdown, headings } from './markdown.js';
import { turns } from './editor.js';
import { unfold, openAtFirst } from './parts.js';
import { h, icon, menu, copyText } from './lib.js';

const N = schema.nodes, { Decoration, DecorationSet, Plugin, PluginKey } = P;
const isList = (n) => n.type === N.bullets || n.type === N.numbers;

// ---- folding: only how it looks, the page itself knows nothing of it

const folding = new PluginKey('fold');
/** Where the part under the heading number i ends: before the next one that is as large. */
const end = (doc, i) => { const { level } = doc.child(i).attrs; let k = i + 1; while (k < doc.childCount && !(doc.child(k).type === N.heading && doc.child(k).attrs.level <= level)) k++; return k; };
const starts = (doc) => { const out = []; doc.forEach((n, pos) => out.push(pos)); return out; };
function tucked(doc, at) { // the blocks nobody sees: [first, after the last] of each heading that is folded
  const pos = starts(doc);
  return at.map((p) => { const i = pos.indexOf(p); return i < 0 || doc.child(i).type !== N.heading ? null : { at: p, i, end: end(doc, i) }; }).filter((x) => x && x.end > x.i + 1);
}
function fresh(doc, at) {
  const list = tucked(doc, at), pos = starts(doc), out = [];
  doc.forEach((n, p, i) => { if (n.type === N.heading && end(doc, i) > i + 1) out.push(Decoration.node(p, p + n.nodeSize, { class: list.some((x) => x.i === i) ? 'folds folded' : 'folds' })); });
  const hidden = new Set(list.flatMap((x) => Array.from({ length: x.end - x.i - 1 }, (_, k) => x.i + 1 + k)));
  for (const i of hidden) out.push(Decoration.node(pos[i], pos[i] + doc.child(i).nodeSize, { class: 'tucked' }));
  return { at: list.map((x) => x.at), hidden, set: DecorationSet.create(doc, out) };
}
const inIt = (state, p, i = state.selection.$head.index(0)) => tucked(state.doc, [p]).some((x) => i > x.i && i < x.end);
/** names(): the headings that are folded when the page is opened. */
export const folds = (names = () => []) => new Plugin({ key: folding, state: {
  init: (_, s) => { const was = names(); return fresh(s.doc, headings(s.doc).filter((x) => was.includes(x.slug)).map((x) => x.pos)); },
  apply(tr, old, _, now) {
    const m = tr.getMeta(folding);
    if (!m && !tr.docChanged && !(tr.selectionSet && old.at.length)) return old;
    let { at } = old;
    const moved = tr.getMeta('moved');
    if (tr.docChanged) at = at.map((p) => (moved && p >= moved.from && p < moved.to ? { pos: p - moved.from + moved.now } : tr.mapping.mapResult(p, 1))).filter((r) => !r.deleted).map((r) => r.pos);
    if (m?.all) at = m.all; else if (m?.flip !== undefined) at = at.includes(m.flip) ? at.filter((p) => p !== m.flip) : [...at, m.flip];
    if (!m) at = at.filter((p) => !inIt(now, p)); // whoever writes in a part that is folded wants to see it
    return fresh(now.doc, at);
  },
}, props: {
  decorations(s) { return this.getState(s).set; },
  handleDOMEvents: { mousedown(view, e) { // the sign after a heading; it is drawn by the style sheet, so it is found by where it is
    const el = e.target.closest?.('.folds');
    if (!el || e.button) return false;
    const range = document.createRange();
    range.selectNodeContents(el);
    const r = [...range.getClientRects()].at(-1);
    if (!r || e.clientX < r.right || e.clientX > r.right + 40 || e.clientY < r.top - 6 || e.clientY > r.bottom + 6) return false;
    e.preventDefault();
    flip(view, view.posAtDOM(el, 0) - 1);
    return true;
  } },
} });
export function flip(view, pos) {
  const { state } = view, tr = state.tr.setMeta(folding, { flip: pos });
  if (!isFolded(state, pos) && inIt(state, pos)) tr.setSelection(P.TextSelection.create(state.doc, pos + 1 + state.doc.nodeAt(pos).content.size)); // the cursor stays where one can see it
  view.dispatch(tr);
}
export const isFolded = (state, pos) => !!folding.getState(state)?.at.includes(pos);
export const anyFolded = (state) => !!folding.getState(state)?.at.length;
/** Every part folded, or none. */
export const flipAll = (view) => { const { doc } = view.state, tr = view.state.tr.setMeta(folding, { all: anyFolded(view.state) ? [] : starts(doc).filter((p, i) => doc.child(i).type === N.heading) }); view.dispatch(anyFolded(view.state) ? tr : tr.setSelection(P.Selection.findFrom(doc.resolve(0), 1, true) || P.Selection.atStart(doc))); };
/** Unfolds whatever hides a place. */
export const reveal = (view, pos) => {
  const at = folding.getState(view.state)?.at || [], i = view.state.doc.resolve(Math.min(pos, view.state.doc.content.size)).index(0), all = at.filter((p) => !inIt(view.state, p, i));
  if (all.length !== at.length) view.dispatch(view.state.tr.setMeta(folding, { all }));
  unfold(view, pos);
};
export const refold = (view, names) => { const all = headings(view.state.doc).filter((x) => names.includes(x.slug)).map((x) => x.pos); if (all.length) view.dispatch(view.state.tr.setMeta(folding, { all })); };
/** The names of the headings that are folded, to have them so again. */
export const foldedNames = (state) => { const at = folding.getState(state)?.at || []; return at.length ? headings(state.doc).filter((x) => at.includes(x.pos)).map((x) => x.slug) : []; };

// ---- which block is where

/** The block (or the point of a list) at a height of the screen: { pos, node, el, r }. */
function blockAt(view, y, parent = view.state.doc, base = 0) {
  let found = null;
  parent.forEach((node, off) => {
    if (node.type === N.summary) return; // it belongs to its section
    const el = view.nodeDOM(base + off), r = el instanceof Element && el.getBoundingClientRect();
    if (r?.height && (r.top <= y || !found)) found = { pos: base + off, node, el, r };
  });
  if (!found) return null;
  const { node, pos } = found;
  if (isList(node)) return blockAt(view, y, node, pos + 1) || found;
  if (node.type === N.fold) { const b = blockAt(view, y, node, pos + 1); return b && y >= b.r.top - 4 && y <= b.r.bottom + 4 ? b : found; }
  let deeper = null;
  if (node.type === N.item) node.forEach((n, off) => { if (isList(n)) { const r = view.nodeDOM(pos + 1 + off)?.getBoundingClientRect(); if (r?.height && y >= r.top) deeper = blockAt(view, y, n, pos + 2 + off); } }); // a list inside of it has points of its own
  return deeper || found;
}
/** The one with the cursor. */
export function blockOf(state) {
  const { $from } = state.selection;
  let d = $from.depth;
  while (d > 1 && $from.node(d).type !== N.item && !($from.node(d - 1).type === N.fold && $from.index(d - 1))) d--;
  return d ? $from.before(d) : $from.pos;
}
/** Where a block ends, with what is folded under it. */
const wholeEnd = (state, pos) => { const { doc } = state; if (!isFolded(state, pos)) return pos + doc.nodeAt(pos).nodeSize; const all = starts(doc); return all[end(doc, all.indexOf(pos))] ?? doc.content.size; };
/** What goes along with a block: what is folded under it, and everything that is selected with it. */
function together(state, pos) {
  const $pos = state.doc.resolve(pos), d = $pos.depth, i = $pos.index(), { $from, $to, empty } = state.selection, same = !empty && $from.depth >= d && $to.depth >= d && $from.start(d) === $pos.start() && $to.start(d) === $pos.start();
  const a = same ? Math.max($pos.parent.type === N.fold ? 1 : 0, $from.index(d)) : i, b = same ? $to.index(d) : i, many = a < b && i >= a && i <= b;
  if (!many) return { from: pos, to: wholeEnd(state, pos) };
  const at = (k) => $pos.posAtIndex(k);
  return { from: at(a), to: d ? at(b + 1) : wholeEnd(state, at(b)) };
}
/** Takes blocks out. A list, or a box, that has nothing in it any more goes as well. */
function cutOut(tr, from, to) {
  const $a = tr.doc.resolve(from);
  let d = $a.depth;
  while (d > 0 && from === $a.start(d) && to === $a.end(d)) { from = $a.before(d); to = $a.after(d); d--; }
  const $b = tr.doc.resolve(from);
  return $b.parent.canReplace($b.index(), tr.doc.resolve(to).index()) ? tr.delete(from, to) : tr.replaceWith(from, to, N.paragraph.create());
}
/** Puts the blocks from … to before or after another one. null: nothing would change. */
function carry(state, from, to, target, after) {
  const { doc, selection } = state, node = doc.nodeAt(target), what = doc.slice(from, to).content, items = what.firstChild.type === N.item, onItem = node.type === N.item;
  const point = (n) => N.item.create({ done: node.attrs.done === null ? null : n.attrs.done ?? false }, n.type === N.item ? n.content : n), points = () => { const out = []; what.forEach((n) => out.push(point(n))); return P.Fragment.from(out); };
  let at = after ? wholeEnd(state, target) : target, put = what, plain = true;
  what.forEach((n) => { plain &&= n.type === N.paragraph || n.type === N.item; });
  if (onItem && plain) put = points();
  else if (items) { const list = doc.resolve(from).parent; put = P.Fragment.from(list.type.create({ tight: list.attrs.tight }, what)); }
  else if (onItem) { const $t = doc.resolve(target); let d = $t.depth; while (d > 1 && ($t.node(d - 1).type === N.item || isList($t.node(d - 1)))) d--; at = after ? $t.after(d) : $t.before(d); } // a heading or a table doesn't go into a list
  if (at >= from && at <= to) return null;
  const tr = state.tr.insert(at, put);
  cutOut(tr, tr.mapping.map(from, 1), tr.mapping.map(to, -1));
  const now = tr.mapping.map(at, -1), by = now - from, keep = put.eq(what) && selection instanceof P.TextSelection && selection.from >= from && selection.to <= to;
  return tr.setSelection(keep ? P.TextSelection.create(tr.doc, selection.anchor + by, selection.head + by) : P.Selection.near(tr.doc.resolve(Math.min(now + 1, tr.doc.content.size)))).setMeta('moved', { from, to, now, end: now + put.size });
}
/** Moves the block with the cursor up or down. */
const nudge = (by) => (state, go) => {
  const { from, to } = together(state, blockOf(state)), hidden = folding.getState(state)?.hidden, $a = state.doc.resolve(by < 0 ? from : to);
  let i = $a.index() - (by < 0 ? 1 : 0);
  while (by < 0 && !$a.depth && i > 0 && hidden?.has(i)) i--;
  if (i < ($a.parent.type === N.fold ? 1 : 0) || i >= $a.parent.childCount) return false;
  const tr = go && carry(state, from, to, $a.posAtIndex(i), by > 0);
  if (tr) go(tr.scrollIntoView());
  return true;
};
const twice = (state, go) => { const { from, to } = together(state, blockOf(state)), by = to - from, s = state.selection, tr = state.tr.insert(to, state.doc.slice(from, to).content); go?.(tr.setSelection(s instanceof P.TextSelection ? P.TextSelection.create(tr.doc, s.anchor + by, s.head + by) : P.Selection.near(tr.doc.resolve(to + 1))).scrollIntoView()); return true; };
export const blockKeys = () => P.keymap({ 'Alt-ArrowUp': nudge(-1), 'Alt-ArrowDown': nudge(1), 'Shift-Mod-d': twice });

// ---- what one can do with a block

/** env.linkTo(name): the address of a heading of this page. at: a place for the menu. */
export function blockMenu(view, at, pos, env, done) {
  if (at instanceof Element) { const r = at.getBoundingClientRect(); at = { x: r.left, y: r.top }; } // the button is gone as soon as the menu has the focus
  const { doc } = view.state, node = doc.nodeAt(pos), { from, to } = together(view.state, pos), $pos = doc.resolve(pos), one = to === wholeEnd(view.state, pos) && from === pos, head = !$pos.depth && node.type === N.heading && end(doc, $pos.index()) > $pos.index() + 1, name = headings(doc).find((x) => x.pos === pos)?.slug;
  const into = (all) => { if (one) view.dispatch(view.state.tr.setSelection(node.isAtom ? P.NodeSelection.create(doc, pos) : all && [N.quote, N.callout].includes(node.type) ? P.TextSelection.between(doc.resolve(pos + 1), doc.resolve(pos + node.nodeSize - 1)) : P.Selection.near(doc.resolve(pos + 1)))); };
  const go = (command) => () => { into(); command(view.state, view.dispatch, view); view.focus(); }, kinds = turns(node);
  menu(at, [
    ...(kinds.length ? [['redo', 'Turn into', () => { menu(at, kinds.map(([pic, title, run]) => [pic, title, () => { into(true); run(view); if (one) view.dispatch(view.state.tr.setSelection(P.Selection.near(view.state.selection.$from))); view.focus(); }])); }]] : []),
    ['plus', 'Add below', () => { const tr = view.state.tr.insert(to, node.type === N.item ? N.item.create({ done: node.attrs.done === null ? null : false }, N.paragraph.create()) : N.paragraph.create()); view.dispatch(tr.setSelection(P.Selection.near(tr.doc.resolve(to + 1))).scrollIntoView()); view.focus(); }],
    ['copy', 'Duplicate', go(twice)], ...($pos.index() > ($pos.parent.type === N.fold ? 1 : 0) ? [['up2', 'Move up', go(nudge(-1))]] : []), ...(to < $pos.end() ? [['down2', 'Move down', go(nudge(1))]] : []), null,
    ...(node.type === N.fold ? [['fold', node.attrs.open ? 'Closed at first' : 'Open at first', () => openAtFirst(view, pos)]] : []), ...(head ? [['fold', isFolded(view.state, pos) ? 'Unfold' : 'Fold', () => flip(view, pos)]] : []), ...(name && env.linkTo ? [['link', 'Copy a link to it', () => copyText(env.linkTo(name))]] : []),
    ...(env.say ? [['talk', 'Comment', () => env.say(view, [from, to])]] : []), ['code', 'Copy as Markdown', () => { const what = doc.slice(from, to).content; return copyText(toMarkdown(what.firstChild.type === N.item ? P.Fragment.from($pos.parent.type.create($pos.parent.attrs, what)) : what)); }], null,
    ['trash', 'Delete', () => { const tr = cutOut(view.state.tr, from, to); view.dispatch(tr.setSelection(P.Selection.near(tr.doc.resolve(Math.min(from, tr.doc.content.size)))).scrollIntoView()); view.focus(); }, true],
  ]);
  if (done) document.querySelector('.menu')?.addEventListener('toggle', (e) => { if (e.newState === 'closed') setTimeout(() => { if (!document.querySelector('.menu')) done(); }); });
}

// ---- the handle

export const handles = (env) => new Plugin({ view(view) {
  const root = view.dom.parentNode, grip = h('button.grip', { type: 'button', 'aria-label': 'Move this block, or press for more', title: 'Drag to move it, press for more', tabindex: '-1', hidden: true }, icon('grip')), mark = h('div.drop-line', { hidden: true }), halo = h('div.halo', { hidden: true });
  let now = null, frame = 0, drag = null;
  root.append(halo, grip, mark);
  const place = (el, x, y, w, t) => { const o = root.getBoundingClientRect(); el.style.left = `${x - o.left}px`; el.style.top = `${y - o.top}px`; if (w !== undefined) el.style.width = `${w}px`; if (t !== undefined) el.style.height = `${t}px`; el.hidden = false; };
  const hide = () => { grip.hidden = true; now = null; };
  const glow = (from, to) => { // shows which blocks are meant
    const all = [];
    view.state.doc.nodesBetween(from, to, (n, pos) => { if (pos >= from) { const el = view.nodeDOM(pos), r = el instanceof Element && el.getBoundingClientRect(); if (r?.height) all.push(r); return false; } return true; });
    if (!all.length) return;
    const l = Math.min(...all.map((r) => r.left)), t = Math.min(...all.map((r) => r.top));
    place(halo, l - 6, t - 3, Math.max(...all.map((r) => r.right)) - l + 12, Math.max(...all.map((r) => r.bottom)) - t + 6);
  };
  const show = (b) => {
    now = b;
    const item = b.node.type === N.item, fold = b.node.type === N.fold, first = item ? b.el.querySelector('p, h1, h2, h3, h4, h5, h6') || b.el : fold ? b.el.querySelector('.summary') : b.el, line = item || fold || (b.node.isTextblock && !b.node.type.spec.code) ? parseFloat(getComputedStyle(first).lineHeight) || 26 : 40, dot = item && b.node.attrs.done === null;
    place(grip, b.r.left - (dot ? 46 : 27), first.getBoundingClientRect().top + (line - 26) / 2);
  };
  const move = (e) => {
    if (drag || frame || e.pointerType === 'touch') return;
    const { clientX: x, clientY: y } = e;
    frame = requestAnimationFrame(() => {
      frame = 0;
      if (view.isDestroyed || drag || document.querySelector('.menu')) return;
      const r = view.dom.getBoundingClientRect();
      if (x < r.left - 70 || x > r.right + 20 || y < r.top - 6 || y > r.bottom + 6 || document.querySelector('dialog[open]')) { hide(); return; }
      const b = blockAt(view, y);
      if (!b) hide(); else if (now?.pos !== b.pos || now.node !== b.node || Math.abs(now.r.top - b.r.top) > 1 || now.r.left !== b.r.left) show(b);
    });
  };
  const aim = (y) => { // where it would go: before or after the block at this height
    const b = blockAt(view, y);
    drag.at = null;
    if (!b || (b.pos >= drag.from && b.pos < drag.to)) { mark.hidden = true; return; }
    const after = y > b.r.top + b.r.height / 2;
    drag.at = { pos: b.pos, after };
    place(mark, b.r.left, after ? b.r.bottom + 3 : b.r.top - 5, b.r.width);
  };
  const roll = () => { // near the edge of the window the page moves along
    if (!drag?.on) return;
    const by = drag.y < 110 ? drag.y - 110 : drag.y > innerHeight - 70 ? drag.y - innerHeight + 70 : 0;
    if (by) { scrollBy(0, by / 5); aim(drag.y); glow(drag.from, drag.to); }
    requestAnimationFrame(roll);
  };
  const over = (drop) => {
    const d = drag;
    drag = null;
    mark.hidden = halo.hidden = true;
    root.classList.remove('dragging');
    d?.ghost?.remove();
    if (!d?.on) return;
    const tr = drop && d.at && carry(view.state, d.from, d.to, d.at.pos, d.at.after);
    if (tr) { view.dispatch(tr); { const m = tr.getMeta('moved'); glow(m.now, m.end); } halo.classList.add('landed'); setTimeout(() => { halo.classList.remove('landed'); if (!drag) halo.hidden = true; }, 800); }
    hide();
    view.focus();
  };
  grip.addEventListener('pointerdown', (e) => { if (e.button || !now) return; e.preventDefault(); grip.setPointerCapture(e.pointerId); drag = { ...together(view.state, now.pos), pos: now.pos, x: e.clientX, y0: e.clientY, y: e.clientY, on: false, at: null }; });
  grip.addEventListener('pointermove', (e) => {
    if (!drag) return;
    drag.y = e.clientY;
    if (!drag.on) {
      if (Math.abs(e.clientX - drag.x) + Math.abs(e.clientY - drag.y0) < 5) return;
      drag.on = true;
      root.classList.add('dragging');
      drag.ghost = h('div.carried', view.state.doc.textBetween(drag.from, drag.to, ' ', ' ').trim().slice(0, 60) || 'This block');
      document.body.append(drag.ghost);
      glow(drag.from, drag.to);
      roll();
    }
    drag.ghost.style.left = `${e.clientX + 14}px`; drag.ghost.style.top = `${e.clientY + 8}px`;
    aim(e.clientY);
  });
  grip.addEventListener('pointerup', () => {
    const d = drag;
    if (!d || d.on) { over(true); return; }
    drag = null;
    const r = grip.getBoundingClientRect();
    glow(d.from, d.to);
    blockMenu(view, { x: r.left, y: r.bottom }, d.pos, env, () => { if (!drag) halo.hidden = true; });
  });
  grip.addEventListener('pointercancel', () => over(false));
  const esc = (e) => { if (e.key === 'Escape' && drag?.on) { e.preventDefault(); e.stopPropagation(); over(false); } };
  addEventListener('pointermove', move, { passive: true });
  addEventListener('keydown', esc, true);
  return { update: (v, was) => { if (!drag && !was.doc.eq(v.state.doc)) hide(); }, destroy() { cancelAnimationFrame(frame); removeEventListener('pointermove', move); removeEventListener('keydown', esc, true); drag?.ghost?.remove(); drag = null; [grip, mark, halo].forEach((x) => x.remove()); } };
} });

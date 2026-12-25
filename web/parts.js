// Parts of a page that are more than text: sections that fold, footnotes, and the list of what is on the page.
import * as P from '/vendor/prose.js';
import { schema, headings } from './markdown.js';
import { h, icon } from './lib.js';

const N = schema.nodes, { Decoration } = P;
const still = (el) => { el.contentEditable = 'false'; return el; };
const depthOf = ($pos, type) => { for (let d = $pos.depth; d > 0; d--) if ($pos.node(d).type === type) return d; return 0; };
/** Every reference and every footnote, and which number belongs to a name: they count in the order the text mentions them. */
export function notes(doc) {
  const refs = [], defs = new Map(), numbers = new Map();
  doc.descendants((n, pos) => { if (n.type === N.note) refs.push({ id: n.attrs.id, pos }); else if (n.type === N.footnote && !defs.has(n.attrs.id)) defs.set(n.attrs.id, { pos, node: n }); return !n.isTextblock || n.inlineContent; });
  for (const { id } of refs) if (defs.has(id) && !numbers.has(id)) numbers.set(id, numbers.size + 1);
  return { refs, defs, numbers };
}

/** What the painter of the editor adds for them. */
export function partMarks(state, write) {
  const { doc, selection: { $head } } = state, out = [], tocs = [];
  let any = false;
  doc.descendants((n, pos) => {
    if (n.type === N.toc) tocs.push(pos);
    if (n.type === N.note || n.type === N.footnote) any = true;
    if (write && n.type === N.summary && !n.content.size) out.push(Decoration.node(pos, pos + n.nodeSize, { class: 'hint always', 'data-hint': 'What is in here?' }));
    if (n.type === N.fold && $head.pos > pos + 1 + n.firstChild.nodeSize && $head.pos < pos + n.nodeSize) out.push(Decoration.node(pos, pos + n.nodeSize, {}, { cursor: true }));
    return !n.isTextblock || n.type === N.paragraph;
  });
  if (tocs.length) { const heads = JSON.stringify(headings(doc).map((x) => [x.level, x.text])); for (const pos of tocs) out.push(Decoration.node(pos, pos + 1, {}, { heads })); }
  if (any) {
    const { refs, defs, numbers } = notes(doc);
    for (const { id, pos } of refs) out.push(Decoration.node(pos, pos + 1, {}, { n: numbers.get(id) || 0 }));
    for (const [id, { pos, node }] of defs) out.push(Decoration.node(pos, pos + node.nodeSize, {}, { n: numbers.get(id) || 0 }));
  }
  return out;
}
const spec = (decos, key) => decos.find((d) => d.spec[key] !== undefined)?.spec[key];

const near = (el, block = 'center') => el?.scrollIntoView({ block, behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' });
const blink = (el) => { if (!el) return; el.classList.remove('lit'); void el.offsetWidth; el.classList.add('lit'); setTimeout(() => el.classList.remove('lit'), 1600); };
/** To the footnote with this name, or from it back to the text. */
function toNote(view, env, id) {
  const it = notes(view.state.doc).defs.get(id);
  if (!it) return;
  env.reveal?.(view, it.pos); unfold(view, it.pos);
  const el = view.nodeDOM(it.pos);
  if (env.write) { view.dispatch(view.state.tr.setSelection(P.Selection.near(view.state.doc.resolve(it.pos + it.node.nodeSize - 1), -1))); view.focus(); }
  near(el); blink(el);
}
function toText(view, env, id) {
  const it = notes(view.state.doc).refs.find((x) => x.id === id);
  if (!it) return false;
  env.reveal?.(view, it.pos); unfold(view, it.pos);
  if (env.write) { view.dispatch(view.state.tr.setSelection(P.TextSelection.create(view.state.doc, it.pos + 1))); view.focus(); }
  const el = view.nodeDOM(it.pos);
  near(el); blink(el);
  return true;
}
/** Opens every section around a place. */
export function unfold(view, pos) {
  const $pos = view.state.doc.resolve(Math.min(pos, view.state.doc.content.size));
  for (let d = $pos.depth; d > 0; d--) if ($pos.node(d).type === N.fold && $pos.index(d) > 0) view.nodeDOM($pos.before(d))?.unfold?.();
}

export const partViews = (env) => ({
  fold(node, view, pos, decos) {
    let open = node.attrs.open;
    const sign = still(h('button.fold-sign', { type: 'button' }, icon('chev'))), inner = h('div'), dom = h('div.folding', sign, inner);
    const draw = () => { dom.classList.toggle('open', open); sign.setAttribute('aria-expanded', String(open)); sign.setAttribute('aria-label', open ? 'Close this section' : 'Open this section'); };
    const flip = () => {
      open = !open;
      const at = pos(), { $head } = view.state.selection, n = view.state.doc.nodeAt(at), begin = at + 1 + n.firstChild.nodeSize;
      if (!open && env.write && $head.pos > begin - 1 && $head.pos < at + n.nodeSize) view.dispatch(view.state.tr.setSelection(P.TextSelection.create(view.state.doc, begin - 1))); // the cursor stays where one can see it
      draw();
    };
    sign.addEventListener('mousedown', (e) => e.preventDefault());
    sign.addEventListener('click', flip);
    if (!env.write) inner.addEventListener('click', (e) => { if (e.target.closest('.summary')?.parentNode === inner && getSelection().isCollapsed) flip(); });
    if (spec(decos, 'cursor')) open = true;
    draw();
    dom.unfold = () => { if (!open) { open = true; draw(); } };
    return { dom, contentDOM: inner, stopEvent: (e) => sign.contains(e.target), ignoreMutation: (m) => m.type !== 'selection' && !inner.contains(m.target), update(n, d) {
      if (n.type !== N.fold) return false;
      if (n.attrs.open !== node.attrs.open) open = n.attrs.open;
      if (spec(d, 'cursor')) open = true;
      node = n;
      draw();
      return true;
    } };
  },
  note(node, view, pos, decos) {
    const b = h('button', { type: 'button', tabindex: env.write ? '-1' : null }), dom = h('sup.fn', { 'data-note': node.attrs.id }, b);
    const draw = (d) => { const n = spec(d, 'n'); b.textContent = n || node.attrs.id; b.setAttribute('aria-label', n ? `Footnote ${n}` : `There is no footnote “${node.attrs.id}”`); dom.classList.toggle('dead', !n); };
    draw(decos);
    b.addEventListener('mousedown', (e) => e.preventDefault());
    b.addEventListener('click', () => toNote(view, env, node.attrs.id));
    return { dom, stopEvent: (e) => !/^(drag|drop)/.test(e.type), ignoreMutation: () => true, selectNode: () => dom.classList.add('chosen'), deselectNode: () => dom.classList.remove('chosen'), update: (n, d) => { if (n.type !== N.note || n.attrs.id !== node.attrs.id) return false; draw(d); return true; } };
  },
  footnote(node, view, pos, decos) {
    const b = still(h('button.foot-sign', { type: 'button' })), inner = h('div'), dom = h('div.footnote', { 'data-footnote': node.attrs.id }, b, inner);
    const draw = (d) => { const n = spec(d, 'n'); b.textContent = n ? `${n}.` : node.attrs.id; b.disabled = !n; b.title = n ? 'Back to the text' : 'The text doesn’t mention this footnote'; b.setAttribute('aria-label', n ? `Footnote ${n}, back to the text` : `Footnote ${node.attrs.id}, not mentioned in the text`); dom.classList.toggle('unused', !n); };
    draw(decos);
    b.addEventListener('mousedown', (e) => e.preventDefault());
    b.addEventListener('click', () => toText(view, env, node.attrs.id));
    return { dom, contentDOM: inner, stopEvent: (e) => b.contains(e.target), ignoreMutation: (m) => m.type !== 'selection' && !inner.contains(m.target), update: (n, d) => { if (n.type !== N.footnote || n.attrs.id !== node.attrs.id) return false; draw(d); return true; } };
  },
  toc(node, view, pos, decos) {
    const dom = h('div.in-page');
    let was = null;
    const draw = (d) => {
      const heads = spec(d, 'heads') || '[]';
      if (heads === was) return;
      was = heads;
      const list = JSON.parse(heads), low = Math.min(...list.map(([l]) => l));
      dom.replaceChildren(h('b', 'Contents'), ...(list.length ? list.map(([level, text], i) => h('button', { type: 'button', style: { '--in': level - low }, onclick: () => env.goTo(headings(view.state.doc)[i]?.pos) }, text || 'Without a name')) : [h('p', 'The headings of this page will be listed here.')]));
    };
    draw(decos);
    return { dom, stopEvent: (e) => !!e.target.closest?.('button') && !/^(drag|drop)/.test(e.type), ignoreMutation: () => true, selectNode: () => dom.classList.add('chosen'), deselectNode: () => dom.classList.remove('chosen'), update: (n, d) => { if (n.type !== N.toc) return false; draw(d); return true; } };
  },
});
/** What stands in a footnote, to show it over its number. */
export const lookAtNote = (view, id) => { const it = notes(view.state.doc).defs.get(id), inner = it && view.nodeDOM(it.pos)?.lastChild; if (!inner) return null; const el = h('div.peek.doc', h('div.ProseMirror', [...inner.childNodes].map((x) => x.cloneNode(true)))); el.querySelectorAll('button').forEach((b) => { b.disabled = true; }); return el; };

// ---- making them

/** Makes a section that folds out of the blocks that are selected: the first line is its name. A heading takes along what stands under it. */
export function foldIt(state, go) {
  const { $from, $to } = state.selection, range = $from.blockRange($to, (n) => n.type !== N.item && n.type !== N.fold ? n.canReplaceWith(0, 0, N.fold) || n === state.doc : false) || $from.blockRange($to);
  if (!range || !range.parent.canReplaceWith(range.startIndex, range.endIndex, N.fold) && range.parent.type !== N.fold) return false;
  const { parent, startIndex: a } = range, first = parent.child(a);
  let b = range.endIndex;
  if (first.type === N.heading && b === a + 1) while (b < parent.childCount && !(parent.child(b).type === N.heading && parent.child(b).attrs.level <= first.attrs.level) && parent.child(b).type !== N.footnote) b++;
  if (!go) return true;
  const kids = [];
  for (let i = a; i < b; i++) kids.push(parent.child(i));
  const named = first.isTextblock && !first.type.spec.code, text = named ? first.textBetween(0, first.content.size, ' ', ' ').trim() : '', body = named ? kids.slice(1) : kids;
  const node = N.fold.create({ open: false }, [N.summary.create(null, text ? schema.text(text) : null), ...(body.length ? body : [N.paragraph.create()])]);
  const from = range.start, to = from + kids.reduce((n, k) => n + k.nodeSize, 0), tr = state.tr.replaceWith(from, to, node), after = from + node.nodeSize;
  if (after === tr.doc.content.size) tr.insert(after, N.paragraph.create());
  go(tr.setSelection(P.TextSelection.create(tr.doc, from + 2 + text.length)).scrollIntoView());
  return true;
}
/** The other way: its name becomes a line of text, or a heading. */
export const unwrap = (level = 0) => (state, go) => {
  const { $from } = state.selection, d = depthOf($from, N.fold);
  if (!d) return false;
  const at = $from.before(d), node = $from.node(d), text = node.firstChild.content, first = (level ? N.heading.create({ level }, text) : N.paragraph.create(null, text)), rest = [];
  node.forEach((n, off, i) => { if (i && !(node.childCount === 2 && n.type === N.paragraph && !n.content.size)) rest.push(n); });
  if (go) { const tr = state.tr.replaceWith(at, at + node.nodeSize, [first, ...rest]); go(tr.setSelection(P.TextSelection.create(tr.doc, at + 1 + ($from.depth === d + 1 && $from.index(d) === 0 ? $from.parentOffset : text.size))).scrollIntoView()); }
  return true;
};
/** Opened or closed when somebody comes to the page. */
export const openAtFirst = (view, pos) => view.dispatch(view.state.tr.setNodeAttribute(pos, 'open', !view.state.doc.nodeAt(pos).attrs.open));

/** A footnote here. Its text is written at the end of the page; the cursor goes there. */
export function addNote(state, go, view, id = null, stay = false) {
  const { $from } = state.selection;
  if (!$from.parent.inlineContent || !$from.parent.type.contentMatch.matchType(N.note)) return false;
  const all = notes(state.doc), taken = new Set([...all.defs.keys(), ...all.refs.map((x) => x.id)]);
  if (!id) { let n = 1; while (taken.has(String(n))) n++; id = String(n); }
  if (!go) return true;
  const tr = state.tr.replaceSelectionWith(N.note.create({ id }), false), back = tr.selection.from;
  if (!all.defs.has(id)) {
    // after the one the text mentions before it, else before the next one, else at the end of the page
    const { refs, defs } = notes(tr.doc), i = refs.findIndex((x) => x.id === id), prev = refs.slice(0, i).reverse().find((x) => defs.has(x.id)), next = refs.slice(i + 1).find((x) => defs.has(x.id)), place = prev ? defs.get(prev.id).pos + defs.get(prev.id).node.nodeSize : next && defs.get(next.id).pos;
    const { lastChild } = tr.doc, empty = lastChild.type === N.paragraph && !lastChild.content.size && tr.doc.childCount > 1 && !(back > tr.doc.content.size - lastChild.nodeSize), from = place ?? tr.doc.content.size - (empty ? lastChild.nodeSize : 0);
    tr.replaceWith(from, place ?? tr.doc.content.size, N.footnote.create({ id }, N.paragraph.create()));
    if (!stay) tr.setSelection(P.TextSelection.create(tr.doc, from + 2));
  }
  go(tr.scrollIntoView());
  return true;
}

/** Enter in the name of a section leads into it; Backspace at the beginning takes it apart. */
export const partKeys = {
  Enter(state, go) {
    const { $from, $to } = state.selection;
    if ($from.parent.type !== N.summary || !$to.sameParent($from)) return false;
    if (!go) return true;
    const rest = $to.parent.textContent.slice($to.parentOffset), tr = state.tr, body = $from.node(-1).child(1);
    if ($from.pos < $from.end()) tr.delete($from.pos, $from.end());
    const at = tr.mapping.map($from.after(), -1);
    if (rest || !(body.type === N.paragraph && !body.content.size)) tr.insert(at, N.paragraph.create(null, rest ? schema.text(rest) : null));
    go(tr.setSelection(P.TextSelection.create(tr.doc, at + 1)).scrollIntoView());
    return true;
  },
  Backspace(state, go) {
    const { $from, empty } = state.selection;
    if (!empty || $from.parentOffset) return false;
    if ($from.parent.type === N.summary) return unwrap()(state, go);
    if ($from.depth < 2) return false;
    const box = $from.node(-1), i = $from.index(-1);
    if (box.type === N.fold && i === 1) { // the first line in a section: back to its name
      if (!go) return true;
      const name = $from.before() - 1, tr = state.tr;
      if (!$from.parent.content.size && box.childCount > 2) tr.delete($from.before(), $from.after());
      go(tr.setSelection(P.TextSelection.create(tr.doc, name)).scrollIntoView());
      return true;
    }
    if (box.type === N.footnote && !i && box.childCount === 1 && !$from.parent.content.size) { // an empty footnote goes, and so does its number in the text
      if (!go) return true;
      const { refs } = notes(state.doc), mine = refs.filter((x) => x.id === box.attrs.id), tr = state.tr;
      for (const { pos } of [...mine].reverse()) if (pos < $from.before(-1)) tr.delete(pos, pos + 1);
      const from = tr.mapping.map($from.before(-1)), to = tr.mapping.map($from.after(-1));
      if (tr.doc.childCount === 1) tr.replaceWith(from, to, N.paragraph.create()); else tr.delete(from, to);
      go(tr.setSelection(P.Selection.near(tr.doc.resolve(Math.min(mine.length ? tr.mapping.map(mine[0].pos) : from, tr.doc.content.size)), -1)).scrollIntoView());
      return true;
    }
    return false;
  },
  /** From a footnote back to where the text mentions it. */
  back: (env) => (state, go, view) => { const d = depthOf(state.selection.$from, N.footnote); return !!d && (!go || toText(view, env, state.selection.$from.node(d).attrs.id)); },
};
/** [^1] makes a footnote; "[^1]: " at the beginning of a line is its text. */
export const partRules = [
  P.wrappingInputRule(/^\[\^([^\]\s]+)\]:\s$/, N.footnote, (m) => ({ id: m[1] }), () => false),
  new P.InputRule(/[^\s[]\s?\[\^([^\]\s]+)\]$/, (state, m, from, to) => { let tr = null; const start = to - m[1].length - 2, s = state.apply(state.tr.delete(start, to)); if (!addNote(s, (t) => { tr = t; }, null, m[1], true) || !tr) return null; const all = state.tr.delete(start, to); tr.steps.forEach((x) => all.step(x)); return all.setSelection(P.TextSelection.create(all.doc, start + 1)); }),
];

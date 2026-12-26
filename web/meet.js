// Several people on one page at the same moment: the part that has nothing to do with the screen or the server.
//
// Everybody has the page as all of them know it (doc, at version v), and on top of it what they did themselves and nobody has confirmed
// yet (mine). The server puts what is done in one order. Whoever hears of something takes their own steps back, does what was done,
// and does their own again, moved to where it belongs now. So all of them end up with the same page.
import { schema, read, toMarkdown } from './markdown.js';
import { Plugin, PluginKey, TextSelection, Slice, Fragment, Step, ReplaceStep, Transform } from '/vendor/prose.js';

const key = new PluginKey('meet');
const steps = (tr) => tr.steps.map((step, i) => ({ step, back: step.invert(tr.docs[i]) }));
/** What I have written last, in one go: [from, to] or null. And which of the steps go on with it: they stay there, whatever others write in the same place. */
function went(tr, run) {
  const on = [];
  tr.steps.forEach((s, i) => {
    const map = tr.mapping.maps[i];
    let put = null;
    map.forEach((a, b, c, d) => { put = d > c ? [c, d] : put; });
    on.push(!!run && s instanceof ReplaceStep && s.from === s.to && s.from > run[0] && s.from <= run[1]);
    const old = run && [map.map(run[0], -1), map.map(run[1], 1)];
    run = !put ? old : old && put[0] <= old[1] && put[1] >= old[0] ? [Math.min(old[0], put[0]), Math.max(old[1], put[1])] : put;
    if (run && run[1] <= run[0]) run = null;
  });
  return { run, on };
}
/** Keeps { v, doc, mine, run, pushed } beside the page. pushed: the cursor goes along with what others write there. */
export const meeting = () => new Plugin({ key, historyPreserveItems: true, state: {
  init: (_, s) => ({ v: 0, doc: s.doc, mine: [], run: null, pushed: false }),
  apply(tr, was) {
    if (tr.getMeta(key)) return tr.getMeta(key);
    if (!tr.docChanged) return tr.selectionSet && was.pushed ? { ...was, pushed: false } : was;
    const { run, on } = went(tr, was.run);
    return { ...was, run, pushed: false, mine: [...was.mine, ...steps(tr).map((x, i) => ({ ...x, on: on[i] }))] };
  },
} });
export const at = (state) => key.getState(state);
/** Did somebody else do that? Then nothing has to be saved, and nothing put in order. */
export const theirs = (tr) => !!tr.getMeta(key);
/** From here on the page counts as known. */
export const settle = (state) => state.tr.setMeta(key, { v: at(state).v, doc: state.doc, mine: [], run: null, pushed: false });

/** What was done, in order: [{ step, by }], after version v. me: who I am. Gives the transaction, and the steps as they are between what was known and what is known now. */
export function hear(state, list, me, v = at(state).v + list.length) {
  const was = at(state);
  let own = 0;
  while (own < list.length && own < was.mine.length && list[own].by === me) own++;
  const known = was.mine.slice(0, own).map((x) => x.step), rest = was.mine.slice(own), done = list.slice(own).map((x) => x.step), { tr } = state;
  if (!done.length) {
    const t = new Transform(was.doc);
    if (rest.length) known.forEach((s) => t.step(s));
    return { tr: tr.setMeta(key, { v, doc: rest.length ? t.doc : state.doc, mine: rest, run: was.run, pushed: was.pushed }), steps: known };
  }
  const { doc, mine, now } = again(tr, rest, done), run = was.run && [now(was.run[0], 1), now(was.run[1], -1)];
  const { selection: s } = state, stay = { yes: s.empty && !was.pushed }, side = was.pushed && s.empty ? 1 : -1;
  if (s instanceof TextSelection) { const a = now(s.anchor, side, stay); tr.setSelection(TextSelection.between(tr.doc.resolve(a), tr.doc.resolve(s.empty ? a : now(s.head, side)), -1)); } // what somebody writes where my cursor is comes after it, but if they have written over the word it was in, it goes along with theirs
  return { tr: tr.setMeta('rebased', rest.length).setMeta('addToHistory', false).setMeta(key, { v, doc, mine, run: run && run[1] > run[0] ? run : null, pushed: s.empty && !stay.yes }), steps: [...known, ...done] };
}
const joined = (list) => list.sort((x, y) => x[0] - y[0]).reduce((out, [a, b]) => { const last = out.at(-1); if (last && a <= last[1]) last[1] = Math.max(last[1], b); else if (b > a) out.push([a, b]); return out; }, []);
const moved = (list, map) => list.map(([a, b]) => [map.map(a, 1), map.map(b, -1)]);
/**
 * Takes steps back, does others, and does the first ones again. One step stays one step, or is gone: undo counts on it.
 *
 * Within a line it is not left to step.map(): if two write another word in the same place, that would take a letter of the first word
 * away and put the other letters around it. Here nobody takes away what they didn't know of, and what was written in one go stays in one piece.
 */
function again(tr, rest, others) {
  const n = tr.steps.length, out = [], on = rest.map((x) => ({ yes: x.on })), did = []; // did: where each of mine is now: { at: which step, puts: where what it puts in begins }
  for (let i = rest.length - 1; i >= 0; i--) tr.step(rest[i].back);
  const first = tr.steps.length;
  let theirs = []; // what others have put in: [from, to]
  for (const s of others) {
    tr.step(s);
    const map = tr.mapping.maps.at(-1), more = [];
    map.forEach((a, b, c, d) => { more.push([c, d]); });
    theirs = joined([...moved(theirs, map), ...more]);
  }
  const { doc } = tr;
  /** Where a place of my page, before my step i, is now. */
  const place = (pos, side, i, edge, stay) => { // stay: right behind what it goes on with, as long as that is there. edge: it is the beginning (1) or the end (-1) of what is taken away, and so not in what I wrote beside it
    for (let j = i - 1; j >= 0; j--) {
      const map = rest[j].step.getMap();
      let k = 0, hit = null;
      map.forEach((a, b, c, d) => { if (d > c && pos >= c && pos <= d && !(edge > 0 && pos === d) && !(edge < 0 && pos === c)) hit = [k, pos - c]; k++; });
      if (hit && did[j]) return tr.mapping.slice(did[j].at + 1).map(did[j].puts[hit[0]] + hit[1], side); // at or in what I wrote there: it stays there
      pos = map.invert().map(pos, side);
    }
    if (stay?.yes) side = -1;
    for (let k = first; k < tr.mapping.maps.length; k++) { const x = tr.mapping.maps[k].mapResult(pos, side); if (stay?.yes && x.deletedBefore) { stay.yes = false; side = 1; } ({ pos } = x); }
    return pos;
  };
  /** A step within one line. undefined: it isn't one, null: nothing is left of it. */
  const inLine = (s, i, was) => {
    if (!(s instanceof ReplaceStep) || s.slice.openStart || s.slice.openEnd) return undefined;
    const x = was.resolve(s.from);
    if (!x.parent.isTextblock || !x.sameParent(was.resolve(s.to))) return undefined;
    const from = place(s.from, 1, i, s.to > s.from && 1, on[i]), y = tr.doc.resolve(from), size = s.slice.size, one = (a, b, c = s.slice) => ({ step: new ReplaceStep(a, b, c), puts: b - a && c !== s.slice ? a + c.size - size : a, kept: [] });
    if (!y.parent.isTextblock) return undefined;
    if (s.from === s.to) return one(from, from);
    let to = Math.max(from, place(s.to, -1, i, -1));
    if (!y.sameParent(tr.doc.resolve(to))) return undefined;
    if (!theirs.some(([a, b]) => a < to && b > from)) return one(from, to);
    if (size) for (const [a, b] of theirs) if (a <= to && b > to) to = Math.min(b, y.end()); // mine comes after theirs
    const keep = theirs.map(([a, b]) => [Math.max(a, from), Math.min(b, to)]).filter(([a, b]) => b > a);
    let start = from, end = to;
    for (const [a, b] of keep) if (a === start) start = b;
    if (!size) for (const [a, b] of [...keep].reverse()) if (b === end) end = a;
    if (start >= end) return size ? one(to, to) : null;
    const inside = keep.filter(([a, b]) => a >= start && b <= end);
    let all = Fragment.empty;
    const kept = inside.map(([a, b]) => { const at1 = start + all.size; all = all.append(tr.doc.slice(a, b).content); return [at1, start + all.size]; });
    return { ...one(start, end, new Slice(all.append(s.slice.content), 0, 0)), kept };
  };
  rest.forEach(({ step }, i) => {
    const back = n + rest.length - 1 - i, mine = inLine(step, i, back + 1 < first ? tr.docs[back + 1] : tr.docs[first] || doc), s = mine === undefined ? step.map(tr.mapping.slice(back + 1)) : mine?.step;
    if (!s || tr.maybeStep(s).failed) { did.push(null); return; }
    const at1 = tr.steps.length - 1, map = tr.mapping.maps[at1], puts = [];
    tr.mapping.setMirror(back, at1);
    map.forEach((a, b, c) => { puts.push(c); });
    did.push({ at: at1, puts: mine ? [mine.puts] : puts });
    theirs = joined([...moved(theirs, map), ...(mine?.kept || [])]);
    out.push({ step: s, back: s.invert(tr.docs.at(-1)), on: on[i].yes });
  });
  return { doc, mine: out, now: (pos, side, stay) => place(pos, side, rest.length, 0, stay) };
}
/** The page is another one now, x at version v: somebody was away for long, or comes in. What they did themselves is kept. */
export const enter = (state, x, v) => hear(state, between(at(state).doc, x).steps.map((step) => ({ step, by: '' })), null, v);

/**
 * Something was changed outside of here. before: the page as it can be read from what was saved (without a blank at the end of a line,
 * and so on), others: the steps that lead from there to the page as it is, now: as it can be read now. Does the same to the page, on tr.
 */
export function bring(tr, others, before, now) {
  const t = new Transform(before);
  between(before, now).steps.forEach((s) => t.step(s));
  for (const { step } of again(t, steps(t), others).mine) if (tr.maybeStep(step).failed) break;
  return tr;
}

// ---- what is different between two pages

const names = new WeakMap(), name = (n) => { let s = names.get(n); if (s === undefined) names.set(n, s = JSON.stringify(n.toJSON())); return s; };
/** Which blocks of two lists are the same ones: [[i, j], …], in order. */
export function pairs(a, b) {
  const out = [], tail = [];
  let i = 0, x = a.length, y = b.length;
  while (i < x && i < y && (a[i] === b[i] || name(a[i]) === name(b[i]))) out.push([i, i++]);
  while (x > i && y > i && (a[x - 1] === b[y - 1] || name(a[x - 1]) === name(b[y - 1]))) tail.unshift([--x, --y]);
  const n = x - i, m = y - i;
  if (n && m && n * m <= 4e6) {
    const A = a.slice(i, x).map(name), B = b.slice(i, y).map(name), w = m + 1, t = new Uint16Array((n + 1) * w);
    for (let p = n - 1; p >= 0; p--) for (let q = m - 1; q >= 0; q--) t[p * w + q] = A[p] === B[q] ? t[(p + 1) * w + q + 1] + 1 : Math.max(t[(p + 1) * w + q], t[p * w + q + 1]);
    for (let p = 0, q = 0; p < n && q < m;) if (A[p] === B[q]) out.push([i + p++, i + q++]); else if (t[(p + 1) * w + q] >= t[p * w + q + 1]) p++; else q++;
  }
  return [...out, ...tail];
}
/** The page (what read() gave) has got the text "now" by other means: the blocks of doc that are in it are written with its letters from here on. */
export function adopt(page, doc, now) {
  const a = doc.children, b = now.doc.children;
  for (const n of b) page.from.set(n, now.from.get(n));
  const same = pairs(a, b), had = new Set(same.map(([i]) => i));
  for (const [i, j] of same) page.from.set(a[i], now.from.get(b[j]));
  a.forEach((n, i) => { if (n.type.name === 'paragraph' && !n.childCount && !had.has(i)) page.from.delete(n); }); // an empty line at the end that isn't in the file: or two write it in turns, and take it away
  const { head, of, crlf, airy, lines, before, count } = now;
  return Object.assign(page, { head, of, crlf, airy, lines, before, count });
}
/** The page was a and is b now, by what others did: the letters of what stayed the same are kept. text: it is being written as text, so they are kept as well where others changed a word: a sign may have no end yet. */
export function keep(page, a, b, text) {
  const A = a.children, B = b.children, { from } = page, all = pairs(A, B);
  let i = 0, j = 0;
  for (const [x, y] of [...all, [A.length, B.length]]) {
    if (x < A.length && A[x] !== B[y] && !from.has(B[y]) && from.has(A[x])) from.set(B[y], from.get(A[x]));
    for (const [p, q] of text && x > i && y > j ? partners(A.slice(i, x), B.slice(j, y)) : []) {
      const n = B[j + q], was = from.get(A[i + p]);
      if (!was || from.has(n)) continue;
      const one = (s) => schema.node('doc', null, [schema.nodes.pre.create(null, s ? schema.text(s) : null)]), [old, now] = [A[i + p], n].map((k) => one(toMarkdown([k]))), tr = new Transform(one(was.src));
      const src = bring(tr, between(old, tr.doc).steps, old, now).doc.textContent, r = read(src).doc;
      if (r.childCount === 1 && r.firstChild.eq(n)) from.set(n, { ...was, src });
    }
    i = x + 1; j = y + 1;
  }
}
/** The steps from page a to page b, each as small as it can be: what others write beside it, and their cursors, stay where they are. */
export function between(a, b) {
  const tr = new Transform(a);
  inside(tr, 0, a, b);
  if (!tr.doc.eq(b)) tr.step(new ReplaceStep(0, tr.doc.content.size, new Slice(b.content, 0, 0)));
  return tr;
}
const gone = (tr) => tr.steps.reduce((n, s) => { s.getMap().forEach((from, to) => { n += to - from; }); return n; }, 0);
const put = (tr, from, to, nodes) => tr.step(new ReplaceStep(from, to, new Slice(Fragment.from(nodes), 0, 0)));
/** What a block consists of: its blocks, or its words. */
function parts(n) {
  if (!n.isTextblock) return n.children;
  const out = [];
  n.forEach((x) => { if (!x.isText) return out.push(x); let i = 0; for (const [w] of x.text.matchAll(/\s|[^\s]+/g)) { out.push(x.cut(i, i + w.length)); i += w.length; } });
  return out;
}
/** How much two blocks have in common, 0 to 1. */
function likeness(a, b) {
  if (a.type !== b.type && !(a.isTextblock && b.isTextblock && !a.type.spec.code === !b.type.spec.code)) return 0;
  const words = (n) => n.textBetween(0, n.content.size, ' ', ' ').split(/\s+/).filter(Boolean), x = words(a), y = words(b), have = new Map();
  for (const w of x) have.set(w, (have.get(w) || 0) + 1);
  let n = 0;
  for (const w of y) { const c = have.get(w); if (c) { n++; have.set(w, c - 1); } }
  return .1 + (x.length + y.length ? 1.8 * n / (x.length + y.length) : 0);
}
/** Which block of a became which of b, where none is the same. */
function partners(a, b) {
  const n = a.length, m = b.length, out = [];
  if (!n || !m || n * m > 2500) return out;
  const w = m + 1, t = new Float64Array((n + 1) * w), l = new Float64Array(n * m);
  for (let p = n - 1; p >= 0; p--) for (let q = m - 1; q >= 0; q--) { const c = l[p * m + q] = likeness(a[p], b[q]); t[p * w + q] = Math.max(t[(p + 1) * w + q], t[p * w + q + 1], c && c + t[(p + 1) * w + q + 1]); }
  for (let p = 0, q = 0; p < n && q < m;) { const c = l[p * m + q]; if (c && t[p * w + q] === c + t[(p + 1) * w + q + 1]) out.push([p++, q++]); else if (t[p * w + q] === t[(p + 1) * w + q]) p++; else q++; }
  return out;
}
/** Makes what is in block a, which begins at pos, into what is in b. */
function inside(tr, pos, a, b) {
  const A = parts(a), B = parts(b), start = [pos], gaps = [];
  for (const n of A) start.push(start.at(-1) + n.nodeSize);
  let i = 0, j = 0;
  for (const [x, y] of [...pairs(A, B), [A.length, B.length]]) { if (x > i || y > j) gaps.push([i, x, j, y]); i = x + 1; j = y + 1; }
  for (const [x, x1, y, y1] of gaps.reverse()) { // from the end, so that the places before stay the same
    const from = A.slice(x, x1), to = B.slice(y, y1);
    if (a.isTextblock) { put(tr, start[x], start[x1], to); continue; }
    const one = blocks(new Transform(tr.doc), start.slice(x, x1 + 1), from, to), two = from.length && to.length && from.length !== to.length && gone(one) ? piece(new Transform(tr.doc), start[x], from, to) : null;
    (two && gone(two) < gone(one) ? two : one).steps.forEach((s) => tr.step(s));
  }
}
/** Block by block: changed, new, gone. */
function blocks(tr, start, A, B) {
  let x = A.length, y = B.length;
  for (const [p, q] of [...partners(A, B).reverse(), [-1, -1]]) {
    if (x > p + 1 || y > q + 1) put(tr, start[p + 1], start[x], B.slice(q + 1, y));
    if (p < 0) break;
    const a = A[p], b = B[q], t = new Transform(tr.doc);
    try { if (!a.isAtom) { inside(t, start[p] + 1, a, b); if (!a.sameMarkup(b)) t.setNodeMarkup(start[p], b.type, b.attrs, b.marks); } } catch { /* then as a whole */ }
    if (t.doc.nodeAt(start[p]).eq(b)) t.steps.forEach((s) => tr.step(s)); else put(tr, start[p], start[p + 1], [b]);
    x = p; y = q;
  }
  return tr;
}
/** All of it as one piece first: a block that was split, or two that became one. Then what is left. */
function piece(tr, pos, A, B) {
  const rest = tr.doc.content.size - pos - Fragment.from(A).size, now = () => tr.doc.slice(pos, tr.doc.content.size - rest).content;
  try {
    if (A[0].type === B[0].type && !A[0].sameMarkup(B[0])) tr.setNodeMarkup(pos, null, B[0].attrs, B[0].marks);
    const x = now().lastChild, y = B.at(-1), b = Fragment.from([...B.slice(0, -1), x.type === y.type ? x.copy(y.content) : y]), from = now().findDiffStart(b);
    if (from !== null) {
      let { a: x, b: y } = now().findDiffEnd(b);
      const over = from - Math.min(x, y);
      if (over > 0) { x += over; y += over; }
      tr.step(new ReplaceStep(pos + from, pos + x, tr.doc.type.create(null, b).slice(from, y)));
    }
    const C = now().content, start = [pos];
    if (C.length !== B.length) return null;
    for (const n of C) start.push(start.at(-1) + n.nodeSize);
    return blocks(tr, start, C, B);
  } catch { return null; }
}

/** A short number for a text: whether two have the same. */
export function sum(s) {
  let a = 0xdeadbeef, b = 0x41c6ce57;
  for (let i = 0; i < s.length; i++) { const c = s.charCodeAt(i); a = Math.imul(a ^ c, 2654435761); b = Math.imul(b ^ c, 1597334677); }
  a = Math.imul(a ^ (a >>> 16), 2246822507) ^ Math.imul(b ^ (b >>> 13), 3266489909);
  b = Math.imul(b ^ (b >>> 16), 2246822507) ^ Math.imul(a ^ (a >>> 13), 3266489909);
  return (4294967296 * (2097151 & b) + (a >>> 0)).toString(36);
}
export const sumOf = (doc) => sum(JSON.stringify(doc.toJSON()));
/** Steps as they came over the line. What isn't one is an error. */
export const heard = (schema, list) => list.map((x) => Step.fromJSON(schema, x));

const NOTHING = new ReplaceStep(0, 0, Slice.empty), DEEP = 100;
/**
 * Steps of others, done to doc. Not everybody has to mean well: with a share link, strangers may write too. What can't be done, or makes
 * something no editor makes, everybody leaves out in the same way, and so all of them still have the same page. Gives it, and the steps.
 */
export function sane(doc, list) {
  const steps = list.map((x) => {
    try {
      const step = Step.fromJSON(schema, x), places = ['from', 'to', 'gapFrom', 'gapTo', 'insert', 'pos'].map((k) => step[k]).filter((n) => n !== undefined);
      if (!places.length || !places.every((n) => Number.isInteger(n) && n >= 0)) return NOTHING;
      const { doc: next } = step.apply(doc), from = step.from ?? step.pos;
      if (!next) return NOTHING;
      check(next, from, step.getMap().map(Math.max(from, step.to ?? from + 1), 1), 0);
      doc = next;
      return step;
    } catch { return NOTHING; }
  });
  return { doc, steps };
}
/** Is everything between two places what it says it is? */
function check(node, from, to, depth) {
  if (depth > DEEP) throw new RangeError('too deep');
  node.forEach((n, at) => {
    if (at + n.nodeSize < from || at > to) return;
    n.type.checkContent(n.content); // the attributes were looked at when it was made
    const marks = n.marks.reduce((all, m) => m.addToSet(all), []);
    if (marks.length !== n.marks.length || !marks.every((m, i) => m.eq(n.marks[i])) || (n.isText && n.text.includes('\0'))) throw new RangeError('not as it should be');
    check(n, from - at - 1, to - at - 1, depth + 1);
  });
}

// The editor for pages. It works on the page itself, not on signs: what is written is what is seen.
//
// edit(options) gives { el, view, doc(), focus(), destroy() }. options:
//   doc                 what read() of markdown.js gave
//   write               false: only for reading
//   changed(doc, other) something was written; other: by somebody else who has the page open (live.js)
//   moved()             the cursor is somewhere else
//   picture(src)        where the browser gets a picture ('' if it can't be shown)
//   follow(href, e)     a link was pressed
//   upload(file)        puts a file to the page, gives { href, name, image }. Visitors have none
//   find(words)         pages to link to: [{ title, href, where, icon }]
//   below(title)        makes a page below this one, gives { title, href }
//   tools               more plugins, for writing (blocks.js, tables.js, find.js): who only reads doesn't load them
//   block(view, at)     the menu of the block with the cursor; table(view, at): the one of the table
//   tabs(text)          makes a table out of what a spreadsheet gives, or null
//   dead(href)          is that a link that leads nowhere?
//   peek(href)          a look at what a link leads to: { el, end() }, or null
//   own(href)           a link to a page here, made of its address in the browser: { title, href }, or null
//   reveal(view, pos)   makes a place visible that is folded away
//   paper               it goes to a printer
//   say(view, range)    somebody wants to say something about what is selected; spoken(state): the cursor is in words somebody did that with (talk.js)
//   marks               plugins for whoever only reads
//   fields(doc)         what is filled in when a page is made from this one: [[from, to], …]
import * as P from '/vendor/prose.js';
import { schema, piece, toMarkdown, headings, slugger, KIND } from './markdown.js';
import { colors, LANGS, langOf } from './code.js';
import { diagram } from './diagram.js';
import { meeting, theirs } from './meet.js';
import { partViews, partMarks, partKeys, partRules, foldIt, unwrap, addNote, lookAtNote, unfold } from './parts.js';
import { pictureView, pictureBar, alone } from './pictures.js';
import { h, icon, menu, oops, act, toast, touch, copyText, brief } from './lib.js';

const N = schema.nodes, M = schema.marks, { Decoration, DecorationSet, Plugin, PluginKey } = P;
const dark = () => document.documentElement.dataset.theme === 'dark';
let math = null;
/** Draws a formula into el. */
async function formula(el, tex, block) {
  math ??= import('/vendor/math.js').then((m) => m.default);
  try { (await math).render(tex || '\\square', el, { displayMode: block, throwOnError: true }); el.classList.remove('wrong'); } catch (e) { el.textContent = tex; el.title = e.message; el.classList.add('wrong'); }
}

// ---- commands

const inside = (state, ...types) => { const { $from } = state.selection; for (let d = $from.depth; d > 0; d--) if (types.includes($from.node(d).type)) return { node: $from.node(d), pos: $from.before(d), depth: d }; return null; };
const marked = (state, type) => { const { from, to, empty, $from } = state.selection; return empty ? !!type.isInSet(state.storedMarks || $from.marks()) : state.doc.rangeHasMark(from, to, type); };
const heading = (level) => (state, go, view) => (inside(state, N.heading)?.node.attrs.level === level ? P.setBlockType(N.paragraph) : P.setBlockType(N.heading, { level }))(state, go, view);
const isList = (n) => n.type === N.bullets || n.type === N.numbers;
/** Makes a list, another kind of list out of a list, or takes the list away. */
const list = (type, box = null) => (state, go) => {
  const there = inside(state, N.bullets, N.numbers);
  if (!there) return P.wrapInList(type)(state, go && ((tr) => { if (box !== null) tr.doc.nodesBetween(tr.selection.from, tr.selection.to, (n, pos) => { if (n.type === N.item) tr.setNodeAttribute(pos, 'done', false); }); go(tr); }));
  const boxes = there.node.firstChild.attrs.done !== null;
  if (there.node.type === type && boxes === (box !== null)) return P.liftListItem(N.item)(state, go);
  if (go) {
    const tr = state.tr.setNodeMarkup(there.pos, type, { tight: there.node.attrs.tight });
    there.node.forEach((n, at) => tr.setNodeAttribute(there.pos + 1 + at, 'done', box === null ? null : n.attrs.done ?? false));
    go(tr);
  }
  return true;
};
const wrap = (type, attrs) => (state, go) => { const w = inside(state, type); return w && (!attrs || w.node.attrs.kind === attrs.kind) ? P.lift(state, go) : w && attrs ? (go?.(state.tr.setNodeAttribute(w.pos, 'kind', attrs.kind)), true) : P.wrapIn(type, attrs)(state, go); };
/** Puts a block where the cursor is; an empty line becomes it. at: where the cursor goes, counted from the block */
const insert = (make, at = null) => (state, go) => {
  const { $from } = state.selection, node = make(), empty = $from.parent.isTextblock && !$from.parent.content.size && $from.depth > 0;
  let d = $from.depth;
  if (inside(state, N.table)) return false;
  while (d > 0 && !$from.node(d - 1).canReplaceWith($from.index(d - 1), $from.index(d - 1), node.type)) d--;
  if (!d) return false;
  if (go) {
    const from = empty && d === $from.depth ? $from.before(d) : $from.after(d), to = empty && d === $from.depth ? $from.after(d) : from, tr = state.tr.replaceWith(from, to, node);
    const end = from + node.nodeSize, $end = tr.doc.resolve(end);
    if (!$end.nodeAfter) tr.insert(end, N.paragraph.create());
    if (at === null) { tr.setSelection(P.TextSelection.near(tr.doc.resolve(end + 1))); } else tr.setSelection(P.TextSelection.near(tr.doc.resolve(from + at)));
    go(tr.scrollIntoView());
  }
  return true;
};
const table = () => { const row = (type) => N.table_row.create(null, [0, 1, 2].map(() => type.createAndFill())); return N.table.create(null, [row(N.table_header), row(N.table_cell), row(N.table_cell)]); };
const enter = (state, go, view) => {
  const it = inside(state, N.item);
  if (P.isInTable(state)) { // the cell below, or a new row
    const r = P.selectedRect(state);
    if (go) {
      if (r.bottom >= r.map.height) P.addRowAfter(state, (tr) => view.dispatch(tr));
      const now = P.selectedRect(view.state), pos = now.tableStart + now.map.map[now.bottom * now.map.width + now.left];
      view.dispatch(view.state.tr.setSelection(P.TextSelection.near(view.state.doc.resolve(pos + 1))).scrollIntoView());
    }
    return true;
  }
  return it ? P.splitListItem(N.item, { done: it.node.attrs.done === null ? null : false })(state, go) : false;
};
/** Three empty lines at the end of code, or an arrow down there, lead out of it. */
const outOfCode = (state, go) => {
  const { $head, empty } = state.selection;
  if (!empty || !$head.parent.type.spec.code || $head.parentOffset < $head.parent.content.size || !$head.parent.textContent.endsWith('\n\n')) return false;
  if (go) { const tr = state.tr.delete($head.pos - 2, $head.pos), end = tr.mapping.map($head.after()); tr.insert(end, N.paragraph.create()).setSelection(P.TextSelection.near(tr.doc.resolve(end + 1))); go(tr.scrollIntoView()); }
  return true;
};
const hardBreak = P.chainCommands(P.exitCode, (state, go) => { if (state.selection.$from.parent.type.spec.code) return false; if (state.selection.$from.parent.type === N.summary) return true; go?.(state.tr.replaceSelectionWith(N.br.create()).scrollIntoView()); return true; });
const spaces = (n) => (state, go) => { const { $from, $to } = state.selection; if (!$from.parent.type.spec.code) return false; if (go) { const from = $from.start(), text = $from.parent.textContent; if (n > 0 && state.selection.empty) go(state.tr.insertText('  ')); else { const tr = state.tr; for (let i = text.lastIndexOf('\n', $from.parentOffset - 1) + 1, end = $to.parentOffset; i >= 0 && i <= end;) { const at = tr.mapping.map(from + i); if (n > 0) tr.insertText('  ', at); else { const s = /^ {1,2}/.exec(text.slice(i))?.[0].length; if (s) tr.delete(at, at + s); } const next = text.indexOf('\n', i); if (next < 0) break; i = next + 1; } go(tr); } } return true; };

const rules = P.inputRules({ rules: [
  P.textblockTypeInputRule(/^(#{1,6})\s$/, N.heading, (m) => ({ level: m[1].length })),
  P.wrappingInputRule(/^\s*>\s$/, N.quote), P.wrappingInputRule(/^\s*([-+*])\s$/, N.bullets),
  P.wrappingInputRule(/^(\d{1,4})[.)]\s$/, N.numbers, (m) => ({ start: +m[1] }), (m, n) => n.childCount + n.attrs.start === +m[1]),
  new P.InputRule(/^\s*(?:-\s*)?\[([ xX]?)\]\s$/, (state, m, from, to) => { // "[ ] " makes a box, in a list or without one
    const it = inside(state, N.item), tr = state.tr.delete(from, to), done = /x/i.test(m[1]);
    if (it && state.selection.$from.depth === it.depth + 1) return tr.setNodeAttribute(it.pos, 'done', done);
    const $at = tr.doc.resolve(from), range = $at.blockRange();
    return range ? tr.wrap(range, [{ type: N.bullets }, { type: N.item, attrs: { done } }]) : null;
  }),
  new P.InputRule(/^```([\w+#-]*)\s$/, (state, m, from, to) => state.tr.delete(from, to).setBlockType(from, from, N.pre, { lang: m[1] })),
  new P.InputRule(/^\$\$\s$/, (state, m, from, to) => state.tr.delete(from, to).setBlockType(from, from, N.math)),
  new P.InputRule(/^(?:---|___|\*\*\*)$/, (state, m, from) => { const $at = state.doc.resolve(from); if ($at.depth !== 1) return null; const tr = state.tr.replaceWith($at.before(), $at.after(), [N.rule.create(), N.paragraph.create()]); return tr.setSelection(P.TextSelection.near(tr.doc.resolve($at.before() + 2))); }),
  ...[[/(?:^|[^*\p{L}\d])\*\*([^*\s](?:[^*]*[^*\s])?)\*\*$/u, M.strong, 2], [/(?:^|[^*\p{L}\d])\*([^*\s](?:[^*]*[^*\s])?)\*$/u, M.em, 1], [/(?:^|[^_\p{L}\d])_([^_\s](?:[^_]*[^_\s])?)_$/u, M.em, 1], [/(?:^|[^~])~~([^~\s](?:[^~]*[^~\s])?)~~$/, M.strike, 2], [/(?:^|[^=])==([^=\s](?:[^=]*[^=\s])?)==$/, M.mark, 2], [/(?:^|[^`])`([^`]+)`$/, M.code, 1]].map(([re, mark, w]) =>
    new P.InputRule(re, (state, m, from, to) => { const start = to - (m[1].length + 2 * w - 1), tr = state.tr, $at = state.doc.resolve(start); if (M.code.isInSet($at.marks()) || !$at.parent.type.allowsMarkType(mark)) return null; return tr.delete(to - w + 1, to).delete(start, start + w).addMark(start, start + m[1].length, mark.create()).removeStoredMark(mark); })),
  new P.InputRule(/(?:^|[\s(])\$([^\s$](?:[^$]*[^\s$])?)\$$/, (state, m, from, to) => (/^\d/.test(m[1]) && !/[\\^_=+]/.test(m[1]) ? null : state.tr.replaceWith(to - m[1].length - 1, to, N.formula.create({ tex: m[1] })))),
  ...partRules, new P.InputRule(/(^|\s)->$/, '$1→'), new P.InputRule(/(^|[^-])--$/, (state, m, from, to) => (state.selection.$from.parentOffset < 3 ? null : state.tr.insertText('–', to - 1, to))),
] });

const keys = (env) => P.keymap({
  'Mod-z': P.undo, 'Shift-Mod-z': P.redo, 'Mod-y': P.redo, 'Mod-b': P.toggleMark(M.strong), 'Mod-i': P.toggleMark(M.em), 'Mod-u': P.toggleMark(M.u), 'Mod-e': P.toggleMark(M.code), 'Shift-Mod-x': P.toggleMark(M.strike), 'Shift-Mod-h': P.toggleMark(M.mark),
  'Mod-k': (state, go, view) => { linkAt(view, env); return true; }, 'Mod-Alt-m': (state, go, view) => { env.say?.(view); return !!env.say; }, 'Mod-Alt-0': P.setBlockType(N.paragraph), ...Object.fromEntries([1, 2, 3, 4].map((l) => [`Mod-Alt-${l}`, heading(l)])), 'Shift-Mod-7': list(N.numbers), 'Shift-Mod-8': list(N.bullets), 'Shift-Mod-9': list(N.bullets, false),
  Enter: P.chainCommands(outOfCode, partKeys.Enter, enter), 'Shift-Enter': hardBreak, 'Mod-Enter': P.chainCommands(P.exitCode, partKeys.back(env), (state, go) => { const it = inside(state, N.item); if (!it || it.node.attrs.done === null) return false; go?.(state.tr.setNodeAttribute(it.pos, 'done', !it.node.attrs.done)); return true; }),
  Backspace: P.chainCommands(P.undoInputRule, partKeys.Backspace, (state, go) => { // at the beginning of a heading, code or box: first it becomes text
    const { $from, empty } = state.selection;
    if (!empty || $from.parentOffset) return false;
    if ([N.heading, N.pre, N.math].includes($from.parent.type)) return P.setBlockType(N.paragraph)(state, go);
    const it = $from.depth > 1 && $from.node(-1).type === N.item && $from.index(-1) === 0;
    return it ? P.liftListItem(N.item)(state, go) : false;
  }),
  Tab: P.chainCommands(P.goToNextCell(1), spaces(1), P.sinkListItem(N.item), (state, go, view) => (P.isInTable(state) ? enter(state, go, view) : !!inside(state, N.item))), 'Shift-Tab': P.chainCommands(P.goToNextCell(-1), spaces(-1), P.liftListItem(N.item)),
  Escape: P.selectParentNode,
});
const HX = (level) => [`h${level}`, ['Large heading', 'Heading', 'Small heading'][level - 1]];
/** Makes something else of the blocks that are selected, all in one step. First they come out of the lists and boxes they are in. */
function turn(view, stay, command) {
  let s = view.state;
  const tr = s.tr, run = (c) => c(s, (t) => { const r = s.applyTransaction(t); for (const x of r.transactions) x.steps.forEach((y) => tr.step(y)); s = r.state; });
  if (!stay) for (let i = 0; i < 30 && s.selection.$from.depth > 1 && ![N.fold, N.footnote].includes(s.selection.$from.node(-1).type); i++) if (!run(inside(s, N.item) ? P.liftListItem(N.item) : P.lift)) break;
  command(run, () => s);
  if (tr.steps.length) view.dispatch(tr.setSelection(P.Selection.fromJSON(tr.doc, s.selection.toJSON())).scrollIntoView());
}
/** What a block can be made into: [[picture, name, (view) => …], …]. The view has the block selected. */
export function turns(n) {
  const t = n.type, item = t === N.item, box = item && n.attrs.done !== null, to = (type, attrs) => (v) => turn(v, false, (run) => run(P.setBlockType(type, attrs)));
  if (n.isAtom || [N.table, N.raw, N.math, N.footnote].includes(t)) return [];
  if (t === N.fold) return [['text', 'Text', (v) => unwrap()(v.state, v.dispatch)], ...[1, 2, 3].map((l) => [...HX(l), (v) => unwrap(l)(v.state, v.dispatch)])];
  const listed = (type, b) => (v) => turn(v, item, (run, now) => { if (now().selection.$from.parent.type !== N.paragraph) run(P.setBlockType(N.paragraph)); run(list(type, b)); });
  const boxed = (type, attrs) => (v) => turn(v, false, (run) => run(P.wrapIn(type, attrs)));
  return [t !== N.paragraph && ['text', 'Text', to(N.paragraph)], ...[1, 2, 3].map((l) => !(t === N.heading && n.attrs.level === l) && [...HX(l), to(N.heading, { level: l })]),
    ['list2', 'List', listed(N.bullets, null)], ['numbers', 'Numbered list', listed(N.numbers, null)], !box && ['checks', 'Checklist', listed(N.bullets, false)],
    t !== N.quote && ['quote', 'Quote', boxed(N.quote)], t !== N.callout && ['idea', 'Note', boxed(N.callout, { kind: 'NOTE' })], ['fold', 'Section that folds', (v) => turn(v, false, (run) => run(foldIt))], t !== N.pre && ['code', 'Code', to(N.pre)]].filter(Boolean);
}

// ---- how blocks look

const still = (el) => { el.contentEditable = 'false'; return el; };
const own = { stopEvent: (e) => !/^(drag|drop)/.test(e.type), ignoreMutation: () => true };
function views(env) {
  const night = () => !env.paper && dark(); // on paper it is always day
  const change = (view, pos, attrs) => { const at = pos(), n = at === undefined ? null : view.state.doc.nodeAt(at); if (n) view.dispatch(view.state.tr.setNodeMarkup(at, null, { ...n.attrs, ...attrs })); };
  return {
    ...partViews(env),
    item(node, view, pos) {
      if (node.attrs.done === null) return { dom: h('li'), get contentDOM() { return this.dom; }, update: (n) => n.type === N.item && n.attrs.done === null };
      const box = h('input', { type: 'checkbox', checked: node.attrs.done, disabled: !env.write, 'aria-label': 'Done' }), inner = h('div'), dom = h('li.task', { class: node.attrs.done ? 'done' : '' }, still(h('label', box)), inner);
      box.addEventListener('change', () => change(view, pos, { done: box.checked }));
      return { dom, contentDOM: inner, stopEvent: (e) => e.target === box, ignoreMutation: (m) => m.type !== 'selection' && !inner.contains(m.target), update: (n) => { if (n.type !== N.item || n.attrs.done === null) return false; box.checked = n.attrs.done; dom.classList.toggle('done', n.attrs.done); return true; } };
    },
    callout(node, view, pos) {
      const pic = { note: 'idea', tip: 'star', success: 'check', warning: 'warn' }, sign = still(h('button.sign', { type: 'button', 'aria-label': 'Kind of note' })), inner = h('div'), dom = h('div.callout', sign, inner);
      const draw = (n) => { const k = KIND(n.attrs.kind); dom.className = `callout ${k}`; sign.replaceChildren(icon(pic[k])); };
      sign.addEventListener('click', () => env.write && menu(sign, [['idea', 'Note', () => change(view, pos, { kind: 'NOTE' })], ['star', 'Tip', () => change(view, pos, { kind: 'TIP' })], ['check', 'Success', () => change(view, pos, { kind: 'SUCCESS' })], ['warn', 'Warning', () => change(view, pos, { kind: 'WARNING' })]]));
      draw(node);
      return { dom, contentDOM: inner, stopEvent: (e) => sign.contains(e.target), ignoreMutation: (m) => m.type !== 'selection' && !inner.contains(m.target), update: (n) => { if (n.type !== N.callout) return false; draw(n); return true; } };
    },
    pre(node, view, pos) {
      const name = h('button', { type: 'button', 'aria-label': 'Language', disabled: !env.write }), code = h('code', { spellcheck: 'false', autocapitalize: 'off', autocorrect: 'off' }), pic = still(h('div.drawn', { hidden: true })), dom = h('div.code', still(h('div.code-bar', name, h('button.icon-btn', { type: 'button', 'aria-label': 'Copy', title: 'Copy', onclick: act(() => copyText(now.textContent)) }, icon('copy')))), h('pre', code), pic);
      let now = node, was = null, wait = 0;
      name.addEventListener('click', () => { const l = langOf(now.attrs.lang), el = h('select.langs', { 'aria-label': 'Language', onchange: () => { change(view, pos, { lang: el.value }); el.remove(); view.focus(); }, onblur: () => el.remove() }, Object.entries({ ...(LANGS[l] === undefined && { [l]: l }), ...LANGS }).map(([k, v]) => h('option', { value: k, selected: k === l }, v))); name.after(el); el.focus(); try { el.showPicker(); } catch { /* it opens with the next press */ } });
      const draw = () => {
        const l = langOf(now.attrs.lang), key = l === 'mermaid' && now.textContent.trim() ? `${night()}${now.textContent}` : '';
        name.textContent = LANGS[l] ?? l;
        if (key === was) return;
        was = key;
        dom.classList.toggle('has-drawing', !!key);
        pic.hidden = !key;
        clearTimeout(wait);
        if (key) wait = setTimeout(async () => {
          try { const d = await diagram(now.textContent, night()); if (was === key) { pic.replaceChildren(h('img', { src: d.url, alt: 'Diagram', width: Math.round(d.width) || null, height: null }), h('button.icon-btn', { type: 'button', 'aria-label': 'Show the diagram large', title: 'Show it large', onclick: (e) => { e.stopPropagation(); large(d.url); } }, icon('expand'))); dom.classList.remove('wrong'); } } catch (e) { if (was === key) { pic.replaceChildren(h('p', icon('warn'), e.message.split('\n').slice(0, 3).join(' '))); dom.classList.add('wrong'); } }
        }, pic.firstChild ? 500 : 0);
      };
      pic.addEventListener('click', () => { const img = pic.querySelector('img'); if (env.write) view.dispatch(view.state.tr.setSelection(P.TextSelection.near(view.state.doc.resolve(pos() + 1)))); else if (img) large(img.src); });
      draw();
      return { dom, contentDOM: code, stopEvent: (e) => !code.contains(e.target) && !/^(drag|drop)/.test(e.type), ignoreMutation: (m) => m.type !== 'selection' && !code.contains(m.target), update: (n) => { if (n.type !== N.pre) return false; now = n; draw(); return true; } };
    },
    math(node, view, pos) {
      const code = h('code', { spellcheck: 'false', autocapitalize: 'off', autocorrect: 'off' }), pic = still(h('div.math')), dom = h('div.code.has-drawing', h('pre', code), pic);
      let was = null;
      const draw = (n) => { if (was !== n.textContent) { was = n.textContent; formula(pic, was, true); } };
      pic.addEventListener('click', () => env.write && view.dispatch(view.state.tr.setSelection(P.TextSelection.near(view.state.doc.resolve(pos() + 1)))));
      draw(node);
      return { dom, contentDOM: code, stopEvent: (e) => pic.contains(e.target), ignoreMutation: (m) => m.type !== 'selection' && !code.contains(m.target), update: (n) => { if (n.type !== N.math) return false; draw(n); return true; } };
    },
    formula(node, view, pos) {
      const dom = h('span.formula');
      formula(dom, node.attrs.tex);
      dom.addEventListener('click', () => env.write && pop(view, pos(), [['tex', 'Formula, for example a^2 + b^2', node.attrs.tex]], (v) => (v.tex ? change(view, pos, v) : view.dispatch(view.state.tr.delete(pos(), pos() + 1)))));
      return { dom, ...own, update: (n) => { if (n.type !== N.formula) return false; if (n.attrs.tex !== node.attrs.tex) formula(dom, n.attrs.tex); node = n; return true; } };
    },
    image: pictureView(env, large),
  };
}
/** One picture, as large as the window. */
function large(src) {
  const el = h('dialog.large', { onclick: () => el.close(), onclose: () => el.remove() }, h('img', { src, alt: '' }), h('button.icon-btn', { 'aria-label': 'Close' }, icon('x')));
  document.body.append(el);
  el.showModal();
}

// ---- colors, the line that says what to do, where the cursor is

const paint = new WeakMap(); // block -> its colors: only what was changed is looked at again
function look(state, env) {
  const out = partMarks(state, env.write), { $head } = state.selection;
  let names = null;
  state.doc.descendants((n, pos) => {
    if (alone(n)) out.push(Decoration.node(pos, pos + n.nodeSize, { class: `fig ${n.firstChild.attrs.side}` }));
    if (n.type === N.pre) {
      if (!paint.has(n)) paint.set(n, colors(n.textContent, n.attrs.lang));
      for (const [a, b, k] of paint.get(n)) out.push(Decoration.inline(pos + 1 + a, pos + 1 + b, { class: `c-${k}` }));
    }
    if (env.dead && n.isTextblock && !n.type.spec.code) n.forEach((x, at) => { const m = M.link.isInSet(x.marks); if (m && (m.attrs.href[0] === '#' ? !meant(names ??= headings(state.doc), m.attrs.href.slice(1)) : env.dead(m.attrs.href))) out.push(Decoration.inline(pos + 1 + at, pos + 1 + at + x.nodeSize, { class: 'dead' })); });
    return !n.isTextblock;
  });
  if (env.fields) for (const [a, b] of env.fields(state.doc)) out.push(Decoration.inline(a, b, { class: 'field-in' }));
  if (env.write) {
    if ($head.parent.type.spec.code) out.push(Decoration.node($head.before(), $head.after(), { class: 'inside' }));
    const p = $head.parent, only = state.doc.childCount === 1 && !state.doc.firstChild.content.size && state.doc.firstChild.type === N.paragraph;
    if (p.type === N.paragraph && !p.content.size && state.selection.empty && $head.depth === 1) out.push(Decoration.node($head.before(), $head.after(), { class: only ? 'hint always' : 'hint', 'data-hint': only ? 'Write something, or press / for more' : 'Press / for more' }));
    else if (only) out.push(Decoration.node(0, state.doc.firstChild.nodeSize, { class: 'hint always', 'data-hint': 'Write something, or press / for more' }));
  }
  return DecorationSet.create(state.doc, out);
}
const painter = (env) => new Plugin({ state: { init: (_, s) => look(s, env), apply: (tr, old, was, now) => (tr.docChanged || tr.selectionSet || tr.getMeta('look') ? look(now, env) : old) }, props: { decorations(s) { return this.getState(s); } } });

// ---- files that are on their way into the page

const coming = new PluginKey('coming');
const comingPlugin = new Plugin({ key: coming, state: { init: () => DecorationSet.empty, apply(tr, set) {
  set = set.map(tr.mapping, tr.doc);
  const m = tr.getMeta(coming);
  if (m?.add) set = set.add(tr.doc, [Decoration.widget(m.pos, h('span.coming', h('i'), brief(m.name)), { id: m.add, side: 1 })]);
  if (m?.remove) set = set.remove(set.find(null, null, (x) => x.id === m.remove));
  return set;
} }, props: { decorations(s) { return this.getState(s); } } });
async function bring(view, env, files, pos = view.state.selection.from) {
  if (!env.upload) { toast('Files can only be added by whoever shares the page.', { bad: true }); return; }
  for (const file of files) {
    const id = {};
    view.dispatch(view.state.tr.setMeta(coming, { add: id, pos, name: file.name }));
    try {
      const f = await env.upload(file), at = coming.getState(view.state).find(null, null, (x) => x.id === id)[0]?.from;
      if (view.isDestroyed) return;
      const node = f.image ? N.image.create({ src: f.href, alt: f.name.replace(/\.\w+$/, '') }) : schema.text(f.name, [M.link.create({ href: f.href })]);
      const tr = view.state.tr.setMeta(coming, { remove: id });
      if (at !== undefined) { const $at = tr.doc.resolve(at); if ($at.parent.inlineContent && !$at.parent.type.spec.code) tr.insert(at, node); else tr.insert($at.depth ? $at.after(1) : at, N.paragraph.create(null, node)); }
      view.dispatch(tr.scrollIntoView());
    } catch (e) { oops(e); if (!view.isDestroyed) view.dispatch(view.state.tr.setMeta(coming, { remove: id })); }
  }
}
function chooseFile(view, env, accept) {
  const input = h('input.picker', { type: 'file', multiple: true, accept: accept || null });
  input.addEventListener('change', () => { bring(view, env, [...input.files]); input.remove(); });
  input.addEventListener('cancel', () => input.remove());
  document.body.append(input);
  input.click();
}

// ---- small windows at the text

function put(el, view, pos, above) {
  const c = view.coordsAtPos(pos), vv = visualViewport, w = el.offsetWidth, t = el.offsetHeight, bottom = (vv ? vv.offsetTop + vv.height : innerHeight) - 8;
  let top = above ? c.top - t - 8 : c.bottom + 6;
  if (above ? top < 70 : top + t > bottom) top = above ? c.bottom + 8 : Math.max(8, c.top - t - 6);
  el.style.left = `${Math.max(8, Math.min(innerWidth - w - 8, c.left - (above ? w / 2 : 12)))}px`;
  el.style.top = `${top}px`;
}
/** Asks for a line or two right where it is needed. */
function pop(view, pos, fields, done, extra) {
  document.querySelector('.pop')?.remove();
  const inputs = fields.map(([name, label, value]) => h('input', { name, 'aria-label': label, placeholder: label, value: value || '', autocomplete: 'off', autocapitalize: 'off', spellcheck: 'false' }));
  const list = h('div.pop-list'), el = h('form.pop', inputs, list);
  const close = () => { removeEventListener('pointerdown', away, true); el.remove(); }, away = (e) => { if (!el.contains(e.target)) close(); };
  const finish = (v) => { close(); done(v || Object.fromEntries(inputs.map((i) => [i.name, i.value.trim()]))); view.focus(); };
  el.addEventListener('submit', (e) => { e.preventDefault(); if (!extra?.enter?.(list)) finish(); });
  el.addEventListener('keydown', (e) => { if (e.key === 'Escape') { e.stopPropagation(); close(); view.focus(); } });
  document.body.append(el);
  put(el, view, pos);
  extra?.start?.(inputs, list, finish);
  addEventListener('pointerdown', away, true);
  inputs[0].focus();
  inputs[0].select();
}
const linkRange = ($pos) => { // from where to where the link at a place goes
  const m = M.link.isInSet($pos.marks()) || $pos.nodeAfter && M.link.isInSet($pos.nodeAfter.marks);
  if (!m) return null;
  let i = $pos.index(), from = $pos.start();
  const p = $pos.parent, has = (n) => n && m.isInSet(n.marks);
  if (!has(p.maybeChild(i)) && i) i--;
  while (i > 0 && has(p.child(i - 1))) i--;
  for (let k = 0; k < i; k++) from += p.child(k).nodeSize;
  let to = from;
  while (i < p.childCount && has(p.child(i))) to += p.child(i++).nodeSize;
  return { from, to, mark: m };
};
/** Makes a link out of what is selected, or changes the one at the cursor. */
function linkAt(view, env, at) {
  const { state } = view, there = linkRange(at === undefined ? state.selection.$from : state.doc.resolve(at)), { from, to } = there || state.selection;
  pop(view, from, [['href', 'A page, or https://…', there?.mark.attrs.href]], ({ href, title }) => {
    const tr = view.state.tr;
    if (!href) { tr.removeMark(from, to, M.link); view.dispatch(tr); return; }
    if (!/^([a-z][\w+.-]*:|\/|#|\.)/i.test(href) && !title && /^[\w-]+(\.[\w-]+)+(\/|$)/.test(href) && !/\.md$/i.test(href)) href = `https://${href}`;
    const mark = M.link.create({ href });
    if (from === to) tr.insert(from, schema.text(title || href, [mark])); else tr.removeMark(from, to, M.link).addMark(from, to, mark);
    view.dispatch(tr.scrollIntoView());
  }, { start([input], out, finish) {
    let turn = 0;
    const look1 = async () => {
      const q = input.value.trim(), mine = ++turn;
      const found = /^[a-z]+:\/\//i.test(q) || q === there?.mark.attrs.href ? [] : await env.find(q).catch(() => []);
      if (mine === turn) out.replaceChildren(...found.slice(0, 6).map((p) => h('button', { type: 'button', onclick: () => finish({ href: p.href, title: p.title }) }, p.icon ? h('span.emo', p.icon) : icon('page'), h('span', p.title, h('small', p.where)))), ...(there ? [h('button', { type: 'button', onclick: () => finish({ href: '' }) }, icon('x'), h('span', 'Remove the link'))] : []));
    };
    input.addEventListener('input', look1);
    look1();
  }, enter: (out) => { const q = out.parentNode.querySelector('input').value.trim(), first = out.querySelector('button'); if (q && first && !/[:/.#]/.test(q) && !first.textContent.startsWith('Remove')) { first.click(); return true; } return false; } });
}

// ---- "/" and "[["

const block = (type, attrs) => (view) => { P.setBlockType(type, attrs)(view.state, view.dispatch); };
const run = (command) => (view) => { command(view.state, view.dispatch, view); };
const ENTRIES = (env) => [
  ['h1', 'Large heading', '#', 'title h1', run(heading(1))], ['h2', 'Heading', '##', 'title h2', run(heading(2))], ['h3', 'Small heading', '###', 'title h3', run(heading(3))],
  ['list2', 'List', '-', 'bullets points', run(list(N.bullets))], ['numbers', 'Numbered list', '1.', 'ordered', run(list(N.numbers))], ['checks', 'Checklist', '[ ]', 'todo tasks boxes', run(list(N.bullets, false))],
  env.upload && ['image', 'Picture or file', '', 'image photo upload attachment', (v) => chooseFile(v, env)], ['sheet', 'Table', '', 'rows columns grid', run(insert(table, 3))], ['code', 'Code', '```', 'program source', run(insert(() => N.pre.create(), 1))],
  ['idea', 'Note', '', 'callout info box', run(wrap(N.callout, { kind: 'NOTE' }))], ['warn', 'Warning', '', 'callout attention box', run(wrap(N.callout, { kind: 'WARNING' }))], ['fold', 'Section that folds', '', 'toggle details collapse hide', run(foldIt)], ['quote', 'Quote', '>', 'blockquote', run(wrap(N.quote))], ['rule', 'Line', '---', 'divider separator hr', run(insert(() => N.rule.create()))],
  env.find && ['link', 'Link to a page', '[[', 'mention', (v) => linkAt(v, env)], env.below && ['pages', 'New page below this one', '', 'child nested sub', async (v) => { const p = await env.below(); if (p) v.dispatch(v.state.tr.replaceSelectionWith(schema.text(p.title, [M.link.create({ href: p.href })]), false).insertText(' ')); }],
  ['graph', 'Diagram', '', 'mermaid chart flow', run(insert(() => N.pre.create({ lang: 'mermaid' }, schema.text('graph LR\n  A[Start] --> B{Good?}\n  B -->|Yes| C[Done]\n  B -->|No| A')), 1))], ['sum', 'Formula', '$$', 'math equation latex', run(insert(() => N.math.create(), 1))],
  ['footnote', 'Footnote', '[^1]', 'reference source note', run(addNote)], ['list3', 'Table of contents', '', 'toc headings overview', run(insert(() => N.toc.create()))],
  ['clock', 'Today’s date', '', 'time now', (v) => v.dispatch(v.state.tr.insertText(new Date().toLocaleDateString([], { dateStyle: 'long' })))],
].filter(Boolean);

function suggest(env) {
  const entries = ENTRIES(env);
  let el = null, items = [], at = 0, open = null, turn = 0, closed = -1;
  const close = () => { el?.remove(); el = null; open = null; turn++; };
  const choose = (view, i) => { const it = items[i], { from } = open; close(); if (!it) return; view.dispatch(view.state.tr.delete(from, view.state.selection.from)); view.focus(); act(() => it.run(view))(); };
  const mark = () => el.querySelectorAll('button').forEach((b, i) => { b.classList.toggle('on', i === at); if (i === at) b.scrollIntoView({ block: 'nearest' }); });
  const show = (view) => {
    if (!items.length) { el?.remove(); el = null; return; }
    if (!el) { el = h('div.pop.suggest', { role: 'listbox' }); document.body.append(el); }
    el.replaceChildren(...items.map((it, i) => h('button', { type: 'button', role: 'option', onmousedown: (e) => e.preventDefault(), onclick: () => choose(view, i), onpointermove: () => { if (at !== i) { at = i; mark(); } } }, it.emo ? h('span.emo', it.emo) : /^h\d$/.test(it.icon) ? h('span.hx', it.icon.toUpperCase()) : icon(it.icon), h('span', it.title, it.where && h('small', it.where)), it.key && h('kbd', it.key))));
    at = Math.min(at, items.length - 1);
    put(el, view, open.from);
    mark();
  };
  return new Plugin({
    view: () => ({ update(view, was) {
      const { state } = view, { $head, empty } = state.selection;
      if (was.doc.eq(state.doc) && was.selection.eq(state.selection)) return;
      const text = empty && !$head.parent.type.spec.code && $head.parent.type !== N.summary && !M.code.isInSet($head.marks()) ? $head.parent.textBetween(0, $head.parentOffset, null, '￼') : '', m = /(?:^|[\s￼])\/([\p{L}\d ]{0,24})$/u.exec(text), l = env.find && /\[\[([^[\]\n]{0,60})$/.exec(text);
      const word = l ? l[1] : m?.[1], from = word === undefined ? -1 : $head.pos - word.length - (l ? 2 : 1);
      if (from < 0 || from === closed || (!open && was.doc.eq(state.doc))) { if (from < 0) closed = -1; if (open) close(); return; }
      open = { from };
      at = 0;
      const mine = ++turn;
      if (l) env.find(word).then((found) => { if (mine !== turn || !open) return; items = [...found.slice(0, 8).map((p) => ({ icon: 'page', emo: p.icon, title: p.title, where: p.where, run: (v) => v.dispatch(v.state.tr.replaceSelectionWith(schema.text(p.title, [M.link.create({ href: p.href })]), false)) })), word.trim() && env.below && { icon: 'plus', title: `New page “${brief(word.trim())}”`, run: async (v) => { const p = await env.below(word.trim()); if (p) v.dispatch(v.state.tr.replaceSelectionWith(schema.text(p.title, [M.link.create({ href: p.href })]), false)); } }].filter(Boolean); show(view); }, () => {});
      else {
        const w = word.trim().toLowerCase();
        items = entries.filter(([, title, , more]) => !w || `${title} ${more}`.toLowerCase().split(' ').some((x) => x.startsWith(w)) || title.toLowerCase().includes(w)).map(([pic, title, key, , f]) => ({ icon: pic, title, key, run: f }));
        if (!items.length || (/ {2}$/.test(word))) { close(); return; }
        show(view);
      }
    }, destroy: close }),
    props: {
      handleKeyDown(view, e) {
        if (!open || !el) return false;
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { at = (at + (e.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length; mark(); return true; }
        if (e.key === 'Enter' || e.key === 'Tab') { choose(view, at); return true; }
        if (e.key === 'Escape') { closed = open.from; close(); return true; }
        return false;
      },
      handleDOMEvents: { blur: () => { setTimeout(() => { if (el && !el.contains(document.activeElement)) close(); }, 150); } },
    },
  });
}

// ---- buttons for what is selected (above it; on a phone, above the keyboard)

const markButton = (pic, name, type) => ({ pic, name, on: (s) => marked(s, type), run: P.toggleMark(type) });
const MARKBAR = [markButton('bold', 'Bold', M.strong), markButton('italic', 'Italic', M.em), markButton('strike', 'Crossed out', M.strike), markButton('marker', 'Marked', M.mark), markButton('code', 'Code', M.code)];
const BLOCKBAR = [{ pic: 'H1', name: 'Large heading', on: (s) => inside(s, N.heading)?.node.attrs.level === 1, run: heading(1) }, { pic: 'H2', name: 'Heading', on: (s) => inside(s, N.heading)?.node.attrs.level === 2, run: heading(2) }, { pic: 'list2', name: 'List', on: (s) => inside(s, N.item)?.node.attrs.done === null && !!inside(s, N.bullets), run: list(N.bullets) }, { pic: 'checks', name: 'Checklist', on: (s) => { const i = inside(s, N.item); return !!i && i.node.attrs.done !== null; }, run: list(N.bullets, false) }, { pic: 'quote', name: 'Quote', on: (s) => !!inside(s, N.quote), run: wrap(N.quote) }];
const TABLEBAR = (env) => [{ pic: 'plus', name: 'Row', text: 'Row', run: P.addRowAfter }, { pic: 'plus', name: 'Column', text: 'Column', run: P.addColumnAfter }, { pic: 'more', name: 'More for the table', run: (s, go, v, at) => { env.table(v, at); return true; } }];
const PICBAR = pictureBar((...x) => pop(...x));

function bars(env) {
  const link = { pic: 'link', name: 'Link', on: (s) => marked(s, M.link), run: (s, go, view) => { linkAt(view, env); return true; } };
  const say = env.say ? [{ pic: 'talk', name: 'Comment', on: (s) => !!env.spoken?.(s), run: (s, go, view) => { env.say(view); return true; } }] : [], pics = say.length ? [...PICBAR, null, ...say] : PICBAR;
  let el = null, dock = null, hold = false;
  const button = (view, b) => h('button', { type: 'button', 'aria-label': b.name, title: b.name, class: `${b.done ? 'done ' : ''}${b.on?.(view.state) ? 'on' : ''}`, onmousedown: (e) => e.preventDefault(), onclick: (e) => { b.run(view.state, view.dispatch, view, e.currentTarget); if (!b.done && !document.querySelector('.pop, .menu, .talk')) view.focus(); } }, b.pic && (/^H\d$/.test(b.pic) ? h('span.hx', b.pic) : icon(b.pic)), b.text && h('span', b.text));
  const line = () => h('i');
  /** Draws the buttons. The ones that are there already stay: a finger may be on one right now. */
  const fill = (box, view, parts, key = '') => {
    const now = key + parts.map((b) => b?.name || '').join('|'), all = [...box.children];
    if (box.now === now) { parts.forEach((b, i) => b && all[i].classList.toggle('on', !!b.on?.(view.state))); return; }
    box.now = now;
    box.replaceChildren(...parts.map((b) => (b ? button(view, b) : line())));
  };
  function small(view) { // with a mouse
    const { state } = view, { selection: s } = state, busy = hold || !view.hasFocus() || document.querySelector('.pop, .menu, .dragging, .talk, dialog[open]');
    const pic = s instanceof P.NodeSelection && s.node.type === N.image, cells = P.isInTable(state), text = !s.empty && !(s instanceof P.NodeSelection) && !s.$from.parent.type.spec.code && state.doc.textBetween(s.from, s.to).trim();
    if (busy || !(pic || cells || text)) { el?.remove(); el = null; return; }
    el ??= h('div.bubble', { role: 'toolbar' });
    fill(el, view, pic ? pics : text ? [...MARKBAR, link, ...say, null, ...(cells ? TABLEBAR(env) : BLOCKBAR)] : TABLEBAR(env), pic ? `${s.from}` : '');
    if (!el.isConnected) document.body.append(el);
    if (cells && !text) { const r = view.domAtPos(P.selectedRect(state).tableStart).node; const box = (r.nodeType === 1 ? r : r.parentNode).closest('table').getBoundingClientRect(); el.style.left = `${Math.max(8, Math.min(innerWidth - el.offsetWidth - 8, box.right - el.offsetWidth))}px`; el.style.top = `${Math.max(70, box.top - el.offsetHeight - 6)}px`; } else if (pic) { const box = view.nodeDOM(s.from).getBoundingClientRect(); el.style.left = `${Math.max(8, Math.min(innerWidth - el.offsetWidth - 8, box.left + (box.width - el.offsetWidth) / 2))}px`; el.style.top = `${Math.max(70, Math.min(innerHeight - el.offsetHeight - 8, box.top - el.offsetHeight - 9))}px`; } else put(el, view, s.from, true);
  }
  function docked(view) { // on a phone the keyboard covers half the page, and the phone has a menu of its own at the text
    const { state } = view, s = state.selection;
    if (!view.hasFocus() && !dock?.contains(document.activeElement)) { dock?.remove(); dock = null; return; }
    if (!dock) { dock = h('div.dock', { role: 'toolbar' }); document.body.append(dock); }
    const at = dock.scrollLeft, pic = s instanceof P.NodeSelection && s.node.type === N.image;
    fill(dock, view, [{ pic: 'check', name: 'Done', done: true, run: () => { view.dom.blur(); return true; } }, ...(pic ? pics : [...(!s.empty || say[0]?.on(state) ? say : []), { pic: 'plus', name: 'Add something', run: (st, go, v, b) => { menu(b, ENTRIES(env).filter(([, , , , f]) => f).slice(3).map(([p, name, , , f]) => [p, name, () => { v.focus(); return f(v); }])); return true; } }, ...(P.isInTable(state) ? TABLEBAR(env) : []), ...MARKBAR.slice(0, 2), ...BLOCKBAR.slice(0, 4), { pic: 'grip', name: 'This block', run: (st, go, v, b) => { env.block(v, b); return true; } }, { pic: 'outward', name: 'Further out', run: P.liftListItem(N.item) }, { pic: 'inward', name: 'Further in', run: P.sinkListItem(N.item) }, link, ...MARKBAR.slice(2), BLOCKBAR[4], { pic: 'undo', name: 'Undo', run: P.undo }, { pic: 'redo', name: 'Redo', run: P.redo }])], pic ? `${s.from}` : '');
    dock.scrollLeft = at;
    place();
  }
  const place = () => { const vv = visualViewport; if (dock && vv) dock.style.transform = `translateY(${Math.min(0, vv.offsetTop + vv.height - innerHeight)}px)`; };
  const draw = (view) => (touch ? docked(view) : small(view));
  return new Plugin({ view(view) {
    if (!env.write) return {};
    const later = () => setTimeout(() => { if (!view.isDestroyed) draw(view); }, 10), down = () => { hold = true; }, up = () => { hold = false; later(); }, scroll = () => { if (el) draw(view); };
    view.dom.addEventListener('focus', later); view.dom.addEventListener('blur', later); view.dom.addEventListener('pointerdown', down); addEventListener('pointerup', up); addEventListener('scroll', scroll, { passive: true });
    visualViewport?.addEventListener('resize', place); visualViewport?.addEventListener('scroll', place);
    return { update: draw, destroy() { el?.remove(); dock?.remove(); removeEventListener('pointerup', up); removeEventListener('scroll', scroll); visualViewport?.removeEventListener('resize', place); visualViewport?.removeEventListener('scroll', place); } };
  } });
}

// ---- all of it together

/** What makes tables work, but not on what somebody else has done to one: it is put in order there, or two do it at once. */
function cellsOnly() { const p = P.tableEditing(), { appendTransaction: f } = p.spec; p.spec.appendTransaction = (trs, was, state) => (trs.some(theirs) ? null : f.call(p, trs, was, state)); return p; }

export function edit(options) {
  const env = { write: true, find: null, below: null, ...options }, el = h('div.doc'), goTo = (pos) => { if (pos === undefined) return; env.reveal?.(view, pos); unfold(view, pos); view.nodeDOM(pos)?.scrollIntoView?.({ block: 'start', behavior: 'smooth' }); };
  env.goTo = goTo;
  const plugins = env.write ? [suggest(env), ...(env.tools || []), rules, keys(env), P.keymap(P.baseKeymap), P.history(), P.gapCursor(), P.dropCursor({ color: 'var(--accent)', width: 2 }), cellsOnly(), meeting(), comingPlugin, painter(env), bars(env)] : [painter(env), ...(env.marks || [])];
  const begin = (doc) => P.EditorState.create({ doc, plugins, selection: P.Selection.findFrom(doc.resolve(0), 1, true) || undefined }); // in the first text: a picture at the beginning would be gone with the first letter
  const view = new P.EditorView(el, {
    state: begin(env.doc), editable: () => env.write, nodeViews: views(env), attributes: { 'aria-label': 'Page', ...(env.write && { role: 'textbox', 'aria-multiline': 'true' }) },
    dispatchTransaction(tr) { const was = view.state, now = was.apply(tr); view.updateState(now); if (!was.doc.eq(now.doc)) env.changed?.(now.doc, theirs(tr)); if (!was.selection.eq(now.selection)) env.moved?.(); },
    clipboardTextParser(text, $at, plain) {
      if ($at.parent.type.spec.code || plain) return undefined;
      const table = env.tabs?.(text), all = table ? P.Fragment.from(table) : piece(text), open = all.childCount === 1 && all.firstChild.type === N.paragraph ? 1 : 0;
      return new P.Slice(all, open, open);
    },
    clipboardTextSerializer: (slice) => (slice.content.childCount === 1 && slice.openStart && slice.content.firstChild.isTextblock ? slice.content.firstChild.textContent : toMarkdown(slice.content)),
    handlePaste(v, e) {
      // a spreadsheet gives a picture of its cells too, and a website the address of a picture: whoever gives words means the words
      const files = [...e.clipboardData?.files || []], text = e.clipboardData?.getData('text/plain').trim() || '', html = e.clipboardData?.getData('text/html') || '', words = html.replace(/<(style|script|title)[\s\S]*?<\/\1>|<!--[\s\S]*?-->|<[^>]*>|&nbsp;/gi, '').trim();
      if (files.length && !words && !html.includes('data-pm-slice')) { bring(v, env, files.map((f) => (f.name === 'image.png' ? new File([f], `Picture ${new Date().toISOString().slice(0, 19).replace(/[T:]/g, '-')}.png`, { type: f.type }) : f))); return true; }
      const { from, to, empty } = v.state.selection;
      if (/^https?:\/\/\S+$/.test(text) && !v.state.selection.$from.parent.type.spec.code) { const own = env.own?.(text), mark = M.link.create({ href: own?.href || text }); v.dispatch(empty ? v.state.tr.replaceSelectionWith(schema.text(own?.title || text, [mark]), false) : v.state.tr.addMark(from, to, mark)); return true; }
      return false;
    },
    handleDrop(v, e, slice, moved) {
      const files = [...e.dataTransfer?.files || []];
      if (moved || !files.length) return false;
      e.preventDefault();
      bring(v, env, files, v.posAtCoords({ left: e.clientX, top: e.clientY })?.pos ?? v.state.selection.from);
      return true;
    },
    handleDOMEvents: {
      click(v, e) {
        gone();
        const a = e.target.closest?.('a[data-href]');
        if (!a || e.button || !v.state.selection.empty) return false;
        e.preventDefault();
        env.follow(a.dataset.href, e);
        return true;
      },
      dragover: (v, e) => { if ([...e.dataTransfer?.types || []].includes('Files')) { e.preventDefault(); e.stopPropagation(); } return false; },
      drop: (v, e) => { if (e.dataTransfer?.files.length) e.stopPropagation(); return false; },
    },
  });
  // at a link that is pointed to: where it leads, a look at it, and a button to change it without following it
  let tip = null, soon = 0;
  const gone = () => { clearTimeout(soon); tip?.end?.(); tip?.remove(); tip = null; };
  if (!touch) el.addEventListener('mouseover', (e) => {
    const a = e.target.closest('a[data-href], .fn:not(.dead)'), note = a?.dataset.note;
    if (!a || tip?.link === a || !(note || env.write || env.peek)) return;
    clearTimeout(soon);
    soon = setTimeout(async () => {
      gone();
      if (!a.isConnected || !a.matches(':hover')) return;
      const { href = '' } = a.dataset, mine = h('div.linktip', !note && h('div.linktip-bar', h('span', brief(href.replace(/^mailto:/, ''), 44)), env.write && h('button', { type: 'button', 'aria-label': 'Copy the link', title: 'Copy the link', onclick: act(() => copyText(env.whole?.(href) || href)) }, icon('copy')), env.write && h('button', { type: 'button', 'aria-label': 'Change the link', title: 'Change the link', onclick: () => { const at = view.posAtDOM(a, 0); gone(); linkAt(view, env, at + 1); } }, icon('edit'))));
      const place = () => { const r = a.getClientRects()[0] || a.getBoundingClientRect(), t = mine.offsetHeight; mine.style.left = `${Math.max(8, Math.min(r.left, innerWidth - mine.offsetWidth - 8))}px`; mine.style.top = `${r.bottom + 2 + t > innerHeight - 8 && r.top - t - 2 > 60 ? r.top - t - 2 : r.bottom + 2}px`; };
      if (note) { const text = lookAtNote(view, note); if (!text) return; mine.append(text); mine.classList.add('look'); }
      tip = mine;
      tip.link = a;
      document.body.append(tip);
      place();
      const leave = () => setTimeout(() => { if (tip === mine && !tip.matches(':hover') && !a.matches(':hover')) gone(); }, 220);
      a.addEventListener('mouseleave', leave); tip.addEventListener('mouseleave', leave);
      const there = !note && await env.peek?.(href);
      if (!there) return;
      if (tip !== mine) { there.end?.(); return; }
      tip.end = there.end;
      tip.classList.add('look');
      tip.append(there.el);
      place();
    }, 350);
  });
  addEventListener('scroll', gone, { passive: true });
  return { el, view, doc: () => view.state.doc, focus(end, below) {
    view.focus();
    if (!end) return;
    const tr = view.state.tr, { lastChild } = tr.doc;
    if (below && !(lastChild.type === N.paragraph && !lastChild.content.size)) tr.insert(tr.doc.content.size, N.paragraph.create());
    view.dispatch(tr.setSelection(P.Selection.atEnd(tr.doc)).scrollIntoView());
  }, at(pos) { const { state } = view; view.dispatch(state.tr.setSelection(P.Selection.near(state.doc.resolve(Math.min(pos + 1, state.doc.content.size))))); view.focus(); const el1 = view.nodeDOM(pos), r = el1 instanceof Element && el1.getBoundingClientRect(); if (r && (r.top < 80 || r.top > innerHeight * 0.75)) scrollBy(0, r.top - innerHeight / 3); },
  replace: (doc) => view.updateState(begin(doc)), stop() { env.write = false; view.setProps({ editable: () => false }); document.querySelectorAll('.pop, .bubble, .dock').forEach((x) => x.remove()); }, show: goTo, look: () => view.dispatch(view.state.tr.setMeta('look', true)), destroy: () => { gone(); removeEventListener('scroll', gone); if (env.write) document.querySelectorAll('.pop, .bubble, .dock').forEach((x) => x.remove()); view.destroy(); } };
}
const loose = (s) => { try { s = decodeURIComponent(s); } catch { /* as it is */ } return s.toLowerCase().replace(/^h-/, '').replace(/[^\p{L}\p{N}]+/gu, ''); };
/** The heading a link like #the-plan means, out of a list of things with a text. Other programs write such names in their own way, so it doesn't have to be letter for letter. */
export function meant(list, name, text = (x) => x.text) { const slug = slugger(), all = list.map((x) => [x, slug(text(x))]); let n = name; try { n = decodeURIComponent(name); } catch { /* as it is */ } return (all.find(([, s]) => s === n.toLowerCase()) || all.find(([x]) => loose(encodeURIComponent(text(x))) === loose(name)))?.[0]; }
/** Goes to it. */
export function jump(name) { const el = meant([...document.querySelectorAll('.doc :is(h1, h2, h3, h4, h5, h6)')], name, (x) => x.textContent); for (let f = el?.parentNode.closest('.folding'); f; f = f.parentNode.closest('.folding')) f.unfold?.(); if (el) scrollTo({ top: el.getBoundingClientRect().top + scrollY - 90, behavior: 'smooth' }); return !!el; }
/** Fills the list "On this page". A page with one or two headings needs none. */
export function contents(el, editor, doc = editor.doc()) {
  const list = headings(doc), low = Math.min(...list.map((x) => x.level));
  el.replaceChildren(...(list.length > 2 ? [h('b', 'On this page'), ...list.map((x, i) => h('button', { style: { '--in': x.level - low }, onclick: () => editor.show(headings(editor.doc())[i]?.pos) }, x.text))] : []));
  return list.length > 2;
}

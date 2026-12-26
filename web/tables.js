// Tables: grips at the columns and rows, moving them, sorting, and what comes in from a spreadsheet.
import * as P from '/vendor/prose.js';
import { schema } from './markdown.js';
import { theirs } from './meet.js';
import { h, icon, menu, copyText } from './lib.js';

const N = schema.nodes, { Plugin, TableMap } = P;
const blank = (attrs) => N.table_cell.create({ align: attrs?.align ?? null }, N.paragraph.create());
const as = (type, c) => (c.type === type && c.attrs.colspan === 1 && c.attrs.rowspan === 1 && !c.attrs.colwidth ? c : type.create({ align: c.attrs.align ?? null }, c.content));
/** The cells, row by row. One that goes over several places is in the first of them, and the others are empty. */
function cells(t) {
  const map = TableMap.get(t), seen = new Set(), out = [];
  for (let r = 0; r < map.height; r++) out.push(Array.from({ length: map.width }, (_, c) => { const pos = map.map[r * map.width + c], n = t.nodeAt(pos); if (seen.has(pos)) return blank(n.attrs); seen.add(pos); return n; }));
  return out;
}
/** A table as Markdown can have it: the first row is the heading, and every row is as long as the others. */
const build = (t, rows) => N.table.create(t.attrs, rows.map((r, i) => N.table_row.create(null, r.map((c) => as(i ? N.table_cell : N.table_header, c)))));
const known = new WeakSet();
function neat(t) {
  if (known.has(t)) return true;
  const ok = t.children.every((r, i) => r.childCount === t.firstChild.childCount && r.children.every((c) => c.type === (i ? N.table_cell : N.table_header) && c.attrs.colspan === 1 && c.attrs.rowspan === 1));
  if (ok) known.add(t);
  return ok;
}

// ---- what one can do with a row or a column

/** Where the cursor is: { pos: of the table, row, col } */
const spot = (state) => { const r = P.selectedRect(state); return { pos: r.tableStart - 1, row: r.top, col: r.left }; };
/** make(rows) gives the new rows, or [rows, row, col] with the cell the cursor goes to. */
function change(view, { pos, row, col }, make) {
  const t = view.state.doc.nodeAt(pos), res = make(cells(t)), [rows, r = row, c = col] = Array.isArray(res[0]?.[0]) ? res : [res], now = build(t, rows), tr = view.state.tr.replaceWith(pos, pos + t.nodeSize, now);
  tr.setSelection(P.TextSelection.near(tr.doc.resolve(pos + 2 + TableMap.get(now).positionAt(Math.min(r, rows.length - 1), Math.min(c, rows[0].length - 1), now))));
  view.dispatch(tr);
  view.focus();
}
const moved = (list, from, to) => { const out = [...list], [x] = out.splice(from, 1); out.splice(to, 0, x); return out; };
const moveRow = (view, at, to) => change(view, at, (rows) => [moved(rows, at.row, to), to, at.col]);
const moveColumn = (view, at, to) => change(view, at, (rows) => [rows.map((r) => moved(r, at.col, to)), at.row, to]);

/** "1,234.50", "1.234,50", "$ 5" and "15 %" are numbers. */
function number(s) {
  const t = s.replace(/[\s '’$€£¥%]/g, '').replace(/^−/, '-');
  if (/^[-+]?\d{1,3}(,\d{3})+(\.\d+)?$/.test(t)) return +t.replace(/,/g, '');
  if (/^[-+]?\d{1,3}(\.\d{3})+(,\d+)?$/.test(t) && (/,/.test(t) || (t.match(/\./g) || []).length > 1)) return +t.replace(/\./g, '').replace(',', '.');
  if (/^[-+]?\d+,\d+$/.test(t)) return +t.replace(',', '.');
  return /^[-+]?(\d+\.?\d*|\.\d+)$/.test(t) ? +t : NaN;
}
const date = (s) => (/\b\d{4}\b/.test(s) && /[-/. ]/.test(s) ? Date.parse(s) : NaN);
/** Sorts by a column: as numbers or dates if all of it is that, or else as words. What is empty comes last, both ways. */
export function sorted(rows, col, down) {
  const [head, ...rest] = rows, text = (r) => r[col].textContent.trim(), full = rest.filter(text), how = [number, date].find((f) => full.every((r) => !Number.isNaN(f(text(r)))));
  const by = how ? (a, b) => how(text(a)) - how(text(b)) : (a, b) => text(a).localeCompare(text(b), undefined, { numeric: true, sensitivity: 'base' });
  return [head, ...full.sort((a, b) => (down ? by(b, a) : by(a, b))), ...rest.filter((r) => !text(r))];
}
const align = (view, at, a) => change(view, at, (rows) => rows.map((r) => r.map((c, i) => (i === at.col ? c.type.create({ ...c.attrs, align: a }, c.content) : c))));

const forColumn = (view, at, n) => [['sort', 'Sort A to Z', () => change(view, at, (rows) => sorted(rows, at.col))], ['sortdown', 'Sort Z to A', () => change(view, at, (rows) => sorted(rows, at.col, true))], null,
  ['plus', 'Column before', () => change(view, at, (rows) => [rows.map((r) => r.toSpliced(at.col, 0, blank())), 0, at.col])], ['plus', 'Column after', () => change(view, at, (rows) => [rows.map((r) => r.toSpliced(at.col + 1, 0, blank())), 0, at.col + 1])], ['copy', 'Duplicate the column', () => change(view, at, (rows) => [rows.map((r) => r.toSpliced(at.col + 1, 0, r[at.col])), 0, at.col + 1])],
  at.col > 0 && ['left', 'Move left', () => moveColumn(view, at, at.col - 1)], at.col < n - 1 && ['chev', 'Move right', () => moveColumn(view, at, at.col + 1)], null,
  ['aleft', 'Align left', () => align(view, at, null)], ['acenter', 'Center', () => align(view, at, 'center')], ['aright', 'Align right', () => align(view, at, 'right')], null];
const forRow = (view, at, n) => [['plus', 'Row above', () => change(view, at, (rows) => [rows.toSpliced(at.row, 0, rows[0].map(blank0)), at.row, 0])], ['plus', 'Row below', () => change(view, at, (rows) => [rows.toSpliced(at.row + 1, 0, rows[0].map(blank0)), at.row + 1, 0])], at.row > 0 && ['copy', 'Duplicate the row', () => change(view, at, (rows) => [rows.toSpliced(at.row + 1, 0, rows[at.row]), at.row + 1, 0])],
  at.row > 1 && ['up2', 'Move up', () => moveRow(view, at, at.row - 1)], at.row > 0 && at.row < n - 1 && ['down2', 'Move down', () => moveRow(view, at, at.row + 1)], null];
const blank0 = (c) => blank(c.attrs);
const drop = (view, at, what) => () => { const t = view.state.doc.nodeAt(at.pos), all = what === 'table' || (what === 'row' ? t.childCount : t.firstChild.childCount) < 2; if (all) { const tr = view.state.tr.delete(at.pos, at.pos + t.nodeSize); view.dispatch(tr.setSelection(P.Selection.near(tr.doc.resolve(Math.min(at.pos, tr.doc.content.size))))); view.focus(); } else change(view, at, (rows) => (what === 'row' ? rows.toSpliced(at.row, 1) : rows.map((r) => r.toSpliced(at.col, 1)))); };
const asTabs = (t) => cells(t).map((r) => r.map((c) => c.textContent.replace(/\s+/g, ' ')).join('\t')).join('\n');

/** The menu of the table with the cursor. what: only for its row, or only for its column. */
export function tableMenu(view, place, what, at = spot(view.state)) {
  if (place instanceof Element) { const r = place.getBoundingClientRect(); place = { x: r.left, y: r.bottom }; } // the button is gone as soon as the menu has the focus
  const t = view.state.doc.nodeAt(at.pos), cols = t.firstChild.childCount, rows = t.childCount, tidy = (l) => l.filter((x) => x !== false);
  menu(place, tidy(what === 'column' ? [...forColumn(view, at, cols), ['trash', 'Delete the column', drop(view, at, 'column'), true]] : what === 'row' ? [...forRow(view, at, rows), ['trash', 'Delete the row', drop(view, at, 'row'), true]]
    : [['rows', 'The row', () => tableMenu(view, place, 'row', at)], ['columns', 'The column', () => tableMenu(view, place, 'column', at)], null, ...forColumn(view, at, cols).slice(0, 3), ...forColumn(view, at, cols).slice(-4), ['copy', 'Copy for a spreadsheet', () => copyText(asTabs(t))], ['trash', 'Delete the table', drop(view, at, 'table'), true]]));
}

// ---- from a spreadsheet

/** Text with tabs, as programs give cells of a table: null if it isn't that. */
export function fromTabs(text) {
  const lines = text.replace(/\r\n?/g, '\n').replace(/\n+$/, '').split('\n'), n = lines[0].split('\t').length;
  if (lines.length < 2 || n < 2 || lines.some((l) => l.split('\t').length !== n) || lines.every((l) => l.startsWith('\t'))) return null;
  return build(N.table.create(), lines.map((l) => l.split('\t').map((s) => N.table_cell.create(null, N.paragraph.create(null, s.trim() ? schema.text(s.trim()) : null)))));
}
/** Tables from elsewhere: squared, without empty rows and columns at their ends. */
function square(fragment) {
  const out = [];
  fragment.forEach((n) => {
    if (n.type !== N.table) { out.push(n.isLeaf ? n : n.copy(square(n.content))); return; }
    let rows = cells(n);
    const empty = (c) => !c.textContent.trim() && !c.firstChild?.childCount;
    while (rows.length > 1 && rows.at(-1).every(empty)) rows = rows.slice(0, -1);
    while (rows[0].length > 1 && rows.every((r) => empty(r.at(-1)))) rows = rows.map((r) => r.slice(0, -1));
    out.push(build(n, rows));
  });
  return P.Fragment.from(out);
}

// ---- the grips

export const tables = () => new Plugin({
  appendTransaction(trs, _, state) {
    if (!trs.some((t) => t.docChanged) || trs.some(theirs)) return null; // what somebody else did is put in order there, or two do it at once
    const { tr } = state;
    state.doc.descendants((t, pos) => {
      if (t.type !== N.table) return !t.isTextblock;
      if (neat(t)) return false;
      if (t.children.every((r) => r.childCount === t.firstChild.childCount && r.children.every((c) => c.attrs.colspan === 1 && c.attrs.rowspan === 1))) t.descendants((c, off, parent) => { if (c.type.spec.tableRole === 'row') return true; const want = parent === t.firstChild ? N.table_header : N.table_cell; if (c.type !== want) tr.setNodeMarkup(tr.mapping.map(pos + 1 + off), want, c.attrs); return false; });
      else { const at = tr.mapping.map(pos), now = build(t, cells(t)), { from } = tr.selection; tr.replaceWith(at, at + t.nodeSize, now); if (from > at && from < at + t.nodeSize) tr.setSelection(P.TextSelection.near(tr.doc.resolve(Math.min(from, at + now.nodeSize - 3)))); }
      return false;
    });
    return tr.docChanged ? tr : null;
  },
  props: { transformPasted: (slice) => { let has = false; slice.content.descendants((n) => { has ||= n.type === N.table; return !has; }); return has ? new P.Slice(square(slice.content), slice.openStart && slice.content.firstChild.type === N.table ? 0 : slice.openStart, slice.openEnd && slice.content.lastChild.type === N.table ? 0 : slice.openEnd) : slice; } },
  view(view) {
    const root = view.dom.parentNode, line = h('div.drop-line', { hidden: true }), make = (what, name) => h('button.tab-grip', { class: what, type: 'button', tabindex: '-1', hidden: true, title: `Drag to move the ${what}, press for more`, 'aria-label': name }, icon('grip')), col = make('column', 'Move the column, or press for more'), row = make('row', 'Move the row, or press for more');
    let cell = null, drag = null;
    root.append(col, row, line);
    const hide = () => { col.hidden = row.hidden = true; cell = null; };
    const place = (el, x, y) => { const o = root.getBoundingClientRect(); el.hidden = false; el.style.left = `${x - o.left}px`; el.style.top = `${y - o.top}px`; };
    const show = (td) => {
      cell = td;
      const t = td.closest('table').getBoundingClientRect(), r = td.getBoundingClientRect(), x = (Math.max(r.left, t.left) + Math.min(r.right, t.right)) / 2;
      place(col, x - 15, t.top - 8); place(row, t.left - 8, r.top + r.height / 2 - 15);
    };
    const move = (e) => {
      if (drag || e.pointerType === 'touch' || document.querySelector('.menu')) return;
      const td = e.target.closest?.('td, th');
      if (td && view.dom.contains(td)) { if (td !== cell || col.hidden) show(td); } else if (cell && !e.target.closest?.('.tab-grip')) hide();
    };
    /** The cell of the document that belongs to one on the screen. */
    const at = (td) => { const $p = view.state.doc.resolve(view.posAtDOM(td, 0)); let d = $p.depth; while (d && $p.node(d).type !== N.table) d--; return { pos: $p.before(d), row: $p.index(d), col: $p.index(d + 1) }; };
    const aim = (e) => {
      const { what, table, from } = drag;
      if (what === 'column') {
        const all = [...table.rows[0].cells].map((c) => c.getBoundingClientRect()), box = table.getBoundingClientRect(); let to = all.filter((r) => e.clientX > r.left + r.width / 2).length;
        const x = to < all.length ? all[to].left : all.at(-1).right;
        place(line, Math.min(Math.max(x, box.left), box.right) - 1, box.top); line.style.width = '3px'; line.style.height = `${box.height}px`;
        drag.to = to > from ? to - 1 : to;
      } else {
        const all = [...table.rows].map((c) => c.getBoundingClientRect()), box = table.getBoundingClientRect(); const to = Math.max(1, all.filter((r) => e.clientY > r.top + r.height / 2).length);
        place(line, box.left, (to < all.length ? all[to].top : all.at(-1).bottom) - 1); line.style.width = `${box.width}px`; line.style.height = '3px';
        drag.to = to > from ? to - 1 : to;
      }
    };
    const chosen = (what, a) => { const { doc } = view.state, t = doc.nodeAt(a.pos), $c = doc.resolve(a.pos + 1 + TableMap.get(t).positionAt(a.row, a.col, t)); view.dispatch(view.state.tr.setSelection(what === 'row' ? P.CellSelection.rowSelection($c) : P.CellSelection.colSelection($c))); };
    for (const [el, what] of [[col, 'column'], [row, 'row']]) {
      el.addEventListener('pointerdown', (e) => { if (e.button || !cell) return; e.preventDefault(); const a = at(cell); el.setPointerCapture(e.pointerId); root.classList.add('dragging'); chosen(what, a); drag = { what, a, from: what === 'row' ? a.row : a.col, table: cell.closest('table'), x: e.clientX, y: e.clientY, on: false }; });
      el.addEventListener('pointermove', (e) => { if (!drag || (!drag.on && Math.abs(e.clientX - drag.x) + Math.abs(e.clientY - drag.y) < 5) || (what === 'row' && !drag.from)) return; drag.on = true; aim(e); });
      const over = (yes) => {
        const d = drag;
        drag = null; line.hidden = true; line.style.height = ''; root.classList.remove('dragging');
        if (!d) return;
        if (!d.on) { if (yes) { const r = el.getBoundingClientRect(); tableMenu(view, { x: r.left, y: r.bottom }, what, d.a); } return; }
        if (yes && d.to !== undefined && d.to !== d.from) (what === 'row' ? moveRow : moveColumn)(view, d.a, d.to);
        hide();
      };
      el.addEventListener('pointerup', () => over(true)); el.addEventListener('pointercancel', () => over(false));
    }
    addEventListener('pointermove', move, { passive: true });
    return { update: (v, was) => { if (!drag && cell && !was.doc.eq(v.state.doc)) hide(); }, destroy() { removeEventListener('pointermove', move); [col, row, line].forEach((x) => x.remove()); } };
  },
});

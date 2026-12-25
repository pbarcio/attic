// How much is written: words, letters, and how long it takes to read.
import { h, dialog } from './lib.js';

const cut = globalThis.Intl?.Segmenter && new Intl.Segmenter(undefined, { granularity: 'word' }), SKIP = new Set(['raw', 'math', 'toc']);
/** The text of a part of a page. What isn't shown as text doesn't count. */
function text(doc, from, to) {
  const out = [];
  doc.nodesBetween(from, to, (n, pos) => {
    if (SKIP.has(n.type.name)) return false;
    if (n.isTextblock) { out.push(n.textBetween(Math.max(0, from - pos - 1), Math.min(n.content.size, to - pos - 1), '\n', (x) => (x.type.name === 'br' ? '\n' : ' '))); return false; }
    return true;
  });
  return out;
}
export function counted(doc, from = 0, to = doc.content.size) {
  const parts = text(doc, from, to), all = parts.join('\n');
  let words = 0;
  if (cut) { for (const s of cut.segment(all)) if (s.isWordLike) words++; } else words = (all.match(/[\p{L}\p{N}][\p{L}\p{N}\p{M}'’-]*/gu) || []).length;
  return { words, letters: [...all.replace(/\n/g, '')].length, dense: [...all.replace(/\s/g, '')].length, paragraphs: parts.filter((x) => x.trim()).length };
}
const minutes = (n, by) => { const m = n / by; return m < 1 ? 'less than a minute' : m < 60 ? `${Math.round(m)} min` : `${Math.floor(m / 60)} h ${Math.round(m % 60)} min`; };
export const brief1 = (c, all) => (all ? `${c.words.toLocaleString()} of ${all.words.toLocaleString()} words` : `${c.words.toLocaleString()} ${c.words === 1 ? 'word' : 'words'}${c.words >= 238 ? ` · ${minutes(c.words, 238)} to read` : ''}`);
export function countDialog(doc, sel) {
  const all = counted(doc), some = sel && !sel.empty ? counted(doc, sel.from, sel.to) : null, part = some?.words ? some : null;
  const rows = [['Words', 'words'], ['Letters', 'letters'], ['Letters without spaces', 'dense'], ['Paragraphs', 'paragraphs']].map(([name, k]) => h('tr', h('th', name), part && h('td', part[k].toLocaleString()), h('td', all[k].toLocaleString())));
  return dialog('How much is written', (close) => [h('table.counts', part && h('tr', h('th'), h('td', 'Selected'), h('td', 'All')), rows, h('tr', h('th', 'To read'), part && h('td', minutes(part.words, 238)), h('td', minutes(all.words, 238))), h('tr', h('th', 'To read aloud'), part && h('td', minutes(part.words, 150)), h('td', minutes(all.words, 150)))), h('div.modal-actions', h('button.btn.primary', { autofocus: true, onclick: () => close() }, 'Close'))]);
}

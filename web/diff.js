// What is different between two versions of a page, block by block and in the changed ones word by word.
import { h } from './lib.js';

/** [[-1 | 0 | 1, thing]]: what to take away from a and to add to get b. */
function steps(a, b, same = (x, y) => x === y) {
  let from = 0, endA = a.length, endB = b.length;
  const head = [], tail = [];
  while (from < endA && from < endB && same(a[from], b[from])) head.push([0, b[from++]]);
  while (endA > from && endB > from && same(a[endA - 1], b[endB - 1])) { endA--; tail.unshift([0, b[--endB]]); }
  const n = endA - from, m = endB - from;
  if (n * m > 4e6) return [...head, ...a.slice(from, endA).map((x) => [-1, x]), ...b.slice(from, endB).map((x) => [1, x]), ...tail];
  const w = m + 1, t = new Uint32Array((n + 1) * w);
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) t[i * w + j] = same(a[from + i], b[from + j]) ? t[(i + 1) * w + j + 1] + 1 : Math.max(t[(i + 1) * w + j], t[i * w + j + 1]);
  const mid = [];
  for (let i = 0, j = 0; i < n || j < m;) {
    if (i < n && j < m && same(a[from + i], b[from + j])) { mid.push([0, b[from + j]]); i++; j++; } else if (j >= m || (i < n && t[(i + 1) * w + j] >= t[i * w + j + 1])) mid.push([-1, a[from + i++]]); else mid.push([1, b[from + j++]]);
  }
  return [...head, ...mid, ...tail];
}
const words = (s) => s.match(/\s+|[\p{L}\p{N}_]+|[^\s\p{L}\p{N}_]/gu) || [];
const cut = (s) => s.replace(/\r/g, '').split(/\n{2,}/).map((x) => x.trimEnd()).filter(Boolean);

/** Shows what became of the text a in the text b. */
export function difference(a, b) {
  const all = steps(cut(a), cut(b)), out = [];
  let quiet = 0;
  const rest = () => { if (quiet) out.push(h('p.same', `${quiet === 1 ? 'One part' : `${quiet} parts`} without a change`)); quiet = 0; };
  for (let i = 0; i < all.length;) {
    if (!all[i][0]) { quiet++; i++; continue; }
    rest();
    const gone = [], came = [];
    for (; i < all.length && all[i][0]; i++) (all[i][0] < 0 ? gone : came).push(all[i][1]);
    for (let k = 0; k < Math.max(gone.length, came.length); k++) {
      const x = gone[k], y = came[k];
      if (x === undefined) out.push(h('pre', h('ins', y))); else if (y === undefined) out.push(h('pre', h('del', x)));
      else {
        const s = steps(words(x), words(y)), kept = s.filter(([d, t]) => !d && t.trim()).length;
        if (kept * 3 < s.length) out.push(h('pre', h('del', x)), h('pre', h('ins', y)));
        else { const line = []; for (const [d, t] of s) if (line.at(-1)?.[0] === d) line.at(-1)[1] += t; else line.push([d, t]); out.push(h('pre', line.map(([d, t]) => (d ? h(d < 0 ? 'del' : 'ins', t) : t)))); }
      }
    }
  }
  rest();
  return out.length ? out : [h('p.same', 'The same')];
}

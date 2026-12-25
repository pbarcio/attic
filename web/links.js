// Links in pages are written as seen from the page's own folder. (The server does the same in internal/page.)
const read = (s) => { try { return decodeURIComponent(s); } catch { return s.replace(/%([0-9a-f]{2})/gi, (m) => { try { return decodeURIComponent(m); } catch { return m; } }); } };

/** The path a link means, seen from a folder, or null when it isn't one here. */
export function resolve(dir, href) {
  const s = href.replace(/[#?].*$/s, '');
  if (!s || /^([a-z][a-z\d+.-]*:|\/|\\)/i.test(s)) return null;
  const out = dir ? dir.split('/') : [];
  for (const part of read(s).split('/')) { if (part === '..') { if (!out.length) return null; out.pop(); } else if (part && part !== '.') out.push(part); }
  return out.join('/') || null;
}
/** How a page in the folder dir writes a path. */
export function address(dir, path) {
  let from = dir ? dir.split('/') : [], to = path.split('/');
  while (from.length && to.length > 1 && from[0] === to[0]) { from = from.slice(1); to = to.slice(1); }
  return '../'.repeat(from.length) + to.map((s) => s.replace(/[^\p{L}\p{N}\p{M}\-._~!$&'*+,;=@]/gu, (c) => (c > '\x7f' && !/\s/.test(c) ? c : encodeURIComponent(c).replace(/[()]/g, (x) => (x === '(' ? '%28' : '%29'))))).join('/');
}

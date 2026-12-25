// Reads ZIP files in the browser, without loading all of one: the list at the end first, then only what is asked for.

const utf8 = new TextDecoder();

/** The files in a ZIP: [{ path, size, time, blob() }] */
export async function unzip(file) {
  const bytes = async (from, to) => new DataView(await file.slice(from, to).arrayBuffer());
  const bad = () => new Error('This isn’t a ZIP file, or it is damaged.');
  const tail = Math.max(0, file.size - 65557), end = await bytes(tail, file.size);
  let at = end.byteLength - 22;
  while (at >= 0 && end.getUint32(at, true) !== 0x06054b50) at--;
  if (at < 0) throw bad();
  let count = end.getUint16(at + 10, true), size = end.getUint32(at + 12, true), start = end.getUint32(at + 16, true);
  if ((count === 0xffff || size === 0xffffffff || start === 0xffffffff) && at >= 20 && end.getUint32(at - 20, true) === 0x07064b50) { // a large one
    const where = Number(end.getBigUint64(at - 20 + 8, true)), big = await bytes(where, where + 56);
    if (big.byteLength < 56 || big.getUint32(0, true) !== 0x06064b50) throw bad();
    count = Number(big.getBigUint64(32, true)); size = Number(big.getBigUint64(40, true)); start = Number(big.getBigUint64(48, true));
  }
  const list = await bytes(start, start + size), out = [];
  for (let p = 0, n = 0; n < count; n++) {
    if (p + 46 > list.byteLength || list.getUint32(p, true) !== 0x02014b50) throw bad();
    const flags = list.getUint16(p + 8, true), how = list.getUint16(p + 10, true), date = list.getUint32(p + 12, true), names = list.getUint16(p + 28, true), extra = list.getUint16(p + 30, true);
    let packed = list.getUint32(p + 20, true), full = list.getUint32(p + 24, true), offset = list.getUint32(p + 42, true);
    const path = utf8.decode(new Uint8Array(list.buffer, p + 46, names)).replaceAll('\\', '/');
    for (let x = p + 46 + names, stop = x + extra; x + 4 <= stop; x += 4 + list.getUint16(x + 2, true)) {
      if (list.getUint16(x, true) !== 1) continue;
      let y = x + 4;
      const next = () => { const v = Number(list.getBigUint64(y, true)); y += 8; return v; };
      if (full === 0xffffffff) full = next();
      if (packed === 0xffffffff) packed = next();
      if (offset === 0xffffffff) offset = next();
    }
    p += 46 + names + extra + list.getUint16(p + 32, true);
    if (path.endsWith('/') || path.split('/').includes('..') || /(^|\/)(__MACOSX|\.DS_Store|\._[^/]*)(\/|$)/.test(path)) continue;
    const from = offset, long = packed, time = Date.UTC((date >>> 25) + 1980, (date >>> 21 & 15) - 1, date >>> 16 & 31, date >>> 11 & 31, date >>> 5 & 63, (date & 31) * 2) + new Date().getTimezoneOffset() * 6e4;
    out.push({ path: path.replace(/^\/+/, ''), size: full, time, async blob() {
      if (flags & 1) throw new Error('This ZIP file has a password. Please unpack it first.');
      if (how !== 0 && how !== 8) throw new Error('This ZIP file is packed in a way that can’t be read here. Please unpack it first.');
      const head = await bytes(from, from + 30);
      if (head.byteLength < 30 || head.getUint32(0, true) !== 0x04034b50) throw bad();
      const data = from + 30 + head.getUint16(26, true) + head.getUint16(28, true), part = file.slice(data, data + long);
      return how ? new Response(part.stream().pipeThrough(new DecompressionStream('deflate-raw'))).blob() : part;
    } });
  }
  return out;
}

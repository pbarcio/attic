// Encryption for sealed links. All of it happens in the browser.
//
// The key of a link is 32 random bytes and stands after the # of the link, which browsers don't send.
// Each file: 16 random bytes (salt), then blocks of 1 MiB, each encrypted with AES-256-GCM (16 bytes longer afterwards).
// The key of a file comes from the link's key and the salt (HKDF-SHA-256). The nonce of a block is its number, and in the
// last byte whether it is the last one, so blocks can't be swapped, left out or cut off without that being noticed.
// Name, size and date are JSON, encrypted the same way as a single block with a salt and a purpose of their own.

const BLOCK = 1 << 20, TAG = 16, SALT = 16, enc = new TextEncoder();
const toText = (b) => btoa(Array.from(b, (x) => String.fromCharCode(x)).join('')).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
const toBytes = (s) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0));

const load = (raw) => crypto.subtle.importKey('raw', raw, 'HKDF', false, ['deriveKey']);
const derive = async (key, salt, what) => crypto.subtle.deriveKey({ name: 'HKDF', hash: 'SHA-256', salt, info: enc.encode(`attic ${what}`) }, await key, { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt']);
const nonce = (n, last) => { const b = new Uint8Array(12); new DataView(b.buffer).setUint32(4, n); b[11] = last ? 1 : 0; return b; };
const blocks = (plain) => Math.max(1, Math.ceil(plain / BLOCK)); // an empty file is one empty block

export function newKey() { const raw = crypto.getRandomValues(new Uint8Array(32)); return { raw, text: toText(raw) }; }

/** Makes something out of a file that uploads like a file and is its encrypted form. Each part is made when it is needed. */
export const sealer = ({ raw }) => {
  const key = load(raw);
  return (file) => {
    const salt = crypto.getRandomValues(new Uint8Array(SALT)), mine = derive(key, salt, 'file'), count = blocks(file.size);
    const block = async (n) => new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv: nonce(n, n === count - 1) }, await mine, await file.slice(n * BLOCK, (n + 1) * BLOCK).arrayBuffer()));
    return {
      name: file.name, lastModified: file.lastModified, size: SALT + file.size + count * TAG,
      slice: (from, to) => ({ arrayBuffer: async () => {
        const end = Math.min(to, SALT + file.size + count * TAG), out = new Uint8Array(end - from);
        if (from < SALT) out.set(salt.subarray(from, Math.min(SALT, end)));
        for (let n = Math.max(0, Math.floor((from - SALT) / (BLOCK + TAG))); n < count && SALT + n * (BLOCK + TAG) < end; n++) {
          const at = SALT + n * (BLOCK + TAG), b = await block(n);
          out.set(b.subarray(Math.max(0, from - at), Math.min(b.length, end - at)), Math.max(0, at - from));
        }
        return out.buffer;
      } }),
      meta: async () => {
        const s = crypto.getRandomValues(new Uint8Array(SALT)), k = await derive(key, s, 'name');
        const data = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv: nonce(0, true) }, k, enc.encode(JSON.stringify({ name: file.name, plain: file.size, time: Math.round(file.lastModified / 1000) }))));
        const out = new Uint8Array(SALT + data.length); out.set(s); out.set(data, SALT);
        return toText(out);
      },
    };
  };
};

/** The other side: reads names and files with the key from a link. */
export async function opener(text) {
  const raw = toBytes(text);
  if (raw.length !== 32) throw new Error('no key');
  const key = load(raw);
  return {
    async meta(m) { const b = toBytes(m), k = await derive(key, b.subarray(0, SALT), 'name'); return JSON.parse(new TextDecoder().decode(await crypto.subtle.decrypt({ name: 'AES-GCM', iv: nonce(0, true) }, k, b.subarray(SALT)))); },
    /** Fetches and decrypts, block by block; the browser puts the parts away on its own disk when they get large. */
    async file(url, size, progress) {
      const res = await fetch(url);
      if (!res.ok) throw new Error('It can’t be fetched right now.');
      const reader = res.body.getReader(), out = [];
      let have = new Uint8Array(0), k = null, n = 0, got = 0;
      const plain = (b, last) => crypto.subtle.decrypt({ name: 'AES-GCM', iv: nonce(n++, last) }, k, b).catch(() => { throw new Error('The file is damaged, or this isn’t the right key.'); });
      for (;;) {
        const { done, value } = await reader.read();
        if (value) { got += value.length; progress?.(got / size); const both = new Uint8Array(have.length + value.length); both.set(have); both.set(value, have.length); have = both; }
        if (!k && have.length >= SALT) { k = await derive(key, have.slice(0, SALT), 'file'); have = have.slice(SALT); }
        while (k && have.length > BLOCK + TAG) { out.push(new Blob([await plain(have.slice(0, BLOCK + TAG), false)])); have = have.slice(BLOCK + TAG); }
        if (done) break;
      }
      if (!k) throw new Error('The file is damaged.');
      out.push(new Blob([await plain(have, true)]));
      return new Blob(out, { type: 'application/octet-stream' });
    },
  };
}

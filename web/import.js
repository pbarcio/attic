// Brings pages from elsewhere: an export of Outline, or Markdown files (Obsidian, Notion, a folder of notes). Everything is
// read here in the browser and then written like any other page. Nothing that is there already is changed.
import { h, icon, get, post, put, many, dialog, act, oops, toast, brief } from './lib.js';
import { go } from './app.js';
import { upload } from './upload.js';
import { read, write, fresh, headSet, schema } from './markdown.js';
import { fromOutline } from './outline.js';
import { resolve, address } from './links.js';
import { unzip } from './zip.js';

const TOP = 'Documents', up = (p) => p.split('/').slice(0, -1).join('/'), last = (p) => p.split('/').pop(), stem = (p) => p.replace(/\.(md|markdown)$/i, ''), isPage = (p) => /.\.(md|markdown)$/i.test(p), join = (...p) => p.filter(Boolean).join('/');
const sec = (t) => Math.max(0, Math.round(new Date(t).getTime() / 1000)) || 0;

export async function dialog1() {
  const space = h('select', { 'aria-label': 'Where to' }, h('option', { value: 'mine' }, 'My documents'), h('option', { value: 'shared' }, 'Shared, for everybody here'));
  const pick = (more) => new Promise((ok) => { const input = h('input.picker', { type: 'file', ...more }); input.addEventListener('change', () => { ok([...input.files]); input.remove(); }); input.addEventListener('cancel', () => { ok([]); input.remove(); }); document.body.append(input); input.click(); });
  const files = await dialog('Import pages', (close) => [
    h('p.dialog-text', 'Choose the ZIP file of an export, or Markdown files. Pages keep their order, pictures and links to each other. What you have here already stays as it is.'),
    h('ul.plain-list', h('li', h('b', 'Outline'), ': Settings › Export › JSON (or Markdown)'), h('li', h('b', 'Notion'), ': Export as “Markdown & CSV”'), h('li', h('b', 'Obsidian'), ' or a folder of notes: the folder, or a ZIP of it')),
    h('label.field', h('span', 'Where to'), space),
    h('div.modal-actions', 'webkitdirectory' in HTMLInputElement.prototype && !matchMedia('(pointer: coarse)').matches && h('button.btn.ghost', { onclick: act(async () => { const f = await pick({ webkitdirectory: true }); if (f.length) close(f); }) }, icon('folder'), 'Choose a folder'), h('button.btn.primary', { onclick: act(async () => { const f = await pick({ multiple: true, accept: '.zip,.md,.markdown,application/zip,text/markdown' }); if (f.length) close(f); }) }, icon('inbox'), 'Choose files'))]);
  if (!files) return;
  await bring(files, space.value);
}
export { dialog1 as dialog };

/** Does it, and says how far it is. */
export async function bring(files, space) {
  const text = h('p.dialog-text', 'Reading what is in it …'), line = h('i'), job = { stop: false, space, notes: [], pages: 0, files: 0, versions: 0, say(t, x) { text.textContent = t; if (x !== undefined) line.style.width = `${Math.round(x * 100)}%`; if (job.stop) throw new DOMException('', 'AbortError'); } };
  let close = null;
  const awake = await navigator.wakeLock?.request('screen').catch(() => null), before = (e) => e.preventDefault();
  addEventListener('beforeunload', before);
  const shown = dialog('Importing', (c) => { close = c; return [text, h('div.bar', { style: { margin: '14px 0' } }, line), h('div.modal-actions', h('button.btn.ghost', { onclick: () => c() }, 'Stop'))]; }).then(() => { job.stop = true; });
  let trouble = null, first = null;
  try {
    let entries = files.map((f) => ({ path: f.webkitRelativePath || f.name, size: f.size, time: f.lastModified, blob: async () => f }));
    let name = 'Imported';
    if (files.length === 1 && /\.zip$/i.test(files[0].name)) { entries = await unzip(files[0]); name = files[0].name.replace(/\.zip$/i, '').replace(/^Export-[\da-f-]{8,}.*/, 'Notion'); }
    for (const e of [...entries]) if (/^[^/]*\.zip$/i.test(e.path) && entries.every((x) => !isPage(x.path))) entries.push(...await unzip(await e.blob())); // Notion packs its export twice
    entries = entries.filter((e) => !/(^|\/)\.[^/]*(\/|$)/.test(e.path)); // .obsidian and the like
    const found = await outlineIn(entries);
    first = found ? await outline(job, entries, found) : await markdown(job, entries.filter((e) => !/\.zip$/i.test(e.path)), name);
  } catch (e) { trouble = e; } finally { removeEventListener('beforeunload', before); awake?.release(); }
  job.stop = true;
  close(); await shown;
  if (trouble && trouble.name !== 'AbortError') oops(trouble);
  if (!job.pages && !trouble) { toast('There are no pages in it.', { bad: true }); return; }
  if (!job.pages) return;
  const lines = [...new Set(job.notes)];
  await dialog(trouble ? 'Stopped before the end' : 'It’s all here', (c) => [h('p.dialog-text', `${[many(job.pages, 'page'), job.files && many(job.files, 'file'), job.versions && many(job.versions, 'earlier version')].filter(Boolean).join(', ')}.${trouble ? ' What is here already stays; to begin again, throw it away first.' : ''}`),
    lines.length > 0 && h('details', { open: lines.length < 6 }, h('summary', `${many(lines.length, 'thing')} to know`), h('ul.plain-list', lines.slice(0, 100).map((x) => h('li', x)))), h('div.modal-actions', h('button.btn.primary', { onclick: () => c() }, 'Show me'))]);
  go('docs', ...(first ? [space, ...first.split('/')] : []));
}

/** A new collection. If there is one with that name, this one gets a number. */
async function collection(job, name) {
  await post('/api/folders', { space: job.space, path: '', name: TOP }).catch((e) => { if (e.code !== 'exists') throw e; });
  name = name.replace(/\//g, '⁄').replace(/\\/g, '＼').replace(/\s+/g, ' ').trim().replace(/^\.+/, '') || 'Imported';
  for (let i = 1; ; i++) try { return (await post('/api/folders', { space: job.space, path: TOP, name: i > 1 ? `${name} (${i})` : name })).path; } catch (e) { if (e.code !== 'exists' || i > 99) throw e; }
}
const file = async (job, e, name, dir, folder, time) => { const at = await upload(new File([await e.blob()], name, { lastModified: time || e.time || Date.now() }), { space: job.space, path: dir, folder }); job.files++; return at; };

// ---- Outline

/** The collections of a JSON export: a file for each, with all documents in it. */
async function outlineIn(entries) {
  if (!entries.some((e) => /(^|\/)metadata\.json$/.test(e.path)) || entries.some((e) => isPage(e.path) && !e.path.includes('/uploads/') && !e.path.startsWith('uploads/'))) return null;
  const out = [];
  for (const e of entries) if (/^([^/]*\/)?[^/]*\.json$/.test(e.path) && last(e.path) !== 'metadata.json') { try { const c = JSON.parse(await (await e.blob()).text()); if (c.collection && c.documents) out.push(c); } catch { /* another file */ } }
  return out.length ? out : null;
}
async function outline(job, entries, found) {
  const byPath = new Map(entries.map((e) => [e.path, e])), places = new Map(), stored = new Map(), attachments = new Map(), work = [];
  const total = found.reduce((s, c) => s + Object.keys(c.documents).length, 0);
  let first = null;
  const tops = [];
  // 1. every page, still empty: so the links between them have somewhere to go
  for (const c of found) {
    Object.entries(c.attachments || {}).forEach(([id, a]) => attachments.set(id, a));
    const docs = Object.values(c.documents), byId = new Map(docs.map((d) => [d.id, d])), order = [], seen = new Set();
    const add = (node, parent) => { const d = byId.get(node.id); if (d && !seen.has(d.id)) { seen.add(d.id); order.push([d, parent]); } (node.children || []).forEach((k) => add(k, d ? d.id : parent)); };
    (c.collection.documentStructure || []).forEach((n) => add(n, null));
    const rest = (d) => { if (seen.has(d.id)) return; const p = byId.get(d.parentDocumentId); if (p && p !== d) { rest(p); } if (!seen.has(d.id)) { seen.add(d.id); order.push([d, p?.id || null]); } };
    docs.sort((a, b) => new Date(a.createdAt) - new Date(b.createdAt)).forEach(rest);
    const top = await collection(job, c.collection.name), lists = new Map();
    first ??= top; tops.push(top);
    for (const [d, parent] of order) {
      job.say(`Making the pages: ${work.length + 1} of ${total}`, work.length / total * 0.15);
      const dir = d.template ? `${TOP}/Templates` : parent && places.has(parent) ? stem(places.get(parent)) : top;
      const { path } = await post('/api/pages', { space: job.space, dir, title: d.title || 'Untitled', text: '', time: sec(d.createdAt) });
      places.set(d.id, path); if (d.urlId) places.set(d.urlId, path);
      if (!d.template) lists.set(dir, [...lists.get(dir) || [], last(stem(path))]);
      work.push([d, path]); job.pages++;
    }
    for (const [dir, names] of lists) if (names.length > 1) await put('/api/pages/order', { space: job.space, dir, names });
  }
  if (tops.length > 1) { // the collections in their order, after the ones that were there before
    const { items } = await get('/api/pages'), here = items.filter((i) => i.space === job.space && up(i.path) === TOP).sort((a, b) => (a.pos || 1e9) - (b.pos || 1e9) || a.path.localeCompare(b.path, undefined, { numeric: true, sensitivity: 'base' })).map((i) => last(i.folder ? i.path : stem(i.path)));
    const mine = tops.map(last);
    await put('/api/pages/order', { space: job.space, dir: TOP, names: [...new Set([...here.filter((x) => !mine.includes(x)), ...mine])] });
  }
  // 2. what is in them
  let n = 0;
  for (const [d, path] of work) {
    const dir = up(path), title = last(stem(path)), idIn = (s) => /attachments\.redirect\?id=([\w-]+)/.exec(s)?.[1] || (attachments.has(s) ? s : null);
    job.say(`${++n} of ${total}: ${brief(title)}`, 0.15 + n / total * 0.85);
    const env = {
      page: (id) => (places.has(id) ? address(dir, places.get(id)) : ''),
      link(href) {
        if (idIn(href)) return env.picture(href);
        const m = /^(?:https?:\/\/[^/]+)?\/doc\/([^/?#]+)[^#]*(#.*)?$/.exec(href), to = m && places.get(m[1].split('-').pop());
        if (to) return address(dir, to) + (m[2] || '');
        if (m && href.startsWith('/')) job.notes.push(`“${title}” has a link to a page that isn’t in the export.`);
        return href;
      },
      picture: (src) => { const at = stored.get(idIn(src)); return at ? address(dir, at) : src; },
    };
    // its pictures and files first
    for (const id of new Set([...JSON.stringify(d.data ?? '').matchAll(/attachments\.redirect\?id=([\w-]+)/g)].map((m) => m[1]))) {
      if (stored.has(id)) continue;
      const a = attachments.get(id), e = a && byPath.get(a.key);
      if (!e) { job.notes.push(`“${title}”: a picture or file isn’t in the export.`); continue; }
      stored.set(id, await file(job, e, (a.name || last(a.key)).replace(/[/\\]/g, '-'), dir, title, a.createdAt && new Date(a.createdAt).getTime()));
      job.say(`${n} of ${total}: ${brief(title)}`);
    }
    if (/"src":\s*"blob:/.test(JSON.stringify(d.data ?? ''))) job.notes.push(`“${title}” has a picture that never got uploaded. It was missing there already.`);
    const page = await get(`/api/page?space=${job.space}&path=${encodeURIComponent(path)}`), pic = /\p{Extended_Pictographic}/u.test(d.icon || d.emoji || '') ? d.icon || d.emoji : '';
    let base = page.rev, was = '';
    const save = async (data, time, keep) => {
      const nodes = fromOutline(data, env), t = nodes.length ? fresh(nodes, headSet('', 'icon', pic)) : headSet('', 'icon', pic);
      if (t === was) return;
      if (was) job.versions++;
      base = (await put('/api/page', { space: job.space, path, text: t, base, time, keep: keep && !!was })).rev;
      was = t;
    };
    const old = (d.revisions || []).filter((r) => r.data).sort((a, b) => new Date(a.createdAt) - new Date(b.createdAt)).slice(-290);
    for (const r of old) { await save(r.data, sec(r.createdAt), true); job.say(`${n} of ${total}: ${brief(title)}`); }
    await save(d.data, sec(d.updatedAt), true);
  }
  return first;
}

// ---- Markdown

const cleaned = (s) => s.replace(/ [0-9a-f]{32}$/, ''); // Notion adds a number to every name
async function markdown(job, entries, name) {
  const pages = entries.filter((e) => isPage(e.path)).sort((a, b) => a.path.split('/').length - b.path.split('/').length || a.path.localeCompare(b.path, undefined, { numeric: true }));
  if (!pages.length) return null;
  const others = entries.filter((e) => !isPage(e.path)), dirs = new Map(), to = new Map(), names = new Map(), texts = new Map();
  let first = null;
  const below = (e, dir) => e.path.startsWith(dir ? `${dir}/` : '');
  /** Where a folder of the export goes. The ones at the top become collections; if there are pages at the top too, all of it is one. */
  const place = async (dir) => {
    if (!dirs.has(dir)) {
      if (!dir) dirs.set('', await collection(job, cleaned(name)));
      else if (!dir.includes('/') && pages.every((p) => p.path.includes('/'))) dirs.set(dir, await collection(job, cleaned(dir)));
      else dirs.set(dir, join(await place(up(dir)), cleaned(last(dir))));
      first ??= dirs.get(dir);
    }
    return dirs.get(dir);
  };
  let n = 0;
  for (const e of pages) {
    job.say(`Making the pages: ${++n} of ${pages.length}`, n / pages.length * 0.3);
    const { path } = await post('/api/pages', { space: job.space, dir: await place(up(e.path)), title: cleaned(last(stem(e.path))), text: '', time: sec(e.time) });
    to.set(e.path, path); job.pages++;
    dirs.set(stem(e.path), stem(path)); // what belongs to it goes into the folder beside it, whatever it is called now
    names.set(last(stem(e.path)).toLowerCase(), e.path);
  }
  for (const e of others) {
    if (!pages.some((p) => below(e, up(p.path)))) continue; // files that have nothing to do with a page
    const dir = await place(up(e.path)), at = await file(job, e, last(e.path), up(dir), last(dir));
    job.say(`Files: ${job.files} of ${others.length}`, 0.3 + job.files / others.length * 0.4);
    to.set(e.path, at); names.set(last(e.path).toLowerCase(), e.path);
  }
  n = 0;
  for (const e of pages) {
    const path = to.get(e.path), dir = up(path), old = up(e.path), title = last(stem(path));
    job.say(`${++n} of ${pages.length}: ${brief(title)}`, 0.7 + n / pages.length * 0.3);
    let src = (await (await e.blob()).text()).replace(/^﻿/, '');
    src = wiki(src, (q) => { const x = [q, `${q}.md`].flatMap((y) => [resolve('', y), resolve(old, y)]).find((y) => to.has(y)) || names.get(last(q).toLowerCase()); return x && address(dir, to.get(x)); });
    const move = (href) => { const p = resolve(old, href), at = p && to.get(p); return !at || resolve(dir, href) === at ? href : address(dir, at) + (/#.*$/.exec(href)?.[0] || ''); };
    const page = read(src), text = write(moved(page.doc, move), page), { rev } = await get(`/api/page?space=${job.space}&path=${encodeURIComponent(path)}`);
    if (text) await put('/api/page', { space: job.space, path, text, base: rev, time: sec(e.time) }); // (nothing in it: it is as it should be)
    texts.set(path, text);
  }
  return first;
}
/** The same page with other links. Blocks without a link stay the ones they were. */
function moved(node, f) {
  if (node.isText || node.type === schema.nodes.image) {
    const marks = node.marks.map((m) => { if (m.type !== schema.marks.link) return m; const href = f(m.attrs.href); return href === m.attrs.href ? m : m.type.create({ ...m.attrs, href }); }), other = marks.some((m, i) => m !== node.marks[i]), src = node.isText ? '' : f(node.attrs.src);
    return !node.isText && src !== node.attrs.src ? node.type.create({ ...node.attrs, src }, null, marks) : other ? node.mark(marks) : node;
  }
  const inside = node.children.map((c) => moved(c, f));
  return inside.some((c, i) => c !== node.children[i]) ? node.type.create(node.attrs, inside, node.marks) : node;
}
/** [[Page]], [[Page|words]] and ![[picture.png]] of Obsidian become links as everywhere. Code stays as it is. */
export function wiki(src, find) {
  return src.split(/(^(?:```|~~~)[\s\S]*?^(?:```|~~~)[ \t]*$|`[^`\n]+`)/m).map((part, i) => (i % 2 ? part : part.replace(/(!?)\[\[([^[\]|#\n]*)(#[^[\]|\n]*)?(?:\|([^[\]\n]*))?\]\]/g, (all, pic, to, head = '', words) => {
    const href = to ? find(to.trim()) : '';
    if (!href && !(head && !to)) return all;
    const width = pic && /^\d+(x\d+)?$/.exec(words || '')?.[0];
    return `${pic}[${width ? '' : words || (pic ? '' : last(stem(to)) || head.slice(1))}](${href}${head.replace(/\s/g, '%20')}${width ? ` "=${width.includes('x') ? width : `${width}x`}"` : ''})`;
  }))).join('');
}

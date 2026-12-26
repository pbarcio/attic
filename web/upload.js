// Uploads: a queue that sends files in pieces, goes on after a break, and asks when a name is taken.
import { h, icon, get, post, del, size, dialog, many, when, brief, tile, oops, Trouble } from './lib.js';

const queue = []; // { file, space, dir, folder, at, state: wait | run | done | bad | skipped, id, text }; what the server does by itself has a job
const AT_ONCE = 3;
let panel = null, always = '', asking = Promise.resolve(), drawing = 0;
let page = null; // a page that shows its uploads itself, instead of the small window: to.paint gets how far everything is

let picking = null;
/** Asks for files and gives them back, without sending them. */
export const pickFiles = (more) => new Promise((ok) => { const input = h('input.picker', { type: 'file', tabIndex: -1, ...more }), end = (list) => { ok(list); input.remove(); }; input.addEventListener('change', () => end([...input.files])); input.addEventListener('cancel', () => end([])); document.body.append(input); input.click(); });
/** Asks for files. The field has to be part of the page: Safari on the iPhone throws away one that isn't, and with it the answer. */
export function chooseFiles(to, folder) {
  picking?.remove();
  page = to.paint || page;
  const input = picking = h('input', { type: 'file', multiple: true, webkitdirectory: !!folder, class: 'picker', tabIndex: -1, 'aria-hidden': 'true' });
  const end = () => { input.remove(); if (picking === input) picking = null; draw(); };
  input.addEventListener('cancel', end);
  input.addEventListener('change', () => {
    const list = [...input.files].map((file) => ({ file, folder: (file.webkitRelativePath || '').split('/').slice(0, -1).join('/') }));
    end();
    send(list, to);
  });
  document.body.append(input);
  input.click();
  draw(); // behind the chooser. It is what one sees while the phone still gets the photos ready
}

/** What was dropped on the page, folders with everything in them. Those with nothing in them are in empty, and what the browser can't read
 * in lost: that keeps nothing else from coming. */
export async function dropped(data) {
  // Both are asked for right away, as long as the drop lasts. A document that is a folder inside (from Pages or Numbers, or an app) looks
  // like a folder in Safari that it then can't open; but Safari has it as a ZIP as well.
  const out = Object.assign([], { empty: [], lost: [] }), things = [...data.items].filter((i) => i.kind === 'file').map((i) => [i.webkitGetAsEntry?.(), i.getAsFile?.()]);
  const opens = (file) => file?.size > 0 && file.slice(0, 1).arrayBuffer().then(() => true, () => false);
  const walk = async (e, folder, whole) => {
    if (!e.isDirectory) { try { out.push({ file: await new Promise((ok, no) => { e.file(ok, no); }), folder }); } catch { out.lost.push(e.name); } return; }
    const reader = e.createReader(), inside = folder ? `${folder}/${e.name}` : e.name;
    let some = false;
    try { for (let part; (part = await new Promise((ok, no) => { reader.readEntries(ok, no); })).length; some = true) for (const x of part) await walk(x, inside); } catch {
      if (!some && await opens(whole)) out.push({ file: whole, folder }); else out.lost.push(e.name);
      return;
    }
    if (!some) out.empty.push(inside);
  };
  for (const [entry, file] of things) if (entry) await walk(entry, '', file); else if (file) out.push({ file, folder: '' });
  return out;
}

export function send(list, to) {
  page = to.paint || page;
  const junk = new Set(['.DS_Store', 'Thumbs.db', 'desktop.ini']);
  for (const { file, folder } of list) if (!junk.has(file.name)) queue.push({ file: to.seal ? to.seal(file) : file, folder, to, space: to.space, dir: to.path, at: 0, state: 'wait' });
  for (const name of list.lost || []) queue.push({ file: { name, size: 0 }, to, space: to.space, dir: to.path, at: 0, state: 'bad', lost: true, text: 'The browser can’t open it. If it is an alias, drag in the original.' });
  if (queue.length) { draw(); next(); }
  if (list.empty?.length && !to.share && !to.seal) folders(list.empty, to).catch(oops);
}
/** A folder comes with a file that is in it. These have none. */
async function folders(list, to) {
  for (const path of list) {
    let at = to.path;
    for (const name of path.split('/')) {
      try { at = (await post('/api/folders', { space: to.space, path: at, name })).path; } catch (e) { if (e.code !== 'exists') throw e; at = at ? `${at}/${name}` : name; }
    }
  }
  dispatchEvent(new Event('attic:files'));
}
/** Work that goes on on the server is shown here too: copying from another server, unpacking. */
export async function watch(quiet) {
  let list;
  try { list = (await get('/api/jobs')).items; } catch (e) { if (e.code === 'signin') return; list = null; } // no connection: ask again
  for (const j of list || []) {
    let u = queue.find((x) => x.job === j.id);
    const over = !['run', 'wait'].includes(j.state);
    if (!u) { if (seen.has(j.id) || (quiet && over)) continue; seen.add(j.id); queue.push(u = { job: j.id, file: {}, to: {}, space: j.space, dir: j.path, what: j.what }); }
    const was = u.state;
    if (was === 'skipped') continue;
    if (!u.since && j.state === 'run') Object.assign(u, { since: Date.now(), from: j.at });
    Object.assign(u, { file: { name: j.title, size: j.size }, at: j.at, state: j.state === 'stopped' ? 'skipped' : j.state, note: j.of > 1 ? `${j.files.toLocaleString()} of ${many(j.of, 'file')}` : '', text: j.state === 'bad' ? new Trouble(j.error).message : j.state === 'done' && j.left ? `${many(j.left, 'thing')} couldn’t be taken along` : '' });
    if (over && was !== u.state) { dispatchEvent(new Event('attic:changed')); dispatchEvent(new Event('attic:files')); }
  }
  draw();
  clearTimeout(watching);
  if (!list || queue.some((u) => u.job && (u.state === 'run' || u.state === 'wait'))) watching = setTimeout(watch, list ? 1000 : 5000);
}
const seen = new Set(), DOING = { fetch: ['Copying', 'Copied'], unpack: ['Unpacking', 'Unpacked'], backup: ['Bringing back', 'Brought back'] };
let watching = 0;
/** Nothing is on its way from this window. */
export const idle = () => !queue.some((u) => !u.job && (u.state === 'run' || u.state === 'wait'));
/** Ends when nothing is on its way any more. */
export const arrived = () => new Promise((ok) => { const look = () => { if (queue.some((u) => u.state === 'run' || u.state === 'wait')) setTimeout(look, 300); else ok(!queue.some((u) => u.state === 'bad')); }; look(); });

function next() {
  while (queue.filter((u) => u.state === 'run' && !u.job).length < AT_ONCE) {
    const u = queue.find((x) => x.state === 'wait' && !x.job);
    if (!u) break;
    u.state = 'run';
    run(u).then((ok) => { u.state = ok === 'skipped' ? ok : 'done'; u.path = ok?.path; u.space = ok?.space || u.space; }, (e) => { if (u.state !== 'skipped') { u.state = 'bad'; u.text = e.message; if (!(e instanceof Trouble)) console.error(e); } })
      .finally(() => {
        const mine = u.to.arrived && queue.filter((x) => x.to === u.to); // all that belong together: then something is done with them
        if (mine && mine.every((x) => x.state === 'done' || x.state === 'skipped')) { const { arrived: then } = u.to, paths = mine.map((x) => x.path).filter(Boolean); u.to.arrived = null; if (paths.length) then(paths).catch(oops); }
        draw(); next();
      });
  }
  if (!queue.some((u) => u.state === 'run' || u.state === 'wait')) { always = ''; dispatchEvent(new Event('attic:changed')); dispatchEvent(new Event('attic:files')); }
}

const pause = (ms) => new Promise((ok) => { setTimeout(ok, ms); });
const passing = (e) => e.code === 'offline' || e.status >= 500 && e.code !== 'full' && e.code !== 'quota' || e.code === 'broken' || e.code === 'busy';

async function run(u) {
  if (u.to.seal) return sealed(u);
  const { file } = u, base = u.to.share ? `/api/s/${u.to.share}/uploads` : '/api/uploads', ask = { space: u.space, path: u.dir, folder: u.folder, name: file.name, size: file.size, time: Math.round(file.lastModified / 1000), how: always || 'ask' };
  if (u.to.share) { delete ask.space; delete ask.path; ask.from = u.to.from?.() || ''; }
  u.base = base;
  const start = () => patient(u, () => post(base, ask));
  let s;
  try { s = await start(); } catch (e) {
    if (e.code !== 'exists') throw e;
    ask.how = always || await taken(u, e.params);
    if (ask.how === 'skip') return 'skipped';
    s = await start();
  }
  return pieces(u, s, base);
}
/** One file, without the window: for the editor, which shows it in the text. Gives the path it has now. */
export async function upload(file, to) {
  const u = { file, to, state: 'run', at: 0, base: '/api/uploads' };
  const s = await patient(u, () => post(u.base, { space: to.space, path: to.path, folder: to.folder, name: file.name, size: file.size, time: Math.round(file.lastModified / 1000), how: 'both' }));
  return (await pieces(u, s, u.base)).path;
}
async function sealed(u) {
  u.base = '/api/uploads';
  const meta = await u.file.meta();
  return pieces(u, await patient(u, () => post(`/api/shares/${u.to.id}/sealed`, { size: u.file.size, meta })), u.base);
}

async function pieces(u, s, base) {
  const { file } = u;
  Object.assign(u, { id: s.id, at: s.at, from: s.at, since: Date.now() });
  while (u.at < file.size) {
    if (u.state === 'skipped') throw new Trouble('cancelled');
    await patient(u, async () => {
      const at = u.at, body = await file.slice(at, at + s.piece).arrayBuffer();
      const sum = crypto.subtle && [...new Uint8Array(await crypto.subtle.digest('SHA-256', body))].map((b) => b.toString(16).padStart(2, '0')).join('');
      try { u.at = (await piece(u, `${base}/${s.id}?at=${at}`, body, sum)).at; } catch (e) {
        if (e.code === 'offset') u.at = e.params.at;
        else { if (passing(e)) u.at = at; throw e; }
      }
    }, async () => { u.at = (await get(`${base}/${s.id}`)).at; });
    draw();
  }
  let tries = 0; // if the answer got lost, it is done and nobody knows the upload any more
  return patient(u, () => post(`${base}/${s.id}/done`, {}).catch((e) => { if (tries++ && e.code === 'gone') return {}; throw e; }));
}

/** Does something until it works, as long as the trouble is one that passes: no network, the server is restarting. */
async function patient(u, f, before) {
  for (let n = 0; ; n++) {
    try { if (n && before) await before(); return await f(); } catch (e) {
      if (!passing(e) || u.state === 'skipped') throw e;
      u.text = 'Waiting for the connection'; draw();
      await pause(Math.min(30000, 1000 * 2 ** n));
      u.text = '';
    }
  }
}

/** Sends one piece. fetch can't say how far it is, this can. */
const piece = (u, url, body, sum) => new Promise((ok, no) => {
  const x = u.x = new XMLHttpRequest(), at = u.at;
  x.open('PUT', url);
  x.setRequestHeader('Content-Type', 'application/octet-stream');
  if (sum) x.setRequestHeader('X-Piece-Sha256', sum);
  x.responseType = 'json';
  x.upload.onprogress = (e) => { u.at = at + e.loaded; draw(); };
  x.onload = () => { if (x.status === 200 && x.response) ok(x.response); else { if (x.status === 401) dispatchEvent(new Event('attic:out')); no(new Trouble(x.response?.error || 'trouble', x.status, x.response?.params)); } };
  x.onerror = () => no(new Trouble('offline'));
  x.onabort = () => no(new Trouble('cancelled'));
  x.send(body);
});

/** A name is taken: one question at a time, and the answer can be for all that follow. */
function taken(u, there) {
  const mine = asking.then(async () => {
    if (always) return always;
    const all = h('input.sw', { type: 'checkbox' });
    const how = await dialog('There is a file with that name', (close) => [
      h('p.dialog-text', h('b', u.file.name), there.folder ? ' is a folder there.' : ` is there already (${size(there.size)}, ${when(there.time)}). Yours has ${size(u.file.size)}.`),
      queue.filter((x) => x.state === 'wait').length > 0 && h('label.opt', h('div', h('b', 'Do the same with all others')), all),
      h('div.modal-actions', h('button.btn.ghost', { onclick: () => close('skip') }, 'Skip'), h('button.btn.ghost', { onclick: () => close('both') }, 'Keep both'), !there.folder && h('button.btn.primary', { onclick: () => close('replace') }, 'Replace')),
      !there.folder && h('p.dialog-text', h('small', 'If you replace it, the old one stays as an earlier version.'))]) || 'skip';
    if (all.checked) always = how;
    return how;
  });
  asking = mine.catch(() => {});
  return mine;
}

/** Has it arrived where one can share it? What was put into a folder of somebody else is for them to share. */
const mine = (u) => u.state === 'done' && !u.to.share && !u.to.seal && !u.job && !/^with-/.test(u.space);
/** What was just uploaded, as things to share: files, and of folders only the folder. */
function tops(list) {
  const out = new Map();
  for (const u of list) {
    const path = u.folder ? [u.dir, u.folder.split('/')[0]].filter(Boolean).join('/') : u.path;
    out.set(`${u.space}/${path}`, { space: u.space, path, name: path.split('/').pop(), folder: !!u.folder });
  }
  return [...out.values()];
}

/** Takes the beginning of a file off the server. It may still be busy with the last piece: then again in a moment. */
async function forget(address, n = 0) { try { await del(address); } catch (e) { if (e.code === 'busy' && n < 8) { await pause(400); await forget(address, n + 1); } } }
function cancel(u) {
  u.state = 'skipped';
  u.x?.abort();
  if (u.job) del(`/api/jobs/${u.job}`).catch(() => {});
  if (u.id) forget(`${u.base}/${u.id}`);
  draw();
}

/** How far it is, all of it together. */
function sum(live) {
  const open = live.filter((u) => u.state === 'run' || u.state === 'wait'), bad = live.filter((u) => u.state === 'bad'), all = live.reduce((n, u) => n + u.file.size, 0), at = live.reduce((n, u) => n + (u.state === 'done' ? u.file.size : u.at), 0);
  const running = queue.filter((u) => u.state === 'run' && u.since), speed = running.reduce((n, u) => n + (u.at - u.from) / Math.max(1, (Date.now() - u.since) / 1000), 0), left = speed > 0 ? (all - at) / speed : 0;
  return { live, open, bad, all, at, left: open.length && left > 5 ? ` · about ${left > 5400 ? `${Math.round(left / 3600)} h` : left > 90 ? `${Math.round(left / 60)} min` : `${Math.ceil(left / 5) * 5} s`} left` : '' };
}
/** The line of one file. It stays the same one all the time: a press on its button must not fall between two of them. */
function line(u) {
  const { state } = u;
  if (!u.el) { const text = h('small'), far = page && h('i'); u.el = { text, far, all: h('div.up', page && tile({ name: u.file.name, until: 1 }), h('div', h('b', { title: u.file.name }, u.file.name), text, far && h('div.bar', far))) }; }
  const { el } = u, text = u.text || (state === 'run' && u.job && !u.file.size ? 'Looking through it' : state === 'run' ? `${u.note ? `${u.note} · ` : ''}${size(u.at)} of ${size(u.file.size)}` : u.job && state === 'wait' ? 'Waits for its turn' : page && state === 'done' ? `${size(u.file.size)} · Arrived` : page && state === 'wait' ? `${size(u.file.size)} · Waiting` : size(u.file.size));
  if (el.text.textContent !== text) el.text.textContent = text;
  if (el.far) el.far.style.width = `${u.file.size ? (u.at / u.file.size) * 100 : 0}%`;
  if (el.state === state) return el.all;
  el.state = state;
  el.text.classList.toggle('bad', state === 'bad');
  el.all.classList.toggle('going', state === 'run');
  el.mark?.remove();
  el.all.append(el.mark = state === 'done' ? icon('check') : state === 'bad' && (u.job || u.lost) ? icon('warn') : state === 'bad' ? h('button.icon-btn', { 'aria-label': 'Try again', title: 'Try again', onclick: () => { u.state = 'wait'; u.text = ''; draw(); next(); } }, icon('back')) : h('button.icon-btn', { 'aria-label': 'Cancel', title: 'Cancel', onclick: () => cancel(u) }, icon('x')));
  return el.all;
}
/** Puts the lines into their box, and leaves it alone if they are in it already. */
export function put(box, els) { if (els.length !== box.children.length || els.some((x, n) => x !== box.children[n])) box.replaceChildren(...els); }

function draw() { drawing ||= requestAnimationFrame(() => { drawing = 0; paint(); }); }
function paint() {
  // the ones that are being worked on, that went wrong, and a few of the others: ten thousand rows help nobody
  const few = () => [...queue.filter((u) => u.state === 'bad'), ...queue.filter((u) => u.state === 'run'), ...queue.filter((u) => u.state === 'wait').slice(0, 20), ...queue.filter((u) => u.state === 'done').slice(-20).reverse()].slice(0, 60);
  if (page) { const live = queue.filter((u) => u.state !== 'skipped'); page({ ...sum(live), getting: !!picking, lines: (live.length > 60 ? few() : live).map(line) }); return; }
  if (!queue.length && !picking) { panel?.el.remove(); panel = null; return; }
  if (!panel) {
    panel = { share: h('button.btn.ghost.small', { hidden: true, onclick: () => { const d = queue.filter((u) => u.path !== undefined && mine(u)); dispatchEvent(new CustomEvent('attic:share', { detail: tops(d) })); } }, 'Share'), title: h('b'), sub: h('small'), bar: h('i'), list: h('div.uploads-list', { hidden: innerWidth < 700 }) };
    panel.el = h('section.uploads', { 'aria-label': 'Uploads' }, h('div.uploads-head', h('span.done', icon('check')), h('div', panel.title, panel.sub), panel.share, h('button.icon-btn', { 'aria-label': 'Show or hide the list', onclick: () => { panel.list.hidden = !panel.list.hidden; } }, icon('list')),
      h('button.icon-btn', { 'aria-label': 'Close', onclick: close }, icon('x'))), h('div.bar', panel.bar), panel.list);
    document.body.append(panel.el);
  }
  panel.el.classList.toggle('getting', !queue.length);
  if (!queue.length) { panel.title.textContent = 'Getting your files ready…'; panel.sub.textContent = 'Large photos and videos take a moment'; panel.list.replaceChildren(); return; }
  const all1 = queue.filter((u) => u.state !== 'skipped'), jobs = all1.filter((u) => u.job), live = jobs.length && all1.every((u) => u.job || u.state === 'done') ? jobs : all1; // once everything is here, it is about what the server does with it
  const { open, bad, all, at, left } = sum(live);
  panel.el.classList.toggle('arrived', !open.length && !bad.length);
  const [doing, did] = live.every((u) => u.job && u.what === live[0].what) && DOING[live[0]?.what] || (live.some((u) => u.job) ? ['Bringing in', 'Arrived'] : ['Uploading', 'Uploaded']);
  panel.title.textContent = open.length ? `${doing} ${live.length > 1 ? many(open.length, open[0].job ? 'thing' : 'file') : brief(live[0].file.name)}` : bad.length ? `${many(bad.length, bad[0].job || bad[0].lost ? 'thing' : 'file')} didn’t arrive` : live.length === 1 ? did : live.some((u) => u.job) ? `${many(live.length, 'thing')} arrived` : `${many(live.length, 'file')} uploaded`;
  panel.sub.textContent = open.length ? all === 0 && open.every((u) => !u.at) && open.some((u) => u.state === 'run') ? 'Looking through it' : `${size(at)} of ${size(all)}${left}` : bad.length ? (bad.every((u) => u.job || u.lost) ? bad[0].text : 'Tap the arrow to try again') : `${live.length === 1 ? `${brief(live[0].file.name)} · ` : ''}${size(all)}`;
  panel.share.hidden = open.length > 0 || !live.some(mine);
  panel.bar.style.width = `${all ? (at / all) * 100 : 100}%`;
  put(panel.list, few().map(line));
  if (!open.length && !bad.length) { clearTimeout(panel.end); panel.end = setTimeout(() => { if (!queue.some((u) => u.state === 'run' || u.state === 'wait' || u.state === 'bad')) { queue.length = 0; draw(); } }, 9000); }
}
async function close() {
  picking?.remove(); picking = null;
  const open = queue.filter((u) => !u.job && (u.state === 'run' || u.state === 'wait'));
  if (open.length) {
    const yes = await dialog('Stop the uploads?', (end) => [h('p.dialog-text', `${many(open.length, 'file')} won’t be uploaded.`), h('div.modal-actions', h('button.btn.ghost', { onclick: () => end() }, 'Go on'), h('button.btn.danger', { onclick: () => end(true) }, 'Stop'))]);
    if (!yes) return;
    open.forEach(cancel);
  }
  queue.length = 0;
  draw();
}
addEventListener('beforeunload', (e) => { if (queue.some((u) => !u.job && (u.state === 'run' || u.state === 'wait'))) e.preventDefault(); });

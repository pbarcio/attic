// The documents: the tree of pages, one page with its editor, saving, history.
import { h, icon, get, post, put, del, when, exact, many, menu, quick, popup, ask, sure, dialog, toast, act, oops, empty, spinner, brief, touch, save as download, rawUrl, thumbUrl, hasPicture, remember, wholeRows, where, Trouble } from './lib.js';
import { me, to, go, show } from './app.js';
import { SPACES, isWith, spaceName, mayMove, open as openFile } from './files.js';
import { shareDialog } from './shares.js';
import { leave as leaveIt, names } from './with.js';
import { upload } from './upload.js';
import { read, write, headValue, headSet, headings } from './markdown.js';
import { edit, contents, meant } from './editor.js';
import { finder, find as findIn, closeFind, finding } from './find.js';
import { folds, handles, blockKeys, blockMenu, blockOf, foldedNames, refold, reveal, flipAll, anyFolded } from './blocks.js';
import { tables, tableMenu, fromTabs } from './tables.js';
import { resolve, address } from './links.js';
import { difference } from './diff.js';
import { fromTemplate, fieldsIn, called, KNOWN } from './templates.js';
import { counted, brief1, countDialog } from './count.js';
import { talk, passages, spoken } from './talk.js';
import { live, others } from './live.js';
import { company, meet, status } from './here.js';
import { props, setProp, isTags } from './props.js';
import { facts, plain } from './facts.js';
import { asked, sifted, catalog, bar, about } from './sift.js';
import { inApp } from './phone.js';

const TOP = 'Documents', up = (p) => p.split('/').slice(0, -1).join('/'), last = (p) => p.split('/').pop(), stem = (p) => p.replace(/\.md$/i, ''), isPage = (p) => /.\.md$/i.test(p);
const natural = (a, b) => a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' });
const link = (n) => (n.page ? to('page', n.space, n.path) : to('docs', n.space, n.key));
const TEMPLATES = `${TOP}/Templates`;

// ---- the tree

let nodes = null, box = null, here = '';
const opened = new Set((remember('tree') || '').split('\n').filter(Boolean));
const folded = new Set((remember('folded') || '').split('\n').filter(Boolean)); // the headings are open until somebody folds them
const fold1 = (id, on) => { if (on) folded.delete(id); else folded.add(id); remember('folded', [...folded].slice(-300).join('\n')); };
const flip = (id, on) => { if (on) opened.add(id); else opened.delete(id); remember('tree', [...opened].slice(-300).join('\n')); };

/** Every page and collection by "space/path without the ending", each with the ones below it. */
async function load() {
  const { items } = await get('/api/pages'), all = new Map();
  const at = (space, key) => {
    const id = `${space}/${key}`;
    if (!all.has(id)) all.set(id, { id, space, key, title: last(key), kids: [], pos: 0 });
    return all.get(id);
  };
  for (const space of Object.keys(SPACES)) at(space, TOP);
  for (const i of items) { const n = at(i.space, i.folder ? i.path : stem(i.path)); if (i.pos) n.pos = i.pos; if (i.by) Object.assign(n, { by: i.by, look: i.look, root: i.root }); if (i.people) n.people = i.people; if (!i.folder) Object.assign(n, { page: true, path: i.path, icon: i.icon, time: i.time, folder: i.beside, tags: i.tags, props: i.props }); else n.folder = true; }
  for (const n of [...all.values()]) if (n.key !== TOP) { let k = n; for (let p = up(k.key); ; p = up(p)) { const parent = at(k.space, p); if (!parent.kids.includes(k)) parent.kids.push(k); if (p === TOP || !p) break; k = parent; } }
  for (const n of all.values()) n.kids.sort((a, b) => (a.pos || 1e9) - (b.pos || 1e9) || natural(a.title, b.title));
  nodes = all;
  return all;
}
/** First one's own, then what everybody shares, then what others share with somebody, one person after the other. */
const roots = () => [...Object.keys(SPACES).map((s) => nodes.get(`${s}/${TOP}`)), ...[...nodes.values()].filter((n) => n.key === TOP && isWith(n.space) && n.kids.length).sort((a, b) => natural(whose(a), whose(b)))].filter(Boolean);
const whose = (n) => n.by || n.kids[0]?.by || '';
/** Is it only the place above what is shared, where nothing can be put? */
const above = (n) => n.key === TOP && n.kids.some((k) => k.root);
/** Where a new page goes if somebody hasn't said it: beside the one that is open, or into the first collection of their own. */
const nook = () => { const n = nodes.get(here), [mine] = roots(); return !n || n.look || (n.root && n.page) || above(n) ? { space: 'mine', key: (mine.kids.find((k) => !k.page && k.key !== TEMPLATES) || mine).key } : { space: n.space, key: n.page ? up(n.key) : n.key }; };
const count = (n) => n.kids.reduce((s, k) => s + (k.page ? 1 : 0) + count(k), 0);
const picture = (n) => (n.icon ? h('span.emo', n.icon) : icon(n.page ? 'page' : 'folder'));

let dragged = null;
/** A heading in the tree. Everything below it can be folded away. */
function heading(id, title, attrs, ...inside) {
  const on = !folded.has(id);
  return h('div.group', attrs, h('button.fold', { 'aria-label': `${on ? 'Fold' : 'Unfold'} ${title}`, 'aria-expanded': String(on), class: on ? 'open' : '', 'data-fold': id, onclick: () => { fold1(id, !on); drawTree(); } }, icon('chev')), ...inside);
}
function row(n, depth) {
  const has = n.kids.length > 0, on = opened.has(n.id), el = h('div.leaf', { class: n.id === here ? 'on' : '', style: { '--in': depth }, draggable: !touch && mayMove(n) },
    has ? h('button.fold', { 'aria-label': on ? 'Fold' : 'Unfold', 'aria-expanded': String(on), class: on ? 'open' : '', 'data-fold': n.id, onclick: () => { flip(n.id, !on); drawTree(); } }, icon('chev')) : h('i'), h('a', { href: link(n), draggable: false, title: n.title }, picture(n), h('span', n.title)),
    !n.look && h('button.icon-btn', { 'aria-label': `New page below ${n.title}`, title: 'New page', onclick: act(() => create(n.space, n.key)) }, icon('plus')), quick(n.title, (at) => nodeMenu(at, n)));
  if (!touch) drag(el, n);
  return [el, on && n.kids.map((k) => row(k, depth + 1))];
}
/** Pages can be dragged: onto another one, or between two. */
function drag(el, n) {
  const zone = (e) => { if (n.root) return 'into'; const r = el.getBoundingClientRect(), y = (e.clientY - r.top) / r.height; return y < 0.28 ? 'before' : y > 0.72 && !(opened.has(n.id) && n.kids.length) ? 'after' : 'into'; }, clear = () => el.classList.remove('before', 'after', 'into');
  el.addEventListener('dragstart', (e) => { dragged = n; e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', n.title); e.stopPropagation(); });
  el.addEventListener('dragend', () => { dragged = null; });
  el.addEventListener('dragover', (e) => { if (!dragged || dragged === n || n.look || n.id.startsWith(`${dragged.id}/`)) return; e.preventDefault(); clear(); el.classList.add(zone(e)); });
  el.addEventListener('dragleave', clear);
  el.addEventListener('drop', act(async (e) => {
    e.preventDefault();
    const how = zone(e), x = dragged;
    clear();
    if (!x || x === n) return;
    if (how === 'into') { flip(n.id, true); await bring(x, n); } else await bring(x, nodes.get(`${n.space}/${up(n.key)}`), n, how === 'after');
  }));
}
/** Puts a page below another one, and between the ones that are there. */
async function bring(x, parent, beside, after) {
  let key = x.key;
  if (x.space !== parent.space || up(x.key) !== parent.key) {
    await flush();
    if (x.space !== parent.space) going(x);
    const { path } = await post('/api/pages/move', { space: x.space, path: x.path || x.key, to: { space: parent.space, path: parent.key } });
    key = stem(path);
    if (x.id === here) { history.replaceState(null, '', to('page', parent.space, path)); }
  }
  if (beside) {
    const names = parent.kids.filter((k) => k !== x).map((k) => last(k.key));
    names.splice(names.indexOf(last(beside.key)) + (after ? 1 : 0), 0, last(key));
    await put('/api/pages/order', { space: parent.space, dir: parent.key, names });
  }
  await again();
}
/** The page that is open is taken away from here: what the server says about that is no news. */
const going = (n) => { if (now && (here === n.id || here.startsWith(`${n.id}/`))) now.going = Date.now(); };
/** After something in the tree has changed: the page may be somewhere else now, or have other links. */
async function again() { await load(); await show(); }

function drawTree() {
  if (!box || !nodes) return;
  const parts = [];
  let from = '';
  for (const root of roots()) {
    const shared = root.space !== 'mine', loose = root.kids.filter((k) => k.page), groups = root.kids.filter((k) => !k.page), by = whose(root);
    const top = by ? `from ${by}` : root.id, name = by ? `From ${by}` : 'Shared'; // several people's things can come under one heading
    if (loose.length) parts.push(shared && !(by && from === by) && heading(top, name, {}, h('span', icon('users'), name)), !(shared && folded.has(top)) && loose.map((k) => row(k, 0)));
    from = loose.length && !groups.length ? by : '';
    for (const g of groups) parts.push(heading(g.id, g.title, { class: g.id === here ? 'on' : '' }, h('a', { href: link(g), title: by && `From ${by}` }, shared && icon('users'), g.title), !g.look && h('button.icon-btn', { 'aria-label': `New page in ${g.title}`, title: 'New page', onclick: act(() => create(g.space, g.key)) }, icon('plus')), quick(g.title, (at) => nodeMenu(at, g))), !folded.has(g.id) && (g.kids.length ? g.kids.map((k) => row(k, 0)) : h('small.none', 'Nothing in it yet')));
  }
  const at = box.scrollTop, held = box.contains(document.activeElement) && document.activeElement.dataset.fold;
  box.replaceChildren(...parts.flat(9).filter(Boolean), h('button.new', { onclick: (e) => newMenu(e.currentTarget) }, icon('plus'), 'New'));
  box.scrollTop = at;
  if (held) [...box.querySelectorAll('.fold')].find((b) => b.dataset.fold === held)?.focus();
  const groupsEls = box.querySelectorAll('.group');
  for (const g of groupsEls) { const n = [...nodes.values()].find((x) => !x.page && g.querySelector('a')?.getAttribute('href') === link(x)); if (n && !touch && !n.look) { g.addEventListener('dragover', (e) => { if (dragged && dragged !== n && !n.id.startsWith(`${dragged.id}/`)) { e.preventDefault(); g.classList.add('into'); } }); g.addEventListener('dragleave', () => g.classList.remove('into')); g.addEventListener('drop', act(async (e) => { e.preventDefault(); g.classList.remove('into'); if (dragged) { fold1(n.id, true); await bring(dragged, n); } })); } }
}
function nodeMenu(at, n) {
  const free = mayMove(n);
  menu(at, [
    ['wide', 'Open in a new tab', () => { window.open(link(n), '_blank', 'noopener'); }], !n.look && ['plus', 'New page below', () => create(n.space, n.key)], null,
    free && ['edit', 'Rename', () => rename(n)], free && ['move', 'Move', () => moveTo(n)], n.page && ['copy', free ? 'Duplicate' : 'Copy to my documents', () => duplicate(n)],
    !isWith(n.space) && ['link', 'Share', () => share(n)], ['down', 'Download', () => take(n)], ['folder', 'Show in Files', () => inFiles(n.space, n.kids.length && !n.page ? n.key : up(n.key))], (free || n.root) && null,
    free && ['trash', 'Move to trash', () => trash(n), true], n.root && ['out', 'Leave', () => goAway(n), true]]);
}
/** Above what others share there is only "Shared". */
const inFiles = (space, path) => (isWith(space) && path === TOP ? go('files', 'shared') : go('files', space, path));
async function goAway(n) { await flush(); going(n); await leaveIt({ space: n.space, name: n.title, by: whose(n) }); nodes = null; if (!location.hash.includes(`/${n.space}/`)) return; await again(); }
function newMenu(at) {
  const templates = roots().flatMap((r) => nodes.get(`${r.space}/${TEMPLATES}`)?.kids.filter((k) => k.page) || []), dir = nook();
  menu(at, [['page', 'Page', () => create(dir.space, dir.key)], ...templates.map((t) => ['copy', called(t.title), () => fromThis(t, dir)]), null, ['folder', 'Collection', newCollection], ['edit', 'New template', () => create('mine', TEMPLATES)], ['inbox', 'Import', () => import('./import.js').then((m) => m.dialog())]]);
}
/** A page made from a template, in the folder dir. */
async function fromThis(t, dir) {
  const p = await get(`/api/page?${where(t)}`), made = await fromTemplate(t.title, p.text, (href) => { const x = dir.space === t.space && !href.startsWith('#') && resolve(up(t.path), href); return x ? address(dir.key, x) + (/[#?].*$/s.exec(href)?.[0] || '') : href; });
  if (made) await create(dir.space, dir.key, made);
}
/** Keeps a page as a template. */
async function asTemplate(p) {
  await flush();
  const title = await ask('Save as template', { label: 'Name of the template', value: last(stem(p.path)) });
  if (!title) return;
  const t = text(p), { filled } = await import('./templates.js');
  const { path } = await post('/api/pages', { space: p.space, dir: TEMPLATES, title, text: filled(t, () => undefined, (href) => { const x = !href.startsWith('#') && resolve(up(p.path), href); return x ? address(TEMPLATES, x) + (/[#?].*$/s.exec(href)?.[0] || '') : href; }) });
  nodes = null; await load(); drawTree();
  if (await sure('It’s a template now', 'You find it under “New”. Things like {{date}} in it are filled in when somebody uses it. Open it, to change it?', 'Open it')) go('page', p.space, path);
}
async function newCollection() {
  const name = await ask('New collection', { label: 'Name', yes: 'Create' });
  if (!name) return;
  await post('/api/folders', { space: 'mine', path: '', name: TOP }).catch((e) => { if (e.code !== 'exists') throw e; });
  const { path } = await post('/api/folders', { space: 'mine', path: TOP, name });
  nodes = null;
  go('docs', 'mine', path);
}
async function create(space, dir, { text = '', title = '' } = {}) {
  await flush();
  const { path } = await post('/api/pages', { space, dir, title, text });
  flip(`${space}/${dir}`, true);
  nodes = null;
  fresh = path;
  go('page', space, path);
}
let fresh = '';
/** For the button at the top: a new page where one is. */
export async function write1() { if (!nodes) await load(); const { space, key } = nook(); return create(space, key); }
async function rename(n) {
  const title = await ask(n.page ? 'Rename the page' : 'Rename the collection', { label: 'Name', value: n.title, yes: 'Rename', select: n.title.length });
  if (!title || title === n.title) return;
  await flush();
  const { path } = await post('/api/pages/move', { space: n.space, path: n.path || n.key, title });
  if (n.id === here) history.replaceState(null, '', n.page ? to('page', n.space, path) : to('docs', n.space, path));
  await again();
}
async function moveTo(n) {
  const list = [];
  const walk = (x, depth) => { if (x === n || x.id === n.id) return; if (!x.look && !above(x)) list.push([x, depth]); x.kids.forEach((k) => walk(k, depth + 1)); };
  roots().forEach((r) => walk(r, 0));
  const parent = await dialog(`Move “${brief(n.title)}”`, (close) => h('div.pick-tree', list.map(([x, d]) => h('button', { style: { '--in': d }, disabled: x.space === n.space && x.key === up(n.key), onclick: () => close(x) }, x.key === TOP ? icon(x.space === 'mine' ? 'user' : 'users') : picture(x), x.key === TOP ? (x.space === 'mine' ? 'My documents' : whose(x) ? `Documents of ${whose(x)}` : 'Shared') : h('span', x.title, x.root && h('small', `From ${x.by}`))))));
  if (parent) { flip(parent.id, true); await bring(n, parent); toast(`Moved to ${parent.key === TOP ? spaceName(parent.space) : `“${brief(parent.title)}”`}`); }
}
async function duplicate(n) {
  const p = await get(`/api/page?${where(n)}`);
  if (mayMove(n)) { await create(n.space, up(n.key), { title: `${n.title} (copy)`, text: p.text }); return; }
  await create('mine', TOP, { title: n.title, text: p.text });
  toast(`“${brief(n.title)}” is a page of your own now`);
}
async function trash(n) {
  const below = count(n);
  if (below && !await sure(`Throw away “${brief(n.title)}”?`, `${many(below, 'page')} below it ${below === 1 ? 'goes' : 'go'} into the trash too.`, 'Move to trash', { danger: true })) return;
  await flush();
  going(n);
  const { ids } = await post('/api/pages/trash', { space: n.space, path: n.path || n.key });
  nodes = null;
  const gone = here === n.id || here.startsWith(`${n.id}/`);
  if (gone) { leave(true); go('docs'); } else await again();
  toast(`“${brief(n.title)}” is in the trash`, { undo: act(async () => { await post('/api/trash/restore', { ids }); nodes = null; if (gone && n.page) go('page', n.space, n.path); else await again(); }) });
}
function share(n, people) {
  const below = count(n), folder = { space: n.space, path: n.key, name: n.title, folder: true };
  if (!n.page) return shareDialog([folder], undefined, people);
  return shareDialog([{ space: n.space, path: n.path, name: n.title, icon: n.icon }], below > 0 && { text: `With the ${many(below, 'page')} below it`, item: folder }, people);
}
function take(n) {
  if (n.page && !n.kids.length && !n.folder) return download(rawUrl(n, 'download=1'));
  return download(`/api/zip?space=${n.space}${n.page ? `&path=${encodeURIComponent(n.path)}` : ''}${n.folder || n.kids.length ? `&path=${encodeURIComponent(n.key)}` : ''}`);
}

/** The frame with the tree beside it. */
function framed(...content) {
  box = h('nav.leaves', { 'aria-label': 'Pages' });
  drawTree();
  const el = h('div.docs', box, h('div.docs-main', content));
  el.append(edge((w) => { if (w) el.style.setProperty('--tree', `${w}px`); else el.style.removeProperty('--tree'); }));
  return el;
}
/** The line between the list and the page. It is moved with the mouse or the arrow keys; two clicks put it back. */
function edge(set) {
  const fit = (w) => Math.round(Math.max(220, Math.min(w, 620, innerWidth * 0.4))), keep = (w) => { set(w && fit(w)); remember('list', w ? fit(w) : ''); }, was = Number(remember('list'));
  if (was) set(fit(was));
  let from = null;
  const el = h('div.edge', { role: 'separator', 'aria-orientation': 'vertical', 'aria-label': 'Width of the list', tabindex: '0', title: 'Drag to change the width',
    onpointerdown: (e) => { if (e.button) return; e.preventDefault(); el.setPointerCapture(e.pointerId); el.classList.add('on'); from = { x: e.clientX, w: box.offsetWidth }; },
    onpointermove: (e) => { if (from) set(fit(from.w + e.clientX - from.x)); },
    onpointerup: (e) => { if (from && e.clientX !== from.x) keep(from.w + e.clientX - from.x); }, onlostpointercapture: () => { from = null; el.classList.remove('on'); },
    ondblclick: () => keep(0), onkeydown: (e) => { const by = { ArrowLeft: -20, ArrowRight: 20 }[e.key]; if (by) { e.preventDefault(); keep(box.offsetWidth + by); } } });
  return el;
}
/** The overview, or one collection. */
export async function overview([space, ...rest], q = {}) {
  leave();
  const key = rest.join('/');
  const id = here = key ? `${space}/${key}` : '';
  const [{ items: lost }, { items: said }] = await Promise.all([get('/api/pages/broken'), get('/api/comments/open'), load()]);
  const n = nodes.get(id), all = [...nodes.values()].filter((x) => x.page), s = asked(q), below = (x) => x.kids.flatMap((k) => [...(k.page ? [k] : []), ...below(k)]);
  const scope = n ? below(n) : all.filter((x) => up(x.key) !== TEMPLATES), found = s.on ? sifted([...scope], s) : scope, parts = s.on ? found.slice(0, 300) : n ? n.kids : all.sort((a, b) => b.time - a.time).slice(0, 30);
  if (key && !n && isWith(space)) { const { mine } = await get(`/api/files?${where({ space, path: key })}`).catch(() => ({})); if (mine) { go('docs', 'mine', mine); return null; } }
  if (key && !n) return framed(empty('page', 'It isn’t there any more', '', h('a.btn.ghost', { href: to('docs') }, 'All documents')));
  if (!all.length && !n && !roots().some((r) => r.kids.length)) {
    return h('div.hero', h('div.hero-top', h('div', h('div.eyebrow', 'Documents'), h('h1', 'Write it down'), h('p', 'Recipes, plans, how things are set up: pages with headings, tables, pictures and checklists. Each one is a plain text file in your own files.'),
      h('div.btns', h('button.btn.primary.pill', { onclick: act(() => create('mine', TOP)) }, icon('edit'), 'Write the first page'), h('button.btn.ghost.pill', { onclick: act(async () => (await import('./import.js')).dialog()) }, icon('inbox'), 'Import')))));
  }
  const sheets = (el) => (n || s.on ? el : wholeRows(el)), sift = bar(scope, found, s, (to1) => go('docs', ...(n ? [n.space, ...n.key.split('/')] : []), ...(Object.keys(to1).length ? [to1] : []))), fresh1 = () => create(n && !n.look ? space : 'mine', n && !n.look ? key : nook().key, { text: setProp('', 'tags', s.tags, true) }), cards = parts.length ? sheets(h('div.sheets', parts.map((x) => h('div.card-of', h('a.sheet', { href: link(x) }, h('span.sheet-pic', picture(x)), h('b', x.title), h('small', x.page ? [(!n || s.on) && placeOf(x), when(x.time)].filter(Boolean).join(' · ') : many(count(x), 'page')), x.page && about(x, s)), quick(x.title, (at) => nodeMenu(at, x)))))) : s.on ? empty('search', 'No page is like that', '', h('a.btn.ghost', { href: n ? link(n) : to('docs') }, 'Show all')) : empty('page', 'Nothing in it yet', '', !n?.look && h('button.btn.primary.pill', { onclick: act(() => create(space, key)) }, icon('edit'), 'Write a page'));
  return framed(h('div.head', h('div', h('h1', n ? n.title : 'Documents'), h('p', s.on ? `${many(found.length, 'page')}${found.length > 300 ? '. The first 300:' : ''}` : n ? [many(count(n), 'page'), whose(n) && `from ${whose(n)}`, n.look && 'only to look at', n.people && `shared with ${many(n.people, 'person', 'people')}`].filter(Boolean).join(' · ') : many(all.length, 'page'))), h('div.btns', !n && lost.length > 0 && h('button.btn.ghost', { onclick: () => lostLinks(lost) }, icon('link'), many(lost.reduce((s, x) => s + x.missing.length, 0), 'broken link')), !n && said.length > 0 && h('button.btn.ghost', { onclick: () => openTalk(said) }, icon('talk'), many(said.length, 'comment')), n && quick('this collection', (at) => nodeMenu(at, n)), !n?.look && !(n && above(n)) && h('button.btn.primary', { onclick: (e) => (s.tags.length ? act(fresh1)(e) : n ? act(() => create(space, key))(e) : newMenu(e.currentTarget)) }, icon('plus'), 'New page'))), sift, !s.on && !n && all.length > 0 && h('div.row-head', h('h2', 'Latest')), cards);
}
const placeOf = (n) => [isWith(n.space) ? `From ${n.by}` : n.space === 'shared' && 'Shared', ...up(n.key).split('/').slice(1)].filter(Boolean).join(' › ');

/** Links that lead nowhere, page by page. */
const lostLinks = (items) => dialog('Links that lead nowhere', (close) => [h('p.dialog-text', 'What they point to was deleted, renamed outside of Attic, or never written. Open the page and press the link to change it, or to write what is missing.'),
  h('div.pick-tree', items.map((x) => h('button', { onclick: () => { close(); go('page', x.space, x.path); } }, x.icon ? h('span.emo', x.icon) : icon('page'), h('span', h('b', last(stem(x.path))), h('small', x.missing.map((m) => last(isPage(m) ? stem(m) : m)).join(', '))))))]);

/** What people have said and nobody has called done, the latest first. */
const openTalk = (items) => dialog('Comments that aren’t done', (close) => h('div.pick-tree', items.map((x) => h('button', { onclick: () => { close(); go('page', x.space, x.path, { talk: x.id }); } }, x.icon ? h('span.emo', x.icon) : icon('page'), h('span', h('b', last(stem(x.path))), h('small', `${x.by || 'A guest'}: ${brief(x.text.replace(/\s+/g, ' '), 90)}`), h('small', [when(x.latest), x.replies > 0 && many(x.replies, 'answer')].filter(Boolean).join(' · ')))))));

/** Headings for a link: "Page#wor" finds the ones of a page, "#wor" the ones of this page. */
async function findHeadings(name, part, p) {
  const n = name.trim() && (await find(name.trim(), p.space, up(p.path), p.path))[0];
  if (name.trim() && !n) return [];
  const doc = n ? read((await peeked(p.space, n.path)).text).doc : p.editor.doc(), w = part.toLowerCase().trim();
  return headings(doc).filter((x) => x.text.toLowerCase().includes(w)).map((x) => ({ title: x.text, icon: '', where: n ? n.title : 'On this page', href: `${n ? n.href : ''}#${x.slug}` }));
}
/** Pages for a link: the ones whose title has the words in it, as seen from the folder dir. */
async function find(q, space, dir, not) {
  if (!nodes) await load();
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  return [...nodes.values()].filter((n) => n.page && n.space === space && n.path !== not && words.every((w) => n.title.toLowerCase().includes(w)))
    .sort((a, b) => (words.length ? a.title.toLowerCase().indexOf(words[0]) - b.title.toLowerCase().indexOf(words[0]) : 0) || b.time - a.time).map((n) => ({ title: n.title, icon: n.icon, where: placeOf(n), path: n.path, href: address(dir, n.path) }));
}

// ---- one page

let now = null; // the page that is open: { space, path, rev, page, editor, dirty … }
const draftKey = (p) => `draft_${p.space}/${p.path}`;
const foldKey = (p) => `folded_${p.space}/${p.path}`;
const forget = (p, key = draftKey(p)) => { try { localStorage.removeItem(`attic_${key}`); } catch { /* a private window */ } };
const draft = (p) => { try { return JSON.parse(remember(draftKey(p)) || 'null'); } catch { return null; } };

/** As a PDF or for Word, with the pages below it. */
async function out(p, n) {
  const list = [], walk = (x, depth) => { for (const k of x.kids) { if (k.page) list.push([k, depth]); walk(k, depth + (k.page ? 1 : 0)); } };
  walk(n, 1);
  const { exportPage } = await import('./export.js'), key = (path) => `${p.space}/${path}`, page1 = (path, d, depth) => { const { head } = read(d.text); return { key: key(path), path, title: last(stem(path)), icon: headValue(head, 'icon'), text: d.text, time: d.time, depth }; };
  await exportPage({
    title: last(stem(p.path)), by: me.name, below: list.length, around: (x) => surroundings(p.space, x.path),
    async load(all) { const pages = [page1(p.path, { text: text(p), time: p.time }, 0)]; if (all) for (const [k, depth] of list) pages.push(page1(k.path, await get(`/api/page?${where(k)}`), depth)); return pages; },
    link(x, href, keys) {
      if (href[0] === '#') return `#${x.key}#${href.slice(1)}`;
      if (/^(https?:|mailto:|tel:)/i.test(href)) return href;
      const path = resolve(up(x.path), href), hash = /#(.+)$/.exec(href)?.[1] || '';
      if (!path) return '';
      if (isPage(path) && keys.includes(key(path))) return `#${key(path)}#${hash}`;
      return isPage(path) ? `${location.origin}/${to('page', p.space, path, ...(hash ? [{ at: decoded(hash) }] : []))}` : `${location.origin}/${to('files', p.space, up(path))}`;
    },
  });
}
/** Goes away from the page that is open. What isn't saved yet is saved. */
export function leave(gone) {
  const p = now;
  now = null;
  box = null;
  if (!p) return;
  clearTimeout(p.timer);
  p.live.aside();
  if (!gone && p.dirty) store(p).catch(oops).finally(() => p.live.end()); else p.live.end();
  p.stop();
  const names = foldedNames(p.editor.view.state).join('\n');
  if (names) remember(foldKey(p), names); else forget(p, foldKey(p));
  p.talk.end();
  p.facts.end();
  p.source?.destroy();
  p.editor.destroy();
}
async function flush() { if (now?.dirty || now?.saving) await store(now); }
/** Is everything written down on the server? */
export async function clean() { await flush().catch(() => {}); return !now?.dirty; }
const text = (p) => p.live.text();
/** Shows another text: somebody else has written, or the page was moved. */
function show1(p, t) { p.folded = foldedNames(p.editor.view.state); p.page = read(t); p.editor.replace(p.page.doc); if (p.source) { p.shown = t; p.source.set(t); } p.talk.place(true); p.facts.draw(); }
async function store(p, more = {}) {
  clearTimeout(p.timer);
  p.first = 0;
  if (p.saving) { await p.saving.catch(() => {}); if (!p.dirty) return undefined; }
  p.saving = (async () => {
    p.live.sync();
    p.dirty = false;
    status(p.badge, 'saving');
    try {
      if (await p.live.joined()) await p.live.save(); // with everybody who has the page open
      else {
        const t = text(p), left = p.live.left();
        if (t !== p.saved) {
          p.tried = { text: t, n: left };
          const res = await put('/api/page', { space: p.space, path: p.path, text: t, base: p.rev, ...more });
          p.tried = null; p.headNew = false;
          Object.assign(p, { rev: res.rev, saved: t, time: res.time });
          p.live.alone(left);
        }
      }
      p.tries = 0;
      forget(p);
      if (!p.dirty) { status(p.badge, 'saved'); p.live.open(); }
      if (!p.source && !p.editor.view.isDestroyed) p.talk.settle();
    } catch (e) {
      if (e.status) p.tried = null;
      if (e.status === 404) gone(p, '');
      if (e.code === 'looks') gone(p, '', true);
      if (p.gone) return;
      p.dirty = true;
      remember(draftKey(p), JSON.stringify({ text: text(p), base: p.rev, at: Date.now() }));
      if (e.code === 'changed') { status(p.badge, 'quarrel'); quarrel(p, e.params); return; }
      status(p.badge, 'waiting');
      if (!(e instanceof Trouble) || !(e.code === 'offline' || e.status >= 500)) throw e;
      if (p === now) p.timer = setTimeout(() => store(p).catch(oops), Math.min(60000, 2000 * 2 ** (p.tries = (p.tries || 0) + 1)));
    }
  })();
  try { await p.saving; } finally { p.saving = null; }
  return undefined;
}
/** Somebody else wrote on the same page at the same time. Whatever is chosen, nothing gets lost. */
function quarrel(p, { by, me: self, time }) {
  if (p.note.firstChild) return;
  const mine = act(async () => { const other = await get(`/api/page?${where(p)}`); p.rev = other.rev; p.note.replaceChildren(); await store(p, { keep: true }); toast('Saved. The other version is in the history.'); });
  const theirs = act(async () => {
    const t = text(p);
    await post('/api/pages', { space: p.space, dir: up(p.path), title: `${stem(last(p.path))} (my version)`, text: t });
    forget(p); p.dirty = false; nodes = null; leave(true); await show();
    toast('What you wrote is a page of its own now.');
  });
  p.note.replaceChildren(h('div.notice', icon('users'), h('div', h('b', self ? 'You changed this page on another device' : `${by || 'Somebody'} has changed this page`), h('small', `${when(time)}, while you were writing here.`)), h('button.btn.primary.small', { onclick: mine }, 'Keep mine'), h('button.btn.ghost.small', { onclick: theirs }, 'Take the other one')));
}

const EMOJI = '📄 📝 📌 ⭐ ✅ 💡 🔥 ❤️ 🏠 🔧 🛠️ 🔑 🔒 🖥️ 📱 ⚡ 🌐 📦 📷 🎬 🎵 📚 🎮 🎨 ✈️ 🚗 🗺️ 🏖️ ⛰️ 🏕️ 🍞 🍕 🥗 🍰 ☕ 🍷 🛒 💰 📈 📅 ⏰ 🎁 🎄 🎂 🐈 🐕 🌱 🌻 👶 👨‍👩‍👧 🩺 💊 🏃 ⚽ 🧹 🧺 🎓 💼 ⚙️ 🚀'.split(' ');
function chooseIcon(at, p) {
  const input = h('input', { placeholder: 'Or any other', 'aria-label': 'Emoji', maxlength: '12', autocomplete: 'off' }), el = h('div.menu.emojis', { popover: 'auto' }, h('div', EMOJI.map((e) => h('button', { onclick: () => set(e) }, e))), h('form', { onsubmit: (e) => { e.preventDefault(); set(input.value.trim()); } }, input, h('button.btn.ghost.small', { type: 'button', onclick: () => set('') }, 'None')));
  const set = (v) => { el.hidePopover(); setHead(p, 'icon', v); const n = nodes?.get(`${p.space}/${stem(p.path)}`); if (n) { n.icon = v; drawTree(); } p.dirty = true; store(p).catch(oops); drawIcon(at, v); };
  el.addEventListener('toggle', (e) => { if (e.newState === 'closed') el.remove(); });
  document.body.append(el);
  el.showPopover();
  const r = at.getBoundingClientRect();
  el.style.left = `${Math.max(8, Math.min(r.left, innerWidth - el.offsetWidth - 8))}px`; el.style.top = `${Math.min(r.bottom + 4, innerHeight - el.offsetHeight - 8)}px`;
}
/** Changes one of the settings at the beginning of the file. */
function setHead(p, key, v) { if (p.source) { const t = p.source.text(), { head } = read(t); p.source.set(headSet(head, key, v) + t.slice(head.length)); } else { p.page.head = headSet(p.page.head, key, v); p.headNew = true; } }
/** Another head for a page that isn't shown as text just now. */
function reshape(p, f) {
  p.page.head = f(p.page.head);
  p.headNew = true;
  if (!p.page.head) p.page.before = p.page.before.replace(/^\n+/, '');
  known(p);
  p.touched();
}
/** Its tags and the like are shown in the list too. */
function known(p) {
  const n = nodes?.get(`${p.space}/${stem(p.path)}`), all = props(p.page.head).filter((x) => x.key !== 'icon' && !x.fixed);
  if (n) Object.assign(n, { tags: all.find((x) => isTags(x.key))?.values, props: Object.fromEntries(all.filter((x) => !isTags(x.key)).map((x) => [x.key, x.list ? x.values : x.values[0]])) });
}
const drawIcon = (b, v) => { b.replaceChildren(v || icon('page')); b.classList.toggle('none', !v); };

/** What the editor needs to know about where the page is. */
export const surroundings = (space, path, file) => ({
  picture(src) {
    if (/^data:image\/(png|jpeg|gif|webp);/i.test(src)) return src;
    const p = resolve(up(path), src);
    if (!p) return '';
    const i = { space, path: p, name: last(p), time: 0, size: 0 };
    return file ? file(src, i) : /\.(gif|svg)$/i.test(p) || !hasPicture(i) ? rawUrl(i) : `${thumbUrl(i, true).replace(/&v=[^&]*/, '')}`;
  },
});
/** Is that a page of the documents that isn't there? */
const lostPage = (space, p) => !!p && isPage(p) && p.startsWith(`${TOP}/`) && !!nodes && !nodes.get(`${space}/${stem(p)}`)?.page;
async function write2(space, p) {
  const { path } = await post('/api/pages', { space, dir: up(p), title: last(stem(p)), text: '' });
  nodes = null;
  fresh = path;
  go('page', space, path);
}
function goTo(p, name) { const x = meant(headings(p.editor.doc()), name); if (!x) { toast('That heading isn’t there any more.', { bad: true }); return; } if (p.source) p.source.goTo(rowOf(p, x.pos)); else p.editor.show(x.pos); }
async function follow(p, href, e) {
  const { space } = p, x = resolve(up(p.path), href), hash = /#(.+)$/.exec(href)?.[1];
  if (href.startsWith('#')) { goTo(p, href.slice(1)); return; }
  if (lostPage(space, x)) { if (await sure(`There is no page “${brief(last(stem(x)))}”`, 'It was deleted, or never written. Write it now?', 'Write it')) await write2(space, x); return; }
  if (x && isPage(x)) { const url = to('page', space, x, ...(hash ? [{ at: decoded(hash) }] : [])); if (e?.metaKey || e?.ctrlKey) window.open(url, '_blank'); else location.hash = url; return; }
  if (x) { const { items } = await get(`/api/files?${where({ space, path: up(x) })}`), i = items.find((f) => f.path === x); if (!i) throw new Trouble('gone'); await openFile(i); return; }
  if (/^(https?:|mailto:|tel:)/i.test(href)) window.open(href, '_blank', 'noopener,noreferrer'); else toast('That link leads nowhere here.', { bad: true });
}
const decoded = (s) => { try { return decodeURIComponent(s); } catch { return s; } };
const peeks = new Map(); // what pages looked like a moment ago
async function peeked(space, path) {
  const key = `${space}/${path}`, was = peeks.get(key);
  if (was && Date.now() - was.at < 30000) return was.page;
  const page = await get(`/api/page?${where({ space, path })}`);
  if (peeks.size > 20) peeks.clear();
  peeks.set(key, { page, at: Date.now() });
  return page;
}
/** A look at the page a link leads to: how it begins, or the part under the heading that is meant. */
async function peek(p, href) {
  const { space } = p, x = resolve(up(p.path), href), hash = /#(.+)$/.exec(href)?.[1];
  if (!x || !isPage(x)) return null;
  if (lostPage(space, x)) return { el: h('div.peek', h('p', 'There is no such page.'), h('button.btn.ghost.small', { onclick: act(() => write2(space, x)) }, icon('plus'), 'Write it')) };
  const { doc, head } = read((await peeked(space, x)).text), start = hash ? meant(headings(doc), hash) : null, kids = [];
  let from = 0, size1 = 0;
  if (start) doc.forEach((_, pos, i) => { if (pos === start.pos) from = i; });
  for (let i = from; i < doc.childCount && size1 < 700 && kids.length < 12; i++) { kids.push(doc.child(i)); size1 += doc.child(i).nodeSize; }
  const shown = edit({ doc: doc.type.create(null, kids), write: false, ...surroundings(space, x), follow: () => {} }), pic = headValue(head, 'icon');
  return { el: h('div.peek', { onclick: () => follow(p, href).catch(oops) }, h('div.peek-head', pic ? h('span.emo', pic) : icon('page'), h('b', last(stem(x)))), doc.textContent.trim() || doc.childCount > 1 ? shown.el : h('p', 'Nothing on it yet')), end: () => shown.destroy() };
}
/** The address of a page here, out of the browser: as a link from this page. */
function own(p, address1) {
  const start = `${location.origin}/#/page/`;
  if (!address1.startsWith(start)) return null;
  const [way, params] = address1.slice(start.length).split('?'), [space, ...rest] = way.split('/').map(decoded), x = rest.join('/'), at = new URLSearchParams(params).get('at');
  if (space !== p.space || !isPage(x)) return null;
  return { title: (x === p.path && at && meant(headings(p.editor.doc()), at)?.text) || last(stem(x)), href: x === p.path && at ? `#${at}` : address(up(p.path), x) + (at ? `#${encodeURIComponent(at)}` : '') };
}
const whole = (p, href) => { const x = resolve(up(p.path), href), hash = /#(.+)$/.exec(href)?.[1], here1 = href[0] === '#' ? p.path : x; return here1 && isPage(here1) ? `${location.origin}/${to('page', p.space, here1, ...(hash ? [{ at: decoded(hash) }] : []))}` : ''; };

/** Shows the box with this number, counted from 0, and lets it shine for a moment. */
function toBox(p, n) {
  const { view } = p.editor;
  let at = -1;
  view.state.doc.descendants((x, pos) => { if (at < 0 && typeof x.attrs.done === 'boolean' && n-- === 0) at = pos; return at < 0; });
  if (at < 0) return;
  reveal(view, at);
  const el = view.nodeDOM(at);
  el?.scrollIntoView?.({ block: 'center' });
  el?.animate?.([{ backgroundColor: 'rgba(250, 204, 21, .45)' }, { backgroundColor: 'rgba(250, 204, 21, .45)', offset: 0.5 }, { backgroundColor: 'transparent' }], 2200);
}

export async function page([space, ...rest], { at, talk: said, todo } = {}) {
  if (now) await flush();
  leave();
  const path = rest.join('/'), key = stem(path), title = last(key);
  here = `${space}/${key}`;
  const [d] = await Promise.all([get(`/api/page?${where({ space, path })}`), nodes ? null : load()]);
  if (d.mine !== undefined) { history.replaceState(null, '', to('page', 'mine', d.mine, ...(at ? [{ at }] : said ? [{ talk: said }] : []))); return page(['mine', ...d.mine.split('/')], { at, talk: said, todo }); } // somebody has sent them a link to what is theirs
  post('/api/opened', { space, path }).catch(() => {});
  for (let k = up(key); k && k !== TOP; k = up(k)) { opened.add(`${space}/${k}`); fold1(`${space}/${k}`, true); }
  if (space === 'shared' && up(key) === TOP) fold1(`${space}/${TOP}`, true);
  const old = !d.look && draft({ space, path }), mine = old && old.text !== d.text ? old.text : null;
  const p = { space, path, look: !!d.look, rev: mine ? old.base : d.rev, saved: d.text, time: d.time, page: read(mine ?? d.text), badge: h('span.badge.ok'), note: h('div'), here: company(async (x) => { if (p.source) await asText(p); meet(p, x); }), dirty: false, folded: (remember(foldKey({ space, path })) || '').split('\n') };
  if (old && !mine) forget(p);
  now = p;
  const toc = h('nav.toc', { 'aria-label': 'On this page' }), outline = (doc) => { listBtn.hidden = !contents(toc, p.editor, doc); };
  // the same list as a small window, where there is no room for it beside the page
  const listBtn = h('button.icon-btn.contents-btn.only-wide', { 'aria-label': 'On this page', title: 'On this page', hidden: true, onclick: () => listed(listBtn) }, icon('list'));
  const listed = (at) => { const el = h('div.menu.contents', { popover: 'auto' }, [...toc.querySelectorAll('button')].map((b) => h('button', { style: { '--in': b.style.getPropertyValue('--in') }, onclick: () => { el.hidePopover(); b.click(); } }, b.textContent))); popup(at, el); };
  let soon = 0;
  p.touched = (soon1) => {
    if (p.quiet || p.gone) return; // put together with what others did, or nowhere to write it to
    p.dirty = true;
    p.first ||= Date.now(); // who goes on writing is saved now and then too
    clearTimeout(p.timer);
    if (!p.note.firstChild) { p.timer = setTimeout(() => store(p).catch(oops), soon1 ? 0 : Math.max(0, Math.min(1000, p.first + 10000 - Date.now()))); if (p.badge.textContent === 'Saved') status(p.badge, 'saving'); } else remember(draftKey(p), JSON.stringify({ text: text(p), base: p.rev, at: Date.now() }));
    p.live.push();
    p.redraw();
  };
  p.redraw = () => { clearTimeout(soon); soon = setTimeout(() => { if (p === now) { p.live.sync(); outline(p.editor.doc()); p.recount(); } }, 300); };
  p.upload = async (file) => { const beside = last(stem(p.path)), f = [up(p.path), beside, last(await upload(file, { space, path: up(p.path), folder: beside }))].filter(Boolean).join('/'); return { href: address(up(p.path), f), name: file.name, image: hasPicture({ name: file.name }) && !/\.pdf$/i.test(file.name) }; };
  const linkTo = (name1) => `${location.origin}/${to('page', space, p.path, { at: name1 })}`;
  const template = up(path) === TEMPLATES, say = (view, range) => p.talk.press(view, range);
  p.around = { ...surroundings(space, path), ...(template && { fields: fieldsIn }), follow: (href, e) => follow(p, href, e).catch(oops), dead: (href) => lostPage(space, resolve(up(p.path), href)), peek: (href) => peek(p, href).catch(() => null) };
  p.editor = edit({
    doc: p.page.doc, write: !p.look, marks: p.look ? [finder(), folds(() => p.folded), passages(() => {}), others()] : [], ...p.around, changed: (_, other) => (other ? p.redraw() : p.touched()), moved: () => p.live?.push(), upload: p.upload, own: (href) => own(p, href), whole: (href) => whole(p, href), reveal,
    tools: [finder(), folds(() => p.folded), blockKeys(), handles({ linkTo, say }), tables(), passages((id) => p.talk.look(id)), others()], tabs: fromTabs, table: tableMenu, block: (view, b) => blockMenu(view, b, blockOf(view.state), { linkTo, say }), say, spoken,
    find: (q) => (q.includes('#') && !/[/:]/.test(q) ? findHeadings(q.slice(0, q.indexOf('#')), q.slice(q.indexOf('#') + 1), p) : find(q, space, up(p.path), p.path)),
    async below(name) {
      const title1 = name || await ask('New page', { label: 'Title', yes: 'Create' });
      if (!title1) return null;
      const { path: at } = await post('/api/pages', { space, dir: stem(p.path), title: title1, text: '' });
      flip(here, true); await load(); drawTree(); p.editor.look();
      return { title: last(stem(at)), href: address(up(p.path), at) };
    },
  });
  p.live = live(p, {
    look: p.look,
    people: p.here.set, sent() { if (!p.headNew) forget(p); }, heard: () => p.redraw(), talk: () => p.talk.load().catch(() => {}), moved: (to1, space1) => (space1 && space1 !== p.space ? go('page', space1, to1) : p.relocate(to1).catch(() => {})), gone: (by) => gone(p, by),
    saved() { if (!p.live.mine() && !p.headNew && !p.saving) { p.dirty = false; clearTimeout(p.timer); forget(p); status(p.badge, 'saved'); } },
    head() { known(p); if (p === now) { p.facts.look(); drawIcon(pic, headValue(p.page.head, 'icon')); drawTree(); } },
  });
  const name = h('textarea.doc-title', { rows: 1, 'aria-label': 'Title', maxlength: '200', spellcheck: 'false', placeholder: 'Untitled', readOnly: !!(d.look || d.root), title: d.root ? `${d.by} gives it its title` : '' }, title), grow = () => { name.style.height = 'auto'; name.style.height = `${name.scrollHeight}px`; };
  const retitle = act(async () => {
    const t = name.value.replace(/\s+/g, ' ').trim();
    if (!t || t === last(stem(p.path))) { name.value = last(stem(p.path)); return; }
    await flush();
    let res;
    try { res = await post('/api/pages/move', { space, path: p.path, title: t }); } catch (e) { if (e.code === 'exists') { name.focus(); throw new Error('There is a page with that title here already.'); } throw e; }
    if (now !== p) { nodes = null; return; }
    if (!await p.live.joined()) { // else it is told like any other change
      if (res.text !== p.saved) show1(p, res.text); // its own links have changed
      Object.assign(p, { rev: res.rev, saved: res.text });
    }
    await p.relocate(res.path);
  });
  /** It has another title now, or is in another place. */
  p.relocate = async (to1) => {
    if (to1 !== p.path) forget(p);
    p.path = to1;
    if (now !== p) { nodes = null; return; }
    const t = last(stem(to1));
    here = `${space}/${stem(to1)}`;
    history.replaceState(null, '', to('page', space, to1));
    document.title = `${t} · Attic`;
    if (document.activeElement !== name) { name.value = t; grow(); }
    await load();
    if (now === p) { drawTree(); p.editor.look(); crumbs.replaceChildren(...trail()); }
  };
  name.addEventListener('input', grow);
  name.addEventListener('keydown', (e) => { if (e.key === 'Enter' || (e.key === 'ArrowDown' && name.selectionStart === name.value.length)) { e.preventDefault(); (p.source?.view || p.editor).focus(); } });
  name.addEventListener('blur', retitle);
  const pic = h('button.doc-icon', { 'aria-label': 'Picture of the page', disabled: p.look, onclick: () => chooseIcon(pic, p) });
  drawIcon(pic, headValue(p.page.head, 'icon'));
  const node = () => nodes?.get(`${space}/${stem(p.path)}`) || { id: here, space, key: stem(p.path), path: p.path, page: true, title: last(stem(p.path)), kids: [] };
  const trail = () => { const parts = up(p.path).split('/').filter(Boolean), docs = parts[0] === TOP; return [h('a', { href: docs ? to('docs') : isWith(space) ? to('files', 'shared') : to('files', space) }, docs ? 'Documents' : spaceName(space)), ...parts.slice(docs ? 1 : 0).flatMap((x, i) => { const k = parts.slice(0, i + (docs ? 2 : 1)).join('/'), n = nodes?.get(`${space}/${k}`); return [icon('chev'), h('a', { href: docs ? (n ? link(n) : to('docs', space, k)) : to('files', space, k) }, x)]; })]; };
  const tip = template && h('div.notice.template', icon('copy'), h('div', h('b', 'This is a template'), h('small', 'What stands in {{ }} is filled in, or asked for, when a page is made from it.')), h('div.btns', h('button.btn.ghost.small', { onclick: ({ currentTarget: b }) => menu(b, [...Object.entries(KNOWN).map(([k, text1]) => ['plus', `${text1}  {{${k}}}`, () => fieldIn(p, k)]), null, ['edit', 'Ask for something', async () => { const q = await ask('Ask for something', { label: 'What should be asked for?', yes: 'Put it in' }); if (q) fieldIn(p, q.replace(/[{}]/g, '')); }]]) }, 'Fields'), h('button.btn.primary.small', { onclick: act(async () => { await flush(); await fromThis(node(), { space, key: up(up(p.path)) }); }) }, 'Use it')));
  const crumbs = h('div.crumbs', trail()), side = h('aside.past', { hidden: true }), said1 = h('i'), talkBtn = h('button.icon-btn.talk-btn.none', { 'aria-label': 'Comments', title: 'Comments', onclick: () => p.talk.toggle() }, icon('talk'), said1);
  p.talk = talk({
    view: () => p.editor.view, side, reveal, may: (c) => c.me || c.guest || space === 'mine' || me.role === 'owner', count: (n) => { said1.textContent = n || ''; talkBtn.classList.toggle('none', !n); },
    list: () => get(`/api/comments?${where(p)}`), add: (c) => post('/api/comments', { space, path: p.path, ...c }), change: (id, c) => put(`/api/comments/${id}`, c), drop: (id) => del(`/api/comments/${id}`), places: (items) => put('/api/comments/places', { space, path: p.path, items }),
  });
  if (!p.look && (d.comments || said)) p.talk.load().then(() => { if (said && p === now) p.talk.look(Number(said)); }).catch(oops);
  p.facts = (p.look ? plain : facts)({ head: () => p.page.head, change: (f) => reshape(p, f), known: () => catalog([...(nodes?.values() || [])].filter((x) => x.page && x.id !== here)) });
  const article = h('article.folio', { class: remember('wide') ? 'wide' : '' }, h('div.doc-head', pic, name), p.facts.el, tip, p.editor.el, h('div.doc-rest', { onclick: () => !p.look && p.editor.focus(true, true) }), d.from.length > 0 && h('div.from', h('b', 'Linked from'), d.from.map((x) => h('a', { href: to('page', x.space, x.path) }, icon('page'), last(stem(x.path))))));
  // on a phone the menu has to be short enough to be seen at once
  const copies = () => [['copy', touch && !template ? 'Beside this page' : 'Duplicate', () => duplicate(node())], !template && ['copy', touch ? 'As a template' : 'Save as template', () => asTemplate(p)]];
  const forText = () => [!p.source && headings(p.editor.doc()).length > 1 && ['fold', anyFolded(p.editor.view.state) ? 'Unfold everything' : 'Fold everything', () => flipAll(p.editor.view)], ['code', p.source ? 'Back to the page' : 'Edit as Markdown', () => asText(p)], ['text', 'How much is written', () => countDialog(p.editor.doc(), p.source ? null : p.editor.view.state.selection)]];
  const far = isWith(space), free = mayMove(d), copyMine = ['copy', 'Copy to my documents', () => duplicate({ ...node(), look: d.look, root: d.root })];
  // whether the lines could be longer than they are: the sheet may be wide already because of a table
  const roomy = () => { const px = (e, k, q) => parseFloat(getComputedStyle(e, q)[k]) || 0; return article.classList.contains('wide') || p.cols.offsetWidth - (toc.offsetWidth && toc.offsetWidth + 32) - 2 * px(article, 'paddingLeft') > px(article, 'width', '::before') + 40; };
  const more = ({ currentTarget: at }) => menu(at, [
    ...(toc.firstChild && !toc.offsetWidth && !listBtn.offsetWidth ? [['list', 'On this page', () => listed(at)]] : []),
    ['star', d.star ? 'No longer a favorite' : 'Favorite', async () => { await post('/api/favorites', { space, path: p.path, on: !d.star }); d.star = !d.star; }], ...(p.look ? [] : [['history', 'History', () => past(p, side)], ['talk', 'Comments', () => p.talk.toggle()]]), !p.look && !p.source && ['tag', 'Tags and properties', () => p.facts.tag()], null,
    !p.look && ['plus', 'New page below', () => create(space, stem(p.path))], free && ['move', 'Move', () => moveTo(node())], ...(!free ? [copyMine] : touch && !template ? [['copy', 'Duplicate', () => menu(at, copies())]] : copies()), null,
    p.look ? ['search', 'Find', () => search()] : ['search', 'Find and replace', () => search(true)], ...(p.look ? [['text', 'How much is written', () => countDialog(p.editor.doc(), p.editor.view.state.selection)]] : touch ? [['text', 'More for the text', () => menu(at, forText())]] : forText()), !inApp && !touch && ['expand', 'Only the text on the screen', () => quiet(true)],
    ['print', 'Save as PDF or Word, print', async () => { await flush(); await out(p, node()); }], ['down', 'Download', async () => { await flush(); take(node()); }], roomy() && ['wide', article.classList.contains('wide') ? 'Text as wide as is easy to read' : 'Text over the full width', () => { remember('wide', article.classList.toggle('wide') ? '1' : ''); grow(); }], ['folder', 'Show in Files', () => inFiles(space, up(p.path))], (free || d.root) && null,
    free && ['trash', 'Move to trash', () => trash(node()), true], d.root && ['out', 'Leave', () => goAway({ ...node(), by: d.by }), true]]);
  const search = (more1) => { const view = p.source?.view || p.editor.view; findIn(view, { more: more1, show: p.source ? undefined : (pos) => reveal(view, pos) }); };
  p.keys = (e) => {
    if (e.defaultPrevented || !(e.ctrlKey || e.metaKey) || document.querySelector('dialog[open]')) return;
    const k = e.key.toLowerCase();
    if (k === 'f' && e.shiftKey && !e.altKey) { e.preventDefault(); quiet(); }
    else if (k === 'f' || (e.altKey && e.code === 'KeyF')) { if (e.shiftKey || (!e.altKey && finding(p.source?.view || p.editor.view))) return; e.preventDefault(); search(e.altKey && !p.look); }
    else if (p.look) return;
    else if (k === 'h' && e.ctrlKey && !e.metaKey && !e.shiftKey && !e.altKey) { e.preventDefault(); search(true); }
    else if (k === '/') { e.preventDefault(); asText(p).catch(oops); }
  };
  p.stop = watch(p);
  counting(p);
  if (p.look) { p.badge.replaceChildren(icon('eye'), `From ${d.by}, to look at`); p.badge.className = 'badge from-whom'; } else status(p.badge, 'saved');
  if (mine) { p.dirty = true; status(p.badge, 'waiting'); store(p).catch(oops); } else p.live.open();
  outline(p.page.doc);
  setTimeout(() => { grow(); if (at) goTo(p, at); if (todo) toBox(p, Number(todo)); if (fresh === path) { fresh = ''; if (/^Untitled( \(\d+\))?$/.test(title)) { name.focus(); name.select(); } else p.editor.focus(true); } });
  const seen = (d.by && !p.look) || d.people ? h('button.icon-btn.seen', { 'aria-label': 'Who sees this page', title: d.by ? `From ${d.by}` : `Shared with ${names(d.people)}`, onclick: act(async () => { if (d.by) toast(`${d.by} shares this page with you. You can change it.`); else { await flush(); await share(node(), true); } }) }, icon('users')) : null;
  return framed(h('div.doc-bar', crumbs, h('div.btns', p.here.el, p.badge, seen, listBtn, !p.look && talkBtn, !p.look && h('button.btn.ghost.small.only-wide', { title: 'Write it as Markdown, and back (Ctrl /)', onclick: act(() => asText(p)) }, icon('code'), 'Markdown'), !p.look && h('button.btn.ghost.small.only-wide', { onclick: act(() => past(p, side)) }, icon('history'), 'History'), !far && h('button.btn.primary.small.give', { 'aria-label': 'Share', onclick: act(async () => { await flush(); await share(node()); }) }, icon('link'), h('span', 'Share')), h('button.icon-btn', { 'aria-label': 'More', onclick: more }, icon('more')))), p.note,
    p.cols = h('div.doc-cols', article, toc, side), p.count);
}
/** Somebody has thrown the page away that is open here, or shares it no longer (or only to look at). Nothing that is written on it can be saved there any more. */
function gone(p, by, looks) {
  if (p.gone || (p.going && Date.now() - p.going < 20000)) return;
  const t = text(p), own1 = by === me.name;
  p.gone = true; p.dirty = false;
  clearTimeout(p.timer);
  if (by) forget(p); else remember(draftKey(p), JSON.stringify({ text: t, base: p.rev, at: Date.now() }));
  if (p !== now) return;
  nodes = null;
  const far = isWith(p.space), at = far ? { space: 'mine', dir: TOP } : { space: p.space, dir: up(p.path) };
  p.badge.replaceChildren(icon(looks ? 'eye' : 'trash'), looks ? 'Only to look at' : 'Not here any more'); p.badge.className = 'badge warn';
  p.note.replaceChildren(h('div.notice', icon(looks ? 'eye' : far ? 'users' : 'trash'), h('div', h('b', looks ? 'You can only look at this page now' : by ? `${own1 ? 'You have' : `${by} has`} taken this page away${own1 ? ' on another device' : ''}` : far ? 'This page isn’t shared with you any more' : 'This page isn’t there any more'), h('small', looks ? 'What you have written last isn’t in it. You can keep it as a page of your own.' : `${by ? 'It is in the trash, or in a place of its own.' : far ? 'Or it was deleted or moved.' : 'Something other than Attic has deleted or moved it.'} What you see here is how it was.`)),
    h('button.btn.primary.small', { onclick: act(async () => { const { path } = await post('/api/pages', { ...at, title: last(stem(p.path)), text: p.source ? text(p) : t }); forget(p); if (path !== p.path || far) { go('page', at.space, path); return; } leave(true); await show(); toast('It is a page again.'); }) }, far ? 'Keep it as a page of mine' : 'Keep it as a new page'), h('button.btn.ghost.small', { onclick: () => go('docs') }, 'All documents')));
  p.note.scrollIntoView({ block: 'center', behavior: 'smooth' });
}
/** Puts a field of a template where the cursor is. */
function fieldIn(p, k) { const t = `{{${k}}}`, { view } = p.source || p.editor; view.dispatch(view.state.tr.insertText(t).scrollIntoView()); view.focus(); }
/** The small line at the bottom that says how much is written, or how much of it is selected. */
function counting(p) {
  p.count = h('button.count', { type: 'button', title: 'How much is written', onclick: () => countDialog(p.editor.doc(), p.source ? null : p.editor.view.state.selection) });
  let all = null, part = '', soon = 0;
  p.recount = () => { all = counted(p.editor.doc()); part = ''; draw(); };
  const draw = () => {
    if (p !== now || p.editor.view.isDestroyed) return;
    const s = p.editor.view.state.selection, some = !p.source && !s.empty && !s.node && s.$from.parent.inlineContent, key = some ? `${s.from}-${s.to}` : 'all';
    if (part === key) return;
    part = key;
    p.count.textContent = some ? brief1(counted(p.editor.doc(), s.from, s.to), all) : brief1(all);
  };
  p.selected = () => { clearTimeout(soon); soon = setTimeout(draw, 150); };
  document.addEventListener('selectionchange', p.selected);
  const { stop } = p;
  p.stop = () => { stop(); clearTimeout(soon); document.removeEventListener('selectionchange', p.selected); quiet(false); };
  all = counted(p.editor.doc());
  p.count.textContent = brief1(all);
}
/** Only the text on the screen, and nothing around it. */
function quiet(on = !document.documentElement.classList.contains('quiet')) {
  const root = document.documentElement;
  if (on === root.classList.contains('quiet')) return;
  root.classList.toggle('quiet', on);
  document.querySelector('.quiet-end')?.remove();
  removeEventListener('keydown', escape1);
  if (!on) return;
  const b = h('button.btn.ghost.small.quiet-end', { onclick: () => quiet(false) }, icon('x'), 'Show everything again');
  document.body.append(b);
  addEventListener('keydown', escape1);
  const at = now?.editor.view;
  if (at && !now.source) { at.focus(); const y = at.coordsAtPos(at.state.selection.head).top; if (y < 60 || y > innerHeight - 60) at.dispatch(at.state.tr.scrollIntoView()); }
}
const escape1 = (e) => { if (e.key === 'Escape' && !document.querySelector('dialog[open], .menu, .pop, .find')) { e.preventDefault(); quiet(false); } };
/** Saves when somebody goes away, and looks for changes when they come back. */
function watch(p) {
  let away = 0;
  const hide = () => {
    clearTimeout(away);
    if (document.visibilityState === 'hidden') { if (p.dirty) store(p).catch(() => {}); away = setTimeout(() => p.live.pause(), 60000); } else { p.live.wake(); fresh1(); }
  };
  const fresh1 = async () => {
    if (p === now && !p.look) p.talk.load().catch(() => {});
    if (await p.live.joined()) return; // then it is told
    if (p.dirty || p.saving || p !== now) return;
    const d = await get(`/api/page?${where(p)}`).catch(() => null);
    if (!d || d.rev === p.rev || p.dirty || p.saving || p !== now) return;
    Object.assign(p, { rev: d.rev, saved: d.text });
    show1(p, d.text);
  };
  const online = () => { p.live.wake(); if (p.dirty) store(p).catch(() => {}); }, before = (e) => { if (p.dirty && p === now) e.preventDefault(); };
  const often = p.look && setInterval(() => { if (document.visibilityState === 'visible') fresh1(); }, 15000); // who only looks isn't told
  document.addEventListener('visibilitychange', hide); addEventListener('online', online); addEventListener('beforeunload', before); addEventListener('keydown', p.keys);
  return () => { clearTimeout(away); clearInterval(often); document.removeEventListener('visibilitychange', hide); removeEventListener('online', online); removeEventListener('beforeunload', before); removeEventListener('keydown', p.keys); };
}
/** The line of the file a block of the page begins in. */
function rowOf(p, pos) { const rows = []; write(p.editor.doc(), p.page, rows); return rows[p.editor.doc().resolve(pos).index(0)] ?? rows.at(-1) ?? 0; }
/** Changes between the page and the text it is in the file. The cursor stays where it is, and so does what "Undo" knows. */
async function asText(p) {
  const { view } = p.editor, { source } = p.source ? {} : await import('./source.js');
  if (p !== now) return;
  closeFind(p.source?.view || view);
  if (!p.source) {
    const { $head } = view.state.selection, pos = $head.depth ? $head.before(1) : $head.pos, el = view.nodeDOM(pos), top = el instanceof Element ? el.getBoundingClientRect().top : undefined, row = rowOf(p, pos);
    p.shown = text(p);
    const made = source({ text: p.shown, changed: p.touched, upload: p.upload, page: (doc) => edit({ doc, write: false, ...p.around }), done: () => asText(p).catch(oops), more: [finder()] });
    p.source = made;
    p.cols.classList.add('as-text');
    p.cols.querySelector('.doc-head').after(made.el);
    made.goTo(row, top > 60 && top < innerHeight - 100 ? top : undefined);
    return;
  }
  const row = p.source.row(), rows = [], names = foldedNames(view.state);
  p.live.sync(); // the page has it already, up to the last letters
  p.source.destroy();
  p.source = null;
  p.cols.classList.remove('as-text');
  refold(view, names);
  p.talk.place(true);
  p.facts.draw();
  write(p.editor.doc(), p.page, rows);
  const i = Math.max(0, rows.findLastIndex((r) => r <= row)), at = view.state.doc.resolve(0).posAtIndex(Math.min(i, view.state.doc.childCount - 1));
  reveal(view, at);
  p.editor.at(at);
}

// ---- history

async function past(p, side) {
  if (p.talk.listed()) p.talk.hide(); else if (!side.hidden) { side.hidden = true; side.replaceChildren(); return; }
  await flush();
  side.hidden = false;
  side.replaceChildren(spinner());
  const { items } = await get(`/api/versions?${where(p)}`), texts = new Map(), all = [{ now: true, time: p.time }, ...items];
  const load1 = async (v) => { if (v.now) return p.saved; if (!texts.has(v.id)) { const r = await fetch(rawUrl({ version: v.id }, 'text=1')); if (!r.ok) throw new Trouble('gone'); texts.set(v.id, await r.text()); } return texts.get(v.id); };
  const look = async (v, i) => {
    const t = await load1(v), before = all[i + 1] ? await load1(all[i + 1]) : '';
    const body = h('div.past-body'), seg = h('div.seg', [['changes', 'What changed'], ['page', 'The whole page']].map(([k, n]) => h('button', { onclick: () => draw(k) }, n)));
    let shown = null;
    const draw = (k) => { [...seg.children].forEach((b, j) => b.classList.toggle('on', (j === 0) === (k === 'changes'))); shown?.destroy(); shown = null; if (k === 'changes') body.replaceChildren(h('div.diff', difference(before, t))); else { shown = edit({ doc: read(t).doc, write: false, ...surroundings(p.space, p.path), follow: () => {} }); body.replaceChildren(shown.el); } };
    draw(all[i + 1] ? 'changes' : 'page');
    const back = await dialog(v.now ? 'As it is now' : exact(v.time), (close) => [h('div.btns', seg), body, h('div.modal-actions', h('button.btn.ghost', { onclick: () => close() }, 'Close'), !v.now && h('button.btn.primary', { onclick: () => close(true) }, icon('back'), 'Bring it back'))], { wide: true });
    shown?.destroy();
    if (!back) return;
    await post(`/api/versions/${v.id}/restore`, {});
    toast('It’s back. How it was before is in the history.');
    leave(true); await show();
  };
  const by = (v) => (v.now ? me.name : v.by);
  side.replaceChildren(h('div.past-head', h('b', 'History'), h('button.icon-btn', { 'aria-label': 'Close', onclick: () => { side.hidden = true; } }, icon('x'))), ...(items.length ? all.map((v, i) => h('button.past-row', { onclick: act(() => look(v, i)) }, h('b', v.now ? 'Now' : when(v.time)), h('small', [v.now ? when(v.time) : exact(v.time), !v.now && by(v)].filter(Boolean).join(' · ')))) : [h('p.dialog-text', 'Nothing yet. A version is kept each time somebody begins to write.')]));
}

// Folders: showing them, choosing things in them, and everything one can do with a file.
import { h, icon, add, get, post, size, when, exact, many, toast, act, dialog, ask, menu, quick, empty, spinner, tile, where, oops, brief, touch, rawUrl, save, remember, titled } from './lib.js';
import { to, go, show, refreshMe } from './app.js';
import { chooseFiles, dropped, send } from './upload.js';
import { view } from './view.js';
import { shareDialog, askDialog } from './shares.js';
import { unpack } from './drive.js';

export const SPACES = { mine: 'My files', shared: 'Shared' };
const up = (p) => p.split('/').slice(0, -1).join('/');

/** Where something new goes: into the folder the address names, also while its list is still on the way. */
export function current() {
  const [page, space, ...rest] = location.hash.replace(/^#\/?/, '').split('?')[0].split('/').map((x) => { try { return decodeURIComponent(x); } catch { return x; } });
  return page === 'files' && SPACES[space] ? { space, path: rest.join('/') } : { space: 'mine', path: '' };
}
export const placeName = (i) => [SPACES[i.space], ...up(i.path).split('/').filter(Boolean)].join(' › ');
export const placeLink = (i) => to('files', i.space, up(i.path));


// ---- what one can do

const changed = () => { refreshMe().catch(() => {}); return show(); };

export function open(i, list = [i]) {
  if (i.folder) return go('files', i.space, i.path);
  if (/.\.md$/i.test(i.name) && i.size < 3e6) return go('page', i.space, i.path);
  post('/api/opened', { space: i.space, path: i.path }).catch(() => {});
  return view(i, list.filter((x) => !x.folder), { rename, star, trash, bring, placeName, folder: placeLink, share: (x) => shareDialog([x]), changed: () => show().catch(oops) });
}
export function download(items) {
  if (items.length === 1 && !items[0].folder) return save(rawUrl(items[0], 'download=1'));
  for (const space of Object.keys(SPACES)) {
    const some = items.filter((i) => i.space === space);
    if (!some.length) continue;
    const url = `/api/zip?space=${space}${some.map((i) => `&path=${encodeURIComponent(i.path)}`).join('')}`;
    if (url.length > 7000) return toast('That is too much for one ZIP. Put it into a folder and download the folder.', { bad: true });
    save(url);
  }
  return undefined;
}
export async function trash(items) {
  await post('/api/trash', { items: items.map(({ space, path }) => ({ space, path })) });
  await changed();
  const gone = new Set(items.map((i) => `${i.space}/${i.path}`));
  toast(items.length === 1 ? `“${brief(items[0].name)}” is in the trash` : `${many(items.length, 'thing')} are in the trash`, { undo: act(async () => {
    const { items: all } = await get('/api/trash'), ids = [];
    for (const t of all) if (gone.delete(`${t.space}/${t.path}`)) ids.push(t.id);
    await post('/api/trash/restore', { ids });
    await changed();
    toast(items.length === 1 ? `“${brief(items[0].name)}” is back` : 'They’re back');
  }) });
}
export async function rename(i) {
  const dot = i.folder ? -1 : i.name.lastIndexOf('.');
  const name = await ask(i.folder ? 'Rename the folder' : 'Rename the file', { label: 'Name', value: i.name, yes: 'Rename', select: dot > 0 ? dot : i.name.length });
  if (!name || name === i.name) return null;
  const { paths } = await post('/api/move', { items: [{ space: i.space, path: i.path }], to: { space: i.space, path: up(i.path) }, name });
  await changed();
  return paths[0];
}
export async function star(i, on = !i.star) {
  await post('/api/favorites', { space: i.space, path: i.path, on });
  i.star = on;
}
export async function newFolder(at) {
  const name = await ask('New folder', { label: 'Name', yes: 'Create' });
  if (!name) return;
  const { path } = await post('/api/folders', { ...at, name });
  go('files', at.space, path);
}
/** Moves things, and says where they are now. Undo brings each one back to where it was. */
async function carry(items, at, said) {
  const was = items.map(({ space, path }) => ({ space, path })), { paths } = await post('/api/move', { items: was, to: at });
  await changed();
  toast(said, { undo: act(async () => {
    for (const [n, path] of paths.entries()) {
      await post('/api/move', { items: [{ space: at.space, path }], to: { space: was[n].space, path: up(was[n].path) }, name: was[n].path.split('/').pop() });
      Object.assign(items[n], was[n]);
    }
    await changed();
    toast(items.length === 1 ? `“${brief(was[0].path.split('/').pop())}” is back` : 'They’re back');
  }) });
  return paths.map((path) => ({ space: at.space, path }));
}
/** Moves or copies things into a folder that is asked for. */
async function bring(items, copy) {
  const at = await pick(copy ? 'Copy to' : 'Move to', copy ? 'Copy here' : 'Move here', copy ? [] : items);
  if (!at) return null;
  const into = brief(at.path.split('/').pop()) || SPACES[at.space];
  if (!copy) return carry(items, at, `Moved to ${into}`);
  const { paths } = await post('/api/copy', { items: items.map(({ space, path }) => ({ space, path })), to: at });
  await changed();
  toast(`Copied to ${into}`);
  return paths.map((path) => ({ space: at.space, path }));
}
const moveInto = async (items, at) => {
  const some = items.filter((i) => !(i.space === at.space && (i.path === at.path || up(i.path) === at.path)));
  if (!some.length) return;
  await carry(some, at, `${some.length === 1 ? `“${brief(some[0].name)}”` : many(some.length, 'thing')} moved`);
};

export function itemMenu(at, i, list, pickIt) {
  menu(at, [
    [i.folder ? 'folder' : 'eye', 'Open', () => open(i, list)],
    ['down', i.folder ? 'Download as ZIP' : 'Download', () => download([i])],
    !i.folder && /.\.zip$/i.test(i.name) && ['box', 'Unpack here', () => unpack(i)],
    ['link', 'Share', () => shareDialog([i])],
    i.folder && ['inbox', 'Ask for files', () => askDialog({ space: i.space, path: i.path })],
    ['star', i.star ? 'No longer a favorite' : 'Favorite', async () => { await star(i); await show(); }],
    null,
    ['edit', 'Rename', () => rename(i)], ['move', 'Move', () => bring([i])], ['copy', 'Copy', () => bring([i], true)],
    list && ['folder', 'Show in its folder', () => go('files', i.space, up(i.path))],
    pickIt && ['check', 'Select', pickIt],
    null,
    ['trash', 'Move to trash', () => trash([i]), true],
  ].map((x) => (x === undefined ? false : x)));
}

/** A window for choosing a folder. not: things that can't go into themselves. */
export function pick(title, yes, not = []) {
  return dialog(title, (close) => {
    let at = current();
    const crumb = h('div.crumbs'), tree = h('div.tree'), ok = h('button.btn.primary', { onclick: () => close(at) }, yes);
    const inSelf = (space, path) => not.some((n) => n.folder && n.space === space && (path === n.path || path.startsWith(`${n.path}/`)));
    const load = async (space, path) => {
      at = { space, path };
      crumb.replaceChildren(...crumbs(space, path, load));
      tree.replaceChildren(spinner());
      ok.disabled = true;
      try {
        const { items } = await get(`/api/files?${where(at)}`);
        if (at.space !== space || at.path !== path) return;
        const folders = items.filter((i) => i.folder).sort(byName);
        tree.replaceChildren(...folders.map((f) => h('button', { disabled: inSelf(space, f.path), onclick: () => load(space, f.path) }, tile(f), h('span', f.name))));
        if (!folders.length) tree.append(empty('folder', 'No folders in here', ''));
        ok.disabled = inSelf(space, path);
      } catch (e) { if (at.path) load(space, ''); else { close(); oops(e); } }
    };
    load(at.space, at.path);
    return [h('div.seg', Object.entries(SPACES).map(([k, name]) => h('button', { type: 'button', onclick: (e) => { for (const b of e.currentTarget.parentNode.children) b.classList.toggle('on', b === e.currentTarget); load(k, ''); }, class: at.space === k ? 'on' : '' }, name))), h('div', { style: { 'margin-top': '12px' } }, crumb), tree,
      h('div.modal-actions', h('button.btn.ghost', { style: { 'margin-right': 'auto' }, onclick: act(async () => { const name = await ask('New folder', { label: 'Name', yes: 'Create' }); if (name) load(at.space, (await post('/api/folders', { ...at, name })).path); }) }, icon('plus'), 'New folder'), h('button.btn.ghost', { onclick: () => close() }, 'Cancel'), ok)];
  });
}
function crumbs(space, path, click) {
  const parts = path.split('/').filter(Boolean), out = [];
  [SPACES[space], ...parts].forEach((name, n) => {
    const p = parts.slice(0, n).join('/');
    if (n) out.push(icon('chev'));
    out.push(n === parts.length ? h('b', name) : h('a', { href: click ? '#' : to('files', space, p), 'data-drop': p, onclick: click && ((e) => { e.preventDefault(); click(space, p); }) }, name));
  });
  return out;
}

// ---- a list of things

const byName = (a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' });
const SORTS = { name: ['Name', byName], time: ['Changed', (a, b) => b.time - a.time], size: ['Size', (a, b) => b.size - a.size] };
const BATCH = 150;

/** Puts a list in the order that was chosen last. */
export function sorting(items) {
  const sorted = SORTS[remember('sort')] ? remember('sort') : 'name';
  items.sort((a, b) => !!b.folder - !!a.folder || (a.folder ? byName(a, b) : SORTS[sorted][1](a, b)));
  return { items, sorted, resort: (k) => { remember('sort', k); show().catch(oops); } };
}
/** Shows files as rows or as pictures, with everything one can do. place: say where each one is. resort: offers to sort.
 *  own: files that are somewhere else, and what one can do with those ({ bar, menu, open, still }). */
export function listing(items, { grid, place, resort, sorted, own } = {}) {
  const sel = new Set(), els = new Map(), box = h(grid ? 'div.grid' : 'div.panel'), root = h('div'), bar = h('div.picked', { hidden: true });
  let last = -1, shown = 0;
  const mark = () => {
    for (const [i, el] of els) { const on = sel.has(i); el.classList.toggle('sel', on); const b = el.querySelector('.box'); b.classList.toggle('on', on); b.setAttribute('aria-checked', on); }
    root.classList.toggle('picking', sel.size > 0);
    bar.hidden = !sel.size;
    const some = [...sel];
    if (some.length) bar.replaceChildren(h('b', `${some.length} selected`), ...(own ? own.bar(some) : [['link', 'Share', () => shareDialog(some)], ['down', 'Download', () => download(some)], ['move', 'Move', () => bring(some)], ['copy', 'Copy', () => bring(some, true)], ['trash', 'Trash', () => trash(some)]]).map(([pic, name, f]) => h('button.btn', { 'aria-label': name, onclick: act(f) }, icon(pic), h('span', name))),
      h('button.icon-btn', { 'aria-label': 'Select nothing', onclick: () => { sel.clear(); mark(); } }, icon('x')));
  };
  const toggle = (i, shift) => {
    const n = items.indexOf(i), on = !sel.has(i);
    const [a, b] = shift && last >= 0 ? [Math.min(last, n), Math.max(last, n)] : [n, n];
    for (let k = a; k <= b; k++) { if (on) sel.add(items[k]); else sel.delete(items[k]); }
    last = n;
    mark();
  };
  const press = (i) => (e) => { if (sel.size || e.shiftKey || e.metaKey || e.ctrlKey) { e.preventDefault(); toggle(i, e.shiftKey); } else act(() => (own?.open || open)(i, items))(); };
  const one = (i) => {
    const check = h('button.box', { role: 'checkbox', 'aria-checked': 'false', 'aria-label': `Select ${i.name}`, onclick: (e) => { e.stopPropagation(); toggle(i, e.shiftKey); } }, icon('check'));
    const dots = quick(i.name, (at) => (own ? own.menu(at, i, items, () => toggle(i)) : itemMenu(at, i, place && items, () => toggle(i))));
    const sign = (pic) => { const s = icon(pic); s.classList.add(pic === 'star' ? 'star' : 'linked'); return s; }, stared = [i.star && sign('star'), i.links && sign('link')];
    const el = grid
      ? h('div.cell', check, h('button', { style: { width: '100%' }, title: i.name, onclick: press(i) }, tile(i, true), h('div.t', place ? titled(i) : i.name, stared), h('div.d', place ? placeName(i) : i.folder ? when(i.time) : `${size(i.size)} · ${when(i.time)}`)), dots)
      : h('div.r', { class: place ? 'with-place' : '' }, check, h('button.n', { title: i.name, onclick: press(i) }, tile(i), h('div', h('span.name', place ? titled(i) : i.name), stared, h('small', place ? placeName(i) : i.folder ? when(i.time) : `${size(i.size)} · ${when(i.time)}`))),
        place && h('a.at', { href: placeLink(i), title: placeName(i) }, placeName(i)), h('span', i.folder ? '' : size(i.size)), h('span', { title: exact(i.time) }, when(i.time)), dots);
    els.set(i, el);
    if (own?.still) return el;
    el.draggable = true;
    el.addEventListener('dragstart', (e) => { dragged = sel.has(i) ? [...sel] : [i]; e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', i.name); });
    el.addEventListener('dragend', () => { dragged = null; });
    if (i.folder) dropTarget(el, { space: i.space, path: i.path });
    return el;
  };
  const more = h('div'), fill = () => { box.append(...items.slice(shown, shown + BATCH).map(one)); shown += BATCH; if (shown >= items.length) { watch.disconnect(); more.remove(); } };
  const watch = new IntersectionObserver((e) => { if (e.some((x) => x.isIntersecting)) fill(); }, { rootMargin: '1200px' });
  if (!grid) box.append(h('div.r.top', { class: place ? 'with-place' : '' }, h('button.box', { 'aria-label': 'Select all', onclick: () => { if (sel.size === items.length) sel.clear(); else for (const i of items) sel.add(i); mark(); } }, icon('check')),
    ...['name', place && 'place', 'size', 'time'].filter(Boolean).map((k) => (k === 'place' ? h('span', 'Where') : resort ? h('button', { class: sorted === k ? 'on' : '', onclick: () => resort(k) }, SORTS[k][0]) : h('span', SORTS[k][0])))));
  add(root, [bar, box, more]);
  fill();
  if (shown < items.length) watch.observe(more);
  root.addEventListener('keydown', (e) => { if (e.key === 'Escape' && sel.size) { sel.clear(); mark(); } });
  return root;
}

// ---- dragging: files from the computer, and things from one folder into another

let dragged = null;
const fromOutside = (e) => !dragged && [...(e.dataTransfer?.types || [])].includes('Files');
function dropTarget(el, at) {
  el.addEventListener('dragover', (e) => { if (!dragged && !fromOutside(e)) return; if (dragged?.some((d) => d.space === at.space && d.path === at.path)) return; e.preventDefault(); e.stopPropagation(); el.classList.add('dropping'); zone(false); });
  el.addEventListener('dragleave', () => el.classList.remove('dropping'));
  el.addEventListener('drop', act(async (e) => {
    el.classList.remove('dropping');
    if (!dragged && !fromOutside(e)) return;
    e.preventDefault(); e.stopPropagation(); zone(false);
    if (dragged) await moveInto(dragged, at); else send(await dropped(e.dataTransfer), at);
  }));
}
let curtain = null;
function zone(on) {
  if (on && !curtain) { const at = current(); curtain = h('div.dropzone', h('div', icon('up'), `Drop it into ${at.path.split('/').pop() || SPACES[at.space]}`)); document.body.append(curtain); }
  if (!on) { curtain?.remove(); curtain = null; }
}
addEventListener('dragover', (e) => { if (fromOutside(e) && !document.querySelector('dialog, .door')) { e.preventDefault(); zone(true); } });
addEventListener('dragleave', (e) => { if (!e.relatedTarget) zone(false); });
addEventListener('drop', act(async (e) => { if (!curtain) return; e.preventDefault(); zone(false); send(await dropped(e.dataTransfer), current()); }));
let later = 0;
addEventListener('attic:files', function again() { // not behind a window that is open; as soon as it is closed
  clearTimeout(later);
  if (!/^#\/(files|recent|$)/.test(location.hash || '#/')) return;
  if (document.querySelector('dialog, .picking')) later = setTimeout(again, 400); else show().catch(oops);
});

// ---- the page

export async function page([space = 'mine', ...rest]) {
  if (!SPACES[space]) space = 'mine';
  const path = rest.join('/'), { items } = await get(`/api/files?${where({ space, path })}`);
  const at = { space, path }, { sorted } = sorting(items), grid = remember('view') === 'grid';
  const change = (k, v) => { remember(k, v); show().catch(oops); };
  const crumb = path && h('div.crumbs', crumbs(space, path));
  if (crumb) for (const a of crumb.querySelectorAll('a')) dropTarget(a, { space, path: a.dataset.drop });
  const files = items.filter((i) => !i.folder), sum = [items.length > files.length && many(items.length - files.length, 'folder'), files.length > 0 && `${many(files.length, 'file')}, ${size(files.reduce((n, i) => n + i.size, 0))}`].filter(Boolean).join(' · ');
  return [crumb,
    h('div.head', h('div', h('h1', path ? path.split('/').pop() : 'Files'), sum && h('p', sum)),
      h('div.btns', !path && h('div.seg', Object.entries(SPACES).map(([k, name]) => h('a', { href: to('files', k), class: k === space ? 'on' : '' }, name))),
        h('div.seg', h('button', { 'aria-label': 'As a list', class: grid ? '' : 'on', onclick: () => change('view', 'list') }, icon('list')), h('button', { 'aria-label': 'As pictures', class: grid ? 'on' : '', onclick: () => change('view', 'grid') }, icon('grid'))),
        h('button.icon-btn.quick-here', { 'aria-label': 'More', onclick: (e) => menu(e.currentTarget, [['up', 'Upload files', () => chooseFiles(at)], ['plus', 'New folder', () => newFolder(at)], path && ['link', 'Share this folder', () => shareDialog([{ space, path, name: path.split('/').pop(), folder: true }])], ['inbox', 'Ask for files', () => askDialog(at)], items.length > 0 && ['down', 'Download everything', () => download([{ space, path, name: path.split('/').pop() || 'Attic', folder: true }])], null,
          ...Object.entries(SORTS).map(([k, [name]]) => [k === sorted ? 'check' : 'list', `Sort by ${name.toLowerCase()}`, () => change('sort', k)])]) }, icon('more')))),
    items.length ? listing(items, { grid, sorted, resort: (k) => change('sort', k) })
      : empty('folder', path ? 'This folder is empty' : space === 'shared' ? 'Nothing is shared yet' : 'Your attic is empty', space === 'shared' && !path ? 'Everybody who lives here sees what is in this folder.' : touch ? 'Photos, videos, documents: put in what you like.' : 'Drag files here, or choose some.', h('button.btn.primary.pill', { onclick: () => chooseFiles(at) }, icon('up'), 'Upload files')),
  ].filter(Boolean);
}

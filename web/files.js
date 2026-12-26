// Folders: showing them, choosing things in them, and everything one can do with a file.
import { h, icon, add, get, post, size, when, exact, many, toast, act, dialog, ask, menu, quick, empty, spinner, tile, where, oops, brief, touch, rawUrl, save, remember, titled } from './lib.js';
import { to, go, show, refreshMe } from './app.js';
import { chooseFiles, dropped, send } from './upload.js';
import { view } from './view.js';
import { shareDialog, askDialog } from './shares.js';
import { leave, names } from './with.js';
import { unpack } from './drive.js';

export const SPACES = { mine: 'My files', shared: 'Shared' };
/** What others share with somebody is a space of its own, such as with-7, and nothing is in it but that. Here it is found in Shared. */
export const isWith = (space) => /^with-\d+$/.test(space);
export const spaceName = (space) => SPACES[space] || 'Shared';
/** May they move it, rename it, throw it away? look: they may only look at it. root: it is the very thing that is shared, and stays where it is. */
export const mayMove = (i) => !i.look && !i.root;
const up = (p) => p.split('/').slice(0, -1).join('/');
let shut = false; // nothing can be put into the folder that is shown

/** Where something new goes: into the folder the address names, also while its list is still on the way. */
export function current() {
  const [page, space, ...rest] = location.hash.replace(/^#\/?/, '').split('?')[0].split('/').map((x) => { try { return decodeURIComponent(x); } catch { return x; } });
  return page === 'files' && (SPACES[space] || isWith(space)) ? { space, path: rest.join('/') } : { space: 'mine', path: '' };
}
/** The same, for putting something there. */
export function into() {
  const at = current();
  if (shut && isWith(at.space)) throw new Error('You can only look at this folder. Go to another one first.');
  return at;
}
export const placeName = (i) => [spaceName(i.space), ...up(i.path).split('/').filter(Boolean)].join(' › ');
const folder = (space, path) => (path || !isWith(space) ? to('files', space, path) : to('files', 'shared'));
export const placeLink = (i) => folder(i.space, up(i.path));


// ---- what one can do

const changed = () => { refreshMe().catch(() => {}); return show(); };

export function open(i, list = [i]) {
  if (i.folder) return go('files', i.space, i.path);
  if (/.\.md$/i.test(i.name) && i.size < 3e6) return go('page', i.space, i.path);
  post('/api/opened', { space: i.space, path: i.path }).catch(() => {});
  return view(i, list.filter((x) => !x.folder), { rename, star, trash, bring, placeName, folder: placeLink, share: (x) => shareDialog([x]), mayMove, mayShare: (x) => !isWith(x.space), changed: () => show().catch(oops) });
}
export function download(items) {
  if (items.length === 1 && !items[0].folder) return save(rawUrl(items[0], 'download=1'));
  for (const space of new Set(items.map((i) => i.space))) {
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
  const name = brief(at.path.split('/').pop()) || spaceName(at.space);
  if (!copy) return carry(items, at, `Moved to ${name}`);
  const { paths } = await post('/api/copy', { items: items.map(({ space, path }) => ({ space, path })), to: at });
  await changed();
  toast(`Copied to ${name}`);
  return paths.map((path) => ({ space: at.space, path }));
}
const moveInto = async (items, at) => {
  const some = items.filter((i) => !(i.space === at.space && (i.path === at.path || up(i.path) === at.path)));
  if (!some.length) return;
  await carry(some, at, `${some.length === 1 ? `“${brief(some[0].name)}”` : many(some.length, 'thing')} moved`);
};

export function itemMenu(at, i, list, pickIt) {
  const far = isWith(i.space), free = mayMove(i);
  menu(at, [
    [i.folder ? 'folder' : 'eye', 'Open', () => open(i, list)],
    ['down', i.folder ? 'Download as ZIP' : 'Download', () => download([i])],
    free && !i.folder && /.\.zip$/i.test(i.name) && ['box', 'Unpack here', () => unpack(i)],
    !far && ['link', 'Share', () => shareDialog([i])],
    !far && i.folder && ['inbox', 'Ask for files', () => askDialog({ space: i.space, path: i.path })],
    ['star', i.star ? 'No longer a favorite' : 'Favorite', async () => { await star(i); await show(); }],
    null,
    free && ['edit', 'Rename', () => rename(i)], free && ['move', 'Move', () => bring([i])], ['copy', 'Copy', () => bring([i], true)],
    list && ['folder', 'Show in its folder', () => { location.hash = placeLink(i); }],
    pickIt && ['check', 'Select', pickIt],
    (free || i.root) && null,
    free && ['trash', 'Move to trash', () => trash([i]), true],
    i.root && ['out', 'Leave', () => leave(i), true],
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
      ok.disabled = more.disabled = true;
      try {
        const { items, look } = await get(`/api/files?${where(at)}`);
        if (at.space !== space || at.path !== path) return;
        const folders = items.filter((i) => i.folder).sort(byName);
        tree.replaceChildren(...folders.map((f) => h('button', { disabled: f.look || inSelf(f.space, f.path), title: f.look ? 'You can only look at it' : '', onclick: () => load(f.space, f.path) }, tile(f), h('span', f.name, f.root && h('small', ` from ${f.by}`)))));
        if (!folders.length) tree.append(empty('folder', 'No folders in here', ''));
        more.disabled = look || (isWith(space) && items.some((i) => i.root)); // above what is shared there is nothing
        ok.disabled = more.disabled || inSelf(space, path);
      } catch (e) { if (at.path || isWith(space)) load(isWith(space) ? 'shared' : space, ''); else { close(); oops(e); } }
    };
    const more = h('button.btn.ghost', { style: { 'margin-right': 'auto' }, onclick: async () => { const name = await ask('New folder', { label: 'Name', yes: 'Create' }); if (name) await post('/api/folders', { ...at, name }).then((r) => load(at.space, r.path), oops); } }, icon('plus'), 'New folder');
    load(at.space, at.path);
    return [h('div.seg', Object.entries(SPACES).map(([k, name]) => h('button', { type: 'button', onclick: (e) => { for (const b of e.currentTarget.parentNode.children) b.classList.toggle('on', b === e.currentTarget); load(k, ''); }, class: at.space === k || (k === 'shared' && isWith(at.space)) ? 'on' : '' }, name))), h('div', { style: { 'margin-top': '12px' } }, crumb), tree,
      h('div.modal-actions', more, h('button.btn.ghost', { onclick: () => close() }, 'Cancel'), ok)];
  });
}
function crumbs(space, path, click) {
  const parts = path.split('/').filter(Boolean), out = [];
  [spaceName(space), ...parts].forEach((name, n) => {
    const p = parts.slice(0, n).join('/'), at = p || !isWith(space) ? space : 'shared';
    if (n) out.push(icon('chev'));
    out.push(n === parts.length ? h('b', name) : h('a', { href: click ? '#' : to('files', at, p), 'data-space': at, 'data-drop': p, onclick: click && ((e) => { e.preventDefault(); click(at, p); }) }, name));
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
    const near = !some.some((i) => isWith(i.space)), free = some.every(mayMove);
    if (some.length) bar.replaceChildren(h('b', `${some.length} selected`), ...(own ? own.bar(some) : [near && ['link', 'Share', () => shareDialog(some)], ['down', 'Download', () => download(some)], free && ['move', 'Move', () => bring(some)], ['copy', 'Copy', () => bring(some, true)], free && ['trash', 'Trash', () => trash(some)]].filter(Boolean)).map(([pic, name, f]) => h('button.btn', { 'aria-label': name, onclick: act(f) }, icon(pic), h('span', name))),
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
    const sign = (pic) => { const s = icon(pic); s.classList.add(pic === 'star' ? 'star' : 'linked'); return s; }, stared = [i.star && sign('star'), i.links && sign('link'), i.people && sign('users'), i.root && !grid && h('span.from-whom', `from ${i.by}`)];
    const el = grid
      ? h('div.cell', check, h('button', { style: { width: '100%' }, title: i.name, onclick: press(i) }, tile(i, true), h('div.t', place ? titled(i) : i.name, stared), h('div.d', place ? placeName(i) : i.root ? `from ${i.by}` : i.folder ? when(i.time) : `${size(i.size)} · ${when(i.time)}`)), dots)
      : h('div.r', { class: place ? 'with-place' : '' }, check, h('button.n', { title: i.name, onclick: press(i) }, tile(i), h('div', h('span.name', place ? titled(i) : i.name), stared, h('small', place ? placeName(i) : i.folder ? when(i.time) : `${size(i.size)} · ${when(i.time)}`))),
        place && h('a.at', { href: placeLink(i), title: placeName(i) }, placeName(i)), h('span', i.folder ? '' : size(i.size)), h('span', { title: exact(i.time) }, when(i.time)), dots);
    els.set(i, el);
    if (own?.still) return el;
    if (i.folder && !i.look) dropTarget(el, { space: i.space, path: i.path });
    if (!mayMove(i)) return el;
    el.draggable = true;
    el.addEventListener('dragstart', (e) => { dragged = sel.has(i) ? [...sel] : [i]; e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', i.name); });
    el.addEventListener('dragend', () => { dragged = null; });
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
  if (on && !curtain) { const at = current(); if (shut && isWith(at.space)) return; curtain = h('div.dropzone', h('div', icon('up'), `Drop it into ${at.path.split('/').pop() || spaceName(at.space)}`)); document.body.append(curtain); }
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
  const path = rest.join('/');
  if (!SPACES[space] && !(isWith(space) && path)) space = isWith(space) ? 'shared' : 'mine';
  const { items, by, look, root, people, mine } = await get(`/api/files?${where({ space, path })}`), far = isWith(space);
  if (mine !== undefined) { history.replaceState(null, '', to('files', 'mine', mine)); return page(['mine', ...mine.split('/')]); } // somebody has sent them a link to what is theirs
  shut = far && (look || !by); // without a name it is what is above the thing that is shared
  const at = { space, path }, { sorted } = sorting(items), grid = remember('view') === 'grid', self = { ...at, name: path.split('/').pop(), folder: true, by, look, root };
  const change = (k, v) => { remember(k, v); show().catch(oops); };
  const crumb = path && h('div.crumbs', crumbs(space, path));
  if (crumb) for (const a of crumb.querySelectorAll('a')) if (!shut) dropTarget(a, { space: a.dataset.space, path: a.dataset.drop });
  const files = items.filter((i) => !i.folder), whole = (t) => t.replaceAll(' ', '\u00a0'), sum = [by && `From ${by}`, look && whole('Only to look at'), items.length > files.length && whole(many(items.length - files.length, 'folder')), files.length > 0 && whole(`${many(files.length, 'file')}, ${size(files.reduce((n, i) => n + i.size, 0))}`)].filter(Boolean).join(' · ');
  const seen = people && h('button.badge', { title: 'Who sees this folder', onclick: () => shareDialog([self], undefined, true) }, icon('users'), `Shared with ${people.length > 3 ? many(people.length, 'person', 'people') : names(people)}`);
  const more = [!shut && ['up', 'Upload files', () => chooseFiles(at)], !shut && ['plus', 'New folder', () => newFolder(at)], path && !far && ['link', 'Share this folder', () => shareDialog([self])], !far && ['inbox', 'Ask for files', () => askDialog(at)], items.length > 0 && !(far && !by) && ['down', 'Download everything', () => download([{ space, path, name: path.split('/').pop() || 'Attic', folder: true }])], root && ['out', 'Leave', () => leave(self)]].filter(Boolean);
  return [crumb,
    h('div.head', h('div', h('h1', path ? path.split('/').pop() : 'Files'), (sum || seen) && h('p.with-badges', sum, seen)),
      h('div.btns', !path && h('div.seg', Object.entries(SPACES).map(([k, name]) => h('a', { href: to('files', k), class: k === space ? 'on' : '' }, name))),
        h('div.seg', h('button', { 'aria-label': 'As a list', class: grid ? '' : 'on', onclick: () => change('view', 'list') }, icon('list')), h('button', { 'aria-label': 'As pictures', class: grid ? 'on' : '', onclick: () => change('view', 'grid') }, icon('grid'))),
        h('button.icon-btn.quick-here', { 'aria-label': 'More', onclick: (e) => menu(e.currentTarget, [...more, more.length > 0 && null, ...Object.entries(SORTS).map(([k, [name]]) => [k === sorted ? 'check' : 'list', `Sort by ${name.toLowerCase()}`, () => change('sort', k)])]) }, icon('more')))),
    items.length ? listing(items, { grid, sorted, resort: (k) => change('sort', k) })
      : empty('folder', path ? 'This folder is empty' : space === 'shared' ? 'Nothing is shared yet' : 'Your attic is empty', space === 'shared' && !path ? 'Everybody who lives here sees what is in this folder. What somebody shares only with you is here too.' : shut ? '' : touch ? 'Photos, videos, documents: put in what you like.' : 'Drag files here, or choose some.', !shut && h('button.btn.primary.pill', { onclick: () => chooseFiles(at) }, icon('up'), 'Upload files')),
  ].filter(Boolean);
}

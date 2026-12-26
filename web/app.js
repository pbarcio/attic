// The frame: who is here, the menu, which page is shown.
import { h, icon, get, add, size, oops, spinner, menu, empty, toast, old, Trouble } from './lib.js';
import * as files from './files.js';
import * as pages from './pages.js';
import * as account from './account.js';
import { door } from './door.js';
import * as shares from './shares.js';
import { chooseFiles, watch, idle } from './upload.js';
import { moveIn } from './drive.js';
import * as servers from './servers.js';
import { system } from './system.js';
import { connect, waiting, keepWaiting } from './phone.js';
import * as todo from './todo.js';

let docs = null, help = null; // with the editor it is large, so it comes when it is needed
const later = (what) => async (...a) => { docs ??= await import('./docs.js'); return docs[what](...a); };

export const me = {};
export let status = {};
let frame = null, turn = 0;

/** Somewhere in the website: go('files', 'mine', 'a/b') or go('search', { q: 'x' }). */
export const to = (page, ...rest) => {
  const params = typeof rest.at(-1) === 'object' ? rest.pop() : null;
  const path = [page, ...rest].join('/').split('/').filter(Boolean).map(encodeURIComponent).join('/');
  return `#/${path}${params ? `?${new URLSearchParams(params)}` : ''}`;
};
export const go = (...where) => { location.hash = to(...where); };

// page: [name in the menu, picture, what draws it, only for owners]
const PAGES = {
  '': ['Home', 'home', pages.home], files: ['Files', 'folder', files.page], docs: ['Documents', 'page', later('overview')], page: ['Documents', 'page', later('page')], todo: ['To do', 'checks', todo.page], favorites: ['Favorites', 'star', pages.favorites], recent: ['Recent', 'clock', pages.recent], search: ['Search', 'search', pages.search],
  shares: ['Shares', 'link', shares.page], servers: ['Servers', 'server', servers.page, true], trash: ['Trash', 'trash', pages.trash], activity: ['Activity', 'pulse', pages.activity], people: ['People', 'users', account.people, true], system: ['This server', 'gear', system, true], backup: ['Backup', 'history', async (rest, q) => (await import('./backup.js')).page(rest, q), true], account: ['Account', 'user', account.account], help: ['Help', 'idea', async (rest) => { help ??= await import('./help.js'); return help.page(rest); }],
};
const MENU = ['', 'files', 'docs', 'todo', 'shares', 'servers', 'favorites', null, 'activity', 'trash', 'people', 'system', 'help'];

const mayGo = (k) => k !== null && (!PAGES[k][3] || me.role === 'owner') && (k !== 'servers' || me.servers);
function menuLinks() {
  return MENU.map((k) => {
    if (k === null) return h('div.nav-sec', 'More');
    const [name, pic] = PAGES[k];
    return mayGo(k) && h('a', { href: to(k), 'data-page': k }, icon(pic), name);
  });
}
function build() {
  const input = h('input', { type: 'search', placeholder: 'Search files, pages and what’s inside', 'aria-label': 'Search', autocomplete: 'off', spellcheck: 'false', enterkeyhint: 'search' });
  let wait;
  input.addEventListener('input', () => {
    clearTimeout(wait);
    wait = setTimeout(() => {
      const q = input.value.trim(), there = location.hash.startsWith('#/search');
      if (q) (there ? (x) => { history.replaceState(null, '', x); show(); } : (x) => { location.hash = x; })(to('search', { q }));
      else if (there) history.back();
    }, 220);
  });
  const more = (e) => menu(e.currentTarget, MENU.filter((k) => !['', 'files', 'docs', 'shares'].includes(k) && mayGo(k)).concat('account').map((k) => [PAGES[k][1], PAGES[k][0], () => go(k)]));
  frame = { input, page: h('main.page'), nav: h('nav.nav', { 'aria-label': 'Menu' }), foot: h('div.foot') };
  document.body.replaceChildren(
    h('aside.sidebar', h('a.brand', { href: '#/' }, h('img', { src: '/logo.svg', alt: '' }), h('span', 'Attic')), frame.nav, frame.foot),
    h('div.main', h('header.topbar', h('label.search', icon('search'), input), h('button.btn.primary.pill.add', { 'aria-label': 'Add', onclick: (e) => addMenu(e.currentTarget) }, icon('plus'), h('span', 'Add'))), status.demo && h('p.demo-bar', `This is a demo. It is only yours, and gone ${status.demo} hours after you came.`), frame.page),
    h('nav.tabbar', { 'aria-label': 'Menu' }, h('a', { href: '#/', 'data-page': '' }, icon('home'), 'Home'), h('a', { href: to('files'), 'data-page': 'files' }, icon('folder'), 'Files'), h('a', { href: to('docs'), 'data-page': 'docs' }, icon('page'), 'Documents'), h('a', { href: to('shares'), 'data-page': 'shares' }, icon('link'), 'Shares'), h('button', { onclick: more }, icon('more'), 'More')),
  );
}
function addMenu(at) {
  menu(at, [['up', 'Upload files', () => chooseFiles(files.into())], !!('webkitdirectory' in h('input')) && !matchMedia('(pointer: coarse)').matches && ['folder', 'Upload a folder', () => chooseFiles(files.into(), true)], null, ['page', 'New page', async () => { await later('write1')(); }], ['plus', 'New folder', () => files.newFolder(files.into())], ['inbox', 'Ask for files', () => shares.askDialog(files.current())], ['move', 'From another drive', moveIn], !!crypto.subtle && ['lock', 'Send something sealed', () => shares.sealDialog()]]);
}
export async function refreshMe() {
  Object.assign(me, await get('/api/me'));
  if (!frame) return;
  const all = me.quota || me.used + me.free;
  frame.foot.replaceChildren(
    h('div.meter', h('small', h('span', `${size(me.used)} used`), h('span', `${size(Math.max(0, me.quota ? me.quota - me.used : me.free))} free`)), h('div.bar', h('i', { style: { width: `${Math.min(100, (me.used / (all || 1)) * 100)}%` } }))),
    h('a.user', { href: to('account') }, h('span.ava', [...me.name][0].toUpperCase()), h('div', h('b', me.name), h('small', me.role === 'owner' ? 'Owner' : 'Account'))));
}

/** Draws the page the address names. A page that takes long doesn't overwrite one that came after it. */
export async function show() {
  const mine = ++turn;
  const [path, params] = location.hash.replace(/^#\/?/, '').split('?');
  const [name = '', ...rest] = path.split('/').map((x) => { try { return decodeURIComponent(x); } catch { return x; } });
  const q = Object.fromEntries(new URLSearchParams(params));
  if (name === 'confirmed' && waiting()) { location.replace(waiting()); return undefined; }
  if (name === 'confirmed') { new BroadcastChannel('attic').postMessage('confirmed'); window.close(); }
  if (name === 'app') keepWaiting();
  if (!status.signedIn || name === 'join' || name === 'come' || name === 'confirmed') { frame = null; return door(status, name, rest, q); }
  if (name === 'app') { frame = null; return connect(rest); }
  if (name === 'signin') { history.replaceState(null, '', '#/account'); if (q.error) toast(new Trouble(q.error).message, { bad: true }); return show(); }
  if (!frame) { build(); await refreshMe(); add(frame.nav, menuLinks()); watch(true); if (mine !== turn) return undefined; }
  const page = PAGES[name] || ['Nothing here', 'x', () => empty('search', 'There is nothing here', 'This address leads nowhere.')];
  if (name !== 'page' && name !== 'docs') docs?.leave();
  if (name !== 'help') help?.leave();
  document.title = name === 'page' ? `${(rest.at(-1) || '').replace(/\.md$/i, '')} · Attic` : name ? `${page[0]} · Attic` : 'Attic';
  for (const a of document.querySelectorAll('[data-page]')) { const on = a.dataset.page === ({ page: 'docs', backup: 'system' }[name] ?? name); a.classList.toggle('active', on); a.toggleAttribute('aria-current', on); }
  if (name !== 'search') frame.input.value = '';
  else if (document.activeElement !== frame.input) frame.input.value = q.q || '';
  const slow = setTimeout(() => { if (mine === turn) frame.page.replaceChildren(spinner()); }, 250);
  let content;
  try { content = await page[2](rest, q); } catch (e) {
    if (e.code === 'signin') return undefined;
    content = empty('warn', e.message, '', h('button.btn.ghost', { onclick: show }, 'Try again'));
    if (!e.code) console.error(e);
  } finally { clearTimeout(slow); }
  if (mine === turn && frame) { frame.page.replaceChildren(...[content].flat()); }
  return undefined;
}

export async function start() {
  try { status = await get('/api/status'); } catch (e) {
    document.body.replaceChildren(h('div.door', h('div.door-card', h('img', { src: '/logo.svg', alt: '' }), h('h1', e.code === 'address' ? 'A new address?' : e.code === 'outside' ? 'Only at home' : 'Attic doesn’t answer'), h('p', e.message), h('button.btn.primary.wide-btn', { onclick: start }, 'Try again'))));
    return;
  }
  await show().catch(oops);
}

let last = '';
addEventListener('hashchange', async () => {
  if (old && idle() && (!docs || await docs.clean())) { location.reload(); return; } // the server was updated: this is the moment nobody minds
  const base = location.hash.split('?')[0]; if (base !== last) scrollTo(0, 0); last = base; document.querySelector('dialog.view')?.close(); document.querySelector('.menu[popover=auto]:popover-open')?.hidePopover(); show().catch(oops);
});
addEventListener('attic:out', () => { if (status.signedIn) { status.signedIn = false; frame = null; start(); } });
addEventListener('keydown', (e) => { if (e.key === '/' && !e.ctrlKey && !e.metaKey && frame && !e.target.isContentEditable && !e.target.closest('input, textarea, select, dialog, [popover]')) { e.preventDefault(); frame.input.focus(); } });
addEventListener('attic:changed', () => refreshMe().catch(() => {}));
start();

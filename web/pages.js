// The smaller pages: home, favorites, recent, search, trash, activity.
import { h, icon, get, post, del, size, when, exact, many, tile, titled, empty, act, sure, toast, menu, quick, kind, brief, remember, wholeRows, marked } from './lib.js';
import { me, to, show, refreshMe } from './app.js';
import { listing, open, itemMenu, placeName, placeLink, isWith } from './files.js';
import { chooseFiles } from './upload.js';
import { soon } from './todo.js';

const VERB = { image: 'Look at it', video: 'Watch', audio: 'Listen', pdf: 'Read on', text: 'Read on' };

export async function home() {
  const [{ items: opened }, { items: recent }, { items: stars }, due] = await Promise.all([get('/api/opened'), get('/api/recent'), get('/api/favorites'), soon()]);
  if (!recent.length && !opened.length) {
    const hero = h('div.hero', h('div.hero-top', h('div', h('div.eyebrow', `Hello ${me.name.split(' ')[0]}`), h('h1', 'Your attic is empty'), h('p', 'What you put in here is on your own server and nowhere else.'), h('button.btn.primary.pill', { onclick: () => chooseFiles({ space: 'mine', path: '' }) }, icon('up'), 'Upload files'))));
    // what somebody copied into the folder on the server itself is just being read
    let n = 24;
    const look = async () => { if (!hero.isConnected) return; const { items } = await get('/api/recent').catch(() => ({ items: [] })); if (!hero.isConnected) return; if (items.length) { await refreshMe(); show(); } else if (--n) setTimeout(look, 5000); };
    setTimeout(look, 2500);
    return [hero, steps()].filter(Boolean);
  }
  const [top, ...rest] = opened.length ? opened : recent, dots = (i, list = [i]) => quick(i.name, (at) => itemMenu(at, i, list)), mini = (i) => h('div.mini', h('button', { title: i.name, onclick: act(() => open(i)) }, tile(i), h('div', h('b', titled(i)), h('small', `${placeName(i)} · ${when(i.at || i.time)}`))), dots(i));
  const section = (title, page, list) => list.length > 0 && h('section.section', h('div.row-head', h('h2', title), h('a', { href: to(page) }, 'All')), wholeRows(h('div.grid', list.slice(0, 30).map((i) => h('div.cell', h('button', { style: { width: '100%' }, title: i.name, onclick: act(() => open(i, list)) }, tile(i, true), h('div.t', titled(i)), h('div.d', i.folder ? placeName(i) : `${size(i.size)} · ${when(page === 'recent' ? i.at : i.time)}`)), dots(i, list))))));
  return [me.backupLate && h('div.notice', icon('warn'), h('div', h('b', 'The backup doesn’t work'), h('small', 'It is more than a day behind.')), h('a.btn', { href: to('backup') }, 'Have a look')), h('section.hero', h('div.hero-top', h('button', { 'aria-label': top.name, onclick: act(() => open(top)) }, tile(top, true)), h('div', h('div.eyebrow', opened.length ? 'Go on where you were' : 'Just arrived'), h('h1', titled(top)), h('p', `${placeName(top)} · ${opened.length ? 'opened' : 'added'} ${when(top.at).toLowerCase()}`),
    h('div.btns', h('button.btn.primary.pill', { onclick: act(() => open(top)) }, icon(kind(top)[0] === 'video' || kind(top)[0] === 'audio' ? 'play' : 'eye'), VERB[kind(top)[0]] || 'Open'), h('a.btn.ghost.pill', { href: placeLink(top) }, icon('folder'), 'Its folder'), dots(top)))),
  rest.length > 0 && h('div.hero-row', rest.slice(0, 6).map(mini))), steps(), due, section('Favorites', 'favorites', stars), section('New here', 'recent', recent)].filter(Boolean);
}

/** What is left to do on a new server, for whoever runs it, until it is done or they don't want to see it. */
function steps() {
  const s = me.steps;
  if (!s || remember('steps') === 'off' || Object.values(s).every(Boolean)) return null;
  const line = (done, title, text, href, ...more) => h('a.begin-row', { class: done ? 'done' : '', href }, done ? icon('check') : h('i'), h('div', h('b', title), h('small', text)), ...more);
  const el = h('section.panel.card.begin', h('div.row-head', h('h2', 'First steps'), h('button.icon-btn', { 'aria-label': 'Hide the first steps', title: 'Hide', onclick: () => { remember('steps', 'off'); el.remove(); } }, icon('x'))),
    line(s.files, 'Put something in', 'Drag files into this window, or bring everything along from another drive.', to('help', 'moving')),
    line(s.address, 'Open it from anywhere', 'So far it works only at home. With an address of its own you can send links and use it on the way.', to('system')),
    line(s.phone, 'Connect your phone', 'The app for iPhone and iPad scans a picture under Account, and is in.', to('account')),
    line(s.backup, 'Make a backup', 'An encrypted copy of everything goes to a second place, every night.', to('backup')));
  return el;
}

const lists = (title, address, nothing) => async () => {
  const { items } = await get(address), grid = remember('view') === 'grid';
  return [h('div.head', h('h1', title)), items.length ? listing(items, { grid, place: true }) : nothing()];
};
export const favorites = lists('Favorites', '/api/favorites', () => empty('star', 'No favorites yet', 'Choose “Favorite” in the menu of a file or folder, and it is always close by.'));
export const recent = lists('Recent', '/api/recent', () => empty('clock', 'Nothing new', 'What is uploaded shows up here.'));

export async function search(_, { q = '' }) {
  if (!q.trim()) return empty('search', 'What are you looking for?', 'Part of a name is enough.');
  const [{ items }, { items: inside, files }] = await Promise.all([get(`/api/search?q=${encodeURIComponent(q)}`), get(`/api/inside?q=${encodeURIComponent(q)}`)]);
  const hits = files.map((f) => ({ ...f, found: { page: f.page, text: f.text } }));
  const pages = inside.length > 0 && h('section.section', h('div.row-head', h('h2', 'In your pages')), h('div.panel', inside.map((p) => h('a.found', { href: to('page', p.space, p.path) }, p.icon ? h('span.emo', p.icon) : icon('page'), h('div', h('b', p.name.replace(/\.md$/i, '')), h('p', marked(p.text)), h('small', `${placeName(p)} · ${when(p.time)}`), p.tags && h('span.tgs', p.tags.map((t) => h('span.tg', t))))))));
  const written = hits.length > 0 && h('section.section', h('div.row-head', h('h2', 'In your files')), h('div.panel', hits.map((i) => h('a.found', { href: placeLink(i), onclick: (e) => { if (e.ctrlKey || e.metaKey || e.shiftKey) return; e.preventDefault(); act(() => open(i, hits))(e); } }, tile(i), h('div', h('b', i.name), h('p', marked(i.text)), h('small', [placeName(i), i.page && `${/\.(pp|od)/i.test(i.name) ? 'slide' : 'page'} ${i.page}`, when(i.time)].filter(Boolean).join(' · ')))))));
  if (pages || written) return [h('div.head', h('h1', `“${q}”`)), pages, written, items.length > 0 && h('section.section', h('div.row-head', h('h2', 'Files and folders')), listing(items, { place: true }))].filter(Boolean);
  return [h('div.head', h('div', h('h1', `“${q}”`), h('p', items.length === 200 ? 'The first 200' : items.length ? many(items.length, 'match', 'matches') : ''))), items.length ? listing(items, { place: true }) : empty('search', 'Nothing found', 'Try fewer or other words.')];
}

export async function trash() {
  const { items } = await get('/api/trash'), now = Date.now() / 1000, own = items.filter((i) => !isWith(i.space)); // the rest is for whoever it belongs to
  const back = async (list) => { await post('/api/trash/restore', { ids: list.map((i) => i.id) }); toast(list.length === 1 ? `“${brief(list[0].name)}” is back` : 'They’re back'); refreshMe(); await show(); };
  const drop = async (list, all) => {
    if (!await sure(all ? 'Empty the trash?' : 'Delete it for good?', all ? `${many(own.length, 'thing')} will be deleted for good, also what others threw away in Shared. Nobody can bring them back.` : `Nobody can bring “${brief(list[0].name, 60)}” back.`, 'Delete for good', { danger: true })) return;
    await del('/api/trash', all ? { all: true } : { ids: list.map((i) => i.id) });
    toast(all ? 'The trash is empty' : `“${brief(list[0].name)}” is deleted for good`);
    refreshMe(); await show();
  };
  return [h('div.head', h('div', h('h1', 'Trash'), h('p', items.length ? `${size(items.reduce((n, i) => n + i.size, 0))}. Everything is deleted for good after 30 days.` : '')), own.length > 0 && h('button.btn.ghost', { onclick: act(() => drop(own, true)) }, icon('trash'), 'Empty the trash')),
    items.length ? h('div.panel', items.map((i) => h('div.r.gone', h('div.n', tile(i), h('div', h('span.name', { title: i.name }, i.name), h('small', `${placeName(i)} · ${size(i.size)}`))), h('span', { title: placeName(i) }, `${placeName(i)}${i.space === 'shared' && i.by ? ` · ${i.by}` : ''}`), h('span', size(i.size)), h('span', { title: `Thrown away ${exact(i.at)}` }, `${many(Math.max(0, Math.ceil((i.until - now) / 86400)), 'day')} left`),
      quick(i.name, (at) => menu(at, [['back', 'Bring it back', () => back([i])], !isWith(i.space) && ['trash', 'Delete for good', () => drop([i]), true]])))))
      : empty('trash', 'The trash is empty', 'What you delete stays here for 30 days.')].filter(Boolean);
}

const DID = { page: ['page', 'made the page'], write: ['edit', 'wrote on'], comment: ['talk', 'commented on'], upload: ['up', 'uploaded'], folder: ['folder', 'made the folder'], move: ['move', 'moved'], copy: ['copy', 'copied'], trash: ['trash', 'threw away'], restore: ['back', 'brought back'], delete: ['trash', 'deleted for good'], version: ['clock', 'brought back an earlier version of'],
  signin: ['key', 'signed in'], signoutall: ['out', 'signed out all other devices'], join: ['user', 'moved in'], recovery: ['warn', 'signed in with the recovery code'], recoverynew: ['key', 'made a new recovery code'], share: ['link', 'shared'], with: ['users', 'shared'], withend: ['users', 'stopped sharing'], withleft: ['users', 'left'], short: ['link', 'made the short link'], opened: ['eye', 'opened'], received: ['inbox', 'sent'], passkey: ['key', 'added a passkey'], password: ['lock', 'changed the password'], address: ['server', 'changed the address of this server'], link: ['key', 'connected the sign-in service'], invite: ['users', 'invited'], server: ['server', 'added the server'], servertrust: ['server', 'trusted the fingerprint of'], serveropen: ['server', 'opened the server'], serverdrop: ['server', 'removed the server'], fetch: ['inbox', 'copied from a server'], unpack: ['box', 'unpacked'], key: ['key', 'made the key'], backup: ['history', 'set up the backup'], backupoff: ['history', 'turned the backup off'], backupkey: ['key', 'looked at the recovery kit'], backupback: ['back', 'brought back from the backup'], person: ['users', 'changed an account'], persongone: ['users', 'removed an account'] };
export async function activity(_, { who = 'me' }) {
  const all = who === 'all' && me.role === 'owner', box = h('div.panel');
  let last = 0;
  const line = (a) => {
    const [pic, text] = DID[a.what] || ['pulse', a.what], name = a.path?.split('/').pop();
    return h('div.up.act', icon(pic), h('div', h('b', { title: a.path }, `${a.who === '' ? 'Somebody' : a.you ? 'You' : a.who} ${text} ${a.private ? 'something of their own' : name ? `“${name}”` : a.what === 'invite' ? a.detail : /^(server|key$)/.test(a.what) ? `“${a.detail}”` : ['share', 'opened', 'short'].includes(a.what) ? `“${a.detail}”` : ''}${a.what === 'with' && a.detail && !a.private ? ` with ${a.detail}` : ''}`), h('small', [exact(a.at), a.via && `with the key “${a.via}”`, a.space && a.path && placeName(a), ['signin', 'received', 'fetch'].includes(a.what) && a.detail, ['signin', 'recovery', 'join', 'opened', 'received', 'serveropen'].includes(a.what) && a.ip].filter(Boolean).join(' · '))));
  };
  const more = h('button.btn.ghost', { style: { margin: '18px auto', display: 'flex' }, onclick: act(() => load()) }, 'Show more');
  const load = async () => { const { items } = await get(`/api/activity?who=${all ? 'all' : 'me'}&before=${last}`); box.append(...items.map(line)); last = items.at(-1)?.id || 0; more.hidden = items.length < 100; };
  await load();
  return [h('div.head', h('h1.same', 'Activity'), me.role === 'owner' && h('div.seg', h('a', { href: to('activity'), class: all ? '' : 'on' }, 'Mine'), h('a', { href: to('activity', { who: 'all' }), class: all ? 'on' : '' }, 'Everybody'))), box, more];
}

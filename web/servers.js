// Servers: looking at files on another server, over SFTP or in its shared folders (SMB), downloading them and copying them into Attic.
import { h, icon, get, post, put, del, size, when, many, toast, act, dialog, sure, menu, empty, copyText, save, rawUrl, kind } from './lib.js';
import { to, go, show } from './app.js';
import { listing, pick, sorting } from './files.js';
import { view } from './view.js';
import { watch } from './upload.js';

const place = (s) => `${s.kind === 'smb' ? 'smb://' : ''}${s.user && s.kind !== 'smb' ? `${s.user}@` : ''}${s.host}${s.port === (s.kind === 'smb' ? 445 : 22) ? '' : `:${s.port}`}${s.kind === 'smb' ? ` · ${s.user || 'as a guest'}` : ''}`;
/** What Attic keeps to sign in there. */
const KEEPS = { key: 'The key is stored encrypted and is never shown.', password: 'The password is stored encrypted and is never shown.', guest: 'Attic is a guest there and has no password.' };
const AWAY = ['lock', 'Only from home or over your VPN', 'Servers can’t be opened from the open internet. Whoever runs Attic can change that with the setting SERVERS.'];

/** What to paste. Everything in front of the key makes the server itself allow nothing but reading files, whoever has the key. */
const pasted = (key) => `restrict,command="internal-sftp -R" ${key} attic`;

async function keyWindow(s, again) {
  const whole = pasted(s.public), box = (text) => h('div.copy.key', h('span', text), h('button.btn.primary', { onclick: act(() => copyText(text)) }, 'Copy'));
  return dialog(again ? 'The server doesn’t take the key' : 'Put the key on the server', (close) => [
    h('p.dialog-text', again ? `Is this line in the file ~/.ssh/authorized_keys of “${s.user}” on ${s.host}, all of it on one line?` : `Attic has made a key for this server. Add this line at the end of the file ~/.ssh/authorized_keys of “${s.user}” on ${s.host}:`),
    h('div', { style: { margin: '14px 0' } }, box(whole)),
    h('p.dialog-text', h('small', 'With this line the server itself allows nothing but reading files with this key: no commands, no changes. Attic keeps the other half encrypted and never shows it.')),
    h('details.more', h('summary', 'It doesn’t work with that server'), h('p.dialog-text', 'Some servers don’t know what is in front of the key (small routers, some NAS systems). Then use the key alone:'), h('div', { style: { margin: '10px 0' } }, box(`${s.public} attic`))),
    h('details.more', h('summary', 'A login of its own is better'), h('p.dialog-text', 'With this key Attic can read whatever this login can read. If you only want to reach some folders, make a user on the server that may read just those, and put the key there. Don’t use root if you can avoid it.')),
    h('div.modal-actions', h('button.btn.ghost', { onclick: () => close() }, 'Later'), h('button.btn.primary', { onclick: () => close(true) }, 'It’s there. Connect'))]);
}

/** Is this the right server? Its fingerprint says it. */
const trusted = (host, { mark, known }) => dialog(known ? 'This is not the server it was' : 'Is this your server?', (close) => [
  known ? h('p.dialog-text.warn', `${host} shows another fingerprint than before. If you have set the server up again, that is why. If you haven’t, somebody may be pretending to be your server: don’t go on.`)
    : h('p.dialog-text', `${host} answers with this fingerprint. If you want to be sure that nobody is in between, compare it with what the server says itself:`),
  h('div.marks', known && h('div', h('small', 'Before'), h('code', known)), h('div', known && h('small', 'Now'), h('code', mark))),
  h('p.dialog-text', h('small', 'On the server: '), h('code', 'ssh-keyscan localhost | ssh-keygen -lf -')),
  h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Stop'), h('button.btn', { type: 'button', class: known ? 'danger' : 'primary', onclick: () => close(true) }, known ? 'I know why. Trust the new one' : 'Yes, that’s my server'))]);

/** Connects. Whatever has to be asked on the way is asked here; false: somebody stopped. */
async function connect(s) {
  let trust = '', asked = false;
  for (;;) {
    try { await post(`/api/servers/${s.id}/open`, { trust }); return true; } catch (e) {
      if (e.code === 'badlogin' || e.code === 'noguest') return !!await edit(s, e.message); // the password is another one now
      if (e.code === 'nologin') { if (!await keyWindow(s, true)) return false; continue; }
      if (e.code === 'nokey') {
        if (!await sure('The key can’t be read any more', 'The file with which Attic encrypts its keys is another one now. Attic can make a new key, which you then put on the server.', 'Make a new key')) return false;
        Object.assign(s, await post(`/api/servers/${s.id}/key`, {}));
        if (!await keyWindow(s)) return false;
        continue;
      }
      if (e.code !== 'stranger' || !e.params.mark || (asked && e.params.mark === trust)) throw e;
      if (!await trusted(s.host, e.params)) return false;
      trust = e.params.mark; asked = true;
    }
  }
}

/** What somebody types in to get to a server, much as Apple's Files asks for it. It connects at once, and only what works is kept.
 *  `why`: what didn't work with what is there. Gives the server back when it is open, undefined when somebody stopped. */
async function edit(s, why) {
  const field = (label, value, more = {}, note) => { const i = h('input', { value: String(value ?? ''), autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', maxlength: '255', ...more }); return [i, h('label.field', h('span', label), i, note && h('small', note))]; };
  const old = !!s, normal = () => (how.kind === 'smb' ? 445 : 22), how = { kind: s?.kind || 'smb', login: s?.login || 'password' };
  const [host, hostF] = field('Address', s?.host, { autofocus: !old, required: true, placeholder: '192.168.1.10', inputmode: 'url', maxlength: '4000' }, !old && 'The same as in Apple’s Files app or in the Finder: 192.168.1.10, or smb://192.168.1.10');
  const [user, userF] = field('Name', s?.user), [password, passF] = field('Password', '', { type: 'password', autocomplete: 'new-password', maxlength: '1024' });
  const [port, portF] = field('Port', s && s.port !== normal() ? s.port : '', { type: 'number', min: '1', max: '65535', inputmode: 'numeric' }), [name, nameF] = field('Name in the list', s?.name === s?.host ? '' : s?.name, { placeholder: 'Home server', maxlength: '100', autocapitalize: 'sentences' }), [dir, dirF] = field('Folder to begin in', s?.dir, { maxlength: '4000' });
  const wrong = h('p.wrong', { role: 'alert', hidden: !why }, why), hint = h('p.dialog-text.hint'), send = h('button.btn.primary'), kinds = h('div.seg.whole'), logins = h('div.seg.whole');
  let trust = ''; // the fingerprint somebody has said yes to in this window
  const paint = () => {
    const smb = how.kind === 'smb', ways = smb ? [['password', 'Name and password'], ['guest', 'Guest']] : [['password', 'Password'], ['key', 'Key']];
    if (!ways.some(([k]) => k === how.login)) how.login = 'password';
    const row = (el, all, key) => el.replaceChildren(...all.map(([k, text]) => h('button', { type: 'button', class: how[key] === k ? 'on' : '', 'aria-pressed': String(how[key] === k), onclick: () => { how[key] = k; paint(); } }, text)));
    row(kinds, [['smb', 'Shared folders'], ['sftp', 'SFTP']], 'kind'); row(logins, ways, 'login');
    userF.hidden = how.login === 'guest'; passF.hidden = how.login !== 'password'; user.required = !userF.hidden;
    password.placeholder = old && s.login === 'password' && s.kind === how.kind ? 'As it was' : '';
    port.placeholder = String(normal()); dir.placeholder = smb ? 'All shared folders' : 'Where the login begins';
    hint.textContent = how.login === 'guest' ? 'You see what the server shows to everybody in your network.' : how.login === 'key' ? 'Attic makes a key, and you put a line with it on the server. Then no password is stored here.' : smb ? 'The name and password of a user on that server. They are stored encrypted, and Attic only reads there.' : 'The login you use for SSH. It is stored encrypted, and Attic only reads there.';
    send.textContent = how.login === 'key' && !(old && s.login === 'key') ? 'Go on' : old ? 'Save and connect' : 'Connect';
  };
  // what is typed says which one is meant
  host.addEventListener('input', () => { const k = /^(smb|cifs):|^\\\\/i.test(host.value.trim()) ? 'smb' : /^(sftp|ssh):/i.test(host.value.trim()) ? 'sftp' : how.kind; if (k !== how.kind) { how.kind = k; paint(); } });
  paint();
  return dialog(old ? s.name : 'Connect to a server', (close) => h('form', { onsubmit: async (e) => {
    e.preventDefault();
    if (send.disabled) return;
    send.disabled = true; send.textContent = 'Connecting…'; wrong.hidden = true;
    const said = { kind: how.kind, login: how.login, name: name.value, host: host.value, port: Number(port.value) || 0, user: user.value, dir: dir.value, connect: how.login !== 'key', trust };
    if (password.value && how.login === 'password') said.password = password.value;
    try {
      for (;;) {
        try {
          const got = await (old ? put(`/api/servers/${s.id}`, said) : post('/api/servers', said));
          return close({ ...s, ...got });
        } catch (err) {
          if (err.code !== 'stranger' || !err.params.mark || err.params.mark === said.trust) throw err;
          if (!await trusted(host.value.trim().replace(/^.*:\/\/(.*@)?/, ''), err.params)) return;
          said.trust = trust = err.params.mark;
        }
      }
    } catch (err) {
      if (err.code !== 'cancelled') { wrong.textContent = err.message; wrong.hidden = false; }
      (err.code === 'badlogin' || err.code === 'needpassword' ? password : err.code === 'user' ? user : host).focus();
    } finally { send.disabled = false; paint(); }
  } }, wrong, hostF, h('div.field', h('span', 'Connect over'), kinds), h('div.field', h('span', 'Sign in with'), logins), userF, passF, hint,
  h('details.more', { open: old && !!(s.dir || port.value) }, h('summary', 'More'), h('div.two', dirF, portF), nameF),
  h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), send)));
}
const newOne = act(async () => {
  const s = await edit();
  if (!s) return;
  if (s.login !== 'key' || await keyWindow(s) && await connect(s)) go('servers', String(s.id)); else if (location.hash === '#/servers') await show(); else go('servers');
});
const change = async (s, login) => {
  const n = await edit(login ? { ...s, login } : s);
  if (!n) return;
  if (n.login === 'key' && (n.public !== s.public || n.host !== s.host || n.port !== s.port)) { if (await keyWindow(n)) await connect(n); }
  await show();
};
const actions = (s, here) => [['gear', 'Change', () => change(s)], s.login === 'key' && ['key', 'Show the key', () => keyWindow(s).then((yes) => yes && connect(s)).then((ok) => ok && show())],
  s.login === 'key' && ['key', 'Make a new key', async () => { if (!await sure('Make a new key?', 'The one that is on the server now stops working for Attic. Take it out of authorized_keys there.', 'Make a new key')) return; Object.assign(s, await post(`/api/servers/${s.id}/key`, {})); if (await keyWindow(s)) await connect(s); await show(); }],
  here && ['lock', 'Close it', async () => { await post(`/api/servers/${s.id}/close`, {}); go('servers'); }], null,
  ['trash', 'Remove', async () => { if (await sure(`Remove “${s.name}”?`, `Attic forgets the server${s.login === 'key' ? ' and its key' : s.login === 'password' ? ' and its password' : ''}. Nothing changes on the server itself${s.login === 'key' ? '; you can take the line out of authorized_keys there' : ''}.`, 'Remove', { danger: true })) { await del(`/api/servers/${s.id}`); if (here) go('servers'); else await show(); } }, true]].filter((x) => x !== undefined && x !== false);

export async function page([id, ...rest]) {
  let items;
  try { ({ items } = await get('/api/servers')); } catch (e) { if (e.code === 'away' || e.code === 'noservers') return [h('div.head', h('h1', 'Servers')), empty(...(e.code === 'away' ? AWAY : ['server', 'Servers are turned off here', '']))]; throw e; }
  const addOne = h('button.btn', { class: id ? 'ghost' : 'primary', onclick: newOne }, icon('plus'), 'Add server');
  if (!id) {
    if (!items.length) return [h('div.head', h('h1', 'Servers')), empty('server', 'Grab a file from your server', 'Attic can look into the shared folders of a server, a NAS or a computer, or connect over SFTP. You can download from there and copy into Attic. It only reads.', h('button.btn.primary.pill', { onclick: newOne }, icon('plus'), 'Connect to a server'))];
    return [h('div.head', h('div', h('h1', 'Servers'), h('p', 'Shared folders and SFTP. Nothing on them can be changed from here.')), addOne),
      h('div.panel', items.map((s) => h('div.r.server', h('a.n', { href: to('servers', String(s.id)) }, h('span.ic.k-server', icon('server')), h('div', h('span.name', s.name), h('small', place(s)))), h('span', s.open ? h('span.badge.ok', icon('check'), 'Open') : !s.used && h('span.badge.warn', 'Not connected yet')), h('span', s.used ? when(s.used) : ''), h('button.icon-btn', { 'aria-label': `What to do with ${s.name}`, onclick: (e) => menu(e.currentTarget, actions(s)) }, icon('more')))))];
  }
  const s = items.find((x) => String(x.id) === id);
  if (!s) return empty('server', 'This server isn’t here any more', '', h('a.btn.ghost', { href: to('servers') }, 'Servers'));
  const path = rest.join('/'), address = (p) => `/api/servers/${s.id}/files?path=${encodeURIComponent(p)}`;
  const again = async (e) => { if (e.code !== 'closed' && e.code !== 'stranger') throw e; if (!await connect(s)) throw e; };
  /** Asks, and opens the server first if it isn't. */
  const asked = async (f) => { try { return await f(); } catch (e) { await again(e); return f(); } };
  const crumb = h('div.crumbs', h('a', { href: to('servers') }, 'Servers'), [s.name, ...path.split('/').filter(Boolean)].flatMap((name, n, all) => [icon('chev'), n === all.length - 1 ? h('b', name) : h('a', { href: to('servers', id, ...all.slice(1, n + 1)) }, name)]));
  let got;
  try { got = await asked(() => get(address(path))); } catch (e) {
    return [crumb, h('div.head', h('h1', s.name), h('div.btns', h('button.btn.ghost', { onclick: (ev) => menu(ev.currentTarget, actions(s)) }, icon('gear'), 'Edit'))),
      ['cancelled', 'closed', 'stranger'].includes(e.code) ? empty('lock', 'It’s closed', 'Attic asks whether it is you before it opens a server.', h('button.btn.primary.pill', { onclick: act(async () => { if (await connect(s)) await show(); }) }, 'Open it'))
        : empty(e.code === 'gone' ? 'folder' : 'warn', e.message, e.code === 'noserver' ? place(s) : e.code === 'notallowed' && s.login === 'guest' ? 'Guests can’t look in there. Somebody with a name and a password may be able to.' : '',
          e.code === 'notallowed' && s.login === 'guest' && h('button.btn.primary', { onclick: act(() => change(s, 'password')) }, 'Sign in there'), path && h('a.btn.ghost', { href: to('servers', id) }, 'Back to the top'), h('button.btn.ghost', { onclick: act(show) }, 'Try again'))];
  }
  const list = got.items.map((i) => ({ ...i, far: s.id })), order = sorting(list);
  const still = (f) => asked(async () => { if (!(await get('/api/servers')).items.find((x) => x.id === s.id)?.open) { const e = new Error('closed'); e.code = 'closed'; throw e; } return f(); });
  const download = (some) => still(() => {
    if (some.length === 1 && !some[0].folder) return save(rawUrl(some[0], 'download=1'));
    const url = `/api/servers/${s.id}/zip?${some.map((i) => `path=${encodeURIComponent(i.path)}`).join('&')}`;
    return url.length > 7000 ? toast('That is too much for one ZIP. Download the folder they are in.', { bad: true }) : save(url);
  });
  const bring = async (some) => {
    const at = await pick('Copy to', 'Copy here');
    if (!at) return;
    await asked(() => post(`/api/servers/${s.id}/copy`, { paths: some.map((i) => i.path), to: at }));
    watch();
  };
  const open = (i, all) => (i.folder ? go('servers', id, ...i.path.split('/')) : ['image', 'video', 'audio', 'pdf', 'code', 'text'].includes(kind(i)[0]) || i.size < 100000 ? still(() => view(i, all.filter((x) => !x.folder))) : fileMenu(null, i, all));
  const fileMenu = (at, i, all, toggle) => (at ? menu(at, [i.folder ? ['folder', 'Open', () => open(i, all)] : ['eye', 'Open', () => still(() => view(i, all.filter((x) => !x.folder)))], ['down', i.folder ? 'Download as ZIP' : 'Download', () => download([i])], ['inbox', 'Copy to Attic', () => bring([i])], toggle && ['check', 'Select', toggle]].filter(Boolean))
    : dialog(i.name, (close) => [h('p.dialog-text', `${size(i.size)} · ${when(i.time)}`), h('div.modal-actions', h('button.btn.ghost', { onclick: act(async () => { close(); await download([i]); }) }, icon('down'), 'Download'), h('button.btn.primary', { onclick: act(async () => { close(); await bring([i]); }) }, icon('inbox'), 'Copy to Attic'))]));
  return [crumb, h('div.head', h('div', h('h1.with-badges', path ? path.split('/').pop() : s.name, h('span.badge.ok', icon('check'), 'Connected'), h('span.badge', icon('eye'), 'Read only'))),
    h('div.btns', h('button.btn.ghost', { onclick: (e) => menu(e.currentTarget, [...(path || s.dir || s.kind !== 'smb' ? [['down', 'Download everything here', () => download([{ path, folder: true }])], ['inbox', 'Copy everything here', () => bring([{ path, folder: true }])], null] : []), ...actions(s, true)]) }, icon('gear'), 'Edit'), addOne)),
  !path && h('section.panel.note', h('span.ic.k-server', icon('lock')), h('div', h('b', s.kind === 'smb' ? place(s) : `SFTP to ${place(s)}`), h('small', `Nothing here can be changed or deleted from Attic. ${KEEPS[s.login]}`))),
  list.length ? listing(order.items, { ...order, own: { still: true, open, menu: fileMenu, bar: (some) => [['down', 'Download', () => download(some)], ['inbox', 'Copy to Attic', () => bring(some)]] } }) : empty('folder', 'This folder is empty', ''),
  got.left > 0 && h('p.d.after', `${many(got.left, 'thing')} can’t be shown: links that lead nowhere, or names Attic can’t use.`)].filter(Boolean);
}

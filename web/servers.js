// Servers: looking at files on another server over SFTP, downloading them and copying them into Attic.
import { h, icon, get, post, put, del, size, when, many, toast, act, dialog, sure, menu, empty, copyText, save, rawUrl, kind } from './lib.js';
import { to, go, show } from './app.js';
import { listing, pick, sorting } from './files.js';
import { view } from './view.js';
import { watch } from './upload.js';

const place = (s) => `${s.user}@${s.host}${s.port === 22 ? '' : `:${s.port}`}`;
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

/** Connects. Whatever has to be asked on the way is asked here; false: somebody stopped. */
async function connect(s) {
  let trust = '', asked = false;
  for (;;) {
    try { await post(`/api/servers/${s.id}/open`, { trust }); return true; } catch (e) {
      if (e.code === 'nologin') { if (!await keyWindow(s, true)) return false; continue; }
      if (e.code === 'nokey') {
        if (!await sure('The key can’t be read any more', 'The file with which Attic encrypts its keys is another one now. Attic can make a new key, which you then put on the server.', 'Make a new key')) return false;
        Object.assign(s, await post(`/api/servers/${s.id}/key`, {}));
        if (!await keyWindow(s)) return false;
        continue;
      }
      if (e.code !== 'stranger' || !e.params.mark || (asked && e.params.mark === trust)) throw e;
      const { mark, known } = e.params, yes = await dialog(known ? 'This is not the server it was' : 'Is this your server?', (close) => [
        known ? h('p.dialog-text.warn', `${s.host} shows another fingerprint than before. If you have set the server up again, that is why. If you haven’t, somebody may be pretending to be your server: don’t go on.`)
          : h('p.dialog-text', `${s.host} answers with this fingerprint. If you want to be sure that nobody is in between, compare it with what the server says itself:`),
        h('div.marks', known && h('div', h('small', 'Before'), h('code', known)), h('div', known && h('small', 'Now'), h('code', mark))),
        h('p.dialog-text', h('small', 'On the server: '), h('code', 'ssh-keyscan localhost | ssh-keygen -lf -')),
        h('div.modal-actions', h('button.btn.ghost', { onclick: () => close() }, 'Stop'), h('button.btn', { class: known ? 'danger' : 'primary', onclick: () => close(true) }, known ? 'I know why. Trust the new one' : 'Yes, that’s my server'))]);
      if (!yes) return false;
      trust = mark; asked = true;
    }
  }
}

async function edit(s) {
  const field = (label, value, more = {}) => { const i = h('input', { value: String(value ?? ''), autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', maxlength: '255', ...more }); return [i, h('label.field', h('span', label), i)]; };
  const [host, hostF] = field('Address', s?.host, { autofocus: !s, required: true, placeholder: '192.168.1.10 or a name' }), [port, portF] = field('Port', s?.port ?? 22, { type: 'number', min: '1', max: '65535', inputmode: 'numeric' }), [user, userF] = field('Login', s?.user, { required: true });
  const [name, nameF] = field('Name', s?.name, { placeholder: 'Home server', maxlength: '100', autocapitalize: 'sentences' }), [dir, dirF] = field('Folder to begin in', s?.dir, { placeholder: 'Where the login begins', maxlength: '4000' });
  return dialog(s ? s.name : 'Add a server', (close) => h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => {
    const said = { name: name.value, host: host.value, port: Number(port.value) || 22, user: user.value, dir: dir.value };
    close(s ? { ...s, ...said, ...await put(`/api/servers/${s.id}`, said) } : { ...said, name: said.name || said.host, ...await post('/api/servers', said) });
  })({ currentTarget: e.submitter }); } },
  !s && h('p.dialog-text', 'Attic connects over SFTP, which every server with SSH has. It only ever reads there.'),
  h('div.two', hostF, portF), userF, nameF, dirF, h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', s ? 'Save' : 'Go on'))));
}
const newOne = act(async () => {
  const s = await edit();
  if (!s) return;
  if (await keyWindow(s) && await connect(s)) go('servers', String(s.id)); else if (location.hash === '#/servers') await show(); else go('servers');
});
const actions = (s, here) => [['gear', 'Change', async () => { if (await edit(s)) await show(); }], ['key', 'Show the key', () => keyWindow(s).then((yes) => yes && connect(s)).then((ok) => ok && show())],
  ['key', 'Make a new key', async () => { if (!await sure('Make a new key?', 'The one that is on the server now stops working for Attic. Take it out of authorized_keys there.', 'Make a new key')) return; Object.assign(s, await post(`/api/servers/${s.id}/key`, {})); if (await keyWindow(s)) await connect(s); await show(); }],
  here && ['lock', 'Close it', async () => { await post(`/api/servers/${s.id}/close`, {}); go('servers'); }], null,
  ['trash', 'Remove', async () => { if (await sure(`Remove “${s.name}”?`, 'Attic forgets the server and its key. Nothing changes on the server itself; you can take the line out of authorized_keys there.', 'Remove', { danger: true })) { await del(`/api/servers/${s.id}`); if (here) go('servers'); else await show(); } }, true]].filter((x) => x !== undefined && x !== false);

export async function page([id, ...rest]) {
  let items;
  try { ({ items } = await get('/api/servers')); } catch (e) { if (e.code === 'away' || e.code === 'noservers') return [h('div.head', h('h1', 'Servers')), empty(...(e.code === 'away' ? AWAY : ['server', 'Servers are turned off here', '']))]; throw e; }
  const addOne = h('button.btn', { class: id ? 'ghost' : 'primary', onclick: newOne }, icon('plus'), 'Add server');
  if (!id) {
    if (!items.length) return [h('div.head', h('h1', 'Servers')), empty('server', 'Grab a file from your server', 'Attic can look into another server over SFTP, download from there and copy into Attic. It only reads.', h('button.btn.primary.pill', { onclick: newOne }, icon('plus'), 'Add server'))];
    return [h('div.head', h('div', h('h1', 'Servers'), h('p', 'Over SFTP. Nothing on them can be changed from here.')), addOne),
      h('div.panel', items.map((s) => h('div.r.server', h('a.n', { href: to('servers', String(s.id)) }, h('span.ic.k-server', icon('server')), h('div', h('span.name', s.name), h('small', place(s)))), h('span', s.open ? h('span.badge.ok', icon('check'), 'Open') : !s.mark && h('span.badge.warn', 'Not connected yet')), h('span', s.used ? when(s.used) : ''), h('button.icon-btn', { 'aria-label': `What to do with ${s.name}`, onclick: (e) => menu(e.currentTarget, actions(s)) }, icon('more')))))];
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
      ['cancelled', 'closed', 'stranger'].includes(e.code) ? empty('lock', 'It’s closed', 'Attic asks for your passkey before it opens a server.', h('button.btn.primary.pill', { onclick: act(async () => { if (await connect(s)) await show(); }) }, 'Open it'))
        : empty(e.code === 'gone' ? 'folder' : 'warn', e.message, e.code === 'noserver' ? place(s) : '', path && h('a.btn.ghost', { href: to('servers', id) }, 'Back to the top'), h('button.btn.ghost', { onclick: act(show) }, 'Try again'))];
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
    h('div.btns', h('button.btn.ghost', { onclick: (e) => menu(e.currentTarget, [['down', 'Download everything here', () => download([{ path, folder: true }])], ['inbox', 'Copy everything here', () => bring([{ path, folder: true }])], null, ...actions(s, true)]) }, icon('gear'), 'Edit'), addOne)),
  !path && h('section.panel.note', h('span.ic.k-server', icon('lock')), h('div', h('b', `SFTP to ${place(s)}`), h('small', 'Nothing here can be changed or deleted from Attic. The key is stored encrypted and is never shown.'))),
  list.length ? listing(order.items, { ...order, own: { still: true, open, menu: fileMenu, bar: (some) => [['down', 'Download', () => download(some)], ['inbox', 'Copy to Attic', () => bring(some)]] } }) : empty('folder', 'This folder is empty', ''),
  got.left > 0 && h('p.d.after', `${many(got.left, 'thing')} can’t be shown: links that lead nowhere, or names Attic can’t use.`)].filter(Boolean);
}

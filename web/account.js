// Somebody's own account, and for owners the people who live here.
import { h, icon, get, post, put, del, size, when, since, exact, dialog, sure, act, toast, menu, quick, copyText, remember } from './lib.js';
import { me, show, refreshMe, start, status } from './app.js';
import { makeKey, hasKeys, viaProvider } from './passkey.js';
import { codeBox, secret } from './door.js';
import { keysCard } from './keys.js';
import { phoneCard, inApp } from './phone.js';

/** From home over to the address for everywhere, still signed in, to make a passkey there. */
export const goOver = async () => { location.href = (await post('/api/over', {})).go; };
async function newPassword() {
  const word = secret('New password', { autofocus: true, autocomplete: 'new-password', minlength: '10' }, 'At least 10 characters. A few words are easy to remember and hard to guess.');
  if (await dialog('Your password', (close) => h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => { await put('/api/password', { password: word.input.value }); close(true); })({ currentTarget: e.submitter }); } }, word.el, h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', 'Save'))))) { toast('Your new password works from now on'); await show(); }
}

export async function account() {
  const [ways, { items: devices }, keys] = await Promise.all([get('/api/ways'), get('/api/devices'), keysCard()]);
  const topic = h('input', { value: me.topic, maxlength: '64', autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', placeholder: 'No notifications' });
  const name = h('input', { value: me.name, maxlength: '60', autocomplete: 'name' });
  const drop = (text, url, done = show) => act(async () => { if (await sure(text, 'You can’t use it to sign in any more.', 'Remove', { danger: true })) { await del(url); await done(); } });
  const theme = remember('theme') || 'light';
  const paint = (t) => { remember('theme', t); const dark = t === 'dark' || (t === 'auto' && matchMedia('(prefers-color-scheme: dark)').matches); document.documentElement.dataset.theme = dark ? 'dark' : 'light'; document.getElementById('themeColor').content = dark ? '#0f1420' : '#f5f6fa'; show(); };
  return [h('div.head', h('h1.same', 'Account'), !inApp && h('button.btn.ghost', { onclick: act(async () => { await post('/api/signout', {}); history.replaceState(null, '', '#/'); await start(); }) }, icon('out'), 'Sign out')),
    h('div.cards', h('section.panel.card', h('h2', 'You'), h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => { await put('/api/me', { name: name.value }); await refreshMe(); toast('Saved'); })({ currentTarget: e.submitter }); } }, h('label.field', h('span', 'Name'), name), h('div.modal-actions', h('button.btn.primary', 'Save'))),
      !inApp && h('div.opt', h('div', h('b', 'Look')), h('div.seg', { style: { flex: 'none' } }, [['light', 'Light'], ['dark', 'Dark'], ['auto', 'Auto']].map(([k, n]) => h('button', { class: theme === k ? 'on' : '', onclick: () => paint(k) }, icon(k), n))))),
    h('section.panel.card', h('h2', 'Signing in'), h('p', 'Keep at least two ways, so that a lost phone doesn’t lock you out.'),
      ways.passkeys.map((k) => h('div.opt', icon('key'), h('div', h('b', k.name), h('small', `Added ${since(k.created)}${k.used ? ` · used ${since(k.used)}` : ''}`)), h('button.icon-btn', { 'aria-label': 'Remove', onclick: drop('Remove this passkey?', `/api/passkeys/${k.id}`) }, icon('trash')))),
      ways.sideDoor && h('div.opt', icon('lock'), h('div', h('b', 'Password'), h('small', ways.password ? 'It works only at home, by the address of the server.' : 'You have none. It would let you in at home, by the address of the server.')), h('button.btn.ghost.small', { onclick: act(newPassword) }, ways.password ? 'Change' : 'Choose one'), ways.password && ways.passkeys.length > 0 && h('button.icon-btn', { 'aria-label': 'Remove the password', onclick: drop('Remove your password?', '/api/password') }, icon('trash'))),
      status.address && !inApp && h('div.opt', icon('server'), h('div', h('b', 'From anywhere'), h('small', `At ${status.address.replace('https://', '')} you come in with a passkey.`)), h('button.btn.ghost.small', { onclick: act(goOver) }, 'Go there')),
      status.provider && h('div.opt', icon('user'), h('div', h('b', status.provider), h('small', ways.linked ? 'Connected' : 'Not connected')), ways.linked ? h('button.icon-btn', { 'aria-label': 'Disconnect', onclick: drop(`Disconnect ${status.provider}?`, '/api/provider') }, icon('trash')) : !inApp && h('button.btn.ghost.small', { onclick: act(() => viaProvider('link')) }, 'Connect')),
      h('div.opt', icon('warn'), h('div', h('b', 'Recovery code'), h('small', 'For the day nothing else gets you in. A new one replaces the old one.')), h('button.btn.ghost.small', { onclick: act(async () => { const { recovery } = await post('/api/recovery', {}); await dialog('Your recovery code', (close) => [h('p.dialog-text', 'It is shown only now. Put it into your password manager, or write it down.'), h('div', { style: { 'margin-top': '14px' } }, codeBox(recovery)), h('div.modal-actions', h('button.btn.primary', { onclick: () => close() }, 'I have put it away'))]); }) }, 'New code')),
      inApp && status.passkeys ? h('p', 'A passkey is added on the website, in the browser of the device it is for.') : status.passkeys && hasKeys() && h('div.modal-actions', h('button.btn.primary', { onclick: act(async () => { await makeKey('/api/passkeys/start', '/api/passkeys/finish'); toast('This device has a passkey now'); await show(); }) }, icon('plus'), 'Add a passkey'))),
    h('section.panel.card', h('h2', 'Notifications'), h('p', `Attic tells your phone when a link is opened or files arrive, with the app ntfy (${me.ntfy.replace(/^https?:\/\//, '')}). Make up a topic nobody guesses, and subscribe to it in the app.`),
      h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => { await put('/api/notify', { topic: topic.value.trim() }); await refreshMe(); toast(topic.value.trim() ? 'Saved. A notification is on its way.' : 'No notifications any more'); })({ currentTarget: e.submitter }); } }, h('label.field', h('span', 'Topic'), topic), h('div.modal-actions', h('button.btn.primary', 'Save')))),
    h('section.panel.card', h('h2', 'Devices'), h('p', 'Where you are signed in. After 30 days without use a device is signed out by itself.'),
      devices.map((d) => h('div.opt', icon(/iPhone|iPad|Android/.test(d.name) ? 'phone' : 'server'), h('div', h('b', d.name), h('small', { title: exact(d.created) }, `${d.this ? 'This device' : when(d.seen)} · ${d.ip}`)), !d.this && h('button.btn.ghost.small', { onclick: act(async () => { await del(`/api/devices/${d.id}`); await show(); }) }, 'Sign out'))),
      devices.length > 1 && h('div.modal-actions', h('button.btn.ghost', { onclick: act(async () => { await del('/api/devices'); await show(); toast('All other devices are signed out'); }) }, 'Sign out all others'))),
    phoneCard(), keys), h('p.d', `Attic ${status.version}`)];
}

const GB = 1e9;
const roles = (now) => h('select', h('option', { value: 'person', selected: now !== 'owner' }, 'Person: their own files and Shared'), h('option', { value: 'owner', selected: now === 'owner' }, 'Owner: also people and settings'));
const room = (now) => h('input', { type: 'number', min: '0', step: 'any', inputmode: 'decimal', value: now ? String(now / GB) : '', placeholder: 'No limit' });
const bytesOf = (input) => Math.round((Number(input.value) || 0) * GB);

async function invite() {
  const made = await dialog('Invite somebody', (close) => {
    const name = h('input', { autofocus: true, required: true, maxlength: '60', autocomplete: 'off' }), role = roles(), quota = room();
    return h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => close(await post('/api/invites', { name: name.value, role: role.value, quota: bytesOf(quota) })))({ currentTarget: e.submitter }); } }, h('label.field', h('span', 'Name'), name), h('label.field', h('span', 'Role'), role), h('label.field', h('span', 'Room in GB'), quota),
      h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', 'Make the invitation')));
  });
  if (!made) return;
  await dialog('The invitation', (close) => [h('p.dialog-text', `Send them this link. It works once, for a week${status.linksAtHome ? ', only in your network at home' : ''}, and is shown only now.`), h('div.copy', { style: { 'margin-top': '14px' } }, h('span', made.link), h('button.btn.primary', { onclick: act(() => copyText(made.link)) }, 'Copy')), h('div.modal-actions', h('button.btn.ghost', { onclick: () => close() }, 'Done'))]);
  await show();
}
async function change(p) {
  const yes = await dialog(p.name, (close) => {
    const role = roles(p.role), quota = room(p.quota), off = h('input.sw', { type: 'checkbox', checked: p.disabled });
    return h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => { await put(`/api/people/${p.id}`, { role: role.value, quota: bytesOf(quota), disabled: off.checked }); close(true); })({ currentTarget: e.submitter }); } }, h('label.field', h('span', 'Role'), role), h('label.field', h('span', 'Room in GB'), quota),
      h('label.opt', h('div', h('b', 'Turned off'), h('small', 'They are signed out and can’t come in. Their files stay.')), off), h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', 'Save')));
  });
  if (yes) await show();
}
export async function people() {
  const all = await get('/api/people');
  return [h('div.head', h('div', h('h1.same', 'People'), h('p', `${size(all.free)} free of ${size(all.total)} · ${size(all.shared)} in Shared`)), h('button.btn.primary', { onclick: act(invite) }, icon('plus'), 'Invite')),
    h('section.panel.card.pairs', all.people.map((p) => h('div.opt', h('span.ava', [...p.name][0].toUpperCase()), h('div', h('b', p.name, p.you && ' (you)'), h('small', `${size(p.used)}${p.quota ? ` of ${size(p.quota)}` : ''} · folder “${p.folder}” · ${p.seen ? `here ${since(p.seen)}` : 'not signed in'}`)), p.disabled ? h('span.badge.warn', 'Off') : p.role === 'owner' && h('span.badge', 'Owner'),
      quick(p.name, (at) => menu(at, [['edit', 'Change', () => change(p)], !p.you && ['trash', 'Remove', async () => { if (await sure(`Remove ${p.name}?`, `${p.name} can’t come in any more. The folder “${p.folder}” stays on the disk; only you, on the server itself, can delete it.`, 'Remove', { danger: true })) { await del(`/api/people/${p.id}`); await show(); } }, true]]))))),
    all.invites.length > 0 && h('section.panel.card.pairs', h('h2', 'Invitations'), all.invites.map((i) => h('div.opt', icon('link'), h('div', h('b', i.name), h('small', `Works until ${exact(i.expires)}`)), h('button.btn.ghost.small', { onclick: act(async () => { await del(`/api/invites/${i.id}`); await show(); }) }, 'Withdraw'))))].filter(Boolean);
}

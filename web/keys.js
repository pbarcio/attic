// Keys for apps: what a script, Claude or a computer that opens Attic like a disk shows instead of a passkey.
import { h, icon, get, post, del, when, exact, sure, act, toast, copyText, dialog, menu } from './lib.js';
import { show } from './app.js';
import { pick, placeName } from './files.js';

const MAY = { look: 'Look and download', change: 'Also add, change and throw away', share: 'Also make links' };
const line = (text) => h('div.copy.key', h('span', text), h('button.btn.primary', { type: 'button', onclick: act(() => copyText(text)) }, 'Copy'));
const part = (title, open, ...kids) => h('details.more', { open }, h('summary', title), ...kids);
const p = (...text) => h('p.dialog-text', ...text);

/** How to get in with a key. key is only known right after it was made. */
function ways(key) {
  const at = location.origin, k = key || 'YOUR-KEY';
  return [
    part('Claude and other assistants', false, p('Attic speaks MCP. In Claude Code this line is enough; other programs want the address and the header in it. Claude then finds and reads files and pages, and writes them if the key may.'), line(`claude mcp add --transport http attic ${at}/mcp --header "Authorization: Bearer ${k}"`), p(h('a', { href: '#/help/mcp', target: '_blank' }, 'Claude Desktop, Cursor and others, and what the tools can do'))),
    part('A Mac, as a disk', false, p('In the Finder: Go, Connect to Server. Any name will do; the password is the key.'), line(`${at}/dav/`)),
    part('Windows and other programs', false, p('Every program that speaks WebDAV can use this address, such as Cyberduck, WinSCP, rclone or a scanner. Any name will do; the password is the key. Windows’ own “Map network drive” works too, but stops at files over 50 MB.'), line(`${at}/dav/`)),
    part('Scripts', false, p('Put a file into Attic:'), line(`curl -T report.pdf -H "Authorization: Bearer ${k}" "${at}/api/raw?space=mine&path=Reports/report.pdf&how=replace&folders=1"`), p('And get one:'), line(`curl -OJ -H "Authorization: Bearer ${k}" "${at}/api/raw?space=mine&path=Reports/report.pdf"`), p('What else there is: ', h('a', { href: '#/help/api', target: '_blank' }, 'how it works'), ' and ', h('a', { href: '#/help/reference', target: '_blank' }, 'all addresses'), '.')),
  ];
}
const howTo = (key) => dialog(key ? 'The new key' : 'What a key opens', (close) => [
  key && [p('It is shown only now. Whoever has it can do what it may, so treat it like a password.'), h('div', { style: { margin: '14px 0' } }, line(key))],
  ways(key), h('div.modal-actions', h('button.btn.primary', { onclick: () => close() }, key ? 'I have put it away' : 'Close'))]);

async function make() {
  let only = null;
  const made = await dialog('A key for an app', (close) => {
    const name = h('input', { autofocus: true, required: true, maxlength: '60', autocomplete: 'off', placeholder: 'Claude, scanner, backup script …' });
    const may = h('select', Object.entries(MAY).map(([k, text]) => h('option', { value: k }, text))), days = h('select', [[0, 'Until I remove it'], [7, 'For a week'], [30, 'For 30 days'], [365, 'For a year']].map(([n, text]) => h('option', { value: String(n) }, text)));
    const home = h('input.sw', { type: 'checkbox' }), place = h('small', 'My files and Shared'), all = h('button.btn.ghost.small', { type: 'button', hidden: true, onclick: () => { only = null; place.textContent = 'My files and Shared'; all.hidden = true; } }, 'Everything');
    const choose = h('button.btn.ghost.small', { type: 'button', onclick: act(async () => { const at = await pick('Only this folder', 'Choose it'); if (!at) return; only = at; place.textContent = `Only ${at.path || placeName({ ...at, path: 'x' })}`; all.hidden = false; }) }, 'One folder');
    return h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => close(await post('/api/keys', { name: name.value, may: may.value, home: home.checked, days: Number(days.value), ...(only && { in: only }) })))({ currentTarget: e.submitter }); } },
      h('label.field', h('span', 'What is it for?'), name), h('label.field', h('span', 'What may it do?'), may), h('label.field', h('span', 'How long does it work?'), days),
      h('div.opt', h('div', h('b', 'Where'), place), all, choose), h('label.opt', h('div', h('b', 'Only from home'), h('small', 'From your own network or over your VPN, and from nowhere else')), home),
      h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', 'Make the key')));
  });
  if (!made) return;
  await howTo(made.key);
  await show();
}

export async function keysCard() {
  const { items } = await get('/api/keys'), now = Date.now() / 1000;
  const about = (k) => [MAY[k.may.at(-1)], k.space && `only ${k.path || (k.space === 'mine' ? 'My files' : 'Shared')}`, k.home && 'only from home', k.expires && k.expires > now && `until ${exact(k.expires)}`].filter(Boolean).join(' · ');
  const drop = async (k) => { if (await sure(`Remove the key “${k.name}”?`, 'What uses it can’t get in any more, from this moment on.', 'Remove', { danger: true })) { await del(`/api/keys/${k.id}`); toast('The key doesn’t work any more'); await show(); } };
  return h('section.panel.card', h('h2', 'Keys for apps'), h('p', 'So that Claude, a script or the Finder can get at your files without your passkey. You say what each key may do, and take it back whenever you like. “Sign out all others” leaves them alone.'),
    items.map((k) => h('div.opt', icon('key'), h('div', h('b', k.name), h('small', about(k)), h('small', k.seen ? `Used ${when(k.seen).toLowerCase()} · ${k.ip}` : 'Not used yet')), k.expires > 0 && k.expires <= now && h('span.badge.warn', 'Ended'),
      h('button.icon-btn', { 'aria-label': `What to do with ${k.name}`, onclick: (e) => menu(e.currentTarget, [['link', 'How to connect', () => howTo()], ['trash', 'Remove', () => drop(k), true]]) }, icon('more')))),
    h('div.modal-actions', items.length > 0 && h('button.btn.ghost', { onclick: () => howTo() }, 'How to connect'), h('button.btn.primary', { onclick: act(make) }, icon('plus'), 'Make a key')));
}

// For owners: is this server set up well, and how is it?
import { h, icon, get, put, size, when, since, exact, many, act, toast, dialog, sure, Trouble } from './lib.js';
import { to, start, show } from './app.js';
import { goOver } from './account.js';

const code = (t) => h('code', t);
/** One thing that was looked at. state: ok, bad (do something about it) or tip (good to know). */
const line = (state, title, ...text) => h('div.opt.check', { class: state }, icon({ ok: 'check', bad: 'warn', tip: 'idea' }[state]), h('div', h('b', title), h('small', ...text)));

const LANGS = { eng: 'English', deu: 'German', fra: 'French', spa: 'Spanish', ita: 'Italian', por: 'Portuguese', nld: 'Dutch' };

/** Finding files by what is in them: how far it is, and what else than text it reads. */
function reading(r) {
  let set = { scans: r.scans, langs: [...r.langs] };
  const state = h('div'), choices = h('div.seg'), langs = h('div.opt.wrap');
  const save = async (next) => { await put('/api/system/reading', next); set = next; draw(); toast('Saved'); };
  const draw = () => {
    state.replaceChildren(line(r.left || r.scansLeft ? 'tip' : 'ok', 'Files are found by what is in them', r.files ? `${many(r.files, 'file')} read, which takes ${size(r.bytes)} beside the database.` : 'Text, PDFs and office files are read a little while after they have come.',
      r.left ? ` ${many(r.left, 'file')} to go.` : '', r.scansLeft ? ` ${many(r.scansLeft, 'scan or picture', 'scans and pictures')} to go, one after the other${r.rests ? '. It waits until there is more memory free' : ''}.` : ''));
    if (!r.can) return choices.replaceChildren(), langs.replaceChildren();
    choices.replaceChildren(...[['all', 'Scans and pictures'], ['pdf', 'Only scans'], ['none', 'Neither']].map(([k, n]) => h('button', { type: 'button', class: set.scans === k ? 'on' : '', 'aria-pressed': String(set.scans === k), onclick: act(() => set.scans !== k && save({ ...set, scans: k })) }, n)));
    langs.hidden = set.scans === 'none';
    langs.replaceChildren(h('div', h('b', 'Their languages'), h('small', 'Up to four. Each one takes a little more time and memory, and a change means that they are read again.')),
      h('div.chips', r.all.map((l) => h('button.chip', { type: 'button', class: set.langs.includes(l) ? 'on' : '', 'aria-pressed': String(set.langs.includes(l)), disabled: set.langs.includes(l) ? set.langs.length === 1 : set.langs.length >= 4,
        onclick: act(() => save({ ...set, langs: set.langs.includes(l) ? set.langs.filter((x) => x !== l) : [...set.langs, l] })) }, LANGS[l] || l))));
  };
  draw();
  return h('section.panel.card', h('h2', 'Searching in files'), state, r.can && h('div.opt.wrap', h('div', h('b', 'Read the words in'), h('small', 'A PDF from a scanner is only a picture of paper. Attic can read what is on it, and on photos and screenshots too: here on this server, and only when nothing else is to do.')), choices), langs);
}

/** The address for everywhere. It is entered at home, where a password always works: so nobody locks themselves out with it. */
function address(s) {
  if (s.fixed) return null;
  const bare = (u) => u.replace(/^https?:\/\//, ''), help = h('a.link', { href: to('help', 'running', 'An-address-for-everywhere') }, 'How to get one');
  const save = async (value) => {
    const send = (anyway) => put('/api/system/address', { address: value, anyway });
    try { await send(false); } catch (e) {
      if (!/^address(name|quiet|cert|guard|other)$/.test(e.code)) throw e;
      const yes = await dialog('That doesn’t lead here yet', (close) => [h('p.dialog-text', e.message), h('p.dialog-text', 'Some networks can’t reach their own address from inside. If it works on your phone without Wi-Fi, take it all the same.'),
        h('div.modal-actions', h('button.btn.ghost', { onclick: () => close(true) }, 'Take it all the same'), h('button.btn.primary', { onclick: () => close() }, 'Back'))]);
      if (!yes) return;
      await send(true);
    }
    await start(); // links look different from now on
    toast(value ? 'Attic has an address' : 'The address is gone');
  };
  const field = (now, more) => {
    const input = h('input', { value: now, placeholder: 'https://attic.example.com', inputmode: 'url', autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', required: true, 'aria-label': 'Address' });
    return h('form', { onsubmit: (e) => { e.preventDefault(); act(() => save(input.value))({ currentTarget: e.submitter }); } }, h('div.field', input), h('div.modal-actions', more, h('button.btn.primary', 'Check and save')));
  };
  if (!s.side) return h('section.panel.card', h('h2', 'Address'), h('div.opt', icon('server'), h('div', h('b', bare(s.address)), h('small', 'It is changed at home', s.homeAddress && [', at ', code(s.homeAddress)], '. There a name and a password open Attic, too.'))));
  if (!s.address) return h('section.panel.card', h('h2', 'Open it from anywhere'), h('p', 'So far Attic is there only in your network at home. With an address of its own, links work for everybody, the app works on the way, and a passkey replaces the password. ', help), field(''));
  const box = h('section.panel.card', h('h2', 'Address'), h('div.opt', icon('server'), h('div', h('b', bare(s.address)), h('small', 'From anywhere, with a passkey. Here at home your name and password go on working.')), h('button.btn.primary.small', { onclick: act(goOver) }, 'Go there')),
    h('div.modal-actions', h('button.btn.ghost', { onclick: act(async () => { if (await sure('Remove the address?', 'Links for others stop working, and so do the passkeys made there. At home everything stays as it is.', 'Remove', { danger: true })) await save(''); }) }, 'Remove'),
      h('button.btn.ghost', { onclick: () => { box.replaceWith(h('section.panel.card', h('h2', 'Another address'), h('p', 'Passkeys belong to the address: with another one everybody makes new ones, and links that were sent before stop working. ', help), field(s.address, h('button.btn.ghost', { type: 'button', onclick: act(show) }, 'Cancel')))); } }, 'Change')));
  return box;
}

export async function system() {
  const [s, b] = await Promise.all([get('/api/system'), get('/api/backup').catch(() => ({ on: false }))]), low = s.total > 0 && s.free / s.total < 0.05 && s.free < 5e10;
  const checks = [
    s.proxy ? line('bad', 'Attic doesn’t know who is asking', 'Something stands in front of it (', code(s.proxy), '), and everybody looks like that. Somebody who guesses passwords would lock out all others. Give Attic the setting ', code(`TRUSTED_PROXIES=${s.proxy}`), ', or the range it is in.')
      : s.mute ? line('bad', 'The proxy in front doesn’t say who is asking', 'It has to send the header ', code('X-Forwarded-For'), '. Without it everybody looks the same, and servers could be opened from anywhere.')
        : line('ok', 'Attic knows who is asking', `You come from ${s.you}, ${s.home ? 'which is at home or on your VPN' : 'which is out on the internet'}.`),
    s.address ? line('ok', 'People come in at', code(s.address), ` with ${[s.passkeys && 'a passkey', s.provider].filter(Boolean).join(' or ')}.`, !s.fixed && s.homeAddress && [' At home also at ', code(s.homeAddress), ' with a password.'])
      : line('ok', 'People come in only at home', s.homeAddress && ['At ', code(s.homeAddress), ', with a name and a password. '], 'Nobody from outside gets an answer.'),
    !s.address && !s.shareAddress ? null : s.shareAddress || s.sharePort ? line('ok', 'Share links have a door of their own', s.shareAddress ? [code(s.shareAddress), ' knows nothing but links.'] : [`Port ${s.sharePort} knows nothing but links. With `, code('SHARE_URL'), ' they get an address of their own too.']) : line('tip', 'Share links use the same address as you', 'If only the links should be reachable from the internet and the rest only from home, give them an address of their own. ', h('a', { href: to('help', 'running', 'Two-addresses') }, 'How')),
    s.root ? line('bad', 'Attic runs as root', 'It doesn’t need that. Start the container with ', code('--user 1000:1000'), ' or whoever the files belong to.') : null,
    s.caged ? line('ok', 'Previews are made in a locked room', 'The program that opens pictures and PDFs from others can’t see, change or reach anything else.') : line('ok', 'Previews are made in a locked room', 'The program that opens pictures and PDFs from others can’t change anything and has no network. With Landlock, which this system doesn’t have (Linux 5.13 or newer, and turned on), it couldn’t even see other files.'),
    low ? line('bad', 'The disk is nearly full', `${size(s.free)} of ${size(s.total)} are left.`) : line('ok', 'There is room', `${size(s.free)} of ${size(s.total)} are free.`),
    s.copied && Date.now() / 1000 - Math.max(s.copied, s.started) > 2 * 86400 ? line('bad', 'The database isn’t copied any more', `The last copy is from ${since(s.copied)}. The log says why.`)
      : s.copied ? line('ok', 'The database is copied every day', `Last ${since(s.copied)}, into `, code('/data/copies'), '. The last seven are kept.') : line('tip', 'The database is copied every day', 'The first copy is made about half a minute after the start.'),
    !b.on ? line('tip', 'Your files are only as safe as your backup', 'Trash and earlier versions help against mistakes, but not against a broken disk. Attic can send an encrypted copy of everything to another place, every night. ', h('a', { href: to('backup') }, 'Set it up'))
      : b.trouble || b.paused || !b.saved ? line('bad', b.paused ? 'The backup rests' : b.trouble ? 'The last backup didn’t work' : 'You haven’t saved the recovery kit', b.trouble ? `${new Trouble(b.trouble).message} ` : b.paused ? 'It has to be turned on again. ' : 'Without it the backup is of no use when this server is gone. ', h('a', { href: to('backup') }, 'Have a look'))
        : line('ok', 'Everything is backed up every night', b.done ? `Last ${since(b.done)}, to ${b.name}. ` : 'The first one is on its way. ', h('a', { href: to('backup') }, 'Look into it')),
  ];
  const fact = (name, value, title) => h('div', { title }, h('b', value), h('small', name));
  return [h('div.head', h('div', h('h1.same', 'This server'), h('p', `Attic ${s.version}`))),
    h('div.facts', fact('files', s.files.toLocaleString()), fact('in all', size(s.bytes)), fact(s.pages === 1 ? 'page' : 'pages', s.pages.toLocaleString()), fact('of memory', size(s.memory)), fact('running since', when(s.started), exact(s.started))),
    h('section.panel.card.pairs', h('h2', checks.some((c) => c?.classList.contains('bad')) ? 'Something needs you' : 'Everything is in order'), checks.filter(Boolean).sort((a, b) => b.classList.contains('bad') - a.classList.contains('bad'))),
    address(s), reading(s.reading)].filter(Boolean);
}

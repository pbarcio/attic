// For owners: is this server set up well, and how is it?
import { h, icon, get, size, when, exact, Trouble } from './lib.js';
import { to } from './app.js';

const code = (t) => h('code', t);
/** One thing that was looked at. state: ok, bad (do something about it) or tip (good to know). */
const line = (state, title, ...text) => h('div.opt.check', { class: state }, icon({ ok: 'check', bad: 'warn', tip: 'idea' }[state]), h('div', h('b', title), h('small', ...text)));

export async function system() {
  const [s, b] = await Promise.all([get('/api/system'), get('/api/backup').catch(() => ({ on: false }))]), low = s.total > 0 && s.free / s.total < 0.05 && s.free < 5e10;
  const checks = [
    s.proxy ? line('bad', 'Attic doesn’t know who is asking', 'Something stands in front of it (', code(s.proxy), '), and everybody looks like that. Somebody who guesses passwords would lock out all others. Give Attic the setting ', code(`TRUSTED_PROXIES=${s.proxy}`), ', or the range it is in.')
      : s.mute ? line('bad', 'The proxy in front doesn’t say who is asking', 'It has to send the header ', code('X-Forwarded-For'), '. Without it everybody looks the same, and servers could be opened from anywhere.')
        : line('ok', 'Attic knows who is asking', `You come from ${s.you}, ${s.home ? 'which is at home or on your VPN' : 'which is out on the internet'}.`),
    line('ok', 'People come in at', code(s.address), ` with ${[s.passkeys && 'a passkey', s.provider].filter(Boolean).join(' or ')}.`),
    s.shareAddress || s.sharePort ? line('ok', 'Share links have a door of their own', s.shareAddress ? [code(s.shareAddress), ' knows nothing but links.'] : [`Port ${s.sharePort} knows nothing but links. With `, code('SHARE_URL'), ' they get an address of their own too.']) : line('tip', 'Share links use the same address as you', 'If only the links should be reachable from the internet and the rest only from home, give them an address of their own. ', h('a', { href: to('help', 'running', 'Two-addresses') }, 'How')),
    s.root ? line('bad', 'Attic runs as root', 'It doesn’t need that. Start the container with ', code('--user 1000:1000'), ' or whoever the files belong to.') : null,
    s.caged ? line('ok', 'Previews are made in a locked room', 'The program that opens pictures and PDFs from others can’t see, change or reach anything else.') : line('ok', 'Previews are made in a locked room', 'The program that opens pictures and PDFs from others can’t change anything and has no network. With Landlock, which this system doesn’t have (Linux 5.13 or newer, and turned on), it couldn’t even see other files.'),
    low ? line('bad', 'The disk is nearly full', `${size(s.free)} of ${size(s.total)} are left.`) : line('ok', 'There is room', `${size(s.free)} of ${size(s.total)} are free.`),
    s.copied && Date.now() / 1000 - Math.max(s.copied, s.started) > 2 * 86400 ? line('bad', 'The database isn’t copied any more', `The last copy is from ${when(s.copied)}. The log says why.`)
      : s.copied ? line('ok', 'The database is copied every day', `Last ${when(s.copied).toLowerCase()}, into `, code('/data/copies'), '. The last seven are kept.') : line('tip', 'The database is copied every day', 'The first copy is made about half a minute after the start.'),
    !b.on ? line('tip', 'Your files are only as safe as your backup', 'Trash and earlier versions help against mistakes, but not against a broken disk. Attic can send an encrypted copy of everything to another place, every night. ', h('a', { href: to('backup') }, 'Set it up'))
      : b.trouble || b.paused || !b.saved ? line('bad', b.paused ? 'The backup rests' : b.trouble ? 'The last backup didn’t work' : 'You haven’t saved the recovery kit', b.trouble ? `${new Trouble(b.trouble).message} ` : b.paused ? 'It has to be turned on again. ' : 'Without it the backup is of no use when this server is gone. ', h('a', { href: to('backup') }, 'Have a look'))
        : line('ok', 'Everything is backed up every night', b.done ? `Last ${when(b.done).toLowerCase()}, to ${b.name}. ` : 'The first one is on its way. ', h('a', { href: to('backup') }, 'Look into it')),
  ];
  const fact = (name, value, title) => h('div', { title }, h('b', value), h('small', name));
  return [h('div.head', h('div', h('h1', 'This server'), h('p', `Attic ${s.version}`))),
    h('div.facts', fact('files', s.files.toLocaleString()), fact('in all', size(s.bytes)), fact(s.pages === 1 ? 'page' : 'pages', s.pages.toLocaleString()), fact('of memory', size(s.memory)), fact('running since', when(s.started), exact(s.started))),
    h('section.panel.card.pairs', h('h2', checks.some((c) => c?.classList.contains('bad')) ? 'Something needs you' : 'Everything is in order'), checks.filter(Boolean).sort((a, b) => b.classList.contains('bad') - a.classList.contains('bad')))];
}

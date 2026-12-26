// Before somebody is in: signing in, the very first start, an invitation, the recovery code.
import { h, icon, post, put, copyText, act, Trouble } from './lib.js';
import { makeKey, useKey, hasKeys, viaProvider } from './passkey.js';
import { start } from './app.js';
import { waiting } from './phone.js';

const card = (...inside) => document.body.replaceChildren(h('main.door', h('div.door-card', h('img', { src: '/logo.svg', alt: '' }), ...inside)));
const inside = async () => { const to = waiting() || '#/'; if (location.hash !== to) history.replaceState(null, '', to); await start(); };

/** The code for the day all passkeys are lost. Shown once. */
export const codeBox = (code) => h('div.copy', h('span.code-text', code), h('button.btn.ghost', { onclick: act(() => copyText(code)) }, icon('copy'), 'Copy'));
const showCode = (code, home, then = inside) => card(h('h1', 'Your recovery code'), h('p', `If you ever ${home ? 'forget your password' : 'lose all your passkeys'}, this gets you in. It is shown only now. Put it into your password manager, or write it down.`), codeBox(code), h('button.btn.primary.wide-btn', { onclick: act(then) }, 'I have put it away'));

/** A field for a password that can be looked at. */
export function secret(label, props, hint) {
  const input = h('input', { type: 'password', required: true, maxlength: '200', ...props });
  const eye = h('button.icon-btn', { type: 'button', 'aria-label': 'Show the password', 'aria-pressed': 'false', onclick: () => { const on = input.type === 'password'; input.type = on ? 'text' : 'password'; eye.setAttribute('aria-pressed', String(on)); input.focus(); } }, icon('eye'));
  return { input, el: h('label.field', h('span', label), h('div.with-eye', input, eye), hint && h('small', hint)) };
}
const newSecret = () => secret('Password', { autocomplete: 'new-password', minlength: '10' }, 'At least 10 characters. A few words are easy to remember and hard to guess.');
const form = (send, ...inside1) => h('form', { onsubmit: (e) => { e.preventDefault(); act(send)({ currentTarget: e.submitter }); } }, ...inside1);

/** How somebody new wants to come in from now on. */
function choose(status, title, text) {
  const keys = status.passkeys && hasKeys();
  card(h('h1', title), h('p', text),
    keys && h('button.btn.primary.wide-btn', { onclick: act(async () => showCode((await makeKey('/api/join/start', '/api/join/finish')).recovery)) }, icon('key'), 'Make a passkey'),
    status.provider && h('button.btn.wide-btn', { class: keys ? 'ghost' : 'primary', onclick: act(() => viaProvider('join')) }, `Sign in with ${status.provider}`),
    !keys && !status.provider && h('p.wrong', status.passkeys ? 'This browser can’t make passkeys. Please use another one.' : 'There is no way to sign in here yet. Set up a sign-in service first.'));
}

function setup(status) {
  if (status.password) { // at home, by the address of the machine: a name and a password are all it takes
    const who = h('input', { autofocus: true, autocomplete: 'username', required: true, maxlength: '60' }), word = newSecret(), log = !status.open && h('input', { autocomplete: 'off', autocapitalize: 'characters', spellcheck: 'false', required: true });
    return card(h('h1', 'Welcome to Attic'), h('p', status.open ? 'You are the first one here, so it is yours.' : 'It was started more than an hour ago. So that it goes to nobody else, its log has a code. Or start it again: then it asks for none.'),
      form(async () => { await post('/api/setup', { code: log ? log.value : '', name: who.value }); showCode((await post('/api/join/password', { password: word.input.value })).recovery, true); },
        log && h('label.field', h('span', 'The code from the log'), log), h('label.field', h('span', 'Your name'), who), word.el, h('button.btn.primary.wide-btn', 'Move in')));
  }
  const code = h('input', { autofocus: true, autocomplete: 'off', autocapitalize: 'characters', spellcheck: 'false', required: true }), name = h('input', { autocomplete: 'name', required: true, maxlength: '60' });
  card(h('h1', 'Welcome to Attic'), h('p', 'This server is new. Its log has a code that shows it is yours.'),
    h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => { await post('/api/setup', { code: code.value, name: name.value }); choose(status, `Hello ${name.value.trim().split(' ')[0]}`, 'How do you want to sign in from now on? A passkey is your face, your finger or the PIN of this device.'); })({ currentTarget: e.submitter }); } },
      h('label.field', h('span', 'The code from the log'), code), h('label.field', h('span', 'Your name'), name), h('button.btn.primary.wide-btn', 'Go on')));
}

async function join(status, token) {
  let who;
  try { who = await post('/api/invited', { token, name: '' }); } catch (e) { return card(h('h1', 'This doesn’t work'), h('p', e.message), h('a.btn.ghost.wide-btn', { href: '#/' }, 'To the front door')); }
  const name = h('input', { value: who.name, autocomplete: 'name', required: true, maxlength: '60' });
  if (status.password) {
    const word = newSecret();
    return card(h('h1', 'You’re invited'), h('p', `${who.by ? `${who.by} has` : 'You have'} a place for your files here.`),
      form(async () => { await post('/api/invited', { token, name: name.value }); showCode((await post('/api/join/password', { password: word.input.value })).recovery, true); }, h('label.field', h('span', 'Your name'), name), word.el, h('button.btn.primary.wide-btn', 'Move in')));
  }
  return card(h('h1', 'You’re invited'), h('p', `${who.by ? `${who.by} has` : 'You have'} a place for your files here.`),
    h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => { await post('/api/invited', { token, name: name.value }); choose(status, `Hello ${name.value.trim().split(' ')[0]}`, 'How do you want to sign in from now on? A passkey is your face, your finger or the PIN of this device.'); })({ currentTarget: e.submitter }); } },
      h('label.field', h('span', 'Your name'), name), h('button.btn.primary.wide-btn', 'Move in')));
}

/** From the side door to the front door: they were in at home, and are in here now. */
async function come(status, token) {
  try { await post('/api/auth/come', { token }); } catch (e) { return card(h('h1', 'This doesn’t work'), h('p', e.message), h('a.btn.ghost.wide-btn', { href: '#/' }, 'To the front door')); }
  history.replaceState(null, '', '#/');
  const keys = status.passkeys && hasKeys();
  return card(h('h1', 'You’re in'), h('p', keys ? 'This is the address for everywhere. Your password doesn’t work here, on purpose: make a passkey, and your face, your finger or the PIN of this device opens it from now on.' : 'This is the address for everywhere. Open it in a browser that can make passkeys, so that you get in here again.'),
    keys && h('button.btn.primary.wide-btn', { onclick: act(async () => { await makeKey('/api/passkeys/start', '/api/passkeys/finish'); await inside(); }) }, icon('key'), 'Make a passkey'), h('button.btn.ghost.wide-btn', { onclick: act(inside) }, keys ? 'Later' : 'Go on'));
}

const another = () => { const word = newSecret(); card(h('h1', 'A new password'), h('p', 'So that you get in without a code again.'), form(async () => { await put('/api/password', { password: word.input.value }); await inside(); }, word.el, h('button.btn.primary.wide-btn', 'Save')), h('button.btn.ghost.wide-btn', { onclick: act(inside) }, 'I still know the old one')); };

function recovery(status) {
  const code = h('input', { autofocus: true, autocomplete: 'off', autocapitalize: 'characters', spellcheck: 'false', required: true });
  card(h('h1', 'Your recovery code'), h('p', 'It works once. You get a new one right away.'),
    h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => showCode((await post('/api/auth/recovery', { code: code.value })).recovery, status.password, status.password ? another : inside))({ currentTarget: e.submitter }); } }, h('label.field', h('span', 'Code'), code), h('button.btn.primary.wide-btn', 'Sign in')),
    h('a.link', { href: '#/signin' }, 'Back'));
}

export function door(status, name, rest, q) {
  document.title = 'Attic';
  if (name === 'confirmed') return card(h('h1', 'Thank you'), h('p', 'You can close this window.'));
  if (status.demo) return card(h('h1', 'Look around'), h('p', `You get an Attic of your own with a few things in it. Try everything: nobody else sees it, and after ${status.demo} hours it is gone.`), h('button.btn.primary.wide-btn', { onclick: act(async () => { await post('/api/demo', {}); await inside(); }) }, icon('home'), 'Open the demo'));
  if (status.setup) return setup(status);
  if (name === 'join' && rest[0]) return join(status, rest[0]);
  if (name === 'come' && rest[0]) return come(status, rest[0]);
  if (name === 'recovery') return recovery(status);
  if (status.password) {
    const who = h('input', { autofocus: true, autocomplete: 'username', autocapitalize: 'words', required: true, maxlength: '60' }), word = secret('Password', { autocomplete: 'current-password' });
    return card(h('h1', 'Welcome home'), h('p', 'Your files are upstairs.'), form(async () => { await post('/api/auth/password', { name: who.value, password: word.input.value }); await inside(); }, h('label.field', h('span', 'Your name'), who), word.el, h('button.btn.primary.wide-btn', 'Sign in')), h('a.link', { href: '#/recovery' }, 'Forgotten? Use your recovery code'));
  }
  const keys = status.passkeys && hasKeys(), wrong = q.error && new Trouble(q.error).message;
  return card(h('h1', 'Welcome home'), h('p', 'Your files are upstairs.'), wrong && h('p.wrong', wrong),
    keys && h('button.btn.primary.wide-btn', { onclick: act(async () => { await useKey(); await inside(); }) }, icon('key'), 'Sign in with a passkey'),
    status.provider && h('button.btn.wide-btn', { class: keys ? 'ghost' : 'primary', onclick: act(() => viaProvider()) }, `Sign in with ${status.provider}`),
    status.passkeys && h('a.link', { href: '#/recovery' }, 'Use your recovery code'));
}

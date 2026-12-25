// Before somebody is in: signing in, the very first start, an invitation, the recovery code.
import { h, icon, post, copyText, act, Trouble } from './lib.js';
import { makeKey, useKey, hasKeys, viaProvider } from './passkey.js';
import { start } from './app.js';
import { waiting } from './phone.js';

const card = (...inside) => document.body.replaceChildren(h('main.door', h('div.door-card', h('img', { src: '/logo.svg', alt: '' }), ...inside)));
const inside = async () => { const to = waiting() || '#/'; if (location.hash !== to) history.replaceState(null, '', to); await start(); };

/** The code for the day all passkeys are lost. Shown once. */
export const codeBox = (code) => h('div.copy', h('span.code-text', code), h('button.btn.ghost', { onclick: act(() => copyText(code)) }, icon('copy'), 'Copy'));
const showCode = (code) => card(h('h1', 'Your recovery code'), h('p', 'If you ever lose all your passkeys, this gets you in. It is shown only now. Put it into your password manager, or write it down.'), codeBox(code), h('button.btn.primary.wide-btn', { onclick: act(inside) }, 'I have put it away'));

/** How somebody new wants to come in from now on. */
function choose(status, title, text) {
  const keys = status.passkeys && hasKeys();
  card(h('h1', title), h('p', text),
    keys && h('button.btn.primary.wide-btn', { onclick: act(async () => showCode((await makeKey('/api/join/start', '/api/join/finish')).recovery)) }, icon('key'), 'Make a passkey'),
    status.provider && h('button.btn.wide-btn', { class: keys ? 'ghost' : 'primary', onclick: act(() => viaProvider('join')) }, `Sign in with ${status.provider}`),
    !keys && !status.provider && h('p.wrong', status.passkeys ? 'This browser can’t make passkeys. Please use another one.' : 'There is no way to sign in here yet. Set up a sign-in service first.'));
}

function setup(status) {
  const code = h('input', { autofocus: true, autocomplete: 'off', autocapitalize: 'characters', spellcheck: 'false', required: true }), name = h('input', { autocomplete: 'name', required: true, maxlength: '60' });
  card(h('h1', 'Welcome to Attic'), h('p', 'This server is new. Its log has a code that shows it is yours.'),
    h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => { await post('/api/setup', { code: code.value, name: name.value }); choose(status, `Hello ${name.value.trim().split(' ')[0]}`, 'How do you want to sign in from now on? A passkey is your face, your finger or the PIN of this device.'); })({ currentTarget: e.submitter }); } },
      h('label.field', h('span', 'The code from the log'), code), h('label.field', h('span', 'Your name'), name), h('button.btn.primary.wide-btn', 'Go on')));
}

async function join(status, token) {
  let who;
  try { who = await post('/api/invited', { token, name: '' }); } catch (e) { return card(h('h1', 'This doesn’t work'), h('p', e.message), h('a.btn.ghost.wide-btn', { href: '#/' }, 'To the front door')); }
  const name = h('input', { value: who.name, autocomplete: 'name', required: true, maxlength: '60' });
  return card(h('h1', 'You’re invited'), h('p', `${who.by ? `${who.by} has` : 'You have'} a place for your files here.`),
    h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => { await post('/api/invited', { token, name: name.value }); choose(status, `Hello ${name.value.trim().split(' ')[0]}`, 'How do you want to sign in from now on? A passkey is your face, your finger or the PIN of this device.'); })({ currentTarget: e.submitter }); } },
      h('label.field', h('span', 'Your name'), name), h('button.btn.primary.wide-btn', 'Move in')));
}

function recovery() {
  const code = h('input', { autofocus: true, autocomplete: 'off', autocapitalize: 'characters', spellcheck: 'false', required: true });
  card(h('h1', 'Your recovery code'), h('p', 'It works once. You get a new one right away.'),
    h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => showCode((await post('/api/auth/recovery', { code: code.value })).recovery))({ currentTarget: e.submitter }); } }, h('label.field', h('span', 'Code'), code), h('button.btn.primary.wide-btn', 'Sign in')),
    h('a.link', { href: '#/signin' }, 'Back'));
}

export function door(status, name, rest, q) {
  document.title = 'Attic';
  if (name === 'confirmed') return card(h('h1', 'Thank you'), h('p', 'You can close this window.'));
  if (status.demo) return card(h('h1', 'Look around'), h('p', `You get an Attic of your own with a few things in it. Try everything: nobody else sees it, and after ${status.demo} hours it is gone.`), h('button.btn.primary.wide-btn', { onclick: act(async () => { await post('/api/demo', {}); await inside(); }) }, icon('home'), 'Open the demo'));
  if (status.setup) return setup(status);
  if (name === 'join' && rest[0]) return join(status, rest[0]);
  if (name === 'recovery') return recovery();
  const keys = status.passkeys && hasKeys(), wrong = q.error && new Trouble(q.error).message;
  return card(h('h1', 'Welcome home'), h('p', 'Your files are upstairs.'), wrong && h('p.wrong', wrong),
    keys && h('button.btn.primary.wide-btn', { onclick: act(async () => { await useKey(); await inside(); }) }, icon('key'), 'Sign in with a passkey'),
    status.provider && h('button.btn.wide-btn', { class: keys ? 'ghost' : 'primary', onclick: act(() => viaProvider()) }, `Sign in with ${status.provider}`),
    status.passkeys && h('a.link', { href: '#/recovery' }, 'Use your recovery code'));
}

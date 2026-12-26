// Passkeys: between what the server says and what the browser wants, and "is it still you?".
import { h, icon, get, post, dialog, act, Trouble, setConfirmer } from './lib.js';
import { inApp, keepWaiting } from './phone.js';

const bytes = (s) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0));
const text = (b) => btoa(Array.from(new Uint8Array(b), (x) => String.fromCharCode(x)).join('')).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
const ids = (list) => list?.map((c) => ({ ...c, id: bytes(c.id) }));
const human = (e) => { throw e.name === 'NotAllowedError' || e.name === 'AbortError' ? new Trouble('cancelled') : e.name === 'InvalidStateError' ? new Error('This device has a passkey for Attic already.') : e.name === 'SecurityError' ? new Error('Passkeys only work at the address Attic is set up for.') : e; };

export async function makeKey(start, finish) {
  const { publicKey: p } = await post(start, {});
  const c = await navigator.credentials.create({ publicKey: { ...p, challenge: bytes(p.challenge), user: { ...p.user, id: bytes(p.user.id) }, excludeCredentials: ids(p.excludeCredentials) } }).catch(human);
  return post(finish, { id: c.id, rawId: text(c.rawId), type: c.type, clientExtensionResults: {}, response: { clientDataJSON: text(c.response.clientDataJSON), attestationObject: text(c.response.attestationObject), transports: c.response.getTransports?.() || [] } });
}
export async function useKey() {
  const { publicKey: p } = await post('/api/auth/passkey/start', {});
  const c = await navigator.credentials.get({ publicKey: { ...p, challenge: bytes(p.challenge), allowCredentials: ids(p.allowCredentials) } }).catch(human);
  return post('/api/auth/passkey/finish', { id: c.id, rawId: text(c.rawId), type: c.type, clientExtensionResults: {}, response: { clientDataJSON: text(c.response.clientDataJSON), authenticatorData: text(c.response.authenticatorData), signature: text(c.response.signature), userHandle: c.response.userHandle ? text(c.response.userHandle) : null } });
}
export const hasKeys = () => !!window.PublicKeyCredential;
export const viaProvider = async (what = '') => { location.href = (await post('/api/auth/provider', { for: what })).go; };

// Some things are asked for again after ten minutes: with the passkey, or at the sign-in service, in a window of its own
// so that this page stays as it is.
let asking = null;
const face = inApp && globalThis.webkit?.messageHandlers?.sure; // inside the app there are no passkeys: the app asks for the face, and the server knows then
setConfirmer(() => (asking ||= (async () => {
  if (face) { if (await face.postMessage('') !== true) throw new Trouble('cancelled'); return; }
  const [status, ways] = await Promise.all([get('/api/status'), get('/api/ways')]);
  const ok = await dialog('Is it still you?', (close) => {
    const other = async () => {
      if (location.hash.startsWith('#/app/')) { keepWaiting(); return viaProvider('confirm'); } // the window the app has opened can't open another: it comes back here
      const w = window.open('', '_blank', 'popup,width=520,height=740'), news = new BroadcastChannel('attic');
      news.onmessage = (e) => { if (e.data === 'confirmed') { news.close(); w?.close(); close(true); } };
      try { const { go } = await post('/api/auth/provider', { for: 'confirm' }); if (w) w.location = go; else throw new Error('The browser didn’t open the window. Please allow it.'); } catch (e) { w?.close(); throw e; }
      return undefined;
    };
    if (status.password) {
      if (!ways.password) return [h('p.dialog-text', 'You have no password here. Sign out, come in with your recovery code, and choose one.'), h('div.modal-actions', h('button.btn.primary', { onclick: () => close() }, 'OK'))];
      const word = h('input', { type: 'password', autofocus: true, required: true, autocomplete: 'current-password', maxlength: '200', 'aria-label': 'Password' });
      return [h('p.dialog-text', 'This is important enough to ask for your password once more.'), h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => { await post('/api/auth/password', { password: word.value }); close(true); })({ currentTarget: e.submitter }); } }, h('div.field', word), h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', 'It’s me')))];
    }
    return [h('p.dialog-text', 'This is important enough to ask once more.'), h('div.modal-actions', h('button.btn.ghost', { onclick: () => close() }, 'Cancel'),
      ways.linked && status.provider && h('button.btn', { class: ways.passkeys.length ? 'ghost' : 'primary', onclick: act(other) }, status.provider),
      ways.passkeys.length > 0 && h('button.btn.primary', { autofocus: true, onclick: act(async () => { await useKey(); close(true); }) }, icon('key'), 'Use your passkey'))];
  });
  if (!ok) throw new Trouble('cancelled');
})().finally(() => { asking = null; })));

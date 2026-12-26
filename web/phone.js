// The app on a phone: letting it in, and how the website looks inside it.
import { h, icon, get, post, act, dialog, toast, brief } from './lib.js';
import { me, show } from './app.js';

/** The app shows some pages of the website itself. It has a menu of its own. */
export const inApp = new URLSearchParams(location.search).get('in') === 'app';
document.documentElement.classList.toggle('in-app', inApp);

const KEY = 'attic_app', store = { get: () => { try { return sessionStorage.getItem(KEY); } catch { return null; } }, set: (v) => { try { if (v) sessionStorage.setItem(KEY, v); else sessionStorage.removeItem(KEY); } catch { /* a private window */ } } };
/** Where to go on after signing in, when the app has opened this window. */
export const waiting = () => store.get();
export const keepWaiting = () => store.set(location.hash);

const card = (...inside) => document.body.replaceChildren(h('main.door', h('div.door-card', h('img', { src: '/logo.svg', alt: '' }), ...inside)));

/** The app has opened the website and asks to be let in: #/app/<what it proves itself with>/<its number>/<the device>
 * With /again at the end it is in already, and only wants to know that it is still the same person. That yes is good for nothing else. */
export async function connect([challenge, state, asked, more]) {
  const device = asked === 'iPad' ? 'iPad' : 'iPhone', again = more === 'again'; // it comes from outside, so not just anything
  store.set('');
  document.title = 'Attic';
  if (!me.name) Object.assign(me, await get('/api/me'));
  const back = (said) => `attic://connected?${new URLSearchParams({ state, ...said })}`, leave = (to) => { location.href = to; };
  card(h('h1', again ? 'Is it you?' : `Connect this ${device}?`), h('p', again ? `The app on this ${device} is about to do something that can’t be undone, and wants to know that it is ${me.name}. Say yes only if you have just opened this yourself, in the app.` : `The app comes in as ${me.name} and can do everything you can do here. Say yes only if you have just opened this yourself, in the app.`),
    h('button.btn.primary.wide-btn', { onclick: act(async () => {
      const { code } = await post('/api/app/allow', { challenge, again }), to = back({ code });
      card(h('h1', again ? 'Thank you' : 'You’re in'), h('p', 'The app goes on by itself.'), h('a.btn.ghost.wide-btn', { href: to }, 'Back to the app'));
      leave(to);
    }) }, icon(again ? 'key' : 'phone'), again ? 'Yes, it’s me' : 'Connect'),
    h('button.btn.ghost.wide-btn', { onclick: () => leave(back({ error: 'cancelled' })) }, 'Not now'));
}

/** A picture for the phone to scan. It works once, and for two minutes. */
async function pair() {
  const ids = async () => (await get('/api/devices')).items.filter((d) => d.kind === 'app');
  const before = new Set((await ids()).map((d) => d.id)), box = h('div.pair');
  let ends = 0, timer;
  const draw = async () => {
    const p = await post('/api/app/pair', {});
    ends = Date.now() + p.for * 1000;
    box.replaceChildren(h('img', { src: p.picture, alt: 'The picture for the app' }), !inApp && h('a.btn.ghost', { href: p.link }, icon('phone'), 'The app is on this device'));
  };
  await draw();
  const came = await dialog('Connect a phone', (close) => {
    timer = setInterval(async () => {
      if (Date.now() > ends) { clearInterval(timer); box.replaceChildren(h('p.dialog-text', 'The picture has ended.'), h('button.btn.primary', { onclick: act(async () => { close('again'); }) }, 'A new one')); return; }
      const news = (await ids().catch(() => [])).find((d) => !before.has(d.id));
      if (news) close(news);
    }, 2000);
    return [h('p.dialog-text', 'Open the app Attic on the iPhone or iPad, choose “Scan the picture”, and hold it in front of this. It works once, for two minutes. Don’t show it to anybody: whoever scans it is in.'), box];
  });
  clearInterval(timer);
  if (came === 'again') { await pair(); return; }
  if (came) { toast(`${brief(came.name)} is connected`); await show(); }
}

export const phoneCard = () => h('section.panel.card', h('h2', 'Phone and tablet'), h('p', 'The app Attic for iPhone and iPad brings your files and documents along, also without a connection. It is signed in with a picture it scans here, and shows up under Devices.'),
  h('div.modal-actions', h('a.btn.ghost', { href: '#/help/phone' }, 'About the app'), h('button.btn.primary', { onclick: act(pair) }, icon('phone'), 'Connect a phone')));

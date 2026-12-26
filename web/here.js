// Who else has a page open, and whether it is saved: what whoever lives here (docs.js) and visitors (along.js) see in the same way.
import { h, icon, menu, toast } from './lib.js';
import { reveal } from './blocks.js';

const face = (x) => h('span.ava', { class: `who-${x.color % 8}` }, [...x.name][0].toUpperCase());
/** A button with the faces of the others. go(x): one of them was chosen. */
export function company(go) {
  let all = [];
  const el = h('button.here', { type: 'button', hidden: true, onclick: () => menu(el, all.map((x) => [face(x), x.me ? `You, ${x.device}` : x.name, () => go(x)])) });
  return { el, set(list) {
    all = list;
    el.hidden = !list.length;
    el.setAttribute('aria-label', el.title = `Here too: ${list.map((x) => (x.me ? `you, ${x.device}` : x.name)).join(', ')}`);
    el.replaceChildren(...list.slice(0, 3).map(face), ...(list.length > 3 ? [h('span.ava.more', `+${list.length - 3}`)] : []));
  } };
}
/** Goes to where somebody is writing. */
export function meet({ live, editor: { view } }, x) {
  const pos = live.goTo(x.id);
  if (pos < 0) { toast(`${x.me ? 'You haven’t' : `${x.name} hasn’t`} put the cursor anywhere${x.me ? ' there' : ''} yet.`); return; }
  reveal(view, pos);
  scrollBy({ top: view.coordsAtPos(pos).top - innerHeight / 3, behavior: 'smooth' });
}
/** waiting: what it says when the server can't be reached. */
export function status(badge, what, waiting = 'Kept on this device') {
  badge.className = `badge ${{ saved: 'ok', saving: '', waiting: 'warn', quarrel: 'warn' }[what]}`;
  badge.replaceChildren(icon({ saved: 'check', saving: 'up', waiting: 'warn', quarrel: 'warn' }[what]), { saved: 'Saved', saving: 'Saving', waiting, quarrel: 'Not saved' }[what]);
}

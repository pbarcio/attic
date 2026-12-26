// Sharing something with certain people who live here. It stays where it is, and they find it in Shared.
import { h, icon, tile, titled, get, put, del, act, sure, toast, empty, menu, quick, brief, many, spinner, oops } from './lib.js';
import { me, to, go, show } from './app.js';
import { open } from './files.js';

export const names = (list) => new Intl.ListFormat('en', { type: 'conjunction' }).format(list);
const stem = (p) => p.replace(/\.md$/i, '');
/** Is path the thing that is shared, or in it? The pages below a page belong to it. */
const holds = (thing, path) => path === thing || path.startsWith(`${thing}/`) || (/.\.md$/i.test(thing) && (path === stem(thing) || path.startsWith(`${stem(thing)}/`)));

/** What stands in the window "Share" for the people who live here. close(true): it is done. */
export function peopleForm(i, close) {
  const box = h('div', spinner());
  (async () => {
    const { mine, people } = await get('/api/with');
    const now = mine.find((x) => x.path === i.path), was = now?.people || [], above = mine.filter((x) => x !== now && holds(x.path, i.path)), name = brief(titled(i));
    const cancel = h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel');
    if (!people.length) {
      box.replaceChildren(empty('users', 'Nobody else lives here yet', me.role === 'owner' ? 'Invite somebody, and you can share things with them that nobody else sees.' : 'Whoever looks after this server can invite people. For everybody else there is the link.'),
        h('div.modal-actions', cancel, me.role === 'owner' && h('button.btn.primary', { type: 'button', onclick: () => { close(); go('people'); } }, icon('users'), 'Invite somebody')));
      return;
    }
    const rows = people.map((p) => {
      const has = was.find((x) => x.id === p.id), through = above.find((x) => x.people.some((y) => y.id === p.id));
      const may = h('select', { 'aria-label': `What ${p.name} may do` }, [['', through ? 'Nothing more' : 'Not shared'], ['look', 'Can look'], ['change', 'Can change it']].map(([k, text]) => h('option', { value: k, selected: k === (has ? (has.change ? 'change' : 'look') : '') }, text)));
      const paint = () => may.classList.toggle('none', !may.value);
      may.addEventListener('change', paint);
      paint();
      return { p, may, el: h('div.opt.person', h('span.ava', [...p.name][0].toUpperCase()), h('div', h('b', { title: p.name }, p.name), through && h('small', `Sees it already, in “${brief(stem(through.name))}”`)), may) };
    });
    const save = async (list) => {
      const { people: now1 } = await put('/api/with', { space: i.space, path: i.path, people: list });
      toast(now1.length ? `“${name}” is shared with ${names(now1.map((x) => x.name))}` : was.length ? `“${name}” isn’t shared with anybody any more` : 'Nothing has changed');
      close(true);
    };
    box.replaceChildren(h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => {
      const list = rows.filter((r) => r.may.value).map((r) => ({ id: r.p.id, change: r.may.value === 'change' }));
      if (!list.length && !was.length) { rows[0].may.focus(); throw new Error('Please choose somebody first.'); }
      await save(list);
    })({ currentTarget: e.submitter }); } },
    h('p.dialog-text', 'They find it in Shared. Where it is in your files, and what is beside it, they don’t see.'), h('div.persons', rows.map((r) => r.el)),
    h('p.dialog-text', h('small', i.folder || /\.md$/i.test(i.path) ? 'Who can change it can also add to it, and throw away what is in it. It stays yours, and takes up your room.' : 'It stays yours, and takes up your room.')),
    h('div.modal-actions', was.length > 0 && h('button.btn.ghost.danger', { type: 'button', style: { 'margin-right': 'auto' }, onclick: act(() => save([])) }, 'Stop sharing'), cancel, h('button.btn.primary', { type: 'submit' }, was.length ? 'Save' : [icon('users'), 'Share it']))));
  })().catch((e) => { close(); oops(e); });
  return box;
}

const number = (space) => space.slice('with-'.length);
/** Takes something that is shared with somebody off their list. */
export async function leave(i) {
  const name = brief(titled(i));
  if (!await sure(`Leave “${name}”?`, `You don’t see it any more, until ${i.by || 'its owner'} shares it with you again. Nothing in it is deleted.`, 'Leave', { danger: true })) return;
  await del(`/api/with/${number(i.space)}`);
  toast(`“${name}” isn’t in your list any more`);
  const here = decodeURIComponent(location.hash);
  if (here.includes(`/${i.space}/`)) go(here.startsWith('#/files') ? 'files' : 'docs', ...(here.startsWith('#/files') ? ['shared'] : [])); else await show();
}

/** For the page "Shares": what somebody shares with others, and what others share with them. */
export async function sharedRows(share) {
  const { with: theirs, mine } = await get('/api/with');
  const all = (i) => ({ ...i, size: 0, time: 0 }), who = (list) => (list.length > 3 ? many(list.length, 'person', 'people') : names(list.map((p) => p.name)));
  const row = (i, text, badge, items) => h('div.share', { class: i.gone ? 'over' : '' }, tile({ ...i, until: 1 }), h('div', h('b', { title: i.name }, titled(i)), h('small', text), h('div.badges', badge)), h('div.btns', !i.gone && h('button.btn.ghost.small', { onclick: act(() => (i.folder && /^Documents\//.test(i.path) ? go('docs', i.space, i.path) : open(all(i)))) }, 'Open'), quick(i.name, (at) => menu(at, items))));
  const can = (n) => h('span.badge', icon(n ? 'edit' : 'eye'), n ? 'Can change it' : 'Can look');
  const own = mine.map((i) => {
    const look = i.people.filter((p) => !p.change), change = i.people.filter((p) => p.change);
    return row(i, `With ${who(i.people)}`, i.gone ? h('span.badge.warn', icon('warn'), 'It is gone') : look.length && change.length ? [h('span.badge', icon('edit'), `${who(change)} can change it`), h('span.badge', icon('eye'), `${who(look)} can look`)] : can(change.length), [
      !i.gone && ['folder', 'Show in its folder', () => go('files', 'mine', i.path.split('/').slice(0, -1).join('/'))], !i.gone && ['users', 'Change who sees it', () => share([i], undefined, true)],
      ['x', 'Stop sharing', async () => { if (await sure(`Stop sharing “${brief(titled(i))}”?`, `${who(i.people)} ${i.people.length === 1 ? 'doesn’t' : 'don’t'} see it any more. It stays where it is in your files.`, 'Stop sharing', { danger: true })) { await del(`/api/with/${i.id}`); toast(`“${brief(titled(i))}” isn’t shared with anybody any more`); await show(); } }, true]]);
  });
  const others = theirs.map((i) => row(i, `From ${i.by}`, i.look ? h('span.badge', icon('eye'), 'You can look at it') : h('span.badge', icon('edit'), 'You can change it'), [['out', 'Leave', () => leave(i), true]]));
  return { own, others };
}

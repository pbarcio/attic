// What somebody sees who has a link: the files, or a place to put some.
import { h, icon, get, post, size, many, when, tile, act, oops, toast, kind, hasPicture, save, rawUrl, empty, spinner, Trouble } from './lib.js';
import { view } from './view.js';
import { opener } from './seal.js';
import { chooseFiles, dropped, send } from './upload.js';
import { resolve } from './links.js';

const token = location.pathname.split('/')[2], DAY = 86400;
const page = (...inside) => document.body.replaceChildren(h('main.pub', h('div.brand', h('img', { src: '/logo.svg', alt: '' }), h('span', 'Attic')), ...inside.flat().filter(Boolean)));
const card = (...inside) => document.body.replaceChildren(h('main.door', h('div.door-card', h('img', { src: '/logo.svg', alt: '' }), ...inside)));

async function open(password = '') {
  let s;
  try { s = await post(`/api/s/${token}`, { password }); } catch (e) {
    if (e.code === 'password') return ask();
    if (e.code === 'wrong' || e.code === 'wait') throw e;
    return card(h('h1', e.code === 'link' ? 'This link is over' : 'That didn’t work'), h('p', e.message), e.code !== 'link' && h('button.btn.primary.wide-btn', { onclick: act(() => open()) }, 'Try again'));
  }
  document.title = s.title;
  return s.kind === 'request' ? request(s) : s.kind === 'sealed' ? sealed(s) : files(s);
}
function ask() {
  const password = h('input', { type: 'password', autofocus: true, required: true, autocomplete: 'off', 'aria-label': 'Password' });
  card(h('h1', 'Something for you'), h('p', 'It is locked. Whoever sent you the link knows the password.'), h('form', { onsubmit: (e) => { e.preventDefault(); act(() => open(password.value))({ currentTarget: e.submitter }); } }, h('label.field', h('span', 'Password'), password), h('button.btn.primary.wide-btn', icon('lock'), 'Open')));
  password.focus();
}
function badges(s) {
  const left = s.expires - Date.now() / 1000;
  return [s.expires > 0 && h('span.badge.warn', icon('clock'), left < DAY ? 'Less than a day left' : `${many(Math.ceil(left / DAY), 'day')} left`), s.password && h('span.badge', icon('lock'), 'Password protected')];
}
function hero(s, line, ...buttons) {
  return h('section.hero', h('div.eyebrow', line), h('h1', s.title), s.message && h('p', s.message), h('div.btns', { style: { 'margin-top': '16px' } }, ...buttons, ...badges(s)));
}

// ---- pages: shown as what they are, with the ones below them

const isPage = (i) => !i.folder && /.\.md$/i.test(i.name) && i.size < 3e6, stem = (n) => n.replace(/\.md$/i, ''), up = (p) => p.split('/').slice(0, -1).join('/');
let shown = null;
/** One page. i: { item, path, name }; trail: how one came here: [[name, f], …] */
async function paper(s, i, trail, put) {
  const [{ edit, jump }, { read, headValue }, res] = await Promise.all([import('./editor.js'), import('./markdown.js'), fetch(rawUrl(i, 'text=1'))]);
  if (!res.ok) throw new Trouble('gone');
  const { doc, head } = read(await res.text()), pic = headValue(head, 'icon'), title = stem(i.name), folders = s.items.filter((x) => x.folder), top = s.items.find((x) => x.item === i.item);
  const at = i.path && top.folder ? `${top.name}/${i.path}` : i.name; // where it is, seen from the folder the shared things are in
  const spot = (p) => { const f = folders.find((x) => p.startsWith(`${x.name}/`)); if (f) return { item: f.item, path: p.slice(f.name.length + 1), name: p.split('/').pop(), share: token }; return s.items.find((x) => x.name === p); };
  const linked = (src, how, more = '') => `/api/s/${token}/${how}?item=${i.item}&path=${encodeURIComponent(i.path)}&link=${encodeURIComponent(src)}${more}`;
  shown?.destroy();
  shown = edit({
    doc, write: false,
    picture: (src) => { if (/^data:image\/(png|jpeg|gif|webp);/i.test(src)) return src; const p = resolve(up(at), src); return !p ? '' : /\.(gif|svg)$/i.test(p) || !hasPicture({ name: p }) ? linked(src, 'raw') : linked(src, 'thumb', '&large=1'); },
    follow: (href) => {
      if (href.startsWith('#')) { jump(href.slice(1)); return; }
      const p = resolve(up(at), href), x = p && spot(p);
      if (p && /\.md$/i.test(p)) { if (x) act(() => put(x))(); else toast('That page wasn’t shared with you.', { bad: true }); } else if (p) save(linked(href, 'raw', '&download=1')); else if (/^(https?:|mailto:|tel:)/i.test(href)) window.open(href, '_blank', 'noopener,noreferrer'); else toast('That link leads nowhere here.', { bad: true });
    },
  });
  const mine = spot(`${stem(at)}/x.md`), dir = mine && up(mine.path), below = mine ? (await get(`/api/s/${token}/files?item=${mine.item}&path=${encodeURIComponent(dir)}`).catch(() => ({ items: [] }))).items.filter(isPage) : [];
  document.title = title;
  return [trail.length > 0 && h('div.crumbs', trail.flatMap(([name, f], n) => [n > 0 && icon('chev'), h('a', { href: '#', onclick: (e) => { e.preventDefault(); act(f)(e); } }, name)]), icon('chev'), h('b', title)),
    h('div.doc-head', pic && h('span.doc-icon', pic), h('h1.doc-title', title)), h('div.by', h('span', `${s.by} shared this with you · ${when(i.time || res.headers.get('Last-Modified') && Date.parse(res.headers.get('Last-Modified')) / 1000)}`), ...badges(s), h('button.btn.ghost.small', { onclick: () => print() }, icon('print'), 'Print'), h('button.btn.ghost.small', { onclick: () => save(rawUrl(i, 'download=1')) }, icon('down'), 'Download')),
    !trail.length && s.message && h('p.dialog-text', s.message), shown.el,
    below.length > 0 && h('section.below', h('h2', below.length === 1 ? 'One more page' : `${below.length} more pages`), h('div.sheets', below.sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true })).map((x) => h('button.sheet', { onclick: act(() => put({ ...x, item: mine.item, share: token })) }, h('span.sheet-pic', icon('page')), h('b', stem(x.name)), h('small', when(x.time))))))];
}
/** A page, with or without the ones below it. Going back works as on any website. */
async function book(s, first) {
  const trail = [];
  const put = async (x, back) => {
    const same = trail.findIndex((t) => t.item === x.item && t.path === x.path);
    if (same >= 0) trail.length = same;
    const parts = await paper(s, x, trail.map((t) => [stem(t.name), () => put(t)]), put);
    trail.push(x);
    if (!back) history.pushState({ page: trail.map(({ item, path, name, time }) => ({ item, path, name, time })) }, '');
    page(...parts, h('p.foot-note', `From ${s.by}’s own server with Attic.`));
    document.querySelector('.pub').classList.add('paper');
    scrollTo(0, 0);
  };
  await put(first, true);
  history.replaceState({ page: [first] }, '');
  addEventListener('popstate', act(async (e) => { const old = e.state?.page; if (!old) return; const list = old.map((t) => ({ ...t, share: token })); trail.splice(0, trail.length, ...list.slice(0, -1)); await put(list.at(-1), true); }));
}

// ---- files

async function files(s) {
  for (const i of s.items) i.share = token;
  const main = s.items.filter(isPage);
  if (main.length === 1 && s.items.every((i) => i === main[0] || (i.folder && i.name === stem(main[0].name)))) return book(s, main[0]);
  const all = s.items.reduce((n, i) => n + i.size, 0), only = s.items.length === 1 ? s.items[0] : null, body = h('div');
  const zip = (i) => save(`/api/s/${token}/zip${i ? `?item=${i.item}&path=${encodeURIComponent(i.path)}` : ''}`);
  const take = (i) => (i.folder ? zip(i) : save(rawUrl(i, 'download=1')));
  page(hero(s, `${s.by} shared this with you`, s.items.length > 0 && h('button.btn.primary.pill', { onclick: () => (only ? take(only) : zip()) }, icon('down'), `${only ? 'Download' : 'Download all'}${all ? ` · ${size(all)}` : ''}`)), body, h('p.foot-note', `Sent from ${s.by}’s own server with Attic.`));
  const crumbs = [];
  function show(items) {
    items.sort((a, b) => !!b.folder - !!a.folder || a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' }));
    const seen = items.filter((i) => hasPicture(i) || kind(i)[0] === 'video'), rest = items.filter((i) => !seen.includes(i)), order = [...rest, ...seen].filter((i) => !i.folder);
    const go = (i) => act(() => (i.folder ? into(i) : isPage(i) ? read1(i) : view(i, order.filter((x) => !isPage(x)))));
    body.replaceChildren(...[crumbs.length > (only?.folder ? 1 : 0) && h('div.crumbs', h('a', { href: '#', onclick: (e) => { e.preventDefault(); back(only?.folder ? 1 : 0); } }, s.title), ...crumbs.slice(only?.folder ? 1 : 0).flatMap((c, n, l) => [icon('chev'), n === l.length - 1 ? h('b', c.name) : h('a', { href: '#', onclick: (e) => { e.preventDefault(); back(n + 1 + (only?.folder ? 1 : 0)); } }, c.name)])),
      seen.length > 0 && h('div.grid', seen.map((i) => h('div.cell', h('button', { style: { width: '100%' }, title: i.name, onclick: go(i) }, tile(i, true), h('div.t', i.name), h('div.d', size(i.size)))))),
      rest.length > 0 && h('div.panel', rest.map((i) => h('div.r', h('button.n', { title: i.name, onclick: go(i) }, tile(i), h('div', h('span.name', i.name), h('small', i.folder && !i.size ? 'Folder' : size(i.size)))), h('span', i.folder && !i.size ? '' : size(i.size)), h('button.icon-btn', { 'aria-label': `Download ${i.name}`, onclick: () => take(i) }, icon('down'))))),
      !items.length && empty('folder', s.items.length ? 'This folder is empty' : 'The files are gone', s.items.length ? '' : `${s.by} may have deleted them.`)].filter(Boolean));
  }
  /** A page among other files. */
  async function read1(i) {
    const parts = await paper(s, i, [[crumbs.length ? crumbs.at(-1).name : s.title, () => (crumbs.length ? back(crumbs.length) : back(0))]], read1);
    body.replaceChildren(...parts.flat().filter(Boolean));
    scrollTo({ top: body.offsetTop - 20 });
  }
  async function into(i) {
    const slow = setTimeout(() => body.replaceChildren(spinner()), 250);
    try { const { items } = await get(`/api/s/${token}/files?item=${i.item}&path=${encodeURIComponent(i.path)}`); crumbs.push(i); show(items.map((x) => ({ ...x, item: i.item, share: token }))); } catch (e) { oops(e); if (e.code === 'password') await open(); } finally { clearTimeout(slow); }
  }
  const back = act(async (n) => { const i = crumbs[n - 1]; crumbs.length = Math.max(0, n - 1); if (i) await into(i); else { crumbs.length = 0; show([...s.items]); } });
  if (only?.folder) await into(only); else show([...s.items]);
}

// ---- sealed files: decrypted here, with the key from the link

async function sealed(s) {
  let open1;
  try { open1 = await opener(location.hash.slice(1)); for (const i of s.items) Object.assign(i, await open1.meta(i.meta)); } catch {
    return page(hero(s, `${s.by} sent you something sealed`), empty('lock', 'The key is missing', 'It is the part of the link after the # sign. Ask for the whole link, and open it as it is.'));
  }
  const bar = (i) => { const line = h('i'), el = h('div.bar', { hidden: true }, line); i.bar = (x) => { el.hidden = false; line.style.width = `${x * 100}%`; }; return el; };
  const take = async (i) => { const blob = await open1.file(`/api/s/${token}/sealed?item=${i.item}`, i.size, i.bar); const url = URL.createObjectURL(blob), a = h('a', { href: url, download: i.name }); document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(url), 6e4); };
  return page(hero(s, `${s.by} sent you something sealed`, h('span.badge.ok', icon('lock'), 'End-to-end encrypted')), s.items.length ? h('div.panel', s.items.map((i) => h('div.r', h('div.n', tile({ name: i.name, until: 1 }), h('div', { style: { flex: '1' } }, h('span.name', i.name), h('small', size(i.plain)), bar(i))), h('span', size(i.plain)), h('button.icon-btn', { 'aria-label': `Download ${i.name}`, onclick: act(() => take(i)) }, icon('down')))))
    : empty('clock', 'Not here yet', 'The files are still on their way. Try again in a moment.'), h('p.foot-note', 'Your browser unlocks the files. The server they are on can’t read them.'));
}

// ---- a request for files

function request(s) {
  const name = h('input', { autocomplete: 'name', maxlength: '60', placeholder: 'If you like' }), to = { share: token, path: '', from: () => name.value.trim() };
  if (s.maxFiles < 1 || s.maxBytes < 1) return page(hero(s, `${s.by} asks you for files`), empty('inbox', 'There is no more room', `${s.by} has what they asked for.`));
  const drop = h('div.drop', h('div.empty-icon', icon('up')), h('b', 'Put your files here'), h('p', `Up to ${size(s.maxBytes)}. Only ${s.by} will see them.`), h('button.btn.primary.pill', { onclick: () => chooseFiles(to) }, icon('plus'), 'Choose files'));
  page(hero(s, `${s.by} asks you for files`), h('section.panel.card', h('label.field', { style: { 'margin-top': '0' } }, h('span', 'Your name'), name)), drop, h('p.foot-note', `They go straight to ${s.by}’s own server with Attic.`));
  addEventListener('dragover', (e) => { e.preventDefault(); drop.classList.add('dropping'); });
  addEventListener('dragleave', (e) => { if (!e.relatedTarget) drop.classList.remove('dropping'); });
  addEventListener('drop', act(async (e) => { e.preventDefault(); drop.classList.remove('dropping'); send(await dropped(e.dataTransfer), to); }));
  return undefined;
}

open().catch((e) => { if (!(e instanceof Trouble)) console.error(e); oops(e); });

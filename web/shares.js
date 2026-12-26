// Share links: making one, asking for files, and the page with all of them.
import { h, icon, get, post, put, del, size, since, many, tile, empty, act, sure, toast, menu, quick, dialog, copyText, brief, oops, remember } from './lib.js';
import { me, show, status, to } from './app.js';
import { SPACES, isWith } from './files.js';
import { peopleForm, sharedRows } from './with.js';
import { send, arrived } from './upload.js';
import { newKey, sealer } from './seal.js';

const DAY = 86400;
const date = (sec) => new Date(sec * 1000).toLocaleDateString([], { month: 'long', day: 'numeric', year: 'numeric' });

/** Everything one can set for a link. s: a share that is there already. */
function options(kind, s, more) {
  const now = Math.floor(Date.now() / 1000), sw = (on) => h('input.sw', { type: 'checkbox', checked: !!on });
  let expires = s ? s.expires : now + 7 * DAY;
  const title = h('input', { maxlength: '120', autocomplete: 'off', value: s?.title || '' }), message = h('textarea', { rows: 2, maxlength: '2000' }, s?.message || '');
  const until = h('small'), day = h('input', { type: 'date', hidden: true, 'aria-label': 'Until' }), seg = h('div.seg');
  const paint = (on) => { until.textContent = expires ? date(expires) : 'Never. You can end it any time.'; [...seg.children].forEach((b) => b.classList.toggle('on', b.dataset.k === on)); day.hidden = on !== 'pick'; };
  const choose = (k, days) => { expires = days === null ? expires || now + 7 * DAY : days ? now + days * DAY : 0; if (days === null) { const d = new Date(expires * 1000); day.value = new Date(d - d.getTimezoneOffset() * 6e4).toISOString().slice(0, 10); } paint(k); };
  seg.append(...[['1', '1 day', 1], ['7', '7 days', 7], ['30', '30 days', 30], ['0', 'Never', 0], ['pick', 'Pick', null]].map(([k, name, d]) => h('button', { type: 'button', 'data-k': k, onclick: () => choose(k, d) }, name)));
  day.min = new Date().toISOString().slice(0, 10);
  day.addEventListener('change', () => { const d = new Date(`${day.value}T23:59:59`); if (!Number.isNaN(+d)) { expires = Math.floor(d / 1000); paint('pick'); } });
  paint(s ? (s.expires ? 'pick' : '0') : '7');
  if (s?.expires) choose('pick', null);
  const locked = sw(s?.password), password = h('input', { autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', placeholder: s?.password ? 'As it was' : 'Password', hidden: !s?.password, 'aria-label': 'Password' });
  locked.addEventListener('change', () => { password.hidden = !locked.checked; if (locked.checked) password.focus(); });
  const limited = sw(s?.maxViews), views = h('input', { type: 'number', min: '1', value: String(s?.maxViews || 10), hidden: !s?.maxViews, 'aria-label': 'Views' });
  limited.addEventListener('change', () => { views.hidden = !limited.checked; });
  const notify = sw(s ? s.notify : kind === 'request' && me.topic), name = h('input', { autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', maxlength: '60', placeholder: 'summer-party' });
  const says = sw(s?.comments), writes = sw(s?.writing), pages = s ? s.comments || s.writing || !!s.items?.some((i) => /\.md$/i.test(i.path)) : more?.pages;
  const GB = 1e9, room = h('input', { type: 'number', min: '0.1', step: 'any', value: String((s?.maxBytes || 50 * GB) / GB), 'aria-label': 'GB' }), files = h('input', { type: 'number', min: '1', value: String(s?.maxFiles || 1000), 'aria-label': 'Files' });
  const el = [
    h('label.field', h('span', 'Title'), title), h('label.field', h('span', 'Message (if you like)'), message),
    h('div.opt.wrap', h('div', h('b', 'Stops working'), until), seg), day,
    h('label.opt', h('div', h('b', 'Password'), h('small', 'Asked for before anything is shown')), locked), password,
    h('label.opt', h('div', h('b', 'View limit'), h('small', 'Closes itself after so many visitors')), limited), views,
    h('label.opt', h('div', h('b', kind === 'request' ? 'Tell me when files arrive' : 'Tell me when it’s opened'), h('small', me.topic ? 'A notification on your phone' : 'Set up notifications in your account first')), notify),
    pages && h('label.opt', h('div', h('b', 'Comments'), h('small', 'Whoever has the link can say something about the page. They don’t see what you say among yourselves')), says),
    pages && h('label.opt', h('div', h('b', 'Writing'), h('small', 'Whoever has the link can change the page, at the same moment as you. What was there before stays in the history')), writes),
    h('details.more', h('summary', 'More'), !s && h('label.field', h('span', 'A name for the link instead of random letters'), name),
      kind === 'request' && [h('label.field', h('span', 'At most so many GB'), room), h('label.field', h('span', 'At most so many files'), files)]),
  ];
  if (s && kind !== 'request') el.pop();
  const value = () => {
    if (locked.checked && !password.value && !s?.password) { password.focus(); throw new Error('Please enter a password.'); }
    return { title: title.value, message: message.value, expires, views: limited.checked ? Math.max(1, Number(views.value) || 1) : 0, notify: notify.checked, ...(pages && { comments: says.checked, writing: writes.checked }), ...(!s && { name: name.value }),
      ...(!locked.checked ? { password: '' } : password.value ? { password: password.value } : {}), ...(kind === 'request' && { maxBytes: Math.round((Number(room.value) || 50) * GB), maxFiles: Math.round(Number(files.value) || 1000) }) };
  };
  return { el, value, title };
}

/** kind: which list of the server it is in. A link of random letters can be made shorter; a sealed one can't, its key would have to be on the server. */
async function made(share, title, text, kind = 'shares') {
  copyText(share.link).catch(() => {});
  const words = h('span', share.link.replace(/^https?:\/\//, '')), shorter = kind === 'shares' && !share.link.includes('#') && h('button.btn.ghost', { onclick: act(async () => {
    share = await post('/api/shorts', { url: share.link, title: share.title || '' }); kind = 'shorts';
    words.textContent = share.link.replace(/^https?:\/\//, ''); shorter.remove(); if (!pic.hidden) pic.src = `/api/shorts/${share.id}/qr`; else pic.removeAttribute('src');
    copyText(share.link).then(() => toast('The short link is copied')).catch(() => {});
  }) }, icon('link'), 'Shorter');
  const pic = h('img.qr', { alt: 'QR code', hidden: true });
  await dialog(title, (close) => [h('p.dialog-text', text), status.linksAtHome && h('p.dialog-text', 'So far it works only in your network at home. ', me.role === 'owner' ? h('a.link', { href: to('system'), onclick: () => close() }, 'Give Attic an address') : 'With an address for Attic', me.role === 'owner' ? ', and it works everywhere.' : ' it would work everywhere.'), h('div.copy', { style: { 'margin-top': '14px' } }, words, h('button.btn.primary', { autofocus: true, onclick: act(() => copyText(share.link)) }, 'Copy')), pic,
    h('div.modal-actions', h('button.btn.ghost', { style: { 'margin-right': 'auto' }, onclick: () => { if (!pic.getAttribute('src')) pic.src = `/api/${kind}/${share.id}/qr`; pic.hidden = !pic.hidden; } }, icon('qr'), 'QR code'), shorter,
      navigator.share && h('button.btn.ghost', { onclick: () => navigator.share({ url: share.link }).catch(() => {}) }, icon('up'), 'Send'), h('button.btn.primary', { onclick: () => close() }, 'Done'))]);
}

/** With a link, or with people who live here. more: { text, item }: something that can come along with a link, as a switch. people: begin with those. */
export async function shareDialog(items, more, people) {
  const with1 = h('input.sw', { type: 'checkbox', checked: true });
  const set = options('files', undefined, { pages: items.some((i) => /\.md$/i.test(i.path)) || !!more }), what = items.length === 1 ? items[0].name : many(items.length, 'thing');
  set.title.placeholder = items[0].name.replace(/(.)\.md$/i, '$1');
  if (items.length > 1) set.title.value = '';
  if (more !== undefined) set.title.value = items[0].name; // a page: its title, not the name of the file
  const both = items.length === 1 && items[0].space === 'mine' && !status.demo;
  const share = await dialog(`Share ${items.length === 1 ? `“${brief(/.\.md$/i.test(what) ? what.slice(0, -3) : what)}”` : what}`, (close) => {
    const link = h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => close(await post('/api/shares', { kind: 'files', items: (more && with1.checked ? [...items, more.item] : items).map(({ space, path }) => ({ space, path })), ...set.value() })))({ currentTarget: e.submitter }); } },
    h('p.dialog-text', 'Anyone with the link can see it and download it.'), more && h('label.opt', h('div', h('b', more.text)), with1), set.el, h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', icon('link'), 'Make the link')));
    if (!both) return link;
    const box = h('div'), seg = h('div.seg.ways');
    let form = null; // stays as it is while somebody looks at the other one
    const choose = (n) => { [...seg.children].forEach((b, k) => b.classList.toggle('on', k === n)); box.replaceChildren(n ? form ??= peopleForm(items[0], close) : link); };
    seg.append(h('button', { type: 'button', onclick: () => choose(0) }, icon('link'), 'With a link'), h('button', { type: 'button', onclick: () => choose(1) }, icon('users'), 'With people here'));
    choose(people ? 1 : 0);
    return [seg, box];
  }, { picture: tile(items[0]) });
  if (!share) return;
  if (share !== true) await made(share, 'Here is the link', 'It is copied already. Send it to whoever you like.');
  show().catch(oops);
}

export async function askDialog(at) {
  if (isWith(at.space)) at = { space: 'mine', path: '' }; // what is somebody else's is for them to open
  const set = options('request'), name = at.path.split('/').pop() || SPACES[at.space];
  set.title.placeholder = 'Photos from the wedding'; set.title.required = true;
  const share = await dialog('Ask for files', (close) => h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => close(await post('/api/shares', { kind: 'request', to: at, ...set.value() })))({ currentTarget: e.submitter }); } },
    h('p.dialog-text', `Whoever has the link can put files into “${name}”. They don’t see what is in there.`), set.el, h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', icon('link'), 'Make the link'))), { picture: h('span.ic.k-folder', icon('inbox')) });
  if (!share) return;
  await made(share, 'Here is the link', 'It is copied already. Whoever opens it can send you files.');
  show().catch(oops);
}

/** Files that not even this server can read. They are encrypted here; the key is only in the link. */
export async function sealDialog() {
  const set = options('sealed'), input = h('input', { type: 'file', multiple: true, hidden: true }), list = h('p.dialog-text', 'Nothing chosen yet');
  let files = [];
  input.addEventListener('change', () => { files = [...input.files]; list.textContent = files.length ? `${files.length === 1 ? brief(files[0].name) : many(files.length, 'file')} · ${size(files.reduce((n, f) => n + f.size, 0))}` : 'Nothing chosen yet'; });
  set.title.placeholder = 'Sealed files';
  const share = await dialog('Send something sealed', (close) => h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => { if (!files.length) throw new Error('Please choose files first.'); close(await post('/api/shares', { kind: 'sealed', ...set.value() })); })({ currentTarget: e.submitter }); } },
    h('p.dialog-text', 'The files are encrypted on this device. Neither this server nor anybody on the way can read them, only whoever has the whole link. They aren’t in your files, and they go when the link ends.'),
    h('div.opt', list, h('button.btn.ghost.small', { type: 'button', style: { flex: 'none', 'margin-left': 'auto' }, onclick: () => input.click() }, icon('plus'), 'Choose files'), input), set.el,
    h('p.dialog-text', h('small', 'Title and message aren’t encrypted.')),
    h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', icon('lock'), 'Seal and send'))), { picture: h('span.ic.k-code', icon('lock')) });
  if (!share) return;
  const key = newKey();
  share.link += `#${key.text}`;
  remember(`sealed_${share.id}`, key.text);
  send(files.map((file) => ({ file, folder: '' })), { space: 'mine', path: '', id: share.id, seal: sealer(key) });
  const all = arrived();
  await made(share, 'Here is the link', 'Keep this page open until the files are up. Copy the whole link now: the part after # is the key, and only this browser remembers it.');
  if (!await all) toast('Some files didn’t arrive.', { bad: true });
  show().catch(oops);
}

async function change(s) {
  const set = options(s.kind, s);
  const yes = await dialog('Change the link', (close) => h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => { await put(`/api/shares/${s.id}`, { ...set.value(), off: !!s.off }); close(true); })({ currentTarget: e.submitter }); } }, set.el,
    h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', 'Save'))));
  if (yes) { toast('Saved'); await show(); }
}
const same = (s, more) => put(`/api/shares/${s.id}`, { title: s.title, message: s.message, expires: s.expires, views: s.maxViews, notify: s.notify, off: s.off, ...(s.kind === 'request' && { maxFiles: s.maxFiles, maxBytes: s.maxBytes }), ...more });

// ---- short links: a short address that leads to a long one

const plain = (u) => u.replace(/^https?:\/\/(www\.)?/, '').replace(/\/$/, '');
export async function shortDialog(s) {
  const now = Math.floor(Date.now() / 1000), d = s?.expires ? new Date(s.expires * 1000) : null;
  const url = h('input', { required: true, autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', inputmode: 'url', maxlength: '8000', placeholder: 'https://', value: s?.url || '' });
  const name = h('input', { autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', maxlength: '60', placeholder: 'wifi' }), title = h('input', { autocomplete: 'off', maxlength: '120', value: s?.title || '' });
  const ends = h('input.sw', { type: 'checkbox', checked: !!d }), day = h('input', { type: 'date', hidden: !d, 'aria-label': 'Until', min: new Date().toISOString().slice(0, 10), value: new Date((d || new Date(Date.now() + 30 * DAY * 1000)) - new Date().getTimezoneOffset() * 6e4).toISOString().slice(0, 10) });
  ends.addEventListener('change', () => { day.hidden = !ends.checked; });
  const said = () => { const until = ends.checked ? Math.floor(new Date(`${day.value}T23:59:59`) / 1000) : 0; if (ends.checked && !(until > now)) { day.focus(); throw new Error('Please choose a day that is still to come.'); } return { url: url.value, title: title.value, expires: until }; };
  const done = await dialog(s ? `Change ${s.link.replace(/^https?:\/\//, '')}` : 'Short link', (close) => h('form', { onsubmit: (e) => { e.preventDefault(); act(async () => close(s ? (await put(`/api/shorts/${s.id}`, said()), true) : await post('/api/shorts', { ...said(), name: name.value })))({ currentTarget: e.submitter }); } },
    h('p.dialog-text', s ? 'The short address stays the same, wherever it leads.' : 'A short address that leads to a long one. Short addresses can be guessed, so don’t use one for a secret.'),
    h('label.field', h('span', 'Where it leads'), url), !s && h('label.field', h('span', 'A name of your own (else five random letters and digits)'), name), h('label.field', h('span', 'A note for you (if you like)'), title),
    h('label.opt', h('div', h('b', 'Stops working'), h('small', 'At the end of a day you choose')), ends), day,
    h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', s ? 'Save' : [icon('link'), 'Make it short']))), { picture: h('span.ic.k-code', icon('link')) });
  if (!done) return;
  if (s) toast('Saved'); else await made(done, 'Here is the short link', 'It is copied already.', 'shorts');
  show().catch(oops);
}

function shortRow(s) {
  const now = Date.now() / 1000, address = s.link.replace(/^https?:\/\//, ''), out = s.expires && s.expires <= now;
  return h('div.share', { class: s.over ? 'over' : '' }, h('span.ic.k-code', icon('link')), h('div', h('b', { title: s.title || s.url }, address), h('small', { title: s.url }, `${s.title ? `${s.title} · ` : ''}${s.share ? 'a share of yours' : plain(s.url)}`),
    h('div.badges', h('span.badge', icon('eye'), s.opens ? `Opened ${many(s.opens, 'time')}, last ${since(s.seen)}` : 'Not opened yet'), s.off ? h('span.badge.warn', icon('x'), 'Paused') : s.expires > 0 && h('span.badge', { class: out ? 'warn' : '' }, icon('clock'), out ? 'Over' : `Until ${date(s.expires)}`))),
  h('div.btns', !s.over && h('button.btn.ghost.small', { onclick: act(() => copyText(s.link)) }, icon('copy'), 'Copy link'), quick(address, (at) => menu(at, [
    !s.over && ['copy', 'Copy the link', () => copyText(s.link)], !s.over && ['qr', 'QR code, send', () => made(s, address, 'The link is copied.', 'shorts')], ['eye', 'Open where it leads', () => { window.open(s.url, '_blank', 'noopener'); }],
    null, ['edit', 'Change', () => shortDialog(s)], s.off ? ['play', 'Go on', async () => { await put(`/api/shorts/${s.id}`, { title: s.title, expires: s.expires, off: false }); await show(); }] : !out && ['clock', 'Pause', async () => { await put(`/api/shorts/${s.id}`, { title: s.title, expires: s.expires, off: true }); await show(); }],
    ['trash', 'Delete', async () => { if (await sure('Delete this short link?', 'It stops working for everybody at once, also where it is printed. Where it leads stays as it is.', 'Delete it', { danger: true })) { await del(`/api/shorts/${s.id}`); await show(); } }, true]]))));
}

export async function page() {
  const [{ items }, { items: shorts }, { own, others }] = await Promise.all([get('/api/shares'), status.demo ? { items: [] } : get('/api/shorts'), status.demo ? { own: [], others: [] } : sharedRows(shareDialog)]), now = Date.now() / 1000;
  const full = (s) => s.maxViews > 0 && s.views >= s.maxViews;
  const row = (s) => {
    const over = s.over || full(s), asks = s.kind === 'request', sealed = s.kind === 'sealed', key = sealed && remember(`sealed_${s.id}`), first = s.items?.[0], left = s.expires - now;
    const badge = (pic, text, cls = '') => h('span.badge', { class: cls }, icon(pic), text);
    if (key) s.link += `#${key}`;
    const link = !over && (!sealed || key), what = sealed ? `${many(s.files, 'file')}, ${size(s.bytes)} · ${many(s.views, 'view')}` : asks ? `Into ${s.to.path.split('/').pop() || SPACES[s.to.space]} · ${s.files ? `${many(s.files, 'file')}, ${size(s.bytes)} so far` : 'nothing yet'}` : `${s.items.length > 1 ? `${many(s.items.length, 'thing')} · ` : ''}${many(s.views, 'view')}${s.downloads ? ` · ${many(s.downloads, 'download')}` : ''}${s.seen ? ` · last ${since(s.seen)}` : ''}`;
    return h('div.share', { class: over ? 'over' : '' }, sealed ? h('span.ic.k-code', icon('lock')) : asks ? h('span.ic.k-folder', icon('inbox')) : tile({ ...(first || { name: s.title }), until: 1 }), h('div', h('b', { title: s.title }, s.title), h('small', what),
      h('div.badges', s.off ? badge('x', 'Paused', 'warn') : s.expires && left <= 0 ? badge('clock', 'Over', 'warn') : full(s) ? badge('eye', 'All views used', 'warn') : s.expires ? badge('clock', left < DAY ? 'Less than a day left' : `${many(Math.ceil(left / DAY), 'day')} left`, left < 2 * DAY ? 'warn' : '') : badge('clock', 'Without an end'),
        sealed && badge('lock', key ? 'Encrypted' : 'Encrypted, link only on the device it was made on'), s.password && badge('key', 'Password'), s.maxViews > 0 && !full(s) && badge('eye', `${s.views} of ${s.maxViews} views`), s.writing && badge('edit', 'Others can write'), s.notify && badge('bell', 'Tells you'), s.items?.some((i) => i.gone) && badge('warn', s.items.every((i) => i.gone) ? 'The files are gone' : 'Some files are gone', 'warn'))),
    h('div.btns', link && h('button.btn.ghost.small', { onclick: act(() => copyText(s.link)) }, icon('copy'), 'Copy link'), quick(s.title, (at) => menu(at, [
      link && ['copy', 'Copy the link', () => copyText(s.link)], link && !sealed && ['qr', 'QR code, send', () => made(s, s.title, 'The link is copied.')], link && ['eye', 'See what others see', () => { window.open(s.link, '_blank', 'noopener'); }],
      asks ? ['folder', 'Open the folder', () => { location.hash = to('files', s.to.space, s.to.path); }] : !!first && !first.gone && ['folder', 'Show in its folder', () => { location.hash = to('files', first.space, first.path.split('/').slice(0, -1).join('/')); }],
      null, ['edit', 'Change', () => change(s)], s.off ? ['play', 'Go on', async () => { await same(s, { off: false }); await show(); }] : !over && ['clock', 'Pause', async () => { await same(s, { off: true }); await show(); }],
      ['trash', 'End it', async () => { if (await sure('End this link?', 'It stops working for everybody at once. ' + (sealed ? 'The sealed files are deleted.' : 'The files stay where they are.'), 'End it', { danger: true })) { await del(`/api/shares/${s.id}`); await show(); } }, true]]))));
  };
  const live = items.filter((s) => !s.over && !full(s)), past = items.filter((s) => !live.includes(s));
  return [h('div.head', h('div', h('h1', 'Shares'), h('p', live.length ? `${many(live.length, 'link')} working` : '')), h('div.btns', !status.demo && h('button.btn.ghost', { onclick: act(() => shortDialog()) }, icon('link'), 'Short link'), h('button.btn.primary', { onclick: act(() => askDialog({ space: 'mine', path: '' })) }, icon('inbox'), 'Ask for files'))),
    !items.length && !shorts.length && !own.length && !others.length && empty('link', 'Nothing is shared', 'Choose “Share” in the menu of a file or folder. Or ask somebody for files: they get a link and put them in.'),
    live.length > 0 && h('div.panel', live.map(row)), ...[[own, 'With people here'], [others, 'Shared with you']].map(([list, name], n) => list.length > 0 && h('section.section', { style: live.length || (n && own.length) ? { 'margin-top': '28px' } : {} }, h('div.row-head', h('h2', name)), h('div.panel', list))), shorts.length > 0 && h('section.section', { style: live.length || own.length || others.length ? { 'margin-top': '28px' } : {} }, h('div.row-head', h('h2', 'Short links')), h('div.panel', shorts.map(shortRow))), past.length > 0 && h('section.section', { style: { 'margin-top': '28px' } }, h('div.row-head', h('h2', 'Not working any more')), h('div.panel', past.map(row)))].filter(Boolean);
}
addEventListener('attic:share', (e) => shareDialog(e.detail).catch(oops));

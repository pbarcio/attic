// The backup: where it goes, how it is going, and bringing something back.
import { h, icon, get, post, put, del, size, when, exact, many, act, dialog, sure, menu, empty, copyText, save, toast, oops, spinner, Trouble } from './lib.js';
import { to, show } from './app.js';
import { listing, sorting, SPACES } from './files.js';
import { trusted } from './servers.js';
import { inApp } from './phone.js';
import { watch } from './upload.js';

const DRIVES = {
  google: { name: 'Google Drive', site: 'google.com/device', id: 'Client ID', secret: 'Client secret', folder: 'Attic backup', text: 'In the Google account of whoever says yes. Attic makes a folder there, and sees nothing else of the drive.' },
  dropbox: { name: 'Dropbox', id: 'App key', text: 'Your Attic gets a folder of its own there (Apps), and sees nothing else.' },
  onedrive: { name: 'OneDrive', id: 'Application (client) ID', text: 'Your Attic gets a folder of its own there (Apps), and sees nothing else.' },
};
const KINDS = { google: ['Google Drive', 'cloud', 'In a folder of your drive'], dropbox: ['Dropbox', 'cloud', 'In a folder of its own there'], onedrive: ['OneDrive', 'cloud', 'In a folder of its own there'],
  s3: ['Cloud storage', 'inbox', 'Rented: Backblaze B2, Cloudflare R2, Amazon S3 and others'], sftp: ['Server', 'server', 'A computer with SSH in another house, or a storage box'], webdav: ['WebDAV', 'folder', 'Nextcloud, a NAS, Koofr, or another Attic'], folder: ['Disk', 'box', 'Another disk of this server'] };
const line = (state, title, text, button) => h('div.opt.check', { class: state }, icon({ ok: 'check', bad: 'warn', tip: 'idea' }[state]), h('div', h('b', title), h('small', text)), button);
const night = (hour) => { const d = new Date(); d.setUTCHours(hour, 0, 0, 0); return d.toLocaleTimeString([], { hour: 'numeric' }); };
const day = (sec) => new Date(sec * 1000).toLocaleDateString([], { weekday: 'long', month: 'long', day: 'numeric', year: 'numeric' });

/** What somebody needs when the server is gone. It is shown until they say that they have it. */
export async function kitWindow({ key, kit }, first) {
  const has = await dialog(first ? 'Save the recovery kit' : 'The recovery kit', (close) => [
    h('p.dialog-text', 'If this server breaks, the kit brings everything back. It has the recovery key and the way to the backup in it. Without the key nobody can read the backup, not even you.'),
    h('div.field', h('span', 'Recovery key'), h('div.copy.key', h('span', key), h('button.btn', { type: 'button', onclick: act(() => copyText(key)) }, 'Copy'))),
    h('div.btns.kit', h('button.btn.primary', { type: 'button', onclick: () => { const url = URL.createObjectURL(new Blob([kit], { type: 'text/plain' })), a = h('a', { href: url, download: 'Attic backup kit.txt' }); document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(url), 60000); if (!inApp) toast('The kit is in your downloads'); } }, icon('down'), inApp ? 'Save the kit' : 'Download the kit'), h('button.btn', { type: 'button', onclick: act(() => copyText(kit)) }, icon('copy'), 'Copy all of it')),
    h('p.dialog-text', h('small', 'Keep it somewhere that isn’t this server: in your password manager, or printed in a drawer. Whoever has it can read the whole backup.')),
    h('div.modal-actions', first && h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Later'), h('button.btn', { type: 'button', class: first ? 'primary' : 'ghost', onclick: () => close(true) }, first ? 'I’ve saved it' : 'Close'))]);
  if (has && first) await post('/api/backup/now', { do: 'saved' });
}

/** Where should it go? Only what works is kept. First the kind of place, then what it takes to get there; a drive wants to hear a yes from its owner in between. */
function setUp(b) {
  const old = b.place;
  let kind = old?.kind, signed, asking = 0; // signed: the question a drive has got a yes for
  const field = (label, value, more = {}, note) => { const i = h('input', { value: String(value ?? ''), autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', maxlength: '1000', required: true, ...more }); return [i, h('label.field', h('span', label), i, note && h('small', note))]; };
  const was = (k) => (old?.kind === kind ? old[k] : ''), secret = (label) => field(label, '', { type: 'password', autocomplete: 'new-password', ...(old?.kind === kind && { placeholder: 'As it was', required: false }) });
  const may = { required: false }, help = (part, text) => h('a', { href: to('help', 'backup', part), target: '_blank' }, text);
  /** What each kind asks for: [what stands above it, the fields, what they say] */
  const sides = {
    s3: () => {
      const [url, urlF] = field('Address', was('url'), { placeholder: 's3.us-west-004.backblazeb2.com', inputmode: 'url' }, 'The cloud calls it “endpoint”.'), [bucket, bucketF] = field('Bucket', was('bucket')), [dir, dirF] = field('Folder in it', was('dir'), { placeholder: 'None', ...may }), [id, idF] = field('Key ID', was('id')), [key, keyF] = secret('Secret key');
      return [['Storage you rent. The key has to be one for this bucket only. ', help('Getting a bucket', 'How to get one')], [urlF, h('div.two.even', bucketF, dirF), idF, keyF], () => ({ url: url.value, bucket: bucket.value, dir: dir.value, id: id.value, secret: key.value })];
    },
    sftp: () => {
      const [host, hostF] = field('Address', was('host'), { placeholder: 'backup.example.com', inputmode: 'url' }), [port, portF] = field('Port', was('port') === 22 ? '' : was('port'), { type: 'number', min: '1', max: '65535', inputmode: 'numeric', placeholder: '22', ...may });
      const [user, userF] = field('Name', was('user')), [password, passF] = secret('Password'), [dir, dirF] = field('Folder', was('dir'), { placeholder: 'attic-backup', ...may }, 'It is made if it isn’t there.');
      return [['A computer in another house, a storage box, or whatever has SSH.'], [h('div.two', hostF, portF), userF, passF, dirF], () => ({ host: host.value, port: Number(port.value) || 0, user: user.value, password: password.value, dir: dir.value })];
    },
    webdav: () => {
      const [url, urlF] = field('Address', was('url'), { placeholder: 'https://cloud.example.com/remote.php/dav/files/sam', inputmode: 'url' }, 'Nextcloud shows it under Files, Settings.'), [user, userF] = field('Name', was('user')), [password, passF] = secret('Password'), [dir, dirF] = field('Folder', was('dir'), { placeholder: 'attic-backup', ...may }, 'It is made if it isn’t there.');
      return [['Nextcloud, a NAS, Koofr, a storage box, or an Attic somewhere else. If it can make passwords for a single app, take one of those.'], [urlF, userF, passF, dirF], () => ({ url: url.value, user: user.value, password: password.value, dir: dir.value })];
    },
    folder: () => [b.folder ? ['The disk that is connected as /backup. It helps when the other disk breaks, but not when the whole server is gone.'] : ['There is no disk for it yet. Give the container one more folder, on another disk, and start it again:', h('code.block', '/mnt/usb/attic:/backup')], [], () => ({})],
  };
  for (const [k, d] of Object.entries(DRIVES)) {
    sides[k] = () => {
      const [id, idF] = field(d.id, was('id')), [key, keyF] = d.secret ? secret(d.secret) : [], [dir, dirF] = field(d.folder ? 'Folder' : 'Folder in it', was('dir'), { placeholder: d.folder || 'None', ...may });
      const now = old?.kind === k && old.in, whose = now && h('div.opt.check.ok', icon('check'), h('div', h('b', 'Connected'), h('small', old.user || `${d.name} lets Attic in`)), h('button.btn.ghost', { type: 'button', onclick: act(() => send(true)) }, 'Connect again'));
      return [[`${d.text} To be let in, your Attic has to be registered there once, as an app of yours. `, help(d.name, 'How to do that'), '.'], [whose, idF, keyF, dirF], () => ({ id: id.value.trim(), secret: key?.value.trim() || '', dir: dir.value }), now];
    };
  }

  const wrong = h('p.wrong', { role: 'alert', hidden: true }), go = h('button.btn.primary', 'Connect'), body = h('div');
  const [key, keyF] = field('Recovery key of the backup that is there', '', { placeholder: 'abcd-efgh-…', ...may }, 'It is in the kit you saved when you set it up.');
  let close, said = () => ({}), known = false, back;
  const say = (err) => { wrong.textContent = err?.message || ''; wrong.hidden = !err; if (err) { wrong.scrollIntoView({ block: 'nearest' }); if (!wrong.isConnected) toast(err.message); } };
  const title = (text) => { const t = body.closest('.modal')?.querySelector('h3'); if (t) t.textContent = text; };
  const cancel = () => h('button.btn.ghost.quit', { type: 'button', onclick: () => close() }, 'Cancel');

  const choose = () => {
    asking++;
    title('Where should it go?');
    const pick = (k) => h('button.spot', { type: 'button', class: k === old?.kind ? 'on' : '', onclick: () => { kind = k; form(); } }, h('span.ic', icon(KINDS[k][1])), h('span', h('b', KINDS[k][0]), h('small', KINDS[k][2])), icon('chev'));
    body.replaceChildren(h('p.dialog-text', 'Everything is encrypted here before it goes out: nobody over there can read it.'), h('div.eyebrow', 'A drive you have already'), h('div.spots', ['google', 'dropbox', 'onedrive'].map(pick)), h('div.eyebrow', 'Storage and servers'), h('div.spots', ['s3', 'sftp', 'webdav', 'folder'].map(pick)), h('div.modal-actions', cancel()));
  };

  const forms = {}; // as they are filled in, also when somebody looks at another place in between
  const form = () => {
    asking++;
    const f = forms[kind] ??= (() => {
      const [hint, fields, values, now] = sides[kind](), top = h('div'), low = h('div'), acts = h('div.modal-actions', h('button.btn.ghost.first', { type: 'button', onclick: choose }, 'Another place'), cancel());
      return { values, now, top, low, acts, el: h('form', { onsubmit: (e) => { e.preventDefault(); act(() => send())(); } }, top, h('p.dialog-text.hint', hint), fields, low, acts) };
    })();
    said = f.values; known = !!f.now; keyF.hidden = true; say();
    go.hidden = kind === 'folder' && !b.folder;
    f.top.append(wrong); f.low.append(keyF); f.acts.append(go);
    back = () => { title(KINDS[kind][0]); body.replaceChildren(f.el); };
    back();
  };

  /** A drive wants to hear a yes from its owner, on a page of its own. True when it has. */
  const allow = async (q) => {
    const d = DRIVES[kind], mine = ++asking, s = await post('/api/backup/sign', { kind, id: q.id, secret: q.secret });
    return new Promise((done, fail) => {
      const stop = (f, x) => { if (mine === asking) asking++; f(x); };
      const ask = async (code) => { const { done: yes } = await post(`/api/backup/sign/${encodeURIComponent(s.id)}`, code ? { code } : {}); if (yes) { signed = { sign: s.id, kind, id: q.id, secret: q.secret }; stop(done, true); } };
      const leave = h('button.btn.ghost.first', { type: 'button', onclick: () => stop(done, false) }, 'Back');
      if (s.code) {
        const look = async () => {
          if (mine !== asking || !body.isConnected) return done(false);
          try { await ask(); } catch (e) { if (e.code !== 'offline') return stop(fail, e); } // the phone was put away for a moment
          if (mine === asking) setTimeout(look, 2000);
        };
        title(`Say yes at ${d.name}`);
        body.replaceChildren(h('p.dialog-text', `Open the page of ${kind === 'google' ? 'Google' : 'Microsoft'}, on this device or any other, and type in this code. Then say yes to your Attic.`), h('div.copy.device', h('span', s.code), h('button.btn.ghost', { type: 'button', onclick: act(() => copyText(s.code)) }, 'Copy')),
          h('div.btns.kit', h('a.btn.primary', { href: s.url, target: '_blank', rel: 'noopener noreferrer' }, `Open ${new URL(s.url).host.replace(/^www\./, '')}${new URL(s.url).pathname.replace(/\/$/, '')}`)), h('div.waiting', { role: 'status' }, spinner(), h('span', `Waiting for the yes from ${d.name}…`)),
          kind === 'google' && h('p.dialog-text', h('small', 'Google may say that it doesn’t know the app. That is right: it is your own.')), h('div.modal-actions', leave, cancel()));
        setTimeout(look, 1500);
        return;
      }
      const [code, codeF] = field('The code it shows', '', { autofocus: true }), bad = h('p.wrong', { role: 'alert', hidden: true }), next = h('button.btn.primary', 'Go on');
      title(`Say yes at ${d.name}`);
      body.replaceChildren(h('form', { onsubmit: async (e) => { e.preventDefault(); next.disabled = true; bad.hidden = true; try { await ask(code.value.trim()); } catch (err) { if (err.code !== 'backupcode') return stop(fail, err); bad.textContent = err.message; bad.hidden = false; code.select(); } finally { next.disabled = false; } } },
        bad, h('p.dialog-text', `Open the page of ${d.name} and say yes to your Attic. It shows a code: copy it, and paste it here.`), h('div.btns.kit', h('a.btn.ghost', { href: s.url, target: '_blank', rel: 'noopener noreferrer' }, `Open ${d.name}`)), codeF, h('div.modal-actions', leave, cancel(), next)));
    });
  };

  const send = async (anew) => {
    if (go.disabled) return;
    say();
    go.disabled = true; go.textContent = 'Trying it out…';
    const three = new Date(); three.setHours(3, 0, 0, 0);
    const q = { kind, hour: three.getUTCHours(), ...said() }, home = back;
    if (!keyF.hidden) q.key = key.value;
    try {
      if (DRIVES[kind]) {
        const same = signed?.kind === kind && signed.id === q.id && signed.secret === q.secret && !anew;
        if (!same && (anew || !known || q.id !== old.id || q.secret || b.trouble === 'backupsignin')) {
          signed = null;
          if (!await allow(q)) { if (body.isConnected) home(); return; }
          home();
        }
        if (signed) q.sign = signed.sign;
        delete q.id; delete q.secret;
      }
      for (;;) {
        try { return close(await put('/api/backup', q)); } catch (err) {
          if (err.code !== 'stranger' || !err.params.mark || err.params.mark === q.trust) throw err;
          if (!await trusted(q.host.trim(), err.params)) return;
          q.trust = err.params.mark;
        }
      }
    } catch (err) {
      if (['backuplate', 'backupsignin'].includes(err.code)) signed = null;
      if (body.isConnected && !go.isConnected) home();
      if (err.code === 'backupother') keyF.hidden = false;
      if (err.code !== 'cancelled') say(err);
      if (!keyF.hidden) key.focus();
    } finally { go.disabled = false; go.textContent = 'Connect'; }
  };
  return dialog(old ? 'Change the backup' : 'Where should it go?', (c) => { close = (v) => { asking++; c(v); }; queueMicrotask(old ? form : choose); return body; });
}
const begin = async (b) => {
  const got = await setUp(b);
  if (!got) return;
  await kitWindow(got, true);
  await show();
};

/** How it is, in lines. It is drawn again while something is going on. */
function lines(b, again) {
  const r = b.running, ago = when(b.done), last = `${/^\d/.test(ago) ? `Today at ${ago}` : ago}: ${many(b.files, 'file')}, ${size(b.bytes)}`;
  const bar = r && h('div.bar', h('i', { style: { width: `${r.step === 'tidy' ? 100 : Math.min(99, (r.bytes / (r.of || 1)) * 100)}%` } }));
  return [
    r ? h('div.opt.check.tip', icon('history'), h('div', h('b', r.step === 'tidy' ? 'Tidying up and testing' : 'Backing up…'), h('small', r.step === 'tidy' ? 'It is all there. Old days are deleted, and some of it is read back.' : `${many(r.files, 'file')} · ${size(r.bytes)} of ${size(r.of)} · ${size(r.sent)} sent`), bar), h('button.btn.ghost', { onclick: act(async () => { await post('/api/backup/now', { do: 'stop' }); await again(); }) }, 'Stop'))
      : b.paused ? line('tip', 'The backup rests', 'This Attic was brought back from its backup. Turn it on again when the old server is really gone: two that write to the same place get in each other’s way.', h('button.btn.primary', { onclick: act(async () => { await post('/api/backup/now', { do: 'start' }); await again(); }) }, 'Turn it on'))
        : b.trouble ? line('bad', b.done ? 'The last backup didn’t work' : 'It hasn’t worked yet', `${b.words} ${b.done ? `The last one that did: ${last}. ` : ''}Attic tries again by itself.`)
          : b.done ? line('ok', 'Everything is backed up', `${last}. The next one is tonight at about ${night(b.hour)}.`) : line('tip', 'The first backup is about to begin', ''),
    b.on && !b.saved && line('bad', 'You haven’t saved the recovery kit', 'Without it the backup is of no use when this server is gone.', h('button.btn.primary', { onclick: act(async () => { await kitWindow(await post('/api/backup/key', {}), true); await again(); }) }, 'Save it')),
    b.looked > 0 && (b.bad ? line('bad', `${many(b.bad, 'piece')} were damaged over there`, `Attic noticed it ${when(b.looked).toLowerCase()} and sends them again. If that happens more often, look for another place.`) : line('ok', 'It can be read', `Attic reads some of it back every week, last ${when(b.looked).toLowerCase()}. All of it was as it should be.`)),
    b.left > 0 && line('tip', `${many(b.left, 'file')} couldn’t be read`, 'The log of the server says which ones, and why.'),
  ].filter(Boolean);
}

async function overview() {
  let b = await get('/api/backup'), wait = 0;
  const crumb = h('div.crumbs.up', h('a', { href: to('system') }, 'This server'), icon('chev'), h('b', 'Backup'));
  if (!b.on) {
    return [crumb, h('div.head', h('h1.same', 'Backup')), empty('history', 'Everything, in a second place', 'Every night Attic sends an encrypted copy of all files, pages, links and accounts to another place: Google Drive or another drive, rented storage, a server somewhere else, or another disk. Only what is new goes out, and nobody over there can read it. When something is lost, or the whole server, you get it back from there.',
      h('button.btn.primary.pill', { onclick: act(() => begin(b)) }, icon('plus'), 'Set it up'), h('a.btn.ghost.pill', { href: to('help', 'backup') }, 'How it works'))];
  }
  if (b.trouble === 'backupvault') return [crumb, h('div.head', h('h1.same', 'Backup')), empty('warn', 'The settings can’t be read any more', 'The file servers.key in /data is another one now, and they were encrypted with the old one. Set the backup up again, with the recovery key from your kit.', h('button.btn.primary.pill', { onclick: act(() => begin({ ...b, place: null })) }, 'Set it up again'))];
  const box = h('section.panel.card'), facts = h('div.facts'), now = h('button.btn.ghost', { onclick: act(async () => { await post('/api/backup/now', { do: 'start' }); await again(); }) }, icon('history'), h('span', 'Back up now'));
  const fact = (name, value) => h('div', h('b', value), h('small', name));
  const paint = () => {
    box.replaceChildren(...lines(b, again));
    facts.replaceChildren(fact(b.days === 1 ? 'day kept' : 'days kept', String(b.days)), fact('stored there', size(b.kept)), fact('new last time', size(b.sent)));
    now.disabled = !!b.running || b.paused;
  };
  const again = async () => {
    const ran = b.running;
    b = await words();
    if (!box.isConnected && ran) return;
    paint();
    if (ran && !b.running) { drawDays().catch(oops); if (!b.trouble) toast('Everything is backed up'); }
    clearTimeout(wait);
    if (b.running) wait = setTimeout(() => { if (box.isConnected) again().catch(() => { wait = setTimeout(again, 5000); }); }, 1200);
  };
  const days = h('div'), drawDays = async () => {
    days.replaceChildren(spinner());
    let items;
    try { ({ items } = await get('/api/backup/days')); } catch (e) { days.replaceChildren(empty('warn', e.message, '', h('button.btn.ghost', { onclick: act(drawDays) }, 'Try again'))); return; }
    days.replaceChildren(items.length ? h('div.panel', items.map((d) => h('a.r.day', { href: to('backup', d.id, 'mine') }, h('span.n', h('span.ic', icon('calendar')), h('span', h('span.name', day(d.at)), h('small', new Date(d.at * 1000).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })))), h('span', many(d.files, 'file')), h('span', size(d.bytes)), icon('chev'))))
      : h('p.d', 'As soon as the first backup is done, its files are here.'));
  };
  const edit = (e) => menu(e.currentTarget, [['gear', 'Change where it goes', () => begin(b)], ['key', 'The recovery kit', async () => { await kitWindow(await post('/api/backup/key', {}), !b.saved); await again(); }], null,
    ['x', 'Turn it off', async () => { if (await sure('Turn the backup off?', 'Attic forgets where it goes. What is there stays there, and can still be read with your recovery kit.', 'Turn it off', { danger: true })) { await del('/api/backup'); toast('The backup is turned off'); await show(); } }, true]]);
  b = await words(b);
  paint();
  if (b.running) wait = setTimeout(() => again().catch(oops), 1000);
  if (b.done) drawDays().catch(oops); else days.replaceChildren(h('p.d', 'As soon as the first backup is done, its files are here.'));
  return [crumb, h('div.head', h('div', h('h1.same', 'Backup'), h('p', { title: b.name }, b.kind === 'folder' ? `On the disk ${b.name}` : `Encrypted, in ${b.name}`)), h('div.btns', now, h('button.btn.ghost', { onclick: edit }, icon('gear'), 'Edit'))),
    box, facts, h('section.section', h('div.row-head', h('h2', 'Bring something back')), h('p.d.under', 'Choose a day, and look into your files as they were then.'), days)];
}
/** The state, with words for what went wrong. */
async function words(b) {
  b ??= await get('/api/backup');
  if (b.trouble) b.words = new Trouble(b.trouble).message;
  return b;
}

/** One day: folders and files as they were. */
async function look([id, space, ...rest], { q = '' }) {
  if (!SPACES[space]) space = 'mine';
  const path = rest.join('/'), here = `/api/backup/days/${encodeURIComponent(id)}`;
  let got;
  const parts = path.split('/').filter(Boolean), crumb = (at) => h('div.crumbs', h('a', { href: to('backup') }, 'Backup'), icon('chev'), parts.length ? h('a', { href: to('backup', id, space) }, at) : h('b', at), parts.flatMap((name, n) => [icon('chev'), n === parts.length - 1 ? h('b', name) : h('a', { href: to('backup', id, space, ...parts.slice(0, n + 1)) }, name)]));
  try { got = await get(`${here}?space=${space}&path=${encodeURIComponent(path)}${q ? `&q=${encodeURIComponent(q)}` : ''}`); } catch (e) { return [crumb('That day'), empty('warn', e.message, '', h('a.btn.ghost', { href: to('backup') }, 'All days'))]; }
  const bring = async (some) => {
    const one = some.length === 1 && some[0].path ? `“${some[0].name}”` : some.length === 1 ? 'all of it' : many(some.length, 'thing');
    if (!await sure(`Bring back ${one}?`, `It goes into a new folder in ${SPACES[space]}, called “Back from ${new Date(got.at * 1000).toLocaleDateString('en-GB', { day: 'numeric', month: 'long', year: 'numeric' })}”. Nothing that is there now is changed.`, 'Bring it back')) return;
    await post(`${here}/back`, { space, paths: some.map((i) => i.path) });
    watch();
  };
  const items = got.items.map((i) => ({ ...i, far: 'backup' })), order = sorting(items), inside = (i) => { location.hash = to('backup', id, space, ...i.path.split('/')); };
  const input = h('input', { type: 'search', placeholder: 'Find a name on that day', 'aria-label': 'Find a name on that day', value: q, autocomplete: 'off', spellcheck: 'false', enterkeyhint: 'search' });
  return [crumb(day(got.at)),
    h('div.head', h('div', h('h1', parts.at(-1) || (q ? `“${q}”` : 'As it was')), h('p', `${exact(got.at)}${got.more ? ' · the first 2,000' : ''}`)), h('div.btns', !path && h('div.seg', Object.entries(SPACES).map(([k, name]) => h('a', { href: to('backup', id, k), class: k === space ? 'on' : '' }, name))), items.length > 0 && !q && h('button.btn.ghost', { onclick: act(() => bring([{ path, name: parts.at(-1) || '' }])) }, icon('back'), 'Bring all of it back'))),
    h('form.search.find-day', { onsubmit: (e) => { e.preventDefault(); location.hash = to('backup', id, space, ...parts, ...(input.value.trim() ? [{ q: input.value.trim() }] : [])); } }, icon('search'), input),
    items.length ? listing(order.items, { ...order, own: { still: true, open: (i) => (i.folder ? inside(i) : bring([i])), menu: (at, i, all, toggle) => menu(at, [i.folder && ['folder', 'Open', () => inside(i)], ['back', 'Bring it back', () => bring([i])], ['check', 'Select', toggle]].filter(Boolean)), bar: (some) => [['back', 'Bring them back', () => bring(some)]] } })
      : empty(q ? 'search' : 'folder', q ? 'Nothing of that name' : 'Nothing was in here', '')];
}

export const page = (rest, q) => (rest.length ? look(rest, q) : overview());

// Looking at one file, with the ones before and after it, what is known about it and its earlier versions.
import { h, icon, get, post, size, when, exact, kind, tile, where, thumbUrl, rawUrl, save, remember, hasPicture, ending, act, sure, toast, spinner, menu, oops, copyText, marked } from './lib.js';

const SHOWN = new Set('png jpg jpeg gif webp avif bmp'.split(' ')), TEXT_MAX = 512 * 1024;
/** What Attic reads the words of, and what there is no other way to look at here. */
const READ = new Set('pdf jpg jpeg png heic heif webp tif tiff avif docx docm dotx xlsx xlsm xltx pptx pptm ppsx potx odt ott ods ots odp otp epub rtf'.split(' ')), ONLY = new Set('docx docm dotx xlsx xlsm xltx pptx pptm ppsx potx odt ott ods ots odp otp epub rtf'.split(' '));

/** own: what the owner of the files can do with them. Somebody who only has a link doesn't get it. */
export function view(first, list, own) {
  let i = first, version = null, wording = false;
  const bar = h('div.view-bar'), stage = h('div.stage'), info = h('aside.info', { hidden: !own || remember('info') !== '1' || innerWidth < 900 }), el = h('dialog.view', { 'aria-label': 'File', 'data-theme': 'dark' }, bar, stage, info);
  const download = ([x]) => save(rawUrl(x, 'download=1')), near = (n) => list[list.indexOf(i) + n];
  const step = (n) => { const x = near(n); if (x) { i = x; version = null; wording = false; draw(); } };

  function draw() {
    const button = (pic, name, f, cls = '') => h('button.icon-btn', { 'aria-label': name, title: name, onclick: act(f), class: cls }, icon(pic));
    bar.replaceChildren(button('left', 'Back', () => el.close()), h('div', h('b', i.name), h('small', version ? `Version of ${exact(version.time)}` : `${size(i.size)} · ${when(i.time)}`)),
      own && !version && button('star', i.star ? 'No longer a favorite' : 'Favorite', async () => { await own.star(i); draw(); }, i.star ? 'starred' : ''),
      button('down', 'Download', () => download([version ? { ...i, version: version.id } : i])),
      own && !version && own.mayShare(i) && button('link', 'Share', () => own.share(i)),
      own && button('eye', 'Details and versions', () => { info.hidden = !info.hidden; remember('info', info.hidden ? '0' : '1'); draw(); }, info.hidden ? '' : 'on'),
      own && !version && button('more', 'More', (e) => menu(e.currentTarget ?? bar.lastChild, [
        own.mayMove(i) && ['edit', 'Rename', async () => { const it = i, path = await own.rename(it); if (path) { it.path = path; it.name = path.split('/').pop(); draw(); } }],
        own.mayMove(i) && ['move', 'Move', async () => { const it = i, [at] = await own.bring([it]) || []; if (at) { Object.assign(it, at); draw(); } }],
        ['copy', 'Copy', () => own.bring([i], true)],
        READ.has(ending(i.name)) && !ONLY.has(ending(i.name)) && ['page', wording ? 'Show it as it is' : 'Show the words in it', () => { wording = !wording; draw(); }],
        ['folder', 'Show in its folder', () => { const at = own.folder(i); if (location.hash === at) el.close(); else location.hash = at; }], own.mayMove(i) && null,
        own.mayMove(i) && ['trash', 'Move to trash', async () => { const gone = i; await own.trash([gone]); const next = near(1) || near(-1); list.splice(list.indexOf(gone), 1); if (next) { i = next; version = null; wording = false; draw(); } else el.close(); }, true]])));
    bar.querySelectorAll('button').forEach((b) => b.setAttribute('type', 'button'));
    for (const k of [...bar.childNodes]) if (k.nodeType === 3) k.remove(); // what wasn't there ("false")
    el.classList.toggle('with-info', !info.hidden);
    body();
    if (!info.hidden) details();
  }

  function body() {
    const it = version ? { ...i, version: version.id } : i, [k] = kind(i), src = rawUrl(it), mine = i;
    const steps = [near(-1) && h('button.icon-btn.step.prev', { 'aria-label': 'Previous', onclick: () => step(-1) }, icon('left')), near(1) && h('button.icon-btn.step.next', { 'aria-label': 'Next', onclick: () => step(1) }, icon('chev'))].filter(Boolean);
    const plain = (text, ...more) => h('div.plain', tile(version ? { name: i.name } : i, true), h('b', i.name), text && h('p', text), ...more);
    const button = (pic, text, f, primary) => h('button.btn', { class: primary ? 'primary' : 'ghost', onclick: f }, icon(pic), text);
    const get1 = () => button('down', `Download (${size(it.size)})`, () => download([it]), true);
    let what;
    const found = !version && i.found, page = found?.page, words = own && !version && (wording || ONLY.has(ending(i.name)));
    if (words) { what = spinner(); read(mine, steps, plain, get1); } else if (k === 'image' && (SHOWN.has(ending(i.name)) || (hasPicture(i) && !version))) {
      const original = SHOWN.has(ending(i.name)), small = !version && hasPicture(i) && ending(i.name) !== 'gif';
      what = h('img.pic', { alt: i.name, src: small ? thumbUrl(i, true) : src });
      let tried = !small;
      what.addEventListener('error', () => { if (!tried && original) { tried = true; what.src = src; } else if (mine === i) stage.replaceChildren(plain('This picture can’t be shown here.', get1()), ...steps); });
    } else if (k === 'video') what = h('video', { src, controls: true, playsinline: true, preload: 'metadata' });
    else if (k === 'audio') what = h('div.plain', tile(i, true), h('b', i.name), h('audio', { src, controls: true, preload: 'metadata' }));
    else if (k === 'pdf') { what = plain(found && h('span.found-at', page && h('b', `Page ${page}`), h('span', marked(found.text))), h('div.btns', button('eye', page > 1 ? `Open on page ${page}` : 'Open', () => window.open(page > 1 ? `${src}#page=${page}` : src, '_blank', 'noopener'), true), button('down', 'Download', () => download([it])))); what.querySelector('.cover').classList.add('tall'); }
    else if (k === 'code' || k === 'text' || ending(i.name) === 'csv' || i.size < 100000 && k === 'other') { what = spinner(); text(rawUrl(it, 'text=1'), mine, version, steps, plain, get1); }
    else what = plain('There is no preview for this kind of file.', get1());
    if (what.matches('video, audio')) what.addEventListener('error', () => { if (mine === i) stage.replaceChildren(plain('This browser can’t play it.', get1()), ...steps); });
    stage.replaceChildren(what, ...steps);
    // the next picture is there before somebody asks for it
    const next = near(1);
    if (next && !version && hasPicture(next) && kind(next)[0] === 'image') new Image().src = thumbUrl(next, true);
  }

  /** The words Attic has read in it: of a scan or a picture, or of a kind of file no browser can show. */
  async function read(mine, steps, plain, get1) {
    let show1;
    try {
      const t = await get(`/api/text?${where(mine)}`), pages = t.text.split('\f'), only = ONLY.has(ending(mine.name)), at = mine.found?.page;
      if (t.text) {
        show1 = h('div.words', h('div.words-top', h('p', only ? 'Only the words, not how it looks.' : t.seen ? 'Read from the picture, so there may be mistakes in it.' : 'Only the words, not how it looks.'), h('button.btn.ghost.small', { onclick: act(() => copyText(t.text.replaceAll('\f', '\n\n'))) }, icon('copy'), 'Copy'), only && h('button.btn.ghost.small', { onclick: () => download([mine]) }, icon('down'), 'Download')),
          pages.map((p, n) => h('section', { class: n + 1 === at ? 'at' : '' }, pages.length > 1 && h('small', `${/^(ppt|pps|pot|odp|otp)/.test(ending(mine.name)) ? 'Slide' : 'Page'} ${n + 1}`), h('pre', p || '(no words)'))));
      } else show1 = only ? plain(t.state === 'soon' ? 'Attic hasn’t come to it yet. Look again in a few minutes.' : 'There is no preview for this kind of file.', get1()) : plain(t.state === 'soon' ? 'Attic hasn’t read it yet. Look again in a few minutes.' : t.state === 'read' ? 'There are no words in it.' : 'Attic hasn’t read any words in it.');
    } catch { show1 = plain('It can’t be shown right now.', get1()); }
    if (mine !== i || version || !(wording || ONLY.has(ending(i.name)))) return;
    stage.replaceChildren(show1, ...steps);
    stage.scrollTop = 0;
    show1.querySelector('.at')?.scrollIntoView();
  }

  async function text(url, mine, v, steps, plain, get1) {
    let show1;
    try {
      const res = await fetch(url, mine.size > TEXT_MAX ? { headers: { Range: `bytes=0-${TEXT_MAX - 1}` } } : {});
      if (!res.ok) throw new Error(String(res.status));
      const data = new Uint8Array(await res.arrayBuffer());
      if (data.subarray(0, 8000).includes(0)) show1 = plain('There is no preview for this kind of file.', get1());
      else show1 = h('pre', { tabIndex: 0 }, new TextDecoder().decode(data), mine.size > TEXT_MAX ? '\n\n… The file goes on. Download it to see all of it.' : '');
    } catch { show1 = plain('It can’t be shown right now.', get1()); }
    if (mine === i && v === version) stage.replaceChildren(show1, ...steps);
  }

  async function details() {
    const mine = i;
    const dl = h('dl', ...[['Where', own.placeName(i)], ['Size', `${size(i.size)} (${i.size.toLocaleString()} bytes)`], ['Changed', exact(i.time)]].flatMap(([a, b]) => [h('dt', a), h('dd', b)]));
    if (i.look) { info.replaceChildren(h('h3', 'Details'), dl, h('small', `${i.by} shares it with you. You can look at it and download it, but not change it.`)); return; }
    info.replaceChildren(h('h3', 'Details'), dl, h('h3', 'Versions'));
    let old = [];
    try { old = (await get(`/api/versions?${where(i)}`)).items; } catch (e) { oops(e); }
    if (mine !== i) return;
    info.replaceChildren(h('h3', 'Details'), dl, h('h3', 'Versions'),
      h('div.ver', h('div', 'Now', h('small', exact(i.time))), version && h('button.btn.ghost.small', { onclick: () => { version = null; draw(); } }, 'Show')),
      ...old.map((v) => h('div.ver', h('div', exact(v.time), h('small', `${size(v.size)}${v.by ? ` · replaced by ${v.by}` : ''}`)),
        version?.id === v.id ? h('span.badge', 'Shown') : h('button.icon-btn', { 'aria-label': 'Look at it', title: 'Look at it', onclick: () => { version = v; draw(); } }, icon('eye')),
        h('button.icon-btn', { 'aria-label': 'Bring it back', title: 'Bring it back', onclick: act(async () => {
          if (!await sure('Bring this version back?', 'The file as it is now stays as a version of its own.', 'Bring it back')) return;
          await post(`/api/versions/${v.id}/restore`, {});
          Object.assign(i, { size: v.size, time: v.time }); version = null; toast('It’s back'); draw(); own.changed();
        }) }, icon('back')))),
      ...(old.length ? [] : [h('small', 'When this file is replaced, the old one is kept here for half a year.')]));
  }

  el.addEventListener('keydown', (e) => { if (e.target.closest('input, video, audio, pre')) return; if (e.key === 'ArrowLeft') step(-1); if (e.key === 'ArrowRight') step(1); });
  let from = null;
  stage.addEventListener('pointerdown', (e) => { from = e.pointerType === 'touch' && e.isPrimary && !e.target.closest('video, audio, pre, .words, button') ? e : null; });
  stage.addEventListener('pointerup', (e) => { if (!from) return; const x = e.clientX - from.clientX, y = e.clientY - from.clientY; from = null; if (Math.abs(x) > 60 && Math.abs(x) > Math.abs(y) * 1.5 && (visualViewport?.scale || 1) < 1.05) step(x > 0 ? -1 : 1); });
  // the back button of the browser (or a swipe) closes it
  history.pushState({ view: true }, '');
  const back = () => el.close();
  addEventListener('popstate', back);
  el.addEventListener('close', () => { removeEventListener('popstate', back); if (history.state?.view) history.back(); el.remove(); });
  document.body.append(el);
  draw();
  el.showModal();
}

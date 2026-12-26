// Writing on a page that was shared, for whoever has come with a link that allows it. They write on the same page as everybody else who
// has it open (live.js), and that is all they can do: no pictures, no new pages, no other title. They never write by themselves: without
// the others there is nothing to write on.
import { h, icon, get, ask, act, brief, copyText, oops, remember, toast, touch, Trouble } from './lib.js';
import { read, schema } from './markdown.js';
import { edit } from './editor.js';
import { finder } from './find.js';
import { folds, handles, blockKeys, blockMenu, blockOf, reveal } from './blocks.js';
import { tables, tableMenu, fromTabs } from './tables.js';
import { passages, spoken } from './talk.js';
import { live, others } from './live.js';
import { between, sane, heard, sumOf } from './meet.js';
import { company, meet, status } from './here.js';

const LATER = 'Not sent yet';
/** That a visitor is writing, and what of it hasn't arrived. It stays in this tab, and is gone with it: the computer may not be theirs. */
export const kept = (key) => { try { return JSON.parse(sessionStorage.getItem(`attic_along_${key}`)); } catch { return null; } };
const keep = (key, v) => { try { if (v) sessionStorage.setItem(`attic_along_${key}`, JSON.stringify(v)); else sessionStorage.removeItem(`attic_along_${key}`); } catch { /* it is full, or a private window */ } };

export const called = () => remember('guest') || '';
/** What the others will call them. undefined: they would rather not. */
export async function introduce() {
  const name = await ask('What is your name?', { label: 'The others see it beside what you write', value: called(), yes: 'Go on' });
  if (name) remember('guest', name.slice(0, 60));
  return name;
}

/**
 * base: the address of the link; place: which page it is, for the server. options:
 *   around        what the editor needs to know about where the page is
 *   say, look     about comments, if the link allows them; talk(): there is a new one
 *   named(name)   the file is called something else
 *   done()        they want to go back to reading
 * Gives { editor, bar, note, flush(), leave() }.
 */
export async function along(base, place, { around, say, look, talk = () => {}, named, done }) {
  const { old } = kept(place) || {}, d = await get(`${base}/page?${place}`);
  const p = { page: read(old ? old.base : d.text), saved: d.text, rev: old ? '' : d.rev, time: d.time, badge: h('span.badge.ok'), here: company((x) => meet(p, x)), dirty: false };
  const note = h('div'), me1 = h('button.btn.ghost.small.pen-name', { type: 'button', title: 'Change your name', onclick: act(async () => { if (await introduce()) { name1(); p.live.again(); } }) }), name1 = () => me1.replaceChildren(icon('user'), h('span', called()));
  let over = false, timer = 0, began = 0, tries = 0;
  const hold = () => { if (p.dirty) keep(place, { old: p.live.kept() }); }, none = () => keep(place, {}), let1 = () => { p.dirty = false; none(); };
  p.touched = () => {
    if (p.quiet || over) return;
    p.dirty = true;
    began ||= Date.now(); // who goes on writing is saved now and then too
    clearTimeout(timer);
    timer = setTimeout(() => store().catch(oops), Math.max(0, Math.min(1000, began + 10000 - Date.now())));
    if (p.badge.textContent === 'Saved') status(p.badge, 'saving');
    p.live.push();
  };
  async function store() {
    clearTimeout(timer);
    began = 0;
    if (p.saving) { await p.saving.catch(() => {}); if (!p.dirty) return; }
    p.saving = (async () => {
      p.live.sync();
      p.dirty = false;
      status(p.badge, 'saving');
      try {
        await p.live.save();
        tries = 0;
        if (!p.dirty) { let1(); status(p.badge, 'saved'); }
      } catch (e) {
        p.dirty = true;
        hold();
        if (over) return;
        if (e.status === 403 || e.status === 404) { ended(e); return; }
        status(p.badge, 'waiting', LATER);
        if (!(e instanceof Trouble) || !(e.code === 'offline' || e.status === 429 || e.status >= 500)) throw e;
        timer = setTimeout(() => store().catch(oops), Math.min(60000, 2000 * 2 ** (tries++)));
      }
    })();
    try { await p.saving; } finally { p.saving = null; }
  }
  async function flush() {
    if (!over && (p.dirty || p.saving)) await store();
    if (p.dirty && !over) throw new Trouble('offline');
  }
  /** Nothing more can be written. What was written last and hasn't arrived can still be taken along. */
  function ended(e) {
    if (over) return;
    p.live.sync();
    const text = p.live.text(), lost = p.live.left() > 0;
    keep(place, lost ? { old: p.live.kept() } : ['gone', 'link', 'line'].includes(e.code) ? null : {});
    p.dirty = lost;
    over = true;
    clearTimeout(timer);
    p.live.end();
    p.here.set([]);
    editor.stop();
    bar.remove();
    const again = h('button.btn.primary.small', { onclick: () => location.reload() }, 'Load it again'), back = h('button.btn.primary.small', { onclick: act(done) }, 'Back to the page');
    const [title, words, button] = { password: ['The link has to be opened again', 'It has been open for long.', again], link: ['This link doesn’t work any more', 'Whoever has shared the page has ended it.'], gone: ['Nobody writes here any more', 'The page is gone, or it can only be read now.', back], line: ['You can’t write from here', 'Something between you and the server holds back what the others write. In another network it may work.', back] }[e.code] || ['That got mixed up', 'Load the page again, and go on.', again];
    note.replaceChildren(h('div.notice', icon('warn'), h('div', h('b', title), h('small', words + (lost ? ' What you have written last didn’t arrive.' : ''))), lost && h('button.btn.ghost.small', { onclick: act(() => copyText(text)) }, icon('copy'), 'Copy the text'), button));
    note.scrollIntoView({ block: 'center', behavior: 'smooth' });
  }

  const editor = p.editor = edit({
    doc: old ? sane(p.page.doc, old.fixes).doc : p.page.doc, ...around, changed: (_, other) => { if (!other) p.touched(); }, moved: () => p.live?.push(), reveal, say, spoken: say && spoken, tabs: fromTabs, table: tableMenu,
    tools: [finder(), folds(), blockKeys(), handles({ say }), tables(), ...(say ? [passages(look)] : []), others()], block: (view, b) => blockMenu(view, b, blockOf(view.state), { say }),
  });
  p.live = live(p, {
    door: { at: `${base}/live`, page: () => `${base}/page?${place}`, more: () => place, name: called },
    people: p.here.set, heard() {}, talk, head() {}, sent: none, gone: () => ended(new Trouble('gone')), over: ended,
    named: (name) => named(name.replace(/\.md$/i, '')),
    saved() {
      if (!p.live.mine() && !p.saving) { clearTimeout(timer); let1(); status(p.badge, 'saved'); }
      for (const x of editor.view.dom.querySelectorAll('.pic .missing')) x.parentNode.again?.(); // one that somebody has just put in is there for visitors once the page is saved
    },
  });
  status(p.badge, 'saved');
  name1();
  if (old) { // done again, as if it was written now
    const { state } = editor.view, { doc } = read(old.text);
    const { tr } = state;
    if (sumOf(tr.doc) === old.sum) { heard(schema, old.steps).forEach((s) => tr.step(s)); p.sent = old; } else between(tr.doc, doc).steps.forEach((s) => tr.step(s)); // a page that reads differently than it was written
    editor.view.dispatch(tr);
  } else none();

  let away = 0;
  const hide = () => {
    clearTimeout(away);
    if (document.visibilityState === 'hidden') { hold(); if (p.dirty) store().catch(() => {}); away = setTimeout(() => p.live.pause(), 60000); } else p.live.wake();
  }, online = () => { p.live.wake(); if (p.dirty) store().catch(() => {}); }, before = (e) => { if (p.dirty && !over) { hold(); if (p.live.left()) e.preventDefault(); } };
  document.addEventListener('visibilitychange', hide); addEventListener('online', online); addEventListener('beforeunload', before); addEventListener('pagehide', hold);
  const bar = h('div.pen-bar', me1, h('span.pen-gap'), p.here.el, p.badge, h('button.btn.primary.small', { onclick: act(async () => { const was = over; await done(); if (!was) toast('Saved'); }) }, 'Done'));
  p.live.open();
  if (!touch) setTimeout(() => editor.focus());
  return {
    editor, note, bar, flush,
    /** Goes, if all of it is written down. */
    async leave() {
      await flush();
      over = true;
      clearTimeout(timer); clearTimeout(away);
      p.live.end();
      if (!p.dirty) keep(place);
      document.removeEventListener('visibilitychange', hide); removeEventListener('online', online); removeEventListener('beforeunload', before); removeEventListener('pagehide', hold);
    },
  };
}

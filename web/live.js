// Several people on one page at the same moment: what goes to the server and what comes from it. How steps of several people come
// together is in meet.js, and what the server does with them in internal/app/live.go.
//
// A page that is open belongs to a session. Whoever is alone saves every few seconds as ever, and sends the steps with that. As soon as
// somebody else is there, every step goes right away. Without a session (the first moment, or something in between that keeps what the
// server says to itself) everybody writes by themselves, and Attic asks what to do if two did at once.
import * as P from '/vendor/prose.js';
import { schema, read, write } from './markdown.js';
import { at, hear, enter, bring, adopt, keep, between, heard, sane, sum, sumOf } from './meet.js';
import { h, get, post, put, where, Trouble } from './lib.js';

let never = false, silent = 0, worked = false; // never: nothing comes through here
const nap = (ms) => new Promise((ok) => { setTimeout(ok, ms); });
const quick = (f, ms) => Promise.race([f, nap(ms).then(() => { throw new Trouble('offline'); })]);

// ---- where the others are

const key = new P.PluginKey('others'), { Decoration, DecorationSet } = P;
const flag = (x) => h('span.caret', { class: `who-${x.color % 8}`, 'aria-hidden': 'true' }, h('i', { 'data-name': x.name })); // the name isn't text: it would be in the way of whoever looks for words
function flags(doc, all) {
  const out = [], end = doc.content.size;
  for (const x of all.values()) {
    const a = Math.min(x.a, end), b = Math.min(x.h, end);
    out.push(Decoration.widget(b, () => flag(x), { key: `${x.id} ${x.color} ${x.name} ${x.turn}`, side: 10, ignoreSelection: true }));
    if (a !== b) out.push(Decoration.inline(Math.min(a, b), Math.max(a, b), { class: `there who-${x.color % 8}` }));
  }
  return DecorationSet.create(doc, out);
}
/** The plugin that shows them. */
export const others = () => new P.Plugin({ key, state: {
  init: () => ({ all: new Map(), set: DecorationSet.empty }),
  apply(tr, was) {
    const m = tr.getMeta(key);
    if (!m && (!tr.docChanged || !was.all.size)) return was;
    const all = m || new Map([...was.all].map(([k, x]) => [k, { ...x, a: tr.mapping.map(x.a, -1), h: tr.mapping.map(x.h, -1) }]));
    return { all, set: all.size ? flags(tr.doc, all) : DecorationSet.empty };
  },
}, props: { decorations(s) { return key.getState(s).set; } } });

// ---- one page

/**
 * p: the page (docs.js). o: what it wants to know:
 *   people(list)   who else is there     saved()       it was written down, by whomever
 *   heard()        the page was changed  head()        what is at the top of the file was changed
 *   look           whoever is here can only look at it, and doesn't come in
 *   moved(path, space)  it is somewhere else  gone(by)      it was thrown away
 *   talk()         something was said about it
 *   sent()         everything that was done here has reached the server, and somebody is there who writes it down
 *   door           for visitors who came with a link: { at, page(), more(), name() }: the addresses, what has to be in every one, and what they are called
 *   named(name)    what the file is called: visitors don't hear where it goes
 *   over(e)        it is over for good. Without this everybody writes by themselves from then on
 */
export function live(p, o) {
  const { view } = p.editor, door = o.door || { at: '/api/live', page: () => `/api/page?${where(p)}`, more: () => '' };
  const line1 = (more = '') => `${door.at}/${id}?${[more, door.more()].filter(Boolean).join('&')}`;
  let id = '', me = '', ready = false, off = !!o.look, ended = false, paused = false, state = null; // state: when the page isn't on the screen any more
  let was = view.state.doc, since = [], known = true, turn = 0, merged = null, outside = false; // was: the page when it was last written down; since: what was done after that; known: p.saved is that page
  let mended = false, ill = '', who = [], queue = [], pumping = null, opening = null, line = null, tries = 0, fails = 0, lately = 0, going = Promise.resolve();
  let pushing = 0, resting = 0, again = 0, merging = 0, spot = '', composed = 0;

  const now = () => state || view.state, doc = () => now().doc, page = () => at(now());
  const apply = (tr, quiet) => { const q = p.quiet; p.quiet = !!quiet; try { if (state) state = state.apply(tr); else view.dispatch(tr); } finally { p.quiet = q; } };
  const rank = () => Math.max(0, who.findIndex((x) => x.id === me)), together = () => who.length > 1;
  const mine = () => page().mine.length > 0 || since.some((x) => x.by === me);
  const through = (d, steps) => { for (const s of steps) { const r = s.apply(d); if (r.failed) throw new Error(r.failed); d = r.doc; } return d; };
  /** The text of the page, letter for letter as it was wherever nobody has changed it. */
  const text = () => (p.source ? p.source.text() : write(doc(), p.page));

  // -- a page that is shown as text: what is written there is done to the page, and what others do to the page is done there

  /** Where the cursor was put just now has to be known before anything is changed, or it jumps back. */
  const read1 = () => { if (!state && !view.isDestroyed) view.domObserver.flush(); };
  function sync() {
    read1();
    if (!p.source) return;
    const t = p.source.text();
    if (t === p.shown) return;
    const next = read(t), { tr } = now();
    between(doc(), next.doc).steps.forEach((s) => tr.step(s));
    if (tr.docChanged) apply(tr, true);
    if (next.head !== p.page.head) p.headNew = true;
    adopt(p.page, doc(), next);
    p.shown = t;
  }
  function show() {
    if (state) return;
    if (p.source) { const t = write(doc(), p.page); if (t !== p.shown) { p.source.take(t); p.shown = t; } }
    o.heard();
  }
  /** These are the letters in the file now. */
  function letters(next, ...docs) {
    const { head } = p.page;
    for (const d of docs) adopt(p.page, d, next);
    if (p.headNew) p.page.head = head; else if (next.head !== head) { Object.assign(p.page, { head: next.head, before: next.before }); o.head(); }
  }

  // -- coming in, and listening

  /** Joins the others, or comes back to them. */
  function open(now1) {
    if (opening) return opening;
    if (never || off || ended || paused || ready || (!id && !now1 && (p.dirty || p.saving))) return Promise.resolve();
    clearTimeout(again);
    opening = (async () => {
      try {
        await pump();
        if (!id) await join();
        if (document.readyState !== 'complete') await Promise.race([new Promise((ok) => { addEventListener('load', () => setTimeout(ok, 100), { once: true }); }), nap(10000)]); // or Firefox goes on loading for ever
        if (ended || paused) return;
        await listen();
        tries = 0;
        if (page().mine.length || p.dirty) push();
      } catch (e) {
        if (e.status === 410) id = '';
        if (e.status && ![410, 429].includes(e.status) && e.status < 500) off = true; // it isn't there any more, or not for them
        else if (!(e instanceof Trouble)) broken(e);
        if (tries > 1) { who = []; people(); }
        if (never) id = ''; // each one by themselves, then
        if ((off || never) && !ended) o.over?.(off ? e : new Trouble('line'));
        else if (!off) again = setTimeout(open, Math.min(30000, 400 * 2 ** tries++) * (0.7 + Math.random() * 0.6));
      } finally { opening = null; }
    })();
    return opening;
  }
  async function join() {
    const from = p.sent || { me, v: page().v }, d = await post(o.door ? `${door.at}?${door.more()}` : door.at, { ...(from.me && page().mine.length && { me: from.me, v: from.v }), ...(!o.door && { space: p.space, path: p.path, ...(ill && { broken: ill }) }), rev: p.rev }), t = d.text ?? p.saved, r = read(t);
    ill = '';
    if (ended) throw new Trouble('offline');
    sync();
    const { doc: base } = sane(r.doc, d.fixes), list = [];
    let all = base;
    for (const b of d.steps) { const x = sane(all, b.steps); all = x.doc; list.push(...x.steps.map((step) => ({ step, by: b.by }))); }
    if (d.sum && sumOf(base) !== d.sum) { // two that read the same text differently can't write together
      if (o.door || mended) { off = true; throw new Trouble('over'); }
      ill = d.id; mended = true; // unless it is because of a visitor: then it begins anew
      throw new Trouble('over', 410);
    }
    if (p.tried?.text === t) confirm(p.tried.n); // it was written down, only the answer got lost
    else confirm(d.mine); // the same, if it went to the others
    p.tried = p.sent = null;
    const before = doc();
    apply(enter(now(), all, d.v).tr);
    ({ id, me, turn } = d);
    was = base; since = list.map((x, i) => ({ ...x, v: d.saved + i + 1 })); known = true; merged = null; outside = false; spot = '';
    if (d.text !== undefined) letters(r, doc());
    Object.assign(p, { rev: d.rev, saved: t });
    if (!before.eq(doc())) show();
    if (d.outside) queue.push({ outside: d.outside });
  }
  /** What was done by whoever is here is known now. */
  function confirm(n) { const s = page(); if (n) apply(hear(now(), s.mine.slice(0, n).map(({ step }) => ({ step, by: 'me' })), 'me', s.v).tr); }

  async function listen() {
    const stop = new AbortController(), res = await quick(fetch(line1(`me=${encodeURIComponent(me)}&v=${page().v}${door.name ? `&name=${encodeURIComponent(door.name())}` : ''}`), { signal: stop.signal, credentials: 'same-origin' }).catch(() => { throw new Trouble('offline'); }), 15000).catch((e) => { stop.abort(); throw e; });
    if (!res.ok) { const { error } = await res.json().catch(() => ({})); if (res.status === 401) dispatchEvent(new Event('attic:out')); throw new Trouble(error || 'trouble', res.status); }
    const reader = res.body.pipeThrough(new TextDecoderStream()).getReader(), my = { stop };
    let got = null, rest = '';
    const first = new Promise((ok) => { got = ok; });
    line = my;
    lately = Date.now();
    (async () => {
      try {
        for (;;) {
          const { value, done } = await reader.read();
          if (done || line !== my) break;
          lately = Date.now();
          const all = (rest + value).split('\n\n');
          rest = all.pop();
          for (const x of all) if (x.startsWith('data: ')) queue.push(JSON.parse(x.slice(6)));
          got();
          pump();
        }
      } catch { /* it broke */ }
      if (line === my) { hang(); if (!ended && !paused) { clearTimeout(again); again = setTimeout(open, 300 + Math.random() * 700); } }
    })();
    try { await quick(first, 8000); worked = true; } catch (e) { hang(); if (!worked && !ended && ++silent > 1) never = true; throw e; } // something in between keeps it to itself
    if (line === my) ready = true;
  }
  const hang = () => { ready = false; line?.stop.abort(); line = null; };
  /** Something doesn't fit. Coming in anew puts it right: what was written here is kept. */
  function broken(e) { console.warn('writing together:', e); hang(); id = ''; queue = []; if (++fails > 3) { off = true; o.over?.(new Trouble('over')); } }

  // -- what comes

  /** The page stays as it is under a finger: whatever appears between touching and letting go is taken for the answer by an iPhone, and the tap is lost. */
  let down = 0, lifted = 0;
  const ears = new AbortController(), ear = (el, type, f) => el.addEventListener(type, f, { signal: ears.signal, capture: true, passive: true });
  ear(window, 'pointerdown', () => { down = Date.now(); });
  for (const type of ['pointerup', 'pointercancel']) ear(window, type, (e) => { if (down) { down = 0; lifted = Date.now() + (type === 'pointerup' && e.pointerType === 'touch' ? 400 : 60); } });
  /** Not while somebody has a menu open that knows where on the page it belongs, or is about to put a letter together. */
  const busy = () => {
    if (state) return false;
    if (Date.now() < Math.max(lifted, down && down + 4000)) return true;
    if (view.domObserver.flushingSoon > -1) return true;
    if (!view.composing) composed = 0; else if (Date.now() - (composed ||= Date.now()) < 3000) return true;
    return !!view.dragging || !!document.querySelector('.pop:not(.suggest), .menu:not(.aside), .dragging');
  };
  function pump() {
    pumping ||= (async () => {
      while (queue.length) {
        if (busy()) { await nap(120); continue; }
        const m = queue.shift();
        while (m.since && !m.at && queue[0]?.since) { const next = queue.shift(); Object.assign(m, next, { since: [...m.since, ...next.since] }); }
        try { await take(m); } catch (e) { broken(e); if (!ended) again = setTimeout(open, 500); }
      }
    })().finally(() => { pumping = null; if (queue.length) pump(); });
    return pumping;
  }
  async function take(m) {
    let last = page().v; // what was done here comes twice: as the answer, and with the news
    const news = (m.since || []).filter((b) => b.v > last && (last = b.v)), list = [];
    let last1 = page().doc;
    for (const b of news) { const x = news.every((y) => y.by === me) ? { steps: heard(schema, b.steps) } : sane(last1, b.steps); last1 = x.doc; list.push(...x.steps.map((step) => ({ step, by: b.by }))); }
    if (list.length) {
      sync();
      const { v } = page();
      if (v + list.length !== last) throw new Error(`${v} and ${list.length} aren't ${last}`);
      const { tr, steps } = hear(now(), list, me), before = doc();
      apply(tr);
      if (doc() !== before) keep(p.page, before, doc(), !!p.source);
      steps.forEach((step, i) => since.push({ step, by: list[i].by, v: v + i + 1 }));
      if (list.some((x) => x.by !== me)) { show(); rest(); }
    }
    if (m.name) o.named?.(m.name);
    if (m.at) there(m);
    if (m.who) { if (m.who.some((x) => !who.some((y) => y.id === x.id))) spot = ''; ({ who } = m); people(); if (outside) queue.push({ outside: true }); if (together()) push(); }
    if ('saved' in m) await saved(m);
    if (m.outside) await other(m.now);
    if (m.moved) o.moved(m.moved, m.space);
    if ('gone' in m) { off = true; hang(); who = []; people(); o.gone(m.gone); }
    if (m.talk) o.talk();
  }
  function people() {
    read1();
    const all = key.getState(now()).all, left = new Map([...all].filter(([k]) => who.some((x) => x.id === k)));
    if (left.size !== all.size) apply(now().tr.setMeta(key, left).setMeta('addToHistory', false));
    o.people(who.filter((x) => x.id !== me));
  }
  /** Where somebody is: said about version m.v, and by now it may be another one. */
  function there({ at: [a, b], by, v }) {
    read1();
    const x = who.find((y) => y.id === by), s = page();
    if (!x || by === me || (v < s.v && !since.some((y) => y.v === v + 1))) return;
    const maps = [...since.filter((y) => y.v > v), ...s.mine].map((y) => y.step.getMap()), move = (pos) => Math.min(maps.reduce((q, k) => k.map(q, -1), pos), doc().content.size);
    apply(now().tr.setMeta(key, new Map([...key.getState(now()).all, [by, { id: by, name: x.me ? 'You' : x.name, color: x.color, a: move(a), h: move(b), turn: Date.now() }]])).setMeta('addToHistory', false));
  }
  /** Somebody has written the page down. */
  async function saved(m) {
    if (m.turn <= turn) return;
    was = m.saved === page().v ? page().doc : through(was, since.filter((x) => x.v <= m.saved).map((x) => x.step));
    since = since.filter((x) => x.v > m.saved);
    ({ turn } = m);
    let t = m.text;
    if (t === undefined) {
      t = write(was, p.page);
      if (sum(t) !== m.has) { // other letters, or another head
        const d = await get(door.page()).catch(() => null);
        t = d?.rev === m.rev ? d.text : undefined;
        if (t !== undefined) { sync(); letters(read(t), ...(p.source ? [] : [was, doc()])); show(); } // who writes it as text keeps their own
      }
    }
    known = t !== undefined; merged = null; outside = false;
    Object.assign(p, { rev: m.rev, time: m.time || p.time, saved: known ? t : p.saved });
    if (!since.length) clearTimeout(resting);
    o.saved();
  }
  /** Something else has changed the file. One of them puts it together with the page; if that one doesn't, the next one does. */
  async function other(mine1) {
    outside = true;
    clearTimeout(merging);
    const later = (ms) => { merging = setTimeout(() => { if (outside) { queue.push({ outside: true, now: true }); pump(); } }, ms); };
    if (rank() && !mine1) { later(rank() * 2500); return; }
    const d = await get(door.page()).catch(() => null);
    if (!d) { later(3000); return; }
    outside = false;
    if (d.rev === p.rev) return;
    sync();
    const next = read(d.text), { tr } = now(), before = merged || (known ? read(p.saved).doc : was);
    bring(tr, merged ? between(merged, doc()).steps : [...between(before, was).steps, ...since.map((x) => x.step), ...page().mine.map((x) => x.step)], before, next.doc);
    if (tr.docChanged) apply(tr.setMeta('addToHistory', false), true);
    merged = next.doc;
    Object.assign(p, { rev: d.rev, saved: d.text });
    letters(next, doc());
    show();
    p.touched(true);
  }

  // -- what goes

  const go = (f) => (going = going.catch(() => {}).then(f));
  /** What was done here goes to the others in a moment. */
  function push() { if (!pushing && ready && together()) pushing = setTimeout(() => { pushing = 0; go(send).catch(() => {}); }, 120); }
  async function send() {
    if (!ready || !together() || state) return;
    sync();
    const s = page(), n = Math.min(s.mine.length, 500), steps = s.mine.slice(0, n).map((x) => x.step.toJSON()), { anchor, head } = now().selection, here = p.source || n < s.mine.length || !spot && !view.hasFocus() ? null : [anchor, head], key1 = `${here}`;
    if (!n && (!here || key1 === spot)) return;
    try {
      const r = await post(line1(), { me, v: s.v, steps, ...(here && { at: here }) });
      if (here) spot = key1;
      if (n) { queue.push({ since: [{ v: r.v, by: me, steps }] }); await pump(); }
    } catch (e) {
      if ([403, 404, 410].includes(e.status)) { hang(); if (e.status === 410) id = ''; open(); return; } // coming back tells what it is
      if (e.code !== 'behind' && e.status !== 429) throw e;
      await nap(e.status === 429 ? 2000 : 60); // what is missing is on its way
      await pump();
    }
    if (page().mine.length) push(); else o.sent?.();
  }
  /** Writes the page down, with everything that was done. */
  const save = () => go(async () => {
    for (let i = 0, waited = 0; i < 50 && waited < 75;) {
      await pump();
      if (!id) { await open(true); if (!id) throw new Trouble('offline'); }
      if (outside) { waited++; await nap(200); continue; }
      sync();
      const s = page();
      if (s.mine.length > 1000) { // somebody has written for long without a connection
        const steps = s.mine.slice(0, 1000).map((x) => x.step.toJSON());
        try { queue.push({ since: [{ v: (await post(line1(), { me, v: s.v, steps })).v, by: me, steps }] }); } catch (e) { if (e.code !== 'behind' && e.status !== 410) throw e; i++; if (e.status === 410) { hang(); id = ''; } else { await nap(100); await open(); } }
        continue;
      }
      const steps = s.mine.map((x) => x.step.toJSON()), t = text(), d = doc(), r = read(t), same = r.doc.eq(d), { headNew } = p;
      if (t === p.saved && known && !steps.length && !since.length && !merged) return;
      p.headNew = false;
      try {
        const m = await put(line1(), { me, v: s.v, steps, text: t, base: p.rev, fixes: same ? [] : between(r.doc, d).steps.map((x) => x.toJSON()), sum: sumOf(d), has: sum(t) });
        if (steps.length) queue.push({ since: [{ v: m.saved, by: me, steps }] });
        queue.push({ ...m, text: t });
        await pump();
        return;
      } catch (e) {
        p.headNew ||= headNew;
        i++;
        if (e.code === 'behind') { await nap(80 + 40 * i); if (i % 6 === 5) hang(); if (!ready) await open(); } // six times: something got lost on the way
        else if (e.code === 'changed') { queue.push({ outside: true }); } else if (e.status === 410) { hang(); id = ''; } else throw e;
      }
    }
    throw new Trouble('offline');
  });
  /** What others have done and nobody writes down (they went away) is written down here. */
  function rest() { clearTimeout(resting); resting = setTimeout(() => { if (since.length && ready && !p.dirty) save().catch(() => {}); }, 6000 + rank() * 2000 + (o.door ? 15000 : 0)); }

  return {
    open, sync, text, mine, doc,
    /** How much was done that nobody knows yet. */
    left: () => page().mine.length,
    /** Does this page belong to a session? Before that, everybody saves by themselves. */
    async joined() { if (opening && !id) await opening; return !!id && !off; },
    save, push,
    /** What nobody knows of yet, for when the page is opened again. Not more than that: what has reached the server comes from there, and would be there twice. */
    kept() {
      sync();
      const { v, doc: base, mine: list } = page(), t = write(base, p.page);
      return list.length ? { me, v, base: t, fixes: between(read(t).doc, base).steps.map((x) => x.toJSON()), sum: sumOf(base), steps: list.map((x) => x.step.toJSON()), text: text() } : null;
    },
    /** The page was written down without a session. */
    alone(n) { confirm(n); was = page().doc; since = []; known = true; open(); },
    /** Nobody looks at it: the others needn't be told, and it catches up later. */
    pause() { if (paused) return; paused = true; hang(); clearTimeout(again); who = []; people(); },
    /** The same page, under another name. */
    again() { hang(); clearTimeout(again); open(); },
    wake() { paused = false; tries = 0; if (ready && Date.now() - lately > 40000) hang(); open(); },
    /** Where somebody is. */
    goTo(who1) { const x = key.getState(view.state).all.get(who1); return x ? Math.min(x.h, doc().content.size) : -1; },
    /** The editor goes away, and what isn't written down yet is written down without it. */
    aside() { state = view.state; who = []; },
    end() { ended = true; ears.abort(); hang(); for (const t of [again, resting, merging, pushing]) clearTimeout(t); },
  };
}

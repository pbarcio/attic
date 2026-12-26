// Comments: what people say about a page, or about some words of it. They aren't in the file. A comment remembers its words with a
// little of what is around them, and finds them again after the page was changed, here or by another program.
//
// passages(open)      the plugin that marks the words; open(id) when one is pressed
// talk(options)       everything else. options:
//   view()            the editor
//   side              where the list goes
//   list() add(c) change(id, c) drop(id) places(items)      what the server is asked
//   guest             somebody with a link: { name() , named(name) }
//   may(c)            may one delete that comment?
//   reveal(view, pos) makes a place visible that is folded away
//   count(n)          how many conversations aren't done
import * as P from '/vendor/prose.js';
import { schema } from './markdown.js';
import { unfold } from './parts.js';
import { h, icon, act, brief, exact, many, menu, oops, sure, toast, touch, when } from './lib.js';

const N = schema.nodes, { Decoration, DecorationSet } = P, key = new P.PluginKey('talk'), MOST = 1000, AROUND = 40;

// ---- where the words are

/** All that can be read on a page, in one piece, and which letter is where. */
export function flat(doc) {
  const parts = [];
  let text = '';
  doc.descendants((n, pos) => {
    if (n.isText) { parts.push([text.length, pos, n.text.length, 0]); text += n.text; return false; }
    if (n.isBlock && text && !text.endsWith('\n')) text += '\n';
    if (n.isLeaf) { const t = n.type === N.br ? '\n' : n.type === N.formula ? n.attrs.tex : n.type === N.image ? `[${n.attrs.src.split('/').pop()}]` : n.isBlock ? `[${n.type.name}]` : ''; if (t) parts.push([text.length, pos, t.length, n.nodeSize]); text += t; return false; }
    return true;
  });
  /** The place on the page of a letter. end: right after the letter before it. */
  const place = (at, end) => {
    let lo = 0, hi = parts.length - 1;
    while (lo < hi) { const mid = (lo + hi + 1) >> 1; if (end ? parts[mid][0] < at : parts[mid][0] <= at) lo = mid; else hi = mid - 1; }
    const [off, pos, len, leaf] = parts[lo];
    return leaf ? (end ? pos + leaf : pos) : pos + Math.min(at - off, len);
  };
  /** The letter at a place of the page. */
  const letter = (pos, end) => {
    let out = end ? 0 : text.length;
    for (const [off, p, len, leaf] of parts) { const size = leaf || len; if (end ? p < pos : p + size > pos) { const x = leaf ? (end ? len : 0) : Math.max(0, Math.min(pos - p, len)); if (end) out = off + x; else return off + x; } else if (end) break; }
    return out;
  };
  return { text, place, letter, empty: !parts.length };
}
const whole = (s) => s.replace(/^[\uDC00-\uDFFF]|[\uD800-\uDBFF]$/g, ''); // not half of a letter
/** What a comment remembers about the words from … to. null: there are none. */
export function remembered(f, from, to) {
  let a = f.letter(from), b = f.letter(to, true);
  while (a < b && /\s/.test(f.text[a])) a++;
  while (b > a && /\s/.test(f.text[b - 1])) b--;
  if (b > a + MOST) b = a + MOST;
  return b > a ? { quote: whole(f.text.slice(a, b)), before: whole(f.text.slice(Math.max(0, a - AROUND), a)), after: whole(f.text.slice(b, b + AROUND)), spot: a } : null;
}
const tail = (a, b) => { let n = 0; while (n < a.length && n < b.length && a[a.length - 1 - n] === b[b.length - 1 - n]) n++; return n; };
const head = (a, b) => { let n = 0; while (n < a.length && n < b.length && a[n] === b[n]) n++; return n; };
/** Finds the words again: [first letter, after the last one], or null. */
export function locate(text, { quote = '', before = '', after = '', spot = 0 }) {
  if (!quote) return null;
  const nearer = (a, b) => Math.abs(a - spot) < Math.abs(b - spot);
  let best = null;
  for (let i = text.indexOf(quote); i >= 0; i = text.indexOf(quote, i + 1)) {
    const same = tail(before, text.slice(Math.max(0, i - AROUND), i)) + head(after, text.slice(i + quote.length, i + quote.length + AROUND));
    if (!best || same > best.same || (same === best.same && nearer(i, best.at))) best = { at: i, same };
  }
  if (best && (quote.length >= 20 || best.same >= Math.min(4, before.length + after.length))) return [best.at, best.at + quote.length]; // a short word somewhere else is another one
  const b = before.slice(-24), a = after.slice(0, 24); // the words were changed, and what is around them wasn't
  if (b.trim().length > 5 && a.trim().length > 5) {
    let hit = null;
    for (let i = text.indexOf(b); i >= 0; i = text.indexOf(b, i + 1)) { const from = i + b.length, to = text.indexOf(a, from); if (to > from && to - from <= quote.length * 3 + 80 && (!hit || nearer(from, hit[0]))) hit = [from, to]; }
    if (hit) return hit;
  }
  if (quote.length >= 24) { // a part of them is still there
    const half = quote.length >> 1;
    for (const part of [quote.slice(0, half), quote.slice(-half)]) { const i = text.indexOf(part); if (i >= 0) return [i, i + part.length]; }
  }
  return null;
}

// ---- the marks

const drawn = (n) => n.type === N.math || n.type === N.raw || n.type === N.toc || n.type === N.rule || (n.type === N.pre && /^mermaid$/i.test(n.attrs.lang || ''));
function marks(doc, items, draft, now) {
  const out = [];
  for (const { id, from, to } of draft ? [...items, { id: -1, ...draft }] : items) {
    if (!(to > from) || to > doc.content.size) continue;
    const c = `said${id === now || id === -1 ? ' now' : ''}`;
    out.push(Decoration.inline(from, to, { class: c }));
    doc.nodesBetween(from, to, (n, pos) => { if (n.isBlock && drawn(n)) { out.push(Decoration.node(pos, pos + n.nodeSize, { class: c })); return false; } return !n.isTextblock; });
  }
  return DecorationSet.create(doc, out);
}
export const passages = (open) => new P.Plugin({ key, state: {
  init: () => ({ items: [], draft: null, now: 0, set: DecorationSet.empty }),
  apply(tr, was) {
    const m = tr.getMeta(key);
    if (!m && !tr.docChanged) return was;
    const move = (x) => x && { ...x, from: tr.mapping.map(x.from, 1), to: tr.mapping.map(x.to, -1) }, s = { ...was, items: was.items.map(move), draft: move(was.draft), ...m };
    s.set = !m && !s.items.length && !s.draft ? DecorationSet.empty : marks(tr.doc, s.items, s.draft, s.now);
    return s;
  },
}, props: {
  decorations(state) { return key.getState(state).set; },
  handleDOMEvents: {
    click(view, e) { const id = !e.button && !e.target.closest('a, button, input') && view.state.selection.empty && (!getSelection() || getSelection().isCollapsed || !view.editable) && at(view, e); if (id) open(id); return false; },
  },
}, view(view) {
  let t = null;
  const down = (e) => { t = e.touches.length === 1 && !view.hasFocus() && e.target.closest?.('.said') ? { x: e.touches[0].clientX, y: e.touches[0].clientY, at: Date.now() } : null; };
  /** A finger on the words, while nobody is writing: the conversation, and no keyboard. (Not in handleDOMEvents: there it can't be kept from putting the cursor.) */
  const up = (e) => {
    const c = e.changedTouches[0], was = t;
    t = null;
    if (!was || !view.editable || Date.now() - was.at > 400 || Math.hypot(c.clientX - was.x, c.clientY - was.y) > 8 || e.target.closest('a, button, input, .pic')) return;
    const id = at(view, c);
    if (!id) return;
    e.preventDefault();
    open(id);
  };
  view.dom.addEventListener('touchstart', down, { passive: true });
  view.dom.addEventListener('touchend', up, { passive: false });
  return { destroy() { view.dom.removeEventListener('touchstart', down); view.dom.removeEventListener('touchend', up); } };
} });
/** The conversation at a place of the screen; the shortest one, if there are several. */
function at(view, { clientX: left, clientY: top }) {
  const p = view.posAtCoords({ left, top });
  return p ? here(view.state, p.pos, p.inside) : 0;
}
function here(state, pos, inside = -1) {
  const all = (key.getState(state)?.items || []).filter((x) => x.to > x.from && ((pos >= x.from && pos <= x.to) || (inside >= x.from && inside < x.to)));
  return all.sort((a, b) => (a.to - a.from) - (b.to - b.from))[0]?.id || 0;
}
/** Is the cursor in words somebody has said something about? */
export const spoken = (state) => (state.selection.empty ? here(state, state.selection.from) : 0);

// ---- the conversations

const URLS = /(https?:\/\/[^\s<>"]+[^\s<>".,;:!?)\]'’”])/;
const words = (c) => (c.guest ? c.text : c.text.split(URLS).map((x, i) => (i % 2 ? h('a', { href: x, target: '_blank', rel: 'noopener noreferrer' }, x) : x)));
const name = (c) => c.by || 'A guest';
const tall = (t) => { t.style.height = 'auto'; t.style.height = `${Math.min(t.scrollHeight + 2, 220)}px`; };

export function talk(o) {
  let all = [], card = null, listed = false, showDone = false, pill = null, chosen = null;
  const drafts = new Map(), state = () => key.getState(o.view().state), say = (m) => { const v = o.view(); if (!v.isDestroyed) v.dispatch(v.state.tr.setMeta(key, m).setMeta('addToHistory', false)); };
  const roots = () => all.filter((c) => !c.parent), answers = (c) => all.filter((x) => x.parent === c.id), open = () => roots().filter((c) => !c.done), one = (id) => all.find((c) => c.id === id), spot = (id) => state().items.find((x) => x.id === id && x.to > x.from);
  /** Its words as they are on the page now. */
  const quote = (c) => { const p = spot(c.id), f = p && flat(o.view().state.doc); return brief(((p && remembered(f, p.from, p.to)?.quote) || c.quote).replace(/\s+/g, ' ').replace(/\[([^\]]+\.\w{2,5})\]/g, '$1'), 70); };
  /** Looks for the words of every conversation. again: also of those whose place is known. */
  function place(again) {
    const f = flat(o.view().state.doc), was = new Map(again ? [] : state().items.filter((x) => x.to > x.from).map((x) => [x.id, x])), items = [];
    for (const c of open()) {
      if (!c.quote) continue;
      const known = was.get(c.id), l = !known && !f.empty && locate(f.text, c);
      if (known) items.push(known); else if (l) items.push({ id: c.id, from: f.place(l[0]), to: f.place(l[1], true) });
    }
    say({ items });
  }
  const draw = () => { o.count(open().length); if (listed) list(); };
  async function load() { const { items } = await o.list(); all = items; if (o.view().isDestroyed) return; place(); draw(); if (card?.id) { if (one(card.id)) card.draw(); else shut(); } }
  /** After the page was saved: the words may be others now. */
  async function settle() {
    if (!all.some((c) => c.quote && !c.done) || !o.places) return;
    place();
    const f = flat(o.view().state.doc), items = [];
    for (const { id, from, to } of state().items) {
      const c = one(id), now = c && to > from && remembered(f, from, to), l = now && locate(f.text, c);
      if (now && (now.quote !== c.quote || !l || l[0] !== now.spot)) items.push({ c, now, was: { quote: c.quote, before: c.before, after: c.after, spot: c.spot } });
    }
    if (!items.length) return;
    for (const { c, now } of items) Object.assign(c, now);
    try { await o.places(items.map(({ c, now }) => ({ id: c.id, ...now }))); } catch { for (const { c, was } of items) Object.assign(c, was); } // with the next change it is tried again
  }

  // -- the small window at the words

  function shut() {
    if (!card) return;
    const { el, stop } = card;
    card = null;
    stop(); el.remove();
    say({ now: 0, draft: null });
  }
  /** box: where to put it, if not at the words. draw(): what is in it. */
  function show(id, words1, box, fill) {
    shut();
    const el = h('section.talk', { role: 'dialog', 'aria-label': 'Comment', tabindex: '-1' }), away = (e) => { if (!el.contains(e.target) && !e.target.closest?.('.menu, dialog, .toast, .talk-list, .say-it')) shut(); };
    const fit = () => { const v = visualViewport; if (touch && v) el.style.bottom = `${Math.max(0, innerHeight - v.height - v.offsetTop)}px`; };
    const put = () => {
      if (touch) { fit(); return; }
      const v = o.view(), r = box?.() || (() => { const a = v.coordsAtPos(words1.from, 1), b = v.coordsAtPos(words1.to, -1), page = v.dom.getBoundingClientRect(); return { left: a.top === b.top ? a.left : page.left, top: a.top, bottom: b.bottom }; })();
      const below = r.bottom + 8 + el.offsetHeight < innerHeight - 8 || r.top - el.offsetHeight - 8 < 70;
      el.style.left = `${Math.max(8, Math.min(r.left - 6, innerWidth - el.offsetWidth - 16)) + scrollX}px`;
      el.style.top = `${(below ? r.bottom + 8 : r.top - el.offsetHeight - 8) + scrollY}px`;
    };
    const keys = (e) => { if (e.key !== 'Escape' || document.querySelector('.menu, dialog[open]') || e.target.closest?.('.find')) return; e.preventDefault(); e.stopPropagation(); shut(); if (o.view().editable && !touch) o.view().focus(); };
    document.body.append(el);
    addEventListener('keydown', keys, true); addEventListener('pointerdown', away, true); addEventListener('resize', put); visualViewport?.addEventListener('resize', fit); visualViewport?.addEventListener('scroll', fit);
    card = { id, el, put, draw() { fill(el); put(); }, stop() { removeEventListener('keydown', keys, true); removeEventListener('pointerdown', away, true); removeEventListener('resize', put); visualViewport?.removeEventListener('resize', fit); visualViewport?.removeEventListener('scroll', fit); } };
    card.draw();
  }
  /** Where something is written. done(text) sends it. */
  function box1(id, hint, yes, done, first) {
    const t = h('textarea', { rows: 1, maxlength: '5000', placeholder: hint, 'aria-label': hint, oninput: () => { drafts.set(id, t.value); tall(t); send.disabled = !t.value.trim(); el.classList.toggle('busy', !!t.value); if (card && !touch) card.put(); } });
    t.value = drafts.get(id) || '';
    const who = o.guest && !o.guest.name() && h('input', { 'aria-label': 'Your name', placeholder: 'Your name', maxlength: '60', autocomplete: 'name' });
    const go = act(async () => {
      if (!t.value.trim()) return;
      if (who && !who.value.trim()) { who.focus(); toast('Say who you are, please.', { bad: true }); return; }
      if (who) o.guest.named(who.value.trim());
      const text = t.value;
      drafts.delete(id); // whatever is drawn now has an empty box
      try { await done(text); } catch (e) { drafts.set(id, text); throw e; }
    });
    const send = h('button.btn.primary.small', { type: 'button', disabled: !t.value.trim(), title: `${/Mac|iPhone|iPad/.test(navigator.platform) ? '⌘' : 'Ctrl'} Enter`, onclick: go }, yes);
    const el = h('div.talk-new', { class: first || t.value ? 'busy' : '' }, t, h('div.talk-send', who, send));
    t.addEventListener('focus', () => el.classList.add('busy'));
    t.addEventListener('keydown', (e) => { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); send.click(); } });
    setTimeout(() => tall(t));
    return { el, t };
  }
  function word(c) {
    const own = c.me && !o.guest, away = o.may(c, answers(c).length), text = h('p', words(c));
    const change = () => {
      const t = h('textarea', { rows: 1, maxlength: '5000', 'aria-label': 'Comment' });
      t.value = c.text;
      text.replaceWith(h('div.talk-new.busy', t, h('div.talk-send', h('button.btn.ghost.small', { onclick: () => card?.draw() }, 'Cancel'), h('button.btn.primary.small', { onclick: act(async () => { if (!t.value.trim()) return; Object.assign(c, await o.change(c.id, { text: t.value })); card?.draw(); draw(); }) }, 'Save'))));
      tall(t); t.focus(); card?.put();
    };
    const remove = async () => {
      const n = answers(c).length;
      if (n && !await sure('Delete the conversation?', `${many(n, 'answer')} ${n === 1 ? 'goes' : 'go'} with it.`, 'Delete', { danger: true })) return;
      await o.drop(c.id);
      all = all.filter((x) => x.id !== c.id && x.parent !== c.id);
      if (c.parent) card?.draw(); else shut();
      place(); draw();
      toast('The comment is deleted');
    };
    return h('div.talk-word', h('span.ava', { class: c.guest ? 'guest' : '' }, [...name(c)][0].toUpperCase()), h('div', h('div.talk-by', h('b', name(c)), c.guest && !o.guest && h('span', 'by the link'), c.via && h('span', `with ${c.via}`), h('small', { title: exact(c.created) }, `${when(c.created)}${c.edited ? ', changed' : ''}`),
      (own || away) && h('button.icon-btn', { 'aria-label': 'More', onclick: (e) => menu(e.currentTarget, [own && ['edit', 'Change', change], away && ['trash', 'Delete', remove, true]]) }, icon('more'))), text));
  }
  const answer = async (c, text) => { all.push(await o.add({ text, parent: c.id })); if (c.done) { c.done = 0; place(); } card?.draw(); draw(); };
  /** Opens one conversation. from: the row of the list it was pressed in. */
  function look(id, from) {
    const c = one(id);
    if (!c) { toast('That comment isn’t there any more.', { bad: true }); return; }
    shut();
    const p = spot(id), rect = from && (() => from.isConnected ? from.getBoundingClientRect() : { left: innerWidth / 2 - 170, top: 120, bottom: 120 });
    if (p) { say({ now: id }); o.reveal?.(o.view(), p.from); unfold(o.view(), p.from); const y = o.view().coordsAtPos(p.from).top, low = touch ? innerHeight * 0.4 : innerHeight - 260; if (y < 90 || y > low) scrollBy({ top: y - innerHeight * (touch ? 0.2 : 0.3), behavior: 'instant' }); }
    show(id, p, p ? null : rect || (() => ({ left: innerWidth / 2 - 170, top: 120, bottom: 120 })), (el) => {
      const c1 = one(id), call1 = async (is) => { const r = await o.change(id, { done: is }); Object.assign(c1, { done: r.done || 0, doneBy: r.doneBy || '' }); place(); draw(); }, done = act(async () => {
        const is = !c1.done;
        await call1(is);
        if (!is) { look(id); return; }
        shut();
        toast('Done. It stays in the list of comments.', { undo: act(() => call1(false)) });
      }), was = el.querySelector('.talk-new textarea') === document.activeElement;
      const { el: next, t } = box1(id, 'Answer', 'Send', (text) => answer(c1, text));
      el.replaceChildren(h('div.talk-head', h('b', c1.done ? `Done${c1.doneBy ? ` · ${c1.doneBy}` : ''}` : c1.quote ? 'Comment' : 'About the page'), !o.guest && h('button.btn.ghost.small', { onclick: done }, icon(c1.done ? 'back' : 'check'), c1.done ? 'Open again' : 'Done'), h('button.icon-btn', { 'aria-label': 'Close', onclick: () => shut() }, icon('x'))),
        !p && c1.quote ? h('blockquote', brief(c1.quote, 160), !c1.done && h('small', 'These words aren’t on the page any more.')) : '', h('div.talk-words', [c1, ...answers(c1)].map(word)), next);
      if (was) t.focus();
      const box = el.querySelector('.talk-words');
      box.scrollTop = box.scrollHeight;
    });
  }
  /** Begins one, about the words from … to. */
  function begin(from, to) {
    const now = remembered(flat(o.view().state.doc), from, to);
    if (!now) { toast('There are no words to say something about.', { bad: true }); return; }
    shut();
    say({ draft: { from, to } });
    if (touch) { const y = o.view().coordsAtPos(from).top; if (y < 80 || y > innerHeight * 0.35) scrollBy({ top: y - innerHeight * 0.2, behavior: 'instant' }); }
    show(0, { from, to }, null, (el) => {
      const { el: next, t } = box1('new', 'What about it?', 'Comment', async (text) => { const p = state().draft, c = await o.add({ text, ...((p && remembered(flat(o.view().state.doc), p.from, p.to)) || now) }); all.push(c); shut(); place(); draw(); look(c.id); }, true);
      el.replaceChildren(h('div.talk-head', h('b', 'Comment'), h('button.icon-btn', { 'aria-label': 'Close', onclick: () => shut() }, icon('x'))), next);
      t.focus({ preventScroll: true });
    });
  }
  /** What the button in the editor does: about what is selected, or the conversation the cursor is in, or the block it is in. */
  function press(view, range) {
    const { selection: s, doc } = view.state, id = !range && spoken(view.state);
    if (range) { begin(...range); return; }
    if (id) { if (touch) view.dom.blur(); look(id); return; }
    let { from, to } = s;
    if (s.empty) { const { $from } = s; if (!$from.depth) return; from = $from.start(); to = $from.end(); }
    if (s instanceof P.NodeSelection && !s.node.isInline && !s.node.isAtom) { from++; to--; }
    begin(from, Math.min(to, doc.content.size));
  }

  // -- all of them

  function list() {
    listed = true;
    const y = (c) => spot(c.id)?.from ?? (c.quote ? 1e9 : -1), now = open().sort((a, b) => y(a) - y(b) || a.created - b.created), done = roots().filter((c) => c.done).sort((a, b) => b.done - a.done);
    const row = (c) => { const n = answers(c).length, b = h('button.past-row.talk-row', { class: c.done ? 'done' : '', onclick: () => look(c.id, b) }, c.quote && h('q', quote(c)), h('span', brief(c.text.replace(/\s+/g, ' '), 140)), h('small', [name(c), when(c.created), n > 0 && many(n, 'answer'), !c.done && c.quote && !spot(c.id) && 'words are gone'].filter(Boolean).join(' · '))); return b; };
    const { el } = box1('page', 'About the whole page', 'Comment', async (text) => { all.push(await o.add({ text })); draw(); });
    o.side.classList.add('talk-list');
    o.side.hidden = false;
    o.side.replaceChildren(h('div.past-head', h('b', 'Comments'), h('button.icon-btn', { 'aria-label': 'Close', onclick: hide }, icon('x'))), ...(now.length ? now.map(row) : [h('p.dialog-text', done.length ? 'Everything is done.' : touch ? 'Nobody has said anything yet. Select some words and press the speech bubble.' : 'Nobody has said anything yet. Select some words, and choose the speech bubble.')]), el,
      done.length ? h('button.talk-more', { 'aria-expanded': String(showDone), onclick: () => { showDone = !showDone; list(); } }, icon('chev'), `${done.length} done`) : '', ...(showDone ? done.map(row) : []));
  }
  function hide() { listed = false; o.side.hidden = true; o.side.classList.remove('talk-list'); o.side.replaceChildren(); }

  // -- whoever only reads has no buttons at the words, and gets one

  const picked = () => {
    const s = getSelection(), v = o.view();
    if (v.isDestroyed || v.editable || card || !s.rangeCount || s.isCollapsed || !v.dom.contains(s.getRangeAt(0).commonAncestorContainer) || !s.toString().trim()) { pill?.remove(); pill = null; return; }
    const r = s.getRangeAt(0), rects = r.getClientRects(), last = rects[rects.length - 1];
    if (!last) return;
    chosen = [v.posAtDOM(r.startContainer, r.startOffset), v.posAtDOM(r.endContainer, r.endOffset)]; // a finger on the button may take the selection away first
    pill ??= h('button.btn.primary.small.say-it', { onmousedown: (e) => e.preventDefault(), onclick: () => { getSelection().removeAllRanges(); pill?.remove(); pill = null; begin(...chosen); } }, icon('talk'), 'Comment');
    if (!pill.isConnected) document.body.append(pill);
    pill.style.left = `${Math.max(8, Math.min(last.right - pill.offsetWidth / 2, innerWidth - pill.offsetWidth - 8)) + scrollX}px`;
    pill.style.top = `${last.bottom + (touch ? 26 : 8) + scrollY}px`; // below the handles of a phone
  };
  let soon = 0;
  const select = () => { clearTimeout(soon); soon = setTimeout(picked, 200); };
  if (o.guest) document.addEventListener('selectionchange', select);

  return { load, place, settle, look, press, shut, toggle: () => (listed ? hide() : (list(), load().catch(oops))), hide, list, listed: () => listed, end() { shut(); clearTimeout(soon); pill?.remove(); document.removeEventListener('selectionchange', select); } };
}

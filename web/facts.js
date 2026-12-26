// What stands under the title of a page: its tags and properties. They are in the head of the file (props.js).
//
// facts(options) gives { el, draw(), add(at) }. options:
//   head() change(f)   the head of the page, and how to give it another one: f(head) is the new one
//   known()            what other pages have: { tags: [[name, pages]], props: [{ name, kind, values: [[value, pages]] }] }
import { props, setProp, renameProp, propName, cleanTags, isTags, kindOf } from './props.js';
import { h, icon, menu, popup, ask, many, toast, touch, act } from './lib.js';
import { to } from './app.js';

export const KINDS = { text: ['Text', 'text'], number: ['Number', 'hash'], date: ['Date', 'calendar'], check: ['Checkbox', 'check'], list: ['List', 'list2'], link: ['Link', 'link'] };
const same = (a, b) => a.toLowerCase() === b.toLowerCase(), MOST = 7;
/** How a value is shown where it can't be changed. */
export const shown = (v, kind) => (Array.isArray(v) ? v.join(', ') : kind === 'date' ? new Date(`${v}T12:00`).toLocaleDateString([], { dateStyle: 'medium' }) : kind === 'check' ? (/^true$/i.test(v) ? 'Yes' : 'No') : v);
export const tag = (t, ...more) => h('span.tg', h('a', { href: to('docs', { tag: encodeURIComponent(t) }), title: `Pages with ${t}` }, t), ...more);

/** Suggestions under a field. list(what is written) gives [{ text, pic, note }]; pick(one of them). */
function choices(input, list, pick) {
  const el = h('div.menu.picks', { popover: 'manual', role: 'listbox' });
  let items = [], at = -1;
  const put = () => { const r = input.getBoundingClientRect(), v = visualViewport?.height || innerHeight, below = r.bottom + 6 + el.offsetHeight < v - 8 || r.top < el.offsetHeight + 14; el.style.left = `${Math.max(8, Math.min(r.left - 8, innerWidth - el.offsetWidth - 8))}px`; el.style.top = `${below ? r.bottom + 6 : r.top - el.offsetHeight - 6}px`; };
  const close = () => { removeEventListener('scroll', put, true); if (el.isConnected) { el.hidePopover(); el.remove(); } at = -1; };
  const choose = (x) => { close(); pick(x); };
  const draw = () => {
    items = document.activeElement === input ? list(input.value.trim()) : [];
    if (!items.length) { close(); return; }
    at = Math.min(at, items.length - 1);
    el.replaceChildren(...items.map((x, i) => h('button', { type: 'button', role: 'option', tabindex: '-1', class: i === at ? 'on' : '', 'aria-selected': String(i === at), onmousedown: (e) => e.preventDefault(), onclick: () => choose(x) }, x.pic && icon(x.pic), h('span', x.text), x.note && h('small', x.note))));
    if (!el.isConnected) { document.body.append(el); el.showPopover(); addEventListener('scroll', put, true); }
    put();
  };
  input.addEventListener('focus', draw);
  input.addEventListener('input', () => { at = -1; draw(); });
  input.addEventListener('blur', () => setTimeout(close, 120));
  input.addEventListener('keydown', (e) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (step && items.length && el.isConnected) { e.preventDefault(); at = (at + step + items.length + (at < 0 && step < 0 ? 1 : 0)) % items.length; draw(); el.children[at]?.scrollIntoView({ block: 'nearest' }); } else if (e.key === 'Enter' && at >= 0 && el.isConnected) { e.preventDefault(); e.stopImmediatePropagation(); choose(items[at]); } else if (e.key === 'Escape' && el.isConnected) { e.preventDefault(); e.stopImmediatePropagation(); close(); }
  });
  return { close, draw };
}

export function facts(o) {
  const el = h('div.traits'), hints = new Map(); // of the ones that are empty: what kind somebody has chosen
  let undoing = null, all = false, drawing = false, writing = ''; // the list somebody is adding to
  const known = (name) => o.known().props.find((x) => same(x.name, name));
  const kind = (p) => (p.values.join('') || p.list ? kindOf(p) : hints.get(p.key) || known(p.key)?.kind || 'text');
  const set = (key, values, list) => { o.change((head) => setProp(head, key, values, list)); };
  const again = (key, values, list) => { set(key, values, list); draw(); };
  /** Takes something away, and can put it back. */
  const without = (what, f) => { const was = o.head(); o.change(f); draw(); toast(what, { undo: () => { o.change(() => was); draw(); } }); undoing = document.querySelector('.toast'); };

  /** The words of a list, with a place for more. */
  function words(p) {
    const tags = isTags(p.key), offers = () => (tags ? o.known().tags : known(p.key)?.values || []), clean = (list) => (tags ? cleanTags(list) : list.map((x) => x.trim()).filter(Boolean));
    const chip = (v) => { const x = h('button', { type: 'button', 'aria-label': `Remove ${v}`, onclick: () => without(tags ? `The tag “${v}” is gone` : `“${v}” is gone`, (head) => setProp(head, p.key, p.values.filter((y) => y !== v), true)) }, icon('x')); return tags ? tag(v, x) : h('span.tg.plain', h('span', v), x); };
    const more = (list) => { writing = p.key; again(p.key, clean([...p.values, ...list]), true); };
    const add = () => {
      const input = h('input', { 'aria-label': tags ? 'Tag' : p.key, placeholder: tags ? 'Tag' : 'Add', autocomplete: 'off', autocapitalize: 'off', spellcheck: 'false', maxlength: '80', enterkeyhint: 'done' });
      const { close } = choices(input, (q) => offers().filter(([v]) => !p.values.some((x) => same(x, v)) && v.toLowerCase().includes(q.toLowerCase().replace(/^#/, ''))).slice(0, touch ? 5 : 8).map(([v, n]) => ({ text: v, note: String(n) })), (x) => more([x.text]));
      const done = () => { const v = input.value; input.value = ''; if (v.trim()) more(v.split(',')); };
      input.addEventListener('keydown', (e) => {
        if (e.key === 'Enter' || e.key === ',') { e.preventDefault(); if (input.value.trim()) done(); else { writing = ''; input.blur(); } } else if (e.key === 'Escape') { input.value = ''; writing = ''; input.blur(); } else if (e.key === 'Backspace' && !input.value && p.values.length) { e.preventDefault(); writing = p.key; again(p.key, p.values.slice(0, -1), true); }
      });
      input.addEventListener('blur', () => { if (drawing) return; writing = ''; close(); const v = input.value; if (v.trim()) again(p.key, clean([...p.values, ...v.split(',')]), true); else setTimeout(() => { if (!writing) draw(); }); });
      return input;
    };
    const input = writing === p.key && add();
    return h('span.tgs', p.values.map(chip), input || h('button.tg-more', { type: 'button', 'aria-label': tags ? 'Add a tag' : `Add to ${p.key}`, onclick: () => { writing = p.key; draw(); } }, icon('plus'), tags && 'Tag'));
  }
  /** Where a value is changed. */
  function field(p) {
    const k = kind(p), v = p.values[0] ?? '', put = (x) => { if (x !== v) again(p.key, [x], false); };
    if (p.fixed) return h('button.fact-fixed', { type: 'button', title: 'Change it in the Markdown', onclick: () => toast('There is more in it than a word or a list. Change it in the Markdown of the page.') }, v);
    if (k === 'list') return words(p);
    if (k === 'check') { const i = h('input.sw', { type: 'checkbox', 'aria-label': p.key, checked: /^true$/i.test(v), onchange: () => put(String(i.checked)) }); return i; }
    if (k === 'date') { const i = h('input', { type: 'date', 'aria-label': p.key, class: v ? '' : 'none', value: v, onchange: () => { hints.set(p.key, 'date'); put(i.value); } }); return i; }
    const i = h('textarea', { rows: 1, 'aria-label': p.key, placeholder: 'Empty', maxlength: '2000', spellcheck: 'false', autocapitalize: k === 'text' ? 'sentences' : 'off', inputmode: { number: 'decimal', link: 'url' }[k] || 'text', enterkeyhint: 'done', oninput: () => tall(i) });
    i.value = v;
    const tall = (x) => { x.style.height = 'auto'; x.style.height = `${x.scrollHeight}px`; };
    if (k === 'text') choices(i, (q) => (known(p.key)?.values || []).filter(([x]) => x !== v && (q === v || x.toLowerCase().includes(q.toLowerCase()))).slice(0, touch ? 5 : 8).map(([x, n]) => ({ text: x, note: String(n) })), (x) => { i.value = x.text; i.blur(); });
    i.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); i.blur(); } else if (e.key === 'Escape') { i.value = v; i.blur(); } });
    i.addEventListener('blur', () => { if (!drawing) put(i.value.replace(/\s+/g, ' ').trim()); });
    setTimeout(() => tall(i));
    return k === 'link' && v ? [i, h('a.icon-btn', { href: v, target: '_blank', rel: 'noopener noreferrer', 'aria-label': `Open ${v}` }, icon('out'))] : i;
  }
  function options(at, p) {
    const k = kind(p), v = p.values, one = v.join(', ');
    const turn = { text: () => [one], link: () => [one], number: () => [/^-?\d+(\.\d+)?$/.test(one) ? one : ''], date: () => [kindOf({ values: [one] }) === 'date' ? one : ''], check: () => [String(/^(true|yes|x|1)$/i.test(one))], list: () => (p.list ? v : one.split(',').map((x) => x.trim()).filter(Boolean)) };
    const change = (to1) => { const lost = one && !turn[to1]().join(''), go = (head) => setProp(setProp(head, p.key, [''], false), p.key, turn[to1](), to1 === 'list'); hints.set(p.key, to1); if (lost) without(`“${one}” doesn’t fit there, so it is gone`, go); else { o.change(go); draw(); } };
    menu(at, [
      !p.fixed && ['edit', 'Rename', async () => { const n = propName(await ask('Rename the property', { label: 'Name', value: p.key }) || ''); if (!n || n === p.key) return; if (isTags(n) || n === 'icon' || props(o.head()).some((x) => x.key === n)) throw new Error('There is one with that name already.'); hints.set(n, k); o.change((head) => renameProp(head, p.key, n)); draw(); }],
      !p.fixed && ['out', 'What kind it is', () => menu(at, Object.entries(KINDS).map(([x, [text, pic]]) => [x === k ? 'check' : pic, text, () => { if (x !== k) change(x); }]))],
      ['search', 'Pages that have it', () => { location.hash = to('docs', { is: `${encodeURIComponent(p.key)}:~any` }); }], !p.fixed && null,
      !p.fixed && ['trash', 'Remove', () => without(`“${p.key}” is gone`, (head) => setProp(head, p.key, null)), true],
    ].filter((x) => x !== false));
  }
  /** A new property: one that other pages have, or one of its own. */
  function add(at) {
    const input = h('input', { placeholder: 'Name', 'aria-label': 'Name of the property', autocomplete: 'off', spellcheck: 'false', maxlength: '60', enterkeyhint: 'done' }), list = h('div.picks-in'), box = h('div.menu.picks.new-fact', { popover: 'auto' }, input, list), have = props(o.head());
    let first = null;
    const take = (name, k) => { box.hidePopover(); hints.set(name, k); set(name, k === 'list' ? [] : [k === 'check' ? 'false' : ''], k === 'list'); if (k === 'list') writing = name; all = true; draw(); if (k !== 'list') setTimeout(() => el.querySelector(`[data-key="${CSS.escape(name)}"] :is(input, textarea)`)?.focus()); };
    const draw1 = () => {
      const q = propName(input.value), others = o.known().props.filter((x) => !have.some((p) => same(p.key, x.name)) && x.name.toLowerCase().includes(q.toLowerCase())).slice(0, q ? 5 : 9), taken = have.some((p) => same(p.key, q)) || isTags(q) || same(q, 'icon'), fresh = q && !taken && !others.some((x) => same(x.name, q));
      const rows = [...others.map((x) => [KINDS[x.kind][1], x.name, many(x.pages, 'page'), () => take(x.name, x.kind)]), ...(fresh ? Object.entries(KINDS).map(([k, [text, pic]]) => [pic, q, text, () => take(q, k)]) : [])];
      first = rows[0]?.[3];
      list.replaceChildren(...rows.map(([pic, text, note, f]) => h('button', { type: 'button', onclick: f }, icon(pic), h('span', text), h('small', note))), ...(rows.length ? [] : [h('p', taken && q ? 'The page has that already.' : 'Such as Status, Due or Cost')]));
    };
    input.addEventListener('input', draw1);
    input.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); first?.(); } });
    draw1();
    popup(at, box);
    input.focus();
  }
  function draw() {
    const list = props(o.head()).filter((p) => p.key !== 'icon'), tags = list.find((p) => isTags(p.key)) || { key: 'tags', values: [], list: true }, rest = list.filter((p) => p !== tags), few = all || rest.length <= MOST ? rest : rest.slice(0, MOST - 1);
    el.className = `traits${list.length || writing ? '' : ' none'}`;
    const inside = [h('div.fact-tags', tags.fixed ? '' : words(tags), h('button.tg-more', { type: 'button', onclick: (e) => add(e.currentTarget) }, icon('plus'), 'Property')),
      ...few.map((p) => { const k = kind(p); return h('div.fact', { 'data-key': p.key }, h('button.fact-name', { type: 'button', title: p.key, onclick: (e) => options(e.currentTarget, p) }, icon(p.fixed ? 'code' : KINDS[k][1]), h('span', p.key)), h('div.fact-is', field(p))); }),
      ...(few.length < rest.length ? [h('button.tg-more', { type: 'button', onclick: () => { all = true; draw(); } }, `${rest.length - few.length} more`)] : [])];
    drawing = true; // what is taken out now loses the cursor, and that means nothing
    el.replaceChildren(...inside);
    drawing = false;
    if (writing) el.querySelector('.tgs input')?.focus({ preventScroll: true }); // at once: somebody goes on writing
  }
  /** Somebody else has changed something in there: whoever is writing goes on with their word. */
  function look() {
    const i = document.activeElement, on = el.contains(i) && ['text', 'textarea'].includes(i.type), key = on && !writing && i.closest('.fact')?.dataset.key, { value, selectionStart: a, selectionEnd: b } = i || {};
    draw();
    const x = on && el.querySelector(writing ? '.tgs input' : `[data-key="${CSS.escape(key || '')}"] textarea`);
    if (x) { x.value = value; x.focus({ preventScroll: true }); x.setSelectionRange(a, b); }
  }
  draw();
  return { el, draw, look, add, /** The page is left: what was taken away can't be put back from elsewhere. */ end() { undoing?.remove(); }, tag() { writing = 'tags'; draw(); if (touch) el.scrollIntoView({ block: 'center' }); } };
}
/** The same for somebody who can only look. */
export function plain(o) {
  const el = h('div'), draw = () => {
    const list = props(o.head()).filter((p) => p.key !== 'icon'), tags = list.find((p) => isTags(p.key)), rest = list.filter((p) => p !== tags);
    el.className = list.length ? 'traits' : '';
    el.replaceChildren(...[tags?.values.length > 0 && h('div.fact-tags', h('span.tgs', tags.values.map((v) => tag(v)))), ...rest.map((p) => { const k = kindOf(p); return h('div.fact', h('span.fact-name', icon(p.fixed ? 'code' : KINDS[k][1]), h('span', p.key)), h('div.fact-is', h('span.fact-said', shown(p.list ? p.values : p.values[0] ?? '', k)))); })].filter(Boolean));
  };
  draw();
  return { el, draw, look: draw, end() {}, tag() {} };
}

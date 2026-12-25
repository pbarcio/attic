// A page as a PDF or a Word file, with the pages below it if one likes.
import { h, icon, dialog, toast, act, many, remember } from './lib.js';
import { read, headings, slugger } from './markdown.js';
import { edit, meant } from './editor.js';
import { diagram } from './diagram.js';
import { inApp } from './phone.js';

const LETTER = /-(US|CA|MX|PH|CL|CO|VE|GT|CR|PA|DO)$/i.test(navigator.language), app = globalThis.webkit?.messageHandlers?.paper;
const IPHONE = /iPhone|iPad/.test(navigator.userAgent) || (navigator.maxTouchPoints > 1 && /Mac/.test(navigator.platform));
const SETUP = { kind: 'pdf', paper: LETTER ? 'letter' : 'a4', size: 'M', date: true, contents: false, cut: false, below: false };
const SIZES = [['S', 'Small'], ['M', 'Medium'], ['L', 'Large']];
/** Numbers at the bottom are drawn by the page itself where the browser can do that; elsewhere its own window for printing has them. */
const numbers = () => 'CSSMarginRule' in globalThis || +/Chrome\/(\d+)/.exec(navigator.userAgent)?.[1] >= 131;

/** from: { title, below: how many pages there are below it, load(all) → [{ key, title, icon, text, depth, time }], around(page) → what edit() needs for its pictures, link(page, href, keys) → a full address, "#key#heading" or '' } */
export async function exportPage(from) {
  const o = { ...SETUP, ...JSON.parse(remember('export') || '{}') };
  if (inApp && !app) o.kind = 'word';
  await dialog(`Save “${from.title.length > 40 ? `${from.title.slice(0, 38)}…` : from.title}” as`, (close) => {
    const told = h('p.export-note', { role: 'status' }), choice = (list, key, after) => { const seg = h('div.seg.fit'), draw = () => [...seg.children].forEach((b, i) => { b.classList.toggle('on', list[i][0] === o[key]); b.setAttribute('aria-pressed', String(list[i][0] === o[key])); }); seg.append(...list.map(([v, name, pic]) => h('button', { type: 'button', onclick: () => { o[key] = v; draw(); after?.(); } }, pic && icon(pic), name))); draw(); return seg; };
    const sw = (key, title, more) => { const i = h('input.sw', { type: 'checkbox', checked: o[key], onchange: () => { o[key] = i.checked; } }); return h('label.opt', h('div', h('b', title), h('small', more)), i); };
    const go = h('button.btn.primary', { onclick: act(async () => {
      remember('export', JSON.stringify(o));
      const all = from.below > 0 && o.below;
      told.textContent = all ? `Reading ${many(from.below + 1, 'page')}…` : 'One moment…';
      try {
        const pages = await from.load(all);
        if (o.kind === 'word') { const file = await word(pages, o, from); give(file, `${pages[0].title}.docx`); close(); toast('The Word file is saved'); } else { const paper = await printed(pages, o, from); close(); await show(paper, pages[0].title, o); }
      } catch (e) { told.textContent = ''; throw e; }
    }) }), hint = () => { go.replaceChildren(icon('down'), o.kind === 'word' ? 'Save as Word' : 'Go on'); told.textContent = o.kind === 'word' ? '' : app ? 'You get a PDF to share or to keep.' : IPHONE ? 'In the window that opens, choose Save to Files or a printer. To see it as a PDF first, spread two fingers on the small picture of it.' : `In the window that opens, choose “Save as PDF” as the printer, or print it.${numbers() ? '' : ' For numbers on the pages, turn on “Headers and footers” there.'}`; };
    hint();
    return [
      (!inApp || app) && h('div.export-kind', choice([['pdf', 'PDF or paper', 'print'], ['word', 'Word', 'page']], 'kind', hint)),
      h('div.opt', h('div', h('b', 'Paper')), choice([['letter', 'Letter'], ['a4', 'A4']], 'paper')), h('div.opt', h('div', h('b', 'Size of the text')), choice(SIZES, 'size')),
      sw('date', 'With the date', 'Below the title: when it was last changed'), sw('contents', 'Contents at the beginning', IPHONE ? 'A list of the headings' : 'A list of the headings, to press on'), sw('cut', 'Large headings begin a new page', 'Each chapter has its own'),
      from.below > 0 && sw('below', 'With the pages below it', `${many(from.below, 'page')}, each on a new sheet`), told,
      h('div.modal-actions', h('button.btn.ghost', { onclick: () => close() }, 'Cancel'), go)];
  });
}
const give = (blob, name) => { const url = URL.createObjectURL(blob), a = h('a', { href: url, download: name.replace(/[\\/:*?"<>|]/g, '-') }); document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(url), 60000); };
const date = (o, page) => (o.date && page.time ? new Date(page.time * 1000).toLocaleDateString([], { dateStyle: 'long' }) : '');
/** Where a link of one of the pages leads: "#key#heading" if that is in here as well. */
const target = (pages, from) => (page, href) => { const to = from.link(page, href, pages.map((x) => x.key)), m = /^#([^#]*)#(.*)$/s.exec(to); if (!m?.[2]) return to; const other = pages.find((x) => x.key === m[1]); const x = meant(headings(other.doc), m[2]); return `#${m[1]}#${x?.slug || ''}`; };

// ---- Word

async function word(pages, o, from) {
  const [{ docx }, math] = await Promise.all([import('./docx.js'), import('/vendor/math.js').then((m) => m.default)]);
  const list = pages.map((p) => ({ ...p, doc: read(p.text).doc }));
  return docx(list, { ...o, date: date(o, pages[0]), lang: navigator.language, by: from.by }, {
    async picture(page, src) { const url = from.around(page).picture(src); if (!url) return null; const r = await fetch(url); return r.ok ? r.blob() : null; },
    async diagram(code) { return (await diagram(code, false)).blob; },
    formula(tex, block) { const el = h('span'); math.render(tex, el, { displayMode: block, throwOnError: true }); return el; },
    link: target(list, from),
  });
}

// ---- paper

const until = async (is, most = 20000) => { for (const end = Date.now() + most; !is() && Date.now() < end;) await new Promise((ok) => { setTimeout(ok, 60); }); };
/** All pages as they go to the printer. It is a copy with nothing alive in it, so it can be put in order for paper. */
async function printed(pages, o, from) {
  const root = h('div.print', { class: `${o.size} ${o.cut ? 'cut' : ''}` }), docs = pages.map((p) => ({ ...p, doc: read(p.text).doc })), to = target(docs, from), ids = new Map(), idOf = (key, slug) => { const k = `${key}#${slug}`; if (!ids.has(k)) ids.set(k, `print-${ids.size}`); return ids.get(k); };
  for (const page of docs) {
    const editor = edit({ doc: page.doc, write: false, paper: true, ...from.around(page), follow: () => {} }), { el } = editor;
    el.querySelectorAll('.folding').forEach((x) => x.unfold());
    el.querySelectorAll('img').forEach((x) => { x.loading = 'eager'; });
    await until(() => [...el.querySelectorAll('.formula, .math')].every((x) => x.firstChild) && [...el.querySelectorAll('.has-drawing > .drawn')].every((x) => x.firstChild));
    const copy = el.cloneNode(true);
    await until(() => [...el.querySelectorAll('img')].every((x) => x.complete));
    editor.destroy();
    for (const x of copy.querySelectorAll('.code-bar, .drawn .icon-btn, .fold-sign, .pull')) x.remove();
    for (const x of copy.querySelectorAll('[contenteditable]')) x.removeAttribute('contenteditable');
    const slug = slugger();
    for (const x of copy.querySelectorAll('h1, h2, h3, h4, h5, h6')) if (x.textContent.trim()) x.id = idOf(page.key, slug(x.textContent));
    for (const a of copy.querySelectorAll('a[data-href]')) { const url = to(page, a.dataset.href), m = /^#([^#]*)#(.*)$/s.exec(url); if (m) a.href = `#${idOf(m[1], m[2])}`; else if (url) a.href = url; }
    for (const t of copy.querySelectorAll('table')) { const first = t.querySelector('tr'); if (first && [...first.children].every((c) => c.localName === 'th')) { const head = h('thead'); head.append(first); t.prepend(head); } } // the first row again on every sheet
    for (const b of copy.querySelectorAll('.in-page button')) { const x = [...copy.querySelectorAll('.in-page button')].indexOf(b), hs = headings(page.doc); b.replaceWith(h('a', { href: `#${idOf(page.key, hs[x]?.slug)}`, style: { '--in': b.style.getPropertyValue('--in') } }, b.textContent)); }
    if (o.contents) for (const x of copy.querySelectorAll('.in-page')) x.remove(); // the one at the beginning says it already
    const top = page === docs[0], when = top && date(o, page), low = Math.min(9, ...headings(page.doc).map((x) => x.level)), big = [...copy.querySelectorAll(`h${low}`)];
    const words = [...copy.querySelectorAll('.ProseMirror > *')], start = words.findIndex((x) => x.textContent.trim() && !x.matches('.in-page'));
    for (const x of big) if (words.indexOf(x) !== start) x.classList.add('new-sheet');
    root.append(h('section.print-page', h('h1.print-title', { id: idOf(page.key, '') }, page.icon && `${page.icon} `, page.title), when && h('p.print-date', when), top && o.contents && listed(docs, idOf), copy));
  }
  return root;
}
function listed(docs, idOf) {
  const rows = docs.flatMap((d) => [...(d === docs[0] ? [] : [[d.depth - 1, d.title, idOf(d.key, ''), true]]), ...headings(d.doc).filter((x) => x.level + d.depth <= 3).map((x) => [x.level - 1 + d.depth, x.text, idOf(d.key, x.slug)])]), low = Math.min(...rows.map(([l]) => l));
  return rows.length > 0 && h('nav.print-contents', h('b', 'Contents'), rows.map(([l, text, id, page]) => h('a', { href: `#${id}`, class: page ? 'page' : '', style: { '--in': l - low } }, text)));
}
const quoted = (s) => `"${s.replace(/[\\"\n\r\f<]/g, (c) => `\\${c.charCodeAt(0).toString(16)} `)}"`;
/** Opens the window for printing. In the app, the app makes the PDF. */
async function show(root, title, o) {
  const sheet = new CSSStyleSheet(), was = document.title, all = document.documentElement;
  const small = 'font: 9pt "Plus Jakarta Sans", sans-serif; color: #78819a;';
  sheet.replaceSync(`@page { size: ${o.paper === 'letter' ? 'letter' : 'A4'}; margin: 20mm 19mm 19mm; @bottom-center { content: counter(page) " / " counter(pages); ${small} } @top-left { content: ${quoted(title)}; ${small} } } @page :first { @top-left { content: ""; } }`);
  document.querySelector('.print')?.remove();
  document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet];
  document.body.append(root);
  all.classList.add('printing');
  document.title = title.replace(/[\\/:*?"<>|]/g, '-'); // the name of the file
  await Promise.all([...root.querySelectorAll('img')].map((x) => Promise.race([x.decode().catch(() => {}), new Promise((ok) => { setTimeout(ok, 8000); })])));
  const end = () => { removeEventListener('pointerdown', end, true); removeEventListener('keydown', end, true); root.remove(); all.classList.remove('printing'); document.title = was; document.adoptedStyleSheets = document.adoptedStyleSheets.filter((x) => x !== sheet); };
  // a phone goes on drawing the paper after it says that it is done: so all of this stays until somebody does something here again
  const over = () => { addEventListener('pointerdown', end, true); addEventListener('keydown', end, true); };
  if (app) { app.postMessage({ title: document.title, paper: o.paper }); over(); return; }
  addEventListener('afterprint', over, { once: true });
  print();
}

// Pages are Markdown files. This turns the text of one into what the editor works with, and back.
//
// The promise: what nobody touched is written back letter for letter. Every block remembers the lines it came from, and only
// blocks that were changed are written anew. What isn't understood (HTML, definitions) stays as it is, in a block of its own.
import { Schema, MarkdownIt, tableNodes } from '/vendor/prose.js';

const text = (tag, cls) => ({ toDOM: () => [tag, cls ? { class: cls } : {}, 0] });
// what may be in the attributes: with several people on a page they come over the line, and not everybody has to mean well
const text1 = (v) => { if (typeof v !== 'string' || v.includes('\0')) throw new RangeError('no text'); }, yes = 'boolean', number = (from = -1e9, to = 1e9) => (v) => { if (!Number.isInteger(v) || v < from || v > to) throw new RangeError('no such number'); }, or = (f) => (v) => { if (v !== null) f(v); };
const wide = or((v) => { if (!Number.isFinite(v)) throw new RangeError('no such width'); });
const align = { align: { default: null, validate: 'string|null', getFromDOM: (d) => d.style.textAlign || null, setDOMAttr: (v, a) => { if (v) a['data-align'] = v; } } };
/** What is in a cell elsewhere can be several paragraphs; here it is one, with line breaks. (The element is a copy, nobody sees it.) */
function flat(cell) {
  const BLOCK = 'p, div, li, h1, h2, h3, h4, h5, h6, ul, ol', make = (t) => cell.ownerDocument.createElement(t);
  for (const el of [...cell.querySelectorAll(BLOCK)].reverse()) { if (el.parentNode) { if (el.nextSibling && el.textContent.trim()) el.after(make('br')); el.replaceWith(...el.childNodes); } }
  while (cell.lastChild && (cell.lastChild.nodeName === 'BR' || (cell.lastChild.nodeType === 3 && !cell.lastChild.data.trim()))) cell.lastChild.remove();
  return cell;
}
const tableSpecs = tableNodes({ tableGroup: 'block', cellContent: 'paragraph', cellAttributes: align });
for (const k of ['table_cell', 'table_header']) for (const r of tableSpecs[k].parseDOM) r.contentElement = flat;
const MARKS = { strong: ['**', 'strong', 'b'], em: ['*', 'em', 'i'], strike: ['~~', 's', 'del'], mark: ['==', 'mark', ''], u: ['', 'u', ''], sub: ['', 'sub', ''], sup: ['', 'sup', ''], kbd: ['', 'kbd', ''] };
const KINDS = { note: 'note', info: 'note', important: 'note', abstract: 'note', summary: 'note', tip: 'tip', hint: 'tip', idea: 'tip', success: 'success', check: 'success', done: 'success', warning: 'warning', caution: 'warning', attention: 'warning', danger: 'warning', error: 'warning' };
export const KIND = (k) => KINDS[k.toLowerCase()] || 'note';

const SIDE = /^(left|center|right)$/;
export const schema = new Schema({
  nodes: {
    doc: { content: 'block+' },
    paragraph: { content: 'inline*', group: 'block', parseDOM: [{ tag: 'p' }], ...text('p') },
    heading: { attrs: { level: { default: 1, validate: number(1, 6) } }, content: 'inline*', group: 'block', defining: true, parseDOM: [1, 2, 3, 4, 5, 6].map((level) => ({ tag: `h${level}`, attrs: { level } })), toDOM: (n) => [`h${n.attrs.level}`, 0] },
    quote: { content: 'block+', group: 'block', defining: true, parseDOM: [{ tag: 'blockquote' }], ...text('blockquote') },
    callout: { attrs: { kind: { default: 'NOTE', validate: text1 }, same: { default: false, validate: yes } }, content: 'block+', group: 'block', defining: true,
      parseDOM: [{ tag: 'div[data-callout]', getAttrs: (d) => ({ kind: d.dataset.callout }) }], toDOM: (n) => ['div', { class: `callout ${KIND(n.attrs.kind)}`, 'data-callout': n.attrs.kind }, 0] },
    pre: { attrs: { lang: { default: '', validate: text1 } }, content: 'text*', marks: '', group: 'block', code: true, defining: true, parseDOM: [{ tag: 'pre', preserveWhitespace: 'full', getAttrs: (d) => ({ lang: d.dataset.lang || /language-(\S+)/.exec(d.querySelector('code')?.className || '')?.[1] || '' }) }], toDOM: (n) => ['pre', { 'data-lang': n.attrs.lang }, ['code', 0]] },
    math: { content: 'text*', marks: '', group: 'block', code: true, defining: true, parseDOM: [{ tag: 'div[data-math]', preserveWhitespace: 'full' }], toDOM: () => ['div', { 'data-math': '' }, 0] },
    raw: { content: 'text*', marks: '', group: 'block', code: true, defining: true, parseDOM: [{ tag: 'div[data-raw]', preserveWhitespace: 'full' }], toDOM: () => ['div', { 'data-raw': '', class: 'raw' }, 0] },
    rule: { group: 'block', parseDOM: [{ tag: 'hr' }], toDOM: () => ['hr'] },
    fold: { attrs: { open: { default: false, validate: yes } }, content: 'summary block+', group: 'block', defining: true, parseDOM: [{ tag: 'div[data-fold]', getAttrs: (d) => ({ open: d.dataset.fold === 'open' }) }], toDOM: (n) => ['div', { class: 'folding', 'data-fold': n.attrs.open ? 'open' : '' }, ['div', 0]] },
    summary: { content: 'text*', marks: '', defining: true, parseDOM: [{ tag: 'div[data-summary]' }, { tag: 'summary' }], toDOM: () => ['div', { 'data-summary': '', class: 'summary' }, 0] },
    footnote: { attrs: { id: { validate: text1 } }, content: 'block+', group: 'block', defining: true, parseDOM: [{ tag: 'div[data-footnote]', getAttrs: (d) => ({ id: d.dataset.footnote }) }], toDOM: (n) => ['div', { class: 'footnote', 'data-footnote': n.attrs.id }, 0] },
    toc: { attrs: { src: { default: '[TOC]', validate: text1 } }, group: 'block', atom: true, selectable: true, parseDOM: [{ tag: 'div[data-toc]', getAttrs: (d) => ({ src: d.dataset.toc }) }], toDOM: (n) => ['div', { 'data-toc': n.attrs.src }] },
    bullets: { attrs: { tight: { default: true, validate: yes } }, content: 'item+', group: 'block', parseDOM: [{ tag: 'ul' }], ...text('ul') },
    numbers: { attrs: { start: { default: 1, validate: number() }, tight: { default: true, validate: yes } }, content: 'item+', group: 'block', parseDOM: [{ tag: 'ol', getAttrs: (d) => ({ start: d.start || 1 }) }], toDOM: (n) => ['ol', n.attrs.start === 1 ? {} : { start: n.attrs.start }, 0] },
    item: { attrs: { done: { default: null, validate: 'boolean|null' } }, content: 'block+', defining: true, parseDOM: [{ tag: 'li', getAttrs: (d) => { const b = d.querySelector(':scope > input[type=checkbox], :scope > p > input[type=checkbox], :scope > label input[type=checkbox]'); return { done: b ? b.checked : d.dataset.done ? d.dataset.done === 'yes' : null }; } }], toDOM: (n) => ['li', n.attrs.done === null ? {} : { 'data-done': n.attrs.done ? 'yes' : 'no' }, 0] },
    ...tableSpecs,
    text: { group: 'inline' },
    image: { inline: true, group: 'inline', draggable: true, attrs: { src: { validate: text1 }, alt: { default: '', validate: text1 }, title: { default: '', validate: text1 }, width: { default: null, validate: wide }, height: { default: null, validate: wide }, side: { default: '', validate: (v) => { if (v !== '' && !(typeof v === 'string' && SIDE.test(v))) throw new RangeError('no such side'); } } },
      parseDOM: [{ tag: 'img', getAttrs: (d) => ({ src: d.dataset.src || d.getAttribute('src') || '', alt: d.alt || '', title: d.title || '', width: +d.dataset.width || null, height: null, side: SIDE.test(d.dataset.side) ? d.dataset.side : '' }) }], toDOM: (n) => ['img', { 'data-src': n.attrs.src, alt: n.attrs.alt, title: n.attrs.title || null, 'data-width': n.attrs.width, 'data-side': n.attrs.side || null }] },
    formula: { inline: true, group: 'inline', atom: true, attrs: { tex: { default: '', validate: text1 } }, parseDOM: [{ tag: 'span[data-tex]', getAttrs: (d) => ({ tex: d.dataset.tex }) }], toDOM: (n) => ['span', { 'data-tex': n.attrs.tex }] },
    note: { inline: true, group: 'inline', atom: true, attrs: { id: { validate: text1 } }, parseDOM: [{ tag: 'sup[data-note]', getAttrs: (d) => ({ id: d.dataset.note }), priority: 60 }], toDOM: (n) => ['sup', { class: 'fn', 'data-note': n.attrs.id }] },
    html: { inline: true, group: 'inline', atom: true, attrs: { src: { validate: text1 } }, parseDOM: [{ tag: 'span[data-html]', getAttrs: (d) => ({ src: d.dataset.html }) }], toDOM: (n) => ['span', { 'data-html': n.attrs.src, class: 'raw' }, n.attrs.src] },
    br: { inline: true, group: 'inline', selectable: false, linebreakReplacement: true, parseDOM: [{ tag: 'br' }], toDOM: () => ['br'] },
  },
  marks: {
    link: { attrs: { href: { validate: text1 }, title: { default: '', validate: text1 } }, inclusive: false, parseDOM: [{ tag: 'a[href]', getAttrs: (d) => ({ href: d.dataset.href || d.getAttribute('href'), title: d.title || '' }) }], toDOM: (m) => ['a', { 'data-href': m.attrs.href, href: /^(https?:|mailto:|tel:)/i.test(m.attrs.href) ? m.attrs.href : '#', title: m.attrs.title || null, rel: 'noopener noreferrer', target: '_blank' }, 0] },
    strong: { parseDOM: [{ tag: 'strong' }, { tag: 'b', getAttrs: (d) => d.style.fontWeight !== 'normal' && null }, { style: 'font-weight', getAttrs: (v) => /^(bold(er)?|[6-9]\d\d)$/.test(v) && null }], ...text('strong') },
    em: { parseDOM: [{ tag: 'em' }, { tag: 'i' }, { style: 'font-style=italic' }], ...text('em') },
    strike: { parseDOM: [{ tag: 's' }, { tag: 'del' }, { tag: 'strike' }, { style: 'text-decoration=line-through' }], ...text('s') },
    mark: { parseDOM: [{ tag: 'mark' }], ...text('mark') },
    u: { parseDOM: [{ tag: 'u' }], ...text('u') }, sub: { excludes: 'sup', parseDOM: [{ tag: 'sub' }], ...text('sub') }, sup: { excludes: 'sub', parseDOM: [{ tag: 'sup' }], ...text('sup') }, kbd: { parseDOM: [{ tag: 'kbd' }], ...text('kbd') },
    code: { code: true, parseDOM: [{ tag: 'code' }], toDOM: () => ['code', { spellcheck: 'false' }, 0] },
  },
});
const N = schema.nodes, M = schema.marks;

// ---- reading

const md = new MarkdownIt({ html: true, linkify: true });
md.linkify.set({ fuzzyLink: false, fuzzyEmail: false, fuzzyIP: false });
md.normalizeLink = md.normalizeLinkText = (u) => u; // as it stands in the file
md.validateLink = (u) => !/^\s*(javascript|vbscript|data:(?!image\/(png|jpeg|gif|webp);)|file:)/i.test(u);

/** ==marked== */
md.inline.ruler.before('emphasis', 'mark', (s, silent) => {
  if (!s.src.startsWith('==', s.pos) || s.src[s.pos + 2] === '=' || /\s/.test(s.src[s.pos + 2] || ' ') || s.src[s.pos - 1] === '=') return false;
  const end = s.src.indexOf('==', s.pos + 3);
  if (end < 0 || end + 2 > s.posMax || s.src[end + 2] === '=' || /[\s=]/.test(s.src[end - 1])) return false;
  if (!silent) {
    const max = s.posMax;
    s.pos += 2; s.posMax = end;
    s.push('mark_open', 'mark', 1); s.md.inline.tokenize(s); s.push('mark_close', 'mark', -1);
    s.pos = end; s.posMax = max;
  }
  s.pos += 2;
  if (silent) s.pos = end + 2;
  return true;
});
/** $a^2$, and $$a^2$$ inside a line. "$5 and $10" is money: a formula begins and ends without a space, and no digit follows. */
md.inline.ruler.after('escape', 'formula', (s, silent) => {
  if (s.src[s.pos] !== '$') return false;
  const m = /^\$\$([^\n$]+)\$\$|^\$((?:[^\s$\\]|\\.)(?:(?:[^$\\\n]|\\.)*(?:[^\s$\\]|\\.))?)\$(?!\d)/.exec(s.src.slice(s.pos, s.posMax));
  if (!m) return false;
  if (!silent) s.push('formula', '', 0).content = (m[1] ?? m[2]).trim();
  s.pos += m[0].length;
  return true;
});
const line = (s, n) => s.src.slice(s.bMarks[n] + s.tShift[n], s.eMarks[n]);
/** $$ … $$ on lines of their own */
md.block.ruler.before('fence', 'math', (s, from, to, silent) => {
  const first = line(s, from).trim();
  if (!first.startsWith('$$') || s.sCount[from] - s.blkIndent >= 4) return false;
  const one = /^\$\$(.+)\$\$$/.exec(first);
  let end = from, body = one?.[1].trim();
  if (!one) {
    if (first.slice(2).includes('$$')) return false;
    for (end = from + 1; end < to && !line(s, end).trimEnd().endsWith('$$'); end++) if (s.sCount[end] < s.blkIndent) return false;
    if (end >= to) return false;
    body = [first.slice(2), ...Array.from({ length: end - from - 1 }, (_, i) => s.src.slice(Math.min(s.bMarks[from + 1 + i] + s.blkIndent, s.eMarks[from + 1 + i]), s.eMarks[from + 1 + i])), line(s, end).trimEnd().slice(0, -2)].join('\n').replace(/^\n|\n$/g, '');
  }
  if (silent) return true;
  Object.assign(s.push('math', '', 0), { content: body, map: [from, end + 1], block: true });
  s.line = end + 1;
  return true;
}, { alt: ['paragraph', 'blockquote', 'list'] });
/** :::info … ::: as Outline and others write callouts */
md.block.ruler.before('fence', 'callout', (s, from, to, silent) => {
  const m = /^:::\s*([a-z]+)\s*$/i.exec(line(s, from));
  if (!m) return false;
  let end = from + 1, depth = 1;
  for (; end < to; end++) { const l = line(s, end).trim(); if (/^:::\s*[a-z]+$/i.test(l)) depth++; else if (l === ':::' && !--depth) break; }
  if (end >= to) return false;
  if (silent) return true;
  const max = s.lineMax, parent = s.parentType;
  Object.assign(s.push('callout_open', '', 1), { info: m[1].toUpperCase(), map: [from, end + 1], block: true });
  s.lineMax = end; s.parentType = 'callout';
  s.md.block.tokenize(s, from + 1, end);
  s.push('callout_close', '', -1);
  s.lineMax = max; s.parentType = parent; s.line = end + 1;
  return true;
}, { alt: ['paragraph', 'blockquote', 'list'] });

/** <details> with a <summary>: a part that can be folded away. Only when the lines are as GitHub needs them, and the summary has no HTML in it. */
const unhtml = (s) => (/<|&(?!(?:amp|lt|gt|quot|#39);)/.test(s) ? null : s.replace(/&(amp|lt|gt|quot|#39);/g, (_, x) => ({ amp: '&', lt: '<', gt: '>', quot: '"', '#39': "'" })[x]).trim());
md.block.ruler.before('html_block', 'fold', (s, from, to, silent) => {
  if (s.sCount[from] - s.blkIndent >= 4) return false;
  const m = /^<details(\s+open(?:="[^"]*")?)?\s*>\s*(?:<summary>(.*)<\/summary>\s*)?$/i.exec(line(s, from));
  if (!m) return false;
  let at = from + 1, title = m[2];
  if (title === undefined) { title = at < to ? /^<summary>(.*)<\/summary>\s*$/i.exec(line(s, at))?.[1] : undefined; at++; }
  if (title === undefined || (title = unhtml(title)) === null || at >= to || line(s, at).trim()) return false;
  let end = at, depth = 1, fence1 = '';
  for (; end < to; end++) {
    const l = line(s, end), f = /^(`{3,}|~{3,})/.exec(l)?.[1];
    if (fence1) { if (f?.startsWith(fence1)) fence1 = ''; } else if (f) fence1 = f; else if (/^<details[\s>]/i.test(l)) depth++; else if (/^<\/details>\s*$/i.test(l) && !--depth) break;
  }
  if (end >= to) return false;
  if (silent) return true;
  const max = s.lineMax, parent = s.parentType;
  Object.assign(s.push('fold_open', '', 1), { info: title, meta: { open: !!m[1] }, map: [from, end + 1], block: true });
  s.lineMax = end; s.parentType = 'callout';
  s.md.block.tokenize(s, at, end);
  s.push('fold_close', '', -1);
  s.lineMax = max; s.parentType = parent; s.line = end + 1;
  return true;
}, { alt: ['paragraph', 'blockquote', 'list'] });
/** [^1]: what stands in a footnote. Lines that go on with it are four spaces further in. (After markdown-it-footnote.) */
md.block.ruler.before('reference', 'footnote', (s, from, to, silent) => {
  const start = s.bMarks[from] + s.tShift[from], m = /^\[\^([^\]\s]+)\]:/.exec(s.src.slice(start, s.eMarks[from]));
  if (!m || s.sCount[from] - s.blkIndent >= 4) return false;
  if (silent) return true;
  (s.env.notes ??= new Set()).add(m[1]);
  const open = Object.assign(s.push('footnote_open', '', 1), { info: m[1], block: true }), { [from]: mark } = s.bMarks, { [from]: shift } = s.tShift, { [from]: count } = s.sCount, parent = s.parentType, begin = start + m[0].length, initial = count + m[0].length;
  let pos = begin, offset = initial;
  for (; pos < s.eMarks[from]; pos++) { if (s.src[pos] === '\t') offset += 4 - (offset % 4); else if (s.src[pos] === ' ') offset++; else break; }
  s.tShift[from] = pos - begin; s.sCount[from] = offset - initial; s.bMarks[from] = begin;
  s.blkIndent += 4; s.parentType = 'footnote';
  if (s.sCount[from] < s.blkIndent) s.sCount[from] += s.blkIndent;
  s.md.block.tokenize(s, from, to, true);
  s.blkIndent -= 4; s.parentType = parent;
  s.tShift[from] = shift; s.sCount[from] = count; s.bMarks[from] = mark;
  open.map = [from, s.line];
  s.push('footnote_close', '', -1);
  return true;
}, { alt: ['paragraph', 'reference'] });
/** [^1] is one only if there is such a footnote. env.any: a piece of a page is read, and the footnote may be elsewhere. */
md.inline.ruler.before('link', 'note', (s, silent) => {
  const m = /^\[\^([^\]\s]+)\](?!\()/.exec(s.src.slice(s.pos, s.posMax));
  if (!m || !(s.env.any || s.env.notes?.has(m[1]))) return false;
  if (!silent) s.push('note', '', 0).content = m[1];
  s.pos += m[0].length;
  return true;
});
const TOC = /^(\[toc\]|\[\[_?toc_?\]\])$/i;

const HTML = {}; // <b> and </b> and so on, to the mark they stand for
for (const [name, [, ...tags]] of Object.entries(MARKS)) for (const t of tags) if (t) HTML[t] = name;
const str = (t, marks) => (t ? schema.text(t, marks) : null);

function inline(tokens) {
  const out = [];
  let marks = [];
  const on = (m) => { marks = m.addToSet(marks); }, off = (t) => { marks = marks.filter((m) => m.type !== t); };
  const closes = (i, tag) => tokens.slice(i + 1).some((t) => t.type === 'html_inline' && t.content.toLowerCase() === `</${tag}>`);
  tokens.forEach((t, i) => {
    switch (t.type) {
      case 'text': case 'text_special': out.push(str(out.at(-1)?.type === N.br ? t.content.trimStart() : t.content, marks)); break;
      case 'softbreak': out.push(str(' ', marks)); break;
      case 'hardbreak': out.push(N.br.create()); break;
      case 'code_inline': out.push(str(t.content, M.code.create().addToSet(marks))); break;
      case 'link_open': on(M.link.create({ href: t.attrGet('href') || '', title: t.attrGet('title') || '' })); break;
      case 'link_close': off(M.link); break;
      case 'note': out.push(N.note.create({ id: t.content }, null, marks)); break;
      case 'formula': out.push(N.formula.create({ tex: t.content }, null, marks)); break;
      case 'image': {
        const title = t.attrGet('title') || '', m = /^(.*?)\s*=(\d*)x(\d*)$/.exec(title);
        const [, src, side] = /^(.*?)(?:#(left|center|right))?$/s.exec(t.attrGet('src') || ''); // photo.jpg#right: which side it is on
        out.push(N.image.create({ src, side: side || '', alt: t.content, title: m ? m[1] : title, width: +m?.[2] || null, height: +m?.[3] || null }, null, marks.filter((x) => x.type === M.link)));
        break;
      }
      case 'html_inline': {
        const m = /^<(\/?)([a-z]+)\s*\/?>$/i.exec(t.content), tag = m?.[2].toLowerCase(), mark = m && HTML[tag];
        if (tag === 'br') out.push(N.br.create());
        else if (mark && !m[1] && closes(i, tag)) on(M[mark].create());
        else if (mark && m[1] && marks.some((x) => x.type === M[mark])) off(M[mark]);
        else out.push(N.html.create({ src: t.content }, null, marks));
        break;
      }
      default: {
        const m = /^(strong|em|s|mark)_(open|close)$/.exec(t.type), type = m && M[m[1] === 's' ? 'strike' : m[1]];
        if (!type) out.push(str(t.content, marks)); else if (m[2] === 'open') on(type.create()); else off(type);
      }
    }
  });
  return out.filter(Boolean);
}
const plainText = (s) => (s ? [schema.text(s)] : []);
/** How empty lines are written: \, <br> or a space that isn't one. */
const nothing = (tokens) => tokens.every((t) => /^(hard|soft)break$/.test(t.type) || (/^(text|text_special|html_inline)$/.test(t.type) && /^(\\|\s*|<br\s*\/?>)$/i.test(t.content)));

/** The blocks between two places in the list of tokens. */
function blocks(tokens, from, to) {
  const out = [];
  const close = (i) => { let depth = 0; for (; ; i++) { depth += tokens[i].nesting; if (!depth) return i; } };
  for (let i = from; i < to; i++) {
    const t = tokens[i], end = t.nesting === 1 ? close(i) : i, inside = () => { const b = blocks(tokens, i + 1, end); return b.length ? b : [N.paragraph.create()]; };
    let node;
    switch (t.type) {
      case 'paragraph_open': { const kids = tokens[i + 1].children; node = TOC.test(tokens[i + 1].content) ? N.toc.create({ src: tokens[i + 1].content }) : N.paragraph.create(null, nothing(kids) ? [] : inline(kids)); break; }
      case 'heading_open': node = N.heading.create({ level: +t.tag[1] }, inline(tokens[i + 1].children)); break;
      case 'fence': node = N.pre.create({ lang: t.info.trim() }, plainText(t.content.replace(/\n$/, ''))); break;
      case 'code_block': node = N.pre.create(null, plainText(t.content.replace(/\n$/, ''))); break;
      case 'math': node = N.math.create(null, plainText(t.content)); break;
      case 'html_block': node = /^\s*<br\s*\/?>\s*$/i.test(t.content) ? N.paragraph.create() : N.raw.create(null, plainText(t.content.replace(/\n+$/, ''))); break;
      case 'hr': node = N.rule.create(); break;
      case 'fold_open': node = N.fold.create(t.meta, [N.summary.create(null, plainText(t.info)), ...inside()]); break;
      case 'footnote_open': node = N.footnote.create({ id: t.info }, inside()); break;
      case 'callout_open': node = N.callout.create({ kind: t.info }, inside()); break;
      case 'blockquote_open': {
        const first = tokens[i + 1]?.type === 'paragraph_open' && tokens[i + 2], m = first && /^\[!([a-z]+)\][+-]?[ \t]*(.*)(?:\n|$)/i.exec(first.content);
        if (!m) { node = N.quote.create(null, inside()); break; }
        // the first line says what it is; its text comes after that, or on the same line
        const kids = first.children, cut = kids.findIndex((k) => k.type === 'softbreak' || k.type === 'hardbreak'), top = cut < 0 ? kids : kids.slice(0, cut), rest = cut < 0 ? [] : kids.slice(cut + 1);
        top[0].content = top[0].content.replace(/^\[![a-z]+\][+-]?[ \t]*/i, '');
        const p = (k) => N.paragraph.create(null, nothing(k) ? [] : inline(k)), all = [m[2].trim() && p(top), rest.length && p(rest), ...blocks(tokens, i + 4, end)].filter(Boolean);
        node = N.callout.create({ kind: m[1].toUpperCase(), same: !!m[2].trim() }, all.length ? all : [N.paragraph.create()]);
        break;
      }
      case 'bullet_list_open': case 'ordered_list_open': {
        const items = [];
        let tight = true;
        for (let k = i + 1; k < end; k++) {
          const e = close(k);
          for (let j = k + 1, d = 0; j < e; j++) { if (!d && tokens[j].type === 'paragraph_open' && !tokens[j].hidden) tight = false; d += tokens[j].nesting; }
          const first = tokens[k + 1]?.type === 'paragraph_open' && tokens[k + 2].children, m = first?.[0]?.type === 'text' && /^\[([ xX])\](?:\s+|$)/.exec(first[0].content);
          if (m) first[0].content = first[0].content.slice(m[0].length);
          const b = blocks(tokens, k + 1, e);
          items.push(N.item.create({ done: m ? m[1] !== ' ' : null }, b.length ? b : [N.paragraph.create()]));
          k = e;
        }
        node = t.type[0] === 'b' ? N.bullets.create({ tight }, items) : N.numbers.create({ tight, start: +(t.attrGet('start') ?? 1) }, items);
        break;
      }
      case 'table_open': {
        const rows = [];
        for (let k = i + 1; k < end; k++) {
          if (tokens[k].type === 'tr_open') rows.push([]);
          else if (/^t[hd]_open$/.test(tokens[k].type)) rows.at(-1).push(N[tokens[k].type[1] === 'h' ? 'table_header' : 'table_cell'].create({ align: /text-align:\s*(\w+)/.exec(tokens[k].attrGet('style') || '')?.[1] || null }, N.paragraph.create(null, inline(tokens[k + 1].children))));
        }
        node = N.table.create(null, rows.map((r) => N.table_row.create(null, r)));
        break;
      }
      default: node = N.raw.create(null, plainText(t.content));
    }
    out.push(node);
    i = end;
  }
  return out;
}

const HEAD = /^---[ \t]*\n(?:[\s\S]*?\n)?---[ \t]*(?:\n|$)/;

/** Reads a page. What comes back knows where every block came from; write() needs it. piece1: it is only a part of one. */
export function read(source, piece1 = false) {
  const crlf = /\r\n/.test(source) && !/[^\r]\n/.test(source), src = source.replace(/^\ufeff/, '').replace(/\r\n?/g, '\n'), head = HEAD.exec(src)?.[0] || '', body = src.slice(head.length);
  const tokens = md.parse(body, { any: piece1 }), lines = body.split('\n'), parts = [];
  let at = 0;
  const cut = (a, b) => lines.slice(a, b).join('\n'), fill = (to) => { // lines no block came out of: definitions of links
    let a = at;
    while (a < to && !lines[a].trim()) a++;
    let b = to;
    while (b > a && !lines[b - 1].trim()) b--;
    if (b > a) parts.push({ node: N.raw.create(null, plainText(cut(a, b))), a, b });
  };
  for (let i = 0; i < tokens.length; i++) {
    if (tokens[i].level || tokens[i].nesting < 0 || !tokens[i].map) continue;
    let end = i, depth = 0;
    for (; ; end++) { depth += tokens[end].nesting; if (!depth) break; }
    let [a, b] = tokens[i].map;
    fill(a);
    while (b > a + 1 && !lines[b - 1]?.trim()) b--;
    parts.push({ node: blocks(tokens, i, end + 1)[0], a, b });
    at = b; i = end;
  }
  fill(lines.length);
  const from = new WeakMap(), of = {}; // of: blocks out of the same text know what stood between them
  parts.forEach((p, i) => from.set(p.node, { of, i, src: cut(p.a, p.b), after: i + 1 < parts.length ? `\n${cut(p.b, parts[i + 1].a)}${parts[i + 1].a > p.b ? '\n' : ''}` : (p.b < lines.length ? `\n${cut(p.b)}` : '') }));
  return { doc: N.doc.create(null, parts.length ? parts.map((p) => p.node) : [N.paragraph.create()]), head, from, of, crlf, airy: parts.some((p, i) => i && p.node.type === N.footnote && parts[i - 1].node.type === N.footnote && p.a > parts[i - 1].b), lines: parts.map((p) => p.a + (head.match(/\n/g) || []).length), before: parts.length ? cut(0, parts[0].a) + (parts[0].a ? '\n' : '') : '', count: parts.length };
}

// ---- writing

const ALWAYS = /[\\`*_[\]<>~=$|]/g;
/** Puts a \ in front of what would mean something. hard: in front of everything that could. */
function safe(s, hard, table) {
  if (hard) return s.replace(ALWAYS, (c) => (c === '|' && !table ? c : `\\${c}`));
  s = s.replace(/\\(?=[!-/:-@[-`{-~]|$)/g, '\\\\').replace(/[`*]/g, '\\$&').replace(/(^|[^\p{L}\p{N}])_|_(?![\p{L}\p{N}])/gu, (m) => m.replace('_', '\\_')).replace(/<(?=[a-z/!?])/gi, '\\<').replace(/&(?=#?\w+;)/g, '\\&').replace(/~(?=~)/g, '\\~').replace(/=(?==)/g, '\\=').replace(/\[(?=[^\]]*\]\()/g, '\\[');
  return table ? s.replace(/\|/g, '\\|') : s;
}
/** The beginning of a line, where some letters mean a heading or a list. */
const begin = (s) => s.replace(/^(\s*)(#{1,6}(?=\s|$)|[-+](?=\s|$)|>|:::|(?:-\s*){3,}$|=+\s*$|-+\s*$)/, '$1\\$2').replace(/^(\s*\d{1,9})([.)])(?=\s|$)/, '$1\\$2').replace(/^\[(?=[ xX]\]\s)/, '\\[').replace(/^\|/, '\\|');
const target = (href) => (/[\s<>]/.test(href) || !href ? `<${href.replace(/[<>\n]/g, encodeURIComponent)}>` : balanced(href) ? href : href.replace(/[()]/g, (c) => (c === '(' ? '%28' : '%29')));
const balanced = (s) => { let n = 0; for (const c of s) if (c === '(') n++; else if (c === ')' && --n < 0) return false; return !n; };
const quoted = (t) => (t ? ` "${t.replace(/["\\]/g, '\\$&')}"` : '');
const fence = (s, c, min) => c.repeat(Math.max(min, ...(s.match(new RegExp(`${c}+`, 'g')) || []).map((x) => x.length + 1)));

function line1(node, how, table) {
  // what has marks around it can't begin or end with a space: spaces go outside
  let run = [];
  node.forEach((n) => run.push({ text: n.isText ? n.text : null, node: n, marks: [...n.marks] }));
  for (const name of ['strong', 'em', 'strike', 'mark']) {
    const type = M[name], out = [];
    for (let i = 0; i < run.length; i++) {
      if (!run[i].marks.some((m) => m.type === type)) { out.push(run[i]); continue; }
      let j = i;
      while (j + 1 < run.length && run[j + 1].marks.some((m) => m.type === type)) j++;
      const part = run.slice(i, j + 1), bare = (r, t) => ({ ...r, text: t, marks: r.marks.filter((m) => m.type !== type) }), front = [], back = [];
      while (part.length && (part[0].text !== null ? /^\s/.test(part[0].text) : part[0].node.type === N.br)) { const r = part[0], s = r.text === null ? '' : /^\s+/.exec(r.text)[0]; front.push(bare(r, r.text === null ? null : s)); if (r.text === null || s === r.text) part.shift(); else part[0] = { ...r, text: r.text.slice(s.length) }; }
      while (part.length && (part.at(-1).text !== null ? /\s$/.test(part.at(-1).text) : part.at(-1).node.type === N.br)) { const r = part.at(-1), s = r.text === null ? '' : /\s+$/.exec(r.text)[0]; back.unshift(bare(r, r.text === null ? null : s)); if (r.text === null || s === r.text) part.pop(); else part[part.length - 1] = { ...r, text: r.text.slice(0, -s.length) }; }
      out.push(...front, ...part, ...back);
      i = j;
    }
    run = out;
  }
  const open = [], same = (a, b) => a.eq(b);
  let out = '';
  const tag = (m, end) => {
    if (m.type === M.link) return end ? `](${target(m.attrs.href)}${quoted(m.attrs.title)})` : '[';
    const [sign, html] = MARKS[m.type.name];
    return sign && !how.html ? sign : `<${end ? '/' : ''}${html}>`;
  };
  run.forEach((r, i) => {
    const code = r.marks.some((m) => m.type === M.code), want = r.marks.filter((m) => m.type !== M.code);
    const auto = want.find((m) => m.type === M.link && r.text === m.attrs.href && /^(https?:\/\/|mailto:)[^\s<>]+$/.test(r.text) && ![run[i - 1], run[i + 1]].some((x) => x?.marks.some((y) => same(y, m))));
    if (auto) want.splice(want.indexOf(auto), 1);
    while (open.some((m) => !want.some((w) => same(w, m)))) out += tag(open.pop(), true);
    const length = (m) => { let k = i; while (k + 1 < run.length && run[k + 1].marks.some((x) => same(x, m))) k++; return k; };
    for (const m of want.filter((w) => !open.some((o) => same(o, w))).sort((a, b) => length(b) - length(a) || (b.type === M.link) - (a.type === M.link))) { out += tag(m); open.push(m); }
    const { attrs, type } = r.node;
    if (r.text !== null) {
      if (auto) out += `<${r.text}>`;
      else if (code) { const f = fence(r.text, '`', 1), pad = /^`|`$|^ .* $/.test(r.text) ? ' ' : ''; out += f + pad + (table ? r.text.replace(/\|/g, '\\|') : r.text) + pad + f; } else {
        let s = safe(r.text, how.hard, table);
        if (/\$/.test(s) && !how.hard) s = s.replace(/\$(?=[^\s$][^$]*\$|\$)/g, '\\$');
        if ((!out || out.endsWith('\\\n')) && !table) s = begin(s);
        if (out.endsWith('!') && s[0] === '[') s = `\\${s}`;
        out += s;
      }
    } else if (type === N.br) out += table ? '<br>' : '\\\n';
    else if (type === N.formula) out += `$${attrs.tex}$`;
    else if (type === N.html) out += attrs.src;
    else if (type === N.note) out += `[^${attrs.id}]`;
    else if (type === N.image) out += `![${attrs.alt.replace(/[[\]\\]/g, '\\$&')}](${target(attrs.src + (attrs.side && `#${attrs.side}`))}${quoted([attrs.title, (attrs.width || attrs.height) && `=${attrs.width || ''}x${attrs.height || ''}`].filter(Boolean).join(' '))})`;
  });
  while (open.length) out += tag(open.pop(), true);
  return out.replace(/(\\\n)+$/, '');
}

const indent = (s, by) => s.replace(/\n(?!\n|$)/g, `\n${by}`);
/** What can follow without an empty line in between. */
const close = (n, before) => [N.pre, N.bullets, N.quote, N.callout, N.heading].includes(n.type) || (n.type === N.numbers && (n.attrs.start === 1 || before.type !== N.paragraph));
function many(node, how, tight) {
  const out = [];
  node.forEach((n, _, i) => { const before = i && node.child(i - 1), s = block(n, how, before && before.type === n.type ? out.at(-1).trimStart() : ''); out.push(i ? (tight && close(n, before) ? '\n' : '\n\n') + s : s); });
  return out.join('');
}
const bare = (n) => n.type === N.paragraph && !n.childCount;
/** One block as Markdown. before: the block of the same kind right before it; two lists in a row need different signs, or they become one. */
function block(n, how, before = '') {
  switch (n.type) {
    case N.paragraph: return line1(n, how) || '&nbsp;';
    case N.heading: return `${'#'.repeat(n.attrs.level)} ${line1(n, how).replace(/\\\n/g, ' ').replace(/(\s)(#+)$/, '$1\\$2')}`.trimEnd();
    case N.quote: return many(n, how).replace(/^/gm, '> ').replace(/^> $/gm, '>');
    case N.callout: {
      const same = n.attrs.same && n.firstChild.type === N.paragraph && n.firstChild.childCount > 0, all = same ? n.content.cut(n.firstChild.nodeSize) : n.content;
      return `> [!${n.attrs.kind}]${same ? ` ${line1(n.firstChild, how).replace(/\n/g, '\n> ')}` : ''}${all.size ? `\n${many(n.copy(all), how).replace(/^/gm, '> ').replace(/^> $/gm, '>')}` : ''}`;
    }
    case N.pre: { const f = fence(n.textContent, '`', 3); return `${f}${n.attrs.lang}\n${n.textContent}${n.textContent ? '\n' : ''}${f}`; }
    case N.math: return `$$\n${n.textContent}\n$$`;
    case N.raw: return n.textContent;
    case N.rule: return '---';
    case N.toc: return n.attrs.src;
    case N.fold: return `<details${n.attrs.open ? ' open' : ''}>\n<summary>${n.firstChild.textContent.replace(/[&<>]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[c])}</summary>\n\n${n.childCount === 2 && bare(n.child(1)) ? '' : `${many(n.copy(n.content.cut(n.firstChild.nodeSize)), how)}\n\n`}</details>`;
    case N.footnote: return n.childCount === 1 && bare(n.firstChild) ? `[^${n.attrs.id}]:` : `[^${n.attrs.id}]: ${indent(many(n, how), '    ')}`;
    case N.bullets: case N.numbers: {
      const { tight, start } = n.attrs, out = [], other = n.type === N.bullets ? before.startsWith('-') : /^\d+\./.test(before);
      n.forEach((item, _, i) => {
        const sign = n.type === N.bullets ? (other ? '* ' : '- ') : `${start + i}${other ? ')' : '.'} `, box = item.attrs.done === null ? '' : `[${item.attrs.done ? 'x' : ' '}] `;
        const empty = item.childCount === 1 && item.firstChild.type === N.paragraph && !item.firstChild.childCount;
        out.push(empty ? (sign + box).trimEnd() : sign + box + indent(many(item, how, tight), ' '.repeat(sign.length)));
      });
      return out.join(tight ? '\n' : '\n\n');
    }
    case N.table: {
      const rows = [];
      n.forEach((r) => { const cells = []; r.forEach((c) => { cells.push(line1(c.firstChild, how, true).trim()); for (let k = 1; k < c.attrs.colspan; k++) cells.push(''); }); rows.push(cells); });
      const width = Math.max(...rows.map((r) => r.length)), row = (r) => `| ${Array.from({ length: width }, (_, i) => r[i] ?? '').join(' | ')} |`, aligns = [];
      n.firstChild.forEach((c) => { for (let k = 0; k < c.attrs.colspan; k++) aligns.push({ left: ':--', center: ':-:', right: '--:' }[c.attrs.align] || '---'); });
      return [row(rows[0]), row(Array.from({ length: width }, (_, i) => aligns[i] || '---')), ...rows.slice(1).map(row)].join('\n');
    }
    default: return n.textContent;
  }
}

/** The same, but for how much air a list has. */
export const alike = (a, b) => a === b || (a.type === b.type && a.childCount === b.childCount && a.text === b.text && a.marks.length === b.marks.length && a.marks.every((m, i) => m.eq(b.marks[i])) &&
  Object.keys(a.attrs).every((k) => k === 'tight' || a.attrs[k] === b.attrs[k] || JSON.stringify(a.attrs[k]) === JSON.stringify(b.attrs[k])) && a.children.every((c, i) => alike(c, b.child(i))));
const done = new WeakMap();
/** Writes a block that was changed. It is read again to see whether the same comes out; if not, it is written more carefully. */
function careful(n, before) {
  const key = !before && done.get(n);
  if (key) return key;
  const again = (s) => { try { const d = read(s, true).doc; return d.childCount === 1 ? d.firstChild : null; } catch { return null; } };
  let best = null;
  for (const how of [{}, { hard: true }, { html: true }, { hard: true, html: true }]) {
    const s = block(n, how, before), r = again(s);
    if (r && alike(r, n)) { best = s; break; }
    if (best === null || (r && r.textContent === n.textContent && again(best)?.textContent !== n.textContent)) best = s;
  }
  if (!before) done.set(n, best);
  return best;
}

/** How a list is marked. */
const sign = (s) => /^\s*(?:\d+)?([-*+.)])/.exec(s)?.[1];
/** The page as text again. page: what read() gave, with the head it should have. rows: gets the line each block begins in. */
export function write(doc, page, rows = []) {
  const { from } = page, list = [];
  doc.forEach((n) => list.push(n));
  while (list.length && list.at(-1).type === N.paragraph && !list.at(-1).childCount && !from.has(list.at(-1))) list.pop(); // empty lines at the end are nothing
  const lines = (s) => s.split('\n').length - 1;
  let out = '', last = null, seen = 0, row = 0, s = '';
  list.forEach((n, i) => {
    const was = from.get(n), next = last && was && was.of === last.of && was.i === last.i + 1, before = !next && i && list[i - 1].type === n.type && (n.type === N.bullets || n.type === N.numbers) ? s.trimStart() : ''; // two lists beside each other need different signs, or they are one
    s = was && (!before || sign(was.src) !== sign(before)) ? was.src : careful(n, before);
    if (i) out += next ? last.after : n.type === N.footnote && list[i - 1].type === N.footnote && !page.airy ? '\n' : '\n\n'; else if (was?.i === 0 || page.head) out += page.before; // the empty line below the head stays, whatever comes first
    row += lines(out.slice(seen)); seen = out.length;
    rows.push(row);
    out += s;
    last = was;
  });
  out += last && last.of === page.of && last.i === page.count - 1 ? last.after : out && '\n';
  const head = page.head + (page.head && !page.head.endsWith('\n') && out ? '\n' : ''), above = lines(head);
  rows.forEach((x, i) => { rows[i] = x + above; });
  out = head + out;
  return page.crlf ? out.replace(/\n/g, '\r\n') : out;
}

/** A page that is new, as text. */
export const fresh = (nodes, head = '') => write(N.doc.create(null, nodes), { from: new WeakMap(), head, before: '', count: -1 });
/** A piece of Markdown, for pasting. */
export const piece = (s) => read(s, true).doc.content;
export const toMarkdown = (nodes) => { const out = []; nodes.forEach((n) => out.push(n.isBlock && n.type !== N.item && !n.type.spec.tableRole?.match(/row|cell/) ? careful(n) : n.isInline ? line1(N.paragraph.create(null, n), {}) : n.textContent)); return out.join('\n\n'); };

// ---- the head of a file: a few settings between two lines of ---

export const headValue = (head, key) => new RegExp(`^${key}:[ \\t]*(.*)$`, 'm').exec(head)?.[1].trim().replace(/^(["'])(.*)\1$/, '$2') || '';
export function headSet(head, key, value) {
  const rest = head.replace(new RegExp(`^${key}:.*\\n`, 'm'), ''), empty = /^---[ \t]*\n---[ \t]*\n?$/.test(rest) || !rest;
  if (!value) return empty ? '' : rest;
  return empty ? `---\n${key}: ${value}\n---\n\n` : rest.replace(/^---[ \t]*\n/, `$&${key}: ${value}\n`);
}

/** The headings of a page: [{ level, text, pos, slug }]. The slug is what a link to one is called, as GitHub and others have it: "The plan!" is #the-plan, a second one #the-plan-1. */
export function headings(doc) {
  const out = [], name = slugger();
  doc.descendants((n, pos) => { if (n.type === N.heading && n.textContent.trim()) out.push({ level: n.attrs.level, text: n.textContent, pos, slug: name(n.textContent) }); return n.type === N.fold; });
  return out;
}
export const slugger = () => { const seen = new Map(); return (text) => { const s = text.trim().toLowerCase().replace(/[^\p{L}\p{N}\p{M}\s_-]/gu, '').replace(/\s/g, '-'), n = seen.get(s) ?? -1; seen.set(s, n + 1); return n < 0 ? s : `${s}-${n + 1}`; }; };

// Writes a Word file in the browser: headings, lists, tables, pictures, footnotes and formulas as Word has them itself, so
// they can be changed there. A .docx is a ZIP with a few XML files in it.
import { schema, headings, KIND, slugger } from './markdown.js';
import { notes } from './parts.js';
import { colors } from './code.js';
import { zipped } from './zip.js';

const N = schema.nodes, M = schema.marks;
const X = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]).replace(/[^\t\n\r -퟿-�\u{10000}-\u{10ffff}]/gu, '');
const NS = ['w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"', 'r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"', 'm="http://schemas.openxmlformats.org/officeDocument/2006/math"', 'wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"', 'a="http://schemas.openxmlformats.org/drawingml/2006/main"', 'pic="http://schemas.openxmlformats.org/drawingml/2006/picture"', 'mc="http://schemas.openxmlformats.org/markup-compatibility/2006"', 'w14="http://schemas.microsoft.com/office/word/2010/wordml"'].map((x) => `xmlns:${x}`).join(' ') + ' mc:Ignorable="w14"';
const XML = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\n';
/** Colors of code, and of the boxes. */
const INK = { com: '64748B', str: '15803D', add: '15803D', num: 'B45309', cls: 'B45309', kw: '6D28D9', fn: '4338CA', key: '4338CA', var: 'B91C1C', del: 'B91C1C' }, BOX = { note: ['ECEBFB', '5B5BD6'], tip: ['E3F6F4', '0D9488'], success: ['E5F8EC', '15803D'], warning: ['FEF3E0', 'B45309'] };
const PAPER = { letter: [12240, 15840], a4: [11906, 16838] }, SIZE = { S: 20, M: 22, L: 26 }, MARGIN = 1247; // in twentieths of a point; text in halves of one

/** pages: [{ title, icon, doc, depth }]. options: { paper, size, date, contents, cut }. env.picture(page, src) gives a Blob, env.diagram(code) an SVG, env.formula(tex, block) a <math>, env.link(page, href) an address or "#place" of a page that is in here, too. */
export async function docx(pages, options, env) {
  const [W, H] = PAPER[options.paper] || PAPER.a4, room = W - 2 * MARGIN, size = SIZE[options.size] || SIZE.M;
  const files = [], rels = [], noteRels = [], nums = [], foot = [], places = new Map();
  let id = 0, marksId = 0, numbered = 0, inNote = false;
  const rel = (type, target, outside) => { const list = inNote ? noteRels : rels, old = list.find((x) => x.target === target && x.type === type); if (old) return old.id; const x = { id: `rId${list.length + 20}`, type, target, outside }; list.push(x); return x.id; };
  const place = (page, slug) => { const k = `${page.key}#${slug}`; if (!places.has(k)) places.set(k, `p${places.size + 1}`); return places.get(k); };
  const mark = (name, inside) => { const n = ++marksId; return `<w:bookmarkStart w:id="${n}" w:name="${name}"/>${inside}<w:bookmarkEnd w:id="${n}"/>`; };
  const t = (s) => X(s).split('\n').map((l) => l.split('\t').map((x) => (x ? `<w:t xml:space="preserve">${x}</w:t>` : '')).join('<w:tab/>')).join('<w:br/>');
  const p = (inside, props = '') => `<w:p>${props && `<w:pPr>${props}</w:pPr>`}${inside}</w:p>`;

  // ---- words

  /** What Word wants to know about some letters, in the order it wants it. */
  function look(marks, more = {}) {
    const has = (m) => !!m.isInSet(marks), link = has(M.link), code = has(M.code) || has(M.kbd);
    return [link ? '<w:rStyle w:val="Hyperlink"/>' : code ? '<w:rStyle w:val="CodeInText"/>' : '', link && code ? '<w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:cs="Consolas"/>' : '', has(M.strong) || more.bold ? '<w:b/>' : '', has(M.em) ? '<w:i/>' : '', has(M.strike) || more.done ? '<w:strike/>' : '', more.color ? `<w:color w:val="${more.color}"/>` : '', has(M.mark) ? '<w:highlight w:val="yellow"/>' : '', has(M.u) ? '<w:u w:val="single"/>' : '', has(M.sub) || has(M.sup) ? `<w:vertAlign w:val="${has(M.sub) ? 'subscript' : 'superscript'}"/>` : ''].join('');
  }
  const run = (inside, props = '') => `<w:r>${props && `<w:rPr>${props}</w:rPr>`}${inside}</w:r>`;
  async function words(node, page, more = {}) {
    const out = [];
    let link = null, held = [];
    const end = () => { if (!link) return; const to = env.link(page, link.attrs.href), all = held.join(''); if (to?.startsWith('#')) out.push(`<w:hyperlink w:anchor="${place(...anchor(page, to))}" w:history="1">${all}</w:hyperlink>`); else if (to) out.push(`<w:hyperlink r:id="${rel('hyperlink', to, true)}" w:history="1">${all}</w:hyperlink>`); else out.push(all); link = null; held = []; };
    for (let i = 0; i < node.childCount; i++) {
      const n = node.child(i), m = M.link.isInSet(n.marks), props = look(n.marks, more);
      if (link && !(m && m.eq(link))) end();
      link = m || null;
      const to = link ? held : out;
      if (n.isText) to.push(run(t(n.text), props));
      else if (n.type === N.br) to.push(run('<w:br/>'));
      else if (n.type === N.html) to.push(/^<br/i.test(n.attrs.src) ? run('<w:br/>') : '');
      else if (n.type === N.formula) to.push(await formula(n.attrs.tex, false));
      else if (n.type === N.note) to.push(await footnote(n.attrs.id, page));
      else if (n.type === N.image) to.push(await image(n, page, more.room || room) || run(t(n.attrs.alt)));
    }
    end();
    return out.join('');
  }
  const anchor = (page, to) => { const [, key, slug] = /^#([^#]*)#?(.*)$/s.exec(to), other = key && pages.find((x) => x.key === key); return other ? [other, slug || ''] : [page, slug || key]; };
  async function formula(tex, block) {
    try { const el = await env.formula(tex, block), inside = omml(el); return block ? `<m:oMathPara><m:oMath>${inside}</m:oMath></m:oMathPara>` : `<m:oMath>${inside}</m:oMath>`; } catch { return run(t(tex), '<w:rStyle w:val="CodeInText"/>'); }
  }
  async function footnote(name, page) {
    const it = page.notes.defs.get(name), numbers = page.numbers;
    if (!it || inNote) return run(t(`[^${name}]`));
    if (numbers.has(name)) return run(t(String(numbers.get(name))), '<w:vertAlign w:val="superscript"/>'); // Word knows only one mention of each
    const n = ++numbered;
    numbers.set(name, n);
    inNote = true;
    const blocks1 = [];
    for (let i = 0; i < it.node.childCount; i++) { const k = it.node.child(i); blocks1.push(k.type === N.paragraph ? p(`${i ? '' : `${run('<w:footnoteRef/>', '<w:rStyle w:val="FootnoteReference"/>')}${run('<w:t xml:space="preserve"> </w:t>')}`}${await words(k, page)}`, '<w:pStyle w:val="FootnoteText"/>') : await block(k, page, { style: 'FootnoteText' })); }
    inNote = false;
    foot[n] = blocks1.join('');
    return run(`<w:footnoteReference w:id="${n}"/>`, '<w:rStyle w:val="FootnoteReference"/>');
  }

  // ---- pictures

  /** Draws a picture anew: Word knows neither WebP nor HEIC, and a drawing isn't a picture to all of its versions. */
  async function painted(blob, name, scale = 1) {
    const svg = /svg/.test(blob.type), url = svg ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(await blob.text())}` : URL.createObjectURL(blob), img = new Image();
    try {
      img.src = url;
      await img.decode();
      const w = img.naturalWidth || 600, hi = img.naturalHeight || 400, by = Math.min(scale, 2400 / Math.max(w, hi)), c = document.createElement('canvas'), photo = /\.(jpe?g|heic|heif|avif)$/i.test(name) || /jpeg/.test(blob.type);
      c.width = Math.max(1, Math.round(w * by)); c.height = Math.max(1, Math.round(hi * by));
      const g = c.getContext('2d');
      if (photo) { g.fillStyle = '#fff'; g.fillRect(0, 0, c.width, c.height); }
      g.drawImage(img, 0, 0, c.width, c.height);
      const kind = photo ? 'jpeg' : 'png', b = await new Promise((ok) => { c.toBlob(ok, `image/${kind}`, 0.9); });
      return b && { data: new Uint8Array(await b.arrayBuffer()), kind, w, h: hi };
    } finally { if (!svg) URL.revokeObjectURL(url); }
  }
  function drawing(pic, w, alt) {
    const n = ++id, name = pic.file ??= `image${n}.${pic.kind}`, hi = Math.round(w * pic.h / pic.w), cx = Math.round(w * 635), cy = Math.round(hi * 635);
    if (pic.data) files.push([`word/media/${name}`, pic.data, true]);
    pic.data = null; // the same one again needs no second file
    return run(`<w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="${cx}" cy="${cy}"/><wp:docPr id="${n}" name="Picture ${n}" descr="${X(alt)}"/><wp:cNvGraphicFramePr><a:graphicFrameLocks noChangeAspect="1"/></wp:cNvGraphicFramePr><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="${n}" name="${name}" descr="${X(alt)}"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="${rel('image', `media/${name}`)}"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="${cx}" cy="${cy}"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing>`);
  }
  const seen = new Map();
  async function loaded(n, page) { const k = `${page.key}\n${n.attrs.src}`; if (!seen.has(k)) { const blob = await env.picture(page, n.attrs.src).catch(() => null); seen.set(k, blob ? await painted(blob, n.attrs.src).catch(() => null) : null); } return seen.get(k); }
  const wide = (n, pic, max) => Math.min(max, (n.attrs.width || pic.w) * 15); // a dot of the screen is 15 twentieths of a point
  async function image(n, page, max) { const pic = await loaded(n, page); return pic ? drawing(pic, wide(n, pic, max), n.attrs.alt) : ''; }
  /** One that stands by itself: with the line below it, and with the text beside it if it is on a side. */
  async function figure(n, page, max) {
    const side = n.attrs.side, aside = side === 'left' || side === 'right', pic = await loaded(n, page);
    if (!pic) return p(run(t(n.attrs.alt || n.attrs.title || 'Picture'), '<w:i/>'));
    const w = wide(n, pic, aside ? max * 0.6 : max), jc = side === 'center' || n.attrs.title && !side ? '<w:jc w:val="center"/>' : '', all = p(drawing(pic, w, n.attrs.alt), `${n.attrs.title ? '<w:keepNext/>' : ''}${aside ? '<w:spacing w:after="60"/>' : ''}${jc}`) + (n.attrs.title ? p(run(t(n.attrs.title)), '<w:pStyle w:val="Caption"/><w:jc w:val="center"/>') : '');
    if (!aside) return all;
    return `<w:tbl><w:tblPr><w:tblpPr w:leftFromText="${side === 'right' ? 240 : 0}" w:rightFromText="${side === 'left' ? 240 : 0}" w:bottomFromText="80" w:vertAnchor="text" w:horzAnchor="margin" w:tblpXSpec="${side}" w:tblpY="60"/><w:tblW w:w="${Math.round(w)}" w:type="dxa"/><w:tblLayout w:type="fixed"/><w:tblCellMar><w:left w:w="0" w:type="dxa"/><w:right w:w="0" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid><w:gridCol w:w="${Math.round(w)}"/></w:tblGrid><w:tr><w:tc><w:tcPr><w:tcW w:w="${Math.round(w)}" w:type="dxa"/></w:tcPr>${all}</w:tc></w:tr></w:tbl>`;
  }

  // ---- blocks

  const indent = (c, more = '') => (c.left || more ? `<w:ind w:left="${c.left || 0}"${more}/>` : '');
  /** A paragraph in its surroundings: c = { left, style, room, done }. */
  const para = (inside, c, more = {}) => p(inside, `${c.style || more.style ? `<w:pStyle w:val="${more.style || c.style}"/>` : ''}${more.keep ? '<w:keepNext/>' : ''}${more.cut ? '<w:pageBreakBefore/>' : ''}${more.num || ''}${more.borders || ''}${c.tight ? '<w:spacing w:after="40"/>' : ''}${more.num ? '' : indent(c)}${more.jc ? `<w:jc w:val="${more.jc}"/>` : ''}`);
  async function blocks(node, page, c, from = 0) { const out = []; for (let i = from; i < node.childCount; i++) out.push(await block(node.child(i), page, c)); return out.join(''); }
  const list = (kind, start, level) => { nums.push({ kind, start, level }); return nums.length; };
  /** A box with a color: a table with one cell. */
  const boxed = (inside, c, [fill, line], full) => { const w = (c.room || room) - (c.left || 0); return `<w:tbl><w:tblPr><w:tblW w:w="${w}" w:type="dxa"/>${c.left ? `<w:tblInd w:w="${c.left}" w:type="dxa"/>` : ''}${line ? `<w:tblBorders><w:left w:val="single" w:sz="24" w:space="0" w:color="${line}"/></w:tblBorders>` : ''}<w:tblLayout w:type="fixed"/><w:tblCellMar><w:top w:w="100" w:type="dxa"/><w:left w:w="200" w:type="dxa"/><w:bottom w:w="${full ? 100 : 20}" w:type="dxa"/><w:right w:w="200" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid><w:gridCol w:w="${w}"/></w:tblGrid><w:tr><w:tc><w:tcPr><w:tcW w:w="${w}" w:type="dxa"/><w:shd w:val="clear" w:color="auto" w:fill="${fill}"/></w:tcPr>${inside}</w:tc></w:tr></w:tbl>${p('', '<w:spacing w:after="0" w:line="160" w:lineRule="exact"/>')}`; };
  async function block(n, page, c = {}) {
    switch (n.type) {
      case N.paragraph:
        if (n.childCount === 1 && n.firstChild.type === N.image) return figure(n.firstChild, page, (c.room || room) - (c.left || 0));
        return para(await words(n, page, { done: c.done, room: (c.room || room) - (c.left || 0) }), c);
      case N.heading: {
        const slug = page.slug(n.textContent), level = Math.min(6, n.attrs.level + page.depth), cut = options.cut && n.attrs.level === page.top && page.begun;
        return para(mark(place(page, slug), await words(n, page)), { left: c.left }, { style: `Heading${level}`, cut });
      }
      case N.quote: return blocks(n, page, { ...c, style: 'Quote', left: (c.left || 0) + 284 });
      case N.callout: { const col = BOX[KIND(n.attrs.kind)], w = (c.room || room) - (c.left || 0) - 400; return boxed(ended(await blocks(n, page, { room: w }), n), c, col); }
      case N.pre: {
        if (/^mermaid\b/i.test(n.attrs.lang.trim())) { const svg = await env.diagram(n.textContent).catch(() => null), pic = svg && await painted(svg, 'diagram.svg', 2).catch(() => null); if (pic) return p(drawing(pic, Math.min((c.room || room) - (c.left || 0), pic.w * 15), 'Diagram'), '<w:jc w:val="center"/>'); }
        const text = n.textContent, out = [];
        let at = 0;
        for (const [a, b, k] of colors(text, n.attrs.lang)) { if (a > at) out.push(run(t(text.slice(at, a)))); out.push(run(t(text.slice(a, b)), `<w:color w:val="${INK[k] || '141A29'}"/>`)); at = b; }
        if (at < text.length) out.push(run(t(text.slice(at))));
        return boxed(p(out.join(''), '<w:pStyle w:val="Code"/>'), c, ['F3F5F9'], true);
      }
      case N.math: return p(await formula(n.textContent, true));
      case N.raw: return /^<!--/.test(n.textContent.trim()) || /^\[[^\]]+\]:/.test(n.textContent.trim()) ? '' : p(run(t(n.textContent)), '<w:pStyle w:val="Code"/>');
      case N.rule: return p('', '<w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="CBD5E1"/></w:pBdr><w:spacing w:before="120" w:after="240"/>');
      case N.toc: return options.contents ? '' : contents(page);
      case N.footnote: return ''; // it is where the text mentions it
      case N.fold: return para(run(t(n.firstChild.textContent), '<w:b/>'), c, { keep: true }) + await blocks(n, page, { ...c, left: (c.left || 0) + 284 }, 1);
      case N.bullets: case N.numbers: {
        const level = Math.min(8, c.level ?? 0), base = c.left || 0, no = list(n.type === N.numbers ? 'n' : 'b', n.attrs.start || 1, level), left = base + 397, out = [];
        for (let i = 0; i < n.childCount; i++) {
          const it = n.child(i), box = it.attrs.done !== null, first = it.firstChild, last = i === n.childCount - 1 && (c.level === undefined || c.last), inner = { ...c, left, level: level + 1, tight: n.attrs.tight, last, done: box && it.attrs.done };
          const plain = first.type === N.paragraph && !(first.childCount === 1 && first.firstChild.type === N.image);
          const sign = box ? `<w:ind w:left="${left}" w:hanging="397"/>` : `<w:numPr><w:ilvl w:val="${level}"/><w:numId w:val="${no}"/></w:numPr>`, space = n.attrs.tight && !(last && it.childCount === 1) ? '<w:spacing w:after="40"/>' : '';
          const check = box ? `<w:sdt><w:sdtPr><w14:checkbox><w14:checked w14:val="${it.attrs.done ? 1 : 0}"/><w14:checkedState w14:val="2611" w14:font="Segoe UI Symbol"/><w14:uncheckedState w14:val="2610" w14:font="Segoe UI Symbol"/></w14:checkbox></w:sdtPr><w:sdtContent>${run(`<w:t>${it.attrs.done ? '☑' : '☐'}</w:t>`, '<w:rFonts w:ascii="Segoe UI Symbol" w:eastAsia="Segoe UI Symbol" w:hAnsi="Segoe UI Symbol" w:cs="Segoe UI Symbol"/>')}</w:sdtContent></w:sdt>${run('<w:tab/>')}` : '';
          out.push(p(check + (plain ? await words(first, page, { done: inner.done }) : ''), `<w:pStyle w:val="ListParagraph"/>${box ? `<w:tabs><w:tab w:val="left" w:pos="${left}"/></w:tabs>${space}${sign}` : `${sign}${space}<w:ind w:left="${left}" w:hanging="397"/>`}`));
          out.push(await blocks(it, page, inner, plain ? 1 : 0));
        }
        return out.join('');
      }
      case N.table: return table(n, page, c);
      default: return n.isTextblock ? para(await words(n, page), c) : blocks(n, page, c);
    }
  }
  /** A cell has to end with a paragraph. */
  const ended = (xml, n) => (n.childCount && [N.table, N.callout, N.pre].includes(n.lastChild.type) && !xml.endsWith('</w:p>') ? xml + p('') : xml || p(''));
  async function table(n, page, c) {
    const all = (c.room || room) - (c.left || 0), cols = Math.max(...Array.from({ length: n.childCount }, (_, i) => n.child(i).childCount)), need = Array(cols).fill(4);
    n.forEach((r) => r.forEach((x, _, i) => { const words1 = x.textContent.split(/\s+/); need[i] = Math.max(need[i], Math.min(42, x.textContent.length + 2), Math.min(24, Math.max(...words1.map((w) => w.length)) + 2)); }));
    const sum = need.reduce((a, b) => a + b, 0), total = Math.min(all, sum * size * 6.2 + cols * 230), widths = need.map((x) => Math.floor(total * x / sum)), out = [];
    for (let i = 0; i < n.childCount; i++) {
      const r = n.child(i), cells = [];
      let head = false;
      for (let k = 0; k < cols; k++) {
        const x = r.maybeChild(k), top = x?.type === N.table_header, jc = { center: 'center', right: 'right' }[x?.attrs.align], parts = [];
        head ||= top;
        if (x) for (let j = 0; j < x.childCount; j++) { const b = x.child(j); parts.push(b.type === N.paragraph ? p(await words(b, page, { bold: top, room: widths[k] - 230 }), `<w:spacing w:before="40" w:after="40"/>${jc ? `<w:jc w:val="${jc}"/>` : ''}`) : await block(b, page, { room: widths[k] - 230 })); }
        cells.push(`<w:tc><w:tcPr><w:tcW w:w="${widths[k]}" w:type="dxa"/>${top ? '<w:shd w:val="clear" w:color="auto" w:fill="EEF1F6"/>' : ''}</w:tcPr>${parts.join('') || p('')}</w:tc>`);
      }
      out.push(`<w:tr><w:trPr><w:cantSplit/>${head && !i ? '<w:tblHeader/>' : ''}</w:trPr>${cells.join('')}</w:tr>`);
    }
    return `<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/><w:tblW w:w="${widths.reduce((a, b) => a + b, 0)}" w:type="dxa"/>${c.left ? `<w:tblInd w:w="${c.left}" w:type="dxa"/>` : ''}<w:tblLayout w:type="fixed"/></w:tblPr><w:tblGrid>${widths.map((w) => `<w:gridCol w:w="${w}"/>`).join('')}</w:tblGrid>${out.join('')}</w:tbl>${p('', '<w:spacing w:after="0" w:line="200" w:lineRule="exact"/>')}`;
  }
  /** What is on the pages. As Word has it itself: there it can be brought up to date, with the numbers of the pages. */
  function contents(only) {
    const all = [];
    for (const page of only ? [only] : pages) {
      if (!only && page.depth) all.push([page.depth, page.title, place(page, '')]);
      for (const x of page.heads) if (x.level + page.depth <= 3) all.push([x.level + page.depth, x.text, place(page, x.slug)]);
    }
    if (!all.length) return '';
    const begin = '<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> TOC \\o "1-3" \\h \\z \\u </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r>', end = '<w:r><w:fldChar w:fldCharType="end"/></w:r>';
    return p(run(t('Contents'), '<w:b/>'), '<w:keepNext/><w:spacing w:before="120" w:after="80"/>') + all.map(([level, text, to], i) => p(`${i ? '' : begin}<w:hyperlink w:anchor="${to}" w:history="1">${run(t(text))}</w:hyperlink>${i === all.length - 1 ? end : ''}`, `<w:pStyle w:val="TOC${level}"/>`)).join('');
  }

  // ---- the pages, one after the other

  const body = [], first = pages[0];
  for (const page of pages) { page.slug = slugger(); page.notes = notes(page.doc); page.numbers = new Map(); page.heads = headings(page.doc); page.top = Math.min(9, ...page.heads.map((x) => x.level)); page.begun = false; }
  body.push(p(mark(place(first, ''), run(t(`${first.icon ? `${first.icon} ` : ''}${first.title}`))), '<w:pStyle w:val="Title"/>'));
  if (options.date) body.push(p(run(t(options.date)), '<w:pStyle w:val="Subtitle"/>'));
  if (options.contents) body.push(contents(null));
  for (const page of pages) {
    if (page !== first) body.push(p(mark(place(page, ''), run(t(`${page.icon ? `${page.icon} ` : ''}${page.title}`))), `<w:pStyle w:val="Heading${Math.min(6, page.depth)}"/><w:pageBreakBefore/>`));
    for (let i = 0; i < page.doc.childCount; i++) { const n = page.doc.child(i); body.push(await block(n, page)); if (n.type !== N.toc && n.textContent.trim()) page.begun = true; }
  }

  // ---- the files around them

  const field = (name) => `<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> ${name} </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>1</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r>`;
  const sect = `<w:sectPr><w:headerReference w:type="default" r:id="rId5"/><w:footerReference w:type="default" r:id="rId6"/><w:footerReference w:type="first" r:id="rId6"/><w:pgSz w:w="${W}" w:h="${H}"/><w:pgMar w:top="${MARGIN}" w:right="${MARGIN}" w:bottom="${MARGIN}" w:left="${MARGIN}" w:header="624" w:footer="624" w:gutter="0"/><w:titlePg/></w:sectPr>`;
  const part = (name, inside) => `${XML}<w:${name} ${NS}>${inside}</w:${name}>`;
  const OFFICE = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships', links = (list1) => `${XML}<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">${list1.map((x) => `<Relationship Id="${x.id}" Type="${x.type.includes(':') ? x.type : `${OFFICE}/${x.type}`}" Target="${X(x.target)}"${x.outside ? ' TargetMode="External"' : ''}/>`).join('')}</Relationships>`;
  const bullet = ['•', '◦', '▪'], levels = (kind) => Array.from({ length: 9 }, (_, i) => `<w:lvl w:ilvl="${i}"><w:start w:val="1"/><w:numFmt w:val="${kind === 'b' ? 'bullet' : ['decimal', 'lowerLetter', 'lowerRoman'][i % 3]}"/><w:lvlText w:val="${kind === 'b' ? bullet[i % 3] : `%${i + 1}.`}"/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="${397 * (i + 1)}" w:hanging="397"/></w:pPr></w:lvl>`).join('');
  const type = 'application/vnd.openxmlformats-officedocument.wordprocessingml.', styleOf = (sid, name, ppr, rpr, more = '<w:basedOn w:val="Normal"/>', kind = 'paragraph') => `<w:style w:type="${kind}" w:styleId="${sid}"><w:name w:val="${name}"/>${more}${ppr && `<w:pPr>${ppr}</w:pPr>`}${rpr && `<w:rPr>${rpr}</w:rPr>`}</w:style>`;
  const HEAD = [32, 26, 24, 22, 22, 22], big = size - 22;
  const now = new Date().toISOString().replace(/\.\d+/, '');
  return zipped([
    ['[Content_Types].xml', `${XML}<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Default Extension="png" ContentType="image/png"/><Default Extension="jpeg" ContentType="image/jpeg"/><Override PartName="/word/document.xml" ContentType="${type}document.main+xml"/><Override PartName="/word/styles.xml" ContentType="${type}styles+xml"/><Override PartName="/word/numbering.xml" ContentType="${type}numbering+xml"/><Override PartName="/word/settings.xml" ContentType="${type}settings+xml"/><Override PartName="/word/footnotes.xml" ContentType="${type}footnotes+xml"/><Override PartName="/word/header1.xml" ContentType="${type}header+xml"/><Override PartName="/word/footer1.xml" ContentType="${type}footer+xml"/><Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/></Types>`],
    ['_rels/.rels', links([{ id: 'rId1', type: 'officeDocument', target: 'word/document.xml' }, { id: 'rId2', type: 'http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties', target: 'docProps/core.xml' }])],
    ['docProps/core.xml', `${XML}<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><dc:title>${X(first.title)}</dc:title>${options.by ? `<dc:creator>${X(options.by)}</dc:creator>` : ''}<dcterms:created xsi:type="dcterms:W3CDTF">${now}</dcterms:created><dcterms:modified xsi:type="dcterms:W3CDTF">${now}</dcterms:modified></cp:coreProperties>`],
    ['word/document.xml', part('document', `<w:body>${body.join('')}${sect}</w:body>`)],
    ['word/_rels/document.xml.rels', links([['styles', 'styles.xml'], ['numbering', 'numbering.xml'], ['settings', 'settings.xml'], ['footnotes', 'footnotes.xml'], ['header', 'header1.xml'], ['footer', 'footer1.xml']].map(([k, target], i) => ({ id: `rId${i + 1}`, type: k, target })).concat(rels))],
    ['word/styles.xml', part('styles', `<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Calibri" w:cs="Calibri"/><w:sz w:val="${size}"/><w:szCs w:val="${size}"/><w:lang w:val="${X(options.lang || 'en-US')}"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="140" w:line="276" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>${[
      '<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style><w:style w:type="character" w:default="1" w:styleId="DefaultParagraphFont"><w:name w:val="Default Paragraph Font"/></w:style><w:style w:type="table" w:default="1" w:styleId="TableNormal"><w:name w:val="Normal Table"/><w:tblPr><w:tblInd w:w="0" w:type="dxa"/><w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="108" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="108" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style>',
      styleOf('Title', 'Title', '<w:keepNext/><w:spacing w:after="80" w:line="240" w:lineRule="auto"/>', `<w:b/><w:color w:val="0B1020"/><w:sz w:val="${48 + big}"/>`),
      styleOf('Subtitle', 'Subtitle', '<w:spacing w:after="320"/>', '<w:color w:val="64748B"/>'),
      ...HEAD.map((s, i) => styleOf(`Heading${i + 1}`, `heading ${i + 1}`, `<w:keepNext/><w:keepLines/><w:spacing w:before="${[360, 300, 240, 200, 200, 200][i]}" w:after="100" w:line="240" w:lineRule="auto"/><w:outlineLvl w:val="${i}"/>`, `<w:b/><w:color w:val="0B1020"/><w:sz w:val="${s + big}"/>`, '<w:basedOn w:val="Normal"/><w:next w:val="Normal"/>')),
      styleOf('ListParagraph', 'List Paragraph', '', ''),
      styleOf('Quote', 'Quote', '<w:pBdr><w:left w:val="single" w:sz="18" w:space="10" w:color="CBD5E1"/></w:pBdr>', '<w:color w:val="505A71"/>'),
      styleOf('Caption', 'caption', '<w:spacing w:before="60" w:after="200" w:line="240" w:lineRule="auto"/>', `<w:color w:val="505A71"/><w:sz w:val="${size - 3}"/>`),
      styleOf('Code', 'Code', '<w:spacing w:after="0" w:line="252" w:lineRule="auto"/>', `<w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:cs="Consolas"/><w:noProof/><w:sz w:val="${size - 4}"/>`),
      styleOf('CodeInText', 'Code in Text', '', `<w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:cs="Consolas"/><w:noProof/><w:sz w:val="${size - 2}"/><w:shd w:val="clear" w:color="auto" w:fill="EEF1F6"/>`, '<w:basedOn w:val="DefaultParagraphFont"/>', 'character'),
      styleOf('Hyperlink', 'Hyperlink', '', '<w:color w:val="4338CA"/><w:u w:val="single"/>', '<w:basedOn w:val="DefaultParagraphFont"/>', 'character'),
      styleOf('FootnoteText', 'footnote text', '<w:spacing w:after="40" w:line="240" w:lineRule="auto"/>', `<w:sz w:val="${size - 4}"/>`),
      styleOf('FootnoteReference', 'footnote reference', '', '<w:vertAlign w:val="superscript"/>', '<w:basedOn w:val="DefaultParagraphFont"/>', 'character'),
      ...[0, 1, 2].map((i) => styleOf(`TOC${i + 1}`, `toc ${i + 1}`, `<w:tabs><w:tab w:val="right" w:leader="dot" w:pos="${room}"/></w:tabs><w:spacing w:after="40"/><w:ind w:left="${i * 284}"/>`, '')),
      `<w:style w:type="table" w:styleId="TableGrid"><w:name w:val="Table Grid"/><w:basedOn w:val="TableNormal"/><w:tblPr><w:tblBorders>${['top', 'left', 'bottom', 'right', 'insideH', 'insideV'].map((s) => `<w:${s} w:val="single" w:sz="4" w:space="0" w:color="CBD5E1"/>`).join('')}</w:tblBorders></w:tblPr></w:style>`,
    ].join('')}`)],
    ['word/numbering.xml', part('numbering', `<w:abstractNum w:abstractNumId="0"><w:multiLevelType w:val="hybridMultilevel"/>${levels('b')}</w:abstractNum><w:abstractNum w:abstractNumId="1"><w:multiLevelType w:val="hybridMultilevel"/>${levels('n')}</w:abstractNum>${nums.map((n, i) => `<w:num w:numId="${i + 1}"><w:abstractNumId w:val="${n.kind === 'b' ? 0 : 1}"/>${n.kind === 'n' ? `<w:lvlOverride w:ilvl="${n.level}"><w:startOverride w:val="${n.start}"/></w:lvlOverride>` : ''}</w:num>`).join('')}`)],
    ['word/settings.xml', part('settings', `<w:zoom w:percent="100"/><w:defaultTabStop w:val="720"/><w:footnotePr><w:footnote w:id="-1"/><w:footnote w:id="0"/></w:footnotePr><w:compat><w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/></w:compat>`)],
    ['word/footnotes.xml', part('footnotes', `<w:footnote w:type="separator" w:id="-1">${p('<w:r><w:separator/></w:r>', '<w:spacing w:after="0" w:line="240" w:lineRule="auto"/>')}</w:footnote><w:footnote w:type="continuationSeparator" w:id="0">${p('<w:r><w:continuationSeparator/></w:r>', '<w:spacing w:after="0" w:line="240" w:lineRule="auto"/>')}</w:footnote>${foot.map((x, i) => (x ? `<w:footnote w:id="${i}">${x}</w:footnote>` : '')).join('')}`)],
    ...(noteRels.length ? [['word/_rels/footnotes.xml.rels', links(noteRels)]] : []),
    ['word/header1.xml', part('hdr', p(run(t(first.title), '<w:color w:val="78819A"/><w:sz w:val="18"/>'), '<w:spacing w:after="0"/>'))],
    ['word/footer1.xml', part('ftr', p(`${field('PAGE')}<w:r><w:t xml:space="preserve"> / </w:t></w:r>${field('NUMPAGES')}`.replaceAll('<w:r>', '<w:r><w:rPr><w:color w:val="78819A"/><w:sz w:val="18"/></w:rPr>'), '<w:spacing w:after="0"/><w:jc w:val="center"/>'))],
    ...files,
  ], 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
}

// ---- formulas: what a browser draws them from (MathML), as Word writes them

const BIG = /^[∑∏∐∫∬∭∮⋃⋂⨁⨂⋁⋀]$/, ACCENT = { '^': '̂', ˆ: '̂', '~': '̃', '˜': '̃', '→': '⃗', '⃗': '⃗', '˙': '̇', '.': '̇', '¨': '̈', ˇ: '̌', '´': '́', '`': '̀', '˘': '̆' };
export function omml(root) {
  const kids = (el) => [...el.children], text = (el) => (el?.textContent || '').replace(/[⁡-⁤​﻿]/g, '');
  const only = (el) => { while (el && /^(mrow|mstyle|mpadded|semantics|math)$/.test(el.localName) && (el.children.length === 1 || el.localName === 'semantics')) el = el.children[0]; return el; };
  const r = (s, up, more = '') => (s ? `<m:r>${up || more ? `<m:rPr>${more}${up ? '<m:sty m:val="p"/>' : ''}</m:rPr>` : ''}<w:rPr><w:rFonts w:ascii="Cambria Math" w:hAnsi="Cambria Math"/></w:rPr><m:t xml:space="preserve">${X(s)}</m:t></m:r>` : '');
  const e = (el, tag = 'e') => `<m:${tag}>${el ? go(el) : ''}</m:${tag}>`, big = (el) => { const x = only(el); return x?.localName === 'mo' && BIG.test(text(x).trim()) ? text(x).trim() : ''; };
  /** The sign for a sum or an integral, with what is below and above it, and what it is about. */
  const nary = (chr, sub, sup, about, where) => `<m:nary><m:naryPr><m:chr m:val="${chr}"/><m:limLoc m:val="${where}"/>${sub ? '' : '<m:subHide m:val="1"/>'}${sup ? '' : '<m:supHide m:val="1"/>'}</m:naryPr>${e(sub, 'sub')}${e(sup, 'sup')}<m:e>${about}</m:e></m:nary>`;
  const fence = (x) => x?.localName === 'mo' && x.getAttribute('fence') === 'true', fenced = (k) => k.length > 1 && (fence(k[0]) || fence(k.at(-1))) && (fence(k[0]) || !text(k[0]).trim());
  const flat = (list) => list.flatMap((el) => (/^(mrow|mstyle|mpadded)$/.test(el.localName) && !fenced(kids(el)) ? flat(kids(el)) : [el])); // groups that are only there for the browser
  function row(list) {
    list = flat(list);
    const out = [];
    for (let i = 0; i < list.length; i++) {
      const el = list[i], name = el.localName, k = kids(el), chr = /^(msub|msup|msubsup|munder|mover|munderover)$/.test(name) ? big(k[0]) : big(el);
      if (chr) {
        const below = /^(msub|munder|msubsup|munderover)$/.test(name) ? k[1] : null, above = /^(msup|mover)$/.test(name) ? k[1] : /^(msubsup|munderover)$/.test(name) ? k[2] : null, rest = [];
        while (i + 1 < list.length && !(list[i + 1].localName === 'mo' && /^[=<>≤≥≈≠+\-−,;≡→]$/.test(text(list[i + 1]).trim()) && rest.length)) rest.push(list[++i]);
        out.push(nary(chr, below, above, row(rest), /under|over/.test(name) ? 'undOvr' : 'subSup'));
      } else out.push(go(el));
    }
    return out.join('');
  }
  function go(el) {
    const k = kids(el), name = el.localName;
    switch (name) {
      case 'mi': return r(text(el), text(el).length > 1 || el.getAttribute('mathvariant') === 'normal');
      case 'mn': return r(text(el));
      case 'mo': return r(text(el).trim(), /^[a-z]{2,}/i.test(text(el).trim()));
      case 'mtext': return r(text(el), false, '<m:nor/>');
      case 'mspace': return parseFloat(el.getAttribute('width')) > 0.2 ? r(' ', false, '<m:nor/>') : '';
      case 'mfrac': return `<m:f>${/^0(px|em)?$/.test(el.getAttribute('linethickness') || '') ? '<m:fPr><m:type m:val="noBar"/></m:fPr>' : ''}${e(k[0], 'num')}${e(k[1], 'den')}</m:f>`;
      case 'msqrt': return `<m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e>${row(k)}</m:e></m:rad>`;
      case 'mroot': return `<m:rad>${e(k[1], 'deg')}${e(k[0])}</m:rad>`;
      case 'msup': return `<m:sSup>${e(k[0])}${e(k[1], 'sup')}</m:sSup>`;
      case 'msub': return `<m:sSub>${e(k[0])}${e(k[1], 'sub')}</m:sSub>`;
      case 'msubsup': return `<m:sSubSup>${e(k[0])}${e(k[1], 'sub')}${e(k[2], 'sup')}</m:sSubSup>`;
      case 'mover': { const s = text(k[1]).trim(); if (/^[¯‾_─―]$/.test(s)) return `<m:bar><m:barPr><m:pos m:val="top"/></m:barPr>${e(k[0])}</m:bar>`; return ACCENT[s] ? `<m:acc><m:accPr><m:chr m:val="${ACCENT[s]}"/></m:accPr>${e(k[0])}</m:acc>` : `<m:limUpp>${e(k[0])}${e(k[1], 'lim')}</m:limUpp>`; }
      case 'munder': return /^[_─―]$/.test(text(k[1]).trim()) ? `<m:bar>${e(k[0])}</m:bar>` : `<m:limLow>${e(k[0])}${e(k[1], 'lim')}</m:limLow>`;
      case 'munderover': return `<m:limUpp><m:e><m:limLow>${e(k[0])}${e(k[1], 'lim')}</m:limLow></m:e>${e(k[2], 'lim')}</m:limUpp>`;
      case 'mtable': { const rows = k.filter((x) => /^m(labeled)?tr$/.test(x.localName)), n = Math.max(1, ...rows.map((x) => x.children.length)); return `<m:m><m:mPr><m:mcs><m:mc><m:mcPr><m:count m:val="${n}"/><m:mcJc m:val="center"/></m:mcPr></m:mc></m:mcs></m:mPr>${rows.map((x) => `<m:mr>${Array.from({ length: n }, (_, i) => `<m:e>${x.children[i] ? row(kids(x.children[i])) : ''}</m:e>`).join('')}</m:mr>`).join('')}</m:m>`; }
      case 'menclose': return `<m:borderBox><m:e>${row(k)}</m:e></m:borderBox>`;
      case 'mphantom': case 'annotation': case 'annotation-xml': return '';
      case 'semantics': return k[0] ? go(k[0]) : '';
      default: {
        const a = k[0], b = k.at(-1);
        if (fenced(k)) { const inside = k.slice(1, fence(b) || !text(b).trim() ? -1 : undefined); return `<m:d><m:dPr><m:begChr m:val="${X(text(a).trim())}"/><m:endChr m:val="${fence(b) ? X(text(b).trim()) : ''}"/></m:dPr><m:e>${row(inside)}</m:e></m:d>`; }
        return k.length ? row(k) : r(text(el));
      }
    }
  }
  return go(root.localName === 'math' ? root : root.querySelector('math'));
}

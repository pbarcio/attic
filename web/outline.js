// Turns the documents of Outline (the JSON it exports) into pages.
import { schema } from './markdown.js';

const N = schema.nodes, M = schema.marks;
const MARK = { strong: 'strong', bold: 'strong', em: 'em', italic: 'em', underline: 'u', strikethrough: 'strike', highlight: 'mark', code_inline: 'code' };
const NOTE = { info: 'NOTE', tip: 'TIP', warning: 'WARNING', success: 'SUCCESS' };

/** env.link(href): a link as it is here; env.picture(src): the same for a picture or file; env.page(id): the way to a page. */
export function fromOutline(data, env) {
  const inline = (list = []) => list.flatMap((n) => {
    const a = n.attrs || {}, marks = (n.marks || []).flatMap((m) => (m.type === 'link' ? (m.attrs?.href ? [M.link.create({ href: env.link(m.attrs.href), title: m.attrs.title || '' })] : []) : MARK[m.type] ? [M[MARK[m.type]].create()] : [])).reduce((set, m) => m.addToSet(set), []);
    const linked = (text, href) => (text ? [schema.text(text, href ? M.link.create({ href }).addToSet(marks) : marks)] : []);
    switch (n.type) {
      case 'text': return n.text ? n.text.split('\n').flatMap((t, i) => [...(i ? [N.br.create()] : []), ...(t ? [schema.text(t, marks)] : [])]) : [];
      case 'br': case 'hard_break': return [N.br.create()];
      case 'image': return a.src ? [N.image.create({ src: env.picture(a.src), alt: (a.alt || '').replace(/\s+/g, ' '), title: (a.title || '').replace(/\s*=\d*x\d*$/, ''), width: Math.round(a.width) || null, height: Math.round(a.height) || null }, null, marks.filter((m) => m.type === M.link))] : [];
      case 'attachment': case 'video': return a.href || a.src ? linked(a.title || a.alt || 'File', env.picture(a.href || a.src)) : [];
      case 'mention': return linked(a.type === 'user' ? `@${a.label || '?'}` : a.label || 'Page', a.type === 'document' ? env.page(a.modelId) : a.href);
      case 'emoji': return linked(a['data-emoji'] || a.emoji || `:${a['data-name'] || '?'}:`);
      case 'math_inline': return [N.formula.create({ tex: plain(n) }, null, marks)];
      default: return n.text ? linked(n.text) : inline(n.content);
    }
  });
  const plain = (n) => (n.text ?? (n.type === 'br' ? '\n' : (n.content || []).map(plain).join('')));
  const flat = new Set(['text', 'br', 'hard_break', 'image', 'attachment', 'video', 'mention', 'emoji', 'math_inline']);
  /** A cell of a table is one line in Markdown: what stands below each other gets a break between. */
  const cell = (list = []) => {
    const lines = list.flatMap(function f(n) {
      if (/list$/.test(n.type)) return (n.content || []).flatMap((it, i) => (it.content || []).flatMap(f).map((l, j) => [schema.text(j ? '  ' : n.type === 'ordered_list' ? `${(n.attrs?.order || 1) + i}. ` : it.type === 'checkbox_item' ? (it.attrs?.checked ? '☑ ' : '☐ ') : '• '), ...l]));
      if (/^code/.test(n.type)) return plain(n).split('\n').map((t) => (t ? [schema.text(t, [M.code.create()])] : []));
      return n.content?.length && !flat.has(n.content[0].type) ? n.content.flatMap(f) : [inline(n.content)];
    });
    while (lines.length > 1 && !lines.at(-1).length) lines.pop();
    return N.paragraph.create(null, lines.flatMap((l, i) => [...(i ? [N.br.create()] : []), ...l]));
  };
  const item = (n, done) => { const inside = blocks(n.content); return N.item.create({ done }, inside.length ? inside : N.paragraph.create()); };
  const some = (list) => (list.length ? list : [N.paragraph.create()]);
  function blocks(list = []) {
    const out = [];
    for (let i = 0; i < list.length; i++) {
      const n = list[i], a = n.attrs || {}, inside = n.content || [];
      if (flat.has(n.type)) { const run = []; while (i < list.length && flat.has(list[i].type)) run.push(list[i++]); i--; out.push(N.paragraph.create(null, inline(run))); continue; }
      switch (n.type) {
        case 'paragraph': out.push(N.paragraph.create(null, inline(inside))); break;
        case 'heading': out.push(N.heading.create({ level: Math.min(6, a.level || 1) }, inline(inside))); break;
        case 'blockquote': out.push(N.quote.create(null, some(blocks(inside)))); break;
        case 'container_notice': out.push(N.callout.create({ kind: NOTE[a.style] || 'NOTE' }, some(blocks(inside)))); break;
        case 'bullet_list': out.push(N.bullets.create(null, inside.map((x) => item(x, null)))); break;
        case 'ordered_list': {
          const items = inside.map((x) => item(x, null)), was = out.at(-1);
          if (was?.type === N.numbers && a.order === was.attrs.start + was.childCount) out[out.length - 1] = was.copy(was.content.append(N.numbers.create(null, items).content)); // it goes on
          else out.push(N.numbers.create({ start: a.order || 1 }, items));
          break;
        }
        case 'checkbox_list': out.push(N.bullets.create(null, inside.map((x) => item(x, !!x.attrs?.checked)))); break;
        case 'code_block': case 'code_fence': { const t = plain(n).replace(/\n+$/, ''); out.push(N.pre.create({ lang: (a.language || '').replace(/^mermaidjs$/, 'mermaid').replace(/^none$/, '') }, t ? schema.text(t) : null)); break; }
        case 'math_block': { const t = plain(n).trim(); out.push(N.math.create(null, t ? schema.text(t) : null)); break; }
        case 'hr': out.push(N.rule.create()); break;
        case 'embed': out.push(N.paragraph.create(null, a.href ? schema.text(a.href, [M.link.create({ href: a.href })]) : null)); break;
        case 'table': {
          const width = Math.max(1, ...inside.map((r) => (r.content || []).reduce((s, c) => s + (c.attrs?.colspan || 1), 0)));
          const row = (r, type) => { const cells = (r.content || []).flatMap((c) => [type.create({ align: c.attrs?.alignment || null }, cell(c.content)), ...Array.from({ length: (c.attrs?.colspan || 1) - 1 }, () => type.createAndFill())]); while (cells.length < width) cells.push(type.createAndFill()); return N.table_row.create(null, cells); };
          if (inside.length) out.push(N.table.create(null, inside.map((r, k) => row(r, k ? N.table_cell : N.table_header))));
          break;
        }
        default: out.push(...blocks(inside)); // something new: what is in it is kept
      }
    }
    return out;
  }
  const all = blocks(data?.content);
  while (all.length && all.at(-1).type === N.paragraph && !all.at(-1).childCount) all.pop();
  return all;
}

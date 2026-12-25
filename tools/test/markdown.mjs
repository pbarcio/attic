// Checks web/markdown.js: node tools/test/markdown.mjs [a file with {"title", "text"} on each line …]
import { readFileSync, writeFileSync, mkdtempSync } from 'node:fs';
import { gunzipSync } from 'node:zlib';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
const web = join(import.meta.dirname, '../../web'), dir = mkdtempSync(join(tmpdir(), 'md-'));
writeFileSync(join(dir, 'prose.mjs'), gunzipSync(readFileSync(join(web, 'vendor/prose.js.gz'))));
writeFileSync(join(dir, 'markdown.mjs'), readFileSync(join(web, 'markdown.js'), 'utf8').replace('/vendor/prose.js', './prose.mjs'));
const { read, write, alike, headings } = await import(join(dir, 'markdown.mjs'));

let bad = 0, blocks = 0, pages = 0;
const fail = (what, a, b) => { if (bad++ < 12) console.log(`\nBAD ${what}\n--- was\n${a.slice(0, 700)}\n--- is\n${b.slice(0, 700)}`); };
/** 1. Nothing touched: the same letters. 2. Everything written anew: the same page. 3. One block changed: the others keep their letters. */
export function check(name, src) {
  pages++;
  if (/\r/.test(src) && /[^\r]\n/.test(src)) src = src.replace(/\r\n?/g, '\n'); // both kinds of line ends in one file: they become the same
  const p = read(src), same = write(p.doc, p);
  if (same !== src.replace(/^\ufeff/, '')) { let i = 0; while (same[i] === src[i]) i++; fail(`${name}: untouched, but different at ${i}`, JSON.stringify(src.slice(Math.max(0, i - 80), i + 80)), JSON.stringify(same.slice(Math.max(0, i - 80), i + 80))); }
  p.doc.forEach((n) => {
    blocks++;
    const one = p.doc.type.create(null, n), s = write(one, { from: new WeakMap(), head: '', before: '', count: -1 }), back = read(s, true).doc;
    if (!alike(back, one) && !(n.type.name === 'paragraph' && !n.childCount)) fail(`${name}: ${n.type.name}`, `${p.from.get(n)?.src}\n${JSON.stringify(n.toJSON()).slice(0, 1200)}`, `${s}\n${JSON.stringify(back.toJSON()).slice(0, 1200)}`);
  });
}

const cases = {
  marks: 'a **b *c* d** _e_ ~~f~~ ==g== `h` <u>i</u> x<sub>2</sub> **`code`** ***both*** snake_case_name 2 * 3 * 4 \\*not\\*',
  money: 'It costs $5 and $10, or $x^2$ or $$\\frac{a}{b}$$. US$ 3 and A$ 4.',
  links: '[a](https://example.com/x_y(z)) <https://example.com> https://example.com/a_b [b][1] ![pic](My%20Page/a.png "Title =300x200") [c](<a b.md> "t")\n\n[1]: https://example.org "There"\n[2]: /unused',
  lists: '- a\n- b\n  - c\n\n    more\n  - d\n\n1. one\n2. two\n   ```js\n   x\n   ```\n\n- loose\n\n- list\n\n* other\n* list\n\n5) five\n6) six',
  tasks: '- [ ] open\n- [x] done\n  - [ ] inside\n- [X] big\n- \\[ ] not a box',
  quotes: '> a\n> b\n>\n> > c\n\n> [!NOTE]\n> Text **bold**\n\n> [!WARNING] Hot **stuff**\n> - a\n> - b\n\n> [!TIP] Same line\n> and next\n\n> [!CAUTION]\n\n> [!TIP]\n>\n> After\n\n:::info\nHello\n\n- x\n:::\n\n:::tip\nOne\n:::',
  table: '| a | b \\| c | d |\n|:--|:-:|--:|\n| 1 | `x\\|y` | **z**<br>line |\n| 2 |  | |\n\n|x|\n|-|\n|y|',
  code: '```js title="x"\nconst a = `b`;\n```\n\n````\n```\ninner\n```\n````\n\n    indented\n\n~~~\ntilde\n~~~\n\n```mermaid\ngraph TD\n```\n\n```\n```',
  math: '$$\na^2\n  + b\n$$\n\n$$x$$\n\ntext $a$ text',
  html: '<details>\n<summary>S</summary>\n\nInside\n\n</details>\n\n<!-- note -->\n\na <span class="x">b</span> c <br> d <kbd>K</kbd>\n\n<br>\n\nend',
  empty: 'a\n\n\\\n\nb\n\n&nbsp;\n\nc\\\nd\n\n\\\n',
  lines: 'one\ntwo\nthree\n\nfour  \nfive\n\nSetext\n======\n\nOther\n---\n\n***\n\n# A # B #\n\n#hashtag\n\n1986\\. A year\n\n\\- no list\n\n+1 for it\n\n\\+ x',
  folds: '<details>\n<summary>More &amp; more</summary>\n\nInside **bold**\n\n- a\n\n<details open>\n<summary>Deeper</summary>\n\n```html\n</details>\n```\n\n</details>\n\n</details>\n\n<details><summary>One line</summary>\n\nText\n</details>\n\n<details>\n<summary><b>Bold</b></summary>\n\nstays as it is\n\n</details>\n\n<details>\n<summary>Not closed</summary>\n\ntext\n\n- <details>\n  <summary>In a list</summary>\n\n  Text\n\n  </details>',
  notes: 'One[^1] and two[^big-one], none[^x], a [link][^1] and [^1](x).\n\n[^1]: The first.\n[^big-one]: Second with `code`\n\n    and a second paragraph\n\n    - and a list\n\nText after\n\n[^3]:\n    Text below\n\n[^4]:\n\n<details>\n<summary></summary>\n\n</details>',
  toc: '[TOC]\n\n[[toc]]\n\n[[_TOC_]]\n\nNot [TOC] here\n\n\\[TOC\\]\n\n- [TOC]',
  pictures: '![a cat](cat.png#right "Our cat, 2024 =300x")\n\n![](x.png#left)![b](y%20z.png#center "=x20")\n\n![c](z.png#top)\n\nIn ![d](<a b.png#right>) text',
  head: '---\nicon: 🍞\ntags: [a, b]\n---\n\n# Bread\n\nText',
  odd: '\n\n\n  indented a bit\n\n\n\ntwo empty lines above\n   \nend   \n\n\n',
  windows: 'a\r\nb\r\n\r\n- x\r\n- y\r\n', bom: '\ufeff# Title\n', nothing: '', onlyhead: '---\na: b\n---', spaces: '** no ** a**b**c **"x"**y *a*b* <notatag> &amp; &copy; \\& AT&T a&b;',
  names: 'Use \\<name\\> and <your-name> here, [x] or [^1], a\\_b, __init__ and **a**b**c**, x = "a|b", ~5 or ~~~, ===, == a ==',
};
/** What has to be found in a text: a reader that skips something writes it back as it was, so the checks above wouldn't notice. */
const finds = [['![](a.png)', 'image', 1], ['![](a.png "=300x200")![b](b.png)', 'image', 2], ['- ![](a.png)', 'image', 1], ['a\\\n![](a.png)', 'image', 1], ['$x$', 'formula', 1], ['| ![](a.png) |\n| --- |\n| ![](b.png) |', 'image', 2], ['one\\\n1. two', 'numbers', 1], ['one\\\n1\\. two', 'numbers', 0], [cases.folds, 'fold', 4], [cases.folds, 'raw', 3], [cases.notes, 'note', 3], [cases.notes, 'footnote', 4], ['x[^1]', 'note', 0], [cases.toc, 'toc', 4], ['\\[TOC\\]', 'toc', 0]];
for (const [src, name, n] of finds) { let c = 0; read(src).doc.descendants((x) => { if (x.type.name === name) c++; }); if (c !== n) fail(`${name} in ${JSON.stringify(src)}`, String(n), String(c)); }

for (const [k, v] of Object.entries(cases)) check(k, v);
console.log(`${pages} cases, ${blocks} blocks, ${bad} bad`);
const { doc, ...page } = read('# A\n\nLine one\nline two   \n\n* odd\n* list\n\n\n\n[x]: y\n'), kids = [];
doc.forEach((n) => kids.push(n));
const changed = doc.copy(doc.content.replaceChild(0, kids[0].copy(kids[0].content.append(kids[1].content))));
if (write(changed, page) !== '# ALine one line two\n\nLine one\nline two   \n\n* odd\n* list\n\n\n\n[x]: y\n') fail('one block changed', '', write(changed, page));
{ // the line each block begins in, and what headings are called
  const src = '---\nicon: x\n---\n\n# The plan!\n\nOne\ntwo\n\n- a\n- b\n\n## The plan\n\n### Größe & Maß\n', d = read(src), rows = [], names = headings(d.doc).map((x) => x.slug).join(' ');
  write(d.doc, d, rows);
  if (`${rows}` !== '4,6,9,12,14' || `${d.lines}` !== `${rows}`) fail('lines of the blocks', '4,6,9,12,14', `${rows} / ${d.lines}`);
  if (names !== 'the-plan the-plan-1 größe--maß') fail('names of headings', '', names);
}
{ // the head of a page: the same cases as for the server
  const { props, setProp } = await import(join(web, 'props.js').replace(/^/, 'file://')), is = (x) => JSON.stringify(x.map(({ key, values, list, fixed }) => [key, values, !!list, !!fixed]));
  for (const c of JSON.parse(readFileSync(join(import.meta.dirname, '../../internal/page/testdata/heads.json'), 'utf8'))) {
    if (is(props(c.text)) !== is(c.props)) fail(`head ${JSON.stringify(c.text)}`, is(c.props), is(props(c.text)));
    for (const x of c.set) { const got = setProp(c.text, x.key, x.values, x.list); if (got !== x.text) fail(`head, ${x.key} = ${x.values}`, x.text, got); }
  }
}
for (const f of process.argv.slice(2)) { const b = bad; for (const l of readFileSync(f, 'utf8').split('\n').filter(Boolean)) { const d = JSON.parse(l); check(d.title, d.text || ''); } console.log(f, `${pages} pages, ${blocks} blocks, ${bad - b} bad`); }
process.exit(bad ? 1 : 0);

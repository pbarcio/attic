// Checks sane() of web/meet.js: steps of somebody who means no good do no harm. node tools/test/sane.mjs [how often]
import { readFileSync, writeFileSync, mkdtempSync, readdirSync } from 'node:fs';
import { gunzipSync } from 'node:zlib';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
const root = join(import.meta.dirname, '../..'), web = join(root, 'web'), dir = mkdtempSync(join(tmpdir(), 'sane-'));
writeFileSync(join(dir, 'prose.mjs'), gunzipSync(readFileSync(join(web, 'vendor/prose.js.gz'))));
for (const f of ['markdown', 'meet']) writeFileSync(join(dir, `${f}.mjs`), readFileSync(join(web, `${f}.js`), 'utf8').replace(/'\/vendor\/prose.js'/, "'./prose.mjs'").replace(/'\.\/(\w+)\.js'/g, "'./$1.mjs'"));
const { read, write, schema } = await import(join(dir, 'markdown.mjs')), M = await import(join(dir, 'meet.mjs'));
let seed = 7, bad = 0;
const rnd = (n) => { seed = (seed * 1103515245 + 12345) & 0x7fffffff; return Math.floor(seed / 0x7fffffff * n) % n; }, fail = (what) => { if (bad++ < 10) console.log('BAD', what); };
const deep = (n) => 1 + Math.max(0, ...n.children.map(deep));

// every page there is: what is read from a file is what it says it is
const pages = [readFileSync(join(import.meta.dirname, 'meet.mjs'), 'utf8').match(/const TEXT = '(.*)';/)[1].replace(/\\n/g, '\n').replace(/\\'/g, "'")];
for (const d of ['docs', 'web/help']) for (const f of readdirSync(join(root, d))) if (f.endsWith('.md')) pages.push(readFileSync(join(root, d, f), 'utf8'));
pages.push('3. c\n4. d\n\n![](a.png){width=300}\n\n![x](b.png "t"){.left width=50%}\n\n<details open>\n<summary>x</summary>\n\ny\n\n</details>\n\n$$\nx\n$$\n\na[^1] $x$ <kbd>K</kbd> <b>q</b>\n\n[^1]: z\n\n- [x] a\n- [ ] b\n\n[TOC]\n\n> [!tip] T\n> x\n');
for (const t of pages) { try { read(t).doc.check(); } catch (e) { fail(`a page: ${e.message}`); } }

// what somebody could think of
const { doc } = read(pages[0]), end = doc.content.size, at = (type) => { let p = -1; doc.descendants((n, x) => { if (p < 0 && n.type.name === type) p = x; }); return p; };
const node = (type, attrs, content, marks) => ({ type, attrs, content, marks }), p = (...x) => node('paragraph', undefined, x), t = (text, marks) => ({ type: 'text', text, marks }), put = (...content) => ({ stepType: 'replace', from: 0, to: 0, slice: { content } });
let nest = p(t('x')); for (let i = 0; i < 150; i++) nest = node('quote', undefined, [nest]);
const evil = [null, 1, 'x', {}, [], { stepType: 'nothing' }, { stepType: 'replace' }, { stepType: 'replace', from: 0, to: end + 5 }, { stepType: 'replace', from: -1, to: 2 }, { stepType: 'replace', from: 1.5, to: 2 }, { stepType: 'replace', from: 0, to: end }, { stepType: 'replace', from: 5, to: 2 },
  { stepType: 'docAttr', attr: 'x', value: 1 }, { stepType: 'attr', pos: at('heading'), attr: 'level', value: '1 onclick=x' }, { stepType: 'attr', pos: at('heading'), attr: 'level', value: 9 }, { stepType: 'attr', pos: at('heading'), attr: 'level', value: null }, { stepType: 'attr', pos: 1e9, attr: 'level', value: 1 },
  { stepType: 'attr', pos: at('item'), attr: 'done', value: { a: 1 } }, { stepType: 'attr', pos: at('numbers'), attr: 'start', value: 'x' }, put(node('heading', { level: 'script' }, [t('x')])), put(node('image', { src: 'x' })), put(p(p(t('x')))), put(p(node('image', { src: ['a'], alt: {} }))), put(p(node('image', { src: 'x', width: 'evil' }))),
  put(p(t('x', [{ type: 'link', attrs: { href: ['javascript', {}] } }]))), put(p(t('x', [{ type: 'link', attrs: { href: 5 } }]))), put(p(t('x', [{ type: 'nothing' }]))), put(p(t(''))), put(p(t('a\0b'))), put(node('item', undefined, [p(t('x'))])), put(node('table', undefined, [p(t('x'))])), put(node('table', undefined, [node('table_row', undefined, [node('table_cell', { colspan: 'x' }, [p()])])])),
  put(node('table', undefined, [node('table_row', undefined, [node('table_cell', { align: { a: 1 } }, [p()])])])), put(node('doc', undefined, [p(t('x'))])), put(nest), put(node('script', { src: 'x' }, [t('alert(1)')])), put(node('fold', { open: 'x' }, [node('summary', undefined, [t('x')]), p()])), put(node('fold', undefined, [p()])), put(node('pre', undefined, [t('x', [{ type: 'strong' }])])),
  { stepType: 'addMark', from: at('pre') + 1, to: at('pre') + 3, mark: { type: 'link', attrs: { href: {} } } }, { stepType: 'replaceAround', from: 0, to: 5, gapFrom: 1, gapTo: 3, insert: 90, slice: { content: [p()] } }, { stepType: 'replace', from: 0, to: 0, slice: { content: [p(t('x'))], openStart: 7, openEnd: -3 } }, { stepType: 'replace', from: 0, to: 0, slice: 'x' }];
evil.forEach((x, i) => { const { doc: now, steps } = M.sane(doc, [x]); if (!now.eq(doc) || steps[0].slice?.size !== 0 || steps[0].from !== 0) fail(`${i}: ${JSON.stringify(x)?.slice(0, 200)} was done`); });
const many = M.sane(doc, [...evil, put(p(t('good')))]);
if (many.steps.length !== evil.length + 1 || !many.doc.textContent.startsWith('good')) fail('what comes after them');

// honest steps with something wrong in them: whatever is let through, the page is one
const junk = [null, -1, 0, 1, 2, 3, 7, 40, 1e12, 'x', '', true, [], {}, 'heading', 'text', 'table', 'item', 'strong', 'link', 'replace', 'attr'], times = +process.argv[2] || 20000;
const spoil = (x) => { const all = [], walk = (o) => { for (const k of Object.keys(o)) { all.push([o, k]); if (o[k] && typeof o[k] === 'object') walk(o[k]); } }; walk(x); const [o, k] = all[rnd(all.length)]; if (rnd(5)) o[k] = structuredClone(junk[rnd(junk.length)]); else delete o[k]; return x; };
let done = 0;
for (let i = 0; i < times; i++) {
  const from = pages[rnd(4) ? 0 : rnd(pages.length)], a = read(from).doc, b = read(pages[rnd(3) ? pages.length - 1 : 0]).doc, size = a.content.size;
  let now = a;
  for (let j = 0; j < 4; j++) {
    const x = rnd(size), y = Math.min(size, x + rnd(30)), z = rnd(b.content.size), w = Math.min(b.content.size, z + rnd(40));
    const step = [() => ({ stepType: 'replace', from: x, to: y, slice: b.slice(z, w).toJSON() || {} }), () => ({ stepType: 'attr', pos: x, attr: ['level', 'done', 'src', 'tight', 'start', 'kind', 'align', 'width'][rnd(8)], value: junk[rnd(junk.length)] }), () => ({ stepType: 'addMark', from: x, to: y, mark: { type: 'link', attrs: { href: 'x' } } }), () => ({ stepType: 'replaceAround', from: x, to: y + 4, gapFrom: x + 1, gapTo: y + 1, insert: 1, slice: { content: [node('quote', undefined, [])] } })][rnd(4)]();
    const r = M.sane(now, [spoil(JSON.parse(JSON.stringify(step)))]);
    if (r.doc !== now) done++;
    now = r.doc;
  }
  try { now.check(); if (deep(now) > 102) throw new Error('deep'); write(now, read(from)); } catch (e) { fail(`run ${i}: ${e.message}`); }
}
console.log(`${times} runs, ${done} steps done, ${bad} bad`);
process.exit(bad ? 1 : 0);

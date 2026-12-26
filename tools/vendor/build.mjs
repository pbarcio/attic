// Puts the libraries into web/vendor, each as one compressed file, with their licenses.
import { build } from 'esbuild';
import { gzipSync } from 'node:zlib';
import { readFileSync, writeFileSync, mkdirSync, existsSync, readdirSync } from 'node:fs';

const out = process.argv[2];
mkdirSync(out, { recursive: true });
const pkg = (n) => JSON.parse(readFileSync(`node_modules/${n}/package.json`, 'utf8'));
const put = (name, text) => { const z = gzipSync(text, { level: 9, mtime: 0 }); writeFileSync(`${out}/${name}.gz`, z); console.log(name, `${text.length >> 10} KB, ${z.length >> 10} KB packed`); };

const one = async (name, entry, more = {}) => {
  const r = await build({ bundle: true, minify: true, format: 'esm', target: 'es2022', legalComments: 'none', write: false, metafile: true, ...(entry.includes('\n') ? { stdin: { contents: entry, resolveDir: '.' } } : { entryPoints: [entry] }), ...more });
  put(name, Buffer.from(r.outputFiles[0].contents));
  return Object.keys(r.metafile.inputs);
};
// The editor writes the whole text of a paragraph anew when a letter of it changes, and that moves the cursor away for a moment. An iPhone
// looks around the cursor again then, and a key that is pressed meanwhile gets lost. So only the letters that differ are written, with the
// words they belong to if the cursor isn't in them: or a half word that was marked as wrong stays marked when the rest of it comes.
const few = { name: 'few', setup(b) {
  b.onLoad({ filter: /prosemirror-view[\\/]dist[\\/]index\.js$/ }, ({ path }) => {
    const was = readFileSync(path, 'utf8').split('this.nodeDOM.nodeValue = node.text;');
    if (was.length !== 2) throw new Error('prosemirror-view writes its text in another way now');
    return { loader: 'js', contents: `${was.join('few(this.nodeDOM, node.text);')}
function few(dom, now) {
  const was = dom.nodeValue, short = Math.min(was.length, now.length);
  let a = 0, z = 0;
  while (a < short && was.charCodeAt(a) === now.charCodeAt(a)) a++;
  while (z < short - a && was.charCodeAt(was.length - 1 - z) === now.charCodeAt(now.length - 1 - z)) z++;
  const sel = dom.ownerDocument.getSelection(), here = [[sel?.anchorNode, sel?.anchorOffset], [sel?.focusNode, sel?.focusOffset]].filter(([n]) => n === dom).map(([, i]) => i);
  let from = a, to = was.length - z;
  while (from > 0 && !/\\s/.test(was[from - 1])) from--;
  while (to < was.length && !/\\s/.test(was[to])) to++;
  if (here.some((i) => i > from && i <= a)) from = a;
  if (here.some((i) => i > from && i <= to)) to = was.length - z;
  dom.replaceData(from, to - from, now.slice(from, now.length - (was.length - to)));
}
` };
  });
} };
const used = [
  ...await one('prose.js', 'prose.js', { plugins: [few] }),
  ...await one('math.js', "import temml from 'temml';\nexport default temml;\n"),
  ...await one('mermaid.js', "import mermaid from 'mermaid';\nglobalThis.mermaid = mermaid;\n", { format: 'iife' }),
];
const names = [...new Set(used.map((f) => /.*node_modules\/((?:@[^/]+\/)?[^/]+)\//.exec(f)?.[1]).filter(Boolean))].sort();
let text = 'What is in the files of this folder, and its licenses.\nMade by tools/vendor/build.sh.\n';
for (const n of names) {
  const dir = `node_modules/${n}`, file = existsSync(dir) && readdirSync(dir).find((f) => /^(licen[sc]e|copying)/i.test(f));
  const p = pkg(n);
  text += `\n${'='.repeat(80)}\n${n} ${p.version} (${typeof p.license === 'string' ? p.license : p.license?.type || p.licenses?.[0]?.type || '?'})\n\n${file ? readFileSync(`${dir}/${file}`, 'utf8').trim() : p.repository?.url || p.homepage || ''}\n`;
}
writeFileSync(`${out}/LICENSES.txt`, text);
console.log(names.length, 'packages', names.map((n) => pkg(n).license).filter((l, i, a) => a.indexOf(l) === i));

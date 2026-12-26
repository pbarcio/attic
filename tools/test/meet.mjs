// Checks web/meet.js: several people write on one page at random, over lines of random speed. node tools/test/meet.mjs [how often] [seed]
import { readFileSync, writeFileSync, mkdtempSync } from 'node:fs';
import { gunzipSync } from 'node:zlib';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
const web = join(import.meta.dirname, '../../web'), dir = mkdtempSync(join(tmpdir(), 'meet-'));
writeFileSync(join(dir, 'prose.mjs'), gunzipSync(readFileSync(join(web, 'vendor/prose.js.gz'))));
for (const f of ['markdown', 'meet']) writeFileSync(join(dir, `${f}.mjs`), readFileSync(join(web, `${f}.js`), 'utf8').replace(/'\/vendor\/prose.js'/, "'./prose.mjs'").replace(/'\.\/(\w+)\.js'/g, "'./$1.mjs'"));
const P = await import(join(dir, 'prose.mjs')), { read, write, schema, alike } = await import(join(dir, 'markdown.mjs')), M = await import(join(dir, 'meet.mjs'));
const N = schema.nodes, times = +process.argv[2] || 300, first = +process.argv[3] || 1;
let seed = 1, bad = 0;
const rnd = (n) => { seed = (seed * 1103515245 + 12345) & 0x7fffffff; return Math.floor(seed / 0x7fffffff * n) % n; };
const TEXT = '---\nicon: x\ntags: [a]\n---\n\n# One\nRight below, with *stars* and _lines_.\n\n* odd\n* list\n   * deep\n\n\nTwo empty lines above\n\n1) a\n2) b\n\n| a | b |\n|---|:-:|\n| c | d |\n\n> quote\n> goes on\n\n```js\ncode\n```\n\n## Two\n\nEnd   \n\n- [ ] do\n- [x] done\n';
let token = 0, others = 0;
const killed = new Set();
let wide = false; // two words at once are taken away: what somebody is writing between them just then stays, but may be torn apart

class One {
  constructor(name, text, line) { this.name = name; this.line = line; this.page = read(text); this.state = P.EditorState.create({ doc: this.page.doc, plugins: [M.meeting(), P.history()] }); this.inbox = []; this.known = { doc: this.page.doc, since: [] }; this.wrote = []; }
  go(tr) { this.state = this.state.apply(tr); const { doc, mine } = M.at(this.state); let d = doc; for (const x of mine) d = x.step.apply(d).doc; if (!d.eq(this.state.doc)) throw new Error('what is known and what is mine isn’t the page'); this.state.doc.check(); }
  spot() { const all = []; this.state.doc.descendants((n, p) => { if (n.isTextblock) all.push([p + 1, n.content.size, n]); }); return all[rnd(all.length)]; }
  write(calm) {
    const { state } = this, [pos, size, inside] = this.spot(), { tr } = state, i = rnd(state.doc.childCount), start = state.doc.resolve(0).posAtIndex(i), block = state.doc.child(i);
    const word = () => { const w = `w${token++}`; this.wrote.push(w); return w; };
    switch (rnd(calm ? 4 : 12)) {
      case 0: case 1: case 2: { const gaps = [0, size, ...[...inside.textBetween(0, size, '', '#').matchAll(/ /g)].map((x) => x.index + 1)], at = pos + gaps[rnd(gaps.length)]; tr.insertText(at === pos + size ? ` ${word()} ` : `${word()} `, at); if (rnd(2)) tr.setSelection(P.TextSelection.near(tr.doc.resolve(at + 1))); break; }
      case 3: tr.insert(start, rnd(2) ? N.paragraph.create(null, schema.text(word())) : N.heading.create({ level: 2 }, schema.text(word()))); break;
      case 4: if (size > 2) { const a = pos + rnd(size - 1); tr.delete(a, Math.min(pos + size, a + 1 + rnd(4))); } break;
      case 5: if (state.doc.childCount > 3) tr.delete(start, start + block.nodeSize); break;
      case 6: { const at = pos + rnd(size + 1); if (state.doc.resolve(at).parent.type === N.paragraph && state.doc.resolve(at).depth === 1) tr.split(at); break; }
      case 7: if (size > 1) tr.addMark(pos, pos + 1 + rnd(size - 1), schema.marks.strong.create()); break;
      case 8: if (block.type === N.heading) tr.setNodeAttribute(start, 'level', 1 + rnd(6)); break;
      case 9: { const j = rnd(state.doc.childCount); if (i !== j) { tr.delete(start, start + block.nodeSize); tr.insert(tr.mapping.map(state.doc.resolve(0).posAtIndex(j)), block); } break; } // moved
      case 10: P.undo(state, (t) => this.go(t)); return;
      default: { const items = []; state.doc.descendants((n, p) => { if (n.type === N.item && n.attrs.done !== null) items.push([p, n]); }); if (items.length) { const [p, n] = items[rnd(items.length)]; tr.setNodeAttribute(p, 'done', !n.attrs.done); } }
    }
    if (tr.docChanged) this.go(tr);
  }
  /** Letter by letter, as somebody writes: new words, others instead of one or two that are there, and words taken away. */
  letters() {
    const { state } = this, letter = (tr) => { const [c] = this.left; this.left = this.left.slice(1); this.go(tr.insertText(c)); };
    if (this.left) { letter(state.tr); return; }
    const [pos, size, inside] = this.spot(), text = inside.textBetween(0, size, '', '#'), found = [...text.matchAll(/w\d+z(?: (?=w\d+z)|)/g)], word = `w${token++}z`, what = rnd(5);
    if (what < 3 || !found.length) {
      const gaps = [0, size, ...[...text.matchAll(/ /g)].map((x) => x.index + 1)];
      this.wrote.push(word); this.left = `${word} `; letter(state.tr.setSelection(P.TextSelection.create(state.doc, pos + gaps[rnd(gaps.length)]))); return;
    }
    const i = rnd(found.length), a = found[i], b = wide && a[0].endsWith(' ') && rnd(2) ? found[i + 1] : a, from = pos + a.index, to = pos + b.index + b[0].trimEnd().length;
    for (const x of a === b ? [a] : [a, b]) killed.add(x[0].trim());
    if (what === 3) { this.go(state.tr.delete(from, to)); return; }
    this.wrote.push(word); this.left = word; letter(state.tr.setSelection(P.TextSelection.create(state.doc, from, to)));
  }
  send() { const { v, mine } = M.at(this.state); if (mine.length) this.line.take(this.name, v, mine.map((x) => JSON.parse(JSON.stringify(x.step.toJSON())))); }
  listen() {
    const m = this.inbox.shift();
    if (!m) return;
    if ('saved' in m) { this.known = { doc: this.doc(m.saved), since: this.known.since.filter((x) => x.v > m.saved) }; const now = M.at(this.state); if (now.v === m.saved && write(now.doc, this.page) !== m.text) { others++; M.adopt(this.page, now.doc, read(m.text)); } return; }
    if (m.by !== this.name) { const { steps } = M.sane(M.at(this.state).doc, m.steps); if (JSON.stringify(steps) !== JSON.stringify(m.steps)) throw new Error(`an honest step was left out: ${JSON.stringify(m.steps)}`); }
    const list = M.heard(schema, m.steps).map((step) => ({ step, by: m.by })), { v } = M.at(this.state), { tr, steps } = M.hear(this.state, list, this.name);
    this.go(tr);
    steps.forEach((step, i) => this.known.since.push({ v: v + i + 1, step }));
  }
  /** The page as it was known at version v. */
  doc(v) { let { doc } = this.known; for (const x of this.known.since) if (x.v <= v) doc = x.step.apply(doc).doc; return doc; }
  save() { const { v, mine } = M.at(this.state); if (mine.length || v !== this.line.v) return; const text = write(this.state.doc, this.page); this.line.save(v, text); }
  /** The file was changed by something else. */
  outside(text) { const { v, mine } = M.at(this.state), now = read(text), before = read(this.line.text).doc, all = [...M.between(before, this.known.doc).steps, ...this.known.since.map((x) => x.step), ...mine.map((x) => x.step)], tr = M.bring(this.state.tr, all, before, now.doc); if (tr.docChanged) this.go(tr); M.adopt(this.page, this.state.doc, now); return v; }
  text() { return write(this.state.doc, this.page); }
}
class Line {
  constructor(text) { this.text = text; this.v = 0; this.all = []; this.savedV = 0; }
  take(by, v, steps) { if (v !== this.v) return; this.v += steps.length; this.tell({ steps, by }); }
  tell(m) { this.all.forEach((o) => o.inbox.push(m)); }
  save(v, text) { if (v < this.savedV) return; this.text = text; this.savedV = v; this.tell({ saved: v, text }); }
}
const quiet = (line, all) => { for (let i = 0; i < 100000 && all.some((o) => o.inbox.length || M.at(o.state).mine.length); i++) { for (const o of all) { while (o.inbox.length) o.listen(); o.send(); } } };
function same(what, all) {
  const [a] = all, t = a.text();
  for (const o of all) {
    if (!o.state.doc.eq(a.state.doc)) throw new Error(`${what}: ${o.name} has another page\n${JSON.stringify(a.state.doc.toJSON()).slice(0, 1500)}\n${JSON.stringify(o.state.doc.toJSON()).slice(0, 1500)}`);
  }
  const back = read(t);
  return { t, back };
}
const words = (all, t, what) => { for (const o of all) for (const w of o.wrote) if (!new RegExp(`${w}(?!\\d)`).test(t)) throw new Error(`${what}: ${w} of ${o.name} is gone`); };

for (let run = first; run < first + times; run++) {
  seed = run * 7919 + 13; token = 0;
  const calm = run % 3 === 0, line = new Line(TEXT), all = [...'ABC'].slice(0, 2 + rnd(2)).map((n) => new One(n, TEXT, line));
  line.all = all;
  try {
    for (let i = 0; i < 40 + rnd(80); i++) { const o = all[rnd(all.length)]; [() => o.write(calm), () => o.write(calm), () => o.send(), () => o.listen(), () => o.listen(), () => o.save()][rnd(6)](); }
    quiet(line, all);
    let { t } = same('writing', all);
    if (calm) words(all, t, 'writing');
    // saved: everybody writes it with the same letters, and what nobody touched is as it was
    all[0].save(); quiet(line, all);
    for (const o of all) if (o.text() !== line.text && !read(o.text()).doc.eq(read(line.text).doc)) throw new Error(`the letters of ${o.name} are others\n${JSON.stringify(line.text)}\n${JSON.stringify(o.text())}`);
    if (line.text.startsWith('---\nicon: x\ntags: [a]\n---\n\n') !== true) throw new Error('the head');
    // another program changes the file while everybody goes on writing
    const lines = line.text.split('\n'), at = 6 + rnd(Math.max(1, lines.length - 6)), extra = `outside${run}`, torn = /^\|/.test(lines[at - 1]) && /^\|/.test(lines[at]) || /^\s+[-*] /.test(lines[at]); // the other program tears a table apart, or a list out of a list
    const next = [...lines.slice(0, at), '', extra, '', ...lines.slice(at)].join('\n');
    for (let i = 0; i < 12; i++) { const o = all[rnd(all.length)]; [() => o.write(calm), () => o.send(), () => o.listen()][rnd(3)](); }
    const before = all[0].text(); all[0].outside(next);
    quiet(line, all);
    ({ t } = same('outside', all));
    if (!t.includes(extra)) { if (calm && /^[^`|]*$/.test(lines.slice(Math.max(0, at - 3), at + 3).join('')) ) throw new Error(`${extra} is gone, line ${at}\n${t}`); }
    if (calm && !torn) try { words(all, t, 'outside'); } catch (e) { e.stack += `\n--- saved\n${lines.join('\n')}\n--- outside, line ${at}\n${next}\n--- mine\n${before}\n--- now\n${t}`; throw e; }
    all[0].save(); quiet(line, all);
    // one was away: the others go on in a new session, then it comes back with what it wrote meanwhile
    const away = all.pop(); line.all = all;
    for (let i = 0; i < 5; i++) away.write(calm);
    const new1 = new Line(line.text); 
    const rest = all.map((o) => { const n = new One(o.name, line.text, new1); n.wrote = o.wrote; return n; });
    new1.all = rest;
    for (let i = 0; i < 25; i++) { const o = rest[rnd(rest.length)]; [() => o.write(calm), () => o.send(), () => o.listen()][rnd(3)](); }
    quiet(new1, rest);
    // it gets the text the session began with, and all that was done since
    const x = read(new1.text), known = rest[0].state.doc;
    let d = x.doc; for (const s of rest[0].known.since) d = s.step.apply(d).doc;
    if (!d.eq(known)) throw new Error('what was done doesn’t lead to the page');
    away.line = new1; away.inbox = [];
    away.go(M.enter(away.state, d, new1.v).tr);
    away.known = { doc: d, since: [] };
    if (!M.at(away.state).doc.eq(d)) throw new Error('coming back: what is known is something else');
    new1.all = [...rest, away];
    quiet(new1, new1.all);
    ({ t } = same('coming back', new1.all));
    if (calm && !torn) words(new1.all, t, 'coming back');
  } catch (e) { if (bad++ < 5) console.log(`\nBAD run ${run}${calm ? ' (nothing deleted)' : ''}: ${e.stack.slice(0, 3500)}`); }
}
const whole = (all, what) => { if (wide) { const n = all.flatMap((o) => o.wrote).filter((w) => !killed.has(w)).length, have = all[0].text().match(/z/g)?.length || 0; if (have < n) throw new Error(`${what}: ${n - have} words are gone`); return; } for (const o of all) for (const w of o.wrote) { const n = o.text().split(w).length - 1; if (!killed.has(w) && n !== 1) throw new Error(`${what}: ${w} of ${o.name} is there ${n} times\n${o.text()}`); } };
for (let run = first; run < first + times; run++) {
  seed = run * 104729 + 7; token = 0; killed.clear(); wide = run % 5 === 0;
  const line = new Line(TEXT), all = [...'ABC'].slice(0, 2 + rnd(2)).map((n) => new One(n, TEXT, line)), slow = 1 + rnd(12);
  line.all = all;
  try {
    for (let i = 0; i < 150 + rnd(150); i++) { const o = all[rnd(all.length)]; if (rnd(slow + 2) < slow) o.letters(); else [() => o.send(), () => o.listen(), () => o.listen()][rnd(3)](); }
    for (const o of all) while (o.left) o.letters();
    quiet(line, all);
    same('letters', all); whole(all, 'letters');
    for (const o of all) { let n = 0; while (P.undo(o.state, (t) => o.go(t)) && n++ < 40); } // undo of what is somewhere else by now
    quiet(line, all); same('letters, undone', all);
  } catch (e) { if (bad++ < 5) console.log(`\nBAD letters ${run}: ${e.stack.slice(0, 2500)}`); }
}
{ // two write another word in the same place
  const text = 'It is hot today.\n', line = new Line(text), [a, b] = line.all = [new One('A', text, line), new One('B', text, line)];
  for (const [o, w] of [[a, 'cold'], [b, 'warm']]) { o.go(o.state.tr.setSelection(P.TextSelection.create(o.state.doc, 7, 10))); for (const c of w) o.go(o.state.tr.insertText(c)); }
  a.send(); quiet(line, [a, b]);
  if (a.text() !== 'It is coldwarm today.\n' || b.text() !== a.text()) { bad++; console.log('BAD the same word', a.text(), b.text()); }
  P.undo(b.state, (t) => b.go(t)); quiet(line, [a, b]);
  if (a.text() !== 'It is cold today.\n' && a.text() !== 'It is coldhot today.\n') { bad++; console.log('BAD the same word, undone', a.text()); }
}
{ // from one page to another
  const a = read(TEXT).doc, b = read(TEXT.replace('Right below', 'Just below').replace('| c | d |', '| c | e |').replace('## Two', '### Two')).doc, t = M.between(a, b);
  const size = t.steps.reduce((n, s) => n + s.slice.size, 0);
  if (!t.doc.eq(b) || t.steps.length !== 3 || size > 40) { bad++; console.log('BAD between', t.steps.length, size); }
}
for (const [mine, theirs, want] of [ // one writes it as text, and a sign has no end yet
  ['# One **ou\n\ntwo \n', (t) => t.insertText('X ', 1), '# X One **ou\n\ntwo \n'],
  ['Go on \n\n* a\n* [b](\n', (t) => t.insertText(' there', 3), 'Go there on \n\n* a\n* [b](\n'],
  ['one\n* two \\* _x\n* three\n', (t) => t.insertText('and ', 8), 'one\n* and two \\* _x\n* three\n'],
]) {
  const page = read(mine), state = P.EditorState.create({ doc: page.doc }), { doc } = theirs(state.tr);
  M.keep(page, page.doc, doc, true);
  if (write(doc, page) !== want) { bad++; console.log('BAD keep', JSON.stringify(write(doc, page)), JSON.stringify(want)); }
}
console.log(`${times} runs, ${bad} bad; letters taken over ${others} times`);
process.exit(bad ? 1 : 0);

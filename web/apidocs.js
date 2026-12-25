// The reference in the help: every address and every tool, out of /api/openapi.json, with examples, and with "Try it".
import { h, icon, get, act, copyText, size, spinner } from './lib.js';
import { colors } from './code.js';
import { to } from './app.js';

let doc = null;
const load = async () => { doc ??= await get('/api/openapi.json'); return doc; };
const MAY = { look: ['look', 'A key that may look is enough'], change: ['change', 'The key has to be allowed to change things'], share: ['share', 'The key has to be allowed to make links'] };

/** `code` and [links](#listFiles) in a text. */
const said = (text) => text.split(/(`[^`]+`|\[[^\]]+\]\([^)]+\))/).map((x) => {
  const [, name, at] = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(x) || [];
  if (at) return h('a', { href: at[0] === '#' ? to('help', 'reference', at.slice(1)) : to('help', at.replace(/\.md$/, '')), onclick: (e) => { if (at[0] === '#' && show(at.slice(1))) e.preventDefault(); } }, name);
  return x[0] === '`' && x.length > 2 ? h('code', x.slice(1, -1)) : x;
});
const paint = (text, lang) => {
  const out = [];
  let at = 0;
  for (const [a, b, k] of colors(text, lang)) { if (a < at) continue; out.push(text.slice(at, a), h(`span.c-${k}`, text.slice(a, b))); at = b; }
  return h('code', out, text.slice(at));
};
const snippet = (text, lang) => h('div.snip', h('button.icon-btn', { type: 'button', title: 'Copy', 'aria-label': 'Copy', onclick: act(() => copyText(text)) }, icon('copy')), h('pre', { tabindex: '0' }, paint(text, lang)));
const nice = (v) => JSON.stringify(v, null, 2);

// ---- what goes in and comes out

const refOf = (s) => (s.$ref || s.items?.$ref || '').split('/').pop();
function kindOf(s) {
  if (s.type === 'array') return `list of ${s.items.$ref ? refOf(s) : { string: 'texts', integer: 'numbers', object: 'objects' }[s.items.type]}`;
  return s.$ref ? refOf(s) : s.enum ? s.enum.join(' or ') : s.format === 'unix-time' ? 'time' : s.format === 'int64' ? 'number of bytes' : s.format === 'binary' ? 'a file' : { string: 'text', integer: 'number', boolean: 'true or false', object: 'object' }[s.type];
}
const field = (name, s, need, more = {}, deep = 0) => {
  const of = refOf(s), inner = of && deep < 2 && doc.components.schemas[of];
  return h('div.f', h('div.f-name', h('code', name), need && h('span.need', 'needed')), h('div.f-what', h('small', kindOf(s), more.in === 'header' && ' · header', more.in === 'path' && ' · in the address'), h('p', said(more.description || s.description || inner?.description || '')),
    inner && h('details.more', h('summary', `What is in ${/^[AEIOU]/.test(of) ? 'an' : 'a'} ${of}`), fields(inner, deep + 1))));
};
const fields = (s, deep = 0, needs = true) => h('div.fs', Object.entries(s.properties).map(([k, v]) => field(k, v, needs && deep === 0 && s.required?.includes(k), {}, deep)));

// ---- examples

const py = (v, pad = '') => {
  if (Array.isArray(v)) return `[${v.map((x) => py(x, pad)).join(', ')}]`;
  if (v && typeof v === 'object') { const l = Object.entries(v).map(([k, x]) => `${JSON.stringify(k)}: ${py(x, `${pad}    `)}`); return l.join(', ').length < 64 ? `{${l.join(', ')}}` : `{\n${l.map((x) => `${pad}    ${x},`).join('\n')}\n${pad}}`; }
  return v === true ? 'True' : v === false ? 'False' : v === null ? 'None' : JSON.stringify(v);
};
/** An address with what an example puts into it: [address without the question, { what comes after the "?" }] */
function filled(o) {
  const q = {};
  let path = o.path;
  for (const p of o.op.parameters || []) {
    if (p.in === 'path') path = path.replace(`{${p.name}}`, p.example ?? '1');
    else if (p.in === 'query' && p.required || p.example !== undefined && p.in === 'query') q[p.name] = Array.isArray(p.example) ? p.example[0] : p.example ?? '';
  }
  return [path, q];
}
function examples(o) {
  const at = location.origin, [path, q] = filled(o), query = new URLSearchParams(q).toString().replaceAll('%2F', '/').replaceAll('+', '%20'), url = `${at}${path}${query ? `?${query}` : ''}`;
  const c = o.op.requestBody?.content || {}, body = c['application/json']?.example, bytes = c['application/octet-stream'], M = o.method.toUpperCase(), key = !o.op.security, visitor = o.path.startsWith('/api/s/'), file = Object.keys(o.op.responses['200'].content)[0] !== 'application/json';
  const curl = ['curl', !['GET', ...(body && M === 'POST' ? ['POST'] : []), ...(bytes ? ['PUT'] : [])].includes(M) && `-X ${M}`, visitor && '-c jar -b jar', key && '-H "Authorization: Bearer attic_…"', body && '-H "Content-Type: application/json"', bytes && '-T the-file', file && '-O -J'].filter(Boolean).join(' ');
  const text = body && JSON.stringify(body).replaceAll("'", "'\\''"), who = visitor ? 'attic' : 'requests';
  const args = [key && 'headers={"Authorization": "Bearer attic_…"}', Object.keys(q).length && `params=${py(q, '    ')}`, body && `json=${py(body, '    ')}`, bytes && 'data=open("the-file", "rb")', 'timeout=60'].filter(Boolean);
  return [['curl', 'bash', `${curl} \\\n  ${body ? `-d '${text}' \\\n  ` : ''}"${url}"`],
    ['Python', 'python', `import requests\n\n${visitor ? 'attic = requests.Session()  # it keeps the cookie\n' : ''}r = ${who}.${o.method}(\n    "${at}${path}",\n${args.map((a) => `    ${a},`).join('\n')}\n)\nr.raise_for_status()\n${file ? 'open("the-file", "wb").write(r.content)' : 'print(r.json())'}`],
    ['JavaScript', 'js', `const res = await fetch("${url}", {\n${[M !== 'GET' && `  method: "${M}",`, (key || body) && `  headers: { ${[key && 'Authorization: "Bearer attic_…"', body && '"Content-Type": "application/json"'].filter(Boolean).join(', ')} },`, body && `  body: JSON.stringify(${nice(body).replaceAll('\n', '\n  ')}),`, bytes && '  body: file,'].filter(Boolean).join('\n')}\n});\nif (!res.ok) throw new Error((await res.json()).error);\nconst answer = await res.${file ? 'blob' : 'json'}();`]];
}
let lang = 0; // whichever was looked at last is shown everywhere
function code(list) {
  const box = h('div'), seg = h('div.seg.small', { role: 'group', 'aria-label': 'Language' });
  const draw = () => { const n = Math.min(lang, list.length - 1); seg.replaceChildren(...list.map(([name], i) => h('button', { type: 'button', class: i === n ? 'on' : '', 'aria-pressed': String(i === n), onclick: () => { lang = i; dispatchEvent(new Event('attic:lang')); } }, name))); box.replaceChildren(snippet(list[n][2], list[n][1])); };
  draw();
  addEventListener('attic:lang', function again() { if (box.isConnected) draw(); else removeEventListener('attic:lang', again); });
  return h('div.codes', seg, box);
}

// ---- trying it out

const as = { key: '' };
/** Who asks: whoever is signed in here, or a key. */
function whoAsks() {
  const input = h('input', { placeholder: 'attic_…', autocomplete: 'off', spellcheck: 'false', autocapitalize: 'none', 'aria-label': 'Key', value: as.key, hidden: !as.key, oninput: () => { as.key = input.value.trim(); } });
  const set = (k) => { me.classList.toggle('on', !k); key.classList.toggle('on', k); input.hidden = !k; if (k) input.focus(); else { as.key = ''; input.value = ''; } };
  const me = h('button', { type: 'button', class: as.key ? '' : 'on', onclick: () => set(false) }, 'As yourself'), key = h('button', { type: 'button', class: as.key ? 'on' : '', onclick: () => set(true) }, 'With a key');
  return h('div.who', h('span', '“Try it” asks'), h('div.seg.small', me, key), input);
}
async function answerOf(res, ms) {
  const kind = (res.headers.get('Content-Type') || '').split(';')[0], b = await res.blob(), line = h('div.got', h('b', { class: res.ok ? 'good' : 'bad' }, String(res.status)), h('span', `${size(b.size)} · ${ms} ms`), kind && h('span', kind));
  if (kind === 'application/json') { let t = await b.text(); try { t = nice(JSON.parse(t)); } catch { /* as it is */ } return [line, t.length > 60000 ? snippet(`${t.slice(0, 60000)}\n…`, 'text') : snippet(t, 'json')]; }
  if (/^image\/(png|webp|jpeg|gif)$/.test(kind)) { const url = URL.createObjectURL(b); return [line, h('img.got-pic', { src: url, alt: 'What came back', onload: () => URL.revokeObjectURL(url) })]; }
  if (kind.startsWith('text/')) return [line, snippet((await b.text()).slice(0, 60000), 'text')];
  const url = URL.createObjectURL(b), name = /filename="?([^";]+)/.exec(res.headers.get('Content-Disposition') || '')?.[1] || 'attic-file';
  return [line, b.size > 0 && h('a.btn.ghost', { href: url, download: name }, icon('down'), 'Save it')];
}
function tryIt(o) {
  const inputs = (o.op.parameters || []).map((p) => { const i = h('input', { autocomplete: 'off', spellcheck: 'false', autocapitalize: 'none', placeholder: p.example === undefined ? '' : String(p.example), value: p.name === 'space' ? 'mine' : '' }); return [p, i]; });
  const c = o.op.requestBody?.content || {}, body = c['application/json'] && h('textarea', { rows: String(Math.min(16, nice(c['application/json'].example).split('\n').length + 1)), spellcheck: 'false', 'aria-label': 'Body' }), file = c['application/octet-stream'] && h('input', { type: 'file', 'aria-label': 'File' });
  if (body) body.value = nice(c['application/json'].example);
  const out = h('div.out', { 'aria-live': 'polite' }), M = o.method.toUpperCase();
  const send = async () => {
    out.replaceChildren(spinner());
    let path = o.path;
    const q = new URLSearchParams(), headers = body ? { 'Content-Type': 'application/json' } : {};
    for (const [p, i] of inputs) {
      if (p.in === 'path') path = path.replace(`{${p.name}}`, encodeURIComponent(i.value.trim()));
      else if (i.value && p.in === 'header') headers[p.name] = i.value.trim();
      else if (i.value || p.required) q.append(p.name, i.value);
    }
    if (as.key) headers.Authorization = `Bearer ${as.key}`;
    const from = performance.now();
    try {
      const res = await fetch(`${path}${q.size ? `?${q}` : ''}`, { method: M, headers, credentials: as.key ? 'omit' : 'same-origin', body: body ? body.value : file ? file.files[0] || new Blob([]) : undefined });
      out.replaceChildren(...(await answerOf(res, Math.round(performance.now() - from))).filter(Boolean));
    } catch { out.replaceChildren(h('p.wrong', 'Attic didn’t answer.')); }
  };
  return h('form.try', { onsubmit: (e) => { e.preventDefault(); act(send)({ currentTarget: e.submitter }); } }, inputs.map(([p, i]) => h('label.field', h('span', p.name, p.required && h('i', ' needed')), i)), body && h('label.field', h('span', 'Body'), body), file && h('label.field', h('span', 'File'), file),
    M !== 'GET' && !o.quiet && h('p.dialog-text', 'This isn’t a rehearsal: it happens in your Attic.'), h('button.btn.primary', { type: 'submit' }, 'Send'), out);
}

// ---- one address, one tool

function card(id, head, fill) {
  const inside = h('div.op-in'), el = h('details.op', { id: `op-${id}`, ontoggle: () => { if (el.open && !inside.firstChild) inside.append(...fill().filter(Boolean)); } }, h('summary', head, icon('chev')), inside);
  return el;
}
const trying = (o) => { const box = h('div'); const b = h('button.btn.ghost', { type: 'button', onclick: () => { b.hidden = true; box.append(tryIt(o)); } }, icon('play'), 'Try it'); return h('div.trying', b, box); };
const block = (title, ...kids) => [h('h4', title), ...kids];
function address(o) {
  const { op } = o, may = MAY[op['x-may']];
  return card(op.operationId, [h(`span.verb.${o.method}`, o.method.toUpperCase()), h('code.path', o.path.split(/(\{\w+\})/).map((x) => (x[0] === '{' ? h('i', x) : x))), h('span.what', op.summary), may ? h('span.badge', { title: may[1] }, may[0], op['x-whole'] && ' *') : h('span.badge.ok', 'no key')], () => {
    const body = op.requestBody?.content['application/json'], bytes = op.requestBody?.content['application/octet-stream'], got = op.responses['200'].content, answer = got['application/json'], wrong = Object.entries(op.responses).filter(([s]) => s !== '200');
    return [h('div.op-text', op.description && op.description.split('\n\n').map((p) => h('p', said(p)))),
      h('div.op-cols', h('div', op.parameters && block('In the address', h('div.fs', op.parameters.map((p) => field(p.name, p.schema, p.required, p)))), body && block('Body, as JSON', fields(body.schema)), bytes && block('Body', h('p', `${op.requestBody.description}, as it is.`)),
        block('Answer', answer ? answer.schema.properties ? fields(answer.schema, 0, false) : h('p', 'An empty object: it worked.') : h('p', 'The file itself, ', h('code', Object.keys(got)[0]), '.')),
        wrong.length > 0 && block('When something goes wrong', h('div.fs', wrong.flatMap(([s, r]) => r.description.split('\n').map((l) => { const [, w, t] = /^`(\w+)`: (.*)$/.exec(l); return h('div.f', h('div.f-name', h('code', w), h('span.status', s)), h('div.f-what', h('p', t))); }))))),
      h('div', block('Example', code(examples(o))), answer?.example && Object.keys(answer.example).length > 0 && block('What comes back', snippet(nice(answer.example), 'json')), trying(o)))];
  });
}
function tool(t) {
  const likes = { query: 'tomatoes', space: 'mine', path: { list_folder: 'House/Bills', read_file: 'Reports/notes.txt', write_file: 'Reports/notes.txt', new_folder: 'Reports', move: 'Reports/notes.txt' }[t.name] || 'Documents/House/Garden.md', folder: 'Documents/House', title: { share: 'Holiday photos' }[t.name] || 'Garden', text: 'Plant the tomatoes.\n', old: 'the tomatoes', new: 'the beans', rev: '5891b5b522d5df086d0f', name: '2027', to_space: 'mine', to_folder: 'Archive', paths: ['Reports/2024.pdf'], days: 7 };
  const args = Object.fromEntries((t.inputSchema.required || []).map((k) => [k, likes[k]])), question = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: t.name, arguments: args } }, may = MAY[t.may];
  const o = { method: 'post', path: '/mcp', quiet: t.may === 'look', op: { requestBody: { content: { 'application/json': { example: question } } }, responses: { 200: { content: { 'application/json': {} } } } } };
  return card(t.name, [h('code.path.tool', t.name), h('span.what', t.description.split(/(?<=\.) /)[0]), h('span.badge', { title: may[1] }, may[0])], () => [h('div.op-text', h('p', t.description)),
    h('div.op-cols', h('div', block('What it takes', Object.keys(t.inputSchema.properties).length ? fields(t.inputSchema) : h('p', 'Nothing.'))), h('div', block('Example', code(examples(o))), trying(o)))]);
}

/** Opens one of the cards and goes there. */
function show(id) {
  const el = document.getElementById(`op-${id}`);
  if (!el) return false;
  el.hidden = false; el.open = true;
  requestAnimationFrame(() => scrollTo({ top: el.getBoundingClientRect().top + scrollY - 90, behavior: 'smooth' }));
  if (location.hash !== to('help', el.dataset.page, id)) history.replaceState(null, '', to('help', el.dataset.page, id));
  return true;
}

/** A page of cards: { el, toc }. groups: [title, text, [[id, name, words to find it by, card]]] */
function cards(page, groups, part, hint) {
  const none = h('p.dialog-text', { hidden: true }, 'Nothing here is called that.'), toc = [], parts = [];
  for (const [title, about, list] of groups) {
    const head = h('h2', title), sec = h('section.ops', head, about && h('p.about', said(about)), list.map((x) => { x[3].dataset.page = page; x[3].addEventListener('toggle', () => { if (x[3].open) history.replaceState(null, '', to('help', page, x[0])); }); return x[3]; }));
    const top = h('button', { style: { '--in': 0 }, onclick: () => head.scrollIntoView({ block: 'start', behavior: 'smooth' }) }, title), lines = list.map(([id, name]) => h('button', { style: { '--in': 1 }, onclick: () => show(id) }, name));
    toc.push(top, ...lines); parts.push([sec, top, list, lines]);
  }
  const find = h('input', { type: 'search', placeholder: hint, 'aria-label': hint, autocomplete: 'off', spellcheck: 'false', oninput: () => {
    const words = find.value.toLowerCase().split(/\s+/).filter(Boolean);
    let any = false;
    for (const [sec, top, list, lines] of parts) {
      let some = false;
      list.forEach(([, , text, el], i) => { const hit = words.every((w) => text.includes(w)); el.hidden = lines[i].hidden = !hit; some ||= hit; });
      sec.hidden = top.hidden = !some; any ||= some;
    }
    none.hidden = any;
  } });
  if (part) setTimeout(() => show(part), 60);
  return { el: h('div.reference', h('div.ref-bar', find, whoAsks()), parts.map(([sec]) => sec), none), toc: [h('b', 'On this page'), toc] };
}

export async function reference(part) {
  const d = await load(), all = Object.entries(d.paths).flatMap(([path, l]) => Object.entries(l).map(([method, op]) => ({ path, method, op })));
  const page = cards('reference', d.tags.map((t) => [t.name, t.description, all.filter((o) => o.op.tags[0] === t.name).map((o) => [o.op.operationId, o.op.summary, `${o.method} ${o.path} ${o.op.operationId} ${o.op.summary} ${o.op.description || ''}`.toLowerCase(), address(o)])]), part, 'Find an address');
  page.el.append(h('section.ops', h('h2', 'What a key can’t do'), h('p.about', 'These addresses are there for the website and the app, and say no to a key.'), d['x-only-people'].map((o) => h('div.f', h('div.f-what', h('p', h('b', o.about)), h('p', o.addresses.flatMap((a) => [h('code', a.endsWith('/') ? `${a}…` : a), ' '])))))));
  return page;
}
export async function mcp(part) {
  const d = await load(), of = (may) => d['x-mcp-tools'].filter((t) => t.may === may).map((t) => [t.name, t.name, `${t.name} ${t.description}`.toLowerCase(), tool(t)]);
  return cards('mcp', [['Tools for looking', 'A key that may look has these.', of('look')], ['Tools for writing', 'These need a key that may change things. What they replace stays as an earlier version, and what they throw away is in the trash for 30 days.', of('change')], ['Tools for sharing', 'Only for a key that may make links.', of('share')]], part, 'Find a tool');
}

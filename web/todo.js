// What is to do: the boxes of all checklists in one place. They stay in their pages, and are ticked there.
import { h, icon, get, put, post, act, oops, toast, empty, many, brief, remember } from './lib.js';
import { to, show } from './app.js';
import { isWith } from './files.js';

const iso = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
const inDays = (n) => { const d = new Date(); return new Date(d.getFullYear(), d.getMonth(), d.getDate() + n); };
const away = (due) => Math.round((new Date(`${due}T00:00`) - inDays(0)) / 864e5);
/** A day as people say it. */
function day(due) {
  const n = away(due), d = new Date(`${due}T00:00`);
  if (n >= -1 && n <= 1) return ['Yesterday', 'Today', 'Tomorrow'][n + 1];
  return d.toLocaleDateString([], n > 0 && n < 7 ? { weekday: 'long' } : { month: 'short', day: 'numeric', ...(d.getFullYear() !== new Date().getFullYear() && { year: 'numeric' }) });
}
const titleOf = (path) => path.split('/').pop().replace(/\.md$/i, '');
/** The date is beside it already. */
const says = (t) => (t.due && t.text.replace(new RegExp(`\\s*\\(?\\s*(?:@|📅|\\b(?:due|by|until|on)\\b:?)?\\s*${t.due}\\s*\\)?`, 'iu'), ' ').replace(/\s+([.,;:!?])/g, '$1').replace(/\s+/g, ' ').trim()) || t.text;

/** One box. where: it says on which page it is. after(done) is called when it has been ticked, or not after all. */
function line(t, { where, after }) {
  const box = h('input', { type: 'checkbox', 'aria-label': `Done: ${says(t)}` }), row = h('div.todo', h('label', box),
    h('a', { href: to('page', t.space, t.path, { todo: t.n }) }, h('b', says(t)), (where || t.under) && h('small', [where && `${t.icon ? `${t.icon} ` : ''}${titleOf(t.path)}`, t.under].filter(Boolean).join(' › '))),
    t.due && h('span.due', { class: away(t.due) < 0 ? 'late' : away(t.due) === 0 ? 'now' : '', title: t.due }, day(t.due)));
  const tick = async (done) => {
    box.checked = done;
    row.classList.toggle('done', done);
    box.disabled = true;
    try {
      t.n = (await put('/api/tasks', { space: t.space, path: t.path, n: t.n, text: t.text, done })).n;
      after?.(done);
      toast(done ? `Done: “${brief(says(t), 50)}”` : `“${brief(says(t), 50)}” is open again`, { undo: () => tick(!done) });
    } catch (e) { box.checked = !done; row.classList.toggle('done', !done); oops(e); } finally { box.disabled = false; }
  };
  box.addEventListener('change', () => tick(box.checked));
  return row;
}

/** What is due in the next days, for the first page. */
export async function soon() {
  const { items } = await get(`/api/tasks?before=${iso(inDays(8))}`);
  return items.length > 0 && h('section.section', h('div.row-head', h('h2', 'To do'), h('a', { href: to('todo') }, items.length > 5 ? `All, and ${items.length - 5} more that are due` : 'All')), h('div.panel', items.slice(0, 5).map((t) => line(t, { where: true }))));
}

export async function page() {
  const { items, pages, more } = await get('/api/tasks'), side = (t) => (isWith(t.space) ? 'shared' : t.space), spaces = new Set(items.map(side)), only = spaces.size > 1 ? remember('todo') : null;
  const list = items.filter((t) => !['mine', 'shared'].includes(only) || side(t) === only), sums = h('p');
  let open = list.length;
  const count = () => { sums.textContent = open ? `${open.toLocaleString()} open on ${many(new Set(list.map((t) => `${t.space}/${t.path}`)).size, 'page')}${more ? '. Only the first ones are shown.' : ''}` : ''; };
  count();
  const after = (done) => { open += done ? -1 : 1; count(); };
  // something new
  const what = h('input', { placeholder: 'Something to do', 'aria-label': 'Something to do', maxlength: '500', autocomplete: 'off', enterkeyhint: 'done' }), until = h('input.none', { type: 'date', 'aria-label': 'Until when', title: 'Until when', oninput: () => until.classList.toggle('none', !until.value) });
  const form = h('form.todo-new', { onsubmit: async (e) => {
    e.preventDefault();
    if (!what.value.trim()) { what.focus(); return; }
    const b = form.querySelector('button');
    b.disabled = true;
    try { await post('/api/tasks', { space: 'mine', text: what.value, due: until.value }); toast('Written down on your page “To do”'); await show(); document.querySelector('.todo-new input')?.focus(); } catch (x) { oops(x); } finally { b.disabled = false; }
  } }, what, until, h('button.btn.primary', icon('plus'), h('span', 'Add')));
  const head = h('div.head', h('div', h('h1.same', 'To do'), sums), spaces.size > 1 && h('div.seg', [['all', 'All'], ['mine', 'My files'], ['shared', 'Shared']].map(([k, n]) => h('button', { class: (only || 'all') === k ? 'on' : '', onclick: () => { remember('todo', k); show().catch(oops); } }, n))));
  if (!list.length) return [head, form, empty('checks', 'Nothing is to do', 'Every box in your pages that isn’t ticked is collected here. To make one, write [ ] and a space on a page, or use the field above.')];
  const dated = list.filter((t) => t.due), groups = [['Overdue', (n) => n < 0], ['Today', (n) => n === 0], ['The next seven days', (n) => n > 0 && n <= 7], ['Later', (n) => n > 7]].map(([name, is]) => [name, dated.filter((t) => is(away(t.due)))]).filter(([, l]) => l.length);
  const parts = groups.map(([name, l]) => h('section.section', h('div.row-head', h('h2', name)), h('div.panel', l.map((t) => line(t, { where: true, after })))));
  for (const p of pages) {
    const l = list.filter((t) => !t.due && t.space === p.space && t.path === p.path);
    if (!l.length) continue;
    let done = p.all - p.open;
    const told = h('small'), bar = h('i'), draw = () => { told.textContent = `${done} of ${p.all} done`; bar.style.width = `${(done / p.all) * 100}%`; };
    draw();
    parts.push(h('section.section', h('div.row-head.todo-page', h('h2', h('a', { href: to('page', p.space, p.path) }, p.icon && h('span.emo', p.icon), titleOf(p.path))), h('span', told, h('span.bar', bar))),
      h('div.panel', l.map((t) => line(t, { after: (x) => { done += x ? 1 : -1; draw(); after(x); } })))));
  }
  return [head, form, ...parts];
}

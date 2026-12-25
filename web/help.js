// The help. It is written as pages, like any other in Attic (help/*.md), and is inside the program: it always fits the version one has.
import { h, icon, Trouble } from './lib.js';
import { to, go } from './app.js';

let shown = null;
export const leave = () => { shown?.destroy(); shown = null; };

/** All pages of the help, as the first one lists them: a heading, then [title](name.md). */
const chapters = (text, here) => text.split('\n').flatMap((l) => {
  const [, title, file] = /^- \[(.+?)\]\(([a-z]+)\.md\)/.exec(l) || [];
  return file ? [h('div.leaf', { class: file === here ? 'on' : '' }, h('i'), h('a', { href: to('help', file) }, icon('page'), h('span', title)))] : l.startsWith('## For ') ? [h('div.group', h('span', l.slice(3)))] : [];
});

export async function page([name = 'start', part]) {
  const [{ edit, jump, contents }, { read }, res, first] = await Promise.all([import('./editor.js'), import('./markdown.js'), fetch(/^[a-z]+$/.test(name) ? `/help/${name}.md` : '/help/none'), fetch('/help/start.md').then((r) => r.text())]);
  if (!res.ok) throw new Trouble('gone');
  leave();
  const text = (await res.text()).replaceAll('https://attic.example.com', location.origin), title = /^# (.*)/.exec(text)[1];
  shown = edit({
    doc: read(text.replace(/^# .*\n/, '')).doc, write: false, picture: (src) => (/^[a-z-]+\.(webp|svg)$/.test(src) ? `/help/${src}` : ''),
    follow: (href) => { const [, file, at] = /^([a-z]+)\.md(?:#(.*))?$/.exec(href) || []; if (file) go('help', file, ...(at ? [at] : [])); else if (href[0] === '#') jump(href.slice(1)); else if (/^(https?:|\/(vendor|fonts)\/|\/api\/openapi\.json$)/.test(href)) open(href, '_blank', 'noopener,noreferrer'); },
  });
  document.title = `${title} · Attic`;
  const toc = h('nav.toc', { 'aria-label': 'On this page' }), made = ['reference', 'mcp'].includes(name) && await (await import('./apidocs.js'))[name](part);
  contents(toc, shown);
  if (part) setTimeout(() => document.getElementById(`op-${part}`) || jump(part)); // the first: an address or a tool, and apidocs.js goes there
  if (made) { if (name === 'reference') toc.replaceChildren(); toc.append(...made.toc.flat(9).slice(toc.firstChild ? 1 : 0)); }
  return h('div.docs', h('nav.leaves', { 'aria-label': 'Help' }, chapters(first, name)), h('div.docs-main', h('div.doc-cols', h('article.help', h('div.crumbs', name === 'start' ? h('b', 'Help') : [h('a', { href: to('help') }, 'Help'), icon('chev'), h('b', title)]), h('h1.doc-title', title), shown.el, made && made.el), toc)));
}

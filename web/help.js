// The help. It is written as pages, like any other in Attic (help/*.md), and is inside the program: it always fits the version one has.
import { h, icon, Trouble } from './lib.js';
import { to, go } from './app.js';

let shown = null;
export const leave = () => { shown?.destroy(); shown = null; };

export async function page([name = 'start', part]) {
  const [{ edit, jump }, { read }, res] = await Promise.all([import('./editor.js'), import('./markdown.js'), fetch(/^[a-z]+$/.test(name) ? `/help/${name}.md` : '/help/none')]);
  if (!res.ok) throw new Trouble('gone');
  leave();
  const text = (await res.text()).replaceAll('https://attic.example.com', location.origin), title = /^# (.*)/.exec(text)[1];
  shown = edit({
    doc: read(text.replace(/^# .*\n/, '')).doc, write: false, picture: (src) => (/^[a-z-]+\.(webp|svg)$/.test(src) ? `/help/${src}` : ''),
    follow: (href) => { const [, file, at] = /^([a-z]+)\.md(?:#(.*))?$/.exec(href) || []; if (file) go('help', file, ...(at ? [at] : [])); else if (href[0] === '#') jump(href.slice(1)); else if (/^(https?:|\/(vendor|fonts)\/)/.test(href)) open(href, '_blank', 'noopener,noreferrer'); },
  });
  if (part) setTimeout(() => jump(part));
  document.title = `${title} · Attic`;
  return h('article.help', h('div.crumbs', name === 'start' ? h('b', 'Help') : [h('a', { href: to('help') }, 'Help'), icon('chev'), h('b', title)]), h('h1.doc-title', title), shown.el);
}

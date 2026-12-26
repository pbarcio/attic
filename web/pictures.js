// Pictures in a page: their size, their side, and the line below them.
//
// All of it is in the Markdown, where other programs don't mind it: ![what is in it](photo.jpg#right "The line below =300x")
import * as P from '/vendor/prose.js';
import { schema } from './markdown.js';
import { h, icon, brief } from './lib.js';

const N = schema.nodes, MIN = 60;
/** Is the picture the only thing in its paragraph? Then the line below it can be seen, and it moves the text aside as a whole. */
export const alone = (p) => p.type === N.paragraph && p.childCount === 1 && p.firstChild.type === N.image;
const chosen = (state) => (state.selection instanceof P.NodeSelection && state.selection.node.type === N.image ? state.selection : null);
/** Changes the picture that is chosen. It stays chosen. */
export function setPicture(state, go, attrs) {
  const s = chosen(state);
  if (!s) return false;
  const tr = state.tr.setNodeMarkup(s.from, null, { ...s.node.attrs, ...attrs });
  go?.(tr.setSelection(P.NodeSelection.create(tr.doc, s.from)));
  return true;
}
const here = (state) => chosen(state)?.node.attrs || {};
/** The buttons for the picture that is chosen. ask(view, pos, fields, done) wants a line of text. */
export const pictureBar = (ask) => [
  ...[['S', 240], ['M', 480], ['L', 760], ['Full', null]].map(([text, w]) => ({ text, name: `Size ${text}`, on: (s) => here(s).width === w, run: (s, go) => setPicture(s, go, { width: w, height: null }) })), null,
  ...[['aleft', 'On the left, with the text beside it', 'left'], ['acenter', 'In the middle', 'center'], ['aright', 'On the right, with the text beside it', 'right']].map(([pic, name, side]) => ({ pic, name, on: (s) => here(s).side === side, run: (s, go) => setPicture(s, go, { side: here(s).side === side ? '' : side }) })), null,
  { pic: 'text', name: 'A line below it', text: 'Caption', on: (s) => !!here(s).title, run: (s, go, view) => { ask(view, s.selection.from, [['title', 'What stands below the picture', here(s).title]], (v) => setPicture(view.state, view.dispatch, v)); return true; } },
  { pic: 'edit', name: 'Say what is in it, for people who can’t see it', on: (s) => !!here(s).alt, run: (s, go, view) => { ask(view, s.selection.from, [['alt', 'What is in the picture', here(s).alt]], (v) => setPicture(view.state, view.dispatch, v)); return true; } },
  { pic: 'trash', name: 'Remove', run: (s, go) => { go(s.tr.deleteSelection().scrollIntoView()); return true; } },
];

export const pictureView = (env, large) => (node, view, pos) => {
  const dom = h('span.pic');
  let img = null, frame = null, grip = null;
  const draw = () => {
    const n = node, src = env.picture(n.attrs.src), missing = (text, again) => { img = frame = null; dom.again = again; dom.replaceChildren(h('span.missing', icon('image'), h('span', n.attrs.alt || brief(n.attrs.src)), h('small', text))); };
    dom.className = `pic ${n.attrs.side}${dom.classList.contains('chosen') ? ' chosen' : ''}`;
    if (!src) { missing('A picture on another website'); return; }
    img = h('img', { alt: n.attrs.alt, title: n.attrs.title || null, loading: 'lazy', decoding: 'async', src, width: n.attrs.width, height: n.attrs.width && n.attrs.height, draggable: false });
    img.addEventListener('error', () => missing('The picture isn’t there', draw));
    const own = img;
    if (!env.write) img.addEventListener('click', () => { if (!own.closest('a')) large(own.src); });
    frame = h('span.frame', img, grip);
    dom.replaceChildren(frame, ...(n.attrs.title ? [h('span.caption', n.attrs.title)] : []));
  };
  /** The corner to pull at. */
  const corner = () => {
    const g = h('span.pull', { title: 'Pull to change the size' }), size = h('span.pull-size', { hidden: true });
    let d = null;
    g.append(size);
    g.addEventListener('pointerdown', (e) => {
      if (e.button || !img) return;
      e.preventDefault(); e.stopPropagation();
      g.setPointerCapture(e.pointerId);
      const box = dom.closest('p, td, th, li, h1, h2, h3, h4, h5, h6') || view.dom, fig = box.closest('.fig'), inner = fig?.parentNode || box, style = getComputedStyle(inner), part = getComputedStyle(fig || dom).float === 'none' ? 1 : 0.6;
      d = { x: e.clientX, from: img.getBoundingClientRect().width, max: Math.floor((inner.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight)) * part), by: node.attrs.side === 'center' ? 2 : node.attrs.side === 'right' ? -1 : 1, now: null };
      img.removeAttribute('height');
    });
    g.addEventListener('pointermove', (e) => {
      if (!d) return;
      const w = Math.round(Math.max(MIN, Math.min(d.max, d.from + (e.clientX - d.x) * d.by)));
      d.now = w >= d.max - 6 ? null : w;
      d.moved = true;
      img.setAttribute('width', d.now ?? d.max);
      size.hidden = false;
      size.textContent = d.now ? `${d.now} px` : 'Full width';
    });
    const over = (keep) => { const was = d; d = null; size.hidden = true; if (!was?.moved) return; if (keep) { const at = pos(); const tr = view.state.tr.setNodeMarkup(at, null, { ...node.attrs, width: was.now, height: null }); view.dispatch(tr.setSelection(P.NodeSelection.create(tr.doc, at))); } else draw(); };
    g.addEventListener('pointerup', () => over(true));
    g.addEventListener('pointercancel', () => over(false));
    return g;
  };
  draw();
  return {
    dom, ignoreMutation: () => true, stopEvent: (e) => !!grip?.contains(e.target),
    selectNode() { dom.classList.add('chosen'); if (env.write && img) { grip ??= corner(); frame.append(grip); } },
    deselectNode() { dom.classList.remove('chosen'); grip?.remove(); grip = null; },
    update(n) { if (n.type !== N.image) return false; if (!n.eq(node)) { node = n; draw(); } node = n; return true; },
  };
};

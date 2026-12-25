// Turns Mermaid text into pictures, with the frame of diagram.html. The frame is only there while something is drawn.
import { h } from './lib.js';

let frame = null, ready = null, count = 0, idle = 0;
const waiting = new Map(), done = new Map();
addEventListener('message', (e) => {
  if (!frame || e.source !== frame.contentWindow) return;
  if (e.data?.ready) { ready.go(); return; }
  const w = waiting.get(e.data?.id);
  if (!w) return;
  waiting.delete(e.data.id);
  // as a picture nothing in it can run, whatever it is
  if (typeof e.data.svg === 'string') { const blob = new Blob([e.data.svg], { type: 'image/svg+xml' }); w.ok({ blob, url: URL.createObjectURL(blob), width: +e.data.width || 0, height: +e.data.height || 0 }); } else w.no(new Error(String(e.data.error)));
  if (!waiting.size) idle = setTimeout(() => { frame?.remove(); frame = null; }, 30000);
});
function ask(code, dark) {
  clearTimeout(idle);
  if (!frame) {
    ready = {};
    ready.now = new Promise((ok) => { ready.go = ok; });
    frame = h('iframe.diagrams', { sandbox: 'allow-scripts', src: '/diagram.html', 'aria-hidden': 'true', tabindex: '-1' });
    document.documentElement.append(frame); // beside the body, whose content comes and goes
  }
  const id = ++count, f = frame;
  return new Promise((ok, no) => {
    waiting.set(id, { ok, no });
    ready.now.then(() => f.contentWindow?.postMessage({ id, code, dark }, '*'));
    setTimeout(() => { if (waiting.delete(id)) no(new Error('The diagram took too long.')); }, 20000);
  });
}
/** The picture of a diagram: { url, blob, width, height } */
export function diagram(code, dark) {
  const key = `${dark}${code}`;
  if (!done.has(key)) {
    const p = ask(code, dark);
    done.set(key, p);
    p.catch(() => done.delete(key));
    if (done.size > 60) { const [old, was] = done.entries().next().value; done.delete(old); was.then((d) => setTimeout(() => URL.revokeObjectURL(d.url), 6e4), () => {}); }
  }
  return done.get(key);
}

// Runs in a frame of its own that can't reach anything: not the page around it, not the server, no cookies. A diagram is
// text somebody wrote, and what draws it is large. It gets text and answers with a picture.
'use strict';
let turn = Promise.resolve(), n = 0;
async function draw({ id, code, dark }) {
  try {
    mermaid.initialize({ startOnLoad: false, securityLevel: 'strict', theme: dark ? 'dark' : 'default', htmlLabels: false, flowchart: { htmlLabels: false, useMaxWidth: false }, sequence: { useMaxWidth: false }, gantt: { useMaxWidth: false }, er: { useMaxWidth: false }, class: { useMaxWidth: false, htmlLabels: false }, state: { useMaxWidth: false }, pie: { useMaxWidth: false }, journey: { useMaxWidth: false }, gitGraph: { useMaxWidth: false }, mindmap: { useMaxWidth: false }, timeline: { useMaxWidth: false }, fontFamily: 'system-ui, -apple-system, "Segoe UI", Roboto, "Liberation Sans", Arial, sans-serif', suppressErrorRendering: true });
    const { svg } = await mermaid.render(`d${++n}`, code), box = document.createElement('div');
    box.innerHTML = svg;
    const el = box.querySelector('svg'), v = (el.getAttribute('viewBox') || '').split(/[\s,]+/).map(Number);
    if (v.length === 4 && v[2] > 0) { el.setAttribute('width', Math.ceil(v[2])); el.setAttribute('height', Math.ceil(v[3])); }
    el.style.maxWidth = '';
    parent.postMessage({ id, svg: new XMLSerializer().serializeToString(el), width: v[2] || 0, height: v[3] || 0 }, '*');
  } catch (e) { parent.postMessage({ id, error: String(e?.message || e).slice(0, 600) }, '*'); }
}
addEventListener('message', (e) => { if (e.source === parent) turn = turn.then(() => draw(e.data)); });
parent.postMessage({ ready: true }, '*');

// Draws the pictures and the PDF of the sample files (internal/sample): node make.mjs <folder>, with playwright-core and its Chromium.
import { createRequire } from 'node:module';
import { mkdirSync, readdirSync, writeFileSync } from 'node:fs';
const { chromium } = createRequire(`${process.cwd()}/`)('playwright-core');
const out = process.argv[2], W = 1440, H = 960;
const random = (n) => () => { n = (n * 1664525 + 1013904223) % 4294967296; return n / 4294967296; };
const mix = (a, b, t) => `#${[1, 3, 5].map((i) => Math.round(parseInt(a.slice(i, i + 2), 16) * (1 - t) + parseInt(b.slice(i, i + 2), 16) * t).toString(16).padStart(2, '0')).join('')}`;
/** A line of hills: the middle of a line is moved up or down, then the middles of the halves, and so on. */
function ridge(r, y, high, rough) {
  let p = [y + (r() - 0.5) * high, y + (r() - 0.5) * high];
  for (let d = high; p.length < 400; d *= rough) p = p.flatMap((v, i) => (i ? [(p[i - 1] + v) / 2 + (r() - 0.5) * d, v] : [v]));
  return p.map((v, i) => `${((i / (p.length - 1)) * W).toFixed(1)},${v.toFixed(1)}`);
}
function trees(r, line, size, step) {
  return line.filter((_, i) => i % step === 0).map((s) => { const [x, y] = s.split(',').map(Number), h = size * (0.6 + r() * 0.8), w = h * 0.2; return `M${x - w} ${y + 6}L${x} ${y - h}L${x + w} ${y + 6}Z`; }).join('');
}
function scene({ seed, sky, near, far, layers, sun, stars, water, forest, high = 190 }) {
  const r = random(seed), at = water ? 560 : 420;
  const hills = [...Array(layers)].map((_, i) => { const t = i / Math.max(1, layers - 1), line = ridge(r, at + (water ? t * 70 : t * 380), high * (1 - t * 0.45), 0.52), color = mix(far, near, t);
    return `<path fill="${color}" d="M0 ${H}L${line.join('L')}L${W} ${H}Z"/>${forest && t > 0.3 ? `<path fill="${mix(far, near, Math.min(1, t + 0.12))}" d="${trees(r, line, 26 + t * 90, Math.round(9 - t * 4))}"/>` : ''}`; }).join('');
  const above = `${stars ? [...Array(170)].map(() => `<circle cx="${r() * W}" cy="${r() * 520}" r="${0.5 + r() * 1.3}" fill="#fff" opacity="${0.25 + r() * 0.7}"/>`).join('') : ''}${sun ? `<circle cx="${sun[0]}" cy="${sun[1]}" r="${sun[2] * 5}" fill="url(#glow)"/><circle cx="${sun[0]}" cy="${sun[1]}" r="${sun[2]}" fill="${sun[3]}"/>` : ''}${hills}`;
  const line = 690;
  return `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="${W}" height="${H}" viewBox="0 0 ${W} ${H}"><defs><linearGradient id="sky" x2="0" y2="1">${sky.map((c, i) => `<stop offset="${(i / (sky.length - 1)) * 0.75}" stop-color="${c}"/>`).join('')}</linearGradient><radialGradient id="glow"><stop stop-color="${sun?.[3] || '#fff'}" stop-opacity=".6"/><stop offset="1" stop-color="${sun?.[3] || '#fff'}" stop-opacity="0"/></radialGradient><clipPath id="up"><rect width="${W}" height="${line}"/></clipPath><filter id="wave" x="0" width="1"><feTurbulence type="fractalNoise" baseFrequency=".004 .07" numOctaves="3" seed="${seed}"/><feDisplacementMap in="SourceGraphic" scale="34" xChannelSelector="R" yChannelSelector="G"/></filter><linearGradient id="deep" x2="0" y2="1"><stop stop-color="${near}" stop-opacity=".12"/><stop offset="1" stop-color="${near}" stop-opacity=".82"/></linearGradient></defs>
  <rect width="${W}" height="${H}" fill="url(#sky)"/>${water ? `<rect y="${line}" width="${W}" height="${H - line}" fill="${mix(far, near, 0.6)}"/><g clip-path="url(#up)">${above}</g><g transform="matrix(1 0 0 -1 0 ${line * 2})" clip-path="url(#up)" filter="url(#wave)"><rect width="${W}" height="${H}" fill="url(#sky)"/>${above}</g><rect y="${line}" width="${W}" height="${H - line}" fill="url(#deep)"/>` : above}</svg>`;
}
const pictures = {
  'My files/Photos/Lake 2026/Morning at the lake.jpg': { seed: 7, sky: ['#5b7db1', '#a9bfd8', '#f4d9c0', '#f8e6d2'], far: '#8fa3bd', near: '#27404f', layers: 5, sun: [980, 470, 34, '#fff3d6'], water: true, forest: true },
  'My files/Photos/Lake 2026/Evening light.jpg': { seed: 21, sky: ['#3b3a6b', '#a4527c', '#f08a5d', '#ffd08a'], far: '#a05c78', near: '#2a1f3d', layers: 5, sun: [520, 520, 46, '#ffe2a8'], water: true },
  'My files/Photos/Lake 2026/The way up.jpg': { seed: 5, sky: ['#7fb0d9', '#c9e0ee', '#f3f4ec'], far: '#a7bfcb', near: '#2d5a43', layers: 6, forest: true, high: 260 },
  'My files/Photos/Lake 2026/First night.jpg': { seed: 11, sky: ['#070b1d', '#152449', '#34507d', '#6f7fa3'], far: '#33476b', near: '#0a1122', layers: 5, sun: [1080, 210, 30, '#f5f0dc'], stars: true, water: true, forest: true },
  'My files/Photos/Lake 2026/Fog in the valley.jpg': { seed: 33, sky: ['#c6d3da', '#dfe6e6', '#eeeee8'], far: '#cdd8da', near: '#4c6b6b', layers: 7, forest: true },
  'Shared/Holiday/The dunes.jpg': { seed: 42, sky: ['#3f8fc4', '#a8d3e6', '#f7e9c9'], far: '#efcf9a', near: '#b9773f', layers: 5, sun: [300, 240, 40, '#fff8e0'], high: 230 },
};
const browser = await chromium.launch({ executablePath: (() => { const b = '/ms-playwright', d = readdirSync(b).find((x) => x.startsWith('chromium-')), s = readdirSync(`${b}/${d}`).find((x) => x.startsWith('chrome')); return `${b}/${d}/${s}/chrome`; })(), args: ['--no-sandbox', '--headless=new'] });
const page = await browser.newPage({ viewport: { width: W, height: H } });
const save = (name, data) => { mkdirSync(`${out}/${name.split('/').slice(0, -1).join('/')}`, { recursive: true }); writeFileSync(`${out}/${name}`, data); console.log(name, data.length); };
for (const [name, what] of Object.entries(pictures)) { await page.setContent(`<style>body{margin:0}svg{display:block}</style>${scene(what)}`); save(name, await page.screenshot({ type: 'jpeg', quality: 72 })); }
await page.setContent(`<style>@page{size:A5;margin:18mm 16mm}body{font:11pt/1.55 Georgia,serif;color:#222}h1{font-size:19pt;margin:0 0 2mm}h2{font-size:12.5pt;margin:7mm 0 1mm}p{margin:0 0 2.5mm}small{color:#777}table{width:100%;border-collapse:collapse;margin-top:3mm}td{border-top:1px solid #ccc;padding:1.6mm 0}td:last-child{text-align:right}</style>
<h1>Lease</h1><small>A sample. Nobody lives here.</small><h2>1. The home</h2><p>Three rooms, a kitchen, a bathroom and an attic at 12 Example Street. The attic may be used for whatever one likes to keep.</p><h2>2. The time</h2><p>It begins on 1 March 2026 and goes on until one of the two ends it, three months ahead and in writing.</p><h2>3. The rent</h2><table><tr><td>Rent</td><td>1,150.00</td></tr><tr><td>Heating and water</td><td>180.00</td></tr><tr><td><b>Each month</b></td><td><b>1,330.00</b></td></tr></table><h2>4. The heating</h2><p>The boiler is looked after once a year, in autumn. Its manual is in the drawer below it.</p>`);
save('My files/House/Lease 2026.pdf', await page.pdf({ preferCSSPageSize: true, tagged: false }));
await browser.close();

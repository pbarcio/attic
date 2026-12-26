// All sizes of the logo out of logo.svg: rounded for the website, square for the app (iOS rounds it itself), and the app's dark and tinted ones
import { chromium } from 'playwright'; import { readFileSync, mkdirSync } from 'node:fs';
const svg = readFileSync('logo.svg', 'utf8'), square = svg.replace(' clip-path="url(#round)"', '');
const dark = square.replace('stop-color="#1e3a8a"', 'stop-color="#0b1020"').replace('stop-color="#4f46e5"', 'stop-color="#2e1a6b"');
const tinted = dark.replace('stop-color="#0b1020"', 'stop-color="#0a0a0a"').replace('stop-color="#2e1a6b"', 'stop-color="#1c1c1c"');
mkdirSync('out', { recursive: true });
const b = await chromium.launch();
for (const [name, s, size, clear, css] of [['icon-180', svg, 180, true], ['icon-512', svg, 512, true], ['AppIcon', square, 1024], ['AppIconDark', dark, 1024], ['AppIconTinted', tinted, 1024, false, 'filter:grayscale(1) contrast(1.15)'], ['logo', square, 360], ['favicon-32', svg, 32, true]]) {
  const p = await b.newPage({ viewport: { width: size, height: size } });
  await p.setContent(`<style>body{margin:0}img{display:block;width:${size}px;height:${size}px;${css || ''}}</style><img src="data:image/svg+xml;base64,${Buffer.from(s).toString('base64')}">`);
  await p.locator('img').evaluate((i) => i.decode()); await p.screenshot({ path: `out/${name}.png`, omitBackground: !!clear }); await p.close();
}
await b.close();

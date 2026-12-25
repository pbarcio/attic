// Moving in from Google Drive, Dropbox or iCloud Drive: their exports are ZIP files, which are uploaded and unpacked here.
import { h, icon, post, act, dialog, copyText } from './lib.js';
import { go } from './app.js';
import { pickFiles, send, watch } from './upload.js';

const FROM = [
  ['Google Drive', ['Open takeout.google.com and choose “Deselect all”, then only Drive.', 'Choose “Export once”, the type .zip and the largest size (50 GB).', 'Google sends an e-mail when it’s ready. Download all the parts.'], 'takeout.google.com', 'Documents, spreadsheets and slides of Google come as Word, Excel and PowerPoint files.'],
  ['Dropbox', ['Open dropbox.com and select the folders you want to have.', 'Choose “Download”: each time you get one ZIP file.'], 'dropbox.com', 'Very large folders can’t be downloaded there. If Dropbox is on your computer, drag its folder into Attic instead.'],
  ['iCloud Drive', ['Open privacy.apple.com and choose “Request a copy of your data”, then iCloud Drive.', 'Apple sends an e-mail when it’s ready, which can take some days. Download all the parts.'], 'privacy.apple.com', 'On a Mac it is quicker: drag the folder iCloud Drive out of the Finder into Attic.'],
];

export async function moveIn() {
  const body = h('div');
  let from = FROM[0];
  const files = await dialog('Bring your files here', (close) => {
    const show = (f) => { from = f; const [, steps, site, more] = f; body.replaceChildren(h('ol.plain-list', steps.map((s) => h('li', s)), h('li', 'Choose the ZIP files here, all parts at once. Attic unpacks them into one folder.')), h('p.dialog-text', h('small', more)), h('div', { style: { 'margin-top': '10px' } }, h('button.btn.ghost.small', { onclick: act(() => copyText(`https://${site}`)) }, icon('copy'), site))); };
    show(from);
    return [h('div.seg', FROM.map((f) => h('button', { type: 'button', class: f === from ? 'on' : '', onclick: (e) => { for (const b of e.currentTarget.parentNode.children) b.classList.toggle('on', b === e.currentTarget); show(f); } }, f[0]))), h('div', { style: { 'margin-top': '14px' } }, body),
      h('div.modal-actions', h('button.btn.ghost', { onclick: () => close() }, 'Cancel'), h('button.btn.primary', { onclick: act(async () => { const some = await pickFiles({ multiple: true, accept: '.zip,application/zip' }); if (some.length) close(some); }) }, icon('up'), 'Choose the ZIP files'))];
  });
  if (!files) return;
  let to = null;
  for (let n = 1; !to; n++) try { to = { space: 'mine', path: (await post('/api/folders', { space: 'mine', path: '', name: n > 1 ? `${from[0]} (${n})` : from[0] })).path }; } catch (e) { if (e.code !== 'exists' || n > 99) throw e; }
  send(files.map((file) => ({ file, folder: '' })), { ...to, arrived: async (paths) => { await post('/api/unpack', { items: paths.map((path) => ({ space: to.space, path })), to, drop: true }); await watch(); } });
  go('files', to.space, to.path);
}
export const unpack = async (i) => { await post('/api/unpack', { items: [{ space: i.space, path: i.path }] }); await watch(); };

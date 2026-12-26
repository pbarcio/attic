// What every page uses: building the page, asking the server, telling people something.

/** Makes an element: h('a.btn', { href, onclick }, 'text', otherElement). There is no way to put HTML in as text, so nobody's file name can. */
export function h(tag, props, ...kids) {
  const [name, ...classes] = tag.split('.');
  const el = document.createElement(name || 'div');
  if (classes.length) el.className = classes.join(' ');
  if (props instanceof Node || typeof props !== 'object' || props === null || Array.isArray(props)) { kids.unshift(props); props = {}; }
  for (const [k, v] of Object.entries(props)) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'class') el.classList.add(...v.split(' ').filter(Boolean));
    else if (k === 'style') for (const [a, b] of Object.entries(v)) el.style.setProperty(a, b);
    else if (k in el && k !== 'list' && k !== 'form' && typeof v !== 'string') el[k] = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  add(el, kids);
  return el;
}
export function add(el, kids) {
  for (const k of kids.flat(9)) if (k !== null && k !== undefined && k !== false && k !== '') el.append(k);
  return el;
}

const c = (x, y, r = 1.6) => ['circle', { cx: x, cy: y, r }];
const ICONS = {
  home: ['M3.5 11 12 4l8.5 7M6 9.5V20h12V9.5M10 20v-5.5h4V20'], folder: ['M3.5 6.5a1.5 1.5 0 0 1 1.5-1.5h4.2l2.2 2.5H19a1.5 1.5 0 0 1 1.5 1.5v8.5A1.5 1.5 0 0 1 19 19H5a1.5 1.5 0 0 1-1.5-1.5v-11Z'],
  page: ['M6.5 3.5H14l4.5 4.5v11a1.5 1.5 0 0 1-1.5 1.5H6.5A1.5 1.5 0 0 1 5 19V5a1.5 1.5 0 0 1 1.5-1.5ZM13.5 3.5v5h5M8.5 13h7M8.5 16.5h5'],
  link: ['M9 12h6M10.5 7.5H8a4.5 4.5 0 0 0 0 9h2.5M13.5 7.5H16a4.5 4.5 0 0 1 0 9h-2.5'],
  cloud: ['M7.2 18.5h9.9a3.9 3.9 0 0 0 .5-7.77A5.6 5.6 0 0 0 6.9 9.5a4.55 4.55 0 0 0 .3 9Z'],
  server: ['M5 4.5h14a1 1 0 0 1 1 1v4a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-4a1 1 0 0 1 1-1ZM5 13.5h14a1 1 0 0 1 1 1v4a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-4a1 1 0 0 1 1-1ZM7.5 7.5h.01M7.5 16.5h.01'],
  trash: ['M4.5 6.5h15M9 6.5v-2a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2M6.5 6.5l.8 12.6a1.5 1.5 0 0 0 1.5 1.4h6.4a1.5 1.5 0 0 0 1.5-1.4l.8-12.6'],
  pulse: ['M3 12h4l2.5-6 4.5 12 2.5-6H21'], users: ['M2.5 19.5a6.5 6.5 0 0 1 13 0M16 5.2a3.5 3.5 0 0 1 0 6.6M18 14.2a6.5 6.5 0 0 1 3.5 5.3', c(9, 8.5, 3.5)], user: ['M4.5 20.5a7.5 7.5 0 0 1 15 0', c(12, 8, 4)],
  qr: ['M4.5 4.5h5v5h-5zM14.5 4.5h5v5h-5zM4.5 14.5h5v5h-5zM14.5 14.5h2v2h-2zM19.5 14.5v.01M14.5 19.5h2M19.5 17.5v2'], inbox: ['M4 13.5 6.5 5h11L20 13.5V19H4zM4 13.5h4.5l1.5 2.5h4l1.5-2.5H20'], bell: ['M6 16.5V11a6 6 0 0 1 12 0v5.5l1.5 1.5h-15zM10 20.5h4'],
  gear: ['M12 3v2.5M12 18.5V21M3 12h2.5M18.5 12H21M5.6 5.6l1.8 1.8M16.6 16.6l1.8 1.8M5.6 18.4l1.8-1.8M16.6 7.4l1.8-1.8', c(12, 12, 5), c(12, 12)],
  search: ['m15.8 15.8 4.7 4.7', c(10.5, 10.5, 6.5)], up: ['M12 15V3m0 0-4 4m4-4 4 4M4 15v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4'], down: ['M12 3.5v11.5M7.5 10.5l4.5 4.5 4.5-4.5M4.5 16.5v2a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2v-2'],
  plus: ['M12 5.5v13M5.5 12h13'], more: ['', c(5, 12), c(12, 12), c(19, 12)], check: ['m4.5 12.5 5 5 10-11'], x: ['m6.5 6.5 11 11m0-11-11 11'], play: ['M8 5.2v13.6a.6.6 0 0 0 .9.5l10.8-6.8a.6.6 0 0 0 0-1L8.9 4.7a.6.6 0 0 0-.9.5Z'],
  code: ['m8.5 7.5-5 4.5 5 4.5M15.5 7.5l5 4.5-5 4.5'], sheet: ['M4 4h16v16H4zM4 10h16M4 15h16M10 10v10'], image: ['M4.5 4.5h15v15h-15zM4.5 16l4.5-4.5 4 4 2.5-2.5 4 4', c(15.5, 8.5, 1.4)], box: ['M4 8.5h16V20H4zM3 4.5h18v4H3zM10 12.5h4'],
  music: ['M9 17.5V5.5l10-2v12', c(6.5, 17.5, 2.5), c(16.5, 15.5, 2.5)], lock: ['M6 10.5h12a1 1 0 0 1 1 1V19a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1v-7.5a1 1 0 0 1 1-1ZM8 10.5V8a4 4 0 0 1 8 0v2.5'], eye: ['M2.5 12s3.5-6.5 9.5-6.5 9.5 6.5 9.5 6.5-3.5 6.5-9.5 6.5S2.5 12 2.5 12Z', c(12, 12, 2.8)],
  clock: ['M12 7.5V12l3.2 2', c(12, 12, 8.5)], star: ['m12 3.8 2.5 5.2 5.7.8-4.1 4 1 5.7-5.1-2.7-5.1 2.7 1-5.7-4.1-4 5.7-.8z'], chev: ['m9.5 6 6 6-6 6'], left: ['m14.5 6-6 6 6 6'], grid: ['M4.5 4.5h6v6h-6zM13.5 4.5h6v6h-6zM4.5 13.5h6v6h-6zM13.5 13.5h6v6h-6z'], list: ['M9 6.5h11M9 12h11M9 17.5h11M4.5 6.5h.01M4.5 12h.01M4.5 17.5h.01'],
  edit: ['M14.5 5.5l4 4L8.5 19.5h-4v-4l10-10ZM12 8l4 4'], copy: ['M15.5 8.5v-3a1.5 1.5 0 0 0-1.5-1.5H5.5A1.5 1.5 0 0 0 4 5.5V14a1.5 1.5 0 0 0 1.5 1.5h3M10 8.5h8.5a1.5 1.5 0 0 1 1.5 1.5v8.5a1.5 1.5 0 0 1-1.5 1.5H10a1.5 1.5 0 0 1-1.5-1.5V10A1.5 1.5 0 0 1 10 8.5Z'],
  move: ['M3.5 6.5A1.5 1.5 0 0 1 5 5h4.2l2.2 2.5H19A1.5 1.5 0 0 1 20.5 9v8.5A1.5 1.5 0 0 1 19 19H5a1.5 1.5 0 0 1-1.5-1.5zM9 13.2h6M12.7 10.8l2.4 2.4-2.4 2.4'], out: ['M10 4.5H6.5A1.5 1.5 0 0 0 5 6v12a1.5 1.5 0 0 0 1.5 1.5H10M15.5 8l4 4-4 4M19.5 12H10'],
  key: ['M11 13 19.5 4.5M16 8l2.5 2.5M13.5 10.5l1.7 1.7', c(8, 16, 4)], phone: ['M8 2.5h8A1.5 1.5 0 0 1 17.5 4v16a1.5 1.5 0 0 1-1.5 1.5H8A1.5 1.5 0 0 1 6.5 20V4A1.5 1.5 0 0 1 8 2.5ZM11 18.5h2'], back: ['M4.5 9.5h9a5 5 0 0 1 0 10H9M8 5.5l-4 4 4 4'], warn: ['M10.7 4.3 2.9 17.8a1.5 1.5 0 0 0 1.3 2.2h15.6a1.5 1.5 0 0 0 1.3-2.2L13.3 4.3a1.5 1.5 0 0 0-2.6 0ZM12 9.5v4M12 16.7v.01'],
  bold: ['M7.5 5h5.5a3.5 3.5 0 0 1 0 7H7.5zM7.5 12h6.5a3.5 3.5 0 0 1 0 7H7.5z'], italic: ['M10.5 5h7M6.5 19h7M14.5 5l-5 14'], strike: ['M4.5 12h15M16.5 7.5C16 6 14.300 5 12 5 9.500 5 7.800 6.300 7.800 8.200c0 1 .5 1.800 1.400 2.400M7.500 16c.5 1.800 2.200 3 4.600 3 2.600 0 4.400-1.300 4.400-3.300 0-.6-.2-1.200-.5-1.700'],
  marker: ['m9 14.500-3.500 3.500v1.500h4l1.500-1.500M9 14.500l8.500-10 3 2.500-8.500 10zM13.500 19.500h6.500'], list2: ['M9.500 6.500h10.500M9.500 12h10.500M9.500 17.500h10.500', c(5, 6.500, 1), c(5, 12, 1), c(5, 17.500, 1)], numbers: ['M10 6.500h10M10 12h10M10 17.500h10M4 5l1.500-.8v4.300M3.800 12h2.500l-2.500 3.300h2.700M4 17.300h2.300l-1.300 1.200c1.600 0 1.600 2.200-.2 2.200-.5 0-.9-.2-1.100-.5'],
  checks: ['M4 5h5v5H4zM4 14.500h5v5H4zM12.500 7.500H20M12.500 17H20M5 7.300l1.200 1.200 2-2.300'], quote: ['M5 6v12M9.500 7.500H20M9.500 12H20M9.500 16.500h6.500'], idea: ['M9.500 17.500h5M10.500 20.500h3M12 3.500a6 6 0 0 0-3.600 10.800c.7.600 1.100 1.300 1.100 2.200v1h5v-1c0-.9.4-1.600 1.100-2.200A6 6 0 0 0 12 3.500Z'], rule: ['M4 12h16M7 7h10M7 17h10'],
  sum: ['M17.500 7V4.500h-11L12.500 12l-6 7.500h11V17'], graph: ['M9.500 4h5v4.500h-5zM4 15.500h5V20H4zM15 15.500h5V20h-5zM12 8.500V12M6.500 15.500V12h11v3.500'], undo: ['M4.500 9.500h9a5 5 0 0 1 0 10H9M8 5.500l-4 4 4 4'], redo: ['M19.500 9.500h-9a5 5 0 0 0 0 10H15M16 5.500l4 4-4 4'], inward: ['M4 5h16M11 10h9M11 14.500h9M4 19.500h16M4 9.500l3.500 2.700L4 15'], outward: ['M4 5h16M11 10h9M11 14.500h9M4 19.500h16M7.500 9.500 4 12.200 7.500 15'],
  wide: ['M3.500 5v14M20.500 5v14M7 12h10M9.500 9.500 7 12l2.500 2.500M14.500 9.500 17 12l-2.500 2.500'], expand: ['M14 4.500h5.500V10M10 19.500H4.500V14M19.500 4.500l-6 6M4.500 19.500l6-6'],
  text: ['M5 6.500V5h14v1.500M12 5v14M9.500 19h5'], h1: ['M4 6v12M12 6v12M4 12h8M16 10.500l2.500-1.500v9'], h2: ['M4 6v12M12 6v12M4 12h8M15.800 11.200c0-2.900 4.400-2.900 4.400-.1 0 2.200-4.400 4.200-4.400 6.900h4.600'], h3: ['M4 6v12M12 6v12M4 12h8M16 9h4l-2.300 3.400c3.300 0 3.300 5.600-.2 5.600-.8 0-1.500-.4-1.900-1'],
  grip: ['', c(9, 6.500), c(15, 6.500), c(9, 12), c(15, 12), c(9, 17.500), c(15, 17.500)], up2: ['M12 19V5M6 11l6-6 6 6'], down2: ['M12 5v14M6 13l6 6 6-6'], fold: ['M4.500 7h15M4.500 17h15M9 10.500l3 3 3-3'], sort: ['M7 4.500v15M4 16.500l3 3 3-3M13 6h3M13 11h5M13 16h7'], sortdown: ['M7 4.500v15M4 16.500l3 3 3-3M13 6h7M13 11h5M13 16h3'],
  tag: ['M4 5.500V11a2 2 0 0 0 .600 1.400l7.500 7.500a1.500 1.500 0 0 0 2.100 0l5.700-5.700a1.500 1.500 0 0 0 0-2.100L12.400 4.600A2 2 0 0 0 11 4H5.500A1.500 1.500 0 0 0 4 5.500Z', c(8.500, 8.500, 1.300)], hash: ['M9.500 4.500 7.500 19.500M16.500 4.500l-2 15M4.500 9h15.500M4 15h15.500'], calendar: ['M5 6h14a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1ZM4 10.500h16M8.500 3.500V8M15.500 3.500V8'], filter: ['M4 6.500h16M7 12h10M10 17.500h4'],
  talk: ['M5 4.500h14A1.500 1.500 0 0 1 20.500 6v9a1.500 1.500 0 0 1-1.500 1.500h-7l-4.500 4v-4H5A1.500 1.500 0 0 1 3.500 15V6A1.500 1.500 0 0 1 5 4.500Z'], footnote: ['M4 7.500h9M4 12h9M4 16.500h12M17 6l2.200-1.500V11'], list3: ['M4 6.500h11M7 12h8M7 17.500h8', c(19, 6.500, 1), c(19, 12, 1), c(19, 17.500, 1)],
  aleft: ['M4 6h16M4 11h10M4 16h13'], acenter: ['M4 6h16M7 11h10M5.500 16h13'], aright: ['M4 6h16M10 11h10M7 16h13'], rows: ['M4 5h16v5H4zM4 14h16v5H4z'], columns: ['M5 4h5v16H5zM14 4h5v16h-5z'], pages: ['M7.500 6.500V4a1 1 0 0 1 1-1h6l4.500 4.500v9a1 1 0 0 1-1 1h-2.500M14 3v5h5M5.500 7h6l4 4v9a1 1 0 0 1-1 1h-9a1 1 0 0 1-1-1V8a1 1 0 0 1 1-1Z'], history: ['M4 12a8 8 0 1 0 2.500-5.800L4 8.500M4 4v4.500h4.500M12 8v4.300l3 1.700'], print: ['M7 8.500V4h10v4.500M7 16.500H4.500v-8h15v8H17M7 13.500h10V20H7z'],
  light: ['M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M18.7 5.3l-1.4 1.4M6.7 17.3l-1.4 1.4', c(12, 12, 4)], dark: ['M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5Z'], auto: ['M12 4v16M12 7l5 2M12 11l7 1.5M12 15l6 1', c(12, 12, 8)],
};
/** A small picture: lines on a field of 24 by 24, in the color of the text around it. */
export function icon(name) {
  const NS = 'http://www.w3.org/2000/svg', svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('aria-hidden', 'true');
  const [d, ...more] = ICONS[name] || ICONS.page;
  for (const [tag, attrs] of [['path', { d }], ...more]) {
    const el = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
    svg.append(el);
  }
  if (name === 'more' || name === 'grip') svg.classList.add('dots');
  return svg;
}

// ---- asking the server

const WORDS = {
  signin: 'Please sign in.', link: 'This link doesn’t work any more. Ask for a new one.', password: 'This link needs a password.', wrong: 'That isn’t the password.', enough: 'That is more than was asked for.', linkname: 'Small letters, digits and - only, three at least.', namepassword: 'A link with a name can be guessed. Give it a password.', linktaken: 'There is a link with that name already.', title: 'It needs a title.', long: 'That is too long.', all: 'Please choose files or folders, not everything at once.', topic: 'A topic has letters, digits, - and _ only.', ntfy: 'The notification service didn’t take it. The server’s log says why.',
  fixed: 'There is more in it than a word or a list. Change it in the Markdown of the page.', owner: 'Only the owner can do that.', looks: 'It is shared with you to look at. You can’t change it.', gone: 'It isn’t there any more.', exists: 'There is something with that name already.', name: 'That name doesn’t work. It can’t have a / or \\ in it.',
  inside: 'A folder can’t go into itself.', full: 'There isn’t enough room on the disk.', quota: 'You have used all the room you have here.', big: 'That is too much at once.', code: 'That code isn’t right.', wait: 'Too many tries. Please wait a quarter of an hour.',
  again: 'That took too long. Please start again.', passkey: 'The passkey wasn’t accepted.', nopasskeys: 'Passkeys don’t work here.', provider: 'The sign-in service doesn’t answer.', refused: 'The sign-in service didn’t let you in.', unknown: 'Nobody here belongs to that account. Ask the owner for an invitation.',
  linked: 'That account belongs to somebody here already.', other: 'That is somebody else.', pass: 'That didn’t work any more. Please start again in the app.', disabled: 'Your account here is turned off.', invite: 'This invitation doesn’t work any more. Ask for a new one.', taken: 'Somebody has moved in already.', personname: 'Please enter a name.', lastway: 'That is the only way you can sign in. Add another one first.',
  lastowner: 'There has to be at least one owner.', yourself: 'You can’t remove yourself.', confirm: 'Please show that it’s you.', broken: 'It didn’t arrive in one piece.', nopicture: 'There is no preview.', taskgone: 'The item isn’t on the page any more, or says something else now.', trouble: 'Something went wrong. The server’s log says what.', offline: 'The server can’t be reached.', busy: 'That is being worked on already.', cancelled: 'Cancelled.', nozip: 'That isn’t a ZIP file Attic can read.', locked: 'This ZIP file has a password. Unpack it on your computer.', bomb: 'This ZIP file would become enormous. Attic doesn’t unpack it.',
  address: 'Attic doesn’t know this address yet. At home, open it by the address of the server, such as http://192.168.1.10:8080, and enter this one under “This server”.', outside: 'So far this Attic can only be opened at home. Whoever runs it can give it an address for everywhere, under “This server”.', onlyhome: 'That only works at home, by the address of the server.', nameorpassword: 'That name and password don’t belong together.', weak: 'That would be guessed quickly. Take at least 10 characters, and not only your name or a row of keys.', over: 'That took too long. Go back to where you were, and once more to this address.',
  addressset: 'The address is set where Attic is started, with PUBLIC_URL. Change it there.', addresshttps: 'It has to be a name with https in front, such as https://attic.example.com.', addressname: 'There is no such name on the internet, or it isn’t known here yet. A new one can take a few minutes.', addressquiet: 'Nothing answers at that address.', addresscert: 'Something answers there, but its certificate isn’t right.', addressguard: 'Something stands in front of it and asks for a sign-in of its own. Attic has one already, and the app and links for others can’t get past a second one.', addressother: 'Something answers there, but it isn’t this Attic. Does the proxy lead to the right machine and port?',
  closed: 'The server is closed. Open it first.', away: 'Servers can only be opened from home or over your VPN.', noservers: 'Servers are turned off here.', host: 'That address doesn’t work.', user: 'That login doesn’t work.', nologin: 'The server doesn’t take the key.', badlogin: 'The server doesn’t take that name and password.', noguest: 'The server doesn’t let guests in. Sign in with a name and password.', needpassword: 'Please enter the password.', nosftp: 'The server has SSH, but no SFTP.', nosmb: 'Something answers there, but it doesn’t share folders in a way Attic can use. It needs version 2 or 3 of SMB.', noserver: 'The server doesn’t answer.', nolocal: 'Names that end in .local often can’t be found from where Attic runs. Use the address in digits, such as 192.168.1.10.', nokey: 'The key can’t be read any more. Make a new one.', nofolder: 'The folder to begin in isn’t there.', notallowed: 'The login on that server may not look in there.', stranger: 'The server shows another fingerprint than before. Open it to see more.', folder: 'That is a folder.',
  backupgone: 'There is no backup at that place any more. If it is a disk: is it connected?', backupdisk: 'The disk for the backup isn’t there.', backupfiles: 'A folder with files is missing on this server, so nothing was sent. Is the disk with the files connected?', backupkey: 'That isn’t the recovery key of the backup.', backupother: 'There is a backup at that place already. To go on with it, enter its recovery key.', backupnewer: 'The backup was made by a newer Attic. Update this one first.', backupbroken: 'Something in the backup is damaged.',
  nobucket: 'There is no bucket of that name.', nostorage: 'The cloud doesn’t take the key, or the key may not list, read, write and delete there.', backupfull: 'The place for the backup is full.', backupwrite: 'Attic may not write there.', backupaway: 'The place for the backup doesn’t answer.', backupvault: 'The settings of the backup can’t be read any more. Set it up again.', backupsignin: 'The drive doesn’t let Attic in any more. Connect it again, under Edit.', backupno: 'You said no over there, so nothing was connected.', backuplate: 'That took too long. Please begin again.', backupwait: 'Please say yes at the drive first.', backupcode: 'That isn’t the code. Copy all of it, or get a new one.',
  backupapp: 'The ID or the secret isn’t right, or the client is of another type than it has to be.', backuppublic: 'Microsoft doesn’t let the app sign in like this yet. Turn on “Allow public client flows” for it.', backupapi: 'The Google Drive API isn’t turned on for your project at Google yet. After you have done that it may take a few minutes.', backupscope: 'The app may not write there. Give it the permissions that are in the help, and connect it again.',
  nodav: 'There is no WebDAV at that address.', backupdav: 'That address doesn’t work. It looks like https://cloud.example.com/remote.php/dav/files/sam.', backupurl: 'That address doesn’t work. It looks like s3.us-west-004.backblazeb2.com, without the bucket.', backuphome: 'A place in your own network can only be set up from home or over your VPN.', backupempty: 'It needs a bucket, a key ID and a secret key.',
  demo: 'That doesn’t work in the demo.', demolink: 'Links of the demo only work where they were made.', crowd: 'The demo is full. Please try again in an hour.', scope: 'The key isn’t allowed to do that.', nopage: 'That isn’t a page Attic can open.', changed: 'Somebody else has changed this page.',
  url: 'That isn’t an address of a website. It begins with https://', shortname: 'Letters, digits and - only.', shortsealed: 'A sealed link can’t be made shorter: its key would have to be on the server.', shortloop: 'That is a short link already.', shortpassword: 'A short link with a name leads here, and names can be guessed. It needs the password.', shortmany: 'You have very many short links. Please delete some first.',
};
export class Trouble extends Error {
  constructor(code, status = 0, params = {}) { super(WORDS[code] || 'Something went wrong.'); Object.assign(this, { code, status, params }); }
}
let confirmer = null; // account.js puts in what asks for the passkey again
export const setConfirmer = (f) => { confirmer = f; };

let version = '';
/** The server has been updated since this website was opened. */
export let old = false;
export async function api(method, path, body, more = {}) {
  let res;
  try {
    res = await fetch(path, { method, credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body), ...more });
  } catch (e) { throw e.name === 'AbortError' ? e : new Trouble('offline'); }
  const now = res.headers.get('X-Attic');
  if (now) { version ||= now; old ||= now !== version; }
  const said = await res.json().catch(() => ({}));
  if (res.ok) return said;
  if (res.status === 401 && said.error === 'signin') dispatchEvent(new Event('attic:out'));
  if (said.error === 'confirm' && confirmer) { await confirmer(); return api(method, path, body, more); }
  throw new Trouble(said.error || 'trouble', res.status, said.params);
}
export const get = (p, more) => api('GET', p, undefined, more), post = (p, b) => api('POST', p, b), put = (p, b) => api('PUT', p, b), del = (p, b) => api('DELETE', p, b);
export const where = (i) => `space=${i.space}&path=${encodeURIComponent(i.path)}`;

// ---- numbers and dates

export function size(n) {
  if (n < 1000) return `${n} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let u = -1;
  do { n /= 1000; u += 1; } while (n >= 999.5 && u < 3);
  return `${n < 9.95 ? n.toFixed(1) : Math.round(n)} ${units[u]}`;
}
const day = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
export function when(sec) {
  if (!sec) return '';
  const d = new Date(sec * 1000), now = new Date(), ago = (now - d) / 1000, days = Math.round((day(now) - day(d)) / 864e5);
  if (ago >= 0 && ago < 60) return 'Just now';
  if (ago >= 0 && ago < 3600) return `${Math.floor(ago / 60)} min ago`;
  if (days === 0) return d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  if (days === 1) return 'Yesterday';
  return d.toLocaleDateString([], { month: 'short', day: 'numeric', ...(d.getFullYear() !== now.getFullYear() && { year: 'numeric' }) });
}
/** The same inside a sentence: “last yesterday”, but “last Jan 5”. */
export const since = (sec) => when(sec).replace(/^(Just|Yesterday)/, (w) => w.toLowerCase());
export const exact = (sec) => (sec ? new Date(sec * 1000).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' }) : '');
export const many = (n, one, more = `${one}s`) => `${n.toLocaleString()} ${n === 1 ? one : more}`;

// ---- telling and asking

/** A long name, shortened in the middle: the beginning and the ending say the most. */
export const brief = (name, max = 34) => { const c = [...name]; return c.length <= max ? name : `${c.slice(0, max - 13).join('')}…${c.slice(-12).join('')}`; };
export const touch = matchMedia('(pointer: coarse)').matches;

/** Where small things belong that lie over the page: into the window that is open, if one is. Nothing outside of it can be pressed. */
const front = () => [...document.querySelectorAll('dialog[open]')].at(-1) || document.body;

let toastEnd;
export function toast(text, { undo, bad } = {}) {
  document.querySelector('.toast')?.remove();
  const el = h('div.toast', { role: 'status', class: bad ? 'bad' : '' }, h('span', text), undo && h('button', { onclick: () => { el.remove(); undo(); } }, 'Undo'));
  const at = front();
  at.append(el);
  if (at !== document.body) at.addEventListener('close', () => { if (el.parentNode === at) document.body.append(el); }, { once: true }); // it outlives the window
  clearTimeout(toastEnd);
  toastEnd = setTimeout(() => el.remove(), undo || bad ? 7000 : 3500);
}
export const oops = (e) => { if (e?.name !== 'AbortError' && e?.code !== 'cancelled') { toast(e.message || String(e), { bad: true }); if (!(e instanceof Trouble)) console.error(e); } };
/** For buttons: does it once at a time and says when it didn't work. */
export const act = (f) => async (ev) => {
  const b = ev?.currentTarget;
  if (b?.disabled) return;
  if (b && 'disabled' in b) b.disabled = true;
  try { await f(ev); } catch (e) { oops(e); } finally { if (b && 'disabled' in b) b.disabled = false; }
};

/** A window in front of the page. close(value) ends it; what it returns is that value (undefined: closed without an answer). */
export function dialog(title, fill, { wide, picture } = {}) {
  return new Promise((done) => {
    const before = document.activeElement;
    const el = h('dialog.modal', { class: wide ? 'wide' : '' });
    let value;
    const close = (v) => { value = v; el.close(); };
    el.addEventListener('close', () => { el.remove(); before?.focus?.(); done(value); });
    el.addEventListener('mousedown', (e) => { if (e.target === el) close(); });
    add(el, [h('div.modal-in', h('div.modal-head', picture, h('h3', title), h('button.icon-btn', { 'aria-label': 'Close', onclick: () => close() }, icon('x'))), fill(close))]);
    document.body.append(el);
    el.showModal();
    el.querySelector('[autofocus]')?.focus();
  });
}
export const sure = (title, text, yes, { danger } = {}) => dialog(title, (close) => [h('p.dialog-text', text),
  h('div.modal-actions', h('button.btn.ghost', { onclick: () => close(false) }, 'Cancel'), h('button.btn', { class: danger ? 'danger' : 'primary', autofocus: true, onclick: () => close(true) }, yes))]);
export function ask(title, { label, value = '', yes = 'Save', select } = {}) {
  return dialog(title, (close) => {
    const input = h('input', { value, autofocus: true, autocomplete: 'off', spellcheck: 'false', maxlength: '255' });
    if (select) setTimeout(() => input.setSelectionRange(0, select));
    return h('form', { onsubmit: (e) => { e.preventDefault(); if (input.value.trim()) close(input.value.trim()); } }, h('label.field', label && h('span', label), input),
      h('div.modal-actions', h('button.btn.ghost', { type: 'button', onclick: () => close() }, 'Cancel'), h('button.btn.primary', yes)));
  });
}

/** A small menu at a button (or where the mouse is). items: [picture, text, what to do, danger] or null for a line. */
export function menu(at, items) {
  const el = h('div.menu', { role: 'menu', popover: 'auto' }, items.filter((i) => i !== false).map((i) => (i ? h('button', { role: 'menuitem', class: i[3] ? 'danger' : '', onclick: () => { el.hidePopover(); act(i[2])(); } }, typeof i[0] === 'string' ? icon(i[0]) : i[0], i[1]) : h('hr'))));
  el.addEventListener('keydown', (e) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key], all = [...el.querySelectorAll('button')];
    if (e.key.startsWith('Arrow')) e.stopPropagation(); // the pictures behind it stay where they are
    if (step) { e.preventDefault(); all.at((all.indexOf(document.activeElement) + step) % all.length).focus(); }
  });
  popup(at, el);
}
/** Puts a small window at a button, or where the mouse is. It goes away with the next press beside it. */
export function popup(at, el) {
  const before = document.querySelector('.menu');
  if (before) { before.hidePopover(); before.remove(); }
  el.classList.toggle('aside', at instanceof Element && !!at.closest('.doc-bar')); // it has nothing to do with a place in the text
  if (mouse) at = mouse;
  el.addEventListener('toggle', (e) => { if (e.newState === 'closed') el.remove(); });
  if (!(at instanceof Element)) stays(el);
  front().append(el);
  el.showPopover();
  const r = at instanceof Element ? at.getBoundingClientRect() : { left: at.x, right: at.x, top: at.y, bottom: at.y }, w = el.offsetWidth, t = el.offsetHeight, { scrollMarginTop: top, scrollMarginBottom: under } = getComputedStyle(el), low = innerHeight - parseFloat(under);
  el.style.left = `${Math.max(8, Math.min(innerWidth - w - 8, at instanceof Element ? r.right - w : r.left))}px`;
  el.style.top = `${r.bottom + t + 4 <= low ? r.bottom + 4 : r.top - t - 4 >= parseFloat(top) ? r.top - t - 4 : low - t}px`;
  // a menu that doesn't fit is moved with the finger, and one can see that there is more of it
  const more = () => el.classList.toggle('goes-on', el.scrollHeight - el.scrollTop - el.clientHeight > 6);
  el.addEventListener('scroll', more, { passive: true });
  more();
  el.querySelector('button')?.focus({ preventScroll: true });
}

/** With the right button of the mouse the browser would close a menu again as soon as the button is let go. So this says itself when it closes. */
function stays(el) {
  const end = new AbortController(), on = (what, f) => addEventListener(what, f, { capture: true, signal: end.signal });
  el.popover = 'manual';
  el.addEventListener('toggle', (e) => { if (e.newState === 'closed') end.abort(); });
  on('pointerdown', (e) => { if (!el.contains(e.target)) el.hidePopover(); });
  on('keydown', (e) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); el.hidePopover(); } });
  on('wheel', (e) => { if (!el.contains(e.target)) el.hidePopover(); });
}
/** The button with what one can do with a thing. The right button of the mouse opens the same menu, anywhere on the thing. f gets the place for the menu. */
export const quick = (name, f) => h('button.icon-btn.quick', { type: 'button', 'aria-label': `What to do with ${name}`, onclick: (e) => { e.stopPropagation(); f(e.currentTarget); } }, icon('more'));
const THINGS = '.r, .cell, .mini, .hero-top, .leaf, .group, .card-of, .share, .opt';
let mouse = null; // where it is, while it opens a menu
addEventListener('contextmenu', (e) => {
  if (e.target.closest('input, textarea, [contenteditable], dialog, .menu')) return;
  const thing = e.target.closest(THINGS), b = thing ? [...thing.querySelectorAll('.quick')].find((x) => x.closest(THINGS) === thing) : !e.target.closest('a, button, .head') && e.target.closest('.main')?.querySelector('.quick-here');
  if (!b) return;
  e.preventDefault();
  mouse = { x: e.clientX, y: e.clientY };
  try { b.click(); } finally { mouse = null; }
});

/** Shows as many whole rows of a grid as make sense, at least about twelve things: half a row looks as if something was missing. */
export function wholeRows(grid) {
  const all = [...grid.children];
  new ResizeObserver(() => { const n = getComputedStyle(grid).gridTemplateColumns.split(' ').length, show = Math.max(1, Math.floor(Math.max(12, n * 2) / n)) * n; all.forEach((x, i) => { x.hidden = i >= show; }); }).observe(grid);
  return grid;
}
export const empty = (pic, title, text, ...more) => h('div.empty', h('div.empty-icon', icon(pic)), h('b', title), text && h('p', text), ...more);
/** A passage in which words were found: the server puts two signs around them. */
export const marked = (t) => t.split(/(\x02[^\x03]*\x03)/).map((x) => (x[0] === '\x02' ? h('mark', x.slice(1, -1)) : x));
export const spinner = () => h('div.spinner', { 'aria-label': 'Loading' });
export const copyText = async (text) => {
  if (navigator.clipboard) await navigator.clipboard.writeText(text);
  else { // without https a browser has only the old way
    const was = document.activeElement, el = h('textarea.out-of-sight', { readonly: true, 'aria-hidden': 'true', tabindex: '-1' });
    el.value = text;
    ([...document.querySelectorAll('dialog[open]')].at(-1) || document.body).append(el);
    el.select();
    const done = document.execCommand('copy');
    el.remove();
    was?.focus?.();
    if (!done) throw new Error('The browser doesn’t let Attic copy it. Please select it and copy it by hand.');
  }
  toast('Copied');
};

// ---- what kind of file something is

const KINDS = { image: ['image', 'jpg jpeg png gif webp avif heic heif bmp tif tiff svg'], video: ['play', 'mp4 mov m4v webm mkv avi'], audio: ['music', 'mp3 m4a aac ogg opus wav flac'], pdf: ['page', 'pdf'], sheet: ['sheet', 'xls xlsx ods csv tsv numbers'],
  text: ['page', 'txt md markdown log rtf'], doc: ['page', 'doc docx odt pages'], slides: ['image', 'ppt pptx odp key'], code: ['code', 'js mjs ts json yml yaml toml ini conf sh py go rs c h cpp java css html htm xml sql php rb swift env dockerfile'], zip: ['box', 'zip tar gz tgz 7z rar bz2 xz dmg iso'] };
const BY = Object.fromEntries(Object.entries(KINDS).flatMap(([k, [pic, list]]) => list.split(' ').map((e) => [e, [k, pic]])));
export const ending = (name) => (name.includes('.', 1) ? name.slice(name.lastIndexOf('.') + 1).toLowerCase() : '');
export const kind = (i) => (i.folder ? ['folder', 'folder'] : BY[ending(i.name)] || ['other', 'page']);
const PICTURED = new Set('jpg jpeg png gif webp avif heic heif tif tiff pdf'.split(' '));
export const hasPicture = (i) => !i.folder && !i.far && PICTURED.has(ending(i.name));
// Where a file is: somebody's own, an old version, a thing in a share (i.share is the link then) or on another server (i.far)
const inShare = (i) => `item=${i.item}&path=${encodeURIComponent(i.path)}`;
export const thumbUrl = (i, large) => `${i.share ? `/api/s/${i.share}/thumb?${inShare(i)}` : `/api/thumb?${where(i)}`}&v=${i.time}-${i.size}${large ? '&large=1' : ''}`;
export const rawUrl = (i, more = '') => (i.far ? `/api/servers/${i.far}/raw?path=${encodeURIComponent(i.path)}${more && `&${more}`}` : i.version ? `/api/versions/${i.version}?${more}` : `${i.share ? `/api/s/${i.share}/raw?${inShare(i)}` : `/api/raw?${where(i)}`}${more && `&${more}`}`);
export const save = (href) => { const a = h('a', { href, download: '' }); document.body.append(a); a.click(); a.remove(); };
export const remember = (k, v) => { try { if (v === undefined) return localStorage.getItem(`attic_${k}`); localStorage.setItem(`attic_${k}`, v); } catch { /* a private window */ } return null; };
/** What something is called where it stands by itself: a page has a title, not a file name. */
const isPage = (i) => !i.folder && !i.far && !i.share && /^Documents\/.*\.md$/i.test(i.path || '');
export const titled = (i) => (isPage(i) ? i.name.replace(/\.md$/i, '') : i.name);
/** The small square in front of a name; for pictures it is the picture. */
export function tile(i, big) {
  const page = isPage(i), [k, pic] = page ? ['page', 'page'] : kind(i), el = h(big ? 'div.cover' : 'span.ic', { class: `k-${k}` }, page && i.icon ? h('span.emo', i.icon) : icon(pic));
  if (big && !i.folder && !page && ending(i.name)) el.append(h('span.ext', ending(i.name).slice(0, 5).toUpperCase()));
  if (hasPicture(i) && !i.until) { // (what is in the trash has none)
    const img = h('img', { loading: 'lazy', decoding: 'async', alt: '', src: i.picture || thumbUrl(i) });
    img.addEventListener('load', () => el.classList.add('has-pic'));
    img.addEventListener('error', () => img.remove());
    el.append(img);
  }
  return el;
}

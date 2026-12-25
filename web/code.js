// Colors for code: comments, words of the language, texts, numbers. Not a parser, but good enough to read by.
const WORDS = new Set(('abstract and as assert async await begin bool boolean break byte case catch char class const constructor continue debugger declare def default defer del delete do done double elif else elseif elsif end enum except export exports extends extern False fi final finally float fn for foreach from func function get global go goto if impl implements import in include inline instanceof int interface internal is lambda let local long loop match mod module mut namespace new nil None nonlocal not null NULL nullptr of operator or override package pass private protected protocol pub public raise range readonly record require return self set short signed sizeof static string struct super switch template then this throw throws trait True true false try type typedef typeof undefined union unless unsafe unsigned until use using val var virtual void volatile when where while with yield ' +
  'SELECT FROM WHERE INSERT INTO VALUES UPDATE SET DELETE CREATE TABLE INDEX VIEW DROP ALTER ADD COLUMN PRIMARY KEY FOREIGN REFERENCES JOIN LEFT RIGHT INNER OUTER FULL ON USING GROUP BY ORDER HAVING LIMIT OFFSET UNION ALL DISTINCT AS AND OR NOT NULL IN IS LIKE BETWEEN EXISTS CASE WHEN THEN ELSE END ASC DESC DEFAULT UNIQUE BEGIN COMMIT ROLLBACK WITH GRANT ' +
  'FROM RUN CMD COPY ADD ENV ARG WORKDIR EXPOSE ENTRYPOINT VOLUME USER LABEL HEALTHCHECK echo exit export sudo cd source alias').split(' '));
const HASH = 'py python sh bash shell zsh console yaml yml toml ruby rb perl pl r dockerfile docker makefile make ini conf nginx powershell ps1 elixir nim tcl env properties caddyfile hcl tf terraform'.split(' '), DASH = 'sql lua haskell hs ada elm psql mysql'.split(' '), MARKUP = 'html xml svg vue xhtml rss plist'.split(' '), NONE = ['', 'text', 'txt', 'plain', 'plaintext', 'markdown', 'md', 'mermaid', 'mermaidjs', 'log', 'none'];
const TEXTS = String.raw`"""[\s\S]*?"""|'''[\s\S]*?'''|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|` + '`(?:\\\\.|[^`\\\\])*`';
const make = (comment) => new RegExp(`(?<com>${comment})|(?<str>${TEXTS})|(?<num>\\b(?:0x[\\da-f_]+|\\d[\\d_]*(?:\\.\\d+)?(?:e[+-]?\\d+)?)\\b)|(?<var>\\$\\{?[\\w@#?*]+\\}?|@[A-Za-z][\\w.]*)|(?<id>[\\p{L}_][\\p{L}\\d_]*(?:-(?=\\p{L})[\\p{L}\\d_]+)*)`, 'giu');
const C = make(String.raw`\/\/[^\n]*|\/\*[\s\S]*?(?:\*\/|$)`), H = make(String.raw`(?<![^\s;])#[^\n]*`), D = make(String.raw`--[^\n]*|\/\*[\s\S]*?(?:\*\/|$)`), X = /(?<com><!--[\s\S]*?(?:-->|$))|(?<=<\/?)(?<key>[\w:.-]+)|(?<str>"[^"]*"|'[^']*')|(?<var>[\w:.-]+)(?==["'])/g;

/** Where the colors go: [from, to, kind] */
export function colors(text, info) {
  const lang = info.trim().split(/[\s{:,]/)[0].toLowerCase(), out = [];
  if (NONE.includes(lang) || text.length > 60000) return out;
  if (lang === 'diff' || lang === 'patch') {
    for (const m of text.matchAll(/^([+-])(?!\1\1).*$/gm)) out.push([m.index, m.index + m[0].length, m[1] === '+' ? 'add' : 'del']);
    return out;
  }
  const re = MARKUP.includes(lang) ? X : HASH.includes(lang) ? H : DASH.includes(lang) ? D : C;
  for (const m of text.matchAll(re)) {
    const end = m.index + m[0].length;
    let k = Object.keys(m.groups).find((g) => m.groups[g] !== undefined);
    if (k === 'str' && /^\s*:/.test(text.slice(end, end + 3)) && /^(json|jsonc|json5|js|ts|yaml|yml)$/.test(lang)) k = 'key';
    if (k === 'id') {
      if (/^(ya?ml|toml|ini|properties|env|conf)$/.test(lang) && /^\s*[:=]/.test(text.slice(end, end + 3))) k = 'key';
      else if (WORDS.has(m[0]) || (DASH.includes(lang) && WORDS.has(m[0].toUpperCase()))) k = 'kw';
      else if (text[end] === '(') k = 'fn';
      else if (/^\p{Lu}\p{L}*\p{Ll}/u.test(m[0])) k = 'cls';
      else continue;
    }
    out.push([m.index, end, k]);
  }
  return out;
}
export const LANGS = { '': 'Plain text', bash: 'Bash', c: 'C', cpp: 'C++', csharp: 'C#', css: 'CSS', diff: 'Diff', dockerfile: 'Dockerfile', go: 'Go', groovy: 'Groovy', html: 'HTML', ini: 'INI', java: 'Java', javascript: 'JavaScript', json: 'JSON', kotlin: 'Kotlin', lua: 'Lua', markdown: 'Markdown', mermaid: 'Diagram (Mermaid)', nginx: 'Nginx', php: 'PHP', powershell: 'PowerShell', python: 'Python', ruby: 'Ruby', rust: 'Rust', sql: 'SQL', swift: 'Swift', toml: 'TOML', typescript: 'TypeScript', xml: 'XML', yaml: 'YAML' };
const SHORT = { js: 'javascript', ts: 'typescript', py: 'python', sh: 'bash', shell: 'bash', yml: 'yaml', rb: 'ruby', rs: 'rust', cs: 'csharp', docker: 'dockerfile', md: 'markdown', mermaidjs: 'mermaid', text: '', txt: '', none: '' };
export const langOf = (info) => { const l = info.trim().split(/[\s{:,]/)[0].toLowerCase(); return SHORT[l] ?? l; };

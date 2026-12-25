// Every date field has the calendar (issue #521, UJ-17.S181): an <input> of a template that takes a date carries `skDate` (ui/date-input.ts), and its component
// imports the directive, without which the attribute does nothing. A field takes a date when it is of type="date", when its placeholder is the pattern of a
// date (TT.MM.JJJJ in the German dictionary), or when it is a text field with the keypad of numbers whose data-e2e name ends in the name of a day.
// Run by `npm run check:sheets`.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = process.argv[2] ?? join(dirname(fileURLToPath(import.meta.url)), '..');
const app = join(root, 'src', 'app');
const i18n = join(root, 'src', 'i18n', 'de-CH');

const patterns = new Set();
for (const file of existsSync(i18n) ? readdirSync(i18n) : [])
  for (const [key, text] of Object.entries(JSON.parse(readFileSync(join(i18n, file), 'utf8'))))
    if (/^TT\.MM\.JJJJ$/.test(text)) patterns.add(`${file.slice(0, -5)}.${key}`);

function* walk(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) yield* walk(path);
    else if (/\.(html|ts)$/.test(entry.name) && !/\.spec\.ts$/.test(entry.name)) yield path;
  }
}

const DAY = /(^|\.)(date|day|birth|birthDate|birthday|from|until|first|last|firstDay|lastDay|since)$/;
const attribute = (tag, name) => new RegExp(`\s\[?(?:attr\.)?${name}\]?="([^"]*)"`).exec(tag)?.[1] ?? '';

function takesDate(tag) {
  if (attribute(tag, 'type') === 'date') return true;
  const placeholder = attribute(tag, 'placeholder');
  if (placeholder === 'TT.MM.JJJJ' || [...patterns].some((key) => placeholder.includes(`'${key}'`))) return true;
  return attribute(tag, 'inputmode') === 'numeric' && DAY.test(attribute(tag, 'data-e2e'));
}

const problems = [];
let fields = 0;
for (const file of walk(app)) {
  const text = readFileSync(file, 'utf8');
  let has = false;
  for (const m of text.matchAll(/<input\b(?:[^>"]|"[^"]*")*>/g)) {
    const marked = /\sskDate(\s|>|$)/.test(m[0]);
    has ||= marked;
    if (marked) fields++;
    if (!marked && takesDate(m[0]))
      problems.push(
        `${relative(root, file)}:${text.slice(0, m.index).split('\n').length}: a date field without skDate`,
      );
  }
  const component = file.replace(/\.html$/, '.ts');
  if (has && existsSync(component) && !/imports: \[[^\]]*\bDateDots\b/.test(readFileSync(component, 'utf8')))
    problems.push(`${relative(root, component)}: a template with skDate, and DateDots is not in the imports`);
}
if (problems.length > 0) {
  console.error(problems.join('\n'));
  process.exit(1);
}
console.log(`date fields: ok: ${fields} fields with the calendar`);

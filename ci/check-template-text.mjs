// Text gate (ADR-15: four locales, all complete): a template holds no text of its own. Every word a
// person reads comes from a dictionary through i18n.t('feature.key'), so it exists in all four
// locales (ci/check-locales.mjs) and its key is typed (core/i18n/keys.ts).
//
// Checked in the templates of frontend/src/app (.html files and inline `template:` strings of
// components; specs are exempt):
//   - text nodes: only white space, punctuation and symbols are allowed (the allow-list: a dash,
//     a slash, a colon, a bullet, an arrow, …). A letter or a digit is hard-coded text;
//   - string literals inside {{ … }} other than the arguments of a t(…) call: {{ ok ? 'Ja' : 'Nein' }};
//   - the attributes a person reads or hears, when they are plain text and not bound:
//     aria-label, title, placeholder, alt, … and the label, help and error of sk-field.
// Structure is not text: tags, bindings, @if/@for/@switch blocks and comments are skipped.
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const option = (name) => process.argv.find((a) => a.startsWith(`--${name}=`))?.slice(name.length + 3);
const root = option('root') ?? join(dirname(fileURLToPath(import.meta.url)), '..');
const app = join(root, 'frontend', 'src', 'app');

function* walk(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name !== 'gen') yield* walk(path);
    } else if (/\.(html|ts)$/.test(entry.name) && !entry.name.endsWith('.spec.ts')) yield path;
  }
}

const WORD = /[\p{L}\p{N}]/u;
const ENTITY = /&#?[a-z0-9]+;/gi;
const TEXT_ATTRIBUTE =
  /\s(aria-label|aria-description|aria-placeholder|aria-roledescription|aria-valuetext|title|placeholder|alt|label|help|error)\s*=\s*(?:"([^"]*)"|'([^']*)')/gi;
const short = (text) => text.trim().replace(/\s+/g, ' ').slice(0, 60);

// The index just after the bracket that closes the one at `open`, strings skipped.
function closing(text, open, left, right) {
  let depth = 0;
  for (let i = open; i < text.length; i++) {
    const c = text[i];
    if (c === '"' || c === "'" || c === '`') {
      i = text.indexOf(c, i + 1);
      if (i < 0) return text.length;
    } else if (c === left) depth++;
    else if (c === right && --depth === 0) return i + 1;
  }
  return text.length;
}

// The findings of one template: [{ index, message }].
function judge(template) {
  const found = [];
  let text = '';
  let textStart = 0;
  const flush = () => {
    if (WORD.test(text.replace(ENTITY, '')))
      found.push({
        index: textStart + text.search(/\S/),
        message: `hard-coded text "${short(text)}"; use i18n.t('feature.key')`,
      });
    text = '';
  };
  let i = 0;
  while (i < template.length) {
    const rest = template.slice(i, i + 12);
    let end = -1;
    if (rest.startsWith('<!--')) {
      end = template.indexOf('-->', i);
      end = end < 0 ? template.length : end + 3;
    } else if (/^<[a-zA-Z/]/.test(rest)) {
      // A tag, up to its `>` outside of attribute values.
      end = i + 1;
      while (end < template.length && template[end] !== '>') {
        const c = template[end];
        if (c === '"' || c === "'") {
          end = template.indexOf(c, end + 1);
          if (end < 0) end = template.length - 1;
        }
        end++;
      }
      end++;
      const tag = template.slice(i, end);
      for (const attribute of tag.matchAll(TEXT_ATTRIBUTE)) {
        const value = attribute[2] ?? attribute[3];
        if (WORD.test(value.replace(ENTITY, '')))
          found.push({
            index: i + attribute.index + 1,
            message: `hard-coded text in the attribute ${attribute[1]}="${short(value)}"; bind it: [${attribute[1].startsWith('aria-') ? 'attr.' : ''}${attribute[1]}]="i18n.t('feature.key')"`,
          });
      }
    } else if (rest.startsWith('{{')) {
      end = template.indexOf('}}', i);
      end = end < 0 ? template.length : end + 2;
      // The arguments of t(…) are keys and parameters; any other string literal is text.
      let expression = template.slice(i + 2, end - 2);
      for (let call = expression.search(/\bt\s*\(/); call >= 0; call = expression.search(/\bt\s*\(/)) {
        const open = expression.indexOf('(', call);
        expression =
          expression.slice(0, call) + ' '.repeat(open - call) + expression.slice(closing(expression, open, '(', ')'));
      }
      for (const literal of expression.matchAll(/"([^"]*)"|'([^']*)'|`([^`]*)`/g)) {
        const value = literal[1] ?? literal[2] ?? literal[3];
        if (WORD.test(value))
          found.push({ index: i, message: `hard-coded text "${short(value)}" in {{ … }}; use i18n.t('feature.key')` });
      }
    } else if (/^@[a-z]/.test(rest)) {
      // A block: @if (…) {, @else {, @for (…; track …) {, @case (…) {, @let name = …;
      if (rest.startsWith('@let ')) {
        end = template.indexOf(';', i);
        end = end < 0 ? template.length : end + 1;
      } else {
        end = i + 1;
        while (end < template.length && template[end] !== '{') {
          end = template[end] === '(' ? closing(template, end, '(', ')') : end + 1;
        }
        end++;
      }
    }
    if (end < 0) {
      if (!text) textStart = i;
      text += template[i];
      i++;
    } else {
      flush();
      i = end;
    }
  }
  flush();
  return found;
}

const problems = [];
let templates = 0;
for (const file of walk(app)) {
  const name = relative(root, file).replaceAll('\\', '/');
  const source = readFileSync(file, 'utf8');
  // [offset of the template in the file, template]
  const parts = [];
  if (name.endsWith('.html')) parts.push([0, source]);
  else {
    for (const inline of source.matchAll(
      /\btemplate\s*:\s*(?:`((?:[^`\\]|\\.)*)`|'((?:[^'\\\n]|\\.)*)'|"((?:[^"\\\n]|\\.)*)")/g,
    )) {
      const body = inline[1] ?? inline[2] ?? inline[3];
      parts.push([inline.index + inline[0].length - body.length - 1, body]);
    }
  }
  for (const [offset, template] of parts) {
    templates++;
    for (const { index, message } of judge(template)) {
      const line = source.slice(0, offset + index).split('\n').length;
      problems.push(`${name}:${line}: ${message}`);
    }
  }
}

if (templates === 0) {
  console.error('template-text: not measured: no template under frontend/src/app');
  process.exit(2);
}
if (problems.length) {
  for (const p of problems) console.error(`template-text: ${p}`);
  process.exit(1);
}
console.log(`template-text: ok (${templates} templates without hard-coded text; every text comes from i18n.t)`);

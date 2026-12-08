// Text gate (ADR-15: four locales, all complete): a template holds no text of its own. Every word a
// person reads comes from a dictionary through i18n.t('feature.key'), so it exists in all four
// locales (ci/check-locales.mjs) and its key is typed (core/i18n/keys.ts).
//
// Checked in the templates of frontend/src/app (.html files and inline `template:` strings of
// components; specs are exempt):
//   - text nodes: only white space, punctuation and symbols are allowed (the allow-list: a dash,
//     a slash, a colon, a bullet, an arrow, …). A letter or a digit is hard-coded text;
//   - string literals inside {{ … }}: {{ ok ? 'Ja' : 'Nein' }};
//   - the attributes a person reads or hears: aria-label, title, placeholder, alt, … and the label,
//     help and error of sk-field. Written plain (title="Abmelden") the value is text; bound
//     ([title]="…", [attr.aria-label]="…") its string literals are judged like those of {{ … }}.
// A string literal of an expression is not text when it is an argument of a t(…) call (a key, a
// parameter), an operand of a comparison (state() === 'sending') or an argument of a pipe
// (| date: 'HH:mm').
// Structure is not text: tags, other bindings, @if/@for/@switch blocks and comments are skipped.
//
// And in the TypeScript of frontend/src/app: a string literal that reads like words, which a
// template would only pass on ({{ label }}). The rules stand at judgeTypeScript below.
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
const TEXT_ATTRIBUTES =
  'aria-label|aria-description|aria-placeholder|aria-roledescription|aria-valuetext|title|placeholder|alt|label|help|error';
const TEXT_ATTRIBUTE = new RegExp(String.raw`\s(${TEXT_ATTRIBUTES})\s*=\s*(?:"([^"]*)"|'([^']*)')`, 'gi');
// [title]="…", [attr.aria-label]="…", [aria-label]="…"
const BOUND_TEXT_ATTRIBUTE = new RegExp(
  String.raw`\s\[(?:attr\.)?(${TEXT_ATTRIBUTES})\]\s*=\s*(?:"([^"]*)"|'([^']*)')`,
  'gi',
);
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

// An expression with the arguments of its pipes blanked: `when() | date: 'HH:mm'` keeps
// `when() | `. A pipe reaches to the end of the expression or of the brackets it stands in.
function withoutPipeArguments(expression) {
  let out = '';
  let depth = 0;
  let pipeDepth = -1; // the bracket depth of the pipe whose arguments are being blanked
  for (let i = 0; i < expression.length; i++) {
    const c = expression[i];
    if (c === '"' || c === "'" || c === '`') {
      let end = expression.indexOf(c, i + 1);
      if (end < 0) end = expression.length - 1;
      out += pipeDepth < 0 ? expression.slice(i, end + 1) : ' '.repeat(end + 1 - i);
      i = end;
      continue;
    }
    if (c === '(' || c === '[' || c === '{') depth++;
    else if (c === ')' || c === ']' || c === '}') {
      depth--;
      if (depth < pipeDepth) pipeDepth = -1;
    } else if (c === '|' && expression[i + 1] !== '|' && expression[i - 1] !== '|' && pipeDepth < 0) {
      pipeDepth = depth;
      out += c;
      continue;
    }
    out += pipeDepth < 0 || depth < pipeDepth ? c : ' ';
  }
  return out;
}

// The string literals of a template expression that are text: every literal with a letter or a
// digit, except the arguments of t(…) (keys and parameters), the operands of a comparison (a state
// name: state() === 'sending') and the arguments of a pipe (a format: | date: 'HH:mm').
function textLiterals(expression) {
  for (let call = expression.search(/\bt\s*\(/); call >= 0; call = expression.search(/\bt\s*\(/)) {
    const open = expression.indexOf('(', call);
    expression =
      expression.slice(0, call) + ' '.repeat(open - call) + expression.slice(closing(expression, open, '(', ')'));
  }
  expression = withoutPipeArguments(expression);
  const found = [];
  for (const literal of expression.matchAll(/"([^"]*)"|'([^']*)'|`([^`]*)`/g)) {
    const value = literal[1] ?? literal[2] ?? literal[3];
    if (!WORD.test(value)) continue;
    const before = expression.slice(0, literal.index);
    const after = expression.slice(literal.index + literal[0].length);
    if (/[!=]==?\s*$/.test(before) || /^\s*[!=]==?/.test(after)) continue;
    found.push(value);
  }
  return found;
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
      for (const attribute of tag.matchAll(BOUND_TEXT_ATTRIBUTE)) {
        for (const value of textLiterals(attribute[2] ?? attribute[3]))
          found.push({
            index: i + attribute.index + 1,
            message: `hard-coded text "${short(value)}" in the bound attribute [${attribute[1]}]; use i18n.t('feature.key')`,
          });
      }
    } else if (rest.startsWith('{{')) {
      end = template.indexOf('}}', i);
      end = end < 0 ? template.length : end + 2;
      for (const value of textLiterals(template.slice(i + 2, end - 2)))
        found.push({ index: i, message: `hard-coded text "${short(value)}" in {{ … }}; use i18n.t('feature.key')` });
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

// --- text in TypeScript ---------------------------------------------------------------------------
// A text that a template only passes on, `label = 'Speichern'` shown as {{ label }}, is hard-coded
// just the same. A string literal in a component, page or service counts as text when it reads
// like words: two words in a row ("Wir senden einen Link"), or a capitalised word of four letters
// or more that stands alone ("Speichern", "3 Module"). Class lists, paths, keys, state names,
// bindings and identifiers do not read like that. Not judged: comments, imports, inline
// templates (judged above), `selector:`, the values of host bindings and listeners
// ('[class.x]': "…", '(click)': "…") and of `class:`, the arguments of an Error (Error(…),
// new RpcError(code, '…'): any constructor named …Error; its message is for the log) and of a
// console call, of the window's open(…) (a target, 'noopener noreferrer'), a literal in brackets
// from end to end (a media query: '(pointer: coarse)'), the selector of querySelector and
// friends, a list of CSS selectors wherever it
// stands (const FOCUSABLE = 'a[href], button, input'), the dictionaries' own code (core/i18n,
// *.i18n.ts) and specs.
const NAMES = new Set([
  // KeyboardEvent.key
  ...['Enter', 'Escape', 'Space', 'Backspace', 'Delete', 'Home', 'Shift', 'Control', 'Meta', 'Insert', 'Clear'],
  // HTTP
  ...['Authorization', 'Bearer', 'Accept', 'Strict'],
]);
const TWO_WORDS = /(?<![\p{L}\p{N}_\-./:@#$'"])\p{L}{2,}[,;:!?]?\s+\p{L}{2,}(?![\p{L}\p{N}_\-(./=:'"])/u;
const CAPITALISED = /(?:^|[\s(])\p{Lu}\p{Ll}{3,}(?=$|[\s.,;:!?…)])/u;
// A media query: (feature), (feature: value), joined by "and" or "or".
const MEDIA_QUERY = /^\(\s*[a-z-]+\s*(:[^()]*)?\)(\s+(and|or)\s+\([^()]*\))*$/;
const NOT_TEXT_AFTER = [/\b(?:import|from)\s*$/, /\bimport\(\s*$/, /\b(?:selector|template|templateUrl|class)\s*:\s*$/];
// A call whose arguments are not text, by the name in front of its "(".
const NOT_TEXT_IN =
  /(?:\b(?:[A-Z]\w*)?Error|\bquerySelector|\bquerySelectorAll|\bclosest|\bmatches|\bconsole\.\w+|(?<![.\w])open|\bwindow\.open)\s*$/;

// What stands in front of the "(" of the call whose argument list is open at the end of `code`:
// for `throw new RpcError("", ` that is `throw new RpcError`. Empty when the end of `code` is not
// directly inside a call (also inside an object or array literal that is an argument).
function openCall(code) {
  let depth = 0;
  for (let i = code.length - 1; i >= 0; i--) {
    const c = code[i];
    if (c === ')' || c === ']' || c === '}') depth++;
    else if (c === '(' || c === '[' || c === '{') {
      if (depth === 0) return c === '(' ? code.slice(0, i) : '';
      depth--;
    }
  }
  return '';
}

// A list of CSS selectors: 'a[href], button, input', '[tabindex]:not([disabled])', 'nav > ul li'.
// Every part is an element name of HTML (or one of ours, sk-…, or none) with attribute, class, id
// and pseudo-class parts, and the whole holds a sign that words do not: , [ > # . : * ~ +
const ELEMENTS = new Set(
  (
    'a abbr area article aside audio body button details dialog div fieldset footer form h1 h2 h3 h4 h5 h6 header ' +
    'html iframe img input label legend li main nav ol optgroup option p section select span summary svg table ' +
    'tbody td textarea th thead tr ul video'
  ).split(' '),
);
const COMPOUND = /^([a-z][a-z0-9-]*|\*)?((?:\[[^\]]+\]|[.#][\w-]+|::?[a-z-]+(?:\([^()]*\))?)*)$/;
function isSelectorList(text) {
  if (!/[,[>#.:*~+]/.test(text)) return false;
  return text.split(',').every((selector) => {
    const compounds = selector
      .trim()
      .split(/\s*[>+~]\s*|\s+/)
      .filter(Boolean);
    return (
      compounds.length > 0 &&
      compounds.every((compound) => {
        const parts = compound.match(COMPOUND);
        if (!parts || compound === '') return false;
        const element = parts[1];
        return element === undefined || element === '*' || ELEMENTS.has(element) || element.startsWith('sk-');
      })
    );
  });
}

// The string literals of TypeScript source: [{ index, value, before }], `before` being the code
// in front of the literal with comments removed and every earlier literal written as "".
function literals(source, offset = 0) {
  const found = [];
  let code = '';
  let i = 0;
  const regexMayStart = () => /(?:^|[(,=:[!&|?{};]|\breturn|\btypeof)\s*$/.test(code);
  const add = (index, value) => {
    found.push({ index: offset + index, value, before: code.slice(-200), previous: found[found.length - 1]?.value });
    code += '""';
  };
  while (i < source.length) {
    const c = source[i];
    const next = source[i + 1];
    if (c === '/' && next === '/') {
      while (i < source.length && source[i] !== '\n') i++;
    } else if (c === '/' && next === '*') {
      const end = source.indexOf('*/', i + 2);
      i = end < 0 ? source.length : end + 2;
    } else if (c === '/' && regexMayStart()) {
      // A regular expression: up to its closing slash outside of a character class.
      let inClass = false;
      for (i++; i < source.length && source[i] !== '\n'; i++) {
        if (source[i] === '\\') i++;
        else if (source[i] === '[') inClass = true;
        else if (source[i] === ']') inClass = false;
        else if (source[i] === '/' && !inClass) break;
      }
      i++;
      code += '/r/';
    } else if (c === '"' || c === "'") {
      const start = i;
      let value = '';
      for (i++; i < source.length && source[i] !== c && source[i] !== '\n'; i++) {
        if (source[i] === '\\') value += source[++i] === 'n' ? ' ' : (source[i] ?? '');
        else value += source[i];
      }
      i++;
      add(start, value);
    } else if (c === '`') {
      const start = i;
      let value = '';
      const nested = [];
      i++;
      while (i < source.length && source[i] !== '`') {
        if (source[i] === '\\') {
          value += source[i + 1] === 'n' ? ' ' : (source[i + 1] ?? '');
          i += 2;
        } else if (source[i] === '$' && source[i + 1] === '{') {
          // An interpolation stands for a value (a number, here); its own literals are judged too.
          const open = i + 1;
          const end = closing(source, open, '{', '}');
          nested.push(...literals(source.slice(open + 1, end - 1), offset + open + 1));
          value += '0';
          i = end;
        } else value += source[i++];
      }
      i++;
      add(start, value);
      found.push(...nested);
    } else {
      code += c;
      i++;
    }
  }
  return found;
}

// The findings of one TypeScript file: [{ index, message }].
function judgeTypeScript(source) {
  const found = [];
  for (const { index, value, before, previous } of literals(source)) {
    const text = value.trim();
    if (NAMES.has(text)) continue;
    // A media query: matchMedia('(pointer: coarse)'). Only that shape: '(Entwurf)' is a text.
    if (MEDIA_QUERY.test(text)) continue;
    if (!TWO_WORDS.test(text) && !CAPITALISED.test(text)) continue;
    if (NOT_TEXT_AFTER.some((pattern) => pattern.test(before))) continue;
    if (NOT_TEXT_IN.test(openCall(before))) continue;
    if (isSelectorList(text)) continue;
    // The value of a host binding or listener: '[attr.aria-invalid]': "field.error() ? 'true' : null".
    if (/""\s*:\s*$/.test(before) && /^[[(]/.test(previous ?? '')) continue;
    found.push({
      index,
      message: `hard-coded text "${short(text)}" in TypeScript; a text a person reads comes from i18n.t('feature.key')`,
    });
  }
  return found;
}

const problems = [];
let templates = 0;
let scripts = 0;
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
  if (name.endsWith('.ts') && !name.endsWith('.i18n.ts') && !name.includes('/core/i18n/')) {
    scripts++;
    for (const { index, message } of judgeTypeScript(source)) {
      const line = source.slice(0, index).split('\n').length;
      problems.push(`${name}:${line}: ${message}`);
    }
  }
}

if (templates === 0 || scripts === 0) {
  console.error('template-text: not measured: no template or no TypeScript file under frontend/src/app');
  process.exit(2);
}
if (problems.length) {
  for (const p of problems) console.error(`template-text: ${p}`);
  process.exit(1);
}
console.log(
  `template-text: ok (${templates} templates and ${scripts} TypeScript files without hard-coded text; every text comes from i18n.t)`,
);

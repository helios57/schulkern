// Theme gate (AGENTS.md §5 Theme, ADR-26): no raw colour outside src/styles/tokens.css, and
// nothing that needs 'unsafe-inline' styles. ESLint enforces the same for component styles and
// style attributes with better positions; this check also covers stylesheets.
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const src = join(root, 'frontend', 'src');

function* walk(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name !== 'gen') yield* walk(path);
    } else if (/\.(css|html|ts)$/.test(entry.name)) yield path;
  }
}

const HEX = /#(?:[0-9a-f]{8}|[0-9a-f]{6}|[0-9a-f]{3,4})\b/i;
const FUNCTION = /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch)\(/i;
const INLINE_STYLE = /\sstyle\s*=\s*["']/i;

const problems = [];
let files = 0;
for (const file of walk(src)) {
  const name = relative(root, file).replaceAll('\\', '/');
  if (name === 'frontend/src/styles/tokens.css') continue;
  files++;
  readFileSync(file, 'utf8')
    .split('\n')
    .forEach((line, i) => {
      // `color-mix(in oklch, var(--sk-warn) 35%, transparent)` mixes tokens; it names a colour space, not a colour.
      const code = line.replace(/color-mix\(in [a-z]+,/gi, 'color-mix(');
      if (HEX.test(code) || FUNCTION.test(code)) problems.push(`${name}:${i + 1}: colour literal; use a --sk-* token`);
      if (!name.endsWith('.css') && INLINE_STYLE.test(code))
        problems.push(`${name}:${i + 1}: style attribute; use a class or [style.prop]`);
    });
}

if (files === 0) {
  console.error('styles: not measured: no files under frontend/src');
  process.exit(2);
}
if (problems.length) {
  for (const p of problems) console.error(`styles: ${p}`);
  process.exit(1);
}
console.log(`styles: ok (${files} files without colour literals or style attributes)`);

// Locale gate (ADR-15): every dictionary exists in all four locales with the same keys, no empty
// text, no key twice, the same placeholders, and de-CH without the sharp s.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const base = join(root, 'frontend', 'src', 'i18n');
const LOCALES = ['de-CH', 'fr-CH', 'it-CH', 'en'];

const problems = [];
const features = new Set();
for (const locale of LOCALES) {
  if (!existsSync(join(base, locale))) {
    problems.push(`${locale}: the directory is missing`);
    continue;
  }
  for (const name of readdirSync(join(base, locale))) if (name.endsWith('.json')) features.add(name);
}

const placeholders = (text) =>
  [...text.matchAll(/\{(\w+)\}/g)]
    .map((m) => m[1])
    .sort()
    .join(',');
let keys = 0;
for (const feature of [...features].sort()) {
  const dictionaries = {};
  for (const locale of LOCALES) {
    const path = join(base, locale, feature);
    if (!existsSync(path)) problems.push(`${locale}/${feature}: missing`);
    else {
      const text = readFileSync(path, 'utf8');
      dictionaries[locale] = JSON.parse(text);
      // JSON.parse keeps the last of two equal keys without a word. A dictionary is flat, so every key stands at the start of its line.
      const seen = new Set();
      for (const [, key] of text.matchAll(/^\s*"([^"]+)"\s*:/gm)) {
        if (seen.has(key)) problems.push(`${locale}/${feature}: key "${key}" stands twice`);
        seen.add(key);
      }
    }
  }
  const reference = dictionaries['de-CH'] ?? {};
  keys += Object.keys(reference).length;
  for (const [locale, dictionary] of Object.entries(dictionaries)) {
    for (const key of Object.keys(reference))
      if (!(key in dictionary)) problems.push(`${locale}/${feature}: key "${key}" is missing`);
    for (const [key, text] of Object.entries(dictionary)) {
      if (!(key in reference)) problems.push(`${locale}/${feature}: key "${key}" is not in de-CH`);
      if (typeof text !== 'string' || text.trim() === '') problems.push(`${locale}/${feature}: "${key}" is empty`);
      else if (key in reference && placeholders(text) !== placeholders(String(reference[key])))
        problems.push(`${locale}/${feature}: "${key}" has other placeholders than de-CH`);
      if (locale === 'de-CH' && typeof text === 'string' && text.includes('ß'))
        problems.push(`${locale}/${feature}: "${key}" holds a sharp s; Swiss German writes ss`);
    }
  }
}

// The typed key union (frontend/src/app/core/i18n/keys.ts) must know every dictionary; otherwise a
// feature's keys would not compile, or worse, be cast.
const keysFile = join(root, 'frontend', 'src', 'app', 'core', 'i18n', 'keys.ts');
const typedKeys = existsSync(keysFile) ? readFileSync(keysFile, 'utf8') : '';
for (const feature of [...features].sort()) {
  const name = feature.replace(/[.]json$/, '');
  if (!typedKeys.includes(`/i18n/de-CH/${feature}'`) || !new RegExp(`[{; \\n]${name}: typeof `).test(typedKeys))
    problems.push(
      `de-CH/${feature}: not listed in frontend/src/app/core/i18n/keys.ts (import type and a Dictionaries entry)`,
    );
}

if (features.size === 0) {
  console.error('locales: not measured: no dictionaries under frontend/src/i18n');
  process.exit(2);
}
if (problems.length) {
  for (const p of problems) console.error(`locales: ${p}`);
  process.exit(1);
}
console.log(`locales: ok (${features.size} dictionaries, ${keys} keys, ${LOCALES.length} locales in parity)`);

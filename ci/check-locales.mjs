// Locale gate (ADR-15): every dictionary exists in all four locales with the same keys, no empty
// text, no key twice, the same placeholders, and de-CH without the sharp s. No text of a dictionary or a
// Go catalog holds a word the school replaced (docs/GLOSSARY.md, issue #517), and no journey or requirement
// calls the Modulform or a page by it.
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

// One word for one thing: what a German text may not say any more, and what it says instead (docs/GLOSSARY.md). ALLOWED names the texts in which
// the word is right, as "<dictionary>" or "<dictionary>:<key>", each with its reason.
const RETIRED = [
  [/Wochenpl[aä]n/, 'Epochenplan (Wochenplan means only the personal tasks of a week)'],
  [/Stundenpl[aä]n/, 'Belegung, Epochenplan or Angebote nach Zeitfenstern'],
  [/Lernzeit/, 'Blockzeit'],
  [/Blockzeiten|Tagesblatt/, 'Tagblatt'],
];
const ALLOWED = {
  weekplans: 'the feature Wochenplan itself',
  'shell:nav.weekTasks': 'the menu entry of the feature Wochenplan',
  'people:audit.weekPlan': 'the audit trail of the feature Wochenplan',
  'people:audit.weekPlanKeep': 'the audit trail of the feature Wochenplan',
  'people:audit.weekPlanPicture.added': 'the audit trail of the feature Wochenplan',
  'people:audit.weekPlanPicture.removed': 'the audit trail of the feature Wochenplan',
};
const retired = (where, text) => {
  for (const [word, instead] of RETIRED)
    if (word.test(text)) problems.push(`${where} says "${word.exec(text)[0]}"; the word is ${instead}`);
};
for (const feature of [...features].sort()) {
  const name = feature.replace(/[.]json$/, '');
  const path = join(base, 'de-CH', feature);
  if (ALLOWED[name] || !existsSync(path)) continue;
  for (const [key, text] of Object.entries(JSON.parse(readFileSync(path, 'utf8'))))
    if (!ALLOWED[`${name}:${key}`]) retired(`de-CH/${feature}: "${key}"`, String(text));
}
const catalogs = join(root, 'backend', 'internal', 'i18n');
for (const name of existsSync(catalogs) ? readdirSync(catalogs).sort() : []) {
  if (!/^catalog.*[.]go$/.test(name) || name.endsWith('_test.go') || name === 'catalog_weekplans.go') continue;
  readFileSync(join(catalogs, name), 'utf8')
    .split('\n')
    .forEach((line, i) => {
      for (const [, text] of line.replace(/^\s*[/][/].*/, '').matchAll(/"((?:[^"\\]|\\.)*)"/g))
        retired(`${name}:${i + 1}`, text);
    });
}
// The journeys and requirements quote the screens. *Lernzeit* is also the title of a module of the test data, so there only the Modulform counts:
// "kind *Lernzeit*", "*Modulform* … *Lernzeit*", its column in a table of offerings, and "Modulform Lernzeit".
const DOC_WORDS = [
  ...RETIRED.filter(([word]) => !/Lernzeit|Wochenpl/.test(word.source)),
  [/(?:kind|\*Modulform\*|\| – \|)[^|."]{0,40}?\*Lernzeit\*|Modulform [*«]?Lernzeit/, '*Blockzeit*'],
];
for (const dir of ['user-journeys', 'requirements'].map((d) => join(root, 'docs', d)).filter((d) => existsSync(d)))
  for (const file of readdirSync(dir, { recursive: true })
    .filter((f) => f.endsWith('.md'))
    .sort())
    readFileSync(join(dir, file), 'utf8')
      .split('\n')
      .forEach((line, i) => {
        for (const [word, instead] of DOC_WORDS)
          if (word.test(line)) problems.push(`${file}:${i + 1} says "${word.exec(line)[0]}"; the word is ${instead}`);
      });

if (features.size === 0) {
  console.error('locales: not measured: no dictionaries under frontend/src/i18n');
  process.exit(2);
}
if (problems.length) {
  for (const p of problems) console.error(`locales: ${p}`);
  process.exit(1);
}
console.log(`locales: ok (${features.size} dictionaries, ${keys} keys, ${LOCALES.length} locales in parity)`);

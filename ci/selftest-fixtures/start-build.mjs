// A build of nothing but the start pages, for the planted violations of ci/start-files.mjs (ci/selftest.sh):
//   node start-build.mjs <directory> [unlisted | part | bigpart | manypart | chain | many | large | nolists | gone]
import { randomBytes } from 'node:crypto';
import { cpSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { STARTS, writeLists } from '../../frontend/scripts/starts.mjs';

const [dir, planted = ''] = process.argv.slice(2);
const browser = join(dir, 'browser');
const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
rmSync(dir, { recursive: true, force: true });
mkdirSync(browser, { recursive: true });

const outputs = {};
const add = (name, source, content = '//', imports = []) => {
  outputs[name] = {
    entryPoint: source,
    inputs: source ? { [source]: { bytesInOutput: content.length } } : {},
    imports: imports.map((path) => ({ path, kind: 'import-statement' })),
  };
  writeFileSync(join(browser, name), content);
};
const chunkOf = (source) => `chunk-${source.replace(/^src\//, '').replace(/[^a-z-]+/gi, '-')}.js`;
add('main.js', 'src/main.ts');
for (const { modules, texts, styles } of Object.values(STARTS)) {
  for (const m of modules) add(chunkOf(`${m}.ts`), `src/app/${m}.ts`, '//', ['main.js']);
  for (const l of ['de-CH', 'fr-CH', 'it-CH', 'en'])
    for (const t of texts) add(chunkOf(`i18n/${l}/${t}.json`), `src/i18n/${l}/${t}.json`);
  for (const s of styles) add(chunkOf(`styles/${s}.css`), `src/styles/${s}.css`);
}
const more = (source, names) => {
  names.forEach((name) => outputs[name] || add(name));
  outputs[chunkOf(source)].imports.push(...names.map((path) => ({ path, kind: 'import-statement' })));
};
if (planted === 'many')
  more(
    'core/people/dashboard.page.ts',
    Array.from({ length: 90 }, (_, i) => `chunk-part${i}.js`),
  );
if (planted === 'large')
  writeFileSync(join(browser, chunkOf('features/meals/kitchen.page.ts')), randomBytes(400 * 1024));

if (planted === 'manypart')
  more(
    'features/learning/open-line.ts',
    Array.from({ length: 21 }, (_, i) => `chunk-row${i}.js`),
  );

if (planted === 'bigpart')
  writeFileSync(join(browser, chunkOf('features/health/list-tasks.row.ts')), randomBytes(60 * 1024));

writeFileSync(
  join(browser, 'index.html'),
  '<script src="boot.js"></script><script src="main.js" type="module"></script>',
);
cpSync(join(root, 'frontend', 'public', 'boot.js'), join(browser, 'boot.js'));
if (planted !== 'nolists') writeFileSync(join(browser, 'boot.js'), writeLists(browser, outputs));

// What is planted after the lists were written: a page that has grown while its list has not.
if (planted === 'unlisted' || planted === 'part') {
  const gone = planted === 'part' ? 'features/comm/phone-hint.ts' : 'features/epochs/teacher/week.page.ts';
  const boot = readFileSync(join(browser, 'boot.js'), 'utf8');
  writeFileSync(join(browser, 'boot.js'), boot.replace(chunkOf(gone), 'chunk-old.js'));
  writeFileSync(join(browser, 'chunk-old.js'), '//');
}
if (planted === 'chain') {
  add('chunk-second.js');
  add('chunk-first.js', undefined, '//', ['chunk-second.js']);
  more('features/epochs/plan/week.page.ts', ['chunk-first.js']);
}
if (planted === 'gone') delete outputs[chunkOf('core/people/dashboard.page.ts')];
writeFileSync(join(dir, 'browser-stats.json'), JSON.stringify({ outputs }));

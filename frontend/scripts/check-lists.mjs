// The lists with people (REQ-CUST-GOV-078; `npm run check:lists -w frontend`): every list with people has the one search field of core/lists.
// frontend/scripts/people-lists.json names each of them with its address, and every other page with the reason why it needs none. The gate fails when
//   - a page (*.page.ts) stands in neither part, so a new page has to say whether it lists people;
//   - a panel or a card that repeats something (@for) and shows people stands in neither part. It is known by what it reads: studentId, personId or
//     guardianId in the @for, or studentName, personName, firstName, lastName or className in the text. A person under another name is not seen here;
//   - a list has no <sk-people-search>, or somebody uses it without being on the list;
//   - an entry names a file that does not exist, or a file stands there twice.
// The journey UJ-17.E150 opens the lists in a browser.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const app = join(root, 'src', 'app');
const { lists, without } = JSON.parse(readFileSync(join(root, 'scripts', 'people-lists.json'), 'utf8'));
const problems = [];

const all = (dir) =>
  readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? all(join(dir, e.name)) : [join(dir, e.name)],
  );
const files = all(app).map((f) => relative(app, f).replaceAll(String.fromCharCode(92), '/'));
const pages = files.filter((f) => f.endsWith('.page.ts')).map((f) => f.slice(0, -3));
/** The template of a component, in its own file or beside its class. */
const template = (name) =>
  ['.html', '.ts']
    .map((ext) => join(app, name + ext))
    .filter((f) => existsSync(f))
    .map((f) => readFileSync(f, 'utf8'))
    .join('\n');
const TAG = '<sk-people-search';

const named = [...Object.keys(lists), ...Object.values(without).flat()];
for (const name of new Set(named)) {
  if (!existsSync(join(app, `${name}.ts`))) problems.push(`${name}.ts does not exist`);
  if (named.filter((n) => n === name).length > 1) problems.push(`${name} stands there twice`);
}
for (const page of pages)
  if (!named.includes(page))
    problems.push(
      `${page}.ts is new: does it list people? Then it gets ${TAG}> (core/lists/people-search.ts) and stands under "lists"; else it stands under "without" with a reason`,
    );
/** A component that repeats people, as far as its template says so. */
const repeatsPeople = (text) =>
  /@Component\(/.test(text) &&
  /@for \(/.test(text) &&
  (/@for \([^{]*\b(studentId|personId|guardianId)\b/.test(text) ||
    /\{\{[^}]*\b(studentName|personName|firstName|lastName|className)\b/.test(text));
for (const file of files.filter((f) => f.endsWith('.ts') && !f.endsWith('.spec.ts') && !f.endsWith('.page.ts'))) {
  const name = file.slice(0, -3);
  if (!named.includes(name) && repeatsPeople(template(name)))
    problems.push(
      `${file} lists people and stands neither under "lists" (with ${TAG}>) nor under "without" with a reason`,
    );
}
for (const name of Object.keys(lists))
  if (!template(name).includes(TAG)) problems.push(`${name} lists people and has no search field (${TAG}>)`);
for (const file of files) {
  const name = file.replace(/\.(html|ts)$/, '');
  if (/\.(html|ts)$/.test(file) && !file.endsWith('.spec.ts') && name !== 'core/lists/people-search')
    if (!(name in lists) && readFileSync(join(app, file), 'utf8').includes(TAG))
      problems.push(`${file} has a search field and does not stand under "lists"`);
}

if (problems.length > 0) {
  for (const p of problems) console.error(`people-lists: ${p}`);
  process.exit(1);
}
console.log(
  `people-lists: ok (${Object.keys(lists).length} lists with people, ${pages.length} pages, ${new Set(named).size - pages.length} panels and cards)`,
);

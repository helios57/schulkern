// What each start page needs (REQ-TECH-SYS-004): a page whose route, texts, sheets and code are found one after the other waits for the
// network as often as there are steps. The build writes these lists into boot.js, which loads the files of a start page side by side before
// the app itself runs (FRONTEND-AND-UX §1). A start page that loads something else is listed here too: e2e/smoke/start.spec.ts opens
// each of them and names the file that is missing, and ci/start-files.mjs counts the files and waves of the build.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

const LOCALES = ['de-CH', 'fr-CH', 'it-CH', 'en'];

/** The modules of a start page by their source (what an import() of a route names), its dictionaries and its sheets. */
export const STARTS = {
  // Everyone signed in, whatever page she opens.
  shell: { modules: ['core/shell/shell.routes'], texts: ['shell', 'requests'], styles: [] },
  // The pages before the sign-in.
  login: { modules: ['core/auth/auth.routes'], texts: ['shell', 'auth'], styles: ['auth'] },
  // The start page without a feature (board Home).
  home: { modules: ['core/shell/start.page'], texts: ['family'], styles: ['family'] },
  // *Übersicht* of the office (board Dashboard).
  overview: {
    modules: ['core/people/people.routes', 'core/people/dashboard.page'],
    texts: ['people', 'lists'],
    styles: ['people'],
  },
  // *Abholen* of the care staff (board Guardians).
  pickup: {
    modules: ['core/family/family.routes', 'core/family/pickup-list.page'],
    texts: ['family', 'people'],
    styles: ['family'],
  },
  // *Meine Woche* of a teacher (board TeacherWeek).
  teacher: {
    modules: ['features/epochs/teacher/start.routes', 'features/epochs/teacher/week.page'],
    texts: ['epochs', 'plan', 'modules', 'people'],
    styles: ['person-calendars', 'subject-colours', 'plan', 'teacher'],
  },
  // *Meine Woche* of a student or a guardian (board MyWeek).
  week: {
    modules: ['features/epochs/plan/week.routes', 'features/epochs/plan/week.page'],
    texts: ['plan', 'modules', 'people', 'family', 'survey'],
    styles: ['person-calendars', 'subject-colours', 'plan', 'family'],
  },
  // The list of the kitchen (board Kitchen).
  kitchen: {
    modules: ['features/meals/meals.routes', 'features/meals/kitchen.page'],
    texts: ['meals'],
    styles: ['meals', 'daily'],
  },
};

/** What index.html loads by itself: its scripts and sheets. */
export function initialFiles(browser) {
  const html = readFileSync(join(browser, 'index.html'), 'utf8');
  return new Set([
    ...[...html.matchAll(/<script[^>]+src="([^"]+)"/g)].map((m) => m[1]),
    ...[...html.matchAll(/<link[^>]+rel="(?:stylesheet|modulepreload)"[^>]+href="([^"]+)"/g)].map((m) => m[1]),
  ]);
}

/** A file with everything it imports statically: the browser asks for that before it runs the file. */
export function withImports(outputs, name, seen = new Set()) {
  if (seen.has(name) || !outputs[name]) return seen;
  seen.add(name);
  for (const i of outputs[name].imports) if (i.kind === 'import-statement') withImports(outputs, i.path, seen);
  return seen;
}

/** The outputs an import() of this source leads to; a sheet has two, the module with its address and the sheet itself. */
function outputsOf(outputs, source) {
  const names = Object.keys(outputs);
  const entry = names.filter((n) => outputs[n].entryPoint === source);
  const found = entry.length > 0 ? entry : names.filter((n) => source in outputs[n].inputs);
  if (found.length === 0) throw new Error(`starts: the build holds no ${source} (frontend/scripts/starts.mjs)`);
  return found;
}

/** The files of a start page in a language, without what index.html loads. */
export function filesOf(outputs, initial, start, locale) {
  const { modules, texts, styles } = STARTS[start];
  const sources = [
    ...modules.map((m) => `src/app/${m}.ts`),
    ...texts.map((t) => `src/i18n/${locale}/${t}.json`),
    ...styles.map((s) => `src/styles/${s}.css`),
  ];
  const files = new Set();
  for (const source of sources) for (const name of outputsOf(outputs, source)) withImports(outputs, name, files);
  return [...files].filter((name) => !initial.has(name)).sort();
}

const PLACE = '/* the lists of the build */ {}';

/** Writes the lists into boot.js: every file once, and for each start page the numbers of its files, those of a language apart. */
export function writeLists(browser, outputs) {
  const initial = initialFiles(browser);
  const names = [];
  const numbers = (files) =>
    files.map((file) => {
      if (!names.includes(file)) names.push(file);
      return names.indexOf(file);
    });
  const starts = {};
  for (const start of Object.keys(STARTS)) {
    const each = LOCALES.map((locale) => filesOf(outputs, initial, start, locale));
    const all = each[0].filter((file) => each.every((files) => files.includes(file)));
    starts[start] = { all: numbers(all) };
    LOCALES.forEach((locale, i) => (starts[start][locale] = numbers(each[i].filter((file) => !all.includes(file)))));
  }
  const path = join(browser, 'boot.js');
  const boot = readFileSync(path, 'utf8');
  if (boot.split(PLACE).length !== 2) throw new Error(`starts: public/boot.js has no place for the lists (${PLACE})`);
  return boot.replace(PLACE, () => JSON.stringify({ files: names, starts }));
}

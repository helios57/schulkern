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
  shell: {
    modules: ['core/shell/shell.routes', 'core/shell/menu-width'],
    texts: ['shell', 'requests'],
    styles: ['menu'],
  },
  // The pages before the sign-in.
  login: { modules: ['core/shell/bare', 'core/auth/auth.routes'], texts: ['shell', 'auth'], styles: ['auth'] },
  // The start page without a feature (board Home).
  home: { modules: ['core/shell/start.page'], texts: ['family'], styles: ['family'] },
  // *Übersicht* of the office (board Dashboard), with the confirmations for the communes that wait.
  overview: {
    modules: ['core/people/people.routes', 'core/people/dashboard.page', 'core/letters/confirmations.row'],
    texts: ['people', 'lists', 'communes'],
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
    texts: ['epochs', 'plan', 'modules', 'people', 'account'],
    styles: ['calendars-and-colours', 'plan', 'teacher'],
  },
  // *Meine Woche* of a student or a guardian (board MyWeek).
  week: {
    modules: ['features/epochs/plan/week.routes', 'features/epochs/plan/week.page'],
    texts: ['plan', 'modules', 'people', 'family', 'survey', 'account'],
    styles: ['calendars-and-colours', 'plan', 'family'],
  },
  // The week planner of a family under /plan (board Planner): no start page, but emails and the menu lead there, so its address asks for it
  // (public/boot.js).
  planner: {
    modules: ['features/epochs/plan/plan.routes', 'features/epochs/plan/planner.page'],
    texts: ['plan', 'modules', 'people'],
    styles: ['calendars-and-colours', 'epochs', 'plan', 'modules'],
  },
  // What an enabled feature adds to a start page: loaded with the page in whose `on` it stands, only while the feature is on
  // (core/shell/start-page.ts).
  // What is open in the school year in preparation on *Übersicht* (core, the school admin's).
  yearTodo: { on: ['overview'], modules: ['core/school-year/todo.row'], texts: [], styles: [] },
  // The open requests for other half-days on *Übersicht* (feature schedules, the school admin's).
  halfDays: { on: ['overview'], modules: ['features/schedules/open-requests.row'], texts: ['schedules'], styles: [] },
  // The to-dos after a revoked consent (feature health, the school admin's), and the tasks of the emergency list (the office's).
  safetyFlags: { on: ['overview'], modules: ['features/health/open-flags.row'], texts: ['health'], styles: [] },
  emergencyTasks: { on: ['overview'], modules: ['features/health/list-tasks.row'], texts: ['health'], styles: [] },
  // The open fields of the year reports (feature learning, whoever writes in them).
  openFields: {
    on: ['overview', 'teacher', 'pickup', 'home'],
    modules: ['features/learning/open-line'],
    texts: ['learning'],
    styles: [],
  },
  // The red bar of a running alarm and of a missing child (feature safety, whoever counts at the assembly point, and the parents).
  alarmBar: {
    on: ['overview', 'teacher', 'pickup', 'home', 'week'],
    modules: ['features/safety/alarm-strip'],
    texts: ['alarm', 'attendance', 'missing'],
    styles: ['assembly'],
  },
  // The list of a running alarm that a phone keeps through a reload without a network (feature safety): with no start page, the browser keeps its files
  // (features/safety/alarm-store.ts).
  standby: {
    on: [],
    modules: ['core/shell/bare', 'features/safety/standby.routes', 'features/safety/standby.page'],
    texts: ['shell', 'alarm', 'attendance'],
    styles: ['daily', 'lists', 'attendance', 'assembly'],
  },
  // What the office entered for the phone list, above the page of a guardian (feature comm).
  phoneHint: { on: ['week', 'home'], modules: ['features/comm/phone-hint'], texts: ['comm'], styles: [] },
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
  // The comments are for whoever reads the source: they would travel with the first load of everyone.
  const short = boot.replace(/^ *\/\/.*\n/gm, '');
  return short.replace(PLACE, () => JSON.stringify({ files: names, starts }));
}

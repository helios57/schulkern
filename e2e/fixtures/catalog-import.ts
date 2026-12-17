import { rosterFiles } from './roster';
import { seed } from './seed';

// The two files of the catalog import (slice 2E.4; UJ-17.S48, E23, E24): synthetic rows built from the seed's lists and
// teachers, so a test repeats no literal. The numbers are those of the journey: modules.csv has 40 rows, 2 of which are
// wrong (the kind, the subject *Astronomie*); offerings.csv has 72 rows for Epoch 3, 6 of which are wrong (a teacher, a
// room, an epoch, a time window, a module that was not imported, windows together with an own time). The file is read
// with ";" as the separator and a fixed English header.

/** A teacher of the roster by her external ID (staff.csv of the day-1 import). */
export interface CsvTeacher {
  externalId: string;
  name: string;
}

export const teachers: CsvTeacher[] = rosterFiles.staff
  .toString('utf8')
  .trim()
  .split('\n')
  .slice(1)
  .map((line) => {
    const f = line.split(';');
    return { externalId: f[0]!, name: `${f[1]} ${f[2]}` };
  });
/** Lukas Meier is the owner named in the rows with an owner (UJ-17.S48). */
export const lukas = teachers.find((t) => t.name === seed.people.lukas.name)!;

export const MODULE_HEADER = [
  'external_id',
  'title',
  'subject',
  'kind',
  'weekly_hours',
  'description',
  'completion_criteria',
  'learning_goals',
  'additional_info',
  'owner_external_id',
];
export const OFFERING_HEADER = [
  'external_id',
  'module_external_id',
  'epoch',
  'group',
  'topic',
  'weekday',
  'first_window',
  'last_window',
  'own_start',
  'own_end',
  'time_grid',
  'room',
  'teacher_external_ids',
  'workload_ws',
  'pass_mark',
  'min',
  'max',
];

const KINDS = ['GUIDED', 'GUIDED_TASKS', 'TASKS', 'SELF'];
const subjects = seed.lists.subjects.map((s) => s.name);
const rooms = seed.lists.rooms.filter((r) => r !== 'Zimmer 9');

/** The line (header is line 1) of the module row with the kind that is none of the five. */
export const BAD_KIND_ROW = 17;
/** The line of the module row whose subject is not in the school's list. */
export const BAD_SUBJECT_ROW = 31;
/** The ID of the module whose row has a wrong kind: the offering that names it is the sixth wrong offering. */
export const bad = {
  kind: `M-${String(BAD_KIND_ROW - 1).padStart(3, '0')}`,
  subjectName: 'Astronomie',
  kindName: 'WEEKLY',
};

const id = (prefix: string, n: number) => `${prefix}-${String(n).padStart(3, '0')}`;
const line = (cells: (string | number)[]) => cells.join(';');

export interface ModuleRow {
  externalId: string;
  title: string;
  owner: string;
  valid: boolean;
}

/** modules.csv: 40 rows, M-001 to M-040; the owner of every fifth valid one is Lukas Meier. */
export function modulesCsv(): { text: string; rows: ModuleRow[] } {
  const rows: ModuleRow[] = [];
  const lines = [line(MODULE_HEADER)];
  for (let n = 1; n <= 40; n++) {
    const row = n + 1;
    const owner = n % 5 === 0 ? lukas.externalId : '';
    const title = `Importmodul ${n}`;
    let subject = subjects[n % subjects.length]!;
    let kind = KINDS[n % KINDS.length]!;
    if (row === BAD_KIND_ROW) kind = bad.kindName;
    if (row === BAD_SUBJECT_ROW) subject = bad.subjectName;
    lines.push(
      line([
        id('M', n),
        title,
        subject,
        kind,
        n % 2 ? '1.5' : '2',
        `Beschreibung von ${title}`,
        `Kriterium ${n}`,
        `Ziel ${n}a|Ziel ${n}b`,
        `Mehr zu ${n}`,
        owner,
      ]),
    );
    rows.push({ externalId: id('M', n), title, owner, valid: row !== BAD_KIND_ROW && row !== BAD_SUBJECT_ROW });
  }
  return { text: lines.join('\n') + '\n', rows };
}

export interface OfferingRow {
  externalId: string;
  module: string;
  teacher: CsvTeacher | undefined;
  ownTime: boolean;
  valid: boolean;
  problem?: string;
}

/** The problems of the six wrong offerings, by the number of the row. */
export const WRONG_OFFERINGS = { teacher: 7, room: 14, epoch: 21, window: 28, module: 35, both: 42 } as const;

/** offerings.csv: 72 rows for Epoch 3, O-001 to O-072; the one with the own time 13:45 to 15:15 is O-050. */
export function offeringsCsv(modules: ModuleRow[]): { text: string; rows: OfferingRow[] } {
  const good = modules.filter((m) => m.valid);
  const rows: OfferingRow[] = [];
  const lines = [line(OFFERING_HEADER)];
  const slots = [
    ['Mo', 1],
    ['Mo', 2],
    ['Mo', 4],
    ['Di', 1],
    ['Di', 2],
    ['Di', 4],
  ] as const;
  for (let n = 1; n <= 72; n++) {
    const t = teachers[n % teachers.length]!;
    const [day, first] = slots[n % slots.length]!;
    let module = good[n % good.length]!.externalId;
    let cells: (string | number)[] = [
      id('O', n),
      module,
      3,
      n % 3 ? 'G1' : '',
      `Thema ${n}`,
      day,
      first,
      '',
      '',
      '',
      '',
      rooms[n % rooms.length]!,
      t.externalId,
      '',
      60,
      4,
      12,
    ];
    const wrong = Object.entries(WRONG_OFFERINGS).find(([, at]) => at === n)?.[0];
    if (wrong === 'teacher') cells[12] = 'P-199';
    if (wrong === 'room') cells[11] = 'Zimmer 99';
    if (wrong === 'epoch') cells[2] = 9;
    if (wrong === 'window') [cells[5], cells[6]] = ['Mo', 6];
    if (wrong === 'module') {
      module = bad.kind;
      cells[1] = module;
    }
    if (wrong === 'both')
      cells = [
        id('O', n),
        module,
        3,
        '',
        `Thema ${n}`,
        'Do',
        4,
        5,
        '13:45',
        '15:15',
        '',
        rooms[n % rooms.length]!,
        t.externalId,
        '',
        '',
        '',
        '',
      ];
    const ownTime = n === 50;
    if (ownTime)
      cells = [
        id('O', n),
        module,
        3,
        '',
        `Thema ${n}`,
        'Mi',
        '',
        '',
        '13:45',
        '15:15',
        '',
        rooms[n % rooms.length]!,
        t.externalId,
        '',
        '',
        '',
        '',
      ];
    lines.push(line(cells));
    rows.push({
      externalId: id('O', n),
      module,
      teacher: wrong === 'teacher' ? undefined : t,
      ownTime,
      valid: !wrong,
      problem: wrong,
    });
  }
  return { text: lines.join('\n') + '\n', rows };
}

/**
 * How many valid offerings name each teacher or belong to a module she owns (the number in her notice): the owner of
 * a module is told of every draft of it, also one the file gives to another teacher (REQ-CUST-ACAD-022).
 */
export function draftsPerTeacher(offerings: OfferingRow[], modules: ModuleRow[]): Map<string, number> {
  const out = new Map<string, number>();
  const ownerOf = new Map(
    modules.filter((m) => m.owner).map((m) => [m.externalId, teachers.find((t) => t.externalId === m.owner)!]),
  );
  for (const o of offerings) {
    if (!o.valid) continue;
    const told = new Set([o.teacher?.name, ownerOf.get(o.module)?.name].filter((n): n is string => !!n));
    for (const name of told) out.set(name, (out.get(name) ?? 0) + 1);
  }
  return out;
}

/** The files as a test uploads them. */
export function files() {
  const m = modulesCsv();
  const o = offeringsCsv(m.rows);
  return {
    modules: m,
    offerings: o,
    modulesBuffer: Buffer.from(m.text, 'utf8'),
    offeringsBuffer: Buffer.from(o.text, 'utf8'),
    drafts: draftsPerTeacher(o.rows, m.rows),
  };
}

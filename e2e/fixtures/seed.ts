import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

/**
 * The seed of every test's database (AGENTS.md §6.8): the school and the personas, as
 * backend/internal/seed writes them into the fixture template. The values are read from
 * seed.json, the export of that package (a Go test fails when the file is not current), so a
 * test never spells out a name or an address:
 *
 *   import { seed } from '../../fixtures/seed';
 *   await page.getByTestId('auth.login.email').fill(seed.people.mirjam.email);
 */
export interface SeedPerson {
  /** The persona's ID in docs/user-profiles/PROFILES.md, e.g. "UP-01". */
  persona: string;
  email: string;
  firstName: string;
  lastName: string;
  /** The name as pages show it: "Mirjam Keller". */
  name: string;
  status: 'INVITED' | 'ACTIVE' | 'LOCKED';
  locale: string;
  /** The local part of the persona's role address on the public demo ("schulleitung"). */
  demoMailbox: string;
}

/** A student of the roster (seed v2, slice 1A.1). */
export interface RosterStudent {
  /** The persona whose account the student has ("UP-03"); absent for the others. */
  persona?: string;
  firstName: string;
  lastName: string;
  name: string;
  /** HarmoS 1–11. */
  grade: number;
  class: string;
  classTeacher: string;
  coach: string;
  /** "" below the login grade. */
  email: string;
  externalId: string;
  /** YYYY-MM-DD. */
  birthDate: string;
  status: 'INVITED' | 'ACTIVE' | 'LOCKED' | 'NO_LOGIN';
}

export interface RosterGuardian {
  name: string;
  email: string;
  /** The names joined by ", ". */
  children: string;
  /** UNDELIVERABLE: invited, and the mail server refused the address (slice 1A.7). */
  status: 'NOT_INVITED' | 'INVITED' | 'ACTIVE' | 'UNDELIVERABLE';
  imported: boolean;
}

/** A sent invitation wave as the invitations page shows it (slice 1A.7). */
export interface SeedWave {
  number: number;
  /** "15.09.2026, 10:30" */
  sentAt: string;
  sent: number;
  accepted: number;
  open: number;
  undeliverable: number;
}

/** A difference of the second roster export. */
export interface RosterChange {
  name: string;
  externalId: string;
  before: string;
  after: string;
}

/** A person the journeys add by hand. */
export interface Addition {
  firstName: string;
  lastName: string;
  name: string;
  email?: string;
  grade?: number;
  class?: string;
}

/** An epoch of the school year (seed v4, slice 2A.1). */
export interface SeedEpoch {
  number: number;
  firstDay: string;
  lastDay: string;
  enrolmentFirstDay: string;
  enrolmentLastDay: string;
  /** "HH:MM", Europe/Zurich. */
  enrolmentClosesAt: string;
  closingFirstDay: string;
  closingLastDay: string;
}

/** A module of the catalog (slice 2A.2). */
export interface SeedModule {
  code: string;
  title: string;
  subject: string;
  kind: string;
  workloadTenths: number;
  owner: string;
}

export interface Seed {
  school: { name: string; shortName: string };
  /** The school year of the fixture instant with its holidays (seed v3, slice 1B.1); days as YYYY-MM-DD. */
  calendar: { firstDay: string; lastDay: string; holidays: { name: string; firstDay: string; lastDay: string }[] };
  /** The lists of the settings (seed v3, slice 1B.2): rooms and subjects by name, the weekly grid by
   * weekday (1 Monday … 5 Friday) and start; a fixed block has a label. The school has no site yet. */
  lists: {
    rooms: string[];
    subjects: { name: string; prefix: string }[];
    timeWindows: { weekday: number; start: string; end: string; label: string }[];
    /** The workload bands in tenths of a WS, [from, to] (slice 2A.1). */
    workloadBands: { from: number; to: number }[];
  };
  /** The epochs of the school year (seed v4, slice 2A.1); days as YYYY-MM-DD. */
  epochs: SeedEpoch[];
  people: {
    mirjam: SeedPerson;
    nora: SeedPerson;
    lukas: SeedPerson;
    karin: SeedPerson;
    andrea: SeedPerson;
    /** The DPO (UP-10): reads the audit trail, changes nothing (slice 1B.3). */
    marc: SeedPerson;
    elena: SeedPerson;
    beat: SeedPerson;
    claudia: SeedPerson;
    thomas: SeedPerson;
  };
  /** An address no account has. */
  unknownEmail: string;
  /** The roster of seed v2: the cast of design/AUTHORING.md §6. */
  roster: {
    schoolYear: string;
    classes: { name: string; classTeacher: string }[];
    students: RosterStudent[];
    guardians: RosterGuardian[];
    staff: { name: string; email: string; imported: boolean }[];
    invitationsOpen: number;
    notInvited: number;
    additions: { milan: Addition; jana: Addition; nadia: Addition; lina: Addition; anna: Addition; daniel: Addition };
    /** The external IDs of the roster students a journey acts on. */
    cast: { elin: string; robin: string; lara: string; tim: string };
    /** The second export of the roster files (fixtures/roster.ts; UJ-17.S11–S13, E2–E4). */
    sync: {
      studentRows: number;
      staffRows: number;
      /** A change of a student's field: the roster's name, before and after (a date as YYYY-MM-DD). */
      class: RosterChange;
      birthDate: RosterChange;
      /** Finn's new guardian: after is "name, email". */
      guardian: RosterChange;
      newGuardian: Addition;
      /** The line (the header is line 1) and column of the row without a grade. */
      errorLine: number;
      errorColumn: string;
      /** The student no longer in the file, and his row as the next upload has it again. */
      missing: RosterStudent;
      missingRow: string;
    };
    /** The sent invitation waves, newest first (UJ-17 preconditions, slice 1A.7). */
    waves: SeedWave[];
  };
  /** The module catalog (seed v4, slice 2A.2), in the order of creation; the owner by full name, the
   * kind as the proto names it (MODULE_KIND_GUIDED), the weekly hours in tenths. */
  modules: SeedModule[];
  /** What the journeys of slice 2D.10 add to the school (backend/internal/seed/grids.go): the seed has no site,
   * only the default grid and the default levels. */
  grids: {
    defaultName: string;
    sites: { name: string }[];
    secondSiteClasses: { name: string }[];
    secondSiteRooms: { name: string }[];
    /** The levels of UJ-17.S71 that replace *Primarschule* and *Orientierungsschule*. */
    levels: { name: string; from: number; to: number }[];
    narrowMittelstufe: { name: string; from: number; to: number };
    /** The grids of UJ-17.S69 with their site and level by name and their windows Monday to Friday. */
    grids: { name: string; site: string; level: string; windows: { start: string; end: string }[] }[];
    /** The grid of UJ-16.S30 for the Oberstufe at the first site. */
    oberstufe: { name: string; site: string; level: string; windows: { start: string; end: string }[] };
    clashGrid: string;
    /** The travel time between the two sites in minutes (REQ-CUST-ACAD-050). */
    travelMinutes: number;
    /** The levels of the public demo school (wish #166). */
    demoLevels: { name: string; from: number; to: number }[];
    /** The demo's grids of the Basisstufe and the Mittelstufe at both sites, with their windows on Monday and on Wednesday. */
    demoGrids: {
      name: string;
      site: string;
      level: string;
      monday: { start: string; end: string }[];
      wednesday: { start: string; end: string }[];
    }[];
    /** The demo's grid of the Oberstufe at the first site, which the OS classes use (wish #217). */
    demoUpper: {
      name: string;
      site: string;
      level: string;
      monday: { start: string; end: string }[];
      wednesday: { start: string; end: string }[];
    };
    /** The grade that also sees the offerings of `demoUpper` (*Auch sichtbar für*). */
    demoAlsoGrade: number;
    /** The Arten of every grid of the demo: the kind (name of `ModuleKind`) and its colour. */
    demoTypes: { kind: string; colour: number }[];
    /** The colour of every subject of the demo (1 to 12), each its own. */
    demoSubjectColours: { subject: string; colour: number }[];
    /** The demo's coaching appointments: the coach's last name, the grid, the coachees and the time. */
    demoCoaching: {
      coach: string;
      grid: string;
      pupils: { name: string }[];
      weekday: number;
      start: string;
      end: string;
      note: string;
    }[];
  };
  /** The half-day timetables (slice 5B.1): the child by her name in the roster, her week as ten characters 0 or 1, Monday to
   * Friday morning, then Monday to Friday afternoon. Everyone else attends all ten half-days. */
  halfDays: { name: string; week: string }[];
  /** The health data of UJ-06 (slice 6A.1): Mirjam's number, what she enters for Leo, Nora's note, and Ruth as the second contact. */
  health: {
    mirjamPhone: string;
    hint: string;
    note: string;
    noraNote: string;
    ruthName: string;
    ruthIs: string;
    ruthPhone: string;
    ruthE164: string;
    /** Where the operator's alarms go. */
    operator: string;
  };
  /** The services and logins of UJ-17.S130 to S137 (feature logins): their names, the names of the fields, and what stands in them. */
  logins: {
    account: string;
    accountAddress: string;
    typing: string;
    upperLevel: string;
    userField: string;
    coveredField: string;
    plainField: string;
    nora: { user: string; covered: string };
    jonas: { user: string; covered: string };
    leo: { user: string; covered: string };
    noraTyping: { user: string; covered: string; plain: string };
  };
}

export const seed = JSON.parse(
  readFileSync(join(dirname(fileURLToPath(import.meta.url)), 'seed.json'), 'utf8'),
) as Seed;

/**
 * The demo gives Lukas a daughter, so that he has two views (backend/internal/seed/demo_tworoles.go): one student, below the grade of the
 * first login, and one guardian more than the roster.
 */
export const DEMO_DAUGHTER = 1;

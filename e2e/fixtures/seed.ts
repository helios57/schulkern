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
  status: 'NOT_INVITED' | 'INVITED' | 'ACTIVE';
  imported: boolean;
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

export interface Seed {
  school: { name: string; shortName: string };
  /** The school year of the fixture instant with its holidays (seed v3, slice 1B.1); days as YYYY-MM-DD. */
  calendar: { firstDay: string; lastDay: string; holidays: { name: string; firstDay: string; lastDay: string }[] };
  people: {
    mirjam: SeedPerson;
    nora: SeedPerson;
    lukas: SeedPerson;
    karin: SeedPerson;
    andrea: SeedPerson;
    elena: SeedPerson;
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
    additions: { milan: Addition; jana: Addition; nadia: Addition };
    /** The external IDs of the roster students a journey acts on. */
    cast: { elin: string; robin: string };
  };
}

export const seed = JSON.parse(
  readFileSync(join(dirname(fileURLToPath(import.meta.url)), 'seed.json'), 'utf8'),
) as Seed;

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
}

export interface Seed {
  school: { name: string; shortName: string };
  people: { mirjam: SeedPerson; nora: SeedPerson; lukas: SeedPerson; karin: SeedPerson };
  /** An address no account has. */
  unknownEmail: string;
}

export const seed = JSON.parse(
  readFileSync(join(dirname(fileURLToPath(import.meta.url)), 'seed.json'), 'utf8'),
) as Seed;

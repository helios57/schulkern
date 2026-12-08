import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

/**
 * The roster files of UJ-17 (the second export of the school's administration, preconditions 3), as
 * backend/internal/seed writes them (RosterFiles; a Go test fails while the committed files differ).
 * What they change is in seed.roster.sync.
 */
const dir = join(dirname(fileURLToPath(import.meta.url)), 'roster');

export const rosterFiles = {
  students: readFileSync(join(dir, 'students.csv')),
  staff: readFileSync(join(dir, 'staff.csv')),
};

/** A file for setInputFiles(). */
export const csvFile = (name: string, content: Buffer | string) => ({
  name,
  mimeType: 'text/csv',
  buffer: typeof content === 'string' ? Buffer.from(content, 'utf8') : content,
});

import type { Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect } from './index';

/**
 * The roster files of UJ-17 (the second export of the school's administration, preconditions 3), as
 * backend/internal/seed writes them (RosterFiles; a Go test fails while the committed files differ).
 * What they change is in seed.roster.sync. firstStudents is the first export of UJ-13.S1
 * (FirstRosterFiles): every pupil of the roster as the seed holds her and, on line 38, the new pupil
 * without a grade; its staff.csv is the same.
 */
const dir = join(dirname(fileURLToPath(import.meta.url)), 'roster');

export const rosterFiles = {
  students: readFileSync(join(dir, 'students.csv')),
  staff: readFileSync(join(dir, 'staff.csv')),
  firstStudents: readFileSync(join(dir, 'first-students.csv')),
};

/** A file for setInputFiles(). */
export const csvFile = (name: string, content: Buffer | string) => ({
  name,
  mimeType: 'text/csv',
  buffer: typeof content === 'string' ? Buffer.from(content, 'utf8') : content,
});

/** The rows of a roster file as records by column (the header is line 1, the separator ";"). */
export function csvRows(content: Buffer | string): Record<string, string>[] {
  const [header, ...lines] = content.toString().trimEnd().split('\n');
  const columns = header!.split(';');
  return lines.map((line) => Object.fromEntries(line.split(';').map((value, i) => [columns[i]!, value])));
}

/** dd.MM.yyyy of an ISO day. */
export const swissDay = (iso: string) => iso.split('-').reverse().join('.');

/** The grade as the school reads it. */
export const gradeLabel = (grade: number) =>
  grade === 0
    ? 'Spielgruppe'
    : grade <= 2
      ? 'Kindergarten'
      : grade <= 8
        ? `${grade - 2}. Klasse`
        : grade <= 11
          ? `OS ${grade - 2}`
          : '10. Schuljahr';

/** The grade as every picker shows it: the number with the label ("9 · OS 7"). */
export const gradePick = (grade: number) => `${grade} · ${gradeLabel(grade)}`;

/** The 13 grades of a picker, 0 to 12 (REQ-CUST-GOV-028). */
export const GRADE_PICKS: readonly string[] = Array.from({ length: 13 }, (_, g) => gradePick(g));

/** Opens the import from the people list's tab. */
export async function openImport(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId('people.tab.import').click();
  await expect(page).toHaveURL('/people/import');
  await expect(page.getByTestId('people.import.title')).toHaveText('Personen importieren');
}

export const choose = (
  page: Page,
  file: 'students.csv' | 'staff.csv',
  content: Buffer | string = file === 'staff.csv' ? rosterFiles.staff : rosterFiles.students,
) => page.getByTestId(`people.import.input.${file}`).setInputFiles(csvFile(file, content));

/** Chooses both files (by default the second export) and starts the dry run. */
export async function dryRun(page: Page, students: Buffer | string = rosterFiles.students): Promise<void> {
  await choose(page, 'students.csv', students);
  await choose(page, 'staff.csv');
  await page.getByTestId('people.import.run').click();
  await expect(page.getByTestId('people.import.check')).toBeVisible();
}

/** The counts of a dry run as one line: "Neu 0 · Geändert 3 · …". */
export async function countsLine(page: Page): Promise<string> {
  const tiles = page.getByTestId('people.import.count');
  const labels = await tiles.getByTestId('people.import.count.label').allTextContents();
  const numbers = await tiles.getByTestId('people.import.count.n').allTextContents();
  return labels.map((l, i) => `${l.trim()} ${numbers[i]!.trim()}`).join(' · ');
}

/** The change of a person's field in the dry run. */
export const change = (page: Page, name: string, field: string) =>
  page
    .getByTestId('people.import.change')
    .filter({ has: page.getByTestId('people.import.change.name').getByText(name, { exact: true }) })
    .filter({ has: page.getByTestId('people.import.change.field').getByText(field, { exact: true }) });

/** Opens a person's page through the people list's search. */
export async function openPerson(page: Page, name: string): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId('people.list.search').fill(name);
  // The name, not the number: the list keeps the one row of the last search until the answer is there.
  await expect(page.getByTestId('people.list.name')).toContainText([name]);
  await page.getByTestId('people.list.name').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(name);
}

/** Corrects a person's first name locally with a reason, as the office does in UJ-17.S5. */
export async function correctFirstName(page: Page, name: string, first: string, reason: string): Promise<void> {
  await openPerson(page, name);
  await page.getByTestId('people.person.edit').click();
  await page.getByTestId('people.edit.firstName').fill(first);
  await page.getByTestId('people.edit.reason.first_name').fill(reason);
  await page.getByTestId('people.edit.save').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(`${first} ${name.split(' ').slice(1).join(' ')}`);
}

/** From the dry run on screen to the committed report. */
export async function commitShown(page: Page): Promise<void> {
  await page.getByTestId('people.import.toCommit').click();
  await page.getByTestId('people.import.commit').click();
  await expect(page.getByTestId('people.import.commit.title')).toHaveText('Import übernommen');
}

/** Dry run and commit of the given students file. */
export async function commit(page: Page, students: Buffer | string = rosterFiles.students): Promise<void> {
  await dryRun(page, students);
  await commitShown(page);
}

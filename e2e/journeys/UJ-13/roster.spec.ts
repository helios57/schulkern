import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import {
  change,
  commitShown,
  correctFirstName,
  countsLine,
  csvRows,
  dryRun,
  openImport,
  openPerson,
  rosterFiles,
} from '../../fixtures/roster';
import { seed } from '../../fixtures/seed';

// UJ-13: core runs alone with the roster from the existing system (slice 1A.5). No feature is
// enabled (project core-only). The school admin uses the session the setup project signed in for
// real (useSession).

const roster = seed.roster;
const sync = roster.sync;

/** The visible labels of the main navigation (the phone shows the short ones). */
async function navigation(page: Page): Promise<string[]> {
  const links = page.getByRole('navigation', { name: 'Hauptnavigation' }).getByRole('link');
  return (await links.evaluateAll((all) => all.map((a) => (a as HTMLElement).innerText.trim()))).filter(Boolean);
}

/** Shows every row of the list tab on screen. */
async function showAll(page: Page, total: number): Promise<void> {
  const more = page.getByTestId('people.list.more');
  for (let shown = 10; shown < total; shown += 10) {
    await expect(page.getByTestId('people.list.row')).toHaveCount(shown);
    await more.click();
  }
  await expect(page.getByTestId('people.list.row')).toHaveCount(total);
}

test.describe('UJ-13 core alone: the roster from the existing system', () => {
  test.describe('a school before its first sync', () => {
    test.use({ fresh: true });

    test('core only takes the roster from the existing system @UJ-13.S1 @phone', async ({
      page,
      server,
      mail,
      shot,
    }, testInfo) => {
      const pupils = csvRows(rosterFiles.firstStudents);
      const staffRows = csvRows(rosterFiles.staff);
      const valid = pupils.filter((p) => p['grade'] !== '');
      const guardianEmails = new Set(
        valid.flatMap((p) => [p['guardian1_email'], p['guardian2_email']]).filter((e): e is string => !!e),
      );
      const classes = [...new Set(valid.map((p) => p['class']!))].sort();
      const withoutLogin = valid.filter((p) => !p['student_email']);
      const errorRow = pupils[sync.errorLine - 2]!;

      await useSession(page, 'karin');
      // Signed in, the office starts on its Übersicht; Darstellung is in the account menu.
      await expect(page).toHaveURL('/overview');
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('Übersicht');
      await expect(page.getByTestId('shell.nav.overview')).toHaveAttribute('aria-current', 'page');
      await page.getByTestId('shell.account.open').click();
      await expect(page.getByTestId('shell.account.appearance')).toHaveText('Darstellung');
      await expect(page.getByTestId('shell.account.appearance')).toHaveAttribute('href', '/account/appearance');
      await page.getByTestId('shell.account.open').click();
      // Core alone: the office's navigation is Übersicht, Personen, Alltag, Termine and Einstellungen.
      const settings = testInfo.project.name === 'phone' ? 'Schule' : 'Einstellungen';
      await expect.poll(() => navigation(page)).toEqual(['Übersicht', 'Personen', 'Alltag', 'Termine', settings]);

      // Upload, dry run, commit.
      await openImport(page);
      await dryRun(page, rosterFiles.firstStudents);
      // Every pupil is new; the teachers are known (some take their classes); one row has an error.
      expect(await countsLine(page)).toMatch(new RegExp(`^Neu ${valid.length} · .* · Fehler 1$`));
      const issue = page.getByTestId('people.import.issue');
      await expect(issue.getByTestId('people.import.issue.problem')).toHaveText('Klassenstufe fehlt');
      await expect(issue.getByTestId('people.import.issue.line')).toHaveText(String(sync.errorLine));
      await expect(issue.getByTestId('people.import.issue.column')).toHaveText(sync.errorColumn);
      await shot('UJ-13.S1', 'RosterImport');
      await commitShown(page);
      // Row 38 is in the sync report and not imported.
      await expect(page.getByTestId('people.import.summary.errors')).toHaveText(
        `1 Zeile (students.csv, Zeile ${sync.errorLine})`,
      );
      await shot('UJ-13.S1', 'RosterImport');

      // 55 students, their guardians and the 6 teachers.
      await page.getByTestId('shell.nav.people').click();
      await expect(page).toHaveURL('/people');
      await expect(page.getByTestId('people.list.counts')).toContainText(
        `${valid.length} Schülerinnen und Schüler · ${guardianEmails.size} Eltern ·`,
      );
      // 5 classes; the error row's pupil is not there.
      await expect(page.getByTestId('people.list.class').locator('option')).toHaveText(['Alle Klassen', ...classes]);
      await page.getByTestId('people.list.search').fill(`${errorRow['first_name']} ${errorRow['last_name']}`);
      await expect(page.getByTestId('search.none')).toBeVisible();
      await page.getByTestId('people.list.search').fill('');
      // Pupils below the login grade have no login.
      await showAll(page, valid.length);
      await page.getByTestId('people.list.status').selectOption({ label: 'Ohne Login' });
      await expect(page.getByTestId('people.list.count')).toHaveText(`${withoutLogin.length} Treffer`);
      await shot('UJ-13.S1', 'People');

      // The guardians: none invited yet.
      await page.getByTestId('people.list.group.guardians').click();
      await page.getByTestId('people.list.status').selectOption({ label: 'Noch nicht eingeladen' });
      await expect(page.getByTestId('people.list.count')).toHaveText(`${guardianEmails.size} Treffer`);
      await page.getByTestId('people.list.status').selectOption({ label: 'Alle Status' });
      await showAll(page, guardianEmails.size);

      // The teachers of staff.csv are there.
      await page.getByTestId('people.list.group.staff').click();
      for (const teacher of staffRows) {
        await page.getByTestId('people.list.search').fill(`${teacher['first_name']} ${teacher['last_name']}`);
        await expect(page.getByTestId('people.list.row')).toHaveCount(1);
      }
      await page.getByTestId('people.list.search').fill('');
      await page.getByTestId('people.list.group.students').click();

      // A student with her external ID and her guardians linked with custody and the school view.
      const nora = valid.find((p) => p['external_id'] === roster.students.find((s) => s.persona)!.externalId)!;
      await openPerson(page, `${nora['first_name']} ${nora['last_name']}`);
      await expect(page.getByTestId('people.person.externalId')).toHaveText(nora['external_id']!);
      const guardian = page.getByTestId('people.person.guardian');
      await expect(guardian).toHaveCount([nora['guardian1_email'], nora['guardian2_email']].filter(Boolean).length);
      await expect(guardian.first().getByTestId('people.person.guardian.right')).toHaveText([
        'Sorgerecht',
        'Schulisches',
      ]);
      await expect(guardian.first()).toContainText('Noch nicht eingeladen');

      // No invitation has left. (A probe through the same transport shows that the search sees this
      // server's mail.)
      await server.quiesce();
      expect(await mail.recipients()).toEqual([]);
      const probe = seed.unknownEmail;
      await server.sendMail({ to: [probe], subject: 'probe', text: 'probe' });
      await expect.poll(() => mail.recipients()).toEqual([mail.address(probe)]);
    });
  });

  test('until the start the import is repeated: what the files say holds, an empty cell takes nothing away @UJ-13.E1', async ({
    page,
    shot,
  }) => {
    const nora = roster.students.find((s) => s.persona === seed.people.nora.persona)!;
    const passport = seed.people.nora.firstName;
    const changed = `${passport} ${nora.lastName}`;
    await useSession(page, 'karin');
    await correctFirstName(page, nora.name, passport);

    // The next upload still says "Norah", moves her to OS 8/9 and has no address for her.
    const column = rosterFiles.students.toString().split('\n')[0]!.split(';').indexOf('student_email');
    const students = rosterFiles.students
      .toString()
      .split('\n')
      .map((line) => {
        const cells = line.split(';');
        if (cells[0] === nora.externalId) cells[column] = '';
        return cells.join(';');
      })
      .join('\n');
    await openImport(page);
    await dryRun(page, students);
    const cls = change(page, changed, 'Klasse');
    await expect(cls.getByTestId('people.import.change.after')).toHaveText(sync.class.after);
    const first = change(page, changed, 'Vorname');
    await expect(first.getByTestId('people.import.change.before')).toHaveText(passport);
    await expect(first.getByTestId('people.import.change.after')).toHaveText(nora.firstName);
    await expect(first.getByTestId('people.import.change.result')).toHaveText('Wird übernommen');
    await expect(change(page, changed, 'E-Mail')).toHaveCount(0);
    await shot('UJ-13.E1', 'RosterImport');
    await commitShown(page);
    await shot('UJ-13.E1', 'RosterImport');

    // Matched on external_id only: her record, with the name and the class of the file and the address she had.
    await openPerson(page, nora.name);
    await expect(page.getByTestId('people.person.class')).toContainText(sync.class.after);
    await expect(page.getByTestId('people.person.externalId')).toHaveText(nora.externalId);
    await expect(page.getByTestId('people.person.email')).toHaveText(nora.email);
    await shot('UJ-13.E1', 'PersonDetail');
    await expect(page.getByTestId('people.person.name')).toHaveText(nora.name);
  });
});

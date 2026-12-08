import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { csvFile, rosterFiles } from '../../fixtures/roster';
import { seed } from '../../fixtures/seed';

// UJ-17: the roster sync (slice 1A.4). The school admin uses the session the setup project signed in
// for real (useSession) and uploads the second export of the school's administration
// (fixtures/roster/, written by backend/internal/seed). A sync tells nobody personally: the office
// reads the report (PROFILES §3).

const roster = seed.roster;
const sync = roster.sync;
const karin = seed.people.karin;
/** Nora as the roster knows her ("Norah") and as her passport spells her first name. */
const nora = roster.students.find((s) => s.persona === seed.people.nora.persona)!;
const passportName = seed.people.nora.firstName;
const reason = 'Schreibweise gemäss Pass';
const petra = sync.newGuardian;
const levin = sync.missing;
const finnGuardians = roster.guardians.filter((g) => g.children.split(', ').includes(sync.guardian.name));

/** dd.MM.yyyy of an ISO day. */
const swissDay = (iso: string) => iso.split('-').reverse().join('.');
const zurich = (at: Date, time: boolean) =>
  new Intl.DateTimeFormat('de-CH', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    timeZone: 'Europe/Zurich',
    ...(time ? { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' as const } : {}),
  }).format(at);
const gradeLabel = (grade: number) =>
  grade <= 2 ? 'Kindergarten' : grade <= 8 ? `${grade - 2}. Klasse` : `OS ${grade - 2}`;

/** Opens the import from the people list's tab. */
async function openImport(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId('people.tab.import').click();
  await expect(page).toHaveURL('/people/import');
  await expect(page.getByTestId('people.import.title')).toHaveText('Personen importieren');
}

const choose = (
  page: Page,
  file: 'students.csv' | 'staff.csv',
  content: Buffer | string = file === 'staff.csv' ? rosterFiles.staff : rosterFiles.students,
) => page.getByTestId(`people.import.input.${file}`).setInputFiles(csvFile(file, content));

/** Chooses both files of the second export and starts the dry run. */
async function dryRun(page: Page, students: Buffer | string = rosterFiles.students): Promise<void> {
  await choose(page, 'students.csv', students);
  await choose(page, 'staff.csv');
  await page.getByTestId('people.import.run').click();
  await expect(page.getByTestId('people.import.check')).toBeVisible();
}

/** The counts of a dry run as one line: "Neu 0 · Geändert 3 · …". */
async function countsLine(page: Page): Promise<string> {
  const tiles = page.getByTestId('people.import.count');
  const labels = await tiles.getByTestId('people.import.count.label').allTextContents();
  const numbers = await tiles.getByTestId('people.import.count.n').allTextContents();
  return labels.map((l, i) => `${l.trim()} ${numbers[i]!.trim()}`).join(' · ');
}

/** The change of a person's field in the dry run. */
const change = (page: Page, name: string, field: string) =>
  page
    .getByTestId('people.import.change')
    .filter({ has: page.getByTestId('people.import.change.name').getByText(name, { exact: true }) })
    .filter({ has: page.getByTestId('people.import.change.field').getByText(field, { exact: true }) });

async function openPerson(page: Page, name: string): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId('people.list.search').fill(name);
  await expect(page.getByTestId('people.list.row')).toHaveCount(1);
  await page.getByTestId('people.list.name').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(name);
}

/** Nora's first name corrected locally, as in UJ-17.S5 (preconditions 3). */
async function correctNora(page: Page): Promise<void> {
  await openPerson(page, nora.name);
  await page.getByTestId('people.person.edit').click();
  await page.getByTestId('people.edit.firstName').fill(passportName);
  await page.getByTestId('people.edit.reason.first_name').fill(reason);
  await page.getByTestId('people.edit.save').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(`${passportName} ${nora.lastName}`);
}

/** Dry run and commit of the given students file. */
async function commit(page: Page, students: Buffer | string = rosterFiles.students): Promise<void> {
  await dryRun(page, students);
  await page.getByTestId('people.import.toCommit').click();
  await page.getByTestId('people.import.commit').click();
  await expect(page.getByTestId('people.import.commit.title')).toHaveText('Import übernommen');
}

test.describe('UJ-17 the office: roster sync', () => {
  test('choose the files @UJ-17.S11', async ({ page, shot }) => {
    await useSession(page, 'karin');
    await openImport(page);
    await expect(page.getByTestId('people.import.step.1')).toHaveText('1 Dateien');
    await expect(page.getByRole('heading', { level: 2 })).toHaveText('Dateien wählen');

    // Step 1 of 3 lists the expected columns of both files and offers both templates.
    const students = page.getByTestId('people.import.file.students.csv');
    const staff = page.getByTestId('people.import.file.staff.csv');
    await expect(students.getByTestId('people.import.column')).toHaveText([
      'external_id',
      'first_name',
      'last_name',
      'birth_date',
      'grade',
      'class',
      'student_email (freiwillig)',
      'guardian1_first_name',
      'guardian1_last_name',
      'guardian1_email',
      'guardian2_first_name',
      'guardian2_last_name',
      'guardian2_email',
    ]);
    await expect(staff.getByTestId('people.import.column')).toHaveText([
      'external_id',
      'first_name',
      'last_name',
      'email',
      'roles',
      'class (freiwillig)',
    ]);
    // The templates hold the header line the files must have.
    const header = rosterFiles.students.toString('utf8').split('\n')[0]!;
    await expect(students.getByTestId('people.import.template')).toHaveText('Vorlage students.csv');
    await expect(students.getByTestId('people.import.template')).toHaveAttribute(
      'href',
      `data:text/csv;charset=utf-8,${encodeURIComponent(`${header}\n`)}`,
    );
    await expect(staff.getByTestId('people.import.template')).toHaveText('Vorlage staff.csv');
    await expect(staff.getByTestId('people.import.template')).toHaveAttribute('download', 'staff.csv');

    // Without both files the dry run is not available.
    const run = page.getByTestId('people.import.run');
    await expect(run).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('people.import.hint')).toHaveText('Für den Probelauf braucht es beide Dateien.');

    // Chosen, removed, chosen again: read with rows, size and separator.
    await choose(page, 'students.csv');
    await expect(students.getByTestId('people.import.file.read')).toHaveText('Gelesen');
    await expect(students.getByTestId('people.import.chosen.line')).toHaveText('55 Zeilen · 6 KB · Trennzeichen ;');
    await expect(run).toHaveAttribute('aria-disabled', 'true');
    await students.getByTestId('people.import.remove').click();
    await expect(students.getByTestId('people.import.file.missing')).toHaveText('Fehlt noch');
    await expect(students.getByTestId('people.import.chosen')).toHaveCount(0);
    await choose(page, 'students.csv');
    await expect(students.getByTestId('people.import.chosen.line')).toHaveText(
      `${sync.studentRows} Zeilen · ${Math.floor(rosterFiles.students.length / 1024)} KB · Trennzeichen ;`,
    );
    await choose(page, 'staff.csv');
    await expect(staff.getByTestId('people.import.file.read')).toHaveText('Gelesen');
    await expect(staff.getByTestId('people.import.chosen.line')).toHaveText(
      `${sync.staffRows} Zeilen · 1 KB · Trennzeichen ;`,
    );

    // With both files the dry run is available.
    await expect(run).not.toHaveAttribute('aria-disabled');
    await expect(page.getByTestId('people.import.hint')).toHaveText(
      'Der Probelauf ändert nichts. Er zeigt, was beim Übernehmen passieren würde.',
    );
    await shot('UJ-17.S11', 'RosterImport');
  });

  test('the dry run shows what the commit does and changes nothing @UJ-17.S12 @phone', async ({ page, shot }) => {
    await useSession(page, 'karin');
    await correctNora(page);
    await openImport(page);
    await dryRun(page);

    await expect(page.getByTestId('people.import.unchanged')).toHaveText('Es wurde noch nichts geändert.');
    expect(await countsLine(page)).toBe('Neu 0 · Geändert 3 · Unverändert 57 · Fehlt in der Datei 1 · Fehler 1');

    // The error: problem, file, row, column and what to do.
    const issue = page.getByTestId('people.import.issue');
    await expect(issue).toHaveCount(1);
    await expect(issue.getByTestId('people.import.issue.problem')).toHaveText('Stufe fehlt');
    await expect(issue.getByTestId('people.import.issue.file')).toHaveText('students.csv');
    await expect(issue.getByTestId('people.import.issue.line')).toHaveText(String(sync.errorLine));
    await expect(issue.getByTestId('people.import.issue.column')).toHaveText(sync.errorColumn);
    await expect(issue.getByTestId('people.import.issue.todo')).toHaveText(
      'In der Schulverwaltung ergänzen und beim nächsten Abgleich wieder hochladen.',
    );

    // The changes per person and field with before, after and result.
    const noraName = `${passportName} ${nora.lastName}`;
    const cls = change(page, noraName, 'Klasse');
    await expect(cls.getByTestId('people.import.change.before')).toHaveText(sync.class.before);
    await expect(cls.getByTestId('people.import.change.after')).toHaveText(sync.class.after);
    await expect(cls.getByTestId('people.import.change.result')).toHaveText('Wird übernommen');
    const birth = change(page, sync.birthDate.name, 'Geburtsdatum');
    await expect(birth.getByTestId('people.import.change.before')).toHaveText(swissDay(sync.birthDate.before));
    await expect(birth.getByTestId('people.import.change.after')).toHaveText(swissDay(sync.birthDate.after));
    await expect(birth.getByTestId('people.import.change.result')).toHaveText('Wird übernommen');
    const first = change(page, noraName, 'Vorname');
    await expect(first.getByTestId('people.import.change.before')).toHaveText(`${passportName} (lokal korrigiert)`);
    await expect(first.getByTestId('people.import.change.after')).toHaveText(nora.firstName);
    await expect(first.getByTestId('people.import.change.result')).toHaveText('Ausnahme bleibt');
    await expect(first.getByTestId('people.import.change.note')).toHaveText(reason);
    const parent = change(page, sync.guardian.name, 'Elternteil 2');
    await expect(parent.getByTestId('people.import.change.before')).toHaveText('keiner');
    await expect(parent.getByTestId('people.import.change.after')).toHaveText(sync.guardian.after);
    await expect(parent.getByTestId('people.import.change.result')).toHaveText('Neu, noch nicht eingeladen');
    await expect(page.getByTestId('people.import.change')).toHaveCount(4);

    // Levin is missing from the file: marked, not deleted.
    const missing = page.getByTestId('people.import.missing.person');
    await expect(missing.getByTestId('people.import.missing.name')).toHaveText([levin.name]);
    await expect(missing.getByTestId('people.import.missing.line')).toHaveText(
      `${levin.externalId} · ${gradeLabel(levin.grade)} · ${levin.class}`,
    );
    await shot('UJ-17.S12', 'RosterImport');

    // The database is unchanged: Petra Gerber does not exist, Nora is still in her class.
    await openPerson(page, noraName);
    await expect(page.getByTestId('people.person.class')).toContainText(sync.class.before);
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.list.group.guardians').click();
    await page.getByTestId('people.list.search').fill(petra.name);
    await expect(page.getByTestId('people.list.row')).toHaveCount(0);
  });

  test('the commit applies the dry run and stores the report @UJ-17.S13', async ({ page, server, mail, shot }) => {
    await useSession(page, 'karin');
    await correctNora(page);
    await openImport(page);
    await dryRun(page);
    await page.getByTestId('people.import.toCommit').click();
    await expect(page.getByTestId('people.import.commit.title')).toHaveText('Übernehmen');
    await expect(page.getByTestId('people.import.preview.changed')).toHaveText(
      '3 Personen werden geändert; 1 Elternteil neu angelegt und verknüpft.',
    );
    await shot('UJ-17.S13', 'RosterImport');
    await page.getByTestId('people.import.commit').click();

    // One transaction; the summary names who committed and when.
    await expect(page.getByTestId('people.import.commit.title')).toHaveText('Import übernommen');
    const summary = page.getByTestId('people.import.summary');
    await expect(summary.getByTestId('people.import.summary.by')).toHaveText(
      `${zurich(server.start, true)} · ${karin.name}`,
    );
    await expect(summary.getByTestId('people.import.summary.changed')).toHaveText('3 Personen');
    await expect(summary.getByTestId('people.import.summary.new')).toHaveText('1 Elternteil');
    await expect(summary.getByTestId('people.import.summary.kept')).toHaveText('1 Feld');
    await expect(summary.getByTestId('people.import.summary.missing')).toHaveText('1 Person');
    await expect(summary.getByTestId('people.import.summary.errors')).toHaveText(
      `1 Zeile (students.csv, Zeile ${sync.errorLine})`,
    );
    // The new guardian is not invited; the line leads to the people not yet invited.
    await expect(page.getByTestId('people.import.notInvited.title')).toHaveText(
      '1 neue Person ist noch nicht eingeladen',
    );
    await expect(page.getByTestId('people.import.notInvited.who')).toHaveText(
      `${petra.name}, Elternteil von ${sync.guardian.name}. Einladungen gehen nur mit einer Welle raus.`,
    );
    await expect(page.getByTestId('people.import.toInvitations')).toHaveAttribute('href', '/people?status=notInvited');
    await shot('UJ-17.S13', 'RosterImport');

    // The step buttons go back without losing the files.
    await page.getByTestId('people.import.step.1').click();
    await expect(page.getByTestId('people.import.file.read')).toHaveCount(2);
    await page.getByTestId('people.import.step.3').click();
    await expect(page.getByTestId('people.import.summary')).toBeVisible();

    // The report is stored and stays retrievable.
    await page.reload();
    await expect(page.getByTestId('people.import.latest')).toContainText(
      `${zurich(server.start, true)} · ${karin.name}`,
    );
    await page.getByTestId('people.import.latest.open').click();
    await expect(page.getByTestId('people.import.summary.errors')).toHaveText(
      `1 Zeile (students.csv, Zeile ${sync.errorLine})`,
    );
    // Neuen Abgleich starten returns to step 1 with no files.
    await page.getByTestId('people.import.restart').click();
    await expect(page.getByTestId('people.import.file.missing')).toHaveCount(2);

    // No email and no personal notice leaves.
    await server.quiesce();
    for (const address of [petra.email!, seed.people.mirjam.email, ...finnGuardians.map((g) => g.email)]) {
      expect(await mail.to(address), address).toEqual([]);
    }

    // The dashboard shows the import issue, and its Schnellzugriff opens the import.
    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    await expect(page.getByTestId('people.dashboard.import.title')).toHaveText('Import: 1 Zeile nicht übernommen');
    await expect(page.getByTestId('people.dashboard.import.hint')).toHaveText(
      `Abgleich vom ${zurich(server.start, false)} · students.csv, Zeile ${sync.errorLine}: Stufe fehlt`,
    );
    await expect(page.getByTestId('people.dashboard.import')).toHaveAttribute('href', '/people/import');
    await shot('UJ-17.S13', 'Dashboard');
    await page.getByTestId('people.dashboard.importShortcut').click();
    await expect(page).toHaveURL('/people/import');
  });

  test('a dry run needs both files and every column @UJ-17.E2', async ({ page, shot }) => {
    await useSession(page, 'karin');
    await openImport(page);
    await choose(page, 'students.csv');
    // The button is aria-disabled, not disabled: it stays focusable and a click is answered with the
    // reason. Playwright's click() waits for an enabled element, so the click is dispatched.
    const run = page.getByTestId('people.import.run');
    await expect(run).toHaveAttribute('aria-disabled', 'true');
    await run.dispatchEvent('click');
    const hint = page.getByTestId('people.import.hint');
    await expect(hint).toHaveText('Für den Probelauf braucht es beide Dateien.');
    await expect(hint).toHaveClass(/sk-error/);
    await expect(page.getByTestId('people.import.check')).toHaveCount(0);
    await expect(page.getByTestId('people.import.step.2')).toBeDisabled();

    // staff.csv without its column external_id.
    const withoutId = rosterFiles.staff
      .toString('utf8')
      .split('\n')
      .map((line) => line.split(';').slice(1).join(';'))
      .join('\n');
    await choose(page, 'staff.csv', withoutId);
    await page.getByTestId('people.import.run').click();
    const issue = page.getByTestId('people.import.issue');
    await expect(issue.getByTestId('people.import.issue.problem')).toContainText(['Spalte external_id fehlt']);
    const header = issue.filter({ hasText: 'Spalte external_id fehlt' });
    await expect(header.getByTestId('people.import.issue.file')).toHaveText('staff.csv');
    await expect(header.getByTestId('people.import.issue.column')).toHaveText('external_id');
    // Nothing can be committed.
    await expect(page.getByTestId('people.import.notCommittable')).toBeVisible();
    await expect(page.getByTestId('people.import.toCommit')).toHaveCount(0);
    await expect(page.getByTestId('people.import.step.3')).toBeDisabled();
    await shot('UJ-17.E2', 'RosterImport');
  });

  test('a student missing from the file is marked, never deleted @UJ-17.E3', async ({ page, shot }) => {
    await useSession(page, 'karin');
    await openImport(page);
    await commit(page);

    // Levin keeps everything and carries the mark.
    await openPerson(page, levin.name);
    await expect(page.getByTestId('people.person.missingImport')).toHaveText('Fehlt im Import');
    await expect(page.getByTestId('people.person.class')).toContainText(levin.class);
    await expect(page.getByTestId('people.person.birthDate')).toHaveText(swissDay(levin.birthDate));
    await expect(page.getByTestId('people.person.guardian')).toHaveCount(2);
    await shot('UJ-17.E3', 'PersonDetail');

    // The next upload holds him again: the mark is gone.
    await openImport(page);
    await dryRun(page, `${rosterFiles.students.toString('utf8')}${sync.missingRow}\n`);
    const back = change(page, levin.name, 'Import');
    await expect(back.getByTestId('people.import.change.before')).toHaveText('Fehlt im Import');
    await expect(back.getByTestId('people.import.change.after')).toHaveText('In der Datei');
    await expect(back.getByTestId('people.import.change.result')).toHaveText('Wieder in der Datei');
    await expect(page.getByTestId('people.import.missing')).toHaveCount(0);
    await shot('UJ-17.E3', 'RosterImport');
    await page.getByTestId('people.import.toCommit').click();
    await page.getByTestId('people.import.commit').click();
    await expect(page.getByTestId('people.import.commit.title')).toHaveText('Import übernommen');
    await openPerson(page, levin.name);
    await expect(page.getByTestId('people.person.missingImport')).toHaveCount(0);
  });

  test('a person added by hand is not touched by the import @UJ-17.E4', async ({ page, shot }) => {
    const milan = roster.additions.milan;
    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.list.add').click();
    await page.getByTestId('people.new.firstName').fill(milan.firstName);
    await page.getByTestId('people.new.lastName').fill(milan.lastName);
    await page.getByTestId('people.new.grade').selectOption({ label: gradeLabel(milan.grade!) });
    await page.getByTestId('people.new.class').selectOption({ label: milan.class! });
    await page.getByTestId('people.new.save').click();
    await expect(page.getByTestId('people.person.name')).toHaveText(milan.name);

    await openImport(page);
    await dryRun(page);
    // Milan is neither changed nor listed as missing.
    await expect(page.getByTestId('people.import.missing.name')).toHaveText([levin.name]);
    await expect(page.getByTestId('people.import.change.name').getByText(milan.name)).toHaveCount(0);
    await shot('UJ-17.E4', 'RosterImport');
    await page.getByTestId('people.import.toCommit').click();
    await page.getByTestId('people.import.commit').click();
    await expect(page.getByTestId('people.import.commit.title')).toHaveText('Import übernommen');

    await openPerson(page, milan.name);
    await expect(page.getByTestId('people.person.source')).toHaveText('Manuell');
    await expect(page.getByTestId('people.person.externalId')).toHaveText('keine');
    await expect(page.getByTestId('people.person.missingImport')).toHaveCount(0);
    await expect(page.getByTestId('people.person.class')).toContainText(milan.class!);
    await shot('UJ-17.E4', 'PersonDetail');
  });
});

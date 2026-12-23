import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { GRADE_PICKS, gradePick, openImport } from '../../fixtures/roster';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: the school's levels (*Stufen*) and the own labels of the grades (slice 1D.16, REQ-CUST-GOV-028,
// ADR-24; boards SettingsSchool, Classes, RosterImport). The school admin keeps both lists in the
// settings; the secretary sees them live in Klassen und Coaches and in step 1 of the import. Staff use
// the sessions the setup project signed in for real (useSession). A grade is the HarmoS number 0-12;
// a file, a rule or a grid stores the number, never a label.

const roster = seed.roster;
const karin = seed.people.karin;
const svc = SettingsServiceDefinition;

type Level = { id: string; name: string; gradeFrom: number; gradeTo: number };
type Label = { grade: number; label: string };

const nora = roster.students.find((s) => s.persona === seed.people.nora.persona)!;
const leo = roster.students.find((s) => s.name === 'Leo Keller')!;

/** The three own labels of UJ-17.S74 for the grades 9 to 11. */
const SHIFTED: Label[] = [
  { grade: 9, label: '7. Klasse' },
  { grade: 10, label: '8. Klasse' },
  { grade: 11, label: '9. Klasse' },
];

async function openSettings(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.settings').click();
  await expect(page).toHaveURL('/settings');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Einstellungen');
}

/** Klassen und Coaches from the people list. */
async function openClasses(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId('people.tab.classes').click();
  await expect(page).toHaveURL('/people/classes');
}

/** The audit rows on the school admin's dashboard, newest first: the seed has none, so they are the test's own. */
async function auditRows(page: Page, what: string[]): Promise<void> {
  await page.getByTestId('shell.nav.overview').click();
  await expect(page).toHaveURL('/overview');
  const rows = page.getByTestId('people.dashboard.audit.row');
  await expect(rows.getByTestId('people.dashboard.audit.what')).toHaveText(what);
  await expect(rows.getByTestId('people.dashboard.audit.who')).toHaveText(what.map(() => karin.name));
}

/** A change of the levels or labels tells nobody: no email, once every job ran. */
async function nobodyMailed(server: Server, mail: { to(a: string): Promise<unknown[]> }) {
  await server.quiesce();
  for (const person of [seed.people.lukas, seed.people.andrea, seed.people.mirjam, seed.people.nora, karin]) {
    expect(await mail.to(person.email)).toHaveLength(0);
  }
}

/** Saves the levels and labels through the school admin's own raw client, as the form would: the setup of a step. */
async function saveLists(
  page: Page,
  server: Server,
  change: (now: { levels: Level[]; labels: Label[] }) => { levels?: Level[]; labels?: Label[] },
): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const opened = (await firstValueFrom(rpc.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
    const next = change({
      levels: opened.levels.map((l) => ({ id: l.id, name: l.name, gradeFrom: l.gradeFrom, gradeTo: l.gradeTo })),
      labels: opened.gradeLabels.map((l) => ({ grade: l.grade, label: l.label })),
    });
    await firstValueFrom(
      rpc.transport.request(svc, svc.methods.saveSchoolSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: opened.version,
        section: {
          $case: 'levels',
          levels: {
            levels: next.levels ?? opened.levels,
            gradeLabels: next.labels ?? opened.gradeLabels,
          },
        },
      }),
    );
  } finally {
    rpc.close();
  }
}

/** The levels of UJ-17.S71: Primarschule becomes Unterstufe (3-4) and Mittelstufe (5-8), Orientierungsschule Oberstufe. */
const split = (levels: Level[]): Level[] => [
  ...levels.filter((l) => l.name === 'Spielgruppe' || l.name === 'Kindergarten'),
  { ...levels.find((l) => l.name === 'Primarschule')!, name: 'Unterstufe', gradeTo: 4 },
  { id: '', name: 'Mittelstufe', gradeFrom: 5, gradeTo: 8 },
  { ...levels.find((l) => l.name === 'Orientierungsschule')!, name: 'Oberstufe' },
];

/** The grade rows of the section in edit mode, by the built-in text of the row ("9 · OS 7"). */
const gradeRow = (page: Page, built: string) =>
  page
    .getByTestId('settings.levels')
    .getByTestId('settings.grade')
    .filter({ has: page.getByTestId('settings.grade.built').filter({ hasText: built }) });

/** The status code of a raw call: OK, or the server's refusal. */
const statusOf = (call: Promise<unknown>) =>
  call.then(
    () => GrpcStatus.OK,
    (error: { code?: GrpcStatus }) => error.code,
  );

test.describe('UJ-17 the levels and grade labels of the school', () => {
  test('the levels: split Primarschule, rename, live in Klassen und Coaches and in the import @UJ-17.S71 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/people');
    await openClasses(andrea);
    const levelsOf = (name: string) =>
      andrea.getByTestId('people.classes.class').filter({ hasText: name }).getByTestId('people.classes.class.levels');
    await expect(levelsOf('Basisstufe')).toHaveText('Kindergarten, Primarschule');

    await useSession(page, 'karin');
    await openSettings(page);
    const card = page.getByTestId('settings.levels');
    // The defaults, as the screens named them before.
    await expect(card.getByTestId('settings.levels.item.name')).toHaveText([
      'Spielgruppe',
      'Kindergarten',
      'Primarschule',
      'Orientierungsschule',
    ]);
    await expect(card.getByTestId('settings.levels.item.grades')).toHaveText([
      gradePick(0),
      `${gradePick(1)} bis ${gradePick(2)}`,
      `${gradePick(3)} bis ${gradePick(8)}`,
      `${gradePick(9)} bis ${gradePick(12)}`,
    ]);
    await expect(card.getByTestId('settings.grades.item.text')).toHaveText(GRADE_PICKS);

    // Every grade picker lists all 13 grades with their number.
    await card.getByTestId('settings.levels.edit').click();
    const rows = card.getByTestId('settings.level');
    await expect(rows).toHaveCount(4);
    await expect(rows.first().getByTestId('settings.level.from').locator('option')).toHaveText(GRADE_PICKS);
    await expect(rows.first().getByTestId('settings.level.to').locator('option')).toHaveText(GRADE_PICKS);

    // Primarschule becomes Unterstufe (3-4), a new Mittelstufe takes 5-8, Orientierungsschule is Oberstufe.
    await rows.nth(2).getByTestId('settings.level.name').fill('Unterstufe');
    await rows
      .nth(2)
      .getByTestId('settings.level.to')
      .selectOption({ label: gradePick(4) });
    await rows.nth(3).getByTestId('settings.level.name').fill('Oberstufe');
    await card.getByTestId('settings.levels.add').click();
    await expect(rows).toHaveCount(5);
    const mittel = rows.nth(4);
    await mittel.getByTestId('settings.level.name').fill('Mittelstufe');
    await mittel.getByTestId('settings.level.from').selectOption({ label: gradePick(5) });
    await mittel.getByTestId('settings.level.to').selectOption({ label: gradePick(8) });
    await shot('UJ-17.S71', 'SettingsSchool');
    await card.getByTestId('settings.levels.save').click();
    await expect(card.getByTestId('settings.levels.saved')).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.levels.item.name')).toHaveText([
      'Spielgruppe',
      'Kindergarten',
      'Unterstufe',
      'Mittelstufe',
      'Oberstufe',
    ]);
    await expect(card.getByTestId('settings.levels.item.grades')).toHaveText([
      gradePick(0),
      `${gradePick(1)} bis ${gradePick(2)}`,
      `${gradePick(3)} bis ${gradePick(4)}`,
      `${gradePick(5)} bis ${gradePick(8)}`,
      `${gradePick(9)} bis ${gradePick(12)}`,
    ]);
    await expect(card.getByTestId('settings.levels.warning')).toHaveCount(0);

    // Live in the secretary's Klassen und Coaches, without a reload: a class counts into the levels of its children's grades.
    await expect(levelsOf('Basisstufe')).toHaveText('Kindergarten, Unterstufe');
    await expect(levelsOf('3./4. Klasse')).toHaveText('Mittelstufe');
    await expect(levelsOf('5./6. Klasse')).toHaveText('Mittelstufe');
    await expect(levelsOf('OS 7/8')).toHaveText('Oberstufe');
    await expect(levelsOf('OS 8/9')).toHaveText('Oberstufe');
    await shot('UJ-17.S71', 'Classes', andrea);

    // Step 1 of the import names the column grade and lists the levels, with the link to the section.
    await openImport(page);
    const levels = page.getByTestId('people.import.levels');
    await expect(levels.getByTestId('people.import.levels.grade')).toContainText('Klassenstufe, 0 bis 12');
    await expect(levels.getByTestId('people.import.level.name')).toHaveText([
      'Spielgruppe',
      'Kindergarten',
      'Unterstufe',
      'Mittelstufe',
      'Oberstufe',
    ]);
    await expect(levels.getByTestId('people.import.level.grades')).toHaveText([
      gradePick(0),
      `${gradePick(1)} bis ${gradePick(2)}`,
      `${gradePick(3)} bis ${gradePick(4)}`,
      `${gradePick(5)} bis ${gradePick(8)}`,
      `${gradePick(9)} bis ${gradePick(12)}`,
    ]);
    await shot('UJ-17.S71', 'RosterImport');
    await levels.getByTestId('people.import.levels.edit').click();
    await expect(page).toHaveURL('/settings#levels');
    await expect(page.getByTestId('settings.levels')).toBeVisible();

    // One audit row; nobody is notified.
    await auditRows(page, ['Einstellungen geändert: Stufen']);
    await nobodyMailed(server, mail);
  });

  test('refused levels, a grade without a level only a warning, and the raw calls of the others @UJ-17.E46', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await saveLists(page, server, ({ levels }) => ({ levels: split(levels) }));
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/people');

    await openSettings(page);
    const card = page.getByTestId('settings.levels');
    await card.getByTestId('settings.levels.edit').click();
    const rows = card.getByTestId('settings.level');
    await expect(rows).toHaveCount(5);
    // Mittelstufe from 4 overlaps Unterstufe, and Oberstufe has no name: both are shown at once, nothing is saved.
    await rows
      .nth(3)
      .getByTestId('settings.level.from')
      .selectOption({ label: gradePick(4) });
    await rows.nth(4).getByTestId('settings.level.name').fill('');
    await card.getByTestId('settings.levels.save').click();
    await expect(rows.nth(3).getByTestId('settings.level.rangeError')).toHaveText(
      `Überschneidet sich mit «Unterstufe» (${gradePick(4)}).`,
    );
    await expect(rows.nth(4).getByRole('alert')).toHaveText('Bitte einen Namen eingeben.');
    await expect(card.getByTestId('settings.levels.saved')).toHaveText('');
    await shot('UJ-17.E46', 'SettingsSchool');

    // Two equal names are refused at the second.
    await rows
      .nth(3)
      .getByTestId('settings.level.from')
      .selectOption({ label: gradePick(5) });
    await rows.nth(4).getByTestId('settings.level.name').fill('mittelstufe');
    await card.getByTestId('settings.levels.save').click();
    await expect(rows.nth(4).getByRole('alert')).toHaveText('Diesen Namen gibt es schon.');

    // Fixed, and Kindergarten removed: saved with the warning, never a block.
    await rows.nth(4).getByTestId('settings.level.name').fill('Oberstufe');
    await rows.nth(1).getByTestId('settings.level.remove').click();
    await card.getByTestId('settings.levels.save').click();
    await expect(card.getByTestId('settings.levels.saved')).toHaveText('Gespeichert um 08:00');
    const students = roster.students.filter((s) => s.grade === 2).length;
    expect(students).toBeGreaterThan(0);
    await expect(card.getByTestId('settings.levels.warning')).toHaveText(
      `${students} Schülerinnen und Schüler der Klassenstufe ${gradePick(2)} gehören zu keiner Stufe.`,
    );
    await expect(card.getByTestId('settings.levels.item.name')).toHaveText([
      'Spielgruppe',
      'Unterstufe',
      'Mittelstufe',
      'Oberstufe',
    ]);
    await shot('UJ-17.E46', 'SettingsSchool');

    // Basisstufe now reads "Ohne Stufe, Unterstufe" in the secretary's list, live.
    await openClasses(andrea);
    await expect(
      andrea
        .getByTestId('people.classes.class')
        .filter({ hasText: 'Basisstufe' })
        .getByTestId('people.classes.class.levels'),
    ).toHaveText('Ohne Stufe, Unterstufe');
    await shot('UJ-17.E46', 'Classes', andrea);

    // The secretary reads the levels in step 1 of the import, without the link to the section.
    await openImport(andrea);
    await expect(andrea.getByTestId('people.import.level.name')).toHaveText([
      'Spielgruppe',
      'Unterstufe',
      'Mittelstufe',
      'Oberstufe',
    ]);
    await expect(andrea.getByTestId('people.import.levels.edit')).toHaveCount(0);
    await shot('UJ-17.E46', 'RosterImport', andrea);

    // The secretary's and the teacher's raw calls are refused; the levels stay.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    for (const who of [andrea, lukas]) {
      const rpc = await rawRpc(who.request, server.url);
      try {
        const opened = (await firstValueFrom(rpc.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
        expect(
          await statusOf(
            firstValueFrom(
              rpc.transport.request(svc, svc.methods.saveSchoolSettings, {
                idempotencyKey: crypto.randomUUID(),
                expectedVersion: opened.version,
                section: {
                  $case: 'levels',
                  levels: { levels: [{ id: '', name: 'Alles', gradeFrom: 0, gradeTo: 12 }], gradeLabels: [] },
                },
              }),
            ),
          ),
        ).toBe(GrpcStatus.PERMISSION_DENIED);
        expect(opened.levels.map((l) => l.name)).toEqual(['Spielgruppe', 'Unterstufe', 'Mittelstufe', 'Oberstufe']);
      } finally {
        rpc.close();
      }
    }

    // Two audit rows (the setup and the save without Kindergarten); nobody is notified.
    await auditRows(page, ['Einstellungen geändert: Stufen', 'Einstellungen geändert: Stufen']);
    await nobodyMailed(server, mail);
  });

  test('own grade labels: live in French, on the person page, the form and the import @UJ-17.S74 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    // The secretary switches to French and has Klassen und Coaches open.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/account/appearance');
    await andrea.getByTestId('account.appearance.lang.fr-CH').click();
    await expect(andrea.getByTestId('account.appearance.lang.fr-CH')).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-17.S74', 'Appearance', andrea);
    await andrea.goto('/people/classes');
    const grades = (name: string) =>
      andrea.getByTestId('people.classes.class').filter({ hasText: name }).getByTestId('people.classes.class.grades');
    await expect(grades('Basisstufe')).toContainText('École enfantine');

    await useSession(page, 'karin');
    await openSettings(page);
    const card = page.getByTestId('settings.levels');
    // 13 grades with number, built-in label and the field for an own label.
    await card.getByTestId('settings.levels.edit').click();
    await expect(card.getByTestId('settings.grade')).toHaveCount(13);
    await expect(card.getByTestId('settings.grade.built')).toHaveText(GRADE_PICKS);
    for (const g of SHIFTED) {
      await gradeRow(page, gradePick(g.grade)).getByTestId('settings.grade.own').fill(g.label);
    }
    await shot('UJ-17.S74', 'SettingsSchool');
    await card.getByTestId('settings.levels.save').click();
    await expect(card.getByTestId('settings.levels.saved')).toHaveText('Gespeichert um 08:00');
    const picks = GRADE_PICKS.map((p, g) =>
      SHIFTED.find((s) => s.grade === g) ? `${g} · ${SHIFTED.find((s) => s.grade === g)!.label}` : p,
    );
    await expect(card.getByTestId('settings.grades.item.text')).toHaveText(picks);

    // Live in the secretary's French list: OS 7/8 now shows the own labels; Basisstufe keeps the French built-in ones.
    await expect(grades('OS 7/8')).toHaveText('7. Klasse et 8. Klasse');
    await expect(grades('OS 8/9')).toHaveText('8. Klasse et 9. Klasse');
    await expect(grades('Basisstufe')).toContainText('École enfantine');
    await shot('UJ-17.S74', 'Classes', andrea);

    // Nora's page shows the label only; the form's picker shows number and label.
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.list.search').fill(nora.lastName);
    await page.getByTestId('people.list.name').filter({ hasText: nora.name }).click();
    await expect(page.getByTestId('people.person.grade')).toHaveText('8. Klasse, 10H (offiziell 11H)');
    await shot('UJ-17.S74', 'PersonDetail');
    await page.goto('/people/new');
    const picker = page.getByTestId('people.new.grade');
    await expect(picker.locator('option')).toHaveText(['Bitte wählen', ...picks]);
    await picker.selectOption({ label: `10 · 8. Klasse` });
    await expect(picker.locator('option:checked')).toHaveText('10 · 8. Klasse');
    await expect(picker.locator('option').last()).toHaveText(gradePick(12));
    await shot('UJ-17.S74', 'PersonEdit');

    // Step 1 of the import lists the grades with their labels; the file keeps the numbers.
    await openImport(page);
    await page.getByTestId('people.import.grades.toggle').click();
    await expect(page.getByTestId('people.import.grade')).toHaveText(picks);
    await shot('UJ-17.S74', 'RosterImport');

    await auditRows(page, ['Einstellungen geändert: Bezeichnungen der Klassenstufen']);
    await nobodyMailed(server, mail);
  });

  test('own labels: empty and taken ones are refused, Standard checks the whole list @UJ-17.E52', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await saveLists(page, server, () => ({ labels: SHIFTED }));
    await openSettings(page);
    const card = page.getByTestId('settings.levels');
    await card.getByTestId('settings.levels.edit').click();
    const g11 = gradeRow(page, gradePick(11));
    const g9 = gradeRow(page, gradePick(9));
    const saved = card.getByTestId('settings.levels.saved');

    // An empty own label.
    await g11.getByTestId('settings.grade.own').fill('');
    await card.getByTestId('settings.levels.save').click();
    await expect(g11.getByRole('alert')).toHaveText('Bitte eine Bezeichnung eingeben oder «Standard» wählen.');
    await expect(saved).toHaveText('');
    await shot('UJ-17.E52', 'SettingsSchool');

    // A label another grade shows already: 5. Klasse is the built-in label of grade 7.
    await g11.getByTestId('settings.grade.own').fill('5. Klasse');
    await card.getByTestId('settings.levels.save').click();
    await expect(g11.getByRole('alert')).toHaveText(`Diese Bezeichnung hat schon die Klassenstufe ${gradePick(7)}.`);
    await expect(saved).toHaveText('');

    // OS 9 for grade 9 is saved, since grade 11 shows 9. Klasse.
    await g11.getByTestId('settings.grade.own').fill('9. Klasse');
    await g9.getByTestId('settings.grade.own').fill('OS 9');
    await card.getByTestId('settings.levels.save').click();
    await expect(saved).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.grades.item.text').nth(9)).toHaveText('9 · OS 9');
    await expect(card.getByTestId('settings.grades.item.text').nth(11)).toHaveText('11 · 9. Klasse');

    // Standard on grade 11 alone: its built-in label OS 9 is taken by grade 9.
    await card.getByTestId('settings.levels.edit').click();
    await g11.getByTestId('settings.grade.standard').click();
    await card.getByTestId('settings.levels.save').click();
    await expect(g11.getByRole('alert')).toHaveText(
      `Diese Bezeichnung hat schon die Klassenstufe ${gradePick(9).replace('OS 7', 'OS 9')}.`,
    );
    await shot('UJ-17.E52', 'SettingsSchool');

    // Standard on both in one save is saved: the labels are checked as one list.
    await g9.getByTestId('settings.grade.standard').click();
    await card.getByTestId('settings.levels.save').click();
    await expect(saved).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.grades.item.text').nth(9)).toHaveText(gradePick(9));
    await expect(card.getByTestId('settings.grades.item.text').nth(11)).toHaveText(gradePick(11));

    // The setup, OS 9 and Standard on both: one audit row each; nobody is notified.
    const what = 'Einstellungen geändert: Bezeichnungen der Klassenstufen';
    await auditRows(page, [what, what, what]);
    await nobodyMailed(server, mail);
  });

  test('HarmoS-Bezeichnungen fills 1H to 11H, saved only with Speichern @UJ-17.S77', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await saveLists(page, server, () => ({ labels: SHIFTED }));
    await openSettings(page);
    const card = page.getByTestId('settings.levels');
    await card.getByTestId('settings.levels.edit').click();
    await card.getByTestId('settings.grades.harmos').click();
    // 1H to 11H also replace 7. Klasse to 9. Klasse; the grades 0 and 12 stay as they are.
    const own = card.getByTestId('settings.grade.own');
    const expected = ['', ...Array.from({ length: 11 }, (_, i) => `${i + 1}H`), ''];
    for (const [g, text] of expected.entries()) await expect(own.nth(g)).toHaveValue(text);
    // Nothing is saved yet.
    const rpc = await rawRpc(page.request, server.url);
    try {
      const held = (await firstValueFrom(rpc.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
      expect(held.gradeLabels.map((l) => l.label)).toEqual(SHIFTED.map((l) => l.label));
    } finally {
      rpc.close();
    }
    await gradeRow(page, gradePick(0)).getByTestId('settings.grade.own').fill('Spielgruppe 3+');
    await shot('UJ-17.S77', 'SettingsSchool');
    await card.getByTestId('settings.levels.save').click();
    await expect(card.getByTestId('settings.levels.saved')).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.grades.item.text')).toHaveText([
      '0 · Spielgruppe 3+',
      ...Array.from({ length: 11 }, (_, i) => `${i + 1} · ${i + 1}H`),
      gradePick(12),
    ]);

    // The people list shows Nora and Leo with their grade label, the pickers list 10 · 10H.
    await page.getByTestId('shell.nav.people').click();
    await expect(page).toHaveURL('/people');
    await page.getByTestId('people.list.search').fill(nora.lastName);
    const row = (name: string) => page.getByTestId('people.list.row').filter({ hasText: name });
    await expect(row(nora.name).getByTestId('people.list.sub')).toHaveText(`${nora.grade}H`);
    await expect(row(leo.name).getByTestId('people.list.sub')).toHaveText(`${leo.grade}H`);
    await shot('UJ-17.S77', 'People');
    await page.goto('/people/new');
    await expect(page.getByTestId('people.new.grade').locator('option').nth(11)).toHaveText('10 · 10H');

    const what = 'Einstellungen geändert: Bezeichnungen der Klassenstufen';
    await auditRows(page, [what, what]);
    await nobodyMailed(server, mail);
  });
});

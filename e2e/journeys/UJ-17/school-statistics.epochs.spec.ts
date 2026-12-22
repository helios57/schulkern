import type { Page } from '@playwright/test';
import { LevelEvaluationMode } from '../../../frontend/src/gen/schulkern/epochs/v1/evaluation';
import { expect, test } from '../../fixtures';
import { idOf, offerAll } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/coach';
import { EVALUATIONS, saveFeedback, setEvaluations } from '../../fixtures/evaluation';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { setUpLevels } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { enrolMael, excludeModule, noraNow, recordMael, reportWorld, tileOf } from '../../fixtures/reports';
import { gradeLabel } from '../../fixtures/roster';
import { seed } from '../../fixtures/seed';
import { enrolFor } from '../../fixtures/week';

// UJ-17.S56, S108, S109 (slice 2G.6, feature epochs, boards CoachReports, StatisticsPdf, SettingsSchool, Reports and CoachPlans;
// REQ-CUST-ACAD-026, -028, -051): the statistics of the whole school per student and per subject, and the levels whose reports list the
// modules that do not count.

const JULIA = seed.roster.students.find((s) => s.name === 'Julia Widmer')!;

const person = (page: Page, name: string) =>
  page.getByTestId('cr.person').filter({ has: page.getByTestId('cr.person.name').getByText(name, { exact: true }) });
const subject = (page: Page, name: string) =>
  page.getByTestId('cr.subject').filter({ has: page.getByTestId('cr.subject.name').getByText(name, { exact: true }) });

test.describe('UJ-17 the statistics of the school', () => {
  test('Ganze Schule: Nora 20,5 / 19 / 1 Unter dem Ziel, Pro Fach, the grades narrow both, Schuljahr is Vorläufig, and the PDF @UJ-17.S56 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await reportWorld(server, mail, newPage);
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/overview');
    await expect(karin.getByTestId('people.dashboard.reports')).toBeVisible();
    await shot('UJ-17.S56', 'Dashboard', karin);
    await karin.getByTestId('people.dashboard.reports').click();
    await karin.getByTestId('cr.scope.school').click();
    await expect(karin.getByTestId('cr.period')).toHaveText('Epoche 2 · 26.10.–18.12.2026');
    const nora = person(karin, NORA.name);
    await expect(nora.getByTestId('cr.person.coach')).toHaveText('Lukas Meier');
    await expect(nora.getByTestId('cr.person.enrolled')).toHaveText('20,5');
    await expect(nora.getByTestId('cr.person.completed')).toHaveText('19');
    await expect(nora.getByTestId('cr.person.not')).toHaveText('1 Modul');
    await expect(nora.getByTestId('cr.person.withdrawn')).toHaveText('–');
    await expect(nora.getByTestId('cr.person.stand')).toHaveText('Unter dem Ziel');
    await expect(karin.getByTestId('cr.person')).toHaveCount(seed.roster.students.length);
    await shot('UJ-17.S56', 'CoachReports', karin);

    // OS 7 to OS 9: only their students, in both views, and the count names the grades.
    for (const name of ['OS 7', 'OS 8', 'OS 9']) await karin.getByRole('button', { name, exact: true }).click();
    const older = seed.roster.students.filter((x) => x.grade! >= 9).length;
    await expect(karin.getByTestId('cr.person')).toHaveCount(older);
    await expect(karin.getByTestId('cr.school.count')).toHaveText(
      `${older} Schülerinnen und Schüler · OS 7, OS 8, OS 9`,
    );
    await expect(nora).toHaveCount(1);
    await karin.getByTestId('cr.school.subject').click();
    // Rechtschreibung is not completed, Erzählen is: 1.5 of 3 WS.
    const deutsch = subject(karin, 'Deutsch');
    await expect(deutsch.getByTestId('cr.subject.offerings')).toHaveText('2');
    // Jonas holds one too, without a completion.
    await expect(deutsch.getByTestId('cr.subject.not')).toHaveText('1 · 1 offen');
    await expect(deutsch.getByTestId('cr.subject.ws')).toHaveText('1,5');

    await karin.getByTestId('cr.view.year').click();
    await expect(karin.getByTestId('cr.period')).toHaveText('Schuljahr 2026/27');
    await expect(karin.getByTestId('cr.state')).toHaveText('Vorläufig · Stand 19.12.2026');
    await expect(deutsch.getByTestId('cr.subject.ws')).toHaveText('1,5');
    await shot('UJ-17.S56', 'CoachReports', karin);
    const file = await bytesOf(await downloadOf(karin, () => karin.getByTestId('cr.school.pdf').click()));
    expect(file.toString('latin1')).toContain('/MediaBox [0 0 595.28 841.89]');
    const lines = pdfLines(file);
    for (const line of ['Schulstatistik Schuljahr 2026/27, pro Fach', 'OS 7, OS 8, OS 9', 'Deutsch'])
      expect(lines).toContain(line);

    // Only grade 6: nobody of the Oberstufe.
    await karin.getByTestId('cr.school.person').click();
    await expect(nora.getByTestId('cr.person.enrolled')).toHaveText('20,5');
    await karin.getByTestId('cr.grade.all').click();
    await karin.getByTestId('cr.grade.6').click();
    await expect(karin.getByTestId('cr.person')).toHaveCount(seed.roster.students.filter((x) => x.grade === 6).length);
    await expect(nora).toHaveCount(0);
    await karin.getByTestId('cr.grade.all').click();
    await nora.getByTestId('cr.person.name').click();
    await expect(karin.getByTestId('rp.period')).toHaveText('Schuljahr 2026/27');
  });

  test('Julia has feedback: apart from the table, in no tile, and the link opens her feedback; with sheets Mael counts modules @UJ-17.S109', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const titles = ['Kochen', 'Tanzen', 'Wald', 'Malen'];
    let julia = '';
    let hers = { mael: '', offerings: [] as string[] };
    let made: Record<string, string> = {};
    const w = await reportWorld(server, mail, newPage, {
      before: (world) =>
        withRpc(world.office, server, async (admin) => {
          await setUpLevels(admin);
          await setEvaluations(admin, EVALUATIONS);
          julia = await idOf(admin, 'Julia Widmer');
          hers = await enrolMael(admin);
          made = await offerAll(
            admin,
            titles.map((title, i) => ({ title, teacher: 'Ruth Ammann', weekday: i + 1, window: 1, tenths: 10 })),
          );
          for (const title of titles) await enrolFor(admin, julia, made[title]!);
        }),
    });
    expect(
      await saveFeedback(w.office, server, made['Kochen']!, undefined, [
        { studentId: julia, text: 'Julia kocht mutig.' },
      ]),
    ).toBeUndefined();
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/coachees/reports?view=school');
    const row = karin.getByTestId('cr.fb.row').filter({ hasText: 'Julia Widmer' });
    await expect(row.getByTestId('cr.fb.offerings')).toHaveText('4');
    await expect(row.getByTestId('cr.fb.written')).toHaveText('1 von 4 geschrieben');
    await expect(karin.getByTestId('cr.school.count')).toContainText('mit Rückmeldung');
    await expect(person(karin, 'Julia Widmer')).toHaveCount(0);
    // Opened directly: the names of the grades come with the page.
    await expect(karin.getByTestId(`cr.grade.${JULIA.grade!}`)).toHaveText(gradeLabel(JULIA.grade!));
    await karin.getByTestId(`cr.grade.${JULIA.grade!}`).click();
    await expect(karin.getByTestId('cr.school.empty')).toContainText('Keine Auswertung für diese Klassenstufen.');
    await expect(row).toHaveCount(1);
    await shot('UJ-17.S109', 'CoachReports', karin);
    await karin.getByTestId('cr.grade.all').click();
    await row.getByTestId('cr.fb.read').click();
    await expect(karin.getByText('Julia kocht mutig.').first()).toBeVisible();
    await shot('UJ-17.S109', 'CoachPlans', karin);

    // With completion sheets on the Mittelstufe again Mael has a row that counts modules, and is in no average and below no target.
    await withRpc(w.office, server, (admin) =>
      setEvaluations(admin, { Mittelstufe: LevelEvaluationMode.LEVEL_EVALUATION_MODE_COMPLETION_SHEET }),
    );
    await recordMael(w.office, server, hers.mael, hers.offerings);
    await karin.goto('/coachees/reports?view=school');
    const mael = person(karin, 'Mael Wyss');
    await expect(mael.getByTestId('cr.person.target')).toHaveText('–');
    await expect(mael.getByTestId('cr.person.enrolled')).toHaveText('–');
    await expect(mael.getByTestId('cr.person.beside')).toHaveText('4 von 5 Modulen');
    await expect(mael.getByTestId('cr.person.not')).toHaveText('1 Modul');
    await expect(mael.getByTestId('cr.person.stand')).toHaveText('Ohne Ziel');
    await expect(karin.getByTestId('rp.tile.target').getByTestId('rp.tile.text')).not.toContainText('Mael Wyss');
  });

  test('Klassenrat on the report of the Oberstufe: under Nicht gezählt with its status, live, and gone again @UJ-17.S108 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await reportWorld(server, mail, newPage, {
      before: (w) =>
        withRpc(w.office, server, async (admin) => {
          await setUpLevels(admin);
          await setEvaluations(admin, EVALUATIONS);
        }),
    });
    const karin = await newPage();
    await useSession(karin, 'karin');
    await excludeModule(karin, server, 'Klassenrat');
    const nora = await noraNow(newPage, server, mail);
    await nora.goto('/plan/report');
    await expect(tileOf(nora, 'enrolled').getByTestId('rp.tile.value')).toHaveText('19,5');
    await expect(nora.getByTestId('rp.uncounted')).toHaveCount(0);

    await karin.goto('/settings');
    const level = (name: string) =>
      karin.getByTestId('settings.excluded.level').filter({
        has: karin.getByTestId('settings.excluded.name').getByText(name, { exact: true }),
      });
    const ober = level('Oberstufe');
    await expect(ober.getByTestId('settings.excluded.state')).toHaveText('Nicht auf der Auswertung');
    await expect(level('Mittelstufe').getByTestId('settings.excluded.state')).toHaveText(
      'Rückmeldung, keine Auswertung',
    );
    await expect(level('Mittelstufe').getByTestId('settings.excluded.box')).toHaveCount(0);
    await ober.getByTestId('settings.excluded.box').check();
    await karin.getByTestId('settings.excluded.save').click();
    await expect(karin.getByTestId('settings.excluded.saved')).toContainText('Gespeichert');
    await expect(ober.getByTestId('settings.excluded.state')).toHaveText('Auf der Auswertung gezeigt, ohne WS');
    await shot('UJ-17.S108', 'SettingsSchool', karin);

    // Live in her report; the sums stay.
    await expect(nora.getByTestId('rp.uncounted.title')).toHaveText(['Klassenrat']);
    await expect(nora.getByTestId('rp.uncounted.chip')).toHaveText(['Zählt nicht']);
    await expect(nora.getByTestId('rp.uncounted.text')).toContainText('Abgeschlossen');
    await expect(tileOf(nora, 'enrolled').getByTestId('rp.tile.value')).toHaveText('19,5');
    await expect(tileOf(nora, 'modules').getByTestId('rp.tile.value')).toHaveText('12');
    await shot('UJ-17.S108', 'Reports', nora);
    await ober.getByTestId('settings.excluded.box').uncheck();
    await karin.getByTestId('settings.excluded.save').click();
    await expect(nora.getByTestId('rp.uncounted')).toHaveCount(0);
  });
});

import { firstValueFrom } from 'rxjs';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { FAILED_PRECONDITION, answerOf, saveSummary, schoolYearOf } from '../../fixtures/evaluation';
import { noticeWhat } from '../../fixtures/deputy';
import { type Lesson, modulesWorld } from '../../fixtures/modules-world';
import { PETRA, RUTH, RYSER, enter, fieldOf, openReport, reports } from '../../fixtures/year-report';

// UJ-02.S85 (slice 6B.4, features learning and epochs, boards YearReportTodo, YearReport, CoachPlans, TeacherModule and Notifications;
// REQ-CUST-ACAD-072, -052): an offering is described once for all children, the personal sentences per child are the year summary, and they are
// written only in the report.

const JULIA = 'Julia Widmer';
const EMMA = 'Emma Vogel';
const THEATER = 'Theater Mittelstufe';

const LESSONS: readonly Lesson[] = [
  {
    title: THEATER,
    subject: '',
    teacher: 'Ruth Ammann',
    epochs: [2, 4],
    students: [JULIA, EMMA],
    feedback: { [JULIA]: 'In Epoche {n} spielte sie mutig.', [EMMA]: 'In Epoche {n} half sie beim Bühnenbild.' },
  },
  {
    title: 'Kochen',
    subject: '',
    teacher: 'Ruth Ammann',
    epochs: [3],
    students: [JULIA],
    feedback: { [JULIA]: 'Sie kochte gerne für alle.' },
  },
];

test.describe('UJ-02 the offerings in the year report', () => {
  test('Ruth Ammann describes the theatre once, confirms and revises her drafts; Daniel Ryser changes one for Julia, and she is told @UJ-02.S85 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const karin = await newPage();
    const w = await modulesWorld(server, karin, mail, LESSONS, '2027-05-20T10:00:00+02:00');
    const julia = w.ids.get(JULIA)!;
    const ruth = await enter(page, server, mail, RUTH);
    await ruth.goto('/year-reports/open');
    await ruth.getByTestId('yo.group').filter({ hasText: THEATER }).click();
    // The description of the offering she chose, not of the one that stood there first.
    await expect(ruth.getByTestId('yo.general')).toContainText(THEATER);
    const general = ruth.getByTestId('yo.general.text');
    await general.fill('Wir haben zwei Stücke geprobt und vor der Schule gespielt.');
    await general.blur();
    await expect(ruth.getByTestId('yo.general.text.status')).toHaveText('Gespeichert um 10:00');
    const kid = (name: string) => ruth.locator(`[data-e2e="yo.child"][data-name="${name}"]`);
    await expect(kid(JULIA).getByTestId('yr.field.text')).toHaveValue(
      'In Epoche 2 spielte sie mutig. In Epoche 4 spielte sie mutig.',
    );
    await kid(JULIA).getByTestId('yr.field.confirm').click();
    await expect(kid(JULIA).getByTestId('yr.field.state')).toHaveCount(0);
    await kid(EMMA).getByTestId('yr.field.text').fill('Emma half beim Bühnenbild.');
    await kid(EMMA).getByTestId('yr.field.text').blur();
    await expect(ruth.getByTestId('yo.left')).toHaveText('Alles geschrieben');
    await shot('UJ-02.S85', 'YearReportTodo');

    const ryser = await enter(await newPage(), server, mail, RYSER);
    await openReport(ryser, julia, JULIA);
    await expect((await fieldOf(ryser, `${THEATER}: Einstiegssatz`)).getByTestId('yr.field.shown')).toHaveText(
      'Julia machte während zwei Epochen beim Angebot «Theater Mittelstufe» mit.',
    );
    const words = (await fieldOf(ryser, `${THEATER}: Persönliche Sätze`)).getByTestId('yr.field.text');
    await words.fill('In Epoche 2 spielte sie sehr mutig. In Epoche 4 spielte sie mutig.');
    await words.blur();
    const shorter = await fieldOf(ryser, `${THEATER}: Allgemeine Beschreibung`);
    await expect(shorter.getByTestId('yr.field.shown')).toHaveText(
      'Wir haben zwei Stücke geprobt und vor der Schule gespielt.',
    );
    await shorter.getByTestId('yr.field.edit').click();
    await shorter.getByTestId('yr.field.text').fill('Wir haben zwei Stücke geprobt.');
    await shorter.getByTestId('yr.field.done').click();
    await expect(shorter.getByTestId('yr.field.state')).toHaveText('Angepasst');
    await shot('UJ-02.S85', 'YearReport', ryser);

    // Emma's report has the whole description.
    const petra = await enter(await newPage(), server, mail, PETRA);
    await openReport(petra, w.ids.get(EMMA)!, EMMA);
    const hers = await fieldOf(petra, `${THEATER}: Allgemeine Beschreibung`);
    await expect(hers.getByTestId('yr.field.shown')).toHaveText(
      'Wir haben zwei Stücke geprobt und vor der Schule gespielt.',
    );

    // One text, wherever it is read; it is written only in the report.
    expect((await noticeWhat(ruth))[0]).toBe(
      'Daniel Ryser hat deine Jahreszusammenfassung für Julia Widmer (Theater Mittelstufe) geändert.',
    );
    await shot('UJ-02.S85', 'Notifications', ruth);
    await ruth.getByTestId('notifications.entry').first().getByRole('link').first().click();
    await ruth.getByTestId('notice.go').click();
    await ruth.getByTestId('fb.row').filter({ hasText: JULIA }).getByTestId('fb.summary').click();
    await expect(ruth.getByTestId('ys.read')).toHaveText(
      'In Epoche 2 spielte sie sehr mutig. In Epoche 4 spielte sie mutig.',
    );
    await shot('UJ-02.S85', 'TeacherModule', ruth);
    await ruth.getByTestId('ys.report').click();
    await expect(ruth.getByTestId('yr.report.title')).toHaveText(JULIA);
    const academicYearId = await withRpc(karin, server, schoolYearOf);
    expect(
      await saveSummary(ruth, server, {
        studentId: julia,
        moduleId: w.modules.get(THEATER)!,
        academicYearId,
        text: 'Anders.',
      }),
    ).toBe(`${FAILED_PRECONDITION}:in_year_report`);
    expect(
      await answerOf(petra, server, (rpc) =>
        firstValueFrom(
          rpc.transport.request(reports, reports.methods.saveGeneralDescription, {
            idempotencyKey: crypto.randomUUID(),
            moduleId: w.modules.get(THEATER)!,
            academicYearId,
            rowVersion: 1n,
            text: 'Anders.',
          }),
        ),
      ),
    ).toBe('7:offering');
  });
});

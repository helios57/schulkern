import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { saveSummary, schoolYearOf } from '../../fixtures/evaluation';
import { type Lesson, modulesWorld } from '../../fixtures/modules-world';
import { seed } from '../../fixtures/seed';
import { RYSER, enter, fieldOf, openReport } from '../../fixtures/year-report';

// UJ-02.E18 (slice 6B.4, features learning and epochs, boards YearReport and YearReportTodo; REQ-CUST-ACAD-072): a text over its length is not saved,
// and a draft that is too long is shown whole and never cut.

const SIMON = seed.roster.staff.find((s) => s.name === 'Simon Hunziker')!.email;
const JULIA = 'Julia Widmer';
const FIVE: readonly Lesson[] = ['Brüche', 'Prozente', 'Geometrie', 'Algebra', 'Statistik'].map((title, i) => ({
  title,
  subject: 'Mathematik',
  teacher: 'Simon Hunziker',
  epochs: [2 + (i % 3)],
  students: [JULIA],
}));

test('UJ-02 a text of 1501 characters is not saved, and a draft of 4100 stands there whole until somebody shortens it @UJ-02.E18', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  const w = await modulesWorld(server, karin, mail, FIVE, '2027-06-07T14:02:00+02:00');
  const julia = w.ids.get(JULIA)!;
  const academicYearId = await withRpc(karin, server, schoolYearOf);
  // Five year summaries within their 1000 characters, 4100 together with the spaces between them.
  const lengths = [1000, 1000, 1000, 1000, 96];
  for (const [i, l] of FIVE.entries())
    expect(
      await saveSummary(karin, server, {
        studentId: julia,
        moduleId: w.modules.get(l.title)!,
        academicYearId,
        text: 'a'.repeat(lengths[i]!),
      }),
    ).toBeUndefined();

  await enter(page, server, mail, RYSER);
  await openReport(page, julia, JULIA);
  const last = await fieldOf(page, 'Persönlicher Schlusssatz');
  const box = last.getByTestId('yr.field.text');
  await box.fill('b'.repeat(1501));
  await box.blur();
  await expect(last.getByTestId('yr.field.text.error')).toHaveText('Höchstens 1500 Zeichen.');
  await expect(last.getByTestId('yr.field.text.count')).toHaveText('1501 von 1500 Zeichen');
  await expect(last.getByTestId('yr.field.text.status')).toHaveText('Nicht gespeichert');
  await shot('UJ-02.E18', 'YearReport');
  await box.fill('b'.repeat(1500));
  await box.blur();
  await expect(last.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 14:02');

  const simon = await enter(await newPage(), server, mail, SIMON);
  await simon.goto('/year-reports/open');
  const child = simon.getByTestId('yo.child');
  await expect(child.getByTestId('yr.field.tooLong')).toContainText('Zu lang: 4100 von 4000 Zeichen.');
  await expect(child.getByTestId('yr.field.confirm')).toBeDisabled();
  const maths = child.getByTestId('yr.field.text');
  expect((await maths.inputValue()).length).toBe(4100);
  await shot('UJ-02.E18', 'YearReportTodo', simon);
  await maths.fill('a'.repeat(4000));
  await maths.blur();
  await expect(child.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 14:02');
  await expect(child.getByTestId('yr.field.tooLong')).toHaveCount(0);
});

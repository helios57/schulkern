import { expect, test } from '../../fixtures';
import { type Lesson, addModuleBlock, modulesWorld } from '../../fixtures/modules-world';
import { PETRA, RYSER, enter, middleTemplate, setTimeline } from '../../fixtures/year-report';

// UJ-02.S89 (slice 6B.7, features learning and epochs, boards YearReportTodo, YearReport, Notifications; REQ-CUST-ACAD-073): the coach sees for each
// coachee what is missing and from whom, and reminds once a day.

const LESSONS: readonly Lesson[] = [
  { title: 'Deutsch: Erzählen', subject: 'Deutsch', teacher: 'Petra Lang', epochs: [2], students: ['Julia Widmer'] },
];

test('UJ-02 the coach sees what is missing from whom, reminds once and writes her own parts @UJ-02.S89 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await modulesWorld(server, await newPage(), mail, LESSONS, '2027-06-02T09:00:00+02:00', {
    template: async (admin) => {
      const id = await middleTemplate(admin);
      await addModuleBlock(admin, id, 'Deutsch', 'Deutsch');
      await setTimeline(admin, id);
      return id;
    },
  });
  const petra = await enter(await newPage(), server, mail, PETRA);
  await enter(page, server, mail, RYSER);
  await page.goto('/year-reports/open');
  const julia = page.locator('[data-e2e="yo.mine"][data-name="Julia Widmer"]');
  await expect(julia.getByTestId('yo.mine.missing')).toHaveText(
    /^Es fehlen: Deutsch \(Petra Lang\), \d+ Teile von dir$/,
  );
  await expect(julia.getByTestId('yo.mine.progress')).toHaveText(/^\d+ von \d+ Teilen$/);
  await expect(julia.getByTestId('yo.mine.overdue')).toHaveText('Überfällig');
  await julia.locator('summary').click();
  const part = (name: string) => julia.locator(`[data-part="${name}"]`);
  await expect(part('Deutsch').getByTestId('yo.mine.who')).toHaveText('Petra Lang · fällig 31.05.2027');
  await expect(part('Planen').getByTestId('yo.mine.who')).toHaveText('du · bis 14.06.2027');
  await part('Deutsch').getByTestId('yo.mine.remind').click();
  await expect(part('Deutsch').getByTestId('yo.mine.reminded')).toHaveText('Heute erinnert');
  await shot('UJ-02.S89', 'YearReportTodo');

  await petra.goto('/notifications');
  const entry = petra.getByTestId('notifications.entry').first();
  await expect(entry).toContainText('Daniel Ryser wartet auf dein Feld in einem Jahresbericht, bis 31.05.2027.');
  await expect(entry).not.toContainText('Julia');
  await shot('UJ-02.S89', 'Notifications', petra);

  await part('Planen').getByTestId('yo.mine.write').click();
  const field = page.locator('[data-e2e="yr.field"][data-name="Planen"]');
  await expect(field).toBeFocused();
  await expect(field).toBeInViewport();
  await shot('UJ-02.S89', 'YearReport');
});

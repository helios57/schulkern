import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { type Lesson, addModuleBlock, modulesWorld } from '../../fixtures/modules-world';
import {
  RUTH,
  RYSER,
  enter,
  middleTemplate,
  openReport,
  saveField,
  setReader,
  setTimeline,
} from '../../fixtures/year-report';

// UJ-02.E86 (slice 6B.8, features learning and epochs, board YearReport; REQ-CUST-ACAD-075): a report with gaps, a draft nobody confirmed and no second reading is
// finished only with a reason, and never after a change the coach has not seen.

const LEVIN = 'Levin Kaufmann';
const LESSONS: readonly Lesson[] = [
  {
    title: 'Deutsch: Erzählen',
    subject: 'Deutsch',
    teacher: 'Petra Lang',
    epochs: [2],
    students: [LEVIN],
    feedback: { [LEVIN]: 'Levin erzählte gern.' },
  },
];

test('UJ-02 gaps, a draft and a missing second reading ask for a reason, and a change since the preview for a new look @UJ-02.E86', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  const w = await modulesWorld(server, karin, mail, LESSONS, '2027-06-25T14:05:00+02:00', {
    template: async (admin) => {
      const id = await middleTemplate(admin);
      await addModuleBlock(admin, id, 'Deutsch', 'Deutsch');
      await setTimeline(admin, id);
      await setReader(admin, id, 'Daniel Ryser', 'Petra Lang');
      return id;
    },
  });
  const levin = w.ids.get(LEVIN)!;
  await enter(page, server, mail, RYSER);
  await openReport(page, levin, LEVIN);
  const file = page.waitForEvent('download');
  await page.getByTestId('yr.finish.preview').click();
  await file;
  const ruth = await enter(await newPage(), server, mail, RUTH);
  await withRpc(ruth, server, (rpc) =>
    saveField(rpc, levin, 'Persönlicher Schlusssatz', { $case: 'text', text: 'Weiter so.' }),
  );
  await page.getByTestId('yr.finish.open').click();
  await expect(page.getByTestId('yr.finish.stale')).toContainText(
    'Ruth Ammann hat «Persönlicher Schlusssatz» um 14:05 geändert.',
  );
  const again = page.waitForEvent('download');
  await page.getByTestId('yr.finish.again').click();
  await again;

  await page.getByTestId('yr.finish.open').click();
  const gaps = page.getByTestId('yr.finish.gaps');
  await expect(gaps).toContainText('Leer: Planen (Daniel Ryser)');
  await expect(gaps).toContainText('Entwurf, nicht bestätigt: Deutsch (Petra Lang)');
  await expect(page.getByTestId('yr.finish.notRead')).toHaveText('Nicht gegengelesen');
  await page.getByTestId('yr.finish.go').click();
  await expect(page.getByTestId('yr.finish.reason.error')).toHaveText('Bitte kurz begründen.');
  await shot('UJ-02.E86', 'YearReport');
  await page.getByTestId('yr.finish.reason').fill('Levin zieht morgen um.');
  await page.getByTestId('yr.finish.go').click();
  await expect(page.getByTestId('yr.finish')).toHaveCount(0);
  await expect(page.getByText('Levin erzählte gern.')).toBeVisible();
  await expect(page.getByText('Planen')).toHaveCount(0);

  await page.goto('/year-reports');
  const row = page.locator(`[data-e2e="yr.row"][data-student="${levin}"]`);
  await expect(row.getByTestId('yr.row.exception')).toHaveText('Mit Ausnahme');
});

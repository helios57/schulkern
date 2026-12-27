import type { Locator, Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import type { Server } from '../../fixtures/harness';
import type { Mail } from '../../fixtures/mail';
import { type Lesson, type ModulesWorld, modulesWorld } from '../../fixtures/modules-world';
import {
  MIRIAM,
  RUTH,
  WRITING_DAY,
  addSuggestions,
  createTemplate,
  enter,
  fieldOf,
  onDay,
  openReport,
  saveField,
} from '../../fixtures/year-report';
import { YearReportStart } from '../../../frontend/src/gen/schulkern/learning/v1/year_report_template';

// UJ-02.S18, S125, E94 (slices 6B.5, 9B.51, features learning and epochs, boards YearReportTodo and YearReport; REQ-CUST-ACAD-076): one running text of the coach,
// with the suggestions of the school and the feedback of the offerings beside it; she ticks what she put into her words.

const BEN = 'Ben Aeschlimann';
const LESSONS: readonly Lesson[] = [
  {
    title: 'Waldmorgen',
    subject: '',
    teacher: 'Ruth Ammann',
    epochs: [2],
    students: [BEN],
    feedback: { [BEN]: 'Er baute mit den andern eine Hütte.' },
  },
  {
    title: 'Singkreis',
    subject: '',
    teacher: 'Ruth Ammann',
    epochs: [3],
    students: [BEN],
    feedback: { [BEN]: 'Er sang gerne mit.' },
  },
];

const world = (server: Server, office: Page, mail: Mail, day: string): Promise<ModulesWorld> =>
  modulesWorld(server, office, mail, LESSONS, day, {
    template: async (admin) => {
      const id = await createTemplate(
        admin,
        'Kindergarten',
        'Spielhausen',
        YearReportStart.YEAR_REPORT_START_RUNNING_TEXT,
      );
      await addSuggestions(admin, id, [
        ['Projektwoche Wasser', 'Spielhausen', 'Im Juni verbrachte {Vorname} eine Woche am und im Wasser.'],
        ['Zirkuswoche', 'Lernwil', '{Vorname} stand in der Manege.'],
        ['Unser Garten', '', '{Vorname} säte und goss in unserem Garten.'],
      ]);
      return id;
    },
  });

/** Opens a panel beside the text; on a phone it lies over it behind a button. */
async function beside(field: Locator, what: 'texts' | 'feedback'): Promise<void> {
  const button = field.getByTestId(`yr.beside.${what}`);
  if ((await button.isVisible()) && (await button.getAttribute('aria-expanded')) === 'false') await button.click();
}

const one = (field: Locator, title: string) => field.locator(`[data-e2e="yr.feedback.one"][data-name="${title}"]`);

test.describe('UJ-02 the year report as one running text', () => {
  test('Miriam Hofer puts a suggestion into Ben’s text, writes in her own words and ticks the feedback she used @UJ-02.S18 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, await newPage(), mail, '2027-05-20T10:00:00+02:00');
    const ben = w.ids.get(BEN)!;
    const ruth = await enter(await newPage(), server, mail, RUTH);
    await ruth.goto('/year-reports/open');
    await ruth.getByTestId('yo.group').filter({ hasText: 'Waldmorgen' }).click();
    await expect(ruth.getByTestId('yo.general')).toContainText('Waldmorgen');
    await ruth.getByTestId('yo.general.text').fill('Wir waren jeden Dienstag im Wald.');
    await ruth.getByTestId('yo.general.text').blur();
    await expect(ruth.getByTestId('yo.general.text.status')).toHaveText('Gespeichert um 10:00');
    await ruth.getByTestId('yo.child').getByTestId('yr.field.confirm').click();
    await expect(ruth.getByTestId('yo.left')).toHaveText('Alles geschrieben');
    await shot('UJ-02.S18', 'YearReportTodo', ruth);

    await onDay(server, WRITING_DAY);
    await enter(page, server, mail, MIRIAM);
    await openReport(page, ben, BEN);
    const field = await fieldOf(page, 'Fliesstext');
    await expect(page.getByTestId('yr.field')).toHaveCount(1);
    const box = field.getByTestId('yr.field.text');
    await expect(box).toHaveValue('');
    await box.fill('Ben ist gewachsen. Er freut sich auf die Schule.');
    // The cursor stands between the two sentences: what she puts in comes there.
    await box.evaluate((b: HTMLTextAreaElement) => b.setSelectionRange(18, 18));
    await beside(field, 'texts');
    await expect(field.getByTestId('yr.text.title')).toHaveText(['Projektwoche Wasser', 'Unser Garten']);
    await shot('UJ-02.S18', 'YearReport');
    await field.getByTestId('yr.text.insert').first().click();
    await expect(box).toBeFocused();
    await expect(box).toHaveValue(
      'Ben ist gewachsen. Im Juni verbrachte Ben eine Woche am und im Wasser. Er freut sich auf die Schule.',
    );
    await box.fill(
      'Ben ist gewachsen. Im Juni verbrachte Ben eine tolle Woche am und im Wasser. Im Waldmorgen baute er eine Hütte, im Singkreis sang er mit.',
    );
    await box.blur();
    await expect(field.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 14:02');

    await beside(field, 'feedback');
    await expect(field.getByTestId('yr.feedback.count')).toHaveText('0 von 2 eingebaut');
    const wood = one(field, 'Waldmorgen');
    await expect(wood.getByTestId('yr.feedback.by')).toHaveText('Ruth Ammann');
    await expect(wood.getByTestId('yr.feedback.words')).toContainText('Wir waren jeden Dienstag im Wald.');
    await expect(wood.getByTestId('yr.feedback.words')).toContainText('Er baute mit den andern eine Hütte.');
    await wood.getByTestId('yr.feedback.workedIn').click();
    await expect(field.getByTestId('yr.feedback.count')).toHaveText('1 von 2 eingebaut');
    await expect(wood.getByTestId('yr.feedback.workedIn')).toHaveAttribute('aria-pressed', 'true');
    await expect(one(field, 'Singkreis').getByTestId('yr.feedback.workedIn')).toHaveAttribute('aria-pressed', 'false');
    await shot('UJ-02.S18', 'YearReport');
    await expect(box).not.toHaveValue(/jeden Dienstag/);
  });

  test('Miriam Hofer puts a feedback into the text at the cursor, which marks it, and takes her words back without losing it @UJ-02.S125 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, await newPage(), mail, WRITING_DAY);
    await enter(page, server, mail, MIRIAM);
    await openReport(page, w.ids.get(BEN)!, BEN);
    const field = await fieldOf(page, 'Fliesstext');
    const box = field.getByTestId('yr.field.text');
    await box.fill('Ben ist gewachsen. Er freut sich auf die Schule.');
    await box.evaluate((b: HTMLTextAreaElement) => b.setSelectionRange(18, 18));
    await beside(field, 'feedback');
    const wood = one(field, 'Waldmorgen');
    await wood.getByTestId('yr.feedback.insert').click();
    const put =
      'Ben ist gewachsen. Ben machte in der 2. Epoche beim Angebot «Waldmorgen» mit.\nEr baute mit den andern eine Hütte. Er freut sich auf die Schule.';
    await expect(box).toHaveValue(put);
    await expect(box).toBeFocused();
    await beside(field, 'feedback');
    await expect(wood.getByTestId('yr.feedback.workedIn')).toHaveAttribute('aria-pressed', 'true');
    await expect(field.getByTestId('yr.feedback.count')).toHaveText('1 von 2 eingebaut');
    await shot('UJ-02.S125', 'YearReport');
    // Taken back in the text, it still stands beside it and goes in again.
    await box.focus();
    await page.keyboard.press('ControlOrMeta+z');
    await expect(box).toHaveValue('Ben ist gewachsen. Er freut sich auf die Schule.');
    await beside(field, 'feedback');
    await expect(wood.getByTestId('yr.feedback.words')).toContainText('Er baute mit den andern eine Hütte.');
    await wood.getByTestId('yr.feedback.insert').click();
    await expect(box).toHaveValue(put);
    await expect(field.getByTestId('yr.feedback.count')).toHaveText('1 von 2 eingebaut');
  });

  test('Ruth Ammann changes her feedback after the tick: it stays and says so; what is neither used nor set aside needs a reason @UJ-02.E94', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, await newPage(), mail, WRITING_DAY);
    const ben = w.ids.get(BEN)!;
    await enter(page, server, mail, MIRIAM);
    await openReport(page, ben, BEN);
    const field = await fieldOf(page, 'Fliesstext');
    await field.getByTestId('yr.field.text').fill('Ben war im Wald und sang.');
    await field.getByTestId('yr.field.text').blur();
    await expect(field.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 14:02');
    const wood = one(field, 'Waldmorgen');
    await wood.getByTestId('yr.feedback.workedIn').click();
    await expect(field.getByTestId('yr.feedback.count')).toHaveText('1 von 2 eingebaut');

    await onDay(server, '2027-06-07T14:10:00+02:00');
    const ruth = await enter(await newPage(), server, mail, RUTH);
    await withRpc(ruth, server, (rpc) =>
      saveField(rpc, ben, 'Waldmorgen', { $case: 'text', text: 'Er kletterte auf jeden Baum.' }, 3),
    );
    await expect(wood.getByTestId('yr.feedback.changed')).toHaveText('seither geändert');
    await expect(wood.getByTestId('yr.feedback.words')).toContainText('Er kletterte auf jeden Baum.');
    await expect(wood.getByTestId('yr.feedback.workedIn')).toHaveAttribute('aria-pressed', 'true');
    await expect(field.getByTestId('yr.field.text')).toHaveValue('Ben war im Wald und sang.');
    await one(field, 'Singkreis').getByTestId('yr.feedback.notUsed').click();
    await expect(field.getByTestId('yr.feedback.count')).toHaveText('1 von 2 eingebaut, 1 nicht verwendet');
    await shot('UJ-02.E94', 'YearReport');

    // She has read the new text, and then takes the tick back.
    await wood.getByTestId('yr.feedback.workedIn').click();
    await expect(wood.getByTestId('yr.feedback.changed')).toHaveCount(0);
    await wood.getByTestId('yr.feedback.workedIn').click();
    await expect(field.getByTestId('yr.feedback.count')).toHaveText('0 von 2 eingebaut, 1 nicht verwendet');
    await page.getByTestId('yr.finish.open').click();
    await expect(page.getByTestId('yr.finish.gaps')).toHaveText('Noch nicht eingebaut: Waldmorgen (Ruth Ammann)');
    await page.getByTestId('yr.finish.go').click();
    await expect(page.getByTestId('yr.finish.reason.error')).toHaveText('Bitte kurz begründen.');
    await page.getByTestId('yr.finish.reason').fill('Besprochen am Elterngespräch.');
    await page.getByTestId('yr.finish.go').click();
    await expect(page.getByTestId('yr.finished')).toContainText('Version 1');
  });
});

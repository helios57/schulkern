import { firstValueFrom } from 'rxjs';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { answerOf } from '../../fixtures/evaluation';
import { childId } from '../../fixtures/half-days';
import {
  KARIN,
  MIRIAM,
  TEMPLATE_DAY,
  WRITING_DAY,
  enter,
  fieldOf,
  onDay,
  openReport,
  schoolWithLevels,
  templates,
} from '../../fixtures/year-report';

// UJ-02.S96 (slice 6B.5, feature learning, boards YearReportTemplate and YearReport; REQ-CUST-ACAD-076): the school writes text suggestions for a
// running text, each for a site or for all of them; a coach reads those for her child.

test('UJ-02 Karin Tobler adds three suggestions to the running text; Miriam Hofer reads the ones for her child’s site, and a correction reaches only the list @UJ-02.S96 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await onDay(server, TEMPLATE_DAY);
  await enter(page, server, mail, KARIN);
  await withRpc(page, server, schoolWithLevels);
  await page.goto('/year-reports/templates');
  await page.getByTestId('yr.templates.new').click();
  const form = page.getByTestId('yr.new');
  await form.getByTestId('yr.new.level').selectOption({ label: 'Kindergarten' });
  await form.getByRole('radio', { name: 'Fliesstext' }).click();
  await form.getByTestId('yr.new.create').click();
  await expect(page.getByTestId('yr.template.title')).toHaveText('Kindergarten · Alle Standorte');
  await page.getByTestId('yr.block').filter({ hasText: 'Fliesstext' }).click();
  await expect(page.getByTestId('yr.panel.length')).toHaveValue('6000');

  const add = async (title: string, site: string, text: string) => {
    await page.getByTestId('yr.suggestion.add').click();
    await page.getByTestId('yr.suggestion.title').fill(title);
    await page.getByTestId('yr.suggestion.site').selectOption({ label: site });
    await page.getByTestId('yr.suggestion.text').fill(text);
    await page.getByTestId('yr.suggestion.save').click();
  };
  await add('Projektwoche Wasser', 'Spielhausen', 'Im Juni verbrachte {Vornahme} eine Woche am und im Wasser.');
  await expect(page.getByTestId('yr.suggestions.error')).toHaveText('{Vornahme} gibt es nicht. Meinst du {Vorname}?');
  await page.getByTestId('yr.suggestion.text').fill('Im Juni verbrachte {Vorname} eine Woche am und im Wasser.');
  await shot('UJ-02.S96', 'YearReportTemplate');
  await page.getByTestId('yr.suggestion.save').click();
  const names = page.getByTestId('yr.suggestion.name');
  await expect(names).toHaveText(['Projektwoche Wasser']);
  await add('Zirkuswoche', 'Lernwil', '{Vorname} stand im Mai mit der Zirkusgruppe in der Manege.');
  await expect(names).toHaveCount(2);
  await add('Unser Garten', 'Alle Standorte', '{Vorname} säte und goss in unserem Garten.');
  await expect(names).toHaveCount(3);
  const garden = page.getByTestId('yr.suggestion').filter({ hasText: 'Unser Garten' });
  await garden.getByTestId('yr.suggestion.up').click();
  await expect(names).toHaveText(['Projektwoche Wasser', 'Unser Garten', 'Zirkuswoche']);
  await garden.getByTestId('yr.suggestion.up').click();
  await expect(names).toHaveText(['Unser Garten', 'Projektwoche Wasser', 'Zirkuswoche']);
  await expect(page.getByTestId('yr.suggestion.for')).toHaveText(['Alle Standorte', 'Spielhausen', 'Lernwil']);
  await expect(page.getByTestId('yr.suggestion.example').nth(1)).toHaveText(
    'Im Juni verbrachte Mia eine Woche am und im Wasser.',
  );
  await shot('UJ-02.S96', 'YearReportTemplate');

  await onDay(server, WRITING_DAY);
  const karin = await enter(await newPage(), server, mail, KARIN);
  const ben = await withRpc(karin, server, (rpc) => childId(rpc, 'Ben Aeschlimann'));
  const miriam = await enter(await newPage(), server, mail, MIRIAM);
  await openReport(miriam, ben, 'Ben Aeschlimann');
  const field = await fieldOf(miriam, 'Fliesstext');
  const texts = field.getByTestId('yr.beside.texts');
  if (await texts.isVisible()) await texts.click();
  await expect(field.getByTestId('yr.text.title')).toHaveText(['Unser Garten', 'Projektwoche Wasser']);
  await shot('UJ-02.S96', 'YearReport', miriam);
  await field.getByTestId('yr.text.insert').nth(1).click();
  const box = field.getByTestId('yr.field.text');
  await expect(box).toHaveValue('Im Juni verbrachte Ben eine Woche am und im Wasser.');
  await box.blur();
  await expect(field.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 14:02');

  // A correction reaches the list beside her text, live, and not the text.
  await karin.goto('/year-reports/templates');
  await karin.getByTestId('yr.templates.open').click();
  await karin.getByTestId('yr.block').click();
  await karin
    .getByTestId('yr.suggestion')
    .filter({ hasText: 'Projektwoche Wasser' })
    .getByTestId('yr.suggestion.open')
    .click();
  await karin.getByTestId('yr.suggestion.text').fill('Im Juni war {Vorname} eine Woche am See.');
  await karin.getByTestId('yr.suggestion.save').click();
  await expect(field.getByTestId('yr.text.words').nth(1)).toHaveText('Im Juni war Ben eine Woche am See.');
  await expect(box).toHaveValue('Im Juni verbrachte Ben eine Woche am und im Wasser.');

  expect(
    await answerOf(miriam, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(templates, templates.methods.saveYearReportTextSuggestion, {
          idempotencyKey: crypto.randomUUID(),
          templateId: '',
          suggestionId: '',
          rowVersion: 0n,
          title: 'x',
          siteId: '',
          text: 'x',
        }),
      ),
    ),
  ).toMatch(/^7:/);
});

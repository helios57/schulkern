import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { FINISH_DAY, KARIN, RYSER, enter, onDay, openReport, reportWorld, writeAll } from '../../fixtures/year-report';

// UJ-02.E16 (slice 6B.4, feature learning alone, boards YearReportTemplate and YearReport; REQ-CUST-ACAD-072): without the modules their blocks
// rest, and everything else of the report works.

test('UJ-02 with the modules switched off their blocks rest in the template and are in no report; the report is written and finished @UJ-02.E16', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await onDay(server, FINISH_DAY);
  const karin = await enter(await newPage(), server, mail, KARIN);
  const w = await reportWorld(server, karin);
  await karin.goto(`/year-reports/templates/${w.template}`);
  const block = karin.getByTestId('yr.block').filter({ hasText: 'Rückmeldungen aller Angebote' });
  await expect(block.getByTestId('yr.block.rests')).toHaveText('Ruht');
  await block.click();
  await expect(karin.getByTestId('yr.modules.rests')).toHaveText(
    'Ruht, solange «Module» ausgeschaltet ist. Die Einstellungen bleiben.',
  );
  await expect(karin.getByTestId('yr.modules.one')).toHaveValue('{Vorname} machte {Dauer} beim Angebot {Module} mit.');
  await shot('UJ-02.E16', 'YearReportTemplate', karin);
  await karin.getByTestId('yr.block.add').first().click();
  await expect(karin.getByTestId('yr.block.new.kind').locator('option')).toHaveText([
    'Satz aus einer Liste',
    'Standardtext',
    'Freies Textfeld',
    'Fliesstext',
  ]);

  await enter(page, server, mail, RYSER);
  await openReport(page, w.julia, 'Julia Widmer');
  await expect(page.getByTestId('yr.chapter.title').filter({ hasText: 'Angebote' })).toHaveCount(0);
  await withRpc(page, server, (rpc) => writeAll(rpc, w.julia));
  await page.getByTestId('yr.finish.open').click();
  await expect(page.getByTestId('yr.finish.complete')).toHaveText('Alle Felder sind geschrieben.');
  await shot('UJ-02.E16', 'YearReport');
  await page.getByTestId('yr.finish.go').click();
  await expect(page.getByTestId('yr.finished')).toContainText('Version 1');
});

import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { FAILED_PRECONDITION, PERMISSION_DENIED, answerOf } from '../../fixtures/evaluation';
import { bytesOf, downloadOf, pdfPageLines } from '../../fixtures/exports';
import {
  ANDREA,
  KARIN,
  PETRA,
  createTemplate,
  enter,
  finishReport,
  getReport,
  onDay,
  reportWorld,
  reports,
} from '../../fixtures/year-report';

// UJ-02.S95, E97 (slice 6B.3, feature learning, boards Dashboard, YearReports and YearReportPdf; REQ-CUST-ACAD-075): the office prints every finished
// report of a site and a template in one go, on 2027-06-28.

/** The smallest PNG: the school's logo of that day. */
const LOGO = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
  'base64',
);

/** Gives the school a logo, or takes it away. */
async function setLogo(rpc: Parameters<typeof getReport>[0], logo?: Buffer): Promise<void> {
  const settings = SettingsServiceDefinition;
  const { state } = await firstValueFrom(rpc.transport.request(settings, settings.methods.getTheme, {}));
  await firstValueFrom(
    rpc.transport.request(settings, settings.methods.setTheme, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: state!.version,
      theme: state!.theme,
      logoPng: new Uint8Array(logo ?? []),
      removeLogo: logo === undefined,
    }),
  );
}

const PRINT_DAY = '2027-06-28T14:00:00+02:00';

test.describe('UJ-02 printing the year reports', () => {
  test('Andrea Brunner prints the three finished reports of Lernwil in one PDF while she goes on working @UJ-02.S95 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, PRINT_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    await withRpc(karin, server, async (rpc) => {
      for (const id of [w.julia, w.levin, w.emma]) await finishReport(rpc, id);
      // Another site has a template too: its reports are not in this print.
      await createTemplate(rpc, 'Mittelstufe', 'Spielhausen');
    });
    await enter(page, server, mail, ANDREA);
    await page.goto('/overview');
    await shot('UJ-02.S95', 'Dashboard');
    await page.getByTestId('people.dashboard.yearReports').click();
    await page.getByTestId('yr.filter.site').selectOption({ label: 'Lernwil' });
    await page.getByTestId('yr.filter.template').selectOption({ label: 'Mittelstufe · Lernwil' });
    await expect(page.getByTestId('yr.print.count')).toHaveText(
      '3 fertige Berichte. Noch nicht fertig: Marco Bieri, Laura Dubach und 4 weitere.',
    );
    await shot('UJ-02.S95', 'YearReports');
    await page.getByTestId('yr.print.all').click();
    // The job runner may be faster than the look at the page.
    await expect(page.getByTestId('yr.print.making').or(page.getByTestId('yr.print.ready'))).toContainText(
      '2026/27 · Lernwil · Mittelstufe',
    );
    // She leaves the page; the job makes the PDF meanwhile.
    await page.getByTestId('yr.list.back').click();
    await server.quiesce();
    await page.getByTestId('people.dashboard.yearReports').click();
    await expect(page.getByTestId('yr.print.ready')).toContainText('Bereit: 3 Berichte. Das PDF wird morgen gelöscht.');
    await shot('UJ-02.S95', 'YearReports');
    const file = await downloadOf(page, () => page.getByTestId('yr.print.open').click());
    expect(file.suggestedFilename()).toBe('jahresberichte-2026-27-lernwil-mittelstufe.pdf');
    const pages = pdfPageLines(await bytesOf(file));
    const fronts = pages.flatMap((lines, i) => {
      const title = lines.find((l) => l.startsWith('Jahresbericht ') && lines.some((x) => x.startsWith('Seite 1 von')));
      return title ? [{ title, i }] : [];
    });
    expect(fronts.map((f) => f.title)).toEqual([
      'Jahresbericht Levin Kaufmann',
      'Jahresbericht Emma Vogel',
      'Jahresbericht Julia Widmer',
    ]);
    expect(fronts.every((f) => f.i % 2 === 0)).toBe(true);

    // A finished report is open to her, a draft is not.
    await page.getByTestId('yr.row').filter({ hasText: 'Julia Widmer' }).getByTestId('yr.row.open').click();
    await expect(page.getByTestId('yr.finished')).toContainText('Version 1 · 28.06.2027');
    const marco = await withRpc(karin, server, async (rpc) => {
      const list = await firstValueFrom(
        rpc.transport.request(reports, reports.methods.listYearReports, { academicYearId: '', view: 0 }),
      );
      return list.reports.find((r) => r.name === 'Marco Bieri')!.studentId;
    });
    expect(await answerOf(page, server, (rpc) => getReport(rpc, marco))).toBe(`${PERMISSION_DENIED}:year_report`);
  });

  test('Two clicks make one print, and after a day it is gone and made anew; nobody outside the office prints @UJ-02.E97', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, PRINT_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    const year = await withRpc(karin, server, async (rpc) => {
      await finishReport(rpc, w.julia);
      return (await getReport(rpc, w.julia)).academicYearId;
    });
    const ask = (rpc: Parameters<typeof getReport>[0]) =>
      firstValueFrom(
        rpc.transport.request(reports, reports.methods.requestYearReportPrint, {
          idempotencyKey: crypto.randomUUID(),
          academicYearId: year,
          siteId: '',
          classId: '',
          templateId: '',
        }),
      );
    await enter(page, server, mail, ANDREA);
    await page.goto('/year-reports');
    await page.getByTestId('yr.print.all').dblclick();
    // It is ready while she looks at the page, whether the job was faster than the look or not.
    await expect(page.getByTestId('yr.print.making').or(page.getByTestId('yr.print.ready'))).toBeVisible();
    await server.quiesce();
    await expect(page.getByTestId('yr.print.ready')).toContainText('Bereit: 1 Bericht.');

    await onDay(server, '2027-06-29T14:30:00+02:00');
    await enter(page, server, mail, ANDREA);
    await page.goto('/year-reports');
    await expect(page.getByTestId('yr.print.all')).toBeVisible();
    await expect(page.getByTestId('yr.print.ready')).toHaveCount(0);
    await shot('UJ-02.E97', 'YearReports');
    await page.getByTestId('yr.print.all').click();
    // The request has arrived before the due jobs run; else the job would come after them.
    await expect(page.getByTestId('yr.print.making').or(page.getByTestId('yr.print.ready'))).toBeVisible();
    await server.quiesce();
    await expect(page.getByTestId('yr.print.ready')).toContainText('Bereit: 1 Bericht.');

    // The correction of Julia's report withdraws the version in the pile: the open page says so, and nobody gets the file any more.
    const read = async (rpc: Parameters<typeof getReport>[0]) => {
      const list = await firstValueFrom(
        rpc.transport.request(reports, reports.methods.listYearReports, { academicYearId: '', view: 0 }),
      );
      const printId = list.print!.printId;
      await firstValueFrom(
        rpc.transport.request(reports, reports.methods.getYearReportPrintFile, { printId, offset: 0 }),
      );
    };
    expect(await answerOf(page, server, read)).toBeUndefined();
    // Her session of the day before is over.
    await enter(karin, server, mail, KARIN);
    await withRpc(karin, server, async (rpc) => {
      const who = { studentId: w.julia, academicYearId: year };
      const { correctYearReport, setYearReportWithdrawal } = reports.methods;
      await firstValueFrom(
        rpc.transport.request(reports, correctYearReport, { idempotencyKey: crypto.randomUUID(), ...who }),
      );
      const choice = { idempotencyKey: crypto.randomUUID(), ...who, withdrawsEarlier: true };
      await firstValueFrom(rpc.transport.request(reports, setYearReportWithdrawal, choice));
      await finishReport(rpc, w.julia);
    });
    await expect(page.getByTestId('yr.print.outdated')).toContainText(
      'Dieses PDF ist nicht mehr aktuell, weil ein Bericht darin zurückgezogen wurde.',
    );
    await expect(page.getByTestId('yr.print.open')).toHaveCount(0);
    expect(await answerOf(page, server, read)).toBe(`${FAILED_PRECONDITION}:outdated`);
    await shot('UJ-02.E97', 'YearReports');
    await page.getByTestId('yr.print.renew').click();
    await expect(page.getByTestId('yr.print.outdated')).toHaveCount(0);
    await server.quiesce();
    await expect(page.getByTestId('yr.print.ready')).toContainText('Bereit: 1 Bericht.');
    const renewed = await bytesOf(await downloadOf(page, () => page.getByTestId('yr.print.open').click()));
    expect(pdfPageLines(renewed).flat()).toContain('Jahresbericht Julia Widmer');

    const petra = await enter(await newPage(), server, mail, PETRA);
    expect(await answerOf(petra, server, ask)).toMatch(new RegExp(`^${PERMISSION_DENIED}:`));
    await petra.goto('/year-reports');
    await expect(petra.getByTestId('yr.row').first()).toBeVisible();
    await expect(petra.getByTestId('yr.print')).toHaveCount(0);
  });

  test('A print that cannot be made says so after the last try, and is made again with one click', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, PRINT_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    // Julia's report was finished with the logo the school had then; its file is lost.
    await withRpc(karin, server, async (rpc) => {
      await setLogo(rpc, LOGO);
      await finishReport(rpc, w.julia);
      await setLogo(rpc);
    });
    server.loseFiles();
    await enter(page, server, mail, ANDREA);
    await page.goto('/year-reports');
    await page.getByTestId('yr.print.all').click();
    await expect(page.getByTestId('yr.print.making')).toBeVisible();
    for (const pause of ['1m', '5m', '15m', '1h']) {
      await server.quiesce();
      await server.clock.advance(pause);
    }
    await server.quiesce();
    await expect(page.getByTestId('yr.print.failed')).toContainText('Das PDF konnte nicht erstellt werden.');
    await shot('UJ-02.E97', 'YearReports');
    await page.getByTestId('yr.print.again').click();
    await expect(page.getByTestId('yr.print.making')).toContainText('2026/27');
  });
});

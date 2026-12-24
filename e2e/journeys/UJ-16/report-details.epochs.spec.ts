import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { NORA } from '../../fixtures/coach';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { useSession } from '../../fixtures/login';
import { reportWorld } from '../../fixtures/reports';
import { newestAudit } from '../../fixtures/weekplans';

// UJ-16.S88, S91 (slice 2G.7, wishes #471 and #472, feature epochs, boards CoachReports, ReportPdf, ReportYearPdf and StatisticsPdf;
// REQ-CUST-ACAD-019): the details of a child open at her row, and whether her target is printed.

const row = (page: Page, name: string) =>
  page.getByTestId('cr.row').filter({ has: page.getByTestId('cr.row.name').getByText(name) });
const TARGET = /22–24/;

/** The lines of the PDF behind a button of the page. */
const pdfOf = async (page: Page, button: string) =>
  pdfLines(await bytesOf(await downloadOf(page, () => page.getByTestId(button).click())));

test.describe('UJ-16 the details of a coachee', () => {
  test('the details open directly below the row of the child and close back at it @UJ-16.S88 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await reportWorld(server, mail, newPage);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/coachees/reports');
    const rows = lukas.getByTestId('cr.row');
    await expect(rows).toHaveCount(10);
    const names = (await lukas.getByTestId('cr.row.name').allInnerTexts()).map((n) => n.trim());
    for (const at of [5, 9]) {
      const mine = row(lukas, names[at]!);
      await mine.scrollIntoViewIfNeeded();
      await mine.getByTestId('cr.row.name').click();
      await expect(lukas.getByTestId('cr.detail.name')).toHaveText(names[at]!);
      await expect(lukas.getByTestId('cr.detail.name')).toBeInViewport();
      await expect(mine.getByTestId('cr.row.name')).toHaveAttribute('aria-expanded', 'true');
      // The details are the very next row, and all others stay where they are.
      expect(await mine.evaluate((r) => !!r.nextElementSibling?.querySelector('[data-e2e="cr.below"]'))).toBe(true);
      await expect(rows).toHaveCount(10);
      await shot('UJ-16.S88', 'CoachReports', lukas);
      await lukas.getByTestId('cr.back').click();
      await expect(lukas.getByTestId('cr.below')).toHaveCount(0);
      await expect(mine.getByTestId('cr.row.name')).toBeFocused();
      await expect(mine).toBeInViewport();
    }
  });

  test('without the tick Nora’s target is on none of the PDFs, stays on the screen, and the tick is remembered @UJ-16.S91 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await reportWorld(server, mail, newPage);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const tick = lukas.getByTestId('cr.print.target');
    const open = async () => {
      await lukas.goto('/coachees/reports');
      await row(lukas, NORA.name).getByTestId('cr.row.name').click();
      await expect(lukas.getByTestId('cr.detail.name')).toHaveText(NORA.name);
    };
    await open();
    await expect(tick).toBeChecked();
    // Her line of the overview: name, class, target.
    const targetIn = (lines: readonly string[]) => lines[lines.indexOf(NORA.name) + 2];
    expect(targetIn(await pdfOf(lukas, 'cr.pdf.group'))).toBe('22–24');
    await tick.uncheck();
    await expect(tick).toBeEnabled();
    await expect(tick).not.toBeChecked();
    await expect(lukas.getByTestId('cr.print.failed')).toHaveCount(0);
    await shot('UJ-16.S91', 'CoachReports', lukas);

    await open();
    await expect(tick).not.toBeChecked();
    // On the screen the team reads the target of every child.
    await expect(row(lukas, NORA.name).getByTestId('cr.row.target')).toHaveText('22–24 WS');
    const group = await pdfOf(lukas, 'cr.pdf.group');
    expect(group).toContain(NORA.name);
    // Hers is gone, those of the other children stand.
    expect(targetIn(group)).toBe('–');
    expect(group).toContain('16–18');
    await lukas.goto(`/reports/${w.studentIds.nora}`);
    await expect(lukas.getByTestId('rp.tile.target')).toBeVisible();
    const epoch = await pdfOf(lukas, 'rp.pdf');
    expect(epoch).toContain(NORA.name);
    expect(epoch.some((l) => TARGET.test(l) || l === 'Ziel')).toBe(false);
    await lukas.getByTestId('rp.view.year').click();
    await expect(lukas.getByTestId('ry.epochs')).toBeVisible();
    const year = await pdfOf(lukas, 'rp.pdf');
    expect(year).toContain('Jahresauswertung 2026/27');
    expect(year.some((l) => TARGET.test(l) || l === 'Ziel')).toBe(false);
    const karin = await newPage();
    await useSession(karin, 'karin');
    expect(await newestAudit(karin)).toContain('«Ziel» auf den gedruckten Auswertungen: nein (bisher ja)');
  });
});

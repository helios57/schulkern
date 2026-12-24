import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { NORA } from '../../fixtures/coach';
import { signedIn } from '../../fixtures/evaluation';
import { pdfLines, pdfPageLines } from '../../fixtures/exports';
import { useSession } from '../../fixtures/login';
import { noraNow, reportPdf, reportWorld } from '../../fixtures/reports';
import { seed } from '../../fixtures/seed';

// UJ-02.S118 (slice 2G.7, wishes #472, #473 and #476, feature epochs, boards Reports, CoachReports, ReportPdf and ReportYearPdf;
// REQ-CUST-ACAD-019): the evaluation as a mother sees it, without the target, and the year with its epochs below each other.

/** What no guardian reads, and no line for learning goals that a module does not have. */
const HIDDEN = /^\s*(Ziel|Lernziele)\b|22–24|eigene Vorgabe/m;

/** Opens the school year of the report on the page. */
async function year(page: Page): Promise<void> {
  await page.getByTestId('rp.view.year').click();
  await expect(page.getByTestId('rp.period')).toHaveText('Schuljahr 2026/27');
}

test('Mirjam never reads Ziel, on no page and in no PDF; Nora and her coach do; the epochs are open, one below the other, the subjects in their colours @UJ-02.S118 @phone', async ({
  server,
  mail,
  newPage,
  shot,
}) => {
  const w = await reportWorld(server, mail, newPage);
  const mirjam = await signedIn(newPage, server, mail, seed.people.mirjam.email);
  await mirjam.goto('/plan/report');
  await mirjam.getByTestId('rp.child').filter({ hasText: 'Nora' }).click();
  await expect(mirjam.getByTestId('rp.tile.enrolled').getByTestId('rp.tile.value')).toHaveText('20,5');
  const noTarget = async () => {
    await expect(mirjam.getByTestId('rp.tile.target')).toHaveCount(0);
    expect(await mirjam.locator('main').innerText()).not.toMatch(HIDDEN);
  };
  await noTarget();
  await shot('UJ-02.S118', 'Reports', mirjam);
  const epoch = pdfLines(await reportPdf(mirjam)).join('\n');
  expect(epoch).toContain('20,5');
  expect(epoch).not.toMatch(HIDDEN);
  await year(mirjam);
  await noTarget();
  // Every epoch that has started is open, one below the other.
  await expect(mirjam.getByTestId('ry.list.2').getByTestId('ry.row')).toHaveCount(14);
  const lists = mirjam.locator('.sk-rp-fold');
  const tops = await lists.evaluateAll((l) => l.map((e) => e.getBoundingClientRect().top));
  expect(tops.length).toBeGreaterThan(1);
  expect(tops.every((t, i) => i === 0 || t > tops[i - 1]!)).toBe(true);
  await expect(mirjam.getByTestId('ry.subjects').locator('[data-subject]').first()).toBeAttached();
  await shot('UJ-02.S118', 'Reports', mirjam);
  const file = await reportPdf(mirjam);
  const lines = pdfLines(file).join('\n');
  expect(lines).toContain('Jahresauswertung 2026/27');
  expect(lines).not.toMatch(HIDDEN);
  // The table of Epoch 2 begins and ends on one page.
  const [first, last] = ['Holzwerkstatt II', 'Solar-Wetterstation'].map((title) =>
    pdfPageLines(file).findIndex((p) => p.some((l) => l.includes(title))),
  );
  expect(first).toBeGreaterThanOrEqual(0);
  expect(last).toBe(first);

  const nora = await noraNow(newPage, server, mail);
  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  for (const [who, at] of [
    [nora, '/plan/report'],
    [lukas, `/reports/${w.studentIds.nora}`],
  ] as const) {
    await who.goto(at);
    await expect(who.getByTestId('rp.tile.target')).toContainText('22–24');
    await year(who);
    await expect(who.getByTestId('ry.list.2').getByTestId('ry.row')).toHaveCount(14);
    await expect(who.getByTestId('ry.epochs')).not.toContainText('Ziel');
  }
  await lukas.goto('/coachees/reports');
  await lukas.getByTestId('cr.row').filter({ hasText: NORA.name }).getByTestId('cr.row.name').click();
  await expect(lukas.getByTestId('cr.detail.name')).toHaveText(NORA.name);
  await shot('UJ-02.S118', 'CoachReports', lukas);
});

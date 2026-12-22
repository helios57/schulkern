import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { NORA } from '../../fixtures/coach';
import { idOf, offerAll } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { EVALUATIONS, saveFeedback, setEvaluations } from '../../fixtures/evaluation';
import { bytesOf, downloadOf, pdfLines, pdfPages } from '../../fixtures/exports';
import { setUpLevels } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { reportPdf, reportWorld } from '../../fixtures/reports';
import { enrolFor } from '../../fixtures/week';

// UJ-16.S17, S18, S77 (slice 2G.4, feature epochs, boards CoachReports, StatisticsPdf and CoachPlans; REQ-CUST-ACAD-019, REQ-TECH-SYS-009):
// the overview of the group and all reports as A4 PDFs, and the coachees whose level has feedback apart from the figures.

/** The PDF behind a button of the page. */
const pdfOf = async (page: Page, button: string) =>
  bytesOf(await downloadOf(page, () => page.getByTestId(button).click()));

const count = (lines: readonly string[], line: string) => lines.filter((l) => l === line).length;

test.describe('UJ-16 the PDFs of a coach', () => {
  test('Gruppenübersicht als PDF: one A4 page with his ten coachees and the figures of the list @UJ-16.S17 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await reportWorld(server, mail, newPage);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/coachees/reports');
    await expect(lukas.getByTestId('cr.row')).toHaveCount(10);
    await shot('UJ-16.S17', 'CoachReports', lukas);
    const file = await pdfOf(lukas, 'cr.pdf.group');
    expect(file.toString('latin1')).toContain('/MediaBox [0 0 595.28 841.89]');
    expect(pdfPages(file)).toBe(1);
    const lines = pdfLines(file);
    for (const line of ['Gruppenübersicht Epoche 2', 'Lukas Meier', '10 Coachees', '20,5', '19', 'unter dem Ziel']) {
      expect(lines).toContain(line);
    }
    for (const name of await lukas.getByTestId('cr.row.name').allInnerTexts()) expect(lines).toContain(name.trim());
  });

  test('Alle Berichte als PDF: ten reports, each on its own page and equal to the student’s own @UJ-16.S18', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await reportWorld(server, mail, newPage);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/coachees/reports');
    await expect(lukas.getByTestId('cr.row')).toHaveCount(10);
    const all = await pdfOf(lukas, 'cr.pdf.all');
    const lines = pdfLines(all);
    expect(count(lines, 'Epochenauswertung Epoche 2')).toBe(10);
    expect(pdfPages(all)).toBeGreaterThanOrEqual(10);
    await shot('UJ-16.S18', 'CoachReports', lukas);
    await lukas.goto(`/reports/${w.studentIds.nora}`);
    await expect(lukas.getByTestId('rp.title')).toBeVisible();
    const own = pdfLines(await reportPdf(lukas));
    const at = lines.indexOf(NORA.name) - own.indexOf(NORA.name);
    expect(lines.slice(at, at + own.length)).toEqual(own);
  });

  test('Leo and Mael have feedback: 3 von 4 and 5 von 5 written, apart from the tiles; both PDFs, and the link to the feedback @UJ-16.S77', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const titles = ['Kochen', 'Tanzen', 'Wald', 'Malen', 'Werken'];
    let [leo, mael] = ['', ''];
    let made: Record<string, string> = {};
    const w = await reportWorld(server, mail, newPage, {
      before: (world) =>
        withRpc(world.office, server, async (admin) => {
          await setUpLevels(admin);
          await setEvaluations(admin, EVALUATIONS);
          [leo, mael] = [await idOf(admin, 'Leo Keller'), await idOf(admin, 'Mael Wyss')];
          made = await offerAll(
            admin,
            titles.map((title, i) => ({ title, teacher: 'Lukas Meier', weekday: i + 1, window: 1, tenths: 10 })),
          );
          for (const title of titles) {
            await enrolFor(admin, mael, made[title]!);
            if (title !== 'Werken') await enrolFor(admin, leo, made[title]!);
          }
        }),
    });
    for (const title of titles) {
      const entries = [{ studentId: mael, text: 'Mael ist mit Freude dabei.' }];
      if (title !== 'Werken' && title !== 'Malen') entries.push({ studentId: leo, text: 'Leo fragt viel.' });
      expect(await saveFeedback(w.office, server, made[title]!, undefined, entries)).toBeUndefined();
    }
    await server.quiesce();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/coachees/reports');
    await expect(lukas.getByTestId('cr.row')).toHaveCount(8);
    const tile = lukas.getByTestId('rp.tile.enrolled');
    await expect(tile.getByTestId('rp.tile.value')).toHaveText('8');
    await expect(tile.getByTestId('rp.tile.text')).toHaveText('8 mit Wochenstunden · dazu 2 mit Rückmeldung');
    const row = (name: string) =>
      lukas.getByTestId('cr.fb.row').filter({ has: lukas.getByTestId('cr.fb.name').getByText(name) });
    await expect(lukas.getByTestId('cr.fb.row')).toHaveCount(2);
    await expect(row('Leo Keller').getByTestId('cr.fb.offerings')).toHaveText('4');
    await expect(row('Leo Keller').getByTestId('cr.fb.written')).toHaveText('3 von 4 geschrieben');
    await expect(row('Mael Wyss').getByTestId('cr.fb.written')).toHaveText('5 von 5 geschrieben');
    expect(await lukas.getByTestId('cr.feedback').innerText()).not.toMatch(/\d WS|Unter dem Ziel|Abgeschlossen/);
    await shot('UJ-16.S77', 'CoachReports', lukas);

    const group = pdfLines(await pdfOf(lukas, 'cr.pdf.group'));
    for (const line of ['Mit Rückmeldung (keine Abschlüsse, kein Ziel)', 'Leo Keller', '3 von 4', NORA.name]) {
      expect(group).toContain(line);
    }
    const all = pdfLines(await pdfOf(lukas, 'cr.pdf.all'));
    expect(count(all, 'Epochenauswertung Epoche 2')).toBe(8);
    expect(all).not.toContain('Leo Keller');

    await row('Leo Keller').getByTestId('cr.fb.read').click();
    await expect(lukas).toHaveURL(new RegExp(`student=${leo}`));
    await expect(lukas.getByText('Leo fragt viel.').first()).toBeVisible();
    await shot('UJ-16.S77', 'CoachPlans', lukas);
  });
});

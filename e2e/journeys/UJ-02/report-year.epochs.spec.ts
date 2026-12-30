import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { DONE, UPGRADED, entry, record } from '../../fixtures/completions';
import { RYSER, onTheDay, signedIn } from '../../fixtures/evaluation';
import { pdfLines, pdfPages } from '../../fixtures/exports';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { enrolAll } from '../../fixtures/planner';
import { noraNow, reportPdf, reportWorld, tileOf } from '../../fixtures/reports';
import { epochOf, moduleId, moveWindow, offer } from '../../fixtures/warnings';
import { enrolFor } from '../../fixtures/week';

// UJ-02.S12, E15 (slice 2G.2, feature epochs, boards Reports and ReportYearPdf; REQ-CUST-ACAD-019): the school year with its five epochs, the
// sums that equal those of the epochs, every module with its hours in the column of its status, and the PDF with the same figures; and the
// epochs that have not started.

/** Nora holds one module of 2 WS in each of the epochs, entered by the school admin on the day of the clock; returns the offerings. */
async function oneModuleIn(server: Server, office: Page, nora: string, epochs: readonly number[]): Promise<string[]> {
  return withRpc(office, server, async (admin) => {
    const theater = await moduleId(admin, 'Theater');
    const made: string[] = [];
    for (const n of epochs) {
      // The windows of the later epochs open early, so that the school admin enrols her today.
      const epochId = n > 3 ? await moveWindow(admin, n, '2026-12-14', '2026-12-30') : (await epochOf(admin, n)).id;
      const id = await offer(admin, theater, 'Daniel Ryser', { epochId, weekday: 4, firstWindow: 4, lastWindow: 5 });
      await enrolFor(admin, nora, id);
      made.push(id);
    }
    return made;
  });
}

/** The cells of a module in the open list of an epoch, by column. */
async function columns(page: Page, title: string): Promise<string[]> {
  const row = page
    .getByTestId('ry.row')
    .filter({ has: page.getByTestId('ry.row.title').getByText(title, { exact: true }) });
  return Promise.all(['done', 'upgrade', 'attended', 'not'].map((c) => row.getByTestId(`ry.row.${c}`).innerText()));
}

/** Where the total stands at a width: the lines of its label, how far right of it the percentage begins on the same line, and whether the long text is below. */
async function totalAt(page: Page, width: number) {
  await page.setViewportSize({ width, height: 800 });
  return page.getByTestId('ry.whole').evaluate((box) => {
    const at = (id: string) => box.querySelector(`[data-e2e="ry.whole.${id}"]`)!.getBoundingClientRect();
    const [label, percent, share] = [at('label'), at('percent'), at('share')];
    const words = document.createRange();
    words.selectNodeContents(box.querySelector('[data-e2e="ry.whole.label"]')!);
    return {
      lines: new Set([...words.getClientRects()].map((r) => Math.round(r.top))).size,
      beside: percent.top < label.bottom && percent.bottom > label.top && percent.left >= label.right,
      gap: Math.round(percent.left - label.right),
      below: share.top >= label.bottom,
      inside: Math.max(label.right, percent.right, share.right) <= box.getBoundingClientRect().right,
    };
  });
}

test.describe('UJ-02 the year report', () => {
  test('25 of 26,5 WS, the sums of the epochs, the four columns, and the PDF @UJ-02.S12 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await reportWorld(server, mail, newPage, {
      before: (world) => enrolAll(world.nora, server, [world.world.offerings['lernzeit']!]),
    });
    const office = await newPage();
    await useSession(office, 'karin');
    const later = await oneModuleIn(server, office, w.studentIds.nora, [3, 4, 5]);
    // In the summer their teacher records what is still open.
    await onTheDay(server, '2027-07-05T09:00:00+02:00');
    const ryser = await signedIn(newPage, server, mail, RYSER);
    for (const [i, id] of later.entries()) {
      await record(ryser, server, id, [entry(w.studentIds.nora, i === 0 ? UPGRADED : DONE)]);
    }
    const nora = await noraNow(newPage, server, mail);
    await nora.goto('/plan/report');
    await nora.getByTestId('rp.view.year').click();
    await expect(nora.getByTestId('rp.period')).toHaveText('Schuljahr 2026/27');
    await expect(nora.getByTestId('rp.state')).toHaveText('Schuljahr abgeschlossen');
    // 20.5 + 3 × 2 WS enrolled, 19 + 3 × 2 WS completed; 25 / 26.5 is 94 %. Epoch 1 without a module counts
    // with 0: 25 / 5 = 5 WS on average.
    await expect(tileOf(nora, 'enrolled').getByTestId('rp.tile.value')).toHaveText('26,5');
    await expect(tileOf(nora, 'completed').getByTestId('rp.tile.value')).toHaveText('25');
    await expect(tileOf(nora, 'modules').getByTestId('rp.tile.value')).toHaveText('16');
    await expect(tileOf(nora, 'modules').getByTestId('rp.tile.unit')).toHaveText('von 17');
    await expect(tileOf(nora, 'average').getByTestId('rp.tile.value')).toHaveText('5');
    await expect(nora.getByTestId('ry.epoch.2').getByTestId('ry.epoch.value')).toHaveText('19 von 20,5 WS');
    await expect(nora.getByTestId('ry.epoch.2').getByTestId('ry.epoch.sub')).toHaveText('13 von 14 Modulen');
    await expect(nora.getByTestId('ry.epoch.4').getByTestId('ry.epoch.value')).toHaveText('2 von 2 WS');

    // Every epoch that has started is open: each module once, its hours in the column of its status.
    const second = nora.getByTestId('ry.list.2');
    await expect(second.getByTestId('ry.row')).toHaveCount(14);
    await expect(second).toContainText('Lernzeit');
    expect(await columns(nora, 'Deutsch: Rechtschreibung')).toEqual(['', '', '', '1,5']);
    expect(await columns(nora, 'Holzwerkstatt II')).toEqual(['2', '', '', '']);
    await expect(second.getByTestId('ry.sum.done')).toHaveText('19');
    await expect(second.getByTestId('ry.sum.not')).toHaveText('1,5');
    await expect(second.getByTestId('ry.list.percent')).toHaveText('93 %');
    await expect(second.getByTestId('ry.list.share')).toHaveText('der WS abgeschlossen (19 von 20,5 WS)');
    await expect(nora.getByTestId('ry.whole.percent')).toHaveText('94 %');
    await expect(nora.getByTestId('ry.whole.share')).toHaveText('der WS abgeschlossen (25 von 26,5 WS)');
    await shot('UJ-02.S12', 'Reports', nora);

    const file = await reportPdf(nora);
    const lines = pdfLines(file);
    // The epochs stand below each other, each one whole on its page; the explanation of the school takes its room above them.
    expect(pdfPages(file)).toBe(3);
    for (const line of [
      'Jahresauswertung 2026/27',
      '26,5 WS',
      '25 WS',
      '93 % der WS abgeschlossen (19 von 20,5 WS)',
      '94 % der WS abgeschlossen (25 von 26,5 WS)',
      'Erklärungen zur Modulabschluss-Übersicht',
      'Seite 1 von 3',
    ]) {
      expect(lines).toContain(line);
    }

    // The label of the total stays on one line with its percentage; on a small phone only the long text goes below (#592).
    for (const [locale, saved] of [
      ['de-CH', ''],
      ['fr-CH', 'Enregistré'],
      ['it-CH', 'Salvato'],
      ['en', 'Saved'],
    ] as const) {
      if (saved) {
        await nora.goto('/account/appearance');
        await nora.getByTestId(`account.appearance.lang.${locale}`).click();
        await expect(nora.getByTestId('account.appearance.status')).toContainText(saved);
        await nora.goto('/plan/report');
        await nora.getByTestId('rp.view.year').click();
      }
      await expect(nora.locator('html')).toHaveAttribute('lang', locale);
      await expect(nora.getByTestId('ry.whole.percent')).toContainText('94');
      const one = { lines: 1, beside: true, gap: 10, inside: true };
      expect(await totalAt(nora, 320), `${locale} at 320 px`).toEqual({ ...one, below: true });
      expect(await totalAt(nora, 1280), `${locale} at 1280 px`).toEqual({ ...one, below: false });
    }
  });

  test('Epoch 3 is planned and Epoch 5 not open yet: no PDF, no error, the way to the plan @UJ-02.E15', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await reportWorld(server, mail, newPage);
    const office = await newPage();
    await useSession(office, 'karin');
    await oneModuleIn(server, office, w.studentIds.nora, [3]);
    await server.quiesce();
    const nora = await noraNow(newPage, server, mail);
    await nora.goto('/plan/report');
    await nora.getByTestId('rp.epoch.3').click();
    await expect(nora.getByTestId('rp.state')).toHaveText('Geplant');
    await expect(nora.getByTestId('rp.planned')).toContainText('Epoche 3 beginnt am 04.01.2027.');
    await expect(nora.getByTestId('rp.row.title')).toHaveText(['Theater']);
    await expect(nora.getByTestId('rp.row.status')).toHaveText(['Geplant']);
    await expect(tileOf(nora, 'enrolled').getByTestId('rp.tile.value')).toHaveText('2');
    await expect(tileOf(nora, 'completed').getByTestId('rp.tile.value')).toHaveText('–');
    await expect(nora.getByTestId('rp.pdf')).toHaveCount(0);
    await shot('UJ-02.E15', 'Reports', nora);

    await nora.getByTestId('rp.epoch.5').click();
    await expect(nora.getByTestId('rp.state')).toHaveText('Noch nicht geöffnet');
    await expect(nora.getByTestId('rp.empty')).toContainText('Für diese Epoche gibt es noch keine Einschreibungen.');
    await expect(nora.getByTestId('rp.empty.from')).toContainText('Das Einschreiben beginnt am');
    await expect(nora.getByTestId('rp.pdf')).toHaveCount(0);
    await expect(nora.getByTestId('rp.failed')).toHaveCount(0);
    await shot('UJ-02.E15', 'Reports', nora);
    await nora.getByTestId('rp.empty.plan').click();
    await expect(nora).toHaveURL(/\/plan\?epoch=/);
  });
});

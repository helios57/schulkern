import type { Page } from '@playwright/test';
import { EnrolmentStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { option, showDay } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { linkSeries, seriesWorld } from '../../fixtures/series';
import { noticeList } from '../../fixtures/unlock';
import { planOf, setDay, setYearPlanning } from '../../fixtures/year-planning';

// UJ-15.S41: Nora (UP-03) enrols in the Schulgarten series from Epoch 3 on and removes Epoch 4 again (slice 2D.22, feature
// epochs, boards Browse, OfferingInfo and Planner; REQ-CUST-ACAD-046, ADR-27): one action, each epoch under its own rules.

/** The card of an offering in the search list, by its exact title. */
const card = (page: Page, title: string) =>
  page
    .getByTestId('browse.card')
    .filter({ has: page.getByTestId('browse.card.title').getByText(title, { exact: true }) });

test.describe('UJ-15 Nora enrols in a series', () => {
  test('on 2026-08-20 Nora enrols in Schulgarten from Epoch 3: Epochs 3, 4 and 5 are CONFIRMED and Epoch 2 is not; she removes Epoch 4 with Rückgängig, Epochs 3 and 5 stay; nobody is told @UJ-15.S41 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await setDay(server, '2026-08-20');
    const office = await newPage();
    await useSession(office, 'karin');
    const world = await withRpc(office, server, async (admin) => {
      await setYearPlanning(admin, '2026-08-17');
      const made = await seriesWorld(admin);
      await linkSeries(admin, made.garten[2]!, [made.garten[3]!, made.garten[4]!, made.garten[5]!]);
      return made;
    });
    await noraAccepts(office, page, server, mail);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const lukasBefore = await noticeList(lukas);
    const noraBefore = await noticeList(page);
    const sent = (await mail.recipients()).length;

    // Epoch 2 from the search list: the page reads the series and offers one epoch or all from a chosen one.
    await page.goto('/plan/search');
    await page.getByTestId('plan.epoch').nth(1).click();
    await expect(page.getByTestId('plan.epoch').nth(1)).toHaveAttribute('aria-pressed', 'true');
    await expect(card(page, 'Schulgarten').getByTestId('browse.card.series')).toHaveText('Reihe: Epoche 2 – 5');
    await shot('UJ-15.S41', 'Browse');
    await card(page, 'Schulgarten').getByTestId('browse.card.info').click();
    await expect(page.getByTestId('info.series')).toHaveText('Reihe: Epoche 2 – 5');
    await expect(page.getByTestId('info.act')).toHaveText('Einschreiben');
    await expect(page.getByTestId('info.series.act')).toHaveText('Für alle Epochen einschreiben');
    const from = page.getByTestId('info.series.from');
    await expect(from.locator('option')).toHaveText(['ab Epoche 2', 'ab Epoche 3', 'ab Epoche 4', 'ab Epoche 5']);
    await shot('UJ-15.S41', 'OfferingInfo');

    await from.selectOption('3');
    await page.getByTestId('info.series.act').click();
    await expect(page.getByTestId('info.series.done')).toHaveText('In 3 Epochen eingeschrieben: Epoche 3, 4, 5.');
    const held = async (n: number) => (await planOf(page, server, world.epochs[n]!)).enrolments;
    for (const n of [3, 4, 5]) {
      expect((await held(n)).map((e) => [e.offeringId, e.status, e.warnings])).toEqual([
        [world.garten[n], EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED, []],
      ]);
    }
    expect(await held(2)).toEqual([]);

    // Epoch 4 in her planner: the removal works as any removal, with Rückgängig.
    await page.goto('/plan');
    await page.getByTestId('plan.epoch').nth(3).click();
    await expect(page.getByTestId('plan.epoch').nth(3)).toHaveAttribute('aria-pressed', 'true');
    await showDay(page, 4);
    const garten = option(page, 4, 4, 'Schulgarten');
    await expect(garten.getByTestId('plan.option.series')).toHaveText('Reihe: Epoche 2 – 5');
    await expect(garten).toHaveAttribute('aria-checked', 'true');
    await shot('UJ-15.S41', 'Planner');
    // Lukas, her coach, has the Epoch 4 list of his coachees open in his own context; it follows the removal without a reload.
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.epoch').selectOption({ index: 3 });
    const noraRow = lukas
      .getByTestId('coach.row')
      .filter({ has: lukas.getByTestId('coach.row.name').getByText('Norah Keller', { exact: true }) });
    await expect(noraRow.getByTestId('coach.row.ws')).toHaveText('1 WS · Ziel 16–18');
    await garten.click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Schulgarten entfernt');
    await expect(noraRow.getByTestId('coach.row.ws')).toHaveCount(0);
    expect(await held(4)).toEqual([]);
    expect((await held(3)).length).toBe(1);
    expect((await held(5)).length).toBe(1);
    await page.getByTestId('plan.undo.act').click();
    await expect(garten).toHaveAttribute('aria-checked', 'true');
    expect((await held(4)).length).toBe(1);
    await garten.click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Schulgarten entfernt');
    await expect(garten).toHaveAttribute('aria-checked', 'false');
    expect(await held(4)).toEqual([]);
    expect((await held(3)).map((e) => e.offeringId)).toEqual([world.garten[3]]);
    expect((await held(5)).map((e) => e.offeringId)).toEqual([world.garten[5]]);

    // Nobody is told.
    expect(await noticeList(lukas)).toEqual(lukasBefore);
    await server.quiesce();
    expect(await noticeList(page)).toEqual(noraBefore);
    expect((await mail.recipients()).length).toBe(sent);
  });
});

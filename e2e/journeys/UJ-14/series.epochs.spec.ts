import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { signIn, simonEmail, useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import type { RawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { linkSeries, seriesAudit, seriesOf, seriesWorld } from '../../fixtures/series';
import { noticeList } from '../../fixtures/unlock';
import { outcome, setDay, setYearPlanning } from '../../fixtures/year-planning';

// UJ-14.S28, E26: a teacher links the offerings of a module in several epochs of the school year as a series (*Reihe*, slice
// 2D.22, feature epochs, boards OfferingEdit and Browse; REQ-CUST-ACAD-046, ADR-27): one offering per epoch, saved and shown
// live, nobody notified. The day is 2026-08-20: Nora (UP-03) has her account from the first day of the school year.

const catalog = CatalogServiceDefinition;
const PETRA = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;

/** The card of an offering in the search list, by its exact title. */
const card = (page: Page, title: string) =>
  page
    .getByTestId('browse.card')
    .filter({ has: page.getByTestId('browse.card.title').getByText(title, { exact: true }) });

test.describe('UJ-14 a series of offerings over several epochs', () => {
  test('on 2026-08-20 Simon Hunziker links Schulgarten of Epochs 3, 4 and 5 to Epoch 2: all four read Reihe: Epoche 2 – 5, one audit row, Nora’s open search shows the line live, nobody is told @UJ-14.S28 @phone', async ({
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
      return seriesWorld(admin);
    });
    await noraAccepts(office, page, server, mail);
    const simon = await newPage();
    await signIn(simon, server, mail, simonEmail());
    const noraNotices = await noticeList(page);
    const simonNotices = await noticeList(simon);
    const sent = (await mail.recipients()).length;

    // Nora has the search list of Epoch 3 open: no series yet.
    await page.goto('/plan/search');
    await page.getByTestId('plan.epoch').nth(2).click();
    await expect(page.getByTestId('plan.epoch').nth(2)).toHaveAttribute('aria-pressed', 'true');
    await expect(card(page, 'Schulgarten')).toHaveCount(1);
    await expect(card(page, 'Schulgarten').getByTestId('browse.card.series')).toHaveCount(0);

    // Simon opens the Epoch 2 offering in the form: the choice lists one offering per other epoch, nothing else.
    await simon.goto(`/modules/${world.module}/offer?offering=${world.garten[2]}`);
    await simon.getByTestId('offeringEdit.reopen').click();
    await expect(simon.getByTestId('offeringEdit.series')).toBeVisible();
    await expect(simon.getByTestId('offeringEdit.series.line')).toHaveCount(0);
    await simon.getByTestId('offeringEdit.series.open').click();
    // *Nur für alle Epochen* is off (slice 2D.23).
    await expect(simon.getByTestId('offeringEdit.series.whole')).not.toBeChecked();
    const choices = simon.getByTestId('offeringEdit.series.choice');
    await expect(choices).toHaveCount(3);
    await expect(simon.getByTestId('offeringEdit.series.choices')).toContainText('Epoche 3');
    await expect(simon.getByTestId('offeringEdit.series.choices')).toContainText('Epoche 5');
    await expect(simon.getByTestId('offeringEdit.series.choices')).not.toContainText('G2');
    for (let i = 0; i < 3; i++) await choices.nth(i).check();
    await shot('UJ-14.S28', 'OfferingEdit', simon);
    await simon.getByTestId('offeringEdit.series.save').click();
    await expect(simon.getByTestId('offeringEdit.series.status')).toHaveText(
      'Die Reihe ist gespeichert: Epoche 2 – 5.',
    );
    await expect(simon.getByTestId('offeringEdit.series.line')).toHaveText('Reihe: Epoche 2 – 5');

    // All four offerings read the series, which is not *Nur für alle Epochen*.
    await withRpc(office, server, async (admin) => {
      for (const n of [2, 3, 4, 5]) expect(await seriesOf(admin, world.garten[n]!)).toBe('2–5');
      expect(await seriesOf(admin, world.second)).toBe('');
    });
    expect(await seriesAudit(office, server)).toEqual([' → 2–5']);

    // Nora's open list shows the line without a reload.
    await expect(card(page, 'Schulgarten').getByTestId('browse.card.series')).toHaveText('Reihe: Epoche 2 – 5');
    await shot('UJ-14.S28', 'Browse', page);

    // Nobody is told.
    await server.quiesce();
    expect(await noticeList(page)).toEqual(noraNotices);
    expect(await noticeList(simon)).toEqual(simonNotices);
    expect((await mail.recipients()).length).toBe(sent);
  });

  test('Simon Hunziker cannot link another module or a second offering of one epoch; Petra Lang and Nora are refused; the series stays Epochs 2–5 and nobody is told @UJ-14.E26', async ({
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
    const simon = await newPage();
    await signIn(simon, server, mail, simonEmail());
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    const noraNotices = await noticeList(page);
    const sent = (await mail.recipients()).length;

    // The form offers neither the other module nor the second offering of Epoch 4.
    await simon.goto(`/modules/${world.module}/offer?offering=${world.garten[2]}`);
    await simon.getByTestId('offeringEdit.reopen').click();
    await expect(simon.getByTestId('offeringEdit.series.line')).toHaveText('Reihe: Epoche 2 – 5');
    await simon.getByTestId('offeringEdit.series.open').click();
    await expect(simon.getByTestId('offeringEdit.series.choice')).toHaveCount(3);
    await expect(simon.getByTestId('offeringEdit.series.choices')).not.toContainText('G2');
    await expect(simon.getByTestId('offeringEdit.series.choices')).not.toContainText('Gleichungen');
    await shot('UJ-14.E26', 'OfferingEdit', simon);

    const save = (linked: string[]) => (rpc: RawRpc) =>
      outcome(
        firstValueFrom(
          rpc.transport.request(catalog, catalog.methods.saveOfferingSeries, {
            idempotencyKey: crypto.randomUUID(),
            offeringId: world.garten[2]!,
            linkedOfferingIds: linked,
            wholeYear: false,
          }),
        ),
      );
    const g = world.garten;
    // Simon: another module (Epoch 3's Gleichungen replaces Schulgarten there), a second offering of Epoch 4 added.
    expect(await withRpc(simon, server, save([world.equations, g[4]!, g[5]!]))).toBe('3:series_invalid');
    expect(await withRpc(simon, server, save([g[3]!, g[4]!, world.second, g[5]!]))).toBe('3:series_invalid');
    // Petra Lang teaches none of them; Nora is no teacher.
    expect(await withRpc(petra, server, save([g[3]!, g[4]!, g[5]!]))).toMatch(/^7:/);
    expect(await withRpc(page, server, save([g[3]!, g[4]!, g[5]!]))).toMatch(/^7:/);

    await withRpc(office, server, async (admin) => {
      for (const n of [2, 3, 4, 5]) expect(await seriesOf(admin, g[n]!)).toBe('2–5');
      expect(await seriesOf(admin, world.second)).toBe('');
      expect(await seriesOf(admin, world.equations)).toBe('');
    });
    expect(await seriesAudit(office, server)).toEqual([' → 2–5']);
    await server.quiesce();
    expect(await noticeList(page)).toEqual(noraNotices);
    expect((await mail.recipients()).length).toBe(sent);
  });
});

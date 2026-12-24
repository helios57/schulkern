import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CareOffer,
  CareOfferKind,
  CareOfferServiceDefinition,
} from '../../../frontend/src/gen/schulkern/care/v1/offers';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { useSession } from '../../fixtures/login';

// UJ-03, the groups of the care (slice 6C.0; REQ-CUST-OPS-010, -017; board CareOffers): a setting of the school admin. The school of the
// fixtures has no sites, so the page does not speak of them.

const care = CareOfferServiceDefinition;

test.describe('UJ-03 the groups of the care', () => {
  test('the school admin enters a group of the school weeks and a holiday week @UJ-03.S72 @phone', async ({
    page,
    shot,
  }) => {
    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.settings').click();
    await page.getByTestId('settings.care').click();
    await expect(page).toHaveURL('/settings/care');
    await expect(page.getByTestId('care.empty')).toBeVisible();
    const form = page.getByTestId('care.offer.form');

    await page.getByTestId('care.offer.add').click();
    await form.getByTestId('care.offer.save').click();
    await expect(form).toContainText('Bitte einen Betrag auf 5 Rappen genau angeben, zum Beispiel 28.00.');
    await expect(form.getByTestId('care.offer.site')).toHaveCount(0);
    await form.getByTestId('care.offer.name').fill('Hort Nachmittag');
    for (const day of [1, 2, 4]) await form.getByTestId(`care.offer.day-${day}`).check();
    await form.getByTestId('care.offer.starts').fill('15:30');
    await form.getByTestId('care.offer.ends').fill('17:30');
    await form.getByTestId('care.offer.places').fill('12');
    await form.getByTestId('care.offer.price').fill('28');
    await shot('UJ-03.S72', 'CareOffers');
    await form.getByTestId('care.offer.save').click();
    await expect(page.getByTestId('care.saved')).toHaveText('Die Gruppe ist gespeichert.');

    await page.getByTestId('care.offer.add').click();
    await form.getByTestId('care.offer.holiday').click();
    await form.getByTestId('care.offer.name').fill('Sportferien');
    for (const day of [1, 2, 3, 4, 5]) await form.getByTestId(`care.offer.day-${day}`).check();
    await form.getByTestId('care.offer.starts').fill('07:30');
    await form.getByTestId('care.offer.ends').fill('18:00');
    await form.getByTestId('care.offer.places').fill('20');
    await form.getByTestId('care.offer.price').fill('90');
    await form.getByTestId('care.offer.first').fill('22.02.2027');
    await form.getByTestId('care.offer.last').fill('26.02.2027');
    await form.getByTestId('care.offer.save').click();

    await expect(page.getByTestId('care.offer.title')).toHaveText(['Hort Nachmittag', 'Sportferien']);
    await expect(page.getByTestId('care.offer.when')).toHaveText([
      'Mo, Di, Do, 15:30–17:30',
      /Ferien:\s+Mo, Di, Mi, Do, Fr, 07:30–18:00/,
    ]);
    await expect(page.getByTestId('care.offer.period')).toHaveText(['22.02.2027 bis 26.02.2027']);
    await expect(page.getByTestId('care.offer.facts')).toHaveText([
      '12 Plätze · CHF 28.00 pro Tag',
      '20 Plätze · CHF 90.00 pro Tag',
    ]);
    await shot('UJ-03.S72', 'CareOffers');

    // Taken out of use again, after a question.
    await page.getByTestId('care.offer').nth(1).getByTestId('care.offer.edit').click();
    await form.getByTestId('care.offer.remove').click();
    await expect(form.getByTestId('care.offer.sure')).toBeVisible();
    await form.getByTestId('care.offer.remove.confirm').click();
    await expect(page.getByTestId('care.saved')).toHaveText('Die Gruppe ist entfernt.');
    await expect(page.getByTestId('care.offer.title')).toHaveText(['Hort Nachmittag']);
  });

  test('two admins on one group, a name twice, and the secretary only reads @UJ-03.E72', async ({
    page,
    newTab,
    newPage,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    const offer = CareOffer.fromPartial({
      name: 'Hort Nachmittag',
      kind: CareOfferKind.CARE_OFFER_KIND_TERM,
      weekdays: [1, 2],
      startsAt: '15:30',
      endsAt: '17:30',
      places: 12,
      priceRappen: 2800n,
    });
    await withRpc(page, server, async (rpc) => {
      const request = { idempotencyKey: crypto.randomUUID(), offer };
      await firstValueFrom(rpc.transport.request(care, care.methods.saveCareOffer, request));
    });
    const second = await newTab();
    for (const tab of [page, second]) {
      await tab.goto('/settings/care');
      await tab.getByTestId('care.offer.edit').click();
    }
    await page.getByTestId('care.offer.places').fill('16');
    await page.getByTestId('care.offer.save').click();
    await expect(page.getByTestId('care.offer.facts')).toContainText('16 Plätze');

    // What was typed in the second tab stays, also after the live event and the refusal.
    const form = second.getByTestId('care.offer.form');
    await form.getByTestId('care.offer.price').fill('30');
    await form.getByTestId('care.offer.save').click();
    await expect(form.getByTestId('care.offer.failed')).toContainText('Inzwischen hat jemand anderes hier gespeichert');
    await expect(form.getByTestId('care.offer.price')).toHaveValue('30');
    await shot('UJ-03.E72', 'CareOffers', second);
    await form.getByTestId('care.offer.failed.reload').click();
    await expect(form.getByTestId('care.offer.places')).toHaveValue('16');
    await expect(form.getByTestId('care.offer.price')).toHaveValue('28.00');

    await page.getByTestId('care.offer.add').click();
    const fresh = page.getByTestId('care.offer.form');
    await fresh.getByTestId('care.offer.name').fill('hort nachmittag');
    await fresh.getByTestId('care.offer.day-1').check();
    await fresh.getByTestId('care.offer.starts').fill('11:45');
    await fresh.getByTestId('care.offer.ends').fill('13:30');
    await fresh.getByTestId('care.offer.places').fill('8');
    await fresh.getByTestId('care.offer.price').fill('12.50');
    await fresh.getByTestId('care.offer.save').click();
    await expect(fresh).toContainText('Eine Gruppe mit diesem Namen gibt es an diesem Standort schon.');

    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/settings/care');
    await expect(andrea).toHaveURL('/overview');
    await withRpc(andrea, server, async (rpc) => {
      const list = await firstValueFrom(rpc.transport.request(care, care.methods.listCareOffers, {}));
      expect(list.offers.map((o) => [o.name, o.places])).toEqual([['Hort Nachmittag', 16]]);
      const request = { idempotencyKey: crypto.randomUUID(), offer };
      await expect(
        firstValueFrom(rpc.transport.request(care, care.methods.saveCareOffer, request)),
      ).rejects.toMatchObject({ code: GrpcStatus.PERMISSION_DENIED });
    });
  });
});

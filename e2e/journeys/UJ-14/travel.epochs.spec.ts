import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { setUpSites } from '../../fixtures/grids';
import { TRAVEL_DAY, setTravel } from '../../fixtures/travel';
import { moduleId, moveWindow, offer } from '../../fixtures/warnings';

// UJ-14.E30: a teacher who teaches at both sites is warned when the gap between her offerings is shorter than the travel time
// (slice 2E.9, feature epochs, board OfferingEdit; REQ-CUST-ACAD-050). Lukas teaches Holzwerkstatt II on Monday 09:00-10:00 in
// Zimmer 2 (Lernwil) and offers Holzwerkstatt III at 10:30-11:30 in the Werkraum (Spielhausen), 40 minutes of travel.

const card = (page: Page, title: string) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(title, { exact: true }) });

test.describe('UJ-14 the drive of a teacher', () => {
  test('Holzwerkstatt III 30 minutes after Holzwerkstatt II at the other site warns; from 10:40 it releases without a reason @UJ-14.E30', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await server.clock.set(TRAVEL_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    try {
      await setUpSites(admin);
      await setTravel(admin, 40);
      const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
      const s = SettingsServiceDefinition;
      const settings = (await firstValueFrom(admin.transport.request(s, s.methods.getSchoolSettings, {}))).settings!;
      await offer(admin, await moduleId(admin, 'Holzwerkstatt II'), 'Lukas Meier', {
        epochId,
        weekday: 1,
        ownStart: '09:00',
        ownEnd: '10:00',
        roomId: settings.rooms.find((r) => r.name === 'Zimmer 2')!.id,
      });
    } finally {
      admin.close();
    }

    await useSession(page, 'lukas');
    await page.getByTestId('shell.nav.modules').click();
    await card(page, 'Holzwerkstatt III').getByTestId('modules.card.offer').click();
    await expect(page.getByTestId('offeringEdit.epoch').locator('option:checked')).toContainText('Epoche 3');
    await page.getByTestId('offeringEdit.kind.own').click();
    await page.getByTestId('offeringEdit.ownDay').selectOption({ label: 'Mo' });
    await page.getByTestId('offeringEdit.ownStart').fill('10:30');
    await page.getByTestId('offeringEdit.ownEnd').fill('11:30');
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Werkraum' });
    await page.getByTestId('offeringEdit.release').click();

    // The times do not overlap, but the gap of 30 minutes is shorter than the drive.
    await expect(page.getByTestId('offeringEdit.warn').getByTestId('offeringEdit.warn.text')).toHaveText([
      'Du unterrichtest am Mo 09:00–10:00 bereits «Holzwerkstatt II».',
    ]);
    await expect(page.getByTestId('offeringEdit.release')).toHaveText('Trotzdem freigeben');
    await shot('UJ-14.E30', 'OfferingEdit');

    // From 10:40 the gap is exactly the travel time: no warning, released without a reason.
    await page.getByTestId('offeringEdit.ownStart').fill('10:40');
    await page.getByTestId('offeringEdit.release').click();
    const done = page.getByTestId('offeringEdit.released');
    await expect(done.getByTestId('offeringEdit.released.time')).toHaveText('Mo 10:40–11:30');
    await expect(done.getByTestId('offeringEdit.released.override')).toHaveCount(0);
  });
});

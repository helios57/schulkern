import { firstValueFrom } from 'rxjs';
import { GrpcStatus } from 'nggorpc';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import { setUpSites } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17.S87, E71: the travel time between two sites in the settings (slice 2E.9, feature epochs, board SettingsSchool;
// REQ-CUST-ACAD-050). The sites are those of UJ-17.S62, set up through the raw client of the school admin.

const svc = SettingsServiceDefinition;
const [first, second] = seed.grids.sites.map((s) => s.name);
const PAIR = `${first} – ${second}`;

test.describe('UJ-17 the travel time between sites', () => {
  test('the school admin enters 40 minutes for the pair of sites, the setting shows and keeps it, one audit row @UJ-17.S87 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    try {
      await setUpSites(admin);
    } finally {
      admin.close();
    }
    await page.goto('/settings');
    const card = page.getByTestId('settings.sites');
    await card.scrollIntoViewIfNeeded();
    await expect(card.getByTestId('settings.sites.travel.name')).toHaveText([PAIR]);
    await expect(card.getByTestId('settings.sites.travel.value')).toHaveText(['0 Min.']);
    await card.getByTestId('settings.sites.edit').click();
    await expect(card.getByTestId('settings.sites.travel.pair')).toHaveCount(1);
    await card.getByTestId('settings.sites.travel.minutes').fill(String(seed.grids.travelMinutes));
    await shot('UJ-17.S87', 'SettingsSchool');
    await card.getByTestId('settings.sites.save').click();
    await expect(card.getByTestId('settings.sites.saved')).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.sites.travel.value')).toHaveText(['40 Min.']);
    await page.reload();
    await expect(page.getByTestId('settings.sites').getByTestId('settings.sites.travel.value')).toHaveText(['40 Min.']);

    // One audit row with the pair and the minutes; nobody is told.
    await page.getByTestId('shell.nav.overview').click();
    await expect(page.getByTestId('people.dashboard.audit.what').first()).toHaveText(`Fahrzeit ${PAIR}: 0 → 40 Min.`);
  });

  test('601 is saved as 600, -5 is saved as 0 and removes the pair; the secretary, a teacher and bad input are refused @UJ-17.E71', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    const office = await newPage();
    await useSession(office, 'andrea');
    const secretary = await rawRpc(office.request, server.url);
    const teacherPage = await newPage();
    await useSession(teacherPage, 'lukas');
    const teacher = await rawRpc(teacherPage.request, server.url);
    try {
      await setUpSites(admin);
      await page.goto('/settings');
      const card = page.getByTestId('settings.sites');
      await card.scrollIntoViewIfNeeded();
      await card.getByTestId('settings.sites.edit').click();
      await card.getByTestId('settings.sites.travel.minutes').fill('601');
      await card.getByTestId('settings.sites.save').click();
      await expect(card.getByTestId('settings.sites.travel.value')).toHaveText(['600 Min.']);
      await shot('UJ-17.E71', 'SettingsSchool');
      await card.getByTestId('settings.sites.edit').click();
      await card.getByTestId('settings.sites.travel.minutes').fill('40');
      await card.getByTestId('settings.sites.save').click();
      await expect(card.getByTestId('settings.sites.travel.value')).toHaveText(['40 Min.']);
      // -5 is saved as 0: the pair is removed, with one audit row 40 -> 0.
      await card.getByTestId('settings.sites.edit').click();
      await card.getByTestId('settings.sites.travel.minutes').fill('-5');
      await card.getByTestId('settings.sites.save').click();
      await expect(card.getByTestId('settings.sites.travel.value')).toHaveText(['0 Min.']);
      await page.getByTestId('shell.nav.overview').click();
      await expect(page.getByTestId('people.dashboard.audit.what').first()).toHaveText(`Fahrzeit ${PAIR}: 40 → 0 Min.`);

      // Raw calls: the same site twice, a pair twice, an unknown site, 601 minutes: INVALID_ARGUMENT, nothing changes.
      const read = async () =>
        (await firstValueFrom(admin.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
      const now = await read();
      const [a, b] = now.sites;
      const save = (
        rpc: typeof admin,
        travel: { siteA: string; siteB: string; minutes: number }[],
        version = now.version,
      ) =>
        firstValueFrom(
          rpc.transport.request(svc, svc.methods.saveSchoolSettings, {
            idempotencyKey: crypto.randomUUID(),
            expectedVersion: version,
            section: { $case: 'sites', sites: { sites: now.sites, classes: [], rooms: [], travel } },
          }),
        );
      const code = (call: Promise<unknown>) =>
        call.then(
          () => GrpcStatus.OK,
          (error: { code?: GrpcStatus }) => error.code,
        );
      expect(await code(save(admin, [{ siteA: a!.id, siteB: a!.id, minutes: 10 }]))).toBe(GrpcStatus.INVALID_ARGUMENT);
      expect(await code(save(admin, [{ siteA: a!.id, siteB: b!.id, minutes: 601 }]))).toBe(GrpcStatus.INVALID_ARGUMENT);
      expect(
        await code(
          save(admin, [
            { siteA: a!.id, siteB: b!.id, minutes: 10 },
            { siteA: b!.id, siteB: a!.id, minutes: 20 },
          ]),
        ),
      ).toBe(GrpcStatus.INVALID_ARGUMENT);
      expect(await code(save(admin, [{ siteA: a!.id, siteB: crypto.randomUUID(), minutes: 10 }]))).toBe(
        GrpcStatus.INVALID_ARGUMENT,
      );
      expect((await read()).siteTravel).toHaveLength(0);

      // The secretary and a teacher are refused; nothing changed.
      for (const rpc of [teacher, secretary]) {
        expect(await code(save(rpc, [{ siteA: a!.id, siteB: b!.id, minutes: 25 }]))).toBe(GrpcStatus.PERMISSION_DENIED);
      }
      expect((await read()).siteTravel).toHaveLength(0);
    } finally {
      admin.close();
      secretary.close();
      teacher.close();
    }
  });
});

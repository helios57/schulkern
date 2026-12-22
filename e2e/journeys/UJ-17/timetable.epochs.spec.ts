import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { TimetableServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/timetable';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, plannerWorld } from '../../fixtures/planner';
import { clickIfNarrow } from '../../fixtures/viewport';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-17.S98, E96: whether families see the timetable of all offerings (wish #356, feature epochs, boards Epochs and Catalog;
// REQ-CUST-ACAD-059, REQ-CUST-GOV-024). Karin (UP-09), Andrea (UP-12) and Lukas (UP-04) use the sessions the setup project signed
// in for real.

const timetable = TimetableServiceDefinition;

const families = (page: Page, server: Server): Promise<boolean> =>
  withRpc(
    page,
    server,
    async (rpc) =>
      (await firstValueFrom(rpc.transport.request(timetable, timetable.methods.getTimetableSettings, {}))).families,
  );

test.describe('UJ-17 the timetable of all offerings', () => {
  test('on by default, switched off and on again: saved at once, audited, nobody told @UJ-17.S98 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const before = await mail.recipients();
    await page.goto('/modules/epochs');
    const box = page.getByLabel('Für Kinder und Eltern zeigen', { exact: true });
    await expect(box).toBeChecked();
    await expect(box).toBeEnabled();
    await box.click();
    await expect(page.getByTestId('timetable.setting.status')).toHaveText('Gespeichert.');
    await expect(box).not.toBeChecked();
    await shot('UJ-17.S98', 'Epochs');
    expect(await families(page, server)).toBe(false);
    await page.reload();
    await expect(box).not.toBeChecked();
    await expect(box).toBeEnabled();
    await box.click();
    await expect(page.getByTestId('timetable.setting.status')).toHaveText('Gespeichert.');
    expect(await families(page, server)).toBe(true);

    await page.goto('/overview');
    await expect(
      page.getByTestId('people.dashboard.audit.what').filter({ hasText: 'Stundenplan aller Angebote' }),
    ).toHaveText([
      'Stundenplan aller Angebote: für Kinder und Eltern eingeschaltet',
      'Stundenplan aller Angebote: für Kinder und Eltern ausgeschaltet',
    ]);
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
  });

  test('the secretary and a teacher may not change it; the secretary reads the timetable with the names @UJ-17.E96', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    await withRpc(office, server, async (admin) => {
      const world = await plannerWorld(admin);
      await enrolFor(admin, (await studentIds(admin)).get('Lara Wenger')!, world.offerings['handarbeit']!);
    });
    const lukas = await newPage();
    await useSession(page, 'andrea');
    await useSession(lukas, 'lukas');
    for (const person of [page, lukas]) {
      const refused = await withRpc(person, server, (rpc) =>
        firstValueFrom(
          rpc.transport.request(timetable, timetable.methods.saveTimetableSettings, {
            idempotencyKey: crypto.randomUUID(),
            families: false,
          }),
        ).then(
          () => GrpcStatus.OK,
          (error: { code?: GrpcStatus }) => error.code,
        ),
      );
      expect(refused).toBe(GrpcStatus.PERMISSION_DENIED);
    }
    expect(await families(page, server)).toBe(true);

    await page.goto('/modules/catalog');
    await page.getByTestId('catalog.view.timetable').click();
    await clickIfNarrow(page.getByTestId('timetable.day').nth(1));
    await page.getByTestId('timetable.slot').filter({ hasText: 'Handarbeit' }).click();
    await page.getByTestId('timetable.detail.showNames').click();
    await expect(page.getByTestId('timetable.detail.name')).toHaveText(['Lara Wenger (angefragt)']);
    await shot('UJ-17.E96', 'Catalog');
  });
});

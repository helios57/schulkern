import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { coachingOf, saveCoaching, standardWindows } from '../../fixtures/coaching';
import { gridId, setUpGrids } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { noticeCount } from '../../fixtures/weekplans';

// UJ-17.S90, E74: the coaching settings of a time grid (slice 2F.9c, feature epochs, board TimeWindows; REQ-CUST-ACAD-054,
// ADR-27). Karin (UP-09) uses the session the setup project signed in for real (useSession); Andrea (UP-12) is the
// secretary and Lukas (UP-04) a teacher. The grids of UJ-17.S69 are written by the school admin through the domain
// services; the day is 2026-10-05.

const catalog = CatalogServiceDefinition;
const DAY = '2026-10-05T09:00:00+02:00';
const standard = seed.grids.defaultName;
const spielhausen = seed.grids.grids[0]!.name;
const lernwil = seed.grids.grids[1]!.name;
const code = (call: Promise<unknown>) =>
  call.then(
    () => ({ code: GrpcStatus.OK, message: '' }),
    (error: { code?: GrpcStatus; message?: string }) => ({ code: error.code, message: error.message }),
  );

test.describe('UJ-17 coaching settings of a time grid', () => {
  test('Coaching-Termine per grid: switched on, windows marked, maximum and parents; summary, audit, live, nobody told @UJ-17.S90 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    await withRpc(page, server, setUpGrids);
    await server.quiesce();
    const mailBefore = await mail.recipients();
    // UP-04 sees no notice at the end; a second window of UP-09 has the Standardraster open and follows live.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    const noticesBefore = await noticeCount(teacher, server);
    const second = await newPage();
    await useSession(second, 'karin');
    await second.goto('/settings/time-windows');
    await second.getByTestId('tw.grid.select').selectOption({ label: standard });
    await expect(second.getByTestId('coaching.summary')).toHaveText('Coaching-Termine: aus');

    // Standardraster: on, Tuesday and Thursday window 3 (11:00-12:00) are marked, at most 2 per week, the parents stay told.
    await page.goto('/settings/time-windows');
    await page.getByTestId('tw.grid.select').selectOption({ label: standard });
    await expect(page.getByTestId('coaching.summary')).toHaveText('Coaching-Termine: aus');
    await expect(page.getByTestId('coaching.windows')).toHaveCount(0);
    await page.getByTestId('coaching.enabled').check();
    const day = (name: string) => page.locator(`[data-e2e="coaching.day"][aria-label="${name}"]`);
    await day('Dienstag')
      .getByTestId('coaching.window')
      .filter({ hasText: 'Zeitfenster 3 · 11:00–12:00' })
      .getByRole('checkbox')
      .check();
    await day('Donnerstag')
      .getByTestId('coaching.window')
      .filter({ hasText: 'Zeitfenster 3 · 11:00–12:00' })
      .getByRole('checkbox')
      .check();
    await page.getByTestId('coaching.max').fill('2');
    await expect(page.getByTestId('coaching.notify')).toBeChecked();
    await shot('UJ-17.S90', 'TimeWindows');
    await page.getByTestId('coaching.save').click();
    await expect(page.getByTestId('coaching.note')).toHaveText('Gespeichert um 09:00');
    const summary = 'Coaching-Termine: 2 Fenster wählbar · höchstens 2 pro Woche · Eltern werden benachrichtigt';
    await expect(page.getByTestId('coaching.summary')).toHaveText(summary);
    // The window rows and the fixed block: the two windows carry the mark, the fixed block Coaching stays as it is.
    await page.getByTestId('tw.day.2').click();
    await expect(page.getByTestId('tw.row.coaching')).toHaveCount(1);
    await page.getByTestId('tw.day.4').click();
    await expect(page.getByTestId('tw.row.coaching')).toHaveCount(1);
    await page.getByTestId('tw.day.3').click();
    await expect(page.getByTestId('tw.row.coaching')).toHaveCount(0);
    await expect(page.getByTestId('tw.row.label')).toHaveValue('Coaching');
    await expect(day('Mittwoch').getByTestId('coaching.fixed')).toHaveCount(1);
    // The week preview names the same two windows.
    await expect(
      page.getByTestId('tw.preview').getByTestId('ui.weekgrid.block').filter({ hasText: 'Coaching wählbar' }),
    ).toHaveCount(2);
    await shot('UJ-17.S90', 'TimeWindows');
    // The second window follows without a reload.
    await expect(second.getByTestId('coaching.summary')).toHaveText(summary);

    // Mittelstufe Spielhausen: on, no window marked, no maximum, only the child is told.
    await page.getByTestId('tw.grid.select').selectOption({ label: spielhausen });
    await expect(page.getByTestId('coaching.summary')).toHaveText('Coaching-Termine: aus');
    await page.getByTestId('coaching.enabled').check();
    await page.getByTestId('coaching.notify').uncheck();
    await page.getByTestId('coaching.save').click();
    await expect(page.getByTestId('coaching.note')).toHaveText('Gespeichert um 09:00');
    await expect(page.getByTestId('coaching.summary')).toHaveText(
      'Coaching-Termine: alle Zeiten · ohne Höchstzahl · nur das Kind wird benachrichtigt',
    );
    await shot('UJ-17.S90', 'TimeWindows');
    // Mittelstufe Lernwil keeps Coaching-Termine off.
    await page.getByTestId('tw.grid.select').selectOption({ label: lernwil });
    await expect(page.getByTestId('coaching.summary')).toHaveText('Coaching-Termine: aus');
    // After a reload every grid reads what was saved.
    await page.reload();
    await page.getByTestId('tw.grid.select').selectOption({ label: standard });
    await expect(page.getByTestId('coaching.summary')).toHaveText(summary);

    // The fixed block Coaching of the Standardraster is untouched and nobody has marked it.
    const stored = await withRpc(page, server, async (rpc) => ({
      windows: await standardWindows(rpc),
      settings: await coachingOf(rpc, await gridId(rpc, standard)),
    }));
    expect(stored.windows.filter((w) => w.fixed).map((w) => [w.weekday, w.start])).toEqual([
      [3, '11:00'],
      [5, '11:00'],
    ]);
    expect(stored.settings.windowIds).toHaveLength(2);

    // One audit row per grid; nobody is told.
    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    await expect(page.getByTestId('people.dashboard.audit.what').filter({ hasText: 'Coaching-Termine' })).toHaveText([
      '«Mittelstufe Spielhausen»: Coaching-Termine ein · alle Zeiten · ohne Höchstzahl · nur das Kind benachrichtigt (bisher aus)',
      '«Standardraster»: Coaching-Termine ein · 2 Fenster wählbar · höchstens 2 pro Woche · Eltern benachrichtigt (bisher aus)',
    ]);
    await server.quiesce();
    expect(await mail.recipients()).toEqual(mailBefore);
    expect(await noticeCount(teacher, server)).toBe(noticesBefore);
  });

  test('a fixed block offers no mark, 0 is refused next to the field, the raw call, the secretary and the teacher are denied @UJ-17.E74', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    // The settings of UJ-17.S90 for the Standardraster.
    const set = await withRpc(page, server, async (rpc) => {
      await setUpGrids(rpc);
      const windows = await standardWindows(rpc);
      const third = windows
        .filter((w) => !w.fixed && w.start === '11:00' && [2, 4].includes(w.weekday))
        .map((w) => w.id);
      const grid = await gridId(rpc, standard);
      await saveCoaching(rpc, {
        gridId: grid,
        enabled: true,
        windowIds: third,
        maxPerWeek: 2,
        notifyGuardians: true,
        ownWindows: [],
        colour: 0,
      });
      return { grid, fixed: windows.find((w) => w.fixed)!.id, third };
    });
    await server.quiesce();
    const mailBefore = await mail.recipients();
    const summary = 'Coaching-Termine: 2 Fenster wählbar · höchstens 2 pro Woche · Eltern werden benachrichtigt';

    await page.goto('/settings/time-windows');
    await page.getByTestId('tw.grid.select').selectOption({ label: standard });
    await expect(page.getByTestId('coaching.summary')).toHaveText(summary);
    // The fixed block Coaching (Wednesday and Friday) is listed without a choice.
    await expect(page.getByTestId('coaching.fixed')).toHaveCount(2);
    await expect(page.getByTestId('coaching.fixed').first()).toContainText('Fester Block Coaching · 11:00–11:45');
    await expect(page.getByTestId('coaching.fixed').locator('input')).toHaveCount(0);
    await expect(page.getByTestId('coaching.window')).toHaveCount(19);

    // 0 as the maximum: refused next to the field, nothing is saved.
    await page.getByTestId('coaching.max').fill('0');
    await page.getByTestId('coaching.save').click();
    await expect(page.getByTestId('coaching').locator('sk-field .sk-error')).toHaveText('1 bis 10 oder leer.');
    await shot('UJ-17.E74', 'TimeWindows');
    await page.reload();
    await page.getByTestId('tw.grid.select').selectOption({ label: standard });
    await expect(page.getByTestId('coaching.summary')).toHaveText(summary);
    await expect(page.getByTestId('coaching.max')).toHaveValue('2');

    // The raw call marks the fixed block: INVALID_ARGUMENT coaching_fixed_block; a maximum of 11 is refused too.
    await withRpc(page, server, async (rpc) => {
      const refused = async (windowIds: string[], max: number) =>
        code(
          firstValueFrom(
            rpc.transport.request(catalog, catalog.methods.saveCoachingSettings, {
              idempotencyKey: crypto.randomUUID(),
              opened: undefined,
              settings: {
                gridId: set.grid,
                enabled: true,
                windowIds,
                maxPerWeek: max,
                notifyGuardians: true,
                ownWindows: [],
                colour: 0,
              },
            }),
          ),
        );
      expect(await refused([...set.third, set.fixed], 2)).toEqual({
        code: GrpcStatus.INVALID_ARGUMENT,
        message: 'coaching_fixed_block',
      });
      expect(await refused(set.third, 11)).toEqual({ code: GrpcStatus.INVALID_ARGUMENT, message: 'max_per_week' });
    });

    // The secretary and the teacher call SaveCoachingSettings: PERMISSION_DENIED; everyone reads.
    for (const who of ['andrea', 'lukas'] as const) {
      const other = await newPage();
      await useSession(other, who);
      const rpc = await rawRpc(other.request, server.url);
      try {
        const denied = await code(
          firstValueFrom(
            rpc.transport.request(catalog, catalog.methods.saveCoachingSettings, {
              idempotencyKey: crypto.randomUUID(),
              opened: undefined,
              settings: {
                gridId: set.grid,
                enabled: false,
                windowIds: [],
                maxPerWeek: 0,
                notifyGuardians: true,
                ownWindows: [],
                colour: 0,
              },
            }),
          ),
        );
        expect(denied.code).toBe(GrpcStatus.PERMISSION_DENIED);
        expect((await coachingOf(rpc, set.grid)).enabled).toBe(true);
      } finally {
        rpc.close();
      }
    }

    // The settings of UJ-17.S90 stay; one audit row (the setup's), nobody is told.
    expect(await withRpc(page, server, (rpc) => coachingOf(rpc, set.grid))).toMatchObject({
      enabled: true,
      maxPerWeek: 2,
      notifyGuardians: true,
      ownWindows: [],
      colour: 0,
    });
    await page.getByTestId('shell.nav.overview').click();
    await expect(page.getByTestId('people.dashboard.audit.what').filter({ hasText: 'Coaching-Termine' })).toHaveCount(
      1,
    );
    await server.quiesce();
    expect(await mail.recipients()).toEqual(mailBefore);
  });
});

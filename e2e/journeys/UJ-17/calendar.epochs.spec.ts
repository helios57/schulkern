import { firstValueFrom } from 'rxjs';
import { CalendarKind } from '../../../frontend/src/gen/schulkern/account/v1/calendar';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import { createLink, feedEvents, timed } from '../../fixtures/calendar';
import { withRpc } from '../../fixtures/catalog';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, enrolAll, noraAccepts } from '../../fixtures/planner';
import { epochOf, moduleId, offer } from '../../fixtures/warnings';

// UJ-17.E39: after the room Werkraum is renamed Holzwerkstatt (UJ-17.E28), a calendar client fetches Nora's feed and the events
// of Holzwerkstatt I · G2 carry the new name as their location (slice 2E.2, feature epochs). The day is the journey's, 2026-10-06.

const settings = SettingsServiceDefinition;

test.describe('UJ-17 the calendar follows the office', () => {
  test('the Werkraum is renamed Holzwerkstatt: the feed of Nora shows the new location at the next fetch @UJ-17.E39', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const holz = await withRpc(page, server, async (admin) => {
      const rooms = (await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {})))
        .settings!.rooms;
      return offer(admin, await moduleId(admin, 'Holzwerkstatt I'), 'Lukas Meier', {
        epochId: (await epochOf(admin, 2)).id,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 4,
        groupLabel: 'G2',
        roomId: rooms.find((r) => r.name === 'Werkraum')!.id,
      });
    });
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    await enrolAll(nora, server, [holz]);
    await nora.goto('/');
    await shot('UJ-17.E39', 'MyWeek', nora);
    const link = await createLink(nora, server, CalendarKind.CALENDAR_KIND_STUDENT);

    const before = timed(await feedEvents(link));
    expect(before).toHaveLength(8);
    expect(new Set(before.map((e) => e.summary))).toEqual(new Set(['Holzwerkstatt I · G2']));
    expect(new Set(before.map((e) => e.location))).toEqual(new Set(['Werkraum']));

    await withRpc(page, server, async (rpc) => {
      const now = (await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {})))
        .settings!;
      await firstValueFrom(
        rpc.transport.request(settings, settings.methods.saveSchoolSettings, {
          idempotencyKey: crypto.randomUUID(),
          expectedVersion: now.version,
          section: {
            $case: 'rooms',
            rooms: { rooms: now.rooms.map((r) => (r.name === 'Werkraum' ? { ...r, name: 'Holzwerkstatt' } : r)) },
          },
        }),
      );
    });
    const after = timed(await feedEvents(link));
    expect(after).toHaveLength(8);
    expect(new Set(after.map((e) => e.summary))).toEqual(new Set(['Holzwerkstatt I · G2']));
    expect(new Set(after.map((e) => e.location))).toEqual(new Set(['Holzwerkstatt']));
    // The week shows the new name of the room too.
    await nora.reload();
    await nora.locator('[data-e2e="week.epoch.2"]').click();
    await expect(nora.locator('[data-e2e="week.cell.meta"]', { hasText: 'Holzwerkstatt' }).first()).toBeVisible();
    await shot('UJ-17.E39', 'MyWeek', nora);
    // The same events on the same dates, only the place changed.
    expect(after.map((e) => [e.uid, e.start, e.end])).toEqual(before.map((e) => [e.uid, e.start, e.end]));
  });
});

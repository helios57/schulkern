import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { TimetableServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/timetable';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { saveCoaching } from '../../fixtures/coaching';
import { deleteAppointment, saveAppointment, weekly, windowOf } from '../../fixtures/coaching-appointments';
import { gridId } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { outcome } from '../../fixtures/requests';

import { seed } from '../../fixtures/seed';
import { clickIfNarrow } from '../../fixtures/viewport';
import { createModule, epochOf, moveWindow, offer } from '../../fixtures/warnings';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-02.S114, S115, E107 (wish #440, feature epochs, boards Catalog and Browse; REQ-CUST-ACAD-089): every window of the timetable of all
// offerings says who is free then, for the staff only.

const DENIED = '7:permission denied';
const cell = (page: Page, day: number, window: number) =>
  page.locator(`[data-e2e="timetable.cell"][data-day="${day}"][data-window="${window}"]`);
const countIn = async (page: Page, day: number, window: number) =>
  Number(/^Frei: (\d+)$/.exec((await cell(page, day, window).getByTestId('free.row').innerText()).trim())?.[1]);
const names = (page: Page) => page.getByTestId('free.name');

interface World {
  epoch: string;
  grid: string;
  robotik: string;
  study: string;
}

/** 2026-10-06: *Robotik* with one place and *Lernzeit* on Tuesday's first window, *Chor* on the second; Lukas Meier on the timetable. */
async function world(server: Server, page: Page, office: Page): Promise<World> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  const w = await withRpc(office, server, async (rpc) => {
    const epoch = (await epochOf(rpc, 2)).id;
    const make = async (title: string, kind: ModuleKind, tenths: number, window: number, max = 0) =>
      offer(rpc, await createModule(rpc, title, '', kind, tenths), 'Ruth Ammann', {
        epochId: epoch,
        weekday: 2,
        firstWindow: window,
        lastWindow: window,
        maxParticipants: max,
      });
    return {
      epoch,
      grid: await gridId(rpc, seed.grids.defaultName),
      robotik: await make('Robotik', ModuleKind.MODULE_KIND_GUIDED, 10, 1, 1),
      study: await offer(
        rpc,
        await createModule(rpc, 'Lernzeit', '', ModuleKind.MODULE_KIND_STUDY_TIME, 0),
        'Petra Lang',
        { epochId: epoch, weekday: 2, firstWindow: 1, lastWindow: 1 },
      ),
      chor: await make('Chor', ModuleKind.MODULE_KIND_GUIDED, 10, 2),
    };
  });
  await useSession(page, 'lukas');
  return w;
}

async function openTimetable(page: Page): Promise<void> {
  await page.goto('/modules/catalog');

  await page.getByTestId('catalog.view.timetable').click();
  await expect(page.getByTestId('timetable.week')).toBeVisible();
  await clickIfNarrow(page.getByTestId('timetable.day').nth(1));
}

test.describe('UJ-02 who is free', () => {
  test('Lukas reads how many are free in a window and who; a place on the waitlist is a hint @UJ-02.S114 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    const w = await world(server, page, office);
    const ids = await withRpc(office, server, async (rpc) => {
      const ids = await studentIds(rpc);
      for (const name of ['Lara Wenger', 'Finn Gerber']) await enrolFor(rpc, ids.get(name)!, w.robotik);
      await moveWindow(rpc, 2, '2026-09-28', '2026-10-09');
      return ids;
    });
    await openTimetable(page);
    // Everybody is free in the window of the choir; the two who asked for a place are not in the one of Robotik.
    const all = await countIn(page, 2, 2);
    expect(all).toBeGreaterThan(20);
    expect(await countIn(page, 2, 1)).toBe(all - 2);
    await expect(cell(page, 2, 1).getByTestId('timetable.slot')).toHaveCount(2);

    // The draw gives one of them the place; the other is free with a hint, live on the open page.
    await server.clock.set('2026-10-09T18:00:00+02:00');
    await server.quiesce();
    await expect(cell(page, 2, 1).getByTestId('free.row')).toHaveText(`Frei: ${all - 1}`);
    await cell(page, 2, 1).getByTestId('free.row').click();
    await expect(names(page)).toHaveCount(all - 1);
    const waits = names(page).filter({ has: page.getByTestId('free.hint') });
    await expect(waits).toHaveCount(1);
    await expect(waits).toContainText(/(Lara Wenger|Finn Gerber)\s*OS 7\/8 · Coach: Lukas Meier\s*Warteliste: Robotik/);
    await shot('UJ-02.S114', 'Catalog');

    // Study time counts as something: whoever is entered there leaves the open list, live.
    await expect(names(page).filter({ hasText: 'Tim Aebi' })).toHaveCount(1);
    await withRpc(office, server, (rpc) => enrolFor(rpc, ids.get('Tim Aebi')!, w.study));
    await expect(names(page).filter({ hasText: 'Tim Aebi' })).toHaveCount(0);
    await expect(cell(page, 2, 1).getByTestId('free.row')).toHaveText(`Frei: ${all - 2}`);

    // So does a weekly coaching appointment, from the moment it is saved until it is deleted.
    const elin = names(page).filter({ hasText: 'Elin Bucher' });
    await expect(elin).toHaveCount(1);
    const windowId = await withRpc(office, server, async (rpc) => {
      await saveCoaching(rpc, {
        gridId: w.grid,
        enabled: true,
        windowIds: [],
        maxPerWeek: 2,
        notifyGuardians: true,
        ownWindows: [],
        colour: 0,
      });
      return windowOf(rpc, 2, '08:30');
    });
    const { appointment } = await withRpc(page, server, (rpc) =>
      saveAppointment(rpc, weekly(ids.get('Elin Bucher')!, w.grid, 2, windowId, [2026, 10, 27])),
    );
    await expect(elin).toHaveCount(0);
    await expect(cell(page, 2, 1).getByTestId('free.row')).toHaveText(`Frei: ${all - 3}`);
    await withRpc(page, server, (rpc) => deleteAppointment(rpc, appointment!.id));
    await expect(elin).toHaveCount(1);
    await expect(cell(page, 2, 1).getByTestId('free.row')).toHaveText(`Frei: ${all - 2}`);
  });

  test('the level and the coach narrow the count and the names @UJ-02.S115 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await world(server, page, await newPage());
    await openTimetable(page);
    const all = await countIn(page, 2, 1);
    await page.getByTestId('free.level').selectOption({ label: 'Orientierungsschule' });
    // The table is drawn again a moment after the choice.
    await expect.poll(() => countIn(page, 2, 1)).toBeLessThan(all);
    // Any coach may be chosen, not only oneself.
    await page.getByTestId('free.coach').selectOption({ label: 'Petra Lang' });
    const hers = seed.roster.students.filter((s) => s.grade >= 9 && s.coach === 'Petra Lang').map((s) => s.name);
    await expect(cell(page, 2, 1).getByTestId('free.row')).toHaveText(`Frei: ${hers.length}`);
    await cell(page, 2, 1).getByTestId('free.row').click();
    await expect(names(page)).toHaveCount(hers.length);
    for (const line of await names(page).allInnerTexts()) expect(line).toContain('Coach: Petra Lang');
    await shot('UJ-02.S115', 'Catalog');
    await page.getByTestId('free.level').selectOption({ label: 'Alle Stufen' });
    await page.getByTestId('free.coach').selectOption({ label: 'Alle Coaches' });
    await expect(cell(page, 2, 1).getByTestId('free.row')).toHaveText(`Frei: ${all}`);
  });

  test('no family sees who is free, on the page or from the server @UJ-02.E107', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, page, await newPage());
    const mirjam = await newPage();
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await mirjam.goto('/plan/search?view=timetable');
    await expect(mirjam.getByTestId('timetable.week')).toBeVisible();
    await expect(mirjam.getByTestId('timetable.slot').first()).toBeAttached();
    await expect(mirjam.getByTestId('free.row')).toHaveCount(0);
    await expect(mirjam.getByTestId('free.filter')).toHaveCount(0);
    await shot('UJ-02.E107', 'Browse', mirjam);
    const ask = (who: Page) =>
      withRpc(who, server, (rpc) =>
        outcome(
          firstValueFrom(
            rpc.transport.request(TimetableServiceDefinition, TimetableServiceDefinition.methods.listFreeStudents, {
              epochId: w.epoch,
              gridId: w.grid,
            }),
          ),
        ),
      );
    expect(await ask(mirjam)).toBe(DENIED);
    const lara = await newPage();
    await signInByLink(lara, server, mail, 'lara.wenger@example.ch');
    expect(await ask(lara)).toBe(DENIED);
    expect(await ask(page)).toBe('OK');
  });
});

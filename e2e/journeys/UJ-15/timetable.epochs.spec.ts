import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { TimetableServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/timetable';
import { expect, test } from '../../fixtures';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { setUpGrids } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { JOURNEY_DAY, noraAccepts, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { clickIfNarrow } from '../../fixtures/viewport';
import { createModule, offer } from '../../fixtures/warnings';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-15.S58, E57: the timetable of all offerings for a student, from Module suchen: the grids she sees, never a participant, and
// only while the school shows it (wish #356, feature epochs, board Browse; REQ-CUST-ACAD-059, REQ-CUST-GOV-024). Nora signs in for
// real through her invitation; the school admin Karin uses the stored session.

const timetable = TimetableServiceDefinition;
const lernwil = seed.grids.grids[1]!.name;

async function world(fx: { page: Page; server: Server; mail: Mail; newPage: () => Promise<Page> }) {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  const grids = await setUpGrids(admin);
  const planner = await plannerWorld(admin);
  const ids = await studentIds(admin);
  await enrolFor(admin, ids.get('Lara Wenger')!, planner.offerings['handarbeit']!);
  const garden = await createModule(admin, 'Schulgarten', '', ModuleKind.MODULE_KIND_GUIDED, 10);
  await offer(admin, garden, 'Ruth Ammann', {
    epochId: planner.epoch,
    weekday: 2,
    firstWindow: 1,
    lastWindow: 1,
    gridId: grids[lernwil]!,
  });
  await noraAccepts(office, page, server, mail);
  return { office, admin, planner, nora: ids.get('Norah Keller')!, far: grids[lernwil]! };
}

test.describe('UJ-15 the timetable of all offerings', () => {
  test('Nora opens the timetable of her level without participants, then the unlocked grid, and prints it @UJ-15.S58 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world({ page, server, mail, newPage });
    await page.goto('/plan/search?free=0&q=hand');
    await page.getByTestId('browse.view.timetable').click();
    await expect(page.getByTestId('timetable.week')).toBeVisible();
    await expect(page.getByTestId('timetable.grid')).toHaveCount(0);
    const tuesday = page.getByTestId('timetable.day').nth(1);
    await clickIfNarrow(tuesday);
    const slot = page.getByTestId('timetable.slot').filter({ hasText: 'Handarbeit' });
    await slot.click();
    await expect(page.getByTestId('timetable.detail.time')).toHaveText('Di 11:00–12:00');
    await expect(page.getByTestId('timetable.detail.teacher')).toHaveText('Ruth Ammann');
    await expect(page.getByTestId('timetable.detail.people')).toHaveCount(0);
    await expect(page.getByTestId('timetable.detail.showNames')).toHaveCount(0);
    await shot('UJ-15.S58', 'Browse');

    const lines = pdfLines(await bytesOf(await downloadOf(page, () => page.getByTestId('timetable.pdf').click())));
    expect(lines).toContain('Stundenplan aller Angebote');
    expect(lines).toContain('Handarbeit');
    expect(lines.join('\n')).not.toContain('Lara Wenger');

    // The admin unlocks Mittelstufe Lernwil: Nora chooses between the two grids.
    await firstValueFrom(
      w.admin.transport.request(PlanServiceDefinition, PlanServiceDefinition.methods.setGridUnlock, {
        idempotencyKey: crypto.randomUUID(),
        studentId: w.nora,
        gridId: w.far,
        epochId: w.planner.epoch,
        unlock: true,
      }),
    ).finally(() => w.admin.close());
    await server.quiesce();
    await page.reload();
    await page.getByTestId('timetable.grid').selectOption({ label: lernwil });
    await expect(page.getByTestId('timetable.grid').locator('option')).toHaveCount(2);
    await clickIfNarrow(tuesday);
    await expect(page.getByTestId('timetable.slot.title')).toHaveText(['Schulgarten']);

    // Angebot öffnen leads to its page; the list keeps the search.
    await page.getByTestId('timetable.slot').click();
    await page.getByTestId('timetable.detail.open').click();
    await expect(page).toHaveURL(/\/plan\/offerings\//);
    await page.goBack();
    await page.getByTestId('browse.view.list').click();
    await expect(page.getByTestId('browse.q')).toHaveValue('hand');
    await expect(page.getByTestId('browse.card.title')).toHaveText(['Handarbeit']);
  });

  test('a grid she does not see, the names, and the timetable switched off @UJ-15.E57', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world({ page, server, mail, newPage });
    w.admin.close();
    const nora = await rawRpc(page.request, server.url);
    const ask = (gridId: string) => ({ epochId: '', gridId, studentId: '', family: false });
    const refused = (call: Promise<unknown>) =>
      call.then(
        () => ['answered'],
        (error: { code?: GrpcStatus; message?: string }) => [error.code, error.message],
      );
    const { getTimetable, getTimetablePdf, listTimetableParticipants, saveTimetableSettings } = timetable.methods;
    try {
      const unseen = [GrpcStatus.NOT_FOUND, 'grid'];
      expect(await refused(firstValueFrom(nora.transport.request(timetable, getTimetable, ask(w.far))))).toEqual(
        unseen,
      );
      expect(await refused(firstValueFrom(nora.transport.request(timetable, getTimetablePdf, ask(w.far))))).toEqual(
        unseen,
      );
      const names = await refused(
        firstValueFrom(
          nora.transport.request(timetable, listTimetableParticipants, {
            offeringId: w.planner.offerings['handarbeit']!,
          }),
        ),
      );
      expect(names[0]).toBe(GrpcStatus.PERMISSION_DENIED);
      const own = await firstValueFrom(nora.transport.request(timetable, getTimetable, ask('')));
      expect(own.participants).toBe(false);
      expect(own.offerings.length).toBeGreaterThan(10);
      expect(own.offerings.filter((o) => o.enrolled + o.requested > 0)).toEqual([]);

      // The school switches it off while she has it open: the list is back, live, and the choice is gone.
      await page.goto('/plan/search?view=timetable&free=0');
      await expect(page.getByTestId('timetable.week')).toBeVisible();
      const save = async (families: boolean) => {
        const admin = await rawRpc(w.office.request, server.url);
        await firstValueFrom(
          admin.transport.request(timetable, saveTimetableSettings, { idempotencyKey: crypto.randomUUID(), families }),
        ).finally(() => admin.close());
        await server.quiesce();
      };
      await save(false);
      await expect(page.getByTestId('timetable.week')).toHaveCount(0);
      await expect(page.getByTestId('browse.view.timetable')).toHaveCount(0);
      await expect(page.getByTestId('browse.card').first()).toBeVisible();
      await shot('UJ-15.E57', 'Browse');
      expect(await refused(firstValueFrom(nora.transport.request(timetable, getTimetable, ask(''))))).toEqual([
        GrpcStatus.FAILED_PRECONDITION,
        'timetable_off',
      ]);
    } finally {
      nora.close();
    }
    await w.office.goto('/modules/catalog?view=timetable');
    await expect(w.office.getByTestId('timetable.week')).toBeVisible();
  });
});

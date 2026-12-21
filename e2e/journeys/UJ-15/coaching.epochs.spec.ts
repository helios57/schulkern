import { GrpcStatus } from 'nggorpc';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  coachingSettings,
  coachingWorld,
  saveAppointment,
  withoutLernzeit,
  weekly,
  windowOf,
} from '../../fixtures/coaching-appointments';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { gridId, setUpGrids } from '../../fixtures/grids';
import { signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraAccepts, noraWithHerPlan, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { NORA } from '../../fixtures/coach';
import { noticeCount } from '../../fixtures/weekplans';
import { showEpoch2, studentIds, weekCell } from '../../fixtures/week';

// UJ-15.S49, E36: coaching in the family's week and in the week plan PDF (slice 2F.9d, feature epochs, boards MyWeek, WeekPlanPdf and
// CoachPlans; REQ-CUST-ACAD-054, REQ-CUST-ACAD-023). Settings as in UJ-17.S90; Lukas Meier (UP-04) is Nora's coach; Mirjam is UP-01.

const MIRJAM = 'mirjam@example.ch';

test.describe('UJ-15 coaching in the week and in the week plan PDF', () => {
  test('Nora and her mother see the card Coaching in Meine Woche, the PDF too, without WS; opening sends no notice @UJ-15.S49 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const set = await withRpc(page, server, async (admin) => {
      const world = await plannerWorld(admin);
      await setUpGrids(admin);
      await coachingSettings(admin);
      await withoutLernzeit(admin, world);
      return { world, ids: await studentIds(admin) };
    });
    const nora = await newPage();
    await noraWithHerPlan(page, nora, server, mail, set.world);
    await showEpoch2(nora);
    const summary = await nora.getByTestId('week.summary').textContent();
    const before = pdfLines(await bytesOf(await downloadOf(nora, () => nora.getByTestId('week.pdf').click())));

    // Lukas enters the appointment for Nora alone on Tue W3, from 2026-10-20, with the note.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const rpc = await rawRpc(lukas.request, server.url);
    try {
      const standard = await withRpc(page, server, async (admin) => ({
        grid: await gridId(admin, seed.grids.defaultName),
        window: await windowOf(admin, 2, '11:00'),
      }));
      await saveAppointment(
        rpc,
        weekly(set.ids.get(NORA.name)!, standard.grid, 2, standard.window, [2026, 10, 20], 'Gruppenraum'),
      );
    } finally {
      rpc.close();
    }
    await server.quiesce();
    const mirjam = await newPage();
    await signInByLink(mirjam, server, mail, MIRJAM);
    const counts = [await noticeCount(nora, server), await noticeCount(mirjam, server)];

    await nora.goto('/');
    await showEpoch2(nora);
    const card = weekCell(nora, 2, 3).getByTestId('coaching.card');
    await expect(card).toHaveText('Coaching · Lukas Meier · Gruppenraum');
    // The fixed block Coaching on Wednesday and Friday stays; no sum changes.
    await expect(nora.getByTestId('week.cell.fixed').filter({ hasText: 'Coaching' })).toHaveCount(2);
    await expect(nora.getByTestId('week.summary')).toHaveText(summary!);
    await shot('UJ-15.S49', 'MyWeek', nora);
    await mirjam.goto('/');
    await mirjam.getByTestId('week.child').filter({ hasText: NORA.firstName }).click();
    await showEpoch2(mirjam);
    await expect(weekCell(mirjam, 2, 3).getByTestId('coaching.card')).toHaveText(
      'Coaching · Lukas Meier · Gruppenraum',
    );
    await shot('UJ-15.S49', 'MyWeek', mirjam);

    // The PDF shows the card without WS and the same total.
    const after = pdfLines(await bytesOf(await downloadOf(nora, () => nora.getByTestId('week.pdf').click())));
    expect(after.some((l) => l.includes('Gruppenraum'))).toBe(true);
    expect(after.some((l) => l.includes('Coaching') && l.includes('WS'))).toBe(false);
    const totals = (lines: string[]) => lines.filter((l) => /\d WS/.test(l));
    expect(totals(after)).toEqual(totals(before));
    await shot('UJ-15.S49', 'WeekPlanPdf', nora);

    // Opening the week and downloading the PDF sent nothing.
    await server.quiesce();
    expect([await noticeCount(nora, server), await noticeCount(mirjam, server)]).toEqual(counts);
  });

  test('Coaching-Termine off: the fixed block stays, no Coaching eintragen, the call answers coaching_off @UJ-15.E36', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set('2026-10-20T09:00:00+02:00');
    await server.quiesce();
    await useSession(page, 'karin');
    const world = await withRpc(page, server, (admin) => coachingWorld(admin, { settings: false }));
    const standard = await withRpc(page, server, async (admin) => ({
      grid: await gridId(admin, seed.grids.defaultName),
      window: await windowOf(admin, 2, '11:00'),
    }));
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const count = await noticeCount(nora, server);

    await showEpoch2(nora);
    await expect(nora.getByTestId('week.cell.fixed').filter({ hasText: 'Coaching' })).toHaveCount(2);
    await expect(nora.getByTestId('week.grid')).toBeVisible();
    await expect(nora.getByTestId('coaching.card')).toHaveCount(0);
    await shot('UJ-15.E36', 'MyWeek', nora);
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    await expect(lukas.getByTestId('coach.detail')).toBeVisible();
    await expect(lukas.getByTestId('coach.detail.name')).toHaveText(NORA.name);
    await expect(lukas.getByTestId('coach.detail.ws')).toBeVisible();
    await expect(lukas.getByTestId('coaching.add')).toHaveCount(0);
    await shot('UJ-15.E36', 'CoachPlans', lukas);

    const rpc = await rawRpc(lukas.request, server.url);
    try {
      const refused = await saveAppointment(
        rpc,
        weekly(world.nora, standard.grid, 2, standard.window, [2026, 10, 27]),
      ).then(
        () => undefined,
        (error: { code?: number; message?: string }) => error,
      );
      expect(refused?.code).toBe(GrpcStatus.FAILED_PRECONDITION);
      expect(refused?.message).toContain('coaching_off');
    } finally {
      rpc.close();
    }
    await server.quiesce();
    expect(await noticeCount(nora, server)).toBe(count);
  });
});

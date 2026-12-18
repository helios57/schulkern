import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { loginStudents, windowCloses } from '../../fixtures/enrol-admin';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { withRpc } from '../../fixtures/catalog';
import { createModule, epochOf, moveWindow, myPlan, offer } from '../../fixtures/warnings';
import { enrolAllFor, studentIds } from '../../fixtures/week';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-17.E17: a full offering without alternatives (slice 2C.10, feature epochs, boards Enrolments and
// CoachPlans). Schulband (Miriam Hofer, Thu W1, max. 9) has 10 requests and no alternative; the window closes
// on 09.10. at 18:00. Which student waits is the lottery's, so the test reads her from the offering page.

test.describe('UJ-17 a full offering without alternatives', () => {
  test('9 are confirmed, the tenth is waitlisted, moved nowhere and listed for her coach @UJ-17.E17', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    let band: string;
    let epoch: string;
    try {
      const world = await plannerWorld(admin);
      epoch = world.epoch;
      band = await offer(
        admin,
        await createModule(admin, 'Schulband', 'Musik', ModuleKind.MODULE_KIND_GUIDED, 10),
        'Miriam Hofer',
        { epochId: (await epochOf(admin, 2)).id, weekday: 4, firstWindow: 1, lastWindow: 1, maxParticipants: 9 },
      );
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      const ids = await studentIds(admin);
      const askers = loginStudents().slice(0, 10);
      await enrolAllFor(
        admin,
        askers.map((s) => [ids.get(s.name)!, band] as const),
      );
    } finally {
      admin.close();
    }
    await windowCloses(server);

    // The overview: 9 places taken, 1 on the waitlist.
    await page.goto(`/modules/enrolments?epoch=${epoch}`);
    const card = page.getByTestId('enrolments.offering').filter({ hasText: 'Schulband' });
    await expect(card.getByTestId('enrolments.offering.state')).toHaveText('9 Plätze vergeben · 1 auf der Warteliste');
    await expect(card.getByTestId('enrolments.offering.count')).toHaveText('9 / 9');
    await shot('UJ-17.E17', 'Enrolments');
    await card.getByTestId('enrolments.offering.title').click();
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(9);
    const wait = page.getByTestId('offeringDetail.waitlist.row');
    await expect(wait).toHaveCount(1);
    await expect(wait.getByTestId('offeringDetail.waitlist.outcome')).toHaveText('Warteliste · an Coach');
    await expect(page.getByTestId('offeringDetail.drawStatus')).toHaveText(
      '9 bestätigt, 1 beim Coach. Alle sind informiert.',
    );
    const name = (await wait.getByTestId('offeringDetail.waitlist.name').innerText()).trim();
    const student = loginStudents().find((s) => s.name === name)!;

    // She is moved nowhere: her plan holds only the waitlisted Schulband.
    const own = await newPage();
    await signIn(own, server, mail, student.email);
    await own.goto('/plan');
    const cellOf = own.locator('[data-e2e="plan.cell"][data-day="4"][data-window="1"]');
    const day = own.getByTestId('plan.day').nth(3);
    await clickIfNarrow(day);
    await expect(
      cellOf.getByTestId('plan.option').filter({ hasText: 'Schulband' }).getByTestId('plan.option.chip'),
    ).toHaveText('Warteliste');
    const held = await withRpc(own, server, (rpc) => myPlan(rpc));
    expect(held.enrolments.map((e) => [e.offeringId, e.status])).toEqual([[band, 4]]);

    // Her coach has the unplaced student on the list and in her plan.
    const coach = await newPage();
    if (student.coach === seed.people.lukas.name) await useSession(coach, 'lukas');
    else await signIn(coach, server, mail, seed.roster.staff.find((s) => s.name === student.coach)!.email);
    await coach.goto('/notifications');
    await expect(coach.getByTestId('notifications.entry.what').filter({ hasText: 'keinen Ersatz' })).toHaveText([
      `${student.name} hat bei der Ziehung keinen Platz in «Schulband» bekommen und keinen Ersatz.`,
    ]);
    await coach.goto('/coachees');
    await coach.getByTestId('coach.row').filter({ hasText: student.name }).click();
    await expect(
      coach.getByTestId('coach.cell.slot').filter({ hasText: 'Schulband' }).getByTestId('coach.cell.state'),
    ).toHaveText('Warteliste');
    await shot('UJ-17.E17', 'CoachPlans', coach);
  });
});

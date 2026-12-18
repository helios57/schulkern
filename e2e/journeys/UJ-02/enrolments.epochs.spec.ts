import { expect, test } from '../../fixtures';
import { askedForRobotik, loginStudents, windowCloses } from '../../fixtures/enrol-admin';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { moveWindow } from '../../fixtures/warnings';
import { enrolAllFor, studentIds } from '../../fixtures/week';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-02.S9: the draw runs by itself at window close (slice 2B.6, feature epochs, boards Enrolments and
// OfferingDetail). Eleven students ask for Robotik-Labor (max. 8); the window closes on 09.10. at 18:00 and
// nobody starts anything. The school admin sees the result in the overview, the offering page shows the
// time of the draw and the trail holds one row for it.

test.describe('UJ-02 the office sees the draw', () => {
  test('the overview reads 8 Plätze vergeben, the offering shows the draw, one audit row @UJ-02.S9', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    // The eleven only ask for a place; this journey judges what the office sees, so they sign in by link at the same time.
    const { world } = await askedForRobotik(page, newPage, server, mail, undefined, { byLink: true });
    await windowCloses(server);

    await page.goto(`/modules/enrolments?epoch=${world.epoch}`);
    await expect(page.getByTestId('enrolments.title')).toHaveText('Einschreibungen Epoche 2');
    const card = page.getByTestId('enrolments.offering').filter({ hasText: 'Robotik-Labor' });
    await expect(card.getByTestId('enrolments.offering.state')).toHaveText('8 Plätze vergeben · 3 auf der Warteliste');
    await expect(card.getByTestId('enrolments.offering.count')).toHaveText('8 / 8');
    await shot('UJ-02.S9', 'Enrolments');

    // The offering page: the time of the draw, 8 confirmed and the 3 waiting in lottery order.
    await card.getByTestId('enrolments.offering.title').click();
    await expect(page.getByTestId('offeringDetail.drawn')).toHaveText('09.10.2026, 18:00 · automatisch');
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('8 / 8');
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(8);
    await expect(page.getByTestId('offeringDetail.waitlist.row')).toHaveCount(3);
    await shot('UJ-02.S9', 'OfferingDetail');

    // One audit row for the draw of the offering: the offering and the counts, no actor.
    await page.goto('/audit');
    const row = page.getByTestId('audit.row').filter({ hasText: 'Robotik-Labor' });
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('audit.action.chip')).toHaveText('Ziehung');
    await expect(row.getByTestId('audit.change')).toHaveText(
      'Ziehung «Robotik-Labor»: 8 Plätze vergeben, 3 auf der Warteliste (11 Anfragen)',
    );
  });
});

// UJ-02.S15: a limited offering with enough places needs no lottery (slice 2C.9, boards Enrolments and
// TeacherModule). Eleven students ask for a place in Holzwerkstatt II (max. 12); the window closes on 09.10. at
// 18:00. Lukas Meier (UP-04) teaches it.

test.describe('UJ-02 enough places', () => {
  test('11 requests for 12 places: all confirmed at window close, Reicht für alle, 11 von 12 on the list @UJ-02.S15', async ({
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
    let world: Awaited<ReturnType<typeof plannerWorld>>;
    try {
      world = await plannerWorld(admin);
      // Saving the epoch queues the draw for the close of its window (Fri 09.10., 18:00).
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      const ids = await studentIds(admin);
      await enrolAllFor(
        admin,
        loginStudents()
          .slice(0, 11)
          .map((s) => [ids.get(s.name)!, world.offerings['holz']!] as const),
      );
    } finally {
      admin.close();
    }
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(`/modules/offering/${world.offerings['holz']!}`);
    await expect(lukas.getByTestId('tm.places')).toHaveText('0 von 12');
    // Before the close the overview says the places are enough for all 11 requests.
    await page.goto(`/modules/enrolments?epoch=${world.epoch}`);
    const holz = page.getByTestId('enrolments.offering').filter({ hasText: 'Holzwerkstatt II' });
    await expect(holz.getByTestId('enrolments.offering.state')).toHaveText('Reicht für alle');
    await expect(holz.getByTestId('enrolments.offering.count')).toHaveText('11 / 12');
    await windowCloses(server);

    // At the close all 11 are confirmed without a lottery and nobody waits: the overview still reads
    // Reicht für alle (no draw happened), the teacher's list follows live.
    await expect(holz.getByTestId('enrolments.offering.state')).toHaveText('Reicht für alle');
    await expect(holz.getByTestId('enrolments.offering.count')).toHaveText('11 / 12');
    await shot('UJ-02.S15', 'Enrolments');
    await expect(lukas.getByTestId('tm.places')).toHaveText('11 von 12');
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(11);
    await expect(lukas.getByTestId('tm.asking')).toHaveCount(0);
    await shot('UJ-02.S15', 'TeacherModule', lukas);

    // The offering page: 11 confirmed, an empty waitlist and no time of a draw.
    await holz.getByTestId('enrolments.offering.title').click();
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('11 / 12');
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(11);
    await expect(page.getByTestId('offeringDetail.waitlistEmpty')).toHaveText('Die Warteliste ist leer.');
    await expect(page.getByTestId('offeringDetail.drawn')).toHaveCount(0);
    // The places are settled without a draw, and a free place has no waitlist: no button to waitlist a student.
    await expect(page.getByTestId('offeringDetail.notFull')).toHaveText('Es sind noch Plätze frei (11 / 12).');
    await expect(page.getByTestId('offeringDetail.addWaitlist')).toHaveCount(0);

    // A student's planner reads Bestätigt for her place.
    const student = loginStudents()[0]!;
    const own = await newPage();
    await signIn(own, server, mail, student.email);
    await own.goto('/plan');
    const day = own.getByTestId('plan.day').nth(1);
    await clickIfNarrow(day);
    await expect(
      own
        .locator('[data-e2e="plan.cell"][data-day="2"][data-window="4"]')
        .getByTestId('plan.option')
        .filter({ hasText: 'Holzwerkstatt II' })
        .getByTestId('plan.option.chip'),
    ).toHaveText('Bestätigt');

    // No draw happened, so there is no audit row for it.
    await page.goto('/audit');
    await expect(page.getByTestId('audit.action.chip').filter({ hasText: 'Ziehung' })).toHaveCount(0);
  });
});

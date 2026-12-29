import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { noticeTexts, openNotices } from '../../fixtures/decide';
import { askedForRobotik, loginStudents, windowCloses } from '../../fixtures/enrol-admin';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, searchWorld } from '../../fixtures/planner';
import { enrolmentIn, removeAsCoach } from '../../fixtures/requests';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { enrolAllFor, studentIds } from '../../fixtures/week';

// UJ-17.S41 (slice 2D.5): a place the coach frees after the draw goes to the first on the waitlist.
// UJ-17.S45 (slice 2D.4): the school admin enrols a student over the maximum of a full offering with a reason (ADR-23). Robotik-Labor
// (Simon Hunziker, max. 8) is full after the draw. The day is the window's close, Fri 2026-10-09 18:00.

const simon = seed.roster.staff.find((s) => s.name === 'Simon Hunziker')!;

test.describe('UJ-17 places after the draw', () => {
  test('Karin enrols Lara over the maximum of the full Robotik-Labor with a reason; Simon Hunziker sees it live, her coach is told, one audit row @UJ-17.S45 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const simonPage = await newPage();
    await signIn(simonPage, server, mail, simon.email);
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    let robotik: string;
    let lara: string;
    try {
      robotik = (await searchWorld(admin)).offerings['robotik']!;
      // Saving the epoch queues the draw for the close of its window (Fri 09.10., 18:00).
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      const ids = await studentIds(admin);
      lara = ids.get('Lara Wenger')!;
      const eight = seed.roster.students
        .filter((s) => s.status === 'ACTIVE' && s.name !== 'Lara Wenger' && ids.has(s.name))
        .slice(0, 8);
      expect(eight).toHaveLength(8);
      await enrolAllFor(
        admin,
        eight.map((s) => [ids.get(s.name)!, robotik] as const),
      );
    } finally {
      admin.close();
    }
    await windowCloses(server);
    await simonPage.goto(`/modules/offering/${robotik}`);
    await expect(simonPage.getByTestId('tm.places')).toHaveText('8 von 8');

    // The card of the full offering, for Lara: the warning, and the reason is required.
    await page.goto(`/plan?student=${lara}`);
    await page.getByTestId('plan.nav.search').click();
    await page.getByTestId('browse.q').fill('Robotik-Labor');
    await page.getByTestId('browse.chip.free').click(); // also what she holds
    await expect(page.getByTestId('browse.chip.free')).toHaveAttribute('aria-pressed', 'false');
    const card = page.getByTestId('browse.card').filter({ hasText: 'Robotik-Labor' });
    await card.getByTestId('browse.card.act').click();
    await expect(page.getByTestId('plan.override.warning')).toHaveText(['Das Angebot ist voll (8 / 8).']);
    await page.getByTestId('plan.override.confirm').click();
    await expect(page.getByTestId('plan.override.reason.error')).toHaveText('Bitte eine Begründung angeben.');
    await shot('UJ-17.S45', 'Browse');
    await page.getByTestId('plan.override.reason').fill('Simon Hunziker ist einverstanden');
    await page.getByTestId('plan.override.confirm').click();
    await expect(page.getByTestId('plan.override.sheet')).toHaveCount(0);
    await expect(card.getByTestId('browse.card.state')).toHaveText('Eingeschrieben');

    // Live for Simon Hunziker; he and Lara's coach have the notice of an enrolment by staff; one audit row.
    await expect(simonPage.getByTestId('tm.places')).toHaveText('9 / 8');
    await shot('UJ-17.S45', 'TeacherModule', simonPage);
    const text = 'Lara Wenger ist über das Maximum in «Robotik-Labor» eingeschrieben worden.';
    expect(await noticeTexts(simonPage)).toContain(text);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    expect(await noticeTexts(lukas)).toContain(text);
    await page.goto('/audit');
    const audit = page.getByTestId('audit.row').filter({
      has: page.getByTestId('audit.reason').getByText('Simon Hunziker ist einverstanden', { exact: true }),
    });
    await expect(audit).toHaveCount(1);
    await expect(audit.getByTestId('audit.actor')).toHaveText('Karin Tobler');
    await expect(audit.getByTestId('audit.action.chip')).toHaveText('Ausnahme');
    await expect(audit.getByTestId('audit.change')).toContainText('Robotik-Labor');
  });

  test('a place the coach frees promotes the first on the waitlist in the same step: she sees it live, the waitlist moves up, the coach who freed it is not told @UJ-17.S41', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    // The teacher of the offering and the coaches of the eleven sign in first: the offerings made below send them notices,
    // and the sign-in link must be their only new mail.
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const staffPages = new Map<string, Page>();
    for (const name of new Set([
      'Simon Hunziker',
      ...loginStudents()
        .slice(0, 11)
        .map((s) => s.coach || s.classTeacher),
    ])) {
      const staffPage = await newPage();
      // Lukas Meier is a persona with a session of the run's template.
      if (name === 'Lukas Meier') await useSession(staffPage, 'lukas');
      else await signIn(staffPage, server, mail, seed.roster.staff.find((s) => s.name === name)!.email);
      staffPages.set(name, staffPage);
    }
    // Everyone signs in with the link alone before anything is sent that could land between a mail count and a link.
    const { world, asked } = await askedForRobotik(page, newPage, server, mail, undefined, { byLink: true });
    await windowCloses(server);
    // Three days have passed since the sign-ins: a page load renews a session before a raw client asks for a ticket.
    await useSession(page, 'karin');
    const robotik = world.offerings['robotik']!;
    await page.goto(`/modules/offerings/${robotik}`);
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('8 / 8');
    const waiting = (await page.getByTestId('offeringDetail.waitlist.name').allInnerTexts()).map((n) => n.trim());
    expect(waiting).toHaveLength(3);
    const first = asked.find((a) => a.student.name === waiting[0])!;
    const leaving = asked.find((a) => !waiting.includes(a.student.name))!;
    await first.page.goto('/plan');
    const option = (title: string) =>
      first.page
        .locator('[data-e2e="plan.cell"][data-day="2"][data-window="4"]')
        .getByTestId('plan.option')
        .filter({ has: first.page.getByTestId('plan.option.title').getByText(title, { exact: true }) });
    await expect(option('Robotik-Labor').getByTestId('plan.option.chip')).toHaveText('Warteliste');
    await server.quiesce();
    const draws = async () =>
      (await mail.to(first.student.email)).filter((m) => m.text.includes('Ergebnis der Ziehung')).length;
    const before = await draws();

    // The coach of a confirmed student removes her after the window with a reason.
    await leaving.page.goto('/');
    const held = (await enrolmentIn(leaving.page, server, '', robotik))!;
    const coachName = leaving.student.coach || leaving.student.classTeacher;
    const coachPage = staffPages.get(coachName)!;
    await coachPage.goto('/');
    const admin = await rawRpc(page.request, server.url);
    const ids = await studentIds(admin).finally(() => admin.close());
    await removeAsCoach(coachPage, server, ids.get(leaving.student.name)!, held.id, 'Im Coaching besprochen');

    // The first on the waitlist is confirmed and sees it live; the waitlist moves up by one.
    await expect(option('Robotik-Labor').getByTestId('plan.option.chip')).toHaveText('Bestätigt');
    await shot('UJ-17.S41', 'MyWeek', first.page);
    await page.goto(`/modules/offerings/${robotik}`);
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('8 / 8');
    await expect(page.getByTestId('offeringDetail.waitlist.name')).toHaveText(waiting.slice(1));
    await shot('UJ-17.S41', 'OfferingDetail');
    expect((await noticeTexts(first.page)).filter((t) => t.includes('nachgerückt'))).toEqual([
      'Du bist von der Warteliste in «Robotik-Labor» nachgerückt.',
    ]);
    await server.quiesce();
    expect(await draws()).toBe(before + 1);
    // The teacher of the offering is told; the coach who freed the place is not.
    expect((await noticeTexts(staffPages.get('Simon Hunziker')!)).filter((x) => x.includes('nachgerückt'))).toEqual([
      `${first.student.name} ist von der Warteliste in «Robotik-Labor» nachgerückt.`,
    ]);
    if (coachName !== 'Simon Hunziker') {
      await openNotices(coachPage);
      await expect(coachPage.getByTestId('notifications.entry.what').filter({ hasText: 'nachgerückt' })).toHaveCount(0);
    }
  });
});

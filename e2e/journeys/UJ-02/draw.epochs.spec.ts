import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { openNotices } from '../../fixtures/decide';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, searchWorld } from '../../fixtures/planner';
import { askFor } from '../../fixtures/places';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moduleId, moveWindow, offer } from '../../fixtures/warnings';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-02.S16: the draw at the close of the window (slice 2B.5, feature epochs, boards Planner and
// Notifications). Eleven students ask for a place in Robotik-Labor (max. 8); Töpfern
// (no maximum) is at the same time; each has the planner open. At 2026-10-09 18:00 the job draws, nobody starts
// anything. Which of the eleven wait is the lottery's, so the test reads it from the plans: Olivia stands for
// the first waitlisted student, Valentin for the first confirmed one.

/** The cell of the planner at Tue W4 and a choice of it by its exact title. */
const tuesday = (page: Page) => page.locator('[data-e2e="plan.cell"][data-day="2"][data-window="4"]');
const option = (page: Page, title: string) =>
  tuesday(page)
    .getByTestId('plan.option')
    .filter({ has: page.getByTestId('plan.option.title').getByText(title, { exact: true }) });

test.describe('UJ-02 the draw', () => {
  test('three are waitlisted, everyone and the coaches learn the result, and the office enrols one of them in Töpfern @UJ-02.S16', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let world: Awaited<ReturnType<typeof searchWorld>>;
    let toepfern: string;
    try {
      world = await searchWorld(admin);
      toepfern = await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', {
        epochId: world.epoch,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 4,
      });
      // Saving the epoch queues the draw for the closing of its window (Fri 09.10., 18:00).
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
    } finally {
      admin.close();
    }

    // Eleven students ask for Robotik-Labor and open their planner.
    const named = ['Olivia Nyffeler', 'Valentin Sigrist'].map((n) => seed.roster.students.find((s) => s.name === n)!);
    const others = seed.roster.students
      .filter((s) => s.email && !s.persona && s.status === 'ACTIVE' && !named.includes(s))
      .slice(0, 9);
    const students = [...named, ...others];
    // First every student asks (API calls only), then the planners open four at a time: eleven pages
    // loading at once overload a slow CI runner.
    const pages = new Map<string, Page>();
    await Promise.all(
      students.map(async (student) => {
        const page = await newPage();
        await signInByLink(page, server, mail, student.email);
        await askFor(page, server, world.offerings['robotik']!);
        pages.set(student.email, page);
      }),
    );
    for (let i = 0; i < students.length; i += 4) {
      await Promise.all(
        students.slice(i, i + 4).map(async (student) => {
          const page = pages.get(student.email)!;
          await page.goto('/plan');
          await expect(page.getByTestId('plan.grid')).toBeVisible();
          await expect(option(page, 'Robotik-Labor').getByTestId('plan.option.chip')).toHaveText('Platz angefragt');
        }),
      );
    }
    // Nobody starts anything: the window closes and the job draws.
    await server.clock.set('2026-10-09T17:59:00+02:00');
    await server.quiesce();
    await expect(option(pages.get(students[0]!.email)!, 'Robotik-Labor').getByTestId('plan.option.chip')).toHaveText(
      'Platz angefragt',
    );
    await server.clock.set('2026-10-09T18:00:00+02:00');
    await server.quiesce();

    // 8 confirmed, 3 waitlisted: every open planner shows the result live, without a reload; nobody is
    // enrolled anywhere else.
    const result = new Map<string, string>();
    for (const student of students) {
      const chip = option(pages.get(student.email)!, 'Robotik-Labor').getByTestId('plan.option.chip');
      await expect(chip).toHaveText(/^(Bestätigt|Warteliste)$/);
      result.set(student.email, await chip.innerText());
    }
    const waitlisted = students.filter((s) => result.get(s.email) === 'Warteliste');
    expect(students.filter((s) => result.get(s.email) === 'Bestätigt')).toHaveLength(8);
    expect(waitlisted).toHaveLength(3);
    for (const student of students) {
      const page = pages.get(student.email)!;
      await expect(option(page, 'Töpfern')).toHaveAttribute('aria-checked', 'false');
    }

    // The office enrols one of them in Töpfern: she holds it live in Tue W4 and stays on the waitlist.
    const olivia = waitlisted[0]!;
    const valentin = students.find((s) => result.get(s.email) === 'Bestätigt')!;
    const oliviaPage = pages.get(olivia.email)!;
    const valentinPage = pages.get(valentin.email)!;
    await withRpc(office, server, async (rpc) => {
      const ids = await studentIds(rpc);
      expect(await enrolFor(rpc, ids.get(olivia.name)!, toepfern)).toBe(3);
    });
    await server.quiesce();
    await expect(option(oliviaPage, 'Töpfern')).toHaveAttribute('aria-checked', 'true');
    await expect(option(oliviaPage, 'Töpfern').getByTestId('plan.option.waitlist')).toHaveText(
      'Warteliste Robotik-Labor',
    );
    await expect(option(oliviaPage, 'Robotik-Labor')).toHaveAttribute('aria-checked', 'false');
    await expect(option(oliviaPage, 'Robotik-Labor').getByTestId('plan.option.chip')).toHaveText('Warteliste');
    await expect(option(oliviaPage, 'Töpfern').getByTestId('plan.option.doubled')).toHaveCount(0);
    await shot('UJ-02.S16', 'Planner', oliviaPage);
    await expect(option(valentinPage, 'Robotik-Labor')).toHaveAttribute('aria-checked', 'true');
    await expect(option(valentinPage, 'Robotik-Labor').getByTestId('plan.option.chip')).toHaveText('Bestätigt');
    await shot('UJ-02.S16', 'Planner', valentinPage);

    // Each of the eleven has the result in her list and the neutral email, which names neither module.
    await oliviaPage.getByTestId('shell.bell').click();
    await expect(oliviaPage.getByTestId('notifications.entry').filter({ hasText: 'Ziehung' })).toHaveCount(1);
    await shot('UJ-02.S16', 'Notifications', oliviaPage);
    await valentinPage.getByTestId('shell.bell').click();
    await expect(valentinPage.getByTestId('notifications.entry.what')).toContainText([
      'Du hast bei der Ziehung einen Platz in «Robotik-Labor» bekommen.',
    ]);
    await expect(oliviaPage.getByTestId('notifications.entry.what')).toContainText([
      'Du bist bei der Ziehung auf der Warteliste von «Robotik-Labor».',
    ]);
    const subject = `Neue Mitteilung von ${seed.school.name}`;
    await Promise.all(
      students.map(async (student) => {
        const notices = (await mail.to(student.email)).filter((m) => m.subject === subject);
        expect(notices.length, student.name).toBeGreaterThan(0);
        for (const m of notices) expect(m.text).not.toMatch(/Robotik|Töpfern/);
      }),
    );

    // The offering page marks each of the three as the coach's and sums up the draw.
    await office.goto(`/modules/enrolments?epoch=${world.epoch}`);
    await office
      .getByTestId('enrolments.offering')
      .filter({ hasText: 'Robotik-Labor' })
      .getByTestId('enrolments.offering.title')
      .click();
    await expect(office.getByTestId('offeringDetail.waitlist.outcome')).toHaveText([
      'Warteliste · an Coach',
      'Warteliste · an Coach',
      'Warteliste · an Coach',
    ]);
    await expect(office.getByTestId('offeringDetail.drawStatus')).toHaveText(
      '8 bestätigt, 3 beim Coach. Alle sind informiert.',
    );

    // The coach of each of the three is told.
    const coach = await newPage();
    if (olivia.coach === seed.people.lukas.name) await useSession(coach, 'lukas');
    else await signIn(coach, server, mail, seed.roster.staff.find((s) => s.name === olivia.coach)!.email);
    await openNotices(coach);
    await expect(
      coach.getByTestId('notifications.entry.what').filter({ hasText: `${olivia.name} hat bei der Ziehung` }),
    ).toHaveText([`${olivia.name} hat bei der Ziehung keinen Platz in «Robotik-Labor» bekommen.`]);
  });
});

import type { Locator, Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { NORA } from '../../fixtures/coach';
import { card, notices } from '../../fixtures/decide';
import { loginStudents } from '../../fixtures/enrol-admin';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, eightRequests, noraWithHerPlan, openOffering, searchWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { epochOf, moduleId, moveWindow, offer, setRules } from '../../fixtures/warnings';
import { enrolAllFor, studentIds } from '../../fixtures/week';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-15.S28, S29, S22: trial participation (slices 2B.8, 2C.9 and 2F.8, feature epochs, boards OfferingInfo, Planner,
// CoachPlans and TeacherModule) and a prerequisite met by an earlier epoch. The offerings are written through the domain services by the
// school admin (fixtures/planner.ts). The day is the journey's, 2026-10-06, unless a step says otherwise.
// A trial takes effect at once (REQ-CUST-ACAD-021): nobody decides it, the coach decides after the plan is confirmed (UJ-16.S46).

/** The cell of the planner at a weekday and window, and a choice of it by its exact title. */
const cell = (page: Page, day: number, window: number) =>
  page.locator(`[data-e2e="plan.cell"][data-day="${day}"][data-window="${window}"]`);
const option = (c: Locator, title: string) =>
  c
    .getByTestId('plan.option')
    .filter({ has: c.page().getByTestId('plan.option.title').getByText(title, { exact: true }) });

/** Shows a weekday: below 900 px through its tab, from there the whole week is visible. */
async function showDay(page: Page, weekday: number): Promise<void> {
  const tab = page.getByTestId('plan.day').nth(weekday - 1);
  await clickIfNarrow(tab);
}

test.describe('UJ-15 trial participation', () => {
  test('Nora tries Handarbeit: saved at once as Schnuppern, 19 WS + 1 WS Schnuppern, 8 von 10 angefragt, nobody decides and nobody is told @UJ-15.S28 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    // Ruth Ammann signs in first: the offerings made below send her notices, and the sign-in link must be her only new mail.
    const ruth = await newPage();
    await signIn(ruth, server, mail, seed.roster.staff.find((s) => s.name === 'Ruth Ammann')!.email);
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let world: Awaited<ReturnType<typeof searchWorld>>;
    try {
      world = await searchWorld(admin);
      // Eight other students ask for a place in Handarbeit (max. 10).
      const ids = await studentIds(admin);
      await enrolAllFor(
        admin,
        loginStudents()
          .slice(0, 8)
          .map((s) => [ids.get(s.name)!, world.offerings['handarbeit']!] as const),
      );
    } finally {
      admin.close();
    }
    const handarbeit = world.offerings['handarbeit']!;
    const [lukas, mirjam] = await Promise.all([newPage(), newPage()]);
    await Promise.all([
      noraWithHerPlan(office, page, server, mail, world),
      useSession(lukas, 'lukas'),
      signInByLink(mirjam, server, mail, seed.people.mirjam.email),
    ]);
    await mirjam.goto('/plan');
    await mirjam.getByTestId('plan.child').filter({ hasText: 'Nora' }).click();
    await showDay(mirjam, 2);
    await server.quiesce();
    const before = {
      nora: (await notices(mail, seed.people.nora.email)).length,
      mirjam: (await notices(mail, seed.people.mirjam.email)).length,
    };

    // Before the tap the page says what a trial is; the tap saves at once, with no sheet and no decision.
    await openOffering(page, handarbeit);
    await expect(page.getByTestId('info.trial.help')).toHaveText(
      'Schnuppern gilt sofort und zählt noch keine Wochenstunden. Nach der ersten Woche der Epoche wirst du definitiv eingeschrieben oder ausgeschrieben.',
    );
    await shot('UJ-15.S28', 'OfferingInfo');
    await page.getByTestId('info.trial').click();
    await expect(page.getByTestId('info.state')).toHaveText('Schnuppern');
    await expect(page.getByTestId('plan.sheet')).toHaveCount(0);
    await expect(page.getByTestId('info.places.big')).toHaveText('8 von 10 angefragt');

    // Live for her mother, and on the participant list of the teacher with the mark; no card waits for anybody.
    await expect(option(cell(mirjam, 2, 3), 'Handarbeit').getByTestId('plan.option.chip')).toHaveText('Schnuppern');
    await expect(card(lukas, NORA.name)).toHaveCount(0);
    await expect(card(ruth, NORA.name)).toHaveCount(0);
    await page.getByTestId('info.toPlan').click();
    await showDay(page, 2);
    await expect(option(cell(page, 2, 3), 'Handarbeit')).toHaveAttribute('aria-checked', 'true');
    await expect(option(cell(page, 2, 3), 'Handarbeit').getByTestId('plan.option.chip')).toHaveText('Schnuppern');
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    await expect(page.getByTestId('plan.trialWs')).toHaveText('+ 1 WS Schnuppern');
    await shot('UJ-15.S28', 'Planner');
    await shot('UJ-15.S28', 'CoachPlans', lukas);

    // A trial in an offering without a fixed time counts neither a module nor a WS either: it joins the note beside the total.
    await expect(page.getByTestId('plan.target')).toContainText('13 Module');
    await openOffering(page, world.offerings['lesetagebuch']!);
    await page.getByTestId('info.trial').click();
    await expect(page.getByTestId('info.state')).toHaveText('Schnuppern');
    await page.getByTestId('info.toPlan').click();
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    await expect(page.getByTestId('plan.target')).toContainText('13 Module');
    await expect(page.getByTestId('plan.trialWs')).toHaveText('+ 2 WS Schnuppern');
    // The search list counts the same: the two trials are no modules and no WS, and the note stands beside the total.
    await page.getByTestId('plan.nav.search').click();
    await expect(page.getByTestId('browse.count')).toBeVisible();
    await expect(page.getByTestId('browse.ws')).toHaveText('19');
    await expect(page.getByTestId('browse.target')).toContainText('13 Module');
    await expect(page.getByTestId('browse.trialWs')).toHaveText('+ 2 WS Schnuppern');
    await shot('UJ-15.S28', 'Browse');

    await ruth.goto(`/modules/offering/${handarbeit}`);
    await expect(ruth.getByTestId('tm.participant.name')).toHaveText([NORA.name]);
    await expect(ruth.getByTestId('tm.participant.trial')).toHaveText('Schnuppern');
    await expect(ruth.getByTestId('tm.places')).toHaveText('0 von 10');
    await shot('UJ-15.S28', 'TeacherModule', ruth);

    // Her own change while the window is open tells nobody.
    await server.quiesce();
    expect((await notices(mail, seed.people.nora.email)).length).toBe(before.nora);
    expect((await notices(mail, seed.people.mirjam.email)).length).toBe(before.mirjam);
  });

  test('Definitiv einschreiben: the mark Schnuppern is gone, the place is asked for and the WS count @UJ-15.S29 @phone', async ({
    page,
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
    try {
      world = await searchWorld(admin);
    } finally {
      admin.close();
    }
    await eightRequests(newPage, server, mail, world);
    await noraWithHerPlan(office, page, server, mail, world);
    const handarbeit = world.offerings['handarbeit']!;
    const nora = seed.people.nora.email;
    const mailBefore = (await mail.to(nora)).length;

    // The trial is saved at once and holds no place: the places still read 8 of 10, the meter 19 WS.
    await openOffering(page, handarbeit);
    await page.getByTestId('info.trial').click();
    await expect(page.getByTestId('info.state')).toHaveText('Schnuppern');
    await expect(page.getByTestId('info.regular')).toHaveText('Definitiv einschreiben');
    await expect(page.getByTestId('info.trial.remove')).toHaveText('Ausschreiben');
    await expect(page.getByTestId('info.trial')).toHaveCount(0);
    await expect(page.getByTestId('info.places.big')).toHaveText('8 von 10 angefragt');
    await page.getByTestId('info.toPlan').click();
    await showDay(page, 2);
    await expect(option(cell(page, 2, 3), 'Handarbeit').getByTestId('plan.option.chip')).toHaveText('Schnuppern');
    await expect(page.getByTestId('plan.ws')).toHaveText('19');

    // The action: the mark is gone, the normal rules apply (a place asked for, no decision needed).
    await openOffering(page, handarbeit);
    await shot('UJ-15.S29', 'OfferingInfo');
    await page.getByTestId('info.regular').click();
    await expect(page.getByTestId('info.state')).toHaveText('Platz angefragt');
    await expect(page.getByTestId('info.regular')).toHaveCount(0);
    await expect(page.getByTestId('info.places.big')).toHaveText('9 von 10 angefragt');
    await shot('UJ-15.S29', 'OfferingInfo');

    await page.getByTestId('info.toPlan').click();
    await showDay(page, 2);
    await expect(option(cell(page, 2, 3), 'Handarbeit').getByTestId('plan.option.chip')).toHaveText('Platz angefragt');
    await expect(page.getByTestId('plan.ws')).toHaveText('20');
    await expect(page.getByTestId('plan.trialWs')).toHaveCount(0);
    await shot('UJ-15.S29', 'Planner');

    // The student's own change while the window is open tells nobody.
    await server.quiesce();
    expect((await mail.to(nora)).length).toBe(mailBefore);
  });

  test('a prerequisite met by an earlier epoch: Erfüllt with the epoch, Platz anfragen without a warning @UJ-15.S22', async ({
    page,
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
    let three: string;
    try {
      world = await searchWorld(admin);
      // Saving the epoch queues the draw for the closing of its window (Fri 09.10., 18:00).
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      const holz2 = await moduleId(admin, 'Holzwerkstatt II');
      const holz3 = await moduleId(admin, 'Holzwerkstatt III');
      await setRules(admin, holz3, [{ requires: holz2 }]);
      await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
      three = await offer(admin, holz3, 'Lukas Meier', {
        epochId: (await epochOf(admin, 3)).id,
        weekday: 4,
        firstWindow: 4,
        lastWindow: 5,
        maxParticipants: 8,
      });
    } finally {
      admin.close();
    }
    // Nora asks for Holzwerkstatt II in Epoch 2; the draw at the close of the window confirms her.
    await noraWithHerPlan(office, page, server, mail, world);
    await server.clock.set('2026-10-09T18:00:00+02:00');
    await server.quiesce();

    // In the Epoch 3 window she opens Holzwerkstatt III.
    await server.clock.set('2026-12-01T09:00:00+01:00');
    await server.quiesce();
    // Her session ended with the weeks in between: she signs in again.
    await signIn(page, server, mail, seed.people.nora.email);
    await openOffering(page, three);
    await expect(page.getByTestId('info.title')).toHaveText('Holzwerkstatt III');
    await expect(page.getByTestId('info.rule.text')).toHaveText('Holzwerkstatt II besucht');
    await expect(page.getByTestId('info.rule.met')).toHaveText('Erfüllt');
    await expect(page.getByTestId('info.rule.detail')).toHaveText('In Epoche 2 besucht.');
    await expect(page.getByTestId('info.act')).toHaveText('Platz anfragen');
    await expect(page.getByTestId('info.warnings')).toHaveCount(0);
    await shot('UJ-15.S22', 'OfferingInfo');
  });
});

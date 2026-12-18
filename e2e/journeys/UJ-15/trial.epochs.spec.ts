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

// UJ-15.S29, S22, S28: trial participation (slices 2B.8 and 2C.9, feature epochs, boards OfferingInfo, Planner,
// CoachPlans and TeacherModule) and a prerequisite met by an earlier epoch. The offerings are written through the domain services by the
// school admin (fixtures/planner.ts). The day is the journey's, 2026-10-06, unless a step says otherwise.
// The decision on a trial is slice 2C.2: here the trial is the one Nora asked for and nobody decided yet.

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
  test('Nora asks for a trial in Handarbeit, her coach accepts: Schnuppern in Tue W3, 19 WS, 8 von 10 angefragt, on the list with the mark @UJ-15.S28', async ({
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

    // Before the tap the page says what a trial is; the sheet takes the note; the trial waits.
    await openOffering(page, handarbeit);
    await expect(page.getByTestId('info.trial.help')).toHaveText(
      'Schnuppern zählt keine Wochenstunden und braucht das Einverständnis der Lehrperson oder deines Coachs.',
    );
    await shot('UJ-15.S28', 'OfferingInfo');
    await page.getByTestId('info.trial').click();
    await page.getByTestId('plan.sheet.note').fill('Möchte zwei Wochen reinschauen.');
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(page.getByTestId('info.state')).toHaveText('Schnuppern · wartet auf Entscheid');
    await expect(page.getByTestId('info.places.big')).toHaveText('8 von 10 angefragt');

    // It appears live for her coach (with the note and the trial line), the teacher and her mother.
    for (const who of [lukas, ruth]) {
      const pending = card(who, NORA.name);
      await expect(pending).toHaveCount(1);
      await expect(pending.getByTestId('decide.title')).toContainText('Einschreibung in Handarbeit');
      await expect(pending.getByTestId('decide.note')).toHaveText(
        `Notiz von ${NORA.firstName}: «Möchte zwei Wochen reinschauen.»`,
      );
      await expect(pending.getByTestId('decide.trial')).toHaveText('Schnuppern');
    }
    await expect(option(cell(mirjam, 2, 3), 'Handarbeit').getByTestId('plan.option.chip')).toHaveText(
      'Schnuppern · wartet auf Entscheid',
    );
    await shot('UJ-15.S28', 'CoachPlans', lukas);
    await server.quiesce();
    const before = {
      nora: (await notices(mail, seed.people.nora.email)).length,
      mirjam: (await notices(mail, seed.people.mirjam.email)).length,
    };

    // Her coach accepts.
    await card(lukas, NORA.name).getByTestId('decide.accept').click();
    await expect(card(lukas, NORA.name).getByTestId('decide.state')).toHaveText('Angenommen');
    await expect(card(ruth, NORA.name)).toHaveCount(0);

    // Nora and her mother see the decision live: Handarbeit · Schnuppern in Tue W3, the meter stays at 19 WS, the place count too.
    await expect(page.getByTestId('info.state')).toHaveText('Schnuppern');
    await expect(page.getByTestId('info.places.big')).toHaveText('8 von 10 angefragt');
    await expect(option(cell(mirjam, 2, 3), 'Handarbeit').getByTestId('plan.option.chip')).toHaveText('Schnuppern');
    await page.getByTestId('info.toPlan').click();
    await showDay(page, 2);
    await expect(option(cell(page, 2, 3), 'Handarbeit')).toHaveAttribute('aria-checked', 'true');
    await expect(option(cell(page, 2, 3), 'Handarbeit').getByTestId('plan.option.chip')).toHaveText('Schnuppern');
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    await shot('UJ-15.S28', 'Planner');

    // The participant list of Handarbeit shows her with the mark; the trial holds no place.
    await ruth.goto(`/modules/offering/${handarbeit}`);
    await expect(ruth.getByTestId('tm.participant.name')).toHaveText([NORA.name]);
    await expect(ruth.getByTestId('tm.participant.trial')).toHaveText('Schnuppern');
    await expect(ruth.getByTestId('tm.places')).toHaveText('0 von 10');
    await shot('UJ-15.S28', 'TeacherModule', ruth);

    // The neutral email to Nora and her guardians.
    await server.quiesce();
    expect((await notices(mail, seed.people.nora.email)).length).toBe(before.nora + 1);
    expect((await notices(mail, seed.people.mirjam.email)).length).toBe(before.mirjam + 1);
  });

  test('Regulär einschreiben: the mark Schnuppern is gone, the place is asked for and the WS count @UJ-15.S29', async ({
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

    // The page says what a trial is before the tap; the sheet takes the note and saves a pending trial.
    await openOffering(page, handarbeit);
    await expect(page.getByTestId('info.trial.help')).toHaveText(
      'Schnuppern zählt keine Wochenstunden und braucht das Einverständnis der Lehrperson oder deines Coachs.',
    );
    await page.getByTestId('info.trial').click();
    await page.getByTestId('plan.sheet.note').fill('Möchte zwei Wochen reinschauen.');
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(page.getByTestId('info.state')).toHaveText('Schnuppern · wartet auf Entscheid');
    await expect(page.getByTestId('info.regular')).toHaveText('Regulär einschreiben');
    await expect(page.getByTestId('info.trial')).toHaveCount(0);
    // A trial holds no place: the places still read 8 of 10.
    await expect(page.getByTestId('info.places.big')).toHaveText('8 von 10 angefragt');
    await page.getByTestId('info.toPlan').click();
    await showDay(page, 2);
    await expect(option(cell(page, 2, 3), 'Handarbeit').getByTestId('plan.option.chip')).toHaveText(
      'Schnuppern · wartet auf Entscheid',
    );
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
    const chip = option(cell(page, 2, 3), 'Handarbeit').getByTestId('plan.option.chip');
    await expect(chip).toHaveText('Platz angefragt');
    await expect(page.getByTestId('plan.ws')).toHaveText('20');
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

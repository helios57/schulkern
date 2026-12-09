import type { Locator, Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, eightRequests, noraWithHerPlan, openOffering, searchWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { epochOf, moduleId, moveWindow, offer, setRules } from '../../fixtures/warnings';

// UJ-15.S29, S22: trial participation (slice 2B.8, feature epochs, boards OfferingInfo and Planner) and a
// prerequisite met by an earlier epoch. The offerings are written through the domain services by the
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
  if (await tab.isVisible()) await tab.click();
}

test.describe('UJ-15 trial participation', () => {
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

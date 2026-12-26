import type { Locator, Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, eightRequests, noraAccepts, noraWithHerPlan, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-15.S1, S3, S4, S24: the week planner of a student (slice 2B.1, feature epochs, board Planner).
// Nora (UP-03) holds the plan of UJ-02's fixture table, 13 picks and 19 WS; the offerings are written
// through the domain services by the school admin (fixtures/planner.ts). The day is the journey's,
// 2026-10-06: the Epoch 2 enrolment window is open. On a phone one weekday shows at a time, picked with
// the day tabs; from 900 px the whole week shows and the tabs are hidden.

const plans = PlanServiceDefinition;

/** The window of a weekday (1 Monday) by its position. */
const cell = (page: Page, weekday: number, position: number) =>
  page.locator(`[data-e2e="plan.cell"][data-day="${weekday}"][data-window="${position}"]`);

/** The radio of an offering in a cell, by its title. */
const option = (cellOf: Locator, title: string) =>
  cellOf
    .getByTestId('plan.option')
    .filter({ has: cellOf.page().getByTestId('plan.option.title').getByText(title, { exact: true }) });

/** Shows a weekday: below 900 px through its tab, from there the whole week is visible. */
async function showDay(page: Page, weekday: number): Promise<void> {
  const tab = page.getByTestId('plan.day').nth(weekday - 1);
  await clickIfNarrow(tab);
}

async function openPlanner(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.plan').click();
  await expect(page).toHaveURL('/plan');
}

test.describe('UJ-15 week planner', () => {
  test('Tue W3 lists every offering with Frei lassen last; one choice per window; the meter and the day tab follow @UJ-15.S1 @phone', async ({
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
    const world = await plannerWorld(admin).finally(() => admin.close());
    await eightRequests(newPage, server, mail, world);
    await noraWithHerPlan(office, page, server, mail, world);
    await openPlanner(page);

    // The header names the enrolment deadline and the closing week.
    await expect(page.getByTestId('plan.over')).toContainText('Epoche 2 · 26.10.–18.12.2026');
    await expect(page.getByTestId('plan.window')).toHaveText('Einschreiben bis Fr, 09.10., 18:00');
    await expect(page.getByTestId('plan.closing')).toHaveText('Abschlusswoche 14.–18.12.');
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    await expect(page.getByTestId('plan.state')).toHaveText('Entwurf · gespeichert');

    await showDay(page, 2);
    const w3 = cell(page, 2, 3);
    await expect(w3.getByTestId('plan.option.title')).toHaveText(['Geografie: Alpen · G2', 'Handarbeit', 'Lernzeit']);
    await expect(w3.getByTestId('plan.option.meta')).toHaveText([
      '1,5 WS · Treffpunkt mit Aufträgen',
      '1 WS · Treffpunkt',
      'Blockzeit, ohne WS',
    ]);
    await expect(option(w3, 'Handarbeit').getByTestId('plan.option.limit')).toHaveText('max. 10 · 8 angefragt');
    await expect(w3.getByRole('radio').last()).toHaveText('Frei lassen');
    await expect(w3.getByTestId('plan.free')).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.day').nth(1)).toHaveText('Di 4/5');

    const lernzeit = option(w3, 'Lernzeit');
    const myPlan = async () => {
      const rpc = await rawRpc(page.request, server.url);
      try {
        return (
          await firstValueFrom(rpc.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId: '' }))
        ).plan!;
      } finally {
        rpc.close();
      }
    };
    await lernzeit.click();
    await expect(lernzeit).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.day').nth(1)).toHaveText('Di 5/5');
    expect((await myPlan()).enrolments).toHaveLength(14);

    // Frei lassen removes the pick: the enrolment is gone, the day tab reads 4/5, the meter stays.
    await w3.getByTestId('plan.free').click();
    await expect(w3.getByTestId('plan.free')).toHaveAttribute('aria-checked', 'true');
    await expect(lernzeit).toHaveAttribute('aria-checked', 'false');
    await expect(page.getByTestId('plan.day').nth(1)).toHaveText('Di 4/5');
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    expect((await myPlan()).enrolments).toHaveLength(13);

    await lernzeit.click();
    await expect(lernzeit).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.day').nth(1)).toHaveText('Di 5/5');
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    await expect(page.getByTestId('plan.state')).toHaveText('Entwurf · gespeichert');
    await shot('UJ-15.S1', 'Planner');

    // On the phone exactly the chosen weekday shows (issue #156): its cells,
    // no other day's cell and no stacked day headings; a tap on another tab switches the list.
    if ((page.viewportSize()?.width ?? 1280) < 900) {
      const shown = (weekday: number) => page.locator(`[data-e2e="plan.cell"][data-day="${weekday}"]:visible`);
      for (const weekday of [5, 1]) {
        await page
          .getByTestId('plan.day')
          .nth(weekday - 1)
          .click();
        await expect(page.getByTestId('plan.day').nth(weekday - 1)).toHaveAttribute('aria-pressed', 'true');
        await expect(shown(weekday).first()).toBeVisible();
        for (const other of [1, 2, 3, 4, 5].filter((d) => d !== weekday)) await expect(shown(other)).toHaveCount(0);
        await expect(page.locator('[data-e2e="plan.grid"] .sk-pl-head:visible')).toHaveCount(0);
      }
    }
  });

  test('a long offering replaces the choice and covers the second window; the meter reads 19,5 WS @UJ-15.S3 @phone', async ({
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
    const world = await plannerWorld(admin).finally(() => admin.close());
    await noraWithHerPlan(office, page, server, mail, world);
    await openPlanner(page);
    await showDay(page, 1);

    const w4 = cell(page, 1, 4);
    const mathe = option(w4, 'Mathematik: Prozentrechnen');
    const sport = option(w4, 'Sport: Ballspiele');
    await expect(mathe).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    await sport.click();

    // Mathematik is replaced; Mon W5 shows Sport instead of a choice.
    await expect(sport).toHaveAttribute('aria-checked', 'true');
    await expect(mathe).toHaveAttribute('aria-checked', 'false');
    await expect(sport.getByTestId('plan.option.meta')).toHaveText('bis 15:45 · 2 WS · Treffpunkt');
    const w5 = cell(page, 1, 5);
    await expect(w5.getByTestId('plan.covered')).toHaveText(/Sport: Ballspieles*bis 15:45/);
    await expect(w5.getByTestId('plan.option')).toHaveCount(0);
    await expect(page.getByTestId('plan.ws')).toHaveText('19,5');
    await shot('UJ-15.S3', 'Planner');
  });

  test('tapping the chosen offering again removes it: the window is free, the meter drops and the offering has one participant fewer @UJ-15.S4 @phone', async ({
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
    const world = await plannerWorld(admin).finally(() => admin.close());
    await noraWithHerPlan(office, page, server, mail, world);
    await openPlanner(page);
    await showDay(page, 3);

    const enrolled = async () => {
      const rpc = await rawRpc(page.request, server.url);
      try {
        const grid = await firstValueFrom(
          rpc.transport.request(plans, plans.methods.getWeekGrid, { studentId: '', epochId: '' }),
        );
        return grid.offerings.find((o) => o.id === world.offerings['chor'])!.enrolled;
      } finally {
        rpc.close();
      }
    };
    const w2 = cell(page, 3, 2);
    const chor = option(w2, 'Chor');
    await expect(chor).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.day').nth(2)).toHaveText('Mi 2/2');
    expect(await enrolled()).toBe(1);
    await chor.click();

    await expect(chor).toHaveAttribute('aria-checked', 'false');
    await expect(w2.getByTestId('plan.free')).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.day').nth(2)).toHaveText('Mi 1/2');
    await expect(page.getByTestId('plan.ws')).toHaveText('18');
    expect(await enrolled()).toBe(0);
    await shot('UJ-15.S4', 'Planner');
  });

  test('the enrolment window opens: one neutral email for students and guardians; the planner offers the actions only from then on @UJ-15.S24', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const catalog = CatalogServiceDefinition;
    // The school admin writes the offerings and saves Epoch 2 as it is, before its window opens: the
    // opening is queued with the epoch (the seed's epoch 2 lies in the past of the fixture instant).
    await server.clock.set('2026-09-20T09:00:00+02:00');
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    try {
      await plannerWorld(admin);
      const epochs = (
        await firstValueFrom(admin.transport.request(catalog, catalog.methods.listEpochs, { yearId: '' }))
      ).epochs;
      const two = epochs.find((e) => e.number === 2)!;
      await firstValueFrom(
        admin.transport.request(catalog, catalog.methods.saveEpoch, {
          idempotencyKey: crypto.randomUUID(),
          yearId: '',
          id: two.id,
          dates: two.dates,
          overrideReason: '',
          message: '',
        }),
      );
    } finally {
      admin.close();
    }

    // The day before: the student sees the offerings, and no enrol action works.
    await server.clock.set('2026-09-27T23:55:00+02:00');
    await server.quiesce();
    const mother = await newPage();
    await signIn(mother, server, mail, seed.people.mirjam.email);
    await noraAccepts(office, page, server, mail);
    await openPlanner(page);
    await expect(page.getByTestId('plan.window')).toHaveText('Einschreiben ab Mo, 28.09.2026');
    await expect(page.getByTestId('plan.pre')).toBeVisible();
    await showDay(page, 1);
    const w2 = cell(page, 1, 2);
    const geschichte = option(w2, 'Geschichte: Entdeckungen');
    await expect(geschichte).toHaveAttribute('aria-disabled', 'true');
    // Playwright treats aria-disabled as disabled: the tap is forced, and nothing is picked.
    await geschichte.click({ force: true });
    await expect(geschichte).toHaveAttribute('aria-checked', 'false');
    await shot('UJ-15.S24', 'Planner');
    expect(
      await mail.to(seed.people.nora.email).then((m) => m.filter((x) => x.text.includes('Einschreibung offen'))),
    ).toEqual([]);

    // The window opens: one neutral email each, naming no child and no module.
    await server.clock.set('2026-09-28T00:00:00+02:00');
    await server.quiesce();
    for (const who of [seed.people.nora, seed.people.mirjam]) {
      const told = (await mail.to(who.email)).filter((m) => m.text.includes('Einschreibung offen'));
      expect(told, `${who.name} is told once`).toHaveLength(1);
      expect(told[0]!.text).not.toMatch(/Geschichte|Holzwerkstatt|Leo|Mael|Nora Keller/);
    }
    await page.reload();
    await expect(page.getByTestId('plan.window')).toHaveText('Einschreiben bis Fr, 09.10., 18:00');
    await expect(page.getByTestId('plan.pre')).toHaveCount(0);
    await showDay(page, 1);
    await expect(geschichte).not.toHaveAttribute('aria-disabled', 'true');
    await geschichte.click();
    await expect(geschichte).toHaveAttribute('aria-checked', 'true');
    await shot('UJ-15.S24', 'Planner');
  });
});

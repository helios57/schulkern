import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { EnrolmentStatus, PlanServiceDefinition, PlanState } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { NORA, coacheeId } from '../../fixtures/coach';
import { planFor } from '../../fixtures/behalf';
import { askFor, bandOf22 } from '../../fixtures/places';
import { useSession } from '../../fixtures/login';
import {
  JOURNEY_DAY,
  noraAccepts,
  noraWithHerPlan,
  openOffering,
  participants,
  planOf,
  plannerWorld,
  searchWorld,
} from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { moduleId, offer, setRules } from '../../fixtures/warnings';

// UJ-15.S11, S25, S36: a student removes an enrolment while the window is open and brings it back with
// Rückgängig (slice 2B.3, feature epochs, boards Browse and Planner; a choice without a fixed time in the
// planner, slice 2D.7). Nora (UP-03) holds the plan of UJ-02's fixture table, 13 picks and 19 WS; the day is
// the journey's, 2026-10-06. Her own changes while the window is open tell nobody: no email.

/** The cell of a weekday (1 Monday) and a window in the planner. */
const cell = (page: Page, weekday: number, position: number) =>
  page.locator(`[data-e2e="plan.cell"][data-day="${weekday}"][data-window="${position}"]`);

/** The card of an offering of the search list by its exact title. */
const card = (page: Page, title: string) =>
  page
    .getByTestId('browse.card')
    .filter({ has: page.getByTestId('browse.card.title').getByText(title, { exact: true }) });

/** Writes the world, lets Nora hold her plan and opens her search list with the free-windows filter off. */
async function openSearch(
  fx: {
    page: Page;
    server: Parameters<typeof noraWithHerPlan>[2];
    mail: Parameters<typeof noraWithHerPlan>[3];
    newPage: () => Promise<Page>;
  },
  build: typeof plannerWorld = plannerWorld,
  count = '17 Module',
) {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  const world = await build(admin).finally(() => admin.close());
  await noraWithHerPlan(office, page, server, mail, world);
  await page.getByTestId('shell.nav.plan').click();
  await page.getByTestId('plan.nav.search').click();
  await page.getByTestId('browse.chip.free').click();
  await expect(page.getByTestId('browse.count')).toHaveText(count);
  return world;
}

/** Lukas, Nora's coach, confirms her plan on a second page. */
async function coachConfirms(newPage: () => Promise<Page>, server: { url: string }): Promise<void> {
  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  const rpc = await rawRpc(lukas.request, server.url);
  try {
    const done = await firstValueFrom(
      rpc.transport.request(CoachServiceDefinition, CoachServiceDefinition.methods.confirmPlan, {
        idempotencyKey: crypto.randomUUID(),
        studentId: await coacheeId(rpc, NORA.name),
        epochId: '',
        overrideReason: 'Im Coaching besprochen.',
        note: '',
      }),
    );
    expect(done.plan!.state).toBe(PlanState.PLAN_STATE_CONFIRMED);
  } finally {
    rpc.close();
  }
}

test.describe('UJ-15 remove and undo', () => {
  test('Entfernen on Theater in the search list: Thu W4-W5 are free, the meter drops by 2 WS, the teacher has one participant fewer, no email @UJ-15.S11', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const world = await openSearch({ page, server, mail, newPage });
    await server.quiesce();
    const before = await mail.recipients();
    const theater = card(page, 'Theater');
    await expect(theater.getByTestId('browse.card.state')).toHaveText('Eingeschrieben');
    await expect(page.getByTestId('browse.ws')).toHaveText('19');
    expect(await participants(page, server, world.offerings['theater']!)).toBe(1);

    await theater.getByTestId('browse.card.remove').click();
    // Removed at once, without a request: the card offers Einschreiben again, the meter drops by 2 WS.
    await expect(theater.getByTestId('browse.card.state')).toHaveCount(0);
    await expect(theater.getByTestId('browse.card.act')).toHaveText('Einschreiben');
    await expect(page.getByTestId('browse.ws')).toHaveText('17');
    expect(await participants(page, server, world.offerings['theater']!)).toBe(0);
    await shot('UJ-15.S11', 'Browse');

    // In the planner Thu W4 and W5 are free.
    await page.getByTestId('browse.nav.week').click();
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    const day = page.getByTestId('plan.day').nth(3);
    if (await day.isVisible()) await day.click();
    for (const window of [4, 5]) {
      await expect(cell(page, 4, window).getByTestId('plan.free')).toHaveAttribute('aria-checked', 'true');
    }
    await expect(page.getByTestId('plan.ws')).toHaveText('17');
    await shot('UJ-15.S11', 'Planner');

    // No notice and no email: her own changes while the window is open tell nobody.
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
  });

  test('Rückgängig after Entfernen brings Geschichte: Entdeckungen back as it was, in the search list and after a tap in the planner @UJ-15.S25', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const world = await openSearch({ page, server, mail, newPage });
    await server.quiesce();
    const before = await mail.recipients();
    const geschichte = world.offerings['geschichte']!;
    const was = (await planOf(page, server)).byOffering.get(geschichte)!;
    expect(was.status).toBe(3);

    await card(page, 'Geschichte: Entdeckungen').getByTestId('browse.card.remove').click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Geschichte: Entdeckungen entfernt');
    await expect(page.getByTestId('plan.undo.act')).toHaveText('Rückgängig');
    await expect(page.getByTestId('browse.ws')).toHaveText('17,5');
    const gone = await planOf(page, server);
    expect(gone.byOffering.has(geschichte)).toBe(false);
    expect(gone.totalTenths).toBe(175);
    expect(await participants(page, server, geschichte)).toBe(0);
    await shot('UJ-15.S25', 'Browse');

    // Rückgängig: the enrolment is back as it was, CONFIRMED in the same window; meter and count are back.
    await page.getByTestId('plan.undo.act').click();
    await expect(page.getByTestId('plan.undo')).toHaveCount(0);
    await expect(page.getByTestId('browse.ws')).toHaveText('19');
    await expect(card(page, 'Geschichte: Entdeckungen').getByTestId('browse.card.state')).toHaveText('Eingeschrieben');
    const back = await planOf(page, server);
    expect(back.byOffering.get(geschichte)).toEqual(was);
    expect(back.totalTenths).toBe(190);
    expect(await participants(page, server, geschichte)).toBe(1);

    // The planner offers the same after a choice is tapped away (UJ-15.S4).
    await page.getByTestId('browse.nav.week').click();
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    const day = page.getByTestId('plan.day').nth(0);
    if (await day.isVisible()) await day.click();
    const w2 = cell(page, 1, 2);
    await w2.getByTestId('plan.option').filter({ hasText: 'Geschichte: Entdeckungen' }).click();
    await expect(w2.getByTestId('plan.free')).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Geschichte: Entdeckungen entfernt');
    await shot('UJ-15.S25', 'Planner');
    await page.getByTestId('plan.undo.act').click();
    await expect(w2.getByTestId('plan.option').filter({ hasText: 'Geschichte: Entdeckungen' })).toHaveAttribute(
      'aria-checked',
      'true',
    );
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    expect((await planOf(page, server)).byOffering.get(geschichte)).toEqual(was);

    // No email is sent.
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
  });

  test('Entfernen on a choice without a fixed time in the planner, with Rückgängig; the title opens the offering page; none once the coach confirmed @UJ-15.S36 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const world = await openSearch({ page, server, mail, newPage }, searchWorld, '23 Module');
    await server.quiesce();
    const before = await mail.recipients();
    const lesetagebuch = world.offerings['lesetagebuch']!;
    await page.getByTestId('browse.q').fill('Lesetagebuch');
    await expect(page.getByTestId('browse.card.title')).toHaveText(['Lesetagebuch']);
    await page.getByTestId('browse.card').getByTestId('browse.card.act').click();
    await expect(page.getByTestId('browse.ws')).toHaveText('20');
    const was = (await planOf(page, server)).byOffering.get(lesetagebuch)!;

    await page.getByTestId('browse.nav.week').click();
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    const row = page.getByTestId('plan.nofixed.item');
    await expect(row.getByTestId('plan.nofixed.title')).toHaveText(['Lesetagebuch']);
    const remove = row.getByTestId('plan.nofixed.remove');
    await expect(remove).toHaveText('Entfernen');
    await expect(remove).toHaveAccessibleName('Lesetagebuch entfernen');
    expect((await remove.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    await expect(page.getByTestId('plan.ws')).toHaveText('20');

    // Removed at once: the row is gone, the toast offers Rückgängig, the meter drops by 1 WS.
    await remove.click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Lesetagebuch entfernt');
    await expect(page.getByTestId('plan.undo.act')).toHaveText('Rückgängig');
    await expect(row).toHaveCount(0);
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    expect((await planOf(page, server)).byOffering.has(lesetagebuch)).toBe(false);
    await shot('UJ-15.S36', 'Planner');

    // Rückgängig: the enrolment is back as it was, and the meter.
    await page.getByTestId('plan.undo.act').click();
    await expect(page.getByTestId('plan.undo')).toHaveCount(0);
    await expect(row.getByTestId('plan.nofixed.title')).toHaveText(['Lesetagebuch']);
    await expect(page.getByTestId('plan.ws')).toHaveText('20');
    expect((await planOf(page, server)).byOffering.get(lesetagebuch)).toEqual(was);

    // No email is sent.
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);

    // The title opens the offering page.
    await row.getByTestId('plan.nofixed.title').click();
    await expect(page.getByTestId('info.remove')).toBeVisible();

    // She submits the plan and Lukas confirms it: the row stays, without Entfernen.
    await page.goto('/plan');
    await page.getByTestId('plan.submit').click();
    await expect(page.getByTestId('plan.state')).not.toHaveText('Entwurf · gespeichert');
    await coachConfirms(newPage, server);
    await expect(page.getByTestId('plan.state')).toHaveText('Bestätigt');
    await expect(row.getByTestId('plan.nofixed.title')).toHaveText(['Lesetagebuch']);
    await expect(row.getByTestId('plan.nofixed.remove')).toHaveCount(0);
  });

  test('the Rückgängig toast disappears live when the coach confirms the plan meanwhile (UJ-15.S36, no second step test)', async ({
    page,
    server,
    mail,
    newPage,
  }) => {
    const world = await openSearch({ page, server, mail, newPage }, searchWorld, '23 Module');
    await server.quiesce();
    await page.getByTestId('browse.q').fill('Lesetagebuch');
    await expect(page.getByTestId('browse.card.title')).toHaveText(['Lesetagebuch']);
    await page.getByTestId('browse.card').getByTestId('browse.card.act').click();
    await expect(page.getByTestId('browse.ws')).toHaveText('20');
    expect(world.offerings['lesetagebuch']).toBeTruthy();
    await page.getByTestId('browse.nav.week').click();
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    await page.getByTestId('plan.nofixed.item').getByTestId('plan.nofixed.remove').click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Lesetagebuch entfernt');

    // The plan is submitted without the page (her own session), so the toast stays while it is not binding.
    const hers = await rawRpc(page.request, server.url);
    try {
      await firstValueFrom(
        hers.transport.request(PlanServiceDefinition, PlanServiceDefinition.methods.submitPlan, {
          idempotencyKey: crypto.randomUUID(),
          studentId: '',
          epochId: '',
        }),
      );
    } finally {
      hers.close();
    }
    await expect(page.getByTestId('plan.state')).not.toHaveText('Entwurf · gespeichert');
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Lesetagebuch entfernt');

    // She leaves the toast alone; the coach confirms: the toast goes without a reload, nothing can be brought back.
    await coachConfirms(newPage, server);
    await expect(page.getByTestId('plan.state')).toHaveText('Bestätigt');
    await expect(page.getByTestId('plan.undo')).toHaveCount(0);

    // The coach sends the plan back: it is a draft again, and the old toast does not come back.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const rpc = await rawRpc(lukas.request, server.url);
    try {
      await firstValueFrom(
        rpc.transport.request(CoachServiceDefinition, CoachServiceDefinition.methods.returnPlan, {
          idempotencyKey: crypto.randomUUID(),
          studentId: await coacheeId(rpc, NORA.name),
          epochId: '',
          note: 'Bitte noch ein Modul am Freitag.',
        }),
      );
    } finally {
      rpc.close();
    }
    await expect(page.getByTestId('plan.state')).not.toHaveText('Bestätigt');
    await expect(page.getByTestId('plan.submit')).toBeVisible();
    await expect(page.getByTestId('plan.undo')).toHaveCount(0);
  });

  test('Rückgängig after Entfernen of a trial in a choice without a fixed time brings the trial and its note back (UJ-15.S36, no second step test)', async ({
    page,
    server,
    mail,
    newPage,
  }) => {
    const world = await openSearch({ page, server, mail, newPage }, searchWorld, '23 Module');
    await server.quiesce();
    const lesetagebuch = world.offerings['lesetagebuch']!;
    await openOffering(page, lesetagebuch);
    await page.getByTestId('info.trial').click();
    await page.getByTestId('plan.sheet.note').fill('Möchte zwei Wochen reinschauen.');
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(page.getByTestId('info.state')).toHaveText('Schnuppern · wartet auf Entscheid');
    const was = (await planOf(page, server)).byOffering.get(lesetagebuch)!;
    expect(was.trial).toBe(true);
    expect(was.studentNote).toBe('Möchte zwei Wochen reinschauen.');

    await page.goto('/plan');
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    const row = page.getByTestId('plan.nofixed.item');
    await expect(row.getByTestId('plan.nofixed.chip')).toHaveText('Schnuppern · wartet auf Entscheid');
    await row.getByTestId('plan.nofixed.remove').click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Lesetagebuch entfernt');
    await expect(row).toHaveCount(0);

    // Rückgängig: a trial again, with the note, as it was.
    await page.getByTestId('plan.undo.act').click();
    await expect(page.getByTestId('plan.undo')).toHaveCount(0);
    await expect(row.getByTestId('plan.nofixed.chip')).toHaveText('Schnuppern · wartet auf Entscheid');
    const back = (await planOf(page, server)).byOffering.get(lesetagebuch)!;
    expect(back.trial).toBe(true);
    expect(back.studentNote).toBe('Möchte zwei Wochen reinschauen.');
    expect(back.status).toBe(was.status);
    expect(back.warnings).toEqual(was.warnings);
  });

  test('Rückgängig on behalf: the coach brings a removed regular choice back as it was; a removed pending one has no Rückgängig (UJ-15.S36, no second step test)', async ({
    page,
    server,
    mail,
    newPage,
  }) => {
    const world = await openSearch({ page, server, mail, newPage }, searchWorld, '23 Module');
    await server.quiesce();
    const lesetagebuch = world.offerings['lesetagebuch']!;
    const karin = await newPage();
    await useSession(karin, 'karin');
    const rules = async (agreement: boolean) => {
      const admin = await rawRpc(karin.request, server.url);
      try {
        await setRules(admin, await moduleId(admin, 'Lesetagebuch'), agreement ? [{ agreement: true }] : []);
      } finally {
        admin.close();
      }
    };
    const enrol = async () => {
      const hers = await rawRpc(page.request, server.url);
      try {
        await firstValueFrom(
          hers.transport.request(PlanServiceDefinition, PlanServiceDefinition.methods.enrol, {
            idempotencyKey: crypto.randomUUID(),
            studentId: '',
            offeringId: lesetagebuch,
            replaceEnrolmentId: '',
            studentNote: 'Möchte zwei Wochen reinschauen.',
            alternativeOfferingId: '',
            trial: false,
          }),
        );
      } finally {
        hers.close();
      }
      return (await planOf(page, server)).byOffering.get(lesetagebuch)!;
    };
    // The module needs an agreement, so her enrolment waits for a decision and holds her note.
    await rules(true);
    const pending = await enrol();
    expect(pending.status).toBe(EnrolmentStatus.ENROLMENT_STATUS_PENDING);
    expect(pending.warnings).toEqual(['RULE_AGREEMENT']);

    // Lukas, her coach, removes it for her: picked again by him it would be accepted at once, so there is
    // nothing to bring back.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const rpc = await rawRpc(lukas.request, server.url);
    const noraId = await coacheeId(rpc, NORA.name).finally(() => rpc.close());
    await lukas.goto(`/plan?student=${noraId}`);
    await expect(lukas.getByTestId('plan.behalf')).toBeVisible();
    const row = lukas.getByTestId('plan.nofixed.item');
    await expect(row.getByTestId('plan.nofixed.title')).toHaveText(['Lesetagebuch']);
    await row.getByTestId('plan.nofixed.remove').click();
    await expect(row).toHaveCount(0);
    expect((await planFor(lukas, server, noraId)).enrolments.some((e) => e.offeringId === lesetagebuch)).toBe(false);
    // The removal is finished once the page is idle again (the plan's buttons are enabled): only then is "no toast"
    // a statement about the removal and not about a page that has not rendered it yet.
    await expect(lukas.getByTestId('plan.submit')).toBeEnabled();
    await expect(lukas.getByTestId('plan.undo')).toHaveCount(0);

    // Without the rule her new pick is confirmed at once (a note goes only with a warning).
    await rules(false);
    const was = await enrol();
    expect(was.status).toBe(EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED);
    expect(was.trial).toBe(false);

    // Lukas removes it for her and brings it back as it was: confirmed, without a note, trial or alternative of hers
    // (Rückgängig on behalf sends none of them).
    await expect(row.getByTestId('plan.nofixed.title')).toHaveText(['Lesetagebuch']);
    await row.getByTestId('plan.nofixed.remove').click();
    await expect(lukas.getByTestId('plan.undo.text')).toHaveText('Lesetagebuch entfernt');
    await expect(row).toHaveCount(0);
    await lukas.getByTestId('plan.undo.act').click();
    await expect(lukas.getByTestId('plan.undo')).toHaveCount(0);
    await expect(row.getByTestId('plan.nofixed.title')).toHaveText(['Lesetagebuch']);
    const back = (await planFor(lukas, server, noraId)).enrolments.find((e) => e.offeringId === lesetagebuch)!;
    expect(back).toBeDefined();
    expect(back.status).toBe(was.status);
    expect(back.warnings).toEqual(was.warnings);
    expect(back.trial).toBe(false);
    expect(back.alternativeOfferingId).toBe('');
    expect(back.studentNote).toBe('');
    expect(back.decisionComment).toBe('');
  });

  test('on behalf the coach removes a trial of a coachee without a Rückgängig: it would come back as a regular enrolment (UJ-15.S36, no second step test)', async ({
    page,
    server,
    mail,
    newPage,
  }) => {
    const world = await openSearch({ page, server, mail, newPage }, searchWorld, '23 Module');
    await server.quiesce();
    const lesetagebuch = world.offerings['lesetagebuch']!;
    await openOffering(page, lesetagebuch);
    await page.getByTestId('info.trial').click();
    await page.getByTestId('plan.sheet.note').fill('Möchte zwei Wochen reinschauen.');
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(page.getByTestId('info.state')).toHaveText('Schnuppern · wartet auf Entscheid');

    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const rpc = await rawRpc(lukas.request, server.url);
    const noraId = await coacheeId(rpc, NORA.name).finally(() => rpc.close());
    await lukas.goto(`/plan?student=${noraId}`);
    await expect(lukas.getByTestId('plan.behalf')).toBeVisible();
    const row = lukas.getByTestId('plan.nofixed.item');
    await expect(row.getByTestId('plan.nofixed.chip')).toHaveText('Schnuppern · wartet auf Entscheid');
    await row.getByTestId('plan.nofixed.remove').click();
    await expect(row).toHaveCount(0);
    expect((await planFor(lukas, server, noraId)).enrolments.some((e) => e.offeringId === lesetagebuch)).toBe(false);
    await expect(lukas.getByTestId('plan.submit')).toBeEnabled();
    // Removed, but nothing to bring back.
    await expect(lukas.getByTestId('plan.undo')).toHaveCount(0);
  });

  test('Rückgängig brings the choice back without its alternative when the alternative is released no more (UJ-15.S25, no second step test)', async ({
    page,
    server,
    mail,
    newPage,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let world: Awaited<ReturnType<typeof searchWorld>>;
    let toepfern: string;
    try {
      await bandOf22(admin);
      world = await searchWorld(admin);
      toepfern = await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', {
        epochId: world.epoch,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 4,
      });
    } finally {
      admin.close();
    }
    await noraAccepts(office, page, server, mail);
    const robotik = world.offerings['robotik']!;
    await askFor(page, server, robotik, toepfern);
    expect((await planOf(page, server)).byOffering.get(robotik)!.alternativeOfferingId).toBe(toepfern);

    await page.getByTestId('shell.nav.plan').click();
    await page.getByTestId('plan.nav.search').click();
    await expect(page.getByTestId('browse.chip.free')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('browse.chip.free').click();
    await expect(page.getByTestId('browse.chip.free')).toHaveAttribute('aria-pressed', 'false');
    await page.getByTestId('browse.q').fill('Robotik');
    await card(page, 'Robotik-Labor').getByTestId('browse.card.remove').click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Robotik-Labor entfernt');
    expect((await planOf(page, server)).byOffering.has(robotik)).toBe(false);

    // Meanwhile the school cancels Töpfern: the alternative is no longer one.
    const again = await rawRpc(office.request, server.url);
    try {
      await firstValueFrom(
        again.transport.request(CatalogServiceDefinition, CatalogServiceDefinition.methods.cancelOffering, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: toepfern,
          overrideReason: '',
          message: '',
          preview: false,
          onlyIfEmpty: false,
        }),
      );
    } finally {
      again.close();
    }
    await server.quiesce();

    // Rückgängig still brings Robotik-Labor back, asked for, without the alternative.
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Robotik-Labor entfernt');
    await page.getByTestId('plan.undo.act').click();
    await expect(page.getByTestId('plan.undo')).toHaveCount(0);
    await expect(card(page, 'Robotik-Labor').getByTestId('browse.card.state')).toHaveText('Platz angefragt');
    const back = (await planOf(page, server)).byOffering.get(robotik)!;
    expect(back.status).toBe(2);
    expect(back.alternativeOfferingId).toBe('');
  });
});

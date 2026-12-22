import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { EnrolmentStatus, PlanServiceDefinition, PlanState } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { GrpcStatus } from 'nggorpc';
import { OverrideStatus, OwnerRole } from '../../../frontend/src/gen/schulkern/core/v1/override';
import { expect, test } from '../../fixtures';
import { noticeTexts } from '../../fixtures/decide';
import { outcome, requestsOf } from '../../fixtures/requests';
import { seed } from '../../fixtures/seed';
import { NORA, coachWorld, coacheeId } from '../../fixtures/coach';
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
import { clickIfNarrow } from '../../fixtures/viewport';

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

/** Monday 2026-10-12: the Epoch 2 window closed on Friday at 18:00 and the epoch has not started. */
const AFTER_WINDOW = '2026-10-12T09:00:00+02:00';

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
    await clickIfNarrow(day);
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
    await clickIfNarrow(day);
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
    const row = page.getByTestId('nofixed.item');
    await expect(row.getByTestId('nofixed.title')).toHaveText(['Lesetagebuch']);
    const remove = row.getByTestId('nofixed.remove');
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
    await expect(row.getByTestId('nofixed.title')).toHaveText(['Lesetagebuch']);
    await expect(page.getByTestId('plan.ws')).toHaveText('20');
    expect((await planOf(page, server)).byOffering.get(lesetagebuch)).toEqual(was);

    // No email is sent.
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);

    // The title opens the offering page.
    await row.getByTestId('nofixed.title').click();
    await expect(page.getByTestId('info.remove')).toBeVisible();

    // She submits the plan and Lukas confirms it: the row stays, without Entfernen.
    await page.goto('/plan');
    await page.getByTestId('plan.submit').click();
    await expect(page.getByTestId('plan.state')).not.toHaveText('Entwurf · gespeichert');
    await coachConfirms(newPage, server);
    await expect(page.getByTestId('plan.state')).toHaveText('Bestätigt');
    await expect(row.getByTestId('nofixed.title')).toHaveText(['Lesetagebuch']);
    await expect(row.getByTestId('nofixed.remove')).toHaveCount(0);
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
    await page.getByTestId('nofixed.item').getByTestId('nofixed.remove').click();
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

  test('Rückgängig after Entfernen of a trial in a choice without a fixed time brings the trial back (UJ-15.S36, no second step test)', async ({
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
    await expect(page.getByTestId('info.state')).toHaveText('Schnuppern');
    const was = (await planOf(page, server)).byOffering.get(lesetagebuch)!;
    expect(was.trial).toBe(true);
    expect(was.status).toBe(EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED);

    await page.goto('/plan');
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    const row = page.getByTestId('nofixed.item');
    await expect(row.getByTestId('nofixed.chip')).toHaveText('Schnuppern');
    await row.getByTestId('nofixed.remove').click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Lesetagebuch entfernt');
    await expect(row).toHaveCount(0);

    // Rückgängig: a trial again, as it was.
    await page.getByTestId('plan.undo.act').click();
    await expect(page.getByTestId('plan.undo')).toHaveCount(0);
    await expect(row.getByTestId('nofixed.chip')).toHaveText('Schnuppern');
    const back = (await planOf(page, server)).byOffering.get(lesetagebuch)!;
    expect(back.trial).toBe(true);
    expect(back.status).toBe(was.status);
    expect(back.warnings).toEqual(was.warnings);
  });

  test('Rückgängig on behalf: the coach brings a removed choice back as it was, a confirmed one and one that waits (UJ-15.S36, no second step test)', async ({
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

    // Lukas, her coach, removes it for her and brings it back: it still waits for a decision, with her note.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const rpc = await rawRpc(lukas.request, server.url);
    const noraId = await coacheeId(rpc, NORA.name).finally(() => rpc.close());
    await lukas.goto(`/plan?student=${noraId}`);
    await expect(lukas.getByTestId('plan.behalf')).toBeVisible();
    const row = lukas.getByTestId('nofixed.item');
    await expect(row.getByTestId('nofixed.title')).toHaveText(['Lesetagebuch']);
    await row.getByTestId('nofixed.remove').click();
    await expect(row).toHaveCount(0);
    expect((await planFor(lukas, server, noraId)).enrolments.some((e) => e.offeringId === lesetagebuch)).toBe(false);
    await expect(lukas.getByTestId('plan.undo.text')).toHaveText('Lesetagebuch entfernt');
    await lukas.getByTestId('plan.undo.act').click();
    await expect(row.getByTestId('nofixed.title')).toHaveText(['Lesetagebuch']);
    const waits = (await planFor(lukas, server, noraId)).enrolments.find((e) => e.offeringId === lesetagebuch)!;
    expect(waits.status).toBe(EnrolmentStatus.ENROLMENT_STATUS_PENDING);
    expect(waits.warnings).toEqual(['RULE_AGREEMENT']);
    expect(waits.studentNote).toBe(pending.studentNote);
    expect(waits.decisionComment).toBe('');
    await row.getByTestId('nofixed.remove').click();
    await expect(row).toHaveCount(0);

    // Without the rule her new pick is confirmed at once (a note goes only with a warning).
    await rules(false);
    const was = await enrol();
    expect(was.status).toBe(EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED);
    expect(was.trial).toBe(false);

    // Lukas removes it for her and brings it back as it was: confirmed, without a note, trial or alternative.
    await expect(row.getByTestId('nofixed.title')).toHaveText(['Lesetagebuch']);
    await row.getByTestId('nofixed.remove').click();
    await expect(lukas.getByTestId('plan.undo.text')).toHaveText('Lesetagebuch entfernt');
    await expect(row).toHaveCount(0);
    await lukas.getByTestId('plan.undo.act').click();
    await expect(lukas.getByTestId('plan.undo')).toHaveCount(0);
    await expect(row.getByTestId('nofixed.title')).toHaveText(['Lesetagebuch']);
    const back = (await planFor(lukas, server, noraId)).enrolments.find((e) => e.offeringId === lesetagebuch)!;
    expect(back).toBeDefined();
    expect(back.status).toBe(was.status);
    expect(back.warnings).toEqual(was.warnings);
    expect(back.trial).toBe(false);
    expect(back.alternativeOfferingId).toBe('');
    expect(back.studentNote).toBe('');
    expect(back.decisionComment).toBe('');

    // In a plan he confirmed he removes at once, and the planner tells him when it leaves the plan below the minimum.
    await lukas.getByTestId('plan.submit').click();
    await expect(lukas.getByTestId('plan.submit')).toHaveCount(0);
    await coachConfirms(newPage, server);
    await expect(lukas.getByTestId('plan.state')).toHaveText('Bestätigt');
    const his = await rawRpc(lukas.request, server.url);
    try {
      const plan = await planFor(lukas, server, noraId);
      const three = ['theater', 'englisch', 'geschichte'].map((k) => world.offerings[k]!);
      await firstValueFrom(
        his.transport.request(PlanServiceDefinition, PlanServiceDefinition.methods.removeEnrolments, {
          idempotencyKey: crypto.randomUUID(),
          studentId: noraId,
          enrolmentIds: plan.enrolments.filter((e) => three.includes(e.offeringId)).map((e) => e.id),
        }),
      );
    } finally {
      his.close();
    }
    await row.getByTestId('nofixed.remove').click();
    await expect(lukas.getByTestId('plan.low')).toHaveText(
      'Entfernt. Damit sind es noch 14 WS, das Minimum ist 16 WS.',
    );
    await expect(lukas.getByTestId('plan.closedNow')).toHaveCount(0);
    await expect(lukas.getByTestId('plan.state')).toHaveText('Bestätigt');
  });

  test('on behalf the coach removes a trial of a coachee and Rückgängig brings it back as a trial (UJ-15.S36, no second step test)', async ({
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
    await expect(page.getByTestId('info.state')).toHaveText('Schnuppern');

    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const rpc = await rawRpc(lukas.request, server.url);
    const noraId = await coacheeId(rpc, NORA.name).finally(() => rpc.close());
    await lukas.goto(`/plan?student=${noraId}`);
    await expect(lukas.getByTestId('plan.behalf')).toBeVisible();
    const row = lukas.getByTestId('nofixed.item');
    await expect(row.getByTestId('nofixed.chip')).toHaveText('Schnuppern');
    await row.getByTestId('nofixed.remove').click();
    await expect(row).toHaveCount(0);
    expect((await planFor(lukas, server, noraId)).enrolments.some((e) => e.offeringId === lesetagebuch)).toBe(false);
    await lukas.getByTestId('plan.undo.act').click();
    await expect(row.getByTestId('nofixed.chip')).toHaveText('Schnuppern');
    const back = (await planFor(lukas, server, noraId)).enrolments.find((e) => e.offeringId === lesetagebuch)!;
    expect(back.trial).toBe(true);
    expect(back.status).toBe(EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED);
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
    await expect(page.getByTestId('plan.undo.text')).toHaveText(
      'Robotik-Labor: Die Alternative ist nicht mehr hinterlegt.',
    );
    await expect(page.getByTestId('plan.undo.act')).toHaveCount(0);
    await expect(card(page, 'Robotik-Labor').getByTestId('browse.card.state')).toHaveText('Platz angefragt');
    const back = (await planOf(page, server)).byOffering.get(robotik)!;
    expect(back.status).toBe(2);
    expect(back.alternativeOfferingId).toBe('');
  });

  test('Entfernen of Chor after the window is a request: the warning, nothing removed, Lukas approves with a reason, Chor leaves the plan live, the family is told @UJ-15.E2 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const chor = w.world.offerings['chor']!;
    const mirjam = w.mirjam!;
    // Monday after the close of the window (Fri 09.10., 18:00); the plan is submitted, not confirmed.
    await server.clock.set(AFTER_WINDOW);
    await server.quiesce();
    const planChanged = async (email: string) =>
      (await mail.to(email)).filter((m) => m.text.includes('Plan geändert')).length;
    await w.office.goto('/requests');
    await expect(w.office.getByTestId('requests.empty')).toHaveText('Keine offenen Anfragen.');
    await w.lukas.goto('/coachees');
    const row = w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name });
    await expect(row).toHaveCount(1);

    // Nora's search list: Chor with Entfernen; the tap shows the warning and removes nothing.
    await w.nora.goto('/plan/search');
    if ((await w.nora.getByTestId('browse.chip.free').getAttribute('aria-pressed')) === 'true') {
      await w.nora.getByTestId('browse.chip.free').click();
    }
    const chorCard = card(w.nora, 'Chor');
    await expect(chorCard.getByTestId('browse.card.state')).toHaveText('Eingeschrieben');
    await chorCard.getByTestId('browse.card.remove').click();
    await expect(w.nora.getByTestId('plan.request.warning')).toHaveText(['Einschreibefenster geschlossen']);
    await expect(w.nora.getByTestId('plan.request.intro')).toContainText('Nichts wird entfernt.');
    await shot('UJ-15.E2', 'Browse', w.nora);
    expect((await planOf(w.nora, server)).byOffering.get(chor)!.status).toBe(3);
    expect(await requestsOf(w.office, server)).toHaveLength(0);

    // Anfrage senden: one request for the coach, Chor stays and says so.
    await w.nora.getByTestId('plan.request.confirm').click();
    await expect(w.nora.getByTestId('plan.request.sheet')).toHaveCount(0);
    await expect(chorCard.getByTestId('browse.card.requested')).toHaveText('Anfrage gesendet');
    await expect(chorCard.getByTestId('browse.card.remove')).toHaveCount(0);
    await expect(chorCard.getByTestId('browse.card.state')).toHaveText('Eingeschrieben');
    const [stored] = await requestsOf(w.office, server);
    expect(stored).toMatchObject({
      kind: 'epochs.withdraw',
      status: OverrideStatus.OVERRIDE_STATUS_PENDING,
      studentName: NORA.name,
      subject: 'Chor',
      warnings: ['WINDOW_CLOSED'],
      ownerRole: OwnerRole.OWNER_ROLE_COACH,
      ownerNames: ['Lukas Meier'],
    });
    expect(await requestsOf(w.office, server)).toHaveLength(1);

    // It reaches Lukas live: *1 Anfrage offen* in the coach list, the request in Nora's plan; the office has it too.
    await expect(row.getByTestId('coach.row.requests')).toHaveText('1 Anfrage offen');
    await row.click();
    const asked = w.lukas.getByTestId('request.card');
    await expect(asked).toHaveCount(1);
    await expect(asked.getByTestId('request.what')).toHaveText(`${NORA.name} möchte aus «Chor» abgemeldet werden.`);
    await expect(asked.getByTestId('request.warning')).toHaveText(['Einschreibefenster geschlossen']);
    await expect(asked.getByTestId('request.owner')).toHaveText('Besitzer: Coach Lukas Meier');
    await shot('UJ-15.E2', 'CoachPlans', w.lukas);
    await expect(w.office.getByTestId('requests.row')).toHaveCount(1);
    await expect(w.office.getByTestId('requests.row.owner')).toHaveText('Coach Lukas Meier');
    expect(await noticeTexts(w.lukas)).toContain(
      `${NORA.name} bittet darum, nach Fensterschluss aus «Chor» abgemeldet zu werden.`,
    );
    await w.lukas.goto('/coachees');
    await row.click();
    await server.quiesce();
    const before = { nora: await planChanged(NORA.email), mirjam: await planChanged(seed.people.mirjam.email) };

    // Lukas approves with a reason: the request leaves both lists, Chor leaves Nora's plan live.
    await asked.getByTestId('request.reason').fill('Im Coaching besprochen.');
    await asked.getByTestId('request.approve').click();
    await expect(w.lukas.getByTestId('request.card')).toHaveCount(0);
    await expect(row.getByTestId('coach.row.requests')).toHaveCount(0);
    await expect(w.office.getByTestId('requests.empty')).toHaveText('Keine offenen Anfragen.');
    await expect(chorCard.getByTestId('browse.card.state')).toHaveCount(0);
    await expect(chorCard.getByTestId('browse.card.requested')).toHaveCount(0);
    expect((await planOf(w.nora, server)).byOffering.has(chor)).toBe(false);
    await w.nora.goto('/');
    await expect(w.nora.getByTestId('week.title')).toBeVisible();
    await shot('UJ-15.E2', 'MyWeek', w.nora);

    // Nora and her mother are told who decided and why, with the neutral email Plan geändert; Lukas is not told.
    const reason = 'Begründung: «Im Coaching besprochen.»';
    expect(await noticeTexts(w.nora)).toContain(
      `Lukas Meier hat deine Anfrage angenommen: ${NORA.name} ist aus «Chor» abgemeldet. ${reason}`,
    );
    expect(await noticeTexts(mirjam)).toContain(`Lukas Meier hat ${NORA.firstName} aus «Chor» abgemeldet. ${reason}`);
    await server.quiesce();
    expect(await planChanged(NORA.email)).toBe(before.nora + 1);
    expect(await planChanged(seed.people.mirjam.email)).toBe(before.mirjam + 1);
    expect((await noticeTexts(w.lukas)).filter((t) => t.includes('angenommen') || t.includes('Begründung'))).toEqual(
      [],
    );

    // One audit row names the removal with its reason; the request is listed as decided.
    await w.office.goto('/audit');
    const audit = w.office
      .getByTestId('audit.row')
      .filter({ has: w.office.getByTestId('audit.reason').getByText('Im Coaching besprochen.', { exact: true }) });
    await expect(audit).toHaveCount(1);
    await expect(audit.getByTestId('audit.action.chip')).toHaveText('Ausnahme');
    await expect(audit.getByTestId('audit.actor')).toHaveText('Lukas Meier');
    await expect(audit.getByTestId('audit.change')).toHaveText('Abmeldung im Namen: Chor');
    const [done] = await requestsOf(w.office, server, { decided: true });
    expect(done).toMatchObject({
      status: OverrideStatus.OVERRIDE_STATUS_APPROVED,
      deciderName: 'Lukas Meier',
      decisionReason: 'Im Coaching besprochen.',
    });
  });

  test('On a plan the coach confirmed there is no Entfernen after the window: the hint, a raw Withdraw answers plan_confirmed, no request, nobody told @UJ-15.E27', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const chor = w.world.offerings['chor']!;
    await coachConfirms(newPage, server);
    await server.clock.set(AFTER_WINDOW);
    await server.quiesce();
    const before = await mail.recipients();

    // Nora's search list: Chor is hers, there is no Entfernen, and the hint names the way to the coach.
    await w.nora.goto('/plan/search');
    if ((await w.nora.getByTestId('browse.chip.free').getAttribute('aria-pressed')) === 'true') {
      await w.nora.getByTestId('browse.chip.free').click();
    }
    const chorCard = card(w.nora, 'Chor');
    await expect(chorCard.getByTestId('browse.card.state')).toHaveText('Eingeschrieben');
    await expect(w.nora.getByTestId('browse.confirmed.hint')).toHaveText(
      'Dein Plan ist von deinem Coach bestätigt. Für eine Änderung wende dich an deinen Coach.',
    );
    await expect(chorCard.getByTestId('browse.card.remove')).toHaveCount(0);
    await expect(chorCard.getByTestId('browse.card.requested')).toHaveCount(0);
    await shot('UJ-15.E27', 'Browse', w.nora);
    await w.nora.goto('/');
    await expect(w.nora.getByTestId('week.state')).toHaveText('Bestätigt von Lukas Meier');
    await shot('UJ-15.E27', 'MyWeek', w.nora);

    // The raw Withdraw: plan_confirmed, not window_closed; nothing changes and no request exists.
    const held = (await planOf(w.nora, server)).byOffering.get(chor)!;
    const rpc = await rawRpc(w.nora.request, server.url);
    try {
      const answer = await outcome(
        firstValueFrom(
          rpc.transport.request(PlanServiceDefinition, PlanServiceDefinition.methods.withdraw, {
            idempotencyKey: crypto.randomUUID(),
            studentId: '',
            enrolmentId: held.id,
            sendRequest: true,
            requestReason: '',
            overrideReason: '',
          }),
        ),
      );
      expect(answer).toBe(`${GrpcStatus.FAILED_PRECONDITION}:plan_confirmed`);
    } finally {
      rpc.close();
    }
    await server.quiesce();
    expect((await planOf(w.nora, server)).byOffering.get(chor)).toEqual(held);
    expect(await requestsOf(w.office, server)).toEqual([]);
    expect(await requestsOf(w.lukas, server)).toEqual([]);
    await w.office.goto('/requests');
    await expect(w.office.getByTestId('requests.empty')).toHaveText('Keine offenen Anfragen.');
    await w.lukas.goto('/coachees');
    await expect(
      w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).getByTestId('coach.row.requests'),
    ).toHaveCount(0);
    expect(await mail.recipients()).toEqual(before);
  });
});

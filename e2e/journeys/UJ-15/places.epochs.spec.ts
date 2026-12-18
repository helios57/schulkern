import type { Locator, Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, enrolAll, noraAccepts, noraWithHerPlan, openOffering, searchWorld } from '../../fixtures/planner';
import { askFor, bandOf22, describeOffering, enrolmentsOf } from '../../fixtures/places';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moduleId, moveWindow, offer, setRules } from '../../fixtures/warnings';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-15.S10, E4, S13, S9: places in a limited offering (slice 2B.5, feature epochs, boards OfferingInfo,
// Planner and Browse). Robotik-Labor (Tue W4, max. 8) and Töpfern (Tue W4, no maximum) are written by the
// school admin through the domain services (fixtures/planner.ts); Nora (UP-03) asks for places. The day is
// the journey's, 2026-10-06: the enrolment window is open until Fri 09.10., 18:00.

const plans = PlanServiceDefinition;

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

test.describe('UJ-15 places and alternatives', () => {
  test('Robotik-Labor: the alternative Töpfern and Platz anfragen; REQUESTED with the date of the draw; an unlimited offering has no alternative @UJ-15.S10 @phone', async ({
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
      await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', {
        epochId: world.epoch,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 4,
      });
    } finally {
      admin.close();
    }
    // A plan without Holzwerkstatt II.
    await noraAccepts(office, page, server, mail);

    // An offering without a maximum shows Einschreiben and no alternative.
    await openOffering(page, world.offerings['lesetagebuch']!);
    await expect(page.getByTestId('info.act')).toHaveText('Einschreiben');
    await expect(page.getByTestId('info.alt')).toHaveCount(0);

    await openOffering(page, world.offerings['robotik']!);
    await expect(page.getByTestId('info.act')).toHaveText('Platz anfragen');
    await expect(page.getByTestId('info.alt.none')).toBeChecked();
    await page.getByTestId('info.alt').locator('label').filter({ hasText: 'Töpfern' }).click();
    await page.getByTestId('info.act').click();
    await expect(page.getByTestId('info.asked')).toHaveText(
      'Platz angefragt. Am 09.10. erfährst du, ob er bestätigt ist; dein Ersatz ist Töpfern.',
    );
    await expect(page.getByTestId('info.state')).toHaveText('Platz angefragt');
    await shot('UJ-15.S10', 'OfferingInfo');

    // The planner shows Platz angefragt in Tue W4; the WS count toward the meter.
    await page.getByTestId('info.toPlan').click();
    await showDay(page, 2);
    const robotik = option(cell(page, 2, 4), 'Robotik-Labor');
    await expect(robotik).toHaveAttribute('aria-checked', 'true');
    await expect(robotik.getByTestId('plan.option.chip')).toHaveText('Platz angefragt');
    await expect(page.getByTestId('plan.ws')).toHaveText('1');
    await shot('UJ-15.S10', 'Planner');

    // The enrolment holds the alternative.
    const [asked] = await enrolmentsOf(page, server);
    expect(asked!.status).toBe(2);
    expect(asked!.alternativeOfferingId).not.toBe('');
  });

  test('the alternatives are the offerings of the same time; another window is INVALID_ARGUMENT @UJ-15.E4', async ({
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
      await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', {
        epochId: world.epoch,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 4,
      });
    } finally {
      admin.close();
    }
    await noraAccepts(office, page, server, mail);
    await enrolAll(page, server, [world.offerings['robotik']!]);

    await openOffering(page, world.offerings['robotik']!);
    await expect(page.getByTestId('info.alt.none')).toBeChecked();
    await expect(page.getByTestId('info.alt').locator('label')).toHaveText([
      'Kein Ersatz',
      'Holzwerkstatt II · 2 WS · höchstens 12 Plätze',
      'Töpfern · 1 WS',
    ]);
    await shot('UJ-15.E4', 'OfferingInfo');

    // Chor (Wed W2) is no alternative: INVALID_ARGUMENT, and the enrolment keeps none.
    const [asked] = await enrolmentsOf(page, server);
    const rpc = await rawRpc(page.request, server.url);
    try {
      const code = await firstValueFrom(
        rpc.transport.request(plans, plans.methods.setAlternative, {
          idempotencyKey: crypto.randomUUID(),
          studentId: '',
          enrolmentId: asked!.id,
          alternativeOfferingId: world.offerings['chor']!,
        }),
      ).then(
        () => GrpcStatus.OK,
        (error: { code?: GrpcStatus }) => error.code,
      );
      expect(code).toBe(GrpcStatus.INVALID_ARGUMENT);
    } finally {
      rpc.close();
    }
    expect((await enrolmentsOf(page, server))[0]!.alternativeOfferingId).toBe('');
  });

  test('19 WS and the band 22-24: the meter and the module count follow every pick in the planner and the search list @UJ-15.S13 @phone', async ({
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
      await bandOf22(admin);
    } finally {
      admin.close();
    }
    await noraWithHerPlan(office, page, server, mail, world);
    await page.getByTestId('shell.nav.plan').click();
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    await expect(page.getByTestId('plan.target')).toHaveText('Ziel 22–24 · 13 Module');
    await expect(page.getByTestId('plan.hint')).toHaveText('Noch 3 WS bis zu deinem Ziel. 1 Platz angefragt.');

    // Bewegung und Entspannung (Mon W5) and Handarbeit (Tue W3, requested) in the planner.
    await showDay(page, 1);
    await option(cell(page, 1, 5), 'Bewegung und Entspannung').click();
    await expect(page.getByTestId('plan.ws')).toHaveText('20');
    await expect(page.getByTestId('plan.target')).toHaveText('Ziel 22–24 · 14 Module');
    await expect(page.getByTestId('plan.hint')).toHaveText('Noch 2 WS bis zu deinem Ziel. 1 Platz angefragt.');
    await showDay(page, 2);
    await option(cell(page, 2, 3), 'Handarbeit').click();
    await expect(page.getByTestId('plan.ws')).toHaveText('21');
    await expect(page.getByTestId('plan.target')).toHaveText('Ziel 22–24 · 15 Module');
    await expect(page.getByTestId('plan.hint')).toHaveText('Noch 1 WS bis zu deinem Ziel. 2 Plätze angefragt.');
    await shot('UJ-15.S13', 'Planner');

    // Lesetagebuch (no fixed time) in the search list: 22 WS, the goal is reached.
    await page.getByTestId('plan.nav.search').click();
    await expect(page.getByTestId('browse.count')).toBeVisible();
    await page.getByTestId('browse.chip.free').click();
    await expect(page.getByTestId('browse.count')).toHaveText('23 Module');
    await expect(page.getByTestId('browse.ws')).toHaveText('21');
    await expect(page.getByTestId('browse.target')).toHaveText('Ziel 22–24 · 15 Module');
    await page.getByTestId('browse.q').fill('Lesetagebuch');
    await expect(page.getByTestId('browse.card.title')).toHaveText(['Lesetagebuch']);
    await page.getByTestId('browse.card').getByTestId('browse.card.act').click();
    await expect(page.getByTestId('browse.ws')).toHaveText('22');
    await expect(page.getByTestId('browse.target')).toHaveText('Ziel 22–24 · 16 Module');
    await expect(page.getByTestId('browse.hint')).toHaveText('Ziel erreicht.');
    await shot('UJ-15.S13', 'Browse');

    // A pending enrolment does not count: Mathematik: Gleichungen (Nur nach Absprache) waits for a decision.
    await page.getByTestId('browse.q').fill('Gleichungen');
    await expect(page.getByTestId('browse.card.title')).toHaveText(['Mathematik: Gleichungen']);
    await page.getByTestId('browse.card').getByTestId('browse.card.act').click();
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(page.getByTestId('browse.card.state')).toHaveText('Wartet auf Entscheid');
    await expect(page.getByTestId('browse.ws')).toHaveText('22');
  });

  test('the offering page of Holzwerkstatt II: texts, window, rules with the reason, places and the draw text @UJ-15.S9 @phone', async ({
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
      await bandOf22(admin);
      // Ten others ask for a place before the rule exists; Nora's Epoch 1 enrolment meets it.
      const one = await moduleId(admin, 'Holzwerkstatt I');
      const two = await moduleId(admin, 'Holzwerkstatt II');
      const epoch1 = await moveWindow(admin, 1, '2026-09-28', '2026-10-09');
      const first = await offer(admin, one, 'Lukas Meier', {
        epochId: epoch1,
        weekday: 4,
        firstWindow: 4,
        lastWindow: 5,
      });
      await describeOffering(
        admin,
        world.offerings['holz']!,
        'Holzwerkstatt II',
        {
          criteria: 'Anwesenheit, Werkstück, Lernkontrolle',
          goals: [
            'Ich kann genau messen und anreissen.',
            'Ich kann sicher sägen und feilen.',
            'Ich kann eine Holzverbindung herstellen.',
          ],
          info: 'Arbeitskleidung mitbringen',
        },
        { topic: 'Vogelhaus', room: 'Werkraum' },
      );
      const others = seed.roster.students.filter((s) => s.email && !s.persona && s.status === 'ACTIVE').slice(0, 10);
      for (const student of others) {
        const p = await newPage();
        await signIn(p, server, mail, student.email);
        await enrolAll(p, server, [world.offerings['holz']!, world.offerings['kochen']!]);
      }
      await setRules(admin, two, [{ requires: one }]);
      await noraAccepts(office, page, server, mail);
      await enrolAll(page, server, [first]);
      await askFor(page, server, world.offerings['holz']!);
    } finally {
      admin.close();
    }

    // From the list of Epoch 2: the search finds the offering, its card opens the page.
    await page.goto(`/plan/search?epoch=${world.epoch}&q=holzwerkstatt`);
    await page.getByTestId('browse.chip.free').click();
    await expect(page.getByTestId('browse.card')).toHaveCount(1);
    await shot('UJ-15.S9', 'Browse');
    await page.getByTestId('browse.card').getByTestId('browse.card.info').click();
    await expect(page.getByTestId('info.title')).toHaveText('Holzwerkstatt II');
    await expect(page.getByTestId('info.topic')).toHaveText('Thema dieser Epoche: Vogelhaus');
    await expect(page.getByTestId('info.desc')).not.toHaveText('');
    await expect(page.getByTestId('info.criteria')).toContainText('Anwesenheit, Werkstück, Lernkontrolle');
    await expect(page.getByTestId('info.goal')).toHaveCount(3);
    await expect(page.getByTestId('info.goals').locator('ol')).toHaveCount(1);
    await expect(page.getByTestId('info.extra')).toContainText('Arbeitskleidung mitbringen');
    await expect(page.getByTestId('info.subject')).toHaveText('Werken');
    await expect(page.getByTestId('info.kind')).toHaveText('Treffpunkt');
    await expect(page.getByTestId('info.kv.ws')).toHaveText('2 WS · zählen zu deinem Ziel von 22–24 WS');
    await expect(page.getByTestId('info.kv.window')).toHaveText('Dienstag, 13:30–15:45 (zwei Zeitfenster)');
    await expect(page.getByTestId('info.kv.room')).toHaveText('Werkraum');
    await expect(page.getByTestId('info.kv.teacher')).toHaveText('Lukas Meier');
    await expect(page.getByTestId('info.rule.met')).toHaveText('Erfüllt');
    await expect(page.getByTestId('info.rule.text')).toContainText('Holzwerkstatt I besucht');
    await expect(page.getByTestId('info.rule.detail')).toHaveText('In Epoche 1 besucht.');
    // 11 requests for 12 places: no draw is needed, so the page says nothing about it.
    await expect(page.getByTestId('info.places.big')).toHaveText('11 von 12 angefragt');
    await expect(page.getByTestId('info.places.draw')).toHaveCount(0);
    await shot('UJ-15.S9', 'OfferingInfo');

    // Kochen has more requests than places: the page names the day of the draw.
    await openOffering(page, world.offerings['kochen']!);
    await expect(page.getByTestId('info.places.big')).toHaveText('10 Anfragen für 8 Plätze');
    await expect(page.getByTestId('info.places.draw')).toHaveText(
      'Mehr Anfragen als Plätze: Am 09.10. entscheidet die Ziehung.',
    );
  });
});

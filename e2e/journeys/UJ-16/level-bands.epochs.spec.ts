import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  EPOCH3_DAY,
  EPOCH4_DAY,
  LEVEL_DAY,
  MAEL_OFFERINGS,
  NORA,
  type BandsWorld,
  bandsWorld,
  planOf,
  setTarget,
  submitFor,
  withdrawFor,
} from '../../fixtures/level-bands';
import type { Server } from '../../fixtures/harness';
import { signIn, signInByLink, storedFactor, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { noraAccepts } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { guardian } from '../../fixtures/behalf';
import { enrolFor, guardianAccepts } from '../../fixtures/week';

// UJ-16.S40, S41, E32, E33: the workload target per level and per student (slice 2D.25, feature epochs, boards Planner and
// CoachPlans; REQ-CUST-ACAD-048, ADR-23, ADR-27). The levels are those of UJ-17.S71 and *Mittelstufe* has the bands of UJ-17.S83
// (16–18 · 20–22). Leo Keller and Mael Wyss (*Mittelstufe*, Lukas Meier's coachees, Mirjam's and Reto's and Sandra's children)
// and Nora Keller (*Oberstufe*, Mirjam's too) are the students; the school admin writes the set-up through the domain services.

const SANDRA = 'sandra@example.ch';
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;

/** The row of a coachee by name. */
const row = (page: Page, name: string) =>
  page.getByTestId('coach.row').filter({ has: page.getByTestId('coach.row.name').getByText(name, { exact: true }) });

/** The way back to the list on a phone, where the plan is a view of its own. */
async function backToList(page: Page): Promise<void> {
  const back = page.getByTestId('coach.back');
  if (await back.isVisible()) await back.click();
}

/** The texts of the choice *Ziel in Wochenstunden*: the bands of the level and *Eigene Vorgabe*. */
const choice = (page: Page) => page.getByTestId('coach.bands').getByRole('button');

/** The notices that name a target. */
const targets = async (page: Page): Promise<string[]> => (await noticeList(page)).filter((t) => t.includes('Ziel'));

type Fixtures = { page: Page; server: Server; mail: Mail; newPage: () => Promise<Page> };

/** The set-up as the school admin writes it, at the clock of the journey. */
async function setUp(
  fx: Fixtures,
  day: string,
  options: { plans: boolean; mittel: boolean; mael: boolean; window?: boolean },
): Promise<BandsWorld> {
  await fx.server.clock.set(day);
  await fx.server.quiesce();
  await useSession(fx.page, 'karin');
  const world = await withRpc(fx.page, fx.server, (admin) => bandsWorld(admin, options));
  await fx.server.quiesce();
  return world;
}

/** Lukas Meier, signed in. */
async function lukasPage(fx: Fixtures): Promise<Page> {
  const { newPage } = fx;
  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  return lukas;
}

/** Reto Wyss (invited): the office invites him and he accepts, on his page. */
async function retoPage(fx: Fixtures): Promise<Page> {
  const { newPage } = fx;
  const reto = await newPage();
  await guardianAccepts(fx.page, reto, fx.server, fx.mail, guardian('Reto Wyss'));
  return reto;
}

/** A guardian signed in by the link in her mail. */
async function guardianPage(fx: Fixtures, email: string): Promise<Page> {
  const { newPage } = fx;
  const guardian = await newPage();
  await signInByLink(guardian, fx.server, fx.mail, email);
  return guardian;
}

/** Mael's plan of Epoch 3 with Lukas as the coach: opened in the coachees. */
async function openMael(lukas: Page): Promise<void> {
  await lukas.goto('/coachees');
  await expect(lukas.getByTestId('coach.over')).toContainText('Epoche 3');
  await row(lukas, 'Mael Wyss').click();
  await expect(lukas.getByTestId('coach.detail')).toBeVisible();
}

test.describe('UJ-16 the target of a plan follows the level of the student', () => {
  test('a new plan starts with a band of the level: Leo 16–18, Nora 22–24; the choice offers the bands of the level and Eigene Vorgabe; nobody is told @UJ-16.S40 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const fx = { page, server, mail, newPage };
    const w = await setUp(fx, EPOCH3_DAY, { plans: true, mittel: true, mael: true });
    const [lukas, mirjam] = [await lukasPage(fx), await guardianPage(fx, seed.people.mirjam.email)];
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);

    // UP-01 opens Leo's Epoch 3 planner (Mittelstufe, 3. Klasse): 22–24 is no band of his level, so the plan starts with 16–18.
    await mirjam.goto('/plan');
    await mirjam.getByTestId('plan.child').filter({ hasText: 'Leo' }).click();
    await expect(mirjam.getByTestId('plan.target')).toHaveText('Ziel 16–18 · 0 Module');
    await shot('UJ-16.S40', 'Planner', mirjam);
    // Nora (Oberstufe) opens hers: copied from her latest plan, a band of her level.
    await nora.goto('/plan');
    await expect(nora.getByTestId('plan.target')).toHaveText('Ziel 22–24 · 0 Module');
    await shot('UJ-16.S40', 'Planner', nora);

    // UP-04 opens both in Coachees: the choice offers the bands of the level of each, and Eigene Vorgabe.
    await lukas.goto('/coachees');
    await expect(lukas.getByTestId('coach.over')).toContainText('Epoche 3');
    await row(lukas, 'Leo Keller').click();
    await expect(choice(lukas)).toHaveText(['16–18', '20–22', 'Eigene Vorgabe']);
    await expect(choice(lukas).nth(0)).toHaveAttribute('aria-pressed', 'true');
    await expect(choice(lukas).nth(2)).toHaveAttribute('aria-pressed', 'false');
    await shot('UJ-16.S40', 'CoachPlans', lukas);
    await backToList(lukas);
    await row(lukas, NORA.name).click();
    await expect(choice(lukas)).toHaveText(['16–18', '22–24', '28', 'Eigene Vorgabe']);
    await expect(choice(lukas).nth(1)).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-16.S40', 'CoachPlans', lukas);

    // Creating the plans tells nobody a target: Leo and Nora each get a plan, with the same target as shown before.
    const told = [await targets(mirjam), await targets(lukas), await targets(nora)];
    await withRpc(page, server, async (admin) => {
      await enrolFor(admin, w.leo, w.offerings[MAEL_OFFERINGS[3].title]!);
      await enrolFor(admin, w.nora, w.offerings[MAEL_OFFERINGS[3].title]!);
    });
    await server.quiesce();
    await withRpc(lukas, server, async (rpc) => {
      expect(await planOf(rpc, w.leo, w.epoch3)).toMatchObject({ target: '160-180', individual: false, minimum: 160 });
      expect(await planOf(rpc, w.nora, w.epoch3)).toMatchObject({ target: '220-240', individual: false, minimum: 160 });
    });
    expect([await targets(mirjam), await targets(lukas), await targets(nora)]).toEqual(told);
  });

  test('UP-04 enters Eigene Vorgabe 20–21 for Mael: the hint, the minimum of the plan, the notice to his parents, Reto’s planner follows live @UJ-16.S41 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const fx = { page, server, mail, newPage };
    const w = await setUp(fx, EPOCH3_DAY, { plans: false, mittel: true, mael: true });
    // Mael's plan is submitted (for him, by the school admin), so the planner has no pinned submit button over the epoch choice.
    await withRpc(page, server, (admin) => submitFor(admin, w.mael, w.epoch3));
    const [lukas, reto, sandra] = [await lukasPage(fx), await retoPage(fx), await guardianPage(fx, SANDRA)];
    await reto.goto('/plan');
    await expect(reto.getByTestId('plan.target')).toHaveText('Ziel 16–18 · 4 Module');
    const lukasBefore = await noticeList(lukas);

    await openMael(lukas);
    await expect(lukas.getByTestId('coach.hint.text')).toHaveText('20,5 Wochenstunden: im Ziel 16–18.');
    await expect(choice(lukas)).toHaveText(['16–18', '20–22', 'Eigene Vorgabe']);
    await lukas.getByTestId('coach.band.own').click();
    await lukas.getByTestId('coach.own.from').fill('20');
    await lukas.getByTestId('coach.own.to').fill('21');
    await shot('UJ-16.S41', 'CoachPlans', lukas);
    await lukas.getByTestId('coach.own.save').click();

    // Saved: the hint names the own target, the choice shows it pressed and no band; the minimum of this plan is 20 WS.
    await expect(lukas.getByTestId('coach.hint.text')).toHaveText(
      '20,5 Wochenstunden: im Ziel 20–21 (eigene Vorgabe).',
    );
    await expect(choice(lukas).nth(2)).toHaveAttribute('aria-pressed', 'true');
    await expect(choice(lukas).nth(0)).toHaveAttribute('aria-pressed', 'false');
    await expect(choice(lukas).nth(1)).toHaveAttribute('aria-pressed', 'false');
    await shot('UJ-16.S41', 'CoachPlans', lukas);
    await withRpc(lukas, server, async (rpc) => {
      expect(await planOf(rpc, w.mael, w.epoch3)).toEqual({
        target: '200-210',
        individual: true,
        minimum: 200,
        bands: ['160-180', '200-220'],
      });
    });

    // Reto's open planner follows live; both parents get the notice from Lukas Meier, who gets none himself.
    await expect(reto.getByTestId('plan.target')).toHaveText('Ziel 20–21 (eigene Vorgabe) · 4 Module');
    await shot('UJ-16.S41', 'Planner', reto);
    const text = 'Ziel von Mael ab Epoche 3: 16–18 → 20–21 WS (eigene Vorgabe).';
    for (const parent of [reto, sandra]) {
      expect((await noticeList(parent))[0]).toBe(text);
      await expect(parent.getByTestId('notifications.entry.by').first()).toContainText('Lukas Meier');
    }
    expect(await noticeList(lukas)).toEqual(lukasBefore);
  });

  test('a target of 21 to 20 or 0 to 18 is refused; Reto, Nora and Petra Lang are refused through the raw RPC; the plan below the minimum of 20 WS needs a reason @UJ-16.E32', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const fx = { page, server, mail, newPage };
    const w = await setUp(fx, EPOCH3_DAY, { plans: false, mittel: true, mael: true });
    const [lukas, reto, sandra] = [await lukasPage(fx), await retoPage(fx), await guardianPage(fx, SANDRA)];
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    const petraPage = await newPage();
    await signIn(petraPage, server, mail, petra.email);
    // The state of UJ-16.S41: Mael's plan holds the individual target 20–21.
    await withRpc(lukas, server, async (rpc) => {
      expect(await setTarget(rpc, w.mael, w.epoch3, { from: 200, to: 210 })).toBeUndefined();
    });
    await server.quiesce();
    const before = [await noticeList(reto), await noticeList(sandra), await noticeList(lukas)];

    // 21 to 20, then 0 to 18: the message next to the fields, nothing saved.
    await openMael(lukas);
    await lukas.getByTestId('coach.band.own').click();
    await lukas.getByTestId('coach.own.from').fill('21');
    await lukas.getByTestId('coach.own.to').fill('20');
    await lukas.getByTestId('coach.own.save').click();
    await expect(lukas.getByTestId('coach.own.error')).toHaveText('Von muss grösser als 0 und höchstens bis sein.');
    await shot('UJ-16.E32', 'CoachPlans', lukas);
    await lukas.getByTestId('coach.own.from').fill('0');
    await lukas.getByTestId('coach.own.to').fill('18');
    await lukas.getByTestId('coach.own.save').click();
    await expect(lukas.getByTestId('coach.own.error')).toHaveText('Von muss grösser als 0 und höchstens bis sein.');
    await withRpc(lukas, server, async (rpc) => {
      expect(await planOf(rpc, w.mael, w.epoch3)).toMatchObject({ target: '200-210', individual: true });
      // The server refuses the same ranges with INVALID_ARGUMENT "target".
      expect(await setTarget(rpc, w.mael, w.epoch3, { from: 210, to: 200 })).toBe('3:target');
      expect(await setTarget(rpc, w.mael, w.epoch3, { from: 0, to: 180 })).toBe('3:target');
    });

    // Reto, Nora and Petra Lang call SetTargetBand for Mael with 20–22: PERMISSION_DENIED, nothing changes.
    for (const who of [reto, nora, petraPage]) {
      const refused = await withRpc(who, server, (rpc) => setTarget(rpc, w.mael, w.epoch3, { from: 200, to: 220 }));
      expect(refused).toMatch(/^7:/);
    }
    await withRpc(lukas, server, async (rpc) => {
      expect(await planOf(rpc, w.mael, w.epoch3)).toMatchObject({ target: '200-210', individual: true });
    });
    expect([await noticeList(reto), await noticeList(sandra)]).toEqual(before.slice(0, 2));

    // Reto submits the plan; then 1 WS is taken out: 19.5 WS, 0.5 below the minimum of this plan (the individual from, 20 WS).
    await reto.goto('/plan');
    await reto.getByTestId('plan.submit').click();
    await expect(reto.getByTestId('plan.state')).toHaveText('Eingereicht');
    await withRpc(lukas, server, (rpc) => withdrawFor(rpc, w.mael, w.epoch3, w.offerings[MAEL_OFFERINGS[2].title]!));
    await expect(lukas.getByTestId('coach.hint.text')).toHaveText('19,5 Wochenstunden, 0,5 unter dem Minimum (20 WS).');
    await expect(lukas.getByTestId('coach.confirm')).toHaveText('Trotzdem bestätigen');
    await lukas.getByTestId('coach.confirm').click();
    await expect(lukas.getByTestId('coach.reason.error')).toHaveText('Ohne Begründung bleibt der Plan eingereicht.');
    await expect(lukas.getByTestId('coach.detail.state')).toHaveText('Eingereicht');
    await shot('UJ-16.E32', 'CoachPlans', lukas);
    await lukas.getByTestId('coach.reason').fill('schriftliche Vereinbarung mit den Eltern');
    await lukas.getByTestId('coach.confirm').click();
    await expect(lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await expect(lukas.getByTestId('coach.detail.override')).toHaveText('Ausnahme');
    await shot('UJ-16.E32', 'CoachPlans', lukas);
  });

  test('Mael’s level by hand is Oberstufe: his Epoch 4 plan starts with 16–18, the choice offers the bands of Oberstufe, Epoch 3 keeps 20–21 @UJ-16.E33', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const fx = { page, server, mail, newPage };
    const w = await setUp(fx, EPOCH3_DAY, { plans: false, mittel: true, mael: true });
    const lukas = await lukasPage(fx);
    // Reto accepts his invitation now and signs in again once the clock has run on (his session ends with the days).
    await retoPage(fx);
    // The state of UJ-16.S41: Mael's plan of Epoch 3 holds the individual target 20–21, set for Mittelstufe.
    await withRpc(lukas, server, async (rpc) => {
      expect(await setTarget(rpc, w.mael, w.epoch3, { from: 200, to: 210 })).toBeUndefined();
    });

    // On 2027-01-11 UP-04 sets Mael's level for 2026/27 by hand to Oberstufe.
    await server.clock.set(LEVEL_DAY);
    await server.quiesce();
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.over').waitFor();
    await row(lukas, 'Mael Wyss').click();
    await lukas.getByTestId('level.change').click();
    await lukas.getByTestId('level.form').getByLabel('Oberstufe').check();
    await lukas.getByTestId('level.save').click();
    await expect(lukas).toHaveURL(/\/coachees/);
    await expect(lukas.getByTestId('coach.detail.level')).toContainText('Oberstufe');

    // On 2027-02-01 (the Epoch 4 window is open) Reto opens Mael's Epoch 4 planner: the lowest band of Oberstufe.
    await server.clock.set(EPOCH4_DAY);
    await server.quiesce();
    const reto = await guardianPage(fx, 'reto@example.ch');
    await reto.goto('/plan');
    await expect(reto.getByTestId('plan.target')).toHaveText('Ziel 16–18 · 0 Module');
    await shot('UJ-16.E33', 'Planner', reto);
    // UP-04 opens it in Coachees: the choice offers the bands of Oberstufe.
    // His session of the run ended a week after the fixture instant: UP-04 signs in again, with his stored second factor.
    storedFactor(server, 'lukas', seed.people.lukas.email);
    const lukasLater = await newPage();
    await signIn(lukasLater, server, mail, seed.people.lukas.email);
    await lukasLater.goto('/coachees');
    await expect(lukasLater.getByTestId('coach.over')).toContainText('Epoche 4');
    await row(lukasLater, 'Mael Wyss').click();
    await expect(choice(lukasLater)).toHaveText(['16–18', '22–24', '28', 'Eigene Vorgabe']);
    await expect(choice(lukasLater).nth(0)).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-16.E33', 'CoachPlans', lukasLater);
    await withRpc(lukasLater, server, async (rpc) => {
      expect(await planOf(rpc, w.mael, '')).toMatchObject({ target: '160-180', individual: false, minimum: 160 });
      // The Epoch 3 plan keeps the individual target of Mittelstufe, and its minimum.
      expect(await planOf(rpc, w.mael, w.epoch3)).toMatchObject({ target: '200-210', individual: true, minimum: 200 });
    });
    await backToList(lukasLater);
    await lukasLater.getByTestId('coach.epoch').selectOption({ label: 'Epoche 3 · 2026/27' });
    await row(lukasLater, 'Mael Wyss').click();
    await expect(lukasLater.getByTestId('coach.hint.text')).toHaveText(
      '20,5 Wochenstunden: im Ziel 20–21 (eigene Vorgabe).',
    );
    await expect(lukasLater.getByTestId('coach.band.own')).toHaveAttribute('aria-pressed', 'true');
  });
});

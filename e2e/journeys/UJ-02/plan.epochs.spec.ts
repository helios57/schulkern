import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { expect, test } from '../../fixtures';
import { option, showDay } from '../../fixtures/behalf';
import { NORA, coacheeId } from '../../fixtures/coach';
import { signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraAccepts, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { epochOf, moduleId, offer } from '../../fixtures/warnings';

// UJ-02.S2: Nora builds her epoch plan of 13 offerings, one of them in the search list, and submits it (slice
// 2C.3 finishes the step with her coach's list, feature epochs, boards Planner, Browse and CoachPlans). The
// day is the journey's, 2026-10-06. Her coach Lukas Meier (UP-04) and her mother (UP-01) have pages.

const PICKS: readonly [number, number, string][] = [
  [1, 1, 'Lernzeit'],
  [1, 2, 'Geschichte: Entdeckungen'],
  [1, 3, 'Englisch A2'],
  [1, 4, 'Mathematik: Prozentrechnen'],
  [2, 1, 'Französisch B1'],
  [2, 2, 'Geografie: Alpen · G1'],
  [2, 4, 'Holzwerkstatt II'],
  [3, 1, 'Deutsch: Erzählen'],
  [4, 1, 'Naturlehre: Wasser · G1'],
  [4, 2, 'Geometrie: Dreiecke'],
  [4, 4, 'Theater'],
  [5, 1, 'Deutsch: Rechtschreibung'],
  [5, 2, 'Klassenrat'],
];

test.describe('UJ-02 the epoch plan', () => {
  test('13 picks, one from the search list: no warning, Holzwerkstatt II asked for, 19 WS, submitted, the coach sees it live and the mother read-only @UJ-02.S2 @phone', async ({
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
    try {
      await plannerWorld(admin);
      // Lernzeit of Mon W1 counts neither as a module nor in WS.
      await offer(admin, await moduleId(admin, 'Lernzeit'), 'Lukas Meier', {
        epochId: (await epochOf(admin, 2)).id,
        weekday: 1,
        firstWindow: 1,
        lastWindow: 1,
      });
    } finally {
      admin.close();
    }
    const [lukas, mirjam] = await Promise.all([newPage(), newPage()]);
    await Promise.all([
      noraAccepts(office, page, server, mail),
      useSession(lukas, 'lukas'),
      signInByLink(mirjam, server, mail, seed.people.mirjam.email),
    ]);
    // Nora's band is 22–24, the school's second (the coach set it).
    const rpc = await rawRpc(lukas.request, server.url);
    try {
      const coach = CoachServiceDefinition;
      await firstValueFrom(
        rpc.transport.request(coach, coach.methods.setTargetBand, {
          idempotencyKey: crypto.randomUUID(),
          target: undefined,
          studentId: await coacheeId(rpc, NORA.name),
          epochId: '',
          band: 2,
        }),
      );
    } finally {
      rpc.close();
    }
    await lukas.goto('/coachees');
    const row = lukas.getByTestId('coach.row').filter({ hasText: NORA.name });
    await expect(row.getByTestId('coach.row.state')).toHaveCount(0);

    // Chor: found in the search list by typing "chor".
    await page.goto('/plan/search');
    await page.getByTestId('browse.q').fill('chor');
    await expect(page.getByTestId('browse.card.title')).toHaveText(['Chor']);
    await expect(page.getByTestId('browse.card.act')).toHaveText('Einschreiben');
    await shot('UJ-02.S2', 'Browse');
    await page.getByTestId('browse.card.act').click();
    // Chor holds Wed W2 now: the card leaves the list of free windows and the meter counts it.
    await expect(page.getByTestId('browse.ws')).toHaveText('1');

    // The others in the week planner; Chor stands in Wed W2 at once.
    await page.goto('/plan');
    await showDay(page, 3);
    await expect(option(page, 3, 2, 'Chor')).toHaveAttribute('aria-checked', 'true');
    for (const [day, window, title] of PICKS) {
      await showDay(page, day);
      const pick = option(page, day, window, title);
      await pick.click();
      await expect(pick).toHaveAttribute('aria-checked', 'true');
      // No pick carries a warning: nothing waits for a decision.
      await expect(pick.getByTestId('plan.option.chip')).toHaveCount(title === 'Holzwerkstatt II' ? 1 : 0);
    }
    await showDay(page, 2);
    await expect(option(page, 2, 4, 'Holzwerkstatt II').getByTestId('plan.option.chip')).toHaveText('Platz angefragt');
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    await expect(page.getByTestId('plan.target')).toHaveText('Ziel 22–24 · 13 Module');
    await expect(page.getByTestId('plan.hint')).toContainText('Noch 3 WS bis zu deinem Ziel.');
    await shot('UJ-02.S2', 'Planner');

    await page.getByTestId('plan.submit').click();
    await expect(page.getByTestId('plan.state')).toHaveText('Eingereicht');

    // The plan appears live on the coach's list; the mother sees it read-only.
    await expect(row.getByTestId('coach.row.state')).toHaveText('Eingereicht');
    await row.click();
    await shot('UJ-02.S2', 'CoachPlans', lukas);
    await mirjam.goto('/plan');
    await mirjam.getByTestId('plan.child').filter({ hasText: 'Nora' }).click();
    await expect(mirjam.getByTestId('plan.state')).toHaveText('Eingereicht');
    await expect(mirjam.getByTestId('plan.readonly')).toBeVisible();
    await expect(mirjam.getByTestId('plan.submit')).toHaveCount(0);
  });
});

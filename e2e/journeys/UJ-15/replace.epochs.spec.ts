import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { NORA } from '../../fixtures/coach';
import { cell, option, showDay } from '../../fixtures/behalf';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraWithHerPlan, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, epochOf, offer } from '../../fixtures/warnings';

// UJ-15.S2: choosing another offering replaces the choice (slice 2C.9, feature epochs, boards Planner and
// TeacherModule). Nora (13 picks, 19 WS) picks Freies Schreiben (Tue W2, 1 WS) instead of Geografie: Alpen · G1
// (Tue W2, 1.5 WS); Petra Lang teaches Geografie and has its participant list open. The day is the journey's.

test.describe('UJ-15 replacing a choice', () => {
  test('one step: Geografie is removed, Freies Schreiben confirmed, no clash, 18,5 WS, the teacher’s list loses her live @UJ-15.S2 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    // Petra Lang signs in first: the offerings made below send her notices, and the sign-in link must be her only new mail.
    const petra = await newPage();
    await signIn(petra, server, mail, seed.roster.staff.find((s) => s.name === 'Petra Lang')!.email);
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let world: Awaited<ReturnType<typeof plannerWorld>>;
    try {
      world = await plannerWorld(admin);
      await offer(
        admin,
        await createModule(admin, 'Freies Schreiben', 'Deutsch', ModuleKind.MODULE_KIND_GUIDED, 10),
        'Ruth Ammann',
        {
          epochId: (await epochOf(admin, 2)).id,
          weekday: 2,
          firstWindow: 2,
          lastWindow: 2,
        },
      );
    } finally {
      admin.close();
    }
    await noraWithHerPlan(office, page, server, mail, world);
    await petra.goto(`/modules/offering/${world.offerings['geo1']!}`);
    await expect(petra.getByTestId('tm.participant.name')).toHaveText([NORA.name]);

    // Tue W2 holds Geografie; one tap on Freies Schreiben replaces it.
    await page.goto('/plan');
    await showDay(page, 2);
    await expect(option(page, 2, 2, 'Geografie: Alpen · G1')).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.ws')).toHaveText('19');
    const free = option(page, 2, 2, 'Freies Schreiben');
    await free.click();
    await expect(free).toHaveAttribute('aria-checked', 'true');
    await expect(option(page, 2, 2, 'Geografie: Alpen · G1')).toHaveAttribute('aria-checked', 'false');
    await expect(cell(page, 2, 2).locator('[aria-checked="true"]')).toHaveCount(1);
    await expect(free.getByTestId('plan.option.chip')).toHaveCount(0);
    await expect(free.getByTestId('plan.option.doubled')).toHaveCount(0);
    await expect(page.getByTestId('plan.sheet.warning')).toHaveCount(0);
    await expect(page.getByTestId('plan.ws')).toHaveText('18,5');
    await shot('UJ-15.S2', 'Planner');

    // The participant list of Geografie loses her live.
    await expect(petra.getByTestId('tm.participant')).toHaveCount(0);
    await expect(petra.getByTestId('tm.participants.none')).toBeVisible();
    await shot('UJ-15.S2', 'TeacherModule', petra);
  });
});

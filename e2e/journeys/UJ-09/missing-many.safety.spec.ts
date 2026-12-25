import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { endByRpc, plannedAtLernwil, readAlarm, startByRpc, tapsAt, tickTheRest } from '../../fixtures/alarm';
import { EvacuationState, EvacuationWho } from '../../../frontend/src/gen/schulkern/safety/v1/evacuation';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-09.S96: several children are missing after one alarm (slice 7B.10; REQ-CUST-SAFE-015, issue 512, boards Dashboard, MissingCase). It needs the feature
// safety. The day is Tuesday 2027-01-12.

const JULIA = 'Julia Widmer';

/** What stands on the screen without scrolling is the page of the child, not only the red box above it. */
async function onHerPage(page: Page, name: string): Promise<void> {
  await expect(page.getByTestId('missing.name')).toContainText(name);
  await expect(page.getByTestId('missing.name')).toBeInViewport();
}

test.describe('UJ-09 several children are missing after one drill', () => {
  test('one red box holds every name, each opens her case, and only a closed case leaves it @UJ-09.S96 @phone', async ({
    page: karin,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const claudia = await newPage();
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server);
    await server.clock.set(tapsAt('14:05'));
    storedFactor(server, 'karin', seed.people.karin.email);
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await signIn(karin, server, mail, seed.people.karin.email);
    const id = await startByRpc(claudia, server, 'drill');
    const others = (await readAlarm(claudia, server, id)).people
      .filter((p) => p.who === EvacuationWho.EVACUATION_WHO_CHILD && p.state === EvacuationState.EVACUATION_STATE_OPEN)
      .map((p) => p.fullName)
      .filter((name) => name !== JULIA)
      .slice(0, 2);
    const [second, third] = others as [string, string];
    await tickTheRest(claudia, server, id, [JULIA, second, third]);
    await endByRpc(claudia, server, id);

    await karin.goto('/overview');
    const box = karin.getByTestId('missing.group');
    const title = karin.getByTestId('missing.group.title');
    const names = karin.getByTestId('missing.group.case');
    await expect(title).toHaveText('3 Kinder fehlen nach der Übung in Lernwil');
    await expect(names).toHaveCount(3);
    for (const name of [JULIA, second, third]) await expect(names.filter({ hasText: name })).toBeVisible();
    await expect(karin.getByTestId('missing.card')).toHaveCount(0);
    await shot('UJ-09.S96', 'Dashboard');

    // Her name opens her case, and the box makes room for it without losing anybody.
    await names.filter({ hasText: JULIA }).click();
    await onHerPage(karin, JULIA);
    await expect(title).toHaveText('3 Kinder fehlen nach der Übung in Lernwil');
    await expect(names.first()).toBeHidden();
    await shot('UJ-09.S96', 'MissingCase');
    await karin.getByTestId('missing.close').click();
    await expect(karin.getByTestId('missing.closing')).toBeVisible();

    // The next one: nothing of Julia stays, not even the question.
    await title.click();
    await expect(names.filter({ hasText: JULIA })).toHaveAttribute('aria-current', 'page');
    await names.filter({ hasText: second }).click();
    await onHerPage(karin, second);
    await expect(karin.getByTestId('missing.closing')).toHaveCount(0);
    await expect(names.first()).toBeHidden();
    await karin.getByTestId('missing.close').click();
    await karin.getByTestId('missing.close.yes').click();
    await expect(karin.getByTestId('missing.end')).toBeVisible();
    await expect(title).toHaveText('2 Kinder fehlen nach der Übung in Lernwil');
    await title.click();
    await expect(names).toHaveCount(2);
    await expect(box).not.toContainText(second);

    // With one of them left her card stands there as ever, and not above her own page.
    await names.filter({ hasText: third }).click();
    await onHerPage(karin, third);
    await karin.getByTestId('missing.close').click();
    await karin.getByTestId('missing.close.yes').click();
    await expect(karin.getByTestId('missing.end')).toBeVisible();
    await expect(title).toHaveText('1 Kind fehlt nach der Übung in Lernwil');
    await karin.goto('/overview');
    await expect(karin.getByTestId('missing.card.title')).toContainText(JULIA);
    await karin.getByTestId('missing.open').click();
    await onHerPage(karin, JULIA);
    await expect(box).toHaveCount(0);
    await expect(karin.getByTestId('missing.card')).toHaveCount(0);
  });
});

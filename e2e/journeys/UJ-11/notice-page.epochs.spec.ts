import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { openEntry } from '../../fixtures/nav';
import { signIn, useSession } from '../../fixtures/login';
import { moveCoach } from '../../fixtures/deputy';
import { seed } from '../../fixtures/seed';
import { studentIds } from '../../fixtures/week';

// UJ-11.S70 (issue #509, feature epochs, boards Notifications, MyWeek; REQ-CUST-COMM-005): a notice opens as a page of its own, its button leads on,
// and the page it leads to has the arrow back to the list.

test.describe('UJ-11 the page of a notice', () => {
  test('Mirjam reads the whole notice, goes on to the week of Leo and back to her place in the list @UJ-11.S70 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    // Many notices, so the list has a place to come back to.
    await withRpc(office, server, async (rpc) => {
      const leo = (await studentIds(rpc)).get('Leo Keller')!;
      for (const coach of [
        'Petra Lang',
        'Lukas Meier',
        'Petra Lang',
        'Lukas Meier',
        'Petra Lang',
        'Lukas Meier',
        'Petra Lang',
        'Lukas Meier',
        'Petra Lang',
      ])
        await moveCoach(rpc, [leo], coach);
    });
    await server.quiesce();
    await signIn(page, server, mail, seed.people.mirjam.email);
    await page.goto('/notifications');
    const entries = page.getByTestId('notifications.entry');
    await expect(entries).toHaveCount(9);
    const weight = (nth: number) =>
      entries
        .nth(nth)
        .getByTestId('notifications.entry.what')
        .evaluate((e) => Number(getComputedStyle(e).fontWeight));
    expect(await weight(7)).toBeGreaterThan(600);
    await entries.nth(7).scrollIntoViewIfNeeded();
    const place = await page.getByTestId('shell.main').evaluate((e) => e.scrollTop);
    expect(place).toBeGreaterThan(0);

    await entries.nth(7).getByTestId('notifications.entry.open').click();
    await expect(page.getByTestId('notice.what')).toHaveText('Coach von Leo: Petra Lang → Lukas Meier');
    await expect(page.getByTestId('notice.topic')).toHaveText('Coach-Wechsel');
    await expect(page.getByTestId('notice.by')).toHaveText('Karin Tobler (Schulleitung)');
    await expect(page.getByTestId('notice.when')).toHaveText('Heute, 08:00');
    await expect(page.getByTestId('shell.bell.count')).toHaveText('8');
    await expect(page.getByTestId('notice.go')).toHaveText('Zur Woche von Leo');
    await shot('UJ-11.S70', 'Notifications');
    await page.getByTestId('notice.go').click();
    await expect(page.getByTestId('week.title')).toContainText('Leo');
    await expect(page.getByTestId('shell.back.notices')).toHaveText('Zurück zu den Mitteilungen');
    await shot('UJ-11.S70', 'MyWeek');

    await page.getByTestId('shell.back.notices').click();
    await expect(page).toHaveURL('/notifications');
    await expect(entries).toHaveCount(9);
    expect(await weight(7)).toBeLessThan(500);
    await expect.poll(() => page.getByTestId('shell.main').evaluate((e) => e.scrollTop)).toBe(place);
    // From the list on she goes her own ways: no arrow to the notices.
    await openEntry(page, 'start');
    await expect(page.getByTestId('week.title')).toBeVisible();
    await expect(page.getByTestId('shell.back.notices')).toHaveCount(0);
  });
});

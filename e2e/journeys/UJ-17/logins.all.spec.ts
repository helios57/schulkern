import { expect, test } from '../../fixtures';
import { finnsWorld } from '../../fixtures/evaluation';
import { codeOf, withRpc } from '../../fixtures/health';
import { LOGINS, enterLogin, lookAway, openChild, openLogins, reveal, row, serviceIds } from '../../fixtures/logins';
import { renewFactor, signIn, useSession } from '../../fixtures/login';
import { PETRA } from '../../fixtures/deputy';
import { seed } from '../../fixtures/seed';

// UJ-17.S137, E133: a teacher and the logins of the children in her modules (issue #398, features epochs and logins, project `all`; board Logins). Finn
// Gerber and Tim Aebi, coachees of Lukas Meier, are in Petra Lang's *Deutsch: Rechtschreibung* of Epoch 2 (fixtures/evaluation.ts).

test.describe('UJ-17 the logins of the children a teacher teaches', () => {
  test('Petra opens the login of a child of her module, but does not change it @UJ-17.S137 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    const w = await finnsWorld(server, office);
    const finn = w.ids.get('Finn Gerber')!;
    // Her session is of the fixture instant, later than the day of this journey: saving a password needs a second factor of now.
    await renewFactor(office, server, 'karin', seed.people.karin.email);
    await withRpc(office, server, async (rpc) => {
      const services = await serviceIds(rpc);
      await enterLogin(rpc, finn, services[LOGINS.account]!, 'finn.gerber', 'Neu-4711');
    });
    await server.clock.set('2026-11-02T08:00:00+01:00');
    await server.quiesce();
    await signIn(page, server, mail, PETRA.email);
    await openLogins(page);
    await expect(page.getByTestId('logins.row')).toHaveCount(13); // her eleven coachees, Finn and Tim
    const part = await openChild(page, 'Gerber Finn', LOGINS.account);
    await expect(part.getByTestId('login.edit')).toHaveCount(0);
    await part.getByTestId('login.reveal').click();
    await expect(part.getByTestId('login.text').nth(1)).toHaveText('Neu-4711');
    await expect(page.getByTestId('login.print')).toBeVisible();
    await shot('UJ-17.S137', 'Logins');
    // The log says since when she teaches Finn and who entered him into her module.
    await useSession(office, 'karin');
    await office.goto('/logins/log');
    await office.getByTestId('log.person').selectOption({ label: 'Petra Lang' });
    await expect(office.getByTestId('log.row.why')).toHaveText([
      'unterrichtet seit 26.10.2026, eingeschrieben von Karin Tobler',
    ]);
    await shot('UJ-17.S137', 'LoginLog', office);
  });

  test('the epoch is over: the tab Petra left open shows and opens nothing of the child any more @UJ-17.E133', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    const w = await finnsWorld(server, office);
    const finn = w.ids.get('Finn Gerber')!;
    // Her session is of the fixture instant, later than the day of this journey: saving a password needs a second factor of now.
    await renewFactor(office, server, 'karin', seed.people.karin.email);
    const account = await withRpc(office, server, async (rpc) => {
      const services = await serviceIds(rpc);
      await enterLogin(rpc, finn, services[LOGINS.account]!, 'finn.gerber', 'Neu-4711');
      return services[LOGINS.account]!;
    });
    await server.clock.set('2026-12-18T23:50:00+01:00');
    await server.quiesce();
    await signIn(page, server, mail, PETRA.email);
    await openLogins(page);
    const part = await openChild(page, 'Gerber Finn', LOGINS.account);
    await part.getByTestId('login.reveal').click();
    await expect(part.getByTestId('login.text').nth(1)).toHaveText('Neu-4711');
    // The epoch ends with that day; her session goes on, and Finn's password still stands there. The next thing she does closes him.
    await server.clock.set('2026-12-19T00:00:00+01:00');
    await expect(part.getByTestId('login.minute')).toBeVisible();
    await page.getByTestId('login.print').click();
    await expect(page.getByTestId('login.lost')).toContainText(
      'Du kannst die Zugangsdaten dieses Kindes nicht mehr sehen.',
    );
    await expect(row(page, 'Gerber Finn')).toHaveCount(0);
    await expect(page.locator('main')).not.toContainText('Neu-4711');
    await expect(page.locator('main')).not.toContainText('finn.gerber');
    await page.getByTestId('logins.search').fill('finn');
    await expect(page.getByTestId('logins.row.other')).toHaveText('Das Sekretariat oder der Coach kann weiterhelfen.');
    await shot('UJ-17.E133', 'Logins');
    await lookAway(page);
    await expect(page.getByTestId('logins.open')).toHaveCount(0);
    expect(await withRpc(page, server, (rpc) => codeOf(reveal(rpc, finn, account)))).toBe(7);
  });
});

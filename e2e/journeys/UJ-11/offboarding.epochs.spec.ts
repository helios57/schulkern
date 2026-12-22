import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SessionServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { expect, test } from '../../fixtures';
import { type CoachWorld, NORA, coachWorld } from '../../fixtures/coach';
import { PETRA, fillExit, lukasHasMia, openStaffPage } from '../../fixtures/exit';
import type { Server } from '../../fixtures/harness';
import { START, confirmLink, renewFactor, signIn, storedFactor, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-11.S4, S41, E4, E40: a staff member leaves (slice 5C.3, feature epochs, because he hands over coachees and
// offerings). The day is that of the planner's journeys, Tuesday 2026-10-06; Lukas Meier's last day is Friday.

const { karin, lukas, andrea } = seed.people;
const LAST_DAY = '09.10.2026';
const END_OF_DAY = '2026-10-09T23:59:00+02:00';
const THANKS = 'Danke, dass du übernimmst.';

/** The newest entry of a person's notification list. */
async function newestNotice(page: Page) {
  await page.goto('/notifications');
  return page.getByTestId('notifications.entry').first();
}

/** Karin signed in with a fresh second factor, on the journey's day. */
async function office(page: Page, server: Server): Promise<void> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(page, 'karin');
  await renewFactor(page, server, 'karin', karin.email);
}

test.describe('UJ-11 the exit of a staff member', () => {
  test('planned with a successor, carried out at the end of the day: coachees and offerings go over, all are told @UJ-11.S4 @phone', async ({
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w: CoachWorld = await coachWorld(server, mail, newPage, { mirjam: true });
    const petra = await newPage();
    // Before anything is saved the form says what goes to Petra, what ends and what stays; she signs in meanwhile, nobody is told yet.
    const fillIn = async () => {
      await lukasHasMia(w.office, server);
      await renewFactor(w.office, server, 'karin', karin.email);
      await openStaffPage(w.office, lukas.name);
      await w.office.getByTestId('people.exit.open').click();
      await expect(w.office.getByTestId('people.exit.form.title')).toBeFocused();
      await fillExit(w.office, LAST_DAY, PETRA.name);
      await expect(w.office.getByTestId('people.exit.items')).toContainText(
        'Klassenleitung 3./4. Klasse · 10 Coachees · ',
      );
      await expect(w.office.getByTestId('people.exit.items')).toContainText(/\d+ Angebote · \d+ Module/);
      await expect(w.office.getByTestId('people.exit.ends')).toContainText('Rolle: Lehrperson');
      await expect(w.office.getByTestId('people.exit.stays')).toContainText('Elternteil von Mia Meier');
      await w.office.getByTestId('people.exit.message').fill(THANKS);
      await shot('UJ-11.S4', 'PersonDetail', w.office);
    };
    await Promise.all([fillIn(), signIn(petra, server, mail, PETRA.email)]);
    await w.office.getByTestId('people.exit.save').click();
    await expect(w.office.getByTestId('people.exit.planned.text')).toHaveText(
      `${LAST_DAY}, 23:59 · Nachfolge ${PETRA.name}. Bis dahin arbeitet ${lukas.name} wie bisher.`,
    );
    await expect(w.office.getByTestId('people.exit.chip')).toHaveText(`Austritt am ${LAST_DAY}`);

    // The two are told at once; for the families nothing has changed.
    const his = await newestNotice(w.lukas);
    await expect(his).toContainText('Dein Austritt');
    await expect(his).toContainText(THANKS);
    const hers = await newestNotice(petra);
    await expect(hers).toContainText(`Austritt von ${lukas.name}`);
    await expect(hers).toContainText('Du bist die Nachfolge');
    const mother = w.mirjam!;
    await mother.goto('/');
    await expect(mother.getByTestId('week.kid.coach')).toHaveText(lukas.name);
    await expect(mother.getByTestId('week.kid.coach.new')).toHaveCount(0);

    // Friday, 23:59.
    await server.clock.set(END_OF_DAY);
    await server.quiesce();
    await expect(w.lukas).toHaveURL('/login');
    await expect(mother.getByTestId('week.kid.coach')).toHaveText(PETRA.name);
    await expect(mother.getByTestId('week.kid.coach.new')).toHaveText(`Neu seit ${LAST_DAY}`);

    // The successor reads what she took over; the family and the enrolled student of the new coach and the new teacher.
    const taken = await newestNotice(petra);
    await expect(taken).toContainText(`Übergabe von ${lukas.name}`);
    await expect(taken).toContainText(/Du übernimmst 1 Klassenleitung, 10 Coachees, \d+ Angebote und \d+ Module/);
    await expect(taken).toContainText(THANKS);
    await Promise.all([shot('UJ-11.S4', 'MyWeek', mother), shot('UJ-11.S4', 'Notifications', petra)]);
    await mother.goto('/notifications');
    const entries = mother.getByTestId('notifications.entry');
    await expect(entries.filter({ hasText: `Coach von ${NORA.firstName}: ${lukas.name} → ${PETRA.name}` })).toHaveCount(
      1,
    );
    await expect(entries.filter({ hasText: `Coach von Leo: ${lukas.name} → ${PETRA.name}` })).toHaveCount(1);
    await expect(entries.filter({ hasText: 'Holzwerkstatt II' })).toHaveCount(1);
    await expect(entries.filter({ hasText: 'Holzwerkstatt II' })).toContainText(PETRA.name);
    await petra.goto('/coachees');
    await expect(petra.getByText(NORA.name).first()).toBeVisible();

    // The office: he has left, and what he entered stays under his name.
    await w.office.reload();
    await expect(w.office.getByTestId('people.exit.done')).toContainText(`Ausgetreten am ${LAST_DAY}.`);
    await expect(w.office.getByTestId('people.exit.chip')).toHaveText('Ausgetreten');
    await expect(w.office.getByTestId('people.person.role.state').first()).toHaveText('Nicht zugewiesen');
  });

  test('a planned exit is changed and lifted; the old day passes without anything @UJ-11.S41', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    await office(page, server);
    const his = await newPage();
    await useSession(his, 'lukas');
    await openStaffPage(page, lukas.name);
    await page.getByTestId('people.exit.open').click();
    await page.getByTestId('people.exit.save').click();
    await expect(page.getByRole('alert')).toContainText('Bitte einen Tag ab heute');
    await fillExit(page, LAST_DAY, PETRA.name);
    await page.getByTestId('people.exit.save').click();
    await expect(page.getByTestId('people.exit.planned')).toBeVisible();

    await page.getByTestId('people.exit.change').click();
    await expect(page.getByTestId('people.exit.lastDay')).toHaveValue(LAST_DAY);
    await page.getByTestId('people.exit.lastDay').fill('30.10.2026');
    await page.getByTestId('people.exit.save').click();
    await expect(page.getByTestId('people.exit.planned.text')).toContainText('30.10.2026, 23:59');
    await expect(await newestNotice(his)).toContainText('Geplant auf 09.10.2026 → 30.10.2026, 23:59');

    // The old day passes: he works on.
    await server.clock.set(END_OF_DAY);
    await server.quiesce();
    await his.reload();
    await expect(his.getByTestId('shell.app')).toBeVisible();

    await renewFactor(page, server, 'karin', karin.email, 2);
    await page.getByTestId('people.exit.lift').click();
    await expect(page.getByTestId('people.exit.planned')).toHaveCount(0);
    await expect(page.getByTestId('people.exit.open')).toBeVisible();
    const lifted = await newestNotice(his);
    await expect(lifted).toContainText('Geplant auf 30.10.2026 → aufgehoben');
    await shot('UJ-11.S41', 'Notifications', his);
    await shot('UJ-11.S41', 'PersonDetail');
  });

  test('the tab of a teacher who left: closed, the login page says why, and he is in as a father @UJ-11.E4', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await office(page, server);
    await lukasHasMia(page, server);
    const his = await newPage();
    await useSession(his, 'lukas');
    await openStaffPage(page, lukas.name);
    await page.getByTestId('people.exit.open').click();
    await fillExit(page, LAST_DAY, PETRA.name);
    await page.getByTestId('people.exit.save').click();
    await expect(page.getByTestId('people.exit.planned')).toBeVisible();
    const rpc = await rawRpc(his.request, server.url);
    try {
      // His own connection is open and answered when the day ends.
      const me = await firstValueFrom(
        rpc.transport.request(SessionServiceDefinition, SessionServiceDefinition.methods.whoAmI, {}),
      );
      expect(me.email).toBe(lukas.email);
      await server.clock.set(END_OF_DAY);
      await server.quiesce();
      await server.clock.set('2026-10-10T00:00:05+02:00');
      const refused = await firstValueFrom(
        rpc.transport.request(SessionServiceDefinition, SessionServiceDefinition.methods.whoAmI, {}),
      ).then(
        () => 'answered',
        () => 'refused',
      );
      expect(refused).toBe('refused');
    } finally {
      rpc.close();
    }
    await expect(his).toHaveURL('/login');
    await expect(his.getByTestId('auth.login.ended')).toHaveText('Deine Sitzung ist beendet. Melde dich neu an.');
    expect((await his.request.post('/auth/ws-ticket')).status()).toBe(401);
    await shot('UJ-11.E4', 'Login', his);

    // As Mia's father he signs in as always, with the second factor he has set up, and sees her, not the school. (The
    // clock stands before the instant of the stored factor, so a recovery code takes the place of the app's.)
    await his.context().clearCookies();
    await confirmLink(his, server, mail, lukas.email);
    await his.getByTestId('auth.totp.toggle').click();
    await his.getByTestId('auth.totp.recovery').fill(storedFactor(server, 'lukas', lukas.email).recoveryCodes[0]!);
    await his.getByTestId('auth.totp.submit').click();
    await expect(his).toHaveURL(START);
    await expect(his.getByTestId('shell.account.view')).toHaveCount(0);
    await expect(his.getByTestId('week.kid')).toContainText('Mia Meier');
    await expect(his.getByTestId('week.kid.coach')).toHaveText('Miriam Hofer');
  });

  test('a successor without the teacher role is a warning that needs a reason; on the day it runs as planned @UJ-11.E40', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    await office(page, server);
    await openStaffPage(page, lukas.name);
    await page.getByTestId('people.exit.open').click();
    await fillExit(page, LAST_DAY, andrea.name);
    await expect(page.getByTestId('people.exit.warning')).toContainText(
      `${andrea.name} hat die Rolle Lehrperson nicht.`,
    );
    await expect(page.getByTestId('people.exit.save')).toHaveText('Trotzdem planen');
    await page.getByTestId('people.exit.save').click();
    await expect(page.getByTestId('people.exit.warning').getByRole('alert')).toContainText('Bitte begründen');
    await page.getByTestId('people.exit.reason').fill('Übernimmt ab November als Lehrperson');
    await shot('UJ-11.E40', 'PersonDetail');
    await page.getByTestId('people.exit.save').click();
    await expect(page.getByTestId('people.exit.planned.text')).toContainText(`Nachfolge ${andrea.name}`);
    await page.goto('/audit');
    const row = page.getByTestId('audit.row').first();
    await expect(row).toContainText(`Austritt geplant: ${LAST_DAY} · ${andrea.name}`);
    await expect(row).toContainText('Übernimmt ab November als Lehrperson');

    const hers = await newPage();
    await useSession(hers, 'andrea');
    await server.clock.set(END_OF_DAY);
    await server.quiesce();
    await expect(await newestNotice(hers)).toContainText(`Übergabe von ${lukas.name}`);
  });
});

import { expect, test } from '../../fixtures';
import { notices } from '../../fixtures/decide';
import {
  HEALTH,
  MIRJAM_PHONE,
  PEANUTS,
  accessRows,
  confirmFactor,
  fillLeo,
  filterChild,
  studentId,
  withRpc,
} from '../../fixtures/health';
import { signIn, simonEmail, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-06.S27, S60, E60: the school admin reads in a single case with a reason, and *Notfall* for any child of the school
// without a second factor (slice 6A.1, feature health, boards PersonDetail, EmergencyCard, HealthAccessLog, Notifications).

const { mirjam, karin, marc } = seed.people;

test.describe('UJ-06 a single case and an emergency', () => {
  test('Karin gives a reason, confirms with her second factor and reads; the reason stands in the log @UJ-06.S27 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const parent = await newPage();
    await signIn(parent, server, mail, mirjam.email);
    await useSession(page, 'karin');
    const leo = await withRpc(page, server, (rpc) => studentId(rpc, 'Leo Keller'));
    await fillLeo(parent, server, leo);
    await server.clock.advance('12m');

    await page.goto(`/people/${leo}`);
    await expect(page.getByTestId('summary.tag')).toHaveText(PEANUTS);
    await expect(page.getByTestId('summary.card')).toHaveCount(0);
    await shot('UJ-06.S27', 'PersonDetail');
    await page.getByTestId('summary.case').click();
    await page.getByTestId('case.confirm').click();
    await expect(page.getByTestId('case.ask')).toContainText('Bitte einen Grund angeben.');
    await expect(page.getByTestId('shell.stepUp')).toHaveCount(0);
    await page.getByTestId('case.reason').fill('Gespräch mit dem Rettungsdienst');
    await page.getByTestId('case.confirm').click();
    await confirmFactor(page, server, karin.email, 'karin');
    await expect(page.getByTestId('case.student')).toHaveText('Leo Keller, 3. Klasse');
    await expect(page.getByTestId('case.allergies')).toHaveText(PEANUTS);
    await expect(page.getByTestId('case.hint')).toHaveText(HEALTH.hint);
    await expect(page.getByTestId('case.note')).toHaveText(HEALTH.note);
    await expect(page.getByTestId('case.logged')).toContainText(
      'Karin Tobler, Einzelfall: «Gespräch mit dem Rettungsdienst». Nach 10 Minuten fragt die Seite wieder nach dem Grund.',
    );
    await shot('UJ-06.S27', 'EmergencyCard');

    const dpo = await newPage();
    await signIn(dpo, server, mail, marc.email);
    await dpo.goto('/health/access');
    await expect(dpo.getByTestId('access.row')).toHaveCount(3);
    await filterChild(dpo, 'Leo Keller');
    expect((await accessRows(dpo))[0]).toBe(
      'Karin Tobler | Gelesen | Leo Keller | Gesundheitsprofil, Notfallhinweis, Notiz | Einzelfall: Gespräch mit dem Rettungsdienst',
    );
    await shot('UJ-06.S27', 'HealthAccessLog', dpo);
    // Nobody else is told: Mirjam's list has loaded and is empty.
    await server.quiesce();
    await parent.goto('/notifications');
    await expect(parent.getByTestId('notifications.empty')).toBeVisible();
  });

  test('Simon opens Leo’s card with Notfall: 144 first, no code; the school admins and Mirjam are told without a health detail @UJ-06.S60 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const parent = await newPage();
    await signIn(parent, server, mail, mirjam.email);
    const office = await newPage();
    await useSession(office, 'karin');
    const leo = await withRpc(office, server, (rpc) => studentId(rpc, 'Leo Keller'));
    await fillLeo(parent, server, leo);
    await signIn(page, server, mail, simonEmail());
    await server.clock.set('2027-01-11T08:13:00+01:00');

    // Leo is neither in his class nor his coachee.
    await page.goto('/health/cards');
    await expect(page.getByTestId('cards.row').first()).toBeVisible();
    await expect(page.getByTestId('cards.row').filter({ hasText: 'Leo Keller' })).toHaveCount(0);
    await page.getByTestId('cards.emergency').click();
    await expect(page.getByTestId('emergency.ambulance')).toHaveAttribute('href', 'tel:144');
    await page.getByTestId('emergency.search').fill('leo k');
    await expect(page.getByTestId('emergency.student')).toHaveCount(1);
    await shot('UJ-06.S60', 'EmergencyCard');
    await page.getByTestId('emergency.student').click();
    await expect(page.getByTestId('emergency.name')).toHaveText('Leo Keller');
    await expect(page.getByTestId('shell.stepUp')).toHaveCount(0);
    await expect(page.getByTestId('emergency.ambulance')).toContainText('1. Zuerst Sanität 144');
    await expect(page.getByTestId('card.allergy')).toHaveText(PEANUTS);
    await expect(page.getByTestId('card.hint.text')).toHaveText(HEALTH.hint);
    await expect(page.getByTestId('card.contact.phone')).toContainText(MIRJAM_PHONE);
    await expect(page.getByTestId('emergency.logged')).toHaveText(
      'Protokolliert: Simon Hunziker, 08:13, Notfall. Alle Schulleitungen und Mirjam Keller sind informiert, ohne Angabe zur Gesundheit.',
    );
    await expect(page.getByTestId('shell.main')).not.toContainText('Kinderallergologe');
    await shot('UJ-06.S60', 'EmergencyCard');

    // Mirjam and Karin read it at once; the emails say neither whom nor what.
    await expect(parent.getByTestId('shell.bell.count')).toHaveText('1');
    await parent.goto('/notifications');
    await expect(parent.getByTestId('notifications.entry.what')).toHaveText(
      'Für Leo wurde um 08:13 die Notfallkarte geöffnet. Die Schule ruft dich an',
    );
    await shot('UJ-06.S60', 'Notifications', parent);
    await office.goto('/notifications');
    const entry = office.getByTestId('notifications.entry');
    await expect(entry.getByTestId('notifications.entry.what')).toHaveText(
      'Um 08:13 wurde im Notfall eine Notfallkarte geöffnet. Bitte nachfragen',
    );
    await expect(entry).toContainText('Simon Hunziker');
    await expect(entry).not.toContainText('Leo');
    await server.quiesce();
    for (const who of [mirjam.email, karin.email]) {
      const [newest] = await notices(mail, who);
      expect(newest!.text).toContain('Wichtige Mitteilung');
      for (const word of ['Leo', 'Notfall', 'Allergie']) expect(newest!.text).not.toContain(word);
    }

    // A child without the consent: 144, the contacts and that nothing is there.
    await page.getByTestId('emergency.another').click();
    await page.getByTestId('emergency.search').fill('Mael');
    await page.getByTestId('emergency.student').click();
    await expect(page.getByTestId('card.nothing')).toHaveText('Es sind keine Gesundheitsangaben da.');
    await expect(page.getByTestId('card.contact.name')).toHaveText(['Reto Wyss', 'Sandra Wyss']);

    const dpo = await newPage();
    await signIn(dpo, server, mail, marc.email);
    await dpo.goto('/health/access');
    await expect(dpo.getByTestId('access.row')).toHaveCount(4);
    await filterChild(dpo, 'Leo Keller');
    expect((await accessRows(dpo))[0]).toBe(
      'Simon Hunziker | Gelesen | Leo Keller | Notfallkarte, Notfallhinweis | Notfall',
    );
  });

  test('on a day without school nobody is on duty: 144 stays, no card opens @UJ-06.E60', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set('2027-01-16T10:00:00+01:00');
    await signIn(page, server, mail, simonEmail());
    await page.goto('/health/cards');
    await expect(page.getByTestId('cards.row').first()).toBeVisible();
    await expect(page.getByTestId('cards.emergency')).toHaveCount(0);
    await page.goto('/health/emergency');
    await expect(page.getByTestId('emergency.off')).toHaveText('Heute ist kein Schultag. Die Notfallkarten sind zu.');
    await expect(page.getByTestId('emergency.ambulance')).toBeVisible();
    await expect(page.getByTestId('emergency.search')).toHaveCount(0);
    await shot('UJ-06.E60', 'EmergencyCard');
  });

  test('without a connection Notfall says so and keeps trying while Simon stays; leaving takes it back, and the open card stays @UJ-06.E63 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const parent = await newPage();
    await signIn(parent, server, mail, mirjam.email);
    const office = await newPage();
    await useSession(office, 'karin');
    const leo = await withRpc(office, server, (rpc) => studentId(rpc, 'Leo Keller'));
    await fillLeo(parent, server, leo);
    await signIn(page, server, mail, simonEmail());
    await page.getByTestId('shell.nav.emergency').click();
    await page.getByTestId('cards.emergency').click();
    await page.getByTestId('emergency.search').fill('leo k');
    const row = page.getByTestId('emergency.student');
    await expect(row).toHaveCount(1);
    await page.context().setOffline(true);
    const offline = page.getByTestId('emergency.offline');
    await expect(offline).toHaveText(
      'Keine Verbindung. Die Karten lassen sich jetzt nicht öffnen. Ruf 144 an und danach die Schule.',
    );
    await expect(page.getByTestId('emergency.ambulance')).toBeVisible();
    await row.click();
    await expect(offline).toHaveText(
      'Keine Verbindung. Ruf 144 an und danach die Schule. Es wird weiter versucht: Die Karte von Leo Keller öffnet sich, sobald die Verbindung wieder da ist, solange du auf dieser Seite bleibst.',
    );
    await shot('UJ-06.E63', 'EmergencyCard');

    // He leaves: the tap is taken back. The connection returns, no card opens, and nobody was told.
    await page.getByTestId('emergency.back').click();
    await expect(page.getByTestId('cards.emergency')).toBeVisible();
    await page.context().setOffline(false);
    await expect(page.getByTestId('cards.row').first()).toBeVisible();
    await page.getByTestId('cards.emergency').click();
    await page.getByTestId('emergency.search').fill('leo k');
    await expect(row).toHaveCount(1);
    await server.quiesce();
    await expect(parent.getByTestId('shell.bell.count')).toHaveCount(0);

    // This time he stays: the card opens by itself as soon as the connection is back, and Mirjam is told once.
    await page.context().setOffline(true);
    await expect(offline).toBeVisible();
    await row.click();
    await page.context().setOffline(false);
    await expect(page.getByTestId('emergency.name')).toHaveText('Leo Keller');
    await expect(parent.getByTestId('shell.bell.count')).toHaveText('1');

    // The card is open and stays open without a connection.
    await page.context().setOffline(true);
    await expect(page.getByTestId('card.hint.text')).toHaveText(HEALTH.hint);
    await page.context().setOffline(false);
    await expect(page.getByTestId('card.contact.phone')).toContainText(MIRJAM_PHONE);
  });
});

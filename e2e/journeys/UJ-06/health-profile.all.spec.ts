import type { Page } from '@playwright/test';
import { MealMenu } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { expect, test } from '../../fixtures';
import { notices } from '../../fixtures/decide';
import type { Server } from '../../fixtures/harness';
import {
  FLAG,
  HEALTH,
  MIRJAM_PHONE,
  PEANUTS,
  RUTH_PHONE,
  accessRows,
  confirmFactor,
  fillLeo,
  filterChild,
  studentId,
  withRpc,
} from '../../fixtures/health';
import { signIn, useSession } from '../../fixtures/login';
import { childId, day, key, mealCall } from '../../fixtures/meals';
import { seed } from '../../fixtures/seed';

// UJ-06.S1, E5: the health data of a child with the consent of the family, where the kitchen reads the allergy too (slice 6A.1, features health and meals,
// project `all`; boards MyWeek, HealthProfile, EmergencyCard, HealthAccessLog, Dashboard, Notifications, Kitchen). Mirjam Keller and Marc Bühler sign in for
// real; Lukas Meier, Karin Tobler and Elena Rossi use the sessions of the setup project.

const { mirjam, lukas, karin, marc } = seed.people;

/** Leo eats at school the next day, and Elena has the kitchen's list of that day open. */
async function leoEats(guardian: Page, server: Server, newPage: () => Promise<Page>): Promise<Page> {
  await mealCall(guardian, server, 'addMeal', {
    idempotencyKey: key(),
    studentId: await childId(guardian, server, 'Leo'),
    day: day(2027, 1, 12),
    menu: MealMenu.MEAL_MENU_STANDARD,
  });
  const elena = await newPage();
  await useSession(elena, 'elena');
  await elena.goto('/kitchen');
  await elena.getByTestId('kitchen.after').click();
  await expect(elena.getByTestId('kitchen.day')).toHaveText('Dienstag, 12.01.2027');
  await expect(elena.getByTestId('kitchen.guest').filter({ hasText: 'Leo' })).toBeVisible();
  return elena;
}

test.describe('UJ-06 health data and the kitchen', () => {
  test('Mirjam consents and enters Leo’s allergy, hint and note; Lukas opens the card with his second factor; Marc reads who did @UJ-06.S1 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await signIn(page, server, mail, mirjam.email);
    await page.getByTestId('week.child').filter({ hasText: 'Leo' }).click();
    await expect(page.getByTestId('week.health')).toBeVisible();
    await shot('UJ-06.S1', 'MyWeek');
    await page.getByTestId('week.health').click();
    await expect(page.getByTestId('health.child.line')).toContainText('Leo');
    await expect(page.getByTestId('health.consent.state')).toHaveText('Nicht erteilt');
    await expect(page.getByTestId('health.consent.meta')).toContainText(
      'Fotos, Ausflüge und Microsoft 365 haben je eine eigene Einwilligung.',
    );
    await expect(page.getByTestId('health.data.never')).toHaveText(
      'Ohne deine Einwilligung speichert die Schule keine Allergien, Notfallhinweise oder Notizen zu Leo.',
    );

    // The list of the day Leo eats is open in the kitchen from here on; nobody loads it again.
    const kitchen = await leoEats(page, server, newPage);
    await expect(kitchen.getByTestId('kitchen.tag')).toHaveCount(0);
    await page.getByTestId('health.consent.give').click();
    await expect(page.getByTestId('health.consent.state')).toHaveText('Erteilt');
    await expect(page.getByTestId('health.consent.meta')).toHaveText('erteilt am 11.01.2027 von Mirjam Keller');
    await expect(page.getByTestId('health.consent.decides')).toHaveText(
      'Ab OS 7 darf Leo die Einwilligung auch selbst geben und zurückziehen. Was Leo dann zurückzieht, kann nur Leo wieder geben.',
    );
    // The form opens with one row; it says who reads what before anything is saved.
    const form = page.getByTestId('health.form');
    await expect(form).toContainText('im Notfall jede Lehrperson im Dienst');
    await expect(form).toContainText('nie Hort, Ausflug oder Sekretariat');
    await page.getByTestId('health.form.allergen').selectOption({ label: 'Erdnüsse' });
    await page.getByTestId('health.form.life').check();
    await page.getByTestId('health.form.hint').fill(HEALTH.hint);
    await page.getByTestId('health.form.note').fill(HEALTH.note);
    await page.getByTestId('health.form.save').click();
    await expect(page.getByTestId('health.saved')).toContainText('Gespeichert um 08:0');
    await expect(page.getByTestId('health.data.allergy')).toHaveText(PEANUTS);
    await expect(page.getByTestId('health.data.hint')).toContainText(HEALTH.hint);
    await expect(page.getByTestId('health.data.note')).toContainText(HEALTH.note);
    await expect(page.getByTestId('health.data.note')).toContainText(
      'Lesen nur Klassenlehrperson und Coach von Leo, im Einzelfall und mit Grund die Schulleitung',
    );

    // Ruth as the second emergency contact; Mirjam is on the list with the number the school has of her.
    await expect(page.getByTestId('health.contact.meta')).toHaveText(`Elternteil · ${MIRJAM_PHONE}`);
    await page.getByTestId('health.contacts.add').click();
    await page.getByTestId('health.contacts.form.name').fill(HEALTH.ruthName);
    await page.getByTestId('health.contacts.form.role').selectOption({ label: 'andere, in eigenen Worten' });
    await page.getByTestId('health.contacts.form.relationship').fill(HEALTH.ruthIs);
    await page.getByTestId('health.contacts.form.phone').fill(HEALTH.ruthPhone);
    await page.getByTestId('health.contacts.form.pickup').check();
    await page.getByTestId('health.contacts.form.save').click();
    await expect(page.getByTestId('health.contact.name')).toHaveText(['Mirjam Keller', 'Ruth Keller']);
    await expect(page.getByTestId('health.contact').nth(1)).toContainText('Darf abholen');
    const readers = page.getByTestId('health.readers');
    await expect(readers).toContainText('alles, aber nur im Einzelfall und mit Grund');
    await expect(page.getByTestId('health.readers.log')).toContainText(
      'Jeder Zugriff auf Notfallkarte und Notiz wird protokolliert',
    );
    await expect(page.getByTestId('health.readers.log')).toContainText('Das Protokoll liest nur Marc Bühler');
    await shot('UJ-06.S1', 'HealthProfile');

    // The kitchen reads the allergy alone, on the day Leo eats at school.
    await expect(kitchen.getByTestId('kitchen.tag')).toHaveText('Erdnüsse');
    await expect(kitchen.getByTestId('shell.main')).not.toContainText('EpiPen');
    await expect(kitchen.getByTestId('shell.main')).not.toContainText('Kinderallergologe');
    await shot('UJ-06.S1', 'Kitchen', kitchen);

    // Before the excursion Lukas opens the card, when his second factor is older than ten minutes: it is asked for again.
    await server.clock.advance('12m');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.getByTestId('shell.nav.emergency').click();
    const row = teacher.getByTestId('cards.row').filter({ hasText: 'Leo Keller' });
    await expect(row.getByTestId('cards.row.tag')).toHaveText(PEANUTS);
    await row.click();
    await confirmFactor(teacher, server, lukas.email, 'lukas');
    await expect(teacher.getByTestId('card.name')).toHaveText('Leo Keller');
    await expect(teacher.getByTestId('card.allergy')).toHaveText(PEANUTS);
    await expect(teacher.getByTestId('card.hint.text')).toHaveText(HEALTH.hint);
    await expect(teacher.getByTestId('card.contact.name')).toHaveText(['Mirjam Keller', 'Ruth Keller']);
    await expect(teacher.getByTestId('card.contact.phone')).toHaveText([MIRJAM_PHONE, RUTH_PHONE]);
    await expect(teacher.getByTestId('card.contact.phone').first()).toHaveAttribute(
      'href',
      `tel:${HEALTH.mirjamPhone}`,
    );
    await expect(teacher.getByTestId('card.logged.card')).toContainText('Notfallkarte gelesen');
    await expect(teacher.getByTestId('shell.main')).not.toContainText('Kinderallergologe');
    await shot('UJ-06.S1', 'EmergencyCard', teacher);
    // On paper the buttons are gone and the numbers stand as text.
    await teacher.emulateMedia({ media: 'print' });
    await expect(teacher.getByTestId('card.contact.phone').first()).toBeHidden();
    const printed = teacher.getByTestId('card.contact.printed');
    await expect(printed).toHaveText([MIRJAM_PHONE, RUTH_PHONE]);
    await expect(printed.first()).toBeVisible();
    await expect(printed.last()).toBeVisible();
    await teacher.emulateMedia({ media: null });

    // Marc filters on Leo: who, what and why, never a content; the chain is whole.
    const dpo = await newPage();
    await signIn(dpo, server, mail, marc.email);
    await dpo.getByTestId('shell.nav.access').click();
    await expect(dpo.getByTestId('access.table')).toBeVisible();
    await filterChild(dpo, 'Leo Keller');
    expect(await accessRows(dpo)).toEqual([
      'Lukas Meier | Gelesen | Leo Keller | Notfallkarte, Notfallhinweis | Notfallkarte',
      'Mirjam Keller | Erfasst | Leo Keller | Allergien, Notfallhinweis, Notiz | Seite der Familie',
      'Mirjam Keller | Erfasst | Leo Keller | Einwilligung | Einwilligung erteilt',
    ]);
    await expect(dpo.getByTestId('access.row.role')).toHaveText(['Lehrperson', 'Elternteil', 'Elternteil']);
    await expect(dpo.getByTestId('access.row.at').last()).toContainText('11.01.2027, 08:0');
    await expect(dpo.getByTestId('shell.main')).not.toContainText('EpiPen');
    await dpo.getByTestId('access.check').click();
    await expect(dpo.getByTestId('access.chain')).toHaveText('Unverändert');
    await expect(dpo.getByTestId('access.checked')).toContainText('Einträge geprüft');
    await shot('UJ-06.S1', 'HealthAccessLog', dpo);
  });

  test('Mirjam revokes: everything goes live, the safety flag stays until Karin has talked to her @UJ-06.E5', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await signIn(page, server, mail, mirjam.email);
    const office = await newPage();
    await useSession(office, 'karin');
    const leo = await withRpc(office, server, (rpc) => studentId(rpc, 'Leo Keller'));
    await fillLeo(page, server, leo);
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto(`/health/cards/${leo}`);
    await expect(teacher.getByTestId('card.hint.text')).toHaveText(HEALTH.hint);

    const kitchen = await leoEats(page, server, newPage);
    await expect(kitchen.getByTestId('kitchen.tag')).toHaveText('Erdnüsse');

    await page.goto(`/health?student=${leo}`);
    await expect(page.getByTestId('health.child.line')).toContainText('Leo');
    await page.getByTestId('health.consent.revoke').click();
    const ask = page.getByTestId('health.revoke');
    await expect(ask).toContainText('Sie werden gelöscht.');
    await expect(page.getByTestId('health.revoke.stays')).toContainText(`nur der Hinweis «${FLAG}»`);
    await expect(ask).toContainText('Die Schulleitung wird informiert, ohne Angabe zur Gesundheit.');
    await shot('UJ-06.E5', 'HealthProfile');
    await page.getByTestId('health.revoke.confirm').click();
    await expect(page.getByTestId('health.consent.state')).toHaveText('Zurückgezogen');
    await expect(page.getByTestId('health.flag.open')).toContainText(FLAG);
    await expect(page.getByTestId('shell.main')).not.toContainText('EpiPen');

    // Live on both open pages: the card shows the flag alone, Karin has a to-do without a health detail.
    await expect(teacher.getByTestId('card.flag')).toHaveText(FLAG);
    await expect(teacher.getByTestId('shell.main')).not.toContainText('EpiPen');
    await expect(teacher.getByTestId('shell.main')).not.toContainText('Erdnüsse');
    await expect(teacher.getByTestId('card.contact.name')).toHaveText(['Mirjam Keller']);
    await shot('UJ-06.E5', 'EmergencyCard', teacher);
    // The kitchen knows that there is one to ask about, no longer which: live on its open list.
    await expect(kitchen.getByTestId('kitchen.askParents')).toHaveText('Lebensbedrohliche Allergie: Eltern fragen');
    await expect(kitchen.getByTestId('kitchen.tag')).toHaveCount(0);
    await shot('UJ-06.E5', 'Kitchen', kitchen);
    const todo = office.getByTestId('people.dashboard.health');
    await expect(todo.getByTestId('people.dashboard.health.title')).toHaveText('Mit den Eltern sprechen');
    await expect(todo).toContainText('Leo Keller · seit 11.01.2027');
    await shot('UJ-06.E5', 'Dashboard', office);
    await office.goto('/notifications');
    await expect(office.getByTestId('notifications.entry.what').first()).toHaveText(
      'Bitte mit den Eltern von Leo Keller sprechen',
    );
    await shot('UJ-06.E5', 'Notifications', office);
    await server.quiesce();
    const [newest] = await notices(mail, karin.email);
    expect(newest!.text).toContain('Wichtige Mitteilung');
    for (const word of ['Leo', 'Allergie', 'Gesundheit', 'Eltern']) expect(newest!.text).not.toContain(word);

    await office.goto('/health/flags');
    await expect(office.getByTestId('flags.student')).toHaveText('Leo Keller, 3. Klasse');
    await expect(office.getByTestId('card.contact.phone')).toHaveText(MIRJAM_PHONE);
    await office.getByTestId('flags.close').click();
    await expect(office.getByTestId('flags.talkMissing')).toHaveText('Bitte zuerst das Gespräch bestätigen.');
    await office.getByTestId('flags.talked').check();
    await office.getByTestId('flags.close').click();
    await expect(office.getByTestId('flags.done')).toContainText(
      'Der Hinweis zu Leo ist bei Küche, Lehrpersonen und Betreuung entfernt.',
    );
    await expect(office.getByTestId('flags.none')).toBeVisible();

    // The flag goes live everywhere, and Mirjam gets a notice.
    await expect(teacher.getByTestId('card.nothing')).toHaveText('Es sind keine Gesundheitsangaben da.');
    await expect(page.getByTestId('health.flag.gone')).toContainText('nach dem Gespräch mit dir entfernt');
    await expect(kitchen.getByTestId('kitchen.guest').filter({ hasText: 'Leo' })).toBeVisible();
    await expect(kitchen.getByTestId('kitchen.askParents')).toHaveCount(0);
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.entry.what').first()).toHaveText(
      'Der Hinweis zu Leo ist nach dem Gespräch mit der Schulleitung entfernt',
    );

    const dpo = await newPage();
    await signIn(dpo, server, mail, marc.email);
    await dpo.goto('/health/access');
    await expect(dpo.getByTestId('access.table')).toBeVisible();
    await filterChild(dpo, 'Leo Keller');
    const rows = await accessRows(dpo);
    for (const row of [
      'Mirjam Keller | Gelöscht | Leo Keller | Einwilligung, Allergien, Notfallhinweis, Notiz | Einwilligung zurückgezogen',
      'Mirjam Keller | Erfasst | Leo Keller | Sicherheitshinweis | Lebensinteresse nach Widerruf',
      'Lukas Meier | Gelesen | Leo Keller | Notfallkarte, Sicherheitshinweis | Lebensinteresse nach Widerruf',
      'Karin Tobler | Gelöscht | Leo Keller | Sicherheitshinweis | Mit den Eltern geklärt',
    ])
      expect(rows).toContain(row);
    await shot('UJ-06.E5', 'HealthAccessLog', dpo);
  });
});

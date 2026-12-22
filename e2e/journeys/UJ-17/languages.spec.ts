import { type Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { inviteLinkIn, newestInvitation, sendInvitation } from '../../fixtures/invite';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17: the languages the school offers and its default one (slice 5A.3, boards SettingsSchool, Appearance, Login, Invite,
// Notifications). Three active people of the seed speak Italian, the Lombardi family; a guardian picks it herself under
// Darstellung.

const mirjam = seed.people.mirjam;
const carla = seed.roster.guardians.find((g) => g.name === 'Carla Bianchi')!;

async function openLanguages(page: Page) {
  await page.getByTestId('shell.nav.settings').click();
  await expect(page).toHaveURL('/settings');
  const card = page.getByTestId('settings.languages');
  await card.getByTestId('settings.languages.edit').click();
  return card;
}

/** The languages a switch offers, by its data-e2e prefix. */
const offered = (page: Page, prefix: string) =>
  page
    .locator(`[data-e2e^="${prefix}."]`)
    .evaluateAll((buttons, p) => buttons.map((b) => b.getAttribute('data-e2e')!.slice(p.length + 1)), prefix);

async function italian(page: Page): Promise<void> {
  await page.goto('/account/appearance');
  await page.getByTestId('account.appearance.lang.it-CH').click();
  await expect(page.getByTestId('account.appearance.status')).toHaveText('Salvato e applicato subito');
}

test.describe('UJ-17 the languages of the school', () => {
  test('Italiano off, Français as the default: Darstellung, the login page and the invitation follow @UJ-17.S21 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const guardian = await newPage();
    await signIn(guardian, server, mail, mirjam.email);
    await guardian.goto('/account/appearance');
    await expect.poll(() => offered(guardian, 'account.appearance.lang')).toEqual(['de-CH', 'fr-CH', 'it-CH', 'en']);

    await useSession(page, 'karin');
    const card = await openLanguages(page);
    await card.getByTestId('settings.languages.check.it-CH').uncheck();
    await card.getByTestId('settings.languages.default').selectOption('fr-CH');
    await expect(card.getByTestId('settings.languages.effect')).toHaveText(
      '3 Personen nutzen Italiano. Danach gilt Français. Sie werden informiert.',
    );
    await shot('UJ-17.S21', 'SettingsSchool');
    await card.getByTestId('settings.languages.save').click();
    await expect(card.getByTestId('settings.languages.saved')).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.languages.row.it-CH')).toContainText('Aus');
    await expect(card.getByTestId('settings.languages.row.fr-CH')).toContainText('Standard');
    await expect(card.getByTestId('settings.languages.row.de-CH')).toContainText('Aktiv');

    // Darstellung of an open app, live; her own language stays German.
    await expect.poll(() => offered(guardian, 'account.appearance.lang')).toEqual(['de-CH', 'fr-CH', 'en']);
    await expect(guardian.getByTestId('account.appearance.lang.de-CH')).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-17.S21', 'Appearance', guardian);

    // The login page of a visitor starts in French, whatever her browser speaks.
    const visitor = await newPage();
    await visitor.goto('/login');
    await expect(visitor.locator('html')).toHaveAttribute('lang', 'fr-CH');
    await expect(visitor.getByTestId('auth.login.send')).toHaveText('Envoyer le lien de connexion');
    expect(await offered(visitor, 'auth.login.lang')).toEqual(['de-CH', 'fr-CH', 'en']);
    await shot('UJ-17.S21', 'Login', visitor);

    // The invitation offers the same three.
    await sendInvitation(page, carla.name, 'Eingeladen');
    const invited = await newPage();
    await invited.goto(inviteLinkIn(await newestInvitation(server, mail, carla.email, 1)));
    await expect(invited.getByTestId('auth.invite.accept')).toBeVisible();
    expect(await offered(invited, 'auth.invite.lang')).toEqual(['de-CH', 'fr-CH', 'en']);
    await shot('UJ-17.S21', 'Invite', invited);

    // A new account starts with the default language: the form of a new person proposes it.
    await page.goto('/people/new');
    await expect(page.getByTestId('people.new.language')).toHaveValue('fr-CH');
  });

  test('the last language and the default language stay ticked, each with its reason @UJ-17.E9', async ({
    page,
    newTab,
    shot,
  }) => {
    await useSession(page, 'karin');
    const card = await openLanguages(page);
    // While others are active: first another default.
    await card.getByTestId('settings.languages.check.de-CH').click();
    await expect(card.getByTestId('settings.languages.refused')).toHaveText(
      'Die Standardsprache bleibt aktiv. Wähle zuerst eine andere Standardsprache.',
    );
    await expect(card.getByTestId('settings.languages.check.de-CH')).toBeChecked();
    for (const l of ['fr-CH', 'it-CH', 'en']) await card.getByTestId(`settings.languages.check.${l}`).uncheck();
    await expect(card.getByTestId('settings.languages.refused')).toHaveCount(0);
    await card.getByTestId('settings.languages.check.de-CH').click();
    await expect(card.getByTestId('settings.languages.refused')).toHaveText('Mindestens eine Sprache bleibt aktiv.');
    await expect(card.getByTestId('settings.languages.check.de-CH')).toBeChecked();
    await shot('UJ-17.E9', 'SettingsSchool');
    // Nothing was saved.
    await card.getByTestId('settings.languages.cancel').click();
    for (const l of ['de-CH', 'fr-CH', 'it-CH', 'en']) {
      await expect(card.getByTestId(`settings.languages.row.${l}`)).toContainText('Aktiv');
    }
    expect(((await (await page.request.get('/school.json')).json()) as { languages: string[] }).languages).toHaveLength(
      4,
    );

    // A second window switches English off while a choice is open here: the choice stays, and only a click drops it.
    const open = await openLanguages(page);
    await open.getByTestId('settings.languages.check.it-CH').uncheck();
    const second = await newTab();
    await second.goto('/');
    const other = await openLanguages(second);
    await other.getByTestId('settings.languages.check.en').uncheck();
    await other.getByTestId('settings.languages.save').click();
    await expect(other.getByTestId('settings.languages.row.en')).toContainText('Aus');
    await open.getByTestId('settings.languages.save').click();
    await expect(open.getByTestId('settings.languages.stale')).toContainText(
      'Inzwischen hat jemand anderes hier gespeichert.',
    );
    await expect(open.getByTestId('settings.languages.check.it-CH')).not.toBeChecked();
    await expect(open.getByTestId('settings.languages.check.en')).toBeChecked();
    await shot('UJ-17.E9', 'SettingsSchool');
    await open.getByTestId('settings.languages.loadNew').click();
    await expect(open.getByTestId('settings.languages.stale')).toHaveCount(0);
    await expect(open.getByTestId('settings.languages.check.it-CH')).toBeChecked();
    await expect(open.getByTestId('settings.languages.check.en')).not.toBeChecked();
  });

  test('Italiano off while a guardian has it: she is moved live, told, and not moved back @UJ-17.E22', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const guardian = await newPage();
    await signIn(guardian, server, mail, mirjam.email);
    await italian(guardian);
    await expect(guardian.locator('html')).toHaveAttribute('lang', 'it-CH');

    await useSession(page, 'karin');
    const card = await openLanguages(page);
    await card.getByTestId('settings.languages.check.it-CH').uncheck();
    await expect(card.getByTestId('settings.languages.effect')).toHaveText(
      '4 Personen nutzen Italiano. Danach gilt Deutsch. Sie werden informiert.',
    );
    await shot('UJ-17.E22', 'SettingsSchool');
    await card.getByTestId('settings.languages.save').click();
    await expect(card.getByTestId('settings.languages.saved')).toBeVisible();

    // Her open app, live: German, chosen under Darstellung, and one unread notice.
    await expect(guardian.locator('html')).toHaveAttribute('lang', 'de-CH');
    await expect(guardian.getByTestId('account.appearance.title')).toHaveText('Darstellung');
    await expect(guardian.getByTestId('account.appearance.lang.de-CH')).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-17.E22', 'Appearance', guardian);
    await expect(guardian.getByTestId('shell.bell.count')).toHaveText('1');
    await guardian.getByTestId('shell.bell').click();
    const entry = guardian.getByTestId('notifications.entry');
    await expect(entry).toHaveCount(1);
    await expect(entry.getByTestId('notifications.entry.topic')).toHaveText('Sprache');
    await expect(entry.getByTestId('notifications.entry.what')).toHaveText(
      'Italiano wird nicht mehr angeboten. Deine Sprache ist jetzt Deutsch.',
    );
    await shot('UJ-17.E22', 'Notifications', guardian);
    // Her next email is German.
    await server.quiesce();
    const newest = (await mail.to(mirjam.email))[0]!;
    expect(newest.text).toContain('Sprache');
    expect(newest.text).toContain('Hallo Mirjam');

    // Italian again: nobody moves back, and nobody is told.
    const again = await openLanguages(page);
    await again.getByTestId('settings.languages.check.it-CH').check();
    await again.getByTestId('settings.languages.save').click();
    await expect(again.getByTestId('settings.languages.row.it-CH')).toContainText('Aktiv');
    await server.quiesce();
    await expect(guardian.locator('html')).toHaveAttribute('lang', 'de-CH');
    await expect(entry).toHaveCount(1);
  });
});

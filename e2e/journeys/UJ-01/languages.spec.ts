import { expect, test } from '../../fixtures';
import { seed } from '../../fixtures/seed';

// An auth journey: its staff have no second factor yet and sign in inside the test, so its server
// clones the fixture template, not the run's session template (AGENTS.md §6.8 Sessions).
test.use({ sessions: false });

// UJ-01.S12: the login page in four languages (slice 1C.2). A visitor who is not signed in switches
// the language; the choice is kept on this device until a person signs in, whose own language then
// applies (UJ-11.S13).

/** What the login page shows in each language (board Login). */
const LOGIN = [
  {
    locale: 'fr-CH',
    lead: 'Connecte-toi pour choisir tes modules et voir ton plan.',
    email: 'E-mail',
    send: 'Envoyer le lien de connexion',
    hint: 'Tu reçois un lien par e-mail. Il est valable 10 minutes.',
    invite: 'Les comptes sont créés uniquement sur invitation de l’école.',
    group: 'Langue',
  },
  {
    locale: 'it-CH',
    lead: 'Accedi per scegliere i moduli e vedere il tuo piano.',
    email: 'E-mail',
    send: 'Invia il link di accesso',
    hint: 'Ricevi un link via e-mail. È valido 10 minuti.',
    invite: 'Gli account vengono creati solo su invito della scuola.',
    group: 'Lingua',
  },
  {
    locale: 'en',
    lead: 'Sign in to choose modules and see your plan.',
    email: 'Email',
    send: 'Send sign-in link',
    hint: 'You will get a link by email. It is valid for 10 minutes.',
    invite: 'Accounts are created by invitation from the school only.',
    group: 'Language',
  },
] as const;

test.describe('UJ-01 languages', () => {
  test('a visitor switches the login page DE → FR → IT → EN without reload, and the choice stays @UJ-01.S12', async ({
    page,
    shot,
  }) => {
    await page.goto('/login');
    const button = (locale: string) => page.getByTestId(`auth.login.lang.${locale}`);

    // German first (the browser of the test speaks de-CH): every segment names its language.
    await expect(page.locator('html')).toHaveAttribute('lang', 'de-CH');
    await expect(button('de-CH')).toHaveAttribute('aria-pressed', 'true');
    await expect(button('de-CH')).toHaveAccessibleName('DE Deutsch');
    await expect(button('fr-CH')).toHaveAccessibleName('FR Français');
    await expect(button('it-CH')).toHaveAccessibleName('IT Italiano');
    await expect(button('en')).toHaveAccessibleName('EN English');
    await expect(page.getByRole('group', { name: 'Sprache' })).toBeVisible();
    await expect(page.getByTestId('auth.login.send')).toHaveText('Anmeldelink senden');
    await expect(page.getByTestId('auth.login.email')).toHaveAccessibleName('E-Mail');
    // No privacy notice address is set (UJ-17.S19 sets one): no Datenschutz link.
    await expect(page.getByTestId('auth.login.privacy')).toHaveCount(0);
    await shot('UJ-01.S12', 'Login');

    // A marker on the window: it would be gone after a reload.
    await page.evaluate(() => Object.assign(window, { skSameDocument: true }));

    for (const texts of LOGIN) {
      await button(texts.locale).click();
      await expect(page.locator('html')).toHaveAttribute('lang', texts.locale);
      await expect(button(texts.locale)).toHaveAttribute('aria-pressed', 'true');
      await expect(page.getByTestId('auth.login.lang.de-CH')).toHaveAttribute('aria-pressed', 'false');
      await expect(page.getByRole('group', { name: texts.group })).toBeVisible();
      await expect(page.getByText(texts.lead)).toBeVisible();
      await expect(page.getByTestId('auth.login.email')).toHaveAccessibleName(texts.email);
      await expect(page.getByTestId('auth.login.send')).toHaveText(texts.send);
      await expect(page.getByTestId('auth.login.hint')).toHaveText(texts.hint);
      await expect(page.getByText(texts.invite)).toBeVisible();
      // The school's logo and name stay.
      await expect(page.getByTestId('auth.login.school')).toHaveText(seed.school.name);
      await expect(page.getByTestId('auth.login.privacy')).toHaveCount(0);
      await shot('UJ-01.S12', `Login-${texts.locale}`);
    }
    expect(await page.evaluate(() => 'skSameDocument' in window), 'the page was not reloaded').toBe(true);

    // French, then the link: the "link sent" page keeps the choice.
    await button('fr-CH').click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'fr-CH');
    await page.getByTestId('auth.login.email').fill(seed.people.mirjam.email);
    await page.getByTestId('auth.login.send').click();
    await expect(page).toHaveURL('/login/sent');
    await expect(page.getByTestId('auth.sent.title')).toHaveText('Regarde dans ta boîte de réception');
    await expect(page.getByTestId('auth.sent.other')).toHaveText('Utiliser une autre adresse e-mail');
    await shot('UJ-01.S12', 'LoginSent');

    // The device keeps it: a new visit to the login page starts in French.
    await page.goto('/login');
    await expect(page.locator('html')).toHaveAttribute('lang', 'fr-CH');
    await expect(button('fr-CH')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('auth.login.send')).toHaveText('Envoyer le lien de connexion');
  });
});

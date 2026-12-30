import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17: a person's data, guardians, locks (slice 1A.2). The school admin signs in for real; the guardians
// and the student who follow live sign in for real too. The notices of S8 and S49 are rows of the
// notification list since slice 1A.8 (Go tests: TestGuardianAndRoleNotices); the list's page is
// slice 1A.9. Here the open pages follow live and the child's other guardians get no mail.

const roster = seed.roster;
const karin = seed.people.karin;
const nora = roster.students.find((s) => s.persona === seed.people.nora.persona)!;
const elin = roster.students.find((s) => s.externalId === roster.cast.elin)!;
const robin = roster.students.find((s) => s.externalId === roster.cast.robin)!;
/** Elin's guardians. */
const elinsGuardians = roster.guardians.filter((g) => g.children.split(', ').includes(elin.name));
const stefan = elinsGuardians.find((g) => g.name.startsWith('Stefan'))!;
const regula = elinsGuardians.find((g) => g.name.startsWith('Regula'))!;
/** The spelling of Nora's passport, which her account carries; the roster spells it differently. */
const passportName = seed.people.nora.firstName;

/** Opens a student's person page from the people list. */
async function openStudent(page: Page, name: string): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId('people.list.search').fill(name);
  await expect(page.getByTestId('people.list.row')).toHaveCount(1);
  await page.getByTestId('people.list.name').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(name);
}

/** Edits Nora's first name to the passport's spelling. */
async function correctNora(page: Page): Promise<void> {
  await page.getByTestId('people.person.edit').click();
  await expect(page.getByTestId('people.edit.title')).toHaveText(`${nora.name} bearbeiten`);
  await page.getByTestId('people.edit.firstName').fill(passportName);
}

/** The newest entry of the dashboard's audit trail. */
async function newestAudit(page: Page) {
  await page.getByTestId('shell.nav.overview').click();
  await expect(page).toHaveURL('/overview');
  return page.getByTestId('people.dashboard.audit.row').first();
}

test.describe('UJ-17 the office: data, guardians, locks', () => {
  test('the office changes the name of a child @UJ-17.S5 @phone', async ({ page, shot }) => {
    await useSession(page, 'karin');
    await openStudent(page, nora.name);
    await correctNora(page);
    await expect(page.getByTestId('people.edit.effect')).toHaveText(
      'Änderungen an Name, Geburtsdatum oder E-Mail informieren niemanden persönlich.',
    );
    await shot('UJ-17.S5', 'PersonEdit');
    await page.getByTestId('people.edit.save').click();

    await expect(page.getByTestId('people.person.name')).toHaveText(`${passportName} ${nora.lastName}`);
    await expect(page.getByTestId('people.person.firstName')).toHaveText(passportName);
    await expect(page.getByTestId('people.person.externalId')).toHaveText(nora.externalId);
    await shot('UJ-17.S5', 'PersonDetail');

    // One audit row: the newest entry of the dashboard; the whole trail has old and new.
    const entry = await newestAudit(page);
    await expect(page.getByTestId('people.dashboard.audit.row')).toHaveCount(1);
    await expect(entry.getByTestId('people.dashboard.audit.what')).toHaveText(
      `${passportName} ${nora.lastName}: Vorname geändert`,
    );
    await expect(entry.getByTestId('people.dashboard.audit.who')).toHaveText(karin.name);
    await shot('UJ-17.S5', 'Dashboard');
  });

  test('without a last name nothing is saved @UJ-17.E1', async ({ page, shot }) => {
    await useSession(page, 'karin');
    await openStudent(page, nora.name);
    await correctNora(page);
    await page.getByTestId('people.edit.lastName').fill('');
    await page.getByTestId('people.edit.save').click();

    await expect(page.getByRole('alert').filter({ hasText: 'Nachname fehlt.' })).toHaveCount(1);
    await expect(page.getByTestId('people.edit.status')).toHaveText('Noch nicht gespeichert. Bitte prüfen: Nachname.');
    await expect(page).toHaveURL(/\/edit$/);
    await shot('UJ-17.E1', 'PersonEdit');

    // Nothing saved: the person page still shows the old name, and the trail is empty.
    await page.getByRole('link', { name: 'Abbrechen' }).click();
    await expect(page.getByTestId('people.person.firstName')).toHaveText(nora.firstName);
    await expect(page.getByTestId('people.person.lastName')).toHaveText(nora.lastName);
    await newestAudit(page);
    await expect(page.getByTestId('people.dashboard.audit.empty')).toBeVisible();
  });

  test("a guardian's rights change; his open start page follows @UJ-17.S8", async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    // Stefan is signed in: his start page shows Elin.
    const home = await newPage();
    await signIn(home, server, mail, stefan.email);
    const child = home.getByTestId('shell.child');
    await expect(child.getByTestId('shell.child.name')).toHaveText([elin.name]);
    await expect(child.getByTestId('shell.child.infoOnly')).toHaveCount(0);

    await useSession(page, 'karin');
    await openStudent(page, elin.name);
    const box = page.getByTestId('people.person.guardian').filter({ hasText: stefan.name });
    await box.getByTestId('people.person.guardian.edit').click();
    await expect(page.getByTestId('people.rights.title')).toHaveText(`Rechte von ${stefan.name}`);
    // The six rights per child.
    const rights = ['Sorgerecht', 'Schulisches', 'Rechnungen', 'Abholen', 'Einwilligungen', 'Nur Information'];
    for (const right of rights) await expect(page.getByRole('checkbox', { name: right })).toBeVisible();
    await expect(page.getByRole('checkbox', { name: 'Sorgerecht' })).toBeChecked();
    await page.getByRole('checkbox', { name: 'Sorgerecht' }).uncheck();
    await page.getByRole('checkbox', { name: 'Schulisches' }).uncheck();
    await page.getByRole('checkbox', { name: 'Nur Information' }).check();
    await expect(page.getByTestId('people.rights.effect')).toHaveText(
      'Ändern sich Rechte oder Verknüpfungen eines Elternteils, wird dieser Elternteil informiert.',
    );
    // Without a reason nothing is saved (UJ-10.S3).
    await page.getByTestId('people.rights.save').click();
    await expect(page.getByTestId('people.rights.status')).toContainText('Begründung');
    await page.getByTestId('people.rights.reason').fill('Auf Wunsch der Familie');
    await shot('UJ-17.S8', 'PersonEdit');
    await page.getByTestId('people.rights.save').click();

    // Saved: Stefan holds only Nur Information for Elin.
    await expect(page).toHaveURL(/\/people\/[0-9a-f-]+$/);
    await expect(box.getByTestId('people.person.guardian.right')).toHaveText(['Nur Information']);
    await expect(box.getByTestId('people.person.guardian.denied')).toHaveText(
      'Nicht erteilt: Sorgerecht, Schulisches, Rechnungen, Abholen, Einwilligungen',
    );
    await shot('UJ-17.S8', 'PersonDetail');
    // His open session follows live.
    await expect(child.getByTestId('shell.child.infoOnly')).toHaveText('Nur Information');
    await shot('UJ-17.S8', 'Home', home);

    // One audit row with before and after.
    const entry = await newestAudit(page);
    await expect(entry.getByTestId('people.dashboard.audit.what')).toHaveText(
      `Rechte von ${stefan.name} für ${elin.name}: Nur Information`,
    );
    await expect(page.getByTestId('people.dashboard.audit.row')).toHaveCount(1);
    // Elin's mother is not told.
    await server.quiesce();
    expect(await mail.to(regula.email)).toEqual([]);

    // Elternteil verknüpfen opens the same form with an empty guardian.
    await openStudent(page, elin.name);
    await page.getByTestId('people.person.guardian.link').click();
    await expect(page.getByTestId('people.rights.title')).toHaveText('Elternteil verknüpfen');
    await expect(page.getByTestId('people.rights.firstName')).toHaveValue('');
    await expect(page.getByTestId('people.rights.email')).toHaveValue('');
    // Nobody gets a right that was not ticked (REQ-CUST-GOV-010).
    for (const right of rights) await expect(page.getByRole('checkbox', { name: right })).not.toBeChecked();
  });

  test('a guardian linked by mistake is unlinked; her open page follows @UJ-17.S49', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const mirjam = seed.people.mirjam;
    const home = await newPage();
    await signIn(home, server, mail, mirjam.email);
    const names = home.getByTestId('shell.child').getByTestId('shell.child.name');
    const own = roster.guardians.find((g) => g.email === mirjam.email)!.children.split(', ');
    await expect(names).toHaveText(own);

    // By mistake, the school admin links Mirjam to Elin.
    await useSession(page, 'karin');
    await openStudent(page, elin.name);
    await page.getByTestId('people.person.guardian.link').click();
    await page.getByTestId('people.rights.firstName').fill(mirjam.firstName);
    await page.getByTestId('people.rights.lastName').fill(mirjam.lastName);
    await page.getByTestId('people.rights.email').fill(mirjam.email);
    await page.getByRole('checkbox', { name: 'Sorgerecht' }).check();
    await page.getByTestId('people.rights.save').click();
    const box = page.getByTestId('people.person.guardian').filter({ hasText: mirjam.name });
    await expect(box).toHaveCount(1);
    await expect(names).toHaveText([elin.name, ...own]);

    await box.getByTestId('people.person.guardian.unlink').click();
    await expect(box).toHaveCount(0);
    // Sorted by last name, then first name.
    await expect(page.getByTestId('people.person.guardian.name')).toHaveText([regula.name, stefan.name]);
    await shot('UJ-17.S49', 'PersonDetail');
    // Live, she no longer sees Elin.
    await expect(names).toHaveText(own);
    await shot('UJ-17.S49', 'Home', home);

    // One audit row; Elin's other guardians are not told.
    const entry = await newestAudit(page);
    await expect(entry.getByTestId('people.dashboard.audit.what')).toHaveText(`${mirjam.name} von ${elin.name} gelöst`);
    await server.quiesce();
    expect(await mail.to(stefan.email)).toEqual([]);
    expect(await mail.to(regula.email)).toEqual([]);
  });

  test('a locked account is unlocked; the neutral email @UJ-17.S10', async ({ page, newPage, server, mail, shot }) => {
    // Robin is signed in.
    const robinPage = await newPage();
    await signIn(robinPage, server, mail, robin.email);

    await useSession(page, 'karin');
    await openStudent(page, robin.name);
    await expect(page.getByTestId('people.person.account.status')).toHaveText('Aktiv');
    await page.getByTestId('people.person.lock').click();
    await expect(page.getByTestId('people.person.account.status')).toHaveText('Gesperrt');
    // His open session ends: the socket is closed (1008), and his page lands on the login page.
    await expect(robinPage).toHaveURL('/login');
    await expect(page.getByTestId('people.person.unlock')).toBeVisible();
    // His data is unchanged.
    await expect(page.getByTestId('people.person.class')).toHaveText(
      `${robin.class} · Klassenlehrperson ${robin.classTeacher}`,
    );
    await shot('UJ-17.S10', 'PersonDetail');
    await server.quiesce();
    // The newest mail is the neutral one; the older is his sign-in link.
    const locked = await mail.to(robin.email);
    expect(locked).toHaveLength(2);
    expect(locked[0]!.subject).toBe('Konto gesperrt');
    expect(locked[0]!.text).not.toContain(karin.name);

    // The people list shows Gesperrt.
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.list.search').fill(robin.name);
    await expect(page.getByTestId('people.list.status.chip')).toHaveText(['Gesperrt']);
    await shot('UJ-17.S10', 'People');

    // While locked, the sign-in form answers as for any address, but no email is sent.
    await robinPage.goto('/login');
    await robinPage.getByTestId('auth.login.email').fill(robin.email);
    await robinPage.getByTestId('auth.login.send').click();
    await expect(robinPage).toHaveURL('/login/sent');
    await shot('UJ-17.S10', 'LoginSent', robinPage);
    await server.quiesce();
    expect(await mail.to(robin.email)).toHaveLength(2);

    // Unlocked: the neutral email, and he signs in again.
    await page.getByTestId('people.list.name').click();
    await page.getByTestId('people.person.unlock').click();
    await expect(page.getByTestId('people.person.account.status')).toHaveText('Aktiv');
    await server.quiesce();
    const unlocked = await mail.to(robin.email);
    expect(unlocked.map((m) => m.subject).slice(0, 2)).toEqual(['Konto entsperrt', 'Konto gesperrt']);
    await signIn(robinPage, server, mail, robin.email);

    // Lock and unlock are both in the audit trail.
    await newestAudit(page);
    await expect(page.getByTestId('people.dashboard.audit.what')).toHaveText([
      `Konto von ${robin.name} entsperrt`,
      `Konto von ${robin.name} gesperrt`,
    ]);
  });
});

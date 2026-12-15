import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { ApiAccess, ApiKeyMode, callApi, createApiKey, setApiAccess } from '../../fixtures/api';
import type { Server } from '../../fixtures/harness';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { totpCode, totpStep } from '../../fixtures/totp';

// UJ-11: the personal API keys (slice 1D.20; REQ-TECH-SEC-014, REQ-CUST-GOV-031; board ApiAccess). A key is
// created after the step-up, shown once, and acts as its person through POST /api/v1 until it is revoked; the
// form refuses what is not valid, and a person the school's setting does not allow is told why.

const karin = seed.people.karin;
const mirjam = seed.people.mirjam;
const WHO_AM_I = 'schulkern.core.v1.SessionService/WhoAmI';

/** The step-up code of a stored staff session at the server's clock now (a new step, UJ-01.E5). */
async function stepUpCode(server: Server, secret: string, lastStep: number): Promise<string> {
  let now = await server.clock.now();
  if (totpStep(now) <= lastStep) now = await server.clock.advance('30s');
  return totpCode(secret, now);
}

/** Opens Konto › API-Zugang from the account page. */
async function openApiAccess(page: Page): Promise<void> {
  await page.goto('/account');
  await page.getByTestId('account.api').click();
  await expect(page).toHaveURL('/account/api');
  await expect(page.getByTestId('api.title')).toHaveText('API-Zugang');
}

test.describe('UJ-11 personal API keys', () => {
  test('a key after the step-up, shown once, revoked: then the API answers 401 @UJ-11.S22 @phone', async ({
    page,
    server,
    shot,
    mail,
  }) => {
    const factor = storedFactor(server, 'karin', karin.email);
    await useSession(page, 'karin');
    await setApiAccess(page.request, server.url, ApiAccess.API_ACCESS_ALL);
    await server.clock.advance('25m');
    await server.quiesce();
    await openApiAccess(page);
    await expect(page.getByTestId('api.empty')).toHaveText('Du hast noch keinen API-Schlüssel.');

    await page.getByTestId('api.create').click();
    await page.getByTestId('api.form.name').fill('Claude Datenübernahme');
    await expect(page.getByTestId('api.form.days')).toHaveValue('30');
    await page.getByTestId('api.form.mode.write').click();
    await expect(page.getByTestId('api.form.privacy')).toContainText('oft ins Ausland');
    await page.getByTestId('api.form.submit').click();

    // The second factor is 25 minutes old: the step-up prompt first.
    await expect(page.getByTestId('shell.stepUp.title')).toHaveText('Bestätige, dass du es bist');
    await expect(page.getByTestId('shell.stepUp.action')).toContainText('API-Schlüssel erstellen');
    await shot('UJ-11.S22', 'Totp');
    await page.getByTestId('shell.stepUp.code').fill(await stepUpCode(server, factor.secret, factor.lastStep));
    await page.getByTestId('shell.stepUp.submit').click();

    // Shown once.
    const value = page.getByTestId('api.secret.value');
    await expect(value).toHaveText(/^skt_[A-Z2-7]{52}$/);
    const secret = (await value.textContent())!.trim();
    await expect(page.getByTestId('api.secret.warning')).toHaveText(
      'Kopiere den Schlüssel jetzt. Er wird nicht wieder angezeigt.',
    );
    await expect(page.getByTestId('api.secret.copy')).toBeVisible();
    await shot('UJ-11.S22', 'ApiAccess');
    await page.getByTestId('api.secret.done').click();
    await expect(page.getByTestId('api.secret')).toHaveCount(0);
    await expect(page.getByTestId('api.key.line')).toHaveText(
      'Claude Datenübernahme · Lesen und ändern · alle Rollen · läuft ab 10.02.2027 · noch nie benutzt',
    );

    // After a reload the value is nowhere on the page.
    await page.reload();
    await expect(page.getByTestId('api.key')).toHaveCount(1);
    expect(await page.content()).not.toContain(secret);

    // The email.
    await server.quiesce();
    const created = (await mail.to(karin.email)).filter((m) => m.subject === 'Ein API-Schlüssel wurde erstellt');
    expect(created).toHaveLength(1);
    expect(created[0]!.text).toContain('«Claude Datenübernahme»');
    expect(created[0]!.text).toContain('10.02.2027');
    expect(created[0]!.text).toContain('Warst du es nicht?');
    expect(created[0]!.text).not.toContain(secret);

    // The key works until it is revoked.
    expect((await callApi(server.url, secret, WHO_AM_I)).status).toBe(200);
    await page.getByTestId('api.key.revoke').click();
    await expect(page.getByTestId('api.revoke.question')).toContainText('verlieren sofort den Zugang');
    await page.getByTestId('api.key.revoke.confirm').click();
    await expect(page.getByTestId('api.key')).toHaveCount(0);
    await expect(page.getByTestId('api.status')).toHaveText('Der Schlüssel «Claude Datenübernahme» ist widerrufen.');
    const after = await callApi(server.url, secret, WHO_AM_I);
    expect(after.status).toBe(401);
    expect(after.body.code).toBe('UNAUTHENTICATED');
  });

  test('91 days and no name are refused; families and the access off are told why @UJ-11.E23', async ({
    page,
    server,
    newPage,
    shot,
    mail,
  }) => {
    await useSession(page, 'karin');
    await setApiAccess(page.request, server.url, ApiAccess.API_ACCESS_ALL);
    await openApiAccess(page);
    await page.getByTestId('api.create').click();
    await page.getByTestId('api.form.name').fill('Zu lange');
    await page.getByTestId('api.form.days').fill('91');
    await page.getByTestId('api.form.submit').click();
    await expect(page.getByText('Höchstens 90 Tage.', { exact: true })).toBeVisible();
    await page.getByTestId('api.form.days').fill('30');
    await page.getByTestId('api.form.name').fill('');
    await page.getByTestId('api.form.submit').click();
    await expect(page.getByText('Bitte einen Namen angeben.', { exact: true })).toBeVisible();
    await shot('UJ-11.E23', 'ApiAccess');
    await expect(page.getByTestId('shell.stepUp')).toHaveCount(0);
    await page.getByTestId('api.form.cancel').click();
    await expect(page.getByTestId('api.empty')).toBeVisible();
    await server.quiesce();
    expect((await mail.to(karin.email)).filter((m) => m.subject === 'Ein API-Schlüssel wurde erstellt')).toEqual([]);

    // Only the staff: Mirjam is told, and there is no Schlüssel erstellen.
    await setApiAccess(page.request, server.url, ApiAccess.API_ACCESS_STAFF);
    const family = await newPage();
    await signIn(family, server, mail, mirjam.email);
    await openApiAccess(family);
    await expect(family.getByTestId('api.off')).toHaveText(
      'Die Schule hat den API-Zugang für Eltern und Schülerinnen nicht eingeschaltet.',
    );
    await expect(family.getByTestId('api.create')).toHaveCount(0);
    await shot('UJ-11.E23', 'ApiAccess', family);

    // Off: Lukas is told, without Schlüssel erstellen; a key he made before stays in his list.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    const before = await createApiKey(teacher.request, server.url, 'Unterrichtsplanung', ApiKeyMode.API_KEY_MODE_READ);
    await setApiAccess(page.request, server.url, ApiAccess.API_ACCESS_OFF);
    await openApiAccess(teacher);
    await expect(teacher.getByTestId('api.off')).toHaveText('Die Schule hat den API-Zugang nicht eingeschaltet.');
    await expect(teacher.getByTestId('api.create')).toHaveCount(0);
    await expect(teacher.getByTestId('api.key.name')).toHaveText(['Unterrichtsplanung']);
    const off = await callApi(server.url, before, WHO_AM_I);
    expect(off.status).toBe(403);
    expect(off.body.reason).toBe('api_disabled');
  });
});

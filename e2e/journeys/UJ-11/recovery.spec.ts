import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { StaffServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/staff';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { START, signIn, storedFactor, useSession } from '../../fixtures/login';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { totpCode, totpStep } from '../../fixtures/totp';

// UJ-11.S3, S40, E2, E41, E48: a staff member without any second factor gets back in with two people (slice 5C.2). The
// secretary opens the recovery after a check in person, the school admin approves or declines it; nobody can do both.
// E48: one that nobody decides ends after a day.

const { karin, andrea, lukas, mirjam } = seed.people;
const LOST = 'Telefon verloren, im Büro mit Ausweis geprüft';

/** Opens a staff member's person page from the people list and returns her ID. */
async function openStaff(page: Page, name: string): Promise<string> {
  await page.goto('/people?kind=staff');
  await page.getByTestId('people.list.search').fill(name);
  await expect(page.getByTestId('people.list.row')).toHaveCount(1);
  await page.getByTestId('people.list.name').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(name);
  return new URL(page.url()).pathname.split('/').pop()!;
}

/** Fills in the form and opens the recovery. */
async function openRecovery(page: Page): Promise<void> {
  await page.getByTestId('people.recovery.open').click();
  // The button stands at the end of the page: the form takes the focus.
  await expect(page.getByTestId('people.recovery.form.title')).toBeFocused();
  await expect(page.getByTestId('people.recovery.form.title')).toBeInViewport();
  await page.getByTestId('people.recovery.checked').check();
  await page.getByTestId('people.recovery.reason').fill(LOST);
  await page.getByTestId('people.recovery.submit').click();
  await expect(page.getByTestId('people.recovery.pending')).toBeVisible();
}

/** Enters the code of the step-up prompt for the stored session of the school admin. */
async function confirmStepUp(page: Page, server: Server): Promise<void> {
  const factor = storedFactor(server, 'karin', karin.email);
  await expect(page.getByTestId('shell.stepUp.title')).toHaveText('Bestätige, dass du es bist');
  const now = await server.clock.now();
  expect(totpStep(now)).toBeGreaterThan(factor.lastStep);
  await page.getByTestId('shell.stepUp.code').fill(totpCode(factor.secret, now));
  await page.getByTestId('shell.stepUp.submit').click();
}

/** The status a call ends with: "OK", or its message. */
const outcome = (call: Promise<unknown>) =>
  call.then(
    () => 'OK',
    (error: { code?: number; message?: string }) => `${error.code} ${error.message}`,
  );

test.describe('UJ-11 recovery of a staff member', () => {
  test('the secretary opens it, the school admin approves it, the link leads to a new second factor @UJ-11.S3 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    // Lukas is signed in somewhere; the secretary has his page open.
    const his = await newPage();
    await useSession(his, 'lukas');
    await useSession(page, 'andrea');
    await openStaff(page, lukas.name);
    const admin = await newPage();
    await useSession(admin, 'karin');
    await expect(admin.getByTestId('people.dashboard.recovery')).toHaveCount(0);

    await openRecovery(page);
    await expect(page.getByTestId('people.recovery.state')).toHaveText('Wartet auf Bewilligung');
    await expect(page.getByTestId('people.recovery.openedBy')).toContainText(andrea.name);
    await expect(page.getByTestId('people.recovery.why')).toHaveText(LOST);
    await expect(page.getByTestId('people.recovery.approve')).toHaveCount(0);
    await shot('UJ-11.S3', 'PersonDetail', page);
    // It changes nothing yet: he works on, and he is told, so that he can object.
    await server.quiesce();
    const told = (await mail.to(lukas.email))[0]!;
    expect(told.subject).toBe(`Wiederherstellung deines Kontos bei ${seed.school.name} eröffnet`);
    expect(told.text).toContain('Warst du das nicht? Melde es sofort dem Sekretariat.');
    await his.reload();
    await expect(his.getByTestId('shell.app')).toBeVisible();

    // Live on her Übersicht, and in her notifications.
    await expect(admin.getByTestId('people.dashboard.recovery.title')).toHaveText(
      `Wiederherstellung für ${lukas.name} bewilligen`,
    );
    await shot('UJ-11.S3', 'Dashboard', admin);
    await admin.goto('/notifications');
    const entry = admin.getByTestId('notifications.entry').first();
    await expect(entry).toContainText(`Für ${lukas.name} eröffnet, wartet auf deine Bewilligung`);
    await shot('UJ-11.S3', 'Notifications', admin);

    // 25 minutes later her second factor is asked for again; until then nothing is revoked.
    await server.clock.advance('25m');
    await server.quiesce();
    await admin.goto('/overview');
    await admin.getByTestId('people.dashboard.recovery').click();
    await expect(admin.getByTestId('people.recovery.title')).toHaveText('Wiederherstellung bewilligen?');
    await expect(admin.getByTestId('people.recovery.effects')).toContainText(`enden alle Sitzungen von ${lukas.name}`);
    await shot('UJ-11.S3', 'PersonDetail', admin);
    await admin.getByTestId('people.recovery.approve').click();
    await confirmStepUp(admin, server);
    await expect(admin.getByTestId('people.recovery.approved')).toContainText(`von ${karin.name}`);
    await expect(admin.getByTestId('people.person.account.signIn')).toContainText('Wiederherstellung läuft');
    await expect(admin.getByTestId('people.person.account.recovering')).toContainText('eröffne eine neue');

    // Live: his socket closes (1008), he stands on the login page; the secretary sees who approved it.
    await expect(his).toHaveURL('/login');
    expect((await his.request.post('/auth/refresh')).status()).toBe(401);
    await expect(page.getByTestId('people.recovery.approved')).toContainText(`von ${karin.name}`);
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.entry').first()).toContainText(
      `Für ${lukas.name}: offen → bewilligt, der Link ist unterwegs`,
    );

    // The link says what happened and leads to the set-up; the portal opens only with the new factor.
    await server.quiesce();
    const link = /https?:\/\/[^\s/]+\/login\/recovery#[\w-]{43}(?=\s|$)/.exec((await mail.to(lukas.email))[0]!.text);
    expect(link, 'the mail holds the recovery link').not.toBeNull();
    await his.goto(link![0]);
    await expect(his.getByTestId('auth.confirm.title')).toHaveText(`Zugang für ${lukas.name} wiederherstellen`);
    await shot('UJ-11.S3', 'LoginSent', his);
    await his.getByTestId('auth.confirm.submit').click();
    await expect(his).toHaveURL('/account/second-factor');
    await expect(his.getByTestId('auth.setup.recovered')).toContainText('gelten nicht mehr');
    expect((await his.request.post('/auth/ws-ticket')).status(), 'no socket before the new factor').toBe(403);
    await shot('UJ-11.S3', 'Totp', his);
    const secret = (await his.getByTestId('auth.setup.secret').textContent())!.trim();
    await his.getByTestId('auth.setup.code').fill(totpCode(secret, await server.clock.now()));
    const activated = his.waitForResponse((r) => new URL(r.url()).pathname === '/auth/totp/activate');
    await his.getByTestId('auth.setup.submit').click();
    expect((await activated).status()).toBe(200);
    await expect(his.getByTestId('auth.codes.code')).toHaveCount(10);
    await his.getByTestId('auth.codes.continue').click();
    await expect(his).toHaveURL(START);
    // Used once, the link leads back to the school office.
    await his.goto(link![0]);
    await expect(his.getByTestId('auth.expired.text')).toContainText('Melde dich beim Sekretariat');

    // The trail names both people and the reason.
    await admin.goto('/audit');
    const approved = admin.getByTestId('audit.row').first();
    await expect(approved).toContainText(`Wiederherstellung bewilligt (eröffnet von ${andrea.name})`);
    await expect(approved).toContainText(LOST);
    await shot('UJ-11.S3', 'AuditTrail', admin);
  });

  test('a recovery is declined with a reason and can be opened again @UJ-11.S40', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const his = await newPage();
    await useSession(his, 'lukas');
    const office = await newPage();
    await useSession(office, 'andrea');
    await openStaff(office, lukas.name);
    await openRecovery(office);

    await useSession(page, 'karin');
    await openStaff(page, lukas.name);
    await page.getByTestId('people.recovery.decline').click();
    await expect(page.getByRole('alert')).toHaveText('Bitte einen Grund angeben.');
    await page.getByTestId('people.recovery.declineReason').fill('Bitte zuerst die Codes im Safe prüfen.');
    await shot('UJ-11.S40', 'PersonDetail');
    await page.getByTestId('people.recovery.decline').click();
    await expect(page.getByTestId('people.recovery.declined')).toContainText(
      `von ${karin.name}: «Bitte zuerst die Codes im Safe prüfen.»`,
    );

    // The secretary reads it live; his session goes on, and he hears that it ended; a new recovery can be opened.
    await expect(office.getByTestId('people.recovery.declined')).toContainText(
      'Bitte zuerst die Codes im Safe prüfen.',
    );
    await server.quiesce();
    await his.reload();
    await expect(his.getByTestId('shell.app')).toBeVisible();
    const told = (await mail.to(lukas.email))[0]!;
    expect(told.subject).toBe(`Wiederherstellung deines Kontos bei ${seed.school.name} beendet`);
    expect(told.text).not.toContain('Safe');
    await openRecovery(office);
    await office.goto('/notifications');
    const entry = office.getByTestId('notifications.entry').first();
    await expect(entry).toContainText(`Für ${lukas.name}: offen → abgelehnt`);
    await expect(entry).toContainText('Bitte zuerst die Codes im Safe prüfen.');
  });

  test('whoever opened a recovery cannot approve it, not in a second tab and not through the raw RPC @UJ-11.E2', async ({
    page,
    newTab,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    // As the only school admin she could not: nobody else could approve it.
    await openStaff(page, lukas.name);
    await page.getByTestId('people.recovery.open').click();
    await page.getByTestId('people.recovery.checked').check();
    await page.getByTestId('people.recovery.reason').fill(LOST);
    await page.getByTestId('people.recovery.submit').click();
    await expect(page.getByTestId('people.recovery.problem')).toContainText(
      'Niemand ausser dir könnte sie bewilligen. Lass das Sekretariat die Wiederherstellung eröffnen',
    );
    // Petra Lang becomes the second one (role 9 is ROLE_SCHOOL_ADMIN of schulkern.core.v1.Role).
    await openStaff(page, 'Petra Lang');
    await page.getByTestId('people.person.roles.edit').click();
    await page.getByTestId('people.roles.role-9').check();
    await page.getByTestId('people.roles.save').click();
    await expect(page.getByTestId('people.person.role.state').last()).toHaveText('Zugewiesen');
    await openStaff(page, lukas.name);
    await openRecovery(page);
    const tab = await newTab();
    await tab.goto(page.url());
    await expect(tab.getByTestId('people.recovery.self')).toContainText(
      'Du hast diese Wiederherstellung selbst eröffnet.',
    );
    await expect(tab.getByTestId('people.recovery.self')).toContainText('eine andere Person mit der Rolle');
    await expect(tab.getByTestId('people.recovery.approve')).toHaveCount(0);
    await shot('UJ-11.E2', 'PersonDetail', tab);

    const rpc = await rawRpc(page.request, server.url);
    try {
      const m = StaffServiceDefinition.methods;
      const userId = new URL(page.url()).pathname.split('/').pop()!;
      const standing = await firstValueFrom(
        rpc.transport.request(StaffServiceDefinition, m.getStaffStanding, { userId }),
      );
      const recoveryId = standing.recovery!.id;
      const idempotencyKey = crypto.randomUUID();
      // 9 is FAILED_PRECONDITION.
      expect(
        await outcome(
          firstValueFrom(
            rpc.transport.request(StaffServiceDefinition, m.approveStaffRecovery, { idempotencyKey, recoveryId }),
          ),
        ),
      ).toBe('9 opener');
    } finally {
      rpc.close();
    }

    // She takes it back; the other tab follows, and it can be opened again.
    await page.getByTestId('people.recovery.withdraw').click();
    await expect(page.getByTestId('people.recovery.pending')).toHaveCount(0);
    await expect(tab.getByTestId('people.recovery.pending')).toHaveCount(0);
    await expect(tab.getByTestId('people.recovery.open')).toBeVisible();
  });

  test('a recovery nobody decides ends after 24 hours, and both are told @UJ-11.E48', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'andrea');
    await openStaff(page, lukas.name);
    await openRecovery(page);
    await server.quiesce();
    await server.clock.advance('24h');
    await server.quiesce();
    await expect(page.getByTestId('people.recovery.expired')).toContainText(
      `Innert 24 Stunden hat niemand entschieden. Am Zugang von ${lukas.name} hat sich nichts geändert.`,
    );
    await expect(page.getByTestId('people.recovery.open')).toBeVisible();
    await shot('UJ-11.E48', 'PersonDetail');
    const told = (await mail.to(lukas.email))[0]!;
    expect(told.subject).toBe(`Wiederherstellung deines Kontos bei ${seed.school.name} beendet`);
    expect(told.text).toContain('An deinem Zugang hat sich nichts geändert.');
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.entry').first()).toContainText(
      `Für ${lukas.name}: nach 24 Stunden ohne Entscheid beendet`,
    );
  });

  test('no recovery without the check in person, and only the office opens and only the admin approves @UJ-11.E41', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'andrea');
    const userId = await openStaff(page, lukas.name);
    await page.getByTestId('people.recovery.open').click();
    await page.getByTestId('people.recovery.reason').fill(LOST);
    await page.getByTestId('people.recovery.submit').click();
    await expect(page.getByTestId('people.recovery.checked.missing')).toContainText(
      'Ohne persönliche Prüfung geht es nicht.',
    );
    await shot('UJ-11.E41', 'PersonDetail');
    await page.reload();
    await expect(page.getByTestId('people.recovery.open')).toBeVisible();
    await expect(page.getByTestId('people.recovery.pending')).toHaveCount(0);

    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    const guardian = await newPage();
    await signIn(guardian, server, mail, mirjam.email);
    const m = StaffServiceDefinition.methods;
    const calls: [Page, (rpc: RawRpc) => Promise<unknown>][] = [
      ...[teacher, guardian].map((p): [Page, (rpc: RawRpc) => Promise<unknown>] => [
        p,
        (rpc) =>
          firstValueFrom(
            rpc.transport.request(StaffServiceDefinition, m.openStaffRecovery, {
              idempotencyKey: crypto.randomUUID(),
              userId,
              checkedInPerson: true,
              reason: LOST,
            }),
          ),
      ]),
      [
        page,
        (rpc) =>
          firstValueFrom(
            rpc.transport.request(StaffServiceDefinition, m.approveStaffRecovery, {
              idempotencyKey: crypto.randomUUID(),
              recoveryId: crypto.randomUUID(),
            }),
          ),
      ],
    ];
    for (const [who, call] of calls) {
      const rpc = await rawRpc(who.request, server.url);
      try {
        // 7 is PERMISSION_DENIED.
        expect(await outcome(call(rpc))).toMatch(/^7 /);
      } finally {
        rpc.close();
      }
    }
  });
});

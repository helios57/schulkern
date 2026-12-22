import { expect, test } from '../../fixtures';
import { ApiAccess, ApiKeyMode, Role, createApiKey, setApiAccess } from '../../fixtures/api';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17: the school's API access in the settings (slice 1D.20; REQ-CUST-GOV-031; board SettingsSchool). Off by
// default; the school admin switches it on for the staff after the privacy notice, sees every key of the school
// without its value and revokes one: its person is told live and by email. The secretary has no such section.

const lukas = seed.people.lukas;

test.describe('UJ-17 the API access of the school', () => {
  test('switched on for the staff, every key listed, one revoked and its person told @UJ-17.S86 @phone', async ({
    page,
    server,
    newPage,
    shot,
    mail,
  }) => {
    // Karin and Lukas made their keys while the access was on; now it is off.
    await useSession(page, 'karin');
    await setApiAccess(page.request, server.url, ApiAccess.API_ACCESS_ALL);
    await createApiKey(page.request, server.url, 'Claude Datenübernahme', ApiKeyMode.API_KEY_MODE_WRITE);
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await createApiKey(teacher.request, server.url, 'Unterrichtsplanung', ApiKeyMode.API_KEY_MODE_READ, [
      Role.ROLE_TEACHER,
    ]);
    await setApiAccess(page.request, server.url, ApiAccess.API_ACCESS_OFF);
    await server.quiesce();
    await teacher.goto('/notifications');

    await page.goto('/settings');
    const card = page.getByTestId('settings.api');
    await card.scrollIntoViewIfNeeded();
    await expect(card.getByTestId('settings.api.current')).toHaveText('Gespeichert: Aus');
    await expect(card.getByTestId('settings.api.off')).toHaveAttribute('aria-pressed', 'true');
    await expect(card.getByTestId('settings.api.privacy')).toContainText(
      'Mit einem API-Schlüssel kann eine Person Daten, die sie sehen darf, an ein KI-Werkzeug geben',
    );
    await card.getByTestId('settings.api.staff').click();
    await card.getByTestId('settings.api.save').click();
    await expect(card.getByTestId('settings.api.status')).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.api.current')).toHaveText('Gespeichert: Nur Mitarbeitende');

    // Every key of the school, never a value.
    const keys = card.getByTestId('settings.api.key');
    await expect(keys.getByTestId('settings.api.key.name')).toHaveText(['Unterrichtsplanung', 'Claude Datenübernahme']);
    await expect(keys.getByTestId('settings.api.key.owner')).toHaveText([
      'Lukas Meier (Lehrperson)',
      'Karin Tobler (Schulleitung)',
    ]);
    await expect(keys.first().getByTestId('settings.api.key.meta')).toContainText(
      'Nur lesen · Lehrperson · erstellt 11.01.2027',
    );
    expect(await page.content()).not.toMatch(/skt_[A-Z2-7]{52}/);
    await shot('UJ-17.S86', 'SettingsSchool');

    // Nobody was told about the change: no key stopped working. Lukas holds only the notice of the switch-off
    // before the step (his key stopped working then).
    const about = teacher.getByTestId('notifications.entry').filter({ hasText: 'API' });
    await expect(about.getByTestId('notifications.entry.what')).toHaveText([
      'Die Schule hat den API-Zugang ausgeschaltet. Deine API-Schlüssel wirken nicht mehr.',
    ]);

    // Unterrichtsplanung revoked: Lukas is told live and by email.
    const planning = keys.filter({ hasText: 'Unterrichtsplanung' });
    await planning.getByTestId('settings.api.key.revoke').click();
    await expect(planning.getByTestId('settings.api.key.question')).toHaveText(
      'Schlüssel «Unterrichtsplanung» von Lukas Meier widerrufen? Die Person erhält eine Mitteilung und eine E-Mail.',
    );
    await planning.getByTestId('settings.api.key.revoke.confirm').click();
    await expect(keys.getByTestId('settings.api.key.name')).toHaveText(['Claude Datenübernahme']);
    await expect(about).toHaveCount(2);
    await expect(about.first().getByTestId('notifications.entry.what')).toHaveText(
      'Dein API-Schlüssel «Unterrichtsplanung» wurde von Karin Tobler (Schulleitung) widerrufen.',
    );
    await shot('UJ-17.S86', 'Notifications', teacher);
    await server.quiesce();
    const revoked = (await mail.to(lukas.email)).filter((m) => m.subject === 'Dein API-Schlüssel wurde widerrufen');
    expect(revoked).toHaveLength(1);
    expect(revoked[0]!.text).toContain(
      'Dein API-Schlüssel «Unterrichtsplanung» wurde von Karin Tobler (Schulleitung) widerrufen.',
    );

    // The secretary has no such section.
    const office = await newPage();
    await useSession(office, 'andrea');
    await office.goto('/settings');
    await expect(office.getByTestId('settings.api')).toHaveCount(0);
  });
});

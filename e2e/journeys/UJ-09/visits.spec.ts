import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { openNotices } from '../../fixtures/decide';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { planned, twoSites } from '../../fixtures/staff-plan';

// UJ-09.S87, S95: the announced visits (slice 7B.8, core; REQ-CUST-GOV-056, boards Visits, SettingsDaily, Notifications). The day is Monday
// 2027-01-11; Petra Lang and Lukas Meier are planned at Lernwil, Andrea Brunner at Spielhausen.

const LEVEL = 'Orientierungsschule';
const REMINDER = `Morgen Besuch, ${LEVEL} Lernwil: Sara W., Vormittag und Mittag`;

/** Sara Wenger on Thursday, morning and midday, at Lernwil with the level. */
async function enterSara(page: Page, kind: string): Promise<void> {
  await page.getByTestId('visits.add').click();
  await page.getByTestId('visits.firstName').fill('Sara');
  await page.getByTestId('visits.lastName').fill('Wenger');
  await page.getByTestId('visits.day').fill('14.01.2027');
  await page.getByTestId('visits.site').selectOption('Lernwil');
  await page.getByTestId('visits.level').selectOption(LEVEL);
  await page.getByTestId('visits.part.2').click();
  await page.getByTestId('visits.eats').check();
  await page.getByTestId('visits.kind').selectOption(kind);
}

test.describe('UJ-09 the announced visits', () => {
  test('Lukas enters Sara Wenger for Thursday, and on Wednesday at three her team is reminded @UJ-09.S87 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, andrea] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await twoSites(karin, server);
    await planned(karin, server, [
      { name: 'Lukas Meier', site: 'Lernwil', level: LEVEL },
      { name: 'Karin Tobler', site: 'Lernwil', level: '' },
      { name: 'Andrea Brunner', site: 'Spielhausen', level: '' },
    ]);
    await useSession(page, 'lukas');
    await page.getByTestId('shell.nav.daily').click();
    await expect(page).toHaveURL('/visits');
    await expect(page.getByTestId('visits.none')).toHaveText('Kein Besuch angemeldet.');
    await enterSara(page, 'Schnuppern');
    await expect(page.getByTestId('visits.deleted')).toContainText('Nach dem Tag wird der Name gelöscht.');
    await expect(page.getByTestId('visits.told')).toContainText('um 15:00');
    await shot('UJ-09.S87', 'Visits');
    // A day without school is a warning, no refusal.
    await page.getByTestId('visits.day').fill('23.02.2027');
    await expect(page.getByTestId('visits.noSchool')).toContainText('An diesem Tag ist keine Schule.');
    await page.getByTestId('visits.day').fill('14.01.2027');
    await expect(page.getByTestId('visits.noSchool')).toHaveCount(0);
    await page.getByTestId('visits.save').click();
    await expect(page.getByTestId('visits.dayOf')).toContainText('Donnerstag, 14. Januar 2027');
    const item = page.getByTestId('visits.item');
    await expect(item).toContainText('Sara Wenger');
    await expect(item).toContainText('Vormittag und Mittag, Schnuppern, isst mit');
    await expect(item).toContainText(`Lernwil, ${LEVEL}`);
    await shot('UJ-09.S87', 'Visits');

    await server.clock.set('2027-01-13T15:00:00+01:00');
    await server.quiesce();
    for (const [who, person, on] of [
      ['lukas', seed.people.lukas, page],
      ['karin', seed.people.karin, karin],
      ['andrea', seed.people.andrea, andrea],
    ] as const) {
      storedFactor(server, who, person.email);
      await signIn(on, server, mail, person.email);
      await openNotices(on);
      const entry = on.getByTestId('notifications.entry').filter({ hasText: 'Morgen Besuch' });
      if (who === 'andrea') await expect(entry).toHaveCount(0);
      else await expect(entry).toContainText(REMINDER);
    }
    await shot('UJ-09.S87', 'Notifications');
    // The mail says that there is news under Besuche, and names nobody.
    const mails = await mail.to(seed.people.lukas.email);
    expect(mails.some((m) => m.text.includes('Besuche'))).toBe(true);
    for (const m of mails) expect(`${m.subject} ${m.text}`).not.toMatch(/Sara|Wenger/);
  });

  test('Karin renames a kind, adds one and sets the reminder to half past two @UJ-09.S95 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    await twoSites(page, server);
    await page.goto('/visits');
    await enterSara(page, 'Handwerk');
    await page.getByTestId('visits.save').click();
    await expect(page.getByTestId('visits.item')).toContainText('Handwerk');

    await page.goto('/settings');
    await page.getByTestId('settings.visits').click();
    await expect(page).toHaveURL('/settings/visits');
    const names = page.getByTestId('visits.kinds.name');
    await page.getByTestId('visits.kinds.add').click();
    await page.getByTestId('visits.remindAt').fill('25:00');
    await page.getByTestId('visits.settings.save').click();
    await expect(page.getByTestId('visits.kinds.row').last()).toContainText('Bitte einen Namen eingeben.');
    await expect(page.getByTestId('visits.settings')).toContainText('Bitte eine Zeit eingeben, zum Beispiel 15:00.');
    await shot('UJ-09.S95', 'SettingsDaily');
    await names.last().fill('Zahnprophylaxe');
    await names.nth(1).fill('Reparatur');
    await page.getByTestId('visits.remindAt').fill('14:30');
    await page.getByTestId('visits.settings.save').click();
    await expect(page.getByTestId('visits.settings.saved')).toContainText('Gespeichert.');

    await page.goto('/visits');
    await expect(page.getByTestId('visits.item')).toContainText('Reparatur');
    await page.getByTestId('visits.change').click();
    await expect(page.getByTestId('visits.kind').locator('option')).toContainText([
      'Schnuppern',
      'Reparatur',
      'Elternbesuch',
      'Zahnprophylaxe',
    ]);
    await expect(page.getByTestId('visits.told')).toContainText('um 14:30');
    await shot('UJ-09.S95', 'Visits');
  });
});

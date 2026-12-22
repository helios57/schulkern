import { expect, test } from '../../fixtures';
import {
  FIRST_REMINDER,
  INVALID_ARGUMENT,
  PERMISSION_DENIED,
  finnsWorld,
  onTheDay,
  saveReminders,
} from '../../fixtures/evaluation';
import { useSession } from '../../fixtures/login';
import { noticeList } from '../../fixtures/unlock';
import { newestAudit } from '../../fixtures/weekplans';

// UJ-17.S91, E91 (slice 2F.10, feature epochs, board SettingsSchool; REQ-CUST-ACAD-018): the reminders of open completions are a setting
// of the school, none to three of them with their days; three after 7, 14 and 7 days while nothing is set.

const DEFAULTS = ['7 Tage nach der Abschlusswoche', '14 Tage nach der ersten', '7 Tage vor der nächsten Epoche'];

test.describe('UJ-17 the reminders of open completions', () => {
  test('UP-09 sets two reminders, 5 days after the closing week and 10 after the first: Lukas is reminded on 23.12. and not again on 25.12. @UJ-17.S91 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    await finnsWorld(server, page);
    await page.goto('/settings');
    const card = page.getByTestId('settings.reminders');
    await expect(card.getByTestId('settings.reminders.count')).toHaveText('3');
    await expect(card.getByTestId('settings.reminders.row')).toHaveText(DEFAULTS);
    await card.getByTestId('settings.reminders.edit').click();
    await expect(card.getByTestId('settings.reminders.count.3')).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-17.S91', 'SettingsSchool');
    await card.getByTestId('settings.reminders.count.2').click();
    await expect(card.getByTestId('settings.reminders.days.3')).toHaveCount(0);
    await card.getByTestId('settings.reminders.days.1').fill('5');
    await card.getByTestId('settings.reminders.days.2').fill('10');
    await card.getByTestId('settings.reminders.save').click();
    await expect(card.getByTestId('settings.reminders.saved')).toContainText('Gespeichert');
    await expect(card.getByTestId('settings.reminders.count')).toHaveText('2');
    await expect(card.getByTestId('settings.reminders.row')).toHaveText([
      '5 Tage nach der Abschlusswoche',
      '10 Tage nach der ersten',
    ]);
    await shot('UJ-17.S91', 'SettingsSchool');
    expect(await newestAudit(page)).toContain('Erinnerungen an offene Abschlüsse');

    // One reminder on the day of the setting, and none more on the day of the default.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const reminders = async () => (await noticeList(lukas)).filter((t) => t.includes('offen: Holzwerkstatt II'));
    await onTheDay(server, '2026-12-22T23:00:00+01:00');
    expect(await reminders()).toEqual([]);
    for (const instant of ['2026-12-23T06:00:00+01:00', FIRST_REMINDER]) {
      await onTheDay(server, instant);
      expect(await reminders()).toEqual(['2 Abschlüsse offen: Holzwerkstatt II (Epoche 2)']);
    }
  });

  test('0 days are refused next to the field and nothing is saved; none stops the reminders; the secretary and Lukas cannot save @UJ-17.E91', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    await finnsWorld(server, page);
    await page.goto('/settings');
    const card = page.getByTestId('settings.reminders');
    await card.getByTestId('settings.reminders.edit').click();
    await card.getByTestId('settings.reminders.days.1').fill('0');
    await card.getByTestId('settings.reminders.save').click();
    await expect(card.getByText('Eine ganze Zahl ab 1 eingeben.')).toHaveCount(1);
    await shot('UJ-17.E91', 'SettingsSchool');
    const none = { count: 0, firstDays: 7, secondDays: 14, thirdDays: 7 };
    expect(await saveReminders(page, server, { ...none, count: 3, firstDays: 0 })).toBe(
      `${INVALID_ARGUMENT}:first_days`,
    );
    const [andrea, lukas] = [await newPage(), await newPage()];
    await useSession(andrea, 'andrea');
    await useSession(lukas, 'lukas');
    for (const other of [andrea, lukas])
      expect(await saveReminders(other, server, none)).toContain(`${PERMISSION_DENIED}:`);
    await card.getByTestId('settings.reminders.cancel').click();
    await expect(card.getByTestId('settings.reminders.row')).toHaveText(DEFAULTS);

    await card.getByTestId('settings.reminders.edit').click();
    await card.getByTestId('settings.reminders.count.0').click();
    await card.getByTestId('settings.reminders.save').click();
    await expect(card.getByTestId('settings.reminders.count')).toHaveText('keine Erinnerungen');
    await onTheDay(server, FIRST_REMINDER);
    const later = await newPage();
    await useSession(later, 'lukas');
    expect((await noticeList(later)).filter((t) => t.includes('offen:'))).toEqual([]);
  });
});

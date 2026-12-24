import { readFileSync } from 'node:fs';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { planned, twoSites } from '../../fixtures/staff-plan';

// UJ-09.S83: another day, and the week for the emergency folder (slice 7B.3; REQ-CUST-SAFE-013, -014, boards AttendanceList, AttendanceWeekPdf). The day
// is Monday 2027-01-11; nobody has a staff plan for Spielhausen.

test.describe('UJ-09 who is here on another day', () => {
  test('Karin looks at Spielhausen on Thursday at midday and in the holidays, and prints its week @UJ-09.S83 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    await twoSites(page, server);
    await planned(page, server, [{ name: 'Karin Tobler', site: 'Lernwil', level: '' }]);
    await page.goto('/attendance');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Lernwil, Montag, 11.01.2027, Vormittag');
    await expect(page.getByTestId('attendance.noPlan')).toHaveCount(0);

    await page.getByTestId('attendance.site').selectOption('Spielhausen');
    await expect(page.getByTestId('attendance.noPlan')).toContainText('Für Spielhausen ist kein Einsatzplan erfasst.');
    const levels = page.getByTestId('attendance.level').locator('option');
    await expect(levels.filter({ hasText: 'Primarschule' })).toHaveCount(1);
    await expect(levels.filter({ hasText: 'Orientierungsschule' })).toHaveCount(0); // nobody of it is at this site
    await page.getByTestId('attendance.level').selectOption('Primarschule');
    await page.getByTestId('attendance.day').fill('14.01.2027');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Spielhausen, Donnerstag, 14.01.2027, Vormittag');
    await page.getByTestId('attendance.part').selectOption('Mittag');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Spielhausen, Donnerstag, 14.01.2027, Mittag');
    await expect(page.getByTestId('attendance.person').filter({ hasText: 'Leo K.' })).toHaveCount(1);
    await expect(page.getByTestId('attendance.group')).toHaveCount(1);
    await expect(page.getByTestId('attendance.group.head')).toContainText('Primarschule: ');
    await shot('UJ-09.S83', 'AttendanceList');

    await page.getByTestId('attendance.day').fill('23.02.2027');
    await expect(page.getByTestId('attendance.noSchool')).toContainText('An diesem Tag ist keine Schule.');
    await expect(page.getByTestId('attendance.person')).toHaveCount(0);
    await shot('UJ-09.S83', 'AttendanceList');

    await page.getByTestId('attendance.toNow').click();
    await page.getByTestId('attendance.site').selectOption('Spielhausen');
    const [file] = await Promise.all([page.waitForEvent('download'), page.getByTestId('attendance.print').click()]);
    expect(file.suggestedFilename()).toBe('wer-ist-da-spielhausen-2027-01-11.pdf');
    expect(readFileSync(await file.path(), 'latin1').slice(0, 5)).toBe('%PDF-');

    // The way to the staff plan, and back again it is now at her own site.
    await page.getByTestId('attendance.noPlan.open').click();
    await expect(page).toHaveURL('/people/staff-plan');
    await page.goto('/attendance');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Lernwil, Montag, 11.01.2027, Vormittag');
    await expect(page.getByTestId('attendance.part')).toHaveValue('0');
  });
});

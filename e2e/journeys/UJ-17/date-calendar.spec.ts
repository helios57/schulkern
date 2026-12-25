import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';

// UJ-17.S181 (issue #521, core, board Dates; REQ-TECH-RPC-019): a click on a date field opens a calendar, and typing goes on as before. The clock of the
// server stands on 2027-01-11, that of the browser on another day.

test('Karin takes the days of a date from the calendar, with the mouse and with the keys @UJ-17.S181 @phone', async ({
  page,
  shot,
}, info) => {
  await useSession(page, 'karin');
  await page.goto('/dates');
  await page.getByTestId('dates.add').click();
  const first = page.getByTestId('date.form.from');
  const calendar = page.getByTestId('calendar');
  const phone = info.project.name.startsWith('phone');
  const open = async () => {
    // With a finger the sign at the right end opens it, so the keypad stays closed.
    const box = (await first.boundingBox())!;
    if (phone) await first.tap({ position: { x: box.width - 16, y: box.height / 2 } });
    else await first.click();
  };
  await open();
  await expect(calendar.getByTestId('calendar.month')).toHaveValue('1');
  await expect(calendar.getByTestId('calendar.year')).toHaveValue('2027');
  await expect(calendar.locator('[aria-current="date"]')).toHaveText('11');
  await shot('UJ-17.S181', 'DateForm');
  await calendar.getByTestId('calendar.next').click();
  await calendar.getByRole('button', { name: 'Mittwoch, 3. Februar 2027' }).click();
  await expect(first).toHaveValue('03.02.2027');
  await expect(calendar).toHaveCount(0);
  // The focus is back in the field, but not after a finger: it would open the keypad.
  if (phone) await expect(first).not.toBeFocused();
  else await expect(first).toBeFocused();

  // The keys: down into the calendar, a week on, and Enter; Escape goes back and changes nothing.
  await first.press('ArrowDown');
  await expect(calendar.getByRole('button', { name: 'Mittwoch, 3. Februar 2027' })).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(first).toHaveValue('10.02.2027');
  await first.press('ArrowDown');
  await page.keyboard.press('PageDown');
  await page.keyboard.press('Escape');
  await expect(calendar).toHaveCount(0);
  await expect(first).toHaveValue('10.02.2027');

  // Typing works as before, and closes it.
  await open();
  await first.fill('');
  await first.pressSequentially('15022027');
  await expect(first).toHaveValue('15.02.2027');
  await expect(calendar).toHaveCount(0);
});

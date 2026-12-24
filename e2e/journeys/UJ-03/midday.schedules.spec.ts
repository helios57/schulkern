import { expect, test } from '../../fixtures';
import { HALF, flip, journeyEvening, openSchedule, shownMiddays, shownWeek, weekOf } from '../../fixtures/half-days';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-03.S86: the week of a child has a midday (slice 7B.1, feature schedules, boards TimeWindows, Schedule, ScheduleDecision). Leo has the
// morning alone on Monday and Wednesday, the whole day on Tuesday and Thursday, and Friday free. The day is the one of UJ-02.

test.describe('UJ-03 the midday of the week', () => {
  test('Karin sets the midday, Mirjam asks for it on Monday, it goes with the half-day, and the approval is live @UJ-03.S86 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await journeyEvening(server);
    await signIn(page, server, mail, seed.people.mirjam.email);
    const karin = await newPage();
    await useSession(karin, 'karin');

    // The midday stands beside noon. A wrong one is refused next to the field and stays in the form.
    await karin.goto('/settings/time-windows');
    const card = karin.getByTestId('tw.noon');
    await expect(card.getByTestId('tw.midday.value')).toHaveText('Mittagszeit 12:00–13:30');
    await card.getByTestId('tw.noon.edit').click();
    await card.getByTestId('tw.midday.from').fill('13:00');
    await card.getByTestId('tw.midday.until').fill('12:00');
    await card.getByTestId('tw.noon.save').click();
    await expect(card).toContainText('Bitte zwei Zeiten eingeben, die zweite nach der ersten.');
    await card.getByTestId('tw.midday.from').fill('12:15');
    await card.getByTestId('tw.midday.until').fill('13:30');
    await expect(card).toContainText('Der Beginn des Nachmittags liegt nicht in der Mittagszeit.');
    await shot('UJ-03.S86', 'TimeWindows', karin);
    await card.getByTestId('tw.midday.from').fill('11:45');
    await card.getByTestId('tw.noon.save').click();
    await expect(card.getByTestId('tw.midday.value')).toHaveText('Mittagszeit 11:45–13:30');
    await expect(card.getByTestId('tw.noon.value')).toHaveText('12:00');

    // Leo's week: Tuesday and Thursday hold the midday by themselves.
    await openSchedule(page, 'Leo');
    expect(await shownWeek(page, 'schedule.current')).toBe(weekOf('Leo Keller'));
    expect(await shownMiddays(page, 'schedule.current')).toBe('01010');
    await page.getByTestId('schedule.ask').click();
    const form = page.getByTestId('schedule.form');
    const midday = form.getByTestId('halfdays.midday');
    await expect(form).toContainText('Mit Vormittag und Nachmittag ist der Mittag inbegriffen.');
    for (const [day, name, pressed, fixed] of [
      [0, 'Mo Mittag', 'false', false],
      [1, 'Di Mittag, inbegriffen', 'true', true],
      [2, 'Mi Mittag', 'false', false],
      [3, 'Do Mittag, inbegriffen', 'true', true],
      [4, 'Fr Mittag, nur mit einem Halbtag', 'false', true],
    ] as const) {
      await expect(midday.nth(day)).toHaveAccessibleName(name);
      await expect(midday.nth(day)).toHaveAttribute('aria-pressed', pressed);
      await expect(midday.and(page.locator('[aria-disabled="true"]')).and(midday.nth(day))).toHaveCount(fixed ? 1 : 0);
    }
    await midday.nth(0).click();
    await expect(midday.nth(0)).toHaveAttribute('aria-pressed', 'true');

    // Without the Monday morning there is no midday on Monday, and the form says so; with the morning it is there again.
    await flip(page, HALF.monMorning);
    await expect(form.getByTestId('schedule.form.midday.lost')).toHaveText(
      'Mit dem Halbtag fällt auch der Mittag weg: Mo.',
    );
    await expect(midday.nth(0)).toHaveAccessibleName('Mo Mittag, nur mit einem Halbtag');
    await expect(midday.nth(0)).toHaveAttribute('aria-pressed', 'false');
    await shot('UJ-03.S86', 'Schedule');
    await flip(page, HALF.monMorning);
    await expect(form.getByTestId('schedule.form.midday.lost')).toHaveCount(0);
    await expect(midday.nth(0)).toHaveAttribute('aria-pressed', 'true');

    // The request is the midday alone; it touches no rule.
    await page.getByTestId('schedule.form.from').fill('2026-11-02');
    await page.getByTestId('schedule.form.reason').fill('Leo bleibt am Montag neu über Mittag.');
    await expect(page.getByTestId('schedule.preview.line').first()).toContainText('dazu: Mo Mittag');
    await expect(page.getByTestId('schedule.form.warning')).toHaveCount(0);
    await page.getByTestId('schedule.form.send').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');
    await expect(page.getByTestId('schedule.request')).toContainText('dazu: Mo Mittag');
    expect(await shownMiddays(page, 'schedule.request')).toBe('11010');
    await shot('UJ-03.S86', 'Schedule');

    // Karin reads what is new and approves; Mirjam sees it without a reload.
    await karin.goto('/half-days/requests');
    await expect(karin.getByTestId('decide.name')).toContainText('Leo Keller');
    await expect(karin.getByTestId('decide.change')).toHaveText('6 → 6 Halbtage · dazu: Mo Mittag');
    await shot('UJ-03.S86', 'ScheduleDecision', karin);
    await karin.getByTestId('decide.approve').click();
    await expect(karin.getByTestId('decide.done')).toBeVisible();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Bewilligt');

    // From the first day on it is his week.
    await server.clock.set('2026-11-02T08:00:00+01:00');
    await server.quiesce();
    await signIn(page, server, mail, seed.people.mirjam.email); // four weeks later her session has ended
    await openSchedule(page, 'Leo');
    await expect(page.getByTestId('schedule.since')).toContainText('Gilt seit 02.11.2026.');
    expect(await shownWeek(page, 'schedule.current')).toBe(weekOf('Leo Keller'));
    expect(await shownMiddays(page, 'schedule.current')).toBe('11010');
  });
});

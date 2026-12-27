import { firstValueFrom } from 'rxjs';
import { GrpcStatus } from 'nggorpc';
import { ScheduleServiceDefinition } from '../../../frontend/src/gen/schulkern/schedules/v1/schedules';
import { expect, test } from '../../fixtures';
import { openNotices } from '../../fixtures/decide';
import { HALF, fillChange, flip, journeyEvening, openSchedule } from '../../fixtures/half-days';
import { signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-02.S30, S36, S37, E31, E36: the school's own rules for half-days (slice 5B.1, feature schedules, board SettingsSchool, Schedule,
// ScheduleDecision; REQ-CUST-ACAD-003, REQ-CUST-GOV-040): the minimum per week, the mandatory half-days of a level and the notice
// period. They warn and stop nobody. The day is the journey's, Monday 2026-10-05.

const service = ScheduleServiceDefinition;

test.describe('UJ-02 the rules for half-days', () => {
  test('the minimum goes from 5 to 4: 4 half-days carry no warning, 3 do, one audit row @UJ-02.S30 @phone', async ({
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
    await karin.goto('/settings');
    const card = karin.getByTestId('settings.halfDays');
    await expect(card.getByTestId('settings.halfDays.min.value')).toHaveText('5 Halbtage');
    await expect(card.getByTestId('settings.halfDays.epoch.value')).toHaveCount(0);

    // Mirjam has the form open with 4 half-days: the warning goes away live when Karin saves.
    await openSchedule(page, 'Leo');
    await fillChange(page, {
      flip: [HALF.tueAfternoon, HALF.thuAfternoon],
      from: '2026-10-19',
      reason: 'Nur Vormittage.',
    });
    await expect(page.getByTestId('schedule.form.warning')).toBeVisible();
    await card.getByTestId('settings.halfDays.edit').click();
    await card.getByTestId('settings.halfDays.min').fill('4');
    await expect(karin.getByTestId('settings.halfDays.epoch')).toHaveCount(0);
    await shot('UJ-02.S30', 'SettingsSchool', karin);
    await card.getByTestId('settings.halfDays.save').click();
    await expect(card.getByTestId('settings.halfDays.min.value')).toHaveText('4 Halbtage');
    await expect(card.getByTestId('settings.halfDays.saved')).toHaveText('Gespeichert um 19:40');
    await expect(page.getByTestId('schedule.form.warning')).toHaveCount(0);
    await expect(page.getByTestId('schedule.form.send')).toHaveText('Gesuch einreichen');

    await flip(page, 3);
    await expect(page.getByTestId('schedule.form.warning.text')).toHaveText(
      '3 Halbtage liegen unter dem Minimum von 4 Halbtagen.',
    );
    await expect(page.getByTestId('schedule.form.send')).toHaveText('Trotzdem einreichen');
    await shot('UJ-02.S30', 'Schedule');

    await karin.goto('/audit');
    const audit = karin.getByTestId('audit.row').filter({ hasText: 'Regeln für Halbtage' });
    await expect(audit).toHaveCount(1);
    await expect(audit).toContainText('mindestens 5 → mindestens 4');
    await openNotices(page);
    await expect(page.getByTestId('notifications.entry')).toHaveCount(0);
  });

  test('Donnerstagnachmittag is mandatory for the level: Mirjam is warned and sends all the same, Karin approves with a reason @UJ-02.S36', async ({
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
    await karin.goto('/settings');
    const card = karin.getByTestId('settings.halfDays');
    await card.getByTestId('settings.halfDays.edit').click();
    const level = card.getByTestId('settings.halfDays.level').filter({ hasText: 'Primarschule' });
    await level.locator(`[data-index="${HALF.thuAfternoon}"]`).click();
    await shot('UJ-02.S36', 'SettingsSchool', karin);
    await card.getByTestId('settings.halfDays.save').click();
    await expect(card.getByTestId('settings.halfDays.mandatory.value')).toContainText(['Do Nachmittag']);

    // Six half-days as before, but without the mandatory one.
    await openSchedule(page, 'Leo');
    await fillChange(page, {
      flip: [HALF.thuAfternoon, HALF.friMorning],
      from: '2026-10-19',
      reason: 'Leo hat am Donnerstag Musikschule.',
    });
    const warning = 'Ein Pflicht-Halbtag der Stufe Primarschule fehlt: Do Nachmittag.';
    await expect(page.getByTestId('schedule.form.warning.text')).toHaveText(warning);
    await shot('UJ-02.S36', 'Schedule');
    await page.getByTestId('schedule.form.send').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');

    await karin.goto('/half-days/requests');
    await expect(karin.getByTestId('decide.warning.text')).toHaveText(warning);
    await shot('UJ-02.S36', 'ScheduleDecision', karin);
    await karin.getByTestId('decide.override').fill('Musikschule, bis zum Sommer');
    await karin.getByTestId('decide.approve').click();
    await expect(karin.getByTestId('decide.decided.exception')).toHaveText('Ausnahme');
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Bewilligt');
  });

  test('28 days of notice: the day before the deadline day warns with the first day in time, that day does not @UJ-02.S37', async ({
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
    await karin.goto('/settings');
    const card = karin.getByTestId('settings.halfDays');
    await expect(card.getByTestId('settings.halfDays.notice.value')).toHaveText('keine');
    await card.getByTestId('settings.halfDays.edit').click();
    await card.getByTestId('settings.halfDays.notice').fill('28');
    await card.getByTestId('settings.halfDays.save').click();
    await expect(card.getByTestId('settings.halfDays.notice.value')).toHaveText('28 Tage');
    await shot('UJ-02.S37', 'SettingsSchool', karin);

    await openSchedule(page, 'Leo');
    await fillChange(page, { flip: [HALF.friMorning], from: '2026-11-01', reason: 'Ich arbeite neu am Freitag.' });
    await expect(page.getByTestId('schedule.form.warning.text')).toHaveText(
      'Eine Änderung braucht 28 Tage Vorlauf. Rechtzeitig ist sie ab 02.11.2026.',
    );
    await expect(page.getByTestId('schedule.form.send')).toHaveText('Trotzdem einreichen');
    await shot('UJ-02.S37', 'Schedule');
    await page.getByTestId('schedule.form.from').fill('2026-11-02');
    await expect(page.getByTestId('schedule.form.warning')).toHaveCount(0);
    await page.getByTestId('schedule.form.send').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');

    // Karin opens it three weeks later: the notice counts from the day of the request.
    await server.clock.set('2026-10-26T09:00:00+01:00');
    await karin.goto('/half-days/requests');
    await expect(karin.getByTestId('decide.approve')).toHaveText('Bewilligen');
    await expect(karin.getByTestId('decide.warning')).toHaveCount(0);
  });

  test('11 and 0 half-days are refused next to the field; secretary and teacher are denied @UJ-02.E31', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await journeyEvening(server);
    await useSession(page, 'karin');
    await page.goto('/settings');
    const card = page.getByTestId('settings.halfDays');
    await card.getByTestId('settings.halfDays.edit').click();
    for (const wrong of ['11', '0']) {
      await card.getByTestId('settings.halfDays.min').fill(wrong);
      await card.getByTestId('settings.halfDays.save').click();
      await expect(card.getByTestId('settings.halfDays.form')).toContainText('1 bis 10 Halbtage.');
    }
    await shot('UJ-02.E31', 'SettingsSchool');
    for (const who of ['andrea', 'lukas'] as const) {
      const other = await newPage();
      await useSession(other, who);
      const rpc = await rawRpc(other.request, server.url);
      try {
        const denied = await firstValueFrom(
          rpc.transport.request(service, service.methods.saveScheduleSettings, {
            idempotencyKey: crypto.randomUUID(),
            expectedVersion: 1n,
            minHalfDays: 4,
            noticeDays: 0,
            epochStartOnly: false,
            levels: [],
          }),
        ).then(
          () => 'saved',
          (e: { code: number }) => e.code,
        );
        expect(denied, who).toBe(GrpcStatus.PERMISSION_DENIED);
      } finally {
        rpc.close();
      }
    }
    await card.getByTestId('settings.halfDays.cancel').click();
    await expect(card.getByTestId('settings.halfDays.min.value')).toHaveText('5 Halbtage');
    await page.goto('/audit');
    await expect(page.getByTestId('audit.row').filter({ hasText: 'Regeln für Halbtage' })).toHaveCount(0);
  });

  test('400 days of notice are refused; of two windows the second save is stale and stores nothing @UJ-02.E36', async ({
    page,
    server,
    newTab,
    shot,
  }) => {
    await journeyEvening(server);
    await useSession(page, 'karin');
    await page.goto('/settings');
    const card = page.getByTestId('settings.halfDays');
    await card.getByTestId('settings.halfDays.edit').click();
    await card.getByTestId('settings.halfDays.notice').fill('400');
    await card.getByTestId('settings.halfDays.save').click();
    await expect(card.getByTestId('settings.halfDays.form')).toContainText('0 bis 365 Tage.');
    await shot('UJ-02.E36', 'SettingsSchool');

    const second = await newTab();
    await second.goto('/settings');
    const other = second.getByTestId('settings.halfDays');
    await other.getByTestId('settings.halfDays.edit').click();
    await other.getByTestId('settings.halfDays.notice').fill('14');
    await other.getByTestId('settings.halfDays.save').click();
    await expect(other.getByTestId('settings.halfDays.notice.value')).toHaveText('14 Tage');
    await card.getByTestId('settings.halfDays.notice').fill('28');
    await card.getByTestId('settings.halfDays.save').click();
    await expect(card.getByTestId('settings.halfDays.failed')).toBeVisible();
    await card.getByTestId('settings.halfDays.cancel').click();
    await expect(card.getByTestId('settings.halfDays.notice.value')).toHaveText('14 Tage');
  });
});

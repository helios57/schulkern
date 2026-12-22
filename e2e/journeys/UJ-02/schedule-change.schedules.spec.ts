import { firstValueFrom } from 'rxjs';
import { GrpcStatus } from 'nggorpc';
import { ScheduleServiceDefinition } from '../../../frontend/src/gen/schulkern/schedules/v1/schedules';
import { expect, test } from '../../fixtures';
import { notices } from '../../fixtures/decide';
import {
  HALF,
  LAST_DAY,
  fillChange,
  journeyEvening,
  openRequests,
  openSchedule,
  shownWeek,
  weekOf,
} from '../../fixtures/half-days';
import { signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-02.S1, E1, E30: a guardian asks for other half-days and the school admin approves (slice 5B.1, feature schedules, boards Home,
// Schedule, Dashboard, ScheduleDecision, Notifications, AuditTrail). Mirjam Keller signs in for real; Karin Tobler, Andrea Brunner
// and Lukas Meier use the sessions of the setup project. The day is the journey's, 2026-10-05.

const service = ScheduleServiceDefinition;

test.describe('UJ-02 a change of the half-days', () => {
  test('Leo from 6 to 7 half-days: the preview, the request live for Karin, the approval splits the timetable, live for Mirjam, Nora unchanged, the notices @UJ-02.S1 @phone', async ({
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
    await karin.goto('/overview');
    await expect(karin.getByTestId('people.dashboard.attention')).toBeVisible();
    await expect(karin.getByTestId('people.dashboard.halfDays')).toHaveCount(0);

    await page.goto('/');
    await expect(page.getByTestId('shell.child.halfDays')).toHaveCount(2);
    await shot('UJ-02.S1', 'Home');
    await openSchedule(page, 'Leo');
    await expect(page.getByTestId('schedule.count')).toHaveText('6 Halbtage');
    await expect(page.getByTestId('schedule.since')).toContainText('Gilt seit 17.08.2026.');
    expect(await shownWeek(page, 'schedule.current')).toBe(weekOf('Leo Keller'));

    // The form: Friday morning is added, and the preview says so before anything is sent. No other feature is on.
    await fillChange(page, { flip: [HALF.friMorning], from: '2026-10-19', reason: 'Ich arbeite neu am Freitag.' });
    await expect(page.getByTestId('schedule.form.count')).toHaveText('7 von 10 Halbtagen');
    const lines = page.getByTestId('schedule.preview.line');
    await expect(lines).toHaveCount(1);
    await expect(lines).toContainText('Halbtage 6 → 7');
    await expect(lines).toContainText('dazu: Fr Vormittag');
    await expect(page.getByTestId('schedule.form')).toContainText(
      `Gilt bis zum Ende der Einschreibung am ${LAST_DAY}.`,
    );
    await expect(page.getByTestId('schedule.form')).toContainText(
      'Die Schulleitung und alle Sorgeberechtigten lesen den Grund. Bitte keine Gesundheitsangaben.',
    );
    await expect(page.getByTestId('schedule.form.warning')).toHaveCount(0);
    await expect(page.getByTestId('schedule.form.send')).toHaveText('Gesuch einreichen');
    await shot('UJ-02.S1', 'Schedule');
    await page.getByTestId('schedule.form.send').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');
    await expect(page.getByTestId('schedule.count')).toHaveText('6 Halbtage');
    await expect(page.getByTestId('schedule.ask')).toHaveCount(0);

    // Karin sees it live on her Übersicht and gets a notice; the row opens the request.
    const todo = karin.getByTestId('people.dashboard.halfDays');
    await expect(todo.getByTestId('people.dashboard.halfDays.title')).toHaveText('1 Gesuch für andere Halbtage');
    await expect(todo.getByTestId('people.dashboard.halfDays.hint')).toHaveText('Leo Keller · ab 19.10.2026');
    await expect(karin.getByTestId('shell.bell.count')).toBeVisible();
    await shot('UJ-02.S1', 'Dashboard', karin);
    await todo.click();
    await expect(karin.getByTestId('decide.name')).toHaveText('Leo Keller, 3./4. Klasse');
    await expect(karin.getByTestId('decide.change')).toHaveText('6 → 7 Halbtage · dazu: Fr Vormittag');
    await expect(karin.getByTestId('decide.reason')).toHaveText('«Ich arbeite neu am Freitag.»');
    await expect(karin.getByTestId('decide.told')).toHaveText('Werden informiert: Mirjam Keller, Lukas Meier.');
    await shot('UJ-02.S1', 'ScheduleDecision', karin);
    await karin.getByTestId('decide.approve').click();
    await expect(karin.getByTestId('decide.done')).toHaveText(
      'Bewilligt. Der neue Stundenplan von Leo gilt ab 19.10.2026, der bisherige endet am 18.10.2026. Informiert: Mirjam Keller, Lukas Meier.',
    );
    await expect(karin.getByTestId('decide.empty')).toBeVisible();
    const row = karin.getByTestId('decide.decided.row');
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('decide.decided.state')).toHaveText('Bewilligt');
    await expect(row.getByTestId('decide.decided.exception')).toHaveCount(0);

    // Mirjam sees the approval and the new week live; the old one ends the day before, without a gap.
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Bewilligt');
    await expect(page.getByTestId('schedule.since')).toContainText(
      'Gilt bis 18.10.2026, danach der bewilligte Stundenplan.',
    );
    expect(await shownWeek(page, 'schedule.request')).toBe('1111101010');
    await expect(page.getByTestId('schedule.ask')).toHaveText('Neues Gesuch stellen');
    await page.getByTestId('schedule.child').filter({ hasText: 'Nora' }).click();
    await expect(page.getByTestId('schedule.count')).toHaveText('8 Halbtage');
    await expect(page.getByTestId('schedule.noRequest')).toBeVisible();

    // The notices: the guardian and the class teacher, with the half-days before and after and who decided.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    for (const [who, name] of [
      [page, 'Leo'],
      [lukas, 'Leo Keller'],
    ] as const) {
      await who.goto('/notifications');
      await expect(who.getByTestId('notifications.entry.what').first()).toHaveText(
        `${name}, ab 19.10.2026: 6 → 7 Halbtage, dazu Fr Vormittag. Gesuch bewilligt`,
      );
      await expect(who.getByTestId('notifications.entry').first()).toContainText('Karin Tobler');
    }
    await shot('UJ-02.S1', 'Notifications');
    await karin.goto('/notifications');
    await expect(karin.getByTestId('notifications.entry.what').first()).toHaveText(
      'Neu: Leo Keller, 6 → 7 Halbtage ab 19.10.2026',
    );
    // The neutral email names neither the child nor a half-day.
    await server.quiesce();
    const [newest] = await notices(mail, seed.people.mirjam.email);
    expect(newest!.text).toContain('Stundenplan');
    expect(newest!.text).not.toContain('Leo');
    expect(newest!.text).not.toContain('Freitag');

    // From its first day on the new week is the current one. Her session of two weeks ago is over: she signs in again.
    await server.clock.set('2026-10-19T07:00:00+02:00');
    await signIn(page, server, mail, seed.people.mirjam.email);
    await page.goto('/half-days');
    await page.getByTestId('schedule.child').filter({ hasText: 'Leo' }).click();
    await expect(page.getByTestId('schedule.count')).toHaveText('7 Halbtage');
    await expect(page.getByTestId('schedule.since')).toContainText('Gilt seit 19.10.2026.');
  });

  test('Leo with 4 half-days: the warning stops nobody, Karin approves with a reason (Ausnahme, audit row), the secretary is denied @UJ-02.E1', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await journeyEvening(server);
    await signIn(page, server, mail, seed.people.mirjam.email);
    await openSchedule(page, 'Leo');
    await fillChange(page, {
      flip: [HALF.tueAfternoon, HALF.thuAfternoon],
      from: '2026-10-19',
      reason: 'Leo kommt bis Ostern nur am Vormittag, wie besprochen.',
    });
    const warning = '4 Halbtage liegen unter dem Minimum von 5 Halbtagen.';
    await expect(page.getByTestId('schedule.form.warning.text')).toHaveText(warning);
    await expect(page.getByTestId('schedule.form')).toContainText('Bitte keine Gesundheitsangaben.');
    await expect(page.getByTestId('schedule.form.send')).toHaveText('Trotzdem einreichen');
    await shot('UJ-02.E1', 'Schedule');
    await page.getByTestId('schedule.form.send').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');

    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/half-days/requests');
    await expect(karin.getByTestId('decide.row.warning')).toBeVisible();
    await expect(karin.getByTestId('decide.warning.text')).toHaveText(warning);
    await expect(karin.getByTestId('decide.approve')).toHaveText('Trotzdem bewilligen');
    await karin.getByTestId('decide.approve').click();
    await expect(karin.getByTestId('decide.override.missing')).toHaveText(
      'Bitte eine Begründung angeben. Das Gesuch bleibt offen.',
    );
    await expect(karin.getByTestId('decide.warning')).toContainText('keine Gesundheitsangaben');
    await shot('UJ-02.E1', 'ScheduleDecision', karin);

    // The secretary tries the same override through the raw client: denied, and the request stays open.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    const admin = await rawRpc(karin.request, server.url);
    const secretary = await rawRpc(andrea.request, server.url);
    try {
      const [open] = await openRequests(admin);
      const denied = await firstValueFrom(
        secretary.transport.request(service, service.methods.approveScheduleChange, {
          idempotencyKey: crypto.randomUUID(),
          requestId: open!.id,
          scheduleVersion: open!.preview!.scheduleVersion,
          overrideReason: 'reduziertes Pensum bis Ostern',
        }),
      ).then(
        () => 'approved',
        (e: { code: number }) => e.code,
      );
      expect(denied).toBe(GrpcStatus.PERMISSION_DENIED);
      expect(await openRequests(admin)).toHaveLength(1);
    } finally {
      admin.close();
      secretary.close();
    }

    await karin.getByTestId('decide.override').fill('reduziertes Pensum bis Ostern');
    await karin.getByTestId('decide.approve').click();
    const row = karin.getByTestId('decide.decided.row');
    await expect(row.getByTestId('decide.decided.exception')).toHaveText('Ausnahme');
    await expect(row.getByTestId('decide.decided.reason')).toHaveText('reduziertes Pensum bis Ostern');
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Bewilligt');
    await expect(page.getByTestId('schedule.request')).not.toContainText('reduziertes Pensum');

    await karin.goto('/audit');
    const audit = karin.getByTestId('audit.row').filter({ hasText: 'Halbtage 6 → 4 ab 19.10.2026' });
    await expect(audit).toHaveCount(1);
    await expect(audit).toContainText('Leo Keller');
    await expect(audit).toContainText('reduziertes Pensum bis Ostern');
    await shot('UJ-02.E1', 'AuditTrail', karin);
  });

  test('a day after the end of the enrollment: said next to the date with the way to the office, nothing is sent @UJ-02.E30', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await journeyEvening(server);
    await signIn(page, server, mail, seed.people.mirjam.email);
    await openSchedule(page, 'Leo');
    await fillChange(page, { flip: [HALF.friMorning], from: '2027-08-16', reason: 'Für das neue Schuljahr.' });
    const form = page.getByTestId('schedule.form');
    const error = `Die Einschreibung von Leo endet am ${LAST_DAY}. Danach ist kein Stundenplan möglich.`;
    await expect(form).toContainText(error);
    await expect(form).toContainText('verlängert zuerst das Schulbüro die Einschreibung');
    await expect(page.getByTestId('schedule.preview')).toHaveCount(0);
    await shot('UJ-02.E30', 'Schedule');
    await page.getByTestId('schedule.form.send').click();
    await expect(form).toContainText(error);
    await page.getByTestId('schedule.form.cancel').click();
    await expect(page.getByTestId('schedule.noRequest')).toBeVisible();
    // The last day of the enrollment works.
    await page.getByTestId('schedule.ask').click();
    await page.getByTestId('schedule.form.from').fill(seed.calendar.lastDay);
    await expect(page.getByTestId('schedule.preview')).toBeVisible();
    await expect(form).not.toContainText('Danach ist kein Stundenplan möglich.');
  });
});

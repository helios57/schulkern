import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { Role } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { ScheduleServiceDefinition } from '../../../frontend/src/gen/schulkern/schedules/v1/schedules';
import { expect, test } from '../../fixtures';
import {
  HALF,
  childId,
  fillChange,
  journeyEvening,
  openRequests,
  openSchedule,
  shownWeek,
  weekOf,
} from '../../fixtures/half-days';

import { renewFactor, signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { slowAnswers } from '../../fixtures/slow-answers';
import { guardianAccepts } from '../../fixtures/week';

// UJ-02.S4, S14, E14, E32, E38, E39: a request rejected with a reason, withdrawn, decided meanwhile, a second decision on a changed
// timetable, two school admins at once and an approval after the first day (slice 5B.2, feature schedules, boards Requests, ScheduleDecision, Schedule, Notifications). The day is the journey's,
// Monday 2026-10-05.

const service = ScheduleServiceDefinition;

test.describe('UJ-02 the decision on a request', () => {
  test('Karin rejects with a reason: Mirjam sees it live and in the notice, the timetable stays @UJ-02.S4', async ({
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
      flip: [HALF.thuAfternoon],
      from: '2026-10-19',
      reason: 'Leo hat am Donnerstag Fussballtraining.',
    });
    await page.getByTestId('schedule.form.send').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');

    // From the page *Anfragen* to *Halbtage*.
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/requests');
    await expect(karin.getByTestId('requests.area.halfDays')).toHaveText('Halbtage');
    await shot('UJ-02.S4', 'Requests', karin);
    await karin.getByTestId('requests.area.halfDays').click();
    await expect(karin.getByTestId('decide.change')).toHaveText('6 → 5 Halbtage · weg: Do Mittag, Do Nachmittag');
    await karin.getByTestId('decide.reject').click();
    await karin.getByTestId('decide.reject.send').click();
    await expect(karin.getByTestId('decide.reject.missing')).toHaveText('Bitte einen Grund angeben.');
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');
    const reason = 'Pflicht-Halbtag für die 3. Klasse';
    await karin.getByTestId('decide.reject.reason').fill(reason);
    await shot('UJ-02.S4', 'ScheduleDecision', karin);
    await karin.getByTestId('decide.reject.send').click();
    await expect(karin.getByTestId('decide.done')).toHaveText(
      'Abgelehnt. Der Stundenplan von Leo bleibt. Informiert: Mirjam Keller, Lukas Meier.',
    );
    const row = karin.getByTestId('decide.decided.row');
    await expect(row.getByTestId('decide.decided.state')).toHaveText('Abgelehnt');
    await expect(row.getByTestId('decide.decided.reason')).toHaveText(reason);

    await expect(page.getByTestId('schedule.request.state')).toHaveText('Abgelehnt');
    await expect(page.getByTestId('schedule.request.rejected')).toContainText(`«${reason}»`);
    await expect(page.getByTestId('schedule.request.rejected')).toContainText('Karin Tobler');
    await expect(page.getByTestId('schedule.request.stays')).toHaveText('Der Stundenplan bleibt, wie er ist.');
    expect(await shownWeek(page, 'schedule.current')).toBe(weekOf('Leo Keller'));
    await shot('UJ-02.S4', 'Schedule');
    await page.goto('/notifications');
    const entry = page.getByTestId('notifications.entry').first();
    await expect(entry).toContainText(
      'Leo, ab 19.10.2026: Gesuch abgelehnt (weg Do Mittag, Do Nachmittag). Der Stundenplan bleibt',
    );
    await expect(entry).toContainText(reason);
    await shot('UJ-02.S4', 'Notifications');
  });

  test('Mirjam withdraws before the decision: live for both, the request leaves the list, the timetable stays @UJ-02.S14', async ({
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
      flip: [HALF.wedAfternoon],
      from: '2026-10-19',
      reason: 'Ich arbeite am Mittwoch länger.',
    });
    await page.getByTestId('schedule.form.send').click();
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/half-days/requests');
    await expect(karin.getByTestId('decide.name')).toContainText('Leo Keller');

    await page.getByTestId('schedule.withdraw').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Zurückgezogen');
    await expect(page.getByTestId('schedule.request.stays')).toBeVisible();
    await expect(page.getByTestId('schedule.ask')).toHaveText('Neues Gesuch stellen');
    expect(await shownWeek(page, 'schedule.current')).toBe(weekOf('Leo Keller'));
    await shot('UJ-02.S14', 'Schedule');

    await expect(karin.getByTestId('decide.settled')).toHaveText(
      'Mirjam Keller hat das Gesuch für Leo Keller soeben zurückgezogen. Es ist nichts zu entscheiden.',
    );
    await expect(karin.getByTestId('decide.name')).toContainText('Leo Keller');
    await expect(karin.getByTestId('decide.approve')).toHaveCount(0);
    await expect(karin.getByTestId('decide.empty')).toBeVisible();
    await expect(karin.getByTestId('decide.decided.state')).toHaveText('Zurückgezogen');
    await shot('UJ-02.S14', 'ScheduleDecision', karin);
  });

  test('Mirjam withdraws a request Karin has just approved: not possible, it says who and when, and a new request is offered @UJ-02.E14', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await journeyEvening(server);
    const answers = await slowAnswers(page);
    await signIn(page, server, mail, seed.people.mirjam.email);
    await openSchedule(page, 'Leo');
    await fillChange(page, { flip: [HALF.friMorning], from: '2026-10-19', reason: 'Ich arbeite neu am Freitag.' });
    await page.getByTestId('schedule.form.send').click();
    await expect(page.getByTestId('schedule.withdraw')).toBeVisible();

    // The approval happens while Mirjam's connection is slow: her page still shows the open request when she clicks.
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/half-days/requests');
    answers.hold();
    await karin.getByTestId('decide.approve').click();
    await expect(karin.getByTestId('decide.done')).toBeVisible();
    await page.getByTestId('schedule.withdraw').click();
    answers.release();
    await expect(page.getByTestId('schedule.late')).toContainText('Karin Tobler hat das Gesuch um 19:40 bewilligt.');
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Bewilligt');
    await expect(page.getByTestId('schedule.withdraw')).toHaveCount(0);
    await expect(page.getByTestId('schedule.ask')).toHaveText('Neues Gesuch stellen');
    await expect(page.getByTestId('schedule.since')).toContainText('danach der bewilligte Stundenplan');
    await shot('UJ-02.E14', 'Schedule');
  });

  test('a second decision on a changed timetable is not stored: who approved what, the preview anew, and both changes hold @UJ-02.E32', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await journeyEvening(server);
    // Sandra asks to drop Thursday afternoon; Reto, in the other household, to add Wednesday afternoon.
    const sandra = await newPage();
    const parents = seed.roster.guardians;
    await signIn(sandra, server, mail, parents.find((g) => g.name === 'Sandra Wyss')!.email);
    await openSchedule(sandra, 'Mael');
    await fillChange(sandra, {
      flip: [HALF.thuAfternoon],
      from: '2026-10-19',
      reason: 'Mael hat am Donnerstag Musikschule.',
    });
    await sandra.getByTestId('schedule.form.send').click();
    await expect(sandra.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');

    // Karin has Sandra's request open on a second device whose connection is slow.
    const second = await newPage();
    const answers = await slowAnswers(second);
    await useSession(second, 'karin');
    await second.goto('/half-days/requests');
    await expect(second.getByTestId('decide.change')).toHaveText('7 → 6 Halbtage · weg: Do Mittag, Do Nachmittag');
    answers.hold();

    await useSession(page, 'karin');
    const reto = await newPage();
    await guardianAccepts(
      page,
      reto,
      server,
      mail,
      parents.find((g) => g.name === 'Reto Wyss')!,
    );
    await openSchedule(reto, 'Mael');
    await fillChange(reto, {
      flip: [HALF.wedAfternoon],
      from: '2026-10-19',
      reason: 'Mael bleibt am Mittwoch neu bis am Abend.',
    });
    await reto.getByTestId('schedule.form.send').click();
    await expect(reto.getByTestId('schedule.request')).toHaveCount(2);

    await page.goto('/half-days/requests');
    await page.getByTestId('decide.row').filter({ hasText: 'Reto Wyss' }).click();
    await page.getByTestId('decide.approve').click();
    await expect(page.getByTestId('decide.done')).toBeVisible();
    await second.getByTestId('decide.approve').click();
    answers.release();
    await expect(second.getByTestId('decide.stale')).toHaveText(
      'Die Halbtage von Mael haben sich inzwischen geändert. Karin Tobler hat um 19:40 das Gesuch von Reto Wyss bewilligt. ' +
        'Dein Entscheid wurde nicht gespeichert. Die Vorschau ist neu berechnet: bitte prüfen und nochmals entscheiden.',
    );
    await expect(second.getByTestId('decide.change')).toHaveText('8 → 7 Halbtage · weg: Do Mittag, Do Nachmittag');
    await shot('UJ-02.E32', 'ScheduleDecision', second);
    const admin = await rawRpc(page.request, server.url);
    try {
      expect((await openRequests(admin)).map((r) => r.requestedByName)).toEqual(['Sandra Wyss']);
      await second.getByTestId('decide.approve').click();
      await expect(second.getByTestId('decide.empty')).toBeVisible();
      // Both changes hold: Wednesday afternoon added, Thursday afternoon gone.
      const mael = await firstValueFrom(
        admin.transport.request(service, service.methods.getSchedule, { studentId: await childId(admin, 'Mael Wyss') }),
      );
      expect(mael.upcoming.map((p) => p.halfDays)).toEqual(['1111101100']);
    } finally {
      admin.close();
    }
    await expect(reto.getByTestId('schedule.since')).toContainText('danach der bewilligte Stundenplan');
  });

  test('two school admins: the request Petra rejects stays on Karin’s page without its form, and what she typed is not sent for Mael @UJ-02.E38', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await journeyEvening(server);
    const parents = seed.roster.guardians;
    const petraEmail = 'petra.lang@example.ch';
    await useSession(page, 'karin');
    await renewFactor(page, server, 'karin', seed.people.karin.email);
    const admin = await rawRpc(page.request, server.url);
    const people = MasterDataServiceDefinition;
    try {
      const { rows } = await firstValueFrom(
        admin.transport.request(
          people,
          people.methods.listPeople,
          people.methods.listPeople.requestType.fromPartial({
            kind: PersonKind.PERSON_KIND_STAFF,
            query: 'Petra Lang',
            limit: 5,
          }),
        ),
      );
      await firstValueFrom(
        admin.transport.request(people, people.methods.setRoles, {
          idempotencyKey: crypto.randomUUID(),
          id: rows[0]!.id,
          roles: [Role.ROLE_SCHOOL_ADMIN],
          terms: [],
          seen: 'TEACHER',
        }),
      );
    } finally {
      admin.close();
    }
    await server.quiesce();

    // Mirjam asks for Leo, Sandra for Mael.
    const [mirjam, sandra] = await Promise.all([newPage(), newPage()]);
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await openSchedule(mirjam, 'Leo');
    await fillChange(mirjam, { flip: [HALF.thuAfternoon], from: '2026-10-19', reason: 'Leo hat Fussballtraining.' });
    await mirjam.getByTestId('schedule.form.send').click();
    await expect(mirjam.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');
    await signIn(sandra, server, mail, parents.find((g) => g.name === 'Sandra Wyss')!.email);
    await openSchedule(sandra, 'Mael');
    await fillChange(sandra, { flip: [HALF.thuAfternoon], from: '2026-10-19', reason: 'Mael hat Musikschule.' });
    await sandra.getByTestId('schedule.form.send').click();
    await expect(sandra.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');

    await page.goto('/half-days/requests');
    await page.getByTestId('decide.row').filter({ hasText: 'Leo Keller' }).click();
    await page.getByTestId('decide.reject').click();
    await page.getByTestId('decide.reject.reason').fill('Leo braucht den Donnerstag für den Förderunterricht.');

    // The emails about the requests are out before Petra asks for her sign-in link.
    await server.quiesce();
    const petra = await newPage();
    await signIn(petra, server, mail, petraEmail);
    await petra.goto('/half-days/requests');
    await petra.getByTestId('decide.row').filter({ hasText: 'Leo Keller' }).click();
    await petra.getByTestId('decide.reject').click();
    await petra.getByTestId('decide.reject.reason').fill('Bitte zuerst mit Lukas Meier besprechen.');
    await petra.getByTestId('decide.reject.send').click();
    await expect(petra.getByTestId('decide.done')).toContainText('Abgelehnt.');

    await expect(page.getByTestId('decide.settled')).toHaveText(
      'Petra Lang hat das Gesuch für Leo Keller um 19:40 abgelehnt. Es ist nichts mehr zu entscheiden.',
    );
    await expect(page.getByTestId('decide.name')).toContainText('Leo Keller');
    await expect(page.getByTestId('decide.reject.reason')).toHaveCount(0);
    await expect(page.getByTestId('decide.reject.send')).toHaveCount(0);
    await expect(page.getByTestId('decide.approve')).toHaveCount(0);
    await shot('UJ-02.E38', 'ScheduleDecision');
    await page.getByTestId('decide.row').filter({ hasText: 'Mael Wyss' }).click();
    await page.getByTestId('decide.reject').click();
    await expect(page.getByTestId('decide.reject.reason')).toHaveValue('');
    await page.getByTestId('decide.reject.send').click();
    await expect(page.getByTestId('decide.reject.missing')).toBeVisible();
    await expect(sandra.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');
  });

  test('an approval after the first day says that it changes weeks that have passed, and holds from the day asked for @UJ-02.E39', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await journeyEvening(server);
    await signIn(page, server, mail, seed.people.mirjam.email);
    await openSchedule(page, 'Leo');
    await fillChange(page, { flip: [HALF.friMorning], from: '2026-10-19', reason: 'Ich arbeite neu am Freitag.' });
    await page.getByTestId('schedule.form.send').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');
    await server.clock.set('2026-10-26T09:00:00+01:00');
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/half-days/requests');
    await expect(karin.getByTestId('decide.past')).toHaveText(
      'Der 19.10.2026 ist vorbei. Eine Bewilligung ändert auch die Wochen, die seither vergangen sind.',
    );
    await shot('UJ-02.E39', 'ScheduleDecision', karin);
    await karin.getByTestId('decide.approve').click();
    await expect(karin.getByTestId('decide.done')).toContainText('gilt ab 19.10.2026');
    const admin = await rawRpc(karin.request, server.url);
    try {
      const leo = await firstValueFrom(
        admin.transport.request(service, service.methods.getSchedule, {
          studentId: await childId(admin, 'Leo Keller'),
        }),
      );
      expect(leo.current).toMatchObject({ from: { year: 2026, month: 10, day: 19 }, halfDays: '1111101010' });
    } finally {
      admin.close();
    }
  });
});

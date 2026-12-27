import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { OverrideStatus } from '../../../frontend/src/gen/schulkern/core/v1/override';
import { EnrolmentStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { offerAll } from '../../fixtures/behalf';
import { noticeTexts, openNotices } from '../../fixtures/decide';
import { askedForRobotik, loginStudents, windowCloses } from '../../fixtures/enrol-admin';
import type { Server } from '../../fixtures/harness';
import type { Mail } from '../../fixtures/mail';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, searchWorld } from '../../fixtures/planner';
import { askForPlace, askToRemove, decideRaw, enrolmentIn, requestsOf } from '../../fixtures/requests';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moduleId, moveWindow, offer } from '../../fixtures/warnings';
import { enrolAllFor, enrolFor, guardianAccepts, studentIds } from '../../fixtures/week';

// UJ-17.S41 (slice 2D.5): a place freed by an approved removal goes to the first on the waitlist.
// UJ-17.S45, S46, E21: the school admin decides the requests to the owners of soft rules (slice 2D.4, feature epochs, boards
// Dashboard, Requests, TeacherModule, MyWeek and CoachPlans; ADR-23). Robotik-Labor (Simon Hunziker, max. 8) is full after the
// draw; Lukas Meier (UP-04) asks to enrol his coachee Lara Wenger anyway, which Simon Hunziker owns. Reto Wyss asked to remove
// Mael's Werken after the window, which Mael's coach Lukas Meier owns. The day is the window's close, Fri 2026-10-09 18:00.

const reto = seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!;
const simon = seed.roster.staff.find((s) => s.name === 'Simon Hunziker')!;
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;

interface World {
  office: Page;
  lukas: Page;
  retoPage: Page;
  robotik: string;
  lara: string;
  mael: string;
  werken: string;
  /** The IDs of Reto's request (older) and Lukas's (newer), as far as the world made them. */
  removal: string;
  place: string;
}

/**
 * Robotik-Labor is full (8 / 8); Reto's removal request for Mael's Werken is the older, Lukas's request for a place for Lara
 * (`place`) the newer one. Everyone asked is signed in on the returned pages.
 */
async function world(
  server: Server,
  mail: Mail,
  newPage: () => Promise<Page>,
  options: { place: boolean; reto: boolean },
): Promise<World> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  let robotik: string;
  let werken: string;
  let ids: Map<string, string>;
  try {
    robotik = (await searchWorld(admin)).offerings['robotik']!;
    // Saving the epoch queues the draw for the close of its window (Fri 09.10., 18:00).
    await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
    werken = (await offerAll(admin, [{ title: 'Werken', teacher: 'Lukas Meier', weekday: 4, window: 4, tenths: 10 }]))[
      'Werken'
    ]!;
    ids = await studentIds(admin);
    const eight = seed.roster.students
      .filter((s) => s.status === 'ACTIVE' && !['Lara Wenger', 'Mael Wyss'].includes(s.name) && ids.has(s.name))
      .slice(0, 8);
    expect(eight).toHaveLength(8);
    // Robotik-Labor is full only for the journeys that ask for a place in it.
    if (options.place) {
      await enrolAllFor(
        admin,
        eight.map((s) => [ids.get(s.name)!, robotik] as const),
      );
    }
    await enrolFor(admin, ids.get('Mael Wyss')!, werken);
  } finally {
    admin.close();
  }
  const [lukas, retoPage, secretary] = await Promise.all([newPage(), newPage(), newPage()]);
  await useSession(secretary, 'andrea');
  await useSession(lukas, 'lukas');
  // Reto asks himself when the journey needs his page; else Mael's coach sends the request.
  if (options.reto) await guardianAccepts(office, retoPage, server, mail, reto);
  await windowCloses(server);
  // The clock moved three days: a page load renews Reto's session before his raw client asks for a ticket.
  if (options.reto) await retoPage.goto('/');
  const mael = ids.get('Mael Wyss')!;
  const lara = ids.get('Lara Wenger')!;
  // The coach owns the rule and does not ask herself: without Reto the secretary sends the request.
  const asker = options.reto ? retoPage : secretary;
  const held = (await enrolmentIn(asker, server, mael, werken))!;
  const removal = await askToRemove(asker, server, mael, held.id, 'Mael möchte lieber etwas anderes');
  await server.quiesce();
  const place = options.place ? await askForPlace(lukas, server, lara, robotik, 'Lara kennt die Roboter schon') : '';
  await server.quiesce();
  return { office, lukas, retoPage, robotik, lara, mael, werken, removal, place };
}

const row = (page: Page, text: string) => page.getByTestId('requests.row').filter({ hasText: text });

test.describe('UJ-17 the school admin decides requests', () => {
  test("The dashboard names two open requests and the oldest one; Karin approves Lukas Meier's request for Lara with a reason; Simon Hunziker sees it leave his list live @UJ-17.S45 @phone", async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage, { place: true, reto: false });
    const simonPage = await newPage();
    await signIn(simonPage, server, mail, simon.email);
    // Lukas Meier, who asked, keeps his notification list open to see the decision arrive.
    await w.lukas.goto('/notifications');
    await simonPage.goto(`/modules/offering/${w.robotik}`);
    await expect(simonPage.getByTestId('tm.places')).toHaveText('8 von 8');
    await expect(simonPage.getByTestId('request.card')).toHaveCount(1);

    // The dashboard row names the number and who holds the oldest one.
    await w.office.goto('/overview');
    await expect(w.office.getByTestId('people.dashboard.requests.title')).toHaveText('2 offene Anfragen');
    await expect(w.office.getByTestId('people.dashboard.requests.hint')).toHaveText(
      'die älteste wartet bei Coach Lukas Meier',
    );
    await shot('UJ-17.S45', 'Dashboard', w.office);
    await w.office.getByTestId('people.dashboard.requests').click();
    await expect(w.office).toHaveURL(/\/requests$/);
    await expect(w.office.getByTestId('requests.row')).toHaveCount(2);

    // The list: who asks, for whom, what, the warnings and the owner; the detail adds the effect.
    const lara = row(w.office, 'Lara Wenger');
    await expect(lara.getByTestId('requests.row.what')).toHaveText(
      'Lukas Meier möchte Lara Wenger in «Robotik-Labor» einschreiben, obwohl das Angebot voll ist.',
    );
    await expect(lara.getByTestId('requests.row.warning')).toHaveText(['Das Angebot ist voll']);
    await expect(lara.getByTestId('requests.row.owner')).toHaveText('Lehrperson Simon Hunziker');
    await expect(row(w.office, 'Mael Wyss').getByTestId('requests.row.owner')).toHaveText('Coach Lukas Meier');
    await lara.click();
    await expect(w.office.getByTestId('request.effect')).toHaveText('Robotik-Labor: 9 statt 8 Teilnehmende');
    await shot('UJ-17.S45', 'Requests', w.office);

    // Karin approves with a reason: the stored command runs; Lara is confirmed over the maximum.
    await w.office.getByTestId('request.reason').fill('Simon Hunziker ist einverstanden');
    await w.office.getByTestId('request.approve').click();
    await expect(w.office.getByTestId('requests.detail')).toHaveCount(0);
    await expect(w.office.getByTestId('requests.row')).toHaveCount(1);
    expect((await enrolmentIn(w.office, server, w.lara, w.robotik))?.status).toBe(
      EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED,
    );
    await w.office.getByTestId('requests.tab.decided').click();
    await expect(row(w.office, 'Lara Wenger').getByTestId('requests.row.result')).toHaveText('Angenommen');
    const [done] = await requestsOf(w.office, server, { decided: true });
    expect(done).toMatchObject({
      status: OverrideStatus.OVERRIDE_STATUS_APPROVED,
      deciderName: 'Karin Tobler',
      decisionReason: 'Simon Hunziker ist einverstanden',
    });

    // The request leaves Simon Hunziker's list live; the count is 9 / 8; the dashboard shows the one that is left.
    await expect(simonPage.getByTestId('request.card')).toHaveCount(0);
    await expect(simonPage.getByTestId('tm.places')).toHaveText('9 / 8');
    await shot('UJ-17.S45', 'TeacherModule', simonPage);
    await w.office.goto('/overview');
    await expect(w.office.getByTestId('people.dashboard.requests.title')).toHaveText('1 offene Anfrage');

    // Lukas Meier has the decision with the reason, live on his open list; Simon Hunziker the notice of an enrolment by staff;
    // one audit row.
    await expect(
      w.lukas.getByTestId('notifications.entry.what').filter({ hasText: 'hat deine Anfrage angenommen' }),
    ).toHaveText(
      'Karin Tobler hat deine Anfrage angenommen: Lara Wenger ist in «Robotik-Labor» eingeschrieben. Begründung: «Simon Hunziker ist einverstanden»',
    );
    expect(await noticeTexts(simonPage)).toContain(
      'Lara Wenger ist über das Maximum in «Robotik-Labor» eingeschrieben worden.',
    );
    await w.office.goto('/audit');
    const audit = w.office.getByTestId('audit.row').filter({
      has: w.office.getByTestId('audit.reason').getByText('Simon Hunziker ist einverstanden', { exact: true }),
    });
    await expect(audit).toHaveCount(1);
    await expect(audit.getByTestId('audit.actor')).toHaveText('Karin Tobler');
    await expect(audit.getByTestId('audit.action.chip')).toHaveText('Ausnahme');
    await expect(audit.getByTestId('audit.change')).toContainText('Robotik-Labor');
  });

  test("Karin declines Reto's request to remove Mael's Werken with a reason: nothing changes, it leaves the coach's list live, Reto is told and nobody else @UJ-17.S46", async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage, { place: false, reto: true });
    await w.lukas.goto('/coachees');
    const mael = w.lukas.getByTestId('coach.row').filter({ hasText: 'Mael Wyss' });
    await expect(mael.getByTestId('coach.row.requests')).toHaveText('1 Anfrage offen');
    await mael.click();
    await expect(w.lukas.getByTestId('request.card')).toHaveCount(1);
    // Reto keeps Mael's search list open: Werken says *Anfrage gesendet* until the decision.
    await w.retoPage.goto('/plan/search');
    if ((await w.retoPage.getByTestId('browse.chip.free').getAttribute('aria-pressed')) === 'true') {
      await w.retoPage.getByTestId('browse.chip.free').click();
    }
    const werkenCard = w.retoPage
      .getByTestId('browse.card')
      .filter({ has: w.retoPage.getByTestId('browse.card.title').getByText('Werken', { exact: true }) });
    await expect(werkenCard.getByTestId('browse.card.requested')).toHaveText('Anfrage gesendet');
    await server.quiesce();
    const before = { reto: (await mail.to(reto.email)).length, all: (await mail.recipients()).length };
    const bell = w.retoPage.getByTestId('shell.bell.count');
    const unread = (await bell.count()) > 0 ? Number(await bell.textContent()) : 0;

    await w.office.goto('/requests');
    await expect(w.office.getByTestId('requests.row')).toHaveCount(1);
    await w.office.getByTestId('requests.row').click();
    await w.office.getByTestId('request.reason').fill('Werken läuft schon, bitte mit dem Coach besprechen');
    await w.office.getByTestId('request.decline').click();

    // Nothing changed in Mael's plan; the list is empty and the request stands under *Entschieden*.
    await expect(w.office.getByTestId('requests.empty')).toHaveText('Keine offenen Anfragen.');
    await shot('UJ-17.S46', 'Requests', w.office);
    expect((await enrolmentIn(w.office, server, w.mael, w.werken))?.status).toBe(
      EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED,
    );
    await w.office.getByTestId('requests.tab.decided').click();
    await expect(w.office.getByTestId('requests.row.result')).toHaveText('Zurückgewiesen');

    // It leaves the coach's list live, Reto reads the decision and the reason live.
    await expect(w.lukas.getByTestId('request.card')).toHaveCount(0);
    await expect(mael.getByTestId('coach.row.requests')).toHaveCount(0);
    await shot('UJ-17.S46', 'CoachPlans', w.lukas);
    // The chip leaves his open page live, and Entfernen is offered again.
    await expect(werkenCard.getByTestId('browse.card.requested')).toHaveCount(0);
    await expect(werkenCard.getByTestId('browse.card.remove')).toBeVisible();
    // The decision arrives on his open page without a reload: the bell counts one more, and the list opened from it reads it.
    await expect(bell).toHaveText(String(unread + 1));
    await w.retoPage.getByTestId('shell.bell').click();
    await expect(w.retoPage.getByTestId('notifications.entry.what')).toHaveText([
      'Karin Tobler hat deine Anfrage zurückgewiesen, Mael Wyss aus «Werken» abzumelden. Begründung: «Werken läuft schon, bitte mit dem Coach besprechen»',
      // The earlier notice: the school enrolled Mael in Werken on his behalf.
      'Karin Tobler hat Mael in «Werken» eingeschrieben.',
    ]);
    await w.retoPage.goto('/');
    await expect(w.retoPage.getByTestId('week.title')).toHaveText('Woche von Mael');
    await shot('UJ-17.S46', 'MyWeek', w.retoPage);

    // Nobody else is told: Lukas Meier has no notice of the decision, and Reto got the one email.
    expect((await noticeTexts(w.lukas)).filter((t) => t.includes('zurückgewiesen'))).toEqual([]);
    await server.quiesce();
    expect((await mail.to(reto.email)).length).toBe(before.reto + 1);
    expect((await mail.recipients()).length).toBe(before.all + 1);
  });

  test('Annehmen and Zurückweisen need a reason, the request stays open; Petra Lang, who owns neither rule, is refused; a second decision changes nothing @UJ-17.E21', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage, { place: true, reto: false });
    const petraPage = await newPage();
    await signIn(petraPage, server, mail, petra.email);

    // Without a reason both buttons show the text and the request stays open.
    await w.office.goto('/requests');
    await row(w.office, 'Lara Wenger').click();
    const reasonText = 'Bitte eine Begründung angeben, auch beim Zurückweisen.';
    await w.office.getByTestId('request.approve').click();
    await expect(w.office.getByTestId('request.reason.error')).toHaveText(reasonText);
    await w.office.getByTestId('request.reason').fill('  ');
    await w.office.getByTestId('request.decline').click();
    await expect(w.office.getByTestId('request.reason.error')).toHaveText(reasonText);
    await shot('UJ-17.E21', 'Requests', w.office);
    expect(await requestsOf(w.office, server)).toHaveLength(2);
    expect(await decideRaw(w.office, server, w.place, true, ' ')).toBe(`${GrpcStatus.INVALID_ARGUMENT}:reason`);
    expect(await decideRaw(w.office, server, w.place, false, '')).toBe(`${GrpcStatus.INVALID_ARGUMENT}:reason`);

    // Petra Lang is a teacher but owns neither rule: refused; Lukas Meier owns Mael's coaching, not Robotik-Labor.
    expect(await requestsOf(petraPage, server)).toEqual([]);
    expect(await decideRaw(petraPage, server, w.place, true, 'Ich auch')).toBe(`${GrpcStatus.PERMISSION_DENIED}:owner`);
    expect(await decideRaw(w.lukas, server, w.place, true, 'Ich habe gefragt')).toBe(
      `${GrpcStatus.PERMISSION_DENIED}:owner`,
    );
    expect(await decideRaw(petraPage, server, w.removal, false, 'Nein')).toBe(`${GrpcStatus.PERMISSION_DENIED}:owner`);
    expect((await requestsOf(w.office, server)).map((r) => r.status)).toEqual([
      OverrideStatus.OVERRIDE_STATUS_PENDING,
      OverrideStatus.OVERRIDE_STATUS_PENDING,
    ]);
    expect(await enrolmentIn(w.office, server, w.lara, w.robotik)).toBeUndefined();

    // A request that is decided changes with no second decision.
    expect(await decideRaw(w.office, server, w.place, false, 'Es ist wirklich voll')).toBe('OK');
    expect(await decideRaw(w.office, server, w.place, true, 'Doch')).toBe(`${GrpcStatus.FAILED_PRECONDITION}:decided`);
    expect(await enrolmentIn(w.office, server, w.lara, w.robotik)).toBeUndefined();
  });
  test('a place freed by an approved removal promotes the first on the waitlist in the same step: she sees it live and leaves Töpfern, the waitlist moves up, the decider is not told @UJ-17.S41', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    let toepfern = '';
    // The teachers of both offerings and the coaches of the eleven sign in first: the offerings made below send them notices,
    // and the sign-in link must be their only new mail.
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const staffPages = new Map<string, Page>();
    for (const name of new Set([
      'Simon Hunziker',
      'Ruth Ammann',
      ...loginStudents()
        .slice(0, 11)
        .map((s) => s.coach || s.classTeacher),
    ])) {
      const staffPage = await newPage();
      // Lukas Meier is a persona with a session of the run's template.
      if (name === 'Lukas Meier') await useSession(staffPage, 'lukas');
      else await signIn(staffPage, server, mail, seed.roster.staff.find((s) => s.name === name)!.email);
      staffPages.set(name, staffPage);
    }
    // Everyone signs in with the link alone before anything is sent that could land between a mail count and a link.
    const { world, asked } = await askedForRobotik(
      page,
      newPage,
      server,
      mail,
      async (admin, w) => {
        toepfern = await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', {
          epochId: w.epoch,
          weekday: 2,
          firstWindow: 4,
          lastWindow: 4,
        });
        return toepfern;
      },
      { byLink: true },
    );
    await windowCloses(server);
    // Three days have passed since the sign-ins: a page load renews a session before a raw client asks for a ticket.
    await useSession(page, 'karin');
    const robotik = world.offerings['robotik']!;
    await page.goto(`/modules/offerings/${robotik}`);
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('8 / 8');
    const waiting = (await page.getByTestId('offeringDetail.waitlist.name').allInnerTexts()).map((n) => n.trim());
    expect(waiting).toHaveLength(3);
    const first = asked.find((a) => a.student.name === waiting[0])!;
    const leaving = asked.find((a) => !waiting.includes(a.student.name))!;
    // The draw put the three into Töpfern, the alternative they named.
    await first.page.goto('/plan');
    const option = (title: string) =>
      first.page
        .locator('[data-e2e="plan.cell"][data-day="2"][data-window="4"]')
        .getByTestId('plan.option')
        .filter({ has: first.page.getByTestId('plan.option.title').getByText(title, { exact: true }) });
    await expect(option('Töpfern')).toHaveAttribute('aria-checked', 'true');
    await server.quiesce();
    const draws = async () =>
      (await mail.to(first.student.email)).filter((m) => m.text.includes('Ergebnis der Ziehung')).length;
    const before = await draws();

    // A confirmed student asks to leave after the window; the school admin approves with her reason.
    await leaving.page.goto('/');
    const held = (await enrolmentIn(leaving.page, server, '', robotik))!;
    const request = await askToRemove(leaving.page, server, '', held.id, 'Passt nicht mehr');
    // Her coach owns the rule and approves, as the journey says; the school admin does not decide this one.
    const coachName = leaving.student.coach || leaving.student.classTeacher;
    const coachPage = staffPages.get(coachName)!;
    await coachPage.goto('/');
    expect(await decideRaw(coachPage, server, request, true, 'Im Coaching besprochen')).toBe('OK');

    // The first on the waitlist is confirmed and sees it live; she left Töpfern; the waitlist moves up by one.
    await expect(option('Robotik-Labor').getByTestId('plan.option.chip')).toHaveText('Bestätigt');
    await expect(option('Töpfern')).toHaveAttribute('aria-checked', 'false');
    await shot('UJ-17.S41', 'MyWeek', first.page);
    await page.goto(`/modules/offerings/${robotik}`);
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('8 / 8');
    await expect(page.getByTestId('offeringDetail.waitlist.name')).toHaveText(waiting.slice(1));
    await shot('UJ-17.S41', 'OfferingDetail');
    expect((await noticeTexts(first.page)).filter((t) => t.includes('nachgerückt'))).toEqual([
      'Du bist von der Warteliste in «Robotik-Labor» nachgerückt.',
    ]);
    await server.quiesce();
    expect(await draws()).toBe(before + 1);
    // The teachers of both offerings are told (Robotik-Labor: Simon Hunziker, Töpfern: Ruth Ammann); the coach who decided is not.
    const promoted = `${first.student.name} ist von der Warteliste in «Robotik-Labor» nachgerückt.`;
    for (const name of ['Simon Hunziker', 'Ruth Ammann']) {
      expect(
        (await noticeTexts(staffPages.get(name)!)).filter((x) => x.includes('nachgerückt')),
        name,
      ).toEqual([promoted]);
    }
    if (coachName !== 'Simon Hunziker' && coachName !== 'Ruth Ammann') {
      await openNotices(coachPage);
      await expect(coachPage.getByTestId('notifications.entry.what').filter({ hasText: 'nachgerückt' })).toHaveCount(0);
    }
  });
});

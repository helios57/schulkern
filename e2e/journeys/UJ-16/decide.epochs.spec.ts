import { firstValueFrom } from 'rxjs';
import { isNarrow } from '../../fixtures/viewport';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { NORA, coachWorld, submit } from '../../fixtures/coach';
import {
  ELIN,
  OS8,
  TIM,
  URSULA,
  card,
  enrolWithNote,
  noticeTexts,
  notices,
  robotik,
  waiting,
  werken,
} from '../../fixtures/decide';
import { signIn, signInByLink, simonEmail, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { askFor } from '../../fixtures/places';
import { moveWindow } from '../../fixtures/warnings';

// UJ-16.S1, S7, S8, E2, E3: the teacher and the coach decide about pending enrolments (slice 2C.2, feature
// epochs, boards TeacherWeek, TeacherModule, CoachPlans, Browse and OfferingInfo). The day is the journey's,
// 2026-10-06. Lukas Meier (UP-04) teaches *Werken* and coaches Tim Aebi, Elin Bucher and Nora Keller; Simon
// Hunziker teaches *Robotik-Labor*. Everyone has a page ("live").

const plans = PlanServiceDefinition;

test.describe('UJ-16 deciding about pending enrolments', () => {
  test('the start page shows his offerings, coachees and what waits; the timetable and the list of offerings @UJ-16.S1 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    // Nora (19 WS, submitted) and Jonas Flury have plans; Nora enrols anyway in Mathematik: Gleichungen
    // (Simon Hunziker's), which waits for Lukas as her coach; Lukas teaches six offerings with Werken.
    const w = await coachWorld(server, mail, newPage, { search: true });
    const admin = await rawRpc(w.office.request, server.url);
    try {
      await werken(admin);
    } finally {
      admin.close();
    }
    await enrolWithNote(w.nora, server, w.world.offerings['gleichungen']!, 'Ich habe mit Herrn Hunziker gesprochen.');
    // Her change returned the plan to a draft; she submits it again.
    await submit(w.nora, server);
    await w.lukas.goto('/');

    await expect(w.lukas.getByTestId('week.count.offerings')).toHaveText('6 Angebote');
    await expect(w.lukas.getByTestId('week.count.coachees')).toHaveText('10 Coachees');
    await expect(w.lukas.getByTestId('week.over')).toContainText('Epoche 2');
    const plansToConfirm = w.lukas.getByTestId('week.todo.plans');
    await expect(plansToConfirm.getByTestId('week.todo.title')).toHaveText('2 Pläne zu bestätigen');
    await expect(plansToConfirm.getByTestId('week.todo.sub')).toContainText(NORA.name);
    await expect(plansToConfirm.getByTestId('week.todo.sub')).toContainText('Jonas Flury');
    await expect(w.lukas.getByTestId('week.todo.decisions').getByTestId('week.todo.title')).toHaveText(
      '1 Einschreibung wartet auf Entscheid',
    );

    // The timetable: Holzwerkstatt II (Tue W4–W5) fills two windows, with its code, room and participants.
    const slots = w.lukas.getByTestId('week.cell.slot').filter({ hasText: 'Holzwerkstatt II' });
    await expect(slots).toHaveCount(2);
    await expect(
      w.lukas.getByTestId('week.cell.slot').filter({ hasText: 'Werken' }).getByTestId('week.cell.meta'),
    ).toHaveText('Werkraum · 0 Teilnehmende');

    await expect(slots.first().getByTestId('week.cell.meta')).toContainText('0 von 12, 2 angefragt');

    // Meine Angebote, on the phone only: the six with time, room, WS and participants.
    const rows = w.lukas.getByTestId('week.row');
    if (isNarrow(w.lukas)) {
      await expect(w.lukas.getByTestId('week.mine')).toBeVisible();
      await expect(rows).toHaveCount(6);
      const row = (title: string) =>
        rows.filter({ has: w.lukas.getByTestId('week.row.title').getByText(title, { exact: true }) });
      await expect(row('Holzwerkstatt II').getByTestId('week.row.when')).toHaveText(/^Di \d\d:\d\d–\d\d:\d\d$/);
      await expect(row('Holzwerkstatt II').getByTestId('week.row.people')).toHaveText('0 von 12, 2 angefragt');
      await expect(row('Holzwerkstatt II').getByTestId('week.row.ws')).toHaveText('2 WS');
      await expect(row('Werken').getByTestId('week.row.room')).toHaveText('Werkraum');
      await expect(row('Mathematik: Prozentrechnen').getByTestId('week.row.people')).toHaveText('2');
    } else await expect(w.lukas.getByTestId('week.mine')).toBeHidden();
    await shot('UJ-16.S1', 'TeacherWeek', w.lukas);
  });

  test('Tim Aebi’s enrolment: the card shows the rule and the note; Annehmen with a comment confirms, Tim and his parents are told @UJ-16.S8', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let offering: string;
    try {
      offering = await werken(admin);
    } finally {
      admin.close();
    }
    const [tim, ursula, lukas] = await Promise.all([newPage(), newPage(), newPage()]);
    await Promise.all([
      signInByLink(tim, server, mail, TIM.email),
      signInByLink(ursula, server, mail, URSULA.email),
      useSession(lukas, 'lukas'),
    ]);
    await enrolWithNote(tim, server, offering, 'Ich möchte gern Holz bearbeiten.');
    await tim.goto(`/plan/offerings/${offering}`);
    await expect(tim.getByTestId('info.state')).toHaveText('Wartet auf Entscheid');

    // The card on Lukas' start page: student, class, coach, the unmet rule and the note.
    const timCard = card(lukas, TIM.name);
    await expect(timCard).toHaveCount(1);
    await expect(timCard.getByTestId('decide.who')).toHaveText('OS 7/8 · Coach Lukas Meier');
    await expect(timCard.getByTestId('decide.why')).toContainText('Regel nicht erfüllt');
    await expect(timCard.getByTestId('decide.note')).toHaveText('Notiz von Tim: «Ich möchte gern Holz bearbeiten.»');
    await expect(timCard.getByTestId('decide.title')).toContainText('Einschreibung in Werken');
    await shot('UJ-16.S8', 'TeacherWeek', lukas);
    await timCard.getByTestId('decide.comment').fill('Hilft den Jüngeren');
    await timCard.getByTestId('decide.accept').click();

    // Accepted at once (no maximum): the card reads Angenommen with the comment; the to-do is gone.
    await expect(timCard.getByTestId('decide.state')).toHaveText('Angenommen');
    await expect(timCard.getByTestId('decide.by')).toHaveText('Lukas Meier: «Hilft den Jüngeren»');
    await expect(lukas.getByTestId('week.todo.decisions')).toHaveCount(0);

    // Tim is on the participant list of Werken.
    await lukas.getByTestId('week.cell.slot').filter({ hasText: 'Werken' }).click();
    await expect(lukas.getByTestId('tm.title')).toHaveText('Werken');
    await expect(lukas.getByTestId('tm.places')).toHaveText('1 Teilnehmende');
    await expect(lukas.getByTestId('tm.participant.name')).toHaveText([TIM.name]);
    await shot('UJ-16.S8', 'TeacherModule', lukas);

    // Tim sees it live and, like his parents, has the notice with the comment.
    await expect(tim.getByTestId('info.state')).toHaveText('Eingeschrieben');
    const text = 'Einschreibung angenommen: Tim in «Werken». «Hilft den Jüngeren»';
    expect(await noticeTexts(tim)).toContain(text);
    expect(await noticeTexts(ursula)).toContain(text);
  });

  test('Zurückweisen with a comment: Elin sees Zurückgewiesen on the card and the offering page, the enrolment leaves Simon’s list @UJ-16.S7 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    // Simon Hunziker signs in first: the offering made below sends him a notice, and the sign-in link must be the only new mail.
    const simon = await newPage();
    await signIn(simon, server, mail, simonEmail());
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let offering: string;
    try {
      offering = await robotik(admin, 8);
    } finally {
      admin.close();
    }
    const [elin, lukas] = await Promise.all([newPage(), newPage()]);
    await Promise.all([signInByLink(elin, server, mail, ELIN.email), useSession(lukas, 'lukas')]);
    await enrolWithNote(elin, server, offering, '');
    // Her week holds the pending choice in Tue W4, and the meter notes the waiting hours.
    await elin.goto('/plan');
    const tueW4 = elin.locator('[data-e2e="plan.cell"][data-day="2"][data-window="4"]');
    await expect(tueW4.locator('[data-e2e="plan.option"][aria-checked="true"]')).toHaveCount(1);
    await expect(elin.getByTestId('plan.hint')).toContainText('warten auf Entscheid');
    await elin.goto('/plan/search?q=robotik&free=0');
    const robotikCard = elin.getByTestId('browse.card').filter({ hasText: 'Robotik-Labor' });
    await expect(robotikCard.getByTestId('browse.card.state')).toHaveText('Wartet auf Entscheid');
    await expect(card(simon, ELIN.name)).toHaveCount(1);

    // The coach opens her plan, writes the comment and rejects.
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: ELIN.name }).click();
    const elinCard = card(lukas, ELIN.name);
    await expect(elinCard.getByTestId('decide.why')).toContainText('Ab OS 8');
    await shot('UJ-16.S7', 'CoachPlans', lukas);
    await elinCard.getByTestId('decide.comment').fill('nächstes Jahr');
    await elinCard.getByTestId('decide.reject').click();
    await expect(elinCard.getByTestId('decide.state')).toHaveText('Zurückgewiesen');
    await expect(elinCard.getByTestId('decide.by')).toHaveText('Lukas Meier: «nächstes Jahr»');

    // The enrolment leaves Simon's list live, and her plan holds nothing of it.
    await expect(card(simon, ELIN.name)).toHaveCount(0);
    expect(await waiting(simon, server)).toEqual([]);
    const own = await rawRpc(elin.request, server.url);
    try {
      const { plan } = await firstValueFrom(
        own.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId: '' }),
      );
      expect(plan!.enrolments).toEqual([]);
      expect(plan!.rejected.map((e) => e.decisionComment)).toEqual(['nächstes Jahr']);
    } finally {
      own.close();
    }

    // Tue W4 is free again in her week and the waiting hours are gone from the meter.
    await elin.goto('/plan');
    await expect(tueW4.locator('[data-e2e="plan.option"][aria-checked="true"]')).toHaveCount(0);
    await expect(elin.getByTestId('plan.hint')).not.toContainText('warten auf Entscheid');
    await elin.goto('/plan/search?q=robotik&free=0');

    // Elin sees it live on the card and on the offering page.
    await expect(robotikCard.getByTestId('browse.card.rejected')).toHaveText('Zurückgewiesen');
    await expect(robotikCard.getByTestId('browse.card.rejected.by')).toHaveText('Lukas Meier: «nächstes Jahr»');
    await expect(robotikCard.getByTestId('browse.card.act')).toHaveCount(0);
    await shot('UJ-16.S7', 'Browse', elin);
    await robotikCard.getByTestId('browse.card.title').click();
    await expect(elin.getByTestId('info.rejected.by')).toHaveText('Lukas Meier: «nächstes Jahr»');
    await expect(elin.getByTestId('info.rejected.plan')).toHaveText('Dein Plan ist unverändert.');
    await expect(elin.getByTestId('info.rejected.other')).toHaveText('Anderes Modul suchen');
    await expect(elin.getByTestId('info.act')).toHaveCount(0);
    await shot('UJ-16.S7', 'OfferingInfo', elin);

    // She has the notice and a neutral email (without the comment); her mother, still invited, has no account yet.
    expect(await noticeTexts(elin)).toContain('Einschreibung zurückgewiesen: Elin in «Robotik-Labor». «nächstes Jahr»');
    await server.quiesce();
    const mails = await notices(mail, ELIN.email);
    expect(mails.length).toBeGreaterThan(0);
    for (const m of mails) expect(m.text).not.toContain('nächstes Jahr');
  });

  test('Zurückweisen without a comment: the hint, and the enrolment stays pending @UJ-16.E2', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let offering: string;
    try {
      offering = await robotik(admin, 8);
    } finally {
      admin.close();
    }
    const [elin, lukas] = await Promise.all([newPage(), newPage()]);
    await Promise.all([signInByLink(elin, server, mail, ELIN.email), useSession(lukas, 'lukas')]);
    await enrolWithNote(elin, server, offering, '');
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: ELIN.name }).click();
    const elinCard = card(lukas, ELIN.name);
    await elinCard.getByTestId('decide.reject').click();
    await expect(elinCard.getByTestId('decide.comment.error')).toHaveText(
      'Zum Zurückweisen einen kurzen Kommentar eintragen. Elin sieht ihn mit dem Entscheid.',
    );
    await shot('UJ-16.E2', 'CoachPlans', lukas);
    await expect(elinCard.getByTestId('decide.state')).toHaveText('Wartet auf Entscheid');
    expect(await waiting(lukas, server)).toHaveLength(1);
  });

  test('a full offering after the draw: Annehmen puts Nora at the end of the waitlist; she sees Warteliste live and is told @UJ-16.E3', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    // Robotik-Labor has one place; one student gets it in the draw at the close of the window (09.10., 18:00).
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const admin = await rawRpc(w.office.request, server.url);
    let offering: string;
    try {
      offering = await robotik(admin, 1);
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
    } finally {
      admin.close();
    }
    const asker = await newPage();
    await signInByLink(asker, server, mail, OS8.email);
    await askFor(asker, server, offering);
    // Nora asks for it beside her module of that time while the window is open: her enrolment waits (CLASH), also after the draw.
    await enrolWithNote(w.nora, server, offering, 'Ich komme gern noch dazu.');
    await server.clock.set('2026-10-09T18:01:00+02:00');
    await server.quiesce();
    // The sessions of the pages renew themselves on the new time (the raw calls below use their cookies).
    await Promise.all([w.nora.goto('/plan'), w.lukas.goto('/')]);

    // Her coach decides after the draw.
    await w.nora.goto(`/plan/offerings/${offering}`);
    await expect(w.nora.getByTestId('info.state')).toHaveText('Wartet auf Entscheid');
    await w.lukas.goto(`/coachees?epoch=${w.world.epoch}`);
    await w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    const noraCard = card(w.lukas, NORA.name);
    await expect(noraCard.getByTestId('decide.title')).toContainText('Einschreibung in Robotik-Labor');
    await shot('UJ-16.E3', 'CoachPlans', w.lukas);
    await noraCard.getByTestId('decide.accept').click();
    await expect(noraCard.getByTestId('decide.state')).toHaveText('Warteliste, Platz 1');

    // Nora sees Warteliste on her offering page without a reload, and she and her mother are told.
    await expect(w.nora.getByTestId('info.state')).toHaveText('Warteliste');
    const text = `Einschreibung angenommen, ${NORA.firstName} ist auf der Warteliste von «Robotik-Labor».`;
    expect(await noticeTexts(w.nora)).toContain(text);
    expect(await noticeTexts(w.mirjam!)).toContain(text);

    // The office's list of the offering has her at the end, marked as added after the draw.
    await w.office.goto(`/modules/offerings/${offering}`);
    const late = w.office.getByTestId('offeringDetail.waitlist.row').filter({ hasText: NORA.name });
    await expect(late.getByTestId('offeringDetail.waitlist.late')).toHaveText('· nach der Ziehung dazugekommen');
    await shot('UJ-16.E3', 'OfferingDetail', w.office);
  });
});

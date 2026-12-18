import type { Locator, Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { NORA, JONAS, coachWorld, submit, type CoachWorld } from '../../fixtures/coach';
import { ELIN, noticeTexts } from '../../fixtures/decide';
import { loginStudents } from '../../fixtures/enrol-admin';
import type { Server } from '../../fixtures/harness';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { openOffering } from '../../fixtures/planner';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { enrolAllFor, studentIds } from '../../fixtures/week';

// UJ-16.S46, S47, S48, E38, E39 (slice 2F.8, feature epochs; boards CoachPlans, TeacherModule, Notifications, Planner,
// OfferingInfo): a trial takes effect at once; after the plan is confirmed only the coach decides it and removes from
// the plan. Lukas Meier (UP-04) coaches Nora and Jonas Flury; Ruth Ammann teaches Handarbeit (Tue W3, max 10).
// The reminders of S47 and S49 are queued when the epoch is saved: moveWindow() saves Epoch 2 on the journey's day.

const plans = PlanServiceDefinition;
const coach = CoachServiceDefinition;
const PERMISSION_DENIED = 7;
const FAILED_PRECONDITION = 9;

const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!.email;

/** The slot of a module in the coach's view of a plan. */
const slot = (page: Page, title: string): Locator =>
  page
    .getByTestId('coach.cell.slot')
    .filter({ has: page.getByTestId('coach.cell.title').getByText(title, { exact: true }) });

interface Answer {
  code?: number;
  message?: string;
}

/** What a raw call answers: nothing, or the code and the reason of the refusal. */
async function refused(call: () => Promise<unknown>): Promise<Answer> {
  try {
    await call();
    return {};
  } catch (error) {
    const e = error as { code?: number; message?: string };
    return { code: e.code, message: e.message };
  }
}

/** Runs a raw client of the page's session. */
async function withPage<T>(page: Page, server: Server, run: (rpc: RawRpc) => Promise<T>): Promise<T> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await run(rpc);
  } finally {
    rpc.close();
  }
}

/** The person of the page tries an offering (*Schnuppern*); returns the ID of the trial enrolment. */
async function tryOut(page: Page, server: Server, offeringId: string): Promise<string> {
  return withPage(page, server, async (rpc) => {
    const got = await firstValueFrom(
      rpc.transport.request(plans, plans.methods.enrol, {
        idempotencyKey: crypto.randomUUID(),
        studentId: '',
        offeringId,
        replaceEnrolmentId: '',
        studentNote: '',
        alternativeOfferingId: '',
        trial: true,
      }),
    );
    expect(got.enrolment!.trial).toBe(true);
    return got.enrolment!.id;
  });
}

/** The enrolment of the person of the page in an offering. */
async function enrolmentIn(page: Page, server: Server, offeringId: string): Promise<string> {
  return withPage(page, server, async (rpc) => {
    const got = await firstValueFrom(
      rpc.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId: '' }),
    );
    return got.plan!.enrolments.find((e) => e.offeringId === offeringId)!.id;
  });
}

/** The person of the page takes back an enrolment (inside the window). */
async function takeBack(page: Page, server: Server, offeringId: string): Promise<void> {
  const enrolmentId = await enrolmentIn(page, server, offeringId);
  await withPage(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(plans, plans.methods.withdraw, {
        idempotencyKey: crypto.randomUUID(),
        studentId: '',
        enrolmentId,
        sendRequest: false,
        requestReason: '',
        overrideReason: '',
      }),
    ),
  );
}

/** The coach (or the school admin) confirms a student's plan; the reason is for a plan below the minimum. */
async function confirm(page: Page, server: Server, studentId: string, reason = ''): Promise<void> {
  await withPage(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(coach, coach.methods.confirmPlan, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        epochId: '',
        overrideReason: reason,
        note: '',
      }),
    ),
  );
}

/** A raw Withdraw of a student's enrolment by the person of the page. */
function withdraw(page: Page, server: Server, studentId: string, enrolmentId: string): Promise<Answer> {
  return withPage(page, server, (rpc) =>
    refused(() =>
      firstValueFrom(
        rpc.transport.request(plans, plans.methods.withdraw, {
          idempotencyKey: crypto.randomUUID(),
          studentId,
          enrolmentId,
          sendRequest: false,
          requestReason: '',
          overrideReason: '',
        }),
      ),
    ),
  );
}

/** A raw ConvertTrial of a student's trial by the person of the page. */
function convert(page: Page, server: Server, studentId: string, enrolmentId: string): Promise<Answer> {
  return withPage(page, server, (rpc) =>
    refused(() =>
      firstValueFrom(
        rpc.transport.request(plans, plans.methods.convertTrial, {
          idempotencyKey: crypto.randomUUID(),
          studentId,
          enrolmentId,
          alternativeOfferingId: '',
        }),
      ),
    ),
  );
}

/** The world: Epoch 2 saved on the journey's day (the reminders are queued); `requests`: Handarbeit with eight requests. */
async function world(
  server: Server,
  mail: Mail,
  newPage: () => Promise<Page>,
  options: { mirjam?: boolean; requests?: boolean } = {},
) {
  const w = await coachWorld(server, mail, newPage, { mirjam: options.mirjam });
  const admin = await rawRpc(w.office.request, server.url);
  try {
    await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
    if (options.requests) {
      const ids = await studentIds(admin);
      await enrolAllFor(
        admin,
        loginStudents()
          .slice(0, 8)
          .map((s) => [ids.get(s.name)!, w.world.offerings['handarbeit']!] as const),
      );
    }
  } finally {
    admin.close();
  }
  return w;
}

/** Nora tries Handarbeit, the draw confirms the eight requests, and on 2026-10-19 her coach confirms her plan. */
async function noraConfirmedWithATrial(server: Server, w: CoachWorld): Promise<string> {
  const trial = await tryOut(w.nora, server, w.world.offerings['handarbeit']!);
  await submit(w.nora, server);
  await server.clock.set('2026-10-09T18:00:00+02:00');
  await server.quiesce();
  await server.clock.set('2026-10-19T09:00:00+02:00');
  await server.quiesce();
  await confirm(w.lukas, server, w.studentIds.nora);
  return trial;
}

/** Shows Epoch 2 in the planner. */
async function showEpoch2(page: Page): Promise<void> {
  const epoch2 = page.getByTestId('plan.epoch').filter({ hasText: 'Epoche 2' });
  await epoch2.click();
  await expect(epoch2).toHaveAttribute('aria-pressed', 'true');
}

/** How often a notice text occurs in the notification list of the page. */
async function times(page: Page, text: string): Promise<number> {
  return (await noticeTexts(page)).filter((t) => t.includes(text)).length;
}

test.describe('UJ-16 the trial and the removal after the confirmation', () => {
  test('the coach enrols a trial definitively after the first week: Nora has 20 WS, the plan stays confirmed, her family and the teacher are told @UJ-16.S46 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage, { mirjam: true, requests: true });
    const handarbeit = w.world.offerings['handarbeit']!;
    await noraConfirmedWithATrial(server, w);
    await server.clock.set('2026-10-30T09:00:00+01:00');
    await server.quiesce();
    const [nora, ruth] = await Promise.all([newPage(), newPage()]);
    await Promise.all([
      signIn(nora, server, mail, seed.people.nora.email),
      signIn(ruth, server, mail, staff('Ruth Ammann')),
      signIn(w.mirjam!, server, mail, seed.people.mirjam.email),
    ]);
    await ruth.goto(`/modules/offering/${handarbeit}`);
    await expect(ruth.getByTestId('tm.participant.trial')).toHaveText('Schnuppern');
    await expect(ruth.getByTestId('tm.places')).toHaveText('8 von 10');

    // The trial card reads Schnuppern with both actions; the click enrols it, the plan stays confirmed.
    await w.lukas.goto(`/coachees?student=${w.studentIds.nora}&epoch=${w.world.epoch}`);
    const cell = slot(w.lukas, 'Handarbeit');
    await expect(cell.getByTestId('coach.cell.trial')).toHaveText('Schnuppern');
    await expect(cell.getByTestId('coach.trial.remove')).toHaveText('Ausschreiben');
    await shot('UJ-16.S46', 'CoachPlans', w.lukas);
    await cell.getByTestId('coach.trial.convert').click();
    await expect(cell.getByTestId('coach.cell.trial')).toHaveCount(0);

    // Nora sees it live: 20 WS, no trial line, still confirmed; the list of the teacher shows her without the mark.
    await nora.goto('/plan');
    await showEpoch2(nora);
    await expect(nora.getByTestId('plan.ws')).toHaveText('20');
    await expect(nora.getByTestId('plan.trialWs')).toHaveCount(0);
    await expect(nora.getByTestId('plan.confirmedState')).toBeVisible();
    await shot('UJ-16.S46', 'Planner', nora);
    await expect(ruth.getByTestId('tm.participant.name')).toHaveCount(9);
    await expect(ruth.getByTestId('tm.participant.trial')).toHaveCount(0);
    await expect(ruth.getByTestId('tm.places')).toHaveText('9 von 10');
    await shot('UJ-16.S46', 'TeacherModule', ruth);

    // Told once each: Nora, her mother and Ruth Ammann; never the coach who did it.
    const done = 'definitiv eingeschrieben';
    expect((await noticeTexts(nora)).filter((t) => t.includes(done))).toEqual([
      'Lukas Meier hat dich in «Handarbeit» definitiv eingeschrieben.',
    ]);
    expect(await times(w.mirjam!, done)).toBe(1);
    expect(await times(ruth, done)).toBe(1);
    expect(await times(w.lukas, done)).toBe(0);
  });

  test('a trial nobody decided is reminded after the first week, once; the coach removes it entirely @UJ-16.S47', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage);
    const handarbeit = w.world.offerings['handarbeit']!;
    // Jonas (14.5 WS) and Nora each try Handarbeit; the coach enrols Nora's definitively and confirms Jonas' plan.
    const jonasTrial = await tryOut(w.jonas, server, handarbeit);
    const noraTrial = await tryOut(w.nora, server, handarbeit);
    expect(jonasTrial).not.toBe(noraTrial);
    await submit(w.jonas, server);
    await confirm(w.lukas, server, w.studentIds.jonas, 'Mit den Eltern besprochen.');
    expect(await convert(w.lukas, server, w.studentIds.nora, noraTrial)).toEqual({});

    // Nobody decided Jonas' trial by the end of the first week: the reminder comes on the eighth day, once.
    await server.clock.set('2026-11-02T06:00:00+01:00');
    await server.quiesce();
    const reminder = 'Schnuppern ohne Entscheid nach der ersten Woche von Epoche 2: Jonas Flury (Handarbeit)';
    expect((await noticeTexts(w.lukas)).filter((t) => t.includes('Schnuppern ohne Entscheid'))).toEqual([reminder]);
    const [ruth, jonas, nora] = await Promise.all([newPage(), newPage(), newPage()]);
    await Promise.all([
      signIn(ruth, server, mail, staff('Ruth Ammann')),
      signInByLink(jonas, server, mail, JONAS.email),
      signIn(nora, server, mail, seed.people.nora.email),
    ]);
    for (const page of [ruth, jonas, nora]) expect(await times(page, 'ohne Entscheid')).toBe(0);
    await shot('UJ-16.S47', 'Notifications', w.lukas);

    // He follows the notice to Jonas' plan; the deadline has passed, yet Ausschreiben works without a warning or a reason.
    await w.lukas.goto('/notifications');
    await w.lukas.getByTestId('notifications.entry.open').filter({ hasText: 'ohne Entscheid' }).click();
    await expect(w.lukas).toHaveURL(new RegExp(`student=${w.studentIds.jonas}`));
    const cell = slot(w.lukas, 'Handarbeit');
    await shot('UJ-16.S47', 'CoachPlans', w.lukas);
    await cell.getByTestId('coach.trial.remove').click();
    await w.lukas.getByTestId('coach.remove.confirm').click();
    await expect(slot(w.lukas, 'Handarbeit')).toHaveCount(0);

    // Entirely gone: from his planner and from the participant list; his total and his plan stay.
    await jonas.goto('/plan');
    await showEpoch2(jonas);
    await expect(jonas.getByTestId('plan.ws')).toHaveText('14,5');
    await expect(jonas.getByTestId('plan.trialWs')).toHaveCount(0);
    await expect(jonas.getByTestId('plan.confirmedState')).toBeVisible();
    await ruth.goto(`/modules/offering/${handarbeit}`);
    await expect(ruth.getByTestId('tm.participant.name')).toHaveText([NORA.name]);
    await shot('UJ-16.S47', 'TeacherModule', ruth);
    expect((await noticeTexts(jonas)).filter((t) => t.includes('ausgeschrieben'))).toEqual([
      'Lukas Meier hat dich aus «Handarbeit» ausgeschrieben.',
    ]);
    expect(await times(ruth, 'ausgeschrieben')).toBe(1);

    // A week later nobody gets a second reminder.
    await server.clock.set('2026-11-09T06:00:00+01:00');
    await server.quiesce();
    expect(await times(w.lukas, 'Schnuppern ohne Entscheid')).toBe(1);
  });

  test('the coach removes a module below the minimum at once; the plan shows the hint and stays confirmed @UJ-16.S48', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage);
    // Nora's plan: the 13 picks without Theater (17 WS), confirmed; the minimum of her level is 16 WS.
    await takeBack(w.nora, server, w.world.offerings['theater']!);
    await submit(w.nora, server);
    await confirm(w.lukas, server, w.studentIds.nora);
    // Inside the window (the journey's day): the coach's removal below the minimum needs no reason. The notice of the
    // confirmation is mailed first, so it is no new mail for the sign-in links.
    await server.quiesce();
    // Signed in before the removal: its notices would add mails to the sign-in links.
    const [nora, daniel] = await Promise.all([newPage(), newPage()]);
    await Promise.all([
      signIn(nora, server, mail, seed.people.nora.email),
      signIn(daniel, server, mail, staff('Daniel Ryser')),
    ]);

    await w.lukas.goto(`/coachees?student=${w.studentIds.nora}&epoch=${w.world.epoch}`);
    const cell = slot(w.lukas, 'Englisch A2');
    await shot('UJ-16.S48', 'CoachPlans', w.lukas);
    await cell.getByTestId('coach.cell.remove').click();
    await w.lukas.getByTestId('coach.remove.confirm').click();

    // At once, no reason asked: the hint and the module gone, the plan confirmed.
    await expect(w.lukas.getByTestId('coach.low')).toHaveText(
      `${NORA.firstName} hat danach 15,5 WS, weniger als das Minimum von 16 WS ihrer Stufe.`,
    );
    await expect(slot(w.lukas, 'Englisch A2')).toHaveCount(0);
    await nora.goto('/plan');
    await showEpoch2(nora);
    await expect(nora.getByTestId('plan.ws')).toHaveText('15,5');
    await expect(nora.getByTestId('plan.confirmedState')).toBeVisible();
    await shot('UJ-16.S48', 'Planner', nora);
    expect((await noticeTexts(nora)).filter((t) => t.includes('Englisch A2'))).toEqual([
      'Lukas Meier hat dich aus «Englisch A2» abgemeldet.',
    ]);
    expect(await times(daniel, 'Englisch A2')).toBe(1);
    expect(await times(w.lukas, 'Englisch A2')).toBe(0);
  });

  test('after the confirmation the teacher, the secretary and the family cannot decide the trial or remove: only the coach @UJ-16.E38', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage, { requests: true });
    const handarbeit = w.world.offerings['handarbeit']!;
    const chor = await enrolmentIn(w.nora, server, w.world.offerings['chor']!);
    const trial = await noraConfirmedWithATrial(server, w);
    await server.clock.set('2026-10-30T09:00:00+01:00');
    await server.quiesce();
    const [ruth, miriam, andrea, nora] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await Promise.all([
      signIn(ruth, server, mail, staff('Ruth Ammann')),
      signIn(miriam, server, mail, staff('Miriam Hofer')),
      useSession(andrea, 'andrea'),
      signIn(nora, server, mail, seed.people.nora.email),
    ]);
    const before = (await noticeTexts(nora)).length;

    // Ruth's list shows Nora's trial without actions and with the hint to the coach.
    await ruth.goto(`/modules/offering/${handarbeit}`);
    await expect(ruth.getByTestId('tm.participant.trial')).toHaveText('Schnuppern');
    await expect(ruth.getByTestId('tm.trial.convert')).toHaveCount(0);
    await expect(ruth.getByTestId('tm.trial.remove')).toHaveCount(0);
    await expect(ruth.getByTestId('tm.trial.hint')).toHaveText(
      'Der Plan ist vom Coach bestätigt; entscheiden kann der Coach.',
    );
    await shot('UJ-16.E38', 'TeacherModule', ruth);

    // The raw calls are refused with plan_confirmed; Nora's offering page shows the trial without actions.
    const denied = { code: PERMISSION_DENIED, message: 'plan_confirmed' };
    expect(await convert(ruth, server, w.studentIds.nora, trial)).toEqual(denied);
    expect(await withdraw(ruth, server, w.studentIds.nora, trial)).toEqual(denied);
    expect(await withdraw(miriam, server, w.studentIds.nora, chor)).toEqual(denied);
    expect(await withdraw(andrea, server, w.studentIds.nora, chor)).toEqual(denied);
    expect(await convert(nora, server, '', trial)).toEqual({ code: FAILED_PRECONDITION, message: 'plan_confirmed' });
    await openOffering(nora, handarbeit);
    await expect(nora.getByTestId('info.state')).toHaveText('Schnuppern');
    await expect(nora.getByTestId('info.regular')).toHaveCount(0);
    await expect(nora.getByTestId('info.trial.remove')).toHaveCount(0);
    await expect(nora.getByTestId('info.confirmed.hint')).toBeVisible();
    await shot('UJ-16.E38', 'OfferingInfo', nora);

    // Nothing changed and nobody was told.
    await ruth.reload();
    await expect(ruth.getByTestId('tm.participant.trial')).toHaveText('Schnuppern');
    expect((await noticeTexts(nora)).length).toBe(before);
  });

  test('before the confirmation the offering’s teacher removes a trial entirely; a teacher with no part is refused @UJ-16.E39', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage);
    const handarbeit = w.world.offerings['handarbeit']!;
    // Elin Bucher (coach Lukas Meier) and Lara Wenger each try Handarbeit; Elin's plan is a draft.
    const [elin, lara, ruth, petra, lukas] = await Promise.all([newPage(), newPage(), newPage(), newPage(), newPage()]);
    const lara_ = loginStudents().find((s) => s.name === 'Lara Wenger')!;
    await Promise.all([
      signInByLink(elin, server, mail, ELIN.email),
      signInByLink(lara, server, mail, lara_.email),
      signIn(ruth, server, mail, staff('Ruth Ammann')),
      signIn(petra, server, mail, staff('Petra Lang')),
      useSession(lukas, 'lukas'),
    ]);
    await tryOut(elin, server, handarbeit);
    const laraTrial = await tryOut(lara, server, handarbeit);
    const admin = await rawRpc(w.office.request, server.url);
    const ids = await studentIds(admin).finally(() => admin.close());

    // Ruth removes Elin's trial on the list.
    await ruth.goto(`/modules/offering/${handarbeit}`);
    const row = (name: string) =>
      ruth
        .getByTestId('tm.participant')
        .filter({ has: ruth.getByTestId('tm.participant.name').getByText(name, { exact: true }) });
    await expect(row(ELIN.name).getByTestId('tm.trial.remove')).toHaveText('Ausschreiben');
    await shot('UJ-16.E39', 'TeacherModule', ruth);
    await row(ELIN.name).getByTestId('tm.trial.remove').click();
    await ruth.getByTestId('tm.trial.remove.confirm').click();
    await expect(row(ELIN.name)).toHaveCount(0);

    // Gone entirely from Elin's planner; she and the coach are told, Ruth is not.
    await elin.goto('/plan');
    await showEpoch2(elin);
    await expect(elin.getByTestId('plan.trialWs')).toHaveCount(0);
    await shot('UJ-16.E39', 'Planner', elin);
    expect((await noticeTexts(elin)).filter((t) => t.includes('ausgeschrieben'))).toEqual([
      'Ruth Ammann hat dich aus «Handarbeit» ausgeschrieben.',
    ]);
    expect(await times(lukas, 'ausgeschrieben')).toBe(1);
    expect(await times(ruth, 'ausgeschrieben')).toBe(0);

    // Petra Lang, neither Lara's coach nor a teacher of Handarbeit, is refused; Lara's trial stays.
    expect(await withdraw(petra, server, ids.get(lara_.name)!, laraTrial)).toMatchObject({ code: PERMISSION_DENIED });
    await ruth.goto(`/modules/offering/${handarbeit}`);
    await expect(row(lara_.name).getByTestId('tm.participant.trial')).toHaveText('Schnuppern');
  });
});

import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { offerAll, option, showDay } from '../../fixtures/behalf';
import { NORA, coachWorld } from '../../fixtures/coach';
import { noticeTexts } from '../../fixtures/decide';
import { signInByLink, useSession } from '../../fixtures/login';
import { describeOffering } from '../../fixtures/places';
import { JOURNEY_DAY, noraAccepts } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { decideSelf, fillSelfForm, proposeSelf } from '../../fixtures/self';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { guardianAccepts, showEpoch2, studentIds, weekCell } from '../../fixtures/week';
import { windowCloses } from '../../fixtures/enrol-admin';

// UJ-15.S21, S23, S16, E10: the self module of a student (slice 2D.1, feature epochs, boards SelfModule,
// SelfModuleReview, Planner and MyWeek). The day is the journey's, 2026-10-06, unless the step names another.

const plans = PlanServiceDefinition;
const coachService = CoachServiceDefinition;
const guardian = (name: string) => seed.roster.guardians.find((g) => g.name === name)!;
const reto = guardian('Reto Wyss');
const sandra = guardian('Sandra Wyss');

test.describe('UJ-15 the self module of a student', () => {
  test('Kurzfilm in Thursday’s window W3: only free windows are offered; after approval it occupies the window and a further pick clashes @UJ-15.S21', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const admin = await rawRpc(w.office.request, server.url);
    try {
      await offerAll(admin, [{ title: 'Zeichnen', teacher: 'Miriam Hofer', weekday: 4, window: 3, tenths: 10 }]);
    } finally {
      admin.close();
    }

    // The form offers Ohne feste Zeit and her free windows: no window of her 13 modules, no Coaching block.
    await w.nora.goto('/plan/self-module');
    await expect(w.nora.getByTestId('self.window.label')).toHaveText([
      'Ohne feste Zeit',
      'Montag, 08:30–09:30',
      'Montag, 14:45–15:45',
      'Dienstag, 11:00–12:00',
      'Donnerstag, 11:00–12:00',
    ]);
    await fillSelfForm(w.nora, { title: 'Kurzfilm', tenths: 20, window: '4-3' });
    await expect(w.nora.getByTestId('self.hours.hint')).toHaveText(
      'Mit dem Selbstmodul wären es 21 WS. Es zählt, sobald es angenommen ist.',
    );
    await shot('UJ-15.S21', 'SelfModule', w.nora);
    await w.nora.getByTestId('self.submit').click();
    await expect(w.nora.getByTestId('self.chip.state')).toHaveText('Vorgeschlagen');
    await expect(w.nora.getByTestId('self.read.window')).toHaveText('Donnerstag, 11:00–12:00');
    await expect(w.nora.getByTestId('self.hours.total')).toHaveText('19');
    const id = w.nora.url().split('/').pop()!;

    // Before the approval the window is free: the planner shows no self module there.
    await w.nora.goto('/plan');
    await showDay(w.nora, 4);
    await expect(w.nora.getByTestId('plan.self')).toHaveCount(0);
    await expect(w.nora.getByTestId('plan.self.nofixed.title')).toHaveText(['Kurzfilm']);
    await expect(w.nora.getByTestId('plan.self.nofixed.chip')).toHaveText(['Vorgeschlagen']);

    // Lukas approves; Norah and her mother get a notice each.
    await w.lukas.goto(`/coachees/self-modules/${id}`);
    await expect(w.lukas.getByTestId('review.field.window')).toHaveText('Donnerstag, 11:00–12:00');
    await w.lukas.getByTestId('review.approve').click();
    await expect(w.lukas.getByTestId('review.chip.state')).toHaveText('Angenommen');
    const approval = `Selbstmodul angenommen: ${NORA.firstName}, «Kurzfilm».`;
    expect(await noticeTexts(w.nora)).toContain(approval);
    expect(await noticeTexts(w.mirjam!)).toContain(approval);

    // It occupies Thursday W3 in the planner and in *Meine Woche* and counts 2 WS.
    await w.nora.goto('/plan');
    await showDay(w.nora, 4);
    const taken = w.nora.locator('[data-e2e="plan.cell"][data-day="4"][data-window="3"]');
    await expect(taken.getByTestId('plan.self.title')).toHaveText('Kurzfilm');
    await expect(taken.getByTestId('plan.self.meta')).toHaveText('Selbstmodul · 2 WS · 11:00–12:00');
    await expect(taken.getByTestId('plan.self.doubled')).toHaveCount(0);
    await expect(w.nora.getByTestId('plan.ws')).toHaveText('21');
    await shot('UJ-15.S21', 'Planner', w.nora);
    await w.nora.goto('/');
    await showEpoch2(w.nora);
    await expect(weekCell(w.nora, 4, 3).getByTestId('week.cell.self.title')).toHaveText('Kurzfilm');
    await expect(weekCell(w.nora, 4, 3).getByTestId('week.cell.free')).toHaveCount(0);
    await expect(w.nora.getByTestId('week.summary')).toHaveText('14 Module · 21 WS');
    await shot('UJ-15.S21', 'MyWeek', w.nora);

    // A further pick in Thursday W3 clashes like any other: Zeitfenster doppelt belegt, saved as waiting.
    await w.nora.goto('/plan');
    await showDay(w.nora, 4);
    const zeichnen = option(w.nora, 4, 3, 'Zeichnen');
    await zeichnen.click();
    await expect(w.nora.getByTestId('plan.sheet.warning')).toHaveText(
      'Zeitfenster schon belegt: Kurzfilm (Do 11:00–12:00)',
    );
    await w.nora.getByTestId('plan.sheet.confirm').click();
    await expect(zeichnen).toHaveAttribute('aria-checked', 'true');
    await expect(zeichnen.getByTestId('plan.option.doubled')).toHaveText('Zeitfenster doppelt belegt: Kurzfilm');
    await expect(taken.getByTestId('plan.self.doubled')).toHaveText('Zeitfenster doppelt belegt: Zeichnen');
    await expect(zeichnen.getByTestId('plan.option.chip')).toHaveText('Wartet auf Entscheid');
    // The waiting pick holds no WS: the plan stays at 21.
    await expect(w.nora.getByTestId('plan.ws')).toHaveText('21');
  });

  test('Reto proposes Vogelhaus bauen for Mael, who has no login; the coach approves; Reto and Sandra, in two households, each get the notice @UJ-15.S23', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const [retoPage, sandraPage, lukas] = await Promise.all([newPage(), newPage(), newPage()]);
    await guardianAccepts(page, retoPage, server, mail, reto);
    await Promise.all([signInByLink(sandraPage, server, mail, sandra.email), useSession(lukas, 'lukas')]);

    // Reto has Mael's planner; the way to the form carries the child.
    await retoPage.goto('/plan');
    await expect(retoPage.getByTestId('plan.child')).toHaveText(['Mael']);
    await expect(retoPage.getByTestId('plan.self.propose')).toHaveAttribute('href', /\/plan\/self-module\?student=/);
    await retoPage.getByTestId('plan.self.propose').click();
    await expect(retoPage.getByTestId('self.title')).toHaveText('Selbstmodul vorschlagen');
    await fillSelfForm(retoPage, { title: 'Vogelhaus bauen', goals: 'Ein Vogelhaus aus Holz.', tenths: 10 });
    await expect(retoPage.getByTestId('self.hours.hint')).toHaveText(
      'Mit dem Selbstmodul wären es 1 WS. Es zählt, sobald es angenommen ist.',
    );
    await shot('UJ-15.S23', 'SelfModule', retoPage);
    await retoPage.getByTestId('self.submit').click();
    await expect(retoPage.getByTestId('self.chip.state')).toHaveText('Vorgeschlagen');
    await expect(retoPage.getByTestId('self.read.window')).toHaveText('Ohne feste Zeit');

    // Mael's coach Lukas has it on his start page and approves it.
    await lukas.goto('/');
    const todo = lukas.getByTestId('week.todo.self');
    await expect(todo.getByTestId('week.todo.sub')).toHaveText('Mael Wyss · Vogelhaus bauen · 1 WS');
    await todo.click();
    await expect(lukas.getByTestId('review.card.title')).toHaveText('Vorschlag von Mael Wyss');
    await expect(lukas.getByTestId('review.effect.today')).toHaveText('0 WS');
    await expect(lukas.getByTestId('review.effect.with')).toHaveText('1 WS');
    await shot('UJ-15.S23', 'SelfModuleReview', lukas);
    await lukas.getByTestId('review.approve').click();
    await expect(lukas.getByTestId('review.chip.state')).toHaveText('Angenommen');

    // Same states as for a student: after the approval it is in Mael's plan and counts 1 WS, live for Reto.
    await expect(retoPage.getByTestId('self.chip.state')).toHaveText('Angenommen von Lukas Meier');
    await expect(retoPage.getByTestId('self.hours.total')).toHaveText('1');
    const admin = await rawRpc(page.request, server.url);
    const maelId = await studentIds(admin).then((ids) => ids.get('Mael Wyss')!);
    admin.close();
    const rpc = await rawRpc(retoPage.request, server.url);
    try {
      const mael = (
        await firstValueFrom(rpc.transport.request(plans, plans.methods.getPlan, { studentId: maelId, epochId: '' }))
      ).plan!;
      expect(mael.totalTenths).toBe(10);
      expect(mael.selfModules.map((m) => m.fields!.title)).toEqual(['Vogelhaus bauen']);
    } finally {
      rpc.close();
    }

    // Sandra has Mael's week: the self module under Ohne feste Zeit.
    await sandraPage.goto('/');
    await showEpoch2(sandraPage);
    await expect(sandraPage.getByTestId('week.summary')).toHaveText('1 Modul · 1 WS, davon 1 WS ohne feste Zeit');
    await expect(sandraPage.getByTestId('nofixed.title')).toHaveText('Vogelhaus bauen');

    // Reto and Sandra each got the notice of the approval, once; the coach who decided got none.
    const approval = 'Selbstmodul angenommen: Mael, «Vogelhaus bauen».';
    for (const who of [retoPage, sandraPage]) {
      expect((await noticeTexts(who)).filter((t) => t === approval)).toHaveLength(1);
    }
    expect((await noticeTexts(lukas)).filter((t) => t === approval)).toHaveLength(0);
  });

  test('a proposal without a title: the error stands next to the field, nothing is sent and the other fields keep their text @UJ-15.E10', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    await nora.goto('/plan/self-module');
    await fillSelfForm(nora, { title: '', goals: 'Ein Kurzfilm.', commit: 'Check-in am 04.11.', tenths: 20 });
    await nora.getByTestId('self.submit').click();
    await expect(nora.getByText('Gib deinem Selbstmodul einen Titel.')).toBeVisible();
    await expect(nora.getByTestId('self.field.title')).toHaveAttribute('aria-invalid', 'true');
    await expect(nora).toHaveURL(/\/plan\/self-module$/);
    await expect(nora.getByTestId('self.field.goals')).toHaveValue('Ein Kurzfilm.');
    await expect(nora.getByTestId('self.field.commit')).toHaveValue('Check-in am 04.11.');
    await expect(nora.locator('[data-e2e="self.ws.option"][data-ws="20"]')).toHaveAttribute('aria-pressed', 'true');

    await shot('UJ-15.E10', 'SelfModule', nora);

    // Nothing was sent: her plan holds no self module.
    const rpc = await rawRpc(nora.request, server.url);
    try {
      const { plan } = await firstValueFrom(
        rpc.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId: '' }),
      );
      expect(plan!.selfModules).toHaveLength(0);
    } finally {
      rpc.close();
    }

    // With a title the same form is sent.
    await nora.getByTestId('self.field.title').fill('Kurzfilm');
    await expect(nora.getByText('Gib deinem Selbstmodul einen Titel.')).toHaveCount(0);
    await nora.getByTestId('self.submit').click();
    await expect(nora.getByTestId('self.chip.state')).toHaveText('Vorgeschlagen');
  });

  test('Meine Woche on Tuesday 08.12.: the confirmed timetable with the approved self module under Ohne feste Zeit, Handarbeit waiting, Als Nächstes and the closing week @UJ-15.S16 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const admin = await rawRpc(w.office.request, server.url);
    try {
      // The window closes on 09.10. at 18:00 (the draw job is queued when the epoch is saved).
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      // Holzwerkstatt II with its topic and room, Geografie: Alpen G1 in Zimmer 4.
      await describeOffering(
        admin,
        w.world.offerings['holz']!,
        'Holzwerkstatt II',
        { criteria: '', goals: [], info: '' },
        { topic: 'Vogelhaus', room: 'Werkraum' },
      );
      await describeOffering(
        admin,
        w.world.offerings['geo1']!,
        'Geografie: Alpen',
        { criteria: '', goals: [], info: '' },
        { topic: '', room: 'Zimmer 4' },
      );
    } finally {
      admin.close();
    }
    // Nora's plan: Handarbeit as a trial waits for a decision; the self module is proposed and approved; the coach
    // confirms the plan.
    const trial = await rawRpc(w.nora.request, server.url);
    try {
      await firstValueFrom(
        trial.transport.request(plans, plans.methods.enrol, {
          idempotencyKey: crypto.randomUUID(),
          studentId: '',
          offeringId: w.world.offerings['handarbeit']!,
          replaceEnrolmentId: '',
          studentNote: '',
          alternativeOfferingId: '',
          trial: true,
        }),
      );
      await firstValueFrom(
        trial.transport.request(plans, plans.methods.submitPlan, {
          idempotencyKey: crypto.randomUUID(),
          studentId: '',
          epochId: '',
        }),
      );
    } finally {
      trial.close();
    }
    const id = await proposeSelf(w.nora, server, {
      title: 'Solar-Wetterstation',
      goals: 'Eine Wetterstation mit Solarzelle.',
      tenths: 15,
    });
    await decideSelf(w.lukas, server, id, true);
    const coach = await rawRpc(w.lukas.request, server.url);
    try {
      await firstValueFrom(
        coach.transport.request(coachService, coachService.methods.confirmPlan, {
          idempotencyKey: crypto.randomUUID(),
          studentId: w.studentIds.nora,
          epochId: '',
          overrideReason: '',
          note: '',
        }),
      );
    } finally {
      coach.close();
    }

    // The window closes (the places are settled), then Tuesday 2026-12-08, 09:00: Epoch 2 runs. Nora signs in again
    // on the new time and opens her week.
    await windowCloses(server);
    await server.clock.set('2026-12-08T09:00:00+01:00');
    await server.quiesce();
    const nora = await newPage();
    await signInByLink(nora, server, mail, seed.people.nora.email);
    await nora.goto('/');
    await expect(nora.getByTestId('week.over')).toContainText('Epoche 2');
    await expect(nora.getByTestId('week.state')).toHaveText('Bestätigt von Lukas Meier');
    await expect(nora.getByTestId('week.summary')).toHaveText('14 Module · 20,5 WS, davon 1,5 WS ohne feste Zeit');

    // The grid by time window: Holzwerkstatt II (orange) and Theater (neutral) over two windows, Mathematik blue,
    // the Coaching block on Wednesday and Friday, Handarbeit as a trial, the rest free.
    await expect(weekCell(nora, 2, 4).getByTestId('week.cell.title')).toHaveText('Holzwerkstatt II');
    await expect(weekCell(nora, 2, 4).getByTestId('week.cell.slot')).toHaveAttribute('data-colour', '2');
    await expect(weekCell(nora, 2, 4).getByTestId('week.cell.meta')).toContainText('Thema: Vogelhaus');
    await expect(weekCell(nora, 2, 5)).toHaveCount(0);
    await expect(weekCell(nora, 4, 4).getByTestId('week.cell.title')).toHaveText('Theater');
    await expect(weekCell(nora, 4, 4).getByTestId('week.cell.slot')).not.toHaveAttribute('data-colour', /.+/);
    await expect(weekCell(nora, 1, 4).getByTestId('week.cell.slot')).toHaveAttribute('data-colour', '8');
    for (const day of [3, 5]) {
      await expect(weekCell(nora, day, 3).getByTestId('week.cell.fixed')).toHaveText('Coaching');
      await expect(weekCell(nora, day, 3).getByTestId('week.cell.time')).toContainText('11:00–11:45');
    }
    await expect(weekCell(nora, 2, 3).getByTestId('week.cell.title')).toHaveText('Handarbeit');
    await expect(weekCell(nora, 2, 3).getByTestId('week.cell.state')).toContainText('Schnuppern');
    await expect(weekCell(nora, 1, 5).getByTestId('week.cell.free')).toHaveText('Frei');

    // The self module has no fixed time: it is listed under Ohne feste Zeit and holds no window.
    await expect(nora.getByTestId('nofixed.title')).toHaveText('Solar-Wetterstation');
    await expect(nora.getByTestId('week.cell.self')).toHaveCount(0);

    // Als Nächstes: today's modules with time, room and teacher; the closing week is announced.
    await expect(nora.getByTestId('week.next.title')).toHaveText([
      'Geografie: Alpen · G1',
      'Handarbeit',
      'Holzwerkstatt II',
    ]);
    await expect(nora.getByTestId('week.next.time')).toHaveText(['09:45', '11:00', '13:30']);
    await expect(nora.getByTestId('week.next.meta').first()).toContainText('Zimmer 4 · Petra Lang');
    await expect(nora.getByTestId('week.next.meta').last()).toHaveText(
      'Thema: Vogelhaus · bis 15:45 · Werkraum · Lukas Meier',
    );
    await expect(nora.getByTestId('week.closing')).toContainText('Abschlusswoche 14.–18.12.');
    await shot('UJ-15.S16', 'MyWeek', nora);
  });
});

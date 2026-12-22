import { firstValueFrom } from 'rxjs';
import { TeacherServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/teacher';
import { expect, test } from '../../fixtures';
import { LUCA, idOf, offerAll, option, planFor, studentAccepts } from '../../fixtures/behalf';
import { notices, noticeTexts } from '../../fixtures/decide';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-16.S6, S25: the coach enrols a coachee on her behalf (slice 2C.3, feature epochs, boards CoachPlans and
// Planner). The day is the journey's, 2026-10-06. Lukas Meier (UP-04) coaches Luca Bianchi (OS 8), who has
// accepted his invitation and holds no plan. Everyone has a page ("live").

test.describe('UJ-16 the coach enrols on behalf', () => {
  test('Luca has no plan: five picks without a warning, submitted and confirmed; Luca sees it live and is told @UJ-16.S6', async ({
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
    let lucaId: string;
    try {
      await offerAll(admin, [
        { title: 'Zeichnen', teacher: 'Petra Lang', weekday: 1, window: 1 },
        { title: 'Kochen', teacher: 'Petra Lang', weekday: 2, window: 1 },
        { title: 'Schulgarten', teacher: 'Petra Lang', weekday: 3, window: 1 },
        { title: 'Fotografie', teacher: 'Petra Lang', weekday: 4, window: 1 },
        { title: 'Lesecafé', teacher: 'Petra Lang', weekday: 5, window: 1 },
      ]);
      lucaId = await idOf(admin, LUCA.name);
    } finally {
      admin.close();
    }
    const [luca, lukas] = await Promise.all([newPage(), newPage()]);
    await Promise.all([studentAccepts(office, luca, server, mail, LUCA), useSession(lukas, 'lukas')]);
    await luca.goto('/plan');

    // The coach selects Luca (Ohne Plan): the empty state, and the way to enrol for him.
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: LUCA.name }).click();
    await expect(lukas.getByTestId('coach.detail.state')).toHaveText('Ohne Plan');
    await expect(lukas.getByTestId('coach.empty.plan')).toHaveText(
      'Luca hat noch nichts gewählt.Nichts wird automatisch zugeteilt. Plan zusammen im Coaching erstellen oder direkt einschreiben.',
    );
    await shot('UJ-16.S6', 'CoachPlans', lukas);
    await lukas.getByTestId('coach.enrol').click();
    await expect(lukas).toHaveURL(/\/plan\?student=/);
    await expect(lukas.getByTestId('plan.behalf')).toContainText('Plan von Luca Bianchi, bearbeitet durch Lukas Meier');

    // Five picks without a warning, one per weekday; each is marked as entered by him.
    const titles = ['Zeichnen', 'Kochen', 'Schulgarten', 'Fotografie', 'Lesecafé'];
    for (const [i, title] of titles.entries()) {
      const day = i + 1;
      const pick = option(lukas, day, 1, title);
      await pick.click();
      await expect(pick).toHaveAttribute('aria-checked', 'true');
      await expect(pick.getByTestId('plan.option.entered')).toHaveText('eingetragen von Lukas Meier');
    }
    await expect(lukas.getByTestId('plan.ws')).toHaveText('20');
    await shot('UJ-16.S6', 'Planner', lukas);

    // Luca's own planner follows live: the five picks stand in his week.
    for (const [i, title] of titles.entries()) {
      await expect(option(luca, i + 1, 1, title)).toHaveAttribute('aria-checked', 'true');
    }

    // He submits the plan for Luca and confirms it in the coaching.
    await lukas.getByTestId('plan.submit').click();
    await expect(lukas.getByTestId('plan.submitted')).toBeVisible();
    await lukas.getByTestId('shell.nav.coachees').click();
    await lukas.getByTestId('coach.row').filter({ hasText: LUCA.name }).click();
    await expect(lukas.getByTestId('coach.detail.state')).toHaveText('Eingereicht');
    await lukas.getByTestId('coach.confirm').click();
    await expect(lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');

    // Luca sees the confirmed plan live and is told what was entered for him and that it is confirmed.
    await expect(luca.getByTestId('plan.confirmedState')).toBeVisible();
    const told = await noticeTexts(luca);
    for (const title of titles) expect(told).toContain(`Lukas Meier hat dich in «${title}» eingeschrieben.`);
    expect(told).toContain('Lukas Meier hat deinen Plan für Epoche 2 eingereicht.');
    expect(told).toContain('Plan bestätigt: Luca, Epoche 2.');
    const plan = await planFor(lukas, server, lucaId);
    expect(plan.enrolments.map((e) => e.enteredByName)).toEqual(Array(5).fill('Lukas Meier'));

    // One audit row for the submission on his behalf (his mother is only invited: no account, no notice yet).
    await office.goto('/audit');
    const submitted = office
      .getByTestId('audit.row')
      .filter({ has: office.getByTestId('audit.action.chip').getByText('Plan im Namen eingereicht') });
    await expect(submitted).toHaveCount(1);
    await expect(submitted.getByTestId('audit.actor')).toHaveText('Lukas Meier');
  });

  test('Luca (OS 8) in Berufswahl (Ab OS 9): the warning before saving, a comment, accepted in the same step @UJ-16.S25', async ({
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
    let lucaId: string;
    try {
      await offerAll(admin, [{ title: 'Berufswahl', teacher: 'Petra Lang', weekday: 3, window: 1, grade: [11, 12] }]);
      lucaId = await idOf(admin, LUCA.name);
    } finally {
      admin.close();
    }
    const [luca, lukas] = await Promise.all([newPage(), newPage()]);
    await Promise.all([studentAccepts(office, luca, server, mail, LUCA), useSession(lukas, 'lukas')]);
    const petraEmail = seed.roster.staff.find((x) => x.name === 'Petra Lang')!.email;
    const petra = await newPage();
    await signIn(petra, server, mail, petraEmail);
    const petrasCard = petra
      .getByTestId('week.cell.slot')
      .filter({ has: petra.getByTestId('week.cell.title').getByText('Berufswahl', { exact: true }) });
    await expect(petrasCard.getByTestId('week.cell.meta')).toContainText('0 Teilnehmende');
    await lukas.goto(`/plan?student=${lucaId}`);
    const pick = option(lukas, 3, 1, 'Berufswahl');
    await pick.click();

    // The rule warning is shown before saving, and a comment is offered; nothing is saved yet.
    await expect(lukas.getByTestId('plan.sheet.warning')).toContainText('Ab OS 9');
    await expect(lukas.getByTestId('plan.sheet.note')).toBeVisible();
    await shot('UJ-16.S25', 'Planner', lukas);
    expect((await planFor(lukas, server, lucaId)).enrolments).toHaveLength(0);
    await lukas.getByTestId('plan.sheet.note').fill('Passt zu seinem Berufswunsch');
    await lukas.getByTestId('plan.sheet.confirm').click();

    // Accepted in one step: CONFIRMED with the warning as a badge, the decider and the comment; never PENDING.
    await expect(pick).toHaveAttribute('aria-checked', 'true');
    await expect(pick.getByTestId('plan.option.decided')).toHaveText(
      'Angenommen von Lukas Meier: «Passt zu seinem Berufswunsch»',
    );
    const plan = await planFor(lukas, server, lucaId);
    expect(plan.enrolments.map((e) => [e.status, e.warnings, e.decidedByName, e.decisionComment])).toEqual([
      [3, ['RULE_GRADE'], 'Lukas Meier', 'Passt zu seinem Berufswunsch'],
    ]);
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: LUCA.name }).click();
    await shot('UJ-16.S25', 'CoachPlans', lukas);

    // Luca is told who enrolled him.
    await luca.goto('/plan');
    await expect(option(luca, 3, 1, 'Berufswahl')).toHaveAttribute('aria-checked', 'true');
    expect(await noticeTexts(luca)).toContain('Lukas Meier hat dich in «Berufswahl» eingeschrieben.');

    // Petra Lang, the offering's teacher, sees him on her list live (her week shows one participant without a
    // reload) and has a notice (the neutral email).
    await expect(petrasCard.getByTestId('week.cell.meta')).toContainText('1 Teilnehmende');
    const teacher = await rawRpc(petra.request, server.url);
    try {
      const listed = await firstValueFrom(
        teacher.transport.request(TeacherServiceDefinition, TeacherServiceDefinition.methods.getTeacherOffering, {
          offeringId: plan.enrolments[0]!.offeringId,
          withPool: false,
        }),
      );
      expect(listed.readOnly).toBe(false);
      expect(listed.participants.map((p) => p.name)).toEqual([LUCA.name]);
    } finally {
      teacher.close();
    }
    // The email is a job: it is sent when the due jobs have run. The offering's own notice (Petra was added as its
    // teacher when it was released) is a second, older mail; the notice of this enrolment is exactly one.
    await server.quiesce();
    const told = (await notices(mail, petraEmail)).filter((m) => m.text.includes('Einschreibung durch die Schule'));
    expect(told).toHaveLength(1);
  });
});

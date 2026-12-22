import { expect, test } from '../../fixtures';
import { option, showDay } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { JONAS, NORA, coachWorld } from '../../fixtures/coach';
import { saveCoaching } from '../../fixtures/coaching';
import {
  AFTER_PERIOD,
  DENIED,
  IN_PERIOD,
  PETRA,
  appointPetra,
  confirmPlan,
  enrolFor,
  noticeWhat,
} from '../../fixtures/deputy';
import { gridId } from '../../fixtures/grids';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { unlockAudit } from '../../fixtures/unlock';

// UJ-16.S35, E29: the coach's deputy acts on a coachee's confirmed plan in her period and has no right after it (slice
// 2D.19, feature epochs, boards TeacherWeek and CoachPlans; REQ-CUST-GOV-030). Petra Lang stands in for Lukas Meier from
// 02.11. to 13.11.2026; on 05.11. Epoch 2 runs and its window is closed. Nora's plan is confirmed by Lukas Meier, Jonas
// Flury's is submitted. *Bewegung und Entspannung* (Mon W5, 1 WS, no maximum) is Daniel Ryser's.

const daniel = seed.roster.staff.find((s) => s.name === 'Daniel Ryser')!;
const MODULE = 'Bewegung und Entspannung';
/** Petra Lang's own coachees. */
const OWN = seed.roster.students.filter((s) => s.coach === 'Petra Lang').length;
const COMMENT = 'Wunsch von Nora, Lukas ist im Lager';

/** The world of UJ-16.S35 on 05.11.2026: the plans, the deputy appointed on 06.10. */
async function deputyWorld(...args: Parameters<typeof coachWorld>) {
  const w = await coachWorld(...args);
  await withRpc(w.lukas, args[0], async (rpc) => {
    expect(await confirmPlan(rpc, w.studentIds.nora)).toBe('ok');
  });
  const andrea = await args[2]();
  await useSession(andrea, 'andrea');
  await withRpc(andrea, args[0], appointPetra);
  await args[0].clock.set(IN_PERIOD);
  await args[0].quiesce();
  const petra = await args[2]();
  // A month later the sign-ins of 06.10. have expired: Nora and her mother sign in again.
  await Promise.all([
    signIn(petra, args[0], args[1], PETRA.email),
    signInByLink(w.nora, args[0], args[1], NORA.email),
    w.mirjam ? signIn(w.mirjam, args[0], args[1], seed.people.mirjam.email) : Promise.resolve(),
  ]);
  return { ...w, petra };
}

test.describe('UJ-16 the coach deputy', () => {
  test('Petra Lang confirms nothing yet, sees his coachees and enrols Nora after the window: confirmed, the plan stays Bestätigt @UJ-16.S35 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await deputyWorld(server, mail, newPage, { search: true, mirjam: true });
    const teacher = await newPage();
    await signIn(teacher, server, mail, daniel.email);
    const epoch = w.world.epoch;

    // Start: Plan bestätigen: Jonas Flury, Vertretung für Lukas Meier.
    await w.petra.goto('/');
    const todo = w.petra.getByTestId('week.todo.deputy');
    await expect(todo.getByTestId('week.todo.title')).toHaveText(`Plan bestätigen: ${JONAS.name}`);
    await expect(todo.getByTestId('week.todo.sub')).toHaveText('Vertretung für Lukas Meier');
    await shot('UJ-16.S35', 'TeacherWeek', w.petra);

    // Coachees: her own, and his ten under *In Stellvertretung für Lukas Meier · bis 13.11.2026* with their plan states.
    await todo.click();
    await expect(w.petra).toHaveURL(/\/coachees/);
    await w.petra.goto(`/coachees?epoch=${epoch}`);
    const section = w.petra.getByTestId('coach.deputy');
    await expect(section.getByTestId('coach.deputy.title')).toHaveText(
      'In Stellvertretung für Lukas Meier · bis 13.11.2026',
    );
    await expect(section.getByTestId('coach.row')).toHaveCount(10);
    await expect(
      section.getByTestId('coach.row').filter({ hasText: NORA.name }).getByTestId('coach.row.state'),
    ).toHaveText('Bestätigt');
    await expect(
      section.getByTestId('coach.row').filter({ hasText: JONAS.name }).getByTestId('coach.row.state'),
    ).toHaveText('Eingereicht');
    // Her own coachees stay listed above it.
    await expect(w.petra.getByTestId('coach.row')).toHaveCount(10 + OWN);
    await expect(w.petra.getByTestId('coach.row').filter({ hasText: 'Noah Stucki' })).toHaveCount(1);
    await expect(section.getByTestId('coach.row').filter({ hasText: 'Noah Stucki' })).toHaveCount(0);
    await shot('UJ-16.S35', 'CoachPlans', w.petra);

    // As the coach she sets Jonas Flury's target band 22–24.
    await section.getByTestId('coach.row').filter({ hasText: JONAS.name }).click();
    await expect(w.petra.getByTestId('coach.detail.state')).toHaveText('Eingereicht');
    await w.petra.getByTestId('coach.band').nth(1).click();
    await expect(w.petra.getByTestId('coach.band').nth(1)).toHaveAttribute('aria-pressed', 'true');
    await w.petra.goto(`/coachees?epoch=${epoch}`);
    await expect(
      w.petra.getByTestId('coach.deputy').getByTestId('coach.row').filter({ hasText: JONAS.name }),
    ).toContainText('Ziel 22–24');
    // The coach is told of the band as when another person acts.
    await server.quiesce();
    expect((await noticeWhat(w.lukas)).some((t) => t.includes('22–24'))).toBe(true);
    const [mirjamBefore, lukasBefore, teacherBefore] = [
      (await noticeWhat(w.mirjam!)).length,
      (await noticeWhat(w.lukas)).length,
      (await noticeWhat(teacher)).length,
    ];

    // Nora's plan with the coach's actions; *Für Nora einschreiben* in Epoch 2.
    await w.petra.getByTestId('coach.deputy').getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    await expect(w.petra.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await expect(w.petra.getByTestId('coach.send')).toBeVisible();
    await w.petra.getByTestId('coach.enrol').click();
    await expect(w.petra).toHaveURL(/\/plan\?student=.*epoch=/);
    await showDay(w.petra, 1);
    const pick = option(w.petra, 1, 5, MODULE);
    await pick.click();
    // The warning before saving, and the comment.
    await expect(w.petra.getByTestId('plan.sheet.warning')).toContainText('Einschreibefenster geschlossen');
    await w.petra.getByTestId('plan.sheet.note').fill(COMMENT);
    await w.petra.getByTestId('plan.sheet.confirm').click();
    await expect(pick).toHaveAttribute('aria-checked', 'true');
    await expect(pick.getByTestId('plan.option.entered')).toHaveText('eingetragen von Petra Lang');
    await expect(pick.getByTestId('plan.option.decided')).toHaveText(`Angenommen von Petra Lang: «${COMMENT}»`);

    // Nora's plan stays Bestätigt.
    await w.petra.goto(`/coachees?epoch=${epoch}`);
    await expect(
      w.petra
        .getByTestId('coach.deputy')
        .getByTestId('coach.row')
        .filter({ hasText: NORA.name })
        .getByTestId('coach.row.state'),
    ).toHaveText('Bestätigt');

    // Nora, her mother, Lukas Meier and the offering's teacher are told (by Petra Lang); one audit row.
    await server.quiesce();
    expect(await noticeWhat(w.nora)).toContain(`Petra Lang hat dich in «${MODULE}» eingeschrieben.`);
    for (const [page, before] of [
      [w.mirjam!, mirjamBefore],
      [w.lukas, lukasBefore],
      [teacher, teacherBefore],
    ] as const) {
      const told = await noticeWhat(page);
      expect(told).toHaveLength(before + 1);
      expect(told[0]).toContain(`«${MODULE}»`);
      await expect(page.getByTestId('notifications.entry.by').first()).toContainText('Petra Lang');
    }
    const rows = await unlockAudit(w.office, server, 'ENROLLED_ON_BEHALF');
    expect(rows).toEqual([` → ${MODULE}`]);

    // One coaching appointment for two of his coachees; not together with a coachee of her own.
    await withRpc(w.office, server, async (rpc) =>
      saveCoaching(rpc, {
        gridId: await gridId(rpc, seed.grids.defaultName),
        enabled: true,
        windowIds: [],
        maxPerWeek: 0,
        notifyGuardians: false,
      }),
    );
    await w.petra.goto(`/coachees?epoch=${epoch}`);
    await w.petra.getByTestId('coach.select').click();
    const box = (name: string) =>
      w.petra
        .getByTestId('coach.select.row')
        .filter({ has: w.petra.getByTestId('coach.select.name').getByText(name, { exact: true }) })
        .getByTestId('coach.select.box');
    for (const name of [NORA.name, JONAS.name, 'Noah Stucki']) await box(name).check();
    await expect(w.petra.getByTestId('coach.select.coaches')).toHaveText(
      'Die ausgewählten Coachees haben verschiedene Coaches.',
    );
    await expect(w.petra.getByTestId('coach.select.coaching')).toHaveCount(0);
    await box('Noah Stucki').uncheck();
    await w.petra.getByTestId('coach.select.coaching').click();
    await w.petra.getByTestId('coaching.form.weekday').selectOption({ label: 'Freitag' });
    await w.petra.getByTestId('coaching.form.window').selectOption({ label: 'Eigene Zeit' });
    await w.petra.getByTestId('coaching.form.start').fill('12:10');
    await w.petra.getByTestId('coaching.form.end').fill('12:30');
    await w.petra.getByTestId('coaching.form.repeat').selectOption({ label: 'wöchentlich' });
    await w.petra.getByTestId('coaching.form.first').fill('2026-11-06');
    await shot('UJ-16.S35', 'CoachPlans', w.petra);
    await w.petra.getByTestId('coaching.form.save').click();
    await expect(w.petra.getByTestId('coach.coachingMany')).toHaveCount(0);
    await w.petra.getByTestId('coach.deputy').getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    await expect(w.petra.getByTestId('coaching.item.text')).toContainText('Coaching · Lukas Meier · Fr 12:10–12:30');
  });

  test('on Monday 16.11. the section is gone, Nora’s plan is read-only with the entry, ConfirmPlan and Enrol are refused @UJ-16.E29', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await deputyWorld(server, mail, newPage, { search: true });
    const epoch = w.world.epoch;
    const bewegung = w.world.offerings['bewegung']!;
    const robotik = w.world.offerings['robotik']!;
    // In the period she enrols Nora (UJ-16.S35).
    await withRpc(w.petra, server, async (rpc) => {
      expect(await enrolFor(rpc, w.studentIds.nora, bewegung)).toBe('ok');
    });
    const lukasBefore = (await noticeWhat(w.lukas)).length;

    await server.clock.set(AFTER_PERIOD);
    await server.quiesce();
    // Her sign-in of 05.11. has expired.
    await signIn(w.petra, server, mail, PETRA.email);
    await w.petra.goto(`/coachees?epoch=${epoch}`);
    await expect(w.petra.getByTestId('coach.row').first()).toBeVisible();
    await expect(w.petra.getByTestId('coach.deputy')).toHaveCount(0);

    // Wochenplan ansehen: Nora's plan, read-only as every teacher reads it, with the entry by Petra Lang.
    await w.petra.goto('/');
    await w.petra.getByTestId('week.find.input').fill(NORA.lastName);
    await w.petra.getByTestId('week.find.hit').filter({ hasText: NORA.name }).click();
    await expect(w.petra.getByTestId('coach.detail')).toBeVisible();
    await w.petra.getByTestId('coach.epoch').selectOption(epoch);
    const slot = w.petra
      .getByTestId('coach.cell.slot')
      .filter({ has: w.petra.getByTestId('coach.cell.title').getByText(MODULE, { exact: true }) });
    await expect(slot.getByTestId('coach.cell.entered')).toHaveText('eingetragen von Petra Lang');
    await expect(w.petra.getByTestId('coach.confirm')).toHaveCount(0);
    await expect(w.petra.getByTestId('coach.send')).toHaveCount(0);
    await expect(w.petra.getByTestId('coach.enrol')).toHaveCount(0);
    await shot('UJ-16.E29', 'CoachPlans', w.petra);

    await withRpc(w.petra, server, async (rpc) => {
      expect(await confirmPlan(rpc, w.studentIds.jonas, epoch)).toBe(DENIED);
      expect(await enrolFor(rpc, w.studentIds.nora, robotik)).toBe(DENIED);
    });
    // Nobody was told when the period ended.
    expect(await noticeWhat(w.lukas)).toHaveLength(lukasBefore);
  });
});

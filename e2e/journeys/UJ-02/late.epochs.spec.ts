import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import { card, noticeTexts, notices } from '../../fixtures/decide';
import { loginStudents } from '../../fixtures/enrol-admin';
import { signIn } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { enrolAllFor, showEpoch2, studentIds, weekCell } from '../../fixtures/week';

// UJ-02.E6: a place asked for after the enrolment window closed (slice 2C.4, feature epochs, boards
// OfferingInfo, CoachPlans and MyWeek). Handarbeit (Tue W3, max. 10) has 8 confirmed students after the
// draw at 2026-10-09 18:00; one minute later Nora enrols anyway: the warning, PENDING, her coach accepts.

const ruth = seed.roster.staff.find((s) => s.name === 'Ruth Ammann')!;

test.describe('UJ-02 a late enrolment', () => {
  test('Nora enrols in Handarbeit after the window closed: wartet auf Entscheid, then accepted, 9 of 10 @UJ-02.E6', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const handarbeit = w.world.offerings['handarbeit']!;
    const admin = await rawRpc(w.office.request, server.url);
    try {
      // The window closes on Fri 09.10. at 18:00; eight other students asked for a place before.
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      const ids = await studentIds(admin);
      await enrolAllFor(
        admin,
        loginStudents()
          .filter((s) => s.name !== NORA.name)
          .slice(0, 8)
          .map((s) => [ids.get(s.name)!, handarbeit] as const),
      );
    } finally {
      admin.close();
    }
    await server.clock.set('2026-10-09T18:00:00+02:00');
    await server.quiesce();
    await server.clock.set('2026-10-09T18:01:00+02:00');
    await server.quiesce();
    const teacher = await newPage();
    await signIn(teacher, server, mail, ruth.email);
    await teacher.goto(`/modules/offering/${handarbeit}`);
    await expect(teacher.getByTestId('tm.places')).toHaveText('8 von 10');
    await w.lukas.goto('/');

    // Nora's page of the offering warns before the tap.
    await w.nora.goto(`/plan/offerings/${handarbeit}`);
    await expect(w.nora.getByTestId('info.warning')).toHaveText(['Einschreibefenster geschlossen']);
    await expect(w.nora.getByTestId('info.act')).toHaveText('Trotzdem einschreiben');
    await shot('UJ-02.E6', 'OfferingInfo', w.nora);
    await w.nora.getByTestId('info.act').click();
    await w.nora.getByTestId('plan.sheet.confirm').click();
    await expect(w.nora.getByTestId('info.state')).toHaveText('Wartet auf Entscheid');

    // In her week it waits for a decision; Lukas and the offering's teacher see it live.
    await w.nora.goto('/');
    await showEpoch2(w.nora);
    await expect(weekCell(w.nora, 2, 3).getByTestId('week.cell.title')).toHaveText('Handarbeit');
    await expect(weekCell(w.nora, 2, 3).getByTestId('week.cell.state')).toHaveText('wartet auf Entscheid');
    await expect(w.nora.getByTestId('week.open.chip')).toHaveText(['Wartet auf Entscheid']);
    await shot('UJ-02.E6', 'MyWeek', w.nora);
    await expect(card(w.lukas, NORA.name)).toHaveCount(1);
    await expect(card(teacher, NORA.name)).toHaveCount(1);
    await shot('UJ-02.E6', 'CoachPlans', w.lukas);

    // Lukas accepts as her coach: a place is free, so she is confirmed, 9 of 10.
    await card(w.lukas, NORA.name).getByTestId('decide.accept').click();
    await expect(weekCell(w.nora, 2, 3).getByTestId('week.cell.state')).toHaveCount(0);
    await expect(w.nora.getByTestId('week.open')).toHaveCount(0);
    await expect(weekCell(w.nora, 2, 3).getByTestId('week.cell.title')).toHaveText('Handarbeit');
    await expect(teacher.getByTestId('tm.places')).toHaveText('9 von 10');
    await expect(card(teacher, NORA.name)).toHaveCount(0);

    // Nora and her mother have the notice, and the neutral email.
    const text = `Einschreibung angenommen: ${NORA.firstName} in «Handarbeit».`;
    expect(await noticeTexts(w.nora)).toContainEqual(expect.stringContaining('Handarbeit'));
    expect(await noticeTexts(w.mirjam!)).toContain(text);
    await server.quiesce();
    expect(await notices(mail, seed.people.mirjam.email)).not.toHaveLength(0);
  });
});

import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import { notices } from '../../fixtures/decide';
import { loginStudents, windowCloses } from '../../fixtures/enrol-admin';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { enrolAllFor, showEpoch2, studentIds, weekCell } from '../../fixtures/week';

// UJ-02.S10: the coach writes a note and confirms the plan; *Meine Woche* (slice 2C.10, feature epochs, boards CoachPlans and
// MyWeek). Nora (19 WS, submitted) and ten other students asked for a place in Holzwerkstatt II (max. 12); the
// window closes on 09.10. at 18:00 and all 11 fit, so all 11 are confirmed. Her coach Lukas Meier confirms her plan; her
// mother Mirjam has Nora's week open. The day is the journey's, 2026-10-06.

test.describe('UJ-02 the coach confirms the plan', () => {
  test('Bestätigt von Lukas Meier, Meine Woche by time window live, Holzwerkstatt II over Tue W4–W5, both get Plan bestätigt, 11 participants @UJ-02.S10 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const holz = w.world.offerings['holz']!;
    const admin = await rawRpc(w.office.request, server.url);
    try {
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      const ids = await studentIds(admin);
      await enrolAllFor(
        admin,
        loginStudents()
          .slice(0, 10)
          .map((s) => [ids.get(s.name)!, holz] as const),
      );
    } finally {
      admin.close();
    }
    await windowCloses(server);
    // The sessions of the pages renew themselves on the new time.
    await Promise.all([w.nora.goto('/'), w.lukas.goto('/coachees'), w.mirjam!.goto('/')]);
    await w.mirjam!.getByTestId('week.child').filter({ hasText: NORA.firstName }).click();
    await showEpoch2(w.nora);
    await showEpoch2(w.mirjam!);
    await expect(w.nora.getByTestId('week.state')).toHaveText('Eingereicht');
    const before = {
      nora: (await notices(mail, seed.people.nora.email)).length,
      mirjam: (await notices(mail, seed.people.mirjam.email)).length,
    };

    // The coach opens the submitted plan and confirms it.
    await w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Eingereicht');
    const note = 'Gut geplant. Magst du am Dienstag um 11:00 noch Lernzeit nehmen?';
    await w.lukas.getByTestId('coach.note').fill(note);
    await w.lukas.getByTestId('coach.confirm').click();
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await shot('UJ-02.S10', 'CoachPlans', w.lukas);

    // Nora and her mother see the confirmed week live; Holzwerkstatt II fills Tue W4 and W5 and is confirmed.
    for (const who of [w.nora, w.mirjam!]) {
      await expect(who.getByTestId('week.state')).toHaveText('Bestätigt von Lukas Meier');
      await expect(weekCell(who, 2, 4).getByTestId('week.cell.title')).toHaveText('Holzwerkstatt II');
      await expect(weekCell(who, 2, 4).getByTestId('week.cell.state')).toHaveCount(0);
      await expect(weekCell(who, 2, 5)).toHaveCount(0);
      await expect(weekCell(who, 1, 4).getByTestId('week.cell.title')).toHaveText('Mathematik: Prozentrechnen');
    }
    await shot('UJ-02.S10', 'MyWeek', w.nora);
    await shot('UJ-02.S10', 'MyWeek', w.mirjam!);

    // Nora sees the note in her planner next to the confirmed state.
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.confirmed.note')).toHaveText(`Lukas Meier: «${note}»`);

    // Her mother's notification list carries the note too.
    await w.mirjam!.goto('/notifications');
    await expect(w.mirjam!.getByTestId('notifications.entry.what').first()).toContainText(note);

    // Both get the neutral email; the participant list of Holzwerkstatt II shows 11.
    await server.quiesce();
    expect((await notices(mail, seed.people.nora.email)).length).toBe(before.nora + 1);
    expect((await notices(mail, seed.people.mirjam.email)).length).toBe(before.mirjam + 1);
    // The newest email of both is the one about the plan, and it names neither module nor note.
    for (const who of [seed.people.nora.email, seed.people.mirjam.email]) {
      const newest = (await notices(mail, who))[0]!;
      expect(newest.text).toContain('Epochenplan');
      expect(newest.text).not.toContain(note);
      expect(newest.text).not.toContain('Holzwerkstatt II');
    }
    await w.lukas.goto(`/modules/offering/${holz}`);
    await expect(w.lukas.getByTestId('tm.places')).toHaveText('11 von 12');
    await expect(w.lukas.getByTestId('tm.participant')).toHaveCount(11);
  });
});

import { expect, test } from '../../fixtures';
import { NORA, coachWorld, submit } from '../../fixtures/coach';
import { card, enrolWithNote } from '../../fixtures/decide';
import { signIn, simonEmail } from '../../fixtures/login';
import { showEpoch2, weekCell } from '../../fixtures/week';

// UJ-16.E10: a plan is confirmed while an enrolment still waits (slice 2C.10, feature epochs, boards CoachPlans
// and MyWeek). Nora (19 WS, submitted) enrolled in Mathematik: Gleichungen (Mon W5, rule *Nur nach Absprache*);
// Lukas Meier coaches her, Simon Hunziker teaches the module. The day is the journey's, 2026-10-06.

test.describe('UJ-16 confirming a plan with a pending enrolment', () => {
  test('the plan is confirmed, the pending enrolment stays listed for both and shows in Meine Woche as wartet auf Entscheid @UJ-16.E10', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { search: true });
    const simon = await newPage();
    await signIn(simon, server, mail, simonEmail());
    await enrolWithNote(w.nora, server, w.world.offerings['gleichungen']!, 'Ich habe mit Herrn Hunziker gesprochen.');
    // Her change returned the plan to a draft; she submits it again.
    await submit(w.nora, server);
    await w.nora.goto('/');
    await showEpoch2(w.nora);
    await expect(w.nora.getByTestId('week.state')).toHaveText('Eingereicht');

    // Lukas confirms with the enrolment still pending.
    await w.lukas.goto('/coachees');
    await w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    await expect(card(w.lukas, NORA.name)).toHaveCount(1);
    await w.lukas.getByTestId('coach.confirm').click();
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await expect(card(w.lukas, NORA.name)).toHaveCount(1);
    await shot('UJ-16.E10', 'CoachPlans', w.lukas);

    // The pending enrolment stays listed for him and for Simon Hunziker.
    await expect(card(simon, NORA.name)).toHaveCount(1);
    await expect(card(w.lukas, NORA.name).getByTestId('decide.state')).toHaveText('Wartet auf Entscheid');

    // Nora's week: the plan is confirmed, the choice waits for a decision.
    await expect(w.nora.getByTestId('week.state')).toHaveText('Bestätigt von Lukas Meier');
    await expect(weekCell(w.nora, 1, 5).getByTestId('week.cell.title')).toHaveText('Mathematik: Gleichungen');
    await expect(weekCell(w.nora, 1, 5).getByTestId('week.cell.state')).toHaveText('wartet auf Entscheid');
    await expect(w.nora.getByTestId('week.open.chip')).toHaveText(['Platz angefragt', 'Wartet auf Entscheid']);
    await shot('UJ-16.E10', 'MyWeek', w.nora);
  });
});

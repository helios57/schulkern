import { LUCA, studentAccepts } from '../../fixtures/behalf';
import { NORA, coachWorld } from '../../fixtures/coach';
import { windowCloses } from '../../fixtures/enrol-admin';
import { rawRpc } from '../../fixtures/rpc';
import { moveWindow } from '../../fixtures/warnings';
import { expect, test } from '../../fixtures';

// UJ-02.S5: who has no confirmed plan at window close (slice 2C.5, feature epochs, boards Enrolments and CoachPlans). At the close of the
// window (Fri 09.10. 18:00) Nora and Jonas have submitted their plan, Luca Bianchi has an account, and nobody else holds a plan.
// Lukas Meier (UP-04) coaches Nora, Jonas and Luca.

test.describe('UJ-02 who has no confirmed plan at window close', () => {
  test('the overview counts them, each is on the list of the coach, and nothing is assigned or sent @UJ-02.S5', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const luca = await newPage();
    await studentAccepts(w.office, luca, server, mail, LUCA);
    const admin = await rawRpc(w.office.request, server.url);
    try {
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
    } finally {
      admin.close();
    }
    await windowCloses(server);

    // The overview: two submitted plans, the others have none; nothing is sent from here.
    await server.quiesce();
    const mails = await mail.recipients();
    await w.office.goto(`/modules/enrolments?epoch=${w.world.epoch}`);
    const students = Number((await w.office.getByTestId('enrolments.students').innerText()).split(' ')[0]);
    const without = students - 2;
    await expect(w.office.getByTestId('enrolments.tile.submitted').getByTestId('enrolments.tile.value')).toHaveText(
      '2',
    );
    await expect(w.office.getByTestId('enrolments.tile.without').getByTestId('enrolments.tile.value')).toHaveText(
      String(without),
    );
    await expect(w.office.getByTestId('enrolments.unassigned')).toHaveText(
      'Nichts wird automatisch zugeteilt. Wer bei Fensterschluss keinen bestätigten Plan hat, erscheint auf der Liste des Coachs.',
    );
    await shot('UJ-02.S5', 'Enrolments', w.office);

    // Every one of them is on their coach's list; nothing was assigned: Luca still has no plan, Nora's is submitted.
    await w.lukas.goto('/coachees');
    await expect(w.lukas.getByTestId('coach.count.sub')).toHaveText('2 eingereicht');
    await expect(w.lukas.getByTestId('coach.count.none')).toHaveText('8 ohne Plan');
    const row = (name: string) =>
      w.lukas
        .getByTestId('coach.row')
        .filter({ has: w.lukas.getByTestId('coach.row.name').getByText(name, { exact: true }) });
    await expect(row(LUCA.name).getByTestId('coach.row.state')).toHaveText('Ohne Plan');
    await expect(row(NORA.name).getByTestId('coach.row.state')).toHaveText('Eingereicht');
    await shot('UJ-02.S5', 'CoachPlans', w.lukas);
    await server.quiesce();
    expect(await mail.recipients()).toEqual(mails);
  });
});

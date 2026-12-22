import type { Mail } from '../../fixtures/mail';
import { NORA, JONAS, coachWorld } from '../../fixtures/coach';
import { LUCA, studentAccepts } from '../../fixtures/behalf';
import { windowCloses } from '../../fixtures/enrol-admin';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { expect, test } from '../../fixtures';

// UJ-02.S5: the school admin reminds the students without a plan (slice 2C.5, feature epochs, boards Enrolments
// and CoachPlans). At the close of the window (Fri 09.10. 18:00) Nora and Jonas have submitted their plan, Luca
// Bianchi has an account and a guardian, Ben Aeschlimann and Lia Bachmann have none (their guardians act for them),
// and nobody else holds a plan. Lukas Meier (UP-04) coaches Nora, Jonas and Luca.

/** The neutral reminders a person got: the topic of the email is the only thing it says. */
const reminders = async (mail: Mail, email: string) =>
  (await mail.to(email)).filter((m) => m.text.includes('Mitteilung für dich: Erinnerung zum Epochenplan.'));

const guardianOf = (child: string) => seed.roster.guardians.filter((g) => g.children.split(', ').includes(child));

test.describe('UJ-02 who has no confirmed plan at window close', () => {
  test('Erinnerung an die ohne Plan: neutral emails to Luca and the guardians of Ben and Lia, none to the guardian without an account, a notice to Lukas, nothing assigned @UJ-02.S5', async ({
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

    // The overview: two submitted plans, the others have none; the button names how many a reminder reaches (one has no account and no guardian with one).
    await w.office.goto(`/modules/enrolments?epoch=${w.world.epoch}`);
    const students = Number((await w.office.getByTestId('enrolments.students').innerText()).split(' ')[0]);
    const without = students - 2;
    await expect(w.office.getByTestId('enrolments.tile.submitted').getByTestId('enrolments.tile.value')).toHaveText(
      '2',
    );
    await expect(w.office.getByTestId('enrolments.tile.without').getByTestId('enrolments.tile.value')).toHaveText(
      String(without),
    );
    await expect(w.office.getByTestId('enrolments.remind')).toHaveText(`Erinnerung an ${without - 1} ohne Plan`);
    await expect(w.office.getByTestId('enrolments.remind.status')).toContainText('Nichts wird automatisch zugeteilt.');
    await shot('UJ-02.S5', 'Enrolments', w.office);

    // The secretary reads the same overview and has no reminder button.
    const secretary = await newPage();
    await useSession(secretary, 'andrea');
    await secretary.goto(`/modules/enrolments?epoch=${w.world.epoch}`);
    await expect(secretary.getByTestId('enrolments.students')).toBeVisible();
    await expect(secretary.getByTestId('enrolments.remind')).toHaveCount(0);

    // One click sends once, however fast it is repeated; the overview notes when, counting the students
    // somebody could be told about (one of them has no account and no guardian with one).
    await w.office.getByTestId('enrolments.remind').dblclick();
    await expect(w.office.getByTestId('enrolments.remind.status')).toHaveText(
      `Neutrale Erinnerung an ${without - 1} Lernende gesendet, 09.10.2026, 18:00. Coaches mit eingereichten Plänen informiert: 1.`,
    );
    // Sent: the button stays off while the figures are the same.
    await expect(w.office.getByTestId('enrolments.remind')).toBeDisabled();
    await shot('UJ-02.S5', 'Enrolments', w.office);
    await server.quiesce();

    // Luca and the guardians of Ben and Lia each got one neutral email: no child, no module.
    const ben = guardianOf('Ben Aeschlimann');
    const lia = guardianOf('Lia Bachmann');
    const carla = guardianOf('Luca Bianchi');
    expect(carla.map((g) => g.name)).toEqual(['Carla Bianchi']);
    // Luca's guardian was never invited, so nothing reaches her.
    for (const g of carla) expect(await reminders(mail, g.email), g.email).toHaveLength(0);
    expect(ben.length + lia.length).toBeGreaterThan(1);
    const asked: [string, string[]][] = [
      [LUCA.email, ['Bianchi']],
      ...ben.map((g): [string, string[]] => [g.email, ['Ben', 'Aeschlimann']]),
      ...lia.map((g): [string, string[]] => [g.email, ['Lia', 'Bachmann']]),
    ];
    for (const [email, forbidden] of asked) {
      const got = await reminders(mail, email);
      expect(got, email).toHaveLength(1);
      // The greeting names the reader; no child's name and no module follows.
      for (const name of forbidden) expect(got[0]!.text, `${email} ${name}`).not.toContain(name);
    }
    // Her portal notice: the student reads "Dein Plan" (the guardians' wording, with the child's first name, is a Go test of the renderer).
    await luca.goto('/notifications');
    await expect(luca.getByTestId('notifications.entry.what')).toContainText([
      'Dein Plan für Epoche 2 fehlt noch oder ist ein Entwurf. Bitte reiche ihn ein, damit der Coach ihn bestätigen kann.',
    ]);

    // The submitted plans: Lukas is told once that plans wait; Nora, Jonas and the others get no reminder.
    await w.lukas.goto('/notifications');
    await expect(
      w.lukas.getByTestId('notifications.entry.what').filter({ hasText: 'warten auf dich, zum Einschreiben' }),
    ).toHaveText(['Pläne für Epoche 2 warten auf dich, zum Einschreiben oder Bestätigen: 2.']);
    expect(await reminders(mail, seed.people.lukas.email)).toHaveLength(1);
    for (const email of [NORA.email, JONAS.email]) expect(await reminders(mail, email)).toHaveLength(0);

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
  });
});

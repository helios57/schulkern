import { NORA, coachWorld } from '../../fixtures/coach';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { expect, test } from '../../fixtures';

// UJ-17.S26: the dashboard during the enrolment window (slice 2C.5, feature epochs, boards Dashboard and
// Enrolments). The day is the journey's, 2026-10-06; the window of Epoch 2 closes on Fri 09.10. at 18:00. Nora and
// Jonas have submitted their plan (Lukas Meier coaches both), nobody else holds one; no plan is confirmed.

test.describe('UJ-17 the dashboard during the enrolment window', () => {
  test('the row of unconfirmed plans and the epoch card follow a coach’s confirmation live @UJ-17.S26', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const admin = await rawRpc(w.office.request, server.url);
    try {
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
    } finally {
      admin.close();
    }
    const students = seed.roster.students.length;

    // The row: every plan is unconfirmed, two are submitted, the closing time follows.
    await w.office.goto('/overview');
    const row = w.office.getByTestId('people.dashboard.plans');
    await expect(row.getByTestId('people.dashboard.plans.title')).toHaveText(
      `${students} ohne bestätigten Epochenplan`,
    );
    await expect(row.getByTestId('people.dashboard.plans.hint')).toHaveText(
      `2 eingereicht, ${students - 2} ohne Plan · Fenster schliesst Fr, 09.10., 18:00`,
    );
    await expect(w.office.getByTestId('people.dashboard.calm')).toHaveCount(0);

    // The card: the four phases with their dates, the first one now, the confirmed plans.
    const card = w.office.getByTestId('people.dashboard.epoch');
    await expect(card.getByTestId('people.dashboard.epoch.over')).toHaveText('Epoche 2 · 26.10.–18.12.2026');
    await expect(card.getByTestId('people.dashboard.epoch.title')).toHaveText('Einschreibung läuft');
    await expect(card.getByTestId('people.dashboard.epoch.until')).toHaveText('bis Fr, 09.10., 18:00');
    await expect(card.getByTestId('people.dashboard.epoch.phase.name')).toHaveText([
      'Einschreibung',
      'Ziehung für begrenzte Angebote',
      'Epoche läuft',
      'Abschlusswoche',
    ]);
    await expect(card.getByTestId('people.dashboard.epoch.phase.dates')).toHaveText([
      '28.09.–09.10.2026',
      'Fr, 09.10.2026, 18:00',
      '26.10.–18.12.2026',
      '14.–18.12.2026',
    ]);
    await expect(card.getByTestId('people.dashboard.epoch.phase.now')).toHaveCount(1);
    await expect(card.getByTestId('people.dashboard.epoch.phase').first()).toContainText('Jetzt');
    await expect(card.getByTestId('people.dashboard.epoch.confirmed')).toHaveText(`0 von ${students} Plänen bestätigt`);
    // Epoch 1 still runs, in its closing week: the card names it under the epoch being planned.
    await expect(card.getByTestId('people.dashboard.epoch.running')).toHaveText(
      'Epoche 1 (17.08.–09.10.2026) ist in der Abschlusswoche.',
    );
    await shot('UJ-17.S26', 'Dashboard', w.office);

    // The way in leads to the enrolments of the epoch.
    await row.click();
    await expect(w.office.getByTestId('enrolments.title')).toHaveText('Einschreibungen Epoche 2');
    await shot('UJ-17.S26', 'Enrolments', w.office);
    await w.office.goto('/overview');

    // Lukas confirms Nora's plan: the row and the card follow on the open dashboard without a reload.
    await w.lukas.goto('/coachees');
    await w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    await w.lukas.getByTestId('coach.confirm').click();
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await expect(row.getByTestId('people.dashboard.plans.title')).toHaveText(
      `${students - 1} ohne bestätigten Epochenplan`,
    );
    await expect(row.getByTestId('people.dashboard.plans.hint')).toHaveText(
      `1 eingereicht, ${students - 2} ohne Plan · Fenster schliesst Fr, 09.10., 18:00`,
    );
    await expect(card.getByTestId('people.dashboard.epoch.confirmed')).toHaveText(`1 von ${students} Plänen bestätigt`);
  });
});

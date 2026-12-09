import { NORA, coachWorld } from '../../fixtures/coach';
import { expect, test } from '../../fixtures';

// UJ-17.S52: a student's person page with the feature epochs (slice 2C.5, boards PersonDetail and Planner).
// Nora's plan of 13 modules (19 WS) is submitted, her band is 22–24 WS (the coach set it); the day is the
// journey's, 2026-10-06. Without the feature the page shows none of it (UJ-17.S4 in the core-only project).

test.describe('UJ-17 a student’s person page with epochs', () => {
  test('the target band, the state of her plan and the way to the plan with the office’s actions @UJ-17.S52', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    await w.office.getByTestId('shell.nav.people').click();
    await w.office.getByTestId('people.list.search').fill(NORA.lastName);
    await w.office.getByTestId('people.list.name').filter({ hasText: NORA.name }).click();
    await expect(w.office.getByTestId('people.person.plan.target')).toHaveText('22–24 Wochenstunden');
    await expect(w.office.getByTestId('people.person.plan.state')).toHaveText('Epoche 2: eingereicht');
    await expect(w.office.getByTestId('people.person.plan.open')).toHaveText('Epochenplan öffnen');
    await shot('UJ-17.S52', 'PersonDetail', w.office);

    // The state follows the plan: sent back by the coach, it is a draft.
    await w.lukas.goto('/coachees');
    await w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    await w.lukas.getByTestId('coach.note').fill('Bitte noch einmal ansehen.');
    await w.lukas.getByTestId('coach.send').click();
    await expect(w.office.getByTestId('people.person.plan.state')).toHaveText('Epoche 2: Entwurf');

    // The link opens her plan with the office's on-behalf actions.
    await w.office.getByTestId('people.person.plan.open').click();
    await expect(w.office).toHaveURL(/\/plan\?student=/);
    await expect(w.office.getByTestId('plan.behalf')).toContainText(
      `Plan von ${NORA.name}, bearbeitet durch Karin Tobler`,
    );
    // The plan opens on the epoch the person page names.
    await expect(w.office.getByTestId('plan.over')).toContainText('Epoche 2');
    await expect(w.office.getByTestId('plan.ws')).toHaveText('19');
    await shot('UJ-17.S52', 'Planner', w.office);
  });
});

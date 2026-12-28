import { expect, test } from '../../fixtures';
import { offerAll, option, showDay } from '../../fixtures/behalf';
import { signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { guardianAccepts, showEpoch2, weekCell } from '../../fixtures/week';

// UJ-15.S15: a guardian builds the plan of a child without a login (slice 2C.4, feature epochs, boards
// Planner and MyWeek). Reto Wyss picks *Werken* (Thu W4) for Mael and submits; Sandra, in the other
// household, has Mael's week open and sees the plan and its state live. The day is the journey's, 2026-10-06.

const guardian = (name: string) => seed.roster.guardians.find((g) => g.name === name)!;
const reto = guardian('Reto Wyss');
const sandra = guardian('Sandra Wyss');

test.describe('UJ-15 a guardian builds the plan of a child without a login', () => {
  test('Reto picks Werken for Mael and submits; Sandra sees it live; the plan is on the coach’s list @UJ-15.S15', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    try {
      await offerAll(admin, [{ title: 'Werken', teacher: 'Lukas Meier', weekday: 4, window: 4, tenths: 10 }]);
    } finally {
      admin.close();
    }
    const [retoPage, sandraPage, lukas] = await Promise.all([newPage(), newPage(), newPage()]);
    await guardianAccepts(page, retoPage, server, mail, reto);
    await Promise.all([signInByLink(sandraPage, server, mail, sandra.email), useSession(lukas, 'lukas')]);

    // Sandra has Mael's week open: nothing planned yet. Lukas has his coachees open.
    const complaints: string[] = [];
    sandraPage.on('console', (line) => {
      if (line.text().includes('did not load')) complaints.push(line.text());
    });
    await sandraPage.goto('/');
    await expect(sandraPage.getByTestId('week.title')).toHaveText('Woche von Mael');
    await showEpoch2(sandraPage);
    await expect(weekCell(sandraPage, 4, 4).getByTestId('week.cell.free')).toHaveText('Frei');
    await lukas.goto('/coachees');
    const row = lukas.getByTestId('coach.row').filter({ hasText: 'Mael Wyss' });
    await expect(row.getByTestId('coach.row.state')).toHaveCount(0);

    // Reto has the planner of a student, acting for Mael: he picks Werken and submits.
    await retoPage.goto('/plan');
    await expect(retoPage.getByTestId('plan.child')).toHaveText(['Mael']);
    await expect(retoPage.getByTestId('plan.readonly')).toHaveCount(0);
    await showDay(retoPage, 4);
    const werken = option(retoPage, 4, 4, 'Werken');
    await werken.click();
    await expect(werken).toHaveAttribute('aria-checked', 'true');
    await expect(werken.getByTestId('plan.option.chip')).toHaveCount(0);
    await shot('UJ-15.S15', 'Planner', retoPage);
    await retoPage.getByTestId('plan.submit').click();
    await expect(retoPage.getByTestId('plan.state')).toHaveText('Eingereicht');

    // Sandra sees the plan and its state live; the enrolment is confirmed (no state on the block).
    await expect(weekCell(sandraPage, 4, 4).getByTestId('week.cell.title')).toHaveText('Werken');
    await expect(weekCell(sandraPage, 4, 4).getByTestId('week.cell.state')).toHaveCount(0);
    await expect(sandraPage.getByTestId('week.state')).toHaveText('Eingereicht');
    await expect(sandraPage.getByTestId('week.summary')).toHaveText('1 Modul · 1 WS');
    await shot('UJ-15.S15', 'MyWeek', sandraPage);

    // The plan is on the list of Mael's coach.
    await expect(row.getByTestId('coach.row.state')).toHaveText('Eingereicht');
    // Nothing was asked before it was known whose week it is.
    expect(complaints).toEqual([]);
  });
});

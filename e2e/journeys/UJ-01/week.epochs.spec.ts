import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { offerAll } from '../../fixtures/behalf';
import { rawRpc } from '../../fixtures/rpc';
import { JOURNEY_DAY, noraAccepts } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';

// UJ-01.S13: with the feature epochs on, *Start* is *Meine Woche* for a student, a guardian and a teacher
// (slice 2C.4, boards MyWeek and TeacherWeek). The day is the journey's, 2026-10-06. Without the feature
// the same accounts land on the core start pages (UJ-01.S5, S7, S8, run in the project core-only).

const nora = seed.roster.students.find((s) => s.persona === seed.people.nora.persona)!;

test.describe('UJ-01 the start pages with epochs', () => {
  test('Nora, Mirjam and Lukas each start on their week; the navigation has Module and Coachees @UJ-01.S13', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    // Lukas teaches an offering, so his week has a row to open.
    const admin = await rawRpc(page.request, server.url);
    try {
      await offerAll(admin, [{ title: 'Werken', teacher: 'Lukas Meier', weekday: 4, window: 4, tenths: 10 }]);
    } finally {
      admin.close();
    }
    const [noraPage, mirjam, lukas] = await Promise.all([newPage(), newPage(), newPage()]);
    await noraAccepts(page, noraPage, server, mail);
    await Promise.all([signInByLink(mirjam, server, mail, seed.people.mirjam.email), useSession(lukas, 'lukas')]);
    await Promise.all([mirjam.goto('/'), lukas.goto('/')]);

    // The student: her own week, no child switcher; Start and Module in the navigation.
    await expect(noraPage).toHaveURL('/');
    await expect(noraPage.getByTestId('week.title')).toHaveText('Meine Woche');
    await expect(noraPage.getByTestId('week.children')).toHaveCount(0);
    await expect(noraPage.getByTestId('shell.nav.start')).toBeVisible();
    await expect(noraPage.getByTestId('shell.nav.plan')).toContainText('Module');
    await shot('UJ-01.S13', 'MyWeek', noraPage);

    // The guardian: the week of her first child with the child switcher.
    await expect(mirjam.getByTestId('week.title')).toHaveText('Woche von Leo');
    await expect(mirjam.getByTestId('week.child')).toHaveText(['Leo', nora.firstName]);
    await expect(mirjam.getByTestId('week.child').first()).toHaveAttribute('aria-pressed', 'true');
    await expect(mirjam.getByTestId('shell.nav.plan')).toContainText('Module');
    await shot('UJ-01.S13', 'MyWeek', mirjam);

    // The teacher: his week with the to-dos; Module and Coachees in the navigation.
    await expect(lukas.getByTestId('week.title')).toHaveText('Meine Woche');
    await expect(lukas.getByTestId('week.todos')).toBeVisible();
    await expect(lukas.getByTestId('shell.nav.modules')).toContainText('Module');
    await expect(lukas.getByTestId('shell.nav.coachees')).toContainText('Coachees');
    await shot('UJ-01.S13', 'TeacherWeek', lukas);
  });
});

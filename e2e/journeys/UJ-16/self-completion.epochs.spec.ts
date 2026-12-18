import { expect, test } from '../../fixtures';
import { coachWorld } from '../../fixtures/coach';
import { decideSelf, proposeSelf } from '../../fixtures/self';
import { CLOSING_DAY } from '../../fixtures/completions';
import { signIn } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeCount } from '../../fixtures/weekplans';

// UJ-16.S13 (slices 2F.2 and 2F.7, feature epochs, boards SelfModuleReview and Completions): the coach records the completion of an approved self module (slice 2F.2, feature epochs, board SelfModuleReview;
// REQ-CUST-ACAD-018). Norah proposed *Solar-Wetterstation*; her coach Lukas Meier approved it and now records it as Abgeschlossen.

test.describe('UJ-16 the coach records a self module', () => {
  test('Abgeschlossen with a comment shows as recorded by Lukas Meier; Nora and her mother are told and see it in Meine Abschlüsse with 1.5 WS @UJ-16.S13', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const id = await proposeSelf(w.nora, server, { title: 'Solar-Wetterstation', tenths: 15 });
    await decideSelf(w.lukas, server, id, true);
    const before = {
      nora: await noticeCount(w.nora, server),
      mirjam: await noticeCount(w.mirjam!, server),
      lukas: await noticeCount(w.lukas, server),
    };

    await w.lukas.goto(`/coachees/self-modules/${id}`);
    await expect(w.lukas.getByTestId('selfcmp.state')).toHaveText('Offen');
    await w.lukas.getByTestId('selfcmp.yes').click();
    await w.lukas.getByTestId('selfcmp.comment').fill('Mit Freude gebaut.');
    await expect(w.lukas.getByTestId('selfcmp.status')).toHaveText('Änderungen noch nicht gespeichert.');
    await shot('UJ-16.S13', 'SelfModuleReview', w.lukas);
    await w.lukas.getByTestId('selfcmp.save').click();
    await expect(w.lukas.getByTestId('selfcmp.state')).toHaveText('Abgeschlossen');
    await expect(w.lukas.getByTestId('selfcmp.by')).toContainText('Eingetragen von Lukas Meier');
    await expect(w.lukas.getByTestId('selfcmp.status')).toHaveText('Gespeichert.');

    await server.quiesce();
    expect(await noticeCount(w.nora, server)).toBe(before.nora + 1);
    expect(await noticeCount(w.mirjam!, server)).toBe(before.mirjam + 1);
    expect(await noticeCount(w.lukas, server)).toBe(before.lukas);

    // In the closing week Nora and her mother find it in Meine Abschlüsse: 1.5 WS completed, by Lukas Meier.
    await server.clock.set(CLOSING_DAY);
    await server.quiesce();
    for (const [email, child] of [
      [seed.people.nora.email, ''],
      [seed.people.mirjam.email, 'Nora'],
    ] as const) {
      const page = await newPage();
      await signIn(page, server, mail, email);
      await page.goto('/plan/completions');
      if (child) await page.getByTestId('cp.child').filter({ hasText: child }).click();
      const row = page.getByTestId('cp.row').filter({ hasText: 'Solar-Wetterstation' });
      await expect(row).toHaveCount(1);
      await expect(row.getByTestId('cp.row.state')).toHaveText('Abgeschlossen');
      await expect(row.getByTestId('cp.row.ws')).toHaveText('1,5');
      await expect(row.getByTestId('cp.row.comment')).toHaveText('Mit Freude gebaut.');
      await expect(page.locator('[data-tile="2"]').getByTestId('cp.tile.ws')).toHaveText(
        /^1,5 von \d+(,\d)? WS abgeschlossen$/,
      );
      await row.getByTestId('cp.row.open').click();
      await expect(page.getByTestId('cp.sheet.title')).toHaveText('Selbstmodul «Solar-Wetterstation»');
      await expect(page.getByTestId('cp.sheet.state')).toHaveText('Abgeschlossen');
      await expect(page.getByTestId('cp.sheet.by')).toContainText('Lukas Meier');
      await expect(page.getByTestId('cp.sheet.goals')).toHaveCount(0);
      await shot('UJ-16.S13', 'Completions', page);
    }
  });
});

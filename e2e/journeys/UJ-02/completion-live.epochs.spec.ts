import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import { DONE, chooseStatus, closingWeek, enter, recordAllBut } from '../../fixtures/completions';
import { signIn } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { decideSelf, proposeSelf } from '../../fixtures/self';
import { noticeList } from '../../fixtures/unlock';
import { noticeCount } from '../../fixtures/weekplans';

// UJ-02.S7 (slice 2F.3, feature epochs, boards TeacherModule and Completions; REQ-CUST-ACAD-018): in the closing week Lukas Meier
// records Nora's last completion, Holzwerkstatt II, in *Abschluss*; Nora and her mother see it live in *Meine Abschlüsse*, Nora gets the
// one notice of the epoch (slice 2F.10), her mother none yet, and the tile of Epoche 2 reads 19 of 20,5 WS and 13 of 14 modules.

test.describe('UJ-02 the completion appears live for the student and her mother', () => {
  test('Lukas saves Abgeschlossen with 85 % and 90 % in Holzwerkstatt II: Nora and Mirjam see it live, Nora gets the one notice of the epoch and Mirjam none, Epoche 2 reads 19 von 20,5 WS @UJ-02.S7 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const self = await proposeSelf(w.nora, server, { title: 'Solar-Wetterstation', tenths: 15 });
    await decideSelf(w.lukas, server, self, true);
    await closingWeek(server, w.office);

    // Nora and her mother sign in again in the closing week (the sessions of October are over), everything but Holzwerkstatt II is
    // recorded, and they have the page open before the last completion is recorded.
    const nora = await newPage();
    const mirjam = await newPage();
    await signIn(nora, server, mail, seed.people.nora.email);
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await recordAllBut(w, server, 'holz', self);
    await nora.goto('/plan/completions');
    await mirjam.goto(`/plan/completions?student=${w.studentIds.nora}`);
    const first = NORA.name.split(' ')[0]!;
    await expect(mirjam.getByTestId('cp.title')).toHaveText(`Modulabschlüsse von ${first}`);
    for (const page of [nora, mirjam]) {
      const epoch2 = page.locator('[data-tile="2"]');
      await expect(epoch2.getByTestId('cp.tile.ws')).toHaveText('17 von 20,5 WS abgeschlossen');
      await expect(epoch2.getByTestId('cp.tile.modules')).toHaveText('12 von 14 Modulen abgeschlossen');
      const holz = page.getByTestId('cp.row').filter({ hasText: 'Holzwerkstatt II' });
      await expect(holz.getByTestId('cp.row.state')).toHaveText('Offen');
    }
    const before = {
      nora: await noticeCount(nora, server),
      mirjam: await noticeCount(mirjam, server),
      lukas: await noticeCount(w.lukas, server),
    };

    // Lukas Meier opens *Abschluss* of Holzwerkstatt II and records Nora.
    await w.lukas.goto(`/modules/offering/${w.world.offerings['holz']}?tab=completion`);
    const row = w.lukas.getByTestId('cmp.row').filter({ hasText: NORA.name });
    await chooseStatus(row, DONE);
    await row.getByTestId('cmp.sheet').click();
    await enter(row.getByTestId('cmp.tests'), '85');
    await enter(row.getByTestId('cmp.tasks'), '90');
    await enter(row.getByTestId('cmp.comment'), 'Sorgfältig gearbeitet, die Zinken sitzen sauber.');
    await expect(row.getByTestId('cmp.row.saved')).toBeVisible();

    // Without a reload, Nora and her mother see the completion with its percentages and the comment, and the new tiles.
    for (const page of [nora, mirjam]) {
      const holz = page.getByTestId('cp.row').filter({ hasText: 'Holzwerkstatt II' });
      await expect(holz.getByTestId('cp.row.state')).toHaveText('Abgeschlossen');
      await expect(holz.getByTestId('cp.row.percent')).toHaveText('85 % · 90 %');
      await expect(holz.getByTestId('cp.row.comment')).toHaveText('Sorgfältig gearbeitet, die Zinken sitzen sauber.');
      const epoch2 = page.locator('[data-tile="2"]');
      await expect(epoch2.getByTestId('cp.tile.ws')).toHaveText('19 von 20,5 WS abgeschlossen');
      await expect(epoch2.getByTestId('cp.tile.modules')).toHaveText('13 von 14 Modulen abgeschlossen');
      const recht = page.getByTestId('cp.row').filter({ hasText: 'Deutsch: Rechtschreibung' });
      await expect(recht.getByTestId('cp.row.state')).toHaveText('Nicht abgeschlossen');
      await expect(recht.getByTestId('cp.row.percent')).toHaveText('45 % · 60 %');
    }
    await shot('UJ-02.S7', 'TeacherModule', w.lukas);
    await shot('UJ-02.S7', 'Completions', nora);
    await shot('UJ-02.S7', 'Completions', mirjam);

    // This entry completes her epoch: Nora gets the one notice, Lukas, who made it and is her coach, none, and her mother none yet.
    await server.quiesce();
    expect(await noticeCount(nora, server)).toBe(before.nora + 1);
    expect(await noticeCount(mirjam, server)).toBe(before.mirjam);
    expect(await noticeCount(w.lukas, server)).toBe(before.lukas);
    expect((await noticeList(nora))[0]).toBe('Die Abschlüsse der Epoche 2 sind eingetragen.');
  });
});

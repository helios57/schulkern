import { expect, test } from '../../fixtures';
import { coachWorld } from '../../fixtures/coach';
import { decideSelf, proposeSelf } from '../../fixtures/self';
import { noticeCount } from '../../fixtures/weekplans';

// The first half of UJ-16.S13 (its test with the student's own list comes with slice 2F.7): the coach records the completion of an approved self module (slice 2F.2, feature epochs, board SelfModuleReview;
// REQ-CUST-ACAD-018). Norah proposed *Solar-Wetterstation*; her coach Lukas Meier approved it and now records it as Abgeschlossen.

test.describe('UJ-16 the coach records a self module', () => {
  test('Abgeschlossen with a comment shows as recorded by Lukas Meier; Nora and her mother are told', async ({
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
  });
});

import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import { DONE, closingWeek, entry, record } from '../../fixtures/completions';
import { signIn } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { PETRA } from '../../fixtures/weekplans';

// UJ-15.S20 (slice 2F.3, feature epochs, board Completions; REQ-CUST-ACAD-018): *Meine Abschlüsse* with three tiles and the list of
// an epoch; a completion that a teacher saves in *Abschluss* appears live, also *Nicht abgeschlossen* with its percents and comment,
// which counts as enrolled and not as completed. Nora has 13 modules in Epoche 2 (19 WS); her mother switches between her children.

test.describe('UJ-15 Meine Abschlüsse', () => {
  test('three tiles, the list of Epoche 2 and Epoche 1, a Nicht abgeschlossen that appears live and counts as enrolled, and the mother with Leo @UJ-15.S20 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    await closingWeek(server, w.office);
    const nora = await newPage();
    const mirjam = await newPage();
    const petra = await newPage();
    await signIn(nora, server, mail, seed.people.nora.email);
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await signIn(petra, server, mail, PETRA.email);

    await nora.goto('/plan/completions');
    await expect(nora.getByTestId('cp.title')).toHaveText('Meine Abschlüsse');
    const tiles = nora.getByTestId('cp.tile');
    await expect(tiles).toHaveCount(3);
    await expect(tiles.getByTestId('cp.tile.label')).toHaveText(['Epoche 1', 'Epoche 2', 'Schuljahr bisher']);
    // Epoche 1: nothing planned, so every value reads a dash; Epoche 2 and the year: nothing completed of 19 WS in 13 modules.
    await expect(nora.locator('[data-tile="1"]').getByTestId('cp.tile.ws')).toHaveText('–');
    await expect(nora.locator('[data-tile="1"]').getByTestId('cp.tile.modules')).toHaveText('–');
    for (const key of ['2', 'year']) {
      await expect(nora.locator(`[data-tile="${key}"]`).getByTestId('cp.tile.ws')).toHaveText(
        '0 von 19 WS abgeschlossen',
      );
      await expect(nora.locator(`[data-tile="${key}"]`).getByTestId('cp.tile.modules')).toHaveText(
        '0 von 13 Modulen abgeschlossen',
      );
    }
    await expect(nora.getByTestId('cp.list.title')).toHaveText('Epoche 2 · 26.10.–18.12.2026');
    const rows = nora.getByTestId('cp.row');
    await expect(rows).toHaveCount(13);
    const recht = rows.filter({ hasText: 'Deutsch: Rechtschreibung' });
    await expect(recht.getByTestId('cp.row.teachers')).toHaveText('Petra Lang');
    await expect(recht.getByTestId('cp.row.ws')).toHaveText('1,5');
    await expect(recht.getByTestId('cp.row.state')).toHaveText('Offen');
    await expect(recht.getByTestId('cp.row.percent')).toHaveText('–');
    await expect(recht.getByTestId('cp.row.comment')).toHaveText('–');

    // Petra Lang saves *Nicht abgeschlossen* with 45 % and 60 % and a comment in *Abschluss*; Nora's list follows without a reload.
    await petra.goto(`/modules/offering/${w.world.offerings['recht']}?tab=completion`);
    const row = petra.getByTestId('cmp.row').filter({ hasText: NORA.name });
    await row.getByTestId('cmp.no').click();
    await row.getByTestId('cmp.sheet').click();
    await row.getByTestId('cmp.tests').fill('45');
    await row.getByTestId('cmp.tasks').fill('60');
    await row.getByTestId('cmp.comment').fill('Drei Aufträge fehlen.');
    await petra.getByTestId('cmp.save').click();
    await expect(petra.getByTestId('cmp.status')).toHaveText('Gespeichert.');
    await expect(recht.getByTestId('cp.row.state')).toHaveText('Nicht abgeschlossen');
    await expect(recht.getByTestId('cp.row.percent')).toHaveText('45 % · 60 %');
    await expect(recht.getByTestId('cp.row.comment')).toHaveText('Drei Aufträge fehlen.');
    // Its 1.5 WS count as enrolled, not as completed: the tile stays at 0 of 19.
    await expect(nora.locator('[data-tile="2"]').getByTestId('cp.tile.ws')).toHaveText('0 von 19 WS abgeschlossen');

    // A completed module raises the completed WS in the tiles of Epoche 2 and of the year: 2 WS of Holzwerkstatt II.
    await record(w.office, server, w.world.offerings['holz']!, [entry(w.studentIds.nora, DONE)]);
    for (const key of ['2', 'year']) {
      await expect(nora.locator(`[data-tile="${key}"]`).getByTestId('cp.tile.ws')).toHaveText(
        '2 von 19 WS abgeschlossen',
      );
      await expect(nora.locator(`[data-tile="${key}"]`).getByTestId('cp.tile.modules')).toHaveText(
        '1 von 13 Modulen abgeschlossen',
      );
    }
    await shot('UJ-15.S20', 'Completions', nora);

    // Epoche 1 holds no module; the year tile is the sum of the epochs.
    await nora.getByTestId('cp.epoch.1').click();
    await expect(nora.getByTestId('cp.list.title')).toContainText('Epoche 1');
    await expect(nora.getByTestId('cp.none')).toHaveText('In dieser Epoche gibt es noch keine Module.');
    await shot('UJ-15.S20', 'Completions', nora);

    // Her mother opens the same for Leo and for Nora; the child switcher picks one.
    await mirjam.goto('/plan/completions');
    await expect(mirjam.getByTestId('cp.child')).toHaveCount(2);
    await mirjam.getByTestId('cp.child').filter({ hasText: 'Leo' }).click();
    await expect(mirjam.getByTestId('cp.title')).toHaveText('Modulabschlüsse von Leo');
    await expect(mirjam.locator('[data-tile="year"]').getByTestId('cp.tile.ws')).toHaveText('–');
    await mirjam
      .getByTestId('cp.child')
      .filter({ hasText: NORA.name.split(' ')[0]! })
      .click();
    await expect(mirjam.getByTestId('cp.title')).toHaveText(`Modulabschlüsse von ${NORA.name.split(' ')[0]}`);
    await expect(mirjam.locator('[data-tile="2"]').getByTestId('cp.tile.ws')).toHaveText('2 von 19 WS abgeschlossen');
    await expect(
      mirjam.getByTestId('cp.row').filter({ hasText: 'Deutsch: Rechtschreibung' }).getByTestId('cp.row.state'),
    ).toHaveText('Nicht abgeschlossen');
    await shot('UJ-15.S20', 'Completions', mirjam);
  });
});

import { expect, test } from '../../fixtures';
import { NORA } from '../../fixtures/coach';
import { enrolAll } from '../../fixtures/planner';
import { noraNow, reportRow, reportWorld, tileOf } from '../../fixtures/reports';

// UJ-02.S8 (slice 2G.1, feature epochs, board Reports; REQ-CUST-ACAD-019): after the closing week Nora opens *Auswertung* for Epoch 2 and
// reads the sums of UJ-02's fixture table: 13 modules with 19 WS and the self module with 1.5 WS, without Deutsch: Rechtschreibung (1.5
// WS) completed.

test.describe('UJ-02 the epoch report on screen', () => {
  test('Nora reads 20,5 WS enrolled, 19 WS completed, 13 of 14 modules, the sums by subject and Unter dem Ziel @UJ-02.S8 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await reportWorld(server, mail, newPage, {
      before: (w) => enrolAll(w.nora, server, [w.world.offerings['lernzeit']!]),
    });
    const nora = await noraNow(newPage, server, mail);
    await nora.goto('/');
    await nora.getByTestId('week.tab.report').click();
    await expect(nora.getByTestId('rp.title')).toHaveText('Meine Auswertung');
    await expect(nora.getByTestId('rp.over')).toHaveText(`Schuljahr 2026/27 · ${NORA.class} · Coach Lukas Meier`);
    // It opens with the epoch that just ended, which is not preliminary.
    await expect(nora.getByTestId('rp.epoch.2')).toHaveAttribute('aria-pressed', 'true');
    await expect(nora.getByTestId('rp.period')).toHaveText('Epoche 2 · 26.10.–18.12.2026');
    await expect(nora.getByTestId('rp.state')).toHaveText('Epoche abgeschlossen');

    await expect(tileOf(nora, 'enrolled').getByTestId('rp.tile.value')).toHaveText('20,5');
    await expect(tileOf(nora, 'enrolled').getByTestId('rp.tile.unit')).toHaveText('WS');
    await expect(tileOf(nora, 'enrolled').getByTestId('rp.tile.text')).toHaveText('14 Module');
    await expect(tileOf(nora, 'completed').getByTestId('rp.tile.value')).toHaveText('19');
    await expect(tileOf(nora, 'completed').getByTestId('rp.tile.text')).toHaveText('1,5 WS nicht abgeschlossen');
    await expect(tileOf(nora, 'modules').getByTestId('rp.tile.value')).toHaveText('13');
    await expect(tileOf(nora, 'modules').getByTestId('rp.tile.unit')).toHaveText('von 14');
    await expect(tileOf(nora, 'target').getByTestId('rp.tile.value')).toHaveText('22–24');
    await expect(tileOf(nora, 'target').getByTestId('rp.tile.standing')).toHaveText('Unter dem Ziel');
    await expect(tileOf(nora, 'target').getByTestId('rp.tile.text')).toHaveText('3 WS unter deinem Ziel');

    // Every module with subject, kind, WS, status, percents and comment.
    await expect(nora.getByTestId('rp.row')).toHaveCount(14);
    const holz = reportRow(nora, 'Holzwerkstatt II');
    await expect(holz.getByTestId('rp.row.subject')).toHaveText('Werken');
    await expect(holz.getByTestId('rp.row.kind')).toHaveText('Treffpunkt');
    await expect(holz.getByTestId('rp.row.ws')).toHaveText('2');
    await expect(holz.getByTestId('rp.row.status')).toHaveText('Abgeschlossen');
    await expect(holz.getByTestId('rp.row.tests')).toHaveText('85 %');
    await expect(holz.getByTestId('rp.row.tasks')).toHaveText('90 %');
    const recht = reportRow(nora, 'Deutsch: Rechtschreibung');
    await expect(recht.getByTestId('rp.row.status')).toHaveText('Nicht abgeschlossen');
    await expect(recht.getByTestId('rp.row.comment')).toHaveText(
      'Drei Aufträge fehlen, der Abschlusstest liegt unter dem Ziel.',
    );
    await expect(nora.getByTestId('rp.self')).toHaveCount(1);
    await expect(nora.getByTestId('rp.self.title')).toHaveText('Selbstmodul «Solar-Wetterstation»');
    await expect(nora.getByTestId('rp.self.meta')).toHaveText('1,5 WS · vereinbart mit Lukas Meier');
    await expect(nora.getByTestId('rp.self.status')).toHaveText('Abgeschlossen');

    // Under Deutsch 1.5 of 3 WS are completed.
    const deutsch = nora
      .getByTestId('rp.subject')
      .filter({ has: nora.getByTestId('rp.subject.name').getByText('Deutsch', { exact: true }) });
    await expect(deutsch.getByTestId('rp.subject.value')).toHaveText('1,5 von 3 WS');
    // Lernzeit is listed without WS and counted nowhere.
    await expect(reportRow(nora, 'Lernzeit')).toHaveCount(0);
    await expect(nora.getByTestId('rp.uncounted.title')).toHaveText(['Lernzeit']);
    await expect(nora.getByTestId('rp.uncounted.chip')).toHaveText(['Ohne WS']);
    await shot('UJ-02.S8', 'Reports', nora);
  });
});

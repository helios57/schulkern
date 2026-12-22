import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { onTheDay, signedIn } from '../../fixtures/evaluation';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { MAELS_COMMENT, REPORT_DAY, enrolMael, recordMael, reportRow, tileOf } from '../../fixtures/reports';
import { seed } from '../../fixtures/seed';
import { guardianAccepts } from '../../fixtures/week';

// UJ-15.S69 (slice 2G.2, feature epochs, board Reports; REQ-CUST-ACAD-019): a report whose modules count no weekly hours counts modules; it
// has no target and no figure in WS. The five modules are of the Modulform *Angebot*.

test.describe('UJ-15 a report without weekly hours', () => {
  test('Mael’s Epoch 2 counts five modules, four completed, 80 %, without WS and without a target @UJ-15.S69', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onTheDay(server, JOURNEY_DAY);
    const office = await newPage();
    await useSession(office, 'karin');
    const { mael, offerings } = await withRpc(office, server, enrolMael);
    const { name, email } = seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!;
    await guardianAccepts(office, await newPage(), server, mail, { name, email: email! });
    await onTheDay(server, '2026-12-16T09:00:00+01:00');
    await recordMael(office, server, mael, offerings);
    await onTheDay(server, REPORT_DAY);

    const reto = await signedIn(newPage, server, mail, email!);
    await reto.goto(`/plan/report?student=${mael}`);
    await expect(reto.getByTestId('rp.title')).toHaveText('Auswertung von Mael');
    await expect(tileOf(reto, 'enrolled').getByTestId('rp.tile.value')).toHaveText('5');
    await expect(tileOf(reto, 'enrolled').getByTestId('rp.tile.unit')).toHaveText('Module');
    await expect(tileOf(reto, 'enrolled').getByTestId('rp.tile.text')).toHaveText('ohne Wochenstunden');
    await expect(tileOf(reto, 'completed').getByTestId('rp.tile.value')).toHaveText('4');
    await expect(tileOf(reto, 'completed').getByTestId('rp.tile.unit')).toHaveText('von 5');
    await expect(tileOf(reto, 'share').getByTestId('rp.tile.value')).toHaveText('80 %');
    await expect(tileOf(reto, 'target')).toHaveCount(0);
    await expect(reto.getByTestId('rp.row')).toHaveCount(5);
    await expect(reportRow(reto, 'Malen').getByTestId('rp.row.status')).toHaveText('Besucht');
    await expect(reportRow(reto, 'Werken').getByTestId('rp.row.status')).toHaveText('LK oder Produkt fehlt');
    await expect(reportRow(reto, 'Werken').getByTestId('rp.row.comment')).toHaveText(MAELS_COMMENT);
    const page = await reto.locator('main').innerText();
    expect(page).not.toMatch(/\d WS|Unter dem Ziel/);
    await shot('UJ-15.S69', 'Reports', reto);

    await reto.getByTestId('rp.view.year').click();
    const list = reto.getByTestId('ry.list.2');
    await expect(list.getByTestId('ry.row')).toHaveCount(5);
    await expect(list.getByTestId('ry.row.done')).toHaveText(['ohne WS', 'ohne WS', 'ohne WS', '', '']);
    await expect(list.getByTestId('ry.list.percent')).toHaveText('80 %');
    await expect(list.getByTestId('ry.list.share')).toHaveText('der Module abgeschlossen (4 von 5)');
    await expect(tileOf(reto, 'average')).toHaveCount(0);
    await shot('UJ-15.S69', 'Reports', reto);
  });
});

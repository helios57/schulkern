import type { Page } from '@playwright/test';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { coachWorld } from '../../fixtures/coach';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { enrolAll } from '../../fixtures/planner';
import { excludeModule, noraNow, reportPdf, reportWorld, tileOf } from '../../fixtures/reports';
import { pdfLines } from '../../fixtures/exports';
import { createModule, moduleId } from '../../fixtures/warnings';
import { noticeList } from '../../fixtures/unlock';

// UJ-14.S22, E15 (slice 2G.6, feature epochs, boards ModuleEdit, Planner, OfferingInfo, Reports and ReportPdf; REQ-CUST-ACAD-028): a module that
// does not count keeps its place in the plan and its completion sheet, and is in no sum and on no report.

/** Lukas opens the form of his module, ticks or unticks the mark and saves. */
async function mark(page: Page, server: Server, on: boolean): Promise<void> {
  const id = await withRpc(page, server, (rpc) => moduleId(rpc, 'Klassenrat'));
  await page.goto(`/modules/${id}`);
  const box = page.getByTestId('moduleEdit.excluded');
  await expect(box).toBeChecked({ checked: !on });
  await box.click();
  await expect(box).toBeChecked({ checked: on });
}

test.describe('UJ-14 a module that does not count', () => {
  test('Klassenrat keeps its window with the chip Zählt nicht; the meter goes to 18 WS and 12 modules, live, and nobody is told @UJ-14.S22 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    // Lukas is the author of Klassenrat.
    const author = await newPage();
    await useSession(author, 'lukas');
    await withRpc(author, server, (rpc) => createModule(rpc, 'Klassenrat', '', ModuleKind.MODULE_KIND_GUIDED, 10));
    const w = await coachWorld(server, mail, newPage);
    const before = await noticeList(w.nora);
    await w.nora.goto(`/plan?epoch=${w.world.epoch}`);
    const [ws, modules] = [w.nora.getByTestId('plan.ws'), w.nora.getByTestId('plan.stand')];
    await expect(ws).toContainText('19');
    await expect(modules).toContainText('13 Module');
    await mark(w.lukas, server, true);
    await shot('UJ-14.S22', 'ModuleEdit', w.lukas);
    await w.lukas.getByTestId('moduleEdit.save').click();
    await expect(w.lukas.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');

    // Without a reload.
    await expect(ws).toContainText('18');
    await expect(modules).toContainText('12 Module');
    await expect(w.nora.getByTestId('plan.option.excluded')).toHaveCount(1);
    await shot('UJ-14.S22', 'Planner', w.nora);
    await w.nora.goto(`/plan/offerings/${w.world.offerings['klassenrat']!}`);
    await expect(w.nora.getByTestId('info.excluded')).toHaveText('Zählt nicht');
    await expect(w.nora.getByTestId('info.kv.ws')).toHaveText('1 WS · Zählt nicht in der Auswertung');
    await shot('UJ-14.S22', 'OfferingInfo', w.nora);
    // In her week and in the coach's view of her plan the module carries the mark beside its place.
    await w.nora.goto('/');
    await w.nora.getByTestId('week.epoch.2').click();
    await expect(w.nora.getByTestId('week.cell.excluded')).toHaveText(['Zählt nicht']);
    await w.office.goto(`/coachees?student=${w.studentIds.nora}&epoch=${w.world.epoch}`);
    await expect(w.office.getByTestId('coach.cell.excluded')).toHaveText(['Zählt nicht']);
    await server.quiesce();
    expect(await noticeList(w.nora)).toEqual(before);
    await w.office.goto('/audit');
    await expect(w.office.getByTestId('audit.change').filter({ hasText: 'zählt nicht in der Auswertung' })).toHaveCount(
      1,
    );

    await w.nora.goto(`/plan?epoch=${w.world.epoch}`);
    await mark(w.lukas, server, false);
    await w.lukas.getByTestId('moduleEdit.save').click();
    await expect(ws).toContainText('19');
    await expect(modules).toContainText('13 Module');
  });

  test('Klassenrat is on neither report nor in the PDF: 19,5 WS enrolled, 18 WS completed, 12 of 13; Lernzeit stays @UJ-14.E15', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await reportWorld(server, mail, newPage, {
      before: (w) => enrolAll(w.nora, server, [w.world.offerings['lernzeit']!]),
    });
    const karin = await newPage();
    await useSession(karin, 'karin');
    await excludeModule(karin, server, 'Klassenrat');
    const nora = await noraNow(newPage, server, mail);
    await nora.goto('/plan/report');
    await expect(tileOf(nora, 'enrolled').getByTestId('rp.tile.value')).toHaveText('19,5');
    await expect(tileOf(nora, 'completed').getByTestId('rp.tile.value')).toHaveText('18');
    await expect(tileOf(nora, 'modules').getByTestId('rp.tile.value')).toHaveText('12');
    await expect(tileOf(nora, 'modules').getByTestId('rp.tile.unit')).toHaveText('von 13');
    await expect(nora.getByTestId('rp.uncounted.title')).toHaveText(['Lernzeit']);
    await expect(nora.getByTestId('rp.row')).toHaveCount(13);
    expect(await nora.locator('main').innerText()).not.toContain('Klassenrat');
    await shot('UJ-14.E15', 'Reports', nora);
    const lines = pdfLines(await reportPdf(nora));
    expect(lines).toContain('19,5 WS');
    expect(lines.join(' ')).not.toContain('Klassenrat');
    await nora.getByTestId('rp.view.year').click();
    await expect(tileOf(nora, 'enrolled').getByTestId('rp.tile.value')).toHaveText('19,5');
    // The last epoch that has started is open.
    await expect(nora.getByTestId('ry.list.2').getByTestId('ry.row')).toHaveCount(13);
    // Her completion list keeps it with its status.
    await nora.goto('/plan/completions');
    const row = nora.getByTestId('cp.row').filter({ hasText: 'Klassenrat' });
    await expect(row.getByTestId('cp.row.state')).toHaveText('Abgeschlossen');
    await expect(row.getByTestId('cp.row.excluded')).toHaveText('Zählt nicht');
  });
});

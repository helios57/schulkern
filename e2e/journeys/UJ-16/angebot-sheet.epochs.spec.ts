import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { coachWorld } from '../../fixtures/coach';
import { DONE, chooseStatus, closingWeek } from '../../fixtures/completions';
import { signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, epochOf, offer, studentId } from '../../fixtures/warnings';
import { enrolFor } from '../../fixtures/week';

// UJ-16.S66: a module of the Modulform Angebot has the completion sheet of every module and counts as a module without WS (wish
// #184, feature epochs, boards TeacherModule and Completions; REQ-CUST-ACAD-018).

test('Lukas records Tanzen; Nora reads Abgeschlossen with WS –, one module more and no WS more @UJ-16.S66 @phone', async ({
  server,
  mail,
  newPage,
  shot,
}) => {
  const w = await coachWorld(server, mail, newPage);
  const admin = await rawRpc(w.office.request, server.url);
  const tanzen = await createModule(admin, 'Tanzen', '', ModuleKind.MODULE_KIND_OFFER, 0);
  const offering = await offer(admin, tanzen, 'Lukas Meier', {
    epochId: (await epochOf(admin, 2)).id,
    weekday: 1,
    firstWindow: 5,
    lastWindow: 5,
  });
  await enrolFor(admin, await studentId(admin, 'Norah Keller'), offering).finally(() => admin.close());
  await closingWeek(server, w.office);

  const [nora, lukas] = await Promise.all([newPage(), newPage()]);
  await signIn(nora, server, mail, seed.people.nora.email);
  await nora.goto('/plan/completions');
  const tile = nora.getByTestId('cp.tile').filter({ hasText: 'Epoche 2' });
  const row = nora.getByTestId('cp.row').filter({ hasText: 'Tanzen' });
  await expect(row.getByTestId('cp.row.ws')).toHaveText('–');
  const done = await tile.getByTestId('cp.tile.done').textContent();
  const modules = await tile.getByTestId('cp.tile.modules').textContent();

  await useSession(lukas, 'lukas');
  await lukas.goto(`/modules/offering/${offering}?tab=completion`);
  const sheet = lukas.getByTestId('cmp.row').filter({ hasText: 'Nora' });
  await chooseStatus(sheet, DONE);
  await expect(sheet.getByTestId('cmp.row.saved')).toBeVisible();
  await shot('UJ-16.S66', 'TeacherModule', lukas);

  // Live at Nora's: completed, one more completed module, the same WS.
  await expect(row.getByTestId('cp.row.state')).toHaveText('Abgeschlossen');
  await expect(tile.getByTestId('cp.tile.done')).toHaveText(done!);
  await expect(tile.getByTestId('cp.tile.modules')).not.toHaveText(modules!);
  await shot('UJ-16.S66', 'Completions', nora);
});

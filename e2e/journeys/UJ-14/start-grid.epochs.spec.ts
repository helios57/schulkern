import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { addGridOf, setUpSites } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { createModule } from '../../fixtures/warnings';

// UJ-14.S40 (feature epochs, board OfferingEdit; REQ-CUST-ACAD-038): the form of a new offering starts with a grid that the teacher's
// students use, then with the one she used last for the module, and says when no class uses the chosen one.

const [lernwil, spielhausen] = seed.grids.sites.map((s) => s.name);
const windows = seed.grids.grids[0]!.windows;
const UNUSED = 'Keine Klasse nutzt dieses Zeitraster.';

test('a school whose classes all have a grid of their site: Lukas starts on his students’ grid, then on the one he used last @UJ-14.S40 @phone', async ({
  page,
  newPage,
  server,
  shot,
}) => {
  const office = await newPage();
  await useSession(office, 'karin');
  await withRpc(office, server, async (admin) => {
    await setUpSites(admin);
    for (const site of [lernwil!, spielhausen!])
      await addGridOf(admin, { name: `Raster ${site}`, site, level: '', windows });
  });
  await useSession(page, 'lukas');
  const moduleId = await withRpc(page, server, (rpc) =>
    createModule(rpc, 'Werken', 'Werken', ModuleKind.MODULE_KIND_GUIDED, 10),
  );
  await page.goto('/modules');
  const offer = page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText('Werken', { exact: true }) })
    .getByTestId('modules.card.offer');
  await offer.click();
  const grid = page.getByTestId('offeringEdit.timeGrid');
  await expect(grid.locator('option:checked')).toHaveText(`Raster ${spielhausen}`);
  await expect(page.getByText(UNUSED)).toHaveCount(0);

  // The default grid: no class uses it, also said for an offering without a fixed time.
  await grid.selectOption({ label: seed.grids.defaultName });
  await expect(page.getByText(UNUSED)).toBeVisible();
  await shot('UJ-14.S40', 'OfferingEdit');
  await page.getByTestId('offeringEdit.noFixedTime').check();
  await expect(page.getByText(UNUSED)).toBeVisible();

  await grid.selectOption({ label: `Raster ${lernwil}` });
  await expect(page.getByText(UNUSED)).toHaveCount(0);
  await page.getByTestId('offeringEdit.saveDraft').click();
  // The line has a hint before the save too: only its text says that the draft is stored, so the next page finds it.
  await expect(page.getByTestId('offeringEdit.status')).toContainText('Als Entwurf gespeichert.');

  // The next offering of the module starts with the grid he used last.
  await page.goto(`/modules/${moduleId}/offer`);
  await expect(grid.locator('option:checked')).toHaveText(`Raster ${lernwil}`);

  // The school admin offers for a teacher: the grid follows the teacher, not herself.
  await office.goto('/modules/offer');
  await office.getByTestId('offeringEdit.module').selectOption(moduleId);
  const teacher = office.getByTestId('offeringEdit.teacher');
  await expect(teacher.locator('option:checked')).toHaveText('Lukas Meier');
  const forTeacher = office.getByTestId('offeringEdit.timeGrid').locator('option:checked');
  await expect(forTeacher).toHaveText(`Raster ${lernwil}`);
  await teacher.selectOption({ label: 'Miriam Hofer' });
  await expect(forTeacher).toHaveText(`Raster ${spielhausen}`);
});

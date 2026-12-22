import type { Page } from '@playwright/test';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { setUpGrids } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { UNLOCK_DAY, unlockCode } from '../../fixtures/unlock';
import { createModule, moduleId, moveWindow, offer } from '../../fixtures/warnings';
import { studentIds } from '../../fixtures/week';

// UJ-17.E101: when nobody can be enrolled the panel says why, person by person, and what to do first (issue #360, feature
// epochs, board OfferingDetail; REQ-CUST-ACAD-027, -042). Nora (OS 7/8) is at Lernwil, Leo (3./4. Klasse) at Spielhausen;
// *Werken* is offered in the grid *Mittelstufe Lernwil*, which can be unlocked for Nora and never for Leo.

const lernwil = seed.grids.grids[1]!.name;
/** Nora as the roster file spells her until the office corrects it (UJ-17.S5). */
const nora = seed.roster.students.find((s) => s.persona === seed.people.nora.persona)!.name;

const tick = async (page: Page, name: string): Promise<void> => {
  await page.getByTestId('severalStudents.search').fill(name);
  await page
    .getByTestId('severalStudents.row')
    .filter({ has: page.getByTestId('severalStudents.row.name').getByText(name, { exact: true }) })
    .getByTestId('severalStudents.row.check')
    .click();
};

test.describe('UJ-17 nobody can be enrolled', () => {
  test('an offering of another grid: the panel names Nora and Leo with the reason and the way forward, then Nora can be enrolled @UJ-17.E101 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await server.clock.set(UNLOCK_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const w = await withRpc(page, server, async (admin) => {
      const grids = await setUpGrids(admin);
      const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
      await createModule(admin, 'Werken', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const offering = await offer(admin, await moduleId(admin, 'Werken'), 'Lukas Meier', {
        epochId,
        weekday: 4,
        firstWindow: 1,
        lastWindow: 1,
        gridId: grids[lernwil]!,
      });
      return { grid: grids[lernwil]!, epochId, offering, nora: (await studentIds(admin)).get(nora)! };
    });

    await page.goto(`/modules/offerings/${w.offering}`);
    await page.getByTestId('severalStudents.open').click();
    const nobody = page.getByTestId('severalStudents.nobody');
    const submit = page.getByTestId('severalStudents.submit');
    await expect(nobody).toHaveText('Zuerst Personen ankreuzen.');
    await expect(submit).toHaveText('Einschreiben');
    await expect(submit).toBeDisabled();

    await tick(page, nora);
    await tick(page, 'Leo Keller');
    await expect(nobody).toContainText('Niemand ist einschreibbar:');
    await expect(nobody.getByTestId('severalStudents.nobody.line')).toHaveText([
      `${nora}: Angebot eines anderen Rasters. Zuerst das Raster freischalten (Plan > Andere Stufe freischalten; das können der Coach, das Sekretariat und die Schuladministration).`,
      'Leo Keller: Angebot eines anderen Rasters, das sich nicht freischalten lässt (Standardraster oder anderer Standort). Das Modul zuerst im eigenen Raster anbieten.',
    ]);
    await expect(submit).toHaveText('Einschreiben');
    await expect(submit).toBeDisabled();
    await shot('UJ-17.E101', 'OfferingDetail');

    // The way forward is true: the grid is unlocked for Nora, never for Leo.
    await withRpc(page, server, async (admin) => {
      const leo = (await studentIds(admin)).get('Leo Keller')!;
      expect(await unlockCode(admin, leo, w.epochId, w.grid)).toBe(9); // FAILED_PRECONDITION
      expect(await unlockCode(admin, w.nora, w.epochId, w.grid)).toBeUndefined();
    });
    await tick(page, 'Leo Keller');
    await expect(submit).toHaveText('Einschreiben (1)');
    await expect(nobody).toHaveText('');
    await submit.click();
    await expect(page.getByTestId('severalStudents.note')).toHaveText(
      '1 eingeschrieben. Alle Betroffenen sind informiert.',
    );
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(1);
  });
});

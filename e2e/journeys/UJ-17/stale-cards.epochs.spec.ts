import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { LevelEvaluationMode } from '../../../frontend/src/gen/schulkern/epochs/v1/evaluation';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { saveCoaching } from '../../fixtures/coaching';
import { setEvaluations } from '../../fixtures/evaluation';
import { setUpGrids } from '../../fixtures/grids';
import { ARTEN, saveArten } from '../../fixtures/kinds';
import { saveBands } from '../../fixtures/level-bands';
import { useSession } from '../../fixtures/login';
import { ruleRefusal } from '../../fixtures/rules';
import { seed } from '../../fixtures/seed';

// UJ-17.E117, E118: two admins on one card of the epochs settings (issue 364; REQ-CUST-GOV-024, REQ-CUST-ACAD-039, -043, -048,
// -051, -054; boards TimeWindows and SettingsSchool). The second is told and keeps what she typed; only *Neuen Stand laden* drops it.

const catalog = CatalogServiceDefinition;
const OTHER = 'Inzwischen hat jemand anderes hier gespeichert';
const lernwil = seed.grids.grids[1]!.name;

test.describe('UJ-17 two admins on one card of the epochs settings', () => {
  test('Arten, Auch sichtbar für and coaching settings somebody else saved meanwhile are not overwritten @UJ-17.E117 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    const { grid, art } = await withRpc(page, server, async (admin) => {
      const id = (await setUpGrids(admin))[lernwil]!;
      return { grid: id, art: (await saveArten(admin, id, [ARTEN.input]))[ARTEN.input.label]! };
    });
    await page.goto('/settings/time-windows');
    await page.getByTestId('tw.grid.select').selectOption({ label: lernwil });
    const label = page.getByTestId('kinds.row.label').first();
    const rules = page.getByTestId('rules.row');
    const max = page.getByTestId('coaching.max');
    await expect(label).toHaveValue('Input');
    await label.fill('Impuls');
    await page.getByTestId('rules.add').click();
    await page.getByTestId('coaching.enabled').check();
    await expect(max).toHaveValue('');

    await withRpc(page, server, async (rpc) => {
      const auftakt = { ...ARTEN.input, id: art, gridId: grid, label: 'Auftakt', uses: 0 };
      await firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.saveOfferingTypes, {
          idempotencyKey: crypto.randomUUID(),
          gridId: grid,
          types: [auftakt],
          opened: [{ ...auftakt, label: 'Input' }],
        }),
      );
      expect(await ruleRefusal(rpc, grid, [{ grade: 5, siteId: '' }])).toBeUndefined();
      await saveCoaching(rpc, {
        gridId: grid,
        enabled: true,
        windowIds: [],
        maxPerWeek: 3,
        notifyGuardians: true,
        ownWindows: [],
        colour: 0,
      });
    });

    for (const card of ['kinds', 'rules', 'coaching']) {
      for (let save = 0; save < 2; save++) {
        await page.getByTestId(`${card}.save`).click();
        await expect(page.getByTestId(`${card}.error`)).toContainText(OTHER);
      }
    }
    await expect(label).toHaveValue('Impuls');
    await expect(rules).toHaveCount(1);
    await expect(page.getByTestId('rules.row.grade')).toHaveValue('0');
    await expect(max).toHaveValue('');
    await shot('UJ-17.E117', 'TimeWindows');

    for (const card of ['kinds', 'rules', 'coaching']) {
      await page.getByTestId(`${card}.error.reload`).click();
      await expect(page.getByTestId(`${card}.error`)).toHaveCount(0);
    }
    await expect(label).toHaveValue('Auftakt');
    await expect(page.getByTestId('rules.row.title')).toContainText('5 ·');
    await expect(max).toHaveValue('3');
    await label.fill('Impuls');
    await page.getByTestId('kinds.save').click();
    await expect(page.getByTestId('kinds.note')).toHaveText('Gespeichert um 08:00');
  });

  test('ranges and the evaluation of a level somebody else saved meanwhile are not overwritten @UJ-17.E118 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    await page.goto('/settings');
    const card = page.getByTestId('settings.bands');
    const level = card
      .getByTestId('settings.bands.level')
      .filter({ has: page.getByTestId('settings.bands.name').getByText('Primarschule', { exact: true }) });
    const from = card.getByTestId('settings.bands.from');
    const failed = card.getByTestId('settings.bands.failed');
    await level.getByTestId('settings.bands.edit').click();
    await expect(from).toHaveCount(3);
    await from.first().fill('15');

    await withRpc(page, server, (rpc) => saveBands(rpc, 'Primarschule', [[200, 220]]));
    for (let save = 0; save < 2; save++) {
      await card.getByTestId('settings.bands.save').click();
      await expect(failed).toContainText(OTHER);
      await expect(from).toHaveCount(3);
      await expect(from.first()).toHaveValue('15');
    }
    await shot('UJ-17.E118', 'SettingsSchool');

    await card.getByTestId('settings.bands.failed.reload').click();
    await expect(failed).toHaveCount(0);
    await expect(from).toHaveCount(1);
    await expect(from).toHaveValue('20');
    await expect(from).toBeFocused();
    await from.fill('19');
    await card.getByTestId('settings.bands.save').click();
    await expect(card.getByTestId('settings.bands.saved')).toHaveText('Gespeichert um 08:00');
    await expect(level.getByTestId('settings.bands.range')).toHaveText('19–22');

    // Auswertung of the same level, the same way.
    const evaluation = page.getByTestId('settings.evaluation');
    const mode = evaluation
      .getByTestId('settings.evaluation.level')
      .filter({ hasText: 'Primarschule' })
      .getByTestId('settings.evaluation.mode');
    const refused = evaluation.getByTestId('settings.evaluation.failed');
    const chosen = mode.locator('option:checked');
    await expect(chosen).toHaveText('Abschlussblatt');
    await mode.selectOption('Rückmeldung');
    await withRpc(page, server, (rpc) =>
      setEvaluations(rpc, { Primarschule: LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK_YEAR_REPORT }),
    );
    for (let save = 0; save < 2; save++) {
      await evaluation.getByTestId('settings.evaluation.save').click();
      await expect(refused).toContainText(OTHER);
      await expect(chosen).toHaveText('Rückmeldung');
    }
    await evaluation.getByTestId('settings.evaluation.failed.reload').click();
    await expect(refused).toHaveCount(0);
    await expect(chosen).toHaveText('Rückmeldung, im Jahresbericht');
    await expect(evaluation.getByTestId('settings.evaluation.save')).toHaveCount(0);
  });
});

import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { EvaluationServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/evaluation';
import { LevelEvaluationMode } from '../../../frontend/src/gen/schulkern/epochs/v1/evaluation';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  EVALUATIONS,
  FINN,
  PERMISSION_DENIED,
  onTheDay,
  saveLevel,
  setEvaluations,
} from '../../fixtures/evaluation';
import { setUpLevels } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { LEVELS } from '../../fixtures/level-bands';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { noticeList } from '../../fixtures/unlock';
import { createModule, epochOf, moduleId, offer } from '../../fixtures/warnings';
import { enrolAllFor, studentIds } from '../../fixtures/week';
import { newestAudit } from '../../fixtures/weekplans';

// UJ-17.S89, E73 (slice 2F.12, feature epochs, boards SettingsSchool and TeacherModule; REQ-CUST-ACAD-051): the school admin sets for each
// level how its children's modules are evaluated; a level the school set nothing for has completion sheets.

const SHEET = 'Abschlussblatt';
const FEEDBACK = 'Rückmeldung';
const YEAR = 'Rückmeldung, im Jahresbericht';

/** Lukas Meier's *Werken* (Leo Keller and Mael Wyss, *Mittelstufe*) and *Holzwerkstatt II* (Finn Gerber, *Oberstufe*) in Epoch 2. */
async function lukasOfferings(server: Server, office: Page): Promise<{ werken: string; holz: string }> {
  await onTheDay(server, JOURNEY_DAY);
  await useSession(office, 'karin');
  return withRpc(office, server, async (admin) => {
    await setUpLevels(admin);
    const epochId = (await epochOf(admin, 2)).id;
    const made = await createModule(admin, 'Werken Mittelstufe', 'Werken', ModuleKind.MODULE_KIND_GUIDED, 10);
    const werken = await offer(admin, made, 'Lukas Meier', { epochId, weekday: 4, firstWindow: 4, lastWindow: 4 });
    const holz = await offer(admin, await moduleId(admin, 'Holzwerkstatt II'), 'Lukas Meier', {
      epochId,
      weekday: 2,
      firstWindow: 4,
      lastWindow: 5,
    });
    const ids = await studentIds(admin);
    await enrolAllFor(admin, [
      [ids.get('Leo Keller')!, werken],
      [ids.get('Mael Wyss')!, werken],
      [ids.get(FINN.name)!, holz],
    ]);
    return { werken, holz };
  });
}

/** The words the choices of the levels show, in the order of the grades. */
const chosen = (page: Page) =>
  page
    .getByTestId('settings.evaluation.mode')
    .evaluateAll((all) => all.map((s) => (s as HTMLSelectElement).selectedOptions[0]!.textContent!.trim()));

test.describe('UJ-17 the evaluation of each level', () => {
  test('UP-09 sets Rückmeldung for the younger levels and Rückmeldung, im Jahresbericht for Mittelstufe: Lukas’s open Abschluss of Werken turns into Rückmeldung, Holzwerkstatt II keeps Abschluss @UJ-17.S89 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await lukasOfferings(server, page);
    await onTheDay(server, '2026-10-28T09:00:00+01:00');
    const office = await newPage();
    await useSession(office, 'karin');
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const before = await noticeList(lukas);
    await lukas.goto(`/modules/offering/${w.werken}?tab=completion`);
    await expect(lukas.getByTestId('cmp.row')).toHaveCount(2);

    await office.goto('/settings');
    const card = office.getByTestId('settings.evaluation');
    await expect(card.getByTestId('settings.evaluation.mode')).toHaveCount(LEVELS.length);
    expect(await chosen(office)).toEqual(LEVELS.map(() => SHEET));
    const level = (name: string) =>
      card.getByTestId('settings.evaluation.level').filter({ hasText: name }).getByTestId('settings.evaluation.mode');
    await expect(card.getByTestId('settings.evaluation.save')).toHaveCount(0);
    for (const name of ['Spielgruppe', 'Kindergarten', 'Unterstufe']) await level(name).selectOption(FEEDBACK);
    await level('Mittelstufe').selectOption(YEAR);
    await shot('UJ-17.S89', 'SettingsSchool', office);
    await card.getByTestId('settings.evaluation.save').click();
    await expect(card.getByTestId('settings.evaluation.saved')).toContainText('Gespeichert');

    // Live in Lukas' open Werken, whose children are all on a feedback level.
    await expect(lukas.getByTestId('fb.panel')).toBeVisible();
    await expect(lukas.getByTestId('tm.tab.completion')).toHaveCount(0);
    await expect(lukas.getByTestId('tm.tab.feedback')).toHaveAttribute('aria-pressed', 'true');
    await expect(lukas.getByTestId('fb.row')).toHaveCount(2);
    await shot('UJ-17.S89', 'TeacherModule', lukas);
    await lukas.goto(`/modules/offering/${w.holz}?tab=completion`);
    await expect(lukas.getByTestId('cmp.row')).toHaveCount(1);
    await expect(lukas.getByTestId('tm.tab.feedback')).toHaveCount(0);

    await office.reload();
    await expect(card.getByTestId('settings.evaluation.mode')).toHaveCount(LEVELS.length);
    expect(await chosen(office)).toEqual(
      LEVELS.map((name) => (name === 'Oberstufe' ? SHEET : name === 'Mittelstufe' ? YEAR : FEEDBACK)),
    );
    const row = await newestAudit(office);
    expect(row).toContain('Auswertung der Stufen');
    expect(row).toContain('Mittelstufe: Rückmeldung, im Jahresbericht');
    expect(row).toContain('Unterstufe: Rückmeldung');
    await server.quiesce();
    expect(await noticeList(lukas)).toEqual(before);
  });

  test('the secretary has no settings, and her call and Lukas’s are refused: Oberstufe stays Abschlussblatt @UJ-17.E73', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    await onTheDay(server, JOURNEY_DAY);
    await useSession(page, 'karin');
    const oberstufe = await withRpc(page, server, async (admin) => {
      await setUpLevels(admin);
      await setEvaluations(admin, EVALUATIONS);
      const svc = EvaluationServiceDefinition;
      const all = await firstValueFrom(admin.transport.request(svc, svc.methods.listLevelEvaluations, {}));
      return all.levels.find((l) => l.name === 'Oberstufe')!.levelId;
    });
    const audit = await newestAudit(page);
    const [andrea, lukas] = [await newPage(), await newPage()];
    await useSession(andrea, 'andrea');
    await useSession(lukas, 'lukas');
    await page.goto('/settings');
    await expect(page.getByTestId('settings.evaluation.mode')).toHaveCount(LEVELS.length);
    await andrea.goto('/settings');
    await expect(andrea).not.toHaveURL(/settings/);
    for (const other of [andrea, lukas])
      expect(
        await saveLevel(other, server, oberstufe, LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK),
      ).toContain(`${PERMISSION_DENIED}:`);
    expect((await chosen(page)).at(-1)).toBe(SHEET);
    await shot('UJ-17.E73', 'SettingsSchool');
    expect(await newestAudit(page)).toBe(audit);
  });
});

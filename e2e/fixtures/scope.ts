import { type Locator, type Page, expect } from '@playwright/test';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { UNLOCK_DAY, type UnlockWorld, unlockWorld } from './unlock';
import type { RawRpc } from './rpc';
import { seed } from './seed';
import { createModule, moduleId, offer } from './warnings';

/**
 * The preconditions of the catalog by level and site (slice 2E.8; UJ-16.S43, S44, E35, E36; REQ-CUST-ACAD-049), written through the
 * domain services as the school admin: the world of UJ-16.S33 (the grids of UJ-17.S69, *Oberstufe Spielhausen* with *Fotografie* and
 * *Schach*, *Schulgarten* on the Standardraster, the window of Epoch 3 open on 2026-12-08) and, on top of it, *Velo-Werkstatt* (Ruth
 * Ammann) on *Mittelstufe Spielhausen* and *Backen* (Miriam Hofer) on *Mittelstufe Lernwil*, both Tuesday's first window. The school
 * then has 21 modules (the 16 of the seed and these five) and five offerings in Epoch 3.
 */
export const SCOPE_DAY = UNLOCK_DAY;

const mp = seed.grids.grids[0]!.name;
const mh = seed.grids.grids[1]!.name;

/** Lukas Meier's five modules, by title. */
export const LUKAS_OWN = [
  'Geometrie: Dreiecke',
  'Holzwerkstatt I',
  'Holzwerkstatt II',
  'Holzwerkstatt III',
  'Mathematik: Prozentrechnen',
];

/** The modules a teacher sees with her own, by title in the order of the list. */
export const withOwn = (own: readonly string[], ...extra: string[]): string[] =>
  [...own, ...extra].sort((a, b) => a.toLowerCase().localeCompare(b.toLowerCase()));

/** The grids and offerings of the scope journeys. */
export async function scopeWorld(admin: RawRpc): Promise<UnlockWorld> {
  const world = await unlockWorld(admin);
  for (const [title, teacher, grid] of [
    ['Velo-Werkstatt', 'Ruth Ammann', mp],
    ['Backen', 'Miriam Hofer', mh],
  ] as const) {
    await createModule(admin, title, '', ModuleKind.MODULE_KIND_GUIDED, 10);
    world.offerings[title] = await offer(admin, await moduleId(admin, title), teacher, {
      epochId: world.epochId,
      weekday: 2,
      firstWindow: 1,
      lastWindow: 1,
      gridId: world.grids[grid]!,
    });
  }
  return world;
}

/** The titles of the module list of *Alle Module der Schule*. */
export const moduleRows = (page: Page): Locator => page.getByTestId('modules.row.title');

/** The titles of the offerings of the catalog's grid. */
export const offeringRows = (page: Page): Locator => page.getByTestId('catalog.row.title');

/** The text of the option a choice shows. */
export const picked = (page: Page, choice: 'level' | 'site' | 'grid'): Locator =>
  page.getByTestId(choice === 'grid' ? 'catalog.grid' : `scope.${choice}`).locator('option:checked');

/** Opens *Alle Module der Schule* of the page's person on *Alle Epochen* and waits for the list. */
export async function openAllModules(page: Page): Promise<void> {
  await page.goto('/modules?view=all&epoch=all');
  await expect(page.getByTestId('modules.count')).toBeVisible();
}

/** Picks a level and a site by name (an empty name leaves that choice alone); the page reads its list again after each pick. */
export async function pick(page: Page, level: string, site: string): Promise<void> {
  if (level) await page.getByTestId('scope.level').selectOption({ label: level });
  if (site) await page.getByTestId('scope.site').selectOption({ label: site });
}

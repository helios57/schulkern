import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { LUCA, studentAccepts } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import type { Server } from '../../fixtures/harness';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { outcome } from '../../fixtures/requests';
import { rawRpc } from '../../fixtures/rpc';
import {
  LUKAS_OWN,
  SCOPE_DAY,
  moduleRows,
  offeringRows,
  openAllModules,
  pick,
  picked,
  scopeWorld,
  withOwn,
} from '../../fixtures/scope';
import { seed } from '../../fixtures/seed';

// UJ-16.S43, S44, E35, E36: a teacher and the school admin narrow *Alle Module der Schule* and the offerings of an epoch to one level
// at one site (slice 2E.8, feature epochs, boards Modules, Catalog and TeacherModule; REQ-CUST-ACAD-049, #128). Lukas Meier is the
// class teacher of *3./4. Klasse* (grades 5 and 6, *Mittelstufe*, site *Spielhausen*); the school admin writes the grids of UJ-17.S69,
// *Oberstufe Spielhausen* with *Fotografie* and *Schach*, *Schulgarten*, *Velo-Werkstatt* on *Mittelstufe Spielhausen* and *Backen* on
// *Mittelstufe Lernwil*, so that the school has 21 modules and Epoch 3 five offerings; the day is 2026-12-08.

const catalog = CatalogServiceDefinition;
const modules = ModuleServiceDefinition;
const OBER = 'Oberstufe Spielhausen';
const MP = seed.grids.grids[0]!.name;
const MH = seed.grids.grids[1]!.name;
const ruth = seed.roster.staff.find((s) => s.name === 'Ruth Ammann')!;
/** The offerings of Epoch 3 by grid, as the catalog lists a grid. */
const OFFERINGS: Record<string, string[]> = {
  [MP]: ['Velo-Werkstatt'],
  [MH]: ['Backen'],
  [OBER]: ['Fotografie', 'Schach'],
  [seed.grids.defaultName]: ['Schulgarten'],
};
const count = (n: number, shown = n) => `${n} Angebote in Epoche 3 · ${shown} angezeigt`;
const modulesOf = (n: number) => `${n} von ${n} Modulen`;

/** The world of the scope journeys and Lukas Meier on his own page; `page` is the school admin's. */
async function setUp(fx: { page: Page; server: Server; newPage: () => Promise<Page> }): Promise<{ lukas: Page }> {
  const { page, server, newPage } = fx;
  await server.clock.set(SCOPE_DAY);
  await server.quiesce();
  await useSession(page, 'karin');
  await withRpc(page, server, scopeWorld);
  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  await server.quiesce();
  return { lukas };
}

/** The offerings the catalog lists on every grid its choice offers, together: the whole epoch, grid by grid. */
async function offeringsOfEveryGrid(page: Page): Promise<Record<string, string[]>> {
  const names = (await page.getByTestId('catalog.grid').locator('option').allTextContents()).map((t) => t.trim());
  const out: Record<string, string[]> = {};
  for (const name of names) {
    await page.getByTestId('catalog.grid').selectOption({ label: name });
    await expect(picked(page, 'grid')).toHaveText(name);
    await expect(offeringRows(page)).toHaveText(OFFERINGS[name]!);
    out[name] = OFFERINGS[name]!;
  }
  return out;
}

/** `SetCatalogScope` through a raw client of the page's person: OK, or "<code>:<message>". */
async function setScope(
  page: Page,
  server: Server,
  level: string,
  site: string,
  key: string = crypto.randomUUID(),
): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await outcome(
      firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.setCatalogScope, {
          idempotencyKey: key,
          levelId: level,
          siteId: site,
        }),
      ),
    );
  } finally {
    rpc.close();
  }
}

/** The scope the module list answers with: undefined for the secretary. */
const scopeOf = (page: Page, server: Server) =>
  withRpc(
    page,
    server,
    async (rpc) =>
      (
        await firstValueFrom(
          rpc.transport.request(modules, modules.methods.listAllModules, { archived: false, applyScope: false }),
        )
      ).scope,
  );

test.describe('UJ-16 modules and offerings of one level at one site', () => {
  test('Lukas Meier opens both lists on Mittelstufe at Spielhausen from his class: six modules, one offering, read-only, and the participants of Velo-Werkstatt with the actions to enrol several @UJ-16.S43 @phone', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    const { lukas } = await setUp({ page, server, newPage });

    // Alle Module der Schule: his class gives Mittelstufe and Spielhausen; his own five and Velo-Werkstatt.
    await openAllModules(lukas);
    await expect(picked(lukas, 'level')).toHaveText('Mittelstufe');
    await expect(picked(lukas, 'site')).toHaveText('Spielhausen');
    await expect(lukas.getByTestId('scope.byClass')).toBeVisible();
    await expect(moduleRows(lukas)).toHaveText(withOwn(LUKAS_OWN, 'Velo-Werkstatt'));
    await expect(lukas.getByTestId('modules.count')).toHaveText(modulesOf(6));
    await shot('UJ-16.S43', 'Modules', lukas);

    // Meine Module is not narrowed: his five modules.
    await lukas.getByTestId('modules.view.mine').click();
    await expect(lukas.getByTestId('modules.card.title')).toHaveText(LUKAS_OWN);
    await lukas.getByTestId('modules.view.all').click();

    // Angebote der Epoche: Epoche 3, the same choice and its grid, one offering, no action of the school admin.
    await lukas.getByTestId('modules.catalog').click();
    await expect(lukas.getByTestId('catalog.card.title')).toContainText('Epoche 3');
    await expect(picked(lukas, 'level')).toHaveText('Mittelstufe');
    await expect(picked(lukas, 'site')).toHaveText('Spielhausen');
    await expect(picked(lukas, 'grid')).toHaveText(MP);
    await expect(offeringRows(lukas)).toHaveText(['Velo-Werkstatt']);
    await expect(lukas.getByTestId('catalog.count')).toHaveText(count(1));
    for (const id of ['catalog.create', 'catalog.import', 'catalog.manageEpochs']) {
      await expect(lukas.getByTestId(id)).toHaveCount(0);
    }
    await shot('UJ-16.S43', 'Catalog', lukas);

    // The row opens the offering with its participants; the class teacher adds several coachees there (UJ-16.S36).
    await offeringRows(lukas).first().click();
    await expect(lukas.getByTestId('tm.title')).toHaveText('Velo-Werkstatt');
    await expect(lukas.getByTestId('severalStudents.open')).toBeVisible();
    await expect(lukas.getByTestId('severalClass.open')).toBeVisible();
    await shot('UJ-16.S43', 'TeacherModule', lukas);
  });

  test('Lukas Meier picks Oberstufe at Spielhausen, all, and Mittelstufe at Lernwil; the choice stays after a reload and on a second browser @UJ-16.S44 @phone', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    const { lukas } = await setUp({ page, server, newPage });
    await openAllModules(lukas);
    await expect(moduleRows(lukas)).toHaveText(withOwn(LUKAS_OWN, 'Velo-Werkstatt'));

    // Oberstufe at Spielhausen: Fotografie and Schach; the hint of the class is gone, the choice is his.
    await pick(lukas, 'Oberstufe', 'Spielhausen');
    await expect(moduleRows(lukas)).toHaveText(withOwn(LUKAS_OWN, 'Fotografie', 'Schach'));
    await expect(lukas.getByTestId('modules.count')).toHaveText(modulesOf(7));
    await expect(lukas.getByTestId('scope.byClass')).toHaveCount(0);
    await shot('UJ-16.S44', 'Modules', lukas);
    await lukas.getByTestId('modules.catalog').click();
    await expect(picked(lukas, 'level')).toHaveText('Oberstufe');
    await expect(picked(lukas, 'site')).toHaveText('Spielhausen');
    await expect(picked(lukas, 'grid')).toHaveText(OBER);
    await expect(offeringRows(lukas)).toHaveText(['Fotografie', 'Schach']);
    await expect(lukas.getByTestId('catalog.count')).toHaveText(count(2));

    // Alle Stufen and Alle Standorte: the grid choice offers every grid, the five offerings are spread over them.
    await pick(lukas, 'Alle Stufen', 'Alle Standorte');
    await expect(picked(lukas, 'level')).toHaveText('Alle Stufen');
    await expect(picked(lukas, 'site')).toHaveText('Alle Standorte');
    await expect(lukas.getByTestId('catalog.grid').locator('option')).toHaveCount(4);
    expect(await offeringsOfEveryGrid(lukas)).toEqual(OFFERINGS);
    await shot('UJ-16.S44', 'Catalog', lukas);

    // After a reload and on a second browser of the same person: both lists open on all, 21 modules.
    await openAllModules(lukas);
    await expect(picked(lukas, 'level')).toHaveText('Alle Stufen');
    await expect(picked(lukas, 'site')).toHaveText('Alle Standorte');
    await expect(lukas.getByTestId('modules.count')).toHaveText(modulesOf(21));
    const second = await newPage();
    await useSession(second, 'lukas');
    await openAllModules(second);
    await expect(picked(second, 'level')).toHaveText('Alle Stufen');
    await expect(second.getByTestId('modules.count')).toHaveText(modulesOf(21));
    await expect(second.getByTestId('scope.byClass')).toHaveCount(0);

    // Mittelstufe at Lernwil: Backen; it stays after a reload, and Meine Module is the same.
    await pick(lukas, 'Mittelstufe', 'Lernwil');
    await expect(moduleRows(lukas)).toHaveText(withOwn(LUKAS_OWN, 'Backen'));
    await openAllModules(lukas);
    await expect(picked(lukas, 'level')).toHaveText('Mittelstufe');
    await expect(picked(lukas, 'site')).toHaveText('Lernwil');
    await expect(moduleRows(lukas)).toHaveText(withOwn(LUKAS_OWN, 'Backen'));
    await lukas.getByTestId('modules.view.mine').click();
    await expect(lukas.getByTestId('modules.card.title')).toHaveText(LUKAS_OWN);
    await lukas.getByTestId('modules.catalog').click();
    await expect(picked(lukas, 'grid')).toHaveText(MH);
    await expect(offeringRows(lukas)).toHaveText(['Backen']);
    await expect(lukas.getByTestId('catalog.count')).toHaveText(count(1));
  });

  test('the secretary has no choice and sees everything, her raw calls and those of a student and a guardian are refused, the school admin starts on all @UJ-16.E35', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const { lukas } = await setUp({ page, server, newPage });
    const andrea = await newPage();
    await useSession(andrea, 'andrea');

    // Both lists without a choice: 21 modules, the five offerings grid by grid.
    await andrea.goto('/modules?view=all&epoch=all');
    await expect(andrea.getByTestId('modules.count')).toHaveText(modulesOf(21));
    await expect(andrea.getByTestId('scope')).toHaveCount(0);
    await shot('UJ-16.E35', 'Modules', andrea);
    await andrea.getByTestId('modules.catalog').click();
    await expect(andrea.getByTestId('catalog.card.title')).toContainText('Epoche 3');
    await expect(andrea.getByTestId('scope')).toHaveCount(0);
    expect(await offeringsOfEveryGrid(andrea)).toEqual(OFFERINGS);
    await shot('UJ-16.E35', 'Catalog', andrea);

    // The raw calls of the secretary, a student and a guardian: PERMISSION_DENIED, and nothing is saved for the secretary.
    const luca = await newPage();
    await studentAccepts(page, luca, server, mail, LUCA);
    const mirjam = await newPage();
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    // The values the step names: Oberstufe at Spielhausen, by their ids.
    const school = await withRpc(
      page,
      server,
      async (rpc) =>
        (
          await firstValueFrom(
            rpc.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
          )
        ).settings!,
    );
    const oberstufe = school.levels.find((l) => l.name === 'Oberstufe')!.id;
    const spielhausen = school.sites.find((x) => x.name === 'Spielhausen')!.id;
    for (const who of [andrea, luca, mirjam]) {
      expect(await setScope(who, server, oberstufe, spielhausen)).toMatch(
        new RegExp(`^${GrpcStatus.PERMISSION_DENIED}:`),
      );
    }
    // Nothing is saved: the secretary still has no scope, and the choices of a teacher and the school admin are as before.
    expect(await scopeOf(andrea, server)).toBeUndefined();
    expect(await scopeOf(lukas, server)).toMatchObject({ chosen: false, siteId: spielhausen });
    expect(await scopeOf(page, server)).toMatchObject({ chosen: false, levelId: '', siteId: '' });
    await andrea.goto('/modules?view=all&epoch=all');
    await expect(andrea.getByTestId('modules.count')).toHaveText(modulesOf(21));

    // The school admin has the choice and starts on all levels and sites.
    await openAllModules(page);
    await expect(picked(page, 'level')).toHaveText('Alle Stufen');
    await expect(picked(page, 'site')).toHaveText('Alle Standorte');
    await expect(page.getByTestId('scope.byClass')).toHaveCount(0);
    await expect(page.getByTestId('modules.count')).toHaveText(modulesOf(21));
  });

  test('Ruth Ammann, with no class, starts on all and keeps her own choice; unknown ones and a missing key are refused, Lukas Meier is not touched @UJ-16.E36', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const { lukas } = await setUp({ page, server, newPage });
    const ruthPage = await newPage();
    await signIn(ruthPage, server, mail, ruth.email);

    await openAllModules(ruthPage);
    await expect(picked(ruthPage, 'level')).toHaveText('Alle Stufen');
    await expect(picked(ruthPage, 'site')).toHaveText('Alle Standorte');
    await expect(ruthPage.getByTestId('scope.byClass')).toHaveCount(0);
    await expect(ruthPage.getByTestId('modules.count')).toHaveText(modulesOf(21));
    await ruthPage.getByTestId('modules.catalog').click();
    await expect(ruthPage.getByTestId('catalog.card.title')).toContainText('Epoche 3');
    expect(await offeringsOfEveryGrid(ruthPage)).toEqual(OFFERINGS);

    // Mittelstufe at Lernwil: her own two modules, Velo-Werkstatt (she teaches it) and Backen; Backen alone as an offering; also after a reload.
    await pick(ruthPage, 'Mittelstufe', 'Lernwil');
    await expect(picked(ruthPage, 'grid')).toHaveText(MH);
    await expect(offeringRows(ruthPage)).toHaveText(['Backen']);
    await expect(ruthPage.getByTestId('catalog.count')).toHaveText(count(1));
    await shot('UJ-16.E36', 'Catalog', ruthPage);
    await openAllModules(ruthPage);
    await expect(moduleRows(ruthPage)).toHaveText(withOwn(['Töpfern', 'Zeichnen'], 'Backen', 'Velo-Werkstatt'));
    await expect(ruthPage.getByTestId('modules.count')).toHaveText(modulesOf(4));
    await shot('UJ-16.E36', 'Modules', ruthPage);

    // The raw calls name what is wrong; the saved choice stays.
    const unknown = '00000000-0000-4000-8000-000000000999';
    expect(await setScope(ruthPage, server, unknown, '')).toBe(`${GrpcStatus.NOT_FOUND}:level`);
    expect(await setScope(ruthPage, server, '', unknown)).toBe(`${GrpcStatus.NOT_FOUND}:site`);
    expect(await setScope(ruthPage, server, '', '', '')).toBe(`${GrpcStatus.INVALID_ARGUMENT}:idempotency_key`);
    expect(await setScope(ruthPage, server, 'x', '')).toBe(`${GrpcStatus.INVALID_ARGUMENT}:level_id`);
    await openAllModules(ruthPage);
    await expect(picked(ruthPage, 'level')).toHaveText('Mittelstufe');
    await expect(picked(ruthPage, 'site')).toHaveText('Lernwil');
    await expect(ruthPage.getByTestId('modules.count')).toHaveText(modulesOf(4));

    // Lukas Meier's list still follows his class.
    await openAllModules(lukas);
    await expect(picked(lukas, 'level')).toHaveText('Mittelstufe');
    await expect(picked(lukas, 'site')).toHaveText('Spielhausen');
    await expect(lukas.getByTestId('scope.byClass')).toBeVisible();
  });
});

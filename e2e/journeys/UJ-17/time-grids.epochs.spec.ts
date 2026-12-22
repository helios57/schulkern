import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { expect, test } from '../../fixtures';
import { EPOCH2, withRpc, writeOfferings } from '../../fixtures/catalog';
import { setUpGrids, setUpLevels, setUpSites } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { openEntry } from '../../fixtures/nav';
import { gradePick } from '../../fixtures/roster';
import { seed } from '../../fixtures/seed';
import { createModule, epochOf, moduleId, moveWindow, offer } from '../../fixtures/warnings';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';

// UJ-17.S69, E44, E50: the time grids per site and level (slice 2D.10, board TimeWindows, SettingsSchool and
// Catalog; REQ-CUST-ACAD-038, ADR-27). The school admin uses the session the setup project signed in for real
// (useSession). The sites of UJ-17.S62 and the levels of UJ-17.S71 are the set-up of S69; the grids of the
// seed (backend/internal/seed/grids.go) are made by the admin through the form in S69 and through the RPCs
// in the other steps. The day is 2026-10-06, when the Epoch 2 enrolment window is open.

const grids = seed.grids;
const spielhausen = grids.grids[0]!;
const haupt = grids.grids[1]!;

async function onTheDay(server: Server): Promise<void> {
  await server.clock.set('2026-10-06T09:00:00+02:00');
  await server.quiesce();
}

async function openTimeWindows(page: Page): Promise<void> {
  await openEntry(page, 'settings');
  await expect(page).toHaveURL('/settings');
  await page.getByTestId('settings.timeWindows').click();
  await expect(page).toHaveURL('/settings/time-windows');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Zeitfenster');
}

/** Fills the grid form: a name, a site and a level by their names ("" for all). */
async function fillForm(page: Page, name: string, site: string, level: string): Promise<void> {
  await page.getByTestId('tw.grid.name').fill(name);
  await page.getByTestId('tw.grid.site').selectOption({ label: site || 'Alle Standorte' });
  await page.getByTestId('tw.grid.level').selectOption({ label: level || 'Alle Stufen' });
}

/** The audit rows the settings changes wrote, oldest first: field and after. */
async function settingsAudit(page: Page, server: Server): Promise<[string, string][]> {
  return withRpc(page, server, async (rpc) => {
    const trail = await firstValueFrom(
      rpc.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
        from: undefined,
        to: undefined,
        actorUserId: '',
        actions: ['SETTINGS_CHANGED'],
        overridesOnly: false,
        pageToken: '',
        limit: 0,
      }),
    );
    return trail.entries.map((e) => [e.field, e.after] as [string, string]).reverse();
  });
}

test.describe('UJ-17 the time grids per site and level', () => {
  test('two grids for the Mittelstufe of two sites are added; the page switches between three grids; the catalog offers Zeitraster @UJ-17.S69 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await onTheDay(server);
    await useSession(page, 'karin');
    await withRpc(page, server, async (rpc) => {
      await setUpSites(rpc);
      await setUpLevels(rpc);
      await writeOfferings(rpc, 2, EPOCH2);
    });
    await server.quiesce();
    const mailed = await mail.recipients();
    await openTimeWindows(page);

    // Before the first new grid the page shows the windows without a grid name, switcher or scope.
    await expect(page.getByTestId('tw.total')).toHaveText(`${seed.lists.timeWindows.length} Zeitfenster pro Woche`);
    await expect(page.getByTestId('tw.grid.select')).toHaveCount(0);
    await expect(page.getByTestId('tw.grid.scope')).toHaveCount(0);
    await expect(page.getByTestId('tw.grid.add')).toBeVisible();

    // Raster hinzufügen: the grid, then its windows on Monday, copied onto the other days.
    for (const def of [spielhausen, haupt]) {
      await page.getByTestId('tw.grid.add').click();
      await fillForm(page, def.name, def.site, def.level);
      await page.getByTestId('tw.grid.save').click();
      await expect(page.getByTestId('tw.grid.form')).toHaveCount(0);
      await expect(page.getByTestId('tw.grid.select').locator('option:checked')).toHaveText(def.name);
      await expect(page.getByTestId('tw.grid.scope')).toHaveText(`${def.site} · ${def.level}`);
      for (const [i, w] of def.windows.entries()) {
        await page.getByTestId('tw.add').click();
        const row = page.getByTestId('tw.row').nth(i);
        await row.getByTestId('tw.row.start').fill(w.start);
        await row.getByTestId('tw.row.end').fill(w.end);
      }
      for (const d of ['Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag']) {
        await page.getByTestId('tw.copy.day').filter({ hasText: d }).click();
      }
      await page.getByTestId('tw.copy').click();
      await page.getByTestId('tw.save').click();
      await expect(page.getByTestId('tw.state')).toHaveText('Gespeichert');
      await expect(page.getByTestId('tw.total')).toHaveText(`${def.windows.length * 5} Zeitfenster pro Woche`);
    }

    // Three grids, each with its scope line, week preview and the classes it reaches.
    const select = page.getByTestId('tw.grid.select');
    const options = select.locator('option');
    await expect(options).toHaveText([grids.defaultName, haupt.name, spielhausen.name]);
    const classes = page.getByTestId('tw.grid.classes');
    const preview = page.getByTestId('tw.preview').getByTestId('ui.weekgrid.block');
    await select.selectOption({ label: grids.defaultName });
    await expect(page.getByTestId('tw.grid.scope')).toHaveText('Alle Standorte · Alle Stufen');
    await expect(classes).toHaveText('Erreichte Klassen: Basisstufe, OS 7/8, OS 8/9');
    await expect(preview).toHaveCount(seed.lists.timeWindows.length);
    await expect(preview.filter({ hasText: 'Coaching' })).toHaveCount(2);
    await select.selectOption({ label: spielhausen.name });
    await expect(page.getByTestId('tw.grid.scope')).toHaveText('Spielhausen · Mittelstufe');
    await expect(classes).toHaveText('Erreichte Klassen: 3./4. Klasse');
    await expect(preview).toHaveCount(15);
    await select.selectOption({ label: haupt.name });
    await expect(page.getByTestId('tw.grid.scope')).toHaveText('Lernwil · Mittelstufe');
    await expect(classes).toHaveText('Erreichte Klassen: 5./6. Klasse');
    await expect(page.getByTestId('tw.row').nth(0).getByTestId('tw.row.start')).toHaveValue(haupt.windows[0]!.start);
    await shot('UJ-17.S69', 'TimeWindows');

    // One audit row per grid and its windows; nobody is told.
    const trail = await settingsAudit(page, server);
    const own = trail.filter(([field]) => field.startsWith('time_grid') || field.startsWith('time_windows:'));
    expect(own.map(([field]) => field)).toEqual([
      'time_grid',
      `time_windows:${spielhausen.name}`,
      'time_grid',
      `time_windows:${haupt.name}`,
    ]);
    await server.quiesce();
    expect(await mail.recipients()).toEqual(mailed);

    // Katalog offers Zeitraster and draws the Standardraster, which every Epoch 2 offering uses.
    await page.getByTestId('shell.nav.modules').click();
    await expect(page).toHaveURL(/\/modules\/catalog$/);
    const catalogGrid = page.getByTestId('catalog.grid');
    await expect(catalogGrid.locator('option')).toHaveText([grids.defaultName, haupt.name, spielhausen.name]);
    await expect(catalogGrid.locator('option:checked')).toHaveText(grids.defaultName);
    await expect(page.getByTestId('catalog.row').first()).toBeVisible();
    await shot('UJ-17.S69', 'Catalog');
  });

  test('a second grid for the same site and level is refused; a grid that offerings use stays, an unused one goes @UJ-17.E44', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await onTheDay(server);
    await useSession(page, 'karin');
    // Werken is released in Epoch 3 on Mittelstufe Spielhausen, and its draft is the offering of Epoch 4.
    await withRpc(page, server, async (rpc) => {
      const ids = await setUpGrids(rpc);
      const werken = await createModule(rpc, 'Werken', 'Werken', ModuleKind.MODULE_KIND_GUIDED, 10);
      const epoch3 = await moveWindow(rpc, 3, '2026-10-01', '2026-12-11');
      await offer(rpc, werken, 'Lukas Meier', {
        epochId: epoch3,
        weekday: 4,
        firstWindow: 1,
        lastWindow: 1,
        gridId: ids[spielhausen.name]!,
      });
      const epoch4 = await epochOf(rpc, 4);
      await offer(
        rpc,
        await moduleId(rpc, 'Werken'),
        'Lukas Meier',
        { epochId: epoch4.id, weekday: 4, firstWindow: 1, lastWindow: 1, gridId: ids[spielhausen.name]! },
        false,
      );
    });
    await server.quiesce();
    const mailed = await mail.recipients();
    await openTimeWindows(page);
    const select = page.getByTestId('tw.grid.select');
    await expect(select.locator('option')).toHaveText([grids.defaultName, haupt.name, spielhausen.name]);

    // The same site and level: refused next to the level, nothing saved.
    await page.getByTestId('tw.grid.add').click();
    await fillForm(page, grids.clashGrid, spielhausen.site, spielhausen.level);
    await page.getByTestId('tw.grid.save').click();
    await expect(page.getByTestId('tw.grid.error.level')).toHaveText(
      `Für ${spielhausen.site} gibt es schon ein Raster für diese Stufe: «${spielhausen.name}».`,
    );
    await expect(select.locator('option')).toHaveCount(3);
    await page.getByTestId('tw.grid.cancel').click();

    // Raster entfernen on the grid two offerings use: refused with the number, the grid stays.
    await select.selectOption({ label: spielhausen.name });
    await page.getByTestId('tw.grid.remove').click();
    await expect(page.getByTestId('tw.grid.removeError')).toHaveText(
      `Das Raster «${spielhausen.name}» wird von 2 Angeboten genutzt. Es kann darum nicht entfernt werden. Verschiebe die Angebote zuerst auf ein anderes Raster oder sage sie ab.`,
    );
    await expect(select.locator('option')).toHaveCount(3);
    await shot('UJ-17.E44', 'TimeWindows');

    // The Standardraster has no Raster entfernen; an unused grid goes at once.
    await select.selectOption({ label: grids.defaultName });
    await expect(page.getByTestId('tw.grid.remove')).toHaveCount(0);
    await page.getByTestId('tw.grid.add').click();
    await fillForm(page, grids.clashGrid, spielhausen.site, '');
    await page.getByTestId('tw.grid.save').click();
    await expect(select.locator('option')).toHaveCount(4);
    await page.getByTestId('tw.grid.remove').click();
    await expect(select.locator('option')).toHaveCount(3);
    await expect(select.locator('option:checked')).toHaveText(grids.defaultName);
    await server.quiesce();
    expect(await mail.recipients()).toEqual(mailed);
  });

  test('a level a grid names cannot be removed; a narrower range moves classes to other grids @UJ-17.E50', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await onTheDay(server);
    await useSession(page, 'karin');
    await withRpc(page, server, async (rpc) => {
      await setUpGrids(rpc);
    });
    await server.quiesce();
    const mailed = await mail.recipients();
    await openEntry(page, 'settings');
    await expect(page).toHaveURL('/settings');
    const card = page.getByTestId('settings.levels');
    await card.getByTestId('settings.levels.edit').click();
    const rows = card.getByTestId('settings.level');
    const names = rows.getByTestId('settings.level.name');
    const mittel = grids.levels[1]!;
    await expect(names).toHaveCount(2 + grids.levels.length);

    // Removing Mittelstufe: refused, nothing saved.
    await rows.nth(3).getByTestId('settings.level.remove').click();
    await card.getByTestId('settings.levels.save').click();
    await expect(card.getByTestId('settings.levels.failed')).toHaveText(
      `Die Stufe «${mittel.name}» wird von 2 Zeitrastern genutzt. Sie kann darum nicht entfernt werden. Gib den Zeitrastern zuerst eine andere Stufe.`,
    );
    await expect(card.getByTestId('settings.levels.saved')).toHaveText('');
    await shot('UJ-17.E50', 'SettingsSchool');
    await page.reload();

    // A narrower range is saved with the warning that counts the students of the grades left out.
    const narrow = grids.narrowMittelstufe;
    await card.getByTestId('settings.levels.edit').click();
    await rows
      .nth(3)
      .getByTestId('settings.level.to')
      .selectOption({ label: gradePick(narrow.to) });
    await card.getByTestId('settings.levels.save').click();
    await expect(card.getByTestId('settings.levels.saved')).toHaveText('Gespeichert um 09:00');
    const left = seed.roster.students.filter((s) => s.grade > narrow.to && s.grade <= mittel.to).length;
    await expect(card.getByTestId('settings.levels.warning')).toHaveText(
      `${left} Schülerinnen und Schüler der Klassenstufen ${gradePick(narrow.to + 1)} und ${gradePick(mittel.to)} gehören zu keiner Stufe.`,
    );
    await shot('UJ-17.E50', 'SettingsSchool');

    // Zeitfenster: Mittelstufe Lernwil reaches no class, the Standardraster also lists 5./6. Klasse.
    await page.getByTestId('settings.timeWindows').click();
    const select = page.getByTestId('tw.grid.select');
    await select.selectOption({ label: haupt.name });
    await expect(page.getByTestId('tw.grid.classes')).toHaveText('Erreichte Klassen: keine');
    await select.selectOption({ label: grids.defaultName });
    await expect(page.getByTestId('tw.grid.classes')).toContainText('5./6. Klasse');
    await shot('UJ-17.E50', 'TimeWindows');

    // One audit row for the narrower range; no time of an offering changes, nobody is told.
    const trail = await settingsAudit(page, server);
    expect(trail.filter(([field]) => field === 'levels')).toHaveLength(2);
    await server.quiesce();
    expect(await mail.recipients()).toEqual(mailed);
  });
});

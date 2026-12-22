import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { setUpGrids } from '../../fixtures/grids';
import { ANGEBOTE, GREEN, ORANGE, saveArten } from '../../fixtures/kinds';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { noticeCount } from '../../fixtures/weekplans';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, epochOf, moduleId, moveWindow, offer } from '../../fixtures/warnings';

// UJ-14.S33, S34, E33: the word Modulform, the sixth Modulform Angebot (always a fixed time, no weekly hours) and the Art that
// is chosen at the module and taken over by its offerings (wishes #184 and #354, feature epochs, boards ModuleEdit, OfferingEdit,
// Modules and Catalog; REQ-CUST-ACAD-007, -039, ADR-27). Lukas (UP-04) uses the session the setup project signed in for real.

const catalog = CatalogServiceDefinition;
const spielhausen = seed.grids.grids[0]!;

const card = (page: Page, title: string) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(title, { exact: true }) });

/** Fills the form of a new module of the Modulform Angebot. */
async function newAngebot(page: Page, title: string, description: string): Promise<void> {
  await page.getByTestId('modules.create').click();
  await page.getByTestId('moduleEdit.title').fill(title);
  await page.getByTestId('moduleEdit.subject').selectOption({ label: 'ohne Fach' });
  await page.getByTestId('moduleEdit.kind').selectOption({ label: 'Angebot' });
  await page.getByTestId('moduleEdit.description').fill(description);
}

test.describe('UJ-14 the Modulform Angebot and the Art of a module', () => {
  test('Tanzen: the Modulform Angebot without weekly hours, offered with a fixed time, WS – in the list of the epoch @UJ-14.S33 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'lukas');
    const before = await mail.recipients();
    const notices = await noticeCount(page, server);
    await page.getByTestId('shell.nav.modules').click();
    await newAngebot(page, 'Tanzen', 'Wir lernen einfache Tänze aus aller Welt.');

    // The field is called Modulform and lists six; an Angebot has no weekly hours.
    const kind = page.getByLabel('Modulform', { exact: true });
    await expect(kind.locator('option')).toHaveText([
      'Treffpunkt',
      'Treffpunkt mit Aufträgen',
      'Selbstauftrag',
      'Selbstmodul',
      'Lernzeit/Blockzeit',
      'Angebot',
    ]);
    await expect(
      page.getByText(
        'Kurs nach Interesse, zum Beispiel Tanzen oder Kochen. Hat immer eine feste Zeit und zählt keine Wochenstunden.',
      ),
    ).toBeVisible();
    await expect(page.getByTestId('moduleEdit.ws')).toHaveCount(0);
    await expect(page.getByTestId('moduleEdit.noWs')).toHaveText('Diese Modulform zählt keine Wochenstunden.');
    await shot('UJ-14.S33', 'ModuleEdit');
    await page.getByTestId('moduleEdit.save').click();
    await expect(page.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');

    // Its offering always has a fixed time.
    await page.getByTestId('moduleEdit.offer').click();
    await expect(page.getByTestId('offeringEdit.epoch').locator('option:checked')).toContainText('Epoche 2');
    await expect(page.getByTestId('offeringEdit.type').locator('option')).toHaveText(['Angebot']);
    await expect(page.getByTestId('offeringEdit.noFixedTime')).toHaveCount(0);
    await page.getByTestId('offeringEdit.cell.1.1').click();
    await shot('UJ-14.S33', 'OfferingEdit');
    await page.getByTestId('offeringEdit.release').click();
    await expect(page.getByTestId('offeringEdit.released')).toBeVisible();

    await page.goto('/modules');
    await expect(card(page, 'Tanzen').getByTestId('modules.card.meta')).toHaveText('ohne Fach · Angebot');
    await expect(card(page, 'Tanzen').getByTestId('modules.card.time')).toHaveText('Mo 08:30–09:30');
    await shot('UJ-14.S33', 'Modules');

    // The offerings of the epoch, filtered by the Modulform.
    await page.getByTestId('modules.catalog').click();
    await page.getByLabel('Modulform', { exact: true }).selectOption({ label: 'Angebot' });
    await expect(page.getByTestId('catalog.row.title')).toHaveText(['Tanzen']);
    await expect(page.getByTestId('catalog.row.ws')).toHaveText('–');
    await shot('UJ-14.S33', 'Catalog');

    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
    expect(await noticeCount(page, server)).toBe(notices);
  });

  test('Kochen: the Art chosen at the module is taken over by the offering, with a hint on a grid without it, and can be changed @UJ-14.S34 @phone', async ({
    page,
    server,
    newPage,
    mail,
    shot,
  }) => {
    await server.clock.set('2026-12-01T09:00:00+01:00');
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    await withRpc(office, server, async (admin) => {
      const grids = await setUpGrids(admin);
      await saveArten(admin, grids[spielhausen.name]!, ANGEBOTE);
      await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
    });
    await useSession(page, 'lukas');
    await server.quiesce();
    const before = await mail.recipients();
    const notices = await noticeCount(page, server);

    await page.getByTestId('shell.nav.modules').click();
    await newAngebot(page, 'Kochen für Gross und Klein', 'Wir kochen ein einfaches Menü.');
    const moduleArt = page.getByTestId('moduleEdit.art');
    const none = 'Keine Vorgabe (erste Art des Zeitrasters)';
    await expect(moduleArt.locator('option')).toHaveText([none, 'Angebot', 'draussen', 'Kochen']);
    await moduleArt.selectOption({ label: 'Kochen' });
    // Another Modulform has none of these names, and the choice starts over.
    await page.getByTestId('moduleEdit.kind').selectOption({ label: 'Treffpunkt' });
    await expect(moduleArt.locator('option')).toHaveText([none]);
    await page.getByTestId('moduleEdit.kind').selectOption({ label: 'Angebot' });
    await moduleArt.selectOption({ label: 'Kochen' });
    await shot('UJ-14.S34', 'ModuleEdit');
    await page.getByTestId('moduleEdit.save').click();
    await expect(page.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');

    // The offering form starts on the grid that has Kochen, with Kochen filled in; the Standardraster has no Art of that name.
    await page.getByTestId('moduleEdit.offer').click();
    const art = page.getByTestId('offeringEdit.type');
    const missing = page.getByTestId('offeringEdit.type.missing');
    const grid = page.getByTestId('offeringEdit.timeGrid');
    await expect(grid.locator('option:checked')).toHaveText(spielhausen.name);
    await expect(art.locator('option:checked')).toHaveText('Kochen');
    await expect(missing).toHaveCount(0);
    await grid.selectOption({ label: seed.grids.defaultName });
    await expect(missing).toHaveText('Art «Kochen» gibt es in diesem Raster nicht.');
    await expect(art.locator('option:checked')).toHaveText('Angebot');
    await shot('UJ-14.S34', 'OfferingEdit');
    await grid.selectOption({ label: spielhausen.name });
    await expect(missing).toHaveCount(0);
    await expect(art.locator('option')).toHaveText(['Angebot', 'draussen', 'Kochen']);
    await expect(art.locator('option:checked')).toHaveText('Kochen');
    await page.getByTestId('offeringEdit.cell.1.1').click();
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page).toHaveURL(/[?&]offering=/);
    const form = page.url();
    // The saved draft has Kochen; on the Standardraster, which has no Art of that name, the field says what families would see there.
    await grid.selectOption({ label: seed.grids.defaultName });
    await expect(missing).toHaveText('Art «Kochen» gibt es in diesem Raster nicht.');
    await expect(art.locator('option')).toHaveText(['Angebot']);

    const type = card(page, 'Kochen für Gross und Klein').getByTestId('modules.card.type');
    const shows = async (label: string, colour: number) => {
      await page.goto('/modules');
      await expect(type).toHaveText(label);
      await expect(type).toHaveAttribute('data-colour', String(colour));
    };
    await shows('Kochen', ORANGE);
    await shot('UJ-14.S34', 'Modules');
    // The offering takes another Art, and the module's again.
    for (const [label, colour] of [
      ['draussen', GREEN],
      ['Kochen', ORANGE],
    ] as const) {
      await page.goto(form);
      await art.selectOption({ label });
      await page.getByTestId('offeringEdit.saveDraft').click();
      await expect(page.getByTestId('offeringEdit.status')).toContainText('Als Entwurf gespeichert.');
      await shows(label, colour);
    }

    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
    expect(await noticeCount(page, server)).toBe(notices);
  });

  test('an Angebot without a fixed time is refused, by the call and when an existing module becomes one @UJ-14.E33', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const { epochId, tanzen } = await withRpc(office, server, async (admin) => {
      const epochId = (await epochOf(admin, 2)).id;
      await offer(admin, await moduleId(admin, 'Holzwerkstatt III'), 'Lukas Meier', { epochId, noFixedTime: true });
      return { epochId, tanzen: await createModule(admin, 'Tanzen', '', ModuleKind.MODULE_KIND_OFFER, 0) };
    });
    await useSession(page, 'lukas');
    const notices = await noticeCount(page, server);
    const rpc = await rawRpc(page.request, server.url);
    try {
      const refused = await firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.createOffering, {
          idempotencyKey: crypto.randomUUID(),
          moduleId: tanzen,
          teacherId: '',
          fields: OfferingFields.fromPartial({ epochId, noFixedTime: true }),
        }),
      ).then(
        () => 'saved',
        (error: { code?: GrpcStatus; message?: string }) => [error.code, error.message],
      );
      expect(refused).toEqual([GrpcStatus.INVALID_ARGUMENT, 'offer_needs_time']);
    } finally {
      rpc.close();
    }

    await page.getByTestId('shell.nav.modules').click();
    await card(page, 'Holzwerkstatt III').getByTestId('modules.card.edit').click();
    await page.getByTestId('moduleEdit.kind').selectOption({ label: 'Angebot' });
    await page.getByTestId('moduleEdit.save').click();
    await expect(page.getByTestId('moduleEdit.failed')).toHaveText(
      'Nicht gespeichert: Die Modulform «Angebot» braucht eine feste Zeit, aber in Epoche 2 hat dieses Modul ein Angebot ohne feste Zeit. Gib ihm zuerst eine Zeit.',
    );
    await shot('UJ-14.E33', 'ModuleEdit');
    await page.reload();
    await expect(page.getByTestId('moduleEdit.kind').locator('option:checked')).toHaveText('Treffpunkt');
    await expect(page.getByTestId('moduleEdit.ws').locator('[aria-pressed="true"]')).toHaveCount(1);
    await server.quiesce();
    expect(await noticeCount(page, server)).toBe(notices);
  });
});

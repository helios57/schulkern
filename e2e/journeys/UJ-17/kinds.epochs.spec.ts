import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { gridId, setUpGrids } from '../../fixtures/grids';
import { BLUE, GREEN, ORANGE, saveArten, setUpArten } from '../../fixtures/kinds';
import { useSession } from '../../fixtures/login';
import { noticeCount } from '../../fixtures/weekplans';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { epochOf, moduleId, moveWindow, offer } from '../../fixtures/warnings';

// UJ-17.S70, E45: the kinds (*Art*) of a time grid and their colours (slice 2D.11, feature epochs, boards TimeWindows and
// Modules; REQ-CUST-ACAD-039, ADR-27). Karin (UP-09) and Lukas (UP-04) use the sessions the setup project signed in for
// real (useSession); Andrea is the secretary (UP-12). The grids of UJ-17.S69 and the Epoch 3 offerings are written by the
// school admin through the domain services; the day is 2026-12-01.

const catalog = CatalogServiceDefinition;
const DAY = '2026-12-01T09:00:00+01:00';
const spielhausen = seed.grids.grids[0]!.name;
const lernwil = seed.grids.grids[1]!.name;
const GUIDED = ModuleKind.MODULE_KIND_GUIDED;
const TASKS = ModuleKind.MODULE_KIND_GUIDED_TASKS;
const STUDY = ModuleKind.MODULE_KIND_STUDY_TIME;
const BUILT_IN = [
  'Treffpunkt',
  'Treffpunkt mit Aufträgen',
  'Selbstauftrag',
  'Selbstmodul',
  'Lernzeit/Blockzeit',
  'Angebot',
];

const row = (page: Page, kind: ModuleKind) => page.locator(`[data-e2e="kinds.row"][data-kind="${kind}"]`);
const swatch = (page: Page, kind: ModuleKind, n: number) =>
  row(page, kind).locator(`[data-e2e="kinds.row.colour"][data-n="${n}"]`);
const labels = (page: Page) => page.getByTestId('kinds.row.label');
/** The labels of the rows, in order, as the fields hold them. */
async function expectLabels(page: Page, list: readonly string[]): Promise<void> {
  await expect(labels(page)).toHaveCount(list.length);
  for (const [i, text] of list.entries()) await expect(labels(page).nth(i)).toHaveValue(text);
}
const code = (call: Promise<unknown>) =>
  call.then(
    () => GrpcStatus.OK,
    (error: { code?: GrpcStatus }) => error.code,
  );

/** The grids and the Epoch 3 offerings Lukas shows in *Meine Module*: Holzwerkstatt II and Mathematik: Prozentrechnen. */
async function world(admin: RawRpc): Promise<Record<string, string>> {
  const grids = await setUpGrids(admin);
  const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
  await offer(admin, await moduleId(admin, 'Holzwerkstatt II'), 'Lukas Meier', {
    epochId,
    weekday: 2,
    firstWindow: 4,
    lastWindow: 5,
  });
  await offer(admin, await moduleId(admin, 'Mathematik: Prozentrechnen'), 'Lukas Meier', {
    epochId,
    weekday: 1,
    firstWindow: 1,
    lastWindow: 1,
  });
  return grids;
}

test.describe('UJ-17 kinds of a time grid', () => {
  test("Arten with colours per grid: saved, audited, nobody told, live in the teacher's Meine Module @UJ-17.S70 @phone", async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    await world(admin).finally(() => admin.close());
    await server.quiesce();
    const mailBefore = await mail.recipients();
    // UP-04 has Meine Module open in a second browser.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    const noticesBefore = await noticeCount(teacher, server);
    await teacher.getByTestId('shell.nav.modules').click();
    const card = (title: string) =>
      teacher
        .getByTestId('modules.card')
        .filter({ has: teacher.getByTestId('modules.card.title').getByText(title, { exact: true }) });
    await expect(card('Holzwerkstatt II').getByTestId('modules.card.offering')).toHaveCount(1);
    await expect(card('Holzwerkstatt II').getByTestId('modules.card.type')).toHaveCount(0);

    // Every grid starts with the six Modulformen under their built-in labels, without colour.
    await page.goto('/settings/time-windows');
    await page.getByTestId('tw.grid.select').selectOption({ label: seed.grids.defaultName });
    await expectLabels(page, BUILT_IN);
    await expect(page.locator('[data-e2e="kinds.row"] [data-e2e="kinds.row.colour"][aria-pressed="true"]')).toHaveCount(
      6,
    );
    await expect(
      page.locator('[data-e2e="kinds.row"] [data-e2e="kinds.row.colour"][data-n="0"][aria-pressed="true"]'),
    ).toHaveCount(6);

    // The Standardraster: Treffpunkt becomes Input (Blau), Werkstatt is added to Treffpunkt (Grün), Treffpunkt mit Aufträgen
    // becomes Input mit Auftrag (Orange).
    await row(page, GUIDED).getByTestId('kinds.row.label').fill('Input');
    await swatch(page, GUIDED, BLUE).click();
    await expect(row(page, GUIDED).getByTestId('kinds.row.colourName')).toHaveText('Blau');
    await page.getByTestId('kinds.add.kind').selectOption({ label: 'Treffpunkt' });
    await page.getByTestId('kinds.add').click();
    await expect(page.getByTestId('kinds.row')).toHaveCount(7);
    // The new Art is the last row, on the screen and with the cursor in its name (issue #359).
    const fresh = page.getByTestId('kinds.row').last();
    await expect(fresh.getByTestId('kinds.row.kind')).toHaveText('Treffpunkt');
    await expect(fresh.getByTestId('kinds.row.label')).toBeFocused();
    await expect(fresh.getByTestId('kinds.row.label')).toBeInViewport({ ratio: 1 });
    await row(page, GUIDED).nth(1).getByTestId('kinds.row.label').fill('Werkstatt');
    await row(page, GUIDED).nth(1).locator(`[data-e2e="kinds.row.colour"][data-n="${GREEN}"]`).click();
    await row(page, TASKS).getByTestId('kinds.row.label').fill('Input mit Auftrag');
    await swatch(page, TASKS, ORANGE).click();
    await shot('UJ-17.S70', 'TimeWindows');
    await page.getByTestId('kinds.save').click();
    await expect(page.getByTestId('kinds.note')).toHaveText('Gespeichert um 09:00');
    await expect(page.getByTestId('kinds.note')).toBeInViewport({ ratio: 1 });
    await expectLabels(page, [
      'Input',
      'Werkstatt',
      'Input mit Auftrag',
      'Selbstauftrag',
      'Selbstmodul',
      'Lernzeit/Blockzeit',
      'Angebot',
    ]);
    await expect(page.getByTestId('kinds.row.kind')).toHaveText([
      'Treffpunkt',
      'Treffpunkt',
      'Treffpunkt mit Aufträgen',
      'Selbstauftrag',
      'Selbstmodul',
      'Lernzeit/Blockzeit',
      'Angebot',
    ]);
    await expect(
      row(page, GUIDED).first().locator('[data-e2e="kinds.row.colour"][aria-pressed="true"]'),
    ).toHaveAttribute('data-n', String(BLUE));
    await shot('UJ-17.S70', 'TimeWindows');

    // Mittelstufe Spielhausen: Lernzeit/Blockzeit becomes Blockzeit (Grün); the other five stay as they are.
    await page.getByTestId('tw.grid.select').selectOption({ label: spielhausen });
    await expectLabels(page, BUILT_IN);
    await row(page, STUDY).getByTestId('kinds.row.label').fill('Blockzeit');
    await swatch(page, STUDY, GREEN).click();
    await page.getByTestId('kinds.save').click();
    await expect(page.getByTestId('kinds.note')).toHaveText('Gespeichert um 09:00');
    await expectLabels(page, ['Blockzeit', ...BUILT_IN.slice(0, 4), 'Angebot']);
    // Mittelstufe Lernwil is unchanged.
    await page.getByTestId('tw.grid.select').selectOption({ label: lernwil });
    await expectLabels(page, BUILT_IN);

    // Live in UP-04's Meine Module, without a reload: Input in blue, Input mit Auftrag in orange.
    const holz = card('Holzwerkstatt II').getByTestId('modules.card.type');
    await expect(holz).toHaveText('Input');
    await expect(holz).toHaveAttribute('data-colour', String(BLUE));
    const mathe = card('Mathematik: Prozentrechnen').getByTestId('modules.card.type');
    await expect(mathe).toHaveText('Input mit Auftrag');
    await expect(mathe).toHaveAttribute('data-colour', String(ORANGE));
    await shot('UJ-17.S70', 'Modules', teacher);

    // One audit row per change (four); nobody is told.
    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    await expect(page.getByTestId('people.dashboard.audit.what').filter({ hasText: 'Art «' })).toHaveText([
      'Art «Blockzeit» hinzugefügt (Grün)',
      'Art «Input mit Auftrag» hinzugefügt (Orange)',
      'Art «Werkstatt» hinzugefügt (Grün)',
      'Art «Input» hinzugefügt (Blau)',
    ]);
    await server.quiesce();
    expect(await mail.recipients()).toEqual(mailBefore);
    expect(await noticeCount(teacher, server)).toBe(noticesBefore);
  });

  test('a used Art is not removable, a taken label is refused, the secretary and the teacher are denied; an unused Art goes at once @UJ-17.E45', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    const ids = await world(admin)
      .then(async (grids) => {
        const arten = await setUpArten(admin, grids);
        // Holzwerkstatt III of UJ-14.S27: released with the Art Werkstatt.
        const epochId = (
          await firstValueFrom(admin.transport.request(catalog, catalog.methods.listEpochs, { yearId: '' }))
        ).epochs.find((e) => e.number === 3)!.id;
        await offer(admin, await moduleId(admin, 'Holzwerkstatt III'), 'Lukas Meier', {
          epochId,
          weekday: 4,
          ownStart: '13:45',
          ownEnd: '15:15',
          typeId: arten['Werkstatt']!,
        });
        return arten;
      })
      .finally(() => admin.close());
    await server.quiesce();
    const before = await mail.recipients();

    await page.goto('/settings/time-windows');
    await page.getByTestId('tw.grid.select').selectOption({ label: seed.grids.defaultName });
    await expectLabels(page, [
      'Input',
      'Werkstatt',
      'Input mit Auftrag',
      'Selbstauftrag',
      'Selbstmodul',
      'Lernzeit/Blockzeit',
      'Angebot',
    ]);

    // Entfernen on Werkstatt, which Holzwerkstatt III names: refused with the number.
    await row(page, GUIDED).nth(1).getByTestId('kinds.row.remove').click();
    await expect(page.getByTestId('kinds.row.error')).toHaveText(
      'Die Art «Werkstatt» wird von 1 Angebot genutzt. Sie kann darum nicht entfernt werden.',
    );
    await expectLabels(page, [
      'Input',
      'Werkstatt',
      'Input mit Auftrag',
      'Selbstauftrag',
      'Selbstmodul',
      'Lernzeit/Blockzeit',
      'Angebot',
    ]);
    await shot('UJ-17.E45', 'TimeWindows');

    // A second Art named Input in the same grid: refused next to the field, nothing is saved.
    await page.getByTestId('kinds.add.kind').selectOption({ label: 'Treffpunkt' });
    await page.getByTestId('kinds.add').click();
    await expect(page.getByTestId('kinds.row')).toHaveCount(8);
    const fresh = page.locator('[data-e2e="kinds.row"][data-new]');
    await fresh.getByTestId('kinds.row.label').fill('Input');
    await page.getByTestId('kinds.save').click();
    await expect(fresh.locator('.sk-error')).toHaveText('Diese Art gibt es in diesem Raster schon.');
    await shot('UJ-17.E45', 'TimeWindows');
    await page.reload();
    await page.getByTestId('tw.grid.select').selectOption({ label: seed.grids.defaultName });
    await expectLabels(page, [
      'Input',
      'Werkstatt',
      'Input mit Auftrag',
      'Selbstauftrag',
      'Selbstmodul',
      'Lernzeit/Blockzeit',
      'Angebot',
    ]);

    // The secretary and the teacher call SaveOfferingTypes through the raw RPC: PERMISSION_DENIED, the list stays.
    const def = await withRpc(page, server, (rpc) => gridId(rpc, seed.grids.defaultName));
    for (const who of ['andrea', 'lukas'] as const) {
      const other = await newPage();
      await useSession(other, who);
      const rpc = await rawRpc(other.request, server.url);
      try {
        expect(await code(saveArten(rpc, def, [{ label: 'Heimlich', kind: GUIDED, colour: 0 }]))).toBe(
          GrpcStatus.PERMISSION_DENIED,
        );
        expect(
          await code(
            firstValueFrom(
              rpc.transport.request(catalog, catalog.methods.deleteOfferingType, {
                idempotencyKey: crypto.randomUUID(),
                id: ids['Input']!,
              }),
            ),
          ),
        ).toBe(GrpcStatus.PERMISSION_DENIED);
        // Everyone reads the Arten.
        expect(
          (await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listOfferingTypes, { gridId: def })))
            .types,
        ).toHaveLength(3);
      } finally {
        rpc.close();
      }
    }

    // A colour outside 1-12 and a label over 30 characters are refused by the server.
    const rpc = await rawRpc(page.request, server.url);
    try {
      const refused = async (label: string, colour: number) =>
        firstValueFrom(
          rpc.transport.request(catalog, catalog.methods.saveOfferingTypes, {
            idempotencyKey: crypto.randomUUID(),
            opened: [],
            gridId: def,
            types: [{ id: '', gridId: def, label, kind: GUIDED, colour, uses: 0 }],
          }),
        ).then(
          () => 'saved',
          (error: { code?: GrpcStatus; message?: string }) => `${error.code}:${error.message}`,
        );
      expect(await refused('Farbe', 13)).toBe(`${GrpcStatus.INVALID_ARGUMENT}:colour`);
      expect(await refused('x'.repeat(31), 0)).toBe(`${GrpcStatus.INVALID_ARGUMENT}:label`);
    } finally {
      rpc.close();
    }

    // An unused Art goes at once; its kind shows the built-in label again.
    await row(page, TASKS).getByTestId('kinds.row.remove').click();
    await expectLabels(page, [
      'Input',
      'Werkstatt',
      'Treffpunkt mit Aufträgen',
      'Selbstauftrag',
      'Selbstmodul',
      'Lernzeit/Blockzeit',
      'Angebot',
    ]);
    await expect(row(page, TASKS).getByTestId('kinds.row.remove')).toHaveCount(0);
    await shot('UJ-17.E45', 'TimeWindows');

    // Nothing but the one removal was written, and nobody was told.
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
    await page.getByTestId('shell.nav.overview').click();
    await expect(page.getByTestId('people.dashboard.audit.what').filter({ hasText: 'Art «' }).first()).toHaveText(
      'Art «Input mit Auftrag» entfernt',
    );
    const left = await withRpc(page, server, (rpc) =>
      firstValueFrom(rpc.transport.request(catalog, catalog.methods.listOfferingTypes, { gridId: '' })),
    );
    expect(left.types.map((t) => t.label).sort()).toEqual(['Blockzeit', 'Input', 'Werkstatt']);

    // An Art added to a kind without a stored Art keeps the built-in label of that kind: Lernwil has none yet.
    await page.goto('/settings/time-windows');
    await page.getByTestId('tw.grid.select').selectOption({ label: lernwil });
    await page.getByTestId('kinds.add.kind').selectOption({ label: 'Treffpunkt' });
    await page.getByTestId('kinds.add').click();
    await row(page, GUIDED).nth(1).getByTestId('kinds.row.label').fill('Werkstatt');
    await swatch(page, GUIDED, GREEN).nth(1).click();
    await page.getByTestId('kinds.save').click();
    await expect(page.getByTestId('kinds.note')).toHaveText('Gespeichert um 09:00');
    await expectLabels(page, ['Treffpunkt', 'Werkstatt', ...BUILT_IN.slice(1)]);
    const haupt = await withRpc(page, server, async (rpc) =>
      firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.listOfferingTypes, {
          gridId: await gridId(rpc, lernwil),
        }),
      ),
    );
    // The built-in label is not stored as text: the first row has an empty label.
    expect(haupt.types.map((t) => [t.label, t.colour])).toEqual([
      ['', 0],
      ['Werkstatt', GREEN],
    ]);

    // Only the built-in row of Treffpunkt is recoloured on Mittelstufe Spielhausen: Meine Module shows the built-in label in
    // that colour, never a colour without a name.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await withRpc(page, server, async (rpc) => {
      const epoch = (await epochOf(rpc, 3)).id;
      await offer(rpc, await moduleId(rpc, 'Holzwerkstatt I'), 'Lukas Meier', {
        epochId: epoch,
        weekday: 4,
        firstWindow: 1,
        lastWindow: 1,
        gridId: await gridId(rpc, spielhausen),
      });
    });
    await page.goto('/settings/time-windows');
    await page.getByTestId('tw.grid.select').selectOption({ label: spielhausen });
    await swatch(page, GUIDED, ORANGE).click();
    await page.getByTestId('kinds.save').click();
    await expect(page.getByTestId('kinds.note')).toHaveText('Gespeichert um 09:00');
    await lukas.getByTestId('shell.nav.modules').click();
    const chip = lukas
      .getByTestId('modules.card')
      .filter({ has: lukas.getByTestId('modules.card.title').getByText('Holzwerkstatt I', { exact: true }) })
      .getByTestId('modules.card.type');
    await expect(chip).toHaveText('Treffpunkt');
    await expect(chip).toHaveAttribute('data-colour', String(ORANGE));
  });
});

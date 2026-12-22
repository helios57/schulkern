import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { setUpGrids } from '../../fixtures/grids';
import { GREEN, ORANGE, setSubjectColours, setUpArten } from '../../fixtures/kinds';
import { useSession } from '../../fixtures/login';
import { noticeCount } from '../../fixtures/weekplans';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, moduleId, moveWindow, offer } from '../../fixtures/warnings';

// UJ-14.S27: a teacher chooses the Art of a released offering (slice 2D.11, feature epochs, boards OfferingEdit, Modules and
// TeacherWeek; REQ-CUST-ACAD-039, ADR-27). Lukas (UP-04) uses the session the setup project signed in for real (useSession);
// the grids of UJ-17.S69, the Arten of UJ-17.S70 and the Epoch 3 offerings of UJ-14.S25 and UJ-14.S26 are written by the school
// admin through the domain services. The day is 2026-12-01: the Epoch 3 window is open.

const catalog = CatalogServiceDefinition;
const spielhausen = seed.grids.grids[0]!;
const HOLZ = 'Holzwerkstatt III';
const WERKEN = 'Werken';

const card = (page: Page, title: string) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(title, { exact: true }) });

test.describe('UJ-14 the Art of an offering', () => {
  test('Holzwerkstatt III changes from Input to Werkstatt: green in Meine Module and the week, nobody told; Werken shows the built-in label @UJ-14.S27 @phone', async ({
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
    await useSession(page, 'lukas');
    await withRpc(office, server, async (admin) => {
      const grids = await setUpGrids(admin);
      await setUpArten(admin, grids);
      await setSubjectColours(admin, [['Werken', ORANGE]]);
      const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
      // Holzwerkstatt III of UJ-14.S25: released on the Standardraster with its own time, without a chosen Art.
      await offer(admin, await moduleId(admin, HOLZ), 'Lukas Meier', {
        epochId,
        weekday: 4,
        ownStart: '13:45',
        ownEnd: '15:15',
      });
      // Werken of UJ-14.S26: on Mittelstufe Spielhausen, Thursday's first window.
      await createModule(admin, WERKEN, 'Werken', ModuleKind.MODULE_KIND_GUIDED, 10);
      await offer(admin, await moduleId(admin, WERKEN), 'Lukas Meier', {
        epochId,
        weekday: 4,
        firstWindow: 1,
        lastWindow: 1,
        gridId: grids[spielhausen.name]!,
      });
    });
    await server.quiesce();
    const before = await mail.recipients();
    const noticesBefore = await noticeCount(page, server);

    // Meine Module: Holzwerkstatt III already reads Input in blue (the first Art of its kind).
    await page.getByTestId('shell.nav.modules').click();
    await expect(card(page, HOLZ).getByTestId('modules.card.type')).toHaveText('Input');
    await card(page, HOLZ).getByTestId('modules.card.change').click();
    await page.getByTestId('offeringEdit.reopen').click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Angebot ändern');

    // The field Art lists the two Arten of the kind Treffpunkt on the Standardraster, Input selected.
    const art = page.getByTestId('offeringEdit.type');
    await expect(art.locator('option')).toHaveText(['Input', 'Werkstatt']);
    await expect(art.locator('option:checked')).toHaveText('Input');
    await art.selectOption({ label: 'Werkstatt' });
    await shot('UJ-14.S27', 'OfferingEdit');
    await page.getByTestId('offeringEdit.saveChange').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');

    // Meine Module shows it as Werkstatt in green.
    await page.goto('/modules');
    const type = card(page, HOLZ).getByTestId('modules.card.type');
    await expect(type).toHaveText('Werkstatt');
    await expect(type).toHaveAttribute('data-colour', String(GREEN));
    await shot('UJ-14.S27', 'Modules');

    // Werken on Mittelstufe Spielhausen, which has no own Art of its Modulform: the field shows the built-in label.
    await card(page, WERKEN).getByTestId('modules.card.change').click();
    await page.getByTestId('offeringEdit.reopen').click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Angebot ändern');
    await expect(page.getByTestId('offeringEdit.timeGrid')).toBeVisible();
    await expect(page.getByTestId('offeringEdit.type').locator('option')).toHaveText(['Treffpunkt']);
    await expect(page.getByTestId('offeringEdit.type.missing')).toHaveCount(0);

    // The teacher's week of Epoch 3 draws it in green with its Art.
    await server.clock.set(`${seed.epochs[2]!.firstDay}T09:00:00+01:00`);
    await server.quiesce();
    await page.goto('/');
    await expect(page.getByTestId('week.over')).toContainText('Epoche 3');
    // Holzwerkstatt III (own time on the Standardraster) stands on Mittelstufe Spielhausen by its real times.
    await page.getByTestId('week.grid').selectOption({ label: spielhausen.name });
    const slot = page
      .getByTestId('week.cell.slot')
      .filter({ has: page.getByTestId('week.cell.title').getByText(HOLZ, { exact: true }) })
      .first();
    await expect(slot.getByTestId('week.cell.art')).toHaveText('Werkstatt');
    await expect(slot).toHaveAttribute('data-colour', String(GREEN));
    await shot('UJ-14.S27', 'TeacherWeek');

    // Nobody was told: no mail, no notice for Lukas.
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
    expect(await noticeCount(page, server)).toBe(noticesBefore);

    // The offering names the Art; the stored one is the chosen, not the first of its kind.
    const rpc = await rawRpc(page.request, server.url);
    try {
      const mine = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      const holz = mine.offerings.find((o) => o.moduleTitle === HOLZ)!;
      expect([holz.typeLabel, holz.typeColour, holz.fields!.typeId === holz.typeId]).toEqual([
        'Werkstatt',
        GREEN,
        true,
      ]);
    } finally {
      rpc.close();
    }
  });
});

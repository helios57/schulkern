import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/enrol-rules';
import { gridId } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { GREEN, ORANGE, saveArten } from '../../fixtures/kinds';
import { setTarget } from '../../fixtures/level-bands';
import { signIn, useSession } from '../../fixtures/login';
import { noticeList } from '../../fixtures/unlock';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { outcome } from '../../fixtures/requests';
import { seed } from '../../fixtures/seed';
import { epochOf, moduleId, offer } from '../../fixtures/warnings';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-02.S112, S113, E106 (#427, feature epochs, boards OfferingEdit, Catalog and Modules; REQ-CUST-ACAD-088): the Modulform is chosen
// at the offering, for this epoch alone; the module is the template.

const catalog = CatalogServiceDefinition;
const TITLE = 'Holzwerkstatt III';
const form = (page: Page) => page.getByTestId('offeringEdit.form');

/** 2026-10-06, the window of Epoch 2 is open; the Arten of the Standardraster; Lukas Meier on his own page. */
async function world(server: Server, page: Page, office: Page): Promise<void> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  await useSession(page, 'lukas');
  await withRpc(office, server, async (rpc) =>
    saveArten(rpc, await gridId(rpc, seed.grids.defaultName), [
      { label: 'Input', kind: ModuleKind.MODULE_KIND_GUIDED, colour: GREEN },
      { label: 'Auftrag', kind: ModuleKind.MODULE_KIND_TASKS, colour: GREEN },
      { label: 'Werkstattauftrag', kind: ModuleKind.MODULE_KIND_TASKS, colour: ORANGE },
    ]),
  );
}

test.describe('UJ-02 the Modulform of an offering', () => {
  test('Lukas offers Holzwerkstatt III as Selbstauftrag in Epoche 2; the module stays Treffpunkt @UJ-02.S112 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await world(server, page, office);
    const [module, epochs] = await withRpc(office, server, async (rpc) => [
      await moduleId(rpc, TITLE),
      [(await epochOf(rpc, 2)).id, (await epochOf(rpc, 3)).id],
    ]);
    await page.goto(`/modules/${module}/offer?epoch=${epochs[0]}`);

    // The module's own is chosen; another one brings its own Arten, an Angebot needs a time, a study time has no hours.
    await expect(form(page).locator('option:checked')).toHaveText('Treffpunkt');
    await expect(page.getByTestId('offeringEdit.type').locator('option')).toHaveText(['Input']);
    await expect(page.getByTestId('offeringEdit.noFixedTime')).toBeVisible();
    await form(page).selectOption({ label: 'Angebot' });
    await expect(page.getByTestId('offeringEdit.noFixedTime')).toHaveCount(0);
    await form(page).selectOption({ label: 'Selbstauftrag' });
    await expect(page.getByTestId('offeringEdit.type').locator('option')).toHaveText(['Auftrag', 'Werkstattauftrag']);
    await page.getByTestId('offeringEdit.type').selectOption({ label: 'Werkstattauftrag' });
    await expect(page.getByTestId('offeringEdit.more.summary')).toContainText('2 WS');
    await page.getByTestId('offeringEdit.cell.3.1').click();
    await shot('UJ-02.S112', 'OfferingEdit');
    await page.getByTestId('offeringEdit.release').click();
    await expect(page.getByTestId('offeringEdit.released')).toBeVisible();

    // The timetable of the epoch shows it with that Art and its colour.
    await office.goto(`/modules/catalog?epoch=${epochs[0]}`);
    const row = office.getByTestId('catalog.row').filter({ hasText: TITLE });
    await expect(row.getByTestId('catalog.row.meta')).toHaveText('Werken · Werkstattauftrag');
    await shot('UJ-02.S112', 'Catalog', office);
    await office.goto(`/modules/catalog?epoch=${epochs[0]}&view=timetable`);
    const wednesday = office.getByTestId('timetable.day').nth(2);
    if (await wednesday.isVisible()) await wednesday.click();
    await expect(office.getByTestId('timetable.slot').filter({ hasText: TITLE })).toHaveAttribute(
      'data-colour',
      String(ORANGE),
    );

    // The module is still the template: in the next epoch it is a Treffpunkt again.
    await page.goto(`/modules/${module}`);
    await expect(page.getByTestId('moduleEdit.kind').locator('option:checked')).toHaveText('Treffpunkt');
    await page.goto(`/modules/${module}/offer?epoch=${epochs[1]}`);
    await expect(form(page).locator('option:checked')).toHaveText('Treffpunkt');
  });

  test('with Nora enrolled the form says who loses hours and falls below her target, asks for a reason and tells her @UJ-02.S113 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await world(server, page, office);
    const mirjam = await newPage();
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    const [module, offering] = await withRpc(office, server, async (rpc) => {
      const epochId = (await epochOf(rpc, 2)).id;
      const module = await moduleId(rpc, TITLE);
      const id = await offer(rpc, module, 'Lukas Meier', {
        epochId,
        weekday: 3,
        firstWindow: 1,
        lastWindow: 1,
      });
      const students = await studentIds(rpc);
      await enrolFor(rpc, students.get(NORA.name)!, id);
      await enrolFor(rpc, students.get('Lara Wenger')!, id);
      // Nora has exactly her target; Lara has far more to choose still and is below hers before and after.
      expect(await setTarget(rpc, students.get(NORA.name)!, epochId, { from: 20, to: 40 })).toBeUndefined();
      return [module, id];
    });
    const before = (await noticeList(mirjam)).length;

    await page.goto(`/modules/${module}/offer?offering=${offering}`);
    await expect(page.getByTestId('offeringEdit.hours')).toHaveCount(0);
    // The same hours in another form: everyone is told, nobody loses any.
    await form(page).selectOption({ label: 'Selbstauftrag' });
    await expect(page.getByTestId('offeringEdit.effect')).toContainText('informiert');
    await expect(page.getByTestId('offeringEdit.hours')).toHaveCount(0);
    await form(page).selectOption({ label: 'Lernzeit/Blockzeit' });
    await expect(page.getByTestId('offeringEdit.hours')).toHaveText(
      'Die Wochenstunden ändern sich von 2 auf 0: 2 Kinder sind betroffen.',
    );
    await expect(page.getByTestId('offeringEdit.low.name')).toHaveText([`${NORA.name}: neu 0 WS, Ziel ab 2 WS`]);
    await shot('UJ-02.S113', 'OfferingEdit');
    await page.getByTestId('offeringEdit.saveChange').click();
    await expect(page.getByTestId('offeringEdit.capacity')).toContainText('Begründung');
    expect(await noticeList(mirjam)).toHaveLength(before);
    await page.getByTestId('offeringEdit.capacity.reason').fill('Werkraum nur als Lernzeit offen');
    await page.getByTestId('offeringEdit.saveChange').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');
    await expect(form(page).locator('option:checked')).toHaveText('Lernzeit/Blockzeit');
    await server.quiesce();
    const notices = await noticeList(mirjam);
    expect(notices).toHaveLength(before + 1);
    expect(notices[0]).toContain('Modulform «Treffpunkt» → «Lernzeit/Blockzeit»');
    expect(notices[0]).toContain('Wochenstunden 2 → 0');
  });

  test('an offering of an epoch that has ended keeps its Modulform, whatever its module becomes @UJ-02.E106', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await world(server, page, office);
    const module = await withRpc(office, server, (rpc) => moduleId(rpc, TITLE));
    const offering = await withRpc(office, server, async (rpc) =>
      offer(rpc, module, 'Lukas Meier', {
        epochId: (await epochOf(rpc, 2)).id,
        weekday: 3,
        firstWindow: 1,
        lastWindow: 1,
        kind: ModuleKind.MODULE_KIND_TASKS,
      }),
    );
    // Epoch 2 is over; the module becomes a study time.
    await server.clock.set('2027-01-11T08:00:00+01:00');
    await server.quiesce();
    await page.goto(`/modules/${module}`);
    await page.getByTestId('moduleEdit.kind').selectOption({ label: 'Lernzeit/Blockzeit' });
    await page.getByTestId('moduleEdit.save').click();
    await expect(page.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
    await page.goto(`/modules/${module}/offer?offering=${offering}`);
    await expect(form(page).locator('option:checked')).toHaveText('Selbstauftrag');
    await expect(form(page)).toBeDisabled();
    await shot('UJ-02.E106', 'OfferingEdit');
    const refused = await withRpc(page, server, async (rpc) => {
      const { offering: held } = await firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId: offering }),
      );
      return outcome(
        firstValueFrom(
          rpc.transport.request(catalog, catalog.methods.updateOffering, {
            idempotencyKey: crypto.randomUUID(),
            offeringId: offering,
            fields: { ...held!.fields!, kind: ModuleKind.MODULE_KIND_GUIDED },
            teacherId: '',
            message: '',
            overrideReason: '',
            preview: false,
          }),
        ),
      );
    });
    expect(refused).toMatch(/kind_fixed/);
  });
});

import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, plannerWorld, type PlannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { noticeCount } from '../../fixtures/weekplans';
import type { Server } from '../../fixtures/harness';

// UJ-14.S35, E34: the offerings of the epoch are easy to find and to edit (wish #354, feature epochs, boards Modules, Catalog,
// OfferingEdit and TeacherModule; REQ-CUST-ACAD-007, -039). Lukas (UP-04) and the secretary Andrea (UP-12) use the sessions the
// setup project signed in for real; the offerings of Epoch 2 are the planner's (fixtures/planner.ts).

const HOLZ = 'Holzwerkstatt II';

const row = (page: Page, title: string) =>
  page
    .getByTestId('catalog.row')
    .filter({ has: page.getByTestId('catalog.row.title').getByText(title, { exact: true }) });

async function offerings(server: Server, newPage: () => Promise<Page>): Promise<PlannerWorld> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  return withRpc(office, server, (admin) => plannerWorld(admin));
}

test.describe('UJ-14 find an offering and edit it', () => {
  test('the main button, the search, Bearbeiten in the list and on the offering page, the form without a page between @UJ-14.S35 @phone', async ({
    page,
    server,
    newPage,
    mail,
    shot,
  }) => {
    await offerings(server, newPage);
    await useSession(page, 'lukas');
    await server.quiesce();
    const before = await mail.recipients();
    const notices = await noticeCount(page, server);

    await page.getByTestId('shell.nav.modules').click();
    await expect(page.getByTestId('modules.catalog')).toHaveClass(/sk-btn--primary/);
    await shot('UJ-14.S35', 'Modules');
    await page.getByTestId('modules.catalog').click();

    // The search finds a teacher and a module; the count follows. Only his own offerings have Bearbeiten.
    const search = page.getByLabel('Suchen', { exact: true });
    await search.fill('petra');
    await expect(page.getByTestId('catalog.count')).toContainText(/^\d+ Treffer von \d+ Angeboten in Epoche 2$/);
    const teachers = await page.getByTestId('catalog.row.teacher').allTextContents();
    expect(teachers.length).toBeGreaterThan(1);
    expect(new Set(teachers.map((t) => t.trim()))).toEqual(new Set(['Petra Lang']));
    await expect(page.getByTestId('catalog.row.edit')).toHaveCount(0);
    await search.fill('holz');
    await expect(page.getByTestId('catalog.row.title')).toHaveText([HOLZ]);
    await shot('UJ-14.S35', 'Catalog');

    // The form opens at once, with the field Art, and leads back to the list.
    await row(page, HOLZ).getByTestId('catalog.row.edit').click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Angebot ändern');
    await expect(page.getByTestId('offeringEdit.released')).toHaveCount(0);
    await expect(page.getByTestId('offeringEdit.type').locator('option:checked')).toHaveText('Treffpunkt');
    await expect(page.getByTestId('offeringEdit.max')).toHaveValue('12');
    await page.getByTestId('offeringEdit.max').fill('14');
    await shot('UJ-14.S35', 'OfferingEdit');
    await page.getByTestId('offeringEdit.saveChange').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');
    await expect(page.getByTestId('offeringEdit.back')).toHaveText('Angebote der Epoche');
    await page.getByTestId('offeringEdit.back').click();
    await expect(page).toHaveURL(/\/modules\/catalog\?epoch=/);
    await expect(row(page, HOLZ).getByTestId('catalog.row.places')).toHaveText('max. 14');

    // The page of his offering has Bearbeiten too, and the form leads back to it.
    await row(page, HOLZ).getByTestId('catalog.row.title').click();
    await expect(page).toHaveURL(/\/modules\/offering\//);
    const offering = page.url();
    await expect(page.getByTestId('tm.edit')).toHaveText('Bearbeiten');
    await shot('UJ-14.S35', 'TeacherModule');
    await page.getByTestId('tm.edit').click();
    await expect(page.getByTestId('offeringEdit.max')).toHaveValue('14');
    await page.getByTestId('offeringEdit.back').click();
    await expect(page).toHaveURL(offering);

    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
    expect(await noticeCount(page, server)).toBe(notices);
  });

  test('no Bearbeiten on the offering of another teacher and for the secretary; the call is refused @UJ-14.E34', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const world = await offerings(server, newPage);
    await useSession(page, 'lukas');
    await page.goto('/modules/catalog');
    await expect(row(page, HOLZ).getByTestId('catalog.row.edit')).toHaveCount(1);
    const chor = row(page, 'Chor');
    await expect(chor.getByTestId('catalog.row.edit')).toHaveCount(0);
    await chor.getByTestId('catalog.row.title').click();
    await expect(page.getByTestId('tm.title')).toHaveText('Chor');
    await expect(page.getByTestId('tm.readonly')).toBeVisible();
    await expect(page.getByTestId('tm.edit')).toHaveCount(0);
    await shot('UJ-14.E34', 'TeacherModule');
    const rpc = await rawRpc(page.request, server.url);
    const { getOffering, updateOffering } = CatalogServiceDefinition.methods;
    try {
      const offeringId = world.offerings['chor']!;
      const { offering } = await firstValueFrom(
        rpc.transport.request(CatalogServiceDefinition, getOffering, { offeringId }),
      );
      const refused = await firstValueFrom(
        rpc.transport.request(CatalogServiceDefinition, updateOffering, {
          idempotencyKey: crypto.randomUUID(),
          offeringId,
          fields: { ...offering!.fields!, maxParticipants: 3 },
          message: '',
          overrideReason: '',
          teacherId: '',
          preview: false,
        }),
      ).then(
        () => ['saved'],
        (error: { code?: GrpcStatus; message?: string }) => [error.code, error.message],
      );
      expect(refused).toEqual([GrpcStatus.PERMISSION_DENIED, 'not_teacher']);
    } finally {
      rpc.close();
    }

    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/modules/catalog');
    await expect(row(andrea, HOLZ)).toHaveCount(1);
    await expect(andrea.getByTestId('catalog.row.edit')).toHaveCount(0);
    await expect(andrea.getByRole('columnheader', { name: 'Aktion' })).toHaveCount(0);
    await shot('UJ-14.E34', 'Catalog', andrea);
  });
});

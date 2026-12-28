import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { expect, test } from '../../fixtures';
import { chooseEpoch } from '../../fixtures/module-list';
import { withRpc, writeOfferings } from '../../fixtures/catalog';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-14.S23, E14: a module that was never offered is deleted, one that was offered is archived and can
// be restored (slice 2A.9, feature epochs, boards ModuleEdit and Modules). Lukas uses the session the
// setup project signed in for real (useSession); the school admin writes the offering of E14 through
// a raw client. The day is 2026-10-06, so the cards offer for Epoch 2.

const catalog = CatalogServiceDefinition;
const modules = ModuleServiceDefinition;
const werken = seed.lists.subjects.find((s) => s.name === 'Werken')!;

async function onTheJourneysDay(server: Server): Promise<void> {
  await server.clock.set('2026-10-06T09:00:00+02:00');
  await server.quiesce();
}

const card = (page: Page, title: string) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(title, { exact: true }) });

const statusOf = (call: Promise<unknown>) =>
  call.then(
    () => GrpcStatus.OK,
    (error: { code?: GrpcStatus }) => error.code,
  );

/** The audit rows of one action, as the school admin reads them. */
async function auditRows(office: Page, server: Server, action: string) {
  return withRpc(office, server, async (admin) =>
    (
      await firstValueFrom(
        admin.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
          from: undefined,
          to: undefined,
          actorUserId: '',
          actions: [action],
          overridesOnly: false,
          pageToken: '',
          limit: 0,
        }),
      )
    ).entries.map((e) => ({ actor: e.actorName, after: e.after, override: e.override })),
  );
}

test.describe('UJ-14 delete and archive a module', () => {
  test('Holzwerkstatt III, never offered, is deleted after the confirmation; the next Werken module is WER-004 @UJ-14.S23', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await useSession(page, 'lukas');
    await page.getByTestId('shell.nav.modules').click();
    await server.quiesce();
    const before = await mail.recipients();

    await card(page, 'Holzwerkstatt III').getByTestId('modules.card.edit').click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Modul bearbeiten');
    // Never offered: delete is offered, archive is not; the confirmation names the module.
    await expect(page.getByTestId('moduleEdit.archive')).toHaveCount(0);
    await page.getByTestId('moduleEdit.delete').click();
    await expect(page.getByTestId('moduleEdit.delete.text')).toHaveText(
      '«Holzwerkstatt III» wurde nie angeboten und wird endgültig gelöscht.',
    );
    await shot('UJ-14.S23', 'ModuleEdit');
    await page.getByTestId('moduleEdit.delete.confirm').click();

    // Gone from Meine Module and from Alle Module der Schule.
    await expect(page).toHaveURL('/modules');
    await expect(page.getByTestId('modules.card.title').getByText('Holzwerkstatt III')).toHaveCount(0);
    await expect(page.getByTestId('modules.card.title').getByText('Holzwerkstatt II', { exact: true })).toHaveCount(1);
    await shot('UJ-14.S23', 'Modules');
    await page.getByTestId('modules.view.all').click();
    await chooseEpoch(page, 'all');
    await expect(page.getByTestId('modules.count')).toHaveText(
      `${seed.modules.length - 1} von ${seed.modules.length - 1} Modulen`,
    );
    await expect(page.getByTestId('modules.row.title').getByText('Holzwerkstatt III')).toHaveCount(0);

    // One audit row; nobody is notified.
    const office = await newPage();
    await useSession(office, 'karin');
    expect(await auditRows(office, server, 'MODULE_DELETED')).toEqual([
      { actor: seed.people.lukas.name, after: 'Holzwerkstatt III', override: false },
    ]);
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);

    // A new module with the subject Werken gets WER-004: WER-003 is never given again.
    await page.getByTestId('modules.view.mine').click();
    await page.getByTestId('modules.create').click();
    await page.getByTestId('moduleEdit.title').fill('Holzwerkstatt IV');
    await page.getByTestId('moduleEdit.subject').selectOption({ label: werken.name });
    await page.getByTestId('moduleEdit.description').fill('Ein Werkstück nach eigenem Plan.');
    await page.getByTestId('moduleEdit.save').click();
    await expect(page).toHaveURL(/\/modules\/[0-9a-f-]{36}\?saved=1$/);
    await page.getByTestId('moduleEdit.more').click();
    await expect(page.getByTestId('moduleEdit.code')).toHaveText(`${werken.prefix}-004`);
  });

  test('Holzwerkstatt I, offered in Epoch 1, cannot be deleted: archived it leaves the lists and takes no offering; restored it is back @UJ-14.E14', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    // The precondition (written by the school admin): Holzwerkstatt I is released in Epoch 1.
    const office = await newPage();
    await useSession(office, 'karin');
    await withRpc(office, server, (admin) =>
      writeOfferings(admin, 1, [{ title: 'Holzwerkstatt I', weekday: 2, first: 4 }]),
    );
    await useSession(page, 'lukas');
    await page.getByTestId('shell.nav.modules').click();
    await server.quiesce();
    const before = await mail.recipients();
    const holz = card(page, 'Holzwerkstatt I');
    await expect(holz.getByTestId('modules.card.copy')).toHaveText('Aus Epoche 1 übernehmen');
    await expect(holz.getByTestId('modules.card.copyOther')).toHaveCount(1);

    // The Epoch 1 offering as it is now.
    const offeringsOf = (rpc: Parameters<Parameters<typeof withRpc>[2]>[0]) =>
      firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {})).then((r) =>
        r.offerings
          .filter((o) => o.moduleTitle === 'Holzwerkstatt I')
          .map((o) => JSON.stringify(o, (_, v: unknown) => (typeof v === 'bigint' ? v.toString() : v))),
      );
    const unchanged = await withRpc(page, server, offeringsOf);
    expect(unchanged).toHaveLength(1);

    // No delete; the form says why; the raw call is FAILED_PRECONDITION.
    await holz.getByTestId('modules.card.edit').click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Modul bearbeiten');
    const moduleId = new URL(page.url()).pathname.split('/').pop()!;
    await expect(page.getByTestId('moduleEdit.delete')).toHaveCount(0);
    await expect(page.getByTestId('moduleEdit.offeredLine')).toHaveText('Schon angeboten: archivieren statt löschen.');
    await shot('UJ-14.E14', 'ModuleEdit');
    await withRpc(page, server, async (rpc) => {
      expect(
        await statusOf(
          firstValueFrom(
            rpc.transport.request(modules, modules.methods.deleteModule, {
              idempotencyKey: crypto.randomUUID(),
              moduleId,
            }),
          ),
        ),
      ).toBe(GrpcStatus.FAILED_PRECONDITION);
    });

    // Archived: it leaves Meine Module and Alle Module der Schule and shows under Archiviert, without
    // an offer or copy action; Für Epoche anbieten is gone on the form too.
    await page.getByTestId('moduleEdit.archive').click();
    await expect(page.getByTestId('moduleEdit.archivedLine')).toHaveText(
      'Archiviert: Das Modul steht nicht mehr in den Listen und lässt sich nicht anbieten.',
    );
    await expect(page.getByTestId('moduleEdit.offer')).toHaveCount(0);
    await page.getByTestId('moduleEdit.back').click();
    await expect(page.getByTestId('modules.card.title').getByText('Holzwerkstatt I', { exact: true })).toHaveCount(0);
    await page.getByTestId('modules.view.all').click();
    await chooseEpoch(page, 'all');
    await expect(page.getByTestId('modules.row.title').getByText('Holzwerkstatt I', { exact: true })).toHaveCount(0);
    await page.getByTestId('modules.view.mine').click();
    await page.getByTestId('modules.filter.archived').click();
    const archived = card(page, 'Holzwerkstatt I');
    await expect(archived).toHaveCount(1);
    await expect(archived.getByTestId('modules.card.archived')).toHaveText('Archiviert');
    await expect(archived.getByTestId('modules.card.copy')).toHaveCount(0);
    await expect(archived.getByTestId('modules.card.offer')).toHaveCount(0);
    await shot('UJ-14.E14', 'Modules');

    // New and copied offerings are refused; the Epoch 1 offering is unchanged; one audit row; nobody told.
    await withRpc(page, server, async (rpc) => {
      const mine = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      const epoch2 = mine.epochs.find((e) => e.number === 2)!;
      const source = mine.offerings.find((o) => o.moduleTitle === 'Holzwerkstatt I')!;
      expect(
        await statusOf(
          firstValueFrom(
            rpc.transport.request(catalog, catalog.methods.createOffering, {
              idempotencyKey: crypto.randomUUID(),
              moduleId,
              teacherId: '',
              fields: OfferingFields.fromPartial({ epochId: epoch2.id, noFixedTime: true }),
            }),
          ),
        ),
      ).toBe(GrpcStatus.FAILED_PRECONDITION);
      expect(
        await statusOf(
          firstValueFrom(
            rpc.transport.request(catalog, catalog.methods.copyOffering, {
              idempotencyKey: crypto.randomUUID(),
              withEnrolments: false,
              offeringId: source.id,
              epochId: epoch2.id,
            }),
          ),
        ),
      ).toBe(GrpcStatus.FAILED_PRECONDITION);
      expect(await offeringsOf(rpc)).toEqual(unchanged);
    });
    expect(await auditRows(office, server, 'MODULE_ARCHIVED')).toEqual([
      { actor: seed.people.lukas.name, after: 'Holzwerkstatt I', override: false },
    ]);
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);

    // Wiederherstellen brings it back, with its copy action.
    await archived.getByTestId('modules.card.edit').click();
    await page.getByTestId('moduleEdit.restore').click();
    await expect(page.getByTestId('moduleEdit.offeredLine')).toBeVisible();
    await expect(page.getByTestId('moduleEdit.offer')).toHaveCount(1);
    // The arrow leads back to the archived ones she came from; it is among the others again.
    await page.getByTestId('moduleEdit.back').click();
    await expect(archived).toHaveCount(0);
    await page.getByTestId('modules.filter.archived').click();
    await expect(card(page, 'Holzwerkstatt I').getByTestId('modules.card.copy')).toHaveText('Aus Epoche 1 übernehmen');
  });
});

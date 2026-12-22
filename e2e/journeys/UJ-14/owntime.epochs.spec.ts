import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind, ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields, OfferingStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-14.S25, E17, E18: an offering with its own start and end time instead of time windows (slice
// 2A.12, feature epochs, boards OfferingEdit and Modules). Lukas uses the session the setup project
// signed in for real (useSession). The day is 2026-12-01: the Epoch 3 enrolment window is open, so
// the cards offer for Epoch 3.

const catalog = CatalogServiceDefinition;
const modules = ModuleServiceDefinition;

async function onTheJourneysDay(server: Server): Promise<void> {
  await server.clock.set('2026-12-01T09:00:00+01:00');
  await server.quiesce();
}

const card = (page: Page, title: string) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(title, { exact: true }) });

async function openOffer(page: Page, title: string): Promise<void> {
  await useSession(page, 'lukas');
  await page.getByTestId('shell.nav.modules').click();
  await card(page, title).getByTestId('modules.card.offer').click();
  await expect(page.getByTestId('offeringEdit.epoch').locator('option:checked')).toContainText('Epoche 3');
}

/** Picks *Eigene Zeit*, a weekday and the two times. */
async function enterOwnTime(page: Page, day: string, from: string, to: string): Promise<void> {
  await page.getByTestId('offeringEdit.kind.own').click();
  await page.getByTestId('offeringEdit.ownDay').selectOption({ label: day });
  await page.getByTestId('offeringEdit.ownStart').fill(from);
  await page.getByTestId('offeringEdit.ownEnd').fill(to);
}

/** Runs fn with a raw client of the page's person and closes it. */
async function withRpc<T>(page: Page, server: Server, fn: (rpc: RawRpc) => Promise<T>): Promise<T> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await fn(rpc);
  } finally {
    rpc.close();
  }
}

const statusOf = (call: Promise<unknown>) =>
  call.then(
    () => GrpcStatus.OK,
    (error: { code?: GrpcStatus }) => error.code,
  );

test.describe('UJ-14 own time', () => {
  test('Holzwerkstatt III on Thu 13:45-15:15 as own time: shown in W4 and W5 with its real times, released, nobody told @UJ-14.S25', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openOffer(page, 'Holzwerkstatt III');
    await server.quiesce();
    const before = await mail.recipients();

    // The window picker is replaced by the two time fields.
    await expect(page.getByTestId('offeringEdit.len.1')).toHaveCount(1);
    await enterOwnTime(page, 'Do', '13:45', '15:15');
    await expect(page.getByTestId('offeringEdit.len.1')).toHaveCount(0);
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText('Do 13:45–15:15');
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Werkraum' });
    await page.getByTestId('offeringEdit.more').click();
    await page.getByTestId('offeringEdit.ws.15').click();

    // The mini week grid shows it in W4 (13:30-14:30) and W5 (14:45-15:45), with its real times.
    const cells = page.getByTestId('offeringEdit.cell.selected');
    await expect(cells).toHaveCount(2);
    await expect(cells.nth(0)).toHaveAttribute('data-window', '4');
    await expect(cells.nth(1)).toHaveAttribute('data-window', '5');
    await expect(cells.nth(0)).toContainText('13:45–15:15');
    await expect(cells.nth(1)).toContainText('13:45–15:15');
    await shot('UJ-14.S25', 'OfferingEdit');

    await page.getByTestId('offeringEdit.release').click();
    const done = page.getByTestId('offeringEdit.released');
    await expect(done).toContainText('Schülerinnen und Schüler können sich einschreiben.');
    await expect(done.getByTestId('offeringEdit.released.time')).toHaveText('Do 13:45–15:15');

    // The module list shows the time with the mark eigene Zeit.
    await page.getByTestId('offeringEdit.toModules').click();
    const holz = card(page, 'Holzwerkstatt III');
    await expect(holz.getByTestId('modules.card.state')).toHaveText('Freigegeben');
    await expect(holz.getByTestId('modules.card.time')).toHaveText('Do 13:45–15:15');
    await expect(holz.getByTestId('modules.card.own')).toHaveText('eigene Zeit');
    await shot('UJ-14.S25', 'Modules');

    // Released like any offering (listed with its real times); nobody is notified.
    await withRpc(page, server, async (rpc) => {
      const epoch3 = (
        await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}))
      ).epochs.find((e) => e.number === 3)!;
      const listed = await firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.listEpochOfferings, { epochId: epoch3.id, applyScope: false }),
      );
      const o = listed.offerings.find((x) => x.moduleTitle === 'Holzwerkstatt III')!;
      expect(o.status).toBe(OfferingStatus.OFFERING_STATUS_RELEASED);
      expect([o.startsAt, o.endsAt, o.fields!.firstWindow]).toEqual(['13:45', '15:15', 0]);
    });
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
  });

  test('an end before the start: the form says so and saves nothing; windows and own time together are INVALID_ARGUMENT @UJ-14.E17', async ({
    page,
    server,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openOffer(page, 'Holzwerkstatt III');
    await enterOwnTime(page, 'Do', '15:15', '13:45');
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page.getByTestId('offeringEdit.ownError')).toHaveText('Das Ende liegt vor dem Beginn.');
    await shot('UJ-14.E17', 'OfferingEdit');

    // Nothing was saved; the raw call with both windows and own time is refused and makes no draft.
    await withRpc(page, server, async (rpc) => {
      const mine = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      expect(mine.offerings.filter((o) => o.moduleTitle === 'Holzwerkstatt III')).toHaveLength(0);
      const holz3 = (
        await firstValueFrom(rpc.transport.request(modules, modules.methods.listMyModules, { archived: false }))
      ).modules.find((m) => m.title === 'Holzwerkstatt III')!;
      const both = rpc.transport.request(catalog, catalog.methods.createOffering, {
        idempotencyKey: crypto.randomUUID(),
        moduleId: holz3.id,
        teacherId: '',
        fields: OfferingFields.fromPartial({
          epochId: mine.epochs.find((e) => e.number === 3)!.id,
          weekday: 4,
          firstWindow: 4,
          lastWindow: 5,
          ownStart: '13:45',
          ownEnd: '15:15',
        }),
      });
      expect(await statusOf(firstValueFrom(both))).toBe(GrpcStatus.INVALID_ARGUMENT);
      const after = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      expect(after.offerings.filter((o) => o.moduleTitle === 'Holzwerkstatt III')).toHaveLength(0);
    });
  });

  test('teacher and room checks by real times: Geometrie W5 and Naturlehre in the Werkraum warn, Velo flicken meeting at 15:15 does not @UJ-14.E18', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await useSession(page, 'lukas');
    // The preconditions (Epoch 3, written by the school admin): Lukas teaches Geometrie: Dreiecke on
    // Thu W5 and Werkstatt: Velo flicken on Thu 15:15-15:45 (own time); Simon Hunziker teaches
    // Naturlehre: Wasser · G2 on Thu 14:00-14:30 (own time) in the Werkraum.
    await withRpc(page, server, async (own) => {
      const settings = (
        await firstValueFrom(
          own.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
        )
      ).settings!;
      await firstValueFrom(
        own.transport.request(modules, modules.methods.createModule, {
          idempotencyKey: crypto.randomUUID(),
          fields: {
            code: '',
            title: 'Werkstatt: Velo flicken',
            subjectId: settings.subjects.find((x) => x.name === 'Technik')!.id,
            kind: ModuleKind.MODULE_KIND_GUIDED,
            workloadTenths: 10,
            description: 'Platten flicken, Bremsen und Schaltung einstellen.',
            completionCriteria: '',
            learningGoals: [],
            additionalInfo: '',
            typeLabel: '',
            typeBuiltin: false,
          },
        }),
      );
    });
    const office = await newPage();
    await useSession(office, 'karin');
    await withRpc(office, server, async (admin) => {
      const all = (
        await firstValueFrom(
          admin.transport.request(modules, modules.methods.listAllModules, { archived: false, applyScope: false }),
        )
      ).modules;
      const mine = await firstValueFrom(admin.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      const settings = (
        await firstValueFrom(
          admin.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
        )
      ).settings!;
      const epochId = mine.epochs.find((e) => e.number === 3)!.id;
      const offer = async (title: string, fields: Partial<OfferingFields>) => {
        const m = all.find((x) => x.title === title)!;
        const created = await firstValueFrom(
          admin.transport.request(catalog, catalog.methods.createOffering, {
            idempotencyKey: crypto.randomUUID(),
            moduleId: m.id,
            teacherId: m.ownerUserId,
            fields: OfferingFields.fromPartial({ epochId, weekday: 4, ...fields }),
          }),
        );
        // Released over the rules the set-up itself breaks (Geometrie and Velo flicken overlap).
        await firstValueFrom(
          admin.transport.request(catalog, catalog.methods.releaseOffering, {
            idempotencyKey: crypto.randomUUID(),
            offeringId: created.offering!.id,
            overrideReason: 'Einrichtung der Vorbedingung',
          }),
        );
      };
      await offer('Geometrie: Dreiecke', { firstWindow: 5, lastWindow: 5 });
      await offer('Werkstatt: Velo flicken', { ownStart: '15:15', ownEnd: '15:45' });
      await offer('Naturlehre: Wasser', {
        ownStart: '14:00',
        ownEnd: '14:30',
        groupLabel: 'G2',
        roomId: settings.rooms.find((r) => r.name === 'Werkraum')!.id,
      });
    });

    await page.reload();
    await page.getByTestId('shell.nav.modules').click();
    await card(page, 'Holzwerkstatt III').getByTestId('modules.card.offer').click();
    await enterOwnTime(page, 'Do', '13:45', '15:15');
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Werkraum' });
    await page.getByTestId('offeringEdit.release').click();

    const warn = page.getByTestId('offeringEdit.warn');
    const texts = warn.getByTestId('offeringEdit.warn.text');
    await expect(texts).toHaveText([
      'Du unterrichtest am Do 14:45–15:45 bereits «Geometrie: Dreiecke».',
      'Der Raum «Werkraum» ist dann durch «Naturlehre: Wasser · G2» belegt.',
    ]);
    await expect(warn).not.toContainText('Velo flicken');
    await expect(page.getByTestId('offeringEdit.release')).toHaveText('Trotzdem freigeben');
    await shot('UJ-14.E18', 'OfferingEdit');

    // With a reason the offering is released with the Ausnahme chip and an audit row.
    await page.getByTestId('offeringEdit.reason').fill('Werkraum und Halbklasse sind abgesprochen');
    await page.getByTestId('offeringEdit.release').click();
    const done = page.getByTestId('offeringEdit.released');
    await expect(done.getByTestId('offeringEdit.released.override')).toHaveText('Ausnahme');
    await expect(done.getByTestId('offeringEdit.released.time')).toHaveText('Do 13:45–15:15');
    await withRpc(office, server, async (admin) => {
      const trail = await firstValueFrom(
        admin.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
          from: undefined,
          to: undefined,
          actorUserId: '',
          actions: ['OFFERING_RELEASED'],
          overridesOnly: true,
          pageToken: '',
          limit: 0,
        }),
      );
      expect(trail.entries.filter((e) => e.actorName === seed.people.lukas.name)).toMatchObject([
        { after: 'Holzwerkstatt III', reason: 'Werkraum und Halbklasse sind abgesprochen', override: true },
      ]);
    });
  });
});

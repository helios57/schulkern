import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind, ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: the rooms, subjects and time windows the offerings and modules use are kept (slice 2A.8,
// feature epochs, boards TimeWindows, SettingsSchool and Catalog). The school admin and Lukas use the
// sessions the setup project signed in for real (useSession); Lukas writes the offerings and modules
// of the preconditions through a raw client. The day is 2026-10-06, so the catalog shows Epoch 2.

const catalog = CatalogServiceDefinition;
const modules = ModuleServiceDefinition;
const settingsService = SettingsServiceDefinition;

async function onTheJourneysDay(server: Server): Promise<void> {
  await server.clock.set('2026-10-06T09:00:00+02:00');
  await server.quiesce();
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

/** Lukas offers three of his modules for Epoch 2 as drafts with the given time and room. */
async function threeOfferings(rpc: RawRpc, fields: (room: string) => Partial<OfferingFields>): Promise<void> {
  const rooms = (
    await firstValueFrom(rpc.transport.request(settingsService, settingsService.methods.getSchoolSettings, {}))
  ).settings!.rooms;
  const werkraum = rooms.find((r) => r.name === 'Werkraum')!.id;
  const mine = await firstValueFrom(rpc.transport.request(modules, modules.methods.listMyModules, { archived: false }));
  const offerings = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
  const epoch2 = offerings.epochs.find((e) => e.number === 2)!.id;
  for (const title of ['Holzwerkstatt I', 'Holzwerkstatt II', 'Holzwerkstatt III']) {
    await firstValueFrom(
      rpc.transport.request(catalog, catalog.methods.createOffering, {
        idempotencyKey: crypto.randomUUID(),
        moduleId: mine.modules.find((m) => m.title === title)!.id,
        fields: OfferingFields.fromPartial({ epochId: epoch2, maxParticipants: 12, ...fields(werkraum) }),
        teacherId: '',
      }),
    );
  }
}

test.describe('UJ-17 lists in use', () => {
  test('the bin on Monday’s fourth window, which 3 offerings use: kept, why, the way to them; an unused one goes @UJ-17.E13', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    // The precondition: three offerings of Epoch 2 on Monday's fourth window.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await withRpc(lukas, server, (rpc) => threeOfferings(rpc, () => ({ weekday: 1, firstWindow: 4, lastWindow: 4 })));

    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.settings').click();
    await page.getByTestId('settings.timeWindows').click();
    await expect(page).toHaveURL('/settings/time-windows');
    await expect(page.getByTestId('tw.day.title')).toHaveText('Montag');
    const rows = page.getByTestId('tw.row');
    await expect(rows).toHaveCount(5);
    await expect(rows.getByTestId('tw.row.use')).toHaveText([
      'Noch nicht genutzt',
      'Noch nicht genutzt',
      'Noch nicht genutzt',
      '3 Angebote',
      'Noch nicht genutzt',
    ]);

    // The bin on the fourth: not removed; the row says why and leads to the offerings.
    const fourth = rows.nth(3);
    await fourth.getByTestId('tw.row.remove').click();
    const blocked = fourth.getByTestId('tw.row.blocked');
    await expect(blocked.getByTestId('tw.row.blocked.text')).toHaveText('Zeitfenster 4 wird von 3 Angeboten genutzt.');
    await expect(blocked).toHaveText(
      /^Zeitfenster 4 wird von 3 Angeboten genutzt\. Es kann darum nicht entfernt werden\. Diese Angebote zuerst verschieben oder absagen\. Beginn und Ende lassen sich ändern\.\s*Zu den Angeboten$/,
    );
    await expect(blocked.getByTestId('tw.row.blocked.link')).toHaveText('Zu den Angeboten');
    await expect(rows).toHaveCount(5);
    await expect(page.getByTestId('tw.state')).toHaveText('Gespeichert');
    // Its start and end stay editable (changing them is UJ-17.S27).
    await expect(fourth.getByTestId('tw.row.start')).toBeEditable();
    await expect(fourth.getByTestId('tw.row.end')).toBeEditable();
    await shot('UJ-17.E13', 'TimeWindows');

    // An unused window is removed at once.
    await rows.nth(4).getByTestId('tw.row.remove').click();
    await expect(rows).toHaveCount(4);
    await expect(rows.getByTestId('tw.row.use')).toHaveText([
      'Noch nicht genutzt',
      'Noch nicht genutzt',
      'Noch nicht genutzt',
      '3 Angebote',
    ]);
    await page.getByTestId('tw.save').click();
    await expect(page.getByTestId('tw.note')).toHaveText('Gespeichert um 09:00.');

    // Zu den Angeboten: the catalog of Epoch 2 on Monday, the three offerings.
    await fourth.getByTestId('tw.row.remove').click();
    await fourth.getByTestId('tw.row.blocked.link').click();
    await expect(page).toHaveURL(/\/modules\/catalog\?day=1$/);
    await expect(page.getByTestId('catalog.day.1')).toHaveAttribute('aria-pressed', 'true');
    const offered = page.getByTestId('catalog.row');
    await expect(offered.getByTestId('catalog.row.title')).toHaveText([
      'Holzwerkstatt I',
      'Holzwerkstatt II',
      'Holzwerkstatt III',
    ]);
    await expect(offered.getByTestId('catalog.row.time')).toHaveText(Array(3).fill('Mo 13:30–14:30'));
    await shot('UJ-17.E13', 'Catalog');
  });

  test('the bin on the Werkraum and on Werken, which offerings and modules use; the Werkraum renamed live @UJ-17.E28', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    // The preconditions: three offerings in the Werkraum; a fourth module of Werken (three are in the
    // fixture).
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await withRpc(lukas, server, async (rpc) => {
      await threeOfferings(rpc, (werkraum) => ({ noFixedTime: true, roomId: werkraum }));
      const subjects = (
        await firstValueFrom(rpc.transport.request(settingsService, settingsService.methods.getSchoolSettings, {}))
      ).settings!.subjects;
      await firstValueFrom(
        rpc.transport.request(modules, modules.methods.createModule, {
          idempotencyKey: crypto.randomUUID(),
          fields: {
            title: 'Holzwerkstatt IV',
            subjectId: subjects.find((x) => x.name === 'Werken')!.id,
            kind: ModuleKind.MODULE_KIND_GUIDED,
            workloadTenths: 20,
            description: 'Möbel aus Massivholz.',
            completionCriteria: '',
            learningGoals: [],
            additionalInfo: '',
            typeLabel: '',
            typeBuiltin: false,
            code: '',
          },
        }),
      );
    });
    // Lukas has his modules open on a second browser.
    await lukas.getByTestId('shell.nav.modules').click();
    const holz = lukas
      .getByTestId('modules.card')
      .filter({ has: lukas.getByTestId('modules.card.title').getByText('Holzwerkstatt II', { exact: true }) });
    await expect(holz.getByTestId('modules.card.place')).toHaveText('Werkraum · höchstens 12');

    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.settings').click();
    await expect(page).toHaveURL('/settings');

    // The room: kept, with how many offerings use it and the way to them.
    const roomCard = page.getByTestId('settings.rooms');
    await roomCard.getByTestId('settings.rooms.edit').click();
    const werkraum = roomCard.getByTestId('settings.room').nth(seed.lists.rooms.indexOf('Werkraum'));
    await expect(werkraum.getByTestId('settings.room.name')).toHaveValue('Werkraum');
    await expect(werkraum.getByTestId('settings.room.inUse')).toHaveText('in Gebrauch');
    const roomsBefore = await roomCard.getByTestId('settings.room').count();
    await werkraum.getByTestId('settings.room.remove').click();
    await expect(werkraum.getByTestId('settings.room.blocked.text')).toHaveText(
      'Werkraum wird von 3 Angeboten genutzt.',
    );
    await expect(werkraum.getByTestId('settings.room.blocked.link')).toHaveText('Zu den Angeboten');
    await expect(werkraum.getByTestId('settings.room.blocked.link')).toHaveAttribute('href', '/modules/catalog');
    await expect(roomCard.getByTestId('settings.room')).toHaveCount(roomsBefore);
    await shot('UJ-17.E28', 'SettingsSchool');
    await roomCard.getByTestId('settings.rooms.cancel').click();

    // The subject: kept, with how many modules use it and the way to them.
    const subjectCard = page.getByTestId('settings.subjects');
    await subjectCard.getByTestId('settings.subjects.edit').click();
    const werken = subjectCard
      .getByTestId('settings.subject')
      .nth(seed.lists.subjects.findIndex((x) => x.name === 'Werken'));
    await expect(werken.getByTestId('settings.subject.name')).toHaveValue('Werken');
    await expect(werken.getByTestId('settings.subject.inUse')).toHaveText('in Gebrauch');
    await werken.getByTestId('settings.subject.remove').click();
    await expect(werken.getByTestId('settings.subject.blocked.text')).toHaveText('Werken wird von 4 Modulen genutzt.');
    await expect(werken.getByTestId('settings.subject.blocked.link')).toHaveText('Zu den Modulen');
    await expect(werken.getByTestId('settings.subject.blocked.link')).toHaveAttribute('href', '/modules?view=all');
    await shot('UJ-17.E28', 'SettingsSchool');
    await subjectCard.getByTestId('settings.subjects.cancel').click();

    // The Werkraum renamed to Holzwerkstatt: saved, and live on Lukas's offerings.
    await roomCard.getByTestId('settings.rooms.edit').click();
    await expect(werkraum.getByTestId('settings.room.name')).toHaveValue('Werkraum');
    await werkraum.getByTestId('settings.room.name').fill('Holzwerkstatt');
    await roomCard.getByTestId('settings.rooms.save').click();
    await expect(roomCard.getByTestId('settings.rooms.saved')).toHaveText('Gespeichert um 09:00');
    await expect(roomCard.getByTestId('settings.rooms.item').getByText('Holzwerkstatt', { exact: true })).toBeVisible();
    await expect(holz.getByTestId('modules.card.place')).toHaveText('Holzwerkstatt · höchstens 12');
    await shot('UJ-17.E28', 'SettingsSchool');

    // The module codes keep their prefix.
    await withRpc(lukas, server, async (rpc) => {
      const mine = await firstValueFrom(
        rpc.transport.request(modules, modules.methods.listMyModules, { archived: false }),
      );
      expect(mine.modules.filter((m) => m.title.startsWith('Holzwerkstatt')).map((m) => m.code)).toEqual([
        'WER-001',
        'WER-002',
        'WER-003',
        'WER-004',
      ]);
    });
  });
});

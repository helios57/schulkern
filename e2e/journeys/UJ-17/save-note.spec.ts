import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';

// UJ-17: what a card of the settings says after *Speichern* (issue #359; REQ-CUST-GOV-024, -028; board SettingsSchool).
// The message stands where the button is (or was) and is on the screen without scrolling, also on a phone.

const svc = SettingsServiceDefinition;
const SAVED = 'Gespeichert um 08:00';

async function openSettings(page: Page): Promise<void> {
  await useSession(page, 'karin');
  await page.goto('/settings');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Einstellungen');
}

/** Another window of the school admin renames a level: the setup of a real collision. */
async function renameLevel(page: Page, server: Server, from: string, to: string): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const now = (await firstValueFrom(rpc.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
    await firstValueFrom(
      rpc.transport.request(svc, svc.methods.saveSchoolSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: now.version,
        section: {
          $case: 'levels',
          levels: {
            levels: now.levels.map((l) => (l.name === from ? { ...l, name: to } : l)),
            gradeLabels: now.gradeLabels,
          },
        },
      }),
    );
  } finally {
    rpc.close();
  }
}

test.describe('UJ-17 the message after saving a card of the settings', () => {
  test('every card says at its button that it is saved, and the first save counts @UJ-17.S100 @phone', async ({
    page,
    shot,
  }) => {
    await openSettings(page);
    const levels = page.getByTestId('settings.levels');
    await levels.getByTestId('settings.levels.edit').click();
    const name = levels.getByTestId('settings.level.name');
    await name.nth(3).fill('Oberstufe');

    // While the levels are open she saves another card; all cards share one version of the settings.
    const rooms = page.getByTestId('settings.rooms');
    await rooms.getByTestId('settings.rooms.edit').click();
    const roomName = rooms.getByTestId('settings.room.name');
    await rooms.getByTestId('settings.rooms.add').click();
    await expect(roomName.last()).toHaveValue('');
    await roomName.last().fill('Atelier');
    await rooms.getByTestId('settings.rooms.save').click();
    await expect(rooms.getByTestId('settings.rooms.saved')).toHaveText(SAVED);
    await expect(rooms.getByTestId('settings.rooms.saved')).toBeInViewport({ ratio: 1 });

    // The levels are saved at the first click, with what she typed.
    const saved = levels.getByTestId('settings.levels.saved');
    const names = levels.getByTestId('settings.levels.item.name');
    await levels.getByTestId('settings.levels.save').click();
    await expect(saved).toHaveText(SAVED);
    await expect(saved).toBeInViewport({ ratio: 1 });
    await expect(levels.getByTestId('settings.levels.failed')).toHaveCount(0);
    await expect(names).toHaveText(['Spielgruppe', 'Kindergarten', 'Primarschule', 'Oberstufe']);
    await expect(rooms.getByTestId('settings.rooms.item').filter({ hasText: 'Atelier' })).toHaveCount(1);

    // A second save right after the first.
    await levels.getByTestId('settings.levels.edit').click();
    await expect(saved).toHaveText('');
    await name.nth(2).fill('Unterstufe');
    await levels.getByTestId('settings.levels.save').click();
    await expect(saved).toHaveText(SAVED);
    await expect(saved).toBeInViewport({ ratio: 1 });
    await expect(names).toHaveText(['Spielgruppe', 'Kindergarten', 'Unterstufe', 'Oberstufe']);

    // A class says it on its own card, the API access at its button.
    const row = page.getByTestId('settings.classes.item').filter({ hasText: 'OS 7/8' });
    await row.getByTestId('settings.classes.item.edit').click();
    await page.getByTestId('settings.class.name').fill('Oberstufe 1');
    await page.getByTestId('settings.class.save').click();
    const renamed = page.getByTestId('settings.classes.item').filter({ hasText: 'Oberstufe 1' });
    await expect(renamed.getByTestId('settings.classes.item.saved')).toHaveText(SAVED);
    await expect(renamed.getByTestId('settings.classes.item.saved')).toBeInViewport({ ratio: 1 });
    await page.getByTestId('settings.api.staff').click();
    await page.getByTestId('settings.api.save').click();
    await expect(page.getByTestId('settings.api.status')).toHaveText(SAVED);
    await expect(page.getByTestId('settings.api.status')).toBeInViewport({ ratio: 1 });
    await shot('UJ-17.S100', 'SettingsSchool');
  });

  test('nothing saved is said at the button too: a wrong entry far above, and a real collision @UJ-17.E100 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await openSettings(page);
    const card = page.getByTestId('settings.levels');
    const failed = card.getByTestId('settings.levels.failed');
    const name = card.getByTestId('settings.level.name');
    await card.getByTestId('settings.levels.edit').click();
    await name.nth(0).fill('');
    await card.getByTestId('settings.levels.save').click();
    await expect(failed).toHaveText('Nicht gespeichert: Weiter oben stimmt eine Eingabe noch nicht.');
    await expect(failed).toBeInViewport({ ratio: 1 });
    await expect(card.getByTestId('settings.levels.saved')).toHaveText('');
    await shot('UJ-17.E100', 'SettingsSchool');
    await card.getByTestId('settings.levels.failed.go').click();
    await expect(name.nth(0)).toBeFocused();
    await expect(name.nth(0)).toBeInViewport({ ratio: 1 });
    await name.nth(0).fill('Spielgruppe');
    await expect(failed).toHaveCount(0);

    // Meanwhile another window renamed a level: her change does not overwrite it, and what she typed stays.
    await renameLevel(page, server, 'Primarschule', 'Unterstufe');
    await name.nth(3).fill('Oberstufe');
    await card.getByTestId('settings.levels.save').click();
    await expect(failed).toContainText('Inzwischen hat jemand anderes hier gespeichert');
    await expect(failed).toBeInViewport({ ratio: 1 });
    await expect(name.nth(2)).toHaveValue('Primarschule');
    await expect(name.nth(3)).toHaveValue('Oberstufe');
    // Saved again it is refused again; only *Neuen Stand laden* drops the entries.
    await card.getByTestId('settings.levels.save').click();
    await expect(failed).toContainText('Die Eingaben stehen noch da.');
    await expect(name.nth(3)).toHaveValue('Oberstufe');
    await card.getByTestId('settings.levels.failed.reload').click();
    await expect(failed).toHaveCount(0);
    await expect(name.nth(2)).toHaveValue('Unterstufe');
    await expect(name.nth(3)).toHaveValue('Orientierungsschule');
    await name.nth(3).fill('Oberstufe');
    await card.getByTestId('settings.levels.save').click();
    await expect(card.getByTestId('settings.levels.saved')).toHaveText(SAVED);
    await expect(card.getByTestId('settings.levels.item.name')).toHaveText([
      'Spielgruppe',
      'Kindergarten',
      'Unterstufe',
      'Oberstufe',
    ]);
  });
});

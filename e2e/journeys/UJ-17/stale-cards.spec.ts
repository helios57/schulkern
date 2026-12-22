import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { setUpSites } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.E116: two admins change one class (issue 364; REQ-CUST-GOV-024, -029; board SettingsSchool). The second is told and
// keeps what she typed; only *Neuen Stand laden* drops it.

const people = MasterDataServiceDefinition;

test.describe('UJ-17 two admins on one class', () => {
  test('a class somebody else saved meanwhile is not overwritten, and the sites follow the classes @UJ-17.E116 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    await withRpc(page, server, setUpSites);
    await page.goto('/settings');
    const card = page.getByTestId('settings.classes');
    const item = (name: string) =>
      card
        .getByTestId('settings.classes.item')
        .filter({ has: page.getByTestId('settings.classes.item.name').getByText(name, { exact: true }) });
    const name = card.getByTestId('settings.class.name');
    const failed = card.getByTestId('settings.class.failed');
    await item('OS 7/8').getByTestId('settings.classes.item.edit').click();
    await name.fill('Oberstufe 1');

    await withRpc(page, server, async (rpc) => {
      const all = (await firstValueFrom(rpc.transport.request(people, people.methods.listClasses, {}))).classes;
      const now = all.find((c) => c.name === 'OS 7/8')!;
      await firstValueFrom(
        rpc.transport.request(people, people.methods.saveClass, {
          idempotencyKey: crypto.randomUUID(),
          classId: now.id,
          name: 'Oberstufe Lernwil',
          siteId: now.siteId,
          classTeacherId: now.classTeacherId,
          confirmNoCoach: false,
          opened: now,
        }),
      );
    });

    const save = card.getByTestId('settings.class.save');
    await save.click();
    await expect(failed).toContainText('Inzwischen hat jemand anderes hier gespeichert');
    await expect(name).toHaveValue('Oberstufe 1');
    await save.click();
    await expect(failed).toContainText('Die Eingaben stehen noch da.');
    await expect(name).toHaveValue('Oberstufe 1');
    await shot('UJ-17.E116', 'SettingsSchool');

    await card.getByTestId('settings.class.failed.reload').click();
    await expect(failed).toHaveCount(0);
    await expect(name).toHaveValue('Oberstufe Lernwil');
    await expect(name).toBeFocused();
    await name.fill('Oberstufe 1');
    const second = seed.grids.sites[1]!.name;
    await card.getByTestId('settings.class.site').selectOption({ label: second });
    await save.click();
    await expect(item('Oberstufe 1').getByTestId('settings.classes.item.saved')).toHaveText('Gespeichert um 08:00');

    // *Standorte* has the site from the other card.
    const row = page
      .getByTestId('settings.sites.class')
      .filter({ has: page.getByLabel('Oberstufe 1', { exact: true }) });
    await expect(page.getByTestId('settings.sites.class.value').filter({ hasText: second })).toHaveCount(3);
    await page.getByTestId('settings.sites.edit').click();
    await expect(row.getByTestId('settings.sites.class.site').locator('option:checked')).toHaveText(second);
  });
});

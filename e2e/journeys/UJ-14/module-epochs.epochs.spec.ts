import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import type { RawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { epochOf, moduleId, offer } from '../../fixtures/warnings';

// UJ-14.S36, E35: Alle Module der Schule by epoch, one row per module with who offers it (wish #357, feature epochs, board Modules;
// REQ-CUST-ACAD-007, -049). Lukas (UP-04) uses the session the setup project signed in for real.

const HOLZ = 'Holzwerkstatt I';
const HOLZ3 = 'Holzwerkstatt III';

const row = (page: Page, title: string) =>
  page
    .getByTestId('modules.row')
    .filter({ has: page.getByTestId('modules.row.title').getByText(title, { exact: true }) });

async function write(server: Server, newPage: () => Promise<Page>, plan: (admin: RawRpc) => Promise<void>) {
  const office = await newPage();
  await useSession(office, 'karin');
  await withRpc(office, server, plan);
  await server.quiesce();
}

test.describe('UJ-14 the module catalog by epoch', () => {
  test('the running epoch first with who offers each module, another epoch, then the whole catalog @UJ-14.S36 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await server.clock.set('2026-11-02T09:00:00+01:00');
    await server.quiesce();
    await write(server, newPage, async (admin) => {
      const holz = await moduleId(admin, HOLZ);
      const at = async (epoch: number, teacher: string, weekday: number, groupLabel = '') =>
        offer(admin, holz, teacher, {
          epochId: (await epochOf(admin, epoch)).id,
          weekday,
          firstWindow: 1,
          lastWindow: 1,
          groupLabel,
        });
      await at(1, 'Lukas Meier', 1);
      await at(2, 'Lukas Meier', 1, 'G1');
      await at(2, 'Petra Lang', 2, 'G2');
      await at(3, 'Lukas Meier', 1);
      await offer(admin, await moduleId(admin, HOLZ3), 'Lukas Meier', {
        epochId: (await epochOf(admin, 3)).id,
        weekday: 4,
        firstWindow: 1,
        lastWindow: 1,
      });
    });
    await useSession(page, 'lukas');
    await page.getByTestId('shell.nav.modules').click();
    await page.getByTestId('modules.view.all').click();

    // Epoch 2 runs: only its module, one row, both teachers, one link per group.
    const epoch = page.getByTestId('modules.epoch');
    await expect(epoch.locator('option:checked')).toHaveText('Epoche 2 (läuft)');
    await expect(page.getByTestId('modules.row.title')).toHaveText([HOLZ]);
    await expect(row(page, HOLZ).getByTestId('modules.row.teacher')).toHaveText(
      'Modul von Lukas Meier · unterrichtet von Lukas Meier, Petra Lang',
    );
    await expect(row(page, HOLZ).getByTestId('modules.row.people')).toHaveText([
      'Teilnehmende · Mo 08:30 · Gruppe G1',
      'Teilnehmende · Di 08:30 · Gruppe G2',
    ]);
    await expect(page.getByTestId('modules.count')).toHaveText('1 von 1 Modulen');
    await shot('UJ-14.S36', 'Modules');

    await epoch.selectOption({ label: 'Epoche 3' });
    await expect(page.getByTestId('modules.row.title')).toHaveText([HOLZ, HOLZ3]);
    await expect(page.getByTestId('modules.row.teacher')).toHaveText([
      'Geschrieben und unterrichtet von Lukas Meier',
      'Geschrieben und unterrichtet von Lukas Meier',
    ]);
    await expect(page.getByTestId('modules.count')).toHaveText('2 von 2 Modulen');
    await page.getByTestId('modules.search').fill('III');
    await expect(page.getByTestId('modules.count')).toHaveText('1 von 2 Modulen');
    await page.getByTestId('modules.search').fill('');

    // The whole catalog: every module with its author, no way to participants.
    await epoch.selectOption({ label: 'Alle Epochen' });
    const all = seed.modules.length;
    await expect(page.getByTestId('modules.count')).toHaveText(`${all} von ${all} Modulen`);
    const wasser = seed.modules.find((m) => m.title === 'Naturlehre: Wasser')!;
    await expect(row(page, wasser.title).getByTestId('modules.row.teacher')).toHaveText(`Modul von ${wasser.owner}`);
    await expect(page.getByTestId('modules.row.people')).toHaveCount(0);
    await shot('UJ-14.S36', 'Modules');
  });

  test('in the holidays the next epoch, still empty, with the way to the whole catalog @UJ-14.E35', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await server.clock.set('2026-10-14T09:00:00+02:00');
    await server.quiesce();
    // Only Epoch 1, which is over, has an offering.
    await write(server, newPage, async (admin) => {
      await offer(admin, await moduleId(admin, HOLZ), 'Lukas Meier', {
        epochId: (await epochOf(admin, 1)).id,
        weekday: 1,
        firstWindow: 1,
        lastWindow: 1,
      });
    });
    await useSession(page, 'lukas');
    await page.goto('/modules?view=all');
    await expect(page.getByTestId('modules.epoch').locator('option:checked')).toHaveText('Epoche 2');
    await expect(page.getByTestId('modules.none')).toContainText(
      'In Epoche 2 bietet noch niemand ein Modul an, das dazu passt.',
    );
    await expect(page.getByTestId('modules.row')).toHaveCount(0);
    await shot('UJ-14.E35', 'Modules');
    await page.getByTestId('modules.none.allEpochs').click();
    await expect(page.getByTestId('modules.row')).toHaveCount(seed.modules.length);
  });
});

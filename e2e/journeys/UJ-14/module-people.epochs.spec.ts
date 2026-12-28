import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { openEpochs } from '../../fixtures/epoch-groups';
import { withRpc } from '../../fixtures/catalog';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import { epochOf, moduleId, offer } from '../../fixtures/warnings';
import { PETRA } from '../../fixtures/weekplans';

// UJ-14.S41, S42, S43 (slice 2F.32, #479 and #480, feature epochs, boards Modules, ModuleEdit, TeacherModule and OfferingEdit;
// REQ-CUST-ACAD-007): who wrote a module and who teaches it, and the way from *Meine Module* to each offering. *Holzwerkstatt I* is Lukas
// Meier's module; Petra Lang teaches it.

const HOLZ = 'Holzwerkstatt I';

const card = (page: Page, title: string) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(title, { exact: true }) });
const row = (page: Page, title: string) =>
  page
    .getByTestId('modules.row')
    .filter({ has: page.getByTestId('modules.row.title').getByText(title, { exact: true }) });

/** Petra Lang gives *Holzwerkstatt I* on Tuesday, window 1, in each of the epochs; returns the offerings. */
async function petraTeaches(server: Server, office: Page, epochs: readonly number[]): Promise<string[]> {
  await useSession(office, 'karin');
  const made = await withRpc(office, server, async (admin) => {
    const module = await moduleId(admin, HOLZ);
    const ids: string[] = [];
    for (const n of epochs) {
      const epochId = (await epochOf(admin, n)).id;
      ids.push(await offer(admin, module, 'Petra Lang', { epochId, weekday: 2, firstWindow: 1, lastWindow: 1 }));
    }
    return ids;
  });
  await server.quiesce();
  return made;
}

test.describe('UJ-14 whose module it is', () => {
  test('both lists name who wrote the module and who teaches it, the search finds Petra, and the titles open the modules @UJ-14.S41 @phone', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    await server.clock.set('2026-11-02T09:00:00+01:00');
    await server.quiesce();
    await petraTeaches(server, await newPage(), [2]);
    await useSession(page, 'lukas');
    await page.goto('/modules');
    const by = 'Modul von Lukas Meier · unterrichtet von Petra Lang';
    await expect(card(page, HOLZ).getByTestId('modules.card.by')).toHaveText(by);
    await expect(card(page, 'Holzwerkstatt III').getByTestId('modules.card.by')).toHaveText('Modul von Lukas Meier');
    await shot('UJ-14.S41', 'Modules');
    await page.getByTestId('modules.view.all').click();
    await expect(row(page, HOLZ).getByTestId('modules.row.teacher')).toHaveText(by);
    await page.getByTestId('modules.epoch').selectOption({ label: 'Alle Epochen' });
    await page.getByTestId('modules.search').fill('petra');
    // She teaches the one and wrote the others.
    await expect(row(page, HOLZ)).toHaveCount(1);
    for (const text of await page.getByTestId('modules.row.teacher').allInnerTexts())
      expect(text).toContain('Petra Lang');
    await shot('UJ-14.S41', 'Modules');
    const other = page.getByTestId('modules.row').filter({ hasText: 'Modul von Petra Lang' }).first();
    await other.getByTestId('modules.row.title').click();
    await expect(page).toHaveURL(/\/modules\/[0-9a-f-]{36}$/);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(page.getByTestId('moduleEdit.save')).toHaveCount(0);
    await shot('UJ-14.S41', 'ModuleEdit');
    await page.goto('/modules');
    await card(page, HOLZ).getByTestId('modules.card.title').click();
    await expect(page).toHaveURL(/\/modules\/[0-9a-f-]{36}$/);
  });

  test('Petra Lang finds the module of Lukas she teaches, with the way to her offering and its form, not to the module’s @UJ-14.S42 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set('2026-10-06T09:00:00+02:00');
    await server.quiesce();
    await petraTeaches(server, await newPage(), [2]);
    await signIn(page, server, mail, PETRA.email);
    await page.goto('/modules');
    const his = card(page, HOLZ);
    await expect(his.getByTestId('modules.card.by')).toHaveText('Modul von Lukas Meier · unterrichtet von Petra Lang');
    await expect(his.getByTestId('modules.card.edit')).toHaveCount(0);
    const own = page
      .getByTestId('modules.card')
      .filter({ hasText: /Modul von Petra Lang|unterrichtet von Petra Lang/ });
    await expect(own.getByTestId('modules.card.edit').first()).toHaveText('Modul bearbeiten');
    await openEpochs(his);
    await shot('UJ-14.S42', 'Modules');
    await his.getByTestId('modules.card.people').click();
    await expect(page.getByTestId('tm.title')).toHaveText(HOLZ);
    await shot('UJ-14.S42', 'TeacherModule');
    await page.goBack();
    await his.getByTestId('modules.card.change').click();
    await expect(page).toHaveURL(/\/offer\?offering=/);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await shot('UJ-14.S42', 'OfferingEdit');
  });

  test('after Epoch 1 the card has the offerings of Epochs 1 and 4 by name, only the later one can be changed @UJ-14.S43 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set('2026-10-12T09:00:00+02:00');
    await server.quiesce();
    const [first] = await petraTeaches(server, await newPage(), [1, 4]);
    await signIn(page, server, mail, PETRA.email);
    await page.goto('/modules');
    const holz = await openEpochs(card(page, HOLZ));
    await expect(holz.getByTestId('modules.card.epoch.name')).toHaveText([
      'Epoche 1: 1 Angebot, vorbei',
      'Epoche 4: 1 Angebot',
    ]);
    const lines = holz.getByTestId('modules.card.other');
    await expect(lines.getByTestId('modules.card.other.open')).toHaveText(['Di 08:30–09:30', 'Di 08:30–09:30']);
    await expect(lines.nth(0).getByTestId('modules.card.other.change')).toHaveCount(0);
    await expect(lines.nth(1).getByTestId('modules.card.other.change')).toHaveText('Angebot bearbeiten');
    await shot('UJ-14.S43', 'Modules');
    await lines.nth(0).getByTestId('modules.card.other.open').click();
    await expect(page).toHaveURL(new RegExp(`/modules/offering/${first}`));
    await expect(page.getByTestId('tm.title')).toHaveText(HOLZ);
    await shot('UJ-14.S43', 'TeacherModule');
  });
});

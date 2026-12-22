import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { setUpGrids } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S96: the Arten of the Modulform Angebot on one time grid (wish #184, feature epochs, board TimeWindows;
// REQ-CUST-ACAD-039). The school admin Karin (UP-09) uses the session the setup project signed in for real.

test('Mittelstufe Spielhausen gets Angebot in Violett, draussen and Kochen; the Standardraster keeps the built-in label @UJ-17.S96 @phone', async ({
  page,
  server,
  mail,
  shot,
}) => {
  await server.clock.set('2026-12-01T09:00:00+01:00');
  await server.quiesce();
  await useSession(page, 'karin');
  await withRpc(page, server, (admin) => setUpGrids(admin));
  await server.quiesce();
  const before = await mail.recipients();

  await page.goto('/settings/time-windows');
  await page.getByTestId('tw.grid.select').selectOption({ label: seed.grids.grids[0]!.name });
  const rows = page
    .getByTestId('kinds.row')
    .filter({ has: page.getByTestId('kinds.row.kind').getByText('Angebot', { exact: true }) });
  await expect(rows).toHaveCount(1);
  await rows.getByTestId('kinds.row.colour').and(page.locator('[data-n="9"]')).click();
  await expect(rows.getByTestId('kinds.row.colourName')).toHaveText('Violett');
  const add = page.getByLabel('Modulform der neuen Art', { exact: true });
  await expect(add.locator('option')).toHaveCount(6);
  await expect(add.locator('option').last()).toHaveText('Angebot');
  for (const [i, name, colour] of [
    [1, 'draussen', 5],
    [2, 'Kochen', 2],
  ] as const) {
    await add.selectOption({ label: 'Angebot' });
    await page.getByTestId('kinds.add').click();
    await expect(rows).toHaveCount(i + 1);
    await rows.nth(i).getByTestId('kinds.row.label').fill(name);
    await rows
      .nth(i)
      .getByTestId('kinds.row.colour')
      .and(page.locator(`[data-n="${colour}"]`))
      .click();
  }
  await page.getByTestId('kinds.save').click();
  await expect(page.getByTestId('kinds.note')).toHaveText('Die Arten sind gespeichert.');
  const colours = rows.locator('[data-e2e="kinds.row.colour"][aria-pressed="true"]');
  expect(
    await rows.getByTestId('kinds.row.label').evaluateAll((l) => l.map((x) => (x as HTMLInputElement).value)),
  ).toEqual(['Angebot', 'draussen', 'Kochen']);
  expect(await colours.evaluateAll((l) => l.map((x) => x.getAttribute('data-n')))).toEqual(['9', '5', '2']);
  await shot('UJ-17.S96', 'TimeWindows');

  await page.getByTestId('tw.grid.select').selectOption({ label: seed.grids.defaultName });
  await expect(rows).toHaveCount(1);
  await expect(rows.getByTestId('kinds.row.colour').and(page.locator('[data-n="0"]'))).toHaveAttribute(
    'aria-pressed',
    'true',
  );

  // One audit row per Art; nobody is told.
  await page.goto('/overview');
  await expect(page.getByTestId('people.dashboard.audit.what').filter({ hasText: 'Art «' })).toHaveCount(3);
  await server.quiesce();
  expect(await mail.recipients()).toEqual(before);
});

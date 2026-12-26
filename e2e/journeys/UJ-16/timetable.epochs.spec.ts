import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { setUpGrids } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, plannerWorld } from '../../fixtures/planner';
import { pick } from '../../fixtures/scope';
import { seed } from '../../fixtures/seed';
import { createModule, moduleId, offer } from '../../fixtures/warnings';
import { clickIfNarrow } from '../../fixtures/viewport';
import { enrolFor, studentIds } from '../../fixtures/week';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';

// UJ-16.S67: the timetable of all offerings of an epoch for staff, the second view of Angebote der Epoche (wish #356, feature
// epochs, board Catalog; REQ-CUST-ACAD-059, -023). Lukas (UP-04) uses the session the setup project signed in for real.

const spielhausen = seed.grids.grids[0]!;
const PEOPLE = ['Lara Wenger', 'Finn Gerber', 'Tim Aebi'] as const;
const GEO = 'Geografie: Alpen · G2';

/** The offerings in a window of the timetable. */
const slots = (page: Page, day: number, window: number) =>
  page.locator(`[data-e2e="timetable.cell"][data-day="${day}"][data-window="${window}"]`).getByTestId('timetable.slot');

test('Lukas reads every offering per window, opens an offering with its number and names, another grid, and the PDF without names @UJ-16.S67 @phone', async ({
  page,
  server,
  newPage,
  shot,
}) => {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  await withRpc(office, server, async (admin) => {
    const grids = await setUpGrids(admin);
    const world = await plannerWorld(admin);
    const ids = await studentIds(admin);
    for (const name of PEOPLE) await enrolFor(admin, ids.get(name)!, world.offerings['geo2']!);
    // Handarbeit has a maximum: this one asks for a place, the draw comes at the end of the window.
    await enrolFor(admin, ids.get('Mia Roth')!, world.offerings['handarbeit']!);
    const at = { epochId: world.epoch, weekday: 2, firstWindow: 1, lastWindow: 1 };
    // A draft, an offering without a fixed time and one on another grid.
    await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', at, false);
    await offer(admin, await moduleId(admin, 'Zeichnen'), 'Ruth Ammann', { epochId: world.epoch, noFixedTime: true });
    const garden = await createModule(admin, 'Schulgarten', '', ModuleKind.MODULE_KIND_GUIDED, 10);
    await offer(admin, garden, 'Ruth Ammann', { ...at, gridId: grids[spielhausen.name]! });
  });
  await useSession(page, 'lukas');
  await page.goto('/modules/catalog');
  // His class narrows the list to Mittelstufe at Spielhausen, and the timetable would open on its grid.
  await pick(page, 'Alle Stufen', 'Alle Standorte');
  await page.getByTestId('catalog.search').fill('holz');
  await page.getByTestId('catalog.view.timetable').click();
  const day = page.getByTestId('timetable.day').nth(1);
  await expect(page.getByTestId('timetable.week')).toBeVisible();
  await clickIfNarrow(day);

  // Tuesday: every teacher's offerings; Holzwerkstatt II stands in both of its windows; no draft.
  await expect(slots(page, 2, 3).getByTestId('timetable.slot.title')).toHaveText([
    'Geografie: Alpen · G2',
    'Handarbeit',
    'Lernzeit',
  ]);
  for (const window of [4, 5])
    await expect(slots(page, 2, window).getByTestId('timetable.slot.title')).toHaveText(['Holzwerkstatt II']);
  await expect(page.getByTestId('timetable.slot.title').filter({ hasText: 'Töpfern' })).toHaveCount(0);
  await expect(page.getByTestId('timetable.unplaced.row')).toContainText(['Zeichnen']);
  const link = await page.getByTestId('timetable.unplaced.row').getByRole('link').first().boundingBox();
  expect(link!.height).toBeGreaterThanOrEqual(44);
  const geo = slots(page, 2, 3).filter({ hasText: GEO });
  await expect(geo.getByTestId('timetable.slot.where')).toHaveText('Petra Lang');
  await expect(geo.getByTestId('timetable.slot.kind')).toHaveText('1,5 WS · Treffpunkt mit Aufträgen');

  // A click opens it in place: first the number, with another click the names.
  const address = page.url();
  await geo.click();
  await expect(page.getByTestId('timetable.detail')).toHaveCount(1);
  await expect(page.getByTestId('timetable.detail.time')).toHaveText('Di 11:00–12:00');
  await expect(page.getByTestId('timetable.detail.teacher')).toHaveText('Petra Lang');
  await expect(page.getByTestId('timetable.detail.people')).toHaveText('3 eingeschrieben');
  await expect(page.getByTestId('timetable.detail.name')).toHaveCount(0);
  await page.getByTestId('timetable.detail.showNames').click();
  await expect(page.getByTestId('timetable.detail.name')).toHaveText(['Tim Aebi', 'Finn Gerber', 'Lara Wenger']);
  expect(page.url()).toBe(address);
  await shot('UJ-16.S67', 'Catalog');
  // An offering with a maximum before the draw: the student who asked for a place; the other one closes, its names are gone.
  await slots(page, 2, 3).filter({ hasText: 'Handarbeit' }).click();
  await expect(page.getByTestId('timetable.detail.people')).toHaveText('0 eingeschrieben · 1 angefragt');
  await expect(page.getByTestId('timetable.detail.name')).toHaveCount(0);
  await page.getByTestId('timetable.detail.showNames').click();
  await expect(page.getByTestId('timetable.detail.name')).toHaveText(['Mia Roth (angefragt)']);

  // The PDF holds the offerings and no participant.
  const file = await downloadOf(page, () => page.getByTestId('timetable.pdf').click());
  expect(file.suggestedFilename()).toBe('angebote-nach-zeitfenstern-epoche-2.pdf');
  const lines = pdfLines(await bytesOf(file));
  for (const text of [
    'Angebote nach Zeitfenstern',
    'Epoche 2 · 26.10.–18.12.2026',
    seed.grids.defaultName,
    'Handarbeit',
    'Chor',
  ])
    expect(lines).toContain(text);
  const flat = lines.join('\n');
  for (const name of [...PEOPLE, 'Mia Roth']) expect(flat).not.toContain(name);
  expect(flat).not.toContain('eingeschrieben');
  expect(flat).not.toContain('Töpfern');

  // Another grid has its own windows and offerings.
  await page.getByTestId('timetable.grid').selectOption({ label: spielhausen.name });
  await clickIfNarrow(day);
  await expect(page.getByTestId('timetable.slot.title')).toHaveText(['Schulgarten']);
  await expect(page.getByTestId('timetable.detail')).toHaveCount(0);

  // The list keeps its search.
  await page.getByTestId('timetable.grid').selectOption({ label: seed.grids.defaultName });
  await page.getByTestId('catalog.view.list').click();
  await expect(page.getByTestId('catalog.search')).toHaveValue('holz');
  await expect(page.getByTestId('catalog.row.title')).toHaveText(['Holzwerkstatt II']);
});

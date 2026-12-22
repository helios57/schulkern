import type { Locator, Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { setUpGrids } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { BLUE, GREEN, ORANGE, setSubjectColours, setUpArten } from '../../fixtures/kinds';
import { signIn, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { noraAccepts, openOffering } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, moduleId, moveWindow, offer } from '../../fixtures/warnings';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-15.S39: the Art and its colour on the student's screens (slice 2D.11, feature epochs, boards Planner, Browse,
// OfferingInfo and MyWeek; REQ-CUST-ACAD-039, ADR-27). Nora has a login (noraAccepts); Leo (3. Klasse, 3./4. Klasse at
// Spielhausen, no login) is Mirjam's. The school admin writes the grids, the Arten of UJ-17.S70, Holzwerkstatt III with the
// Art Werkstatt (UJ-14.S27), Zeichnen without one and Werken on Mittelstufe Spielhausen (UJ-14.S26) through the domain
// services; Werken is orange. The day is 2026-12-01: the Epoch 3 window is open.

const catalog = CatalogServiceDefinition;
const plans = PlanServiceDefinition;
const spielhausen = seed.grids.grids[0]!;
const DAY = '2026-12-01T09:00:00+01:00';
const HOLZ = 'Holzwerkstatt III';

const cell = (page: Page, day: number, window: number) =>
  page.locator(`[data-e2e="plan.cell"][data-day="${day}"][data-window="${window}"]`);
const option = (c: Locator, title: string) =>
  c
    .getByTestId('plan.option')
    .filter({ has: c.page().getByTestId('plan.option.title').getByText(title, { exact: true }) });

/** Shows Thursday: below 900 px through its tab, from there the whole week is visible. */
async function showThursday(page: Page): Promise<void> {
  const tab = page.getByTestId('plan.day').nth(3);
  await clickIfNarrow(tab);
}

async function setUp(fx: { page: Page; server: Server; mail: Mail; newPage: () => Promise<Page> }): Promise<{
  mirjam: Page;
  holz: string;
}> {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  let holz: string;
  try {
    const grids = await setUpGrids(admin);
    const arten = await setUpArten(admin, grids);
    await setSubjectColours(admin, [['Werken', ORANGE]]);
    const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
    // Holzwerkstatt III (subject Werken, orange) with the Art Werkstatt; Zeichnen without a chosen Art.
    holz = await offer(admin, await moduleId(admin, HOLZ), 'Lukas Meier', {
      epochId,
      weekday: 4,
      ownStart: '13:45',
      ownEnd: '15:15',
      typeId: arten['Werkstatt']!,
    });
    await offer(admin, await moduleId(admin, 'Zeichnen'), 'Ruth Ammann', {
      epochId,
      weekday: 4,
      ownStart: '15:15',
      ownEnd: '15:45',
    });
    await createModule(admin, 'Werken', 'Werken', ModuleKind.MODULE_KIND_GUIDED, 10);
    await offer(admin, await moduleId(admin, 'Werken'), 'Lukas Meier', {
      epochId,
      weekday: 4,
      firstWindow: 1,
      lastWindow: 1,
      gridId: grids[spielhausen.name]!,
    });
  } finally {
    admin.close();
  }
  await noraAccepts(office, page, server, mail);
  const mirjam = await newPage();
  await signIn(mirjam, server, mail, seed.people.mirjam.email);
  return { mirjam, holz };
}

test.describe('UJ-15 the Art on the student screens', () => {
  test('Nora sees Werkstatt in green and Input in blue, filters by Art and finds it in Meine Woche; Leo sees Treffpunkt @UJ-15.S39 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { mirjam, holz } = await setUp({ page, server, mail, newPage });
    // Nora enrols in Holzwerkstatt III (its prerequisite is a warning: the enrolment waits for her coach).
    const noraRpc = await rawRpc(page.request, server.url);
    try {
      await firstValueFrom(
        noraRpc.transport.request(plans, plans.methods.enrol, {
          idempotencyKey: crypto.randomUUID(),
          studentId: '',
          offeringId: holz,
          replaceEnrolmentId: '',
          studentNote: 'Ich habe Holzwerkstatt II im Sommer besucht.',
          alternativeOfferingId: '',
          trial: false,
        }),
      );
    } finally {
      noraRpc.close();
    }

    // Nora's planner: Holzwerkstatt III reads Werkstatt in green, although its subject Werken is orange; Zeichnen reads Input in blue.
    await page.goto('/plan');
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    await showThursday(page);
    const holzOption = option(cell(page, 4, 4), HOLZ);
    await expect(holzOption.getByTestId('plan.option.meta')).toContainText('Werkstatt');
    await expect(holzOption.getByTestId('plan.option.subject')).toHaveText('Werken');
    await expect(holzOption.getByTestId('plan.option.subject')).toHaveAttribute('data-colour', String(GREEN));
    const zeichnen = option(cell(page, 4, 5), 'Zeichnen');
    await expect(zeichnen.getByTestId('plan.option.meta')).toContainText('Input');
    await expect(zeichnen.getByTestId('plan.option.subject')).toHaveAttribute('data-colour', String(BLUE));
    await shot('UJ-15.S39', 'Planner');

    // She enrols in Holzwerkstatt III from the search list; the filter Art lists the Arten of her grid.
    await page.goto('/plan/search?free=0');
    await page.getByTestId('browse.q').fill('Holzwerkstatt');
    const card = page.getByTestId('browse.card').filter({ has: page.getByTestId('browse.card.title').getByText(HOLZ) });
    await expect(card.getByTestId('browse.card.kind')).toHaveText('Werkstatt');
    await expect(card.getByTestId('browse.card.subject')).toHaveAttribute('data-colour', String(GREEN));
    await page.getByTestId('browse.q').fill('');
    await page.getByTestId('browse.chip.kind').click();
    await expect(page.getByTestId('browse.panel.option')).toHaveText([
      'Alle',
      'Input',
      'Werkstatt',
      'Input mit Auftrag',
      'Selbstauftrag',
      'Selbstmodul',
      'Lernzeit/Blockzeit',
      'Angebot',
    ]);
    await page.getByTestId('browse.panel.option').filter({ hasText: 'Werkstatt' }).click();
    await expect(page.getByTestId('browse.card.title')).toHaveText([HOLZ]);
    await shot('UJ-15.S39', 'Browse');

    // The offering page: Werkstatt in green as well.
    await openOffering(page, holz);
    await expect(page.getByTestId('info.kind')).toHaveText('Werkstatt');
    await expect(page.getByTestId('info.subject')).toHaveAttribute('data-colour', String(GREEN));
    await shot('UJ-15.S39', 'OfferingInfo');

    // Meine Woche of Epoch 3 shows it as Werkstatt in green.
    await page.goto('/');
    await page.getByTestId('week.epoch.3').click();
    await expect(page.getByTestId('week.over')).toContainText('Epoche 3');
    const slot = page
      .getByTestId('week.cell.slot')
      .filter({ has: page.getByTestId('week.cell.title').getByText(HOLZ, { exact: true }) })
      .first();
    await expect(slot.getByTestId('week.cell.art')).toHaveText('Werkstatt');
    await expect(slot).toHaveAttribute('data-colour', String(GREEN));
    await shot('UJ-15.S39', 'MyWeek');

    // Leo's planner (Mittelstufe Spielhausen has no own Art of Werken's kind): Werken reads Treffpunkt in its subject's orange.
    await mirjam.goto('/plan');
    await expect(mirjam.getByTestId('plan.child').first()).toHaveAttribute('aria-pressed', 'true');
    await expect(mirjam.getByTestId('plan.grid')).toBeVisible();
    await showThursday(mirjam);
    const werken = option(cell(mirjam, 4, 1), 'Werken');
    await expect(werken.getByTestId('plan.option.meta')).toContainText('Treffpunkt');
    await expect(werken.getByTestId('plan.option.subject')).toHaveAttribute('data-colour', String(ORANGE));
    await shot('UJ-15.S39', 'Planner', mirjam);

    // The raw read agrees: the offering carries its Art, and its subject's colour stays its own.
    const rpc = await rawRpc(page.request, server.url);
    try {
      const got = await firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId: holz }),
      );
      expect([got.offering!.typeLabel, got.offering!.typeColour]).toEqual(['Werkstatt', GREEN]);
    } finally {
      rpc.close();
    }
  });
});

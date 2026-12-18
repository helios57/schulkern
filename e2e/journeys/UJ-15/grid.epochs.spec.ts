import type { Locator, Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { FamilyServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/family';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { setUpGrids } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { noraAccepts } from '../../fixtures/planner';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, moduleId, moveWindow, offer } from '../../fixtures/warnings';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-15.S38, E28: the planner draws the time grid of the student and shows only the offerings of that grid
// (slice 2D.10, feature epochs, boards Planner, MyWeek and Browse; REQ-CUST-ACAD-038, -042, ADR-27). Leo
// (3. Klasse, 3./4. Klasse at Spielhausen, no login) is Mirjam's; Nora has a login and is on the Standardraster.
// The school admin writes the grids and the Epoch 3 offerings of UJ-15 precondition 4 and Werken of
// UJ-14.S26 through the domain services; the day is 2026-12-01, when the Epoch 3 window is open.

const plans = PlanServiceDefinition;
const catalog = CatalogServiceDefinition;
const spielhausen = seed.grids.grids[0]!;
const DAY = '2026-12-01T09:00:00+01:00';

const cell = (page: Page, day: number, window: number) =>
  page.locator(`[data-e2e="plan.cell"][data-day="${day}"][data-window="${window}"]`);
const titlesIn = (c: Locator) => c.getByTestId('plan.option.title');

/** Shows Thursday: below 900 px through its tab, from there the whole week is visible. */
async function showThursday(page: Page): Promise<void> {
  const tab = page.getByTestId('plan.day').nth(3);
  await clickIfNarrow(tab);
}

/** The grids and the offerings: Schulgarten, Holzwerkstatt III and Zeichnen on the Standardraster, Werken on Spielhausen. */
async function world(admin: RawRpc): Promise<Record<string, string>> {
  const grids = await setUpGrids(admin);
  const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
  const ids: Record<string, string> = {};
  await createModule(admin, 'Schulgarten', '', ModuleKind.MODULE_KIND_GUIDED, 10);
  ids['Schulgarten'] = await offer(admin, await moduleId(admin, 'Schulgarten'), 'Simon Hunziker', {
    epochId,
    weekday: 4,
    firstWindow: 4,
    lastWindow: 4,
  });
  ids['Holzwerkstatt III'] = await offer(admin, await moduleId(admin, 'Holzwerkstatt III'), 'Lukas Meier', {
    epochId,
    weekday: 4,
    ownStart: '13:45',
    ownEnd: '15:15',
  });
  ids['Zeichnen'] = await offer(admin, await moduleId(admin, 'Zeichnen'), 'Ruth Ammann', {
    epochId,
    weekday: 4,
    ownStart: '14:30',
    ownEnd: '15:00',
  });
  await createModule(admin, 'Werken', 'Werken', ModuleKind.MODULE_KIND_GUIDED, 10);
  ids['Werken'] = await offer(admin, await moduleId(admin, 'Werken'), 'Lukas Meier', {
    epochId,
    weekday: 4,
    firstWindow: 1,
    lastWindow: 1,
    gridId: grids[spielhausen.name]!,
  });
  return ids;
}

async function setUp(fx: {
  page: Page;
  server: Server;
  mail: Mail;
  newPage: () => Promise<Page>;
}): Promise<{ ids: Record<string, string>; mirjam: Page }> {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  const ids = await world(admin).finally(() => admin.close());
  await noraAccepts(office, page, server, mail);
  const mirjam = await newPage();
  await signIn(mirjam, server, mail, seed.people.mirjam.email);
  return { ids, mirjam };
}

test.describe('UJ-15 the planner draws the time grid of the student', () => {
  test('Leo plans on Mittelstufe Spielhausen and sees only its offerings; Nora keeps the Standardraster without Werken @UJ-15.S38 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { mirjam } = await setUp({ page, server, mail, newPage });

    // Leo (Mirjam acts for him): the three windows of Mittelstufe Spielhausen each day, no Coaching.
    await mirjam.goto('/plan');
    await expect(mirjam.getByTestId('plan.child').first()).toHaveAttribute('aria-pressed', 'true');
    await expect(mirjam.getByTestId('plan.grid')).toBeVisible();
    await expect(mirjam.getByTestId('planner.grid')).toHaveText(`Zeitraster: ${spielhausen.name}`);
    await expect(mirjam.getByTestId('plan.grid')).not.toContainText('Coaching');
    await showThursday(mirjam);
    for (const [i, w] of spielhausen.windows.entries()) {
      await expect(cell(mirjam, 4, i + 1)).toContainText(`${w.start}–${w.end}`);
    }
    await expect(cell(mirjam, 4, 4)).toHaveCount(0);
    // Thursday's first window: Werken and Frei lassen; the third: Frei lassen only (the other three are on the Standardraster).
    await expect(titlesIn(cell(mirjam, 4, 1))).toHaveText(['Werken']);
    await expect(cell(mirjam, 4, 1).getByTestId('plan.free')).toBeVisible();
    await expect(titlesIn(cell(mirjam, 4, 3))).toHaveCount(0);
    await expect(cell(mirjam, 4, 3).getByTestId('plan.free')).toBeVisible();
    await shot('UJ-15.S38', 'Planner', mirjam);

    // His Meine Woche draws the same grid.
    await mirjam.goto('/');
    await expect(mirjam.getByTestId('week.title')).toHaveText('Woche von Leo');
    await mirjam.getByTestId('week.epoch.3').click();
    await expect(mirjam.getByTestId('week.over')).toContainText('Epoche 3');
    await expect(mirjam.getByTestId('myweek.grid')).toHaveText(`Zeitraster: ${spielhausen.name}`);
    await expect(mirjam.getByTestId('week.cell').filter({ hasText: 'Coaching' })).toHaveCount(0);
    await shot('UJ-15.S38', 'MyWeek', mirjam);

    // Nora: the Standardraster as before (Coaching), the three offerings in Thursday's windows, no Werken.
    await page.goto('/plan');
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    await expect(page.getByTestId('plan.grid')).toContainText('Coaching');
    await showThursday(page);
    await expect(titlesIn(cell(page, 4, 4))).toContainText(['Holzwerkstatt III', 'Schulgarten']);
    await expect(titlesIn(cell(page, 4, 5))).toContainText(['Holzwerkstatt III', 'Zeichnen']);
    await expect(page.getByTestId('plan.option.title').filter({ hasText: 'Werken' })).toHaveCount(0);
    await shot('UJ-15.S38', 'Planner');
  });

  test('Nora does not find Werken of Mittelstufe Spielhausen; the raw calls are NOT_FOUND @UJ-15.E28', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { ids, mirjam } = await setUp({ page, server, mail, newPage });
    const mailed = await mail.recipients();

    // Nora types Werken in the search list: Holzwerkstatt III (subject Werken, her grid), not the offering Werken.
    await page.getByTestId('shell.nav.plan').click();
    await page.getByTestId('plan.nav.search').click();
    await expect(page).toHaveURL(/\/plan\/search/);
    await page.getByTestId('browse.q').fill('Werken');
    await expect(page.getByTestId('browse.card.title')).toHaveText(['Holzwerkstatt III']);
    await shot('UJ-15.E28', 'Browse');

    const code = (call: Promise<unknown>) =>
      call.then(
        () => GrpcStatus.OK,
        (error: { code?: GrpcStatus }) => error.code,
      );
    const noraRpc = await rawRpc(page.request, server.url);
    try {
      expect(
        await code(
          firstValueFrom(
            noraRpc.transport.request(plans, plans.methods.getOfferingInfo, {
              offeringId: ids['Werken']!,
              studentId: '',
            }),
          ),
        ),
      ).toBe(GrpcStatus.NOT_FOUND);
      expect(
        await code(
          firstValueFrom(
            noraRpc.transport.request(plans, plans.methods.enrol, {
              idempotencyKey: crypto.randomUUID(),
              studentId: '',
              offeringId: ids['Werken']!,
              replaceEnrolmentId: '',
              studentNote: '',
              alternativeOfferingId: '',
              trial: false,
            }),
          ),
        ),
      ).toBe(GrpcStatus.NOT_FOUND);
      expect(
        await code(
          firstValueFrom(
            noraRpc.transport.request(catalog, catalog.methods.getOffering, { offeringId: ids['Werken']! }),
          ),
        ),
      ).toBe(GrpcStatus.NOT_FOUND);
      expect(
        await code(
          firstValueFrom(
            noraRpc.transport.request(catalog, catalog.methods.getWeekProgramme, { offeringId: ids['Werken']! }),
          ),
        ),
      ).toBe(GrpcStatus.NOT_FOUND);
    } finally {
      noraRpc.close();
    }

    // UP-01 enrols Leo in Schulgarten (Standardraster): NOT_FOUND, nothing is saved.
    const parentRpc = await rawRpc(mirjam.request, server.url);
    try {
      const family = FamilyServiceDefinition;
      const children = await firstValueFrom(parentRpc.transport.request(family, family.methods.listMyChildren, {}));
      const leoId = children.children.find((c) => c.firstName === 'Leo')!.studentId;
      expect(leoId).not.toBe('');
      expect(
        await code(
          firstValueFrom(
            parentRpc.transport.request(plans, plans.methods.enrol, {
              idempotencyKey: crypto.randomUUID(),
              studentId: leoId,
              offeringId: ids['Schulgarten']!,
              replaceEnrolmentId: '',
              studentNote: '',
              alternativeOfferingId: '',
              trial: false,
            }),
          ),
        ),
      ).toBe(GrpcStatus.NOT_FOUND);
    } finally {
      parentRpc.close();
    }
    await server.quiesce();
    expect(await mail.recipients()).toEqual(mailed);
  });
});

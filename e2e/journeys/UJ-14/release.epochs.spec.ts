import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind, ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { expect, test } from '../../fixtures';
import { openEpochs } from '../../fixtures/epoch-groups';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraAccepts } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-14.S7 and UJ-14.E23: a released offering is live for the students, and a cancelled one is gone
// from their screens (slice 2B.2, feature epochs, boards Modules, Planner and Browse). Lukas (UP-04)
// works on his own Meine Module; Nora (UP-03) has the search list open in her page and the planner in a
// second tab. The day is the journey's, 2026-10-06: the Epoch 2 enrolment window is open.

const catalog = CatalogServiceDefinition;
const modules = ModuleServiceDefinition;
const settings = SettingsServiceDefinition;
const plans = PlanServiceDefinition;

/** The cell of a weekday and a window in the planner. */
const cell = (page: Page, weekday: number, position: number) =>
  page.locator(`[data-e2e="plan.cell"][data-day="${weekday}"][data-window="${position}"]`);

/** Shows a weekday in the planner below 900 px, where one day shows at a time. */
async function showDay(page: Page, weekday: number): Promise<void> {
  const tab = page.getByTestId('plan.day').nth(weekday - 1);
  await clickIfNarrow(tab);
}

/** Nora's search list in the page and her planner in a second tab, each on its screen. */
async function noraWatches({
  page,
  newPage,
  newTab,
  server,
  mail,
}: {
  page: Page;
  newPage: () => Promise<Page>;
  newTab: () => Promise<Page>;
  server: Parameters<typeof noraAccepts>[2];
  mail: Parameters<typeof noraAccepts>[3];
}): Promise<{ search: Page; planner: Page }> {
  const office = await newPage();
  await useSession(office, 'karin');
  await noraAccepts(office, page, server, mail);
  await page.getByTestId('shell.nav.plan').click();
  await page.getByTestId('plan.nav.search').click();
  await expect(page.getByTestId('browse.count')).toBeVisible();
  const planner = await newTab();
  await planner.goto('/plan');
  await expect(planner.getByTestId('plan.grid')).toBeVisible();
  return { search: page, planner };
}

test.describe('UJ-14 released offerings are live', () => {
  test('Freigeben: before it neither planner nor search list shows the draft; live, it appears at Mon W5 with Platz anfragen (max. 8) @UJ-14.S7 @phone', async ({
    page,
    server,
    mail,
    newPage,
    newTab,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    // Lukas wrote Werkstatt: Velo flicken (UJ-14.S1) and saved the draft for Epoch 2 on Mon 14:45 with
    // at most 8 places (UJ-14.S6).
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const own = await rawRpc(lukas.request, server.url);
    try {
      const subjects = (await firstValueFrom(own.transport.request(settings, settings.methods.getSchoolSettings, {})))
        .settings!.subjects;
      const created = await firstValueFrom(
        own.transport.request(modules, modules.methods.createModule, {
          idempotencyKey: crypto.randomUUID(),
          fields: {
            title: 'Werkstatt: Velo flicken',
            subjectId: subjects.find((s) => s.name === 'Technik')!.id,
            kind: ModuleKind.MODULE_KIND_GUIDED,
            workloadTenths: 10,
            description: 'Platten flicken, Bremsen und Schaltung einstellen.',
            completionCriteria: '',
            learningGoals: [],
            additionalInfo: '',
            typeLabel: '',
            typeBuiltin: false,
            code: '',
          },
        }),
      );
      const mine = await firstValueFrom(own.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      await firstValueFrom(
        own.transport.request(catalog, catalog.methods.createOffering, {
          idempotencyKey: crypto.randomUUID(),
          moduleId: created.module!.id,
          teacherId: '',
          fields: OfferingFields.fromPartial({
            epochId: mine.epochs.find((e) => e.number === 2)!.id,
            weekday: 1,
            firstWindow: 5,
            lastWindow: 5,
            maxParticipants: 8,
          }),
        }),
      );
    } finally {
      own.close();
    }
    await lukas.getByTestId('shell.nav.modules').click();

    const { search, planner } = await noraWatches({ page, newPage, newTab, server, mail });
    await showDay(planner, 1);
    // Before the release neither screen shows the draft.
    await expect(search.getByTestId('browse.card')).toHaveCount(0);
    await expect(cell(planner, 1, 5).getByTestId('plan.option')).toHaveCount(0);

    const velo = lukas
      .getByTestId('modules.card')
      .filter({ has: lukas.getByTestId('modules.card.title').getByText('Werkstatt: Velo flicken', { exact: true }) });
    await (await openEpochs(velo)).getByTestId('modules.card.release').click();
    await expect(lukas.getByTestId('modules.toast')).toHaveText(
      '«Werkstatt: Velo flicken» ist freigegeben. Schülerinnen und Schüler können sich einschreiben.',
    );
    await expect(velo.getByTestId('modules.card.state')).toHaveText('Freigegeben');
    await shot('UJ-14.S7', 'Modules', lukas);

    // Live, without a reload: in the search list with Platz anfragen (max. 8) and in the planner at Mon W5.
    const found = search
      .getByTestId('browse.card')
      .filter({ has: search.getByTestId('browse.card.title').getByText('Werkstatt: Velo flicken', { exact: true }) });
    await expect(found).toHaveCount(1);
    await expect(found.getByTestId('browse.card.act')).toHaveText('Platz anfragen');
    await expect(found.getByTestId('browse.card.places')).toHaveText('0 von 8 Plätzen angefragt');
    await expect(found.getByTestId('browse.card.when')).toHaveText('Mo 14:45–15:45');
    await shot('UJ-14.S7', 'Browse', search);
    await expect(
      cell(planner, 1, 5).getByTestId('plan.option.title').getByText('Werkstatt: Velo flicken', { exact: true }),
    ).toBeVisible();
    await shot('UJ-14.S7', 'Planner', planner);
  });

  test('Nora has the planner and the search list open when Lukas cancels Holzwerkstatt I · G2: it is gone from both, within 2 s @UJ-14.E23', async ({
    page,
    server,
    mail,
    newPage,
    newTab,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    // The precondition (UJ-14.S16): Holzwerkstatt I · G2 released for Epoch 2 on Thu W4–W5; nobody has
    // chosen it.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const own = await rawRpc(lukas.request, server.url);
    let offeringId: string;
    try {
      const all = await firstValueFrom(
        own.transport.request(modules, modules.methods.listMyModules, { archived: false }),
      );
      const offerings = await firstValueFrom(own.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      const created = await firstValueFrom(
        own.transport.request(catalog, catalog.methods.createOffering, {
          idempotencyKey: crypto.randomUUID(),
          moduleId: all.modules.find((m) => m.title === 'Holzwerkstatt I')!.id,
          teacherId: '',
          fields: OfferingFields.fromPartial({
            epochId: offerings.epochs.find((e) => e.number === 2)!.id,
            weekday: 4,
            firstWindow: 4,
            lastWindow: 5,
            groupLabel: 'G2',
            maxParticipants: 12,
          }),
        }),
      );
      offeringId = created.offering!.id;
      await firstValueFrom(
        own.transport.request(catalog, catalog.methods.releaseOffering, {
          idempotencyKey: crypto.randomUUID(),
          offeringId,
          overrideReason: '',
        }),
      );
    } finally {
      own.close();
    }

    const { search, planner } = await noraWatches({ page, newPage, newTab, server, mail });
    await showDay(planner, 4);
    const inList = search
      .getByTestId('browse.card')
      .filter({ has: search.getByTestId('browse.card.title').getByText('Holzwerkstatt I · G2', { exact: true }) });
    const inPlanner = cell(planner, 4, 4)
      .getByTestId('plan.option')
      .filter({ has: planner.getByTestId('plan.option.title').getByText('Holzwerkstatt I · G2', { exact: true }) });
    await expect(inList).toHaveCount(1);
    await expect(inPlanner).toHaveCount(1);
    await shot('UJ-14.E23', 'Browse', search);

    // Lukas cancels it.
    const cancel = await rawRpc(lukas.request, server.url);
    try {
      await firstValueFrom(
        cancel.transport.request(catalog, catalog.methods.cancelOffering, {
          idempotencyKey: crypto.randomUUID(),
          offeringId,
          overrideReason: '',
          message: '',
          preview: false,
          onlyIfEmpty: false,
        }),
      );
    } finally {
      cancel.close();
    }

    // Within 2 s, without a reload, it is gone from both screens and cannot be enrolled in.
    await expect(inList).toHaveCount(0);
    await expect(inPlanner).toHaveCount(0);
    await shot('UJ-14.E23', 'Planner', planner);
    const student = await rawRpc(page.request, server.url);
    try {
      const enrol = firstValueFrom(
        student.transport.request(plans, plans.methods.enrol, {
          idempotencyKey: crypto.randomUUID(),
          studentId: '',
          offeringId,
          replaceEnrolmentId: '',
          studentNote: '',
          alternativeOfferingId: '',
          trial: false,
        }),
      );
      await expect(enrol).rejects.toMatchObject({ code: GrpcStatus.NOT_FOUND });
    } finally {
      student.close();
    }
  });
});

import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind, ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields, OfferingStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { expect, test } from '../../fixtures';
import { openEpochs } from '../../fixtures/epoch-groups';
import { chooseEpoch } from '../../fixtures/module-list';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-14: a teacher offers a module for an epoch, changes the draft and releases it (slice 2A.4,
// feature epochs, boards Modules and OfferingEdit). Lukas uses the session the setup project signed
// in for real (useSession). The day is the one of the journey's preconditions, 2026-10-06: the
// Epoch 2 enrolment window is open, so the cards offer for Epoch 2. The project alone-epochs runs
// these tests with SCHULKERN_FEATURES=epochs.

const epoch2 = seed.epochs.find((e) => e.number === 2)!;
const swissDay = (iso: string) => iso.split('-').reverse().join('.');
/** The weekly grid of the seed: a day's windows by position. */
const windowsOf = (weekday: number) => seed.lists.timeWindows.filter((w) => w.weekday === weekday && !w.label);
const slot = (day: string, weekday: number, position: number) => {
  const w = windowsOf(weekday)[position - 1]!;
  return `${day} ${w.start}–${w.end}`;
};

/** Sets the server's clock to the journey's day (summer time until 25.10.2026). */
async function onTheJourneysDay(server: Server): Promise<void> {
  await server.clock.set('2026-10-06T09:00:00+02:00');
  await server.quiesce();
}

async function openModules(page: Page): Promise<void> {
  await useSession(page, 'lukas');
  await page.getByTestId('shell.nav.modules').click();
  await expect(page).toHaveURL('/modules');
}

/** The card of a module on Meine Module, by its exact title. */
const card = (page: Page, title: string) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(title, { exact: true }) });

const catalog = CatalogServiceDefinition;
const moduleService = ModuleServiceDefinition;

/** The status code of a raw call: OK, or the server's refusal. */
const statusOf = (call: Promise<unknown>) =>
  call.then(
    () => GrpcStatus.OK,
    (error: { code?: GrpcStatus }) => error.code,
  );

/** Runs fn with a raw client of the page's person and closes it. */
async function withRpc<T>(page: Page, server: Server, fn: (rpc: RawRpc) => Promise<T>): Promise<T> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await fn(rpc);
  } finally {
    rpc.close();
  }
}

/** What a raw client of Lukas needs to write the preconditions: the Werkraum, his modules and the epochs. */
async function lukasWorld(rpc: RawRpc) {
  const settings = (
    await firstValueFrom(
      rpc.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
    )
  ).settings!;
  const modules = (
    await firstValueFrom(rpc.transport.request(moduleService, moduleService.methods.listMyModules, { archived: false }))
  ).modules;
  const mine = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
  return {
    werkraum: settings.rooms.find((r) => r.name === 'Werkraum')!.id,
    technik: settings.subjects.find((x) => x.name === 'Technik')!.id,
    module: (title: string) => modules.find((m) => m.title === title)!,
    epoch: (n: number) => mine.epochs.find((e) => e.number === n)!.id,
  };
}

/** Offers a module through the raw client and releases it. */
async function offerAndRelease(rpc: RawRpc, moduleId: string, fields: Partial<OfferingFields>): Promise<string> {
  const created = await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.createOffering, {
      idempotencyKey: crypto.randomUUID(),
      moduleId,
      fields: OfferingFields.fromPartial(fields),
      teacherId: '',
    }),
  );
  const released = await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.releaseOffering, {
      idempotencyKey: crypto.randomUUID(),
      offeringId: created.offering!.id,
      overrideReason: '',
    }),
  );
  expect(released.offering!.status).toBe(OfferingStatus.OFFERING_STATUS_RELEASED);
  return created.offering!.id;
}

test.describe('UJ-14 offerings', () => {
  test('a draft changes its time, room and places; nobody is notified; after the release the same form opens @UJ-14.S15', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    // The preconditions: the school admin added the room Atelier (UJ-17.S50), Lukas wrote Werkstatt:
    // Velo flicken (UJ-14.S1).
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    try {
      const settings = SettingsServiceDefinition;
      const opened = await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {}));
      await firstValueFrom(
        admin.transport.request(settings, settings.methods.saveSchoolSettings, {
          idempotencyKey: crypto.randomUUID(),
          expectedVersion: opened.settings!.version,
          section: {
            $case: 'rooms',
            rooms: {
              rooms: [...opened.settings!.rooms, { id: '', name: 'Atelier', siteId: '', inUse: false, uses: 0 }],
            },
          },
        }),
      );
    } finally {
      admin.close();
    }
    await openModules(page);
    const own = await rawRpc(page.request, server.url);
    try {
      const technik = seed.lists.subjects.find((s) => s.name === 'Technik')!;
      const subjects = (
        await firstValueFrom(
          own.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
        )
      ).settings!.subjects;
      await firstValueFrom(
        own.transport.request(ModuleServiceDefinition, ModuleServiceDefinition.methods.createModule, {
          idempotencyKey: crypto.randomUUID(),
          fields: {
            title: 'Werkstatt: Velo flicken',
            subjectId: subjects.find((s) => s.name === technik.name)!.id,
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
    } finally {
      own.close();
    }

    // UJ-14.S6's draft: Mon 14:45 (W5), Werkraum, at most 8.
    await page.reload();
    const velo = card(page, 'Werkstatt: Velo flicken');
    await expect(velo.getByTestId('modules.card.offer')).toHaveText('Für Epoche 2 anbieten');
    await velo.getByTestId('modules.card.offer').click();
    await expect(page).toHaveURL(/\/modules\/[0-9a-f-]{36}\/offer$/);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Für Epoche anbieten');
    await expect(page.getByTestId('offeringEdit.epoch').locator('option:checked')).toHaveText(
      `Epoche 2 · ${swissDay(epoch2.firstDay).slice(0, 6)}–${swissDay(epoch2.lastDay)}`,
    );
    await page.getByTestId('offeringEdit.cell.1.5').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText(slot('Mo', 1, 5));
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Werkraum' });
    await page.getByTestId('offeringEdit.max').fill('8');
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText(
      'Als Entwurf gespeichert. Nur die Lehrperson, das Sekretariat und die Schulleitung sehen ihn.',
    );
    await expect(page).toHaveURL(/\/offer\?offering=[0-9a-f-]{36}$/);
    await server.quiesce();
    const before = await mail.recipients();

    // The draft on Meine Module; Zeit, Raum oder Plätze ändern opens the form with its values.
    await page.getByTestId('offeringEdit.back').click();
    await expect(velo.getByTestId('modules.card.state')).toHaveText('Entwurf');
    await expect(velo.getByTestId('modules.card.time')).toHaveText(slot('Mo', 1, 5));
    await expect(velo.getByTestId('modules.card.place')).toHaveText('Werkraum · höchstens 8');
    await shot('UJ-14.S15', 'Modules');
    await (await openEpochs(velo)).getByTestId('modules.card.change').click();
    await expect(page.getByTestId('offeringEdit.cell.selected')).toHaveAttribute(
      'aria-label',
      `Gewählt: ${slot('Mo', 1, 5)}`,
    );
    await expect(page.getByTestId('offeringEdit.max')).toHaveValue('8');

    // Thu W5, Atelier, at most 6.
    await page.getByTestId('offeringEdit.cell.4.5').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText(slot('Do', 4, 5));
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Atelier' });
    await page.getByTestId('offeringEdit.max').fill('6');
    await shot('UJ-14.S15', 'OfferingEdit');
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText(
      'Als Entwurf gespeichert. Nur die Lehrperson, das Sekretariat und die Schulleitung sehen ihn.',
    );

    // The draft shows the new time, room and places; nobody is notified.
    await page.getByTestId('offeringEdit.back').click();
    await expect(velo.getByTestId('modules.card.state')).toHaveText('Entwurf');
    await expect(velo.getByTestId('modules.card.time')).toHaveText(slot('Do', 4, 5));
    await expect(velo.getByTestId('modules.card.place')).toHaveText('Atelier · höchstens 6');
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);

    // After a release, Angebot bearbeiten opens the same form with these values.
    await (await openEpochs(velo)).getByTestId('modules.card.change').click();
    await page.getByTestId('offeringEdit.release').click();
    const done = page.getByTestId('offeringEdit.released');
    await expect(done).toContainText('Schülerinnen und Schüler können sich einschreiben.');
    await expect(done.getByTestId('offeringEdit.released.time')).toHaveText(slot('Do', 4, 5));
    await expect(done.getByTestId('offeringEdit.released.room')).toHaveText('Atelier');
    await expect(done.getByTestId('offeringEdit.released.seats')).toHaveText('höchstens 6');
    await expect(done.getByTestId('offeringEdit.released.window')).toHaveText(
      `offen bis ${swissDay(epoch2.enrolmentLastDay)}, ${epoch2.enrolmentClosesAt}`,
    );
    await shot('UJ-14.S15', 'OfferingEdit');
    await page.getByTestId('offeringEdit.reopen').click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Angebot ändern');
    await expect(page.getByTestId('offeringEdit.cell.selected')).toHaveAttribute(
      'aria-label',
      `Gewählt: ${slot('Do', 4, 5)}`,
    );
    await expect(page.getByTestId('offeringEdit.room').locator('option:checked')).toHaveText('Atelier');
    await expect(page.getByTestId('offeringEdit.max')).toHaveValue('6');
    await expect(page.getByTestId('offeringEdit.saveChange')).toBeVisible();
    await page.getByTestId('offeringEdit.back').click();
    await expect(velo.getByTestId('modules.card.state')).toHaveText('Freigegeben');
    await expect(velo.getByTestId('modules.card.change')).toHaveText('Angebot bearbeiten');
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
  });

  test('Freigeben without a time window and without Ohne feste Zeit: the hint, nothing saved @UJ-14.E5', async ({
    page,
    server,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openModules(page);
    const holz = card(page, 'Holzwerkstatt III');
    await holz.getByTestId('modules.card.offer').click();
    await expect(page.getByTestId('offeringEdit.noFixedTime')).not.toBeChecked();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText('Noch kein Zeitfenster gewählt');
    await page.getByTestId('offeringEdit.release').click();
    await expect(page.getByTestId('offeringEdit.timeError')).toHaveText(
      'Tippe auf ein Zeitfenster oder wähle «Ohne feste Zeit».',
    );
    await expect(page).toHaveURL(/\/offer$/);
    await expect(page.getByTestId('offeringEdit.released')).toHaveCount(0);
    await shot('UJ-14.E5', 'OfferingEdit');

    // Nothing saved: the card still has no offering.
    await page.getByTestId('offeringEdit.back').click();
    await expect(holz.getByTestId('modules.card.state')).toHaveText('Noch nicht angeboten');
    await expect(holz.getByTestId('modules.card.offer')).toHaveText('Für Epoche 2 anbieten');
  });

  test('an offering over two windows: the selection spans both, the fixed block cannot be picked @UJ-14.S8', async ({
    page,
    server,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openModules(page);
    await card(page, 'Holzwerkstatt III').getByTestId('modules.card.offer').click();
    const epoch3 = seed.epochs.find((e) => e.number === 3)!;
    await page
      .getByTestId('offeringEdit.epoch')
      .selectOption({ label: `Epoche 3 · ${swissDay(epoch3.firstDay).slice(0, 6)}–${swissDay(epoch3.lastDay)}` });
    await page.getByTestId('offeringEdit.len.2').click();
    await expect(page.getByTestId('offeringEdit.len.2')).toHaveAttribute('aria-pressed', 'true');
    const span = (day: string, weekday: number, first: number, last: number) =>
      `${day} ${windowsOf(weekday)[first - 1]!.start}–${windowsOf(weekday)[last - 1]!.end}`;
    const selected = page.getByTestId('offeringEdit.cell.selected');

    // Thu 13:30 (W4): the selection spans W4 and W5.
    await page.getByTestId('offeringEdit.cell.4.4').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText(span('Do', 4, 4, 5));
    expect(span('Do', 4, 4, 5)).toBe('Do 13:30–15:45');
    await expect(selected).toHaveCount(2);

    // Tapping the last window of a day selects the last two.
    await page.getByTestId('offeringEdit.cell.1.1').click();
    await expect(selected).toHaveCount(2);
    await page.getByTestId('offeringEdit.cell.4.5').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText('Do 13:30–15:45');
    await expect(selected).toHaveCount(2);

    // Wed: only the two morning windows; the fixed block Coaching has its label and no button.
    await page.getByTestId('offeringEdit.cell.3.2').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText(span('Mi', 3, 1, 2));
    await expect(selected).toHaveCount(2);
    await expect(page.getByTestId('offeringEdit.grid')).toContainText('Coaching');
    await expect(page.getByTestId('offeringEdit.cell.3.3')).toHaveCount(0);
    await expect(page.getByTestId('offeringEdit.cell.5.3')).toHaveCount(0);
    await shot('UJ-14.S8', 'OfferingEdit');
  });

  test('Mindestens 12 and Höchstens 8: a field error, neither draft nor release saved @UJ-14.E9', async ({
    page,
    server,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openModules(page);
    const holz = card(page, 'Holzwerkstatt III');
    await holz.getByTestId('modules.card.offer').click();
    await page.getByTestId('offeringEdit.cell.1.5').click();
    await page.getByTestId('offeringEdit.min').fill('12');
    await page.getByTestId('offeringEdit.max').fill('8');
    const error = '«Mindestens» darf nicht grösser sein als «Höchstens».';
    await page.getByTestId('offeringEdit.release').click();
    await expect(page.getByTestId('offeringEdit.minMaxError')).toHaveText(error);
    await expect(page.getByTestId('offeringEdit.released')).toHaveCount(0);
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page.getByTestId('offeringEdit.minMaxError')).toHaveText(error);
    await expect(page).toHaveURL(/\/offer$/);
    await shot('UJ-14.E9', 'OfferingEdit');

    // Nothing saved: the card still has no offering.
    await page.getByTestId('offeringEdit.back').click();
    await expect(holz.getByTestId('modules.card.state')).toHaveText('Noch nicht angeboten');
  });
  test('Aus Epoche 1 übernehmen: a draft for Epoch 2 with the same values but the topic; released it is live @UJ-14.S10 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openModules(page);
    // The precondition: Holzwerkstatt I ran in Epoch 1 on Thu W4–W5 in the Werkraum, G1, at most 12,
    // with the topic Vogelhaus and 60 % for the completion.
    const { epoch1Offering, epoch2 } = await withRpc(page, server, async (own) => {
      const world = await lukasWorld(own);
      const id = await offerAndRelease(own, world.module('Holzwerkstatt I').id, {
        epochId: world.epoch(1),
        weekday: 4,
        firstWindow: 4,
        lastWindow: 5,
        roomId: world.werkraum,
        maxParticipants: 12,
        minParticipants: 6,
        groupLabel: 'G1',
        topic: 'Vogelhaus',
        passPercent: 60,
      });
      return { epoch1Offering: id, epoch2: world.epoch(2) };
    });
    await page.reload();
    const holz = card(page, 'Holzwerkstatt I');
    await expect(holz.getByTestId('modules.card.state')).toHaveText('Noch nicht angeboten');
    await expect(holz.getByTestId('modules.card.last')).toHaveText('Zuletzt in Epoche 1: Do 13:30–15:45');
    await expect(holz.getByTestId('modules.card.copy')).toHaveText('Aus Epoche 1 übernehmen');
    await shot('UJ-14.S10', 'Modules');

    // Mit anderer Zeit anbieten: the offering form with these values for Epoch 2, the topic empty.
    await holz.getByTestId('modules.card.copyOther').click();
    await expect(page).toHaveURL(/\/offer\?from=[0-9a-f-]{36}$/);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Für Epoche anbieten');
    await expect(page.getByTestId('offeringEdit.epoch').locator('option:checked')).toContainText('Epoche 2');
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText('Do 13:30–15:45');
    await expect(page.getByTestId('offeringEdit.room').locator('option:checked')).toHaveText('Werkraum');
    await expect(page.getByTestId('offeringEdit.min')).toHaveValue('6');
    await expect(page.getByTestId('offeringEdit.max')).toHaveValue('12');
    await expect(page.getByTestId('offeringEdit.topic')).toHaveValue('');
    await page.getByTestId('offeringEdit.more').click();
    await expect(page.getByTestId('offeringEdit.pass')).toHaveValue('60');
    await expect(page.getByTestId('offeringEdit.group')).toHaveValue('G1');
    await page.getByTestId('offeringEdit.back').click();

    // Aus Epoche 1 übernehmen: a draft for Epoch 2; no student sees it yet.
    await holz.getByTestId('modules.card.copy').click();
    await expect(page.getByTestId('modules.toast')).toHaveText(
      '«Holzwerkstatt I» als Entwurf aus Epoche 1 übernommen. Prüfen und freigeben.',
    );
    await expect(holz.getByTestId('modules.card.state')).toHaveText('Entwurf');
    await expect(holz.getByTestId('modules.card.time')).toHaveText('G1 · Do 13:30–15:45');
    await expect(holz.getByTestId('modules.card.place')).toHaveText('Werkraum · mindestens 6, höchstens 12');
    await expect(holz.getByTestId('modules.card.topic')).toHaveCount(0);
    await shot('UJ-14.S10', 'Modules');

    const copy = await withRpc(page, server, async (rpc) => {
      const mine = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      const drafts = mine.offerings.filter((o) => o.moduleTitle === 'Holzwerkstatt I' && o.fields!.epochId === epoch2);
      expect(drafts).toHaveLength(1);
      const draft = drafts[0]!;
      expect(draft.status).toBe(OfferingStatus.OFFERING_STATUS_DRAFT);
      expect(draft.id).not.toBe(epoch1Offering);
      expect(draft.fields).toMatchObject({
        weekday: 4,
        firstWindow: 4,
        lastWindow: 5,
        maxParticipants: 12,
        minParticipants: 6,
        groupLabel: 'G1',
        topic: '',
        passPercent: 60,
        workloadTenths: 20,
      });
      expect(draft.teacherNames).toEqual([seed.people.lukas.name]);
      return draft.id;
    });

    // A student does not find the draft; after Freigeben it is live for her.
    const student = seed.roster.students.find((x) => x.status === 'ACTIVE' && x.grade >= 9)!;
    const home = await newPage();
    await signIn(home, server, mail, student.email);
    const studentRpc = await rawRpc(home.request, server.url);
    try {
      const get = () =>
        firstValueFrom(studentRpc.transport.request(catalog, catalog.methods.getOffering, { offeringId: copy }));
      expect(await statusOf(get())).toBe(GrpcStatus.NOT_FOUND);
      await (await openEpochs(holz)).getByTestId('modules.card.release').click();
      await expect(page.getByTestId('modules.toast')).toHaveText(
        '«Holzwerkstatt I» ist freigegeben. Schülerinnen und Schüler können sich einschreiben.',
      );
      await expect(holz.getByTestId('modules.card.state')).toHaveText('Freigegeben');
      await shot('UJ-14.S10', 'Modules');
      expect((await get()).offering!.status).toBe(OfferingStatus.OFFERING_STATUS_RELEASED);
    } finally {
      studentRpc.close();
    }
  });

  test('releasing while teaching Holzwerkstatt II at the same time: the warning, a reason, the override @UJ-14.E2', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openModules(page);
    // The preconditions: Holzwerkstatt II released for Epoch 2 on Tue W4–W5 in the Werkraum; Lukas
    // wrote Werkstatt: Velo flicken (UJ-14.S1).
    const own = await rawRpc(page.request, server.url);
    try {
      const world = await lukasWorld(own);
      await offerAndRelease(own, world.module('Holzwerkstatt II').id, {
        epochId: world.epoch(2),
        weekday: 2,
        firstWindow: 4,
        lastWindow: 5,
        roomId: world.werkraum,
        maxParticipants: 12,
      });
      await firstValueFrom(
        own.transport.request(moduleService, moduleService.methods.createModule, {
          idempotencyKey: crypto.randomUUID(),
          fields: {
            title: 'Werkstatt: Velo flicken',
            subjectId: world.technik,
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
    } finally {
      own.close();
    }
    await page.reload();
    await card(page, 'Werkstatt: Velo flicken').getByTestId('modules.card.offer').click();
    await page.getByTestId('offeringEdit.cell.2.4').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText('Di 13:30–14:30');
    await page.getByTestId('offeringEdit.release').click();

    // The warning; the button reads Trotzdem freigeben.
    const warn = page.getByTestId('offeringEdit.warn');
    await expect(warn.getByTestId('offeringEdit.warn.text')).toHaveText(
      'Du unterrichtest am Di 13:30–14:30 bereits «Holzwerkstatt II».',
    );
    await expect(page.getByTestId('offeringEdit.release')).toHaveText('Trotzdem freigeben');
    await expect(page.getByTestId('offeringEdit.released')).toHaveCount(0);
    await shot('UJ-14.E2', 'OfferingEdit');

    // Without a reason it is not released.
    await page.getByTestId('offeringEdit.release').click();
    await expect(warn.getByRole('alert')).toHaveText('Ohne Begründung wird nicht freigegeben.');
    await expect(page.getByTestId('offeringEdit.released')).toHaveCount(0);

    // Als Entwurf speichern works without a reason.
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText(
      'Als Entwurf gespeichert. Nur die Lehrperson, das Sekretariat und die Schulleitung sehen ihn.',
    );

    // With the reason it is released with the Ausnahme chip.
    await page.getByTestId('offeringEdit.reason').fill('Halbklassen im Wechsel');
    await page.getByTestId('offeringEdit.release').click();
    const done = page.getByTestId('offeringEdit.released');
    await expect(done).toContainText('Schülerinnen und Schüler können sich einschreiben.');
    await expect(done.getByTestId('offeringEdit.released.override')).toHaveText('Ausnahme');
    await expect(done.getByTestId('offeringEdit.released.time')).toHaveText('Di 13:30–14:30');
    await shot('UJ-14.E2', 'OfferingEdit');

    // One audit row with the reason, marked as an override.
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    try {
      const trail = await firstValueFrom(
        admin.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
          from: undefined,
          to: undefined,
          actorUserId: '',
          actions: ['OFFERING_RELEASED'],
          overridesOnly: true,
          pageToken: '',
          limit: 0,
        }),
      );
      expect(trail.entries).toHaveLength(1);
      expect(trail.entries[0]).toMatchObject({
        actorName: seed.people.lukas.name,
        after: 'Werkstatt: Velo flicken',
        reason: 'Halbklassen im Wechsel',
        override: true,
      });
    } finally {
      admin.close();
    }
  });

  test('Simon Hunziker has no edit action on Holzwerkstatt II, and his raw calls are refused @UJ-14.E3', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openModules(page);
    // The precondition: Lukas's Holzwerkstatt II, released for Epoch 2 on Tue W4–W5.
    const { offeringId, moduleId } = await withRpc(page, server, async (own) => {
      const world = await lukasWorld(own);
      const id = world.module('Holzwerkstatt II').id;
      return {
        moduleId: id,
        offeringId: await offerAndRelease(own, id, {
          epochId: world.epoch(2),
          weekday: 2,
          firstWindow: 4,
          lastWindow: 5,
          roomId: world.werkraum,
          maxParticipants: 12,
        }),
      };
    });

    // Simon opens Alle Module der Schule: no edit action on Holzwerkstatt II.
    const simon = seed.roster.staff.find((x) => x.name === 'Simon Hunziker')!;
    const other = await newPage();
    await signIn(other, server, mail, simon.email);
    await other.getByTestId('shell.nav.modules').click();
    await other.getByTestId('modules.view.all').click();
    await chooseEpoch(other, 2);
    const row = other
      .getByTestId('modules.row')
      .filter({ has: other.getByTestId('modules.row.title').getByText('Holzwerkstatt II', { exact: true }) });
    await expect(row.getByTestId('modules.row.code')).toHaveText('WER-002');
    await expect(row.getByTestId('modules.row.edit')).toHaveCount(0);
    await expect(row.getByTestId('modules.row.other')).toHaveText('Modul einer anderen Lehrperson');
    await shot('UJ-14.E3', 'Modules', other);

    // His raw calls: PERMISSION_DENIED for all three; the module and the offering stay as they were.
    const rpc = await rawRpc(other.request, server.url);
    try {
      const module = (
        await firstValueFrom(rpc.transport.request(moduleService, moduleService.methods.getModule, { moduleId }))
      ).module!;
      const offering = (
        await firstValueFrom(rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId }))
      ).offering!;
      expect(module.editable).toBe(false);
      expect(offering.editable).toBe(false);
      const calls: (() => Promise<unknown>)[] = [
        () =>
          firstValueFrom(
            rpc.transport.request(moduleService, moduleService.methods.updateModule, {
              idempotencyKey: crypto.randomUUID(),
              overrideReason: '',
              moduleId,
              fields: {
                title: 'Holzwerkstatt II (Simon)',
                subjectId: module.subjectId,
                kind: module.kind,
                workloadTenths: module.workloadTenths,
                description: module.description,
                completionCriteria: '',
                learningGoals: [],
                additionalInfo: '',
                typeLabel: '',
                typeBuiltin: false,
                code: '',
              },
            }),
          ),
        () =>
          firstValueFrom(
            rpc.transport.request(catalog, catalog.methods.updateOffering, {
              idempotencyKey: crypto.randomUUID(),
              offeringId,
              fields: OfferingFields.fromPartial({ ...offering.fields, weekday: 4 }),
              message: '',
              overrideReason: '',
              preview: false,
              teacherId: '',
            }),
          ),
        () =>
          firstValueFrom(
            rpc.transport.request(catalog, catalog.methods.releaseOffering, {
              idempotencyKey: crypto.randomUUID(),
              offeringId,
              overrideReason: '',
            }),
          ),
      ];
      for (const call of calls) expect(await statusOf(call())).toBe(GrpcStatus.PERMISSION_DENIED);
      const after = (await firstValueFrom(rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId })))
        .offering!;
      expect(after.fields!.weekday).toBe(2);
      expect(
        (await firstValueFrom(rpc.transport.request(moduleService, moduleService.methods.getModule, { moduleId })))
          .module!.title,
      ).toBe('Holzwerkstatt II');
    } finally {
      rpc.close();
    }
  });

  test('a draft for Epoch 2 on Mon 14:45: own offerings grey on the grid; the office sees it, students do not @UJ-14.S6 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openModules(page);
    // The preconditions: Holzwerkstatt II released for Epoch 2 on Tue W4–W5; Lukas wrote Werkstatt:
    // Velo flicken (UJ-14.S1).
    await withRpc(page, server, async (own) => {
      const world = await lukasWorld(own);
      await offerAndRelease(own, world.module('Holzwerkstatt II').id, {
        epochId: world.epoch(2),
        weekday: 2,
        firstWindow: 4,
        lastWindow: 5,
        roomId: world.werkraum,
        maxParticipants: 12,
      });
      await firstValueFrom(
        own.transport.request(moduleService, moduleService.methods.createModule, {
          idempotencyKey: crypto.randomUUID(),
          fields: {
            title: 'Werkstatt: Velo flicken',
            subjectId: world.technik,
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
    });
    await page.reload();
    const velo = card(page, 'Werkstatt: Velo flicken');
    await expect(velo.getByTestId('modules.card.offer')).toHaveText('Für Epoche 2 anbieten');
    await shot('UJ-14.S6', 'Modules');
    await velo.getByTestId('modules.card.offer').click();

    // His own offering of Epoch 2 is grey on the grid (Tue W4–W5, WER-002).
    await expect(page.getByTestId('offeringEdit.cell.2.4')).toHaveText('WER-002');
    await expect(page.getByTestId('offeringEdit.cell.2.5')).toHaveText('WER-002');
    await expect(page.getByTestId('offeringEdit.cell.2.4')).toHaveClass(/sk-slot--study/);
    // Mon 14:45, one window: "Mo 14:45–15:45"; Werkraum, at most 8; saved as a draft.
    await page.getByTestId('offeringEdit.cell.1.5').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText('Mo 14:45–15:45');
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Werkraum' });
    await page.getByTestId('offeringEdit.max').fill('8');
    await shot('UJ-14.S6', 'OfferingEdit');
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText(
      'Als Entwurf gespeichert. Nur die Lehrperson, das Sekretariat und die Schulleitung sehen ihn.',
    );
    const draftId = new URL(page.url()).searchParams.get('offering')!;
    await page.getByTestId('offeringEdit.back').click();
    await expect(velo.getByTestId('modules.card.state')).toHaveText('Entwurf');
    await expect(velo.getByTestId('modules.card.time')).toHaveText('Mo 14:45–15:45');

    // The school admin finds it in the catalog as Entwurf.
    const office = await newPage();
    await useSession(office, 'karin');
    await office.getByTestId('shell.nav.modules').click();
    await expect(office).toHaveURL(/\/modules\/catalog$/);
    const row = office
      .getByTestId('catalog.row')
      .filter({ has: office.getByTestId('catalog.row.title').getByText('Werkstatt: Velo flicken', { exact: true }) });
    await expect(row.getByTestId('catalog.row.state')).toHaveText('Entwurf');
    await expect(row.getByTestId('catalog.row.time')).toHaveText('Mo 14:45–15:45');
    await expect(row.getByTestId('catalog.row.teacher')).toHaveText(seed.people.lukas.name);
    await expect(row.getByTestId('catalog.row.places')).toHaveText('max. 8');
    await shot('UJ-14.S6', 'Catalog', office);

    // A student does not find it.
    const student = seed.roster.students.find((x) => x.status === 'ACTIVE' && x.grade >= 9)!;
    const home = await newPage();
    await signIn(home, server, mail, student.email);
    await withRpc(home, server, async (rpc) => {
      const get = firstValueFrom(rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId: draftId }));
      expect(await statusOf(get)).toBe(GrpcStatus.NOT_FOUND);
    });
  });

  test('the school admin creates Töpfern for Ruth Ammann and releases it; Ruth is told; the description corrected @UJ-14.S17', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.modules').click();
    await page.getByTestId('catalog.create').click();
    await expect(page).toHaveURL(/\/modules\/offer\?epoch=/);
    // The office state: the module and the teacher it is for (its author first).
    await page.getByTestId('offeringEdit.module').selectOption({ label: 'Töpfern · GST-001' });
    await expect(page.getByTestId('offeringEdit.teacher').locator('option:checked')).toHaveText('Ruth Ammann');
    await expect(page.getByTestId('offeringEdit.epoch').locator('option:checked')).toContainText('Epoche 2');
    await page.getByTestId('offeringEdit.cell.2.4').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText('Di 13:30–14:30');
    await page.getByTestId('offeringEdit.min').fill('6');
    await shot('UJ-14.S17', 'OfferingEdit');
    await page.getByTestId('offeringEdit.release').click();
    const done = page.getByTestId('offeringEdit.released');
    await expect(done).toContainText('Schülerinnen und Schüler können sich einschreiben.');
    await expect(done.getByTestId('offeringEdit.released.seats')).toHaveText('mindestens 6');
    const offeringId = new URL(page.url()).searchParams.get('offering')!;

    // Back in the catalog: released, Ruth Ammann its teacher.
    await done.getByTestId('offeringEdit.toModules').click();
    await expect(page).toHaveURL(/\/modules\/catalog/);
    const row = page
      .getByTestId('catalog.row')
      .filter({ has: page.getByTestId('catalog.row.title').getByText('Töpfern', { exact: true }) });
    await expect(row.getByTestId('catalog.row.state')).toHaveText('Freigegeben');
    await expect(row.getByTestId('catalog.row.teacher')).toHaveText('Ruth Ammann');
    await expect(row.getByTestId('catalog.row.places')).toHaveText('min. 6');
    await shot('UJ-14.S17', 'Catalog');

    // The typing error in the description of Töpfern, corrected in the module form.
    await page.getByTestId('catalog.modules').click();
    const module = page
      .getByTestId('modules.row')
      .filter({ has: page.getByTestId('modules.row.title').getByText('Töpfern', { exact: true }) });
    await module.getByTestId('modules.row.edit').click();
    const corrected = 'Gefässe aus Ton formen, glasieren und im Ofen brennen.';
    await page.getByTestId('moduleEdit.description').fill(corrected);
    await shot('UJ-14.S17', 'ModuleEdit');
    await page.getByTestId('moduleEdit.save').click();
    await expect(page.getByTestId('moduleEdit.status')).toContainText('Gespeichert');

    // Ruth: one notice from Karin, the offering in her modules, the corrected description; the module
    // stays hers.
    const ruth = seed.roster.staff.find((x) => x.name === 'Ruth Ammann')!;
    // Her notice email goes out before she asks for a sign-in link.
    await server.quiesce();
    const other = await newPage();
    await signIn(other, server, mail, ruth.email);
    await other.goto('/notifications');
    const entry = other.getByTestId('notifications.entry');
    await expect(entry.getByTestId('notifications.entry.what')).toHaveText(['1 Angebot für dich erstellt.']);
    await expect(entry.getByTestId('notifications.entry.by')).toHaveText([`${seed.people.karin.name} (Schulleitung)`]);
    await other.getByTestId('shell.nav.modules').click();
    const toepfern = other
      .getByTestId('modules.card')
      .filter({ has: other.getByTestId('modules.card.title').getByText('Töpfern', { exact: true }) });
    await expect(toepfern.getByTestId('modules.card.state')).toHaveText('Freigegeben');
    await expect(toepfern.getByTestId('modules.card.time')).toHaveText('Di 13:30–14:30');
    await toepfern.getByTestId('modules.card.edit').click();
    await expect(other.getByTestId('moduleEdit.description')).toHaveValue(corrected);

    // It is live for students.
    const student = seed.roster.students.find((x) => x.status === 'ACTIVE' && x.grade >= 9)!;
    const home = await newPage();
    await signIn(home, server, mail, student.email);
    await withRpc(home, server, async (rpc) => {
      const got = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId }));
      expect(got.offering!.status).toBe(OfferingStatus.OFFERING_STATUS_RELEASED);
      expect(got.offering!.teacherNames).toEqual(['Ruth Ammann']);
    });
  });

  test('cancelling the released Holzwerkstatt I · G2 without enrolments: Abgesagt, Simon told, no family, one audit row @UJ-14.S16', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openModules(page);
    // The precondition: Holzwerkstatt I · G2 released for Epoch 2 on Thu W4–W5 with Simon Hunziker as
    // the second teacher; nobody has chosen it.
    const simon = seed.roster.staff.find((x) => x.name === 'Simon Hunziker')!;
    const offeringId = await withRpc(page, server, async (own) => {
      const world = await lukasWorld(own);
      const mine = await firstValueFrom(own.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      return offerAndRelease(own, world.module('Holzwerkstatt I').id, {
        epochId: world.epoch(2),
        weekday: 4,
        firstWindow: 4,
        lastWindow: 5,
        roomId: world.werkraum,
        maxParticipants: 12,
        groupLabel: 'G2',
        secondTeacherId: mine.teachers.find((t) => t.name === simon.name)!.userId,
      });
    });
    await server.quiesce();
    const before = await mail.recipients();

    // Lukas cancels it from Meine Module.
    await page.reload();
    const holz = card(page, 'Holzwerkstatt I');
    await expect(holz.getByTestId('modules.card.state')).toHaveText('Freigegeben');
    await (await openEpochs(holz)).getByTestId('modules.card.change').click();
    await page.getByTestId('offeringEdit.cancelOffering.open').click();
    await page.getByTestId('offeringEdit.cancelOffering.confirm').click();
    await expect(page).toHaveURL('/modules');
    const block = holz.getByTestId('modules.card.offering');
    await expect(block.getByTestId('modules.card.state')).toHaveText('Abgesagt');
    await expect(block.getByTestId('modules.card.time')).toHaveText('G2 · Do 13:30–15:45');
    await expect(block.getByTestId('modules.card.change')).toHaveCount(0);
    await shot('UJ-14.S16', 'Modules');

    // The office's catalog keeps it as Abgesagt.
    const office = await newPage();
    await useSession(office, 'karin');
    await office.getByTestId('shell.nav.modules').click();
    const row = office
      .getByTestId('catalog.row')
      .filter({ has: office.getByTestId('catalog.row.title').getByText('Holzwerkstatt I · G2', { exact: true }) });
    await expect(row.getByTestId('catalog.row.state')).toHaveText('Abgesagt');
    await shot('UJ-14.S16', 'Catalog', office);

    // Nobody is enrolled, so no family is told: the one email is Simon's notice.
    await server.quiesce();
    const added = [...(await mail.recipients())];
    for (const to of before) added.splice(added.indexOf(to), 1);
    expect(added).toEqual([mail.address(simon.email)]);

    // One audit row: Lukas cancelled Holzwerkstatt I.
    await withRpc(office, server, async (admin) => {
      const trail = await firstValueFrom(
        admin.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
          from: undefined,
          to: undefined,
          actorUserId: '',
          actions: ['OFFERING_CANCELLED'],
          overridesOnly: false,
          pageToken: '',
          limit: 0,
        }),
      );
      expect(trail.entries).toHaveLength(1);
      expect(trail.entries[0]).toMatchObject({
        actorName: seed.people.lukas.name,
        after: 'Holzwerkstatt I',
        override: false,
      });
    });

    // Simon's notice; a student finds the offering cancelled.
    const other = await newPage();
    await signIn(other, server, mail, simon.email);
    await other.goto('/notifications');
    await expect(
      other.getByTestId('notifications.entry.what').getByText('Das Angebot «Holzwerkstatt I» ist abgesagt.'),
    ).toHaveCount(1);
    const student = seed.roster.students.find((x) => x.status === 'ACTIVE' && x.grade >= 9)!;
    const home = await newPage();
    await signIn(home, server, mail, student.email);
    await withRpc(home, server, async (rpc) => {
      const got = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId }));
      expect(got.offering!.status).toBe(OfferingStatus.OFFERING_STATUS_CANCELLED);
    });
  });
});

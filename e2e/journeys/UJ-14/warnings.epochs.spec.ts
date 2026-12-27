import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { openNotices } from '../../fixtures/decide';
import { signIn, useSession } from '../../fixtures/login';
import {
  JOURNEY_DAY,
  enrolAll,
  noraAccepts,
  noraWithHerPlan,
  planOf,
  plannerWorld,
  type PlannerWorld,
} from '../../fixtures/planner';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import {
  createModule,
  epochOf,
  moduleId,
  moveWindow,
  myPlan,
  offer,
  setRules,
  studentId,
} from '../../fixtures/warnings';

// UJ-14: enrolments that wait for a decision (slice 2B.4, feature epochs, boards ModuleEdit, OfferingEdit,
// Browse): a rule, a personal offering, a window that has not opened. Lukas Meier (UP-04) teaches, Nora
// (UP-03) enrols; the offerings are written through the domain services by the school admin
// (fixtures/planner.ts, fixtures/warnings.ts). The day is the journey's, 2026-10-06.

const catalog = CatalogServiceDefinition;
const plans = PlanServiceDefinition;
const PENDING = 1;

type Fixtures = {
  page: Page;
  server: Parameters<typeof noraAccepts>[2];
  mail: Parameters<typeof noraAccepts>[3];
  newPage: () => Promise<Page>;
};

/** The planner's world on the journey's day, as the school admin wrote it; Nora has accepted her invitation. */
async function start(
  { page, server, mail, newPage }: Fixtures,
  withPlan = false,
): Promise<{ world: PlannerWorld; office: Page; admin: RawRpc }> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  const world = await plannerWorld(admin);
  if (withPlan) await noraWithHerPlan(office, page, server, mail, world);
  else await noraAccepts(office, page, server, mail);
  return { world, office, admin };
}

/** The card of an offering of the search list by its exact title. */
const card = (page: Page, title: string) =>
  page
    .getByTestId('browse.card')
    .filter({ has: page.getByTestId('browse.card.title').getByText(title, { exact: true }) });

/** The status of a call that is refused. */
async function codeOf(call: () => Promise<unknown>): Promise<GrpcStatus | undefined> {
  return call().then(
    () => GrpcStatus.OK,
    (error: { code?: GrpcStatus }) => error.code,
  );
}

test.describe('UJ-14 warnings wait for a decision', () => {
  test('Nur nach Absprache: the warning is shown before the tap, the enrolment is saved as pending with the note; without the rule the form reads Keine Regeln @UJ-14.S5', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { world, admin } = await start({ page, server, mail, newPage });
    admin.close();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.getByTestId('shell.nav.modules').click();
    await lukas
      .getByTestId('modules.card')
      .filter({ has: lukas.getByTestId('modules.card.title').getByText('Holzwerkstatt II', { exact: true }) })
      .getByTestId('modules.card.edit')
      .click();
    await expect(lukas.getByTestId('moduleEdit.rules.empty')).toHaveText(
      'Keine Regeln: Alle können sich einschreiben.',
    );
    await lukas.getByTestId('moduleEdit.rules.add').click();
    await lukas.getByTestId('moduleEdit.rules.kind.agreement').click();
    await lukas.getByTestId('moduleEdit.rules.confirm').click();
    await expect(lukas.getByTestId('moduleEdit.rule.text')).toHaveText(['Nur nach Absprache mit der Lehrperson']);
    await lukas.getByTestId('moduleEdit.save').click();
    await expect(lukas.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
    await shot('UJ-14.S5', 'ModuleEdit', lukas);

    // Nora sees the warning before the tap; the enrolment waits and keeps her note.
    await page.goto('/plan/search?q=holzwerkstatt&free=0');
    const holz = card(page, 'Holzwerkstatt II');
    await expect(holz.getByTestId('browse.card.warn')).toHaveText(
      'Nur nach Absprache: Die Lehrperson oder dein Coach entscheidet.',
    );
    await expect(holz.getByTestId('browse.card.act')).toHaveText('Trotzdem einschreiben');
    await holz.getByTestId('browse.card.act').click();
    await expect(page.getByTestId('plan.sheet.warning')).toHaveText([
      'Nur nach Absprache: Die Lehrperson oder dein Coach entscheidet.',
    ]);
    await page.getByTestId('plan.sheet.note').fill('Ich habe mit Herrn Meier gesprochen.');
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(holz.getByTestId('browse.card.state')).toHaveText('Wartet auf Entscheid');
    expect((await planOf(page, server)).byOffering.get(world.offerings['holz']!)!.status).toBe(PENDING);
    const own = await rawRpc(page.request, server.url);
    try {
      const enrolment = (await myPlan(own)).enrolments.find((e) => e.offeringId === world.offerings['holz'])!;
      expect(enrolment.warnings).toEqual(['RULE_AGREEMENT']);
      expect(enrolment.studentNote).toBe('Ich habe mit Herrn Meier gesprochen.');
    } finally {
      own.close();
    }

    // Lukas removes the rule with its remove button: the form reads Keine Regeln again.
    await lukas.reload();
    await lukas.getByTestId('moduleEdit.rule.remove').click();
    await expect(lukas.getByTestId('moduleEdit.rules.empty')).toHaveText(
      'Keine Regeln: Alle können sich einschreiben.',
    );
    await lukas.getByTestId('moduleEdit.save').click();
    await expect(lukas.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
  });

  test('an offering without a fixed time: found by the day filter, enrolling never clashes, listed under Ohne feste Zeit and counts 1 WS @UJ-14.S9', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { admin } = await start({ page, server, mail, newPage }, true);
    admin.close();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.getByTestId('shell.nav.modules').click();
    await lukas.getByTestId('modules.create').click();
    await lukas.getByTestId('moduleEdit.title').fill('Deutsch: Lesetagebuch');
    await lukas.getByTestId('moduleEdit.subject').selectOption({ label: 'Deutsch' });
    await lukas.getByTestId('moduleEdit.kind').selectOption({ label: 'Selbstauftrag' });
    await lukas.getByTestId('moduleEdit.ws.10').click();
    await lukas.getByTestId('moduleEdit.description').fill('Du führst ein Lesetagebuch und stellst ein Buch vor.');
    await lukas.getByTestId('moduleEdit.save').click();
    await expect(lukas.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
    await shot('UJ-14.S9', 'ModuleEdit', lukas);
    await lukas.getByTestId('moduleEdit.offer').click();
    await lukas.getByTestId('offeringEdit.noFixedTime').check();
    await expect(lukas.getByTestId('offeringEdit.slot')).toContainText('Ohne feste Zeit');
    await expect(lukas.getByTestId('offeringEdit.slot')).toContainText('belegt kein Zeitfenster im Plan');
    await shot('UJ-14.S9', 'OfferingEdit', lukas);
    await lukas.getByTestId('offeringEdit.release').click();
    await expect(lukas.getByTestId('offeringEdit.released')).toBeVisible();

    // The search list finds it by the day filter; enrolling is confirmed at once and never clashes.
    await page.goto('/plan/search?day=none');
    const lese = card(page, 'Deutsch: Lesetagebuch');
    await expect(lese.getByTestId('browse.card.clash')).toHaveCount(0);
    await expect(lese.getByTestId('browse.card.act')).toHaveText('Einschreiben');
    await expect(page.getByTestId('browse.ws')).toHaveText('19');
    await shot('UJ-14.S9', 'Browse');
    await lese.getByTestId('browse.card.act').click();
    await expect(lese.getByTestId('browse.card.state')).toHaveText('Eingeschrieben');
    await expect(page.getByTestId('browse.ws')).toHaveText('20');

    // In the plan it is listed under Ohne feste Zeit.
    await page.getByTestId('browse.nav.week').click();
    const item = page.getByTestId('nofixed.item');
    await expect(item.getByTestId('nofixed.title')).toHaveText(['Deutsch: Lesetagebuch']);
    await expect(item.getByTestId('nofixed.ws')).toHaveText(['1 WS']);
    await expect(page.getByTestId('plan.ws')).toHaveText('20');
  });

  test('the grade rule Ab OS 8: the OS 7 student sees Regel nicht erfüllt and the warning before the tap, Nora sees Regel erfüllt; neither blocks @UJ-14.E24', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { world, admin } = await start({ page, server, mail, newPage });
    try {
      const velo = await createModule(admin, 'Werkstatt: Velo flicken', 'Technik', ModuleKind.MODULE_KIND_GUIDED, 10);
      await setRules(admin, velo, [{ grade: [10, 12] }]);
      await offer(admin, velo, 'Lukas Meier', { epochId: world.epoch, weekday: 4, firstWindow: 3, lastWindow: 3 });
    } finally {
      admin.close();
    }
    const elin = seed.roster.students.find((s) => s.name === 'Elin Bucher')!;
    const seven = await newPage();
    await signIn(seven, server, mail, elin.email);

    await seven.goto('/plan/search?q=velo');
    const low = card(seven, 'Werkstatt: Velo flicken');
    await expect(low.getByTestId('browse.card.rule.state')).toHaveText('Regel nicht erfüllt');
    await expect(low.getByTestId('browse.card.rule.text')).toContainText('Ab OS 8');
    await expect(low.getByTestId('browse.card.act')).toHaveText('Trotzdem einschreiben');
    await expect(low.getByTestId('browse.card.act')).toBeEnabled();
    await shot('UJ-14.E24', 'Browse', seven);

    await page.goto('/plan/search?q=velo');
    const high = card(page, 'Werkstatt: Velo flicken');
    await expect(high.getByTestId('browse.card.rule.state')).toHaveText('Regel erfüllt');
    await expect(high.getByTestId('browse.card.warn')).toHaveCount(0);
    await expect(high.getByTestId('browse.card.act')).toHaveText('Einschreiben');
    await shot('UJ-14.E24', 'Browse');
  });

  test('an enrolment in an earlier epoch counts for the rule Holzwerkstatt I besucht; a completion is not required @UJ-14.E25', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { world, admin } = await start({ page, server, mail, newPage });
    let epoch1: string;
    try {
      // Epoch 1's enrolment window is open on the journey's day, so Nora's enrolment in it is confirmed.
      epoch1 = await moveWindow(admin, 1, '2026-09-28', '2026-10-09');
      const one = await moduleId(admin, 'Holzwerkstatt I');
      const two = await moduleId(admin, 'Holzwerkstatt II');
      await setRules(admin, two, [{ requires: one }]);
      const first = await offer(admin, one, 'Lukas Meier', {
        epochId: epoch1,
        weekday: 4,
        firstWindow: 4,
        lastWindow: 5,
      });
      await enrolAll(page, server, [first]);
    } finally {
      admin.close();
    }
    const own = await rawRpc(page.request, server.url);
    try {
      const earlier = await myPlan(own, epoch1);
      expect(earlier.enrolments.map((e) => e.status)).toEqual([3]);
    } finally {
      own.close();
    }

    await page.goto(`/plan/search?epoch=${world.epoch}&q=holzwerkstatt`);
    const two = card(page, 'Holzwerkstatt II');
    await expect(two.getByTestId('browse.card.rule.state')).toHaveText('Regel erfüllt');
    await expect(two.getByTestId('browse.card.rule.text')).toContainText('Holzwerkstatt I besucht');
    await expect(two.getByTestId('browse.card.warn')).toHaveCount(0);
    await shot('UJ-14.E25', 'Browse');
  });

  test('a personal offering exists only for its student: NOT_FOUND for another student, no card, no entry, marked persönlich for the office @UJ-14.E11', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { world, office, admin } = await start({ page, server, mail, newPage });
    let personal: string;
    try {
      const finn = await studentId(admin, 'Finn Gerber');
      const module = await createModule(
        admin,
        'Englisch: Sprechtraining',
        'Englisch',
        ModuleKind.MODULE_KIND_GUIDED,
        10,
      );
      personal = await offer(admin, module, 'Lukas Meier', {
        epochId: world.epoch,
        noFixedTime: true,
        personalForStudentId: finn,
      });
    } finally {
      admin.close();
    }
    // Nora: no card, no entry in the week grid, no page.
    await page.goto('/plan/search?q=sprech');
    await expect(page.getByTestId('browse.empty')).toContainText('Kein Modul passt zu deiner Suche.');
    await expect(page.getByTestId('browse.card')).toHaveCount(0);
    await shot('UJ-14.E11', 'Browse');
    // The module pages are the staff's: every address of them that she types ends on her start page.
    for (const path of ['/modules', '/modules/offerings', `/modules/offerings/${personal}`, '/modules/new']) {
      await page.goto(path);
      await expect(page).toHaveURL('/');
    }
    // Without an ID the office gets the list of the offerings.
    await office.goto('/modules/offerings');
    await expect(office).toHaveURL('/modules/catalog');
    const own = await rawRpc(page.request, server.url);
    try {
      const grid = await firstValueFrom(
        own.transport.request(plans, plans.methods.getWeekGrid, { studentId: '', epochId: '' }),
      );
      expect(grid.offerings.map((o) => o.id)).not.toContain(personal);
      // Nora is outside Finn's circle and no teacher: the offering and its week programme are NOT_FOUND.
      expect(
        await codeOf(() =>
          firstValueFrom(own.transport.request(catalog, catalog.methods.getOffering, { offeringId: personal })),
        ),
      ).toBe(GrpcStatus.NOT_FOUND);
      expect(
        await codeOf(() =>
          firstValueFrom(own.transport.request(catalog, catalog.methods.getWeekProgramme, { offeringId: personal })),
        ),
      ).toBe(GrpcStatus.NOT_FOUND);
      expect(
        await codeOf(() =>
          firstValueFrom(
            own.transport.request(plans, plans.methods.enrol, {
              idempotencyKey: crypto.randomUUID(),
              studentId: '',
              offeringId: personal,
              replaceEnrolmentId: '',
              studentNote: '',
              alternativeOfferingId: '',
              trial: false,
            }),
          ),
        ),
      ).toBe(GrpcStatus.NOT_FOUND);
    } finally {
      own.close();
    }
    await page.goto(`/plan/offerings/${personal}`);
    await expect(page.getByTestId('info.notFound')).toBeVisible();

    // The office lists it, marked persönlich.
    await office.goto('/modules/catalog');
    await expect(
      office
        .getByTestId('catalog.row')
        .filter({ hasText: 'Englisch: Sprechtraining' })
        .getByTestId('catalog.row.personal'),
    ).toHaveText('persönlich');
  });

  test('a personal offering for Finn: the person picker, only Finn and his guardians see it and are told, Nora is not @UJ-14.S13', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { office, admin } = await start({ page, server, mail, newPage });
    admin.close();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const own = await rawRpc(lukas.request, server.url);
    try {
      await createModule(own, 'Englisch: Sprechtraining', 'Englisch', ModuleKind.MODULE_KIND_GUIDED, 10);
    } finally {
      own.close();
    }
    await lukas.getByTestId('shell.nav.modules').click();
    await lukas
      .getByTestId('modules.card')
      .filter({ has: lukas.getByTestId('modules.card.title').getByText('Englisch: Sprechtraining', { exact: true }) })
      .getByTestId('modules.card.offer')
      .click();
    await lukas.getByTestId('offeringEdit.noFixedTime').check();
    await lukas.getByTestId('offeringEdit.more').click();
    await lukas.getByTestId('offeringEdit.personal.search').fill('finn');
    await lukas.getByTestId('offeringEdit.personal.option').filter({ hasText: 'Finn Gerber' }).click();
    await expect(lukas.getByTestId('offeringEdit.personal.name')).toHaveText('Nur für Finn Gerber');
    await shot('UJ-14.S13', 'OfferingEdit', lukas);
    await lukas.getByTestId('offeringEdit.release').click();
    await expect(lukas.getByTestId('offeringEdit.released')).toBeVisible();
    await server.quiesce();

    // Finn sees it in the search list and is told; so is his guardian; Nora sees nothing and is not told.
    const finn = seed.roster.students.find((s) => s.name === 'Finn Gerber')!;
    const home = await newPage();
    await signIn(home, server, mail, finn.email);
    await home.goto('/plan/search?q=sprech');
    await expect(card(home, 'Englisch: Sprechtraining')).toBeVisible();
    await shot('UJ-14.S13', 'Browse', home);
    await home.goto('/notifications');
    await expect(home.getByTestId('notifications.entry.what')).toHaveText([
      'Ein persönliches Angebot ist freigegeben: «Englisch: Sprechtraining».',
    ]);
    const father = seed.roster.guardians.find((g) => g.children === 'Finn Gerber')!;
    const parent = await newPage();
    await signIn(parent, server, mail, father.email);
    await parent.goto('/notifications');
    await expect(parent.getByTestId('notifications.entry.what')).toHaveText([
      'Ein persönliches Angebot ist freigegeben: «Englisch: Sprechtraining».',
    ]);
    await page.goto('/plan/search?q=sprech');
    await expect(page.getByTestId('browse.card')).toHaveCount(0);
    await openNotices(page);
    await expect(page.getByTestId('notifications.entry.what')).toHaveCount(0);
    // The catalog shows it as persönlich.
    await office.goto('/modules/catalog');
    await expect(
      office
        .getByTestId('catalog.row')
        .filter({ hasText: 'Englisch: Sprechtraining' })
        .getByTestId('catalog.row.personal'),
    ).toHaveText('persönlich');
  });

  test('released before the window opens: visible with Einschreibung ab, no enrol action until the window opens @UJ-14.S18', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { admin } = await start({ page, server, mail, newPage });
    let epoch3: string;
    try {
      // The journey's Epoch 3 window: 2026-11-30 to 2026-12-11.
      epoch3 = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
      expect((await epochOf(admin, 3)).id).toBe(epoch3);
    } finally {
      admin.close();
    }
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.getByTestId('shell.nav.modules').click();
    await lukas
      .getByTestId('modules.card')
      .filter({ has: lukas.getByTestId('modules.card.title').getByText('Holzwerkstatt III', { exact: true }) })
      .getByTestId('modules.card.offer')
      .click();
    await lukas.getByTestId('offeringEdit.epoch').selectOption(epoch3);
    await lukas.getByTestId('offeringEdit.noFixedTime').check();
    await expect(lukas.getByTestId('offeringEdit.preRelease')).toHaveText(
      'Sichtbar wird das Angebot mit der Freigabe; einschreiben kann man sich, sobald das Fenster öffnet.',
    );
    await shot('UJ-14.S18', 'OfferingEdit', lukas);
    await lukas.getByTestId('offeringEdit.release').click();
    await expect(lukas.getByTestId('offeringEdit.released')).toBeVisible();

    await page.goto(`/plan/search?epoch=${epoch3}&q=holzwerkstatt`);
    const three = card(page, 'Holzwerkstatt III');
    await expect(three.getByTestId('browse.card.opens')).toHaveText('Einschreibung ab 30.11.2026');
    await expect(three.getByTestId('browse.card.act')).toHaveCount(0);
    await shot('UJ-14.S18', 'Browse');

    // From 2026-11-30 the action is there (the sessions of two months ago are over: she signs in again).
    await server.clock.set('2026-11-30T08:00:00+01:00');
    await server.quiesce();
    const later = await newPage();
    await signIn(later, server, mail, seed.people.nora.email);
    await later.goto(`/plan/search?epoch=${epoch3}&q=holzwerkstatt`);
    await expect(card(later, 'Holzwerkstatt III').getByTestId('browse.card.act')).toHaveText('Einschreiben');
    await expect(card(later, 'Holzwerkstatt III').getByTestId('browse.card.opens')).toHaveCount(0);
  });
});

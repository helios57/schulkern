import { GrpcStatus } from 'nggorpc';
import { firstValueFrom, type Observable } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { EnrolmentAdminServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/enrolments';
import { OfferingFields, OfferingStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { bytesOf, csvRows, downloadOf, holzWorld } from '../../fixtures/exports';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { moduleId, moveWindow, offer } from '../../fixtures/warnings';
import { codeOf, noticeCount } from '../../fixtures/weekplans';

// UJ-17.E25: the secretary reads the catalog and the enrolment overview and changes neither (slice 2E.7, feature epochs,
// boards Catalog and Exports; REQ-CUST-GOV-025, REQ-TECH-SEC-009; PROFILES §3, ADR-27): her menu, no action on the
// catalog, the overview and an offering, and PERMISSION_DENIED for the four calls of a school admin. She keeps the
// participant lists and the enrolment on a student's behalf.

const catalog = CatalogServiceDefinition;
const admin = EnrolmentAdminServiceDefinition;
const plans = PlanServiceDefinition;

test.describe('UJ-17 the secretary reads the catalog', () => {
  test('Andrea Brunner has the menu and the catalog without an action, the four admin calls are PERMISSION_DENIED and change nothing, and the lists and the enrolment for a student stay @UJ-17.E25', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 3);
    const andrea = await newPage();
    await useSession(andrea, 'andrea');

    // The offering she is denied changes on, and a second one to move to: Holzwerkstatt II and Geometrie: Dreiecke are both Lukas Meier's, released by Karin.
    const school = await rawRpc(w.office.request, server.url);
    let target: string;
    let module: string;
    try {
      module = await moduleId(school, 'Geometrie: Dreiecke');
      target = await offer(school, module, 'Lukas Meier', {
        epochId: w.epoch,
        weekday: 3,
        firstWindow: 2,
        lastWindow: 2,
      });
    } finally {
      school.close();
    }

    // Her menu: Übersicht, Personen, Module, Exporte and Tagblatt; no teacher, planner or settings entry.
    await andrea.goto('/');
    const menu = andrea.locator('nav.sk-menu');
    await expect(menu.getByTestId('shell.nav.overview')).toHaveText('Übersicht');
    await expect(menu.getByTestId('shell.nav.people')).toHaveText('Personen');
    await expect(menu.getByTestId('shell.nav.modules')).toHaveText('Module');
    await expect(menu.getByTestId('shell.nav.exports')).toHaveText('Exporte');
    await expect(menu.getByTestId('shell.nav.daysheet')).toContainText('Tagblatt');
    for (const id of ['start', 'coachees', 'enrolments', 'plan', 'settings', 'audit'])
      await expect(andrea.getByTestId(`shell.nav.${id}`), id).toHaveCount(0);

    // The catalog lists Holzwerkstatt II and offers neither a new offering nor the import.
    await andrea.getByTestId('shell.nav.modules').click();
    await expect(
      andrea
        .getByTestId('catalog.row')
        .filter({ has: andrea.getByTestId('catalog.row.title').getByText('Holzwerkstatt II', { exact: true }) }),
    ).toHaveCount(1);
    for (const id of ['catalog.create', 'catalog.import', 'catalog.empty.create'])
      await expect(andrea.getByTestId(id), id).toHaveCount(0);
    await shot('UJ-17.E25', 'Catalog', andrea);

    // The enrolment overview is read-only: a note instead of the reminder.
    await andrea.goto('/modules/enrolments');
    await expect(andrea.getByTestId('enrolments.readonly')).toBeVisible();
    for (const id of ['enrolments.remind', 'enrolments.offering.cancelHint'])
      await expect(andrea.getByTestId(id), id).toHaveCount(0);

    // The offering: its participants, and no edit, cancel or move.
    await andrea.goto(`/modules/offerings/${w.offering}`);
    await expect(andrea.getByTestId('offeringDetail.title')).toHaveText('Holzwerkstatt II');
    await expect(andrea.getByTestId('offeringDetail.participant')).toHaveCount(3);
    for (const id of ['offeringDetail.edit', 'offeringDetail.actions', 'offeringDetail.move.open', 'cancel.open'])
      await expect(andrea.getByTestId(id), id).toHaveCount(0);

    // The four calls of the school admin are refused; the roster and the offering stay as they were.
    const rpc = await rawRpc(andrea.request, server.url);
    const office = await rawRpc(w.office.request, server.url);
    try {
      // What the calls would change, read before: the offerings of Geometrie: Dreiecke in the catalog, the newest reminder of
      // the epoch and the notices of the coach.
      const offeringsOfModule = async () => {
        await andrea.goto('/modules/catalog');
        const rows = andrea
          .getByTestId('catalog.row')
          .filter({ has: andrea.getByTestId('catalog.row.title').getByText('Geometrie: Dreiecke', { exact: true }) });
        await expect(rows.first()).toBeVisible();
        return rows.count();
      };
      const overview = () =>
        firstValueFrom(office.transport.request(admin, admin.methods.getEnrolmentOverview, { epochId: w.epoch }));
      const offeringsBefore = await offeringsOfModule();
      expect(offeringsBefore).toBe(1);
      const reminderBefore = await overview();
      expect(reminderBefore.reminder).toBeUndefined();
      expect(reminderBefore.remindableStudents).toBeGreaterThan(0);
      const noticesBefore = await noticeCount(w.lukas, server);

      // The four calls of the school admin are refused, one after the other.
      const calls: (() => Observable<unknown>)[] = [
        () =>
          rpc.transport.request(admin, admin.methods.moveEnrolment, {
            idempotencyKey: crypto.randomUUID(),
            offeringId: w.offering,
            studentId: w.ids.get(w.enrolled[0]!.name)!,
            targetOfferingId: target,
            reason: 'Platz für eine andere Schülerin',
            message: '',
          }),
        () =>
          rpc.transport.request(catalog, catalog.methods.cancelOffering, {
            idempotencyKey: crypto.randomUUID(),
            offeringId: w.offering,
            overrideReason: 'zu wenig Platz',
            message: '',
            preview: false,
            onlyIfEmpty: false,
          }),
        () =>
          rpc.transport.request(catalog, catalog.methods.createOffering, {
            idempotencyKey: crypto.randomUUID(),
            moduleId: module,
            teacherId: '',
            fields: OfferingFields.fromPartial({ epochId: w.epoch, weekday: 4, firstWindow: 2, lastWindow: 2 }),
          }),
        () =>
          rpc.transport.request(admin, admin.methods.sendPlanReminder, {
            idempotencyKey: crypto.randomUUID(),
            epochId: w.epoch,
          }),
      ];
      const refused: number[] = [];
      for (const call of calls) refused.push(await codeOf(firstValueFrom(call())));
      expect(refused).toEqual(Array(4).fill(GrpcStatus.PERMISSION_DENIED));
      await server.quiesce();
      expect((await overview()).reminder).toBeUndefined();
      expect(await noticeCount(w.lukas, server)).toBe(noticesBefore);
      expect(await offeringsOfModule()).toBe(offeringsBefore);
      const read = await firstValueFrom(
        office.transport.request(admin, admin.methods.getOfferingEnrolments, { offeringId: w.offering }),
      );
      expect(read.participants).toHaveLength(3);
      expect(read.offering!.status).toBe(OfferingStatus.OFFERING_STATUS_RELEASED);

      // She keeps the enrolment on a student's behalf (UJ-17.S36) inside the window, which the school admin makes longer.
      await moveWindow(office, 2, '2026-09-28', '2026-10-23');
      const behalf = w.ids.get(w.rest[0]!.name)!;
      const saved = await firstValueFrom(
        rpc.transport.request(plans, plans.methods.enrol, {
          idempotencyKey: crypto.randomUUID(),
          studentId: behalf,
          offeringId: target,
          replaceEnrolmentId: '',
          studentNote: '',
          trial: false,
          alternativeOfferingId: '',
        }),
      );
      expect(saved.enrolment!.offeringId).toBe(target);
      // Read back through the school admin's view of the student's plan.
      const plan = await firstValueFrom(
        office.transport.request(plans, plans.methods.getPlan, { studentId: behalf, epochId: w.epoch }),
      );
      expect(plan.plan!.enrolments.map((e) => e.offeringId)).toEqual([target]);
    } finally {
      rpc.close();
      office.close();
    }

    // And the participant list of Holzwerkstatt II as CSV, on her Exporte page.
    await andrea.getByTestId('shell.nav.exports').click();
    await expect(andrea.getByTestId('exports.title')).toHaveText('Exporte');
    await andrea.getByTestId('exports.offering').selectOption({ label: 'Holzwerkstatt II' });
    const csv = await bytesOf(await downloadOf(andrea, () => andrea.getByTestId('exports.list.csv').click()));
    const rows = csvRows(csv);
    expect(rows).toHaveLength(4);
    expect(rows[0]).toEqual(['external_id', 'name', 'class', 'coach', 'module_code', 'status', 'trial']);
    await shot('UJ-17.E25', 'Exports', andrea);
  });
});

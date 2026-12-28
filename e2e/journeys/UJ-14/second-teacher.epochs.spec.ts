import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { OfferingFields } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { ModuleFields, ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { openEpochs } from '../../fixtures/epoch-groups';
import { withRpc } from '../../fixtures/catalog';
import { OS8, enrolWithNote } from '../../fixtures/decide';
import { signIn, simonEmail, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { setRules } from '../../fixtures/warnings';
import { rawRpc } from '../../fixtures/rpc';

// UJ-14.S12: a second teacher, the workload, a minimum and a maximum (slice 2C.9, feature epochs, boards
// OfferingEdit and Modules). Lukas Meier releases Holzwerkstatt I · G2 (Thu W4-W5, no room, no enrolments)
// and adds Simon Hunziker; Simon has the notification list open. The day is the journey's, 2026-10-06.

const catalog = CatalogServiceDefinition;
const plans = PlanServiceDefinition;

const statusOf = (call: Promise<unknown>) =>
  call.then(
    () => GrpcStatus.OK,
    (error: { code?: GrpcStatus }) => error.code,
  );

test.describe('UJ-14 a second teacher', () => {
  test('1,5 WS, Simon Hunziker, mindestens 6, höchstens 12: saved, Simon is told and decides, the module stays Lukas’s @UJ-14.S12', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    // Simon signs in first: his notice must not disturb his sign-in link.
    const simon = await newPage();
    await signIn(simon, server, mail, simonEmail());
    await useSession(page, 'lukas');
    let holzId = '';
    const offeringId = await withRpc(page, server, async (own) => {
      holzId = await moduleIdOf(own);
      const created = await firstValueFrom(
        own.transport.request(catalog, catalog.methods.createOffering, {
          idempotencyKey: crypto.randomUUID(),
          moduleId: holzId,
          teacherId: '',
          fields: OfferingFields.fromPartial({
            epochId: (
              await firstValueFrom(own.transport.request(catalog, catalog.methods.listMyOfferings, {}))
            ).epochs.find((e) => e.number === 2)!.id,
            weekday: 4,
            firstWindow: 4,
            lastWindow: 5,
            groupLabel: 'G2',
          }),
        }),
      );
      await firstValueFrom(
        own.transport.request(catalog, catalog.methods.releaseOffering, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: created.offering!.id,
          overrideReason: '',
        }),
      );
      return created.offering!.id;
    });
    await server.quiesce();
    await simon.goto('/modules');
    // Before: the offering is not Simon's; his raw call for its decisions is refused.
    await withRpc(simon, server, async (rpc) => {
      const code = await statusOf(
        firstValueFrom(
          rpc.transport.request(plans, plans.methods.listPendingEnrolments, { epochId: '', offeringId, studentId: '' }),
        ),
      );
      expect(code).toBe(GrpcStatus.PERMISSION_DENIED);
    });

    // Lukas opens the released offering and fills Weitere Angaben and the places.
    await page.getByTestId('shell.nav.modules').click();
    const holz = page
      .getByTestId('modules.card')
      .filter({ has: page.getByTestId('modules.card.title').getByText('Holzwerkstatt I', { exact: true }) });
    await (await openEpochs(holz)).getByTestId('modules.card.change').click();
    await page.getByTestId('offeringEdit.min').fill('6');
    await page.getByTestId('offeringEdit.max').fill('12');
    await page.getByTestId('offeringEdit.more').click();
    await page.getByTestId('offeringEdit.ws.15').click();
    await page.getByTestId('offeringEdit.second').selectOption({ label: 'Simon Hunziker' });
    await expect(page.getByTestId('offeringEdit.more.summary')).toHaveText('1,5 WS · mit Simon Hunziker · G2');
    await shot('UJ-14.S12', 'OfferingEdit');
    await page.getByTestId('offeringEdit.saveChange').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');

    // The summary on Meine Module reads mindestens 6, höchstens 12.
    await page.getByTestId('offeringEdit.back').click();
    await expect(holz.getByTestId('modules.card.place')).toHaveText('kein Raum · mindestens 6, höchstens 12');
    await shot('UJ-14.S12', 'Modules');

    // Simon has the notice, the offering in his Meine Module, and may see and decide; the module stays Lukas's.
    await expect(simon.getByTestId('shell.nav.modules')).toBeVisible();
    await simon.goto('/notifications');
    await expect(simon.getByTestId('notifications.entry.what').first()).toHaveText(
      'Du unterrichtest jetzt auch «Holzwerkstatt I».',
    );
    await simon.goto('/modules');
    const his = simon
      .getByTestId('modules.card')
      .filter({ has: simon.getByTestId('modules.card.title').getByText('Holzwerkstatt I', { exact: true }) });
    await expect(his.getByTestId('modules.card.offering')).toHaveCount(1);
    await expect(his.getByTestId('modules.card.people')).toHaveCount(1);
    await expect(his.getByTestId('modules.card.edit')).toHaveCount(0);
    await (await openEpochs(his)).getByTestId('modules.card.people').click();
    await expect(simon.getByTestId('tm.title')).toHaveText('Holzwerkstatt I · G2');
    await expect(simon.getByTestId('tm.participants.none')).toBeVisible();
    // A student enrols with a warning (the module asks for an agreement); Simon sees it and decides it.
    await withRpc(page, server, (own) => setRules(own, holzId, [{ agreement: true }]));
    const tim = await newPage();
    await signIn(tim, server, mail, OS8.email);
    await enrolWithNote(tim, server, offeringId, 'Ich habe es mit Herrn Meier besprochen.');
    await withRpc(simon, server, async (rpc) => {
      const waiting = await firstValueFrom(
        rpc.transport.request(plans, plans.methods.listPendingEnrolments, { epochId: '', offeringId, studentId: '' }),
      );
      expect(waiting.items.map((i) => i.studentName)).toEqual([OS8.name]);
      const decided = await statusOf(
        firstValueFrom(
          rpc.transport.request(plans, plans.methods.decideEnrolment, {
            idempotencyKey: crypto.randomUUID(),
            enrolmentId: waiting.items[0]!.enrolmentId,
            accept: true,
            comment: '',
          }),
        ),
      );
      expect(decided).toBe(GrpcStatus.OK);
      const after = await firstValueFrom(
        rpc.transport.request(plans, plans.methods.listPendingEnrolments, { epochId: '', offeringId, studentId: '' }),
      );
      expect(after.items).toHaveLength(0);
      const modules = ModuleServiceDefinition;
      const mod = (
        await firstValueFrom(rpc.transport.request(modules, modules.methods.getModule, { moduleId: holzId }))
      ).module!;
      expect(mod.editable).toBe(false);
      // The module stays Lukas's: Simon may neither change it nor its rules.
      expect(
        await statusOf(
          firstValueFrom(
            rpc.transport.request(modules, modules.methods.updateModule, {
              idempotencyKey: crypto.randomUUID(),
              overrideReason: '',
              moduleId: holzId,
              fields: ModuleFields.fromPartial({
                title: mod.title,
                subjectId: mod.subjectId,
                kind: mod.kind,
                workloadTenths: mod.workloadTenths,
                description: mod.description,
              }),
            }),
          ),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
      expect(
        await statusOf(
          firstValueFrom(
            rpc.transport.request(modules, modules.methods.setModuleRules, {
              idempotencyKey: crypto.randomUUID(),
              moduleId: holzId,
              rules: [],
            }),
          ),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
    });
  });
});

/** The ID of Holzwerkstatt I among the caller's own modules (Lukas's). */
async function moduleIdOf(rpc: Awaited<ReturnType<typeof rawRpc>>): Promise<string> {
  const modules = ModuleServiceDefinition;
  const mine = (
    await firstValueFrom(rpc.transport.request(modules, modules.methods.listMyModules, { archived: false }))
  ).modules;
  return mine.find((m) => m.title === 'Holzwerkstatt I')!.id;
}

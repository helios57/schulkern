import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { EnrolmentAdminServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/enrolments';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { chooseEpoch } from '../../fixtures/module-list';
import { NORA, JONAS } from '../../fixtures/coach';
import { ELIN } from '../../fixtures/decide';
import { signIn, signInByLink } from '../../fixtures/login';
import { openEntry } from '../../fixtures/nav';
import { ELIN_NOTE, elinWaits, readOffering, roster } from '../../fixtures/readall';
import { rawRpc } from '../../fixtures/rpc';
import { PETRA, SOFIA, codeOf, newestAudit, noticeCount, sofiaWorld } from '../../fixtures/weekplans';

// UJ-16.S32, E23: every teacher reads every offering with its participants and the enrolment overview, without an
// action (slice 2D.12, feature epochs, boards Modules, TeacherModule and Enrolments; ADR-27, *Every teacher reads
// every student's school data*). Reading changes nothing and tells nobody; only the owner of a rule writes.

const plans = PlanServiceDefinition;
const admin = EnrolmentAdminServiceDefinition;

test.describe('UJ-16 every teacher reads every offering and the overview', () => {
  test('Petra reads Holzwerkstatt II of Lukas and the enrolment overview of Epoche 2 without an action @UJ-16.S32 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [petra, elin] = await Promise.all([newPage(), newPage()]);
    const w = await sofiaWorld(server, mail, newPage, {
      drawn: true,
      beforeDraw: async (before) => {
        await signInByLink(elin, server, mail, ELIN.email);
        await elinWaits(before, server, elin);
      },
    });
    await Promise.all([signIn(petra, server, mail, PETRA.email), elin.goto('/')]);
    const holz = w.world.offerings['holz']!;
    const people = { petra, lukas: w.lukas, elin, sofia: w.sofia };
    const counts = async () =>
      Object.fromEntries(
        await Promise.all(Object.entries(people).map(async ([k, p]) => [k, await noticeCount(p, server)] as const)),
      );
    const before = await counts();
    const audit = await newestAudit(w.office);
    // What the office's roster holds is the truth the teacher's page must show.
    const office = await rawRpc(w.office.request, server.url);
    const truth = await roster(office, holz).finally(() => office.close());
    const places = truth.offering!.fields!.maxParticipants;
    expect(truth.participants.length).toBeGreaterThan(1);

    // Alle Module der Schule: the module of a colleague is listed without an edit action.
    await petra.goto('/modules');
    await petra.getByTestId('modules.view.all').click();
    await chooseEpoch(petra, 2);
    const module = petra
      .getByTestId('modules.row')
      .filter({ has: petra.getByTestId('modules.row.title').getByText('Holzwerkstatt II', { exact: true }) });
    await expect(module.getByTestId('modules.row.edit')).toHaveCount(0);
    await shot('UJ-16.S32', 'Modules', petra);

    // Einschreibungen (the menu): the office's overview of Epoche 2, read-only.
    await openEntry(petra, 'enrolments');
    await expect(petra.getByTestId('enrolments.title')).toContainText('Epoche 2');
    await expect(petra.getByTestId('enrolments.tiles')).toBeVisible();
    await expect(petra.getByTestId('enrolments.readonly')).toBeVisible();
    for (const id of ['enrolments.remind', 'enrolments.offering.cancelHint'])
      await expect(petra.getByTestId(id), id).toHaveCount(0);
    const limited = petra
      .getByTestId('enrolments.offering')
      .filter({ has: petra.getByTestId('enrolments.offering.title').getByText('Holzwerkstatt II', { exact: true }) });
    await expect(limited).toHaveCount(1);
    await expect(limited.getByTestId('enrolments.offering.count')).toHaveText(
      `${truth.participants.length} / ${places}`,
    );
    await shot('UJ-16.S32', 'Enrolments', petra);

    // Holzwerkstatt II: the participants as Lukas sees them, with Epochenplan per row and no action.
    await limited.getByTestId('enrolments.offering.title').click();
    await expect(petra.getByTestId('tm.title')).toHaveText('Holzwerkstatt II');
    await expect(petra.getByTestId('tm.readonly')).toBeVisible();
    await w.lukas.goto(`/modules/offering/${holz}`);
    await expect(w.lukas.getByTestId('tm.title')).toHaveText('Holzwerkstatt II');
    const names = (page: typeof petra) => page.getByTestId('tm.participant.name').allTextContents();
    await expect.poll(async () => (await names(petra)).length).toBeGreaterThan(0);
    expect(await names(petra)).toEqual(await names(w.lukas));
    expect(await names(petra)).toContain(SOFIA.name);
    await expect(petra.getByTestId('tm.participant')).toHaveCount(truth.participants.length);
    await expect(petra.getByTestId('tm.places')).toContainText(`${truth.participants.length}`);
    const rows = petra.getByTestId('tm.participant');
    await expect(petra.getByTestId('tm.participant.weekplan')).toHaveCount(await rows.count());
    const box = await petra.getByTestId('tm.participant.weekplan').first().boundingBox();
    expect(box!.height).toBeGreaterThanOrEqual(44);
    const waiting = petra
      .getByTestId('decide.card')
      .filter({ has: petra.getByTestId('decide.student').getByText(ELIN.name, { exact: true }) });
    await expect(waiting.getByTestId('decide.note')).toContainText(ELIN_NOTE);
    await expect(waiting.getByTestId('decide.why').first()).toBeVisible();
    for (const id of ['decide.accept', 'decide.reject', 'decide.comment'])
      await expect(petra.getByTestId(id), id).toHaveCount(0);
    // Lukas, who teaches it, has the actions on the same card.
    await expect(
      w.lukas
        .getByTestId('decide.card')
        .filter({ has: w.lukas.getByTestId('decide.student').getByText(ELIN.name, { exact: true }) })
        .getByTestId('decide.accept'),
    ).toBeVisible();
    await shot('UJ-16.S32', 'TeacherModule', petra);

    // Epochenplan opens Sofia's plan read-only.
    await petra
      .getByTestId('tm.participant')
      .filter({ has: petra.getByTestId('tm.participant.name').getByText(SOFIA.name, { exact: true }) })
      .getByTestId('tm.participant.weekplan')
      .click();
    await expect(petra.getByTestId('coach.detail.name')).toHaveText(SOFIA.name);

    // Nobody is notified and no audit row is written.
    await server.quiesce();
    expect(await counts()).toEqual(before);
    expect(await newestAudit(w.office)).toBe(audit);
  });

  test('Petra’s decision, move, waitlist and reminder commands are refused; nothing changes @UJ-16.E23', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [petra, elin] = await Promise.all([newPage(), newPage()]);
    let ids = new Map<string, string>();
    const w = await sofiaWorld(server, mail, newPage, {
      drawn: true,
      beforeDraw: async (before) => {
        await signInByLink(elin, server, mail, ELIN.email);
        ids = await elinWaits(before, server, elin);
      },
    });
    await Promise.all([signIn(petra, server, mail, PETRA.email), elin.goto('/')]);
    const holz = w.world.offerings['holz']!;
    const people = { petra, lukas: w.lukas, elin, sofia: w.sofia };
    const counts = async () =>
      Object.fromEntries(
        await Promise.all(Object.entries(people).map(async ([k, p]) => [k, await noticeCount(p, server)] as const)),
      );
    const before = await counts();

    const rpc = await rawRpc(petra.request, server.url);
    const office = await rawRpc(w.office.request, server.url);
    try {
      // She reads the waiting enrolment (it carries the warning CLASH) and Nora's place in the roster.
      const read = await readOffering(rpc, holz);
      expect(read.readOnly).toBe(true);
      const waiting = read.pending.find((p) => p.studentId === ids.get(ELIN.name))!;
      expect(waiting.warnings).toContain('CLASH');
      const placed = await roster(office, holz);
      expect(placed.participants.map((p) => p.studentId)).toContain(ids.get(NORA.name));
      expect(placed.waitlist.map((p) => p.studentId)).not.toContain(ids.get(JONAS.name));

      const refused = await Promise.all([
        codeOf(
          firstValueFrom(
            rpc.transport.request(plans, plans.methods.decideEnrolment, {
              idempotencyKey: crypto.randomUUID(),
              enrolmentId: waiting.enrolmentId,
              accept: true,
              comment: '',
            }),
          ),
        ),
        codeOf(
          firstValueFrom(
            rpc.transport.request(admin, admin.methods.moveEnrolment, {
              idempotencyKey: crypto.randomUUID(),
              offeringId: holz,
              studentId: ids.get(NORA.name)!,
              targetOfferingId: w.world.offerings['lernzeit']!,
              reason: 'Platz für eine andere Schülerin',
              message: '',
            }),
          ),
        ),
        codeOf(
          firstValueFrom(
            rpc.transport.request(admin, admin.methods.enrolStudents, {
              idempotencyKey: crypto.randomUUID(),
              offeringId: holz,
              studentIds: [ids.get(JONAS.name)!],
              overrideReason: 'Platz da',
              preview: false,
            }),
          ),
        ),
        codeOf(
          firstValueFrom(
            rpc.transport.request(admin, admin.methods.sendPlanReminder, {
              idempotencyKey: crypto.randomUUID(),
              epochId: w.world.epoch,
            }),
          ),
        ),
      ]);
      expect(refused).toEqual(Array(4).fill(GrpcStatus.PERMISSION_DENIED));

      // Elin's enrolment still waits, Nora keeps her place, Jonas is not on the waitlist.
      const after = await readOffering(rpc, holz);
      expect(after.pending.map((p) => p.enrolmentId)).toContain(waiting.enrolmentId);
      const roster2 = await roster(office, holz);
      expect(roster2.participants.map((p) => p.studentId)).toContain(ids.get(NORA.name));
      expect(roster2.waitlist.map((p) => p.studentId)).not.toContain(ids.get(JONAS.name));
    } finally {
      rpc.close();
      office.close();
    }

    // The page of the offering still offers Petra no action.
    await petra.goto(`/modules/offering/${holz}`);
    await expect(petra.getByTestId('tm.readonly')).toBeVisible();
    await expect(petra.getByTestId('decide.accept')).toHaveCount(0);
    await shot('UJ-16.E23', 'TeacherModule', petra);
    await server.quiesce();
    expect(await counts()).toEqual(before);
  });
});

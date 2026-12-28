import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { FamilyServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/family';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraWithHerPlan, planOf, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-15.E5: a guardian looks at the plan of a child who has a login of her own (slice 2B.7, feature
// epochs, board Planner): the child switcher, the read-only state and PERMISSION_DENIED for every change.

const plans = PlanServiceDefinition;

test.describe('UJ-15 a guardian and a child with a login', () => {
  test('Mirjam sees Nora’s plan read-only; Enrol, Withdraw and SubmitPlan are PERMISSION_DENIED @UJ-15.E5', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    const world = await plannerWorld(admin).finally(() => admin.close());
    await noraWithHerPlan(office, page, server, mail, world);
    const nora = seed.roster.students.find((s) => s.persona === seed.people.nora.persona)!;
    const before = await planOf(page, server);

    // Mirjam has two children: Leo has no login (his plan is hers to change), Nora has one.
    const mirjam = await newPage();
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await mirjam.goto('/plan');
    const children = mirjam.getByTestId('plan.child');
    await expect(children).toHaveText(['Leo', nora.firstName]);
    await expect(children.first()).toHaveAttribute('aria-pressed', 'true');
    await expect(mirjam.getByTestId('plan.readonly')).toHaveCount(0);
    await expect(mirjam.getByTestId('plan.ws')).toHaveText('0');
    await expect(mirjam.getByTestId('plan.title')).toHaveText('Epochenplan von Leo');

    // Nora's plan: read-only, with her 19 WS, and no enrol, remove or submit action.
    await children.nth(1).click();
    await expect(mirjam.getByTestId('plan.readonly')).toHaveText(`Das Einschreiben macht ${nora.firstName} selbst.`);
    await expect(mirjam.getByTestId('plan.ws')).toHaveText('19');
    await expect(mirjam.getByTestId('plan.submit')).toHaveCount(0);
    const options = mirjam.getByTestId('plan.option');
    expect(await options.count()).toBeGreaterThan(0);
    for (const option of await options.all()) await expect(option).toHaveAttribute('aria-disabled', 'true');
    for (const free of await mirjam.getByTestId('plan.free').all())
      await expect(free).toHaveAttribute('aria-disabled', 'true');
    // A tap on a choice changes nothing.
    await options.first().click({ force: true });
    await expect(mirjam.getByTestId('plan.ws')).toHaveText('19');
    await expect(mirjam.getByTestId('plan.title')).toHaveText(`Epochenplan von ${nora.firstName}`);
    await shot('UJ-15.E5', 'Planner', mirjam);

    // Module suchen says for whom it searches, and she changes the child there: Nora's enrolments are marked, Leo has none.
    await mirjam.goto('/plan/search');
    const searched = mirjam.getByTestId('browse.child');
    await expect(searched).toHaveText(['Leo', nora.firstName]);
    const marks = mirjam.getByTestId('browse.card.state');
    const titles = mirjam.getByTestId('browse.card.title');
    await searched.nth(1).click();
    await expect(searched.nth(1)).toHaveAttribute('aria-pressed', 'true');
    await expect(titles.first()).toBeVisible();
    // The list hides the taken windows until she wants all of them.
    await mirjam.getByRole('button', { name: 'Alle zeigen' }).click();
    await expect(marks.first()).toBeVisible();
    await shot('UJ-15.E5', 'Browse', mirjam);
    await searched.first().click();
    await expect(searched.first()).toHaveAttribute('aria-pressed', 'true');
    await expect(titles.first()).toBeVisible();
    await expect(marks).toHaveCount(0);

    // The raw calls for Nora: PERMISSION_DENIED, and her plan is as it was.
    const rpc = await rawRpc(mirjam.request, server.url);
    try {
      const code = (call: Promise<unknown>) =>
        call.then(
          () => GrpcStatus.OK,
          (error: { code?: GrpcStatus }) => error.code,
        );
      const family = FamilyServiceDefinition;
      const mine = await firstValueFrom(rpc.transport.request(family, family.methods.listMyChildren, {}));
      const studentId = mine.children.find((c) => c.firstName === nora.firstName)!.studentId;
      const idempotencyKey = () => crypto.randomUUID();
      expect(
        await code(
          firstValueFrom(
            rpc.transport.request(plans, plans.methods.enrol, {
              idempotencyKey: idempotencyKey(),
              studentId,
              offeringId: world.offerings['sport']!,
              replaceEnrolmentId: '',
              studentNote: '',
              alternativeOfferingId: '',
              trial: false,
            }),
          ),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
      expect(
        await code(
          firstValueFrom(
            rpc.transport.request(plans, plans.methods.withdraw, {
              idempotencyKey: idempotencyKey(),
              studentId,
              enrolmentId: [...before.byOffering.values()][0]!.id,
              sendRequest: false,
              requestReason: '',
              overrideReason: '',
            }),
          ),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
      expect(
        await code(
          firstValueFrom(
            rpc.transport.request(plans, plans.methods.submitPlan, {
              idempotencyKey: idempotencyKey(),
              studentId,
              epochId: '',
            }),
          ),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
    } finally {
      rpc.close();
    }
    const after = await planOf(page, server);
    expect([...after.byOffering.keys()].sort()).toEqual([...before.byOffering.keys()].sort());
    expect(after.totalTenths).toBe(before.totalTenths);
  });
});

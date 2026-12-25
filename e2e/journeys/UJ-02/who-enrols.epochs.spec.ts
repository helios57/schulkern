import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { EnrolmentRuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/enrolment_rules';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { SelfModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/self_modules';
import { expect, test } from '../../fixtures';
import { cell, option } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { LEO, NORA, PRIMARY, UPPER, enrolWorld, onlyCoach } from '../../fixtures/enrol-rules';
import { useSession } from '../../fixtures/login';
import { noticeList } from '../../fixtures/unlock';
import { clickIfNarrow } from '../../fixtures/viewport';
import { enrolFor } from '../../fixtures/week';

// UJ-02.S101, S102, E101 (#423, feature epochs, boards Epochs, Planner, Browse, OfferingInfo, SelfModule, CoachPlans and MyWeek;
// REQ-CUST-ACAD-008, REQ-CUST-ACAD-085): who enrols is a setting of each level.

const COACH = 'Das Einschreiben macht der Coach.';
const SELF = `Das Einschreiben macht ${NORA.firstName} selbst.`;

/** Every choice of the week plan is there to read only. */
async function readOnly(page: Page): Promise<void> {
  const choices = page.locator('[data-e2e="plan.option"], [data-e2e="plan.free"]');
  await expect(choices.first()).toBeAttached();
  await expect(page.locator('[data-e2e="plan.option"]:not([aria-disabled="true"])')).toHaveCount(0);
  await expect(page.locator('[data-e2e="plan.free"]:not([aria-disabled="true"])')).toHaveCount(0);
  await expect(page.getByTestId('plan.submit')).toHaveCount(0);
  await expect(page.getByTestId('plan.self.propose')).toHaveCount(0);
}

test.describe('UJ-02 who enrols', () => {
  test('the school admin sets it for each level, and the open plan of the parents turns read-only with who enrols @UJ-02.S101 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { mirjam, office } = await enrolWorld(server, mail, newPage);
    await mirjam.goto('/plan');
    await expect(mirjam.getByTestId('plan.child')).toHaveText([LEO.firstName, NORA.firstName]);
    await clickIfNarrow(mirjam.getByTestId('plan.day').nth(1));
    await expect(option(mirjam, 2, 1, 'Werken')).toBeVisible();
    await expect(option(mirjam, 2, 1, 'Werken')).not.toHaveAttribute('aria-disabled', 'true');
    await expect(mirjam.getByTestId('plan.readonly')).toHaveCount(0);

    await office.goto('/modules/epochs');
    const level = (name: string) => office.locator(`[data-e2e="enrolRules.level"][data-level="${name}"]`);
    const primary = level(PRIMARY);
    await expect(primary.getByTestId('enrolRules.who')).toHaveValue('student');
    await expect(primary.getByTestId('enrolRules.guardians')).toBeChecked();
    await primary.getByTestId('enrolRules.who').selectOption({ label: 'Nur der Coach' });
    await expect(office.getByTestId('enrolRules.status')).toHaveText('Gespeichert.');
    await primary.getByTestId('enrolRules.guardians').click();
    await expect(primary.getByTestId('enrolRules.guardians')).not.toBeChecked();
    await expect(primary.getByTestId('enrolRules.guardians')).toBeEnabled();
    await level(UPPER).getByTestId('enrolRules.guardians').click();
    await expect(level(UPPER).getByTestId('enrolRules.guardians')).not.toBeChecked();
    await expect(level(UPPER).getByTestId('enrolRules.guardians')).toBeEnabled();
    await shot('UJ-02.S101', 'Epochs', office);

    // Live on Mirjam's open page: Leo's plan is to read, and says who enrols; so does Nora's.
    await expect(mirjam.getByTestId('plan.readonly')).toHaveText(COACH);
    await readOnly(mirjam);
    // Without the feature comm there is nobody to write to.
    await expect(mirjam.getByTestId('plan.message')).toHaveCount(0);
    await shot('UJ-02.S101', 'Planner', mirjam);
    await mirjam.getByTestId('plan.child').filter({ hasText: NORA.firstName }).click();
    await expect(mirjam.getByTestId('plan.readonly')).toHaveText(SELF);
    await readOnly(mirjam);
    await mirjam.getByTestId('plan.child').filter({ hasText: LEO.firstName }).click();
    await expect(mirjam.getByTestId('plan.readonly')).toHaveText(COACH);

    // Module suchen and the page of an offering say the same instead of their buttons.
    await mirjam.getByTestId('plan.nav.search').click();
    await expect(mirjam.getByTestId('plan.readonly')).toHaveText(COACH);
    await expect(mirjam.getByTestId('browse.card').first()).toBeVisible();
    await expect(mirjam.getByTestId('browse.card.act')).toHaveCount(0);
    await shot('UJ-02.S101', 'Browse', mirjam);
    await mirjam.getByTestId('browse.card.info').first().click();
    await expect(mirjam.getByTestId('info.places')).toBeVisible();
    await expect(mirjam.getByTestId('plan.readonly')).toHaveText(COACH);
    await expect(mirjam.getByTestId('info.act')).toHaveCount(0);
    await expect(mirjam.getByTestId('info.trial')).toHaveCount(0);
    await shot('UJ-02.S101', 'OfferingInfo', mirjam);

    // One audit row for each change, and nobody is told.
    await office.goto('/overview');
    await expect(office.getByTestId('people.dashboard.audit.what').filter({ hasText: 'schreib' })).toHaveText([
      `${UPPER}: Eltern dürfen nicht einschreiben`,
      `${PRIMARY}: Eltern dürfen nicht einschreiben`,
      `${PRIMARY}: Nur der Coach schreibt ein`,
    ]);
    await server.quiesce();
    expect((await noticeList(mirjam)).filter((t) => /schreib/i.test(t))).toEqual([]);
  });

  test('the coach enrols Leo and records his self module; the parents hear once at the confirmation, then of each change @UJ-02.S102 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await enrolWorld(server, mail, newPage);
    await withRpc(w.office, server, onlyCoach);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(`/plan?student=${w.leo}&epoch=${w.epochId}`);
    await clickIfNarrow(lukas.getByTestId('plan.day').nth(1));
    await option(lukas, 2, 1, 'Werken').click();
    await expect(option(lukas, 2, 1, 'Werken')).toHaveAttribute('aria-checked', 'true');
    // The self module is the coach's to record: it counts at once.
    await lukas.getByTestId('plan.self.propose').click();
    await expect(lukas.getByTestId('self.title')).toHaveText('Selbstmodul erfassen');
    await lukas.getByTestId('self.field.title').fill('Vogelhaus');
    await shot('UJ-02.S102', 'SelfModule', lukas);
    await lukas.getByTestId('self.submit').click();
    await expect(lukas.getByTestId('self.row.approved')).toBeVisible();
    await lukas.getByTestId('self.back').click();
    await expect(lukas.getByTestId('plan.behalf')).toContainText(
      'die Familie erfährt es, wenn der Plan bestätigt wird',
    );
    await lukas.getByTestId('plan.submit').click();
    await expect(lukas.getByTestId('plan.state')).toHaveText('Eingereicht');
    await server.quiesce();
    const mine = async () => (await noticeList(w.mirjam)).filter((t) => t.includes(LEO.firstName));
    expect(await mine()).toEqual([]);

    // The plan is below the minimum of 16 WS: the coach confirms it with a reason.
    await lukas.goto(`/coachees?student=${w.leo}&epoch=${w.epochId}`);
    await lukas.getByTestId('coach.reason').fill('So mit den Eltern abgemacht.');
    await lukas.getByTestId('coach.confirm').click();
    await expect(lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await shot('UJ-02.S102', 'CoachPlans', lukas);

    // One notice, and it opens Leo's plan of that epoch.
    await server.quiesce();
    expect(await mine()).toEqual([`Plan bestätigt: ${LEO.firstName}, Epoche 2.`]);
    await w.mirjam.getByTestId('notifications.entry.open').first().click();
    await expect(w.mirjam.getByTestId('notice.go')).toHaveText(`Zur Woche von ${LEO.firstName}`);
    await w.mirjam.getByTestId('notice.go').click();
    await expect(w.mirjam.getByTestId('week.title')).toContainText(LEO.firstName);
    await expect(w.mirjam.getByTestId('week.over')).toContainText('Epoche 2');
    await expect(w.mirjam.locator('[data-e2e="week.cell"][data-day="2"]').first()).toContainText('Werken');
    await expect(w.mirjam.getByTestId('week.act.plan')).toHaveCount(0);
    await shot('UJ-02.S102', 'MyWeek', w.mirjam);

    // The coach swaps a module in the confirmed plan: one notice, old and new.
    await lukas.goto(`/plan?student=${w.leo}&epoch=${w.epochId}`);
    await clickIfNarrow(lukas.getByTestId('plan.day').nth(1));
    await option(lukas, 2, 1, 'Malen').click();
    await expect(option(lukas, 2, 1, 'Malen')).toHaveAttribute('aria-checked', 'true');
    await expect(cell(lukas, 2, 1).locator('[aria-checked="true"]')).toHaveCount(1);
    await server.quiesce();
    expect(await mine()).toEqual([
      `Lukas Meier hat im bestätigten Plan von ${LEO.firstName} «Werken» durch «Malen» ersetzt.`,
      `Plan bestätigt: ${LEO.firstName}, Epoche 2.`,
    ]);
  });

  test('every change of the family is refused on such a level, and what she enrolled before stays @UJ-02.E101', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await enrolWorld(server, mail, newPage);
    const plans = PlanServiceDefinition;
    // Mirjam enrols Leo while she may.
    await withRpc(w.mirjam, server, (rpc) => enrolFor(rpc, w.leo, w.offerings.Werken));
    await withRpc(w.office, server, onlyCoach);
    const answers = await withRpc(w.mirjam, server, async (rpc) => {
      const said = (call: Promise<unknown>) =>
        call.then(
          () => 'answered',
          (e: { code?: GrpcStatus; message?: string }) => `${GrpcStatus[e.code ?? 0]} ${e.message ?? ''}`,
        );
      const { plan } = await firstValueFrom(
        rpc.transport.request(plans, plans.methods.getPlan, { studentId: w.leo, epochId: w.epochId }),
      );
      const ask = () => ({ idempotencyKey: crypto.randomUUID(), studentId: w.leo });
      const self = SelfModuleServiceDefinition;
      const rules = EnrolmentRuleServiceDefinition;
      const fields = { title: 'Vogelhaus', goals: '', commitments: '', workloadTenths: 10, weekday: 0, window: 0 };
      return {
        held: plan!.enrolments.map((e) => e.offeringId),
        enrol: await said(enrolFor(rpc, w.leo, w.offerings.Singen)),
        enrolNora: await said(enrolFor(rpc, w.nora, w.offerings.Singen)),
        withdraw: await said(
          firstValueFrom(
            rpc.transport.request(plans, plans.methods.withdraw, {
              ...ask(),
              enrolmentId: plan!.enrolments[0]!.id,
              sendRequest: false,
              requestReason: '',
              overrideReason: '',
            }),
          ),
        ),
        submit: await said(
          firstValueFrom(rpc.transport.request(plans, plans.methods.submitPlan, { ...ask(), epochId: w.epochId })),
        ),
        self: await said(
          firstValueFrom(
            rpc.transport.request(self, self.methods.proposeSelfModule, { ...ask(), epochId: w.epochId, fields }),
          ),
        ),
        rules: await said(firstValueFrom(rpc.transport.request(rules, rules.methods.listEnrolmentRules, {}))),
      };
    });
    const denied = 'PERMISSION_DENIED student';
    expect(answers).toEqual({
      held: [w.offerings.Werken],
      enrol: denied,
      enrolNora: denied,
      withdraw: denied,
      submit: denied,
      self: denied,
      rules: 'PERMISSION_DENIED permission denied',
    });
    // The page of a new self module has no form either.
    await w.mirjam.goto(`/plan/self-module?student=${w.leo}`);
    await expect(w.mirjam.getByTestId('plan.readonly')).toHaveText(COACH);
    await expect(w.mirjam.getByTestId('self.form')).toHaveCount(0);
    await shot('UJ-02.E101', 'SelfModule', w.mirjam);
    await w.mirjam.goto('/plan');
    await clickIfNarrow(w.mirjam.getByTestId('plan.day').nth(1));
    await expect(option(w.mirjam, 2, 1, 'Werken')).toHaveAttribute('aria-checked', 'true');
    await readOnly(w.mirjam);
    await shot('UJ-02.E101', 'Planner', w.mirjam);
  });
});

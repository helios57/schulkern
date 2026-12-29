import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { SelfModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/self_modules';
import { expect, test } from '../../fixtures';
import { option, showDay } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { NORA, coachWorld } from '../../fixtures/coach';
import { noticeTexts, tryOut } from '../../fixtures/decide';
import { loginStudents } from '../../fixtures/enrol-admin';
import { signIn, signInByLink } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { enrolAllFor, showEpoch2, studentIds, weekCell } from '../../fixtures/week';
import { outcome } from '../../fixtures/year-planning';

// UJ-02.E6: after the enrolment window (REQ-CUST-ACAD-008, feature epochs, boards OfferingInfo, Planner, Browse, SelfModule and
// MyWeek). Handarbeit (Tue W3, max. 10) has 8 confirmed students after the draw at 2026-10-09 18:00; one minute later Nora, her
// mother, who only reads, and the mother of Mael, who has no login, are told whom to ask, their calls are refused, and Nora's coach enrols her.

const plans = PlanServiceDefinition;
const selfModules = SelfModuleServiceDefinition;
const ruth = seed.roster.staff.find((s) => s.name === 'Ruth Ammann')!;
const sandra = seed.roster.guardians.find((g) => g.name === 'Sandra Wyss')!;
const ASK = 'Die Einschreibefrist ist vorbei. Für eine Änderung wende dich an den Coach.';

test.describe('UJ-02 after the enrolment window', () => {
  test('Nora, her mother and the mother of Mael read whom to ask, their calls are refused, nothing waits; Lukas enrols Nora in Handarbeit, 9 of 10 @UJ-02.E6 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const handarbeit = w.world.offerings['handarbeit']!;
    const mael = await withRpc(w.office, server, async (admin) => {
      // The window closes on Fri 09.10. at 18:00; eight other students asked for a place before.
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      const ids = await studentIds(admin);
      await enrolAllFor(
        admin,
        loginStudents()
          .filter((s) => s.name !== NORA.name)
          .slice(0, 8)
          .map((s) => [ids.get(s.name)!, handarbeit] as const),
      );
      return ids.get('Mael Wyss')!;
    });
    const sport = w.world.offerings['sport']!;
    await tryOut(w.nora, server, sport);
    await server.clock.set('2026-10-09T18:00:00+02:00');
    await server.quiesce();
    await server.clock.set('2026-10-09T18:01:00+02:00');
    await server.quiesce();
    const [teacher, mother] = await Promise.all([newPage(), newPage()]);
    await Promise.all([signIn(teacher, server, mail, ruth.email), signInByLink(mother, server, mail, sandra.email)]);
    await teacher.goto(`/modules/offering/${handarbeit}`);
    await expect(teacher.getByTestId('tm.places')).toHaveText('8 von 10');

    // Nora: every page says whom to ask, and none offers a pick, a trial or a self module.
    await w.nora.goto(`/plan/offerings/${handarbeit}`);
    await expect(w.nora.getByTestId('plan.closed')).toHaveText(ASK);
    for (const id of ['info.act', 'info.trial', 'info.warnings']) await expect(w.nora.getByTestId(id)).toHaveCount(0);
    await expect(w.nora.getByTestId('info.rules.none')).toHaveText('Für dieses Modul gibt es keine Regeln.');
    await shot('UJ-02.E6', 'OfferingInfo', w.nora);
    // Her trial is no longer hers to make definitive: the page names the coach, and she only takes it out.
    await w.nora.goto(`/plan/offerings/${sport}`);
    await expect(w.nora.getByTestId('info.state')).toHaveText('Schnuppern');
    await expect(w.nora.getByTestId('plan.closed')).toHaveText(ASK);
    await expect(w.nora.getByTestId('info.regular')).toHaveCount(0);
    await w.nora.getByTestId('info.trial.remove').click();
    await expect(w.nora.getByTestId('info.state')).toHaveCount(0);
    await expect(w.nora.getByTestId('info.trial')).toHaveCount(0);
    await w.nora.goto('/plan/search');
    await expect(w.nora.getByTestId('plan.closed')).toHaveText(ASK);
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.closed')).toHaveText(ASK);
    await expect(w.nora.getByTestId('plan.self.propose')).toHaveCount(0);
    await shot('UJ-02.E6', 'Planner', w.nora);
    await w.nora.goto('/plan/self-module');
    await expect(w.nora.getByTestId('plan.closed')).toHaveText(ASK);
    await expect(w.nora.getByTestId('self.form')).toHaveCount(0);
    await shot('UJ-02.E6', 'SelfModule', w.nora);
    // Nora's mother only reads, because Nora enrols herself: after the window that is not so any more, and all four pages say whom to ask.
    const mirjam = w.mirjam!;
    for (const [path, board] of [
      ['', 'Planner'],
      ['/search', 'Browse'],
      [`/offerings/${handarbeit}`, 'OfferingInfo'],
      ['/self-module', 'SelfModule'],
    ] as const) {
      await mirjam.goto(`/plan${path}?student=${w.studentIds.nora}`);
      await expect(mirjam.getByTestId('plan.closed'), board).toHaveText(ASK);
      await expect(mirjam.getByTestId('plan.readonly'), board).toHaveCount(0);
      await shot('UJ-02.E6', board, mirjam);
    }
    // Mael's mother reads the same.
    await mother.goto('/plan');
    await expect(mother.getByTestId('plan.closed')).toHaveText(ASK);
    await expect(mother.getByTestId('plan.self.propose')).toHaveCount(0);

    // Their own calls are refused, and nothing waits for a decision.
    const calls = (page: Page, studentId: string) =>
      withRpc(page, server, async (rpc) => [
        await outcome(
          firstValueFrom(
            rpc.transport.request(plans, plans.methods.enrol, {
              idempotencyKey: crypto.randomUUID(),
              studentId,
              offeringId: handarbeit,
              replaceEnrolmentId: '',
              studentNote: '',
              alternativeOfferingId: '',
              trial: false,
            }),
          ),
        ),
        await outcome(
          firstValueFrom(
            rpc.transport.request(selfModules, selfModules.methods.proposeSelfModule, {
              idempotencyKey: crypto.randomUUID(),
              studentId,
              epochId: w.world.epoch,
              fields: { title: 'Vogelhaus', goals: '', commitments: '', workloadTenths: 10, weekday: 0, window: 0 },
            }),
          ),
        ),
      ]);
    expect(await calls(w.nora, '')).toEqual(['9:enrolment_closed', '9:enrolment_closed']);
    expect(await calls(mother, mael)).toEqual(['9:enrolment_closed', '9:enrolment_closed']);
    await expect(teacher.getByTestId('decide.card')).toHaveCount(0);

    // Lukas enrols her as her coach: a place is free, so she is confirmed, 9 of 10; the teacher and her week follow live.
    await w.nora.goto('/');
    await showEpoch2(w.nora);
    await w.lukas.goto(`/plan?student=${w.studentIds.nora}&epoch=${w.world.epoch}`);
    await showDay(w.lukas, 2);
    const pick = option(w.lukas, 2, 3, 'Handarbeit');
    await pick.click();
    await expect(w.lukas.getByTestId('plan.sheet.warning')).toContainText('Einschreibefenster geschlossen');
    await w.lukas.getByTestId('plan.sheet.confirm').click();
    await expect(pick).toHaveAttribute('aria-checked', 'true');
    await expect(weekCell(w.nora, 2, 3).getByTestId('week.cell.title')).toHaveText('Handarbeit');
    await expect(weekCell(w.nora, 2, 3).getByTestId('week.cell.state')).toHaveCount(0);
    await expect(teacher.getByTestId('tm.places')).toHaveText('9 von 10');
    await shot('UJ-02.E6', 'MyWeek', w.nora);

    // Nora and her mother are told who did it.
    await server.quiesce();
    for (const page of [w.nora, w.mirjam!])
      expect(await noticeTexts(page)).toContainEqual(expect.stringMatching(/Lukas Meier.*Handarbeit/));

    // Once the epoch is over the page of an offering she did not choose says neither that everybody can enrol nor whom to ask.
    await server.clock.set('2026-12-28T09:00:00+01:00');
    await server.quiesce();
    const later = await newPage();
    await signIn(later, server, mail, NORA.email);
    await later.goto(`/plan/offerings/${w.world.offerings['geo2']!}`);
    await expect(later.getByTestId('info.rules.none')).toHaveText('Für dieses Modul gibt es keine Regeln.');
    for (const id of ['info.act', 'info.warnings', 'plan.closed', 'plan.readonly'])
      await expect(later.getByTestId(id)).toHaveCount(0);
    await shot('UJ-02.E6', 'OfferingInfo', later);
  });
});

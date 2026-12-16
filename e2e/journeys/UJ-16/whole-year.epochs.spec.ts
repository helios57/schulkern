import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { CoachServiceDefinition as coach } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { option, showDay } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/coach';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { noticeList } from '../../fixtures/unlock';
import {
  accept,
  danielEmail,
  enrolOnce,
  heldIn,
  noraGuardian,
  petraEmail,
  waitingFor,
  wholeYearWorld,
} from '../../fixtures/whole-year';
import { outcome, setDay, setYearPlanning } from '../../fixtures/year-planning';
import type { Page } from '@playwright/test';
import type { Server } from '../../fixtures/harness';
import type { Mail } from '../../fixtures/mail';
import type { RawRpc } from '../../fixtures/rpc';

// UJ-16.S38, E31: Lukas Meier, Nora's coach, removes her from the whole-year series Theater from Epoch 3 on, with a reason
// (slice 2D.23, feature epochs, board CoachPlans; REQ-CUST-ACAD-047, ADR-27). Nora enrolled on 2026-08-20 (UJ-15.S42), Lukas
// accepted her Epoch 1 entry and her Epoch 3 plan is confirmed; the day is 2027-01-12, Epoch 3 runs and Epoch 2 is over.

const plans = PlanServiceDefinition;
const REASON = 'Nora wechselt auf ihren Wunsch in die Holzwerkstatt.';

/** Nora's world on 2027-01-12: enrolled in the whole year, Epoch 1 accepted, the plan of Epoch 3 confirmed. */
async function world(server: Server, mail: Mail, page: Page, newPage: () => Promise<Page>) {
  await setDay(server, '2026-08-20');
  const office = await newPage();
  await useSession(office, 'karin');
  const made = await withRpc(office, server, async (admin) => {
    await setYearPlanning(admin, '2026-08-17');
    return wholeYearWorld(admin);
  });
  await noraAccepts(office, page, server, mail);
  await enrolOnce(page, server, made.theater[2]!);
  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  await accept(lukas, server, (await waitingFor(lukas, server))[0]!);
  // The coach confirms her plan of Epoch 3 (the workload below the target is her call).
  await withRpc(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(plans, plans.methods.submitPlan, {
        idempotencyKey: crypto.randomUUID(),
        studentId: '',
        epochId: made.epochs[3]!,
      }),
    ),
  );
  const studentId = await withRpc(
    page,
    server,
    async (rpc) =>
      (
        await firstValueFrom(
          rpc.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId: made.epochs[3]! }),
        )
      ).plan!.studentId,
  );
  await withRpc(lukas, server, async (rpc) => {
    await firstValueFrom(
      rpc.transport.request(coach, coach.methods.confirmPlan, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        epochId: made.epochs[3]!,
        overrideReason: 'Jahresplanung, der Rest folgt',
        note: '',
      }),
    );
  });
  await setDay(server, '2027-01-12');
  // The session of August has run out on the test clock: Nora signs in again.
  const nora = await newPage();
  await signInByLink(nora, server, mail, NORA.email);
  await server.quiesce();
  return { ...made, studentId, lukas, office, nora };
}

const remove = (studentId: string, offeringId: string, from: number, reason: string) => (rpc: RawRpc) =>
  outcome(
    firstValueFrom(
      rpc.transport.request(plans, plans.methods.removeFromSeries, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        offeringId,
        fromEpochNumber: from,
        onlyThisEpoch: false,
        reason,
      }),
    ),
  );

test.describe('UJ-16 the coach removes a student from a whole-year series', () => {
  test('on 2027-01-12 Lukas Meier removes Nora from Theater from Epoch 3 on: 3 is withdrawn, 4 and 5 removed, 1 and 2 stay, the plan stays confirmed, the family and Daniel Ryser are told, live @UJ-16.S38 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, page, newPage);
    // Daniel Ryser has the participant list of the Epoch 3 Theater offering open in his own context.
    const daniel = await newPage();
    await signIn(daniel, server, mail, danielEmail());
    await daniel.goto(`/modules/offering/${w.theater[3]!}`);
    await expect(daniel.getByTestId('tm.participant.name')).toHaveText([NORA.name]);
    // Her guardian and Daniel Ryser have the neutral email of a notice, once, besides what Nora reads in her list.
    await server.quiesce();
    const mails = async () => [(await mail.to(noraGuardian().email)).length, (await mail.to(danielEmail())).length];
    const mailsBefore = await mails();
    const before = { nora: await noticeList(w.nora), lukas: await noticeList(w.lukas) };
    // Nora has her Epoch 3 planner open in her own context.
    await w.nora.goto('/plan');
    await w.nora.getByTestId('plan.epoch').nth(2).click();
    await expect(w.nora.getByTestId('plan.epoch').nth(2)).toHaveAttribute('aria-pressed', 'true');
    await showDay(w.nora, 4);
    await expect(option(w.nora, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'true');

    await w.lukas.goto('/coachees');
    await w.lukas.getByTestId('coach.epoch').selectOption({ index: 2 });
    await w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await w.lukas.getByTestId('coach.series.open').first().click();
    await expect(w.lukas.getByTestId('coach.series.from').locator('option')).toHaveText([
      'ab Epoche 3',
      'ab Epoche 4',
      'ab Epoche 5',
    ]);
    await expect(w.lukas.getByTestId('coach.series.ending')).toHaveText('Endet: Epoche 3, 4, 5.');
    await expect(w.lukas.getByTestId('coach.series.staying')).toHaveText('Bleibt: Epoche 1, 2.');
    await w.lukas.getByTestId('coach.series.reason').fill(REASON);
    await shot('UJ-16.S38', 'CoachPlans', w.lukas);
    await w.lukas.getByTestId('coach.series.confirm').click();
    await expect(w.lukas.getByTestId('coach.series')).toHaveCount(0);

    // Epochs 1 and 2 stay, 3–5 are gone, and the plan of Epoch 3 stays confirmed.
    for (const n of [1, 2])
      expect((await heldIn(w.nora, server, w.epochs[n]!)).map((e) => e.offeringId)).toEqual([w.theater[n]]);
    for (const n of [3, 4, 5]) expect(await heldIn(w.nora, server, w.epochs[n]!)).toEqual([]);
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    // Nora's open planner and the participant list of Theater follow without a reload.
    await expect(option(w.nora, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'false');
    await expect(daniel.getByTestId('tm.participant')).toHaveCount(0);
    await expect(daniel.getByTestId('tm.participants.none')).toBeVisible();

    // Nora is told once, her guardian and Daniel Ryser each get one neutral email, Lukas, who did it, nothing.
    await server.quiesce();
    const text = `Lukas Meier hat ${NORA.firstName} ab Epoche 3 von «Theater» abgemeldet: ${REASON}`;
    const now = await noticeList(w.nora);
    expect(now.filter((t) => t === text)).toHaveLength(1);
    expect(now.length).toBe(before.nora.length + 1);
    expect(await mails()).toEqual(mailsBefore.map((n) => n + 1));
    expect(await noticeList(w.lukas)).toEqual(before.lukas);
    // Three audit rows with the reason.
    // Her session of the old day has run out on the test clock: the page signs in again by its refresh before the raw call.
    await w.office.goto('/overview');
    const trail = await withRpc(w.office, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
          from: undefined,
          to: undefined,
          actorUserId: '',
          actions: ['REMOVED_ON_BEHALF'],
          overridesOnly: false,
          pageToken: '',
          limit: 0,
        }),
      ),
    );
    expect(trail.entries.filter((e) => e.reason === REASON && e.before.startsWith('Theater'))).toHaveLength(3);
  });

  test('Petra Lang and Nora’s guardian are refused, no reason and an epoch that is over are refused; nothing changes and nobody is told @UJ-16.E31', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, page, newPage);
    const mother = await newPage();
    await signInByLink(mother, server, mail, noraGuardian().email);
    const petra = await newPage();
    await signIn(petra, server, mail, petraEmail());
    const before = { nora: await noticeList(w.nora), lukas: await noticeList(w.lukas) };
    const sent = (await mail.recipients()).length;

    expect(await withRpc(petra, server, remove(w.studentId, w.theater[3]!, 3, REASON))).toMatch(/^7:/);
    expect(await withRpc(mother, server, remove(w.studentId, w.theater[3]!, 3, REASON))).toMatch(/^7:/);

    // Lukas confirms without a reason: the panel asks for one.
    await w.lukas.goto('/coachees');
    await w.lukas.getByTestId('coach.epoch').selectOption({ index: 2 });
    await w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    await w.lukas.getByTestId('coach.series.open').first().click();
    await w.lukas.getByTestId('coach.series.confirm').click();
    await expect(w.lukas.getByTestId('coach.series.error')).toHaveText('Bitte eine Begründung angeben.');
    // The choice starts at Epoch 3; Epoch 2 is over and the raw call refuses it.
    await expect(w.lukas.getByTestId('coach.series.from').locator('option')).toHaveText([
      'ab Epoche 3',
      'ab Epoche 4',
      'ab Epoche 5',
    ]);
    await shot('UJ-16.E31', 'CoachPlans', w.lukas);
    expect(await withRpc(w.lukas, server, remove(w.studentId, w.theater[3]!, 2, REASON))).toBe('3:period');

    for (const n of [1, 2, 3, 4, 5])
      expect((await heldIn(w.nora, server, w.epochs[n]!)).map((e) => e.offeringId)).toEqual([w.theater[n]]);
    await server.quiesce();
    expect(await noticeList(w.nora)).toEqual(before.nora);
    expect(await noticeList(w.lukas)).toEqual(before.lukas);
    expect((await mail.recipients()).length).toBe(sent);
  });
});

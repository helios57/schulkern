import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { EnrolmentStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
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
  waitingFor,
  wholeYearWorld,
} from '../../fixtures/whole-year';
import { setDay, setYearPlanning } from '../../fixtures/year-planning';

// UJ-16.S39: Lukas Meier, Nora's coach, removes her from one epoch of the whole-year series Theater with a reason, for a camp
// (slice 2D.24, feature epochs, board CoachPlans; REQ-CUST-ACAD-047, ADR-27). Nora enrolled on 2026-08-20 (UJ-15.S42), Lukas
// accepted her Epoch 1 entry; the day is 2027-01-12, Epoch 3 runs and Epoch 4 has not started.

const REASON = 'Klassenlager in Epoche 4';

test.describe('UJ-16 the coach removes a student from one epoch of a whole-year series', () => {
  test('on 2027-01-12 Lukas Meier removes Nora from Epoch 4 of Theater only: it is REMOVED, the other four epochs stay, the family and Daniel Ryser are told, live @UJ-16.S39 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await setDay(server, '2026-08-20');
    const office = await newPage();
    await useSession(office, 'karin');
    const world = await withRpc(office, server, async (admin) => {
      await setYearPlanning(admin, '2026-08-17');
      return wholeYearWorld(admin);
    });
    await noraAccepts(office, page, server, mail);
    await enrolOnce(page, server, world.theater[2]!);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await accept(lukas, server, (await waitingFor(lukas, server))[0]!);
    await setDay(server, '2027-01-12');
    // The session of August has run out on the test clock: Nora, her mother and Daniel Ryser sign in again.
    const nora = await newPage();
    await signInByLink(nora, server, mail, NORA.email);
    const mother = await newPage();
    await signInByLink(mother, server, mail, noraGuardian().email);
    const daniel = await newPage();
    await signIn(daniel, server, mail, danielEmail());
    await server.quiesce();
    const mailsBefore = {
      [noraGuardian().email]: (await mail.to(noraGuardian().email)).length,
      [danielEmail()]: (await mail.to(danielEmail())).length,
    };
    const before = {
      nora: await noticeList(nora),
      mother: await noticeList(mother),
      daniel: await noticeList(daniel),
      lukas: await noticeList(lukas),
    };
    // Daniel Ryser has the participant list of the Epoch 4 Theater offering open in his own context.
    await daniel.goto(`/modules/offering/${world.theater[4]!}`);
    await expect(daniel.getByTestId('tm.participant.name')).toHaveText([NORA.name]);
    // Nora has her Epoch 4 planner open in her own context (Epochs 1 and 2 are over, so Epoch 4 is the second tab).
    await nora.goto('/plan');
    await nora.getByTestId('plan.epoch').nth(1).click();
    await expect(nora.getByTestId('plan.epoch').nth(1)).toHaveAttribute('aria-pressed', 'true');
    await showDay(nora, 4);
    await expect(option(nora, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'true');

    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.epoch').selectOption({ index: 3 });
    await lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    await lukas.getByTestId('coach.series.openOne').first().click();
    await expect(lukas.getByTestId('coach.series.from')).toHaveCount(0);
    await expect(lukas.getByTestId('coach.series.ending')).toHaveText('Endet: Epoche 4.');
    await expect(lukas.getByTestId('coach.series.staying')).toHaveText('Bleibt: Epoche 1, 2, 3, 5.');
    // Without a reason the panel asks for one.
    await lukas.getByTestId('coach.series.confirm').click();
    await expect(lukas.getByTestId('coach.series.error')).toHaveText('Bitte eine Begründung angeben.');
    await lukas.getByTestId('coach.series.reason').fill(REASON);
    await shot('UJ-16.S39', 'CoachPlans', lukas);
    await lukas.getByTestId('coach.series.confirm').click();
    await expect(lukas.getByTestId('coach.series')).toHaveCount(0);

    // Epoch 4 is gone, the other four stay; Nora's planner and the participant list of Theater follow without a reload.
    expect(await heldIn(nora, server, world.epochs[4]!)).toEqual([]);
    for (const n of [1, 2, 3, 5])
      expect((await heldIn(nora, server, world.epochs[n]!)).map((e) => [e.offeringId, e.status])).toEqual([
        [world.theater[n], EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED],
      ]);
    // The four others keep the mark *Nur für alle Epochen* (Epoch 3 and 5 in her planner, Epoch 1 and 2 are over).
    for (const tab of [0, 2]) {
      await nora.getByTestId('plan.epoch').nth(tab).click();
      await expect(nora.getByTestId('plan.epoch').nth(tab)).toHaveAttribute('aria-pressed', 'true');
      await showDay(nora, 4);
      await expect(option(nora, 4, 4, 'Theater').getByTestId('plan.option.whole')).toBeVisible();
    }
    await nora.getByTestId('plan.epoch').nth(1).click();
    await showDay(nora, 4);
    await expect(option(nora, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'false');
    await expect(daniel.getByTestId('tm.participant')).toHaveCount(0);
    await expect(daniel.getByTestId('tm.participants.none')).toBeVisible();

    // Nora, her mother and Daniel Ryser are told once; Lukas, who did it, is not.
    await server.quiesce();
    const text = `Lukas Meier hat ${NORA.firstName} für Epoche 4 von «Theater» abgemeldet: ${REASON}`;
    for (const [who, p] of [
      ['nora', nora],
      ['mother', mother],
      ['daniel', daniel],
    ] as const) {
      const now = await noticeList(p);
      expect(
        now.filter((t) => t === text),
        who,
      ).toHaveLength(1);
      expect(now.length, who).toBe(before[who].length + 1);
    }
    expect(await noticeList(lukas)).toEqual(before.lukas);
    // One audit row with the reason. The notice reaches the family by the neutral email, which names no child and no module
    // (the push text is the same topic).
    await office.goto('/overview');
    const trail = await withRpc(office, server, (rpc) =>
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
    expect(trail.entries.filter((e) => e.reason === REASON && e.before.startsWith('Theater'))).toHaveLength(1);
    for (const address of [noraGuardian().email, danielEmail()]) {
      const sent = await mail.to(address);
      expect(sent.length, address).toBe(mailsBefore[address]! + 1);
      const last = JSON.stringify(sent[0]!);
      for (const named of [NORA.firstName, NORA.name, 'Theater', REASON]) expect(last, address).not.toContain(named);
    }
  });
});

import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition, EnrolmentStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { option, showDay } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { NORA } from '../../fixtures/coach';
import { noraAccepts } from '../../fixtures/planner';
import type { RawRpc } from '../../fixtures/rpc';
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
import { outcome, setDay, setYearPlanning } from '../../fixtures/year-planning';

// UJ-15.S42, E30: Nora (UP-03) enrols in the whole-year series Theater with one action and cannot remove one epoch (slice 2D.23,
// feature epochs, boards Browse, OfferingInfo and Planner; REQ-CUST-ACAD-047, ADR-27).

const plans = PlanServiceDefinition;

/** The card of an offering in the search list, by its exact title. */
const card = (page: Page, title: string) =>
  page
    .getByTestId('browse.card')
    .filter({ has: page.getByTestId('browse.card.title').getByText(title, { exact: true }) });

const withdraw =
  (enrolmentId: string, studentId = '') =>
  (rpc: RawRpc) =>
    outcome(
      firstValueFrom(
        rpc.transport.request(plans, plans.methods.withdraw, {
          idempotencyKey: crypto.randomUUID(),
          studentId,
          enrolmentId,
          sendRequest: false,
          requestReason: '',
          overrideReason: '',
        }),
      ),
    );

test.describe('UJ-15 Nora enrols in a whole-year series', () => {
  test('on 2026-08-20 Nora enrols in Theater for the whole year: Epochs 2–5 are CONFIRMED, Epoch 1 waits as WINDOW_CLOSED for Lukas and Daniel; her planner has no way to remove an epoch @UJ-15.S42 @phone', async ({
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
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await server.quiesce();
    const daniel = await newPage();
    await signIn(daniel, server, mail, danielEmail());
    const noraBefore = await noticeList(page);

    // Epoch 2 from the search list: the page reads the mark and offers only the whole year.
    await page.goto('/plan/search');
    await page.getByTestId('plan.epoch').nth(1).click();
    await expect(page.getByTestId('plan.epoch').nth(1)).toHaveAttribute('aria-pressed', 'true');
    await expect(card(page, 'Theater').getByTestId('browse.card.series')).toHaveText(
      'Reihe: Epoche 1 – 5 · Nur für alle Epochen',
    );
    await shot('UJ-15.S42', 'Browse');
    await card(page, 'Theater').getByTestId('browse.card.info').click();
    await expect(page.getByTestId('info.series')).toHaveText('Reihe: Epoche 1 – 5 · Nur für alle Epochen');
    await expect(page.getByTestId('info.act')).toHaveCount(0);
    await expect(page.getByTestId('info.series.from')).toHaveCount(0);
    await expect(page.getByTestId('info.series.act')).toHaveText('Für das ganze Jahr einschreiben');
    await expect(page.getByTestId('info.series.whole.hint')).toHaveText(
      'Abmelden geht nur über den Coach oder die Lehrperson.',
    );
    await shot('UJ-15.S42', 'OfferingInfo');
    await page.getByTestId('info.series.act').click();
    await expect(page.getByTestId('info.series.done')).toHaveText('In 5 Epochen eingeschrieben: Epoche 1, 2, 3, 4, 5.');

    // Epochs 2–5 are CONFIRMED; Epoch 1, whose window has closed, waits with the warning.
    for (const n of [2, 3, 4, 5]) {
      expect((await heldIn(page, server, world.epochs[n]!)).map((e) => [e.offeringId, e.status, e.warnings])).toEqual([
        [world.theater[n], EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED, []],
      ]);
    }
    const first = await heldIn(page, server, world.epochs[1]!);
    expect(first.map((e) => [e.offeringId, e.status, e.warnings])).toEqual([
      [world.theater[1], EnrolmentStatus.ENROLMENT_STATUS_PENDING, ['WINDOW_CLOSED']],
    ]);

    // Lukas, her coach, and Daniel Ryser have it as waiting for a decision; Lukas accepts it.
    expect(await waitingFor(lukas, server)).toEqual([first[0]!.id]);
    expect(await waitingFor(daniel, server)).toEqual([first[0]!.id]);
    await lukas.goto('/');
    await expect(lukas.getByTestId('decide.state')).toHaveText('Wartet auf Entscheid');
    // Nobody else is told of her enrolment (the notice of Lukas's decision is the one thing she gets next).
    await server.quiesce();
    expect(await noticeList(page)).toEqual(noraBefore);
    await accept(lukas, server, first[0]!.id);
    expect((await heldIn(page, server, world.epochs[1]!))[0]!.status).toBe(EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED);

    // Her planner shows Theater in every epoch with the mark, and a tap does not remove it.
    await page.goto('/plan');
    for (const n of [0, 1, 2, 3, 4]) {
      await page.getByTestId('plan.epoch').nth(n).click();
      await expect(page.getByTestId('plan.epoch').nth(n)).toHaveAttribute('aria-pressed', 'true');
      await showDay(page, 4);
      const theater = option(page, 4, 4, 'Theater');
      await expect(theater.getByTestId('plan.option.series')).toHaveText('Reihe: Epoche 1 – 5 · Nur für alle Epochen');
      await expect(theater.getByTestId('plan.option.whole')).toHaveText(
        'Sprich mit deinem Coach oder der Lehrperson, wenn du aufhören möchtest.',
      );
    }
    await shot('UJ-15.S42', 'Planner');
    await option(page, 4, 4, 'Theater').click();
    await expect(option(page, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'true');
    expect((await heldIn(page, server, world.epochs[5]!)).length).toBe(1);
  });

  test('on 2027-01-11 Nora sees Theater without a way to stop; Withdraw by Nora, her guardian and her coach is series_whole_year, all five enrolments stay and nobody is told @UJ-15.E30', async ({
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
    await setDay(server, '2027-01-11', '08:00');
    // The sessions of August have run out on the test clock: Nora and her guardian sign in again.
    const nora = await newPage();
    await signInByLink(nora, server, mail, NORA.email);
    const mother = await newPage();
    await signInByLink(mother, server, mail, noraGuardian().email);
    const noraNotices = await noticeList(nora);
    const sent = (await mail.recipients()).length;
    const id = async (n: number) => (await heldIn(nora, server, world.epochs[n]!))[0]!.id;
    const [e3, e4, e5] = [await id(3), await id(4), await id(5)];

    // The planner of Epoch 3 and the Theater page: the mark, the hint, no way to remove.
    await nora.goto('/plan');
    await nora.getByTestId('plan.epoch').nth(2).click();
    await expect(nora.getByTestId('plan.epoch').nth(2)).toHaveAttribute('aria-pressed', 'true');
    await showDay(nora, 4);
    await expect(option(nora, 4, 4, 'Theater').getByTestId('plan.option.whole')).toHaveText(
      'Sprich mit deinem Coach oder der Lehrperson, wenn du aufhören möchtest.',
    );
    await shot('UJ-15.E30', 'Planner', nora);
    await nora.goto(`/plan/offerings/${world.theater[3]}`);
    await expect(nora.getByTestId('info.series')).toHaveText('Reihe: Epoche 1 – 5 · Nur für alle Epochen');
    await expect(nora.getByTestId('info.remove')).toHaveCount(0);
    await expect(nora.getByTestId('info.series.whole.stop')).toHaveText(
      'Sprich mit deinem Coach oder der Lehrperson, wenn du aufhören möchtest.',
    );
    await shot('UJ-15.E30', 'OfferingInfo', nora);

    // Raw Withdraw: Nora (Epoch 4), her guardian (Epoch 3) and her coach on her behalf (Epoch 5).
    const studentId = await withRpc(
      nora,
      server,
      async (rpc) =>
        (
          await firstValueFrom(
            rpc.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId: world.epochs[3]! }),
          )
        ).plan!.studentId,
    );
    expect(await withRpc(nora, server, withdraw(e4))).toBe('9:series_whole_year');
    expect(await withRpc(mother, server, withdraw(e3, studentId))).toBe('9:series_whole_year');
    expect(await withRpc(lukas, server, withdraw(e5, studentId))).toBe('9:series_whole_year');
    for (const n of [1, 2, 3, 4, 5]) {
      expect((await heldIn(nora, server, world.epochs[n]!)).map((e) => e.offeringId)).toEqual([world.theater[n]]);
    }
    await server.quiesce();
    expect(await noticeList(nora)).toEqual(noraNotices);
    expect((await mail.recipients()).length).toBe(sent);
  });
});

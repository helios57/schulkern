import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { EnrolmentStatus, PlanServiceDefinition, PlanState } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { option, showDay } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { useSession } from '../../fixtures/login';
import { noraAccepts, openOffering } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { noticeList } from '../../fixtures/unlock';
import { outcome, planOf, setDay, setYearPlanning, yearWorld } from '../../fixtures/year-planning';

// UJ-15.S40, E29: from the date *Einschreibung für das ganze Schuljahr ab* (17.08.2026, slice 2D.21, feature epochs, boards
// Planner and Browse; REQ-CUST-ACAD-045, ADR-27) Nora (UP-03) plans the later epochs with her coach Lukas Meier (UP-04): every
// epoch whose window has not closed takes enrolments, each with its own window, draw and plan.

const plans = PlanServiceDefinition;
const HINT = 'Dein Plan ist von deinem Coach bestätigt. Für eine Änderung wende dich an deinen Coach.';

/** The epoch choice of a page: the buttons of the epochs by number. */
const epochButton = (page: Page, n: number) => page.getByTestId('plan.epoch').nth(n - 1);

/** Chooses an epoch in the choice of the planner or the search list and waits until it is on the screen. */
async function choose(page: Page, n: number): Promise<void> {
  await epochButton(page, n).click();
  await expect(epochButton(page, n)).toHaveAttribute('aria-pressed', 'true');
}

test.describe('UJ-15 Nora plans the later epochs at the start of the school year', () => {
  test('on 2026-08-20 Nora picks Epoch 3 and Epoch 4: Holzwerkstatt III is REQUESTED until the draw of Epoch 3, Freies Schreiben is CONFIRMED at once, each epoch has its own draft plan; the search list offers the same choice; nobody is told @UJ-15.S40 @phone', async ({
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
      return yearWorld(admin);
    });
    await noraAccepts(office, page, server, mail);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const lukasBefore = await noticeList(lukas);
    const noraBefore = await noticeList(page);
    const sentBefore = (await mail.recipients()).length;

    // Lukas has the Epoch 3 list of his coachees open; it follows Nora's picks without a reload.
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.epoch').selectOption({ index: 2 });
    const noraRow = lukas
      .getByTestId('coach.row')
      .filter({ has: lukas.getByTestId('coach.row.name').getByText('Norah Keller', { exact: true }) });
    const stateBefore = await noraRow.getByTestId('coach.row.state').innerText();

    // The epoch choice: Epochs 2–5 open, Epoch 1 closed.
    await page.goto('/plan');
    await expect(page.getByTestId('plan.epoch.name')).toHaveText(['1', '2', '3', '4', '5'].map((n) => `Epoche ${n}`));
    await expect(page.getByTestId('plan.epoch.state')).toHaveText([
      'Fenster geschlossen',
      ...Array<string>(4).fill('Einschreibung offen'),
    ]);
    await shot('UJ-15.S40', 'Planner');

    // Epoch 3: Holzwerkstatt III (max. 12) waits for the draw of Epoch 3.
    await choose(page, 3);
    await expect(page.getByTestId('plan.over')).toContainText('Epoche 3');
    await showDay(page, 2);
    const holz = option(page, 2, 4, 'Holzwerkstatt III');
    await holz.click();
    await expect(holz).toHaveAttribute('aria-checked', 'true');
    await expect(holz.getByTestId('plan.option.chip')).toHaveText('Platz angefragt');
    await expect(noraRow.getByTestId('coach.row.state')).not.toHaveText(stateBefore);

    // Epoch 4: Freies Schreiben is confirmed at once.
    await choose(page, 4);
    await expect(page.getByTestId('plan.over')).toContainText('Epoche 4');
    await showDay(page, 2);
    const writing = option(page, 2, 2, 'Freies Schreiben');
    await writing.click();
    await expect(writing).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.ws')).toHaveText('1');

    const three = await planOf(page, server, world.epochs[3]!);
    const four = await planOf(page, server, world.epochs[4]!);
    expect(three.state).toBe(PlanState.PLAN_STATE_DRAFT);
    expect(four.state).toBe(PlanState.PLAN_STATE_DRAFT);
    expect(three.enrolments.map((e) => [e.offeringId, e.status, e.warnings])).toEqual([
      [world.holzwerkstatt, EnrolmentStatus.ENROLMENT_STATUS_REQUESTED, []],
    ]);
    expect(four.enrolments.map((e) => [e.offeringId, e.status, e.warnings])).toEqual([
      [world.schreiben, EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED, []],
    ]);

    // The offering page says when the place is drawn.
    await openOffering(page, world.holzwerkstatt);
    await expect(page.getByTestId('info.asked')).toHaveText(
      'Der Platz wird bei Schluss des Einschreibefensters von Epoche 3 verlost.',
    );

    // The search list offers the same choice.
    await page.goto('/plan/search');
    await expect(page.getByTestId('plan.epoch.state')).toHaveText([
      'Fenster geschlossen',
      ...Array<string>(4).fill('Einschreibung offen'),
    ]);
    await choose(page, 3);
    await expect(page.getByTestId('browse.over')).toContainText('Epoche 3');
    await expect(page.getByTestId('browse.ws')).toHaveText('4');
    await shot('UJ-15.S40', 'Browse');

    // Nobody is told.
    expect(await noticeList(lukas)).toEqual(lukasBefore);
    await server.quiesce();
    expect(await noticeList(page)).toEqual(noraBefore);
    expect((await mail.recipients()).length).toBe(sentBefore);
  });

  test('before the date Epoch 3 reads Einschreibung ab 18.08.2026 without an action; Schulgarten of Epoch 1 waits with WINDOW_CLOSED; Lukas confirms the Epoch 4 plan with Trotzdem bestätigen, which stops Nora there only @UJ-15.E29', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    // The students are enrolled from the first day of the school year, so Nora has her account on 2026-08-17.
    await setDay(server, '2026-08-17', '06:00');
    const office = await newPage();
    await useSession(office, 'karin');
    const world = await withRpc(office, server, async (admin) => {
      await setYearPlanning(admin, '2026-08-18');
      return yearWorld(admin);
    });
    await noraAccepts(office, page, server, mail);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');

    // 2026-08-17, a day before the date: Epoch 3 shows when it opens and offers nothing to pick.
    await page.goto('/plan');
    await expect(page.getByTestId('plan.epoch.state').nth(2)).toHaveText('Einschreibung ab 18.08.2026');
    await choose(page, 3);
    await expect(page.getByTestId('plan.pre')).toBeVisible();
    await showDay(page, 2);
    await expect(option(page, 2, 4, 'Holzwerkstatt III')).toHaveAttribute('aria-disabled', 'true');
    await shot('UJ-15.E29', 'Planner');
    await page.goto('/');
    const own = await rawRpc(page.request, server.url);
    try {
      expect(
        await outcome(
          firstValueFrom(
            own.transport.request(plans, plans.methods.enrol, {
              idempotencyKey: crypto.randomUUID(),
              studentId: '',
              offeringId: world.holzwerkstatt,
              replaceEnrolmentId: '',
              studentNote: '',
              alternativeOfferingId: '',
              trial: false,
            }),
          ),
        ),
      ).toBe('9:window_not_open');
    } finally {
      own.close();
    }

    // 2026-08-20: Schulgarten of Epoch 1 has its window closed, as without the year planning.
    await setDay(server, '2026-08-20');
    await page.goto('/');
    await openOffering(page, world.schulgarten);
    await expect(page.getByTestId('info.warning')).toHaveText(['Einschreibefenster geschlossen']);
    await page.getByTestId('info.act').click();
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(page.getByTestId('info.state')).toHaveText('Wartet auf Entscheid');
    const garden = await planOf(page, server, world.epochs[1]!);
    expect(garden.enrolments.map((e) => [e.status, e.warnings])).toEqual([
      [EnrolmentStatus.ENROLMENT_STATUS_PENDING, ['WINDOW_CLOSED']],
    ]);

    // Epoch 3 (a draft) and Epoch 4 (submitted to the coach).
    await page.goto('/plan');
    await choose(page, 3);
    await showDay(page, 2);
    await option(page, 2, 4, 'Holzwerkstatt III').click();
    await expect(option(page, 2, 4, 'Holzwerkstatt III')).toHaveAttribute('aria-checked', 'true');
    await choose(page, 4);
    await showDay(page, 2);
    await option(page, 2, 2, 'Freies Schreiben').click();
    await expect(option(page, 2, 2, 'Freies Schreiben')).toHaveAttribute('aria-checked', 'true');
    await page.getByTestId('plan.submit').click();
    await expect(page.getByTestId('plan.state')).toHaveText('Eingereicht');

    // Lukas confirms it below the minimum with a reason: the Ausnahme chip and one audit row.
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.epoch').selectOption({ index: 3 });
    const row = lukas
      .getByTestId('coach.row')
      .filter({ has: lukas.getByTestId('coach.row.name').getByText('Norah Keller', { exact: true }) });
    await row.click();
    await expect(lukas.getByTestId('coach.confirm')).toHaveText('Trotzdem bestätigen');
    await lukas.getByTestId('coach.reason').fill('Jahresplanung, Rest folgt');
    await lukas.getByTestId('coach.confirm').click();
    await expect(lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await expect(lukas.getByTestId('coach.detail.override')).toHaveText('Ausnahme');
    await shot('UJ-15.E29', 'CoachPlans', lukas);
    const rows = await withRpc(office, server, async (admin) =>
      (
        await firstValueFrom(
          admin.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
            from: undefined,
            to: undefined,
            actorUserId: '',
            actions: ['PLAN_CONFIRMED_OVERRIDE'],
            overridesOnly: true,
            pageToken: '',
            limit: 0,
          }),
        )
      ).entries.map((e) => ({ actor: e.actorName, reason: e.reason })),
    );
    expect(rows).toEqual([{ actor: 'Lukas Meier', reason: 'Jahresplanung, Rest folgt' }]);
    const lukasBefore = await noticeList(lukas);
    const noraBefore = await noticeList(page);

    // Epoch 4 is read-only for her with the hint; the raw removal is refused; Epoch 3, still a draft, stays open.
    await page.goto('/plan');
    await choose(page, 4);
    await expect(page.getByTestId('plan.confirmed.hint')).toHaveText(HINT);
    await showDay(page, 2);
    await expect(option(page, 2, 2, 'Freies Schreiben')).toHaveAttribute('aria-disabled', 'true');
    await shot('UJ-15.E29', 'Planner');
    const four = await planOf(page, server, world.epochs[4]!);
    const three = await planOf(page, server, world.epochs[3]!);
    const withdraw = async (enrolmentId: string) => {
      const rpc = await rawRpc(page.request, server.url);
      try {
        return await outcome(
          firstValueFrom(
            rpc.transport.request(plans, plans.methods.withdraw, {
              idempotencyKey: crypto.randomUUID(),
              studentId: '',
              enrolmentId,
              sendRequest: false,
              requestReason: '',
              overrideReason: '',
            }),
          ),
        );
      } finally {
        rpc.close();
      }
    };
    expect(await withdraw(four.enrolments[0]!.id)).toBe('9:plan_confirmed');
    await choose(page, 3);
    await showDay(page, 2);
    await expect(option(page, 2, 4, 'Holzwerkstatt III')).not.toHaveAttribute('aria-disabled', 'true');
    expect(await withdraw(three.enrolments[0]!.id)).toBe('OK');

    // Nobody is told of the refusal.
    expect(await noticeList(lukas)).toEqual(lukasBefore);
    expect(await noticeList(page)).toEqual(noraBefore);
  });
});

import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { NORA, JONAS, coachWorld, enrolUpTo, submit } from '../../fixtures/coach';
import { signInByLink } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-16.S2, S3, S4, E4: the coach's plans (slice 2C.1, feature epochs, board CoachPlans). Lukas Meier
// (UP-04) coaches Nora (19 WS, submitted, band 22–24) and Jonas Flury (14.5 WS, submitted); the day is
// the journey's, 2026-10-06. Nora, her mother and Lukas have a page each ("live").

/** The row of a coachee by name. */
const row = (page: Page, name: string) =>
  page.getByTestId('coach.row').filter({ has: page.getByTestId('coach.row.name').getByText(name, { exact: true }) });

/** *Alle Coachees*: the way back to the list on a phone, where the plan is a view of its own. */
async function backToList(page: Page): Promise<void> {
  const back = page.getByTestId('coach.back');
  if (await back.isVisible()) await back.click();
}

/** The notice texts a person's notification list shows. */
async function notices(page: Page): Promise<string[]> {
  await page.goto('/notifications');
  await expect(page.getByTestId('notifications.entry').first()).toBeVisible();
  return page.getByTestId('notifications.entry.what').allTextContents();
}

test.describe('UJ-16 the coach and the plans of her coachees', () => {
  test('the list shows state and workload against the band; Norah’s plan is a week with her hint and actions @UJ-16.S2 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    await w.lukas.goto('/coachees');
    await expect(w.lukas.getByTestId('coach.count.ok')).toHaveText('0 bestätigt');
    await expect(w.lukas.getByTestId('coach.count.sub')).toHaveText('2 eingereicht');
    await expect(w.lukas.getByTestId('coach.count.none')).toHaveText('8 ohne Plan');
    await expect(w.lukas.getByTestId('coach.row')).toHaveCount(10);
    await expect(row(w.lukas, NORA.name).getByTestId('coach.row.ws')).toHaveText('19 WS · Ziel 22–24');
    await expect(row(w.lukas, NORA.name).getByTestId('coach.row.state')).toHaveText('Eingereicht');
    await expect(row(w.lukas, JONAS.name).getByTestId('coach.row.ws')).toHaveText('14,5 WS · Ziel 16–18');
    await expect(row(w.lukas, JONAS.name).getByTestId('coach.row.low')).toHaveText('unter dem Minimum');
    await expect(row(w.lukas, NORA.name).getByTestId('coach.row.low')).toHaveCount(0);
    await shot('UJ-16.S2', 'CoachPlans', w.lukas);

    // Nora's detail: the week with her choices (the requested place marked), the figures, the hint with
    // her free windows and the three actions.
    await row(w.lukas, NORA.name).click();
    await expect(w.lukas.getByTestId('coach.detail.name')).toHaveText(NORA.name);
    await expect(w.lukas.getByTestId('coach.detail.ws')).toHaveText('19 WS · 13 Module');
    await expect(w.lukas.getByTestId('coach.hint.text')).toHaveText('19 Wochenstunden, 3 unter dem Ziel.');
    await expect(w.lukas.getByTestId('coach.hint.free')).toContainText('Freie Fenster:');
    await expect(w.lukas.getByTestId('coach.cell.title').filter({ hasText: 'Holzwerkstatt II' }).first()).toBeVisible();
    await expect(w.lukas.getByTestId('coach.cell.state').filter({ hasText: 'angefragt' })).toHaveCount(2);
    await expect(w.lukas.getByTestId('coach.confirm')).toHaveText('Plan bestätigen');
    await expect(w.lukas.getByTestId('coach.send')).toHaveText(`Zurückgeben an ${NORA.firstName}`);
    await expect(w.lukas.getByTestId('coach.enrol')).toHaveText(`Für ${NORA.firstName} einschreiben`);
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Eingereicht');
    await shot('UJ-16.S2', 'CoachPlans', w.lukas);

    // The list updates live when another coachee submits (Elin Bucher picks one module and submits).
    const elin = seed.roster.students.find((s) => s.name === 'Elin Bucher')!;
    const page = await newPage();
    await signInByLink(page, server, mail, elin.email);
    await enrolUpTo(page, server, [w.world.offerings['mathe']!], 15);
    await submit(page, server);
    await expect(w.lukas.getByTestId('coach.count.sub')).toHaveText('3 eingereicht');
    await expect(w.lukas.getByTestId('coach.count.none')).toHaveText('7 ohne Plan');
    await backToList(w.lukas);
  });

  test('the note sends the plan back as a draft; Nora sees it live, she and her mother get the notice @UJ-16.S3 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const mirjam = w.mirjam!;
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Eingereicht');
    await expect(w.nora.getByTestId('plan.ws')).toHaveText('19');

    await w.lukas.goto('/coachees');
    await row(w.lukas, NORA.name).click();
    const note = 'Magst du am Dienstag um 11:00 noch Lernzeit nehmen?';
    await w.lukas.getByTestId('coach.note').fill(note);
    await w.lukas.getByTestId('coach.send').click();
    await expect(w.lukas.getByTestId('coach.status')).toHaveText('Plan zurückgegeben.');
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Zurückgegeben');
    await shot('UJ-16.S3', 'CoachPlans', w.lukas);
    await backToList(w.lukas);
    await expect(row(w.lukas, NORA.name).getByTestId('coach.row.state')).toHaveText('Zurückgegeben');

    // Nora sees the note live in her planner, a draft she can change and submit again; nothing was removed.
    await expect(w.nora.getByTestId('plan.returned.text')).toHaveText(
      `Lukas Meier hat den Plan zurückgegeben: «${note}»`,
    );
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Entwurf · gespeichert');
    await expect(w.nora.getByTestId('plan.ws')).toHaveText('19');
    await shot('UJ-16.S3', 'Planner', w.nora);
    const noraNotices = await notices(w.nora);
    expect(noraNotices[0]).toBe(`Plan zurückgegeben: ${NORA.firstName}, Epoche 2. «${note}»`);
    expect((await notices(mirjam))[0]).toBe(`Plan zurückgegeben: ${NORA.firstName}, Epoche 2. «${note}»`);
    await w.nora.goto('/plan');
    await w.nora.getByTestId('plan.submit').click();
    await expect(w.nora.getByTestId('plan.returned')).toHaveCount(0);
  });

  test('the band 16–18 is saved on the plan; Nora’s meter and hint follow live, she and her mother get the notice @UJ-16.S4 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const mirjam = w.mirjam!;
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.target')).toHaveText('Ziel 22–24 · 13 Module');
    await expect(w.nora.getByTestId('plan.hint')).toHaveText('Noch 3 WS bis zu deinem Ziel. 1 Platz angefragt.');

    await w.lukas.goto('/coachees');
    await row(w.lukas, NORA.name).click();
    // The three choices are the school's bands.
    await expect(w.lukas.getByTestId('coach.band')).toHaveText(['16–18', '22–24', '28']);
    await expect(w.lukas.getByTestId('coach.band').nth(1)).toHaveAttribute('aria-pressed', 'true');
    await w.lukas.getByTestId('coach.band').first().click();
    await expect(w.lukas.getByTestId('coach.band').first()).toHaveAttribute('aria-pressed', 'true');
    await expect(w.lukas.getByTestId('coach.hint.text')).toHaveText('19 Wochenstunden: im Ziel 16–18.');
    await shot('UJ-16.S4', 'CoachPlans', w.lukas);

    // Nora's meter and hint follow live.
    await expect(w.nora.getByTestId('plan.target')).toHaveText('Ziel 16–18 · 13 Module');
    await expect(w.nora.getByTestId('plan.hint')).toHaveText('Ziel erreicht. 1 Platz angefragt.');
    await shot('UJ-16.S4', 'Planner', w.nora);
    expect((await notices(w.nora))[0]).toBe(`Ziel von ${NORA.firstName} ab Epoche 2: 22–24 → 16–18 WS.`);
    expect((await notices(mirjam))[0]).toBe(`Ziel von ${NORA.firstName} ab Epoche 2: 22–24 → 16–18 WS.`);
    await expect(w.nora.getByTestId('notifications.entry.by').first()).toContainText('Lukas Meier');
    // Her state stays: the plan is still submitted.
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Eingereicht');
  });

  test('a plan 1.5 WS below the minimum needs a reason; with it the plan is confirmed with the Ausnahme chip @UJ-16.E4', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    await w.lukas.goto('/coachees');
    await row(w.lukas, JONAS.name).click();
    await expect(w.lukas.getByTestId('coach.hint.text')).toHaveText(
      '14,5 Wochenstunden, 1,5 unter dem Minimum (16 WS).',
    );
    await expect(w.lukas.getByTestId('coach.confirm')).toHaveText('Trotzdem bestätigen');
    await w.lukas.getByTestId('coach.confirm').click();
    await expect(w.lukas.getByTestId('coach.reason.error')).toHaveText('Ohne Begründung bleibt der Plan eingereicht.');
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Eingereicht');
    await shot('UJ-16.E4', 'CoachPlans', w.lukas);

    await w.lukas.getByTestId('coach.reason').fill('schriftliche Vereinbarung mit den Eltern');
    await w.lukas.getByTestId('coach.confirm').click();
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await expect(w.lukas.getByTestId('coach.detail.override')).toHaveText('Ausnahme');
    await expect(row(w.lukas, JONAS.name).getByTestId('coach.row.override')).toHaveText('Ausnahme');
    await expect(w.lukas.getByTestId('coach.count.ok')).toHaveText('1 bestätigt');
    await shot('UJ-16.E4', 'CoachPlans', w.lukas);

    // One audit row for the school admin (rule, reason), and Jonas gets the notice.
    const rows = await withRpc(w.office, server, async (admin) =>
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
      ).entries.map((e) => ({
        actor: e.actorName,
        field: e.field,
        before: e.before,
        after: e.after,
        reason: e.reason,
      })),
    );
    expect(rows).toEqual([
      {
        actor: 'Lukas Meier',
        field: 'WORKLOAD_LOW',
        before: '14.5',
        after: '16',
        reason: 'schriftliche Vereinbarung mit den Eltern',
      },
    ]);
    const jonasNotices = await notices(w.jonas);
    expect(jonasNotices[0]).toBe(`Plan bestätigt: ${JONAS.firstName}, Epoche 2.`);
  });
});

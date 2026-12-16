import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { noticeTexts } from '../../fixtures/decide';
import { mailFor } from '../../fixtures/mail';
import { noraAccepts } from '../../fixtures/planner';
import { signInByLink, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { outcome, setDay, setYearPlanning, yearAudit, yearPlanningOf, yearWorld } from '../../fixtures/year-planning';
import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';

// UJ-17.S82, E63: the school admin (UP-09, Karin Tobler) sets the date *Einschreibung für das ganze Schuljahr ab* of
// 2026/27 (slice 2D.21, feature epochs, board Epochs; REQ-CUST-ACAD-045, ADR-27). Nora (UP-03) has a login and her mother
// Mirjam Keller (UP-01, mother of Leo and Nora) is a guardian with custody: each gets the one neutral notice at the date.

const NOTICE = 'Einschreibung für das ganze Schuljahr offen';
const HELP =
  'Ab diesem Tag kann man in jede Epoche einschreiben, deren Fenster noch nicht geschlossen ist; jede Epoche behält ihr Fenster für Ergänzungen.';
const LATE = 'Das Datum muss vor dem Schluss des letzten Einschreibefensters des Schuljahres liegen.';
const plans = PlanServiceDefinition;

/** The neutral emails a person got in a mail box of one server. */
const neutral = async (database: string, email: string) =>
  (await mailFor(database).to(email)).filter((m) => m.subject === `Neue Mitteilung von ${seed.school.name}`).length;

test.describe('UJ-17 the school year opens for enrolment', () => {
  test('Karin sets 17.08.2026 on 2026-08-10: the list says Jahresplanung ab 17.08.2026, one audit row, a second window follows, nobody is told; on 2026-08-17 Nora and her mother get the one notice, a move to 24.08.2026 tells nobody again @UJ-17.S82 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await setDay(server, '2026-08-10');
    await useSession(page, 'karin');
    const second = await newPage();
    await useSession(second, 'karin');
    await second.goto('/modules/epochs');
    await expect(second.getByTestId('epochs.row')).toHaveCount(seed.epochs.length);
    const sentBefore = (await mail.recipients()).length;

    // The field explains itself; the date is saved and shows in the list.
    await page.goto('/modules/epochs');
    await expect(page.getByTestId('epochs.row')).toHaveCount(seed.epochs.length);
    const windowsBefore = await page.getByTestId('epochs.row.enrolment').allTextContents();
    await expect(page.getByTestId('epochs.year.plan')).toContainText(HELP);
    await expect(page.getByTestId('epochs.year.plan.date')).toHaveValue('');
    await expect(page.getByTestId('epochs.year.plan.line')).toHaveCount(0);
    await page.getByTestId('epochs.year.plan.date').fill('17.08.2026');
    await page.getByTestId('epochs.year.plan.save').click();
    await expect(page.getByTestId('epochs.year.plan.status')).toContainText('Gespeichert um');
    await expect(page.getByTestId('epochs.year.plan.line')).toHaveText('Jahresplanung ab 17.08.2026');
    await expect(page.getByTestId('epochs.year.plan.clear')).toBeVisible();
    // Each epoch keeps its own window.
    await expect(page.getByTestId('epochs.row.enrolment')).toHaveText(windowsBefore);
    await shot('UJ-17.S82', 'Epochs');

    // The second window follows live.
    await expect(second.getByTestId('epochs.year.plan.line')).toHaveText('Jahresplanung ab 17.08.2026');
    await expect(second.getByTestId('epochs.year.plan.date')).toHaveValue('17.08.2026');

    // One audit row; nobody is told on 2026-08-10.
    expect(await withRpc(page, server, yearAudit)).toEqual([' → 2026-08-17']);
    await server.quiesce();
    expect((await mail.recipients()).length).toBe(sentBefore);
    // Her mother has an account already; on 2026-08-10 her list is empty.
    const mirjam = await newPage();
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    expect(await noticeList(mirjam)).toEqual([]);

    // Nora and her mother have their accounts from the first day of the school year on.
    await setDay(server, '2026-08-17', '06:00');
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);

    // The job runs at the first instant of the day (the clock stood at 06:00 when Nora accepted): both have the one neutral notice,
    // her mother one for both children.
    await setDay(server, '2026-08-17', '08:00');
    expect(await noticeTexts(nora)).toEqual([NOTICE]);
    expect(await noticeTexts(mirjam)).toEqual([NOTICE]);
    await server.quiesce();
    expect(await neutral(server.database, seed.people.mirjam.email)).toBe(1);
    await expect(mirjam.getByTestId('notifications.entry.what')).toHaveText([NOTICE]);

    // A move to 24.08.2026 sends nothing again.
    await page.goto('/modules/epochs');
    await page.getByTestId('epochs.year.plan.date').fill('24.08.2026');
    await page.getByTestId('epochs.year.plan.save').click();
    await expect(page.getByTestId('epochs.year.plan.line')).toHaveText('Jahresplanung ab 24.08.2026');
    await setDay(server, '2026-08-24', '01:00');
    expect(await noticeList(nora)).toEqual([NOTICE]);
    expect(await neutral(server.database, seed.people.mirjam.email)).toBe(1);
    expect(await withRpc(page, server, yearAudit)).toEqual([' → 2026-08-17', '2026-08-17 → 2026-08-24']);
  });

  test('a date after the close of the last window is INVALID_ARGUMENT year_planning_date, the secretary and the coach are PERMISSION_DENIED, clearing keeps Nora’s enrolments; nobody is told @UJ-17.E63', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await setDay(server, '2026-08-17');
    await useSession(page, 'karin');
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const nora = await newPage();
    const world = await withRpc(page, server, async (admin) => {
      await setYearPlanning(admin, '2026-08-17');
      return yearWorld(admin);
    });
    await noraAccepts(page, nora, server, mail);

    // 30.06.2027 lies after the close of the last window: refused, nothing saved.
    await page.goto('/modules/epochs');
    await page.getByTestId('epochs.year.plan.date').fill('30.06.2027');
    await page.getByTestId('epochs.year.plan.save').click();
    await expect(page.getByTestId('epochs.year.plan')).toContainText(LATE);
    await shot('UJ-17.E63', 'Epochs');
    await expect(page.getByTestId('epochs.year.plan.line')).toHaveText('Jahresplanung ab 17.08.2026');
    expect(await withRpc(page, server, yearPlanningOf)).toBe('2026-08-17');
    expect(await withRpc(page, server, (rpc) => outcome(setYearPlanning(rpc, '2027-06-30')))).toBe(
      '3:year_planning_date',
    );

    // The secretary and the coach are refused, also through the raw call.
    for (const other of [andrea, lukas]) {
      const rpc = await rawRpc(other.request, server.url);
      try {
        expect(await outcome(setYearPlanning(rpc, '2026-08-24'))).toMatch(/^7:/);
      } finally {
        rpc.close();
      }
    }
    expect(await withRpc(page, server, yearPlanningOf)).toBe('2026-08-17');

    // On 2026-08-20 Nora has enrolled; the school admin clears the date.
    await setDay(server, '2026-08-20');
    const holz = world.holzwerkstatt;
    const schreiben = world.schreiben;
    // Three days later her session has to be renewed, which the browser does when a page opens.
    await nora.goto('/');
    const own = await rawRpc(nora.request, server.url);
    try {
      for (const offeringId of [holz, schreiben]) {
        await firstValueFrom(
          own.transport.request(plans, plans.methods.enrol, {
            idempotencyKey: crypto.randomUUID(),
            studentId: '',
            offeringId,
            replaceEnrolmentId: '',
            studentNote: '',
            alternativeOfferingId: '',
            trial: false,
          }),
        );
      }
    } finally {
      own.close();
    }
    const lukasBefore = await noticeList(lukas);
    const noraBefore = await noticeList(nora);
    await page.goto('/modules/epochs');
    await page.getByTestId('epochs.year.plan.clear').click();
    await expect(page.getByTestId('epochs.year.plan.status')).toContainText('Datum entfernt um');
    await expect(page.getByTestId('epochs.year.plan.line')).toHaveCount(0);
    expect(await withRpc(page, server, yearAudit)).toEqual([' → 2026-08-17', '2026-08-17 → ']);
    // Epochs 2–5 take enrolments only from their windows again; her two enrolments stay.
    await nora.goto('/plan');
    const tags = nora.getByTestId('plan.epoch.state');
    await expect(tags).toHaveText([
      'Fenster geschlossen',
      ...seed.epochs.slice(1).map((e) => `Einschreibung ab ${e.enrolmentFirstDay.split('-').reverse().join('.')}`),
    ]);
    const kept = await rawRpc(nora.request, server.url);
    try {
      for (const [epochId, offeringId] of [
        [world.epochs[3]!, holz],
        [world.epochs[4]!, schreiben],
      ] as const) {
        const plan = (
          await firstValueFrom(kept.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId }))
        ).plan!;
        expect(plan.enrolments.map((e) => e.offeringId)).toEqual([offeringId]);
      }
    } finally {
      kept.close();
    }
    // Nobody is told of the setting, the move or the clearing.
    expect(await noticeList(lukas)).toEqual(lukasBefore);
    expect(await noticeList(nora)).toEqual(noraBefore);
  });
});

import { GrpcStatus } from 'nggorpc';
import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  COACHING_DAY,
  coachingWorld,
  deleteAppointment,
  listAppointments,
  noraHandarbeit,
  saveAppointment,
  weekly,
  windowOf,
} from '../../fixtures/coaching-appointments';
import { NORA } from '../../fixtures/coach';
import { gridId } from '../../fixtures/grids';
import { signIn, signInByLink, simonEmail, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { noraAccepts } from '../../fixtures/planner';
import { noticeList } from '../../fixtures/unlock';
import { newestAudit } from '../../fixtures/weekplans';

// UJ-16.S56, E46, E47: the coach enters a coaching appointment for one child (slice 2F.9d, feature epochs, boards CoachPlans, TeacherWeek
// and Notifications; REQ-CUST-ACAD-054, ADR-23, ADR-27). The settings are those of UJ-17.S90: *Standardraster* on with Tue and Thu W3
// marked, at most 2 per week and the parents told; *Mittelstufe Spielhausen* on without marks and with only the child told. Lukas Meier
// (UP-04) coaches Mael (no login, his mother Sandra) and Nora (UP-03, her mother Mirjam, UP-01); the day is 2026-10-06.

const SANDRA = 'sandra@example.ch';
const MIRJAM = 'mirjam@example.ch';

/** The row of a coachee by name. */
const row = (page: Page, name: string) =>
  page.getByTestId('coach.row').filter({ has: page.getByTestId('coach.row.name').getByText(name, { exact: true }) });

/** Lukas Meier's plan of a coachee, opened in *Coachees*. */
async function openPlan(lukas: Page, name: string): Promise<void> {
  await lukas.goto('/coachees');
  await row(lukas, name).click();
  await expect(lukas.getByTestId('coach.detail')).toBeVisible();
  await expect(lukas.getByTestId('coach.detail.name')).toHaveText(name);
}

const code = (call: Promise<unknown>) =>
  call.then(
    () => GrpcStatus.OK,
    (error: { code?: GrpcStatus }) => error.code,
  );

test.describe('UJ-16 coaching appointments of the coach', () => {
  test('Lukas enters a weekly coaching for Mael at an own time: the card without WS, on Start, nobody told, one audit row @UJ-16.S56 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(COACHING_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    await withRpc(page, server, (admin) => coachingWorld(admin, { settings: true }));
    await server.quiesce();
    const recipients = await mail.recipients();
    const auditBefore = await newestAudit(page);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await openPlan(lukas, 'Mael Wyss');
    const ws = await lukas.getByTestId('coach.detail.ws').textContent();
    await lukas.getByTestId('coaching.add').click();
    await expect(lukas.getByTestId('coaching.form')).toBeVisible();
    // Every window of Mael's grid, and an own time.
    await expect(lukas.getByTestId('coaching.form.window').locator('option').last()).toHaveText('Eigene Zeit');
    await lukas.getByTestId('coaching.form.weekday').selectOption({ label: 'Mittwoch' });
    await lukas.getByTestId('coaching.form.window').selectOption({ label: 'Eigene Zeit' });
    await lukas.getByTestId('coaching.form.start').fill('13:30');
    await lukas.getByTestId('coaching.form.end').fill('14:00');
    await lukas.getByTestId('coaching.form.repeat').selectOption({ label: 'wöchentlich' });
    await lukas.getByTestId('coaching.form.first').fill('2026-10-21');
    await lukas.getByTestId('coaching.form.note').fill('Zimmer 4');
    await shot('UJ-16.S56', 'CoachPlans', lukas);
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.form')).toHaveCount(0);

    await expect(lukas.getByTestId('coaching.item').first()).toContainText('Zimmer 4');
    await expect(lukas.getByTestId('coaching.card').first()).toHaveText(
      'Coaching · Lukas Meier · Mi 13:30–14:00 · Zimmer 4',
    );
    await expect(lukas.getByTestId('coach.detail.ws')).toHaveText(ws!);
    await shot('UJ-16.S56', 'CoachPlans', lukas);

    // Start: Coaching · Mael on Wednesdays 13:30–14:00 from 21.10. on.
    await lukas.goto('/');
    await expect(lukas.getByTestId('coaching.card').first()).toContainText('Coaching · Mael');
    await expect(lukas.getByTestId('coaching.card').first()).toContainText('13:30–14:00');
    await expect(lukas.getByTestId('coaching.card').first()).toContainText('ab 21.10.');
    await shot('UJ-16.S56', 'TeacherWeek', lukas);

    // The switch Eltern benachrichtigen is off in Mael's grid and he has no login: nobody is told.
    await server.quiesce();
    expect(await mail.recipients()).toEqual(recipients);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA);
    expect((await noticeList(sandra)).filter((t) => t.includes('Coaching'))).toEqual([]);
    await shot('UJ-16.S56', 'Notifications', sandra);
    expect(await mail.to(SANDRA)).toHaveLength(1); // the sign-in link only
    expect(await newestAudit(page)).not.toBe(auditBefore);
    expect(await newestAudit(page)).toContain('Coaching');
  });

  test('an appointment over an enrolment: the sheet Überschneidung, saved with a reason, both cards marked; Nora and her mother told @UJ-16.E46', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(COACHING_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    await withRpc(page, server, async (admin) => {
      const world = await coachingWorld(admin, { settings: true });
      await noraHandarbeit(admin, world);
    });
    await server.quiesce();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await openPlan(lukas, NORA.name);
    await lukas.getByTestId('coaching.add').click();
    await lukas.getByTestId('coaching.form.weekday').selectOption({ label: 'Dienstag' });
    await lukas.getByTestId('coaching.form.window').selectOption({ label: '11:00–12:00' });
    await lukas.getByTestId('coaching.form.repeat').selectOption({ label: 'wöchentlich' });
    await lukas.getByTestId('coaching.form.first').fill('2026-10-20');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.sheet')).toBeVisible();
    await expect(lukas.getByTestId('coaching.sheet.warning')).toHaveText([`${NORA.name}: Handarbeit (Di 11:00–12:00)`]);
    await shot('UJ-16.E46', 'CoachPlans', lukas);
    // Trotzdem speichern needs a reason.
    await lukas.getByTestId('coaching.sheet.confirm').click();
    await expect(lukas.getByTestId('coaching.sheet.reason.error')).toBeVisible();
    await lukas.getByTestId('coaching.sheet.reason').fill('Mit der Handarbeit abgesprochen');
    await lukas.getByTestId('coaching.sheet.confirm').click();
    await expect(lukas.getByTestId('coaching.sheet')).toHaveCount(0);
    await expect(lukas.getByTestId('coaching.item').first().getByTestId('coaching.item.override')).toBeVisible();
    await expect(lukas.getByTestId('coaching.card').first().getByTestId('coaching.card.overlap')).toBeVisible();
    await expect(lukas.getByTestId('coach.cell.overlap').first()).toBeVisible();
    await shot('UJ-16.E46', 'CoachPlans', lukas);

    // The audit row holds the reason; the enrolment is unchanged; Nora and her mother are told.
    expect(await newestAudit(page)).toContain('Mit der Handarbeit abgesprochen');
    await server.quiesce();
    const nora = await newPage();
    const mirjam = await newPage();
    await noraAccepts(page, nora, server, mail);
    await signInByLink(mirjam, server, mail, MIRJAM);
    const told = 'Neue Coaching-Zeit: Dienstag 11:00–12:00, ab 20.10.2026 (Lukas Meier).';
    expect(await noticeList(nora)).toContain(told);
    expect(await noticeList(mirjam)).toContain(told);
  });

  test('others change nothing: PERMISSION_DENIED for Simon, the secretary, Nora, her mother and a coach for a child that is not hers; teachers read @UJ-16.E47', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(COACHING_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const ids = await withRpc(page, server, async (admin) => {
      const world = await coachingWorld(admin, { settings: true });
      return {
        world,
        standard: await gridId(admin, seed.grids.defaultName),
        tue3: await windowOf(admin, 2, '11:00'),
      };
    });
    await server.quiesce();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const own = await rawRpc(lukas.request, server.url);
    let appointmentId: string;
    try {
      const saved = await saveAppointment(own, weekly(ids.world.nora, ids.standard, 2, ids.tue3, [2026, 10, 20]));
      appointmentId = saved.appointment!.id;
      // Ben is the coachee of Miriam Hofer.
      expect(await code(saveAppointment(own, weekly(ids.world.ben, ids.standard, 2, ids.tue3, [2026, 10, 20])))).toBe(
        GrpcStatus.PERMISSION_DENIED,
      );
    } finally {
      own.close();
    }
    await server.quiesce();
    const [simon, andrea, nora, mirjam] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await noraAccepts(page, nora, server, mail);
    await Promise.all([
      signIn(simon, server, mail, simonEmail()),
      useSession(andrea, 'andrea'),
      signInByLink(mirjam, server, mail, MIRJAM),
    ]);
    const counts = async () =>
      [await noticeList(nora), await noticeList(mirjam), await noticeList(lukas)].map((l) => l.length);
    const before = await counts();
    const audit = await newestAudit(page);

    // Simon opens Nora's plan: the card, no Coaching eintragen.
    await simon.goto('/');
    await simon.getByTestId('week.find.input').fill('Nora');
    await simon.getByTestId('week.find.hit').filter({ hasText: NORA.name }).click();
    await expect(simon.getByTestId('coaching.card').first()).toContainText('Coaching · Lukas Meier');
    await expect(simon.getByTestId('coaching.add')).toHaveCount(0);
    await shot('UJ-16.E47', 'CoachPlans', simon);

    const denied = async (who: Page, call: (rpc: Awaited<ReturnType<typeof rawRpc>>) => Promise<unknown>) => {
      const rpc = await rawRpc(who.request, server.url);
      try {
        return await code(call(rpc));
      } finally {
        rpc.close();
      }
    };
    const draft = weekly(ids.world.nora, ids.standard, 2, ids.tue3, [2026, 10, 27]);
    expect(await denied(simon, (r) => saveAppointment(r, draft))).toBe(GrpcStatus.PERMISSION_DENIED);
    expect(await denied(andrea, (r) => saveAppointment(r, draft))).toBe(GrpcStatus.PERMISSION_DENIED);
    expect(await denied(nora, (r) => deleteAppointment(r, appointmentId))).toBe(GrpcStatus.PERMISSION_DENIED);
    expect(await denied(mirjam, (r) => deleteAppointment(r, appointmentId))).toBe(GrpcStatus.PERMISSION_DENIED);
    const list = await withRpc(simon, server, (r) => listAppointments(r, ids.world.nora));
    expect(list.appointments).toHaveLength(1);

    // Nothing changed: no audit row, nobody told.
    await server.quiesce();
    expect(await counts()).toEqual(before);
    expect(await newestAudit(page)).toBe(audit);
  });
});

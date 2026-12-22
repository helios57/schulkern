import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { EnrolmentAdminServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/enrolments';
import { expect, test } from '../../fixtures';
import { askedForRobotik, windowCloses } from '../../fixtures/enrol-admin';
import { signIn, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { JOURNEY_DAY, enrolAll, searchWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moduleId, moveWindow, offer, setRules, studentId } from '../../fixtures/warnings';

// UJ-17.S38, S39, E40, S68: the office helps where places are short (slice 2B.6, feature epochs, boards
// OfferingDetail and Catalog). Robotik-Labor (max. 8) is drawn at the close of its window: 8 confirmed, 3 on
// the waitlist. Which of the eleven wait is the lottery's, so the tests read it from the pages.

/** The neutral emails a person got about a change (no child, no module). */
const notices = async (mail: Mail, email: string) =>
  (await mail.to(email)).filter((m) => m.subject === `Neue Mitteilung von ${seed.school.name}`);

test.describe('UJ-17 over the maximum and the waitlist', () => {
  test('Über das Maximum einschreiben: the warning, the reason, the Ausnahme chip, one audit row, the notices @UJ-17.S38', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { world, asked } = await askedForRobotik(page, newPage, server, mail, undefined, {
      byLink: true,
    });
    await windowCloses(server);
    await page.goto(`/modules/offerings/${world.offerings['robotik']!}`);

    // The second on the waitlist is picked; the panel warns that the offering is full.
    const wait = page.getByTestId('offeringDetail.waitlist.row');
    await expect(wait).toHaveCount(3);
    const name = (await wait.nth(1).getByTestId('offeringDetail.waitlist.name').innerText()).trim();
    const selina = asked.find((a) => a.student.name === name)!;
    const option = page.getByTestId('offeringDetail.who').locator('option').filter({ hasText: 'Warteliste, Platz 2' });
    await page.getByTestId('offeringDetail.who').selectOption((await option.getAttribute('value')) as string);
    await expect(page.getByTestId('offeringDetail.full')).toContainText('Das Angebot ist voll (8 / 8).');
    await expect(page.getByTestId('offeringDetail.full')).toContainText('3 auf der Warteliste.');
    await expect(page.getByTestId('offeringDetail.enrolOver')).toHaveText('Trotzdem einschreiben');

    // Without a reason nothing is saved.
    await page.getByTestId('offeringDetail.enrolOver').click();
    await expect(page.getByTestId('offeringDetail.reasonMissing')).toHaveText(
      'Ohne Begründung wird nicht eingeschrieben.',
    );
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(8);
    await shot('UJ-17.S38', 'OfferingDetail');

    // With the reason she is confirmed over the maximum (9 / 8, Ausnahme on the places and on her row) and
    // leaves the waitlist.
    await page.getByTestId('offeringDetail.reason').fill('Absprache mit Simon Hunziker');
    await page.getByTestId('offeringDetail.enrolOver').click();
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('9 / 8');
    await expect(page.getByTestId('offeringDetail.exception')).toBeVisible();
    const row = page.getByTestId('offeringDetail.participant').filter({ hasText: name });
    await expect(row.getByTestId('offeringDetail.participant.exception')).toHaveText('Ausnahme');
    await expect(row.getByTestId('offeringDetail.participant.by')).toHaveText('eingetragen von Karin Tobler');
    await expect(wait).toHaveCount(2);
    await expect(page.getByTestId('offeringDetail.waitlist').getByText(name)).toHaveCount(0);

    // One audit row, with the reason and the Override mark.
    await page.goto('/audit');
    const audit = page.getByTestId('audit.row').filter({ hasText: name });
    await expect(audit).toHaveCount(1);
    await expect(audit.getByTestId('audit.action.chip')).toHaveText('Ausnahme');
    await expect(audit.getByTestId('audit.reason')).toHaveText('Absprache mit Simon Hunziker');

    // Selina has the notice; her coach and the teacher Simon Hunziker got the neutral email.
    await selina.page.goto('/notifications');
    await expect(selina.page.getByTestId('notifications.entry.what')).toContainText([
      'Du bist über das Maximum in «Robotik-Labor» eingeschrieben worden.',
    ]);
    // The emails are jobs: the test reads them, and ends, only when the due jobs have run (nothing is still sending).
    await server.quiesce();
    const staff = (n: string) => seed.roster.staff.find((s) => s.name === n)!.email;
    for (const person of new Set([selina.student.coach, 'Simon Hunziker'])) {
      expect((await notices(mail, staff(person))).length, person).toBeGreaterThan(0);
    }
  });

  test('Auf die Warteliste: at the end of the list after the draw, marked by Karin Tobler, the family is told @UJ-17.S39', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { world, others } = await askedForRobotik(page, newPage, server, mail, undefined, {
      byLink: true,
    });
    // A student who did not ask has her planner open.
    const yara = others[0]!;
    const yaraPage = await newPage();
    await signIn(yaraPage, server, mail, yara.email);
    await yaraPage.goto('/plan');
    await expect(yaraPage.getByTestId('plan.grid')).toBeVisible();
    await windowCloses(server);

    await page.goto(`/modules/offerings/${world.offerings['robotik']!}`);
    await expect(page.getByTestId('offeringDetail.waitlist.row')).toHaveCount(3);
    const option = page.getByTestId('offeringDetail.who').locator('option').filter({ hasText: yara.name });
    await page.getByTestId('offeringDetail.who').selectOption((await option.getAttribute('value')) as string);
    await page.getByTestId('offeringDetail.addWaitlist').click();

    const last = page.getByTestId('offeringDetail.waitlist.row').nth(3);
    await expect(last.getByTestId('offeringDetail.waitlist.name')).toHaveText(yara.name);
    await expect(last.getByTestId('offeringDetail.waitlist.late')).toContainText('nach der Ziehung dazugekommen');
    await expect(last.getByTestId('offeringDetail.waitlist.by')).toContainText('eingetragen von Karin Tobler');
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(8);
    await shot('UJ-17.S39', 'OfferingDetail');

    // Yara sees Warteliste live, without a reload, and has the notice; her coach and the teacher got the email.
    const tuesday = yaraPage.locator('[data-e2e="plan.cell"][data-day="2"][data-window="4"]');
    const robotik = tuesday
      .getByTestId('plan.option')
      .filter({ has: yaraPage.getByTestId('plan.option.title').getByText('Robotik-Labor', { exact: true }) });
    await expect(robotik.getByTestId('plan.option.chip')).toHaveText('Warteliste');
    await yaraPage.goto('/notifications');
    await expect(yaraPage.getByTestId('notifications.entry.what')).toContainText([
      'Du bist auf die Warteliste von «Robotik-Labor» gesetzt worden.',
    ]);
    // The emails are jobs: the test reads them, and ends, only when the due jobs have run (nothing is still sending).
    await server.quiesce();
    const staff = (n: string) => seed.roster.staff.find((s) => s.name === n)!.email;
    for (const person of new Set([yara.coach, 'Simon Hunziker'])) {
      expect((await notices(mail, staff(person))).length, person).toBeGreaterThan(0);
    }
  });
});

test.describe('UJ-17 no waitlist while a place is free', () => {
  test('Kochen closed with free places: no Auf die Warteliste, the raw AddToWaitlist answers not_full and nothing changes @UJ-17.E40', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const rpc = await rawRpc(page.request, server.url);
    const enrolments = EnrolmentAdminServiceDefinition;
    try {
      const world = await searchWorld(rpc);
      // Saving the epoch queues the settling of its places for the close of the window (Fri 09.10., 18:00).
      await moveWindow(rpc, 2, '2026-09-28', '2026-10-09');
      await windowCloses(server);
      const kochen = world.offerings['kochen']!;
      const before = await mail.recipients();

      // The panel says why there is no waitlist and offers none.
      await page.goto(`/modules/offerings/${kochen}`);
      await expect(page.getByTestId('offeringDetail.notFull')).toHaveText('Es sind noch Plätze frei (0 / 8).');
      await expect(page.getByTestId('offeringDetail.addWaitlist')).toHaveCount(0);
      await expect(page.getByTestId('offeringDetail.waitlistEmpty')).toBeVisible();
      await shot('UJ-17.E40', 'OfferingDetail');

      // The raw call is refused with the reason, and nothing changes.
      const yara = await studentId(rpc, 'Yara Sommer');
      const refusal = await firstValueFrom(
        rpc.transport.request(enrolments, enrolments.methods.addToWaitlist, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: kochen,
          studentId: yara,
        }),
      ).then(
        () => 'OK',
        (error: { code?: number; message?: string }) => `${error.code}:${error.message}`,
      );
      expect(refusal).toBe(`${GrpcStatus.FAILED_PRECONDITION}:not_full`);
      const roster = await firstValueFrom(
        rpc.transport.request(enrolments, enrolments.methods.getOfferingEnrolments, { offeringId: kochen }),
      );
      expect(roster.waitlist).toHaveLength(0);
      expect(roster.participants).toHaveLength(0);
      await page.reload();
      await expect(page.getByTestId('offeringDetail.waitlistEmpty')).toBeVisible();
      await server.quiesce();
      expect(await mail.recipients()).toEqual(before);
    } finally {
      rpc.close();
    }
  });
});

test.describe('UJ-17 the catalog after requests', () => {
  test('rules chip, enrolled and requested, Ziehung nötig and Unter Mindestgrösse @UJ-17.S68', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    let toepfern = '';
    const { world, others } = await askedForRobotik(page, newPage, server, mail, async (admin, w) => {
      // Robotik-Labor: the rule ab OS 8 (HarmoS 9–11); Töpfern (Tue W4) wants at least 6.
      await setRules(admin, await moduleId(admin, 'Robotik-Labor'), [{ grade: [9, 11] }]);
      toepfern = await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', {
        epochId: w.epoch,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 4,
        minParticipants: 6,
      });
    });
    for (const student of others.slice(0, 3)) {
      const studentPage = await newPage();
      await signIn(studentPage, server, mail, student.email);
      await enrolAll(studentPage, server, [toepfern]);
    }

    await page.goto(`/modules/catalog?epoch=${world.epoch}`);
    const robotik = page.getByTestId('catalog.row').filter({ hasText: 'Robotik-Labor' });
    await expect(robotik.getByTestId('catalog.row.rules')).toHaveText('1 Regel');
    await expect(robotik.getByTestId('catalog.row.enrolled')).toHaveText('11 angefragt');
    await expect(robotik.getByTestId('catalog.row.places')).toHaveText('max. 8');
    await expect(robotik.getByTestId('catalog.row.hint')).toHaveText('Ziehung nötig');
    const pottery = page.getByTestId('catalog.row').filter({ hasText: 'Töpfern' });
    await expect(pottery.getByTestId('catalog.row.enrolled')).toHaveText('3');
    await expect(pottery.getByTestId('catalog.row.places')).toHaveText('min. 6');
    await expect(pottery.getByTestId('catalog.row.hint')).toHaveText('Unter Mindestgrösse');
    await shot('UJ-17.S68', 'Catalog');
  });
});

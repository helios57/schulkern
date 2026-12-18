import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import type { Server } from '../../fixtures/harness';
import { guardian } from '../../fixtures/behalf';
import { NORA, coachWorld } from '../../fixtures/coach';
import { loginStudents, windowCloses } from '../../fixtures/enrol-admin';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { clickIfNarrow } from '../../fixtures/viewport';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { enrolAllFor, enrolFor, studentIds } from '../../fixtures/week';

const catalog = CatalogServiceDefinition;

// UJ-14.E12 and E13: Lukas Meier (UP-04) changes his released Holzwerkstatt II (feature epochs, boards
// Modules, OfferingEdit, Planner, CoachPlans, AuditTrail and TeacherModule). The day is the journey's,
// 2026-10-06. E12 uses the coach's world (Nora and Jonas hold it, Nora also Theater on Thursday) and nine
// younger students the office enrols; E13 has 11 students confirmed after the draw.

/** Opens the change form of a released offering of Lukas's from its address (after the window of Epoch 2 the cards of Modules offer Epoch 3). */
async function openChange(page: Page, server: Server, offeringId: string): Promise<void> {
  const offering = await withRpc(page, server, (rpc) =>
    firstValueFrom(rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId })),
  );
  await page.goto(`/modules/${offering.offering!.moduleId}/offer?offering=${offeringId}`);
  await page.getByTestId('offeringEdit.reopen').click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Angebot ändern');
}

test.describe('UJ-14 a released offering is changed', () => {
  test('Holzwerkstatt II moves from Tue to Thu with a message: the effect before, 11 families and coaches told, one clash, one audit row @UJ-14.E12', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const holzId = w.world.offerings['holz']!;
    // Nine younger students (coach Miriam Hofer) are enrolled on their behalf: with Nora and Jonas 11 enrolments.
    // Daniela, the guardian of the first, signs in before she is told anything: a notice must not disturb her link.
    const younger = seed.roster.students.filter((s) => s.coach === 'Miriam Hofer').slice(0, 9);
    const ben = younger[0]!;
    const daniela = await newPage();
    await signInByLink(daniela, server, mail, guardian(`Daniela ${ben.lastName}`).email);
    const rpc = await rawRpc(w.office.request, server.url);
    try {
      const ids = await studentIds(rpc);
      for (const s of younger) await enrolFor(rpc, ids.get(s.name)!, holzId);
    } finally {
      rpc.close();
    }
    await server.quiesce();

    // The form names the effect before anything is saved; nobody is asked for a reason.
    await openChange(w.lukas, server, holzId);
    const effect = w.lukas.getByTestId('offeringEdit.effect.text');
    await expect(effect).toContainText('11 Einschreibungen. Bisher Di 13:30–15:45');
    await w.lukas.getByTestId('offeringEdit.cell.4.4').click();
    await expect(w.lukas.getByTestId('offeringEdit.slot')).toContainText('Do 13:30–15:45');
    await expect(effect).toHaveText(
      '11 Einschreibungen: Alle werden informiert. 1 Plan hat dann ein doppelt belegtes Zeitfenster.',
    );
    await expect(w.lukas.getByTestId('offeringEdit.capacity')).toHaveCount(0);
    const message = 'Der Werkraum ist am Dienstag besetzt.';
    await w.lukas.getByTestId('offeringEdit.message').fill(message);
    await shot('UJ-14.E12', 'OfferingEdit', w.lukas);
    await w.lukas.getByTestId('offeringEdit.saveChange').click();
    await expect(w.lukas.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');
    await expect(w.lukas.getByTestId('offeringEdit.informed')).toContainText('11 Einschreibungen');

    // The offering is on Thursday; the card of Modules shows it.
    await w.lukas.goto('/modules');
    const card = w.lukas
      .getByTestId('modules.card')
      .filter({ has: w.lukas.getByTestId('modules.card.title').getByText('Holzwerkstatt II', { exact: true }) });
    await expect(card.getByTestId('modules.card.time')).toContainText('Do 13:30–15:45');
    await shot('UJ-14.E12', 'Modules', w.lukas);

    // The student, her mother, the guardian of a younger student each got one notice with old and new time and the message.
    const text = `«Holzwerkstatt II» wurde geändert: Zeit Di 13:30–15:45 → Do 13:30–15:45 «${message}»`;
    const told = (p: Page) => p.getByTestId('notifications.entry.what').filter({ hasText: 'wurde geändert' });
    for (const p of [w.nora, w.mirjam!, daniela]) await p.goto('/notifications');
    for (const p of [w.nora, w.mirjam!, daniela]) await expect(told(p)).toHaveText([text]);
    await expect(
      w.nora
        .getByTestId('notifications.entry')
        .filter({ hasText: 'wurde geändert' })
        .getByTestId('notifications.entry.by'),
    ).toContainText('Lukas Meier');
    // The coach of the younger students (Miriam Hofer) and the families get the neutral email once; Lukas, who acted, none.
    await server.quiesce();
    const planChanged = async (email: string) => (await mail.to(email)).filter((m) => m.text.includes('Plan geändert'));
    for (const email of [NORA.email, seed.people.mirjam.email, guardian(`Daniela ${ben.lastName}`).email]) {
      expect(await planChanged(email), email).toHaveLength(1);
    }
    const hofer = seed.roster.staff.find((s) => s.name === 'Miriam Hofer')!;
    expect(await planChanged(hofer.email)).toHaveLength(1);
    expect(await planChanged(seed.people.lukas.email)).toHaveLength(0);

    // Nora keeps both enrolments; both are marked in her plan, and her coach's list names the clash.
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.option.doubled')).toHaveText([
      'Zeitfenster doppelt belegt: Theater',
      'Zeitfenster doppelt belegt: Holzwerkstatt II',
    ]);
    await shot('UJ-14.E12', 'Planner', w.nora);
    await w.lukas.goto('/coachees');
    await w.lukas
      .getByTestId('coach.row')
      .filter({ has: w.lukas.getByTestId('coach.row.name').getByText(NORA.name, { exact: true }) })
      .click();
    const doubled = w.lukas.getByTestId('coach.cell.doubled');
    // Both windows of the two-window offering hold both choices: two slots in each of W4 and W5.
    await expect(doubled).toHaveCount(4);
    await expect(doubled.filter({ hasText: 'Zeitfenster doppelt belegt: Theater' })).toHaveCount(2);
    await expect(doubled.filter({ hasText: 'Zeitfenster doppelt belegt: Holzwerkstatt II' })).toHaveCount(2);
    await shot('UJ-14.E12', 'CoachPlans', w.lukas);

    // One audit row: who changed what, before and after.
    await w.office.goto('/audit');
    const rows = w.office.getByTestId('audit.row').filter({ hasText: '«Holzwerkstatt II» geändert' });
    await expect(rows).toHaveCount(1);
    await expect(rows.getByTestId('audit.actor')).toHaveText('Lukas Meier');
    await expect(rows.getByTestId('audit.action.chip')).toHaveText('Angebot');
    await expect(rows.getByTestId('audit.change')).toHaveText(
      '«Holzwerkstatt II» geändert: Zeit Di 13:30–15:45 → Zeit Do 13:30–15:45',
    );
    await shot('UJ-14.E12', 'AuditTrail', w.office);
  });

  test('the maximum of Holzwerkstatt II goes from 12 to 6 with 11 confirmed: a warning, a reason, 11 / 6 with the Ausnahme chip, nobody told @UJ-14.E13', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    let holzId: string;
    try {
      const world = await plannerWorld(admin);
      holzId = world.offerings['holz']!;
      // The window of Epoch 2 closes on 09.10. at 18:00; the 11 requests fit the 12 places and are confirmed.
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      const ids = await studentIds(admin);
      await enrolAllFor(
        admin,
        loginStudents()
          .slice(0, 11)
          .map((s) => [ids.get(s.name)!, holzId] as const),
      );
    } finally {
      admin.close();
    }
    await windowCloses(server);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(`/modules/offering/${holzId}`);
    await expect(lukas.getByTestId('tm.places')).toHaveText('11 von 12');
    await server.quiesce();
    const sent = await mail.recipients();

    await openChange(lukas, server, holzId);
    await lukas.getByTestId('offeringEdit.max').fill('6');
    await expect(lukas.getByTestId('offeringEdit.capacity.text')).toHaveText(
      '11 sind schon bestätigt. Niemand verliert den Platz.',
    );
    await expect(lukas.getByTestId('offeringEdit.saveChange')).toHaveText('Trotzdem speichern');
    // Without a reason nothing is saved.
    await lukas.getByTestId('offeringEdit.saveChange').click();
    await expect(lukas.getByTestId('offeringEdit.capacity')).toContainText('Ohne Begründung wird nicht gespeichert.');
    await expect(lukas.getByTestId('offeringEdit.capacity.reason')).toHaveAttribute('aria-invalid', 'true');
    await expect(lukas.getByTestId('offeringEdit.status')).toHaveText('Beim Speichern gilt die Änderung sofort.');
    await expect(lukas.getByTestId('offeringEdit.saveChange')).toHaveText('Trotzdem speichern');
    await shot('UJ-14.E13', 'OfferingEdit', lukas);
    await lukas.goto(`/modules/offering/${holzId}`);
    await expect(lukas.getByTestId('tm.places')).toHaveText('11 von 12');
    await expect(lukas.getByTestId('tm.override')).toHaveCount(0);

    await openChange(lukas, server, holzId);
    await lukas.getByTestId('offeringEdit.max').fill('6');
    await lukas.getByTestId('offeringEdit.capacity.reason').fill('Nur sechs Hobelbänke');
    await lukas.getByTestId('offeringEdit.saveChange').click();
    await expect(lukas.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');
    await expect(lukas.getByTestId('offeringEdit.override')).toHaveText('Ausnahme');
    await expect(lukas.getByTestId('offeringEdit.capacity')).toHaveCount(0);

    // 11 / 6 with the chip; all 11 keep their place.
    await lukas.goto(`/modules/offering/${holzId}`);
    await expect(lukas.getByTestId('tm.places')).toHaveText('11 / 6');
    await expect(lukas.getByTestId('tm.override')).toHaveText('Ausnahme');
    // All 11 stay confirmed (the list of participants holds only confirmed students, nobody is asking or waiting).
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(11);
    await expect(lukas.getByTestId('tm.asking')).toHaveCount(0);
    await shot('UJ-14.E13', 'TeacherModule', lukas);

    // One audit row with the reason and the Override mark; nobody is notified.
    await page.goto('/audit');
    const rows = page.getByTestId('audit.row').filter({ hasText: '«Holzwerkstatt II» geändert' });
    await expect(rows).toHaveCount(1);
    await expect(rows.getByTestId('audit.action.chip')).toHaveText('Ausnahme');
    await expect(rows.getByTestId('audit.reason')).toHaveText('Nur sechs Hobelbänke');
    await expect(rows.getByTestId('audit.change')).toHaveText(
      '«Holzwerkstatt II» geändert: Höchstens 12 → Höchstens 6',
    );
    await server.quiesce();
    expect(await mail.recipients()).toEqual(sent);

    // A new request goes to the waitlist.
    const twelfth = loginStudents()[11]!;
    const status = await withRpc(page, server, async (admin) =>
      enrolFor(admin, (await studentIds(admin)).get(twelfth.name)!, holzId),
    );
    expect(status).toBe(4); // WAITLISTED
    await lukas.goto(`/modules/offering/${holzId}`);
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(11);
    await expect(lukas.getByTestId('tm.asking')).toHaveText(new RegExp(`${twelfth.name}.*Warteliste`));

    // Nobody was told of the new maximum in the portal either: an enrolled student, her guardian and her coach
    // have no notice of a change of Holzwerkstatt II.
    const first = loginStudents()[0]!;
    const parent = seed.roster.guardians.find(
      (g) => g.status === 'ACTIVE' && g.children.split(', ').includes(first.name),
    )!;
    const coach = seed.roster.staff.find((s) => s.name === first.coach)!;
    for (const email of [first.email, parent.email, coach.email]) {
      const reader = await newPage();
      if (email === seed.people.lukas.email) await useSession(reader, 'lukas');
      else await signIn(reader, server, mail, email);
      await reader.goto('/notifications');
      await expect(
        reader.getByTestId('notifications.entry').or(reader.getByTestId('notifications.empty')).first(),
      ).toBeVisible();
      await expect(
        reader.getByTestId('notifications.entry.what').filter({ hasText: '«Holzwerkstatt II» wurde geändert' }),
        email,
      ).toHaveCount(0);
    }
  });
  test('Lukas Meier cancels Holzwerkstatt II with 11 enrolments: it goes to Karin Tobler as a request with his reason, nothing is cancelled until she approves; then 11 families and coaches are told and he sees it live @UJ-14.E4 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    let holzId: string;
    try {
      holzId = (await plannerWorld(admin)).offerings['holz']!;
      // The window of Epoch 2 closes on 09.10. at 18:00; the 11 requests fit the 12 places and are confirmed.
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      const ids = await studentIds(admin);
      await enrolAllFor(
        admin,
        loginStudents()
          .slice(0, 11)
          .map((s) => [ids.get(s.name)!, holzId] as const),
      );
    } finally {
      admin.close();
    }
    await windowCloses(server);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(`/modules/offering/${holzId}`);
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(11);
    await server.quiesce();

    // The cancel form of an offering with enrolments is the request: the reason is asked for, nothing is cancelled.
    await openChange(lukas, server, holzId);
    await lukas.getByTestId('offeringEdit.cancelOffering.open').click();
    await expect(lukas.getByTestId('cancel.requestInfo')).toHaveText(
      'Mit Einschreibungen sagt die Schulleitung ab. Deine Absage geht als Anfrage an die Schulleitung.',
    );
    await expect(lukas.getByTestId('cancel.confirm')).toHaveText('Anfrage senden');
    await lukas.getByTestId('cancel.confirm').click();
    await expect(lukas.getByTestId('cancel.reasonMissing')).toBeVisible();
    await expect(lukas.getByTestId('cancel.requested')).toHaveCount(0);
    await shot('UJ-14.E4', 'OfferingEdit', lukas);
    const reason = 'Der Werkraum wird umgebaut';
    await lukas.getByTestId('cancel.reason').fill(reason);
    await lukas.getByTestId('cancel.confirm').click();
    await expect(lukas.getByTestId('cancel.requested')).toContainText('Die Anfrage geht an die Schulleitung.');
    await lukas.goto('/modules');
    await shot('UJ-14.E4', 'Modules', lukas);
    await lukas.goto(`/modules/offering/${holzId}`);
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(11);

    // Karin Tobler finds the request with his reason, the effect and the warning; the offering is unchanged.
    await page.goto('/requests');
    const row = page.getByTestId('requests.row').filter({ hasText: 'Holzwerkstatt II' });
    await expect(row.getByTestId('requests.row.what')).toHaveText(
      'Lukas Meier möchte «Holzwerkstatt II» mit Einschreibungen absagen.',
    );
    await expect(row.getByTestId('requests.row.warning')).toHaveText(['Das Angebot hat Einschreibungen']);
    await expect(row.getByTestId('requests.row.owner')).toHaveText('Schuladmin');
    await row.click();
    await expect(page.getByTestId('request.asked')).toHaveText(`Begründung der Anfrage: «${reason}»`);
    await expect(page.getByTestId('request.effect')).toHaveText('Holzwerkstatt II: 0 statt 11 Teilnehmende');
    await shot('UJ-14.E4', 'Requests');

    // She approves with her reason: the offering is cancelled, he sees it live and has the decision.
    await page.getByTestId('request.reason').fill('Dann sagen wir ab');
    await page.getByTestId('request.approve').click();
    await expect(page.getByTestId('requests.row')).toHaveCount(0);
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(0);
    await expect(lukas.getByTestId('tm.denied')).toBeVisible();
    await page.goto(`/modules/offerings/${holzId}`);
    await expect(page.getByTestId('offeringDetail.state')).toHaveText('Abgesagt');
    await lukas.goto('/notifications');
    // He has the decision, and, as the coach of enrolled students, the notice of their circle (not the teachers' notice as well).
    await expect(lukas.getByTestId('notifications.entry.what').filter({ hasText: 'ist abgesagt' })).toHaveText([
      'Karin Tobler hat deine Anfrage angenommen: «Holzwerkstatt II» ist abgesagt. Begründung: «Dann sagen wir ab»',
      '«Holzwerkstatt II» (Di 13:30–15:45) ist abgesagt. Das Zeitfenster ist im Plan wieder frei.',
    ]);

    // The 11 students and their families are told by the neutral email once; Lukas, who asked, has none of the cancel itself.
    await server.quiesce();
    const planChanged = async (email: string) => (await mail.to(email)).filter((m) => m.text.includes('Plan geändert'));
    const eleven = loginStudents().slice(0, 11);
    expect(await planChanged(eleven[0]!.email)).toHaveLength(1);
    // A student with a guardian: the parent has the neutral email once, her coach is told, and Tue W4-W5 is free in her plan.
    const child = eleven.find((s) =>
      seed.roster.guardians.some((g) => g.status === 'ACTIVE' && g.children.split(', ').includes(s.name)),
    )!;
    const parent = seed.roster.guardians.find(
      (g) => g.status === 'ACTIVE' && g.children.split(', ').includes(child.name),
    )!;
    expect(await planChanged(parent.email)).toHaveLength(1);
    const coach = seed.roster.staff.find((s) => s.name === (child.coach || child.classTeacher))!;
    expect((await planChanged(coach.email)).length).toBeGreaterThan(0);
    const childPage = await newPage();
    await signIn(childPage, server, mail, child.email);
    await childPage.goto('/plan');
    await clickIfNarrow(childPage.getByTestId('plan.day').nth(1));
    const tuesday = childPage.locator('[data-e2e="plan.cell"][data-day="2"][data-window="4"]');
    await expect(tuesday).toBeVisible();
    await expect(tuesday.getByTestId('plan.option').filter({ hasText: 'Holzwerkstatt II' })).toHaveCount(0);
  });
});

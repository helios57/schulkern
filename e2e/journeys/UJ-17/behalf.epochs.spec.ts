import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { BEN, NICOLE, STEFAN, idOf, offerAll, option } from '../../fixtures/behalf';
import { ELIN, card, notices, noticeTexts, robotik } from '../../fixtures/decide';
import { signIn, signInByLink, simonEmail, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, enrolAll } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { windowCloses } from '../../fixtures/enrol-admin';

// UJ-17.S35, S36, E27: the office decides and enrols on behalf (slice 2C.3, feature epochs, boards
// OfferingDetail, Planner, CoachPlans and AuditTrail). The day is the journey's, 2026-10-06. Karin Tobler
// (UP-09) is the school admin, Andrea Brunner (UP-12) the secretary, Lukas Meier (UP-04) coaches Elin Bucher.

const plans = PlanServiceDefinition;
const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!.email;

test.describe('UJ-17 the office decides and enrols on behalf', () => {
  test('Ben waits for a decision on the full Robotik-Labor: Annehmen with a comment, Warteliste, listed as decided, the family and the coach are told @UJ-17.S35', async ({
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
    let offering: string;
    let benId: string;
    try {
      // Robotik-Labor (rule Ab OS 8) has one place; Selina Liechti asks for it, the window closes and the draw gives it to her.
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      offering = await robotik(admin, 1);
      benId = await idOf(admin, BEN.name);
    } finally {
      admin.close();
    }
    const [selina, nicole] = await Promise.all([newPage(), newPage()]);
    await Promise.all([
      signInByLink(selina, server, mail, 'selina.liechti@example.ch'),
      signInByLink(nicole, server, mail, NICOLE.email),
    ]);
    await enrolAll(selina, server, [offering]);
    await windowCloses(server);

    // The window closed days ago on the test clock: her page asks for a new session before the call.
    await nicole.goto('/plan');
    // Nicole Kaufmann enrols Ben (6th grade) with a note: the rule and the closed window make it wait.
    const family = await rawRpc(nicole.request, server.url);
    try {
      const asked = await firstValueFrom(
        family.transport.request(plans, plans.methods.enrol, {
          idempotencyKey: crypto.randomUUID(),
          studentId: benId,
          offeringId: offering,
          replaceEnrolmentId: '',
          studentNote: 'Ich baue zu Hause Lego-Roboter.',
          alternativeOfferingId: '',
          trial: false,
        }),
      );
      expect(asked.enrolment!.status).toBe(1);
    } finally {
      family.close();
    }
    await nicole.goto('/notifications');
    await page.goto(`/modules/offerings/${offering}`);

    // The card: class, coach, waiting since, the unmet rule and the note.
    const ben = card(page, BEN.name);
    await expect(ben).toHaveCount(1);
    await expect(ben.getByTestId('decide.who')).toHaveText('5./6. Klasse · Coach Daniel Ryser');
    await expect(ben.getByTestId('decide.since')).toHaveText('Wartet seit 09.10.');
    await expect(ben.getByTestId('decide.why').first()).toContainText('Regel nicht erfüllt');
    await expect(ben.getByTestId('decide.note')).toHaveText('Notiz von Ben: «Ich baue zu Hause Lego-Roboter.»');
    await expect(page.getByTestId('offeringDetail.waiting.count')).toHaveText('1');
    await shot('UJ-17.S35', 'OfferingDetail');
    await ben.getByTestId('decide.comment').fill('Mit Ben und seinem Coach besprochen');
    await ben.getByTestId('decide.accept').click();

    // No place is free after the draw: he is on the waitlist, listed under Entschieden as accepted by Karin Tobler.
    const decided = page.getByTestId('offeringDetail.decided');
    await expect(decided).toHaveCount(1);
    await expect(decided.getByTestId('offeringDetail.decided.name')).toHaveText(BEN.name);
    await expect(decided.getByTestId('offeringDetail.decided.state')).toHaveText('Angenommen');
    await expect(decided.getByTestId('offeringDetail.decided.by')).toHaveText(
      'Karin Tobler (Schulleitung), 09.10.2026: «Mit Ben und seinem Coach besprochen»',
    );
    await expect(page.getByTestId('offeringDetail.waiting.none')).toBeVisible();
    await expect(page.getByTestId('offeringDetail.waitlist.row')).toHaveCount(1);

    // His guardian sees the notice with the comment live; his coach got the neutral email.
    await expect(nicole.getByTestId('notifications.entry.what')).toHaveText([
      'Einschreibung angenommen, Ben ist auf der Warteliste von «Robotik-Labor». «Mit Ben und seinem Coach besprochen»',
    ]);
    await server.quiesce();
    expect(await notices(mail, staff('Daniel Ryser'))).toHaveLength(1);
  });

  test('Andrea Brunner enrols Elin in Chor: CONFIRMED, marked, everyone told, one audit row @UJ-17.S36', async ({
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
    let elinId: string;
    try {
      await offerAll(admin, [{ title: 'Chor', teacher: 'Miriam Hofer', weekday: 3, window: 2, tenths: 10 }]);
      elinId = await idOf(admin, ELIN.name);
    } finally {
      admin.close();
    }
    const [andrea, elin, stefan, lukas] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await Promise.all([
      useSession(andrea, 'andrea'),
      signInByLink(elin, server, mail, ELIN.email),
      signInByLink(stefan, server, mail, STEFAN.email),
      useSession(lukas, 'lukas'),
    ]);
    await elin.goto('/plan');
    await stefan.goto('/plan');
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: ELIN.name }).click();
    await expect(lukas.getByTestId('coach.empty.plan')).toBeVisible();

    // Her person page, then her plan with the office's on-behalf state.
    await andrea.goto(`/people/${elinId}`);
    await expect(andrea.getByTestId('people.person.name')).toHaveText(ELIN.name);
    await shot('UJ-17.S36', 'PersonDetail', andrea);
    await andrea.goto(`/plan?student=${elinId}`);
    await expect(andrea.getByTestId('plan.behalf')).toContainText('bearbeitet durch Andrea Brunner');
    const pick = option(andrea, 3, 2, 'Chor');
    await pick.click();
    await expect(pick).toHaveAttribute('aria-checked', 'true');
    await expect(pick.getByTestId('plan.option.entered')).toHaveText('eingetragen von Andrea Brunner');
    await shot('UJ-17.S36', 'Planner', andrea);

    // She stays with Elin while she searches (every letter is a new address) and goes back to the week.
    await andrea.getByTestId('plan.nav.search').click();
    await andrea.getByTestId('browse.q').pressSequentially('Chor');
    await expect(andrea).toHaveURL(`/plan/search?q=Chor&student=${elinId}`);
    // The search shows her free time windows first; Chor is in the one she has it in.
    await andrea.getByTestId('browse.showAll').click();
    await expect(andrea).toHaveURL(new RegExp(`[?&]student=${elinId}`));
    await expect(andrea.getByTestId('browse.card').filter({ hasText: 'Chor' })).toBeVisible();
    await andrea.getByTestId('browse.nav.week').click();
    await expect(andrea.getByTestId('plan.behalf')).toContainText('bearbeitet durch Andrea Brunner');

    // Elin and her guardian see it live; each has the notice naming who enrolled her, so has her coach.
    await expect(option(elin, 3, 2, 'Chor')).toHaveAttribute('aria-checked', 'true');
    await expect(option(stefan, 3, 2, 'Chor')).toHaveAttribute('aria-checked', 'true');
    await expect(lukas.getByTestId('coach.cell.title').filter({ hasText: 'Chor' })).toBeVisible();
    expect(await noticeTexts(elin)).toContain('Andrea Brunner hat dich in «Chor» eingeschrieben.');
    expect(await noticeTexts(stefan)).toContain('Andrea Brunner hat Elin in «Chor» eingeschrieben.');
    expect(await noticeTexts(lukas)).toContain('Andrea Brunner hat Elin Bucher in «Chor» eingeschrieben.');
    await server.quiesce();
    // Miriam Hofer teaches Chor: besides the mail of her new offering she got the one of the enrolment.
    expect(
      (await notices(mail, staff('Miriam Hofer'))).filter((m) => m.text.includes('Einschreibung durch die Schule')),
    ).toHaveLength(1);
    const plan = await rawRpc(elin.request, server.url);
    try {
      const mine = (
        await firstValueFrom(plan.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId: '' }))
      ).plan!;
      expect(mine.enrolments.map((e) => [e.status, e.enteredByName])).toEqual([[3, 'Andrea Brunner']]);
    } finally {
      plan.close();
    }

    // One audit row for the school admin: the action and the actor's role.
    await page.goto('/audit');
    const row = page.getByTestId('audit.row').filter({ hasText: 'Chor' });
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('audit.action.chip')).toHaveText('Einschreibung im Namen');
    await expect(row.getByTestId('audit.actor')).toHaveText('Andrea Brunner');
    await expect(row.getByTestId('audit.role')).toHaveText('Sekretariat');
    await expect(row.getByTestId('audit.change')).toHaveText('Einschreibung im Namen: Chor');
    await shot('UJ-17.S36', 'AuditTrail');
  });

  test('the secretary is no decider: her entry in Robotik-Labor waits for Elin’s coach and for Simon Hunziker @UJ-17.E27', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    // Simon Hunziker signs in first: the offering made below sends him a notice, and the sign-in link must be the only new mail.
    const simon = await newPage();
    await signIn(simon, server, mail, simonEmail());
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    let elinId: string;
    try {
      await robotik(admin, 8);
      elinId = await idOf(admin, ELIN.name);
    } finally {
      admin.close();
    }
    const [andrea, lukas] = await Promise.all([newPage(), newPage()]);
    await Promise.all([useSession(andrea, 'andrea'), useSession(lukas, 'lukas')]);
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: ELIN.name }).click();

    await andrea.goto(`/plan?student=${elinId}`);
    const pick = option(andrea, 2, 4, 'Robotik-Labor');
    await pick.click();
    // The rule warning is shown before saving; she is no decider, so the entry will wait.
    await expect(andrea.getByTestId('plan.sheet.warning')).toContainText('Ab OS 8');
    await expect(andrea.getByTestId('plan.sheet.intro')).toContainText('wartet auf den Entscheid');
    await andrea.getByTestId('plan.sheet.note').fill('Elin möchte Robotik ausprobieren.');
    await shot('UJ-17.E27', 'Planner', andrea);
    await andrea.getByTestId('plan.sheet.confirm').click();
    await expect(pick).toHaveAttribute('aria-checked', 'true');
    await expect(pick.getByTestId('plan.option.chip')).toHaveText('Wartet auf Entscheid');
    await expect(pick.getByTestId('plan.option.entered')).toHaveText('eingetragen von Andrea Brunner');

    // It appears live for the coach and for Simon Hunziker, who decide it as in UJ-16.S7.
    for (const decider of [lukas, simon]) {
      const waiting = card(decider, ELIN.name);
      await expect(waiting.getByTestId('decide.entered')).toHaveText(
        'eingetragen von Andrea Brunner · wartet auf Entscheid',
      );
      // The note is the secretary's, not Elin's.
      await expect(waiting.getByTestId('decide.note')).toHaveText(
        'Notiz von Andrea Brunner: «Elin möchte Robotik ausprobieren.»',
      );
    }
    await shot('UJ-17.E27', 'CoachPlans', lukas);
  });
});

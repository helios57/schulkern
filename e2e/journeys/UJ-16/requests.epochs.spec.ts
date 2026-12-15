import { expect, test } from '../../fixtures';
import type { Mail } from '../../fixtures/mail';
import { noticeTexts } from '../../fixtures/decide';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, plannerWorld } from '../../fixtures/planner';
import { requestsOf } from '../../fixtures/requests';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { enrolAllFor, studentIds } from '../../fixtures/week';
import { windowCloses } from '../../fixtures/enrol-admin';
import { OverrideStatus, OwnerRole } from '../../../frontend/src/gen/schulkern/core/v1/override';

// UJ-16.S24: the coach asks for a place over the maximum and the offering's teacher decides (slice 2D.4, feature epochs, boards
// CoachPlans, TeacherWeek and TeacherModule; ADR-23). After the draw Holzwerkstatt II (Lukas Meier, Tue W4-W5, max. 12) is full
// with twelve students. Yara Sommer (OS 8, coach Petra Lang) is not among them. Petra Lang may not override the capacity rule, so
// her request goes to Lukas Meier; the school admin sees it as well.

const yara = seed.roster.students.find((s) => s.name === 'Yara Sommer')!;
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;
const parent = seed.roster.guardians.find((g) => g.status === 'ACTIVE' && g.children.split(', ').includes(yara.name))!;
const neutralOf = async (mail: Mail, address: string) =>
  (await mail.to(address)).filter((m) => m.subject === `Neue Mitteilung von ${seed.school.name}`);

test.describe('UJ-16 a request for a place over the maximum', () => {
  test('Petra Lang cannot enrol Yara in the full Holzwerkstatt II herself and sends a request; Lukas Meier approves it from his participant list; Yara, her coach and the office are told @UJ-16.S24 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    // Petra Lang signs in first: the offerings made below send her notices, and the sign-in link must be her only new mail.
    const coach = await newPage();
    await signIn(coach, server, mail, petra.email);
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let holz: string;
    try {
      holz = (await plannerWorld(admin)).offerings['holz']!;
      // Saving the epoch queues the draw for the close of its window (Fri 09.10., 18:00).
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
      // Twelve students ask for a place on the school's behalf; the window closes and everyone fits (drawn, 12 / 12).
      const ids = await studentIds(admin);
      const twelve = seed.roster.students
        .filter((s) => s.status === 'ACTIVE' && s.name !== yara.name && ids.has(s.name))
        .slice(0, 12);
      expect(twelve).toHaveLength(12);
      await enrolAllFor(
        admin,
        twelve.map((s) => [ids.get(s.name)!, holz] as const),
      );
    } finally {
      admin.close();
    }
    await windowCloses(server);
    const [lukas, yaraPage] = await Promise.all([newPage(), newPage()]);
    await Promise.all([useSession(lukas, 'lukas'), signInByLink(yaraPage, server, mail, yara.email)]);
    await lukas.goto('/');
    await expect(lukas.getByTestId('week.todo.none')).toBeVisible();
    await lukas.goto(`/modules/offering/${holz}`);
    await expect(lukas.getByTestId('tm.places')).toHaveText('12 von 12');
    await lukas.goto('/');
    await coach.goto('/coachees');

    // Petra Lang opens Yara's plan and wants Holzwerkstatt II: the offering is full and she cannot override that herself.
    await coach.getByTestId('coach.row').filter({ hasText: yara.name }).click();
    await shot('UJ-16.S24', 'CoachPlans', coach);
    await coach.getByTestId('coach.enrol').click();
    await expect(coach).toHaveURL(/\/plan\?student=/);
    await coach.getByTestId('plan.nav.search').click();
    await coach.getByTestId('browse.q').fill('Holzwerkstatt II');
    const holzCard = coach.getByTestId('browse.card').filter({ hasText: 'Holzwerkstatt II' });
    await expect(holzCard.getByTestId('browse.card.act')).toHaveText('Über dem Maximum einschreiben');
    await holzCard.getByTestId('browse.card.act').click();
    await expect(coach.getByTestId('plan.request.warning')).toHaveText(['Das Angebot ist voll (12 / 12).']);
    await expect(coach.getByTestId('plan.request.confirm')).toHaveText('An die Lehrperson senden');

    // A request needs a reason.
    await coach.getByTestId('plan.request.confirm').click();
    await expect(coach.getByTestId('plan.request.reason.error')).toHaveText('Bitte eine Begründung angeben.');
    expect(await requestsOf(office, server)).toHaveLength(0);
    await coach.getByTestId('plan.request.reason').fill('Yara baut zu Hause schon');
    await coach.getByTestId('plan.request.confirm').click();
    await expect(coach.getByTestId('plan.request.sheet')).toHaveCount(0);
    await expect(holzCard.getByTestId('browse.card.asked')).toHaveText('Anfrage gesendet');

    // The request is stored for the offering's teacher, with its warning; nothing was enrolled.
    const [stored] = await requestsOf(office, server);
    expect(stored).toMatchObject({
      kind: 'epochs.enrol_over_maximum',
      status: OverrideStatus.OVERRIDE_STATUS_PENDING,
      studentName: yara.name,
      subject: 'Holzwerkstatt II',
      warnings: ['CAPACITY'],
      requestReason: 'Yara baut zu Hause schon',
      requesterName: 'Petra Lang',
      ownerRole: OwnerRole.OWNER_ROLE_TEACHER,
      ownerNames: ['Lukas Meier'],
      countBefore: 12,
      countAfter: 13,
    });
    expect(await requestsOf(office, server)).toHaveLength(1);

    // It reaches Lukas live: *1 offene Anfrage* under *Zu erledigen*, then *Anfragen* in *Teilnehmende*; the office has it too.
    await expect(lukas.getByTestId('week.todo.n')).toHaveText('1');
    await expect(lukas.getByTestId('week.todo.title')).toHaveText('1 offene Anfrage');
    await shot('UJ-16.S24', 'TeacherWeek', lukas);
    await lukas.getByTestId('week.todo.requests').click();
    await expect(lukas).toHaveURL(new RegExp(`/modules/offering/${holz}$`));
    const asked = lukas.getByTestId('request.card');
    await expect(asked).toHaveCount(1);
    await expect(asked.getByTestId('request.what')).toHaveText(
      'Petra Lang möchte Yara Sommer in «Holzwerkstatt II» einschreiben, obwohl das Angebot voll ist.',
    );
    await expect(asked.getByTestId('request.asked')).toHaveText('Begründung der Anfrage: «Yara baut zu Hause schon»');
    await expect(asked.getByTestId('request.effect')).toHaveText('Holzwerkstatt II: 13 statt 12 Teilnehmende');
    await expect(asked.getByTestId('request.warning')).toHaveText(['Das Angebot ist voll']);
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(12);
    await shot('UJ-16.S24', 'TeacherModule', lukas);
    await office.goto('/requests');
    await expect(office.getByTestId('requests.row')).toHaveCount(1);
    await expect(office.getByTestId('requests.row.owner')).toHaveText('Lehrperson Lukas Meier');

    // Lukas Meier approves with his reason: Yara is confirmed over the maximum, the request leaves both lists.
    await server.quiesce();
    const neutralBefore = (await neutralOf(mail, parent.email)).length;
    await asked.getByTestId('request.reason').fill('Eine Hobelbank ist noch frei');
    await asked.getByTestId('request.approve').click();
    await expect(lukas.getByTestId('request.card')).toHaveCount(0);
    await expect(lukas.getByTestId('tm.places')).toHaveText('13 / 12');
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(13);
    await expect(office.getByTestId('requests.empty')).toHaveText('Keine offenen Anfragen.');
    const [done] = await requestsOf(office, server, { decided: true });
    expect(done).toMatchObject({
      status: OverrideStatus.OVERRIDE_STATUS_APPROVED,
      deciderName: 'Lukas Meier',
      decisionReason: 'Eine Hobelbank ist noch frei',
    });

    // Petra Lang has the notice of the decision with the reason; Yara the one of an enrolment by staff; Petra none of that.
    const decision =
      'Lukas Meier hat deine Anfrage angenommen: Yara Sommer ist in «Holzwerkstatt II» eingeschrieben. Begründung: «Eine Hobelbank ist noch frei»';
    expect(await noticeTexts(coach)).toContain(decision);
    expect((await noticeTexts(coach)).filter((t) => t.includes('über das Maximum'))).toEqual([]);
    expect(await noticeTexts(yaraPage)).toContain(
      'Du bist über das Maximum in «Holzwerkstatt II» eingeschrieben worden.',
    );
    expect((await noticeTexts(lukas)).filter((t) => t.includes('über das Maximum'))).toEqual([]);

    // The office's participant list marks Yara's place with the *Ausnahme* chip, which the twelve others do not carry.
    await office.goto(`/modules/offerings/${holz}`);
    await expect(office.getByTestId('offeringDetail.participant')).toHaveCount(13);
    const yaraRow = office.getByTestId('offeringDetail.participant').filter({ hasText: yara.name });
    await expect(yaraRow.getByTestId('offeringDetail.participant.exception')).toHaveText('Ausnahme');
    await expect(office.getByTestId('offeringDetail.participant.exception')).toHaveCount(1);
    await shot('UJ-16.S24', 'OfferingDetail', office);

    // Yara's parents have the notice of an enrolment by staff as well (the neutral email names neither child nor offering).
    await server.quiesce();
    const neutral = await neutralOf(mail, parent.email);
    expect(neutral.length).toBeGreaterThan(neutralBefore);
    for (const m of neutral) expect(m.text).not.toMatch(/Yara|Holzwerkstatt/);

    // One audit row names the enrolment over the maximum with the reason.
    await office.goto('/audit');
    const row = office
      .getByTestId('audit.row')
      .filter({ has: office.getByTestId('audit.reason').getByText('Eine Hobelbank ist noch frei', { exact: true }) });
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('audit.actor')).toHaveText('Lukas Meier');
    await expect(row.getByTestId('audit.action.chip')).toHaveText('Ausnahme');
    await expect(row.getByTestId('audit.change')).toContainText('Holzwerkstatt II');
  });
});

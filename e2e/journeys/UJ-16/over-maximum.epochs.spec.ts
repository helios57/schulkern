import { expect, test } from '../../fixtures';
import type { Mail } from '../../fixtures/mail';
import { noticeTexts } from '../../fixtures/decide';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { enrolAllFor, studentIds } from '../../fixtures/week';
import { windowCloses } from '../../fixtures/enrol-admin';

// UJ-16.S24: only the offering's teacher and the school admin enrol over the maximum (feature epochs, boards CoachPlans, Browse and
// OfferingDetail; ADR-23). After the draw Holzwerkstatt II (Lukas Meier, Tue W4-W5, max. 12) is full with twelve students. Yara Sommer (OS 8,
// coach Petra Lang) is not among them. Petra Lang reads whom to talk to, and Lukas Meier enrols Yara with a reason.

const yara = seed.roster.students.find((s) => s.name === 'Yara Sommer')!;
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;
const parent = seed.roster.guardians.find((g) => g.status === 'ACTIVE' && g.children.split(', ').includes(yara.name))!;
const neutralOf = async (mail: Mail, address: string) =>
  (await mail.to(address)).filter((m) => m.subject === `Neue Mitteilung von ${seed.school.name}`);

test.describe('UJ-16 a place over the maximum', () => {
  test('Petra Lang cannot enrol Yara in the full Holzwerkstatt II and reads whom to talk to; Lukas Meier enrols her with a reason; Yara, her parents and her coach are told @UJ-16.S24 @phone', async ({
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
    await lukas.goto(`/modules/offering/${holz}`);
    await expect(lukas.getByTestId('tm.places')).toHaveText('12 von 12');
    await coach.goto('/coachees');

    // Petra Lang opens Yara's plan and wants Holzwerkstatt II: the offering is full, and the card says whom to talk to.
    await coach.getByTestId('coach.row').filter({ hasText: yara.name }).click();
    await shot('UJ-16.S24', 'CoachPlans', coach);
    await coach.getByTestId('coach.enrol').click();
    await expect(coach).toHaveURL(/\/plan\?student=/);
    await coach.getByTestId('plan.nav.search').click();
    await coach.getByTestId('browse.q').fill('Holzwerkstatt II');
    const holzCard = coach.getByTestId('browse.card').filter({ hasText: 'Holzwerkstatt II' });
    await expect(holzCard.getByTestId('browse.card.talk')).toHaveText(
      'Das Angebot ist voll. Für einen Platz über das Maximum sprich mit Lukas Meier oder der Schuladministration.',
    );
    await expect(holzCard.getByTestId('browse.card.act')).toHaveCount(0);
    await shot('UJ-16.S24', 'Browse', coach);

    // Lukas Meier enrols Yara on the page of his offering: the panel says that it is full, and asks for a reason.
    await server.quiesce();
    const neutralBefore = (await neutralOf(mail, parent.email)).length;
    await lukas.getByTestId('severalStudents.open').click();
    await lukas.getByTestId('severalStudents.search').fill('Sommer');
    const picked = lukas.getByTestId('severalStudents.row').filter({ hasText: yara.name });
    await picked.getByTestId('severalStudents.row.check').check();
    await expect(picked.getByTestId('severalStudents.row.warning')).toHaveText([
      'Einschreibefenster geschlossen',
      'Das Angebot ist voll (12 / 12).',
    ]);
    await lukas.getByTestId('severalStudents.submit').click();
    await expect(lukas.getByTestId('severalStudents.reasonMissing')).toBeVisible();
    await lukas.getByTestId('severalStudents.reason').fill('Eine Hobelbank ist noch frei');
    await lukas.getByTestId('severalStudents.submit').click();
    await expect(lukas.getByTestId('tm.places')).toHaveText('13 / 12');
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(13);
    await shot('UJ-16.S24', 'TeacherModule', lukas);

    // Petra Lang and Yara have the notice of an enrolment by staff, Lukas Meier none.
    const says = 'Lukas Meier hat Yara Sommer in «Holzwerkstatt II» eingeschrieben.';
    expect((await noticeTexts(coach)).filter((t) => t === says)).toHaveLength(1);
    expect(await noticeTexts(yaraPage)).toContain('Lukas Meier hat dich in «Holzwerkstatt II» eingeschrieben.');
    expect((await noticeTexts(lukas)).filter((t) => t.includes(yara.name))).toEqual([]);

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

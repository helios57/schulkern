import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { BEN, STEFAN, student } from '../../fixtures/behalf';
import { withRpc, writeOfferings } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/coach';
import { ELIN } from '../../fixtures/decide';
import { askedForRobotik, windowCloses } from '../../fixtures/enrol-admin';
import { signIn, signInByLink, simonEmail, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { JOURNEY_DAY, noraAccepts } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import { epochOf, moduleId, offer, studentId } from '../../fixtures/warnings';
import { enrolFor, showEpoch2, studentIds, weekCell } from '../../fixtures/week';

// UJ-17.S40, E18, S37 and E43: the school admin cancels an offering with enrolments, moves a student into another
// group and raises a maximum after the draw (slice 2D.3, feature epochs, boards Enrolments, OfferingDetail, Planner,
// MyWeek, TeacherModule and OfferingEdit). Karin uses the session the setup project signed in for real; the others
// have a page each, signed in before they are told anything (a notice must not disturb a sign-in link).

const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!;
const LARA = student('Lara Wenger');

/** The texts of a person's notices that contain a word. */
async function notices(page: Page, word: string): Promise<string[]> {
  await page.goto('/notifications');
  await expect(page.getByTestId('notifications.entry').first()).toBeVisible();
  return (await page.getByTestId('notifications.entry.what').allTextContents()).filter((t) => t.includes(word));
}

/** The neutral emails of a person whose text names the topic. */
const mails = async (mail: Mail, email: string, topic: string) =>
  (await mail.to(email)).filter((m) => m.text.includes(topic));

/** Every neutral email of a person (no child, no module). */
const neutral = async (mail: Mail, email: string) =>
  (await mail.to(email)).filter((m) => m.subject === `Neue Mitteilung von ${seed.school.name}`);

/** The first guardian with an account of a student. */
const guardianOf = (name: string) =>
  seed.roster.guardians.find((g) => g.status === 'ACTIVE' && g.children.split(', ').includes(name))!;

/** The email address of a coach (Lukas Meier is a persona, the others are staff of the roster). */
const coachEmail = (name: string) => (name === 'Lukas Meier' ? seed.people.lukas.email : staff(name).email);

/** The student's own address (if she has an account), her first guardian and her coach. */
const familyEmails = (s: { name: string; email: string; coach: string }) =>
  [s.email, guardianOf(s.name)?.email, coachEmail(s.coach)].filter((e): e is string => !!e);

/** Töpfern (Tue W4, Ruth Ammann, at least 6) and Theater in the same window; Elin, Lara and Ben hold Töpfern. */
async function toepfernWithThree(page: Page, server: Parameters<typeof withRpc>[1]): Promise<string> {
  let toepfern = '';
  await withRpc(page, server, async (admin) => {
    [toepfern] = await writeOfferings(admin, 2, [
      { title: 'Töpfern', weekday: 2, first: 4, min: 6 },
      { title: 'Theater', weekday: 2, first: 4 },
    ]);
    const ids = await studentIds(admin);
    for (const s of [ELIN, LARA, BEN]) expect(await enrolFor(admin, ids.get(s.name)!, toepfern!)).toBe(3);
  });
  return toepfern;
}

/** A plan cell's option of the planner by its title. */
const planOption = (page: Page, weekday: number, position: number, title: string) =>
  page
    .locator(`[data-e2e="plan.cell"][data-day="${weekday}"][data-window="${position}"]`)
    .getByTestId('plan.option')
    .filter({ has: page.getByTestId('plan.option.title').getByText(title, { exact: true }) });

test.describe('UJ-17 cancel and move', () => {
  test('Töpfern under its minimum is cancelled from the enrolments: the consequences, Nicht absagen, then everyone told once and the window free @UJ-17.S40', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const toepfern = await toepfernWithThree(page, server);
    // 2026-10-12: the window has closed, Epoch 2 starts on 26.10.
    await server.clock.set('2026-10-12T09:00:00+02:00');
    await server.quiesce();
    const [elin, stefan, ruth, lukas] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await Promise.all([
      signInByLink(elin, server, mail, ELIN.email),
      signInByLink(stefan, server, mail, STEFAN.email),
      signIn(ruth, server, mail, staff('Ruth Ammann').email),
      useSession(lukas, 'lukas'),
      useSession(page, 'karin'),
    ]);
    await elin.goto('/plan');
    await expect(planOption(elin, 2, 4, 'Töpfern')).toHaveAttribute('aria-checked', 'true');
    await server.quiesce();
    const ruthBefore = (await neutral(mail, staff('Ruth Ammann').email)).length;

    // Ruth Ammann teaches Töpfern, which has enrolments: her form offers no cancel, the school management does it.
    await page.goto(`/modules/offerings/${toepfern}`);
    await ruth.goto((await page.getByTestId('offeringDetail.edit').getAttribute('href'))!);
    await ruth.getByTestId('offeringEdit.reopen').click();
    await expect(ruth.getByTestId('offeringEdit.cancelOffering.office')).toHaveText(
      'Mit Einschreibungen sagt die Schulleitung ab: Sie teilt die Lernenden um und informiert alle.',
    );
    await expect(ruth.getByTestId('offeringEdit.cancelOffering.open')).toHaveCount(0);

    // The enrolments list Töpfern below its minimum; the confirmation lists the consequences.
    await page.goto('/modules/enrolments');
    const card = page
      .getByTestId('enrolments.offering')
      .filter({ has: page.getByTestId('enrolments.offering.title').getByText('Töpfern', { exact: true }) });
    await expect(card.getByTestId('enrolments.offering.state')).toHaveText('Unter Mindestgrösse');
    await expect(card.getByTestId('enrolments.offering.count')).toHaveText('3 / 6');
    await card.getByTestId('cancel.open').click();
    await expect(card.getByTestId('cancel.ask')).toHaveText('Töpfern wirklich absagen?');
    await expect(card.getByTestId('cancel.consequence')).toHaveText([
      '3 Einschreibungen werden aufgehoben.',
      'Das Zeitfenster Di 13:30–14:30 wird in diesen Plänen wieder frei; die Lernenden wählen dort neu.',
      'Die Lernenden, ihre Eltern, ihre Coaches und Ruth Ammann werden informiert (Portal und neutrale E-Mail).',
      'Das Angebot bleibt als «Abgesagt» sichtbar.',
    ]);
    await expect(card.getByTestId('cancel.started')).toHaveCount(0);
    await shot('UJ-17.S40', 'Enrolments');

    // Nicht absagen changes nothing.
    await card.getByTestId('cancel.keep').click();
    await expect(card.getByTestId('cancel.confirmation')).toHaveCount(0);
    await expect(card.getByTestId('enrolments.offering.state')).toHaveText('Unter Mindestgrösse');
    await expect(planOption(elin, 2, 4, 'Töpfern')).toHaveAttribute('aria-checked', 'true');

    // Ja, absagen: the offering leaves the list; everyone concerned is told.
    await card.getByTestId('cancel.open').click();
    await card.getByTestId('cancel.confirm').click();
    await expect(page.getByTestId('enrolments.cancelled')).toHaveText(
      '«Töpfern» ist abgesagt. Alle Betroffenen sind informiert.',
    );
    await expect(card).toHaveCount(0);

    // Elin's planner, open since before, shows Tue W4 free live: Töpfern is gone, she picks again there.
    await expect(planOption(elin, 2, 4, 'Töpfern')).toHaveCount(0);
    await expect(planOption(elin, 2, 4, 'Theater')).toBeVisible();
    await expect(planOption(elin, 2, 4, 'Theater')).toHaveAttribute('aria-checked', 'false');
    await shot('UJ-17.S40', 'Planner', elin);

    // The offering stays visible as Abgesagt with its data.
    await page.goto(`/modules/offerings/${toepfern}`);
    await expect(page.getByTestId('offeringDetail.state')).toHaveText('Abgesagt');
    await expect(page.getByTestId('offeringDetail.cancelled')).toContainText('Die Daten bleiben erhalten.');
    await expect(page.getByTestId('offeringDetail.line')).toHaveText('Di 13:30–14:30 · Aula · Ruth Ammann');
    await expect(page.getByTestId('offeringDetail.actions')).toHaveCount(0);
    await shot('UJ-17.S40', 'OfferingDetail');

    // The 3 students, their guardians and coaches once each; the teacher Ruth Ammann; Karin, who cancelled, none.
    const text = '«Töpfern» (Di 13:30–14:30) ist abgesagt. Das Zeitfenster ist im Plan wieder frei.';
    expect(await notices(elin, 'abgesagt')).toEqual([text]);
    expect(await notices(stefan, 'abgesagt')).toEqual([text]);
    expect(await notices(lukas, 'abgesagt')).toEqual([text]);
    expect(await notices(ruth, 'abgesagt')).toEqual(['Das Angebot «Töpfern» ist abgesagt.']);
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.entry.what').filter({ hasText: 'abgesagt' })).toHaveCount(0);
    await server.quiesce();
    // Each of the three students, a guardian and the coach of each have the neutral email once.
    const family = new Set([ELIN, LARA, BEN].flatMap(familyEmails));
    for (const email of [ELIN.email, STEFAN.email, seed.people.lukas.email]) family.add(email);
    for (const email of family) {
      expect(await mails(mail, email, 'Plan geändert'), email).toHaveLength(1);
    }
    expect(await neutral(mail, staff('Ruth Ammann').email)).toHaveLength(ruthBefore + 1);
  });

  test('after the start of Epoch 2 the cancel warns that the epoch runs and needs a reason; with one it is cancelled and audited @UJ-17.E18', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const toepfern = await toepfernWithThree(page, server);
    await server.clock.set('2026-10-27T09:00:00+02:00');
    await server.quiesce();
    const elin = await newPage();
    await Promise.all([signInByLink(elin, server, mail, ELIN.email), useSession(page, 'karin')]);

    // The form of the offering holds the same panel for the school admin: the warning, and no cancel without a reason.
    await page.goto(`/modules/offerings/${toepfern}`);
    await page.getByTestId('offeringDetail.edit').click();
    await page.getByTestId('offeringEdit.reopen').click();
    const section = page.getByTestId('offeringEdit.cancelOffering');
    await section.getByTestId('cancel.open').click();
    await expect(section.getByTestId('cancel.started')).toContainText('Die Epoche läuft bereits.');
    await section.getByTestId('cancel.confirm').click();
    await expect(section.getByTestId('cancel.reasonMissing')).toHaveText('Ohne Begründung wird nicht abgesagt.');
    await expect(page.getByTestId('offeringEdit.cancelOffering.open')).toHaveCount(0);
    await shot('UJ-17.E18', 'OfferingEdit');

    await page.goto(`/modules/offerings/${toepfern}`);
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(3);
    await page.getByTestId('cancel.open').click();
    await expect(page.getByTestId('cancel.started')).toContainText('Die Epoche läuft bereits.');
    // Without a reason nothing is cancelled.
    await page.getByTestId('cancel.confirm').click();
    await expect(page.getByTestId('cancel.reasonMissing')).toHaveText('Ohne Begründung wird nicht abgesagt.');
    await expect(page.getByTestId('offeringDetail.state')).toHaveText('Freigegeben');
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(3);
    await shot('UJ-17.E18', 'OfferingDetail');

    // With a reason it is cancelled; the effects of UJ-17.S40 follow.
    await page.getByTestId('cancel.reason').fill('Lehrperson fällt aus');
    await page.getByTestId('cancel.confirm').click();
    await expect(page.getByTestId('offeringDetail.state')).toHaveText('Abgesagt');
    await expect(page.getByTestId('offeringDetail.cancelled.note')).toHaveText(
      '«Töpfern» ist abgesagt. Alle Betroffenen sind informiert.',
    );
    await expect(page.getByTestId('offeringDetail.noParticipants')).toBeVisible();
    expect(await notices(elin, 'abgesagt')).toEqual([
      '«Töpfern» (Di 13:30–14:30) ist abgesagt. Das Zeitfenster ist im Plan wieder frei.',
    ]);

    // One audit row with the reason, marked as an exception.
    await page.goto('/audit');
    const rows = page.getByTestId('audit.row').filter({ hasText: '«Töpfern» abgesagt' });
    await expect(rows).toHaveCount(1);
    await expect(rows.getByTestId('audit.reason')).toHaveText('Lehrperson fällt aus');
    await expect(rows.getByTestId('audit.action.chip')).toHaveText('Ausnahme');
  });

  test('Nora moves from Geografie: Alpen G1 into G2 with a reason: the targets, live week and lists, everyone told once, one audit row @UJ-17.S37', async ({
    page,
    server,
    mail,
    newPage,
    newTab,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const [nora, mirjam, lukas, petra] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await Promise.all([
      useSession(page, 'karin'),
      useSession(lukas, 'lukas'),
      signInByLink(mirjam, server, mail, seed.people.mirjam.email),
      signIn(petra, server, mail, staff('Petra Lang').email),
    ]);
    await noraAccepts(page, nora, server, mail);
    // G1 (Tue W2, Lukas Meier) and G2 (Tue W3, Petra Lang, at most 8); Zeichnen in G1's window; Französisch on
    // Thursday is no target.
    let g1 = '';
    let g2 = '';
    await withRpc(page, server, async (admin) => {
      const epochId = (await epochOf(admin, 2)).id;
      const geo = await moduleId(admin, 'Geografie: Alpen');
      const at = (first: number) => ({ epochId, weekday: 2, firstWindow: first, lastWindow: first });
      g1 = await offer(admin, geo, 'Lukas Meier', { ...at(2), groupLabel: 'G1' });
      g2 = await offer(admin, geo, 'Petra Lang', { ...at(3), groupLabel: 'G2', maxParticipants: 8 });
      await offer(admin, await moduleId(admin, 'Zeichnen'), 'Ruth Ammann', at(2));
      await offer(admin, await moduleId(admin, 'Französisch B1'), 'Daniel Ryser', { ...at(1), weekday: 4 });
      expect(await enrolFor(admin, await studentId(admin, NORA.name), g1)).toBe(3);
    });
    await server.quiesce();
    // The entry on her behalf told some of them already: the move adds one email each.
    const told = [seed.people.nora.email, seed.people.mirjam.email, seed.people.lukas.email, staff('Petra Lang').email];
    const topic = 'Einschreibung durch die Schule';
    const before = await Promise.all(told.map(async (email) => (await mails(mail, email, topic)).length));
    await nora.goto('/');
    await showEpoch2(nora);
    await expect(weekCell(nora, 2, 2)).toContainText('Geografie: Alpen');
    await lukas.goto(`/modules/offering/${g1}`);
    await expect(lukas.getByTestId('tm.participant.name')).toHaveText([NORA.name]);
    const second = await newTab();
    await second.goto(`/modules/offerings/${g2}`);
    await expect(second.getByTestId('offeringDetail.noParticipants')).toBeVisible();

    // The panel offers the other group of the module and the offering in the same window.
    await page.goto(`/modules/offerings/${g1}`);
    await page.getByTestId('offeringDetail.move.open').click();
    const who = page.getByTestId('offeringDetail.move.who');
    await who.selectOption((await who.locator('option').filter({ hasText: NORA.name }).getAttribute('value'))!);
    await expect(page.getByTestId('offeringDetail.move.to').locator('option')).toHaveText([
      '',
      'Geografie: Alpen · G2 · Di 11:00–12:00 (0 von 8)',
      'Zeichnen · Di 09:45–10:45 (0 bestätigt)',
    ]);
    await page
      .getByTestId('offeringDetail.move.to')
      .selectOption({ label: 'Geografie: Alpen · G2 · Di 11:00–12:00 (0 von 8)' });
    // Without a reason nothing is moved.
    await page.getByTestId('offeringDetail.move.submit').click();
    await expect(page.getByTestId('offeringDetail.move.reasonMissing')).toHaveText(
      'Ohne Begründung wird nicht verschoben.',
    );
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(1);
    await shot('UJ-17.S37', 'OfferingDetail');

    await page.getByTestId('offeringDetail.move.reason').fill('Empfehlung des Coachs');
    await page.getByTestId('offeringDetail.move.submit').click();
    await expect(page.getByTestId('offeringDetail.move.note')).toHaveText(
      `${NORA.name} ist jetzt in Geografie: Alpen · G2. Alle Betroffenen sind informiert.`,
    );
    await expect(page.getByTestId('offeringDetail.noParticipants')).toBeVisible();

    // Live, without a reload: Nora's week, G1's list of its teacher and G2's list in the second tab.
    await expect(weekCell(nora, 2, 3)).toContainText('Geografie: Alpen');
    await expect(weekCell(nora, 2, 2)).not.toContainText('Geografie: Alpen');
    await shot('UJ-17.S37', 'MyWeek', nora);
    await expect(lukas.getByTestId('tm.participants.none')).toBeVisible();
    await shot('UJ-17.S37', 'TeacherModule', lukas);
    await expect(second.getByTestId('offeringDetail.participant.name')).toHaveText([NORA.name]);

    // Nora, her mother, her coach (who also teaches G1) and the teacher of G2 are told once; Karin none.
    const moved = 'von «Geografie: Alpen · G1» nach «Geografie: Alpen · G2» verschoben worden.';
    expect(await notices(nora, 'verschoben')).toEqual([`Du bist ${moved}`]);
    expect(await notices(mirjam, 'verschoben')).toEqual([`${NORA.firstName} ist ${moved}`]);
    expect(await notices(lukas, 'verschoben')).toEqual([`${NORA.name} ist ${moved}`]);
    expect(await notices(petra, 'verschoben')).toEqual([`${NORA.name} ist ${moved}`]);
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.entry.what').filter({ hasText: 'verschoben' })).toHaveCount(0);
    await server.quiesce();
    for (const [i, email] of told.entries()) {
      expect(await mails(mail, email, topic), email).toHaveLength(before[i]! + 1);
    }

    // One audit row: before, after, reason.
    await page.goto('/audit');
    const rows = page.getByTestId('audit.row').filter({ hasText: 'verschoben' });
    await expect(rows).toHaveCount(1);
    await expect(rows.getByTestId('audit.actor')).toHaveText(seed.people.karin.name);
    await expect(rows.getByTestId('audit.change')).toHaveText(
      'Von «Geografie: Alpen · G1» nach «Geografie: Alpen · G2» verschoben',
    );
    await expect(rows.getByTestId('audit.reason')).toHaveText('Empfehlung des Coachs');
  });

  test('Robotik-Labor after the draw gets 10 places instead of 8: the first two on the waitlist move up, leave Töpfern and are told with their family, coach and teachers, nobody else @UJ-17.E43', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    // Everybody names Töpfern (Tue W4, Ruth Ammann, no maximum) as the alternative; the draw puts the three who
    // wait for Robotik-Labor into it.
    let toepfern = '';
    const { world, asked } = await test.step('Prepare the offering and eleven enrolments', () =>
      askedForRobotik(page, newPage, server, mail, async (admin, w) => {
        toepfern = await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', {
          epochId: w.epoch,
          weekday: 2,
          firstWindow: 4,
          lastWindow: 4,
        });
        return toepfern;
      }));
    await test.step('Run the draw', () => windowCloses(server));
    const { robotik, first, second, third, drawn } = await test.step('Check the draw and initial plans', async () => {
      const robotik = world.offerings['robotik']!;
      await page.goto(`/modules/offerings/${robotik}`);
      await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('8 / 8');
      const names = (await page.getByTestId('offeringDetail.waitlist.name').allInnerTexts()).map((n) => n.trim());
      expect(names).toHaveLength(3);
      const [first, second, third] = names.map((n) => asked.find((a) => a.student.name === n)!);
      const drawn = [first!, second!, third!];
      const drawnNames = new Set(drawn.map((a) => a.student.name));
      await Promise.all(
        asked
          .filter((a) => !drawnNames.has(a.student.name))
          .map(({ page: studentPage }) => studentPage.context().close()),
      );
      await Promise.all(
        drawn.map(async (a) => {
          await a.page.goto('/plan');
          await expect(planOption(a.page, 2, 4, 'Töpfern')).toHaveAttribute('aria-checked', 'true');
        }),
      );
      return { robotik, first, second, third, drawn };
    });

    // Those told besides the student: her first guardian with an account, her coach, Simon Hunziker (Robotik-Labor)
    // and Ruth Ammann (Töpfern, the alternative left, as in UJ-17.S41), each with a page signed in before the change.
    const recipientPages = new Map<string, Page>([
      [first!.student.email, first!.page],
      [second!.student.email, second!.page],
    ]);
    const simon = simonEmail();
    const ruth = staff('Ruth Ammann').email;
    // One page per person, even when a coach also teaches: each person signs in once.
    const signIns = new Map<string, (recipient: Page) => Promise<void>>();
    const signInOnce = (email: string, perform: (recipient: Page) => Promise<void>) => {
      if (!recipientPages.has(email) && !signIns.has(email)) signIns.set(email, perform);
    };
    for (const a of [first!, second!]) {
      const guardianEmail = guardianOf(a.student.name).email;
      signInOnce(guardianEmail, (recipient) => signInByLink(recipient, server, mail, guardianEmail));
      const coach = a.student.coach;
      const email = coachEmail(coach);
      signInOnce(email, (recipient) =>
        coach === 'Lukas Meier' ? useSession(recipient, 'lukas') : signIn(recipient, server, mail, email),
      );
    }
    signInOnce(simon, (recipient) => signIn(recipient, server, mail, simon));
    signInOnce(ruth, (recipient) => signIn(recipient, server, mail, ruth));
    const signedIn = await test.step('Sign in notice recipients', () =>
      Promise.all(
        [...signIns].map(async ([email, perform]) => {
          const recipient = await newPage();
          await perform(recipient);
          return [email, recipient] as const;
        }),
      ));
    for (const [email, recipient] of signedIn) recipientPages.set(email, recipient);
    // Whoever is told of a promotion also has its neutral email: the student, her guardian, her coach and the two teachers.
    const expected = new Map<string, number>();
    for (const a of [first!, second!]) {
      for (const email of new Set([...familyEmails(a.student), simon, ruth])) {
        expected.set(email, (expected.get(email) ?? 0) + 1);
      }
    }
    const topic = 'Ergebnis der Ziehung';
    const before = new Map(
      await Promise.all(
        [...expected.keys()].map(async (email) => [email, (await mails(mail, email, topic)).length] as const),
      ),
    );

    // The school admin raises the maximum; no reason is asked.
    await test.step('Raise the maximum and check OfferingEdit', async () => {
      await page.goto(`/modules/offerings/${robotik}`);
      await page.getByTestId('offeringDetail.edit').click();
      await page.getByTestId('offeringEdit.reopen').click();
      await page.getByTestId('offeringEdit.max').fill('10');
      await expect(page.getByTestId('offeringEdit.capacity')).toHaveCount(0);
      await page.getByTestId('offeringEdit.saveChange').click();
      await expect(page.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');
      await shot('UJ-17.E43', 'OfferingEdit');
    });

    // The first two in lottery order are confirmed; the third is first on the waitlist now.
    await test.step('Verify capacity and check OfferingDetail', async () => {
      await page.goto(`/modules/offerings/${robotik}`);
      await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('10 / 10');
      await expect(page.getByTestId('offeringDetail.waitlist.name')).toHaveText([third!.student.name]);
      await expect(
        page.getByTestId('offeringDetail.participant.name').filter({ hasText: first!.student.name }),
      ).toHaveCount(1);
      await expect(
        page.getByTestId('offeringDetail.participant.name').filter({ hasText: second!.student.name }),
      ).toHaveCount(1);
      await shot('UJ-17.E43', 'OfferingDetail');
    });

    await test.step('Verify plans, notices and mail', async () => {
      // They left Töpfern, the alternative the draw gave them; the third is still in it, as she waits in Robotik-Labor.
      await Promise.all([
        ...[first!, second!].map(async (a) => {
          await a.page.goto('/plan');
          await expect(planOption(a.page, 2, 4, 'Robotik-Labor').getByTestId('plan.option.chip')).toHaveText(
            'Bestätigt',
          );
          await expect(planOption(a.page, 2, 4, 'Töpfern')).toHaveAttribute('aria-checked', 'false');
        }),
        (async () => {
          await third!.page.goto('/plan');
          await expect(planOption(third!.page, 2, 4, 'Töpfern')).toHaveAttribute('aria-checked', 'true');
          await expect(planOption(third!.page, 2, 4, 'Robotik-Labor').getByTestId('plan.option.chip')).toHaveText(
            'Warteliste',
          );
        })(),
      ]);

      // Each promoted student, her family, her coach and the teachers have the notice of a promotion, once each.
      const moved = (who: string) => `${who} ist von der Warteliste in «Robotik-Labor» nachgerückt.`;
      const expectedNotices = new Map<string, string[]>();
      for (const a of [first!, second!]) {
        const perPerson = new Map<string, string>([
          [a.student.email, 'Du bist von der Warteliste in «Robotik-Labor» nachgerückt.'],
          [guardianOf(a.student.name).email, moved(a.student.firstName)],
          [coachEmail(a.student.coach), moved(a.student.name)],
          [simon, moved(a.student.name)],
          [ruth, moved(a.student.name)],
        ]);
        for (const [email, text] of perPerson) {
          expectedNotices.set(email, [...(expectedNotices.get(email) ?? []), text]);
        }
      }
      await Promise.all(
        [...expectedNotices].map(async ([email, expected]) => {
          const recipient = recipientPages.get(email);
          expect(recipient, email).toBeDefined();
          expect((await notices(recipient!, 'nachgerückt')).sort(), email).toEqual(expected.sort());
        }),
      );
      // The third student and Karin, who raised it, are told nothing.
      await Promise.all([
        (async () => {
          await third!.page.goto('/notifications');
          await expect(
            third!.page.getByTestId('notifications.entry.what').filter({ hasText: 'nachgerückt' }),
          ).toHaveCount(0);
        })(),
        (async () => {
          await page.goto('/notifications');
          await expect(page.getByTestId('notifications.entry.what').filter({ hasText: 'nachgerückt' })).toHaveCount(0);
        })(),
      ]);
      const pagesToClose = new Set<Page>([...drawn.map((a) => a.page), ...recipientPages.values()]);
      await Promise.all([...pagesToClose].map((recipient) => recipient.context().close()));
      await server.quiesce();
      await Promise.all(
        [...expected].map(async ([email, n]) => {
          expect(await mails(mail, email, topic), email).toHaveLength(before.get(email)! + n);
        }),
      );
    });
  });
});

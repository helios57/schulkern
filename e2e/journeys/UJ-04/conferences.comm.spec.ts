import type { Locator } from '@playwright/test';
import { ConferenceServiceDefinition } from '../../../frontend/src/gen/schulkern/comm/v1/conferences';
import {
  CLASS,
  LEO,
  MAEL,
  RETO,
  SANDRA,
  apart,
  at,
  call,
  day,
  key,
  offerConference,
  refusal,
} from '../../fixtures/comm';
import { ROUND_DAY, listed, makeRound, offerFor, openRound, rowIn } from '../../fixtures/conference-rounds';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { guardianAccepts } from '../../fixtures/week';

// UJ-04.S3, S10, S42, S50, S51, E1 and E9 (slice 8A.6): single appointments that a teacher offers, and what a family does with a booked conference.
// Board Conferences.

const { mirjam, lukas, nora } = seed.people;
const WHEN = 'Mittwoch, 07.10.2026';
/** What the family and, where somebody else offers it, the teacher read of a new appointment. */
const offered = (child: string, time: string) =>
  `Terminvorschlag für ein Gespräch zu ${child} mit ${lukas.name}: 07.10.2026, ${time}.`;

test.describe('UJ-04 conferences with parents', () => {
  test('siblings at the same time: the warning, and booking anyway @UJ-04.S3 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-28T09:00:00+02:00');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await offerConference(teacher, server, LEO.name);
    const other = await newPage();
    await useSession(other, 'karin');
    const norah = seed.roster.students.find((s) => s.email === nora.email)!;
    await offerConference(other, server, `${norah.firstName} ${norah.lastName}`, { teacher: norah.classTeacher });
    await teacher.goto('/post/conferences');
    const row = teacher.getByTestId('conferences.row');
    await expect(row).toContainText('Noch nicht gebucht');

    // Leo at 16:00: Lukas sees it live.
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post/conferences');
    const first = page.getByTestId('conferences.offer').filter({ hasText: `Gespräch mit ${lukas.name}` });
    await first.getByTestId('conferences.slot').click();
    await first.getByTestId('conferences.topic').fill('Lesen zu Hause');
    await shot('UJ-04.S3', 'Conferences');
    await first.getByTestId('conferences.book').click();
    await expect(page.getByTestId('conferences.note')).toHaveText(
      `Gebucht: ${LEO.firstName}, ${WHEN}, 16:00. ${lukas.name} wird informiert.`,
    );
    await expect(row).toContainText(LEO.name);
    await expect(row).toContainText(mirjam.name);
    await expect(row).toContainText('«Lesen zu Hause»');
    await shot('UJ-04.S3', 'Conferences', teacher);

    // Her sister at 16:00 too: nothing is booked before she says so.
    const second = page.getByTestId('conferences.offer');
    await expect(second).toHaveCount(1);
    await second.getByTestId('conferences.slot').click();
    await second.getByTestId('conferences.book').click();
    await expect(second.getByTestId('conferences.overlap')).toContainText('Du hast um 16:00 schon ein Gespräch');
    await expect(second.getByTestId('conferences.overlap')).toContainText(`${LEO.firstName} bei ${lukas.name}`);
    await expect(second.getByTestId('conferences.next')).toHaveCount(0);
    await expect(page.getByTestId('conferences.booking')).toHaveCount(1);
    await expect(second.getByTestId('conferences.anyway')).toHaveText('Trotzdem 16:00 buchen');
    await shot('UJ-04.S3', 'Conferences');
    await second.getByTestId('conferences.anyway').click();
    await expect(page.getByTestId('conferences.booking')).toHaveCount(2);
    await expect(page.getByTestId('conferences.booking').last()).toContainText(`${WHEN}, 16:00–16:30`);
    await expect(page.getByTestId('conferences.offer')).toHaveCount(0);
  });

  test('separated parents have an appointment each and never learn of the other @UJ-04.S10', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-28T09:00:00+02:00');
    const office = await newPage();
    await useSession(office, 'andrea');
    await apart(office, server);
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await offerConference(teacher, server, MAEL.name, { startsAt: '17:00' });
    await guardianAccepts(office, page, server, mail, RETO);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/post/conferences');
    await expect(sandra.getByTestId('conferences.slot')).toHaveText('17:00');

    await page.goto('/post/conferences');
    await page.getByTestId('conferences.slot').click();
    await page.getByTestId('conferences.book').click();
    await expect(page.getByTestId('conferences.booking')).toContainText(`${WHEN}, 17:00–17:30`);
    await shot('UJ-04.S10', 'Conferences');
    // Sandra sees that it is taken, not by whom, and Lukas offers her one of her own.
    await expect(sandra.getByTestId('conferences.taken')).toHaveText(/17:00\s*vergeben/);
    await expect(sandra.getByTestId('conferences.full')).toHaveText(
      'Alle Termine sind vergeben. Frag die Lehrperson nach einem weiteren Termin.',
    );
    await expect(sandra.getByTestId('conferences.offer')).not.toContainText(RETO.name);
    await shot('UJ-04.S10', 'Conferences', sandra);
    await offerConference(teacher, server, MAEL.name, { startsAt: '17:30' });
    await sandra.getByTestId('conferences.slot').filter({ hasText: '17:30' }).click();
    await sandra.getByTestId('conferences.book').click();
    await expect(sandra.getByTestId('conferences.booking')).toContainText(`${WHEN}, 17:30–18:00`);
    await expect(sandra.getByTestId('conferences.booking')).not.toContainText(RETO.name);
    await expect(page.getByTestId('conferences.booking')).toHaveCount(1);
    await expect(page.getByTestId('conferences.booking')).not.toContainText(SANDRA.name);

    await teacher.goto('/post/conferences');
    const at17 = teacher.getByTestId('conferences.row').first();
    await expect(at17).toContainText(RETO.name);
    await expect(teacher.getByTestId('conferences.row').last()).toContainText(SANDRA.name);
    await server.quiesce();
    const told = await noticeList(sandra);
    expect(told[0]).toBe(offered(MAEL.firstName, '17:30'));
    expect(told.filter((n) => n.includes('gebucht'))).toEqual([]);

    // Reto cancels: the appointment is free again, and Lukas is told.
    await sandra.goto('/post/conferences');
    await expect(sandra.getByTestId('conferences.booking')).toHaveCount(1);
    await page.getByTestId('conferences.cancel').click();
    await expect(page.getByTestId('conferences.note')).toHaveText(
      `Abgesagt: ${MAEL.firstName} bei ${lukas.name}, ${WHEN}, 17:00. Die Lehrperson wird informiert.`,
    );
    await expect(page.getByTestId('conferences.slot').filter({ hasText: '17:00' })).toBeEnabled();
    await expect(at17).toContainText('Noch nicht gebucht');
    await server.quiesce();
    expect((await noticeList(teacher))[0]).toBe(
      `Gespräch zu ${MAEL.firstName} mit ${lukas.name} am 07.10.2026, 17:00: abgesagt.`,
    );
    await shot('UJ-04.S10', 'Notifications', teacher);
  });

  test('a teacher offers an appointment and cancels it once booked @UJ-04.S42 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-28T09:00:00+02:00');
    await useSession(page, 'lukas');
    await page.goto('/post');
    await page.getByTestId('comm.tab.conferences').click();
    await expect(page.getByTestId('conferences.empty')).toBeVisible();
    const offer = async (time: string) => {
      await page.getByTestId('conferences.create').click();
      await page.getByTestId('conferences.form.student').selectOption({ label: `${LEO.name}, ${CLASS}` });
      await page.getByTestId('conferences.form.day').fill('07.10.2026');
      await page.getByTestId('conferences.form.first').fill(time);
      await page.getByTestId('conferences.form.room').selectOption({ label: 'Zimmer 3' });
    };
    await page.getByTestId('conferences.create').click();
    await page.getByTestId('conferences.form.offer').click();
    await expect(page.getByTestId('conferences.form')).toContainText('Wähle ein Kind.');
    await page.getByTestId('conferences.form.cancel').click();
    await offer('16:00');
    await shot('UJ-04.S42', 'Conferences');
    await page.getByTestId('conferences.form.offer').click();
    const row = page.getByTestId('conferences.row');
    await expect(row).toContainText(`${LEO.name}`);
    await expect(row).toContainText('Noch nicht gebucht');
    await expect(row).toContainText('bis 16:30 · Zimmer 3');
    await server.quiesce();

    // Mirjam reads it in her notices and by email, and books.
    const guardian = await newPage();
    await signInByLink(guardian, server, mail, mirjam.email);
    expect(await noticeList(guardian)).toEqual([offered(LEO.firstName, '16:00')]);
    const mails = (await mail.to(mirjam.email)).filter((m) => m.text.includes('Elterngespräch'));
    expect(mails).toHaveLength(1);
    await guardian.getByTestId('notifications.entry').first().getByRole('link').click();
    await guardian.getByTestId('notice.go').click();
    await guardian.getByTestId('conferences.slot').click();
    await guardian.getByTestId('conferences.book').click();
    await expect(row).toContainText(mirjam.name);

    // Lukas cancels it with a message and takes the appointment back.
    await row.getByTestId('conferences.row.cancel').click();
    await expect(page.getByTestId('conferences.ask.what')).toHaveText(
      `${LEO.name} mit ${mirjam.name}, ${WHEN}, 16:00–16:30`,
    );
    await expect(page.getByTestId('conferences.ask.remove')).toBeChecked();
    await page.getByTestId('conferences.ask.message').fill('Ich bin an diesem Nachmittag an einer Weiterbildung.');
    await shot('UJ-04.S42', 'Conferences');
    await page.getByTestId('conferences.ask.confirm').click();
    await expect(page.getByTestId('conferences.empty')).toBeVisible();

    // Mirjam reads it live, and nobody can book the removed one.
    const gone = guardian.getByTestId('conferences.gone');
    await expect(gone).toContainText(`${lukas.name} hat das Gespräch vom 07.10.2026, 16:00, abgesagt.`);
    await expect(gone).toContainText('«Ich bin an diesem Nachmittag an einer Weiterbildung.»');
    await expect(gone).toContainText('Du bekommst Bescheid, sobald es einen neuen gibt.');
    await expect(guardian.getByTestId('conferences.booking')).toHaveCount(0);
    await expect(guardian.getByTestId('conferences.note')).toHaveCount(0);
    await expect(guardian.getByTestId('conferences.slot')).toHaveCount(0);
    await shot('UJ-04.S42', 'Conferences', guardian);

    // A new appointment, booked, answers the cancellation.
    await at(server, '2026-09-28T09:05:00+02:00');
    await offer('16:30');
    await page.getByTestId('conferences.form.offer').click();
    await guardian.getByTestId('conferences.slot').filter({ hasText: '16:30' }).click();
    await guardian.getByTestId('conferences.book').click();
    await expect(gone).toHaveCount(0);
    await expect(row).toContainText(mirjam.name);
    await server.quiesce();
    expect((await noticeList(guardian)).slice(0, 2)).toEqual([
      offered(LEO.firstName, '16:30'),
      `Gespräch zu ${LEO.firstName} mit ${lukas.name} am 07.10.2026, 16:00: abgesagt.`,
    ]);
    await shot('UJ-04.S42', 'Notifications', guardian);
    // The one who cancelled reads of her bookings, not of his own cancellation.
    const booked = (time: string) => `Gespräch zu ${LEO.firstName} am 07.10.2026, ${time}: gebucht.`;
    expect(await noticeList(page)).toEqual([booked('16:30'), booked('16:00')]);
  });

  test('the office offers for a teacher and enters a parent @UJ-04.S50 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-28T09:00:00+02:00');
    await useSession(page, 'andrea');
    await apart(page, server);
    await page.goto('/post/conferences');
    await page.getByTestId('conferences.create').click();
    await page.getByTestId('conferences.form.teacher').selectOption({ label: lukas.name });
    await page.getByTestId('conferences.form.student').selectOption({ label: `${MAEL.name}, ${CLASS}` });
    await page.getByTestId('conferences.form.day').fill('07.10.2026');
    await shot('UJ-04.S50', 'Conferences');
    await page.getByTestId('conferences.form.offer').click();
    const days = page.getByTestId('conferences.day');
    await expect(days).toContainText(`${WHEN} · ${lukas.name}`);
    await server.quiesce();
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    expect(await noticeList(teacher)).toEqual([offered(MAEL.firstName, '16:00')]);
    // What the teacher offers stands there live.
    await offerConference(teacher, server, LEO.name, { day: day(2026, 10, 8) });
    await expect(days).toHaveCount(2);

    // Reto calls: of two households nobody is ticked in advance.
    await days.first().getByTestId('conferences.row.enter').click();
    await expect(page.getByTestId('conferences.ask.what')).toContainText(MAEL.name);
    await expect(page.getByTestId('conferences.enter.guardian')).toHaveCount(2);
    for (const name of [RETO.name, SANDRA.name]) await expect(page.getByLabel(name)).not.toBeChecked();
    await page.getByLabel(RETO.name).check();
    await shot('UJ-04.S50', 'Conferences');
    await page.getByTestId('conferences.ask.confirm').click();
    await expect(days.first().getByTestId('conferences.row')).toContainText(RETO.name);
    await expect(days.first().getByTestId('conferences.row')).not.toContainText(SANDRA.name);
    await server.quiesce();
    expect((await noticeList(teacher))[0]).toBe(
      `Gespräch zu ${MAEL.firstName} mit ${lukas.name} am 07.10.2026, 16:00: für dich eingetragen.`,
    );
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    expect(await noticeList(sandra)).toEqual([offered(MAEL.firstName, '16:00')]);
    await shot('UJ-04.S50', 'Notifications', teacher);
  });

  test('a guardian moves her conference in one step @UJ-04.S51 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    const id = await makeRound(office, server);
    await openRound(office, server, id);
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post/conferences');
    const leo = offerFor(page, LEO.firstName);
    await leo.getByTestId('conferences.slot').filter({ hasText: '08:00' }).click();
    await leo.getByTestId('conferences.book').click();
    await page.getByTestId('conferences.move').click();
    await leo.getByTestId('conferences.slot').filter({ hasText: '08:25' }).click();
    await expect(leo.getByTestId('conferences.book')).toHaveText('Auf 08:25 verschieben');
    await shot('UJ-04.S51', 'Conferences');

    // Another family is faster: she reads it live, and hers stands.
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/post/conferences');
    await sandra.getByTestId('conferences.slot').filter({ hasText: '08:25' }).click();
    await sandra.getByTestId('conferences.book').click();
    await expect(leo.getByTestId('conferences.lost')).toHaveText(
      'Den Termin um 08:25 gibt es nicht mehr. Die nächsten freien Termine sind 08:50 und 09:15.',
    );
    await expect(page.getByTestId('conferences.booking')).toContainText('08:00–08:20');
    await leo.getByTestId('conferences.slot').filter({ hasText: '09:15' }).click();
    await leo.getByTestId('conferences.book').click();
    await expect(page.getByTestId('conferences.note')).toHaveText(
      `Verschoben: ${LEO.firstName}, Mittwoch, ${ROUND_DAY}, 09:15. ${lukas.name} wird informiert.`,
    );
    await expect(page.getByTestId('conferences.booking')).toHaveCount(1);
    await expect(page.getByTestId('conferences.booking')).toContainText('09:15–09:35');
    await expect(sandra.getByTestId('conferences.booking')).toContainText('08:25–08:45');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto(`/post/conferences/rounds/${id}`);
    await expect(rowIn(teacher, listed(LEO))).toContainText(`${ROUND_DAY}, 09:15`);
    await server.quiesce();
    expect((await noticeList(teacher))[0]).toBe(
      `Gespräch zu ${LEO.firstName} mit ${lukas.name}: neu am ${ROUND_DAY}, 09:15 statt am ${ROUND_DAY}, 08:00.`,
    );
    await shot('UJ-04.S51', 'Notifications', teacher);
  });

  test('two book the same appointment at once, one wins @UJ-04.E1', async ({ page, server, mail, newPage, shot }) => {
    await at(server, '2026-09-28T09:00:00+02:00');
    const office = await newPage();
    await useSession(office, 'andrea');
    await apart(office, server);
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await offerConference(teacher, server, MAEL.name);
    const sandra = await newPage();
    await guardianAccepts(office, page, server, mail, RETO);
    await signInByLink(sandra, server, mail, SANDRA.email);
    const book = async (who: typeof page) => {
      const { conferences } = await call(who, server, ConferenceServiceDefinition, 'listFamilyConferences', {});
      const { slots, studentId } = conferences[0]!;
      const request = { idempotencyKey: key(), slotId: slots[0]!.slotId, studentId };
      return () => call(who, server, ConferenceServiceDefinition, 'bookConference', request);
    };
    const pages = [page, sandra];
    for (const who of pages) {
      await who.goto('/post/conferences');
      await expect(who.getByTestId('conferences.slot')).toHaveText('16:00');
    }
    // Both calls leave before either answer is there.
    const calls = await Promise.all(pages.map(book));
    const [a, b] = await Promise.all(
      calls.map((send) =>
        send().then(
          () => 'won',
          (e: { code: number; message: string }) => `${e.code}:${e.message}`,
        ),
      ),
    );
    expect([a, b].sort()).toEqual(['6:taken', 'won']);
    const [slow, winner] = a === 'won' ? [sandra, page] : [page, sandra];
    await expect(winner.getByTestId('conferences.booking')).toContainText('16:00–16:30');
    await expect(slow.getByTestId('conferences.taken')).toHaveText(/16:00\s*vergeben/);
    await expect(slow.getByTestId('conferences.booking')).toHaveCount(0);

    // It is free again, and someone takes it while her page has not heard of it yet: she reads why.
    await winner.getByTestId('conferences.cancel').click();
    await slow.getByTestId('conferences.slot').click();
    await slow.context().setOffline(true);
    await (
      await book(winner)
    )();
    await slow.getByTestId('conferences.book').click();
    await slow.context().setOffline(false);
    await expect(slow.getByTestId('conferences.lost')).toHaveText(
      '16:00 wurde eben von jemand anderem gebucht. Alle Termine sind vergeben. Frag die Lehrperson nach einem weiteren Termin.',
    );
    await shot('UJ-04.E1', 'Conferences', slow);
  });

  test('one of two parents signs off and joins again @UJ-04.E9', async ({ page, server, mail, newPage, shot }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    const reto = await newPage();
    await guardianAccepts(office, reto, server, mail, RETO);
    const id = await makeRound(office, server);
    await openRound(office, server, id);
    await signInByLink(page, server, mail, SANDRA.email);
    await page.goto('/post/conferences');
    await page.getByTestId('conferences.slot').filter({ hasText: '08:00' }).click();
    await page.getByTestId('conferences.book').click();
    const [hers, his] = [page, reto].map((p) => p.getByTestId('conferences.booking')) as [Locator, Locator];
    await expect(hers).toContainText(`gemeinsam mit ${RETO.name}`);

    // In a round both come together. Reto signs off, and the conference stays for Sandra.
    await reto.goto('/post/conferences');
    await reto.getByTestId('conferences.cancel').click();
    await expect(his).toHaveCount(0);
    await expect(hers).toHaveCount(1);
    await expect(hers).not.toContainText(RETO.name);
    await reto.getByTestId('conferences.slot').filter({ hasText: '08:25' }).click();
    await reto.getByTestId('conferences.book').click();
    await expect(reto.getByTestId('conferences.join.banner')).toContainText(
      `${MAEL.firstName} hat schon ein Gespräch (08:00)`,
    );
    await shot('UJ-04.E9', 'Conferences', reto);
    await reto.getByTestId('conferences.join').click();
    await expect(reto.getByTestId('conferences.note')).toHaveText(
      `Du bist beim Gespräch um 08:00 dabei. ${lukas.name} wird informiert.`,
    );
    await expect(his).toContainText(`gemeinsam mit ${SANDRA.name}`);
    await expect(hers).toContainText(`gemeinsam mit ${RETO.name}`);
    await server.quiesce();
    const joined = `Gespräch zu ${MAEL.firstName} am ${ROUND_DAY}, 08:00: Der andere Elternteil kommt auch.`;
    const less = `Gespräch zu ${MAEL.firstName} am ${ROUND_DAY}, 08:00: Ein Elternteil kommt nicht mehr, das Gespräch bleibt.`;
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    for (const p of [page, teacher]) expect((await noticeList(p)).slice(0, 2)).toEqual([joined, less]);

    // A second conference of the round for the child is the teacher's to decide: he is asked once.
    await offerConference(teacher, server, MAEL.name, { day: day(2027, 2, 11), roundId: id });
    await teacher.goto('/post/conferences');
    const row = teacher.getByTestId('conferences.row');
    await row.getByTestId('conferences.row.enter').click();
    await teacher.getByLabel(SANDRA.name).check();
    await teacher.getByLabel(RETO.name).uncheck();
    await teacher.getByTestId('conferences.ask.confirm').click();
    await expect(teacher.getByTestId('conferences.enter.warned')).toContainText(
      `${MAEL.name} hat in dieser Runde schon ein Gespräch.`,
    );
    await shot('UJ-04.E9', 'Conferences', teacher);
    await teacher.getByTestId('conferences.ask.confirm').click();
    await expect(row).toContainText(SANDRA.name);

    // Another family is refused where it is not hers to join or to offer.
    const other = await newPage();
    await signInByLink(other, server, mail, mirjam.email);
    const theirs = (await call(reto, server, ConferenceServiceDefinition, 'listFamilyConferences', {})).bookings[0]!;
    const request = { idempotencyKey: key(), bookingId: theirs.bookingId };
    const denied = call(other, server, ConferenceServiceDefinition, 'joinConference', request);
    expect(await refusal(denied)).toBe('7:booking');
    const offer = call(other, server, ConferenceServiceDefinition, 'offerConference', {
      idempotencyKey: key(),
      studentId: theirs.studentId,
      day: day(2027, 2, 12),
      startsAt: '19:30',
      minutes: 30,
    });
    expect(await refusal(offer)).toMatch(/^7:/);
  });
});

import { AudienceKind } from '../../../frontend/src/gen/schulkern/comm/v1/announcements';
import { ConferenceServiceDefinition } from '../../../frontend/src/gen/schulkern/comm/v1/conferences';
import { CLASS, LEO, MAEL, RETO, SANDRA, apart, at, call, day, key, offerSlots, refusal } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { guardianAccepts } from '../../fixtures/week';

// UJ-04.S3, S10, S42, E1 and E9 (slice 8A.6): conferences with parents, offered by the teacher and booked live by the families.
// Board Conferences.

const { mirjam, lukas, nora } = seed.people;
const WHEN = 'Mittwoch, 07.10.2026';

test.describe('UJ-04 conferences with parents', () => {
  test('siblings at the same time: the next free slot is offered @UJ-04.S3 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-28T09:00:00+02:00');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await offerSlots(teacher, server);
    const other = await newPage();
    await useSession(other, 'karin');
    const norah = seed.roster.students.find((s) => s.email === nora.email)!;
    await offerSlots(other, server, { teacher: norah.classTeacher });
    await server.quiesce();
    await teacher.goto('/post/conferences');
    await expect(teacher.getByTestId('conferences.count')).toHaveText('0 / 6 gebucht');

    // Leo at 16:00: Lukas sees it live.
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post/conferences');
    const first = page.getByTestId('conferences.offer').filter({ hasText: `Gespräch mit ${lukas.name}` });
    await first.getByTestId('conferences.slot').filter({ hasText: '16:00' }).click();
    await first.getByTestId('conferences.topic').fill('Lesen zu Hause');
    await shot('UJ-04.S3', 'Conferences');
    await first.getByTestId('conferences.book').click();
    await expect(page.getByTestId('conferences.offer.apart')).toHaveCount(0);
    await expect(page.getByTestId('conferences.note')).toHaveText(
      `Gebucht: ${LEO.firstName}, ${WHEN}, 16:00. ${lukas.name} wird informiert.`,
    );
    await expect(teacher.getByTestId('conferences.count')).toHaveText('1 / 6 gebucht');
    const row = teacher.getByTestId('conferences.row').filter({ hasText: '16:00' });
    await expect(row).toContainText(LEO.name);
    await expect(row).toContainText(mirjam.name);
    await expect(row).toContainText('«Lesen zu Hause»');
    await shot('UJ-04.S3', 'Conferences', teacher);

    // Her sister at 16:00 too: the warning names both ways.
    const second = page.getByTestId('conferences.offer');
    await expect(second).toHaveCount(1);
    await second.getByTestId('conferences.slot').filter({ hasText: '16:00' }).click();
    await second.getByTestId('conferences.book').click();
    await expect(second.getByTestId('conferences.overlap')).toContainText('Du hast um 16:00 schon ein Gespräch');
    await expect(second.getByTestId('conferences.overlap')).toContainText('Der nächste freie Termin ist 16:30.');
    await expect(second.getByTestId('conferences.anyway')).toHaveText('Trotzdem 16:00 buchen');
    await shot('UJ-04.S3', 'Conferences');
    await second.getByTestId('conferences.next').click();
    await expect(page.getByTestId('conferences.booking')).toHaveCount(2);
    await expect(page.getByTestId('conferences.booking').last()).toContainText(`${WHEN}, 16:30–17:00`);
    await expect(page.getByTestId('conferences.offer')).toHaveCount(0);
  });

  test('separated parents have a slot each and never learn of the other @UJ-04.S10', async ({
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
    await offerSlots(teacher, server);
    await guardianAccepts(office, page, server, mail, RETO);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/post/conferences');
    await expect(sandra.getByTestId('conferences.offer.apart')).toHaveText(
      'Ihr könnt beide einen eigenen Termin buchen. Der andere Elternteil sieht deine Buchung nicht.',
    );

    await page.goto('/post/conferences');
    await page.getByTestId('conferences.slot').filter({ hasText: '17:00' }).click();
    await page.getByTestId('conferences.book').click();
    await expect(page.getByTestId('conferences.booking')).toContainText(`${WHEN}, 17:00–17:30`);
    await shot('UJ-04.S10', 'Conferences');
    // Sandra sees a taken slot, not whose it is, and books her own.
    await expect(sandra.getByTestId('conferences.taken')).toHaveText(/17:00\s*vergeben/);
    await expect(sandra.getByTestId('conferences.booking')).toHaveCount(0);
    await sandra.getByTestId('conferences.slot').filter({ hasText: '17:30' }).click();
    await sandra.getByTestId('conferences.book').click();
    await expect(sandra.getByTestId('conferences.booking')).toContainText(`${WHEN}, 17:30–18:00`);
    await expect(sandra.getByTestId('conferences.booking')).not.toContainText(RETO.name);
    await expect(page.getByTestId('conferences.booking')).toHaveCount(1);
    await expect(page.getByTestId('conferences.booking')).not.toContainText(SANDRA.name);

    await teacher.goto('/post/conferences');
    await expect(teacher.getByTestId('conferences.row').filter({ hasText: '17:00' })).toContainText(RETO.name);
    await expect(teacher.getByTestId('conferences.row').filter({ hasText: '17:30' })).toContainText(SANDRA.name);
    await server.quiesce();
    const told = await noticeList(sandra);
    expect(told[0]).toBe(`Elterngespräche mit ${lukas.name} am 07.10.2026: Die Termine sind aufgeschaltet.`);
    expect(told.filter((n) => n.includes('gebucht'))).toEqual([]);

    // Reto cancels: 17:00 is free again for the others, and Lukas is told.
    await sandra.goto('/post/conferences');
    await expect(sandra.getByTestId('conferences.booking')).toHaveCount(1);
    await page.getByTestId('conferences.cancel').click();
    await expect(page.getByTestId('conferences.note')).toHaveText(
      `Abgesagt: ${MAEL.firstName} bei ${lukas.name}, ${WHEN}, 17:00. Die Lehrperson wird informiert.`,
    );
    await expect(page.getByTestId('conferences.slot').filter({ hasText: '17:00' })).toBeEnabled();
    await expect(teacher.getByTestId('conferences.row').filter({ hasText: '17:00' })).toContainText('Frei');
    await server.quiesce();
    expect((await noticeList(teacher))[0]).toBe(
      `Gespräch zu ${MAEL.firstName} mit ${lukas.name} am 07.10.2026, 17:00: abgesagt.`,
    );
    await shot('UJ-04.S10', 'Notifications', teacher);
  });

  test('a teacher offers slots and cancels a booked one @UJ-04.S42 @phone', async ({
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
    await page.getByTestId('conferences.create').click();
    await page.getByTestId('conferences.form.day').fill('07.10.2026');
    await page.getByTestId('conferences.form.room').selectOption({ label: 'Zimmer 3' });
    await expect(page.getByTestId('conferences.form.class')).toBeChecked();
    await expect(page.getByTestId('conferences.form.separate')).toBeChecked();
    await expect(page.getByTestId('conferences.form.preview')).toHaveText(
      '16:00 · 16:30 · 17:00 · 17:30 · 18:00 · 18:30',
    );
    await shot('UJ-04.S42', 'Conferences');
    await page.getByTestId('conferences.form.publish').click();
    await expect(page.getByTestId('conferences.count')).toHaveText('0 / 6 gebucht');
    await expect(page.getByTestId('conferences.series.meta')).toHaveText(`${CLASS} · Zimmer 3 · 30 Minuten`);
    await server.quiesce();

    // Mirjam reads it in her notices and by email, and books.
    const guardian = await newPage();
    await signInByLink(guardian, server, mail, mirjam.email);
    expect(await noticeList(guardian)).toEqual([
      `Elterngespräche mit ${lukas.name} am 07.10.2026: Die Termine sind aufgeschaltet.`,
    ]);
    const mails = (await mail.to(mirjam.email)).filter((m) => m.text.includes('Elterngespräch'));
    expect(mails).toHaveLength(1);
    await guardian.getByTestId('notifications.entry').first().getByRole('link').click();
    await guardian.getByTestId('notice.go').click();
    await guardian.getByTestId('conferences.slot').filter({ hasText: '16:00' }).click();
    await guardian.getByTestId('conferences.book').click();
    await expect(page.getByTestId('conferences.count')).toHaveText('1 / 6 gebucht');

    // Lukas cancels it with a message and takes the slot back.
    await page.getByTestId('conferences.row').first().getByTestId('conferences.row.cancel').click();
    await expect(page.getByTestId('conferences.ask.what')).toHaveText(
      `${LEO.name} mit ${mirjam.name}, ${WHEN}, 16:00–16:30`,
    );
    await expect(page.getByTestId('conferences.ask.remove')).toBeChecked();
    await page.getByTestId('conferences.ask.message').fill('Ich bin an diesem Nachmittag an einer Weiterbildung.');
    await shot('UJ-04.S42', 'Conferences');
    await page.getByTestId('conferences.ask.confirm').click();
    await expect(page.getByTestId('conferences.count')).toHaveText('0 / 5 gebucht');

    // Mirjam reads it live, chooses a new slot, and nobody can book the removed one.
    await expect(guardian.getByTestId('conferences.gone')).toContainText(
      `${lukas.name} hat das Gespräch vom 07.10.2026, 16:00, abgesagt.`,
    );
    await expect(guardian.getByTestId('conferences.gone')).toContainText(
      '«Ich bin an diesem Nachmittag an einer Weiterbildung.»',
    );
    await expect(guardian.getByTestId('conferences.booking')).toHaveCount(0);
    await expect(guardian.getByTestId('conferences.note')).toHaveCount(0);
    await expect(guardian.getByTestId('conferences.slot').filter({ hasText: '16:00' })).toHaveCount(0);
    await shot('UJ-04.S42', 'Conferences', guardian);
    await guardian.getByTestId('conferences.slot').filter({ hasText: '16:30' }).click();
    await guardian.getByTestId('conferences.book').click();
    await expect(guardian.getByTestId('conferences.gone')).toHaveCount(0);
    await expect(page.getByTestId('conferences.count')).toHaveText('1 / 5 gebucht');
    await server.quiesce();
    expect((await noticeList(guardian))[0]).toBe(
      `Gespräch zu ${LEO.firstName} mit ${lukas.name} am 07.10.2026, 16:00: abgesagt.`,
    );
    await shot('UJ-04.S42', 'Notifications', guardian);
    // The one who cancelled reads of her bookings, not of his own cancellation.
    const booked = (time: string) => `Gespräch zu ${LEO.firstName} am 07.10.2026, ${time}: gebucht.`;
    expect(await noticeList(page)).toEqual([booked('16:30'), booked('16:00')]);
  });

  test('the office keeps the slots of a teacher and cancels his day @UJ-04.S50 @phone', async ({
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
    await expect(page.getByTestId('conferences.form.class')).toBeChecked();
    await page.getByTestId('conferences.form.day').fill('07.10.2026');
    await page.getByTestId('conferences.form.count').fill('3');
    await shot('UJ-04.S50', 'Conferences');
    await page.getByTestId('conferences.form.publish').click();
    await expect(page.getByTestId('conferences.series')).toContainText(lukas.name);
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await offerSlots(teacher, server, { day: day(2026, 10, 8), count: 1 });
    await expect(page.getByTestId('conferences.series')).toHaveCount(2);
    expect(await noticeList(teacher)).toEqual([
      `Elterngespräche mit ${lukas.name} am 07.10.2026: Die Termine sind aufgeschaltet.`,
    ]);

    // Mirjam books, and Andrea enters Reto: of two households nobody is ticked in advance.
    const guardian = await newPage();
    await signInByLink(guardian, server, mail, mirjam.email);
    await guardian.goto('/post/conferences');
    const offer = guardian.getByTestId('conferences.offer').filter({ hasText: WHEN });
    await offer.getByTestId('conferences.slot').filter({ hasText: '16:00' }).click();
    await offer.getByTestId('conferences.book').click();
    await expect(guardian.getByTestId('conferences.booking')).toHaveCount(1);
    const first = page.getByTestId('conferences.series').first();
    await expect(first.getByTestId('conferences.count')).toHaveText('1 / 3 gebucht');
    await first.getByTestId('conferences.row').nth(1).getByTestId('conferences.row.enter').click();
    await page.getByTestId('conferences.enter.student').selectOption({ label: MAEL.name });
    await expect(page.getByTestId('conferences.enter.guardian')).toHaveCount(2);
    for (const name of [RETO.name, SANDRA.name]) await expect(page.getByLabel(name)).not.toBeChecked();
    await page.getByLabel(RETO.name).check();
    await page.getByTestId('conferences.ask.confirm').click();
    await expect(first.getByTestId('conferences.count')).toHaveText('2 / 3 gebucht');

    // On the day Lukas is ill: one step, one message.
    await at(server, '2026-10-07T08:00:00+02:00');
    await useSession(page, 'andrea');
    await page.goto('/post/conferences');
    await first.getByTestId('conferences.day').click();
    await page.getByTestId('conferences.ask.message').fill('Lukas Meier ist krank.');
    await shot('UJ-04.S50', 'Conferences');
    await page.getByTestId('conferences.ask.confirm').click();
    await expect(page.getByTestId('conferences.series')).toHaveCount(1);
    await expect(page.getByTestId('conferences.series')).toContainText('08.10.2026');
    await server.quiesce();
    const off = (child: string, time: string) =>
      `Gespräch zu ${child} mit ${lukas.name} am 07.10.2026, ${time}: abgesagt.`;
    await signInByLink(guardian, server, mail, mirjam.email);
    const told = await noticeList(guardian);
    expect(told.filter((n) => n.includes('abgesagt'))).toEqual([off(LEO.firstName, '16:00')]);
    await expect(guardian.getByTestId('notifications.entry').first()).toContainText('Lukas Meier ist krank.');
    await shot('UJ-04.S50', 'Notifications', guardian);
    await useSession(teacher, 'lukas');
    // One notice for the whole day, however many conferences it held.
    expect((await noticeList(teacher)).filter((n) => n.includes('abgesagt'))).toEqual([
      `Gespräche mit ${lukas.name} am 07.10.2026: abgesagt (${LEO.firstName} 16:00, ${MAEL.firstName} 16:30).`,
    ]);
    await guardian.goto('/post/conferences');
    await expect(guardian.getByTestId('conferences.offer')).toHaveCount(2);
    const lost = guardian.getByTestId('conferences.offer').first();
    await expect(lost.getByTestId('conferences.slot')).toHaveCount(0);
    await expect(lost.getByTestId('conferences.gone.next')).toHaveText(
      'An diesem Tag gibt es keine Termine mehr. Du bekommst Bescheid, sobald neue aufgeschaltet sind.',
    );
    await expect(lost.getByTestId('conferences.full')).toHaveCount(0);
    // A slot on the other day answers the cancellation: the banner goes.
    await at(server, '2026-10-07T08:05:00+02:00');
    await guardian.getByTestId('conferences.slot').filter({ hasText: '16:00' }).click();
    await guardian.getByTestId('conferences.book').filter({ hasText: '16:00 buchen' }).click();
    await expect(guardian.getByTestId('conferences.booking')).toContainText('08.10.2026');
    await expect(guardian.getByTestId('conferences.gone')).toHaveCount(0);
  });

  test('a guardian moves her conference in one step @UJ-04.S51 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-28T09:00:00+02:00');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await offerSlots(teacher, server);
    await teacher.goto('/post/conferences');
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post/conferences');
    await page.getByTestId('conferences.slot').filter({ hasText: '16:00' }).click();
    await page.getByTestId('conferences.book').click();
    await page.getByTestId('conferences.move').click();
    await page.getByTestId('conferences.slot').filter({ hasText: '16:30' }).click();
    await expect(page.getByTestId('conferences.book')).toHaveText('Auf 16:30 verschieben');
    await shot('UJ-04.S51', 'Conferences');

    // Another family is faster: she reads it live, and hers stands.
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/post/conferences');
    await sandra.getByTestId('conferences.slot').filter({ hasText: '16:30' }).click();
    await sandra.getByTestId('conferences.book').click();
    await expect(page.getByTestId('conferences.lost')).toHaveText(
      '16:30 wurde eben von jemand anderem gebucht. Die nächsten freien Termine sind 17:00 und 17:30.',
    );
    await expect(page.getByTestId('conferences.booking')).toContainText('16:00–16:30');
    await page.getByTestId('conferences.slot').filter({ hasText: '17:30' }).click();
    await page.getByTestId('conferences.book').click();
    await expect(page.getByTestId('conferences.note')).toHaveText(
      `Verschoben: ${LEO.firstName}, ${WHEN}, 17:30. ${lukas.name} wird informiert.`,
    );
    await expect(page.getByTestId('conferences.booking')).toHaveCount(1);
    await expect(page.getByTestId('conferences.booking')).toContainText('17:30–18:00');
    await expect(teacher.getByTestId('conferences.row').filter({ hasText: '17:30' })).toContainText(LEO.name);
    await expect(teacher.getByTestId('conferences.row').filter({ hasText: '16:00' })).toContainText('Frei');
    await server.quiesce();
    expect((await noticeList(teacher))[0]).toBe(
      `Gespräch zu ${LEO.firstName} mit ${lukas.name}: neu am 07.10.2026, 17:30 statt am 07.10.2026, 16:00.`,
    );
    await shot('UJ-04.S51', 'Notifications', teacher);
  });

  test('two book the last slot at once, one wins @UJ-04.E1', async ({ page, server, mail, newPage, shot }) => {
    await at(server, '2026-09-28T09:00:00+02:00');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await offerSlots(teacher, server, { count: 2 });
    const sandra = await newPage();
    const pages = [
      { who: page, email: mirjam.email },
      { who: sandra, email: SANDRA.email },
    ];
    for (const { who, email } of pages) {
      await signInByLink(who, server, mail, email);
      await who.goto('/post/conferences');
      await who.getByTestId('conferences.slot').filter({ hasText: '16:00' }).click();
    }
    // Both calls leave before either answer is there.
    const [a, b] = await Promise.all(
      pages.map(async ({ who }) => {
        const list = await call(who, server, ConferenceServiceDefinition, 'listFamilyConferences', {});
        const c = list.conferences[0]!;
        const request = { idempotencyKey: key(), slotId: c.slots[1]!.slotId, studentId: c.studentId };
        return call(who, server, ConferenceServiceDefinition, 'bookConference', request).then(
          () => 'won',
          (e: { code: number; message: string }) => `${e.code}:${e.message}`,
        );
      }),
    );
    expect([a, b].sort()).toEqual(['6:taken', 'won']);
    const [slow, winner] = a === 'won' ? [sandra, page] : [page, sandra];
    await expect(winner.getByTestId('conferences.booking')).toContainText('16:30–17:00');
    // On the page of the slower one 16:30 is taken, live, and 16:00 is still hers.
    await expect(slow.getByTestId('conferences.taken')).toHaveText(/16:30\s*vergeben/);
    await expect(slow.getByTestId('conferences.booking')).toHaveCount(0);

    // Someone takes 16:00 while her page has not heard of it yet: she reads why, with the slots that are left.
    await slow.context().setOffline(true);
    const { bookings } = await call(winner, server, ConferenceServiceDefinition, 'listFamilyConferences', {});
    const { bookingId, slotId } = bookings[0]!;
    await call(winner, server, ConferenceServiceDefinition, 'cancelConference', {
      idempotencyKey: key(),
      bookingId,
      slotId,
    });
    const list = await call(winner, server, ConferenceServiceDefinition, 'listFamilyConferences', {});
    await call(winner, server, ConferenceServiceDefinition, 'bookConference', {
      idempotencyKey: key(),
      slotId: list.conferences[0]!.slots[0]!.slotId,
      studentId: list.conferences[0]!.studentId,
    });
    await slow.getByTestId('conferences.book').click();
    await slow.context().setOffline(false);
    await expect(slow.getByTestId('conferences.lost')).toHaveText(
      '16:00 wurde eben von jemand anderem gebucht. Der nächste freie Termin ist 16:30.',
    );
    await shot('UJ-04.E1', 'Conferences', slow);
  });

  test('without separate slots the second parent joins @UJ-04.E9', async ({ page, server, mail, newPage, shot }) => {
    await at(server, '2026-09-28T09:00:00+02:00');
    const office = await newPage();
    await useSession(office, 'andrea');
    await apart(office, server);
    // The school admin switches the separate slots off: the default of the teacher's form follows.
    const admin = await newPage();
    await useSession(admin, 'karin');
    await admin.goto('/settings');
    await admin.getByTestId('settings.comm.edit').click();
    await admin.locator('label', { has: admin.getByTestId('settings.comm.separate') }).click();
    await admin.getByTestId('settings.comm.save').click();
    await expect(admin.getByTestId('settings.comm.separate.value')).toHaveText('Nein');
    await shot('UJ-04.E9', 'SettingsSchool', admin);
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await offerSlots(teacher, server);
    const reto = await newPage();
    await guardianAccepts(office, reto, server, mail, RETO);
    await reto.goto('/post/conferences');
    await reto.getByTestId('conferences.slot').filter({ hasText: '17:00' }).click();
    await reto.getByTestId('conferences.book').click();
    await expect(reto.getByTestId('conferences.booking')).toContainText('17:00–17:30');

    await signInByLink(page, server, mail, SANDRA.email);
    await page.goto('/post/conferences');
    await page.getByTestId('conferences.slot').filter({ hasText: '17:30' }).click();
    await page.getByTestId('conferences.book').click();
    await expect(page.getByTestId('conferences.join.banner')).toContainText(
      `${MAEL.firstName} hat schon ein Gespräch (17:00)`,
    );
    await shot('UJ-04.E9', 'Conferences');
    await page.getByTestId('conferences.join').click();
    await expect(page.getByTestId('conferences.note')).toHaveText(
      `Du bist beim Gespräch um 17:00 dabei. ${lukas.name} wird informiert.`,
    );
    await expect(page.getByTestId('conferences.booking')).toContainText(`gemeinsam mit ${RETO.name}`);
    await expect(reto.getByTestId('conferences.booking')).toContainText(`gemeinsam mit ${SANDRA.name}`);

    // One slot with both; Lukas enters Sandra in one of her own.
    await teacher.goto('/post/conferences');
    await expect(teacher.getByTestId('conferences.count')).toHaveText('1 / 6 gebucht');
    await expect(teacher.getByTestId('conferences.row').filter({ hasText: '17:00' })).toContainText(
      `${RETO.name}, ${SANDRA.name}`,
    );
    await server.quiesce();
    const joined = `Gespräch zu ${MAEL.firstName} am 07.10.2026, 17:00: Der andere Elternteil kommt auch.`;
    expect((await noticeList(reto))[0]).toBe(joined);
    const row = teacher.getByTestId('conferences.row').filter({ hasText: '18:30' });
    await row.getByTestId('conferences.row.enter').click();
    await teacher.getByTestId('conferences.enter.student').selectOption({ label: MAEL.name });
    await teacher.getByLabel(SANDRA.name).check();
    await teacher.getByTestId('conferences.ask.confirm').click();
    // A second conference for the child is hers to decide: she is asked once.
    await expect(teacher.getByTestId('conferences.enter.warned')).toContainText(
      `${MAEL.name} hat in dieser Reihe schon ein Gespräch.`,
    );
    await shot('UJ-04.E9', 'Conferences', teacher);
    await teacher.getByTestId('conferences.ask.confirm').click();
    await expect(row).toContainText(SANDRA.name);
    await expect(page.getByTestId('conferences.booking')).toHaveCount(2);
    expect((await noticeList(teacher))[0]).toBe(joined);

    // Another family is refused where it is not hers to join.
    const mirjamPage = await newPage();
    await signInByLink(mirjamPage, server, mail, mirjam.email);
    const theirs = (await call(page, server, ConferenceServiceDefinition, 'listFamilyConferences', {})).bookings[0]!;
    const request = { idempotencyKey: key(), bookingId: theirs.bookingId };
    const denied = call(mirjamPage, server, ConferenceServiceDefinition, 'joinConference', request);
    expect(await refusal(denied)).toBe('7:booking');
    const publish = call(mirjamPage, server, ConferenceServiceDefinition, 'publishConferences', {
      idempotencyKey: key(),
      audience: { kind: AudienceKind.AUDIENCE_KIND_COACHEES },
      day: day(2026, 10, 7),
      first: '19:30',
      count: 1,
      minutes: 30,
    });
    expect(await refusal(publish)).toMatch(/^7:/);
  });
});

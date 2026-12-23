import type { Page } from '@playwright/test';
import { CalendarKind } from '../../../frontend/src/gen/schulkern/account/v1/calendar';
import {
  auditOf,
  calendarOf,
  CLASS,
  EXCURSION,
  LEO,
  MAEL,
  RETO,
  SANDRA,
  at,
  publishExcursion,
} from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';

// UJ-04.S1 and E8 (slice 8A.1): an event for a class with a packing list and a registration, and the registration after the deadline as a
// request to the author. Boards Announcements, AnnouncementEdit, AnnouncementDetail, Requests and Notifications.

const { mirjam, lukas } = seed.people;
const QUESTION = 'Braucht Regenstiefel der Schule?';
const PDF = {
  name: 'Packliste-Herbstwald.pdf',
  mimeType: 'application/pdf',
  buffer: Buffer.from(`%PDF-1.4\n${'Packliste '.repeat(400)}`),
};

test.describe('UJ-04 announcement with registration', () => {
  test('an event reaches the families of the class, who register @UJ-04.S1 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post');
    await expect(page.getByTestId('comm.empty')).toContainText('Noch keine Mitteilungen.');
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/post');

    // Lukas writes the event to his class: the form counts who it reaches before he publishes.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.getByTestId('shell.nav.post').click();
    await teacher.getByTestId('comm.write').click();
    await teacher.getByTestId('comm.edit.event').click();
    await teacher.getByTestId('comm.edit.publish').click();
    await expect(teacher.getByText('Bitte einen Titel eingeben, höchstens 120 Zeichen.')).toBeVisible();
    await teacher.getByTestId('comm.edit.name').fill(EXCURSION);
    await teacher
      .getByTestId('comm.edit.text')
      .fill('Wir verbringen einen Tag im Wald.\nKarte: https://example.ch/wald.');
    await teacher.getByTestId('comm.edit.day').fill('06.10.2026');
    await expect(teacher.getByText('Dienstag', { exact: true })).toBeVisible();
    await teacher.getByTestId('comm.edit.from').fill('08:30');
    await teacher.getByTestId('comm.edit.to').fill('15:30');
    await teacher.getByTestId('comm.edit.place').fill('Haupteingang Spielhausen');
    await expect(teacher.getByTestId('comm.edit.option')).toBeChecked();
    await expect(teacher.getByTestId('comm.edit.reach')).toHaveText('9 Kinder · 9 Haushalte.');
    await teacher.getByTestId('comm.edit.until').fill('02.10.2026');
    await teacher.getByTestId('comm.edit.question').fill(QUESTION);
    await teacher.getByTestId('comm.edit.upload').setInputFiles({
      name: 'Waldkarte.pdf',
      mimeType: 'application/pdf',
      buffer: Buffer.from('MZ not a PDF at all'),
    });
    await expect(teacher.getByTestId('comm.edit.file.error')).toContainText(
      'Waldkarte.pdf: Diese Datei ist nicht erlaubt. Erlaubt sind PDF, JPEG, PNG bis 10 MB.',
    );
    await teacher.getByTestId('comm.edit.upload').setInputFiles(PDF);
    await expect(teacher.getByTestId('comm.edit.file')).toContainText(PDF.name);
    await expect(teacher.getByTestId('comm.edit.file.error')).toHaveCount(0);
    await shot('UJ-04.S1', 'AnnouncementEdit', teacher);
    await teacher.getByTestId('comm.edit.publish').click();
    await expect(teacher.getByTestId('comm.registrations.count')).toHaveText('0 / 9 Kinder angemeldet');

    // Live for both families, under Zu erledigen.
    const row = page.getByTestId('comm.received.row');
    await expect(row).toContainText(EXCURSION);
    await expect(row).toContainText(`Anlass · ${LEO.firstName}`);
    await expect(page.getByTestId('comm.received.due')).toHaveText('Anmelden bis 02.10.2026');
    await expect(sandra.getByTestId('comm.received.row')).toContainText(`Anlass · ${MAEL.firstName}`);
    await page.getByTestId('comm.todo').click();
    await expect(row).toHaveCount(1);
    await shot('UJ-04.S1', 'Announcements');

    // The emails name the topic and no child, the notice the event.
    await server.quiesce();
    for (const who of [mirjam.email, SANDRA.email]) {
      const text = (await mail.to(who)).find((m) => m.text.includes('Mitteilungen der Schule'))!;
      expect(`${text.subject}\n${text.text}`).not.toMatch(new RegExp(`${EXCURSION}|Leo|Mael|Regenstiefel`));
      expect(text.text).toContain(`${server.url}/notifications`);
    }
    // Reto has not accepted his invitation yet: the notice waits for him, and no email goes to the address.
    expect((await mail.to(RETO.email)).filter((m) => m.text.includes('Mitteilungen der Schule'))).toEqual([]);
    expect(await noticeList(sandra)).toEqual([`Neuer Anlass am 06.10.2026: «${EXCURSION}». Anmelden bis 02.10.2026.`]);

    // Mirjam reads it, opens the packing list and registers Leo without boots.
    await row.click();
    await expect(page.getByTestId('comm.item.over')).toHaveText(`Anlass · ${CLASS}`);
    await expect(page.getByTestId('comm.item.when')).toHaveText('Dienstag, 06.10.2026, 08:30–15:30');
    await expect(page.getByTestId('comm.item.text').getByRole('link')).toHaveAttribute(
      'href',
      'https://example.ch/wald',
    );
    const download = page.waitForEvent('download');
    await page.getByTestId('comm.item.file.open').click();
    expect((await download).suggestedFilename()).toBe(PDF.name);
    await page.getByTestId('comm.register.send').click();
    await expect(page.getByTestId('comm.register.question.error')).toHaveText('Bitte wähle Ja oder Nein.');
    await page.getByTestId('comm.register.no').click();
    await shot('UJ-04.S1', 'AnnouncementDetail');
    await page.getByTestId('comm.register.send').click();
    await expect(page.getByTestId('comm.register.chip')).toHaveText('Angemeldet');
    await expect(page.getByTestId('comm.register')).toContainText(`Der Anlass steht im Kalender von ${LEO.firstName}.`);

    // Lukas's list follows live.
    await expect(teacher.getByTestId('comm.registrations.count')).toHaveText('1 / 9 Kinder angemeldet');
    const leo = teacher.getByTestId('comm.registrations.row').filter({ hasText: LEO.name });
    await expect(leo).toContainText('Nein');
    await expect(leo).toContainText('Angemeldet');
    await expect(leo).toContainText(`${mirjam.name}, 21.09.2026`);
    const csv = teacher.waitForEvent('download');
    await teacher.getByTestId('comm.registrations.csv').click();
    expect((await csv).suggestedFilename()).toBe('anmeldungen-2026-09-21.csv');
    await shot('UJ-04.S1', 'AnnouncementDetail', teacher);

    // The calendars have it: the family's for Leo, Sandra's while the answer for Mael is open, and the teacher's.
    const entry = { location: 'Haupteingang Spielhausen', start: '20261006T083000', end: '20261006T153000' };
    const has = (summary: string) => [expect.objectContaining({ ...entry, summary })];
    // The holidays of the school stand there too.
    const events = async (who: Page, kind = CalendarKind.CALENDAR_KIND_FAMILY) =>
      (await calendarOf(who, server, kind)).filter((e) => e.start.includes('T'));
    expect(await events(page)).toEqual(has(`${LEO.firstName}: ${EXCURSION}`));
    expect(await events(sandra)).toEqual(has(`${MAEL.firstName}: ${EXCURSION}`));
    expect(await events(teacher, CalendarKind.CALENDAR_KIND_TEACHER)).toEqual(has(EXCURSION));

    // Nothing is to do any more: the arrow leads back to the open ones she came from, and there is none left.
    await page.getByTestId('comm.back').click();
    await expect(page.getByTestId('comm.todo.empty')).toBeVisible();
    await page.getByTestId('comm.all').click();
    await expect(page.getByTestId('comm.received.row')).toContainText(`${LEO.firstName} ist angemeldet`);
    await expect(page.getByTestId('comm.todo')).toHaveCount(0);
    expect(await noticeList(page)).toEqual([`Neuer Anlass am 06.10.2026: «${EXCURSION}». Anmelden bis 02.10.2026.`]);
  });

  test('a registration after the deadline is a request to the author @UJ-04.E8', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    const id = await publishExcursion(teacher, server);
    await at(server, '2026-10-03T09:14:00+02:00');

    await signInByLink(page, server, mail, SANDRA.email);
    await page.goto(`/post/announcements/${id}`);
    await expect(page.getByTestId('comm.register.late')).toContainText('Anmeldefrist abgelaufen');
    await expect(page.getByTestId('comm.register.late')).toContainText(
      `Die Frist war am 02.10.2026. Du kannst ${MAEL.firstName} trotzdem anmelden. ${lukas.name} entscheidet.`,
    );
    await page.getByTestId('comm.register.yes').click();
    await page.getByTestId('comm.register.message').fill('Wir haben den Brief erst heute gesehen.');
    await page.getByTestId('comm.register.send').click();
    await expect(page.getByTestId('comm.register.chip')).toHaveText('Anfrage gesendet');
    await expect(page.getByTestId('comm.register.withdraw')).toBeVisible();
    await shot('UJ-04.E8', 'AnnouncementDetail');

    // Lukas is told with her message, by email of the topic alone; he finds the request, needs a reason and accepts it.
    await server.quiesce();
    expect((await noticeList(teacher))[0]).toBe(
      `${SANDRA.name} fragt nach der Anmeldefrist an: ${MAEL.name}, «${EXCURSION}». Nachricht: «Wir haben den Brief erst heute gesehen.»`,
    );
    const asked = (await mail.to(lukas.email)).at(-1)!;
    expect(`${asked.subject}
${asked.text}`).not.toMatch(new RegExp(`${EXCURSION}|${MAEL.firstName}|Brief`));
    await teacher.goto('/post');
    await expect(teacher.getByTestId('comm.written.requests')).toHaveText('1 Anfrage nach der Frist');
    await teacher.goto(`/post/announcements/${id}`);
    await teacher.getByTestId('comm.registrations.requests').click();
    await teacher.getByTestId('requests.row').click();
    await expect(teacher.getByTestId('request.what')).toHaveText(
      `${SANDRA.name} möchte ${MAEL.name} nach der Frist zu «${EXCURSION}» anmelden.`,
    );
    await expect(teacher.getByTestId('request.warning')).toHaveText('Anmeldefrist abgelaufen');
    await expect(teacher.getByTestId('request.asked')).toContainText('Wir haben den Brief erst heute gesehen.');
    await expect(teacher.getByTestId('request.answer')).toHaveText(`${QUESTION}: – → Ja`);
    await teacher.getByTestId('request.approve').click();
    await expect(teacher.getByTestId('request.reason.error')).toBeVisible();
    await teacher.getByTestId('request.reason').fill('Es hat noch Platz im Bus.');
    await shot('UJ-04.E8', 'Requests', teacher);
    await teacher.getByTestId('request.approve').click();
    await expect(teacher.getByTestId('requests.empty')).toBeVisible();

    // Mael is registered live, with the badge on Lukas's list, and Sandra reads the decision with its reason.
    await expect(page.getByTestId('comm.register.chip')).toHaveText('Angemeldet');
    await teacher.goto(`/post/announcements/${id}`);
    const mael = teacher.getByTestId('comm.registrations.row').filter({ hasText: MAEL.name });
    await expect(mael.getByTestId('comm.registrations.exception')).toHaveText('Ausnahme: nach der Frist');
    await expect(mael).toContainText('«Es hat noch Platz im Bus.»');
    await server.quiesce();
    const admin = await newPage();
    await useSession(admin, 'karin');
    const [row] = await auditOf(admin, server, 'REGISTERED_LATE');
    expect(row).toMatchObject({ before: 'open', after: 'registered', reason: 'Es hat noch Platz im Bus.' });
    // Another family of the class hears nothing of it, the one that asked gets an email of the topic.
    const news = async (who: string) => (await mail.to(who)).filter((m) => m.text.includes('Anfrage')).length;
    expect(await news(SANDRA.email)).toBe(1);
    expect(await news(mirjam.email)).toBe(0);
    expect((await noticeList(page))[0]).toBe(
      `${lukas.name} hat die Anfrage für ${MAEL.firstName} zu «${EXCURSION}» angenommen. Begründung: «Es hat noch Platz im Bus.»`,
    );
    await shot('UJ-04.E8', 'Notifications');
  });
});

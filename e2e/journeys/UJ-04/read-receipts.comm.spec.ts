import {
  AnnouncementContent,
  AnnouncementKind,
  AnnouncementServiceDefinition,
  AudienceKind,
} from '../../../frontend/src/gen/schulkern/comm/v1/announcements';
import { EXCURSION, LEO, MAEL, RETO, SANDRA, apart, at, call, day, key, publishExcursion } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { guardianAccepts } from '../../fixtures/week';

// UJ-04.S9 and S41 (slice 8A.2): the read households with the reminder to the others, and an event that is changed, then cancelled.
// Boards AnnouncementEdit, AnnouncementDetail and Notifications.

const { mirjam, lukas } = seed.people;
const TITLE = 'Waldgruppe: Treffpunkt und Kleidung';

test.describe('UJ-04 after an announcement is published', () => {
  test('only the households that have not read it are reminded @UJ-04.S9 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-16T12:05:00+02:00');
    const office = await newPage();
    await useSession(office, 'andrea');
    await apart(office, server);
    const reto = await newPage();
    await guardianAccepts(office, reto, server, mail, RETO);

    // Lukas writes to a group of his class: two children, three households.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/post/announcements/new');
    await teacher.getByTestId('comm.edit.name').fill(TITLE);
    await teacher.getByTestId('comm.edit.text').fill('Bitte lange Hosen und feste Schuhe anziehen.');
    await teacher.getByTestId('comm.edit.audience').selectOption({ label: 'Eigene Gruppe' });
    await teacher.getByTestId('comm.edit.group').fill('Waldgruppe');
    for (const child of [LEO, MAEL]) {
      await teacher.getByTestId('comm.edit.search').fill(child.firstName);
      await teacher.getByTestId('comm.edit.found').filter({ hasText: child.name }).click();
    }
    await expect(teacher.getByTestId('comm.edit.member')).toHaveCount(2);
    await expect(teacher.getByTestId('comm.edit.reach')).toHaveText('2 Kinder · 3 Haushalte.');
    await shot('UJ-04.S9', 'AnnouncementEdit', teacher);
    await teacher.getByTestId('comm.edit.publish').click();
    await expect(teacher.getByTestId('comm.item.over')).toHaveText('Mitteilung · Gruppe «Waldgruppe»');
    const count = teacher.getByTestId('comm.read.count');
    await expect(count).toHaveText('0 / 3 Haushalten gelesen');
    await server.quiesce();

    // Mirjam opens it: the counter follows live.
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post');
    await expect(page.getByTestId('comm.received.row')).toContainText('Neu');
    await page.getByTestId('comm.received.row').click();
    await expect(page.getByTestId('comm.item.title')).toHaveText(TITLE);
    await expect(count).toHaveText('1 / 3 Haushalten gelesen');
    await expect(teacher.getByTestId('comm.read.who')).toHaveText(
      `${RETO.name}, ${SANDRA.name} werden informiert. Wer schon gelesen hat, bekommt nichts.`,
    );
    const mails = (await mail.to(mirjam.email)).length;
    await teacher.getByTestId('comm.read.remind').click();
    await expect(teacher.getByTestId('comm.read.reminded')).toHaveText('2 Haushalte erinnert.');
    await shot('UJ-04.S9', 'AnnouncementDetail', teacher);

    // The reminder reaches Reto and Sandra, Mirjam gets nothing.
    await server.quiesce();
    const reminder = `Erinnerung: «${TITLE}» ist noch nicht gelesen.`;
    expect((await noticeList(reto))[0]).toBe(reminder);
    await shot('UJ-04.S9', 'Notifications', reto);
    expect((await mail.to(SANDRA.email)).filter((m) => m.text.includes('Mitteilungen der Schule'))).toHaveLength(2);
    expect(await mail.to(mirjam.email)).toHaveLength(mails);
    expect(await noticeList(page)).toEqual([`Neue Mitteilung: «${TITLE}»`]);

    // Reto opens it from the notice.
    await reto.getByTestId('notifications.entry').first().getByRole('link').click();
    await reto.getByTestId('notice.go').click();
    await expect(reto.getByTestId('comm.item.title')).toHaveText(TITLE);
    await expect(count).toHaveText('2 / 3 Haushalten gelesen');
    await page.goto('/post');
    await expect(page.getByTestId('comm.received.row')).not.toContainText('Neu');
  });

  test('a published event is changed, then cancelled @UJ-04.S41', async ({ page, server, mail, newPage, shot }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    const id = await publishExcursion(teacher, server);
    await server.quiesce();
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto(`/post/announcements/${id}`);
    await page.getByTestId('comm.register.no').click();
    await page.getByTestId('comm.register.send').click();
    await expect(page.getByTestId('comm.register.chip')).toHaveText('Angemeldet');
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);

    // The beginning moves: the registered family reads before and after, with the message; the questions are fixed.
    await teacher.goto(`/post/announcements/${id}`);
    await teacher.getByTestId('comm.item.edit').click();
    await expect(teacher.getByTestId('comm.edit.answered')).toBeVisible();
    await expect(teacher.getByTestId('comm.edit.question')).toHaveCount(0);
    await teacher.getByTestId('comm.edit.from').fill('09:00');
    await teacher.getByTestId('comm.edit.message').fill('Der Bus fährt neu eine halbe Stunde später.');
    await shot('UJ-04.S41', 'AnnouncementEdit', teacher);
    // The school admin has the same event open and saves first: Lukas's entries stay, and he loads the new state.
    const admin = await newPage();
    await useSession(admin, 'karin');
    const open = await call(admin, server, AnnouncementServiceDefinition, 'getAnnouncement', { announcementId: id });
    const content = AnnouncementContent.fromPartial({
      ...open.announcement!.content!,
      text: 'Bitte gebt die Packliste mit.',
    });
    expect(content.kind).toBe(AnnouncementKind.ANNOUNCEMENT_KIND_EVENT);
    expect(content.audience!.kind).toBe(AudienceKind.AUDIENCE_KIND_CLASSES);
    expect(content.event!.day).toEqual(day(2026, 10, 6));
    await call(admin, server, AnnouncementServiceDefinition, 'saveAnnouncement', {
      idempotencyKey: key(),
      announcementId: id,
      version: open.announcement!.version,
      content,
    });
    await teacher.getByTestId('comm.edit.save').click();
    await expect(teacher.getByTestId('comm.edit.error')).toContainText('Jemand anderes hat inzwischen gespeichert.');
    await expect(teacher.getByTestId('comm.edit.from')).toHaveValue('09:00');
    await teacher.getByTestId('comm.edit.reload').click();
    await expect(teacher.getByTestId('comm.edit.text')).toHaveValue('Bitte gebt die Packliste mit.');
    await teacher.getByTestId('comm.edit.from').fill('09:00');
    await teacher.getByTestId('comm.edit.save').click();
    await expect(teacher.getByTestId('comm.item.when')).toHaveText('Dienstag, 06.10.2026, 09:00–15:30');
    await expect(page.getByTestId('comm.item.when')).toHaveText('Dienstag, 06.10.2026, 09:00–15:30');
    await expect(page.getByTestId('comm.item.change').first()).toContainText('Beginn: 08:30 → 09:00');
    await expect(page.getByTestId('comm.item.change').first()).toContainText(
      '«Der Bus fährt neu eine halbe Stunde später.»',
    );

    // The day before, the event is cancelled with a message.
    await at(server, '2026-10-05T11:20:00+02:00');
    await teacher.getByTestId('comm.item.edit').click();
    await teacher.getByTestId('comm.edit.cancelEvent').click();
    await teacher.getByTestId('comm.ask.message').fill('Der Sturm hat Bäume im Wald umgeworfen.');
    await teacher.getByTestId('comm.ask.confirm').click();
    await expect(teacher.getByTestId('comm.item.cancelled')).toContainText('Der Anlass ist abgesagt.');
    await expect(page.getByTestId('comm.item.cancelled')).toContainText('«Der Sturm hat Bäume im Wald umgeworfen.»');
    await expect(page.getByTestId('comm.register.gone')).toContainText(`${LEO.firstName} war angemeldet.`);
    await expect(page.getByTestId('comm.register.send')).toHaveCount(0);
    await shot('UJ-04.S41', 'AnnouncementDetail');

    // One notice per change for the registered family, none for the other one; after two weeks both sign in again.
    await server.quiesce();
    await signInByLink(page, server, mail, mirjam.email);
    await signInByLink(sandra, server, mail, SANDRA.email);
    expect((await noticeList(page)).slice(0, 3)).toEqual([
      `${LEO.firstName}: «${EXCURSION}» ist abgesagt.`,
      `${LEO.firstName}: «${EXCURSION}» wurde geändert. Beginn: 08:30 → 09:00`,
      `${LEO.firstName}: «${EXCURSION}» wurde geändert. Text`,
    ]);
    await expect(page.getByTestId('notifications.entry').first()).toContainText(lukas.name);
    await shot('UJ-04.S41', 'Notifications');
    expect(await noticeList(sandra)).toHaveLength(1);
  });
});

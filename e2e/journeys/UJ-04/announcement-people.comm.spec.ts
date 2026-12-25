import {
  AnnouncementContent,
  AnnouncementKind,
  AnnouncementServiceDefinition,
  AudienceKind,
} from '../../../frontend/src/gen/schulkern/comm/v1/announcements';
import { MasterDataServiceDefinition, PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { Role } from '../../../frontend/src/gen/schulkern/core/v1/session';
import {
  EXCURSION,
  LEO,
  MAEL,
  RETO,
  SANDRA,
  at,
  call,
  guardianOf,
  key,
  personId,
  publishExcursion,
  publishLetters,
  rights,
} from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { guardianAccepts } from '../../fixtures/week';

// UJ-04.S52–S54 and E50–E52 (slices 8A.1, 8A.2): who an announcement concerns when people change, have two roles, disagree or have no
// access. Boards Announcements, AnnouncementDetail, Requests and Notifications.

const { mirjam, lukas } = seed.people;
const ANNA = seed.roster.students.find((s) => s.name === 'Anna Nussbaum')!;
const CHLOE = seed.roster.students.find((s) => s.lastName === 'Favre')!;

test.describe('UJ-04 whom an announcement concerns', () => {
  test('a coachee who comes later gets the event, one who goes answers no more @UJ-04.S52', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    const id = await publishExcursion(teacher, server, { kind: AudienceKind.AUDIENCE_KIND_COACHEES });
    await server.quiesce();
    const admin = await newPage();
    await useSession(admin, 'karin');
    const move = async (student: string, coach: string) =>
      call(admin, server, MasterDataServiceDefinition, 'moveCoachees', {
        idempotencyKey: key(),
        studentIds: [await personId(admin, server, PersonKind.PERSON_KIND_STUDENT, student)],
        coachUserId: await personId(admin, server, PersonKind.PERSON_KIND_STAFF, coach),
      });
    await move(MAEL.name, ANNA.coach);
    await move(ANNA.name, lukas.name);
    await at(server, '2026-09-22T05:00:00+02:00');

    // Anna's mother gets the event the next morning, with the normal deadline.
    const mother = guardianOf(ANNA.name);
    await signInByLink(page, server, mail, mother.email);
    const news = `Neuer Anlass am 06.10.2026: «${EXCURSION}». Anmelden bis 02.10.2026.`;
    expect(await noticeList(page)).toContain(news);
    await page.getByTestId('notifications.entry').filter({ hasText: EXCURSION }).getByRole('link').click();
    await page.getByTestId('notice.go').click();
    await expect(page.getByTestId('comm.register.send')).toBeVisible();

    // Mael's mother still reads it, and the page says why she cannot answer.
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto(`/post/announcements/${id}`);
    await expect(sandra.getByTestId('comm.item.title')).toHaveText(EXCURSION);
    await expect(sandra.getByTestId('comm.register.reads')).toHaveText(
      `${MAEL.firstName} gehört nicht mehr zu den Empfängern dieses Anlasses. Du kannst ihn weiterhin lesen.`,
    );
    await expect(sandra.getByTestId('comm.register.send')).toHaveCount(0);
    await shot('UJ-04.S52', 'AnnouncementDetail', sandra);
    await sandra.goto('/post');
    await expect(sandra.getByTestId('comm.received.row')).toHaveCount(1);
    await expect(sandra.getByTestId('comm.todo')).toHaveCount(0);

    // The author's list has Anna and no longer Mael.
    await teacher.goto(`/post/announcements/${id}`);
    const rows = teacher.getByTestId('comm.registrations.row');
    await expect(rows.filter({ hasText: ANNA.name })).toHaveCount(1);
    await expect(rows.filter({ hasText: MAEL.name })).toHaveCount(0);
  });

  test('a teacher who is a father sees in each view what belongs to it @UJ-04.S53 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const admin = await newPage();
    await useSession(admin, 'karin');
    await call(admin, server, MasterDataServiceDefinition, 'linkGuardian', {
      idempotencyKey: key(),
      studentId: await personId(admin, server, PersonKind.PERSON_KIND_STUDENT, LEO.name),
      firstName: lukas.firstName,
      lastName: lukas.lastName,
      email: lukas.email,
      flags: { custody: true, academicView: true },
    });
    await useSession(page, 'lukas');
    await publishExcursion(page, server);
    const choose = async (role: Role) => {
      await page.getByTestId('shell.account.open').click();
      await page.getByTestId(`shell.account.role-${role}`).click();
      await page.getByTestId('shell.nav.post').click();
    };

    // As the teacher he manages it: his list, the registrations, no card for his own child.
    await page.goto('/post');
    await choose(Role.ROLE_TEACHER);
    await expect(page.getByTestId('comm.written.row')).toContainText(EXCURSION);
    await expect(page.getByTestId('comm.received.row')).toHaveCount(0);
    await page.getByTestId('comm.written.row').click();
    await expect(page.getByTestId('comm.registrations.count')).toBeVisible();
    await expect(page.getByTestId('comm.register')).toHaveCount(0);

    // As the father he answers for Leo, and there is nothing to manage.
    await choose(Role.ROLE_GUARDIAN);
    await expect(page.getByTestId('comm.write')).toHaveCount(0);
    await expect(page.getByTestId('comm.written')).toHaveCount(0);
    await expect(page.getByTestId('comm.received.due')).toHaveText('Anmelden bis 02.10.2026');
    await expect(page.getByTestId('comm.todo')).toHaveText('Zu erledigen (1)');
    await shot('UJ-04.S53', 'Announcements');
    await page.getByTestId('comm.received.row').click();
    await expect(page.getByTestId('comm.item.edit')).toHaveCount(0);
    await page.getByTestId('comm.register.no').click();
    await page.getByTestId('comm.register.send').click();
    await expect(page.getByTestId('comm.register.chip')).toHaveText('Angemeldet');
    await shot('UJ-04.S53', 'AnnouncementDetail');
  });

  test('a long list loads more, and what is to do is complete @UJ-04.S54 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await publishExcursion(teacher, server);
    await at(server, '2026-09-22T10:00:00+02:00');
    await publishLetters(teacher, server, LEO.name, 50);
    await server.quiesce();
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post');
    const rows = page.getByTestId('comm.received.row');
    await expect(rows).toHaveCount(50);
    await expect(rows.filter({ hasText: EXCURSION })).toHaveCount(0);
    // The event is further down, and still there to do.
    await page.getByTestId('comm.todo').click();
    await expect(rows).toHaveCount(1);
    await expect(rows).toContainText(EXCURSION);
    await page.getByTestId('comm.all').click();
    await page.getByTestId('comm.received.more').click();
    await expect(rows).toHaveCount(51);
    await expect(rows.last()).toContainText(EXCURSION);
    await expect(page.getByTestId('comm.received.more')).toHaveCount(0);
    await shot('UJ-04.S54', 'Announcements');
  });

  test('two parents who disagree have a request each @UJ-04.E50', async ({ page, server, mail, newPage, shot }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    const id = await publishExcursion(teacher, server);
    const office = await newPage();
    await useSession(office, 'andrea');
    await at(server, '2026-10-03T09:14:00+02:00');
    const reto = await newPage();
    await guardianAccepts(office, reto, server, mail, RETO);
    await signInByLink(page, server, mail, SANDRA.email);
    await page.goto(`/post/announcements/${id}`);
    await page.getByTestId('comm.register.yes').click();
    await page.getByTestId('comm.register.message').fill('Er freut sich darauf.');
    await page.getByTestId('comm.register.send').click();
    await expect(page.getByTestId('comm.register.chip')).toHaveText('Anfrage gesendet');

    // Reto reads her request and sends his own.
    await reto.goto(`/post/announcements/${id}`);
    await expect(reto.getByTestId('comm.register.other')).toContainText(`Weitere Anfrage: ${SANDRA.name}`);
    await reto.getByTestId('comm.register.no').click();
    await reto.getByTestId('comm.register.message').fill('Er hat eigene Stiefel.');
    await reto.getByTestId('comm.register.send').click();
    await expect(reto.getByTestId('comm.register.chip')).toHaveText('Anfrage gesendet');
    await shot('UJ-04.E50', 'AnnouncementDetail', reto);

    // Lukas reads both, each with its message and its answers, and accepts Reto's.
    await useSession(teacher, 'lukas');
    await teacher.goto('/requests');
    const rows = teacher.getByTestId('requests.row');
    await expect(rows).toHaveCount(2);
    await rows.filter({ hasText: RETO.name }).click();
    await expect(teacher.getByTestId('request.asked')).toContainText('Er hat eigene Stiefel.');
    await expect(teacher.getByTestId('request.answer')).toHaveText('Braucht Regenstiefel der Schule?: – → Nein');
    await teacher.getByTestId('request.reason').fill('Passt.');
    await shot('UJ-04.E50', 'Requests', teacher);
    await teacher.getByTestId('request.approve').click();
    await expect(rows).toHaveCount(1);

    // Reto has his answer; Sandra's request is still open, and she is not told his.
    await expect(reto.getByTestId('comm.register.chip')).toHaveText('Angemeldet');
    await expect(page.getByTestId('comm.register.chip')).toHaveText('Anfrage gesendet');
    await expect(page.getByTestId('comm.register.holds')).toHaveText(`Bis dahin bleibt ${MAEL.firstName} angemeldet.`);
    await server.quiesce();
    expect((await noticeList(reto))[0]).toContain('Begründung: «Passt.»');
    expect((await noticeList(page)).filter((n) => n.includes('Passt.'))).toEqual([]);
  });

  test('a request closes itself when she may not ask any more @UJ-04.E52', async ({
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
    await page.getByTestId('comm.register.yes').click();
    await page.getByTestId('comm.register.send').click();
    await expect(page.getByTestId('comm.register.chip')).toHaveText('Anfrage gesendet');
    await useSession(teacher, 'lukas');
    await teacher.goto('/requests');
    await expect(teacher.getByTestId('requests.row')).toHaveCount(1);

    const admin = await newPage();
    await useSession(admin, 'karin');
    await rights(admin, server, SANDRA.name, MAEL.name, { infoOnly: true });
    await at(server, '2026-10-04T05:00:00+02:00');
    // Her open page follows: the request is gone, and there is no answer to give.
    await expect(page.getByTestId('comm.register.reads')).toBeVisible();
    await expect(page.getByTestId('comm.register.chip')).toHaveText('Keine Antwort');
    await expect(page.getByTestId('comm.register.send')).toHaveCount(0);
    await shot('UJ-04.E52', 'AnnouncementDetail');
    await expect(teacher.getByTestId('requests.row')).toHaveCount(0);
    expect((await noticeList(page))[0]).toBe(
      `Deine Anfrage zu «${EXCURSION}» ist geschlossen: Du kannst ${MAEL.firstName} nicht mehr anmelden oder abmelden.`,
    );
    await page.goto('/post');
    await expect(page.getByTestId('comm.received.row')).toHaveCount(1);
    await expect(page.getByTestId('comm.list.help')).toContainText('Das siehst nur du.');
    await shot('UJ-04.E52', 'Announcements');
  });

  test('a guardian who was never invited is named without access @UJ-04.E51', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-16T12:05:00+02:00');
    await useSession(page, 'karin');
    const form = await call(page, server, AnnouncementServiceDefinition, 'getAnnouncementForm', {});
    const ids = [LEO, CHLOE].map((s) => form.students.find((x) => x.name === s.name)!.id);
    const saved = await call(page, server, AnnouncementServiceDefinition, 'saveAnnouncement', {
      idempotencyKey: key(),
      content: AnnouncementContent.fromPartial({
        kind: AnnouncementKind.ANNOUNCEMENT_KIND_LETTER,
        title: 'Treffpunkt',
        audience: { kind: AudienceKind.AUDIENCE_KIND_GROUP, ids, groupName: 'Waldgruppe' },
      }),
      publish: true,
    });
    await server.quiesce();
    await page.goto(`/post/announcements/${saved.announcement!.id}`);
    const uninvited = guardianOf(CHLOE.name);
    expect(uninvited.status).toBe('NOT_INVITED');
    const row = page.getByTestId('comm.read.household').filter({ hasText: CHLOE.firstName });
    await expect(row).toContainText(`${uninvited.name} (ohne Zugang)`);
    await expect(row.getByTestId('comm.read.none')).toHaveText('ohne Zugang');
    await expect(page.getByTestId('comm.read.count')).toHaveText('0 / 1 Haushalten gelesen');
    await expect(page.getByTestId('comm.read.who')).toHaveText(
      `${mirjam.name} wird informiert. Wer schon gelesen hat, bekommt nichts.`,
    );
    await shot('UJ-04.E51', 'AnnouncementDetail');
    await page.getByTestId('comm.read.remind').click();
    await expect(page.getByTestId('comm.read.reminded')).toHaveText('1 Haushalt erinnert.');
    await server.quiesce();
    const guardian = await newPage();
    await signInByLink(guardian, server, mail, mirjam.email);
    expect((await noticeList(guardian))[0]).toBe('Erinnerung: «Treffpunkt» ist noch nicht gelesen.');
    expect(await mail.to(uninvited.email)).toEqual([]);
  });
});

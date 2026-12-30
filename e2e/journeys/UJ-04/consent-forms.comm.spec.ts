import { AnnouncementServiceDefinition } from '../../../frontend/src/gen/schulkern/comm/v1/announcements';
import { ConsentServiceDefinition } from '../../../frontend/src/gen/schulkern/comm/v1/consents';
import { MasterDataServiceDefinition, PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { FULL, LEO, at, call, day, key, personId, refusal, rights } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { guardianAccepts } from '../../fixtures/week';

// UJ-04.E3 and E55 (slice 8A.8): a consent form is answered by whoever may consent for the child, the others read it, and an answer holds for
// the text it was given to. Boards AnnouncementEdit and AnnouncementDetail.

const { mirjam } = seed.people;
const { lina, anna, daniel } = seed.roster.additions;
const ANNA = { name: anna.name, email: anna.email! };
const DANIEL = { name: daniel.name, email: daniel.email! };
const HOFER = seed.roster.classes.find((c) => c.name === lina.class)!.classTeacher;
const TITLE = 'Theaterbesuch in Thun';
const QUESTION = 'Mein Kind darf nach dem Theaterbesuch direkt am Bahnhof Thun abgeholt werden.';

test.describe('UJ-04 consent forms', () => {
  test('only a guardian who may consent answers a consent form @UJ-04.E3', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-18T08:00:00+02:00');
    const admin = await newPage();
    await useSession(admin, 'karin');
    const people = MasterDataServiceDefinition;
    const form = await call(admin, server, AnnouncementServiceDefinition, 'getAnnouncementForm', {});
    const { id: studentId } = await call(admin, server, people, 'createStudent', {
      idempotencyKey: key(),
      firstName: lina.firstName,
      lastName: lina.lastName,
      birthDate: day(2020, 5, 4),
      locale: 'de-CH',
      grade: lina.grade,
      classId: form.classes.find((c) => c.name === lina.class)!.id,
    });
    for (const [who, flags] of [
      [anna, FULL],
      [daniel, { infoOnly: true }],
    ] as const)
      await call(admin, server, people, 'linkGuardian', {
        idempotencyKey: key(),
        studentId,
        firstName: who.firstName,
        lastName: who.lastName,
        email: who.email,
        flags,
      });
    const father = await newPage();
    await guardianAccepts(admin, page, server, mail, ANNA, 'Noch nicht eingeladen');
    await guardianAccepts(admin, father, server, mail, DANIEL, 'Noch nicht eingeladen');

    // Miriam Hofer sends the form to her class.
    const teacher = await newPage();
    const email = seed.roster.staff.find((t) => t.name === HOFER)!.email;
    await signIn(teacher, server, mail, email);
    await teacher.goto('/post/announcements/new');
    await teacher.getByTestId('comm.edit.consent').click();
    await teacher.getByTestId('comm.edit.name').fill(TITLE);
    await teacher.getByTestId('comm.edit.question.consent').fill(QUESTION);
    await teacher.getByTestId('comm.edit.answerUntil').fill('30.09.2026');
    await shot('UJ-04.E3', 'AnnouncementEdit', teacher);
    await teacher.getByTestId('comm.edit.publish').click();
    await expect(teacher.getByTestId('comm.registrations.count')).toContainText('Für 0 von');
    const announcementId = teacher.url().split('/').pop()!;

    // Daniel reads it, with the sentence why there is nothing to click, and the server refuses his answer.
    await father.goto(`/post/announcements/${announcementId}`);
    await expect(father.getByTestId('comm.consent.question')).toHaveText(QUESTION);
    await expect(father.getByTestId('comm.consent.read')).toHaveText(
      `Du kannst dieses Formular lesen. Antworten kann nur, wer für ${lina.firstName} einwilligen darf.`,
    );
    await expect(father.getByTestId('comm.consent.agree')).toHaveCount(0);
    await shot('UJ-04.E3', 'AnnouncementDetail', father);
    const answer = { idempotencyKey: key(), announcementId, studentId, agrees: true, version: 1 };
    expect(await refusal(call(father, server, ConsentServiceDefinition, 'answerConsent', answer))).toBe('7:student');

    // Anna finds it under what is to do, and her answer counts; the teacher sees it live.
    await page.goto('/post');
    await expect(page.getByTestId('comm.received.due')).toHaveText('Offen, Antwort bis 30.09.2026');
    await page.getByTestId('comm.received.row').filter({ hasText: TITLE }).click();
    await page.getByTestId('comm.consent.agree').click();
    await expect(page.getByTestId('comm.consent.state')).toHaveText('Eingewilligt');
    const row = teacher.getByTestId('comm.registrations.row').filter({ hasText: lina.name });
    await expect(row).toContainText('Eingewilligt');
    await expect(row).toContainText(anna.name);

    // His page shows what holds, without any control and without who decided it.
    await expect(father.getByTestId('comm.consent.state')).toHaveText('Eingewilligt');
    await expect(father.getByTestId('comm.consent.change')).toHaveCount(0);
    await expect(father.locator('main')).not.toContainText(anna.name);
    await shot('UJ-04.E3', 'AnnouncementDetail', father);

    // The visit is off: the teacher takes the form back, and Anna's open page needs no answer any more.
    await teacher.getByTestId('comm.item.edit').click();
    await teacher.getByTestId('comm.edit.cancelEvent').click();
    await expect(teacher.getByTestId('comm.ask')).toContainText('Niemand kann mehr antworten.');
    await teacher.getByTestId('comm.ask.confirm').click();
    await expect(teacher.getByTestId('comm.item.cancelled')).toContainText('Zurückgezogen');
    await expect(page.getByTestId('comm.item.cancelled')).toContainText('Zurückgezogen');
    await expect(page.getByTestId('comm.consent.change')).toHaveCount(0);
  });

  test('an answer holds for the text it was given to @UJ-04.E55', async ({ page, server, mail, newPage, shot }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const admin = await newPage();
    await useSession(admin, 'karin');
    await rights(admin, server, mirjam.name, LEO.name, FULL);
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/post/announcements/new');
    await teacher.getByTestId('comm.edit.consent').click();
    await teacher.getByTestId('comm.edit.name').fill(TITLE);
    await teacher.getByTestId('comm.edit.question.consent').fill(QUESTION);
    await teacher.getByTestId('comm.edit.answerUntil').fill('30.09.2026');
    await teacher.getByTestId('comm.edit.publish').click();
    await expect(teacher.getByTestId('comm.item.title')).toHaveText(TITLE);
    const announcementId = teacher.url().split('/').pop()!;
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto(`/post/announcements/${announcementId}`);
    await page.getByTestId('comm.consent.agree').click();
    await expect(page.getByTestId('comm.consent.state')).toHaveText('Eingewilligt');

    // The teacher asks for something else: she reads what that means before anything is stored.
    await teacher.getByTestId('comm.item.edit').click();
    await teacher.getByTestId('comm.edit.question.consent').fill('Mein Kind darf allein nach Hause fahren.');
    await teacher.getByTestId('comm.edit.save').click();
    await expect(teacher.getByTestId('comm.ask')).toContainText('Kinder, für die schon jemand geantwortet hat: 1.');
    await shot('UJ-04.E55', 'AnnouncementEdit', teacher);
    await expect(page.getByTestId('comm.consent.question')).toHaveText(QUESTION);
    await teacher.getByTestId('comm.ask.confirm').click();
    await expect(teacher.getByTestId('comm.registrations.count')).toContainText('Für 0 von');

    // Mirjam's open page asks again; her yes stands there as one to the old version, and the server takes no answer to that one.
    await expect(page.getByTestId('comm.consent.question')).toHaveText('Mein Kind darf allein nach Hause fahren.');
    await expect(page.getByTestId('comm.consent.state')).toHaveCount(0);
    await expect(page.getByTestId('comm.consent.again')).toContainText('Deine Antwort galt für die alte Fassung');
    await expect(page.getByTestId('consents.decision')).toContainText('galt für die alte Fassung');
    await shot('UJ-04.E55', 'AnnouncementDetail');
    const studentId = await personId(admin, server, PersonKind.PERSON_KIND_STUDENT, LEO.name);
    const old = { idempotencyKey: key(), announcementId, studentId, agrees: true, version: 1 };
    expect(await refusal(call(page, server, ConsentServiceDefinition, 'answerConsent', old))).toBe('10:stale');
    await server.quiesce();
    expect((await noticeList(page))[0]).toContain(`«${TITLE}» wurde geändert. Bitte antworte nochmals`);
  });
});

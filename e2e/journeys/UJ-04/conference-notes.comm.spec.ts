import { LEO, MAEL, RETO, SANDRA, apart, call, key, personId, phones, refusal } from '../../fixtures/comm';
import {
  HELD,
  NOTICE,
  afterwards,
  careReads,
  claudia,
  entriesOf,
  lukas,
  mirjam,
  notes,
  offerNear,
  takes,
  worksAt,
  writes,
} from '../../fixtures/conference-notes';
import { LOWER, listed, makeRound, rowIn } from '../../fixtures/conference-rounds';
import { expect, test } from '../../fixtures';
import { block, openPhones } from '../../fixtures/lists';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { losesNetwork } from '../../fixtures/offline';
import { noticeList } from '../../fixtures/unlock';
import { guardianAccepts } from '../../fixtures/week';
import { PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';

// UJ-04.S95 to S97, E94 to E97 (slice 9B.45; wish #516): the notes of the conferences and the short talks. Boards ConferenceNotes, Conferences, ContactList.

const STUDENT = PersonKind.PERSON_KIND_STUDENT;

test.describe('UJ-04 notes of conferences', () => {
  test('the internal notes and the notes for the parents @UJ-04.S95 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const network = await losesNetwork(page);
    await useSession(page, 'lukas');
    await offerNear(page, server);
    const family = await newPage();
    await signInByLink(family, server, mail, mirjam.email);
    await takes(family, server, LEO.firstName, '16:00');
    await afterwards(server, page, family);

    await page.goto('/post/conferences');
    await page.getByTestId('conferences.row.notes').click();
    await expect(page.getByTestId('notes.child')).toHaveText(LEO.name);
    const entry = page.getByTestId('person.conference');
    await expect(entry.getByTestId('notes.title')).toHaveText(`${HELD}, 16:00`);
    await entry.getByTestId('notes.internal.edit').click();
    await entry.getByTestId('notes.text').fill('Leo braucht beim Rechnen mehr Zeit.');

    // Without a network nothing is lost: the page says so, and the text stays in its field.
    await network.lose();
    await entry.getByTestId('notes.save').click();
    await expect(entry.getByTestId('notes.offline')).toContainText(
      'Noch ist nichts gespeichert. Dein Text bleibt hier',
    );
    await expect(entry.getByTestId('notes.text')).toHaveValue('Leo braucht beim Rechnen mehr Zeit.');
    // The school admin wrote meanwhile: both texts are there.
    const admin = await newPage();
    await useSession(admin, 'karin');
    const leo = await personId(admin, server, STUDENT, LEO.name);
    await writes(admin, server, leo, 'internal', 'Die Mutter wünscht ein Gespräch im Frühling.');
    await network.find();
    await expect(entry.getByTestId('notes.meanwhile')).toContainText('Inzwischen hat Karin');
    await expect(entry.getByTestId('notes.meanwhile.text')).toHaveText('Die Mutter wünscht ein Gespräch im Frühling.');
    await expect(entry.getByTestId('notes.failed')).toHaveCount(0);
    await shot('UJ-04.S95', 'ConferenceNotes');
    await entry.getByTestId('notes.meanwhile.both').click();
    await entry.getByTestId('notes.save').click();
    await expect(entry.getByTestId('notes.internal.text')).toHaveText(
      'Die Mutter wünscht ein Gespräch im Frühling.\n\nLeo braucht beim Rechnen mehr Zeit.',
    );

    await entry.getByTestId('notes.parents.edit').click();
    await entry.getByTestId('notes.text').fill('Leo übt zweimal pro Woche das Einmaleins.');
    // Whoever leaves is asked first.
    await page.getByTestId('notes.back').click();
    await page.getByTestId('shell.leave.stay').click();
    await entry.getByTestId('notes.save').click();
    await expect(entry.getByTestId('notes.parents')).toContainText('noch nicht geteilt');

    // The page of the child has the same list; the family reads nothing yet.
    await page.goto(`/student/${leo}`);
    await expect(entry.getByTestId('notes.parents.text')).toHaveText('Leo übt zweimal pro Woche das Einmaleins.');
    await shot('UJ-04.S95', 'PersonDetail');
    await family.goto('/post/conferences');
    await expect(family.getByTestId('conferences.booking')).toBeVisible();
    await expect(family.getByTestId('conferences.notes')).toHaveCount(0);
  });

  test('shared with the parents, and from then on only added to @UJ-04.S96 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await useSession(page, 'lukas');
    await offerNear(page, server);
    const family = await newPage();
    await signInByLink(family, server, mail, mirjam.email);
    await takes(family, server, LEO.firstName, '16:00');
    await afterwards(server, page, family);
    const admin = await newPage();
    await useSession(admin, 'karin');
    const id = await personId(admin, server, STUDENT, LEO.name);
    await writes(page, server, id, 'internal', 'Nur für das Team gedacht.');
    await writes(page, server, id, 'parents', 'Leo übt zweimal pro Woche das Einmaleins.');
    await family.goto('/post/conferences');
    await expect(family.getByTestId('conferences.booking')).toBeVisible();

    await page.goto(`/student/${id}`);
    const entry = page.getByTestId('person.conference');
    await entry.getByTestId('notes.share').click();
    await expect(entry.getByTestId('notes.share.who')).toContainText(`Das lesen danach: ${mirjam.name}.`);
    await shot('UJ-04.S96', 'ConferenceNotes');
    await entry.getByTestId('notes.share.go').click();
    await expect(entry.getByTestId('notes.shared')).toHaveCount(1);
    // Live on the page of the parents, and only what is for them.
    const shared = family.getByTestId('conferences.notes');
    await expect(shared.getByTestId('conferences.notes.text')).toHaveText('Leo übt zweimal pro Woche das Einmaleins.');
    await expect(shared).not.toContainText('Team gedacht');

    // An addition is an entry of its own, and the parents hear of it when it is shared too.
    await entry.getByTestId('notes.parents.edit').click();
    await entry.getByTestId('notes.text').fill('Das Material liegt im Fach.');
    await entry.getByTestId('notes.save').click();
    await expect(entry.getByTestId('notes.parents.text')).toHaveText('Das Material liegt im Fach.');
    await server.quiesce();
    await expect(shared.getByTestId('conferences.notes.note')).toHaveCount(1);
    expect((await noticeList(family)).filter((n) => n === NOTICE(LEO.firstName))).toHaveLength(1);
    await entry.getByTestId('notes.share').click();
    await entry.getByTestId('notes.share.go').click();
    await expect(entry.getByTestId('notes.shared')).toHaveCount(2);
    await server.quiesce();
    const list = await noticeList(family);
    expect(list[0]).toBe(NOTICE(LEO.firstName));
    expect(list.join()).not.toContain('Einmaleins');
    await shot('UJ-04.S96', 'Notifications', family);
    await family.goto('/post/conferences');
    await expect(shared.getByTestId('conferences.notes.note')).toHaveCount(2);
    await expect(shared.getByTestId('conferences.notes.note').last()).toContainText(lukas.name);
    await shot('UJ-04.S96', 'Conferences', family);
  });

  test('a call from the telephone list becomes a short talk @UJ-04.S97 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await phones(admin, server, mirjam.name, { mobile: '+41790001122' });
    await useSession(page, 'lukas');
    await openPhones(page);
    // The device of the test has no telephone: the link stays what it is, and the page goes nowhere.
    const number = block(page, `${LEO.lastName} ${LEO.firstName}`).locator('a[href="tel:+41790001122"]').first();
    await number.click();
    const asked = page.getByTestId('call.note');
    await expect(asked).toContainText(`Gespräch notieren? (${LEO.name})`);
    await expect(asked.getByTestId('talk.day')).toHaveValue('11.01.2027');
    await expect(asked.getByTestId('talk.time')).toHaveValue('08:00');
    await expect(asked.getByTestId('talk.with').locator('option:checked')).toHaveText(mirjam.name);
    await expect(asked.getByTestId('talk.kind').locator('option:checked')).toHaveText('Telefon');
    await shot('UJ-04.S97', 'ContactList');
    // Left empty, nothing is stored.
    await asked.getByTestId('talk.save').click();
    await expect(asked).toHaveCount(0);
    const leo = await personId(admin, server, STUDENT, LEO.name);
    expect(await entriesOf(page, server, leo)).toEqual([]);
    await number.click();
    await expect(asked.getByTestId('call.notes')).toHaveAttribute('href', `/post/conferences/about/${leo}`);
    await asked.getByTestId('talk.text').fill('Leo holt morgen seine Brille ab.');
    await asked.getByTestId('talk.save').click();
    await expect(asked).toHaveCount(0);

    // On the page of the child, with one that is written down by hand.
    await page.goto(`/student/${leo}`);
    const talks = page.getByTestId('person.conference');
    await expect(talks.getByTestId('notes.title')).toHaveText('11.01.2027, 08:00 · Telefon');
    await expect(talks.getByTestId('notes.parents.text')).toHaveText('Leo holt morgen seine Brille ab.');
    await page.getByTestId('notes.talk').click();
    const form = page.getByTestId('notes.talking');
    await form.getByTestId('talk.kind').selectOption({ label: 'E-Mail' });
    await form.getByTestId('talk.day').fill('08.01.2027');
    await form.getByTestId('talk.time').fill('17:15');
    await form.getByTestId('talk.text').fill('Frage zum Skilager.');
    await form.getByTestId('talk.save').click();
    await expect(form).toHaveCount(0);
    await expect(talks).toHaveCount(2);
    await expect(talks.last().getByTestId('notes.title')).toHaveText('08.01.2027, 17:15 · E-Mail');
    await talks.last().getByTestId('notes.talk.edit').click();
    await form.getByTestId('talk.text').fill('Frage zum Skilager, beantwortet.');
    await form.getByTestId('talk.save').click();
    await expect(talks.last().getByTestId('notes.parents.text')).toHaveText('Frage zum Skilager, beantwortet.');
    await shot('UJ-04.S97', 'ConferenceNotes');
    await talks.last().getByTestId('notes.remove').click();
    await talks.last().getByTestId('notes.remove.go').click();
    await expect(talks).toHaveCount(1);
  });

  test('whoever is not of the team reads nothing @UJ-04.E94', async ({ page, server, mail, newPage, shot }) => {
    const coach = await newPage();
    await useSession(coach, 'lukas');
    await offerNear(coach, server);
    const family = await newPage();
    await signInByLink(family, server, mail, mirjam.email);
    await takes(family, server, LEO.firstName, '16:00');
    await afterwards(server, coach, family);
    const admin = await newPage();
    await useSession(admin, 'karin');
    const leo = await personId(admin, server, STUDENT, LEO.name);
    await writes(coach, server, leo, 'internal', 'Nur für das Team gedacht.');
    await writes(coach, server, leo, 'parents', 'Für die Eltern.');
    const [entry] = await entriesOf(coach, server, leo);

    // A care worker who is in no team of the child.
    await signIn(page, server, mail, claudia.email);
    await page.goto(`/post/conferences/about/${leo}`);
    await expect(page.getByTestId('notes.denied')).toHaveText('Zu diesem Kind gibt es hier nichts für dich.');
    await expect(page.getByTestId('person.conferences')).toHaveCount(0);
    await shot('UJ-04.E94', 'ConferenceNotes');
    const share = {
      idempotencyKey: key(),
      noteId: entry!.draft!.noteId,
      rowVersion: entry!.draft!.rowVersion,
      readerIds: entry!.readers.map((r) => r.id),
    };
    expect(await refusal(call(page, server, notes, 'shareConferenceNote', share))).toBe('7:entry');
    // The mother: neither the list of the school nor a note before it is shared.
    expect(await refusal(entriesOf(family, server, leo))).toMatch(/^7:/);
    expect((await call(family, server, notes, 'listSharedConferenceNotes', {})).conferences).toEqual([]);
    // The secretary sees that the conference took place, and nothing of the notes.
    const office = await newPage();
    await useSession(office, 'andrea');
    await office.goto(`/people/${leo}`);
    await expect(office.getByTestId('person.conference')).toContainText(`${HELD}, 16:00`);
    await expect(office.getByTestId('person.conferences')).not.toContainText('Team gedacht');
    await expect(office.getByTestId('person.conferences')).not.toContainText('Für die Eltern');
    await expect(office.getByTestId('notes.internal.edit')).toHaveCount(0);
    await expect(office.getByTestId('notes.talk')).toHaveCount(0);
  });

  test('separated parents read the notes of their own conference @UJ-04.E95', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await apart(admin, server);
    const reto = await newPage();
    await guardianAccepts(admin, reto, server, mail, RETO);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await useSession(page, 'lukas');
    await offerNear(page, server, MAEL.name);
    await offerNear(page, server, MAEL.name, '16:30');
    await takes(reto, server, MAEL.firstName, '16:00');
    await takes(sandra, server, MAEL.firstName, '16:30');
    await afterwards(server, page, reto, sandra, admin);

    const mael = await personId(admin, server, STUDENT, MAEL.name);
    await page.goto(`/student/${mael}`);
    const his = page.getByTestId('person.conference').filter({ hasText: '16:00' });
    await his.getByTestId('notes.parents.edit').click();
    await his.getByTestId('notes.text').fill('Mael liest gern vor.');
    await his.getByTestId('notes.save').click();
    await his.getByTestId('notes.share').click();
    await expect(his.getByTestId('notes.share.who')).toContainText(`Das lesen danach: ${RETO.name}.`);
    await his.getByTestId('notes.share.go').click();
    await expect(his.getByTestId('notes.shared')).toHaveCount(1);
    // A call with nobody of them named: nobody may read it.
    await page.getByTestId('notes.talk').click();
    const form = page.getByTestId('notes.talking');
    await form.getByTestId('talk.with').selectOption({ label: 'Jemand anderes' });
    await form.getByTestId('talk.text').fill('Die Grossmutter holt ihn morgen ab.');
    await form.getByTestId('talk.save').click();
    const talk = page.getByTestId('person.conference').filter({ hasText: 'Telefon' });
    await talk.getByTestId('notes.share').click();
    await expect(talk.getByTestId('notes.share.nobody')).toBeVisible();
    await expect(talk.getByTestId('notes.share.go')).toHaveCount(0);
    await shot('UJ-04.E95', 'ConferenceNotes');

    await reto.goto('/post/conferences');
    await expect(reto.getByTestId('conferences.notes.text')).toHaveText('Mael liest gern vor.');
    await shot('UJ-04.E95', 'Conferences', reto);
    await server.quiesce();
    expect(await noticeList(reto)).toContain(NOTICE(MAEL.firstName));
    expect((await noticeList(sandra)).join()).not.toContain('Notizen');
    await sandra.goto('/post/conferences');
    await expect(sandra.getByTestId('conferences.booking')).toBeVisible();
    await expect(sandra.getByTestId('conferences.notes')).toHaveCount(0);
  });

  test('the care of a level reads its notes only with the setting of the school @UJ-04.E96', async ({
    page,
    server,
    mail,
    newPage,
    newTab,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await makeRound(admin, server);
    await worksAt(admin, server, claudia.name, LOWER);
    const coach = await newPage();
    await useSession(coach, 'lukas');
    await offerNear(coach, server);
    const family = await newPage();
    await signInByLink(family, server, mail, mirjam.email);
    await takes(family, server, LEO.firstName, '16:00');
    await afterwards(server, admin, coach, family);
    const leo = await personId(admin, server, STUDENT, LEO.name);
    await writes(coach, server, leo, 'internal', 'Nur für das Team gedacht.');

    // As delivered: no conferences in her list, and of the notes about Leo only what she writes herself.
    await signIn(page, server, mail, claudia.email);
    await page.goto('/post/conferences');
    await expect(page.getByTestId('rounds.none')).toBeVisible();
    const care = await newTab();
    await care.goto(`/post/conferences/about/${leo}`);
    await care.getByTestId('notes.talk').click();
    await care.getByTestId('talk.text').fill('Leo hat seine Jacke vergessen.');
    await care.getByTestId('talk.save').click();
    const entries = care.getByTestId('person.conference');
    await expect(entries.getByTestId('notes.parents.text')).toHaveText('Leo hat seine Jacke vergessen.');
    await expect(entries).toHaveCount(1);

    // The school admin switches it on: the list is there, live, and leads to every note; she changes none that is not hers.
    await careReads(admin, true);
    await shot('UJ-04.E96', 'SettingsSchool', admin);
    await shot('UJ-04.E96', 'ConferenceRounds');
    await rowIn(page, listed(LEO)).getByTestId('rounds.row.notes').click();
    await expect(page.getByTestId('notes.child')).toHaveText(LEO.name);
    await expect(page.getByTestId('notes.internal.text')).toHaveText('Nur für das Team gedacht.');
    await expect(page.getByTestId('notes.internal.edit')).toHaveCount(0);
    await shot('UJ-04.E96', 'ConferenceNotes');

    // Off again: the open page has her own talk alone, live.
    await careReads(admin, false);
    await expect(page.getByTestId('notes.internal.text')).toHaveCount(0);
    await expect(page.getByTestId('person.conference')).toHaveCount(1);
    await page.getByTestId('notes.back').click();
    await expect(page.getByTestId('rounds.none')).toBeVisible();
  });

  test('a question about a text that changes meanwhile is closed @UJ-04.E97', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await useSession(page, 'lukas');
    await offerNear(page, server);
    const family = await newPage();
    await signInByLink(family, server, mail, mirjam.email);
    await takes(family, server, LEO.firstName, '16:00');
    const admin = await newPage();
    await useSession(admin, 'karin');
    await afterwards(server, page, family, admin);
    const leo = await personId(admin, server, STUDENT, LEO.name);
    await writes(page, server, leo, 'parents', 'Leo übt das Einmaleins.');
    await page.goto(`/student/${leo}`);
    const entry = page.getByTestId('person.conference');
    await entry.getByTestId('notes.share').click();
    await expect(entry.getByTestId('notes.share.who')).toBeVisible();

    await writes(admin, server, leo, 'parents', 'Leo übt das Einmaleins und liest.');
    const changed = 'Hier hat sich inzwischen etwas geändert. Bitte schau es noch einmal an.';
    await expect(entry.getByTestId('notes.problem')).toHaveText(changed);
    await expect(entry.getByTestId('notes.share.ask')).toHaveCount(0);
    await expect(entry.getByTestId('notes.parents.text')).toHaveText('Leo übt das Einmaleins und liest.');
    await shot('UJ-04.E97', 'ConferenceNotes');
    expect((await call(family, server, notes, 'listSharedConferenceNotes', {})).conferences).toEqual([]);
    await entry.getByTestId('notes.share').click();
    await entry.getByTestId('notes.share.go').click();
    await expect(entry.getByTestId('notes.shared.text')).toHaveText('Leo übt das Einmaleins und liest.');
    await family.goto('/post/conferences');
    await expect(family.getByTestId('conferences.notes.text')).toHaveText('Leo übt das Einmaleins und liest.');

    // The same before a talk is removed.
    await page.getByTestId('notes.talk').click();
    await page.getByTestId('talk.text').fill('Frage zum Skilager.');
    await page.getByTestId('talk.save').click();
    const talk = entry.filter({ hasText: 'Telefon' });
    await talk.getByTestId('notes.remove').click();
    await expect(talk.getByTestId('notes.remove.ask')).toBeVisible();
    const stored = (await entriesOf(admin, server, leo)).find((e) => e.talkId)!;
    await call(admin, server, notes, 'saveShortTalk', {
      idempotencyKey: key(),
      talkId: stored.talkId,
      rowVersion: stored.draft!.rowVersion,
      kind: stored.kind,
      day: stored.day,
      startsAt: stored.startsAt,
      text: 'Frage zum Skilager, noch offen.',
    });
    await expect(talk.getByTestId('notes.problem')).toHaveText(changed);
    await expect(talk.getByTestId('notes.remove.ask')).toHaveCount(0);
    await expect(talk.getByTestId('notes.parents.text')).toHaveText('Frage zum Skilager, noch offen.');
  });
});

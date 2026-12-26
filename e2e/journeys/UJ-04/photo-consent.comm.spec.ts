import type { Page } from '@playwright/test';
import { AnnouncementServiceDefinition } from '../../../frontend/src/gen/schulkern/comm/v1/announcements';
import { MasterDataServiceDefinition, PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import {
  EXCURSION,
  FULL,
  LEO,
  MAEL,
  RETO,
  SANDRA,
  at,
  auditOf,
  call,
  guardianOf,
  key,
  personId,
  rights,
} from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { signInByLink, useSession } from '../../fixtures/login';
import { takeOver } from '../../fixtures/permissions';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { guardianAccepts } from '../../fixtures/week';

// UJ-04.S5, S55, S56, E10 and E54 (slice 8A.8): photos appear only while every child on them has the consent for the audience, and one guardian's
// no is enough. Boards Consents, AnnouncementEdit and AnnouncementDetail.

const { mirjam, andrea, lukas } = seed.people;
/** A child of another class and another coach. */
const BEN = seed.roster.students.find((s) => s.name === 'Ben Aeschlimann')!;
/** A child of the class whose family never consented. */
const THIRD = seed.roster.students.find((s) => s.class === LEO.class && s.name !== LEO.name && s.name !== MAEL.name)!;
const TITLE = 'Fotos vom Klassenfest';
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
  'base64',
);
const picture = (n: number) => ({ name: `IMG_${n}.png`, mimeType: 'image/png', buffer: PNG });

/** The school admin gives the guardians the right to consent; the roster import does not. */
async function mayConsent(admin: Page, server: Server): Promise<void> {
  await useSession(admin, 'karin');
  await rights(admin, server, mirjam.name, LEO.name, FULL);
  await rights(admin, server, SANDRA.name, MAEL.name, FULL);
  await rights(admin, server, RETO.name, MAEL.name, FULL);
}

const audience = (page: Page, name: string) => page.getByTestId('consents.photo').filter({ hasText: name });

/** Opens the page of the consents from the account, at a child. */
async function consentsOf(page: Page, child?: string): Promise<void> {
  await page.goto('/account');
  await page.getByTestId('account.consents').click();
  if (child) await page.getByTestId('consents.child').filter({ hasText: child }).click();
}

/** Gives the consent for the class on the page of the consents, and the office takes it over. */
async function agree(page: Page, office: Page, server: Server, child?: string): Promise<void> {
  await consentsOf(page, child);
  const row = audience(page, 'Klasse');
  await expect(row.getByTestId('consents.photo.state')).toHaveText('Keine Einwilligung');
  await row.getByTestId('consents.photo.yes').click();
  await expect(page.getByTestId('consents.said')).toContainText('sobald das Sekretariat sie übernommen hat');
  await expect(row.getByTestId('consents.decision')).toContainText('wartet auf das Sekretariat');
  await expect(row.getByTestId('consents.photo.state')).toHaveText('Keine Einwilligung');
  await takeOver(office, server);
  await expect(row.getByTestId('consents.photo.state')).toHaveText('Eingewilligt');
  await expect(row.getByTestId('consents.decision')).toContainText('Du: Ja, 21.09.2026');
}

/** Tags the children on the photo with the number. */
async function mark(page: Page, index: number, children: readonly string[]): Promise<void> {
  const item = page.getByTestId('comm.photos.item').nth(index);
  await item.getByTestId('comm.photos.mark').click();
  for (const child of children) {
    await item.getByTestId('comm.photos.search').fill(child);
    await item.getByTestId('comm.photos.found').click();
  }
  await expect(item.getByTestId('comm.photos.child')).toHaveCount(children.length);
  await item.getByTestId('comm.photos.mark').click();
}

/** Uploads photos on the open form and tags them, one list of children per photo. */
async function addPhotos(page: Page, tags: readonly (readonly string[])[]): Promise<void> {
  await page.getByTestId('comm.photos.upload').setInputFiles(tags.map((_, i) => picture(i + 1)));
  await expect(page.getByTestId('comm.photos.item')).toHaveCount(tags.length);
  for (const [i, children] of tags.entries()) await mark(page, i, children);
}

test.describe('UJ-04 photo consent', () => {
  test('publishing stops for a child without photo consent @UJ-04.S5 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const admin = await newPage();
    await mayConsent(admin, server);
    const guardian = await newPage();
    await signInByLink(guardian, server, mail, mirjam.email);
    await agree(guardian, admin, server, LEO.firstName);
    await shot('UJ-04.S5', 'Consents', guardian);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await agree(sandra, admin, server);

    await useSession(page, 'lukas');
    await page.goto('/post/announcements/new');
    await page.getByTestId('comm.edit.name').fill(TITLE);
    await addPhotos(page, [[LEO.name], [LEO.name, MAEL.name]]);
    // The third one she adds as a file: it is a photo all the same, and nothing goes out before she says who is on it.
    await page.getByTestId('comm.edit.upload').setInputFiles([picture(3)]);
    await expect(page.getByTestId('comm.edit.file.moved')).toContainText('Bilder stehen unten bei den Fotos.');
    await expect(page.getByTestId('comm.photos.item')).toHaveCount(3);
    await expect(page.getByTestId('comm.edit.file')).toHaveCount(0);
    await page.getByTestId('comm.edit.publish').click();
    await expect(page.getByTestId('comm.photos.unsaid')).toContainText('Markiere auf jedem Foto alle Kinder');
    await expect(page.getByTestId('comm.photos.others')).toContainText('zum Beispiel aus einer anderen Klasse');
    await mark(page, 2, [THIRD.name]);
    await page.getByTestId('comm.edit.publish').click();
    await expect(page.getByTestId('comm.photos.missing')).toHaveText(`${THIRD.name} auf Foto 3, Publikum «Klasse»`);
    await expect(page.getByTestId('comm.photos.stopped')).toContainText('Nur du siehst diesen Hinweis.');
    await shot('UJ-04.S5', 'AnnouncementEdit');
    await server.quiesce();
    await guardian.goto('/post');
    await expect(guardian.getByTestId('comm.empty')).toBeVisible();

    await page.getByTestId('comm.photos.take').click();
    await expect(page.getByTestId('comm.photos.removed')).toHaveText('Foto 3 ist entfernt.');
    await page.getByTestId('comm.edit.publish').click();
    await expect(page.getByTestId('comm.item.title')).toHaveText(TITLE);

    // Mirjam sees the two photos and nothing of the third, live.
    await guardian.getByTestId('comm.received.row').filter({ hasText: TITLE }).click();
    await expect(guardian.getByTestId('comm.photo.image')).toHaveCount(2);
    await expect(guardian.locator('main')).not.toContainText(THIRD.name);
    await expect(guardian.getByTestId('comm.item.hidden')).toHaveCount(0);
    await shot('UJ-04.S5', 'AnnouncementDetail', guardian);
  });

  test('a revoked consent hides the photos of the child from everyone @UJ-04.E10', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const admin = await newPage();
    await mayConsent(admin, server);
    await signInByLink(page, server, mail, mirjam.email);
    await agree(page, admin, server, LEO.firstName);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await agree(sandra, admin, server);
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/post/announcements/new');
    await teacher.getByTestId('comm.edit.name').fill(TITLE);
    await addPhotos(teacher, [[LEO.name], [MAEL.name]]);
    await teacher.getByTestId('comm.edit.publish').click();
    await expect(teacher.getByTestId('comm.item.title')).toHaveText(TITLE);
    await expect(teacher.getByTestId('comm.photo.image')).toHaveCount(2);
    const announcementId = teacher.url().split('/').pop()!;
    const open = await call(teacher, server, AnnouncementServiceDefinition, 'getAnnouncement', { announcementId });
    const [leos, maels] = open.announcement!.content!.photos;
    const address = (id: string) => `/api/comm/attachments/${id}`;
    await sandra.goto(`/post/announcements/${announcementId}`);
    await expect(sandra.getByTestId('comm.photo.image')).toHaveCount(2);

    // The warning names the effect; until she confirms nothing changes.
    const row = audience(page, 'Klasse');
    await row.getByTestId('consents.photo.no').click();
    await expect(page.getByTestId('consents.ask')).toContainText(
      `Fotos in Mitteilungen an die Klasse, auf denen ${LEO.firstName} markiert ist, werden für alle ausgeblendet.`,
    );
    await shot('UJ-04.E10', 'Consents');
    expect((await sandra.request.get(address(leos!.attachmentId))).status()).toBe(200);
    await page.getByTestId('consents.revoke').click();
    // Until the office takes it over the photo stays.
    await expect(page.getByTestId('consents.said')).toContainText('sobald das Sekretariat sie übernommen hat');
    expect((await sandra.request.get(address(leos!.attachmentId))).status()).toBe(200);
    await takeOver(admin, server);
    await expect(row.getByTestId('consents.photo.state')).toHaveText('Nicht eingewilligt');

    // The open page of another family loses Leo's photo, live, and the other one stays; its address answers nobody any more.
    await expect(sandra.getByTestId('comm.photo.image')).toHaveCount(1);
    for (const who of [sandra, teacher, page])
      expect((await who.request.get(address(leos!.attachmentId))).status()).toBe(404);
    expect((await sandra.request.get(address(maels!.attachmentId))).status()).toBe(200);
    await expect(sandra.getByTestId('comm.item.hidden')).toHaveCount(0);
    await expect(teacher.getByTestId('comm.item.hidden')).toHaveText(
      'Foto 1 ist seit 21.09.2026 ausgeblendet: Eine Foto-Einwilligung wurde widerrufen.',
    );
    await shot('UJ-04.E10', 'AnnouncementDetail', teacher);
    // In the form Leo stays marked on it: she can only take the photo out.
    await teacher.goto(`/post/announcements/${announcementId}/edit`);
    const hidden = teacher.getByTestId('comm.photos.item').first();
    await expect(hidden.getByTestId('comm.photos.hidden')).toContainText('Wer markiert ist, bleibt markiert.');
    await expect(hidden.getByTestId('comm.photos.child')).toHaveText(LEO.name);
    await expect(hidden.getByTestId('comm.photos.mark')).toHaveCount(0);
    await expect(hidden.getByTestId('comm.photos.nobody')).toHaveCount(0);
    await expect(hidden.getByTestId('comm.photos.takeHidden')).toHaveText('Foto 1 aus der Serie entfernen');

    await server.quiesce();
    expect((await noticeList(page))[0]).toContain('gilt jetzt: nicht erlaubt');
    expect(await auditOf(admin, server, 'CONSENT_CHANGED')).toHaveLength(3);
  });

  test('a child of another class joins, and the photo needs the wider consent @UJ-04.S56', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const admin = await newPage();
    await mayConsent(admin, server);
    const move = async (names: readonly string[], coach: string) =>
      call(admin, server, MasterDataServiceDefinition, 'moveCoachees', {
        idempotencyKey: key(),
        studentIds: await Promise.all(
          names.map((name) => personId(admin, server, PersonKind.PERSON_KIND_STUDENT, name)),
        ),
        coachUserId: await personId(admin, server, PersonKind.PERSON_KIND_STAFF, coach),
      });
    // Lukas coaches Leo and Mael of his class alone; Leo's family agrees for the class, Mael's for the school too.
    const others = seed.roster.students.filter((s) => s.coach === lukas.name && s.class !== LEO.class);
    await move(
      others.map((s) => s.name),
      BEN.coach,
    );
    const office = await newPage();
    await useSession(office, 'andrea');
    const mother = await newPage();
    await signInByLink(mother, server, mail, mirjam.email);
    await agree(mother, office, server, LEO.firstName);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await agree(sandra, office, server);
    await audience(sandra, 'Schule').getByTestId('consents.photo.yes').click();
    await expect(audience(sandra, 'Schule').getByTestId('consents.decision')).toBeVisible();
    await takeOver(office, server);
    await expect(audience(sandra, 'Schule').getByTestId('consents.photo.state')).toHaveText('Eingewilligt');

    await useSession(page, 'lukas');
    await page.goto('/post/announcements/new');
    await page.getByTestId('comm.edit.event').click();
    await page.getByTestId('comm.edit.name').fill(EXCURSION);
    await page.getByTestId('comm.edit.day').fill('06.10.2026');
    await page.getByTestId('comm.edit.from').fill('08:30');
    await page.getByTestId('comm.edit.to').fill('15:30');
    await page.getByTestId('comm.edit.until').fill('02.10.2026');
    await page.getByTestId('comm.edit.audience').selectOption({ label: 'Meine Coachees' });
    await expect(page.getByTestId('comm.edit.reach')).toContainText('2 Kinder');
    await addPhotos(page, [[LEO.name], [MAEL.name]]);
    await page.getByTestId('comm.edit.publish').click();
    await expect(page.getByTestId('comm.item.title')).toHaveText(EXCURSION);
    await expect(page.getByTestId('comm.photo.image')).toHaveCount(2);
    const event = page.url();
    await sandra.goto(event);
    await expect(sandra.getByTestId('comm.photo.image')).toHaveCount(2);

    // Ben of another class gets Lukas as his coach, and with him the event the next morning.
    await move([BEN.name], lukas.name);
    await at(server, '2026-09-22T05:00:00+02:00');

    // The author reads which photo is hidden and why, not because of whom; the families have one photo less and no word about it.
    await page.goto(event);
    await expect(page.getByTestId('comm.item.hidden')).toHaveText(
      'Foto 1 ist ausgeblendet: Die Mitteilung geht jetzt auch an eine Familie aus einer anderen Klasse, und dafür fehlt eine Foto-Einwilligung.',
    );
    await expect(page.getByTestId('comm.photo.image')).toHaveCount(1);
    await expect(page.getByRole('img', { name: 'Foto 2' })).toBeVisible();
    await shot('UJ-04.S56', 'AnnouncementDetail');
    const father = await newPage();
    await signInByLink(father, server, mail, guardianOf(BEN.name).email);
    for (const family of [father, sandra]) {
      await family.goto(event);
      await expect(family.getByTestId('comm.item.title')).toHaveText(EXCURSION);
      await expect(family.getByTestId('comm.photo.image')).toHaveCount(1);
      await expect(family.getByTestId('comm.item.hidden')).toHaveCount(0);
    }
    await shot('UJ-04.S56', 'AnnouncementDetail', father);

    // With the consent for the school Leo's photo is back, live.
    await consentsOf(mother, LEO.firstName);
    await audience(mother, 'Schule').getByTestId('consents.photo.yes').click();
    await expect(audience(mother, 'Schule').getByTestId('consents.decision')).toBeVisible();
    await takeOver(office, server);
    await expect(father.getByTestId('comm.photo.image')).toHaveCount(2);
  });

  test('one guardian says no, and no holds until he changes it @UJ-04.E54', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const admin = await newPage();
    await mayConsent(admin, server);
    await signInByLink(page, server, mail, SANDRA.email);
    await agree(page, admin, server);
    const reto = await newPage();
    await guardianAccepts(admin, reto, server, mail, RETO);
    await consentsOf(reto);
    const [hers, his] = [audience(page, 'Klasse'), audience(reto, 'Klasse')];
    await expect(his.getByTestId('consents.decision')).toContainText(`${SANDRA.name}: Ja, 21.09.2026`);
    await his.getByTestId('consents.photo.no').click();
    await reto.getByTestId('consents.revoke').click();
    await expect(his.getByTestId('consents.decision').filter({ hasText: 'Du' })).toContainText(
      'wartet auf das Sekretariat',
    );
    await takeOver(admin, server);
    await expect(his.getByTestId('consents.photo.state')).toHaveText('Nicht eingewilligt');

    // Sandra's page follows, names who said no, and her yes alone opens nothing.
    await expect(hers.getByTestId('consents.photo.state')).toHaveText('Nicht eingewilligt');
    await expect(hers.getByTestId('consents.against')).toHaveText(`Es gilt Nein, bis ${RETO.name} es ändert.`);
    await expect(hers.getByTestId('consents.decision')).toHaveCount(2);
    await shot('UJ-04.E54', 'Consents');
    await server.quiesce();
    expect((await noticeList(page)).join()).toContain(
      `${RETO.name} hat für ${MAEL.name} zu «Fotos und Videos: Klasse» geantwortet: nicht erlaubt.`,
    );

    await his.getByTestId('consents.photo.yes').click();
    await expect(his.getByTestId('consents.decision').filter({ hasText: 'Du: Ja' })).toBeVisible();
    await takeOver(admin, server);
    await expect(his.getByTestId('consents.photo.state')).toHaveText('Eingewilligt');
    await consentsOf(page);
    await expect(hers.getByTestId('consents.photo.state')).toHaveText('Eingewilligt');
    await expect(hers.getByTestId('consents.against')).toHaveCount(0);
  });

  test('the office enters a paper and looks after the public photos @UJ-04.S55 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    await mayConsent(await newPage(), server);
    await useSession(page, 'andrea');
    await page.goto('/post');
    await page.getByTestId('comm.tab.consents').click();
    await expect(page.getByTestId('consents.takedown.none')).toBeVisible();

    // Mirjam takes back her consent for the public: the question says what the school can do, and the office gets it at once.
    const guardian = await newPage();
    await signInByLink(guardian, server, mail, mirjam.email);
    await consentsOf(guardian, LEO.firstName);
    const open = audience(guardian, 'Öffentlich');
    await open.getByTestId('consents.photo.yes').click();
    await expect(open.getByTestId('consents.decision')).toBeVisible();
    await takeOver(page, server);
    await expect(open.getByTestId('consents.photo.state')).toHaveText('Eingewilligt');
    await open.getByTestId('consents.photo.no').click();
    await expect(guardian.getByTestId('consents.ask')).toContainText('Was gedruckt ist, lässt sich nicht zurückholen.');
    await guardian.getByTestId('consents.revoke').click();
    await expect(open.getByTestId('consents.decision').filter({ hasText: 'wartet' })).toBeVisible();
    await takeOver(page, server);
    const task = page.getByTestId('consents.takedown');
    await expect(task).toContainText(LEO.name);
    await expect(task).toContainText('Widerrufen am 21.09.2026');
    await task.getByTestId('consents.takedown.settle').click();
    await expect(task.getByTestId('consents.takedown.done')).toContainText(`Erledigt von ${andrea.name}`);

    // Reto brought his consent on paper.
    await page.getByTestId('consents.search').fill(MAEL.name);
    await page.getByTestId('consents.found').click();
    await page.getByTestId('consents.paper.what').selectOption({ label: 'Fotos: Klasse' });
    await page.getByTestId('consents.paper.who').selectOption({ label: RETO.name });
    await page.getByTestId('consents.paper.yes').check();
    await page.getByTestId('consents.paper.save').click();
    await expect(page.getByText('Schreib eine Notiz zum Papier.')).toBeVisible();
    await page.getByTestId('consents.paper.note').fill('Ordner 3, 18.09.2026');
    await page.getByTestId('consents.paper.save').click();
    await expect(page.getByTestId('consents.said')).toHaveText(`Eingetragen: Antwort von ${RETO.name}.`);
    await expect(audience(page, 'Klasse').getByTestId('consents.decision')).toContainText(
      `vom Papier eingetragen von ${andrea.name} («Ordner 3, 18.09.2026»)`,
    );
    await shot('UJ-04.S55', 'Consents');

    // Sandra reads what holds and who entered it, not the note.
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await consentsOf(sandra);
    const row = audience(sandra, 'Klasse');
    await expect(row.getByTestId('consents.photo.state')).toHaveText('Eingewilligt');
    await expect(row.getByTestId('consents.decision')).toContainText(`vom Papier eingetragen von ${andrea.name}`);
    await expect(row).not.toContainText('Ordner 3');
    await server.quiesce();
    expect((await noticeList(sandra))[0]).toContain(
      `${RETO.name} hat für ${MAEL.name} zu «Fotos und Videos: Klasse» geantwortet: erlaubt.`,
    );
  });
});

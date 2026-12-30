import type { Page } from '@playwright/test';
import { AnnouncementServiceDefinition } from '../../../frontend/src/gen/schulkern/comm/v1/announcements';
import { EXCURSION, FULL, LEO, MAEL, RETO, SANDRA, at, auditOf, call, rights } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { signInByLink, useSession } from '../../fixtures/login';
import {
  PHOTOS,
  PUBLIC,
  SCHOOL,
  answer,
  childCard,
  choose,
  openPermissions,
  takeOver,
  topic,
} from '../../fixtures/permissions';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';

// UJ-04.S5, S55 and E10 (slice 8A.8): photos appear only while the photos inside the school are allowed for every child on them. What the families
// answer and what holds: core/permissions (UJ-17.S194 to S197). Boards Permissions, Consents, AnnouncementEdit and AnnouncementDetail.

const { mirjam, andrea } = seed.people;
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

/** A guardian allows the photos inside the school for a child, and the office takes it over. */
async function agree(page: Page, office: Page, server: Server, child: string): Promise<void> {
  await answer(page, server, child, SCHOOL, 1);
  await takeOver(office, server);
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
    await openPermissions(guardian);
    const row = topic(guardian, PHOTOS, childCard(guardian, LEO.name));
    await choose(row, 'Erlaubt');
    await expect(row.getByTestId('permissions.saved')).toContainText('Gilt, sobald das Sekretariat');
    await expect(row.getByTestId('permissions.topic.holds')).toHaveText('Noch nicht beantwortet');
    await takeOver(admin, server);
    await expect(row.getByTestId('permissions.topic.holds')).toHaveText('Erlaubt');
    await shot('UJ-04.S5', 'Permissions', guardian);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await agree(sandra, admin, server, MAEL.name);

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
    await expect(page.getByTestId('comm.photos.missing')).toHaveText(`${THIRD.name} auf Foto 3`);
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
    await agree(page, admin, server, LEO.name);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await agree(sandra, admin, server, MAEL.name);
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

    // Until the office takes it over the photo stays.
    await openPermissions(page);
    const row = topic(page, PHOTOS, childCard(page, LEO.name));
    await choose(row, 'Nicht erlaubt');
    await expect(row.getByTestId('permissions.topic.withdrawn')).toHaveText('Widerruf gemeldet');
    await shot('UJ-04.E10', 'Permissions');
    expect((await sandra.request.get(address(leos!.attachmentId))).status()).toBe(200);
    await takeOver(admin, server);
    await expect(row.getByTestId('permissions.topic.holds')).toHaveText('Nicht erlaubt');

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

  test('the office enters a paper and looks after the public photos @UJ-04.S55 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    await mayConsent(await newPage(), server);
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/post/announcements/new');
    await teacher.getByTestId('comm.edit.consent').click();
    await teacher.getByTestId('comm.edit.name').fill(EXCURSION);
    await teacher.getByTestId('comm.edit.question.consent').fill('Mein Kind darf auf dem Ausflug baden.');
    await teacher.getByTestId('comm.edit.answerUntil').fill('30.09.2026');
    await teacher.getByTestId('comm.edit.publish').click();
    await expect(teacher.getByTestId('comm.item.title')).toHaveText(EXCURSION);
    const form = teacher.url();
    await useSession(page, 'andrea');
    await page.goto('/post');
    await page.getByTestId('comm.tab.consents').click();
    await expect(page.getByTestId('consents.takedown.none')).toBeVisible();

    // Mirjam takes back what she allowed in public: the office gets it at once.
    const guardian = await newPage();
    await signInByLink(guardian, server, mail, mirjam.email);
    for (const says of [1, 0]) {
      await answer(guardian, server, LEO.name, PUBLIC, says);
      await takeOver(page, server);
    }
    const task = page.getByTestId('consents.takedown');
    await expect(task).toContainText(LEO.name);
    await expect(task).toContainText('Widerrufen am 21.09.2026');
    await task.getByTestId('consents.takedown.settle').click();
    await expect(task.getByTestId('consents.takedown.done')).toContainText(`Erledigt von ${andrea.name}`);

    // Reto brought his consent on paper.
    await page.getByTestId('consents.search').fill(MAEL.name);
    await page.getByTestId('consents.found').click();
    await page.getByTestId('consents.paper.what').selectOption({ label: EXCURSION });
    await page.getByTestId('consents.paper.who').selectOption({ label: RETO.name });
    await page.getByTestId('consents.paper.yes').check();
    await page.getByTestId('consents.paper.save').click();
    await expect(page.getByText('Schreib eine Notiz zum Papier.')).toBeVisible();
    await page.getByTestId('consents.paper.note').fill('Ordner 3, 18.09.2026');
    await page.getByTestId('consents.paper.save').click();
    await expect(page.getByTestId('consents.said')).toHaveText(`Eingetragen: Antwort von ${RETO.name}.`);
    await expect(page.getByTestId('consents.form').getByTestId('consents.decision')).toContainText(
      `vom Papier eingetragen von ${andrea.name} («Ordner 3, 18.09.2026»)`,
    );
    await shot('UJ-04.S55', 'Consents');

    // Sandra reads what holds and who entered it, not the note.
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto(form);
    await expect(sandra.getByTestId('comm.consent.state')).toHaveText('Eingewilligt');
    await expect(sandra.getByTestId('consents.decision')).toContainText(`vom Papier eingetragen von ${andrea.name}`);
    await expect(sandra.locator('main')).not.toContainText('Ordner 3');
    await server.quiesce();
    expect((await noticeList(sandra)).join()).toContain(EXCURSION);
  });
});

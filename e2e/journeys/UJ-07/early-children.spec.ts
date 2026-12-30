import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import { ContactListServiceDefinition as lists } from '../../../frontend/src/gen/schulkern/core/v1/lists';
import { expect, test } from '../../fixtures';
import { eventsDuring } from '../../fixtures/dates';
import { notices, noticeTexts } from '../../fixtures/decide';
import { asStaff, parts } from '../../fixtures/early-dates';
import { pdfText } from '../../fixtures/exports';
import { codeOf, withRpc } from '../../fixtures/health';
import { PETRA, download } from '../../fixtures/lists';
import { signIn } from '../../fixtures/login';
import { COACHES, coachee, inYear, prepareChildren, releasePart, under } from '../../fixtures/next-year';
import type { RawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-07.S41 to S44: which coach has which child and the classes with their children, for the team before the release (slice 9B.46; REQ-CUST-GOV-085; boards
// Rollover, DatesPreview, CoachList, ClassList). The day is Monday 10.05.2027. Who reads whom in every combination: Go test UJ-07.E40.

const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!;
const RUTH = staff('Ruth Ammann');
const { mirjam, lukas } = seed.people;

const at = (page: Page, id: string) => page.getByTestId(id);
const openPart = (page: Page, part: string, year: string) => page.goto(`/school-year/team/${part}?year=${year}`);
const openList = (page: Page, list: string, year: string) => page.goto(`/lists/${list}?year=${year}`);
const classList = (rpc: RawRpc, yearId: string) =>
  codeOf(firstValueFrom(rpc.transport.request(lists, lists.methods.getClassList, { yearId }).pipe(toArray())));
const coachList = (rpc: RawRpc, yearId: string) =>
  codeOf(firstValueFrom(rpc.transport.request(lists, lists.methods.getCoachList, { yearId }).pipe(toArray())));

test.describe('UJ-07 the coaches and the classes of the next school year, early for the team', () => {
  test('every coach reads the children of her level at her site, and no family learns of it @UJ-07.S41 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const year = await prepareChildren(page, server, mail);
    const [ruth, mother] = [await newPage(), await newPage()];
    await signIn(ruth, server, mail, RUTH.email);
    await signIn(mother, server, mail, mirjam.email);
    await server.quiesce();
    const mails = (await mail.to(mirjam.email)).length;

    const heard = await eventsDuring(mother, server, async () => {
      await page.goto('/school-year');
      const state = at(page, 'schoolyear.coaches.state');
      await expect(state).toHaveText('Die Einteilung ist noch nicht fürs Team freigegeben.');
      await expect(at(page, 'schoolyear.classes.state')).toBeVisible();
      await shot('UJ-07.S41', 'Rollover');
      await at(page, 'schoolyear.coaches.open').click();
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('Coaches 2027/28 fürs Team');
      await expect(page.getByText('jeder Coach alle Kinder der eigenen Stufe am eigenen Standort')).toBeVisible();
      await expect(at(page, 'preview.team')).toBeChecked();
      await expect(at(page, 'preview.names')).toContainText(RUTH.name);
      await at(page, 'preview.deadline').fill('28.05.2027');
      await shot('UJ-07.S41', 'DatesPreview');
      await at(page, 'preview.save').click();
      await expect(at(page, 'preview.saved')).toContainText('Freigegeben.');
      await expect(at(page, 'preview.state')).toContainText('Zu bestätigen bis 28.05.2027.');
      await server.quiesce();
    });

    expect((await noticeTexts(ruth))[0]).toContain('Coaches 2027/28');
    await shot('UJ-07.S41', 'Notifications', ruth);
    await ruth.getByTestId('notifications.entry').first().getByTestId('notifications.entry.open').click();
    await at(ruth, 'notice.go').click();
    await expect(ruth).toHaveURL(`/lists/coaches?year=${year}`);
    await expect(at(ruth, 'lists.prepared')).toHaveText('In Vorbereitung');
    // Hers, those of her colleague at the same level, and nobody of the Oberstufe or the Unterstufe.
    await expect(under(ruth, 'Ruth').getByText('Anna N.')).toBeVisible();
    await expect(under(ruth, 'Lukas').getByText('Leo K.')).toBeVisible();
    for (const name of ['Emma V.', 'Luca B.', 'Lia B.', 'Levin K.']) await expect(coachee(ruth, name)).toHaveCount(0);
    await expect(at(ruth, 'lists.coachee.class').filter({ hasText: /\S/ })).toHaveCount(0);
    await expect(at(ruth, 'lists.coachee.coach')).toHaveCount(0);
    await expect(at(ruth, 'early.deadline')).toHaveText('Bitte bestätige bis 28.05.2027.');
    await shot('UJ-07.S41', 'CoachList', ruth);
    expect(await withRpc(ruth, server, (rpc) => classList(rpc, year))).toBe(GrpcStatus.NOT_FOUND);

    // The mother: no live event, no notice, no email, and her calls know no such year.
    expect(heard).toEqual({ types: [], text: '' });
    expect(await mail.to(mirjam.email)).toHaveLength(mails);
    await mother.goto('/notifications');
    await expect(at(mother, 'notifications.empty')).toBeVisible();
    const refused = await withRpc(mother, server, async (rpc) => [
      await coachList(rpc, year),
      await classList(rpc, year),
      await codeOf(
        firstValueFrom(rpc.transport.request(parts, parts.methods.getYearPart, { yearId: year, part: COACHES })),
      ),
    ]);
    expect(refused).toEqual(Array(3).fill(GrpcStatus.PERMISSION_DENIED));
  });

  test('a coach confirms and writes about two children, and the school admin alone reads it @UJ-07.S42 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const year = await prepareChildren(page, server, mail);
    await releasePart(page, server, year, COACHES);
    const [ruth, office] = [await newPage(), await newPage()];
    await signIn(ruth, server, mail, RUTH.email);
    await openList(ruth, 'coaches', year);
    await expect(at(ruth, 'early')).toContainText('Ich habe die Einteilung angeschaut und gemeldet, was mir auffällt.');
    await at(ruth, 'early.confirm').click();
    await expect(at(ruth, 'early.confirmed')).toBeVisible();
    await at(ruth, 'early.write').click();
    await at(ruth, 'early.about').selectOption({ label: 'Anna N.' });
    await at(ruth, 'early.text').fill('Anna und Lea lieber nicht in die gleiche Gruppe.');
    await shot('UJ-07.S42', 'CoachList', ruth);
    await at(ruth, 'early.send').click();
    await expect(at(ruth, 'early.sent')).toBeVisible();

    const [notice] = await noticeTexts(page);
    expect(notice).toContain(RUTH.name);
    expect(notice).toContain('Anna N.');
    expect(notice).not.toContain('Gruppe');
    await openPart(page, 'coaches', year);
    await expect(at(page, 'preview.done')).toHaveText([RUTH.name]);
    const entry = at(page, 'preview.entry');
    await expect(entry).toContainText('Anna N.');
    await expect(entry).toContainText('Anna und Lea lieber nicht in die gleiche Gruppe.');
    await entry.getByTestId('preview.settle').click();
    await expect(entry.getByTestId('preview.settle')).toContainText('Wieder öffnen');
    await shot('UJ-07.S42', 'DatesPreview');
    await expect(at(ruth, 'early.feedback')).toContainText('Erledigt');

    // The secretary reads the same list and nothing of the feedback.
    await asStaff(office, server, mail, 'andrea');
    await openList(office, 'coaches', year);
    await expect(coachee(office, 'Anna N.')).toBeVisible();
    expect(await office.locator('body').innerText()).not.toContain('gleiche Gruppe');
    const seen = await withRpc(office, server, (rpc) =>
      firstValueFrom(rpc.transport.request(parts, parts.methods.getYearPart, { yearId: year, part: COACHES })),
    );
    expect(seen.kept).toBeUndefined();
    expect(seen.mine!.feedback).toEqual([]);
  });

  test('a coach changed in the list tells nobody until the school admin sends it @UJ-07.S43 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const year = await prepareChildren(page, server, mail);
    await releasePart(page, server, year, COACHES);
    const [ruth, office] = [await newPage(), await newPage()];
    await signIn(ruth, server, mail, RUTH.email);
    await openList(ruth, 'coaches', year);
    await at(ruth, 'early.confirm').click();
    await expect(at(ruth, 'early.confirmed')).toBeVisible();
    await server.quiesce();
    const told = (await mail.recipients()).length;
    const simon = staff('Simon Hunziker').email;
    const before = [
      (await notices(mail, RUTH.email)).length,
      (await notices(mail, lukas.email)).length,
      (await notices(mail, simon)).length,
    ];

    await asStaff(office, server, mail, 'andrea');
    await openList(office, 'coaches', year);
    await expect(at(office, 'lists.coaches.quiet')).toContainText('niemand wird informiert');
    await expect(at(office, 'lists.coaches.message')).toHaveCount(0);
    const pick = coachee(office, 'Anna N.').getByTestId('lists.coachee.coach');
    await pick.selectOption({ label: lukas.name });
    await expect(under(ruth, 'Lukas').getByText('Anna N.')).toBeVisible();
    // Choosing the former coach again takes it back.
    await pick.selectOption({ label: RUTH.name });
    await expect(under(ruth, 'Ruth').getByText('Anna N.')).toBeVisible();
    await expect(pick.locator('option:checked')).toHaveText(RUTH.name);
    await pick.selectOption({ label: lukas.name });
    await expect(under(ruth, 'Lukas').getByText('Anna N.')).toBeVisible();
    await shot('UJ-07.S43', 'CoachList', office);
    await expect(at(ruth, 'early.confirmed')).toBeVisible();
    await server.quiesce();
    expect(await mail.recipients()).toHaveLength(told + 1); // the sign-in of the secretary
    // It stands in the preparation, by hand; today nothing changed.
    await withRpc(page, server, async (rpc) => {
      const anna = await inYear(rpc, 'Anna Nussbaum');
      expect([anna.next!.coachName, anna.today!.coachName]).toEqual([lukas.name, RUTH.name]);
      expect(anna.choice!.coachUserId).toBeTruthy();
    });

    await openPart(page, 'coaches', year);
    const lines = at(page, 'preview.news.line');
    await expect(lines).toHaveCount(1);
    await expect(lines).toHaveValue(`Anna N.: ${RUTH.name} → ${lukas.name}`);
    await shot('UJ-07.S43', 'DatesPreview');
    await at(page, 'preview.news.send').click();
    await expect(at(page, 'preview.saved')).toContainText('Mitteilung gesendet.');
    await server.quiesce();
    expect((await notices(mail, RUTH.email)).length).toBe(before[0]! + 1);
    expect((await notices(mail, lukas.email)).length).toBe(before[1]! + 1);
    expect((await notices(mail, simon)).length).toBe(before[2]!);
    await expect(at(ruth, 'early.changed')).toContainText('Anna N.');
    await at(ruth, 'early.confirm').click();
    await expect(at(ruth, 'early.confirmed')).toBeVisible();
  });

  test('the classes with their children for two people, without the coaches, and taken back @UJ-07.S44 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const year = await prepareChildren(page, server, mail);
    await openPart(page, 'classes', year);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Klassen 2027/28 fürs Team');
    await at(page, 'preview.persons').check();
    // Whoever reads no class list of a year that runs is no choice here.
    await expect(page.getByLabel(seed.people.elena.name, { exact: true })).toHaveCount(0);
    for (const name of [lukas.name, RUTH.name]) await page.getByLabel(name, { exact: true }).check();
    await shot('UJ-07.S44', 'DatesPreview');
    await at(page, 'preview.save').click();
    await expect(at(page, 'preview.saved')).toContainText('Freigegeben.');

    const [ruth, petra] = [await newPage(), await newPage()];
    await signIn(ruth, server, mail, RUTH.email);
    await openList(ruth, 'classes', year);
    await expect(at(ruth, 'lists.prepared')).toHaveText('In Vorbereitung');
    await expect(at(ruth, 'lists.class.name')).toContainText(['3./4. Klasse']);
    await expect(at(ruth, 'lists.pupil.lastName').getByText('Nussbaum')).toBeVisible();
    await expect(at(ruth, 'lists.pupil.lastName').getByText('Vogel')).toHaveCount(0);
    await expect(at(ruth, 'lists.pupil.coach')).toHaveCount(0);
    await expect(at(ruth, 'lists.classes.withCoach')).toHaveCount(0);
    await shot('UJ-07.S44', 'ClassList', ruth);
    const text = pdfText((await download(ruth, 'lists.classes.pdf')).data);
    expect(text).toContain('In Vorbereitung');
    expect(text).toContain('10.05.2027');
    expect(text).toContain('Nussbaum');
    expect(text).not.toContain(lukas.name);

    // Who was not chosen finds no such year.
    await signIn(petra, server, mail, PETRA.email);
    await openList(petra, 'classes', year);
    await expect(at(petra, 'lists.classes.year').locator('option')).toHaveText(['2026/27']);
    expect(await withRpc(petra, server, (rpc) => classList(rpc, year))).toBe(GrpcStatus.NOT_FOUND);

    await at(page, 'preview.withdraw').click();
    await at(page, 'preview.withdraw.go').click();
    await expect(at(page, 'preview.saved')).toContainText('Zurückgezogen.');
    await expect(at(ruth, 'lists.prepared')).toHaveCount(0);
    await expect(at(ruth, 'lists.classes.year').locator('option')).toHaveText(['2026/27']);
    expect((await noticeTexts(ruth))[0]).toContain('du siehst sie im Moment nicht mehr.');
  });
});

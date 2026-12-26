import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CalendarKind } from '../../../frontend/src/gen/schulkern/account/v1/calendar';
import { YearPartAudience } from '../../../frontend/src/gen/schulkern/core/v1/year_parts';
import { expect, test } from '../../fixtures';
import { createLink, fetchFeed } from '../../fixtures/calendar';
import { dateCard, dates, eventsDuring, listDates, openDates, titles } from '../../fixtures/dates';
import { notices, noticeTexts } from '../../fixtures/decide';
import { DATES, asStaff, draftHoliday, openNext, parts, prepareDates, releaseDates } from '../../fixtures/early-dates';
import { codeOf, withRpc } from '../../fixtures/health';
import { PETRA } from '../../fixtures/lists';
import { signIn } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-07.S37 to S40, E39: the dates of the next school year for the team before its release (REQ-CUST-GOV-079, -080; boards DatesPreview, Dates, Rollover).
// The day is Monday 10.05.2027. Who reads them when, in every combination: Go test UJ-07.E38.

const { mirjam, lukas, andrea } = seed.people;

const openPreview = async (page: Page, year: string) => {
  await page.goto(`/dates?year=${year}`);
  await page.getByTestId('dates.preview').click();
  await expect(page).toHaveURL(`/dates/preview?year=${year}`);
};

test.describe('UJ-07 the dates of the next school year, early for the team', () => {
  test('the school admin gives them to the team with the drafts finished, and no family learns of it @UJ-07.S37 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const { year } = await prepareDates(page, server, mail);
    await draftHoliday(page, server, year);
    const [teacher, mother] = [await newPage(), await newPage()];
    await asStaff(teacher, server, mail, 'lukas');
    await signIn(mother, server, mail, mirjam.email);
    // Before: the year is not there for a teacher.
    await openDates(teacher);
    await expect(teacher.getByTestId('dates.year')).toHaveCount(0);
    await server.quiesce();
    const mails = (await mail.to(mirjam.email)).length;
    const feed = await createLink(mother, server, CalendarKind.CALENDAR_KIND_FAMILY);
    const calendar = (await fetchFeed(feed)).body;

    const heard = await eventsDuring(mother, server, async () => {
      await openPreview(page, year);
      const form = page.getByTestId('preview.form');
      await expect(form.getByTestId('preview.team')).toBeChecked();
      await expect(form.getByTestId('preview.names')).toContainText(lukas.name);
      // Certain people first: she sees who that would be.
      await form.getByTestId('preview.persons').check();
      await form.getByTestId('preview.save').click();
      await expect(form.getByTestId('preview.noOne')).toHaveText('Wähle mindestens eine Person.');
      await form.getByLabel(andrea.name, { exact: true }).check();
      await expect(form.getByTestId('preview.names')).toHaveText(`Das sehen 1: ${andrea.name}`);
      await form.getByTestId('preview.team').check();
      await form.getByTestId('preview.deadline').fill('01.05.2027');
      await form.getByTestId('preview.save').click();
      await expect(form.getByRole('alert')).toContainText('Gib einen Tag ab heute ein');
      await form.getByTestId('preview.deadline').fill('28.05.2027');
      await expect(form.getByTestId('preview.form.drafts')).toContainText('2 Termine sind noch Entwürfe.');
      await expect(form.getByTestId('preview.finish')).toBeChecked();
      await shot('UJ-07.S37', 'DatesPreview');
      await form.getByTestId('preview.save').click();
      await expect(page.getByTestId('preview.saved')).toContainText('Freigegeben. 2 Entwürfe fertiggestellt.');
      await expect(page.getByTestId('preview.state')).toContainText('Zu bestätigen bis 28.05.2027.');
      await expect(page.getByTestId('preview.drafts')).toHaveCount(0);
    });

    // The teacher has them now, the finished draft too, with a notice that leads there.
    expect((await noticeTexts(teacher))[0]).toBe(
      'Die Termine des Schuljahres 2027/28 sind für dich bereit. Bitte schau sie an und bestätige sie bis am 28.05.2027.',
    );
    await openNext(teacher, year);
    await expect(titles(teacher)).toHaveText(['Schulanfang', 'Elternabend', 'Theater']);
    await expect(dateCard(teacher, 'Skiferien')).toHaveCount(1);
    await expect(teacher.getByTestId('early')).toContainText('Eltern und Jugendliche sehen nichts davon.');
    await shot('UJ-07.S37', 'Dates', teacher);

    // The mother: no live update, no notice, no email, no calendar entry, and her calls know no such year.
    expect(heard).toEqual({ types: [], text: '' });
    expect(await mail.to(mirjam.email)).toHaveLength(mails);
    await mother.goto('/notifications');
    await expect(mother.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(
      mother.getByTestId('notifications.entry.what').filter({ hasText: /2027\/28|Theater|Skiferien/ }),
    ).toHaveCount(0);
    expect((await fetchFeed(feed)).body).toBe(calendar);
    await withRpc(mother, server, async (rpc) => {
      const seen = await listDates(rpc);
      expect(seen.years.map((y) => y.id)).not.toContain(year);
      expect(JSON.stringify(seen.dates.map((d) => d.title))).not.toMatch(/Schulanfang|Theater|Skiferien/);
      expect(await codeOf(listDates(rpc, year))).toBe(GrpcStatus.NOT_FOUND);
      const part = rpc.transport.request(parts, parts.methods.getYearPart, { yearId: year, part: DATES });
      expect(await codeOf(firstValueFrom(part))).toBe(GrpcStatus.PERMISSION_DENIED);
    });
  });

  test('the changes are collected and told together, each person what she sees @UJ-07.S38 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const { year } = await prepareDates(page, server, mail);
    await releaseDates(page, server, year);
    const teacher = await newPage();
    await asStaff(teacher, server, mail, 'lukas');
    await openNext(teacher, year);
    await teacher.getByTestId('early.confirm').click();
    await expect(teacher.getByTestId('early.confirmed')).toBeVisible();

    // One moves, one goes, the draft is finished; the team sees the new state at once and hears nothing yet.
    await openNext(page, year);
    await dateCard(page, 'Elternabend').getByTestId('date.edit').click();
    await page.getByTestId('date.form.from').fill('21.09.2027');
    await page.getByTestId('date.form.save').click();
    await expect(page.getByTestId('dates.saved')).toHaveText('«Elternabend» gespeichert.');
    await dateCard(page, 'Schulanfang').getByTestId('date.remove').click();
    await page.getByTestId('date.remove.go').click();
    await expect(dateCard(page, 'Schulanfang')).toHaveCount(0);
    await dateCard(page, 'Theater').getByTestId('date.release').click();
    await expect(titles(teacher)).toHaveText(['Elternabend', 'Theater']);
    await expect(dateCard(teacher, 'Elternabend').getByTestId('date.days')).toHaveText('Di, 21.09.2027');
    await expect(teacher.getByTestId('early.confirmed')).toBeVisible();
    await server.quiesce();
    const before = (await notices(mail, lukas.email)).length;

    await page.getByTestId('dates.preview').click();
    const lines = page.getByTestId('preview.news.line');
    await expect(lines).toHaveCount(3);
    await expect(lines.nth(0)).toHaveValue('Elternabend: Di, 14.09.2027 → Di, 21.09.2027');
    await expect(lines.nth(1)).toHaveValue('Neu: Theater, Fr, 17.03.2028');
    await expect(lines.nth(2)).toHaveValue('Entfällt: Schulanfang, Mo, 16.08.2027, 08:15–11:45');
    // A line she empties is named, and nothing goes out.
    await lines.nth(1).fill('');
    await page.getByTestId('preview.news.send').click();
    await expect(page.getByTestId('preview.news.empty')).toHaveText(
      'Die Zeile zur Änderung 2 ist leer. Schreib, was das Team wissen muss.',
    );
    await expect(page.getByTestId('preview.saved')).toHaveText('');
    await expect(lines).toHaveCount(3);
    await lines.nth(1).fill('Neu: Theater der Basisstufe, 17.03.2028');
    await page.getByTestId('preview.news.message').fill('Danke fürs Eintragen.');
    await shot('UJ-07.S38', 'DatesPreview');
    await page.getByTestId('preview.news.send').click();
    await expect(page.getByTestId('preview.saved')).toContainText('Mitteilung gesendet.');
    await expect(page.getByTestId('preview.news.none')).toHaveText('Das Team weiss von allem.');
    await server.quiesce();
    expect(await notices(mail, lukas.email)).toHaveLength(before + 1);

    // From now on she confirms what changed, and nothing else.
    await expect(teacher.getByTestId('early.changed')).toContainText('Elternabend, Di, 21.09.2027');
    await expect(teacher.getByTestId('early.changed')).not.toContainText('Schulanfang');
    await teacher.getByTestId('early.confirm').click();
    await expect(teacher.getByTestId('early.confirmed')).toBeVisible();
    const text = (await noticeTexts(teacher))[0]!;
    expect(text.split('\n')).toEqual([
      'Geänderte Termine im Schuljahr 2027/28, bitte bestätige sie:',
      'Elternabend: Di, 14.09.2027 → Di, 21.09.2027',
      'Neu: Theater der Basisstufe, 17.03.2028',
      'Entfällt: Schulanfang, Mo, 16.08.2027, 08:15–11:45',
    ]);
    await expect(teacher.getByTestId('notifications.entry').first()).toContainText('Danke fürs Eintragen.');

    // What goes back to how the team knows it is no change.
    await openNext(page, year);
    for (const day of ['22.09.2027', '21.09.2027']) {
      await dateCard(page, 'Elternabend').getByTestId('date.edit').click();
      await page.getByTestId('date.form.from').fill(day);
      await page.getByTestId('date.form.save').click();
      await expect(dateCard(page, 'Elternabend').getByTestId('date.days')).toContainText(day);
    }
    await page.getByTestId('dates.preview').click();
    await expect(page.getByTestId('preview.news.none')).toBeVisible();
  });

  test('the school admin sees who has confirmed, and whoever has not is reminded once @UJ-07.S39 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const { year } = await prepareDates(page, server, mail);
    // Before the release the page of the preparation says that the team has nothing yet.
    await page.goto('/school-year');
    await expect(page.getByTestId('schoolyear.dates.state')).toHaveText(
      'Die Termine sind noch nicht fürs Team freigegeben.',
    );
    await releaseDates(page, server, year, '2027-05-12');
    const teacher = await newPage();
    await asStaff(teacher, server, mail, 'lukas');
    await openNext(teacher, year);
    const early = teacher.getByTestId('early');
    await expect(early.getByTestId('early.deadline')).toHaveText('Bitte bestätige bis 12.05.2027.');
    await expect(early).toContainText(
      'Ich habe die Termine zur Kenntnis genommen und gemeldet, falls ich verhindert bin.',
    );
    await early.getByTestId('early.confirm').click();
    await expect(early.getByTestId('early.confirmed')).toContainText('Von dir bestätigt');
    await shot('UJ-07.S39', 'Dates', teacher);

    await page.getByTestId('schoolyear.dates.open').click();
    await expect(page.getByTestId('preview.done')).toHaveText([lukas.name]);
    await expect(page.getByTestId('preview.count')).toContainText('1 von');
    await expect(page.getByTestId('preview.missing').filter({ hasText: PETRA.name })).toHaveCount(1);
    await page.getByTestId('preview.search').fill('lang');
    await expect(page.getByTestId('preview.missing')).toHaveText([PETRA.name]);
    await expect(page.getByTestId('preview.done')).toHaveCount(0);
    await shot('UJ-07.S39', 'DatesPreview');
    await page.goto('/school-year');
    const missing = page.getByTestId('schoolyear.dates.state');
    await expect(missing).toContainText(PETRA.name);
    await expect(missing).not.toContainText(lukas.name);
    await expect(missing).toContainText('Die Freigabe des Schuljahres wartet nicht auf sie.');
    await shot('UJ-07.S39', 'Rollover');

    // The morning after the deadline: a reminder to whoever is missing, and the day after none.
    const mine = async (email: string) => (await notices(mail, email)).length;
    await server.quiesce();
    const [petra, done] = [await mine(PETRA.email), await mine(lukas.email)];
    for (const day of ['2027-05-13', '2027-05-14']) {
      await server.clock.set(`${day}T09:00:00+02:00`);
      await server.quiesce();
      expect(await mine(PETRA.email)).toBe(petra + 1);
      expect(await mine(lukas.email)).toBe(done);
    }
    const late = await newPage();
    await signIn(late, server, mail, PETRA.email);
    expect((await noticeTexts(late))[0]).toBe(
      'Du hast die Termine des Schuljahres 2027/28 noch nicht bestätigt (Frist 12.05.2027).',
    );
  });

  test('a teacher writes back about one date, and the school admin alone reads and settles it @UJ-07.S40 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const { year } = await prepareDates(page, server, mail);
    await releaseDates(page, server, year);
    const [teacher, office] = [await newPage(), await newPage()];
    await asStaff(teacher, server, mail, 'lukas');
    await openNext(teacher, year);
    await teacher.getByTestId('early.write').click();
    await expect(teacher.getByTestId('early.form')).toContainText('Nur die Schulleitung liest sie.');
    await teacher.getByTestId('early.about').selectOption({ label: 'Di, 14.09.2027: Elternabend' });
    await teacher.getByTestId('early.text').fill('An diesem Abend bin ich im Lager.');
    await shot('UJ-07.S40', 'Dates', teacher);
    await teacher.getByTestId('early.send').click();
    await expect(teacher.getByTestId('early.sent')).toBeVisible();
    await expect(teacher.getByTestId('early.feedback')).toContainText('An diesem Abend bin ich im Lager.');

    expect((await noticeTexts(page))[0]).toBe(
      `${lukas.name} (Lehrperson) hat eine Rückmeldung zu einem Termin des Schuljahres 2027/28 geschrieben: Elternabend, 14.09.2027`,
    );
    await openPreview(page, year);
    const entry = page.getByTestId('preview.entry');
    await expect(entry).toContainText(lukas.name);
    await expect(entry).toContainText('Elternabend, 14.09.2027');
    await expect(entry).toContainText('An diesem Abend bin ich im Lager.');
    await entry.getByTestId('preview.settle').click();
    await expect(entry.getByTestId('preview.settle')).toContainText('Wieder öffnen');
    await shot('UJ-07.S40', 'DatesPreview');
    await expect(teacher.getByTestId('early.feedback')).toContainText('Erledigt');

    // The secretary has the dates too, and reads nothing of what he wrote.
    await asStaff(office, server, mail, 'andrea');
    await openNext(office, year);
    await expect(office.getByTestId('early')).toBeVisible();
    await expect(office.getByTestId('dates.preview')).toHaveCount(0);
    expect(await office.locator('body').innerText()).not.toContain('Lager');
    const seen = await withRpc(office, server, (rpc) =>
      firstValueFrom(rpc.transport.request(parts, parts.methods.getYearPart, { yearId: year, part: DATES })),
    );
    expect(seen.kept).toBeUndefined();
    expect(seen.mine!.feedback).toEqual([]);
  });

  test('whoever has no part, and every call that is the school admin’s, is refused, and a part can be taken back @UJ-07.E39', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const { year } = await prepareDates(page, server, mail);
    const andreaId = await withRpc(
      page,
      server,
      async (rpc) => (await listDates(rpc)).staff.find((s) => s.name === andrea.name)!.userId,
    );
    // For the secretary alone.
    await withRpc(page, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(parts, parts.methods.saveYearPart, {
          idempotencyKey: crypto.randomUUID(),
          yearId: year,
          part: DATES,
          rowVersion: 0n,
          audience: YearPartAudience.YEAR_PART_AUDIENCE_PERSONS,
          places: [],
          userIds: [andreaId],
          deadline: undefined,
          finishDrafts: false,
        }),
      ),
    );
    const [teacher, office] = [await newPage(), await newPage()];
    await asStaff(teacher, server, mail, 'lukas');
    await asStaff(office, server, mail, 'andrea');
    // The address of the year leads the teacher to the dates of today; that of the preview is none for either.
    await openNext(teacher, year);
    await expect(teacher.getByTestId('early')).toHaveCount(0);
    await expect(teacher.getByTestId('date.title').filter({ hasText: 'Elternabend' })).toHaveCount(0);
    await shot('UJ-07.E39', 'Dates', teacher);
    await office.goto(`/dates/preview?year=${year}`);
    await expect(office).toHaveURL('/overview');

    const unknown = crypto.randomUUID();
    for (const [who, has] of [
      [teacher, false],
      [office, true],
    ] as const)
      await withRpc(who, server, async (rpc) => {
        const m = parts.methods;
        const base = () => ({ idempotencyKey: crypto.randomUUID(), yearId: year, part: DATES });
        const code = (call: Parameters<typeof firstValueFrom>[0]) => codeOf(firstValueFrom(call));
        const mine = [
          await code(rpc.transport.request(parts, m.getYearPart, { yearId: year, part: DATES })),
          await code(rpc.transport.request(parts, m.confirmYearPart, { ...base(), round: 1 })),
          await code(rpc.transport.request(parts, m.addYearPartFeedback, { ...base(), entryId: '', text: 'x' })),
          await code(rpc.transport.request(dates, dates.methods.listSchoolDates, { yearId: year })),
        ];
        expect(mine).toEqual(Array(4).fill(has ? 'answered' : GrpcStatus.NOT_FOUND));
        // A year that does not exist is answered in the same words.
        if (!has)
          expect(await code(rpc.transport.request(parts, m.getYearPart, { yearId: unknown, part: DATES }))).toBe(
            GrpcStatus.NOT_FOUND,
          );
        const admins = [
          await code(
            rpc.transport.request(parts, m.saveYearPart, {
              ...base(),
              rowVersion: 1n,
              audience: YearPartAudience.YEAR_PART_AUDIENCE_TEAM,
              places: [],
              userIds: [],
              deadline: undefined,
              finishDrafts: false,
            }),
          ),
          await code(rpc.transport.request(parts, m.withdrawYearPart, { ...base(), rowVersion: 1n })),
          await code(rpc.transport.request(parts, m.sendYearPartNews, { ...base(), message: '', lines: [] })),
          await code(
            rpc.transport.request(parts, m.settleYearPartFeedback, {
              idempotencyKey: crypto.randomUUID(),
              id: unknown,
              settled: true,
            }),
          ),
        ];
        expect(admins).toEqual(Array(4).fill(GrpcStatus.PERMISSION_DENIED));
      });

    // Taken back: the page of the secretary, who prepares the year, stays without the part, and she is told.
    await openNext(office, year);
    await expect(office.getByTestId('early')).toBeVisible();
    await openPreview(page, year);
    await page.getByTestId('preview.withdraw').click();
    await expect(page.getByTestId('preview.taking')).toContainText('Bestätigungen und Rückmeldungen werden gelöscht.');
    await page.getByTestId('preview.withdraw.go').click();
    await expect(page.getByTestId('preview.saved')).toContainText('Zurückgezogen.');
    await expect(page.getByTestId('preview.form')).toBeVisible();
    await expect(office.getByTestId('early')).toHaveCount(0);
    await expect(titles(office)).toHaveText(['Schulanfang', 'Elternabend', 'Theater']);
    expect((await noticeTexts(office))[0]).toBe(
      'Die Termine des Schuljahres 2027/28 sind noch nicht so weit: Du siehst sie im Moment nicht mehr.',
    );
  });
});

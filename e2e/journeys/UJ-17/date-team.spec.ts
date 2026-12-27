import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import { CalendarKind } from '../../../frontend/src/gen/schulkern/account/v1/calendar';
import { expect, test } from '../../fixtures';
import { createLink, fetchFeed } from '../../fixtures/calendar';
import {
  SPIELHAUSEN,
  dateCard,
  dates,
  enterTeam,
  eventsDuring,
  listDates,
  openDates,
  titles,
  writeDates,
} from '../../fixtures/dates';
import { notices, noticeTexts, openNotices } from '../../fixtures/decide';
import { pdfLines } from '../../fixtures/exports';
import { codeOf, withRpc } from '../../fixtures/health';
import { PETRA, setUpPlaces } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S183, S184, E165: who of the team is there on a date (REQ-CUST-COMM-030, board Dates). The day is Monday 11.01.2027. Who may enter whom, and what
// happens to it when a date is copied, moved or cancelled: Go tests (UJ-17.E166).

const { mirjam, lukas, andrea, karin } = seed.people;
const EVENING = {
  kind: 'Elternabend',
  title: 'Elternabend',
  on: '2027-02-04',
  time: ['19:00', '21:00'],
  where: [`${SPIELHAUSEN} · Mittelstufe`],
} as const;
const WHEN = 'Elternabend, 04.02.2027, 19:00–21:00';
const there = (page: Page) => dateCard(page, 'Elternabend').getByTestId('date.there');

test.describe('UJ-17 who of the team is there on a date', () => {
  test('the office enters who of the team is there, and whoever is entered or taken off gets a notice @UJ-17.S183 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await writeDates(admin, server, [EVENING]);
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await openDates(petra);
    await expect(titles(petra)).toHaveText(['Elternabend']);
    await expect(there(petra)).toHaveCount(0);
    // A teacher enters nobody else.
    await expect(petra.getByTestId('date.there.edit')).toHaveCount(0);
    await server.quiesce();
    const before = (await notices(mail, PETRA.email)).length;

    await useSession(page, 'andrea');
    await page.goto('/');
    await openDates(page);
    await dateCard(page, 'Elternabend').getByTestId('date.there.edit').click();
    const form = page.getByTestId('date.there.form');
    await expect(form).toContainText('Eltern sehen das nicht.');
    await form.getByTestId('staff.search').fill('lang');
    await expect(form.getByTestId('search.found')).toContainText('1 von');
    await form.getByLabel(PETRA.name, { exact: true }).check();
    await form.getByTestId('staff.search').fill('meier');
    await form.getByLabel(lukas.name, { exact: true }).check();
    await shot('UJ-17.S183', 'Dates');
    await form.getByTestId('date.there.save').click();
    await expect(page.getByTestId('dates.saved')).toHaveText('2 Personen erhalten eine Mitteilung.');
    await expect(there(page)).toHaveText(`Vom Team dabei: ${lukas.name}, ${PETRA.name}`);
    // The whole team sees it, live.
    await expect(there(petra)).toHaveText(`Vom Team dabei: ${lukas.name}, ${PETRA.name}`);
    await server.quiesce();
    const mails = await notices(mail, PETRA.email);
    expect(mails).toHaveLength(before + 1);
    expect(JSON.stringify(mails[0])).not.toContain('Elternabend');
    expect((await noticeTexts(petra))[0]).toBe(`Du bist am Termin dabei: ${WHEN}`);

    await dateCard(page, 'Elternabend').getByTestId('date.there.edit').click();
    // Karin enters herself while the form of the office is open: she stays.
    await openDates(admin);
    await dateCard(admin, 'Elternabend').getByTestId('date.me').click();
    await expect(there(page)).toContainText(karin.name);
    await form.getByLabel(PETRA.name, { exact: true }).uncheck();
    await form.getByTestId('date.there.save').click();
    await expect(there(page)).not.toContainText(PETRA.name);
    await expect(there(page)).toContainText(lukas.name);
    await expect(there(page)).toContainText(karin.name);
    expect((await noticeTexts(petra))[0]).toBe(`Du bist am Termin nicht mehr dabei: ${WHEN}`);
    // The office entered them itself: the school admin gets no hint.
    await openNotices(admin);
    await expect(admin.getByTestId('notifications.entry.what').filter({ hasText: 'dabei' })).toHaveCount(0);
  });

  test('a teacher is there with one click and finds her dates, and the school admin gets a hint @UJ-17.S184 @phone', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await writeDates(admin, server, [EVENING, { kind: 'Abschlussfest', title: 'Abschlussfest', on: '2027-06-25' }]);
    await openDates(admin);
    await useSession(page, 'lukas');
    await openDates(page);
    const me = dateCard(page, 'Elternabend').getByTestId('date.me');
    await expect(me).toHaveAttribute('aria-pressed', 'false');
    await me.click();
    await expect(me).toHaveAttribute('aria-pressed', 'true');
    await expect(there(page)).toHaveText(`Vom Team dabei: ${lukas.name}`);
    await expect(there(admin)).toHaveText(`Vom Team dabei: ${lukas.name}`);
    await page.getByTestId('dates.onlyMine').check();
    await expect(titles(page)).toHaveText(['Elternabend']);
    await shot('UJ-17.S184', 'Dates');

    await me.click();
    await expect(titles(page)).toHaveCount(0);
    await page.getByTestId('dates.onlyMine').uncheck();
    await expect(titles(page)).toHaveCount(2);
    // The school admin enters herself: no hint to herself.
    await dateCard(admin, 'Elternabend').getByTestId('date.me').click();
    await expect(there(page)).toHaveText(`Vom Team dabei: ${karin.name}`);
    expect((await noticeTexts(admin)).filter((t) => t.includes(WHEN) && !t.startsWith('Neuer'))).toEqual([
      `${lukas.name} (Lehrperson) ist am Termin nicht mehr dabei: ${WHEN}`,
      `${lukas.name} (Lehrperson) hat sich am Termin eingetragen: ${WHEN}`,
    ]);
  });

  test('a family reads nowhere who of the team is there @UJ-17.E165', async ({ page, newPage, server, mail, shot }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    const [id] = await writeDates(admin, server, [EVENING]);
    await signIn(page, server, mail, mirjam.email);
    await server.quiesce();
    const mails = (await notices(mail, mirjam.email)).length;
    const names = [PETRA.name, lukas.name, andrea.name];
    const hidden = (text: string, way: string) => {
      for (const name of [...names, 'Vom Team dabei']) expect(text, way).not.toContain(name);
    };

    // The live updates: whoever is entered on a date of her child is no event for her, and the staff get one.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    let family: { types: string[]; text: string } | undefined;
    const staff = await eventsDuring(teacher, server, async () => {
      family = await eventsDuring(page, server, () => enterTeam(admin, server, id!, names));
    });
    expect(staff.types).toContain('schulkern.core.v1.SchoolDatesChanged');
    expect(family).toEqual({ types: [], text: '' });

    // The page, also as it prints.
    await openDates(page);
    await expect(titles(page)).toHaveText(['Elternabend']);
    for (const part of ['date.there', 'date.me', 'date.there.edit', 'dates.onlyMine'])
      await expect(page.getByTestId(part)).toHaveCount(0);
    hidden(await page.locator('body').innerText(), 'the page');
    await page.emulateMedia({ media: 'print' });
    hidden(await page.locator('body').innerText(), 'the printed page');
    await page.emulateMedia({ media: null });
    await shot('UJ-17.E165', 'Dates');

    // The calls, whatever her browser sends.
    await withRpc(page, server, async (rpc) => {
      const answer = await listDates(rpc);
      expect(answer.dates.map((d) => d.id)).toContain(id);
      expect(answer.dates.flatMap((d) => d.team)).toEqual([]);
      expect(answer.staff).toEqual([]);
      const change = (addUserIds: string[]) =>
        codeOf(
          firstValueFrom(
            rpc.transport.request(dates, dates.methods.changeDateTeam, {
              idempotencyKey: crypto.randomUUID(),
              dateId: id!,
              addUserIds,
              removeUserIds: [],
            }),
          ),
        );
      const me = await withRpc(admin, server, async (office) => (await listDates(office)).staff[0]!.userId);
      expect(await change([me])).toBe(GrpcStatus.PERMISSION_DENIED);
    });

    // The subscription on her phone.
    const feed = await fetchFeed(await createLink(page, server, CalendarKind.CALENDAR_KIND_FAMILY));
    expect(feed.body).toContain('Elternabend');
    hidden(feed.body.replaceAll('\r\n ', ''), 'the calendar');

    // The letter that the office prints for her.
    const letter = await withRpc(admin, server, async (rpc) => {
      const { open } = await firstValueFrom(
        rpc.transport.request(dates, dates.methods.listDateLetters, { yearId: '' }),
      ).then((a) => ({ open: a.families.find((f) => f.children.some((c) => c.name === 'Leo Keller'))! }));
      const of = { yearId: '', guardianId: open.guardianIds[0]!, studentId: '', siteId: '', levelId: '' };
      const pieces = await firstValueFrom(
        rpc.transport.request(dates, dates.methods.exportDateLetterPdf, { letter: of }).pipe(toArray()),
      );
      return pdfLines(Buffer.concat(pieces.map((p) => p.file!.data)));
    });
    expect(letter).toContain('Elternabend');
    hidden(letter.join('\n'), 'the letter');

    // Neither a notice nor an email came of it.
    expect(await notices(mail, mirjam.email)).toHaveLength(mails);
    const texts = await noticeTexts(page);
    expect(texts).toEqual([`Neuer Termin: ${WHEN}`]);
    hidden(JSON.stringify(await mail.to(mirjam.email)), 'the emails');
  });
});

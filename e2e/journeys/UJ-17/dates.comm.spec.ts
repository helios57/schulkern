import { CalendarKind } from '../../../frontend/src/gen/schulkern/account/v1/calendar';
import { expect, test } from '../../fixtures';
import { createLink, feedEvents, shownLink, timed } from '../../fixtures/calendar';
import { LERNWIL, SPIELHAUSEN, dateCard, openDates, writeDates } from '../../fixtures/dates';
import { setUpPlaces } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S144: the dates of the school year in the calendar of a child (feature comm) and in the subscriptions on a phone (REQ-CUST-COMM-020, -009).

const { mirjam } = seed.people;

test.describe('UJ-17 the dates in the calendars', () => {
  test('in the calendar of a child and in the subscription of the family and the team, and they move there too @UJ-17.S144 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await writeDates(admin, server, [
      {
        kind: 'Elternabend',
        title: 'Abend Mitte',
        on: '2027-01-13',
        time: ['19:00', '21:00'],
        place: 'Aula',
        where: [`${SPIELHAUSEN} · Mittelstufe`],
      },
      {
        kind: 'Elternabend',
        title: 'Abend Oben',
        on: '2027-01-14',
        time: ['19:00', '21:00'],
        where: [`${LERNWIL} · Oberstufe`],
      },
      { kind: 'Abschlussfest', title: 'Abschlussfest', on: '2027-06-25', time: ['17:00', '22:00'] },
      { kind: 'Spezialdatum', title: 'Teamtag', on: '2027-01-16', team: true },
      { kind: 'Aufführung', title: 'Theater', on: '2027-01-15', draft: true },
    ]);

    // The week of Leo in Schulkern: his date with its time and place, not the one of his sister and nothing of the team.
    await signIn(page, server, mail, mirjam.email);
    await page.goto('/post');
    await page.getByTestId('comm.tab.calendar').click();
    await page.getByTestId('calendar.child').filter({ hasText: 'Leo' }).click();
    await page.getByTestId('calendar.week').click();
    const entries = page.getByTestId('calendar.entry');
    await expect(entries).toHaveText([/Abend Mitte\s*Termin\s*19:00–21:00 · Aula/]);
    await shot('UJ-17.S144', 'ChildCalendar');

    // The subscription of the family, made on the page of the dates: a date of one child names her, one of both stands there once.
    await openDates(page);
    await page.getByTestId('cal.subscribe').click();
    await expect(page.getByTestId('cal.link')).toBeVisible();
    await shot('UJ-17.S144', 'Dates');
    const link = await shownLink(page, server);
    const seen = async (url: string) => timed(await feedEvents(url)).map((e) => `${e.start} ${e.summary}`);
    expect(await seen(link)).toEqual([
      '20270113T190000 Leo: Abend Mitte',
      '20270114T190000 Norah: Abend Oben',
      '20270625T170000 Abschlussfest',
    ]);
    const office = await createLink(admin, server, CalendarKind.CALENDAR_KIND_TEACHER);
    const team = await feedEvents(office);
    expect(team.map((e) => e.summary)).toEqual(expect.arrayContaining(['Abend Mitte', 'Teamtag', 'Sportferien']));
    expect(team.map((e) => e.summary)).not.toContain('Theater');

    // It moves: the phone asks again and has the new day.
    await admin.goto('/dates');
    await dateCard(admin, 'Abend Mitte').getByTestId('date.edit').click();
    await admin.getByTestId('date.form.from').fill('20.01.2027');
    await admin.getByTestId('date.form.save').click();
    await expect(dateCard(admin, 'Abend Mitte').getByTestId('date.days')).toHaveText('Mi, 20.01.2027');
    expect((await seen(link))[1]).toBe('20270120T190000 Leo: Abend Mitte');
  });
});

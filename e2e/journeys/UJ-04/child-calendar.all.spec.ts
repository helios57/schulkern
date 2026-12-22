import type { Page } from '@playwright/test';
import {
  AnnouncementContent,
  AnnouncementKind,
  AnnouncementServiceDefinition,
  AudienceKind,
} from '../../../frontend/src/gen/schulkern/comm/v1/announcements';
import { ConferenceServiceDefinition } from '../../../frontend/src/gen/schulkern/comm/v1/conferences';
import { expect, test } from '../../fixtures';
import { feedEvents, fetchFeed, parseIcs, shownLink, timeOf } from '../../fixtures/calendar';
import { withRpc, writeOfferings } from '../../fixtures/catalog';
import { LEO, at, call, day, key, offerSlots } from '../../fixtures/comm';
import type { Server } from '../../fixtures/harness';
import { signInByLink, useSession } from '../../fixtures/login';
import { subscribeLeo } from '../../fixtures/meals';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-04.S4 (slice 8A.7; REQ-CUST-COMM-008, -009; boards ChildCalendar and Account): the calendar of a child and the family's subscription, fed
// by every feature that is on: the half-days, a module, the lunch, an event, a conference and the holidays. The day is the journey's,
// 2026-10-06; everything meets in the week from Monday 2 November.

const { mirjam, lukas, nora } = seed.people;
const TITLE = 'Räbeliechtli schnitzen';

/** An event for Leo's class on Friday 6 November that takes no registration. */
async function publishEvent(teacher: Page, server: Server): Promise<void> {
  const form = await call(teacher, server, AnnouncementServiceDefinition, 'getAnnouncementForm', {});
  await call(teacher, server, AnnouncementServiceDefinition, 'saveAnnouncement', {
    idempotencyKey: key(),
    content: AnnouncementContent.fromPartial({
      kind: AnnouncementKind.ANNOUNCEMENT_KIND_EVENT,
      title: TITLE,
      text: 'Wir schnitzen die Lichter für den Umzug.',
      audience: { kind: AudienceKind.AUDIENCE_KIND_CLASSES, ids: [form.classes[0]!.id] },
      event: { day: day(2026, 11, 6), startsAt: '17:00', endsAt: '18:30', place: 'Werkraum', registration: false },
    }),
    publish: true,
  });
}

/** The entries of a day as the page shows them, in order. */
const onDay = (page: Page, date: string) =>
  page.getByTestId('calendar.day').filter({ hasText: date }).getByTestId('calendar.entry');

test.describe('UJ-04 the calendar of a child', () => {
  test('agenda, week and month with every feature, a new event live, the same in the subscription, and the old link dead @UJ-04.S4 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, JOURNEY_DAY);
    const office = await newPage();
    await useSession(office, 'karin');
    await withRpc(office, server, async (admin) => {
      const [holz] = await writeOfferings(admin, 2, [{ title: 'Holzwerkstatt I', weekday: 4, first: 2 }]);
      await enrolFor(admin, (await studentIds(admin)).get(LEO.name)!, holz!);
    });
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await offerSlots(teacher, server, { day: day(2026, 11, 4) });
    await signInByLink(page, server, mail, mirjam.email);
    const leo = await subscribeLeo(page, server);
    const conferences = await call(page, server, ConferenceServiceDefinition, 'listFamilyConferences', {});
    await call(page, server, ConferenceServiceDefinition, 'bookConference', {
      idempotencyKey: key(),
      slotId: conferences.conferences[0]!.slots[0]!.slotId,
      studentId: leo,
      note: 'Streit in der Pause',
    });
    await server.quiesce();

    // On a phone the agenda comes first, on a wide screen the week.
    await page.goto('/post');
    await page.getByTestId('comm.tab.calendar').click();
    await expect(page.getByTestId('calendar.title')).toHaveText(`Kalender von ${LEO.firstName}`);
    const phone = page.viewportSize()!.width < 900;
    await expect(page.getByTestId(phone ? 'calendar.agenda' : 'calendar.week')).toHaveAttribute('aria-pressed', 'true');

    // The week from 2 November: Leo attends Monday to Thursday morning, Tuesday and Thursday afternoon, and eats on both days.
    await page.getByTestId('calendar.week').click();
    await expect(page.getByTestId('calendar.span')).toHaveText('05.10.–09.10.2026');
    for (const span of ['12.10.–16.10.2026', '19.10.–23.10.2026', '26.10.–30.10.2026', '02.11.–06.11.2026']) {
      await page.getByTestId('calendar.next').click();
      await expect(page.getByTestId('calendar.span')).toHaveText(span);
    }
    await expect(onDay(page, 'Montag, 02.11.2026')).toHaveText([/Schule am Vormittag/]);
    await expect(onDay(page, 'Dienstag, 03.11.2026')).toHaveText([/Mittagstisch/, /Schule den ganzen Tag/]);
    await expect(onDay(page, 'Mittwoch, 04.11.2026')).toHaveText([
      /Schule am Vormittag/,
      /Elterngespräch\s*16:00–16:30 · /,
    ]);
    await expect(onDay(page, 'Donnerstag, 05.11.2026')).toHaveText([
      /Mittagstisch/,
      /Schule den ganzen Tag/,
      /Holzwerkstatt I\s*Modul\s*\d\d:\d\d–\d\d:\d\d · /,
    ]);
    const friday = page.getByTestId('calendar.day').filter({ hasText: 'Freitag, 06.11.2026' });
    await expect(friday).toContainText('Nichts eingetragen');
    // Neutral titles: neither what she wants to talk about, nor with whom, nor what he eats.
    for (const never of ['Streit', lukas.name, 'egetar']) await expect(page.locator('main')).not.toContainText(never);

    // Lukas publishes an event: it stands there live.
    await publishEvent(teacher, server);
    await expect(onDay(page, 'Freitag, 06.11.2026')).toHaveText([
      /Räbeliechtli schnitzen\s*Anlass\s*17:00–18:30 · Werkraum/,
    ]);
    await shot('UJ-04.S4', 'ChildCalendar');

    // The agenda from there on, and the month with the entries of the chosen day; the autumn holidays in October.
    await page.getByTestId('calendar.agenda').click();
    await expect(page.getByTestId('calendar.span')).toHaveText('ab 02.11.2026');
    await expect(onDay(page, 'Freitag, 06.11.2026')).toHaveText([/Räbeliechtli schnitzen/]);
    await expect(page.getByTestId('calendar.day').first()).toContainText('Montag, 02.11.2026');
    await shot('UJ-04.S4', 'ChildCalendar');
    await page.getByTestId('calendar.month').click();
    await expect(page.getByTestId('calendar.span')).toHaveText('November 2026');
    await page.getByRole('button', { name: 'Freitag, 06.11.2026, 1 Eintrag' }).click();
    await expect(page.getByTestId('calendar.chosen')).toContainText(TITLE);
    await shot('UJ-04.S4', 'ChildCalendar');
    await page.getByTestId('calendar.back').click();
    await expect(page.getByTestId('calendar.span')).toHaveText('Oktober 2026');
    await page.getByRole('button', { name: 'Mittwoch, 14.10.2026, 1 Eintrag' }).click();
    await expect(page.getByTestId('calendar.chosen').getByTestId('calendar.entry')).toHaveText([/Herbstferien/]);

    // Her other child has her own days: no lunch, no event, no conference.
    await page.getByTestId('calendar.next').click();
    await expect(page.getByTestId('calendar.span')).toHaveText('November 2026');
    await page.getByTestId('calendar.week').click();
    await expect(page.getByTestId('calendar.span')).toHaveText('02.11.–06.11.2026');
    await expect(onDay(page, 'Dienstag, 03.11.2026')).toHaveText([/Mittagstisch/, /Schule den ganzen Tag/]);
    const norah = seed.roster.students.find((s) => s.email === nora.email)!;
    await page.getByTestId('calendar.child').filter({ hasText: norah.firstName }).click();
    await expect(page.getByTestId('calendar.title')).toHaveText(`Kalender von ${norah.firstName}`);
    await expect(onDay(page, 'Dienstag, 03.11.2026')).toHaveText([/Schule/]);
    for (const never of ['Mittagstisch', TITLE, 'Elterngespräch', 'Holzwerkstatt I'])
      await expect(page.getByTestId('calendar.days')).not.toContainText(never);

    // The subscription holds the same week, each entry with the child's name.
    await page.goto('/account');
    await page.getByTestId('cal.subscribe').click();
    const link = await shownLink(page, server);
    const first = await fetchFeed(link);
    const { events, lines } = parseIcs(first.body);
    const week = events
      .filter((e) => e.start >= '20261102' && e.start < '20261107' && e.summary.startsWith(LEO.firstName))
      .map((e) => `${e.start.slice(6, 8)} ${e.start.includes('T') ? timeOf(e.start) : '-'} ${e.summary}`);
    expect(week).toEqual([
      '02 - Leo: Schule am Vormittag',
      '03 - Leo: Mittagstisch',
      '03 - Leo: Schule den ganzen Tag',
      '04 - Leo: Schule am Vormittag',
      '04 16:00 Leo: Elterngespräch',
      '05 - Leo: Mittagstisch',
      '05 - Leo: Schule den ganzen Tag',
      expect.stringMatching(/^05 \d\d:\d\d Leo: Holzwerkstatt I$/),
      `06 17:00 Leo: ${TITLE}`,
    ]);
    expect(events.filter((e) => e.summary === 'Herbstferien').map((e) => [e.start, e.end])).toEqual([
      ['20261012', '20261024'],
    ]);
    for (const never of ['Streit', lukas.name, 'egetar', 'DESCRIPTION', 'ATTENDEE'])
      expect(lines.join('\n')).not.toContain(never);

    // A calendar app that has it already is told so, and a renewed link leaves the old one dead.
    const etag = (await fetch(link)).headers.get('etag')!;
    expect((await fetch(link, { headers: { 'If-None-Match': etag } })).status).toBe(304);
    await page.getByTestId('cal.renew').click();
    await expect(page.getByTestId('cal.status')).toHaveText('Neuer Link erstellt. Der alte Link gilt nicht mehr.');
    const renewed = await shownLink(page, server);
    expect((await fetchFeed(link)).status).toBe(404);
    expect(await feedEvents(renewed)).toEqual(events);
    await shot('UJ-04.S4', 'Account');
    // Her daughter reads her own calendar, not her brother's.
    const kid = await newPage();
    await signInByLink(kid, server, mail, nora.email);
    await kid.goto('/post/calendar');
    await expect(kid.getByTestId('calendar.title')).toHaveText('Kalender');
    await expect(kid.getByTestId('calendar.child')).toHaveCount(0);
  });
});

import { CalendarKind } from '../../../frontend/src/gen/schulkern/account/v1/calendar';
import { expect, test } from '../../fixtures';
import { createLink, feedEvents, fetchFeed, timed } from '../../fixtures/calendar';
import { signIn, useSession } from '../../fixtures/login';
import { createNextYear, importRoster } from '../../fixtures/next-school-year';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import { enter, onDay } from '../../fixtures/year-report';

// UJ-17.S44: the calendar link of a student between two school years and after she has left (REQ-CUST-COMM-009, REQ-CUST-GOV-072; board Account; feature epochs,
// whose dates the calendar holds). The day is the journey's, 2026-10-06.

test('a calendar link lives through the summer and ends with the student @UJ-17.S44 @phone', async ({
  page,
  newPage,
  server,
  mail,
  shot,
}) => {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const jonas = await newPage();
  const { email } = seed.roster.students.find((s) => s.name === 'Jonas Flury')!;
  await signIn(jonas, server, mail, email);
  const link = await createLink(jonas, server, CalendarKind.CALENDAR_KIND_STUDENT);
  await useSession(page, 'karin');
  await createNextYear(page, server);

  // Between the two school years nobody is enrolled and nobody has left: the link answers an empty calendar.
  await server.clock.set('2027-08-05T08:00:00+02:00');
  await server.quiesce();
  expect(timed(await feedEvents(link))).toEqual([]);

  // The new year begins without a class, then everybody but him is imported: still nobody has left.
  await onDay(server, '2027-08-17T08:00:00+02:00');
  expect(timed(await feedEvents(link))).toEqual([]);
  await enter(page, server, mail, seed.people.karin.email);
  await importRoster(page, ['Jonas Flury']);
  expect((await fetchFeed(link)).status).toBe(200);

  // A month later that is certain: the link is dead, and his own page says so.
  await onDay(server, '2027-09-16T08:00:00+02:00');
  expect((await fetchFeed(link)).status).toBe(404);
  const later = await newPage();
  await signIn(later, server, mail, email);
  await later.goto('/account');
  await expect(later.getByTestId('cal.left')).toHaveText(
    'Du bist zurzeit nicht eingeschrieben. Ein Abo-Link zeigt darum nichts an.',
  );
  await expect(later.getByTestId('cal.subscribe')).toHaveCount(0);
  await shot('UJ-17.S44', 'Account', later);
});

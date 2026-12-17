import { expect, test } from '../../fixtures';
import { type PlannedOffering, withRpc, writeOfferings } from '../../fixtures/catalog';
import {
  datesOf,
  downloadedFile,
  epoch2Days,
  fetchFeed,
  feedEvents,
  parseIcs,
  shownLink,
  timeOf,
} from '../../fixtures/calendar';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { NORA } from '../../fixtures/coach';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-16.S14: the teacher's calendar (slice 2E.2, feature epochs, board TeacherWeek). Lukas Meier (UP-04) teaches six released
// offerings of Epoch 2 with a fixed time; a draft, a cancelled offering, one without a fixed time and another teacher's offering are
// not in his calendar. The fixed block Coaching (Wed and Fri 11:00-11:45) is. Nora is enrolled in Holzwerkstatt II: no name of a
// participant is in the file. The day is the journey's, 2026-10-06.

const SIX: readonly PlannedOffering[] = [
  { title: 'Mathematik: Prozentrechnen', weekday: 1, first: 1 },
  { title: 'Geometrie: Dreiecke', weekday: 1, first: 4 },
  { title: 'Holzwerkstatt III', weekday: 1, first: 5, max: 8 },
  { title: 'Holzwerkstatt II', weekday: 2, first: 4, last: 5, max: 12 },
  { title: 'Holzwerkstatt I', weekday: 4, first: 2 },
  { title: 'Mathematik: Prozentrechnen', weekday: 5, first: 1, group: 'G2' },
];
const NOT_HIS: readonly PlannedOffering[] = [
  { title: 'Holzwerkstatt I', weekday: 3, first: 1, state: 'draft' },
  { title: 'Geometrie: Dreiecke', weekday: 3, first: 2, state: 'cancelled' },
  { title: 'Holzwerkstatt I', weekday: 0, group: 'G2' },
  { title: 'Töpfern', weekday: 2, first: 3 },
];

test.describe('UJ-16 the teacher’s calendar', () => {
  test('.ics herunterladen, Kalender abonnieren, Link erneuern: six offerings and Coaching, title, time and room only @UJ-16.S14 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const holz = await withRpc(office, server, async (admin) => {
      const made = await writeOfferings(admin, 2, [...SIX, ...NOT_HIS]);
      const ids = await studentIds(admin);
      await enrolFor(admin, ids.get(NORA.name)!, made[3]!);
      return made[3]!;
    });
    expect(holz).not.toBe('');
    await server.quiesce();

    await useSession(page, 'lukas');
    await page.goto('/');
    const section = page.getByTestId('cal');
    await expect(section).toHaveAttribute('data-kind', 'teacher');
    await expect(page.getByTestId('cal.text')).toHaveText(
      'Deine Angebote und die festen Blöcke (zum Beispiel Coaching) für alle Wochen der laufenden und der kommenden Epochen. Die Einträge zeigen nur Titel, Zeit und Raum.',
    );
    await expect(page.getByTestId('cal.download')).toHaveText('.ics herunterladen');
    await expect(page.getByTestId('cal.subscribe')).toHaveText('Kalender abonnieren');
    await shot('UJ-16.S14', 'TeacherWeek', page);

    const file = parseIcs(await downloadedFile(page));
    const inEpoch2 = file.events.filter((e) => e.start.slice(0, 8) >= '20261026' && e.start.slice(0, 8) <= '20261218');
    // Six offerings on eight dates each and the fixed block on 16 (Wed and Fri): nothing else.
    expect(new Set(inEpoch2.map((e) => e.summary))).toEqual(
      new Set([
        'Mathematik: Prozentrechnen',
        'Mathematik: Prozentrechnen · G2',
        'Geometrie: Dreiecke',
        'Holzwerkstatt III',
        'Holzwerkstatt II',
        'Holzwerkstatt I',
        'Coaching',
      ]),
    );
    expect(inEpoch2).toHaveLength(6 * 8 + 16);
    expect(datesOf(inEpoch2, 'Holzwerkstatt II')).toEqual(epoch2Days(2));
    expect(datesOf(inEpoch2, 'Holzwerkstatt I')).toEqual(epoch2Days(4));
    expect(datesOf(inEpoch2, 'Mathematik: Prozentrechnen · G2')).toEqual(epoch2Days(5));
    expect(datesOf(inEpoch2, 'Coaching')).toEqual([...epoch2Days(3), ...epoch2Days(5)].sort());
    for (const e of inEpoch2.filter((x) => x.summary === 'Coaching')) {
      expect([timeOf(e.start), timeOf(e.end), e.location]).toEqual(['11:00', '11:45', '']);
    }
    for (const e of inEpoch2.filter((x) => x.summary === 'Holzwerkstatt II')) {
      expect([timeOf(e.start), timeOf(e.end)]).toEqual(['13:30', '15:45']);
      expect(e.location).not.toBe('');
    }
    // Title, time and room only: no participant, no draft, no cancelled offering, no other teacher's.
    const text = file.lines.join('\n');
    for (const never of [NORA.firstName, 'Keller', 'ATTENDEE', 'DESCRIPTION', 'COMMENT', 'Töpfern'])
      expect(text).not.toContain(never);

    // Kalender abonnieren: the feed holds the same events; Link erneuern: the old link answers 404.
    await page.getByTestId('cal.subscribe').click();
    const link = await shownLink(page, server);
    expect(await feedEvents(link)).toEqual(file.events);
    await page.getByTestId('cal.renew').click();
    await expect(page.getByTestId('cal.status')).toHaveText('Neuer Link erstellt. Der alte Link gilt nicht mehr.');
    const renewed = await shownLink(page, server);
    expect(renewed).not.toBe(link);
    expect((await fetchFeed(link)).status).toBe(404);
    expect(await feedEvents(renewed)).toEqual(file.events);
    await shot('UJ-16.S14', 'TeacherWeek', page);
  });
});

import { expect, test } from '../../fixtures';
import { withRpc, writeOfferings } from '../../fixtures/catalog';
import {
  allowClipboard,
  calendarWorld,
  clipboardOf,
  datesOf,
  downloadedFile,
  epoch2Days,
  fetchFeed,
  feedEvents,
  parseIcs,
  shownLink,
  timed,
} from '../../fixtures/calendar';
import { signInByLink } from '../../fixtures/login';
import { NORA } from '../../fixtures/coach';
import { seed } from '../../fixtures/seed';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-11.S11: the family calendar on the account page (slice 2E.2, feature epochs, board Account). Mirjam (UP-01) has Leo and Nora:
// Nora is confirmed in Holzwerkstatt II, Mathematik: Prozentrechnen and Geografie: Alpen G1, Leo in Holzwerkstatt I. Every entry
// starts with the child's first name. The day is the journey's, 2026-10-06.

test.describe('UJ-11 the family calendar', () => {
  test('Kalender exportieren on Konto: the file with both children, the link shown once, copied, renewed @UJ-11.S11 @phone', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    const nora = await newPage();
    const w = await calendarWorld(server, page, nora, mail);
    const leo = await withRpc(page, server, async (admin) => {
      const [holz1] = await writeOfferings(admin, 2, [{ title: 'Holzwerkstatt I', weekday: 4, first: 2 }]);
      const ids = await studentIds(admin);
      await enrolFor(admin, ids.get('Leo Keller')!, holz1!);
      return holz1!;
    });
    expect(leo).not.toBe('');
    await server.quiesce();

    const mirjam = await newPage();
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    await mirjam.goto('/account');
    const section = mirjam.getByTestId('cal');
    await expect(section).toHaveCount(1);
    await expect(section).toHaveAttribute('data-kind', 'family');
    await expect(mirjam.getByTestId('cal.text')).toHaveText(
      `Familienkalender für Leo und ${NORA.firstName} mit allem, was die Schule für deine Kinder einträgt. Jeder Eintrag beginnt mit dem Vornamen des Kindes und zeigt nur Titel, Zeit und Ort.`,
    );
    await shot('UJ-11.S11', 'Account', mirjam);

    const file = parseIcs(await downloadedFile(mirjam));
    const titles = new Set(timed(file.events).map((e) => e.summary));
    expect(titles).toEqual(
      new Set([
        'Leo: Holzwerkstatt I',
        `${NORA.firstName}: Holzwerkstatt II`,
        `${NORA.firstName}: Mathematik: Prozentrechnen`,
        `${NORA.firstName}: Geografie: Alpen · G1`,
      ]),
    );
    expect(timed(file.events)).toHaveLength(4 * 8);
    // The holidays of the school stand there once, without a name.
    expect(datesOf(file.events, 'Herbstferien')).toEqual(['2026-10-12']);
    expect(datesOf(file.events, 'Leo: Holzwerkstatt I')).toEqual(epoch2Days(4));
    expect(datesOf(file.events, `${NORA.firstName}: Holzwerkstatt II`)).toEqual(epoch2Days(2));
    expect(file.events.find((e) => e.summary === `${NORA.firstName}: Holzwerkstatt II`)!.location).toBe(
      w.rooms[w.holz],
    );
    const text = file.lines.join('\n');
    for (const never of ['Töpfern', 'Eigenes Projekt', 'ATTENDEE', 'DESCRIPTION', 'COMMENT'])
      expect(text).not.toContain(never);

    // Kalender abonnieren: the link is shown once, Link kopieren copies it, the feed holds the same events.
    await mirjam.getByTestId('cal.subscribe').click();
    const link = await shownLink(mirjam, server);
    await expect(mirjam.getByTestId('cal')).toContainText('Wir zeigen ihn nur jetzt an');
    await allowClipboard(mirjam);
    await mirjam.getByTestId('cal.copy').click();
    await expect(mirjam.getByTestId('cal.status')).toHaveText('Link kopiert.');
    expect(await clipboardOf(mirjam)).toBe(link);
    expect(await feedEvents(link)).toEqual(file.events);

    // Link erneuern: the old URL answers 404, the new one 200 with the same events.
    await mirjam.getByTestId('cal.renew').click();
    await expect(mirjam.getByTestId('cal.status')).toHaveText('Neuer Link erstellt. Der alte Link gilt nicht mehr.');
    const renewed = await shownLink(mirjam, server);
    expect(renewed).not.toBe(link);
    expect((await fetchFeed(link)).status).toBe(404);
    expect(await feedEvents(renewed)).toEqual(file.events);
    await shot('UJ-11.S11', 'Account', mirjam);

    // The link is shown once: after a reload only the date of the subscription remains.
    await mirjam.reload();
    await expect(mirjam.getByTestId('cal.active')).toHaveText('Abo-Link aktiv seit 06.10.2026');
    await expect(mirjam.getByTestId('cal.link')).toHaveCount(0);

    // Nora has her own calendar on her page, not the family's: the two feeds are not the same.
    await nora.goto('/account');
    await expect(nora.getByTestId('cal')).toHaveCount(1);
    await expect(nora.getByTestId('cal')).toHaveAttribute('data-kind', 'student');
  });
});

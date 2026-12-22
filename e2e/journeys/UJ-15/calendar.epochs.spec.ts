import { firstValueFrom } from 'rxjs';
import { EnrolmentAdminServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/enrolments';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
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
  timeOf,
  timed,
} from '../../fixtures/calendar';
import { NORA } from '../../fixtures/coach';

// UJ-15.S18, S19: Nora's week plan as a `.ics` file and as a subscription (slice 2E.2, feature epochs, board MyWeek). On the day of
// the journey, 2026-10-06, she is confirmed in Holzwerkstatt II, Mathematik: Prozentrechnen and Geografie: Alpen G1; Töpfern waits
// for the draw and her self module has no fixed time. Epoch 2 runs from Monday 26.10. to Friday 18.12.2026: eight weeks.

const TEXT =
  'Alles mit einem festen Tag für dich: deine bestätigten Module für alle Wochen der laufenden und der kommenden Epochen und was die Schule sonst einträgt. Die Einträge zeigen nur Titel, Zeit und Ort.';

test.describe('UJ-15 calendar of the week plan', () => {
  test('.ics herunterladen: Holzwerkstatt II on eight Tuesdays with its room; the request, the self module and every note are missing; the next file shows a change @UJ-15.S18 @phone', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    const nora = await newPage();
    const w = await calendarWorld(server, page, nora, mail);
    await nora.goto('/');
    const section = nora.getByTestId('cal');
    await expect(section).toHaveAttribute('data-kind', 'student');
    await expect(section.getByRole('heading', { name: 'Kalender exportieren' })).toBeVisible();
    await expect(nora.getByTestId('cal.text')).toHaveText(TEXT);
    await expect(nora.getByTestId('cal.download')).toHaveText('.ics herunterladen');
    await expect(section).toContainText('Einmalige Datei mit dem heutigen Stand. Sie aktualisiert sich nicht.');
    await expect(nora.getByTestId('cal.subscribe')).toHaveText('Kalender abonnieren');
    await expect(nora.getByTestId('cal.link')).toHaveCount(0);
    await shot('UJ-15.S18', 'MyWeek', nora);

    const all = parseIcs(await downloadedFile(nora));
    expect(datesOf(all.events, 'Herbstferien')).toEqual(['2026-10-12']);
    const first = { lines: all.lines, events: timed(all.events) };
    // Three confirmed modules, each on eight dates of the epoch: Mon W4, Tue W2, Tue W4-W5.
    expect(first.events).toHaveLength(24);
    expect(new Set(first.events.map((e) => e.summary))).toEqual(
      new Set(['Holzwerkstatt II', 'Mathematik: Prozentrechnen', 'Geografie: Alpen · G1']),
    );
    expect(datesOf(first.events, 'Holzwerkstatt II')).toEqual(epoch2Days(2));
    expect(datesOf(first.events, 'Holzwerkstatt II')[0]).toBe('2026-10-27');
    expect(datesOf(first.events, 'Holzwerkstatt II')[7]).toBe('2026-12-15');
    expect(datesOf(first.events, 'Mathematik: Prozentrechnen')).toEqual(epoch2Days(1));
    expect(datesOf(first.events, 'Geografie: Alpen · G1')).toEqual(epoch2Days(2));
    const holz = first.events.filter((e) => e.summary === 'Holzwerkstatt II');
    for (const e of holz) {
      expect([timeOf(e.start), timeOf(e.end)]).toEqual(['13:30', '15:45']);
      expect(e.location).toBe(w.rooms[w.holz]);
    }
    expect(w.rooms[w.holz]).not.toBe('');
    for (const e of first.events) {
      expect(e.start.slice(0, 8) >= '20261026' && e.start.slice(0, 8) <= '20261218').toBe(true);
      expect(e.uid).toMatch(/^[0-9a-f]{32}@schulkern$/);
    }
    expect(new Set(first.events.map((e) => e.uid)).size).toBe(24);
    // Only title, time and room: the request (Töpfern), the self module and every kind of note are not in the file.
    const text = first.lines.join('\n');
    for (const never of [
      'Töpfern',
      'Eigenes Projekt',
      'DESCRIPTION',
      'ATTENDEE',
      'COMMENT',
      'ORGANIZER',
      NORA.firstName,
    ]) {
      expect(text).not.toContain(never);
    }

    // The file is a snapshot: a changed room and time of the offering show in the next download, not in the first.
    await withRpc(w.office, server, async (admin) => {
      const catalog = CatalogServiceDefinition;
      const current = (
        await firstValueFrom(admin.transport.request(catalog, catalog.methods.getOffering, { offeringId: w.holz }))
      ).offering!;
      const settings = SettingsServiceDefinition;
      const rooms = (await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {})))
        .settings!.rooms;
      const other = rooms.find((r) => r.name !== current.roomName)!;
      await firstValueFrom(
        admin.transport.request(catalog, catalog.methods.updateOffering, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: w.holz,
          fields: { ...current.fields!, firstWindow: 3, lastWindow: 4, roomId: other.id },
          message: '',
          overrideReason: 'Test',
          preview: false,
          teacherId: '',
        }),
      );
    });
    await server.quiesce();
    const next = parseIcs(await downloadedFile(nora));
    const changed = next.events.filter((e) => e.summary === 'Holzwerkstatt II');
    expect(changed).toHaveLength(8);
    expect(changed[0]!.location).not.toBe(w.rooms[w.holz]);
    expect(timeOf(changed[0]!.start)).not.toBe('13:30');
    expect(first.events.filter((e) => e.summary === 'Holzwerkstatt II')[0]!.location).toBe(w.rooms[w.holz]);
  });

  test('Kalender abonnieren: the link answers 200 with the same events, Link erneuern kills the old one, a move into another group shows at the next fetch @UJ-15.S19 @phone', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    const nora = await newPage();
    const w = await calendarWorld(server, page, nora, mail);
    await nora.goto('/');
    const file = parseIcs(await downloadedFile(nora)).events;

    await nora.getByTestId('cal.subscribe').click();
    await expect(nora.getByTestId('cal.status')).toHaveText('Link erstellt.');
    await expect(nora.getByTestId('cal.subscribe')).toHaveCount(0);
    const link = await shownLink(nora, server);
    await expect(nora.getByTestId('cal')).toContainText('Wir zeigen ihn nur jetzt an');
    await shot('UJ-15.S19', 'MyWeek', nora);

    // A calendar client without any session gets the same events as the file, private and uncached.
    expect(await feedEvents(link)).toEqual(file);

    // Link kopieren puts the link on the clipboard.
    await allowClipboard(nora);
    await nora.getByTestId('cal.copy').click();
    await expect(nora.getByTestId('cal.status')).toHaveText('Link kopiert.');
    expect(await clipboardOf(nora)).toBe(link);

    // Link erneuern: a new link, the old one is dead at once.
    await nora.getByTestId('cal.renew').click();
    await expect(nora.getByTestId('cal.status')).toHaveText('Neuer Link erstellt. Der alte Link gilt nicht mehr.');
    const renewed = await shownLink(nora, server);
    expect(renewed).not.toBe(link);
    expect((await fetchFeed(link)).status).toBe(404);
    expect(await feedEvents(renewed)).toEqual(file);
    await shot('UJ-15.S19', 'MyWeek', nora);

    // UP-09 moves Nora from Geografie: Alpen G1 into G2 (UJ-17.S37): the next fetch shows the new time, with no new link.
    await withRpc(w.office, server, async (admin) => {
      const plans = EnrolmentAdminServiceDefinition;
      await firstValueFrom(
        admin.transport.request(plans, plans.methods.moveEnrolment, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: w.geoG1,
          studentId: w.ids.get(NORA.name)!,
          targetOfferingId: w.geoG2,
          reason: 'Empfehlung des Coachs',
          message: '',
        }),
      );
    });
    await server.quiesce();
    const moved = (await feedEvents(renewed)).filter((e) => e.summary.startsWith('Geografie'));
    expect(moved).toHaveLength(8);
    expect(new Set(moved.map((e) => e.summary))).toEqual(new Set(['Geografie: Alpen · G2']));
    const before = file.filter((e) => e.summary.startsWith('Geografie'));
    expect(timeOf(moved[0]!.start)).not.toBe(timeOf(before[0]!.start));

    // After a reload the section knows the subscription but never shows the link again.
    await nora.reload();
    await expect(nora.getByTestId('cal.active')).toHaveText('Abo-Link aktiv seit 06.10.2026');
    await expect(nora.getByTestId('cal.link')).toHaveCount(0);
    await expect(nora.getByTestId('cal.subscribe')).toHaveCount(0);
    await expect(nora.getByTestId('cal.renew')).toHaveText('Link erneuern');
  });
});

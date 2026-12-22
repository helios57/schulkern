import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CalendarKind, CalendarServiceDefinition } from '../../../frontend/src/gen/schulkern/account/v1/calendar';
import { expect, test } from '../../fixtures';
import { downloadedFile, parseIcs } from '../../fixtures/calendar';
import { rawRpc } from '../../fixtures/rpc';

// UJ-15.E67: a visitor of the demo opens Meine Woche as Nora, whose account she shares with every other visitor (feature epochs,
// board MyWeek; REQ-TECH-QA-012, REQ-CUST-COMM-009).

test.describe('UJ-15 the calendar on the demo', () => {
  test.use({ demo: true });

  test('no calendar link is offered and the section says why, a raw call is refused, and the .ics file downloads @UJ-15.E67', async ({
    page,
    server,
    shot,
  }) => {
    await page.goto('/demo');
    await page.getByTestId('auth.demo.pick-UP-03').click();
    await expect(page.getByTestId('shell.demo.marker')).toHaveText('Demo');
    await expect(page.getByTestId('cal')).toHaveAttribute('data-kind', 'student');
    await expect(page.getByTestId('cal.demo')).toHaveText(
      'In der Demo teilen alle Besucher dasselbe Konto, darum gibt es hier keinen Abo-Link. Die .ics-Datei kannst du herunterladen.',
    );
    for (const id of ['cal.subscribe', 'cal.renew', 'cal.link', 'cal.failed'])
      await expect(page.getByTestId(id)).toHaveCount(0);
    await shot('UJ-15.E67', 'MyWeek');

    // Her confirmed modules are in the one-time file.
    expect(parseIcs(await downloadedFile(page)).events.length).toBeGreaterThan(0);

    // The server refuses a link too, and none is stored.
    const rpc = await rawRpc(page.request, server.url);
    const service = CalendarServiceDefinition;
    try {
      await expect(
        firstValueFrom(
          rpc.transport.request(service, service.methods.createCalendarFeed, {
            kind: CalendarKind.CALENDAR_KIND_STUDENT,
          }),
        ),
      ).rejects.toMatchObject({ code: GrpcStatus.FAILED_PRECONDITION, message: 'demo' });
      const list = await firstValueFrom(rpc.transport.request(service, service.methods.listCalendarFeeds, {}));
      expect(list.feeds.map((f) => f.active)).toEqual([false]);
    } finally {
      rpc.close();
    }
  });
});

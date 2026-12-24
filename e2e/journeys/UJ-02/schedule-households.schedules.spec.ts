import { firstValueFrom } from 'rxjs';
import { GrpcStatus } from 'nggorpc';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { ScheduleServiceDefinition } from '../../../frontend/src/gen/schulkern/schedules/v1/schedules';
import { expect, test } from '../../fixtures';
import {
  HALF,
  childId,
  fillChange,
  journeyEvening,
  openRequests,
  openSchedule,
  shownWeek,
  weekOf,
} from '../../fixtures/half-days';
import { signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { guardianAccepts } from '../../fixtures/week';

// UJ-02.S13: both households see the timetable and the request of their child (slice 5B.3, feature schedules, board Schedule;
// REQ-CUST-ACAD-002, -013). Reto Wyss accepts his invitation; Sandra Wyss, in the other household, signs in for real. The day is
// the journey's, Monday 2026-10-05.

const service = ScheduleServiceDefinition;
const people = MasterDataServiceDefinition;
const guardian = (name: string) => seed.roster.guardians.find((g) => g.name === name)!;

test.describe('UJ-02 two households', () => {
  test('Reto asks for Wednesday afternoon: Sandra sees Mael’s timetable and the request live, only Reto withdraws it @UJ-02.S13 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await journeyEvening(server);
    const karin = await newPage();
    await useSession(karin, 'karin');
    const reto = await newPage();
    await guardianAccepts(karin, reto, server, mail, guardian('Reto Wyss'));
    // With a link for bills alone Sandra finds no way to the timetable, and the page itself says why it is empty.
    await setRights(karin, server.url, { billing: true });
    await server.quiesce();
    await signIn(page, server, mail, guardian('Sandra Wyss').email);
    await expect(page.getByTestId('shell.child.name')).toHaveText('Mael Wyss');
    await expect(page.getByTestId('shell.child.halfDays')).toHaveCount(0);
    await page.goto('/half-days');
    await expect(page.getByTestId('schedule.noChild')).toHaveText(
      'Du siehst im Moment von keinem Kind den Stundenplan.',
    );
    await expect(page.getByTestId('schedule.failed')).toHaveCount(0);
    await shot('UJ-02.S13', 'Schedule');
    await setRights(karin, server.url, { custody: true, academicView: true, billing: true });

    await openSchedule(page, 'Mael');
    await expect(page.getByTestId('schedule.count')).toHaveText('7 Halbtage');
    expect(await shownWeek(page, 'schedule.current')).toBe(weekOf('Mael Wyss'));
    await expect(page.getByTestId('schedule.noRequest')).toBeVisible();

    await openSchedule(reto, 'Mael');
    expect(await shownWeek(reto, 'schedule.current')).toBe(weekOf('Mael Wyss'));
    await fillChange(reto, {
      flip: [HALF.wedAfternoon],
      from: '2026-10-19',
      reason: 'Mael bleibt am Mittwoch neu bis am Abend.',
    });
    await reto.getByTestId('schedule.form.send').click();

    // Live, and exactly as Reto sees it, but only he can take it back.
    for (const who of [page, reto]) {
      await expect(who.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');
      await expect(who.getByTestId('schedule.request.change')).toHaveText('dazu: Mi Nachmittag');
      await expect(who.getByTestId('schedule.request.count')).toHaveText('7 → 8');
      await expect(who.getByTestId('schedule.request.reason')).toHaveText(
        '«Mael bleibt am Mittwoch neu bis am Abend.»',
      );
      await expect(who.getByTestId('schedule.request.sent')).toContainText('Reto Wyss');
    }
    await expect(reto.getByTestId('schedule.withdraw')).toBeVisible();
    await expect(page.getByTestId('schedule.withdraw')).toHaveCount(0);
    await expect(page.getByTestId('schedule.request.other')).toContainText('Zurückziehen kann es nur Reto Wyss.');
    // She may ask for something of her own at the same time.
    await expect(page.getByTestId('schedule.ask')).toBeVisible();
    await shot('UJ-02.S13', 'Schedule');

    const [open] = await rpcOf(karin, server.url, openRequests);
    const denied = await rpcOf(page, server.url, (rpc) =>
      firstValueFrom(
        rpc.transport.request(service, service.methods.withdrawScheduleChange, {
          idempotencyKey: crypto.randomUUID(),
          requestId: open!.id,
        }),
      ).then(
        () => 'withdrawn' as const,
        (e: { code: number }) => e.code,
      ),
    );
    expect(denied).toBe(GrpcStatus.PERMISSION_DENIED);

    // The decision is live in both households too.
    await karin.goto('/half-days/requests');
    await expect(karin.getByTestId('decide.told')).toContainText('Reto Wyss, Sandra Wyss, Lukas Meier');
    await karin.getByTestId('decide.approve').click();
    for (const who of [page, reto]) {
      await expect(who.getByTestId('schedule.request.state')).toHaveText('Bewilligt');
      await expect(who.getByTestId('schedule.since')).toContainText('Gilt bis 18.10.2026');
    }
  });
});

/** The school admin sets what Sandra Wyss may see and do for Mael. */
async function setRights(
  karin: Parameters<typeof useSession>[0],
  url: string,
  flags: { custody?: boolean; academicView?: boolean; billing?: boolean },
): Promise<void> {
  await rpcOf(karin, url, async (rpc) => {
    const id = await childId(rpc, 'Mael Wyss');
    const { person } = await firstValueFrom(rpc.transport.request(people, people.methods.getPerson, { id }));
    const { setGuardianFlags } = people.methods;
    const link = person!.guardians.find((g) => g.name === 'Sandra Wyss')!;
    await firstValueFrom(
      rpc.transport.request(
        people,
        setGuardianFlags,
        setGuardianFlags.requestType.fromPartial({
          idempotencyKey: crypto.randomUUID(),
          reason: 'Entscheid vom Januar',
          studentId: id,
          guardianId: link.guardianId,
          rowVersion: link.rowVersion,
          flags,
        }),
      ),
    );
  });
}

/** Runs one call of a page's person through the raw client. */
async function rpcOf<T>(
  page: Parameters<typeof useSession>[0],
  url: string,
  run: (rpc: Awaited<ReturnType<typeof rawRpc>>) => Promise<T>,
): Promise<T> {
  const rpc = await rawRpc(page.request, url);
  try {
    return await run(rpc);
  } finally {
    rpc.close();
  }
}

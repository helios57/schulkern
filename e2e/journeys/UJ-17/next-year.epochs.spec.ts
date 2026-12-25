import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { signInByLink, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: the epochs of the next school year (slice 2D.26, REQ-CUST-ACAD-006, REQ-CUST-GOV-024; board Epochs).
// The school admin prepares the epochs and enrolment windows of 2027/28 while 2026/27 runs; the planner, the
// catalog and the family's week plan keep reading the year of today (Go tests). The next year is created
// through the raw settings RPC (UJ-17.S84 covers its form); the test clock stands at the fixture instant,
// 2027-01-11 08:00.

const catalog = CatalogServiceDefinition;
const settings = SettingsServiceDefinition;
const epochs = seed.epochs;

const day = (iso: string) => {
  const [year, month, d] = iso.split('-').map(Number);
  return { year: year!, month: month!, day: d! };
};

/** Creates 2027/28 (16.08.2027 to 31.07.2028) as the school admin of the page. */
async function createNextYear(page: Page, server: Server): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const current = await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}));
    await firstValueFrom(
      rpc.transport.request(settings, settings.methods.saveSchoolSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: current.settings!.version,
        section: {
          $case: 'calendar',
          calendar: {
            yearId: '',
            firstDay: day('2027-08-16'),
            lastDay: day('2028-07-31'),
            holidays: [],
            released: false,
          },
        },
      }),
    );
  } finally {
    rpc.close();
  }
}

/** Moves the last day of the running school year (the epochs of the next year are not asked). */
async function moveCurrentYearEnd(page: Page, server: Server, last: string): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const current = await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}));
    const calendar = current.settings!.calendar!;
    await firstValueFrom(
      rpc.transport.request(settings, settings.methods.saveSchoolSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: current.settings!.version,
        section: { $case: 'calendar', calendar: { ...calendar, lastDay: day(last) } },
      }),
    );
  } finally {
    rpc.close();
  }
}

/** One raw SaveEpoch of a new epoch of a year; the status of the call. */
async function saveRaw(
  page: Page,
  server: Server,
  yearId: string,
  first: string,
  last: string,
  enrolFirst = '2027-07-05',
) {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await firstValueFrom(
      rpc.transport.request(catalog, catalog.methods.saveEpoch, {
        idempotencyKey: crypto.randomUUID(),
        id: '',
        yearId,
        overrideReason: '',
        message: '',
        dates: {
          firstDay: day(first),
          lastDay: day(last),
          enrolmentFirstDay: day(enrolFirst),
          enrolmentLastDay: day('2027-07-09'),
          enrolmentClosesAt: '12:00',
          closingFirstDay: day('2027-09-27'),
          closingLastDay: day(last),
        },
      }),
    ).then(
      () => GrpcStatus.OK,
      (error: { code?: GrpcStatus; message?: string }) => `${error.code}:${error.message}`,
    );
  } finally {
    rpc.close();
  }
}

/** The ID of the next school year as the epochs RPC lists it. */
async function nextYearId(page: Page, server: Server): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const list = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listEpochs, { yearId: '' }));
    return list.years.find((y) => y.next)!.id;
  } finally {
    rpc.close();
  }
}

async function openEpochs(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.modules').click();
  await expect(page).toHaveURL(/\/modules\/catalog/);
  await page.getByTestId('catalog.manageEpochs').click();
  await expect(page).toHaveURL('/modules/epochs');
  await expect(page.getByTestId('epochs.count')).toHaveText(
    `Schuljahr ${seed.roster.schoolYear} · ${epochs.length} Epochen`,
  );
}

async function fillEpoch(page: Page, v: { start: string; end: string; enFrom?: string }): Promise<void> {
  await page.getByTestId('epochs.start').fill(v.start);
  await page.getByTestId('epochs.end').fill(v.end);
  await page.getByTestId('epochs.enFrom').fill(v.enFrom ?? '05.07.2027');
  await page.getByTestId('epochs.enTo').fill('09.07.2027');
  await page.getByTestId('epochs.enTime').fill('12:00');
  await page.getByTestId('epochs.clFrom').fill('27.09.2027');
  await page.getByTestId('epochs.clTo').fill('01.10.2027');
}

test.describe('UJ-17 the epochs of the next school year', () => {
  test('the school admin prepares Epoch 1 of 2027/28 while 2026/27 runs @UJ-17.S85 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openEpochs(page);
    // Without a next school year there is no choice.
    await expect(page.getByTestId('epochs.years')).toHaveCount(0);
    await createNextYear(page, server);
    await page.reload();

    const years = page.getByTestId('epochs.years');
    await expect(years.getByTestId('epochs.year.current')).toHaveText('Laufendes Schuljahr');
    await expect(years.getByTestId('epochs.year.next')).toHaveText('Nächstes Schuljahr');
    await expect(years.getByTestId('epochs.year.current')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('epochs.row')).toHaveCount(epochs.length);
    await shot('UJ-17.S85', 'Epochs');

    await years.getByTestId('epochs.year.next').click();
    await expect(years.getByTestId('epochs.year.next')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('epochs.count')).toHaveText('Schuljahr 2027/28 · 0 Epochen');
    await expect(page.getByTestId('epochs.row')).toHaveCount(0);
    await expect(page.getByTestId('epochs.form.title')).toHaveText('Epoche 1 hinzufügen');
    await fillEpoch(page, { start: '16.08.2027', end: '01.10.2027' });
    await shot('UJ-17.S85', 'Epochs');
    await page.getByTestId('epochs.save').click();
    await expect(page.getByTestId('epochs.status')).toHaveText('Gespeichert um 08:00.');

    const row = page.getByTestId('epochs.row');
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('epochs.row.name')).toHaveText('Epoche 1');
    await expect(row.getByTestId('epochs.row.range')).toHaveText('16.08.–01.10.2027');
    await expect(row.getByTestId('epochs.row.enrolment')).toHaveText('05.–09.07.2027');
    await expect(row.getByTestId('epochs.row.state')).toHaveText('Geplant');
    await expect(row.getByTestId('epochs.row.offerings')).toHaveText('noch keine');
    await expect(page.getByTestId('epochs.count')).toHaveText('Schuljahr 2027/28 · 1 Epochen');
    await shot('UJ-17.S85', 'Epochs');

    // The running year shows its epochs unchanged.
    await years.getByTestId('epochs.year.current').click();
    await expect(page.getByTestId('epochs.count')).toHaveText(
      `Schuljahr ${seed.roster.schoolYear} · ${epochs.length} Epochen`,
    );
    await expect(page.getByTestId('epochs.row')).toHaveCount(epochs.length);

    // Nobody is told: no mail, and no notice for a student or a guardian.
    await server.quiesce();
    expect(await mail.recipients()).toEqual([]);

    // One audit row for the epoch.
    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    await expect(
      page.getByTestId('people.dashboard.audit.what').filter({ hasText: 'Einstellungen geändert: Epochen' }),
    ).toHaveCount(1);
  });

  test('an epoch outside the school year is refused, the other roles may not save epochs @UJ-17.E66', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openEpochs(page);
    await createNextYear(page, server);
    await page.reload();
    await page.getByTestId('epochs.year.next').click();
    await expect(page.getByTestId('epochs.count')).toHaveText('Schuljahr 2027/28 · 0 Epochen');

    // Before the first day of 2027/28: the refusal names the reason and the next step, next to the first day.
    await fillEpoch(page, { start: '02.08.2027', end: '01.10.2027' });
    await page.getByTestId('epochs.save').click();
    await expect(page.getByTestId('epochs.start')).toHaveAccessibleDescription(
      'Die Epoche liegt ausserhalb des Schuljahrs 2027/28 (16.08.2027–31.07.2028). Bitte Beginn und Ende innerhalb des Schuljahrs wählen.',
    );
    await expect(page.getByTestId('epochs.status')).toHaveText(
      'Nicht gespeichert: Bitte die markierten Daten korrigieren.',
    );
    await expect(page.getByTestId('epochs.row')).toHaveCount(0);
    await shot('UJ-17.E66', 'Epochs');
    // The raw call of the school admin is refused the same way; nothing was saved.
    const next = await nextYearId(page, server);
    expect(await saveRaw(page, server, next, '2027-08-02', '2027-10-01')).toBe(
      `${GrpcStatus.INVALID_ARGUMENT}:outside_year`,
    );

    // A window that opens on the last day of 2026/27 (02.07.2027) would be closed when 2027/28 begins.
    await page.getByTestId('epochs.start').fill('16.08.2027');
    await page.getByTestId('epochs.enFrom').fill('02.07.2027');
    await page.getByTestId('epochs.save').click();
    await expect(page.getByTestId('epochs.enFrom')).toHaveAccessibleDescription(
      'Das Einschreibefenster öffnet zu früh: Das laufende Schuljahr dauert noch bis 02.07.2027. Bitte das Fenster nach dem 02.07.2027 öffnen lassen.',
    );
    await expect(page.getByTestId('epochs.row')).toHaveCount(0);
    await shot('UJ-17.E66', 'Epochs');
    expect(await saveRaw(page, server, next, '2027-08-16', '2027-10-01', '2027-07-02')).toBe(
      `${GrpcStatus.INVALID_ARGUMENT}:window_before_year`,
    );

    await page.getByTestId('epochs.enFrom').fill('05.07.2027');
    await page.getByTestId('epochs.save').click();
    await expect(page.getByTestId('epochs.status')).toHaveText('Gespeichert um 08:00.');
    await expect(page.getByTestId('epochs.row')).toHaveCount(1);
    await shot('UJ-17.E66', 'Epochs');

    // The running year's last day moves past the window's first day afterwards: the row warns that the window opens too early.
    await expect(page.getByTestId('epochs.row.windowEarly')).toHaveCount(0);
    await moveCurrentYearEnd(page, server, '2027-07-08');
    await page.reload();
    await page.getByTestId('epochs.year.next').click();
    await expect(page.getByTestId('epochs.row.windowEarly')).toHaveText('Fenster öffnet zu früh');
    await shot('UJ-17.E66', 'Epochs');

    // Another school year than the current and the next one is not offered.
    const rpc = await rawRpc(page.request, server.url);
    try {
      await expect(
        firstValueFrom(rpc.transport.request(catalog, catalog.methods.listEpochs, { yearId: crypto.randomUUID() })),
      ).rejects.toMatchObject({ code: GrpcStatus.INVALID_ARGUMENT, message: 'year_id' });
    } finally {
      rpc.close();
    }

    // The secretary, a teacher and a guardian may not save epochs.
    for (const who of ['andrea', 'lukas', 'mirjam'] as const) {
      const person = await newPage();
      if (who === 'andrea' || who === 'lukas') await useSession(person, who);
      else await signInByLink(person, server, mail, seed.people[who].email);
      expect(await saveRaw(person, server, next, '2027-10-18', '2027-12-17')).toMatch(
        new RegExp(`^${GrpcStatus.PERMISSION_DENIED}:`),
      );
    }
    await page.reload();
    await page.getByTestId('epochs.year.next').click();
    await expect(page.getByTestId('epochs.row')).toHaveCount(1);
  });
});

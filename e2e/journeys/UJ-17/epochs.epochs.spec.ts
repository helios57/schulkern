import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { seed, type SeedEpoch } from '../../fixtures/seed';

// UJ-17: the epochs of the school year (slice 2A.1, feature epochs, board Epochs). The school admin uses
// the session the setup project signed in for real (useSession); the epochs are seed v4
// (backend/internal/seed/epochs.go). The project alone-epochs runs these tests with SCHULKERN_FEATURES=epochs.

const epochs = seed.epochs;
const epoch = (n: number): SeedEpoch => epochs[n - 1]!;

/** "dd.MM.yyyy" of an ISO day. */
const swissDay = (iso: string) => iso.split('-').reverse().join('.');
/** A range as the list shows it: "05.–09.10.2026", "28.09.–09.10.2026", "21.12.2026–01.01.2027". */
const range = (a: string, b: string) => {
  const start =
    a.slice(0, 7) === b.slice(0, 7)
      ? swissDay(a).slice(0, 3)
      : a.slice(0, 4) === b.slice(0, 4)
        ? swissDay(a).slice(0, 6)
        : swissDay(a);
  return `${start}–${swissDay(b)}`;
};

/** Sets the server's clock to a morning in Zurich (summer time until 25.10.2026). */
async function setDay(server: Server, iso: string): Promise<void> {
  await server.clock.set(`${iso}T09:00:00+02:00`);
  await server.quiesce();
}

async function openEpochs(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.modules').click();
  await expect(page).toHaveURL('/modules/epochs');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Epochen');
  await expect(page.getByTestId('epochs.count')).toHaveText(
    `Schuljahr ${seed.roster.schoolYear} · ${epochs.length} Epochen`,
  );
}

/** Opens the form of an epoch from its row. */
async function edit(page: Page, n: number): Promise<void> {
  await page.getByRole('button', { name: `Epoche ${n} bearbeiten` }).click();
  await expect(page.getByTestId('epochs.form.title')).toHaveText(`Epoche ${n} bearbeiten`);
}

test.describe('UJ-17 the epochs of the year', () => {
  test('the state of each epoch follows its dates; Verwerfen drops unsaved input @UJ-17.S29', async ({
    page,
    server,
    shot,
  }) => {
    await setDay(server, '2026-10-06');
    await useSession(page, 'karin');
    await openEpochs(page);

    const rows = page.getByTestId('epochs.row');
    await expect(rows).toHaveCount(epochs.length);
    await expect(rows.getByTestId('epochs.row.name')).toHaveText(epochs.map((e) => `Epoche ${e.number}`));
    await expect(rows.getByTestId('epochs.row.range')).toHaveText(epochs.map((e) => range(e.firstDay, e.lastDay)));
    await expect(rows.getByTestId('epochs.row.enrolment')).toHaveText(
      epochs.map((e) => range(e.enrolmentFirstDay, e.enrolmentLastDay)),
    );
    await expect(rows.getByTestId('epochs.row.closing')).toHaveText(
      epochs.map((e) => range(e.closingFirstDay, e.closingLastDay)),
    );
    // On 06.10.2026: Epoch 1 runs in its closing week, the window of Epoch 2 is open, the rest planned.
    await expect(rows.getByTestId('epochs.row.state')).toHaveText([
      'Läuft',
      'Einschreibung offen',
      'Geplant',
      'Geplant',
      'Geplant',
    ]);
    await expect(rows.nth(0).getByTestId('epochs.row.closingNow')).toHaveText('Abschlusswoche');
    await expect(page.getByTestId('epochs.row.closingNow')).toHaveCount(1);
    await expect(page.getByTestId('epochs.row.enrolmentClosed')).toHaveCount(0);
    // The legend explains the four states and the mark between the window and the start.
    const legend = page.getByTestId('epochs.legend.item');
    await expect(legend.getByTestId('epochs.legend.state')).toHaveText([
      'Geplant',
      'Einschreibung offen',
      'Einschreibung geschlossen',
      'Läuft',
      'Abgeschlossen',
    ]);
    await expect(legend.getByTestId('epochs.legend.text')).toHaveText([
      'Vor dem Einschreibefenster.',
      'Lernende bauen ihren Plan.',
      'Zwischen Fensterende und Beginn; die automatische Ziehung ist gelaufen.',
      'Zwischen Beginn und Ende.',
      'Nach dem Ende; Abschlüsse sind erfasst.',
    ]);
    await shot('UJ-17.S29', 'Epochs');

    // Verwerfen drops unsaved input: the form shows the saved dates again.
    await edit(page, 2);
    const end = page.getByTestId('epochs.end');
    await expect(end).toHaveValue(swissDay(epoch(2).lastDay));
    await end.fill('23.12.2026');
    await page.getByTestId('epochs.reset').click();
    await expect(end).toHaveValue(swissDay(epoch(2).lastDay));
    await expect(page.getByTestId('epochs.status')).toHaveText('Änderungen verworfen.');
    await expect(rows.nth(1).getByTestId('epochs.row.range')).toHaveText(range(epoch(2).firstDay, epoch(2).lastDay));

    // On 12.10.2026 the window of Epoch 2 has closed and the epoch has not started; Epoch 1 has ended.
    await setDay(server, '2026-10-12');
    await page.reload();
    await expect(rows.getByTestId('epochs.row.state')).toHaveText([
      'Abgeschlossen',
      'Geplant',
      'Geplant',
      'Geplant',
      'Geplant',
    ]);
    await expect(rows.nth(1).getByTestId('epochs.row.enrolmentClosed')).toHaveText('Einschreibung geschlossen');
    await expect(page.getByTestId('epochs.row.enrolmentClosed')).toHaveCount(1);
    await expect(page.getByTestId('epochs.row.closingNow')).toHaveCount(0);
    await shot('UJ-17.S29', 'Epochs');
  });

  test('an overlap with the next epoch is saved only with a reason, marked and audited @UJ-17.E14', async ({
    page,
    server,
    shot,
  }) => {
    await setDay(server, '2026-10-06');
    await useSession(page, 'karin');
    await openEpochs(page);
    await edit(page, 3);

    // The end into Epoch 4: a warning with the days both would run; the button says so.
    await page.getByTestId('epochs.end').fill('05.03.2027');
    const warn = page.getByTestId('epochs.warn');
    await expect(warn.getByTestId('epochs.warn.title')).toHaveText('Überschneidung mit Epoche 4.');
    await expect(warn).toContainText(
      `Epoche 3 (${range(epoch(3).firstDay, '2027-03-05')}) und Epoche 4 (${range(epoch(4).firstDay, epoch(4).lastDay)}) ` +
        `würden vom ${swissDay(epoch(4).firstDay).slice(0, 6)} bis 05.03.2027 gleichzeitig laufen.`,
    );
    const save = page.getByTestId('epochs.save');
    await expect(save).toHaveText('Trotzdem speichern');
    await shot('UJ-17.E14', 'Epochs');

    // Without a reason nothing is saved.
    await save.click();
    const reason = page.getByTestId('epochs.reason');
    await expect(reason).toHaveAccessibleDescription('Ohne Begründung wird nicht gespeichert.');
    await expect(reason).toHaveAttribute('aria-invalid', 'true');
    const row = page.getByTestId('epochs.row').nth(2);
    await expect(row.getByTestId('epochs.row.range')).toHaveText(range(epoch(3).firstDay, epoch(3).lastDay));
    await expect(row.getByTestId('epochs.row.override')).toHaveCount(0);

    // With a reason: saved, the Override chip on the epoch, a row in the audit trail.
    await reason.fill('Beschluss der Teamsitzung');
    await save.click();
    // The time on the test clock (setDay: 09:00).
    await expect(page.getByTestId('epochs.status')).toHaveText(
      'Mit Begründung gespeichert um 09:00. Im Protokoll festgehalten.',
    );
    await expect(row.getByTestId('epochs.row.range')).toHaveText(range(epoch(3).firstDay, '2027-03-05'));
    await expect(row.getByTestId('epochs.row.override')).toHaveText('Ausnahme');
    await shot('UJ-17.E14', 'Epochs');

    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    const audit = page.getByTestId('people.dashboard.audit.row');
    await expect(audit).toHaveCount(1);
    await expect(audit.getByTestId('people.dashboard.audit.what')).toHaveText('Einstellungen geändert: Epochen');
    await expect(audit.getByTestId('people.dashboard.audit.override')).toBeVisible();
    await expect(audit.getByTestId('people.dashboard.audit.who')).toHaveText(seed.people.karin.name);
  });

  test('an end before the start and a closing week outside the epoch are not saved @UJ-17.E15', async ({
    page,
    server,
    shot,
  }) => {
    await setDay(server, '2026-10-06');
    await useSession(page, 'karin');
    await openEpochs(page);
    await edit(page, 3);
    const status = page.getByTestId('epochs.status');

    // An end before the start.
    const end = page.getByTestId('epochs.end');
    await end.fill('01.01.2027');
    await expect(end).toHaveAccessibleDescription('Das Ende liegt vor dem Beginn.');
    await page.getByTestId('epochs.save').click();
    await expect(status).toHaveText('Nicht gespeichert: Bitte die markierten Daten korrigieren.');
    await shot('UJ-17.E15', 'Epochs');

    // A closing week outside the epoch.
    await end.fill(swissDay(epoch(3).lastDay));
    await page.getByTestId('epochs.clFrom').fill('22.02.2027');
    const clTo = page.getByTestId('epochs.clTo');
    await clTo.fill('26.02.2027');
    await expect(clTo).toHaveAccessibleDescription(/^Die Abschlusswoche muss innerhalb der Epoche liegen\./);
    await page.getByTestId('epochs.save').click();
    await expect(status).toHaveText('Nicht gespeichert: Bitte die markierten Daten korrigieren.');
    await shot('UJ-17.E15', 'Epochs');

    // Nothing was saved.
    await page.reload();
    const row = page.getByTestId('epochs.row').nth(2);
    await expect(row.getByTestId('epochs.row.range')).toHaveText(range(epoch(3).firstDay, epoch(3).lastDay));
    await expect(row.getByTestId('epochs.row.closing')).toHaveText(
      range(epoch(3).closingFirstDay, epoch(3).closingLastDay),
    );
  });
});

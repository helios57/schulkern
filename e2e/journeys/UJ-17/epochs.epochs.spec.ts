import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { expect, test } from '../../fixtures';
import { EPOCH2, withRpc, writeOfferings } from '../../fixtures/catalog';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed, type SeedEpoch } from '../../fixtures/seed';

// UJ-17: the epochs of the school year (slice 2A.1, feature epochs, board Epochs) and the office's
// catalog of offerings (slice 2A.7, boards Catalog and Epochs). The school admin uses the session the
// setup project signed in for real (useSession); the epochs are seed v4
// (backend/internal/seed/epochs.go), the offerings are written in each test (fixtures/catalog.ts). The
// project alone-epochs runs these tests with SCHULKERN_FEATURES=epochs.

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

/** Module leads the office to the offerings of an epoch; *Epochen verwalten* to the epochs. */
async function openEpochs(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.modules').click();
  await expect(page).toHaveURL(/\/modules\/catalog/);
  await page.getByTestId('catalog.manageEpochs').click();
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
    // The page opens on the epoch that is prepared next, not on the first of the year.
    await expect(page.getByTestId('epochs.form.title')).toHaveText('Epoche 2 bearbeiten');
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
    await expect(page.getByTestId('epochs.form.title')).toHaveText('Epoche 2 bearbeiten');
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

    // With a reason: saved, the Ausnahme chip on the epoch, a row in the audit trail.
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

const catalog = CatalogServiceDefinition;
const epoch2 = epoch(2);

/** A row of the catalog by its exact title. */
const row = (page: Page, title: string) =>
  page
    .getByTestId('catalog.row')
    .filter({ has: page.getByTestId('catalog.row.title').getByText(title, { exact: true }) });

/** The offerings of Epoch 2 that are not cancelled. */
const copyable = EPOCH2.filter((o) => o.state !== 'cancelled');

test.describe('UJ-17 the catalog of offerings', () => {
  test('the catalog of Epoch 2 by weekday and window, filtered and paged; an epoch without offerings @UJ-17.S31 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await setDay(server, '2026-10-06');
    await useSession(page, 'karin');
    await withRpc(page, server, (rpc) => writeOfferings(rpc, 2, EPOCH2));

    await page.getByTestId('shell.nav.modules').click();
    await expect(page).toHaveURL(/\/modules\/catalog$/);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Angebote');
    await expect(page.getByTestId('catalog.year')).toHaveText(`Schuljahr ${seed.roster.schoolYear}`);
    // Epoch 2, whose window is open, is chosen; its card shows range, state and the key dates.
    await expect(page.getByRole('button', { name: 'Epoche 2' })).toHaveAttribute('aria-pressed', 'true');
    const card = page.getByTestId('catalog.card');
    await expect(card.getByTestId('catalog.card.title')).toHaveText(
      `Epoche 2 · ${range(epoch2.firstDay, epoch2.lastDay)}`,
    );
    await expect(card.getByTestId('catalog.card.state')).toHaveText('Einschreibung offen');
    await expect(card.getByTestId('catalog.card.info')).toHaveText(
      `Einschreibung ${range(epoch2.enrolmentFirstDay, epoch2.enrolmentLastDay)} · ` +
        `Ziehung ${swissDay(epoch2.enrolmentLastDay)}, ${epoch2.enrolmentClosesAt} · ` +
        `Abschlusswoche ${range(epoch2.closingFirstDay, epoch2.closingLastDay)}`,
    );
    // 22 offerings, the first 20 shown, by weekday and window.
    const count = page.getByTestId('catalog.count');
    await expect(count).toHaveText('22 Angebote in Epoche 2 · 20 angezeigt');
    const rows = page.getByTestId('catalog.row');
    await expect(rows).toHaveCount(20);
    await expect(rows.getByTestId('catalog.row.time').first()).toHaveText('Mo 08:30–09:30');
    // Each row: subject and kind, weekly hours, teacher, places, enrolments and the state.
    const toepfern = row(page, 'Töpfern');
    await expect(toepfern.getByTestId('catalog.row.meta')).toHaveText('Gestalten · Treffpunkt');
    await expect(toepfern.getByTestId('catalog.row.time')).toHaveText('Di 13:30–14:30');
    await expect(toepfern.getByTestId('catalog.row.ws')).toHaveText('1');
    await expect(toepfern.getByTestId('catalog.row.teacher')).toHaveText('Ruth Ammann');
    await expect(toepfern.getByTestId('catalog.row.places')).toHaveText('min. 6');
    await expect(toepfern.getByTestId('catalog.row.enrolled')).toHaveText('noch keine');
    await expect(toepfern.getByTestId('catalog.row.state')).toHaveText('Freigegeben');
    await expect(toepfern.getByTestId('catalog.row.hint')).toHaveText('Unter Mindestgrösse');
    await expect(row(page, 'Holzwerkstatt III').getByTestId('catalog.row.state')).toHaveText('Entwurf');
    await expect(row(page, 'Holzwerkstatt III').getByTestId('catalog.row.places')).toHaveText('max. 8');
    await expect(row(page, 'Theater').getByTestId('catalog.row.state')).toHaveText('Abgesagt');
    await expect(row(page, 'Holzwerkstatt II').getByTestId('catalog.row.places')).toHaveText('6–12');
    await expect(row(page, 'Zeichnen').getByTestId('catalog.row.hint')).toHaveCount(0);
    await shot('UJ-17.S31', 'Catalog');

    // Weitere 2 laden: the two without a fixed time.
    await page.getByTestId('catalog.more').click();
    await expect(rows).toHaveCount(22);
    await expect(count).toHaveText('22 Angebote in Epoche 2 · 22 angezeigt');
    await expect(page.getByTestId('catalog.more')).toHaveCount(0);
    await expect(row(page, 'Deutsch: Lesetagebuch').getByTestId('catalog.row.time')).toHaveText('Ohne feste Zeit');

    // Di: the Tuesday rows by window; the count follows the filter.
    await page.getByTestId('catalog.day.2').click();
    await expect(count).toHaveText('7 Treffer von 22 Angeboten in Epoche 2');
    await expect(rows.getByTestId('catalog.row.title')).toHaveText([
      'Französisch B1',
      'Geografie: Alpen · G1',
      'Geografie: Alpen · G2',
      'Zeichnen',
      'Holzwerkstatt II',
      'Töpfern',
      'Naturlehre: Wasser · G1',
    ]);
    // Then the subject Gestalten.
    await page.getByTestId('catalog.subject').selectOption({ label: 'Gestalten' });
    await expect(count).toHaveText('2 Treffer von 22 Angeboten in Epoche 2');
    await expect(rows.getByTestId('catalog.row.title')).toHaveText(['Zeichnen', 'Töpfern']);
    await shot('UJ-17.S31', 'Catalog');
    // Then Ohne feste Zeit: no Gestalten offering without a fixed time.
    await page.getByTestId('catalog.day.none').click();
    await expect(page.getByTestId('catalog.day.none')).toHaveAttribute('aria-pressed', 'true');
    await expect(count).toHaveText('0 Treffer von 22 Angeboten in Epoche 2');
    await expect(page.getByTestId('catalog.noMatch')).toContainText('Kein Angebot passt zu diesem Filter.');
    await page.getByTestId('catalog.clear').click();
    await expect(count).toHaveText('22 Angebote in Epoche 2 · 20 angezeigt');
    // Ohne feste Zeit alone: the two without a fixed time.
    await page.getByTestId('catalog.day.none').click();
    await expect(count).toHaveText('2 Treffer von 22 Angeboten in Epoche 2');
    await expect(rows.getByTestId('catalog.row.title')).toHaveText(['Deutsch: Lesetagebuch', 'Französisch B1 · G2']);

    // An epoch without offerings offers the copy and the form.
    await page.getByRole('button', { name: 'Epoche 3' }).click();
    await expect(page.getByTestId('catalog.empty.title')).toHaveText('Noch keine Angebote in Epoche 3');
    await expect(page.getByTestId('catalog.empty.copy')).toHaveText('Angebote aus Epoche kopieren');
    await expect(page.getByTestId('catalog.empty.create')).toHaveText('Angebot erstellen');
    await expect(page.getByTestId('catalog.row')).toHaveCount(0);
    await shot('UJ-17.S31', 'Catalog');
  });

  test('the offerings of Epoch 2 copied into Epoch 3 as drafts; each teacher told once @UJ-17.S30', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    // After the window of Epoch 2 closed, teachers offer for Epoch 3.
    await setDay(server, '2026-10-12');
    await useSession(page, 'karin');
    const ids = await withRpc(page, server, (rpc) => writeOfferings(rpc, 2, EPOCH2));
    await server.quiesce();

    // From the empty catalog of Epoch 3 to its copy card.
    await page.getByTestId('shell.nav.modules').click();
    await page.getByRole('button', { name: 'Epoche 3' }).click();
    await page.getByTestId('catalog.empty.copy').click();
    await expect(page).toHaveURL(/\/modules\/epochs\?epoch=/);
    await expect(page.getByTestId('epochs.form.title')).toHaveText('Epoche 3 bearbeiten');
    const copy = page.getByTestId('epochs.copy');
    await expect(copy.getByTestId('epochs.copy.source').locator('option')).toHaveText([
      `Epoche 2 · ${copyable.length} Angebote`,
    ]);
    await expect(copy.getByTestId('epochs.copy.go')).toHaveText(`${copyable.length} Angebote kopieren`);
    await shot('UJ-17.S30', 'Epochs');
    await copy.getByTestId('epochs.copy.go').click();
    await expect(copy.getByTestId('epochs.copy.status')).toHaveText(
      `${copyable.length} Angebote aus Epoche 2 als Entwürfe nach Epoche 3 kopiert.`,
    );
    const rows = page.getByTestId('epochs.row');
    await expect(rows.nth(2).getByTestId('epochs.row.offerings')).toHaveText(String(copyable.length));
    await expect(rows.nth(1).getByTestId('epochs.row.offerings')).toHaveText(String(copyable.length));

    // The catalog of Epoch 3: drafts only, with module, group, window and places, no enrolments.
    await page.getByTestId('epochs.toCatalog').click();
    await page.getByRole('button', { name: 'Epoche 3' }).click();
    await expect(page.getByTestId('catalog.count')).toHaveText(
      `${copyable.length} Angebote in Epoche 3 · 20 angezeigt`,
    );
    await page.getByTestId('catalog.more').click();
    const states = page.getByTestId('catalog.row.state');
    await expect(states).toHaveCount(copyable.length);
    await expect(states.filter({ hasText: 'Entwurf' })).toHaveCount(copyable.length);
    await expect(page.getByTestId('catalog.row.enrolled').filter({ hasText: 'noch keine' })).toHaveCount(
      copyable.length,
    );
    const geo = row(page, 'Geografie: Alpen · G2');
    await expect(geo.getByTestId('catalog.row.time')).toHaveText('Di 11:00–12:00');
    await expect(geo.getByTestId('catalog.row.teacher')).toHaveText('Petra Lang');
    await expect(row(page, 'Holzwerkstatt II').getByTestId('catalog.row.places')).toHaveText('6–12');
    await shot('UJ-17.S30', 'Catalog');

    // Lukas finds his drafts in Meine Module and one notice from Karin.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.getByTestId('shell.nav.modules').click();
    const holz = lukas
      .getByTestId('modules.card')
      .filter({ has: lukas.getByTestId('modules.card.title').getByText('Holzwerkstatt II', { exact: true }) });
    await expect(holz.getByTestId('modules.card.state')).toHaveText('Entwurf');
    await lukas.goto('/notifications');
    const entry = lukas
      .getByTestId('notifications.entry')
      .filter({ has: lukas.getByTestId('notifications.entry.what').getByText(/für dich kopiert/) });
    await expect(entry).toHaveCount(1);
    // Lukas teaches six of them (fixtures/catalog.ts).
    await expect(entry.getByTestId('notifications.entry.what')).toHaveText('6 Angebote aus Epoche 2 für dich kopiert.');
    await expect(entry.getByTestId('notifications.entry.by')).toHaveText(`${seed.people.karin.name} (Schulleitung)`);

    // A student sees none of the copies; the originals of Epoch 2 stay as they were.
    const student = seed.roster.students.find((x) => x.status === 'ACTIVE' && x.grade >= 9)!;
    const home = await newPage();
    await signIn(home, server, mail, student.email);
    const copies = await withRpc(page, server, async (rpc) => {
      const list = (epochId: string) =>
        firstValueFrom(
          rpc.transport.request(catalog, catalog.methods.listEpochOfferings, { epochId, applyScope: false }),
        );
      const epoch3 = (await list('')).epochs.find((e) => e.number === 3)!;
      return (await list(epoch3.id)).offerings.map((o) => o.id);
    });
    expect(copies).toHaveLength(copyable.length);
    expect(copies.filter((id) => ids.includes(id))).toEqual([]);
    const studentRpc = await rawRpc(home.request, server.url);
    try {
      for (const id of copies.slice(0, 3)) {
        const answer = await firstValueFrom(
          studentRpc.transport.request(catalog, catalog.methods.getOffering, { offeringId: id }),
        ).then(
          () => GrpcStatus.OK,
          (error: { code?: GrpcStatus }) => error.code,
        );
        expect(answer).toBe(GrpcStatus.NOT_FOUND);
      }
    } finally {
      studentRpc.close();
    }
  });

  test('the copy of a new epoch that is not saved yet: nothing copied; epochs without offerings are no source @UJ-17.E16', async ({
    page,
    server,
    shot,
  }) => {
    await setDay(server, '2026-10-06');
    await useSession(page, 'karin');
    await withRpc(page, server, (rpc) =>
      writeOfferings(rpc, 2, [
        { title: 'Töpfern', weekday: 2, first: 4, min: 6 },
        { title: 'Zeichnen', weekday: 2, first: 3 },
      ]),
    );
    await openEpochs(page);
    await edit(page, 3);
    // Only Epoch 2 has offerings: the only source.
    const copy = page.getByTestId('epochs.copy');
    await expect(copy.getByTestId('epochs.copy.source').locator('option')).toHaveText(['Epoche 2 · 2 Angebote']);

    // A new epoch, not saved yet.
    await page.getByTestId('epochs.add').click();
    await expect(page.getByTestId('epochs.form.title')).toHaveText(`Epoche ${epochs.length + 1} hinzufügen`);
    await copy.getByTestId('epochs.copy.go').click();
    await expect(copy.getByTestId('epochs.copy.status')).toHaveText('Zuerst die Epoche speichern, dann kopieren.');
    await shot('UJ-17.E16', 'Epochs');

    // Nothing copied: Epoch 2 keeps its two, the others have none.
    const rows = page.getByTestId('epochs.row');
    await expect(rows).toHaveCount(epochs.length);
    await expect(rows.getByTestId('epochs.row.offerings')).toHaveText(
      epochs.map((e) => (e.number === 2 ? '2' : 'noch keine')),
    );
  });
});

test.describe('UJ-17 a new epoch', () => {
  // The school year before the school admin adds its last epoch: four epochs.
  test.use({ withoutLastEpoch: true });

  test('Epoche 5 added: in the list with its dates, no offerings yet, Geplant; teachers can offer in it @UJ-17.S28 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await setDay(server, '2026-10-06');
    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.modules').click();
    await expect(page.getByTestId('catalog.epoch')).toHaveCount(4);
    await shot('UJ-17.S28', 'Catalog');
    await page.getByTestId('catalog.manageEpochs').click();
    await expect(page.getByTestId('epochs.count')).toHaveText(`Schuljahr ${seed.roster.schoolYear} · 4 Epochen`);

    const e5 = epoch(5);
    await page.getByTestId('epochs.add').click();
    // The form stands below the list: the page goes there, on a phone too.
    await expect(page.getByTestId('epochs.form.title')).toHaveText('Epoche 5 hinzufügen');
    await expect(page.getByTestId('epochs.form.title')).toBeFocused();
    await expect(page.getByTestId('epochs.form.title')).toBeInViewport();
    // *Bearbeiten* of a row goes there as well, and *Epoche hinzufügen* again.
    await edit(page, 3);
    await expect(page.getByTestId('epochs.form.title')).toBeFocused();
    await expect(page.getByTestId('epochs.form.title')).toBeInViewport();
    await page.getByTestId('epochs.add').click();
    await expect(page.getByTestId('epochs.form.title')).toHaveText('Epoche 5 hinzufügen');
    await page.getByTestId('epochs.start').fill(swissDay(e5.firstDay));
    await page.getByTestId('epochs.end').fill(swissDay(e5.lastDay));
    await page.getByTestId('epochs.enFrom').fill(swissDay(e5.enrolmentFirstDay));
    await page.getByTestId('epochs.enTo').fill(swissDay(e5.enrolmentLastDay));
    await page.getByTestId('epochs.enTime').fill('18:00');
    await page.getByTestId('epochs.clFrom').fill(swissDay(e5.closingFirstDay));
    await page.getByTestId('epochs.clTo').fill(swissDay(e5.closingLastDay));
    await page.getByTestId('epochs.save').click();
    await expect(page.getByTestId('epochs.status')).toHaveText('Gespeichert um 09:00.');

    await expect(page.getByTestId('epochs.count')).toHaveText(`Schuljahr ${seed.roster.schoolYear} · 5 Epochen`);
    const fifth = page.getByTestId('epochs.row').nth(4);
    await expect(fifth.getByTestId('epochs.row.name')).toHaveText('Epoche 5');
    await expect(fifth.getByTestId('epochs.row.range')).toHaveText(range(e5.firstDay, e5.lastDay));
    expect(range(e5.firstDay, e5.lastDay)).toBe('03.05.–02.07.2027');
    await expect(fifth.getByTestId('epochs.row.enrolment')).toHaveText(
      range(e5.enrolmentFirstDay, e5.enrolmentLastDay),
    );
    await expect(fifth.getByTestId('epochs.row.closing')).toHaveText(range(e5.closingFirstDay, e5.closingLastDay));
    await expect(fifth.getByTestId('epochs.row.offerings')).toHaveText('noch keine');
    await expect(fifth.getByTestId('epochs.row.state')).toHaveText('Geplant');
    await shot('UJ-17.S28', 'Epochs');

    // The catalog has it; a teacher can pick it when offering a module.
    await page.getByTestId('epochs.toCatalog').click();
    await expect(page.getByTestId('catalog.epoch')).toHaveCount(5);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.getByTestId('shell.nav.modules').click();
    await lukas
      .getByTestId('modules.card')
      .filter({ has: lukas.getByTestId('modules.card.title').getByText('Holzwerkstatt III', { exact: true }) })
      .getByTestId('modules.card.offer')
      .click();
    await expect(lukas.getByTestId('offeringEdit.epoch').locator('option')).toContainText([
      'Epoche 5 · 03.05.–02.07.2027',
    ]);
  });
});

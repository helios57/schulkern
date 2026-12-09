import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { ModuleKind, ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-14: a teacher offers a module for an epoch, changes the draft and releases it (slice 2A.4,
// feature epochs, boards Modules and OfferingEdit). Lukas uses the session the setup project signed
// in for real (useSession). The day is the one of the journey's preconditions, 2026-10-06: the
// Epoch 2 enrolment window is open, so the cards offer for Epoch 2. The project alone-epochs runs
// these tests with SCHULKERN_FEATURES=epochs.

const epoch2 = seed.epochs.find((e) => e.number === 2)!;
const swissDay = (iso: string) => iso.split('-').reverse().join('.');
/** The weekly grid of the seed: a day's windows by position. */
const windowsOf = (weekday: number) => seed.lists.timeWindows.filter((w) => w.weekday === weekday && !w.label);
const slot = (day: string, weekday: number, position: number) => {
  const w = windowsOf(weekday)[position - 1]!;
  return `${day} ${w.start}–${w.end}`;
};

/** Sets the server's clock to the journey's day (summer time until 25.10.2026). */
async function onTheJourneysDay(server: Server): Promise<void> {
  await server.clock.set('2026-10-06T09:00:00+02:00');
  await server.quiesce();
}

async function openModules(page: Page): Promise<void> {
  await useSession(page, 'lukas');
  await page.getByTestId('shell.nav.modules').click();
  await expect(page).toHaveURL('/modules');
}

const card = (page: Page, title: string) => page.getByTestId('modules.card').filter({ hasText: title });

test.describe('UJ-14 offerings', () => {
  test('a draft changes its time, room and places; nobody is notified; after the release the same form opens @UJ-14.S15', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    // The preconditions: the school admin added the room Atelier (UJ-17.S50), Lukas wrote Werkstatt:
    // Velo flicken (UJ-14.S1).
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    try {
      const settings = SettingsServiceDefinition;
      const opened = await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {}));
      await firstValueFrom(
        admin.transport.request(settings, settings.methods.saveSchoolSettings, {
          idempotencyKey: crypto.randomUUID(),
          expectedVersion: opened.settings!.version,
          section: {
            $case: 'rooms',
            rooms: { rooms: [...opened.settings!.rooms, { id: '', name: 'Atelier', siteId: '', inUse: false }] },
          },
        }),
      );
    } finally {
      admin.close();
    }
    await openModules(page);
    const own = await rawRpc(page.request, server.url);
    try {
      const technik = seed.lists.subjects.find((s) => s.name === 'Technik')!;
      const subjects = (
        await firstValueFrom(
          own.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
        )
      ).settings!.subjects;
      await firstValueFrom(
        own.transport.request(ModuleServiceDefinition, ModuleServiceDefinition.methods.createModule, {
          idempotencyKey: crypto.randomUUID(),
          fields: {
            title: 'Werkstatt: Velo flicken',
            subjectId: subjects.find((s) => s.name === technik.name)!.id,
            kind: ModuleKind.MODULE_KIND_GUIDED,
            workloadTenths: 10,
            description: 'Platten flicken, Bremsen und Schaltung einstellen.',
          },
        }),
      );
    } finally {
      own.close();
    }

    // UJ-14.S6's draft: Mon 14:45 (W5), Werkraum, at most 8.
    await page.reload();
    const velo = card(page, 'Werkstatt: Velo flicken');
    await expect(velo.getByTestId('modules.card.offer')).toHaveText('Für Epoche 2 anbieten');
    await velo.getByTestId('modules.card.offer').click();
    await expect(page).toHaveURL(/\/modules\/[0-9a-f-]{36}\/offer$/);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Für Epoche anbieten');
    await expect(page.getByTestId('offeringEdit.epoch').locator('option:checked')).toHaveText(
      `Epoche 2 · ${swissDay(epoch2.firstDay).slice(0, 6)}–${swissDay(epoch2.lastDay)}`,
    );
    await page.getByTestId('offeringEdit.cell.1.5').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText(slot('Mo', 1, 5));
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Werkraum' });
    await page.getByTestId('offeringEdit.max').fill('8');
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText(
      'Als Entwurf gespeichert. Nur die Lehrperson und das Büro sehen ihn.',
    );
    await expect(page).toHaveURL(/\/offer\?offering=[0-9a-f-]{36}$/);
    await server.quiesce();
    const before = await mail.recipients();

    // The draft on Meine Module; Zeit, Raum oder Plätze ändern opens the form with its values.
    await page.getByTestId('offeringEdit.back').click();
    await expect(velo.getByTestId('modules.card.state')).toHaveText('Entwurf');
    await expect(velo.getByTestId('modules.card.time')).toHaveText(slot('Mo', 1, 5));
    await expect(velo.getByTestId('modules.card.place')).toHaveText('Werkraum · höchstens 8');
    await shot('UJ-14.S15', 'Modules');
    await velo.getByTestId('modules.card.change').click();
    await expect(page.getByTestId('offeringEdit.cell.selected')).toHaveAttribute(
      'aria-label',
      `Gewählt: ${slot('Mo', 1, 5)}`,
    );
    await expect(page.getByTestId('offeringEdit.max')).toHaveValue('8');

    // Thu W5, Atelier, at most 6.
    await page.getByTestId('offeringEdit.cell.4.5').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText(slot('Do', 4, 5));
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Atelier' });
    await page.getByTestId('offeringEdit.max').fill('6');
    await shot('UJ-14.S15', 'OfferingEdit');
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText(
      'Als Entwurf gespeichert. Nur die Lehrperson und das Büro sehen ihn.',
    );

    // The draft shows the new time, room and places; nobody is notified.
    await page.getByTestId('offeringEdit.back').click();
    await expect(velo.getByTestId('modules.card.state')).toHaveText('Entwurf');
    await expect(velo.getByTestId('modules.card.time')).toHaveText(slot('Do', 4, 5));
    await expect(velo.getByTestId('modules.card.place')).toHaveText('Atelier · höchstens 6');
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);

    // After a release, Angebot noch einmal ändern opens the same form with these values.
    await velo.getByTestId('modules.card.change').click();
    await page.getByTestId('offeringEdit.release').click();
    const done = page.getByTestId('offeringEdit.released');
    await expect(done).toContainText('Schülerinnen und Schüler können sich einschreiben.');
    await expect(done.getByTestId('offeringEdit.released.time')).toHaveText(slot('Do', 4, 5));
    await expect(done.getByTestId('offeringEdit.released.room')).toHaveText('Atelier');
    await expect(done.getByTestId('offeringEdit.released.seats')).toHaveText('höchstens 6');
    await expect(done.getByTestId('offeringEdit.released.window')).toHaveText(
      `offen bis ${swissDay(epoch2.enrolmentLastDay)}, ${epoch2.enrolmentClosesAt}`,
    );
    await shot('UJ-14.S15', 'OfferingEdit');
    await page.getByTestId('offeringEdit.reopen').click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Angebot ändern');
    await expect(page.getByTestId('offeringEdit.cell.selected')).toHaveAttribute(
      'aria-label',
      `Gewählt: ${slot('Do', 4, 5)}`,
    );
    await expect(page.getByTestId('offeringEdit.room').locator('option:checked')).toHaveText('Atelier');
    await expect(page.getByTestId('offeringEdit.max')).toHaveValue('6');
    await expect(page.getByTestId('offeringEdit.saveChange')).toBeVisible();
    await page.getByTestId('offeringEdit.back').click();
    await expect(velo.getByTestId('modules.card.state')).toHaveText('Freigegeben');
    await expect(velo.getByTestId('modules.card.change')).toHaveText('Angebot noch einmal ändern');
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
  });

  test('Freigeben without a time window and without Ohne feste Zeit: the hint, nothing saved @UJ-14.E5', async ({
    page,
    server,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openModules(page);
    const holz = card(page, 'Holzwerkstatt III');
    await holz.getByTestId('modules.card.offer').click();
    await expect(page.getByTestId('offeringEdit.noFixedTime')).not.toBeChecked();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText('Noch kein Zeitfenster gewählt');
    await page.getByTestId('offeringEdit.release').click();
    await expect(page.getByTestId('offeringEdit.timeError')).toHaveText(
      'Tippe auf ein Zeitfenster oder wähle «Ohne feste Zeit».',
    );
    await expect(page).toHaveURL(/\/offer$/);
    await expect(page.getByTestId('offeringEdit.released')).toHaveCount(0);
    await shot('UJ-14.E5', 'OfferingEdit');

    // Nothing saved: the card still has no offering.
    await page.getByTestId('offeringEdit.back').click();
    await expect(holz.getByTestId('modules.card.state')).toHaveText('Noch nicht angeboten');
    await expect(holz.getByTestId('modules.card.offer')).toHaveText('Für Epoche 2 anbieten');
  });

  test('an offering over two windows: the selection spans both, the fixed block cannot be picked @UJ-14.S8', async ({
    page,
    server,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openModules(page);
    await card(page, 'Holzwerkstatt III').getByTestId('modules.card.offer').click();
    const epoch3 = seed.epochs.find((e) => e.number === 3)!;
    await page
      .getByTestId('offeringEdit.epoch')
      .selectOption({ label: `Epoche 3 · ${swissDay(epoch3.firstDay).slice(0, 6)}–${swissDay(epoch3.lastDay)}` });
    await page.getByTestId('offeringEdit.len.2').click();
    await expect(page.getByTestId('offeringEdit.len.2')).toHaveAttribute('aria-pressed', 'true');
    const span = (day: string, weekday: number, first: number, last: number) =>
      `${day} ${windowsOf(weekday)[first - 1]!.start}–${windowsOf(weekday)[last - 1]!.end}`;
    const selected = page.getByTestId('offeringEdit.cell.selected');

    // Thu 13:30 (W4): the selection spans W4 and W5.
    await page.getByTestId('offeringEdit.cell.4.4').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText(span('Do', 4, 4, 5));
    expect(span('Do', 4, 4, 5)).toBe('Do 13:30–15:45');
    await expect(selected).toHaveCount(2);

    // Tapping the last window of a day selects the last two.
    await page.getByTestId('offeringEdit.cell.1.1').click();
    await expect(selected).toHaveCount(2);
    await page.getByTestId('offeringEdit.cell.4.5').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText('Do 13:30–15:45');
    await expect(selected).toHaveCount(2);

    // Wed: only the two morning windows; the fixed block Coaching has its label and no button.
    await page.getByTestId('offeringEdit.cell.3.2').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText(span('Mi', 3, 1, 2));
    await expect(selected).toHaveCount(2);
    await expect(page.getByTestId('offeringEdit.grid')).toContainText('Coaching');
    await expect(page.getByTestId('offeringEdit.cell.3.3')).toHaveCount(0);
    await expect(page.getByTestId('offeringEdit.cell.5.3')).toHaveCount(0);
    await shot('UJ-14.S8', 'OfferingEdit');
  });

  test('Mindestens 12 and Höchstens 8: a field error, neither draft nor release saved @UJ-14.E9', async ({
    page,
    server,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await openModules(page);
    const holz = card(page, 'Holzwerkstatt III');
    await holz.getByTestId('modules.card.offer').click();
    await page.getByTestId('offeringEdit.cell.1.5').click();
    await page.getByTestId('offeringEdit.min').fill('12');
    await page.getByTestId('offeringEdit.max').fill('8');
    const error = '«Mindestens» darf nicht grösser sein als «Höchstens».';
    await page.getByTestId('offeringEdit.release').click();
    await expect(page.getByTestId('offeringEdit.minMaxError')).toHaveText(error);
    await expect(page.getByTestId('offeringEdit.released')).toHaveCount(0);
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page.getByTestId('offeringEdit.minMaxError')).toHaveText(error);
    await expect(page).toHaveURL(/\/offer$/);
    await shot('UJ-14.E9', 'OfferingEdit');

    // Nothing saved: the card still has no offering.
    await page.getByTestId('offeringEdit.back').click();
    await expect(holz.getByTestId('modules.card.state')).toHaveText('Noch nicht angeboten');
  });
});

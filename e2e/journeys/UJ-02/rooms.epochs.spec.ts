import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind, ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields, OfferingStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-02.E7: a room another released offering has at that time is a warning on release (slice 2A.8,
// feature epochs, board OfferingEdit; REQ-CUST-ACAD-017). Simon Hunziker signs in for real and
// releases Robotik-Labor in Zimmer 5 on Tue W4 through a raw client; Lukas uses the session the setup
// project signed in (useSession). The day is 2026-10-06: the form offers for Epoch 2.

const catalog = CatalogServiceDefinition;
const modules = ModuleServiceDefinition;

test.describe('UJ-02 booked rooms', () => {
  test('releasing in Zimmer 5 on Tue W4, where Robotik-Labor is: the warning, another room, a draft, the reason @UJ-02.E7', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set('2026-10-06T09:00:00+02:00');
    await server.quiesce();

    // The precondition: Simon's Robotik-Labor, released for Epoch 2 on Tue W4 in Zimmer 5, max 8.
    const simon = seed.roster.staff.find((x) => x.name === 'Simon Hunziker')!;
    const other = await newPage();
    await signIn(other, server, mail, simon.email);
    const rpc = await rawRpc(other.request, server.url);
    try {
      const settings = (
        await firstValueFrom(
          rpc.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
        )
      ).settings!;
      const module = (
        await firstValueFrom(
          rpc.transport.request(modules, modules.methods.createModule, {
            idempotencyKey: crypto.randomUUID(),
            fields: {
              title: 'Robotik-Labor',
              subjectId: settings.subjects.find((x) => x.name === 'Technik')!.id,
              kind: ModuleKind.MODULE_KIND_GUIDED,
              workloadTenths: 10,
              description: 'Roboter bauen und programmieren.',
              completionCriteria: '',
              learningGoals: [],
              additionalInfo: '',
              typeLabel: '',
              typeBuiltin: false,
              code: '',
            },
          }),
        )
      ).module!;
      const epochs = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      const created = await firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.createOffering, {
          idempotencyKey: crypto.randomUUID(),
          moduleId: module.id,
          fields: OfferingFields.fromPartial({
            epochId: epochs.epochs.find((e) => e.number === 2)!.id,
            weekday: 2,
            firstWindow: 4,
            lastWindow: 4,
            roomId: settings.rooms.find((r) => r.name === 'Zimmer 5')!.id,
            maxParticipants: 8,
          }),
          teacherId: '',
        }),
      );
      const released = await firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.releaseOffering, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: created.offering!.id,
          overrideReason: '',
        }),
      );
      expect(released.offering!.status).toBe(OfferingStatus.OFFERING_STATUS_RELEASED);
    } finally {
      rpc.close();
    }

    // Lukas offers Holzwerkstatt III on Tue W4 in Zimmer 5 and releases it: the warning.
    await useSession(page, 'lukas');
    await page.getByTestId('shell.nav.modules').click();
    await page
      .getByTestId('modules.card')
      .filter({ has: page.getByTestId('modules.card.title').getByText('Holzwerkstatt III', { exact: true }) })
      .getByTestId('modules.card.offer')
      .click();
    await page.getByTestId('offeringEdit.cell.2.4').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText('Di 13:30–14:30');
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Zimmer 5' });
    await page.getByTestId('offeringEdit.release').click();
    const warn = page.getByTestId('offeringEdit.warn');
    const text = 'Der Raum «Zimmer 5» ist dann durch «Robotik-Labor» belegt.';
    await expect(warn.getByTestId('offeringEdit.warn.text')).toHaveText(text);
    await expect(page.getByTestId('offeringEdit.release')).toHaveText('Trotzdem freigeben');
    await expect(page.getByTestId('offeringEdit.released')).toHaveCount(0);
    await shot('UJ-02.E7', 'OfferingEdit');

    // He picks another room: the warning no longer applies.
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Zimmer 4' });
    await expect(warn).toHaveCount(0);
    await expect(page.getByTestId('offeringEdit.release')).toHaveText('Freigeben');

    // Back in Zimmer 5: saving as a draft always works, without a reason.
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Zimmer 5' });
    await page.getByTestId('offeringEdit.release').click();
    await expect(warn.getByTestId('offeringEdit.warn.text')).toHaveText(text);
    await page.getByTestId('offeringEdit.release').click();
    await expect(warn.getByRole('alert')).toHaveText('Ohne Begründung wird nicht freigegeben.');
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText(
      'Als Entwurf gespeichert. Nur die Lehrperson, das Sekretariat und die Schulleitung sehen ihn.',
    );

    // With a reason it is released in Zimmer 5 with the badge.
    await page.getByTestId('offeringEdit.reason').fill('Robotik nur in der ersten Hälfte');
    await page.getByTestId('offeringEdit.release').click();
    const done = page.getByTestId('offeringEdit.released');
    await expect(done).toContainText('Schülerinnen und Schüler können sich einschreiben.');
    await expect(done.getByTestId('offeringEdit.released.override')).toHaveText('Ausnahme');
    await expect(done.getByTestId('offeringEdit.released.room')).toHaveText('Zimmer 5');
    await shot('UJ-02.E7', 'OfferingEdit');

    // One audit row with the reason, marked as an override.
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    try {
      const trail = await firstValueFrom(
        admin.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
          from: undefined,
          to: undefined,
          actorUserId: '',
          actions: ['OFFERING_RELEASED'],
          overridesOnly: true,
          pageToken: '',
          limit: 0,
        }),
      );
      expect(trail.entries).toHaveLength(1);
      expect(trail.entries[0]).toMatchObject({
        actorName: seed.people.lukas.name,
        after: 'Holzwerkstatt III',
        reason: 'Robotik nur in der ersten Hälfte',
        override: true,
      });
    } finally {
      admin.close();
    }
  });
});

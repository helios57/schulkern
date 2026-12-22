import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import { chooseEpoch } from '../../fixtures/module-list';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: the colour of a subject (slice 2A.11, feature epochs; boards SettingsSchool and Modules;
// REQ-CUST-ACAD-036). Karin (UP-09) and Lukas (UP-04) use the sessions the setup project signed in for
// real (useSession); Andrea is the secretary (UP-12). The subjects and the 16 modules are the seed.

const settings = SettingsServiceDefinition;
const moduleOf = (subject: string) => seed.modules.find((m) => m.subject === subject)!;

test.describe('UJ-17 subject colours', () => {
  test('Werken and Technik orange, Mathematik blue, Deutsch none: audited, nobody told, live for the teacher @UJ-17.S63', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    // UP-04 has Alle Module der Schule open in a second browser.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.getByTestId('shell.nav.modules').click();
    await teacher.getByTestId('modules.view.all').click();
    await chooseEpoch(teacher, 'all');
    await expect(teacher.getByRole('heading', { level: 1 })).toHaveText('Alle Module der Schule');
    const row = (title: string) =>
      teacher
        .getByTestId('modules.row')
        .filter({ has: teacher.getByTestId('modules.row.title').getByText(title, { exact: true }) });
    const holz = 'Holzwerkstatt II';
    const mathe = moduleOf('Mathematik').title;
    const deutsch = moduleOf('Deutsch').title;
    await expect(row(holz)).toHaveCount(1);
    await expect(row(holz).getByTestId('modules.row.subject')).not.toHaveAttribute('data-colour', /.+/);

    // UP-09 gives the colours from the palette of 12; no colour value is typed in.
    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.settings').click();
    await expect(page).toHaveURL('/settings');
    const card = page.getByTestId('settings.subjects');
    const item = (name: string) =>
      card.getByTestId('settings.subjects.item').filter({ has: page.getByText(name, { exact: true }) });
    const pick = item('Werken').getByTestId('settings.subjects.item.colour');
    await expect(pick.locator('option')).toHaveCount(13);
    await expect(pick.locator('option')).toHaveText([
      'Keine Farbe',
      'Rot',
      'Orange',
      'Gelb',
      'Limette',
      'Grün',
      'Türkis',
      'Hellblau',
      'Blau',
      'Violett',
      'Purpur',
      'Pink',
      'Braun',
    ]);
    await shot('UJ-17.S63', 'SettingsSchool');
    for (const [name, colour, n] of [
      ['Werken', 'Orange', '2'],
      ['Mathematik', 'Blau', '8'],
      ['Technik', 'Orange', '2'],
    ] as const) {
      await item(name).getByTestId('settings.subjects.item.colour').selectOption({ label: colour });
      await expect(item(name).getByTestId('settings.subjects.item.name')).toHaveAttribute('data-colour', n);
    }
    await expect(item('Deutsch').getByTestId('settings.subjects.item.name')).not.toHaveAttribute('data-colour', /.+/);
    await expect(card.getByTestId('settings.subjects.item.colour').nth(0)).toBeVisible();
    await shot('UJ-17.S63', 'SettingsSchool');

    // Live in UP-04's list, without a reload: orange, orange, blue, none.
    const colourOfRow = (title: string) => row(title).getByTestId('modules.row.subject');
    await expect(colourOfRow(holz)).toHaveAttribute('data-colour', '2');
    await expect(colourOfRow(mathe)).toHaveAttribute('data-colour', '8');
    await expect(colourOfRow(moduleOf('Werken').title)).toHaveAttribute('data-colour', '2');
    await expect(colourOfRow(deutsch)).not.toHaveAttribute('data-colour', /.+/);
    await shot('UJ-17.S63', 'Modules', teacher);

    // One audit row each (three), nobody is notified.
    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    const rows = page.getByTestId('people.dashboard.audit.row');
    await expect(rows.getByTestId('people.dashboard.audit.what')).toHaveText([
      'Fach Technik: Farbe Keine Farbe → Orange',
      'Fach Mathematik: Farbe Keine Farbe → Blau',
      'Fach Werken: Farbe Keine Farbe → Orange',
    ]);
    await server.quiesce();
    for (const person of [seed.people.lukas, seed.people.andrea, seed.people.mirjam, seed.people.karin]) {
      expect(await mail.to(person.email)).toHaveLength(0);
    }
    await expect(teacher.getByTestId('shell.bell.count')).toHaveCount(0);
  });

  test('the colour 13 is INVALID_ARGUMENT; the secretary and the teacher are PERMISSION_DENIED; nothing changes @UJ-17.E31', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    const code = (call: Promise<unknown>) =>
      call.then(
        () => GrpcStatus.OK,
        (error: { code?: GrpcStatus }) => error.code,
      );
    const secretary = await newPage();
    const teacher = await newPage();
    await useSession(page, 'karin');
    await useSession(secretary, 'andrea');
    await useSession(teacher, 'lukas');

    const admin = await rawRpc(page.request, server.url);
    const office = await rawRpc(secretary.request, server.url);
    const staff = await rawRpc(teacher.request, server.url);
    try {
      const read = async () =>
        (await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {}))).settings!;
      const before = await read();
      const werken = before.subjects.find((s) => s.name === 'Werken')!;
      const call = (rpc: typeof admin, colour: number) =>
        firstValueFrom(
          rpc.transport.request(settings, settings.methods.setSubjectColour, {
            idempotencyKey: crypto.randomUUID(),
            expectedVersion: before.version,
            subjectId: werken.id,
            colour,
          }),
        );
      expect(await code(call(admin, 13))).toBe(GrpcStatus.INVALID_ARGUMENT);
      expect(await code(call(office, 3))).toBe(GrpcStatus.PERMISSION_DENIED);
      expect(await code(call(staff, 3))).toBe(GrpcStatus.PERMISSION_DENIED);

      // No subject changed, and no version was counted.
      const after = await read();
      expect(after.version).toBe(before.version);
      expect(after.subjects.map((s) => s.colour)).toEqual(before.subjects.map(() => 0));
    } finally {
      admin.close();
      office.close();
      staff.close();
    }

    // The settings page still shows no colour.
    await page.getByTestId('shell.nav.settings').click();
    await expect(page).toHaveURL('/settings');
    await expect(page.getByTestId('settings.subjects.item.name').first()).not.toHaveAttribute('data-colour', /.+/);
    await shot('UJ-17.E31', 'SettingsSchool');
  });
});

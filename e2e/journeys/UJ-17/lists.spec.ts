import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17: the lists of the school settings (slice 1B.2, board SettingsSchool): rooms, subjects with
// their code prefix, and sites with the classes and rooms on each, which the people list filters by.
// Staff use the sessions the setup project signed in for real (useSession); the lists are seed v3
// (backend/internal/seed/lists.go); the school has no site yet.

const lists = seed.lists;
const karin = seed.people.karin;
const byName = new Intl.Collator('de');

async function openSettings(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.settings').click();
  await expect(page).toHaveURL('/settings');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Einstellungen');
}

/** The entries of the audit trail on the school admin's dashboard, newest first: the seed has none, so
 * they are exactly the slice's own. */
async function newestAudit(page: Page, what: string[]): Promise<void> {
  await page.getByTestId('shell.nav.overview').click();
  await expect(page).toHaveURL('/overview');
  const rows = page.getByTestId('people.dashboard.audit.row');
  await expect(rows.getByTestId('people.dashboard.audit.what')).toHaveText(what);
  await expect(rows.getByTestId('people.dashboard.audit.who')).toHaveText(what.map(() => karin.name));
}

/** Nobody is told of a list change: no email to anyone of the school, once every job ran. */
async function nobodyMailed(server: { quiesce(): Promise<void> }, mail: { to(a: string): Promise<unknown[]> }) {
  await server.quiesce();
  for (const person of [seed.people.lukas, seed.people.andrea, seed.people.mirjam, karin]) {
    expect(await mail.to(person.email)).toHaveLength(0);
  }
}

test.describe('UJ-17 the lists of the settings', () => {
  test('rooms: add, rename, remove an unused one, a duplicate is refused at its field @UJ-17.S50', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openSettings(page);
    const card = page.getByTestId('settings.rooms');
    await expect(card.getByTestId('settings.rooms.item')).toHaveText(lists.rooms);
    await shot('UJ-17.S50', 'SettingsSchool');

    await card.getByTestId('settings.rooms.edit').click();
    const rows = card.getByTestId('settings.room');
    await expect(rows).toHaveCount(lists.rooms.length);
    const zimmer5 = rows.nth(lists.rooms.indexOf('Zimmer 5'));
    await expect(zimmer5.getByTestId('settings.room.name')).toHaveValue('Zimmer 5');
    await zimmer5.getByTestId('settings.room.name').fill('Zimmer 5 (Labor)');
    await card.getByRole('button', { name: 'Zimmer 9 entfernen' }).click();
    await expect(rows).toHaveCount(lists.rooms.length - 1);
    await card.getByTestId('settings.rooms.add').click();
    await expect(rows).toHaveCount(lists.rooms.length);
    await rows.last().getByTestId('settings.room.name').fill('Atelier');
    // Atelier once more: refused next to the field, nothing saved.
    await card.getByTestId('settings.rooms.add').click();
    await expect(rows).toHaveCount(lists.rooms.length + 1);
    const duplicate = rows.last().getByTestId('settings.room.name');
    await duplicate.fill('Atelier');
    await expect(duplicate).toHaveAccessibleDescription('Diesen Raum gibt es schon.');
    await expect(duplicate).toHaveAttribute('aria-invalid', 'true');
    await card.getByTestId('settings.rooms.save').click();
    await expect(card.getByTestId('settings.rooms.save')).toBeVisible();
    await shot('UJ-17.S50', 'SettingsSchool');

    await rows.last().getByTestId('settings.room.remove').click();
    await expect(rows).toHaveCount(lists.rooms.length);
    await card.getByTestId('settings.rooms.save').click();
    await expect(card.getByTestId('settings.rooms.saved')).toHaveText('Gespeichert um 08:00');
    const expected = [
      ...lists.rooms.filter((r) => r !== 'Zimmer 9' && r !== 'Zimmer 5'),
      'Atelier',
      'Zimmer 5 (Labor)',
    ].sort(byName.compare);
    await expect(card.getByTestId('settings.rooms.item')).toHaveText(expected);
    await shot('UJ-17.S50', 'SettingsSchool');

    // One audit row per change; nobody is notified.
    await newestAudit(page, [
      'Raum hinzugefügt: Atelier',
      'Raum umbenannt: Zimmer 5 → Zimmer 5 (Labor)',
      'Raum entfernt: Zimmer 9',
    ]);
    await nobodyMailed(server, mail);
  });

  test('subjects: a new one with its proposed prefix, a rename; a taken prefix is refused @UJ-17.S51', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openSettings(page);
    const card = page.getByTestId('settings.subjects');
    const items = card.getByTestId('settings.subjects.item');
    await expect(items.getByTestId('settings.subjects.item.name')).toHaveText(lists.subjects.map((x) => x.name));
    await expect(items.getByTestId('settings.subjects.item.prefix')).toHaveText(lists.subjects.map((x) => x.prefix));

    await card.getByTestId('settings.subjects.edit').click();
    const rows = card.getByTestId('settings.subject');
    // A saved prefix cannot be changed.
    await expect(rows.first().getByTestId('settings.subject.prefix')).not.toBeEditable();
    const nat = rows.nth(lists.subjects.findIndex((x) => x.name === 'Naturlehre'));
    await nat.getByTestId('settings.subject.name').fill('Natur und Technik');
    await expect(nat.getByTestId('settings.subject.prefix')).toHaveValue('NAT');
    // Robotik: the prefix is proposed from the name.
    await card.getByTestId('settings.subjects.add').click();
    await expect(rows).toHaveCount(lists.subjects.length + 1);
    await rows.last().getByTestId('settings.subject.name').fill('Robotik');
    await expect(rows.last().getByTestId('settings.subject.prefix')).toHaveValue('ROB');
    await expect(rows.last().getByTestId('settings.subject.prefix')).toBeEditable();
    // Musik with MAT, which Mathematik has: refused next to the field.
    await card.getByTestId('settings.subjects.add').click();
    await expect(rows).toHaveCount(lists.subjects.length + 2);
    await rows.last().getByTestId('settings.subject.name').fill('Musik');
    await expect(rows.last().getByTestId('settings.subject.prefix')).toHaveValue('MUS');
    await rows.last().getByTestId('settings.subject.prefix').fill('MAT');
    await expect(rows.last().getByTestId('settings.subject.prefix')).toHaveAccessibleDescription(
      'Dieses Kürzel ist schon vergeben.',
    );
    await card.getByTestId('settings.subjects.save').click();
    await expect(card.getByTestId('settings.subjects.save')).toBeVisible();
    await shot('UJ-17.S51', 'SettingsSchool');

    await rows.last().getByTestId('settings.subject.remove').click();
    await expect(rows).toHaveCount(lists.subjects.length + 1);
    await card.getByTestId('settings.subjects.save').click();
    await expect(card.getByTestId('settings.subjects.saved')).toHaveText('Gespeichert um 08:00');
    const expected = [
      ...lists.subjects.map((x) => (x.name === 'Naturlehre' ? { name: 'Natur und Technik', prefix: 'NAT' } : x)),
      { name: 'Robotik', prefix: 'ROB' },
    ].sort((a, b) => byName.compare(a.name, b.name));
    await expect(items.getByTestId('settings.subjects.item.name')).toHaveText(expected.map((x) => x.name));
    await expect(items.getByTestId('settings.subjects.item.prefix')).toHaveText(expected.map((x) => x.prefix));
    await shot('UJ-17.S51', 'SettingsSchool');

    // One audit row per change; nobody is notified.
    await newestAudit(page, [
      'Fach hinzugefügt: Robotik (ROB)',
      'Fach umbenannt: Naturlehre (NAT) → Natur und Technik (NAT)',
    ]);
    await nobodyMailed(server, mail);
  });

  test('sites: two sites, a class and a room on Pavillon, the people list filters by site @UJ-17.S62', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const basis = seed.roster.students
      .filter((s) => s.class === 'Basisstufe')
      .sort((a, b) => byName.compare(a.lastName, b.lastName) || byName.compare(a.firstName, b.firstName));
    expect(basis.length).toBeGreaterThan(0);
    expect(basis.length).toBeLessThanOrEqual(10);

    // With a single site the lists show nothing about sites.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/people');
    await expect(andrea.getByTestId('people.list.class')).toBeVisible();
    await expect(andrea.getByTestId('people.list.site')).toHaveCount(0);

    await useSession(page, 'karin');
    await openSettings(page);
    const card = page.getByTestId('settings.sites');
    await expect(card.getByTestId('settings.sites.single')).toHaveText(
      'Die Schule hat einen Standort: Listen zeigen keine Standorte.',
    );
    await card.getByTestId('settings.sites.edit').click();
    await expect(card.getByTestId('settings.sites.classes')).toHaveCount(0);
    for (const [i, name] of ['Hauptgebäude', 'Pavillon'].entries()) {
      await card.getByTestId('settings.sites.add').click();
      await expect(card.getByTestId('settings.site')).toHaveCount(i + 1);
      await card.getByTestId('settings.site').last().getByTestId('settings.site.name').fill(name);
    }
    await shot('UJ-17.S62', 'SettingsSchool');
    await card.getByTestId('settings.sites.save').click();
    await expect(card.getByTestId('settings.sites.saved')).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.sites.item')).toHaveText(['Hauptgebäude', 'Pavillon']);
    // Every existing class and room starts at Hauptgebäude.
    const classNames = seed.roster.classes.map((c) => c.name).sort(byName.compare);
    await expect(card.getByTestId('settings.sites.class.name')).toHaveText(classNames);
    await expect(card.getByTestId('settings.sites.class.value')).toHaveText(classNames.map(() => 'Hauptgebäude'));
    await expect(card.getByTestId('settings.sites.room.name')).toHaveText(lists.rooms);
    await expect(card.getByTestId('settings.sites.room.value')).toHaveText(lists.rooms.map(() => 'Hauptgebäude'));

    // Basisstufe and the Werkraum go to Pavillon.
    await card.getByTestId('settings.sites.edit').click();
    await card
      .getByTestId('settings.sites.class')
      .filter({ hasText: 'Basisstufe' })
      .getByTestId('settings.sites.class.site')
      .selectOption({ label: 'Pavillon' });
    await card
      .getByTestId('settings.sites.room')
      .filter({ hasText: 'Werkraum' })
      .getByTestId('settings.sites.room.site')
      .selectOption({ label: 'Pavillon' });
    await shot('UJ-17.S62', 'SettingsSchool');
    await card.getByTestId('settings.sites.save').click();
    await expect(card.getByTestId('settings.sites.saved')).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.sites.class.value')).toHaveText(
      classNames.map((c) => (c === 'Basisstufe' ? 'Pavillon' : 'Hauptgebäude')),
    );
    await expect(card.getByTestId('settings.sites.room.value')).toHaveText(
      lists.rooms.map((r) => (r === 'Werkraum' ? 'Pavillon' : 'Hauptgebäude')),
    );

    // The secretary filters the people list by Pavillon: only the students of Basisstufe.
    await andrea.reload();
    const site = andrea.getByTestId('people.list.site');
    await expect(site.locator('option')).toHaveText(['Alle Standorte', 'Hauptgebäude', 'Pavillon']);
    await site.selectOption({ label: 'Pavillon' });
    const list = andrea.getByTestId('people.list.row');
    await expect(andrea.getByTestId('people.list.count')).toHaveText(`${basis.length} Treffer`);
    await expect(list.getByTestId('people.list.name').locator('.sk-pp-name-main')).toHaveText(basis.map((s) => s.name));
    await expect(list.getByTestId('people.list.c2')).toHaveText(basis.map(() => 'Basisstufe'));
    await shot('UJ-17.S62', 'People', andrea);

    // One audit row per change; nobody is notified.
    await newestAudit(page, [
      'Raum Werkraum: Standort Hauptgebäude → Pavillon',
      'Klasse Basisstufe: Standort Hauptgebäude → Pavillon',
      'Standort hinzugefügt: Pavillon',
      'Standort hinzugefügt: Hauptgebäude',
    ]);
    await nobodyMailed(server, mail);
  });
});

import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17: the office's people and dashboard (slice 1A.1). The school admin and the secretary use the
// sessions the setup project signed in for real (useSession); the roster is seed v2 (backend/internal/seed).

const roster = seed.roster;
const byName = new Intl.Collator('de');
/** The roster's students as the list sorts them: by last name, then first name. */
const sortedStudents = [...roster.students].sort(
  (a, b) => byName.compare(a.lastName, b.lastName) || byName.compare(a.firstName, b.firstName),
);
const lastName = (name: string) => name.split(' ').slice(-1)[0]!;
const sortedNames = (names: string[]) =>
  [...names].sort((a, b) => byName.compare(lastName(a), lastName(b)) || byName.compare(a, b));
const staffCount = roster.staff.length;

/** dd.MM.yyyy of an ISO day ("2012-03-14" → "14.03.2012"). */
const swissDay = (iso: string) => iso.split('-').reverse().join('.');
/** dd.MM.yyyy of an instant in Zurich. */
const zurichDay = (at: Date) =>
  new Intl.DateTimeFormat('de-CH', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    timeZone: 'Europe/Zurich',
  }).format(at);
/** The grade as the school reads it. */
const gradeLabel = (grade: number) =>
  grade <= 2 ? 'Kindergarten' : grade <= 8 ? `${grade - 2}. Klasse` : `OS ${grade - 2}`;
/** The grade as a picker shows it: number and label. */
const gradePick = (grade: number) => `${grade} · ${gradeLabel(grade)}`;

const counts = (students: number, guardians: number, staff: number) =>
  `${students} Schülerinnen und Schüler · ${guardians} Eltern · ${staff} Mitarbeitende`;

/** Scrolls the content to its end and asserts the sidebar (brand, menu, person block) did not move. */
async function expectMenuStaysWhileContentScrolls(page: Page, withPerson: boolean): Promise<void> {
  const parts = [page.locator('.sk-brand'), page.locator('.sk-menu'), ...(withPerson ? [page.locator('.sk-me')] : [])];
  const before = await Promise.all(parts.map((p) => p.boundingBox()));
  const main = page.getByTestId('shell.main');
  await main.evaluate((el) => el.scrollTo(0, el.scrollHeight));
  await expect.poll(() => main.evaluate((el) => el.scrollTop)).toBeGreaterThan(0);
  expect(await page.evaluate(() => window.scrollY), 'the document itself must not scroll').toBe(0);
  expect(await Promise.all(parts.map((p) => p.boundingBox()))).toEqual(before);
  await main.evaluate((el) => el.scrollTo(0, 0));

  // Printing shows the whole content: no clipped scroll box.
  await page.emulateMedia({ media: 'print' });
  expect(await main.evaluate((el) => [getComputedStyle(el).overflowY, el.scrollHeight <= el.clientHeight])).toEqual([
    'visible',
    true,
  ]);
  await page.emulateMedia({ media: 'screen' });
}

async function openPeople(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await expect(page.getByTestId('people.list.row')).toHaveCount(10);
}

test.describe('UJ-17 the office: people and dashboard', () => {
  test('the dashboard shows what needs attention, live @UJ-17.S1 @phone', async ({ page, newPage, shot }) => {
    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Übersicht');
    await expect(page.getByTestId('people.dashboard.today')).toHaveText('Montag, 11. Januar 2027');

    const row = page.getByTestId('people.dashboard.invitations');
    await expect(page.getByTestId('people.dashboard.invitations.title')).toHaveText(
      `${roster.invitationsOpen} Einladungen noch nicht angenommen`,
    );
    await expect(page.getByTestId('people.dashboard.invitations.hint')).toHaveText(
      `${roster.notInvited} Person noch nicht eingeladen`,
    );
    await expect(row).toHaveAttribute('href', '/people?status=invited');
    await expect(page.getByTestId('people.dashboard.add')).toHaveAttribute('href', '/people/new');
    await expect(page.getByTestId('people.dashboard.people')).toHaveAttribute('href', '/people');
    await expect(page.getByTestId('people.dashboard.audit.empty')).toHaveText('Noch keine Einträge.');
    await shot('UJ-17.S1', 'Dashboard');

    // Meanwhile the secretary adds the guest student by hand in a second window.
    const milan = roster.additions.milan;
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/people/new');
    // The secretary adds students; staff and guardian links are the school admin's.
    await expect(andrea.getByTestId('people.new.staff')).toHaveCount(0);
    await expect(andrea.getByTestId('people.new.gEmail')).toHaveCount(0);
    await andrea.getByTestId('people.new.firstName').fill(milan.firstName);
    await andrea.getByTestId('people.new.lastName').fill(milan.lastName);
    await andrea.getByTestId('people.new.grade').selectOption({ label: gradePick(milan.grade!) });
    await andrea.getByTestId('people.new.class').selectOption({ label: milan.class! });
    await andrea.getByTestId('people.new.save').click();
    await expect(andrea.getByTestId('people.person.name')).toHaveText(milan.name);

    // Live on the school admin's dashboard: one more person without an invitation, the newest entry on top.
    await expect(page.getByTestId('people.dashboard.invitations.hint')).toHaveText(
      `${roster.notInvited + 1} Personen noch nicht eingeladen`,
    );
    const entry = page.getByTestId('people.dashboard.audit.row');
    await expect(entry).toHaveCount(1);
    await expect(entry.getByTestId('people.dashboard.audit.what')).toHaveText(`${milan.name} manuell erfasst`);
    await expect(entry.getByTestId('people.dashboard.audit.who')).toHaveText(seed.people.andrea.name);
    await expect(entry.getByTestId('people.dashboard.audit.when')).toHaveText('11.01.2027, 08:00');
    await expect(entry.getByTestId('people.dashboard.audit.reason')).toHaveText('keine');
    await shot('UJ-17.S1', 'Dashboard');

    // The secretary's dashboard has no audit trail (PROFILES §3).
    await andrea.goto('/overview');
    await expect(andrea.getByTestId('people.dashboard.invitations.title')).toBeVisible();
    await expect(andrea.getByTestId('people.dashboard.audit')).toHaveCount(0);

    // The row leads to the people list, filtered by Eingeladen.
    await row.click();
    await expect(page).toHaveURL('/people?status=invited');
    await expect(page.getByTestId('people.list.status')).toHaveValue('2');
    await expect(page.getByTestId('people.list.status.chip').first()).toHaveText('Eingeladen');
  });

  test('the people list: three groups, sorted, ten at a time @UJ-17.S2 @phone', async ({ page, shot }) => {
    await useSession(page, 'karin');
    await openPeople(page);
    const header = counts(roster.students.length, roster.guardians.length, staffCount);
    await expect(page.getByTestId('people.list.counts')).toHaveText(header);
    await expect(page.getByTestId('people.list.count')).toHaveText(`10 von ${roster.students.length} angezeigt`);

    const rows = page.getByTestId('people.list.row');
    const firstTen = sortedStudents.slice(0, 10);
    await expect(rows.getByTestId('people.list.name').locator('.sk-pp-name-main')).toHaveText(
      firstTen.map((s) => s.name),
    );
    await expect(rows.getByTestId('people.list.c2')).toHaveText(firstTen.map((s) => s.class));
    await expect(rows.getByTestId('people.list.c3')).toHaveText(firstTen.map((s) => s.coach));
    const statusText = { ACTIVE: 'Aktiv', INVITED: 'Eingeladen', NO_LOGIN: 'Ohne Login', LOCKED: 'Gesperrt' } as const;
    await expect(rows.getByTestId('people.list.status.chip')).toHaveText(firstTen.map((s) => statusText[s.status]));
    await expect(rows.getByTestId('people.list.source')).toHaveText(firstTen.map(() => 'Import'));
    await shot('UJ-17.S2', 'People');

    await page.getByTestId('people.list.more').click();
    await expect(rows).toHaveCount(20);
    await expect(page.getByTestId('people.list.count')).toHaveText(`20 von ${roster.students.length} angezeigt`);
    await expect(rows.getByTestId('people.list.name').locator('.sk-pp-name-main')).toHaveText(
      sortedStudents.slice(0, 20).map((s) => s.name),
    );

    // The side navigation stays put while only the content scrolls (tablet and desktop widths).
    if ((page.viewportSize()?.width ?? 0) >= 700) {
      const original = page.viewportSize()!;
      for (const size of [original, { width: 800, height: 800 }]) {
        await page.setViewportSize(size);
        await expectMenuStaysWhileContentScrolls(page, size.width >= 1024);
      }
      await page.setViewportSize(original);
    }

    // Guardians: children and rights; a guardian added by hand is Manuell.
    await page.getByTestId('people.list.group.guardians').click();
    await expect(rows).toHaveCount(10);
    await expect(page.getByTestId('people.list.counts')).toHaveText(header);
    await expect(page.getByTestId('people.list.count')).toHaveText(`10 von ${roster.guardians.length} angezeigt`);
    await expect(rows.first().getByTestId('people.list.c2')).toHaveAttribute('data-label', 'Kinder');
    await expect(rows.first().getByTestId('people.list.c3')).toHaveAttribute('data-label', 'Rechte');
    const guardians = sortedNames(roster.guardians.map((g) => g.name)).slice(0, 10);
    await expect(rows.getByTestId('people.list.name').locator('.sk-pp-name-main')).toHaveText(guardians);
    const first = roster.guardians.find((g) => g.name === guardians[0])!;
    await expect(rows.first().getByTestId('people.list.c2')).toHaveText(first.children);
    await expect(rows.first().getByTestId('people.list.c3')).toHaveText('Sorgerecht, Schulisches');
    await shot('UJ-17.S2', 'People');

    // Staff: roles and second factor; Karin was added by hand.
    await page.getByTestId('people.list.group.staff').click();
    await expect(page.getByTestId('people.list.count')).toHaveText(`10 von ${staffCount} angezeigt`);
    await expect(rows.first().getByTestId('people.list.c2')).toHaveAttribute('data-label', 'Rollen');
    await expect(rows.first().getByTestId('people.list.c3')).toHaveAttribute('data-label', 'Zweiter Faktor');
    await page.getByTestId('people.list.more').click();
    await expect(rows).toHaveCount(staffCount);
    await expect(page.getByTestId('people.list.more')).toHaveCount(0);
    const lukas = rows.filter({ hasText: seed.people.lukas.name });
    await expect(lukas.getByTestId('people.list.c2')).toHaveText('Lehrperson · Coach von 10');
    // Lukas set his second factor up when he signed in (the setup project); Elena never signed in.
    await expect(lukas.getByTestId('people.list.c3')).toHaveText('Eingerichtet');
    await expect(lukas.getByTestId('people.list.source')).toHaveText('Import');
    const elena = rows.filter({ hasText: seed.people.elena.name });
    await expect(elena.getByTestId('people.list.c3')).toHaveText('Noch nicht eingerichtet');
    const karin = rows.filter({ hasText: seed.people.karin.name });
    await expect(karin.getByTestId('people.list.c2')).toHaveText('Schulleitung');
    await expect(karin.getByTestId('people.list.source')).toHaveText('Manuell');
    await expect(karin.getByTestId('people.list.status.chip')).toHaveText('Aktiv');
    await shot('UJ-17.S2', 'People');

    // After a reload nothing has focus yet: the page keys still scroll the content (only .sk-main scrolls).
    await page.goto('/people');
    await expect(rows).toHaveCount(10);
    await page.keyboard.press('PageDown');
    await expect.poll(() => page.getByTestId('shell.main').evaluate((el) => el.scrollTop)).toBeGreaterThan(0);
  });

  test('search and filters combine; no match offers a reset @UJ-17.S3 @phone', async ({ page, shot }) => {
    await useSession(page, 'karin');
    await openPeople(page);
    const rows = page.getByTestId('people.list.row');
    const names = rows.getByTestId('people.list.name').locator('.sk-pp-name-main');
    const kel = sortedStudents.filter((s) => s.name.toLowerCase().includes('kel'));

    await page.getByTestId('people.list.search').fill('kel');
    await expect(names).toHaveText(kel.map((s) => s.name));
    await expect(page.getByTestId('people.list.count')).toHaveText(`${kel.length} Treffer`);
    await shot('UJ-17.S3', 'People');

    // The word stays when she goes on to the parents of the same name, and back.
    await page.getByTestId('people.list.group.guardians').click();
    await expect(page.getByTestId('people.list.search')).toHaveValue('kel');
    await expect(names).toHaveText(
      sortedNames(roster.guardians.map((g) => g.name).filter((n) => n.toLowerCase().includes('kel'))),
    );
    await page.getByTestId('people.list.group.students').click();
    await expect(names).toHaveText(kel.map((s) => s.name));

    await page.getByTestId('people.list.class').selectOption({ label: 'OS 7/8' });
    const inClass = kel.filter((s) => s.class === 'OS 7/8');
    await expect(names).toHaveText(inClass.map((s) => s.name));
    await expect(page.getByTestId('people.list.count')).toHaveText('1 Treffer');

    await page.getByTestId('people.list.status').selectOption({ label: 'Eingeladen' });
    await expect(names).toHaveText(inClass.filter((s) => s.status === 'INVITED').map((s) => s.name));

    await page.getByTestId('people.list.status').selectOption({ label: 'Aktiv' });
    await expect(rows).toHaveCount(0);
    await expect(page.getByTestId('people.list.empty.text')).toHaveText('Keine Person gefunden.');
    await expect(page.getByTestId('people.list.count')).toHaveText('0 Treffer');
    await shot('UJ-17.S3', 'People');

    await page.getByTestId('people.list.reset').click();
    await expect(rows).toHaveCount(10);
    await expect(page.getByTestId('people.list.search')).toHaveValue('');
    await expect(page.getByTestId('people.list.count')).toHaveText(`10 von ${roster.students.length} angezeigt`);
  });

  test("a student's person page @UJ-17.S4 @phone", async ({ page, server, shot }) => {
    await useSession(page, 'karin');
    await openPeople(page);
    const nora = roster.students.find((s) => s.persona === seed.people.nora.persona)!;
    await page.getByTestId('people.list.search').fill(nora.name);
    await expect(page.getByTestId('people.list.row')).toHaveCount(1);
    await shot('UJ-17.S4', 'People');
    await page.getByTestId('people.list.name').click();

    await expect(page.getByTestId('people.person.name')).toHaveText(nora.name);
    await expect(page.getByTestId('people.person.kind')).toHaveText('Schülerin oder Schüler');
    await expect(page.getByTestId('people.person.firstName')).toHaveText(nora.firstName);
    await expect(page.getByTestId('people.person.lastName')).toHaveText(nora.lastName);
    await expect(page.getByTestId('people.person.birthDate')).toHaveText(swissDay(nora.birthDate));
    await expect(page.getByTestId('people.person.grade')).toHaveText(
      `${gradeLabel(nora.grade)}, ${nora.grade}H (offiziell ${nora.grade + 1}H)`,
    );
    await expect(page.getByTestId('people.person.class')).toHaveText(
      `${nora.class} · Klassenlehrperson ${nora.classTeacher}`,
    );
    await expect(page.getByTestId('people.person.coach')).toHaveText(nora.coach);
    await expect(page.getByTestId('people.person.changeCoach')).toBeVisible();
    // Without the feature epochs (this project) the page shows no target band, plan state or plan link (UJ-17.S52).
    for (const id of ['target', 'state', 'open'])
      await expect(page.getByTestId(`people.person.plan.${id}`)).toHaveCount(0);
    await expect(page.getByTestId('people.person.email')).toHaveText(nora.email);
    await expect(page.getByTestId('people.person.language')).toHaveText('Deutsch');
    await expect(page.getByTestId('people.person.externalId')).toHaveText(nora.externalId);
    await expect(page.getByTestId('people.person.sourceText')).toHaveText(
      `Import aus der Schulverwaltung · letzter Abgleich ${zurichDay(server.start)}`,
    );
    // Konto und Einladung: Nora is invited and has not signed in yet.
    await expect(page.getByTestId('people.person.account.status')).toHaveText('Eingeladen');
    await expect(page.getByTestId('people.person.account.signIn')).toHaveText('noch keine');
    await expect(page.getByTestId('people.person.account.secondFactor')).toHaveText('Freiwillig · nicht eingerichtet');
    await expect(page.getByTestId('people.person.account.lastSignIn')).toHaveText('noch nie');
    // Eltern with the granted rights.
    const guardian = page.getByTestId('people.person.guardian');
    await expect(guardian).toHaveCount(1);
    await expect(guardian.getByTestId('people.person.guardian.name')).toHaveText(seed.people.mirjam.name);
    // She pays for her children.
    await expect(guardian.getByTestId('people.person.guardian.right')).toHaveText([
      'Sorgerecht',
      'Schulisches',
      'Rechnungen',
    ]);
    await expect(guardian.getByTestId('people.person.guardian.denied')).toHaveText(
      'Nicht erteilt: Abholen, Einwilligungen, Nur Information',
    );
    await shot('UJ-17.S4', 'PersonDetail');

    // Mirjam, who has signed in: her account shows the sign-in link and the last sign-in.
    await guardian.getByTestId('people.person.guardian.name').click();
    await expect(page.getByTestId('people.person.name')).toHaveText(seed.people.mirjam.name);
    await expect(page.getByTestId('people.person.account.status')).toHaveText('Aktiv');
    await expect(page.getByTestId('people.person.account.signIn')).toHaveText('Link per E-Mail');
    await expect(page.getByTestId('people.person.child')).toHaveCount(2);
    // A coach is changed at a child, never at a parent.
    await expect(page.getByTestId('people.person.changeCoach')).toHaveCount(0);
  });

  test('a student added by hand, with a new and a known guardian @UJ-17.S7 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    const { milan, jana } = roster.additions;
    const mirjam = seed.people.mirjam;
    await useSession(page, 'karin');
    await openPeople(page);
    await shot('UJ-17.S7', 'People');
    await page.getByTestId('people.list.add').click();
    await expect(page).toHaveURL('/people/new');

    await page.getByTestId('people.new.firstName').fill(milan.firstName);
    await page.getByTestId('people.new.lastName').fill(milan.lastName);
    // The number keypad of a phone has no dot: the field sets the dots while she types (issue #359).
    await page.getByTestId('people.new.birthDate').pressSequentially('15032012');
    await expect(page.getByTestId('people.new.birthDate')).toHaveValue('15.03.2012');
    await page.getByTestId('people.new.grade').selectOption({ label: gradePick(milan.grade!) });
    await page.getByTestId('people.new.class').selectOption({ label: milan.class! });
    const classTeacher = roster.classes.find((c) => c.name === milan.class)!.classTeacher;
    await expect(page.getByTestId('people.new.coach').locator('option:checked')).toHaveText(
      `Klassenlehrperson (Standard): ${classTeacher}`,
    );
    await page.getByTestId('people.new.gFirst').fill(jana.firstName);
    await page.getByTestId('people.new.gLast').fill(jana.lastName);
    await page.getByTestId('people.new.gEmail').fill(jana.email!);
    await page.getByTestId('people.new.gAdd').click();
    await page.getByTestId('people.new.gFirst').fill(mirjam.firstName);
    await page.getByTestId('people.new.gLast').fill(mirjam.lastName);
    await page.getByTestId('people.new.gEmail').fill(mirjam.email);
    await page.getByTestId('people.new.gAdd').click();
    await expect(page.getByTestId('people.new.guardian.name')).toHaveText([jana.name, mirjam.name]);
    await shot('UJ-17.S7', 'PersonEdit');
    await page.getByTestId('people.new.save').click();

    // Milan: Manuell, no external ID, the class teacher as coach, not invited yet.
    await expect(page.getByTestId('people.person.name')).toHaveText(milan.name);
    await expect(page.getByTestId('people.person.birthDate')).toHaveText('15.03.2012');
    await expect(page.getByTestId('people.person.source')).toHaveText('Manuell');
    await expect(page.getByTestId('people.person.externalId')).toHaveText('keine');
    await expect(page.getByTestId('people.person.coach')).toHaveText(`${classTeacher} (Klassenlehrperson)`);
    await expect(page.getByTestId('people.person.account.status')).toHaveText('Noch nicht eingeladen');
    await expect(page.getByTestId('people.person.sourceText')).toHaveText(
      `Manuell erfasst von ${seed.people.karin.name} · ${zurichDay(server.start)}`,
    );
    const guardians = page.getByTestId('people.person.guardian');
    // Sorted by last name.
    await expect(guardians.getByTestId('people.person.guardian.name')).toHaveText([mirjam.name, jana.name]);
    for (const g of [jana.name, mirjam.name]) {
      await expect(guardians.filter({ hasText: g }).getByTestId('people.person.guardian.right')).toHaveText([
        'Sorgerecht',
        'Schulisches',
      ]);
    }
    await expect(guardians.filter({ hasText: jana.name })).toContainText('Noch nicht eingeladen');
    await expect(guardians.filter({ hasText: mirjam.name })).toContainText('Aktiv');
    await shot('UJ-17.S7', 'PersonDetail');

    // Mirjam is linked, not duplicated: one guardian more in all, and she has three children.
    await openPeople(page);
    await expect(page.getByTestId('people.list.counts')).toHaveText(
      counts(roster.students.length + 1, roster.guardians.length + 1, staffCount),
    );
    await page.getByTestId('people.list.group.guardians').click();
    await page.getByTestId('people.list.search').fill(mirjam.name);
    const row = page.getByTestId('people.list.row');
    await expect(row).toHaveCount(1);
    const children = [...roster.guardians.find((g) => g.email === mirjam.email)!.children.split(', '), milan.name].sort(
      (a, b) => byName.compare(a, b),
    );
    await expect(row.getByTestId('people.list.c2')).toHaveText(children.join(', '));

    // No invitation is sent on saving.
    await server.quiesce();
    expect(await mail.to(jana.email!)).toEqual([]);
    // Mirjam gets no invitation, only the neutral email of her notice that Milan is now linked to
    // her account (UJ-11.E18).
    expect((await mail.to(mirjam.email)).map((m) => m.subject)).toEqual([`Neue Mitteilung von ${seed.school.name}`]);
  });

  test('a staff member added by hand @UJ-17.S9', async ({ page, server, mail, shot }) => {
    const nadia = roster.additions.nadia;
    await useSession(page, 'karin');
    await openPeople(page);
    await page.getByTestId('people.list.add').click();
    await page.getByTestId('people.new.staff').click();
    await page.getByTestId('people.new.firstName').fill(nadia.firstName);
    await page.getByTestId('people.new.lastName').fill(nadia.lastName);
    await page.getByTestId('people.new.email').fill(nadia.email!);
    // Role 4 is ROLE_SECRETARY of schulkern.core.v1.Role.
    await page.getByTestId('people.new.role.4').check();
    await shot('UJ-17.S9', 'PersonEdit');
    await page.getByTestId('people.new.save').click();

    // Her person page: her role, and the second factor still to set up.
    await expect(page.getByTestId('people.person.name')).toHaveText(nadia.name);
    const roles = page.getByTestId('people.person.role');
    await expect(roles.getByTestId('people.person.role.name')).toHaveText(['Sekretariat']);
    await expect(roles.getByTestId('people.person.role.state')).toHaveText(['Zugewiesen']);
    await expect(page.getByTestId('people.person.account.status')).toHaveText('Noch nicht eingeladen');
    await expect(page.getByTestId('people.person.account.secondFactor')).toHaveText(
      'Pflicht für Mitarbeitende · Noch nicht eingerichtet, wird bei der ersten Anmeldung eingerichtet',
    );
    await expect(page.getByTestId('people.person.source')).toHaveText('Manuell');
    await expect(page.getByTestId('people.person.changeCoach')).toHaveCount(0);
    await shot('UJ-17.S9', 'PersonDetail');

    // Listed under Mitarbeitende.
    await openPeople(page);
    await page.getByTestId('people.list.group.staff').click();
    await expect(page.getByTestId('people.list.counts')).toHaveText(
      counts(roster.students.length, roster.guardians.length, staffCount + 1),
    );
    await page.getByTestId('people.list.search').fill(nadia.firstName);
    const row = page.getByTestId('people.list.row');
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('people.list.c2')).toHaveText('Sekretariat');
    await expect(row.getByTestId('people.list.c3')).toHaveText('Noch nicht eingerichtet');
    await expect(row.getByTestId('people.list.status.chip')).toHaveText('Noch nicht eingeladen');
    await expect(row.getByTestId('people.list.source')).toHaveText('Manuell');
    await shot('UJ-17.S9', 'People');

    // Her invitation comes only with a wave.
    await server.quiesce();
    expect(await mail.to(nadia.email!)).toEqual([]);
  });
});

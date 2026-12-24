import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition as master } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { pdfText } from '../../fixtures/exports';
import { withRpc } from '../../fixtures/health';
import {
  MAEL,
  NORAH,
  PETRA,
  RETO,
  SANDRA,
  VERENA,
  block,
  childId,
  childrenOf,
  download,
  enterParents,
  names,
  openPhones,
  personsOf,
  sandraAddsVerena,
  SANDRA_EMAIL,
  addRole,
  setUpPlaces,
  tryLists,
  writeFamily,
} from '../../fixtures/lists';
import { acceptInvitation, invite } from '../../fixtures/invitation';
import { signIn, simonEmail, useSession } from '../../fixtures/login';
import { openEntry } from '../../fixtures/nav';
import { seed } from '../../fixtures/seed';

// UJ-17.S120 to S123, E121, E122, E126: the telephone list of the children and their contact persons (slice 9B.5; REQ-CUST-GOV-049 to -051, boards ContactList,
// ContactRoles, PersonDetail, PersonEdit, AuditTrail). Rights, restrictions and the import: Go tests of core/lists, core/adapters.

const [LERNWIL, SPIELHAUSEN] = seed.grids.sites.map((s) => s.name) as [string, string];
const NAME = `${MAEL.lastName} ${MAEL.firstName}`;
const count = (page: Page) => page.getByTestId('lists.phones.count');
const site = (page: Page) => page.getByTestId('lists.filter.site');
const level = (page: Page) => page.getByTestId('lists.filter.level');
/** What the filter shows. */
async function expectChosen(page: Page, siteName: string, levelName: string): Promise<void> {
  await expect(site(page).locator('option:checked')).toHaveText(siteName);
  await expect(level(page).locator('option:checked')).toHaveText(levelName);
}
/** The choice the filter shows is saved: another device reads it from now on. */
async function kept(page: Page): Promise<void> {
  const now = `${await site(page).inputValue()} ${await level(page).inputValue()}`;
  await expect(page.locator('sk-place-filter')).toHaveAttribute('data-kept', now);
}

test.describe('UJ-17 the telephone list', () => {
  test("it opens on one's own site and level, and the choice stays @UJ-17.S120 @phone", async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await signIn(page, server, mail, PETRA.email);

    await openPhones(page);
    await expect(page.getByTestId('lists.phones.day')).toHaveText('11.01.2027');
    await expectChosen(page, LERNWIL, 'Oberstufe');
    await expect(count(page)).toHaveText('27 Kinder');
    await expect(names(page)).toHaveText(childrenOf(LERNWIL, 'Oberstufe'));

    // Only the levels that exist at the site.
    await site(page).selectOption({ label: SPIELHAUSEN });
    await expectChosen(page, SPIELHAUSEN, 'Alle Stufen');
    await expect(level(page).locator('option')).toHaveText([
      'Alle Stufen',
      'Kindergarten',
      'Unterstufe',
      'Mittelstufe',
    ]);
    await expect(count(page)).toHaveText('19 Kinder');
    await site(page).selectOption({ label: 'Alle Standorte' });
    await expect(count(page)).toHaveText('55 Kinder');
    await level(page).selectOption({ label: 'Mittelstufe' });
    await expect(names(page)).toHaveText(childrenOf('', 'Mittelstufe'));
    await expect(block(page, NAME).getByTestId('lists.child.facts')).toHaveText('22.08.2016 · 3./4. Klasse');
    await kept(page);
    await shot('UJ-17.S120', 'ContactList');

    // The next time, and on another device, the last choice stands; a colleague starts with his own.
    await page.reload();
    await expect(count(page)).toHaveText('18 Kinder');
    await expectChosen(page, 'Alle Standorte', 'Mittelstufe');
    const device = await newPage({ storageState: await page.context().storageState() });
    await openPhones(device);
    await expectChosen(device, 'Alle Standorte', 'Mittelstufe');
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await openPhones(lukas);
    await expectChosen(lukas, SPIELHAUSEN, 'Mittelstufe');

    // Reading and choosing tell nobody and leave no row of their own in the trail.
    await admin.goto('/audit');
    await expect(admin.getByTestId('audit.row').first()).toBeVisible();
    await expect(admin.getByTestId('audit.row').filter({ hasText: PETRA.name })).toHaveCount(0);
    await server.quiesce();
    expect(await mail.recipients()).toEqual([mail.address(PETRA.email)]);
  });

  test('who called: a number in every spelling, a town, a name; sorting @UJ-17.S121 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const [admin, sandra] = [await newPage(), await newPage()];
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await writeFamily(admin, sandra, server, mail);
    await signIn(page, server, mail, PETRA.email);
    await openPhones(page);
    await site(page).selectOption({ label: 'Alle Standorte' });
    await level(page).selectOption({ label: 'Alle Stufen' });
    await expect(count(page)).toHaveText('55 Kinder');

    const search = page.getByTestId('lists.phones.search');
    for (const typed of ['0790004341', '+41 (0)79 000 43 41', '43 51', 'thun', 'wyss mael']) {
      // Somebody else in between, so that every spelling has to find him again.
      await search.fill('wenger lara');
      await expect(names(page)).toHaveText(['Wenger Lara']);
      await search.fill(typed);
      await expect(count(page), typed).toHaveText('1 von 55 Kindern');
      await expect(names(page), typed).toHaveText([NAME]);
    }
    // She sees who called and calls back with a tap, on a target a thumb hits.
    await search.fill('0790004341');
    const row = block(page, NAME).getByTestId('lists.person').filter({ hasText: 'Reto' });
    const call = row.getByTestId('lists.person.mobile');
    await expect(call).toHaveAttribute('href', 'tel:+41790004341');
    await expect(row.getByTestId('lists.person.email')).toHaveAttribute('href', 'mailto:reto@example.ch');
    if (page.viewportSize()!.width < 900) expect((await call.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    await shot('UJ-17.S121', 'ContactList');

    const column = page.getByTestId('lists.phones.column');
    await column.selectOption({ label: 'Name' });
    await search.fill('verena');
    await expect(names(page)).toHaveText([NAME]);
    await column.selectOption({ label: 'E-Mail' });
    await expect(page.getByTestId('lists.phones.empty')).toContainText('Niemand gefunden.');
    await page.getByTestId('lists.phones.clear').click();
    await expect(count(page)).toHaveText('55 Kinder');

    // The oldest first, then the youngest; then by name in both directions.
    const born = [...seed.roster.students].sort((a, b) => a.birthDate.localeCompare(b.birthDate));
    const full = (s: (typeof born)[number]) => `${s.lastName} ${s.firstName}`;
    const sort = page.getByTestId('lists.phones.sort');
    await sort.selectOption({ label: 'Geburtsdatum' });
    await expect(names(page).first()).toHaveText(full(born[0]!));
    await page.getByTestId('lists.phones.turn').click();
    await expect(names(page).first()).toHaveText(full(born.at(-1)!));
    await sort.selectOption({ label: 'Name' });
    await expect(names(page)).toHaveText(childrenOf('', ''));
    if (page.viewportSize()!.width >= 900) {
      await page.getByTestId('lists.phones.head.name').click();
      await expect(page.getByRole('columnheader', { name: 'Name' })).toHaveAttribute('aria-sort', 'descending');
    } else await page.getByTestId('lists.phones.turn').click();
    await expect(names(page)).toHaveText(childrenOf('', '').reverse());
  });

  test('contact persons with their roles, two homes and the own number of the child @UJ-17.S122 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await enterParents(admin, server);
    const mael = await withRpc(admin, server, async (rpc) => {
      await addRole(rpc, 'Grossmutter');
      return childId(rpc, MAEL.name);
    });

    // The office says what the parents are to him, and enters his own number.
    const office = await newPage();
    await useSession(office, 'andrea');
    await office.goto(`/people/${mael}`);
    const persons = office.getByTestId('people.person');
    await expect(office.getByTestId('people.persons.name')).toHaveText([RETO, SANDRA]);
    for (const [name, role] of [
      [SANDRA, 'Mutter'],
      [RETO, 'Vater'],
    ] as const) {
      const select = persons.filter({ hasText: name }).getByTestId('people.persons.role');
      await select.selectOption({ label: role });
      await expect(select).toBeEnabled();
      await expect(select.locator('option:checked')).toHaveText(role);
    }
    await shot('UJ-17.S122', 'PersonDetail', office);
    await office.getByTestId('people.person.edit').click();
    await office.getByTestId('people.edit.mobile').fill('abends');
    await office.getByTestId('people.edit.save').click();
    await expect(office.getByText('Bitte eine Telefonnummer eingeben.')).toBeVisible();
    await office.getByTestId('people.edit.mobile').fill('079 000 43 70');
    await shot('UJ-17.S122', 'PersonEdit', office);
    await office.getByTestId('people.edit.save').click();
    await expect(office.getByTestId('people.person.mobile')).toHaveText('+41 79 000 43 70');

    // Sandra keeps the emergency contacts: herself first, her mother behind Reto.
    const sandra = await newPage();
    await signIn(sandra, server, mail, SANDRA_EMAIL);
    await sandraAddsVerena(sandra, server, mael, 'Grossmutter');
    await office.reload();
    await expect(office.getByTestId('people.persons.name')).toHaveText([SANDRA, RETO, VERENA]);
    await expect(office.getByTestId('people.persons.words')).toHaveText('Grossmutter');

    await signIn(page, server, mail, PETRA.email);
    await openPhones(page);
    await page.getByTestId('lists.filter.site').selectOption({ label: SPIELHAUSEN });
    await expect(block(page, NAME)).toBeVisible();
    expect(await personsOf(page, NAME)).toEqual([
      'Mutter | Sandra | private +41 33 000 43 45 | mobile +41 79 000 43 44 | email sandra@example.ch',
      'Vater | Reto | work +41 44 000 43 42 | mobile +41 79 000 43 41 | email reto@example.ch',
      'Grossmutter | Verena Muster | private +41 33 000 43 50 | mobile +41 79 000 43 51',
    ]);
    await expect(block(page, NAME).getByTestId('lists.child.mobile')).toHaveText('+41 79 000 43 70');
    await expect(block(page, NAME).getByTestId('lists.child.private')).toHaveText('+41 33 000 43 45');
    await expect(block(page, NAME).getByTestId('lists.child.home')).toHaveText([
      'bei Sandra: Bernstrasse 8, 3600 Thun',
      'bei Reto: Hofmatt, 9998 Lernwil',
    ]);
    await expect(block(page, NAME).getByTestId('lists.child.notTo')).toHaveCount(0);
    await shot('UJ-17.S122', 'ContactList');

    // One row per role and one for the number; nobody but Sandra and Petra, who signed in, got a mail.
    await admin.goto('/audit');
    const trail = admin.getByTestId('audit.row').filter({ hasText: seed.people.andrea.name });
    await expect(trail).toHaveCount(3);
    await expect(trail.nth(2)).toContainText('Sandra Wyss ist für Mael Wyss: Mutter');
    await expect(trail.nth(1)).toContainText('Reto Wyss ist für Mael Wyss: Vater');
    await expect(trail.nth(0)).toContainText('+41 79 000 43 70');
    await server.quiesce();
    expect((await mail.recipients()).sort()).toEqual([PETRA.email, SANDRA_EMAIL].map((a) => mail.address(a)).sort());
  });

  test('the list on paper holds what the page shows, and the trail says how much @UJ-17.S123', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const [admin, sandra] = [await newPage(), await newPage()];
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await writeFamily(admin, sandra, server, mail);
    await signIn(page, server, mail, PETRA.email);
    await openPhones(page);
    await site(page).selectOption({ label: SPIELHAUSEN });
    await level(page).selectOption({ label: 'Mittelstufe' });
    await page.getByTestId('lists.phones.sort').selectOption({ label: 'Geburtsdatum' });
    const order = seed.roster.students
      .filter((x) => childrenOf(SPIELHAUSEN, 'Mittelstufe').includes(`${x.lastName} ${x.firstName}`))
      .sort((a, b) => a.birthDate.localeCompare(b.birthDate))
      .map((x) => `${x.lastName} ${x.firstName}`);
    await expect(names(page)).toHaveText(order);
    await shot('UJ-17.S123', 'ContactList');

    const file = await download(page, 'lists.phones.pdf');
    expect(file.name).toBe('telefonliste-2027-01-11.pdf');
    const text = pdfText(file.data);
    expect(text).toContain('Telefonnummern');
    expect(text).toContain('Spiel-Schule · 11.01.2027 · Spielhausen · Mittelstufe · 9 Kinder');
    for (const part of [VERENA, '+41 79 000 43 41', 'Gedruckt am 11.01.2027 um', 'Seite 1 von '])
      expect(text).toContain(part);
    const at = order.map((name) => text.indexOf(name));
    expect(at.every((i) => i >= 0)).toBe(true);
    expect(
      [...at].sort((a, b) => a - b),
      'the order of the page',
    ).toEqual(at);

    await page.getByTestId('lists.phones.search').fill('wyss');
    await expect(names(page)).toHaveCount(1);
    expect(pdfText((await download(page, 'lists.phones.pdf')).data)).toContain('Auswahl: 1 von 9');

    await admin.goto('/audit');
    const trail = admin.getByTestId('audit.row').filter({ hasText: PETRA.name });
    await expect(trail).toHaveCount(2);
    await expect(trail.nth(1)).toContainText('Telefonliste als PDF: Spielhausen · Mittelstufe · 9 Kinder');
    await expect(trail.nth(0)).toContainText('Telefonliste als PDF: Spielhausen · Mittelstufe · 1 von 9 Kindern');
    await expect(trail.nth(0)).not.toContainText('wyss', { ignoreCase: true });
    await shot('UJ-17.S123', 'AuditTrail', admin);
  });

  test('a teacher reads of her own child what she reads as a guardian @UJ-17.E121', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const [admin, sandra] = [await newPage(), await newPage()];
    await useSession(admin, 'karin');
    const mael = await writeFamily(admin, sandra, server, mail);
    await admin.goto(`/people/${mael}/edit`);
    await admin.getByTestId('people.edit.mobile').fill('079 000 43 70');
    await admin.getByTestId('people.edit.save').click();
    await expect(admin.getByTestId('people.person.mobile')).toBeVisible();
    await withRpc(admin, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(
          master,
          master.methods.linkGuardian,
          master.methods.linkGuardian.requestType.fromPartial({
            idempotencyKey: crypto.randomUUID(),
            studentId: mael,
            firstName: 'Petra',
            lastName: 'Lang',
            email: PETRA.email,
            flags: { custody: true, academicView: true },
          }),
        ),
      ),
    );
    // The mail about the link goes out before she asks for her sign-in link.
    await server.quiesce();
    await signIn(page, server, mail, PETRA.email);
    await openPhones(page);
    await level(page).selectOption({ label: 'Alle Stufen' });
    const own = block(page, NAME);
    await expect(own.getByTestId('lists.child.own')).toHaveText(
      'Dein Kind: Hier steht, was du auch als Elternteil siehst.',
    );
    await expect(own.getByTestId('lists.person.name')).toContainText(['Sandra', 'Reto', VERENA, 'Petra Lang']);
    await expect(own).toContainText('+41 79 000 43 41');
    for (const hidden of ['Bernstrasse', 'Hofmatt', '+41 79 000 43 70', 'reto@example.ch'])
      await expect(own).not.toContainText(hidden);
    await expect(own.getByRole('link', { name: NAME })).toHaveCount(0);
    await shot('UJ-17.E121', 'ContactList');

    const simon = await newPage();
    await signIn(simon, server, mail, simonEmail());
    await openPhones(simon);
    await level(simon).selectOption({ label: 'Alle Stufen' });
    await expect(block(simon, NAME).getByTestId('lists.child.home')).toHaveText([/Bernstrasse/, /Hofmatt/]);
    await expect(block(simon, NAME).getByTestId('lists.child.own')).toHaveCount(0);
  });

  test('nobody else has the list @UJ-17.E122', async ({ page, newPage, server, mail, shot }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    const { mirjam, nora, elena, beat, claudia, thomas, marc } = seed.people;
    const mael = await withRpc(admin, server, async (rpc) => {
      await invite(rpc, [await childId(rpc, NORAH.name)]);
      return childId(rpc, MAEL.name);
    });
    for (const person of [mirjam, nora, elena, beat, claudia, thomas, marc]) {
      const who = person === mirjam ? page : await newPage();
      if (person === nora) await acceptInvitation(who, server, mail, nora.email);
      else await signIn(who, server, mail, person.email);
      await who.goto('/lists/phones');
      // The care staff start on the list of who may collect whom (UJ-10.S3).
      await expect(who, person.name).toHaveURL(person === claudia ? '/pickup' : '/');
      await expect(who.getByTestId(person === claudia ? 'shell.nav.pickup' : 'shell.nav.start')).toBeAttached();
      // The care staff have the menu entry for the coach list only (UJ-17.E129).
      await expect(who.getByTestId('shell.nav.lists')).toHaveCount(person === claudia ? 1 : 0);
      const codes = await withRpc(who, server, (rpc) => tryLists(rpc, mael));
      expect(codes, person.name).toEqual([1, 2, 3].map(() => GrpcStatus.PERMISSION_DENIED));
    }
    await shot('UJ-17.E122', 'Home');
    // A teacher has the list and no say in the roles.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    expect(await withRpc(lukas, server, (rpc) => tryLists(rpc, mael))).toEqual([
      'answered',
      'answered',
      GrpcStatus.PERMISSION_DENIED,
    ]);
    await lukas.goto('/lists/roles');
    await expect(lukas).toHaveURL('/');
  });

  test('a school without sites, and ways out of a search that finds nobody @UJ-17.E126', async ({ page, shot }) => {
    await useSession(page, 'andrea');
    await openPhones(page);
    await expect(site(page)).toHaveCount(0);
    await expect(count(page)).toHaveText('55 Kinder');
    // Nobody entered a number: the parents stand there with their address to write to, and nothing empty.
    const mael = block(page, NAME);
    expect(await personsOf(page, NAME)).toEqual([
      ' | Reto | email reto@example.ch',
      ' | Sandra | email sandra@example.ch',
    ]);
    await expect(mael.getByTestId('lists.child.home')).toHaveCount(0);

    const search = page.getByTestId('lists.phones.search');
    await search.fill('xyz');
    await expect(page.getByTestId('lists.phones.empty')).toContainText('Niemand gefunden.');
    await expect(page.getByTestId('lists.phones.pdf')).toBeDisabled();
    await shot('UJ-17.E126', 'ContactList');
    await page.getByTestId('lists.phones.clear').click();
    await expect(count(page)).toHaveText('55 Kinder');

    await search.fill('keller');
    await level(page).selectOption({ label: 'Kindergarten' });
    await expect(count(page)).toHaveText('0 von 4 Kindern');
    await page.getByTestId('lists.phones.showAll').click();
    await expect(count(page)).toHaveText('55 Kinder');
    await openEntry(page, 'people');
  });
});

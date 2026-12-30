import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import type { Message } from '../../fixtures/mail';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: who has no account yet. Seed: most guardians have been invited; the mail server refused two addresses (Thomas Zaugg, Agim
// Ramadani); Hélène Favre (French) is the one guardian not yet invited. The office works with the sessions of the setup project
// (useSession); the mail of the test's server is read from Mailpit.

const service = MasterDataServiceDefinition;
const roster = seed.roster;
const guardian = (name: string) => roster.guardians.find((g) => g.name === name)!;
const student = (name: string) => roster.students.find((s) => s.name === name)!;
const helene = guardian('Hélène Favre');
const petra = roster.sync.newGuardian;
const finn = student('Finn Gerber');
const chloe = student('Chloé Favre');
const milan = roster.additions.milan;
const lastName = (name: string) => name.split(' ').slice(-1)[0]!;
/** The guardians whose address the mail server refused, as the list sorts them. */
const undeliverable = roster.guardians
  .filter((g) => g.status === 'UNDELIVERABLE')
  .sort((a, b) => new Intl.Collator('de').compare(lastName(a.name), lastName(b.name)));

/** Who has an invitation that waits for an answer. */
const open = [...roster.guardians, ...roster.students].filter((p) => p.status === 'INVITED');

type Methods = typeof service.methods;

/** A raw call of MasterDataService over the socket of the page's person; unset fields are empty. */
function call<M extends keyof Methods>(
  rpc: RawRpc,
  method: M,
  request: Parameters<Methods[M]['requestType']['fromPartial']>[0],
): Promise<ReturnType<Methods[M]['responseType']['fromPartial']>> {
  const m = service.methods[method];
  return firstValueFrom(
    rpc.transport.request(service, m, (m.requestType.fromPartial as (o: typeof request) => object)(request) as never),
  ) as never;
}

/**
 * The preconditions of UJ-17.S14 that the seed leaves to the import and the office: Petra Gerber,
 * Finn's second guardian from the second roster export, waits for her invitation, and the guest
 * student Milan Kovac has the address of an account that exists (his family's).
 */
async function prepare(page: Page, url: string): Promise<void> {
  const rpc = await rawRpc(page.request, url);
  try {
    const found = await call(rpc, 'listPeople', { kind: PersonKind.PERSON_KIND_STUDENT, query: finn.name, limit: 10 });
    await call(rpc, 'linkGuardian', {
      idempotencyKey: crypto.randomUUID(),
      studentId: found.rows[0]!.id,
      firstName: petra.firstName,
      lastName: petra.lastName,
      email: petra.email!,
      flags: { custody: true, academicView: true },
    });
    const classes = await call(rpc, 'listClasses', {});
    await call(rpc, 'createStudent', {
      idempotencyKey: crypto.randomUUID(),
      firstName: milan.firstName,
      lastName: milan.lastName,
      locale: 'de-CH',
      grade: milan.grade!,
      classId: classes.classes.find((c) => c.name === milan.class)!.id,
      email: seed.people.mirjam.email,
    });
  } finally {
    rpc.close();
  }
}

/** The invitation link of a mail. */
function linkIn(message: Message): string {
  const link = /https?:\/\/[^\s/]+\/invite#[\w-]{43}(?=\s|$)/.exec(message.text);
  expect(link, `the mail holds an invitation link:\n${message.text}`).not.toBeNull();
  return link![0];
}

const at = (page: Page, id: string) => page.getByTestId(`people.invitations.${id}`);
/** The row of a person on the page. */
const row = (page: Page, name: string) =>
  at(page, 'person').filter({ has: at(page, 'name').getByText(name, { exact: true }) });

test.describe('UJ-17 who has no account yet', () => {
  test('the office invites who has no invitation yet @UJ-17.S14 @phone', async ({ page, server, mail, shot }) => {
    await useSession(page, 'karin');
    await prepare(page, server.url);

    // From the dashboard's Schnellzugriff.
    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    await shot('UJ-17.S14', 'Dashboard');
    await page.getByTestId('people.dashboard.invitationsShortcut').click();
    await expect(page).toHaveURL('/people/invitations');
    await expect(at(page, 'title')).toHaveText('Noch ohne Konto');

    // Milan has no address of his own: he is named, and nobody can invite him.
    const waiting = at(page, 'new');
    await expect(at(page, 'partTitle')).toHaveText([
      'Noch nicht eingeladen (3)',
      `Eingeladen, noch nicht angemeldet (${open.length + undeliverable.length})`,
    ]);
    await expect(waiting.getByTestId('people.invitations.name')).toHaveText([milan.name, helene.name, petra.name]);
    await expect(row(page, milan.name).getByTestId('people.invitations.chip')).toHaveText(
      'Keine eigene Anmeldeadresse',
    );
    await expect(row(page, milan.name).getByTestId('people.invitations.invite')).toHaveCount(0);
    await at(page, 'group').selectOption({ label: 'Eltern (16)' });
    await expect(waiting.getByTestId('people.invitations.email')).toHaveText([helene.email, petra.email!]);
    await expect(waiting.getByTestId('people.invitations.person.group')).toHaveText(['Eltern', 'Eltern']);
    await shot('UJ-17.S14', 'Invitations');
    await expect(waiting.getByTestId('people.invitations.inviteAll')).toHaveText('Alle 2 einladen');
    await waiting.getByTestId('people.invitations.inviteAll').click();
    await expect(at(page, 'sent')).toHaveText('2 Einladungen gesendet');
    await expect(waiting.getByTestId('people.invitations.none')).toHaveText('Alle hier sind eingeladen.');
    await server.quiesce();
    for (const name of [helene.name, petra.name])
      await expect(row(page, name).getByTestId('people.invitations.sentOn')).toHaveText('gesendet 11.01.2027');
    await shot('UJ-17.S14', 'Invitations');

    // Mailpit: one German and one French email; neither names a child or a module. Milan got none.
    const german = await mail.to(petra.email!);
    const french = await mail.to(helene.email);
    expect(german).toHaveLength(1);
    expect(french).toHaveLength(1);
    expect(german[0]!.subject).toBe(`Einladung zu ${seed.school.name}`);
    expect(german[0]!.text).toContain(`Hallo ${petra.firstName}`);
    expect(french[0]!.subject).toBe(`Invitation à ${seed.school.name}`);
    expect(french[0]!.text).toContain('Bonjour Hélène');
    for (const m of [...german, ...french]) {
      for (const child of [finn, chloe]) {
        expect(m.text).not.toContain(child.firstName);
        expect(m.subject).not.toContain(child.firstName);
      }
      expect(m.text).not.toMatch(/Modul|module/i);
    }
    expect(await mail.to(seed.people.mirjam.email)).toEqual([]);
  });

  test('an open invitation is sent again @UJ-17.S15', async ({ page, newPage, server, mail, shot }) => {
    const carla = guardian('Carla Bianchi');
    await useSession(page, 'karin');
    await page.goto('/people/invitations');
    const hers = row(page, carla.name);
    await expect(hers.getByTestId('people.invitations.sentOn')).not.toHaveText('gesendet 11.01.2027');
    await expect(hers.getByTestId('people.invitations.invite')).toHaveText('Nochmals senden');
    await hers.getByTestId('people.invitations.invite').click();
    await expect(at(page, 'sent')).toHaveText('1 Einladung gesendet');
    await server.quiesce();
    await expect(hers.getByTestId('people.invitations.sentOn')).toHaveText('gesendet 11.01.2027');
    const [first] = await mail.to(carla.email);
    expect(first!.text).toContain('18.01.2027');
    const old = linkIn(first!);

    // Everybody whose invitation is open gets a new link; the refused addresses stay out of it.
    const all = at(page, 'open').getByTestId('people.invitations.inviteAll');
    await expect(all).toHaveText(`Allen ${open.length} nochmals senden`);
    for (const g of undeliverable) {
      await expect(row(page, g.name).getByTestId('people.invitations.chip')).toHaveText('E-Mail unzustellbar');
      await expect(row(page, g.name).getByTestId('people.invitations.invite')).toHaveCount(0);
    }
    await all.click();
    await expect(at(page, 'sent')).toHaveText(`${open.length} Einladungen gesendet`);
    await shot('UJ-17.S15', 'Invitations');
    await server.quiesce();
    for (const p of open) expect(await mail.to(p.email!), p.name).toHaveLength(p.name === carla.name ? 2 : 1);
    for (const g of [...undeliverable, guardian(seed.people.mirjam.name)])
      expect(await mail.to(g.email), g.name).toEqual([]);

    // Erneut einladen on the person page does the same; the links before stop working.
    await hers.getByTestId('people.invitations.name').click();
    await expect(page.getByTestId('people.person.account.invitation')).toHaveText('gesendet 11.01.2027');
    await page.getByTestId('people.person.reinvite').click();
    await expect(page.getByTestId('people.person.reinvited')).toHaveText('Der neue Link gilt 7 Tage.');
    await shot('UJ-17.S15', 'PersonDetail');
    await server.quiesce();
    const mails = await mail.to(carla.email);
    expect(mails).toHaveLength(3);
    const fresh = linkIn(mails[0]!);
    const visitor = await newPage();
    for (const gone of [old, linkIn(mails[1]!)]) {
      expect(gone).not.toBe(fresh);
      await visitor.goto(gone);
      await expect(visitor.getByTestId('auth.invite.expired.title')).toHaveText('Diese Einladung gilt nicht mehr.');
    }
    await visitor.goto(fresh);
    await expect(visitor.getByTestId('auth.invite.title')).toHaveText('Willkommen, Carla');
  });

  test.describe('a mail server that refuses an address', () => {
    const besim = guardian('Besim Berisha');
    test.use({ refuseMail: [besim.email] });

    test('an address the mail server rejects @UJ-17.S16', async ({ page, newPage, server, mail, shot }) => {
      const corrected = 'b.berisha@example.ch';
      await useSession(page, 'karin');
      // The secretary keeps the dashboard open meanwhile.
      const dashboard = await newPage();
      await useSession(dashboard, 'andrea');
      await dashboard.getByTestId('shell.nav.overview').click();
      const count = dashboard.getByTestId('people.dashboard.undeliverable.title');
      await expect(count).toHaveText(`${undeliverable.length} E-Mails unzustellbar`);

      // The SMTP server answers 550 for his address.
      await page.goto('/people/invitations');
      const his = row(page, besim.name);
      await his.getByTestId('people.invitations.invite').click();
      await expect(at(page, 'sent')).toHaveText('1 Einladung gesendet');
      await server.quiesce();
      expect(await mail.to(besim.email)).toEqual([]);
      await expect(his.getByTestId('people.invitations.chip')).toHaveText('E-Mail unzustellbar');
      await expect(his.getByTestId('people.invitations.invite')).toHaveCount(0);
      await expect(count).toHaveText(`${undeliverable.length + 1} E-Mails unzustellbar`);
      await shot('UJ-17.S16', 'Invitations');
      await shot('UJ-17.S16', 'Dashboard', dashboard);
      await dashboard.getByTestId('people.dashboard.undeliverable').click();
      await expect(dashboard).toHaveURL('/people?status=undeliverable&kind=guardians');
      await expect(dashboard.getByTestId('people.list.name').locator('.sk-pp-name-main')).toHaveText(
        [besim, ...undeliverable].map((g) => g.name),
      );
      await shot('UJ-17.S16', 'People', dashboard);
      await dashboard.goto('/overview');

      // She corrects the address: Noch nicht eingeladen, and the dashboard count drops.
      await his.getByTestId('people.invitations.name').click();
      await expect(page.getByTestId('people.person.account.status')).toHaveText('E-Mail unzustellbar');
      await page.getByTestId('people.person.newEmail').fill(corrected);
      await shot('UJ-17.S16', 'PersonDetail');
      await page.getByTestId('people.person.correctEmail.save').click();
      await expect(page.getByTestId('people.person.account.status')).toHaveText('Noch nicht eingeladen');
      await expect(page.getByTestId('people.person.correctEmail')).toHaveCount(0);
      await expect(count).toHaveText(`${undeliverable.length} E-Mails unzustellbar`);

      // The next invitation reaches him at the new address.
      await page.goto('/people/invitations');
      await expect(at(page, 'new').getByTestId('people.invitations.email')).toHaveText([corrected, helene.email]);
      await his.getByTestId('people.invitations.invite').click();
      await expect(at(page, 'sent')).toHaveText('1 Einladung gesendet');
      await server.quiesce();
      expect(await mail.to(corrected)).toHaveLength(1);
      await expect(his.getByTestId('people.invitations.sentOn')).toHaveText('gesendet 11.01.2027');
    });
  });

  test('the selection bar explains, and nobody waits @UJ-17.E11', async ({ page, server, shot }) => {
    const luca = student('Luca Bianchi');
    const marco = student('Marco Bieri');
    expect([luca.status, marco.status]).toEqual(['INVITED', 'NO_LOGIN']);
    await useSession(page, 'karin');
    await page.goto('/people');
    const rows = page.getByTestId('people.list.row');
    await expect(rows).toHaveCount(10);

    // Alle angezeigten auswählen and Auswahl aufheben set and clear the selection.
    await page.getByTestId('people.list.selectAll').check();
    await expect(page.getByTestId('people.list.selection.count')).toHaveText('10 ausgewählt');
    await page.getByTestId('people.list.selection.clear').click();
    await expect(page.getByTestId('people.list.selection')).toHaveCount(0);

    for (const s of [luca, marco])
      await rows
        .filter({ has: page.getByText(s.name, { exact: true }) })
        .getByTestId('people.list.select')
        .check();
    await expect(page.getByTestId('people.list.selection.hint')).toHaveText(
      '1 Einladung geht raus. 1 ohne Login (unter der Login-Stufe): Hier werden die Eltern eingeladen.',
    );
    await expect(page.getByTestId('people.list.invite')).toHaveText('Einladung senden (1)');
    await shot('UJ-17.E11', 'People');
    await page.getByTestId('people.list.invite').click();
    await expect(page.getByTestId('people.list.sent')).toHaveText('1 Einladung gesendet');

    // Her page follows: Hélène alone waits, and the search and the group narrow both lists.
    await page.getByTestId('people.tab.invitations').click();
    await expect(page).toHaveURL('/people/invitations');
    await at(page, 'group').selectOption({ label: 'Schülerinnen und Schüler (4)' });
    await expect(at(page, 'new').getByTestId('people.invitations.none')).toHaveText('Alle hier sind eingeladen.');
    await server.quiesce();
    await expect(row(page, luca.name).getByTestId('people.invitations.sentOn')).toHaveText('gesendet 11.01.2027');
    await at(page, 'group').selectOption({ label: 'Alle Gruppen' });
    await page.getByTestId('search').fill('Favre');
    await expect(at(page, 'name')).toHaveText([helene.name]);
    await expect(at(page, 'open').getByTestId('people.invitations.none')).toHaveText('Keine Einladung ist offen.');
    await row(page, helene.name).getByTestId('people.invitations.invite').click();
    await expect(at(page, 'sent')).toHaveText('1 Einladung gesendet');
    await expect(at(page, 'new').getByTestId('people.invitations.none')).toHaveText('Alle hier sind eingeladen.');
    await shot('UJ-17.E11', 'Invitations');
    await server.quiesce();
  });
});

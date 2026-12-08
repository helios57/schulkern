import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import type { Message } from '../../fixtures/mail';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: invitation waves (slice 1A.7). Seed: waves 1 and 2 are sent (seed.roster.waves); wave 1 has
// two addresses the mail server refused (Thomas Zaugg, Agim Ramadani); Hélène Favre (French) is the
// one guardian not yet invited. The office works with the sessions of the setup project
// (useSession); the mail of the test's server is read from Mailpit.

const service = MasterDataServiceDefinition;
const roster = seed.roster;
const guardian = (name: string) => roster.guardians.find((g) => g.name === name)!;
const student = (name: string) => roster.students.find((s) => s.name === name)!;
const wave1 = roster.waves.find((w) => w.number === 1)!;
const helene = guardian('Hélène Favre');
const petra = roster.sync.newGuardian;
const finn = student('Finn Gerber');
const chloe = student('Chloé Favre');
const milan = roster.additions.milan;
const lastName = (name: string) => name.split(' ').slice(-1)[0]!;
/** The guardians whose address the mail server refused in wave 1, as the list sorts them. */
const undeliverable = roster.guardians
  .filter((g) => g.status === 'UNDELIVERABLE')
  .sort((a, b) => new Intl.Collator('de').compare(lastName(a.name), lastName(b.name)));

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
async function prepareWave3(page: Page, url: string): Promise<void> {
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

/** The row of a sent wave. */
const waveRow = (page: Page, n: number) =>
  page.getByTestId('people.invitations.wave').filter({
    has: page.getByTestId('people.invitations.wave.name').getByText(`Welle ${n}`, { exact: true }),
  });

test.describe('UJ-17 invitation waves', () => {
  test('an invitation wave with preview @UJ-17.S14 @phone', async ({ page, server, mail, shot }) => {
    await useSession(page, 'karin');
    await prepareWave3(page, server.url);

    // From the dashboard's Schnellzugriff.
    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    await shot('UJ-17.S14', 'Dashboard');
    await page.getByTestId('people.dashboard.invitationsShortcut').click();
    await expect(page).toHaveURL('/people/invitations');
    await expect(page.getByTestId('people.invitations.newTitle')).toHaveText('Neue Welle (Welle 3)');

    // The groups: Eltern 2 waiting; the students' group lists Milan without an address of his own;
    // the staff groups read Alle eingeladen.
    const parents = page.getByTestId('people.invitations.group.guardians');
    await expect(parents.getByTestId('people.invitations.pending')).toHaveText('2 noch nicht eingeladen');
    const students = page.getByTestId('people.invitations.group.students');
    await expect(students.getByTestId('people.invitations.noOwnAddress.name')).toHaveText([milan.name]);
    await expect(students.getByTestId('people.invitations.noOwnAddress.chip')).toHaveText([
      'Keine eigene Anmeldeadresse',
    ]);
    await expect(students.getByTestId('people.invitations.pick.students')).toHaveCount(0);
    for (const g of ['teachers', 'staff'])
      await expect(
        page.getByTestId(`people.invitations.group.${g}`).getByTestId('people.invitations.allInvited'),
      ).toHaveText('Alle eingeladen');
    await expect(page.getByTestId('people.invitations.pickFirst')).toBeVisible();
    // The sent waves as the seed has them.
    await expect(page.getByTestId('people.invitations.wave.name')).toHaveText(['Welle 2', 'Welle 1']);
    await expect(waveRow(page, 1).getByTestId('people.invitations.wave.sent')).toHaveText(String(wave1.sent));
    await expect(waveRow(page, 1).getByTestId('people.invitations.wave.date')).toHaveText(wave1.sentAt);

    // She ticks Eltern: the recipients with group, email and language, and the text per language.
    await page.getByTestId('people.invitations.pick.guardians').check();
    const recipients = page.getByTestId('people.invitations.recipient');
    await expect(page.getByTestId('people.invitations.recipients.title')).toHaveText('2 Einladungen');
    await expect(recipients.getByTestId('people.invitations.recipient.name')).toHaveText([helene.name, petra.name]);
    await expect(recipients.getByTestId('people.invitations.recipient.group')).toHaveText(['Eltern', 'Eltern']);
    await expect(recipients.getByTestId('people.invitations.recipient.email')).toHaveText([helene.email, petra.email!]);
    await expect(recipients.getByTestId('people.invitations.recipient.language')).toHaveText(['Français', 'Deutsch']);
    await expect(page.getByTestId('people.invitations.langCount')).toHaveText(['Deutsch 1', 'Français 1']);
    const preview = page.getByTestId('people.invitations.preview');
    await expect(preview.getByTestId('people.invitations.preview.subject')).toHaveText(
      `Einladung zu ${seed.school.name}`,
    );
    await expect(preview.getByTestId('people.invitations.preview.text')).toContainText(`Hallo ${petra.firstName}`);
    await expect(preview).toHaveAttribute('lang', 'de-CH');
    await shot('UJ-17.S14', 'Invitations');
    await page.getByTestId('people.invitations.mailLanguage.fr-CH').click();
    await expect(page.getByTestId('people.invitations.mailLanguage.fr-CH')).toHaveAttribute('aria-pressed', 'true');
    await expect(preview.getByTestId('people.invitations.preview.subject')).toHaveText(
      `Invitation à ${seed.school.name}`,
    );
    await expect(preview.getByTestId('people.invitations.preview.text')).toContainText('Bonjour Hélène');
    await expect(preview).toHaveAttribute('lang', 'fr-CH');
    await page.getByTestId('people.invitations.mailLanguage.de-CH').click();
    await expect(preview).toHaveAttribute('lang', 'de-CH');

    // Welle 3 senden (2).
    await expect(page.getByTestId('people.invitations.send')).toHaveText('Welle 3 senden (2)');
    await page.getByTestId('people.invitations.send').click();
    await expect(page.getByTestId('people.invitations.sent')).toHaveText('Welle 3 gesendet: 2 Einladungen');
    await expect(page.getByTestId('people.invitations.wave.name')).toHaveText(['Welle 3', 'Welle 2', 'Welle 1']);
    const third = waveRow(page, 3);
    await expect(third.getByTestId('people.invitations.wave.groups')).toHaveText('Eltern');
    await expect(third.getByTestId('people.invitations.wave.sent')).toHaveText('2');
    await expect(third.getByTestId('people.invitations.wave.accepted')).toHaveText('0');
    await expect(third.getByTestId('people.invitations.wave.open')).toHaveText('2');
    await expect(parents.getByTestId('people.invitations.allInvited')).toHaveText('Alle eingeladen');
    await expect(page.getByTestId('people.invitations.newTitle')).toHaveText('Neue Welle (Welle 4)');
    await shot('UJ-17.S14', 'Invitations');

    // Mailpit: one German and one French email; neither names a child or a module. Milan got none.
    await server.quiesce();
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

  test('resend open invitations @UJ-17.S15', async ({ page, newPage, server, mail, shot }) => {
    const carla = guardian('Carla Bianchi');
    const mirjam = guardian(`${seed.people.mirjam.name}`);
    await useSession(page, 'karin');
    await page.goto('/people/invitations');
    const first = waveRow(page, 1);
    await expect(first.getByTestId('people.invitations.wave.undeliverable')).toContainText(String(wave1.undeliverable));
    await expect(first.getByTestId('people.invitations.wave.resend')).toHaveText(`Erneut senden (${wave1.open})`);
    await first.getByTestId('people.invitations.wave.resend').click();
    await expect(first.getByTestId('people.invitations.wave.resent')).toHaveText('Erneut gesendet');
    await expect(first.getByTestId('people.invitations.wave.accepted')).toHaveText(String(wave1.accepted));
    await expect(first.getByTestId('people.invitations.wave.open')).toHaveText(String(wave1.open));
    await shot('UJ-17.S15', 'Invitations');

    // The open ones got a new link valid 7 days; the refused addresses and the accepted got nothing.
    await server.quiesce();
    const [resent] = await mail.to(carla.email);
    expect(resent!.text).toContain('18.01.2027');
    const old = linkIn(resent!);
    for (const g of [...undeliverable, mirjam]) expect(await mail.to(g.email), g.name).toEqual([]);
    expect(undeliverable).toHaveLength(wave1.undeliverable);

    // For one person: Erneut einladen on the person page does the same; the link before stops working.
    await page.goto('/people?kind=guardians');
    await page.getByTestId('people.list.search').fill(carla.name);
    await expect(page.getByTestId('people.list.row')).toHaveCount(1);
    await page.getByTestId('people.list.row').getByTestId('people.list.name').click();
    await expect(page.getByTestId('people.person.account.wave')).toHaveText('Welle 1 · gesendet 11.01.2027');
    await page.getByTestId('people.person.reinvite').click();
    await expect(page.getByTestId('people.person.reinvited')).toHaveText('Der neue Link gilt 7 Tage.');
    await shot('UJ-17.S15', 'PersonDetail');
    await server.quiesce();
    const mails = await mail.to(carla.email);
    expect(mails).toHaveLength(2);
    const fresh = linkIn(mails[0]!);
    expect(fresh).not.toBe(old);
    const visitor = await newPage();
    await visitor.goto(old);
    await expect(visitor.getByTestId('auth.invite.expired.title')).toHaveText('Diese Einladung gilt nicht mehr.');
    await visitor.goto(fresh);
    await expect(visitor.getByTestId('auth.invite.title')).toHaveText('Willkommen, Carla');

    // Konto und Einladung names the wave with its sent and accepted dates.
    await page.goto('/people?kind=guardians');
    await page.getByTestId('people.list.search').fill(mirjam.name);
    await page.getByTestId('people.list.row').getByTestId('people.list.name').first().click();
    await expect(page.getByTestId('people.person.account.wave')).toHaveText(
      `Welle 1 · gesendet ${wave1.sentAt.split(',')[0]} · angenommen 17.09.2026`,
    );
    await expect(page.getByTestId('people.person.reinvite')).toHaveCount(0);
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
      await expect(count).toHaveText(`${wave1.undeliverable} E-Mails unzustellbar`);

      // A wave from the people list: the SMTP server answers 550 for his address.
      await page.goto('/people?kind=guardians');
      await page.getByTestId('people.list.search').fill(besim.name);
      const row = page.getByTestId('people.list.row');
      // The search narrows the list asynchronously; a locator over several rows is a strict-mode error, not a retry.
      await expect(row).toHaveCount(1);
      await expect(row.getByTestId('people.list.status.chip')).toHaveText('Eingeladen');
      await row.getByTestId('people.list.select').check();
      await page.getByTestId('people.list.invite').click();
      await expect(page.getByTestId('people.list.sent')).toHaveText('1 Einladung gesendet');
      await server.quiesce();
      expect(await mail.to(besim.email)).toEqual([]);
      await expect(row.getByTestId('people.list.status.chip')).toHaveText('E-Mail unzustellbar');
      await expect(count).toHaveText(`${wave1.undeliverable + 1} E-Mails unzustellbar`);
      await shot('UJ-17.S16', 'People');
      await shot('UJ-17.S16', 'Dashboard', dashboard);

      // The wave counts 1 under Unzustellbar with Adressen prüfen.
      await page.goto('/people/invitations');
      const third = waveRow(page, 3);
      await expect(third.getByTestId('people.invitations.wave.undeliverable')).toHaveText('1');
      await expect(third.getByTestId('people.invitations.wave.open')).toHaveText('0');
      await shot('UJ-17.S16', 'Invitations');
      await third.getByTestId('people.invitations.wave.checkAddresses').click();
      await expect(page).toHaveURL('/people?status=undeliverable&kind=guardians');
      await expect(page.getByTestId('people.list.name').locator('.sk-pp-name-main')).toHaveText(
        [besim, ...undeliverable].map((g) => g.name),
      );

      // She corrects the address: Noch nicht eingeladen, and the dashboard count drops.
      await page.getByTestId('people.list.name').first().click();
      await expect(page.getByTestId('people.person.account.status')).toHaveText('E-Mail unzustellbar');
      await page.getByTestId('people.person.newEmail').fill(corrected);
      await shot('UJ-17.S16', 'PersonDetail');
      await page.getByTestId('people.person.correctEmail.save').click();
      await expect(page.getByTestId('people.person.account.status')).toHaveText('Noch nicht eingeladen');
      await expect(page.getByTestId('people.person.correctEmail')).toHaveCount(0);
      await expect(count).toHaveText(`${wave1.undeliverable} E-Mails unzustellbar`);

      // The next wave reaches him at the new address.
      await page.goto('/people/invitations');
      await page.getByTestId('people.invitations.pick.guardians').check();
      await expect(
        page.getByTestId('people.invitations.recipient').getByTestId('people.invitations.recipient.email'),
      ).toHaveText([corrected, helene.email]);
      await page.getByTestId('people.invitations.send').click();
      await expect(page.getByTestId('people.invitations.sent')).toHaveText('Welle 4 gesendet: 2 Einladungen');
      await server.quiesce();
      expect(await mail.to(corrected)).toHaveLength(1);
      await expect(waveRow(page, 4).getByTestId('people.invitations.wave.undeliverable')).toHaveText('0');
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
      '1 Einladung geht als neue Welle raus. 1 ohne Login (unter der Login-Stufe): Hier werden die Eltern eingeladen.',
    );
    await expect(page.getByTestId('people.list.invite')).toHaveText('Einladung senden (1)');
    await shot('UJ-17.E11', 'People');
    await page.getByTestId('people.list.invite').click();
    await expect(page.getByTestId('people.list.sent')).toHaveText('1 Einladung gesendet');

    // The wave went out: Luca alone, Welle 3. Then the last guardian waiting gets hers.
    await page.getByTestId('people.tab.invitations').click();
    await expect(page).toHaveURL('/people/invitations');
    const third = waveRow(page, 3);
    await expect(third.getByTestId('people.invitations.wave.sent')).toHaveText('1');
    await expect(third.getByTestId('people.invitations.wave.groups')).toHaveText('Schülerinnen und Schüler');
    await page.getByTestId('people.invitations.pick.guardians').check();
    await page.getByTestId('people.invitations.send').click();
    await expect(page.getByTestId('people.invitations.sent')).toHaveText('Welle 4 gesendet: 1 Einladung');

    // Nobody waits: the page says so and leads to the import.
    await expect(page.getByTestId('people.invitations.allDone.text')).toHaveText('Niemand wartet auf eine Einladung.');
    await expect(page.getByTestId('people.invitations.import')).toHaveAttribute('href', '/people/import');
    await expect(page.getByTestId('people.invitations.allInvited')).toHaveText([
      'Alle eingeladen',
      'Alle eingeladen',
      'Alle eingeladen',
      'Alle eingeladen',
    ]);
    await shot('UJ-17.E11', 'Invitations');
    await server.quiesce();
  });
});

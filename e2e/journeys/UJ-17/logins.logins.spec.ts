import { readFile } from 'node:fs/promises';
import { expect, test } from '../../fixtures';
import { notices, noticeTexts } from '../../fixtures/decide';
import { downloadOf, pdfPageLines } from '../../fixtures/exports';
import { codeOf, confirmFactor, studentId, withRpc } from '../../fixtures/health';
import {
  LOGINS,
  enterLogin,
  firstOf,
  logRows,
  lookAway,
  openChild,
  openLogins,
  reveal,
  row,
  serviceIds,
} from '../../fixtures/logins';
import { signIn, useSession } from '../../fixtures/login';
import { createNextYear, importRoster } from '../../fixtures/next-school-year';
import { noraAccepts } from '../../fixtures/planner';
import { PETRA } from '../../fixtures/deputy';
import { seed } from '../../fixtures/seed';
import { enter, onDay } from '../../fixtures/year-report';

// UJ-17.S130 to S136, S138, S139, S180, E130, E132, E134, E138, E139: the logins of the children for the external services of the school (issue #398, feature logins; boards Logins,
// LoginEntry, LoginServices, LoginLog, LoginSlipPdf). Karin Tobler, Andrea Brunner and Lukas Meier use the sessions of the setup project; everybody else
// signs in for real.

const { mirjam, lukas, marc } = seed.people;
const COVERED = '••••••••';

test.describe('UJ-17 the logins of the children', () => {
  test('Karin adds a service with its fields for one level; it appears for the children of that level alone @UJ-17.S130 @phone', async ({
    page,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openLogins(page);
    await expect(row(page, 'Keller Leo').getByTestId('logins.row.state')).toHaveText('1 von 1 vollständig');
    await page.getByTestId('logins.services').click();
    await expect(page.getByTestId('service.title')).toHaveText([LOGINS.account, LOGINS.typing]);
    await expect(page.getByTestId('service.children').first()).toHaveText('bei 3 Kindern eingetragen');
    await shot('UJ-17.S130', 'LoginServices');

    await page.getByTestId('service.add').click();
    await page.getByTestId('service.save').click();
    await expect(page.getByTestId('service.form')).toContainText('Gib dem Dienst einen Namen.');
    await page.getByTestId('service.name').fill('Bibliothek');
    await page.getByTestId('service.address').fill('https://bibliothek.example.ch');
    await page.getByTestId('service.allLevels').uncheck();
    await page.getByLabel(LOGINS.upperLevel).check();
    await expect(page.getByTestId('service.field.secret').nth(1)).toBeChecked();
    await page.getByTestId('service.field.name').first().fill('Kartennummer');
    await page.getByTestId('service.field.name').nth(1).fill('PIN');
    await shot('UJ-17.S130', 'LoginServices');
    await page.getByTestId('service.save').click();
    await expect(page.getByTestId('service.saved')).toHaveText('Bibliothek gespeichert');
    const added = page.getByTestId('service').filter({ hasText: 'Bibliothek' });
    await expect(added.getByTestId('service.levels')).toHaveText(LOGINS.upperLevel);
    await expect(added.getByTestId('service.fields')).toHaveText('Kartennummer, PIN (verdeckt)');

    await page.getByTestId('service.back').click();
    await expect(row(page, 'Keller Norah').getByTestId('logins.row.state')).toHaveText('2 von 3 vollständig');
    await expect(row(page, 'Keller Leo').getByTestId('logins.row.state')).toHaveText('1 von 1 vollständig');
  });

  test('Lukas enters a class: he pastes a column, lets the missing passwords be made up and saves once @UJ-17.S131 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'andrea');
    await openLogins(office);
    await expect(row(office, 'Roth Mia').getByTestId('logins.row.state')).toHaveText('0 von 2 vollständig');

    await useSession(page, 'lukas');
    await openLogins(page);
    await page.getByTestId('logins.enter').click();
    await page.getByTestId('entry.service').selectOption({ label: LOGINS.account });
    await expect(page.getByTestId('entry.row')).toHaveCount(10);
    await page.getByTestId('entry.class').selectOption({ label: 'OS 8/9' });
    await expect(page.getByTestId('entry.row.name')).toHaveText(['Flury Jonas', 'Roth Mia']);
    // Jonas has a login: his password is not in the table, and the button asks only for Mia's.
    await expect(page.getByTestId('entry.input').first()).toHaveValue(LOGINS.jonas.user);
    await expect(page.getByTestId('entry.input').nth(1)).toHaveValue('');
    await expect(page.getByTestId('entry.input').nth(1)).toHaveAttribute('placeholder', 'gespeichert');
    await page.getByTestId('entry.input').first().focus();
    await page
      .getByTestId('entry.input')
      .first()
      .evaluate((input) => {
        const data = new DataTransfer();
        data.setData('text/plain', 'jonas.flury\r\nmia.roth\r\n');
        input.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
      });
    await expect(page.getByTestId('entry.note')).toHaveText('2 Zeilen eingefügt, ab Flury Jonas.');
    await page.getByTestId('entry.makeUp').click();
    await expect(page.getByTestId('entry.input').nth(3)).toHaveValue(/^[A-Z][a-z]{3}-[a-z]{4}-\d\d$/);
    // An empty cell of a pasted column and a space delete nothing; the count says what is new.
    await page.getByTestId('entry.input').first().fill(' ');
    await page.getByTestId('entry.input').first().blur();
    await expect(page.getByTestId('entry.input').first()).toHaveValue(LOGINS.jonas.user);
    await expect(page.getByTestId('entry.count')).toHaveText('Neu: 2. Geändert: 0. Unverändert: 2.');
    await shot('UJ-17.S131', 'LoginEntry');
    // Another class hides both rows and loses nothing of them.
    await page.getByTestId('entry.class').selectOption({ label: 'OS 7/8' });
    await expect(page.getByTestId('entry.count')).toContainText('Davon durch die Auswahl verborgen: 1.');
    await page.getByTestId('entry.save').click();
    await expect(page.getByTestId('entry.saved')).toHaveText('Bei einem Kind gespeichert');
    await expect(row(office, 'Roth Mia').getByTestId('logins.row.state')).toHaveText('1 von 2 vollständig');
    await page.getByTestId('entry.class').selectOption({ label: 'OS 8/9' });

    // Whoever leaves with something typed is asked first.
    await page.getByTestId('entry.input').nth(2).fill('mia');
    await page.getByTestId('entry.back').click();
    await page.getByTestId('shell.leave.stay').click();
    await expect(page.getByTestId('entry.input').nth(2)).toHaveValue('mia');
    await page.getByTestId('entry.back').click();
    await page.getByTestId('shell.leave.go').click();
    await expect(page.locator('h1')).toHaveText('Passwörter Übersicht');
    await server.quiesce();
  });

  test('Lukas looks up Nora’s password with his second factor; after a minute it is covered again, and so when nobody looks @UJ-17.S132 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await useSession(page, 'lukas');
    await page.clock.install({ time: await server.clock.now() });
    await openLogins(page);
    await server.clock.advance('12m');
    await page.getByTestId('logins.search').fill('nor kel');
    await expect(page.getByTestId('logins.row.name')).toHaveText(['Keller Norah']);
    const part = await openChild(page, 'Keller Norah', LOGINS.account);
    await expect(row(page, 'Keller Norah').getByTestId('login.control')).toContainText('14.03.2012');
    await expect(part.getByTestId('login.address')).toHaveAttribute('href', LOGINS.accountAddress);
    await expect(part.getByTestId('login.text').first()).toHaveText(LOGINS.nora.user);
    const word = part.getByTestId('login.text').nth(1);
    await expect(word).toContainText(COVERED);
    await part.getByTestId('login.reveal').click();
    await confirmFactor(page, server, lukas.email, 'lukas');
    await expect(word).toHaveText(LOGINS.nora.covered);
    await expect(part.getByTestId('login.minute')).toBeVisible();
    // The other service stays covered: every look is one of its own.
    await expect(page.getByTestId('login.minute')).toHaveCount(1);
    await shot('UJ-17.S132', 'Logins');
    // The browser prints nothing of it: a sheet of the page would be a slip that no log knows.
    await page.emulateMedia({ media: 'print' });
    await expect(page.getByTestId('logins.paper')).toContainText('Diese Seite lässt sich nicht drucken.');
    await expect(word).toBeHidden();
    await expect(page.getByTestId('login.control')).toBeHidden();
    await page.emulateMedia({ media: 'screen' });
    await page.clock.fastForward('01:00');
    await expect(word).toContainText(COVERED);
    await part.getByTestId('login.reveal').click();
    await expect(word).toHaveText(LOGINS.nora.covered); // no code within ten minutes
    await lookAway(page);
    await expect(word).toContainText(COVERED);
    expect(await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }]))).not.toContain(
      LOGINS.nora.covered,
    );
    expect(page.url()).not.toContain(LOGINS.nora.covered);

    const office = await newPage();
    await useSession(office, 'karin');
    await office.goto('/logins/log');
    await expect(office.getByTestId('log.row')).toHaveCount(2);
    expect(await logRows(office)).toEqual([
      'Lukas Meier | Angesehen | Norah Keller | Lernplattform',
      'Lukas Meier | Angesehen | Norah Keller | Lernplattform',
    ]);
    await expect(office.getByTestId('log.row.why')).toHaveText(['Coach', 'Coach']);
  });

  test('Nora looks up her own login at home and her mother those of both children; neither changes them, and she prints Leo’s slip @UJ-17.S133 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    await noraAccepts(office, page, server, mail);
    await openLogins(page);
    await expect(page.getByTestId('logins.child.name')).toHaveText(['Norah Keller']);
    await expect(page.getByTestId('login.name')).toHaveText([LOGINS.account, LOGINS.typing]);
    await page.getByTestId('login.reveal').nth(1).click();
    await expect(page.getByTestId('login.value').filter({ hasText: LOGINS.plainField })).toContainText(
      LOGINS.noraTyping.plain,
    );
    await expect(page.getByTestId('login.text').getByText(LOGINS.noraTyping.covered)).toBeVisible();
    for (const id of ['login.edit', 'login.print', 'login.control']) await expect(page.getByTestId(id)).toHaveCount(0);
    await shot('UJ-17.S133', 'Logins');

    const mother = await newPage();
    await signIn(mother, server, mail, mirjam.email);
    await openLogins(mother);
    await expect(mother.getByTestId('logins.child.name')).toHaveText(['Leo Keller', 'Norah Keller']);
    await mother.getByTestId('login.reveal').first().click();
    await expect(mother.getByTestId('login.text').getByText(LOGINS.leo.covered)).toBeVisible();
    for (const id of ['login.edit', 'login.control']) await expect(mother.getByTestId(id)).toHaveCount(0);
    const slip = await downloadOf(mother, () => mother.getByTestId('login.print').first().click());
    expect(slip.suggestedFilename()).toBe('zugangsdaten.pdf');
    const [lines, ...more] = pdfPageLines(await readFile(await slip.path()));
    expect(more).toEqual([]);
    expect(lines).toEqual(expect.arrayContaining(['Leo Keller', LOGINS.leo.user, LOGINS.leo.covered]));
    await expect(mother.getByTestId('login.printed')).toBeVisible();

    // The coach changes Nora's password: both are told, without the password, and the open pages follow. What is uncovered elsewhere stays.
    await page.getByTestId('login.reveal').first().click();
    await expect(page.getByTestId('login.minute')).toHaveCount(2);
    const coach = await newPage();
    await useSession(coach, 'lukas');
    await openLogins(coach);
    const part = await openChild(coach, 'Keller Norah', LOGINS.account);
    await part.getByTestId('login.edit').click();
    await part.getByTestId('login.input').nth(1).fill('Neu-4711');
    await part.getByTestId('login.save').click();
    await expect(coach.getByTestId('login.saved')).toHaveText('Zugangsdaten für Lernplattform gespeichert');
    await expect(page.getByTestId('login.text').getByText(LOGINS.nora.covered)).toHaveCount(0);
    await expect(page.getByTestId('login.text').getByText(LOGINS.noraTyping.covered)).toBeVisible();
    await expect(mother.getByTestId('login.text').getByText(LOGINS.leo.covered)).toBeVisible();
    await page.getByTestId('login.reveal').first().click();
    await expect(page.getByTestId('login.text').getByText('Neu-4711')).toBeVisible();
    await server.quiesce();
    await mother.goto('/notifications');
    await expect(mother.getByTestId('notifications.entry')).toHaveCount(1);
    expect(await noticeTexts(mother)).toEqual([
      expect.stringContaining('Die Zugangsdaten von Norah für Lernplattform wurden geändert'),
    ]);
    const mails = JSON.stringify(await notices(mail, mirjam.email));
    expect(mails).toContain('Zugangsdaten');
    for (const word of ['Neu-4711', 'Norah', LOGINS.account]) expect(mails).not.toContain(word);
  });

  test('Andrea prints the slips of a class: a page for each child with her name and logins, and who has none is named @UJ-17.S134 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await useSession(page, 'andrea');
    await openLogins(page);
    await expect(page.getByTestId('logins.printClass')).toHaveCount(0);
    await page.getByTestId('lists.filter.level').selectOption({ label: LOGINS.upperLevel });
    await expect(row(page, 'Keller Leo')).toHaveCount(0);
    await page.getByTestId('logins.filter.class').selectOption({ label: 'OS 8/9' });
    await withRpc(page, server, async (rpc) => {
      const mia = await studentId(rpc, 'Mia Roth');
      const services = await serviceIds(rpc);
      await enterLogin(rpc, mia, services[LOGINS.account]!, 'mia.roth', 'Neu-4711');
    });
    const file = await downloadOf(page, () => page.getByTestId('logins.printClass').click());
    expect(file.suggestedFilename()).toBe('zugangsdaten.pdf');
    expect(pdfPageLines(await readFile(await file.path()))).toEqual([
      [
        'Jonas Flury',
        'Zugangsdaten',
        LOGINS.account,
        LOGINS.accountAddress,
        LOGINS.userField,
        LOGINS.jonas.user,
        LOGINS.coveredField,
        LOGINS.jonas.covered,
      ],
      [
        'Mia Roth',
        'Zugangsdaten',
        LOGINS.account,
        LOGINS.accountAddress,
        LOGINS.userField,
        'mia.roth',
        LOGINS.coveredField,
        'Neu-4711',
      ],
    ]);
    await expect(page.getByTestId('logins.printed')).toContainText('hole das Papier gleich ab');
    await expect(page.getByTestId('logins.without')).toContainText('Yara Sommer');
    await expect(page.getByTestId('logins.without')).not.toContainText('Mia Roth');
    await shot('UJ-17.S134', 'Logins');

    // The slip of one child, to hand out.
    await openChild(page, 'Flury Jonas', LOGINS.account);
    const slip = await downloadOf(page, () => page.getByTestId('login.print').click());
    expect(pdfPageLines(await readFile(await slip.path())).map((l) => l[0])).toEqual(['Jonas Flury']);
    await expect(page.getByTestId('login.printed')).toBeVisible();

    // The list opens on the level she chose last, on every device (REQ-CUST-GOV-050).
    const other = await newPage();
    await useSession(other, 'andrea');
    await openLogins(other);
    await expect(other.getByTestId('lists.filter.level').locator('option:checked')).toHaveText(LOGINS.upperLevel);
    await expect(row(other, 'Keller Leo')).toHaveCount(0);
  });

  test('the log says who did what with whose login; Karin and Marc read it, and somebody who goes through a class stands out @UJ-17.S135 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await useSession(page, 'karin');
    const ids = await withRpc(page, server, async (rpc) => ({
      services: await serviceIds(rpc),
      nora: await studentId(rpc, 'Norah Keller'),
      jonas: await studentId(rpc, 'Jonas Flury'),
      leo: await studentId(rpc, 'Leo Keller'),
    }));
    const coach = await newPage();
    await useSession(coach, 'lukas');
    await withRpc(coach, server, async (rpc) => {
      for (const child of [ids.nora, ids.jonas, ids.leo]) {
        await reveal(rpc, child, ids.services[LOGINS.account]!);
        await server.clock.advance('10s');
      }
    });
    // Karin goes through eleven children in one morning: the number stands out.
    await withRpc(page, server, async (rpc) => {
      const names = (await firstOf(rpc)).filter((id) => ![ids.nora, ids.jonas, ids.leo].includes(id)).slice(0, 11);
      for (const id of names) await enterLogin(rpc, id, ids.services[LOGINS.account]!, 'kind', 'Neu-4711');
      for (const id of names) await reveal(rpc, id, ids.services[LOGINS.account]!);
    });
    await page.goto('/logins/log');
    await page.getByTestId('log.person').selectOption({ label: 'Karin Tobler' });
    await expect(page.getByTestId('log.row')).toHaveCount(22);
    await expect(page.getByTestId('log.row.day').first()).toHaveText('an diesem Tag bei 11 Kindern');
    await expect(page.getByTestId('log.row.day').first()).toHaveClass(/sk-strong/);
    await expect(page.getByTestId('log.row.role').first()).toHaveText('Schulleitung');
    await expect(page.getByTestId('log.row.why').first()).toHaveText('Sekretariat oder Schulleitung');
    await page.getByTestId('log.person').selectOption({ label: 'Lukas Meier' });
    await expect(page.getByTestId('log.row')).toHaveCount(3);
    await expect(page.getByTestId('log.row.role')).toHaveText(['Lehrperson', 'Lehrperson', 'Lehrperson']);
    await expect(page.getByTestId('log.row.why')).toHaveText(['Coach', 'Coach', 'Coach']);
    expect(await logRows(page)).toEqual([
      'Lukas Meier | Angesehen | Leo Keller | Lernplattform',
      'Lukas Meier | Angesehen | Jonas Flury | Lernplattform',
      'Lukas Meier | Angesehen | Norah Keller | Lernplattform',
    ]);
    await expect(page.getByTestId('log.row.day').first()).toHaveText('an diesem Tag bei 3 Kindern');
    await expect(page.getByTestId('log.row.at').first()).toHaveText('11.01.2027, 08:00');
    await page.getByTestId('log.child').selectOption({ label: 'Jonas Flury' });
    await expect(page.getByTestId('log.row')).toHaveCount(1);
    await shot('UJ-17.S135', 'LoginLog');

    const dpo = await newPage();
    await signIn(dpo, server, mail, marc.email);
    await dpo.goto('/logins/log');
    await expect(dpo.getByTestId('log.row')).toHaveCount(25);
    await expect(dpo.locator('main')).not.toContainText(LOGINS.nora.covered);
    // The log is all he has: the overview is none of his pages, and the calls are refused.
    await dpo.goto('/logins');
    await expect(dpo.getByTestId('logins.list')).toHaveCount(0);
    expect(await withRpc(dpo, server, (rpc) => codeOf(reveal(rpc, ids.nora, ids.services[LOGINS.account]!)))).toBe(7);
  });

  test('Karin keeps only changes in the log: uncovering and a slip leave no entry, a new password does @UJ-17.S180 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await useSession(page, 'karin');
    const ids = await withRpc(page, server, async (rpc) => ({
      account: (await serviceIds(rpc))[LOGINS.account]!,
      nora: await studentId(rpc, 'Norah Keller'),
    }));
    const coach = await newPage();
    await useSession(coach, 'lukas');
    await openLogins(coach);
    await expect(coach.getByTestId('logins.lead')).toHaveText(
      'Zugangsdaten der Kinder für die Dienste der Schule. Ein Passwort erscheint erst, wenn du es aufdeckst, und jedes Aufdecken steht im Protokoll.',
    );
    await page.goto('/logins/services');
    await expect(page.getByTestId('service.logReads')).toBeChecked();
    await page.getByTestId('service.logReads').click();
    await expect(page.getByTestId('service.saved')).toHaveText(
      'Aufdecken und Drucken stehen ab jetzt nicht mehr im Protokoll.',
    );
    await expect(page.getByTestId('service.logReads')).not.toBeChecked();
    await shot('UJ-17.S180', 'LoginServices');

    await openLogins(coach);
    const part = await openChild(coach, 'Keller Norah', LOGINS.account);
    // The list has loaded: before it the page does not know the setting.
    await expect(coach.getByTestId('logins.lead')).toHaveText(
      'Zugangsdaten der Kinder für die Dienste der Schule. Ein Passwort erscheint erst, wenn du es aufdeckst.',
    );
    await part.getByTestId('login.reveal').click();
    await expect(part.getByTestId('login.text').getByText(LOGINS.nora.covered)).toBeVisible();
    await downloadOf(coach, () => coach.getByTestId('login.print').click());
    await withRpc(coach, server, (rpc) => enterLogin(rpc, ids.nora, ids.account, 'nora.keller', 'Neu-4711'));

    await page.goto('/logins/log');
    await expect(page.locator('main')).toContainText(
      'Wer wann welche Zugangsdaten eingetragen, geändert oder gelöscht hat.',
    );
    expect(await logRows(page)).toEqual(['Lukas Meier | Geändert | Norah Keller | Lernplattform']);
    await shot('UJ-17.S180', 'LoginLog');
    await page.goto('/audit');
    await expect(page.locator('main')).toContainText('Zugangsdaten: Aufdecken und Drucken stehen nicht im Protokoll');
    await shot('UJ-17.S180', 'AuditTrail');
  });

  test('Karin removes a service: the question names the children, and Nora’s open page loses it @UJ-17.S136 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const child = await newPage();
    await useSession(page, 'karin');
    await noraAccepts(page, child, server, mail);
    await openLogins(child);
    await expect(child.getByTestId('login.name')).toHaveText([LOGINS.account, LOGINS.typing]);
    await page.goto('/logins/services');
    const account = page.getByTestId('service').filter({ hasText: LOGINS.account });
    await account.getByTestId('service.remove').click();
    await expect(account.getByTestId('service.removing')).toContainText(
      'Damit werden die Zugangsdaten von 3 Kindern für diesen Dienst gelöscht.',
    );
    await shot('UJ-17.S136', 'LoginServices');
    await account.getByTestId('service.remove.cancel').click();
    await expect(account.getByTestId('service.children')).toHaveText('bei 3 Kindern eingetragen');
    await account.getByTestId('service.remove').click();
    await account.getByTestId('service.remove.go').click();
    await expect(page.getByTestId('service.title')).toHaveText([LOGINS.typing]);
    await expect(child.getByTestId('login.name')).toHaveText([LOGINS.typing]);
    await page.goto('/audit');
    await expect(page.locator('main')).toContainText(`Dienst mit allen Zugangsdaten entfernt: ${LOGINS.account}`);
  });

  test('Lukas empties a field of one child and lets a password be made up for another; each only when he says so @UJ-17.S138 @phone', async ({
    page,
    shot,
  }) => {
    await useSession(page, 'lukas');
    await openLogins(page);
    const part = await openChild(page, 'Flury Jonas', LOGINS.account);
    await part.getByTestId('login.edit').click();
    // Nothing typed is no wish to delete.
    await part.getByTestId('login.input').first().fill('');
    await part.getByTestId('login.save').click();
    await expect(part.getByTestId('login.text').first()).toHaveText(LOGINS.jonas.user);
    await part.getByTestId('login.edit').click();
    await part.getByTestId('login.clear').first().check();
    await part.getByTestId('login.clear').nth(1).check();
    await part.getByTestId('login.makeUp').click();
    await expect(part.getByTestId('login.clear').nth(1)).not.toBeChecked();
    const made = await part.getByTestId('login.input').nth(1).inputValue();
    expect(made).toMatch(/^[A-Z][a-z]{3}-[a-z]{4}-\d\d$/);
    await shot('UJ-17.S138', 'Logins');
    // Another child asks before what is typed is lost.
    await row(page, 'Keller Norah').getByTestId('logins.open').click();
    await expect(page.getByTestId('shell.leave')).toContainText('noch nicht gespeichert');
    await page.getByTestId('shell.leave.stay').click();
    await part.getByTestId('login.save').click();
    await expect(page.getByTestId('login.saved')).toBeVisible();
    await expect(part.getByTestId('login.text').first()).toHaveText('nicht eingetragen');
    await part.getByTestId('login.reveal').click();
    await expect(part.getByTestId('login.text').nth(1)).toHaveText(made);
    await expect(row(page, 'Flury Jonas').getByTestId('logins.row.state')).toHaveText('0 von 2 vollständig');
  });

  test('Karin takes a field from a service and gives it to another level: she is asked with the number, and Nora keeps what is stored @UJ-17.S139 @phone', async ({
    page,
    shot,
  }) => {
    await useSession(page, 'karin');
    await page.goto('/logins/services');
    const typing = page.getByTestId('service').filter({ hasText: LOGINS.typing });
    await typing.getByTestId('service.edit').click();
    await expect(page.getByTestId('service.field.secret').nth(1)).toBeDisabled();
    await expect(page.getByTestId('service.duty')).toContainText('klärt die Schule selbst');
    await page.getByTestId('service.field.remove').nth(2).click();
    await page.getByLabel(LOGINS.upperLevel).uncheck();
    await page.getByLabel('Primarschule').check();
    await page.getByTestId('service.save').click();
    await expect(page.getByTestId('service.ask')).toHaveText(
      `Das Feld «${LOGINS.plainField}» ist bei 1 Kind ausgefüllt. Beim Speichern wird dieser Eintrag gelöscht.`,
    );
    await shot('UJ-17.S139', 'LoginServices');
    await page.getByTestId('service.save').click();
    await expect(typing.getByTestId('service.fields')).toHaveText('Benutzername, Passwort (verdeckt)');
    await page.getByTestId('service.back').click();
    const part = await openChild(page, 'Keller Norah', LOGINS.typing);
    await expect(part.getByTestId('login.outside')).toHaveText('gilt nicht für diese Stufe');
    await expect(part.getByTestId('login.value')).toHaveCount(2);
    await shot('UJ-17.S139', 'Logins');
  });

  test('Petra finds a child she does not teach by name only, with who helps; the calls are refused @UJ-17.E130', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    const ids = await withRpc(office, server, async (rpc) => ({
      services: await serviceIds(rpc),
      nora: await studentId(rpc, 'Norah Keller'),
    }));
    await signIn(page, server, mail, PETRA.email);
    await openLogins(page);
    // Her eleven coachees and nobody else.
    await expect(page.getByTestId('logins.row')).toHaveCount(11);
    await page.getByTestId('logins.search').fill('kell');
    await expect(page.getByTestId('logins.row.name')).toHaveText(['Keller Leo', 'Keller Norah']);
    await expect(page.getByTestId('logins.row.other')).toHaveText([
      'Das Sekretariat oder der Coach kann weiterhelfen.',
      'Das Sekretariat oder der Coach kann weiterhelfen.',
    ]);
    await expect(page.getByTestId('logins.open')).toHaveCount(0);
    await shot('UJ-17.E130', 'Logins');
    expect(await withRpc(page, server, (rpc) => codeOf(reveal(rpc, ids.nora, ids.services[LOGINS.account]!)))).toBe(7);
  });

  test('Lukas and Andrea change the same password: the slower save is refused and keeps what was typed until the new state is loaded @UJ-17.E132', async ({
    page,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'andrea');
    await openLogins(office);
    const theirs = await openChild(office, 'Keller Norah', LOGINS.account);
    await useSession(page, 'lukas');
    await openLogins(page);
    const part = await openChild(page, 'Keller Norah', LOGINS.account);
    await part.getByTestId('login.edit').click();
    await part.getByTestId('login.input').nth(1).fill('Neu-Lukas');
    await theirs.getByTestId('login.edit').click();
    await theirs.getByTestId('login.input').nth(1).fill('Neu-Andrea');
    await theirs.getByTestId('login.save').click();
    await expect(office.getByTestId('login.saved')).toBeVisible();

    await part.getByTestId('login.save').click();
    await expect(part.getByTestId('login.notSaved')).toContainText('Inzwischen hat jemand anderes');
    await expect(part.getByTestId('login.input').nth(1)).toHaveValue('Neu-Lukas');
    await shot('UJ-17.E132', 'Logins');
    await part.getByTestId('login.notSaved.reload').click();
    await expect(part.getByTestId('login.input').nth(1)).toHaveValue('');
    await part.getByTestId('login.cancel').click();
    await part.getByTestId('login.reveal').click();
    await expect(part.getByTestId('login.text').nth(1)).toHaveText('Neu-Andrea');

    // The same in the table of a class: what others did not touch stays typed, the other row is marked.
    await page.getByTestId('logins.enter').click();
    await page.getByTestId('entry.service').selectOption({ label: LOGINS.account });
    const typed = (name: string) =>
      page.getByTestId('entry.row').filter({ hasText: name }).getByTestId('entry.input').nth(1);
    await typed('Keller Norah').fill('Neu-Lukas');
    await typed('Roth Mia').fill('Neu-4711');
    await theirs.getByTestId('login.edit').click();
    await theirs.getByTestId('login.input').nth(1).fill('Neu-Andrea-2');
    await theirs.getByTestId('login.save').click();
    await expect(office.getByTestId('login.saved')).toBeVisible();
    await page.getByTestId('entry.save').click();
    await page.getByTestId('entry.notSaved.reload').click();
    await expect(page.getByTestId('entry.row.changed')).toHaveText('inzwischen geändert');
    await expect(typed('Keller Norah')).toHaveValue('');
    await expect(typed('Roth Mia')).toHaveValue('Neu-4711');
    await shot('UJ-17.E132', 'LoginEntry');
  });

  test('Mirjam signed in a while ago: uncovering asks her to sign in again, and then it opens @UJ-17.E134', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await signIn(page, server, mail, mirjam.email);
    await openLogins(page);
    await server.clock.advance('11m');
    await page.getByTestId('login.reveal').first().click();
    await expect(page.getByTestId('login.again')).toContainText('Melde dich neu an');
    await expect(page.getByTestId('login.text').getByText(LOGINS.leo.covered)).toHaveCount(0);
    await shot('UJ-17.E134', 'Logins');
    await page.getByTestId('login.again.go').click();
    await expect(page).toHaveURL(/\/login$/);
    await signIn(page, server, mail, mirjam.email);
    await openLogins(page);
    await page.getByTestId('login.reveal').first().click();
    await expect(page.getByTestId('login.text').getByText(LOGINS.leo.covered)).toBeVisible();

    // Within the minute she signs out: the password leaves the page with her, the way back shows nothing, and after a new sign-in it is covered.
    await page.getByTestId('shell.account.open').click();
    await page.getByTestId('shell.account.signout').click();
    await expect(page).toHaveURL('/login');
    await expect(page.locator('body')).not.toContainText(LOGINS.leo.covered);
    await page.goBack();
    await expect(page).toHaveURL('/login');
    await expect(page.locator('body')).not.toContainText(LOGINS.leo.covered);
    await signIn(page, server, mail, mirjam.email);
    await openLogins(page);
    await expect(page.getByTestId('login.reveal').first()).toBeVisible();
    await expect(page.getByTestId('login.text').nth(1)).toContainText(COVERED);
    await expect(page.getByTestId('login.text').getByText(LOGINS.leo.covered)).toHaveCount(0);
  });

  test('Nora has left: Karin still opens her logins, with the day they are deleted; her coach does not @UJ-17.E138', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    // The new school year is imported without her. A month after it began that is certain.
    await useSession(page, 'karin');
    await createNextYear(page, server);
    await onDay(server, '2027-08-17T08:00:00+02:00');
    await enter(page, server, mail, seed.people.karin.email);
    await importRoster(page, ['Norah Keller']);
    await openLogins(page);
    await expect(row(page, 'Keller Norah')).toBeVisible();
    await expect(row(page, 'Keller Norah').getByTestId('logins.row.left')).toHaveCount(0);
    await onDay(server, '2027-09-16T08:00:00+02:00');
    await enter(page, server, mail, seed.people.karin.email);
    await openLogins(page);
    const nora = row(page, 'Keller Norah');
    await expect(nora.getByTestId('logins.row.left')).toHaveText('Ausgetreten am 02.07.2027');
    const part = await openChild(page, 'Keller Norah', LOGINS.account);
    await expect(nora.getByTestId('logins.row.deleted')).toContainText('werden am 16.10.2027 gelöscht');
    await part.getByTestId('login.reveal').click();
    await expect(part.getByTestId('login.text').nth(1)).toHaveText(LOGINS.nora.covered);
    await shot('UJ-17.E138', 'Logins');
    const coach = await newPage();
    await enter(coach, server, mail, lukas.email);
    await openLogins(coach);
    await expect(coach.getByTestId('logins.row').first()).toBeVisible();
    await expect(row(coach, 'Keller Norah')).toHaveCount(0);
  });
});

test.describe('UJ-17 the logins of the children on the public demo', () => {
  test.use({ demo: true });

  test('the demo warns before anybody types a real password, on every page of the logins @UJ-17.E139', async ({
    page,
    shot,
  }) => {
    await page.goto('/demo');
    await page.getByTestId('auth.demo.pick-UP-09').click();
    await expect(page).toHaveURL('/overview');
    for (const path of ['/logins', '/logins/enter', '/logins/services']) {
      await page.goto(path);
      await expect(page.getByTestId('logins.demo')).toHaveText(
        'Diese Demo ist öffentlich. Trage hier keine echten Passwörter ein.',
      );
    }
    await page.goto('/logins');
    await expect(page.getByTestId('logins.row.state').first()).toContainText('vollständig');
    await shot('UJ-17.E139', 'Logins');
  });
});

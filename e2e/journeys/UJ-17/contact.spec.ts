import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind, PhoneKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: contact and statistics data (slice 1A.10, boards PersonEdit, PersonDetail, People). The
// office keeps a family's address and phone numbers and a student's data for the official
// statistics, exports a class list and prints any screen. The AHV number is the published example
// of the Central Compensation Office; nobody is notified of any of it (PROFILES §3).

const people = MasterDataServiceDefinition;
const roster = seed.roster;
const mirjam = seed.people.mirjam;
const nora = roster.students.find((s) => s.persona === seed.people.nora.persona)!;
const leo = roster.students.find((s) => s.firstName === 'Leo' && s.lastName === mirjam.lastName)!;
const AHV = '756.1234.5678.97';
const os78 = 'OS 7/8';

type Methods = typeof people.methods;

/** A raw call of MasterDataService over the socket of a person; unset fields are empty. */
function call<M extends keyof Methods>(
  rpc: RawRpc,
  method: M,
  request: Parameters<Methods[M]['requestType']['fromPartial']>[0],
): Promise<ReturnType<Methods[M]['responseType']['fromPartial']>> {
  const m = people.methods[method];
  return firstValueFrom(
    rpc.transport.request(people, m, (m.requestType.fromPartial as (o: typeof request) => object)(request) as never),
  ) as never;
}

async function rowOf(rpc: RawRpc, kind: PersonKind, name: string) {
  const rows = (await call(rpc, 'listPeople', { kind, query: name, limit: 5 })).rows;
  const row = rows.find((r) => `${r.firstName} ${r.lastName}` === name);
  expect(row, `${name} is in the people list`).toBeDefined();
  return row!;
}

/** Opens a person's page from the people list (tab, search, the one row). */
async function openPerson(page: Page, tab: 'students' | 'guardians', name: string): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId(`people.list.group.${tab}`).click();
  await page.getByTestId('people.list.search').fill(name);
  await expect(page.getByTestId('people.list.row')).toHaveCount(1);
  await page.getByTestId('people.list.name').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(name);
}

/** The newest entry of the dashboard's audit trail (the school admin's). */
async function newestAudit(page: Page) {
  await page.getByTestId('shell.nav.overview').click();
  await expect(page).toHaveURL('/overview');
  return page.getByTestId('people.dashboard.audit.row').first();
}

/** Mirjam's address and numbers as the office enters them (UJ-17.S59). */
async function fillMirjam(page: Page, postalCode: string, work: string): Promise<void> {
  await page.getByTestId('people.person.edit').click();
  await expect(page.getByTestId('people.edit.title')).toHaveText(`${mirjam.name} bearbeiten`);
  await page.getByTestId('people.edit.street').fill('Seefeldstrasse');
  await page.getByTestId('people.edit.buildingNumber').fill('42');
  await page.getByTestId('people.edit.postalCode').fill(postalCode);
  await page.getByTestId('people.edit.town').fill('Zürich');
  await page.getByTestId('people.edit.country').selectOption({ label: 'Schweiz' });
  await page.getByTestId('people.edit.phone.MOBILE').fill('079 000 11 22');
  await page.getByTestId('people.edit.phone.WORK').fill(work);
}

test.describe('UJ-17 the office: contact and statistics data', () => {
  test("a student's data for the official statistics @UJ-17.S58", async ({ page, server, mail, shot }) => {
    await useSession(page, 'karin');
    await openPerson(page, 'students', nora.name);
    const stats = page.getByTestId('people.person.stats');
    await expect(stats.getByTestId('people.person.stats.ahv')).toHaveText('unbekannt');

    await page.getByTestId('people.person.edit').click();
    await expect(page.getByRole('group', { name: 'Angaben für die Statistik' })).toBeVisible();
    await page.getByTestId('people.edit.sex').selectOption({ label: 'weiblich' });
    await page.getByTestId('people.edit.nationality').selectOption({ label: 'Schweiz' });
    await page.getByTestId('people.edit.firstLanguage').selectOption({ label: 'Deutsch' });
    await page.getByTestId('people.edit.ahv').fill(AHV);
    await page.getByTestId('people.edit.curriculum').selectOption({ label: 'Regulärer Lehrplan' });
    // No imported value changes: no reason is asked for.
    await expect(page.getByTestId('people.edit.diff')).toHaveCount(0);
    await expect(page.getByTestId('people.edit.save')).toHaveText('Speichern');
    await shot('UJ-17.S58', 'PersonEdit');
    await page.getByTestId('people.edit.save').click();

    // The person page shows the five values; the AHV number only there.
    await expect(page).toHaveURL(/\/people\/[0-9a-f-]+$/);
    await expect(stats.getByTestId('people.person.stats.sex')).toHaveText('weiblich');
    await expect(stats.getByTestId('people.person.stats.nationality')).toHaveText('Schweiz');
    await expect(stats.getByTestId('people.person.stats.firstLanguage')).toHaveText('Deutsch');
    await expect(stats.getByTestId('people.person.stats.ahv')).toHaveText(AHV);
    await expect(stats.getByTestId('people.person.stats.curriculum')).toHaveText('Regulärer Lehrplan');
    await expect(page.getByTestId('people.person.correctionCount')).toHaveCount(0);
    await shot('UJ-17.S58', 'PersonDetail');

    // Never in a list: the people list holds no AHV number.
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.list.search').fill(nora.lastName);
    await expect(page.getByTestId('people.list.row').first()).toBeVisible();
    await expect(page.getByTestId('people.list.table')).not.toContainText('756');

    // One audit row naming the changed fields, the AHV number as changed and without its value.
    const entry = await newestAudit(page);
    await expect(page.getByTestId('people.dashboard.audit.row')).toHaveCount(1);
    await expect(entry.getByTestId('people.dashboard.audit.what')).toHaveText(
      `${nora.name}: Angaben für die Statistik geändert (Geschlecht: weiblich, Nationalität: Schweiz, ` +
        'Erstsprache: Deutsch, AHV-Nummer: geändert, Lehrplan: Regulärer Lehrplan)',
    );
    await expect(entry.getByTestId('people.dashboard.audit.reason')).toHaveText('keine');
    await shot('UJ-17.S58', 'Dashboard');
    // Nobody is notified.
    await server.quiesce();
    expect(await mail.recipients()).toEqual([]);
  });

  test('address and phone numbers of a family @UJ-17.S59', async ({ page, server, mail, shot }) => {
    await useSession(page, 'karin');
    await openPerson(page, 'guardians', mirjam.name);
    await expect(page.getByTestId('people.person.address')).toHaveText('keine');
    await shot('UJ-17.S59', 'PersonDetail');

    await fillMirjam(page, '8008', '044 000 33 44');
    await expect(page.getByTestId('people.edit.effect')).toHaveText(
      'Änderungen an Adresse und Telefon informieren niemanden persönlich.',
    );
    await shot('UJ-17.S59', 'PersonEdit');
    await page.getByTestId('people.edit.save').click();

    // Stored in E.164 and shown formatted, with the kind.
    await expect(page).toHaveURL(/\/people\/[0-9a-f-]+$/);
    await expect(page.getByTestId('people.person.address')).toHaveText('Seefeldstrasse 42, 8008 Zürich');
    await expect(page.getByTestId('people.person.phone')).toHaveText([
      'Mobil +41 79 000 11 22',
      'Geschäft +41 44 000 33 44',
    ]);
    await shot('UJ-17.S59', 'PersonDetail');

    // Leo's and Nora's pages show her address and numbers under Eltern.
    for (const child of [leo, nora]) {
      await openPerson(page, 'students', child.name);
      const box = page.getByTestId('people.person.guardian').filter({ hasText: mirjam.name });
      await expect(box.getByTestId('people.person.guardian.address')).toHaveText('Seefeldstrasse 42, 8008 Zürich');
      await expect(box.getByTestId('people.person.guardian.phone')).toHaveText([
        'Mobil +41 79 000 11 22',
        'Geschäft +41 44 000 33 44',
      ]);
    }
    await shot('UJ-17.S59', 'PersonDetail');

    // One audit row with before and after; nobody is notified.
    const entry = await newestAudit(page);
    await expect(page.getByTestId('people.dashboard.audit.row')).toHaveCount(1);
    await expect(entry.getByTestId('people.dashboard.audit.what')).toHaveText(
      `${mirjam.name}: Adresse und Telefon geändert (Seefeldstrasse 42, 8008 Zürich, CH · ` +
        'Mobil +41 79 000 11 22 · Geschäft +41 44 000 33 44)',
    );
    await server.quiesce();
    expect(await mail.recipients()).toEqual([]);
  });

  test('export a class list @UJ-17.S60', async ({ page, newPage, server, shot }) => {
    // The school admin has entered Nora's statistics and Mirjam's contact, and set Philipp to
    // Nur Information for Lara.
    const admin = await newPage();
    await useSession(admin, 'karin');
    const rpc = await rawRpc(admin.request, server.url);
    try {
      const noraRow = await rowOf(rpc, PersonKind.PERSON_KIND_STUDENT, nora.name);
      const person = (await call(rpc, 'getPerson', { id: noraRow.id })).person!;
      await call(rpc, 'updateStudent', {
        idempotencyKey: crypto.randomUUID(),
        id: person.id,
        firstName: person.firstName,
        lastName: person.lastName,
        birthDate: person.birthDate,
        email: person.email,
        locale: person.locale,
        statistics: { sex: 'F', nationality: 'CH', firstLanguage: 'de', ahvNumber: AHV, curriculumStatus: 'REGULAR' },
      });
      const mirjamRow = await rowOf(rpc, PersonKind.PERSON_KIND_GUARDIAN, mirjam.name);
      await call(rpc, 'updateGuardianContact', {
        idempotencyKey: crypto.randomUUID(),
        id: mirjamRow.id,
        address: {
          street: 'Seefeldstrasse',
          buildingNumber: '42',
          postalCode: '8008',
          town: 'Zürich',
          countryCode: 'CH',
        },
        phones: [
          { kind: PhoneKind.PHONE_KIND_MOBILE, number: '079 000 11 22' },
          { kind: PhoneKind.PHONE_KIND_WORK, number: '044 000 33 44' },
        ],
      });
      const philipp = (
        await call(rpc, 'listPeople', { kind: PersonKind.PERSON_KIND_GUARDIAN, query: 'Philipp', limit: 5 })
      ).rows[0]!;
      const lara = philipp.children[0]!;
      await call(rpc, 'setGuardianFlags', {
        idempotencyKey: crypto.randomUUID(),
        reason: 'Entscheid vom Januar',
        studentId: lara.studentId,
        guardianId: philipp.id,
        flags: { infoOnly: true },
      });
    } finally {
      rpc.close();
    }

    // The secretary filters OS 7/8 and exports.
    await useSession(page, 'andrea');
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.list.class').selectOption({ label: os78 });
    const students = roster.students.filter((s) => s.class === os78);
    await expect(page.getByTestId('people.list.count')).toHaveText(
      students.length === 1 ? '1 Treffer' : `${students.length} Treffer`,
    );
    await shot('UJ-17.S60', 'People');
    const pending = page.waitForEvent('download');
    await page.getByTestId('people.list.export').click();
    const download = await pending;
    expect(download.suggestedFilename()).toBe('klassenliste-os-7-8.csv');
    const text = readFileSync((await download.path())!, 'utf8');
    expect(text.startsWith('﻿')).toBe(true);
    const lines = text.slice(1).trimEnd().split('\r\n');
    const cells = (line: string) => line.slice(1, -1).split('";"');
    expect(cells(lines[0]!).slice(0, 11)).toEqual([
      'Nachname',
      'Vorname',
      'Geburtsdatum',
      'Klassenstufe',
      'Klasse',
      'Coach',
      'Elternteil 1',
      'Rechte 1',
      'Adresse 1',
      'Telefon 1',
      'E-Mail 1',
    ]);
    // One row per student of the filter, by last name.
    const rows = lines.slice(1).map(cells);
    expect(rows).toHaveLength(students.length);
    const byName = (a: string, b: string) => a.localeCompare(b, 'de-CH');
    expect(rows.map((r) => `${r[0]} ${r[1]}`)).toEqual(
      [...students]
        .sort((a, b) => byName(a.lastName, b.lastName) || byName(a.firstName, b.firstName))
        .map((s) => `${s.lastName} ${s.firstName}`),
    );
    const noraLine = rows.find((r) => r[0] === nora.lastName && r[1] === nora.firstName)!;
    const [day, month, year] = [nora.birthDate.slice(8), nora.birthDate.slice(5, 7), nora.birthDate.slice(0, 4)];
    expect(noraLine.slice(2, 11)).toEqual([
      `${day}.${month}.${year}`,
      'OS 8',
      os78,
      nora.coach,
      mirjam.name,
      'Sorgerecht, Schulisches, Rechnungen',
      'Seefeldstrasse 42, 8008 Zürich',
      'Mobil +41 79 000 11 22, Geschäft +41 44 000 33 44',
      mirjam.email,
    ]);
    // An info-only guardian is marked Nur Information.
    const laraLine = rows.find((r) => r[1] === 'Lara')!;
    expect(laraLine.filter((c) => c === 'Nur Information')).toHaveLength(1);
    // No AHV number and no statistics data.
    expect(text).not.toContain('756');
    expect(text).not.toContain('Regulär');
    expect(text).not.toContain('weiblich');

    // One audit row with the filter and the number of rows (the school admin's dashboard).
    await admin.reload();
    const entry = await newestAudit(admin);
    await expect(entry.getByTestId('people.dashboard.audit.what')).toHaveText(
      `Klassenliste exportiert: Klasse ${os78} · ${students.length} Zeilen`,
    );
    await expect(entry.getByTestId('people.dashboard.audit.who')).toHaveText(seed.people.andrea.name);
    await shot('UJ-17.S60', 'Dashboard', admin);
  });

  test('a wrong AHV number, phone number and address are refused @UJ-17.E30', async ({ page, shot }) => {
    await useSession(page, 'karin');
    await openPerson(page, 'students', nora.name);
    await page.getByTestId('people.person.edit').click();
    await page.getByTestId('people.edit.ahv').fill('756.1234.5678.90');
    await page.getByTestId('people.edit.save').click();
    await expect(page.getByRole('alert').filter({ hasText: 'Die AHV-Nummer ist ungültig (Prüfziffer).' })).toHaveCount(
      1,
    );
    await expect(page.getByTestId('people.edit.status')).toHaveText(
      'Noch nicht gespeichert. Bitte prüfen: AHV-Nummer.',
    );
    await expect(page).toHaveURL(/\/edit$/);
    await shot('UJ-17.E30', 'PersonEdit');

    await openPerson(page, 'guardians', mirjam.name);
    await fillMirjam(page, '', '044 abc');
    await page.getByTestId('people.edit.save').click();
    await expect(page.getByRole('alert').filter({ hasText: 'Bitte eine Telefonnummer eingeben.' })).toHaveCount(1);
    await expect(page.getByRole('alert').filter({ hasText: 'Postleitzahl fehlt.' })).toHaveCount(1);
    await expect(page).toHaveURL(/\/edit$/);
    await shot('UJ-17.E30', 'PersonEdit');

    // Nothing is saved: no address, no numbers, no AHV number, no audit row.
    await page.getByRole('link', { name: 'Abbrechen' }).click();
    await expect(page.getByTestId('people.person.address')).toHaveText('keine');
    await expect(page.getByTestId('people.person.phone')).toHaveCount(0);
    await openPerson(page, 'students', nora.name);
    await expect(page.getByTestId('people.person.stats.ahv')).toHaveText('unbekannt');
    await newestAudit(page);
    await expect(page.getByTestId('people.dashboard.audit.empty')).toBeVisible();
  });

  test('print any screen @UJ-17.S61', async ({ page, shot }, testInfo) => {
    // The server's clock stands at the fixture instant, Monday 2027-01-11.
    await useSession(page, 'andrea');
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.list.class').selectOption({ label: os78 });
    await expect(page.getByTestId('people.list.row')).toHaveCount(10);
    await shot('UJ-17.S61', 'People');

    // The browser's print, rendered with print media on A4 portrait (210 mm at 96 dpi).
    await page.setViewportSize({ width: 794, height: 1123 });
    await page.emulateMedia({ media: 'print' });
    await expect(page.getByTestId('shell.print.head')).toHaveText(`Personen · ${seed.school.name} · 11.01.2027`);
    // No navigation, buttons, filters or Feedback button.
    for (const hidden of [
      'shell.nav.people',
      'shell.account.open',
      'people.list.add',
      'people.list.search',
      'people.list.class',
      'people.list.export',
      'people.list.group.students',
      'people.list.selectAll',
      'people.list.more',
      'shell.feedback.open',
    ])
      await expect(page.getByTestId(hidden), hidden).toBeHidden();
    await expect(page.getByTestId('people.list.select').first()).toBeHidden();
    // The filtered list at full width with all columns.
    const table = page.getByTestId('people.list.table');
    await expect(table.locator('thead th')).toHaveText(['Name', 'Klasse', 'Coach', 'Status', 'Quelle']);
    for (const th of await table.locator('thead th').all()) await expect(th).toBeVisible();
    await expect(page.getByTestId('people.list.row')).toHaveCount(10);
    const widths = await page.evaluate(() => {
      const t = document.querySelector('[data-e2e="people.list.table"]')!.getBoundingClientRect();
      const main = document.querySelector('[data-e2e="shell.main"]')!.getBoundingClientRect();
      return { table: t.width, main: main.width, page: document.documentElement.clientWidth };
    });
    expect(widths.table).toBeGreaterThanOrEqual(widths.main - 1);
    expect(widths.main).toBeGreaterThanOrEqual(widths.page - 1);
    // No table row split across pages; links print as plain text.
    const row = page.getByTestId('people.list.row').first();
    expect(await row.evaluate((el) => getComputedStyle(el).breakInside)).toBe('avoid');
    const link = page.getByTestId('people.list.name').first();
    const looks = await link.evaluate((el) => ({
      decoration: getComputedStyle(el).textDecorationLine,
      colors: [el, ...el.querySelectorAll('*')].map((x) => getComputedStyle(x).color),
      text: getComputedStyle(el.closest('td')!).color,
    }));
    expect(looks.decoration).toBe('none');
    expect(new Set(looks.colors)).toEqual(new Set([looks.text]));
    // No horizontal overflow; the PNG of the printout is kept with the test.
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflow).toBeLessThanOrEqual(0);
    await testInfo.attach('UJ-17.S61.print.png', {
      body: await page.screenshot({ fullPage: true, animations: 'disabled' }),
      contentType: 'image/png',
    });
    // A4 portrait: the PDF the browser writes from the same print block has A4 pages.
    const pdf = await page.pdf({ preferCSSPageSize: true });
    expect(pdf.subarray(0, 5).toString()).toBe('%PDF-');
    expect(pdf.toString('latin1')).toMatch(/\/MediaBox \[0 0 59[45]\.\d+ 84[12]\.\d+\]/);
    // In the dark scheme a printout is light too: the print values of the tokens win.
    const colours = () =>
      page.evaluate(() => ({
        scheme: document.documentElement.getAttribute('data-scheme'),
        page: getComputedStyle(document.body).backgroundColor,
        text: getComputedStyle(document.querySelector('[data-e2e="people.list.table"] td')!).color,
        head: getComputedStyle(document.querySelector('[data-e2e="shell.print.head"]')!).color,
      }));
    const light = await colours();
    expect(light.scheme).toBe('light');
    await page.emulateMedia({ media: 'print', colorScheme: 'dark' });
    await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
    expect({ ...(await colours()), scheme: 'light' }).toEqual(light);
    await page.emulateMedia({ media: 'screen' });
    // On screen the dark scheme is dark again.
    expect((await colours()).page).not.toBe(light.page);
    await page.emulateMedia({ media: 'screen', colorScheme: 'light' });
  });
});

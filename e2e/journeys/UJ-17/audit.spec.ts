import { readFileSync } from 'node:fs';
import type { Download, Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  GovernanceServiceDefinition,
  ListAuditEntriesRequest,
  ListAuditEntriesResponse,
} from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { MasterDataServiceDefinition, PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { Role } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { expect, test } from '../../fixtures';
import { renewFactor, signIn, useSession } from '../../fixtures/login';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: the audit trail (slice 1B.3, board AuditTrail). The school admin and the DPO read who
// changed what and when, filter it by period, person and action and export exactly the filtered
// entries; nobody can change or delete an entry. The seed has no entries, so the trail holds
// exactly what a test does; the changes are made over the socket of the person who acts, at the
// instants the test sets on the server's clock.

const people = MasterDataServiceDefinition;
const governance = GovernanceServiceDefinition;
const karin = seed.people.karin;
const andrea = seed.people.andrea;
const marc = seed.people.marc;
const elin = seed.roster.students.find((s) => s.externalId === seed.roster.cast.elin)!;
const robin = seed.roster.students.find((s) => s.externalId === seed.roster.cast.robin)!;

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

/** Runs one raw call and returns the status it ended with (OK when it was not refused). */
async function statusOf(promise: Promise<unknown>): Promise<GrpcStatus> {
  try {
    await promise;
    return GrpcStatus.OK;
  } catch (error) {
    return (error as { code?: GrpcStatus }).code ?? GrpcStatus.UNKNOWN;
  }
}

async function idOf(rpc: RawRpc, kind: PersonKind, name: string): Promise<string> {
  const rows = (await call(rpc, 'listPeople', { kind, query: name, limit: 5 })).rows;
  const row = rows.find((r) => `${r.firstName} ${r.lastName}` === name);
  expect(row, `${name} is in the people list`).toBeDefined();
  return row!.id;
}

/** Changes the name of a student (UJ-17.S5). */
async function rename(rpc: RawRpc, id: string, change: { firstName?: string; lastName?: string }): Promise<void> {
  const p = (await call(rpc, 'getPerson', { id })).person!;
  await call(rpc, 'updateStudent', {
    idempotencyKey: crypto.randomUUID(),
    id,
    firstName: p.firstName,
    lastName: p.lastName,
    birthDate: p.birthDate,
    email: p.email,
    locale: p.locale,
    ...change,
  });
}

/** Takes *Schulisches* from the first guardian of a student who has it, with a reason, and returns her name. */
async function withoutSchool(rpc: RawRpc, id: string, reason: string): Promise<string> {
  const p = (await call(rpc, 'getPerson', { id })).person!;
  const g = p.guardians.find((x) => x.flags?.academicView)!;
  await call(rpc, 'setGuardianFlags', {
    idempotencyKey: crypto.randomUUID(),
    studentId: id,
    guardianId: g.guardianId,
    flags: { custody: true },
    rowVersion: g.rowVersion,
    reason,
  });
  return g.name;
}

/** The lines of a downloaded CSV, without the BOM. */
function csvLines(download: Download, path: string): string[] {
  expect(download.suggestedFilename()).toBe('protokoll.csv');
  const text = readFileSync(path, 'utf8');
  // A byte order mark first, so Excel reads UTF-8.
  expect(text.charCodeAt(0)).toBe(0xfeff);
  return text.slice(1).split('\r\n').filter(Boolean);
}

async function downloadCsv(page: Page): Promise<string[]> {
  const pending = page.waitForEvent('download');
  await page.getByTestId('audit.export').click();
  const download = await pending;
  return csvLines(download, (await download.path())!);
}

const HEADER = '"Zeit";"Person";"Rolle";"Aktion";"Betrifft";"Änderung";"Begründung"';

test.describe('UJ-17 the audit trail', () => {
  test('filters combine, the count follows, the CSV holds exactly the filtered entries @UJ-17.S25 @phone', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    const office = await newPage();
    await useSession(office, 'andrea');
    const asKarin = await rawRpc(page.request, server.url);
    const asAndrea = await rawRpc(office.request, server.url);
    let elins: string;
    let robins: string;
    try {
      const elinId = await idOf(asKarin, PersonKind.PERSON_KIND_STUDENT, elin.name);
      const robinId = await idOf(asKarin, PersonKind.PERSON_KIND_STUDENT, robin.name);
      const petraId = await idOf(asKarin, PersonKind.PERSON_KIND_STAFF, 'Petra Lang');
      // Six changes in and around October 2026: by Karin and by Andrea: names, rights with a reason and a role change.
      await server.clock.set('2026-09-30T10:00:00+02:00');
      await rename(asKarin, elinId, { firstName: 'Elina' });
      await server.clock.set('2026-10-06T11:15:00+02:00');
      await rename(asAndrea, robinId, { firstName: 'Robin Luca' });
      await server.clock.set('2026-10-12T09:30:00+02:00');
      await renewFactor(page, server, 'karin', karin.email);
      await call(asKarin, 'setRoles', {
        idempotencyKey: crypto.randomUUID(),
        id: petraId,
        roles: [Role.ROLE_TEACHER, Role.ROLE_SECRETARY],
        seen: 'TEACHER',
      });
      await server.clock.set('2026-10-19T09:02:00+02:00');
      robins = await withoutSchool(asKarin, robinId, 'Auf Wunsch der Familie');
      await server.clock.set('2026-10-26T15:12:00+01:00');
      elins = await withoutSchool(asKarin, elinId, 'Vereinbarung der Eltern');
      await server.clock.set('2026-10-28T08:00:00+01:00');
      await rename(asKarin, elinId, { firstName: 'Elina Sofia' });
    } finally {
      asKarin.close();
      asAndrea.close();
    }

    // Karin opens Protokoll from the settings: all six entries, newest first.
    await page.getByTestId('shell.nav.settings').click();
    await page.getByTestId('settings.audit').click();
    await expect(page).toHaveURL('/audit');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Protokoll');
    const count = page.getByTestId('audit.count');
    const rows = page.getByTestId('audit.row');
    await expect(count).toHaveText('6 Einträge');
    await expect(rows.getByTestId('audit.time')).toHaveText([
      '28.10.2026, 08:00',
      '26.10.2026, 15:12',
      '19.10.2026, 09:02',
      '12.10.2026, 09:30',
      '06.10.2026, 11:15',
      '30.09.2026, 10:00',
    ]);

    // The filters combine; the count follows each one.
    await page.getByTestId('audit.from').fill('01.10.2026');
    await page.getByTestId('audit.from').press('Tab');
    await page.getByTestId('audit.to').fill('27.10.2026');
    await page.getByTestId('audit.to').press('Tab');
    await expect(count).toHaveText('4 Einträge');
    await page.getByTestId('audit.person').selectOption({ label: karin.name });
    await expect(count).toHaveText('3 Einträge');
    await page.getByTestId('audit.action').selectOption({ label: 'Erziehungsberechtigte' });
    await expect(count).toHaveText('2 Einträge');

    // Each entry: time, person with role, action, what it concerns, the change and the reason.
    const changeOf = (child: string) => `Rechte für ${child}: Sorgerecht, Schulisches → Sorgerecht`;
    const elinNow = changeOf(`Elina Sofia ${elin.lastName}`);
    const robinNow = changeOf(`Robin Luca ${robin.lastName}`);
    await expect(rows.getByTestId('audit.time')).toHaveText(['26.10.2026, 15:12', '19.10.2026, 09:02']);
    await expect(rows.getByTestId('audit.actor')).toHaveText([karin.name, karin.name]);
    await expect(rows.getByTestId('audit.role')).toHaveText(['Schulleitung', 'Schulleitung']);
    await expect(rows.getByTestId('audit.action.chip')).toHaveText(['Rechte', 'Rechte']);
    await expect(rows.getByTestId('audit.subject')).toHaveText([elins, robins]);
    await expect(rows.getByTestId('audit.change')).toHaveText([elinNow, robinNow]);
    await expect(rows.getByTestId('audit.reason')).toHaveText(['Vereinbarung der Eltern', 'Auf Wunsch der Familie']);
    // There is no edit or delete action.
    await expect(page.getByTestId('audit.table').getByRole('button')).toHaveCount(0);
    await expect(page.getByTestId('audit.table').getByRole('link')).toHaveCount(0);
    await shot('UJ-17.S25', 'AuditTrail');

    // protokoll.csv holds exactly the filtered entries.
    expect(await downloadCsv(page)).toEqual([
      HEADER,
      `"26.10.2026, 15:12";"${karin.name}";"Schulleitung";"Rechte";"${elins}";"${elinNow}";"Vereinbarung der Eltern"`,
      `"19.10.2026, 09:02";"${karin.name}";"Schulleitung";"Rechte";"${robins}";"${robinNow}";"Auf Wunsch der Familie"`,
    ]);
    await expect(page.getByTestId('audit.note')).toHaveText('protokoll.csv mit 2 Einträgen heruntergeladen.');

    // A filter without a match, and back.
    await page.getByTestId('audit.to').fill('05.10.2026');
    await page.getByTestId('audit.to').press('Tab');
    await expect(count).toHaveText('0 Einträge');
    await expect(page.getByTestId('audit.empty.text')).toHaveText('Für diesen Filter gibt es keine Einträge.');
    await shot('UJ-17.S25', 'AuditTrail');
    await page.getByTestId('audit.reset').click();
    await expect(count).toHaveText('6 Einträge');
    await expect(page.getByTestId('audit.from')).toHaveValue('');
    await expect(page.getByTestId('audit.person')).toHaveValue('');
    // An entry that needs no reason says so: the role change.
    const roles = rows.nth(3);
    await expect(roles.getByTestId('audit.action.chip')).toHaveText('Rollen');
    await expect(roles.getByTestId('audit.subject')).toHaveText('Petra Lang');
    await expect(roles.getByTestId('audit.change')).toHaveText('Rollen: Lehrperson → Lehrperson, Sekretariat');
    await expect(roles.getByTestId('audit.reason')).toHaveText('keine nötig');
    // Andrea's entry names her role.
    await expect(rows.nth(4).getByTestId('audit.actor')).toHaveText(andrea.name);
    await expect(rows.nth(4).getByTestId('audit.role')).toHaveText('Sekretariat');
  });

  test('the DPO reads and exports the trail and can write nothing @UJ-17.E12', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    // One entry: Karin changes Robin's last name.
    const office = await newPage();
    await useSession(office, 'karin');
    const asKarin = await rawRpc(office.request, server.url);
    let robinId: string;
    try {
      robinId = await idOf(asKarin, PersonKind.PERSON_KIND_STUDENT, robin.name);
      await rename(asKarin, robinId, { lastName: `${robin.lastName}-Steiner` });
    } finally {
      asKarin.close();
    }

    await signIn(page, server, mail, marc.email);
    // His menu holds Protokoll besides Start; no people, no settings.
    const menu = page.getByRole('navigation', { name: 'Hauptnavigation' }).getByRole('link');
    await expect(menu).toHaveText(['Start', 'Termine', 'Protokoll']);
    await page.getByTestId('shell.nav.audit').click();
    await expect(page).toHaveURL('/audit');
    await expect(page.getByTestId('audit.count')).toHaveText('1 Eintrag');
    const row = page.getByTestId('audit.row');
    await expect(row.getByTestId('audit.actor')).toHaveText(karin.name);
    await expect(row.getByTestId('audit.change')).toHaveText(`Nachname: ${robin.lastName} → ${robin.lastName}-Steiner`);
    // Nothing on the page changes an entry, and there is no way back to settings he does not have.
    await expect(page.getByTestId('audit.table').getByRole('button')).toHaveCount(0);
    await expect(page.getByTestId('audit.back')).toHaveCount(0);
    await shot('UJ-17.E12', 'AuditTrail');
    // He exports it.
    expect(await downloadCsv(page)).toHaveLength(2);
    await expect(page.getByTestId('audit.note')).toHaveText('protokoll.csv mit 1 Eintrag heruntergeladen.');

    // He tries to change a person: the people's addresses lead to his start page.
    for (const path of ['/people', `/people/${robinId}/edit`, '/settings']) {
      await page.goto(path);
      await expect(page).toHaveURL('/');
      await expect(page.getByTestId('shell.start.title')).toHaveText(`Hallo ${marc.name}`);
    }

    // A script past the UI: changing the person is refused; the trail has no RPC to update or delete
    // an entry, and calls of such methods change nothing.
    const asMarc = await rawRpc(page.request, server.url);
    try {
      expect(
        await statusOf(
          call(asMarc, 'updateStudent', {
            idempotencyKey: crypto.randomUUID(),
            id: robinId,
            firstName: robin.firstName,
            lastName: robin.lastName,
            locale: 'de-CH',
          }),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
      // The only RPC of the trail reads it (the service also lists and revokes the API keys, slice 1D.20).
      expect(Object.keys(governance.methods).filter((m) => /audit/i.test(m))).toEqual(['listAuditEntries']);
      for (const name of ['UpdateAuditEntry', 'DeleteAuditEntry']) {
        const method: { readonly name: string } = { ...governance.methods.listAuditEntries, name };
        const status = await statusOf(
          firstValueFrom(rpcRequest(asMarc, method, ListAuditEntriesRequest.fromPartial({}))),
        );
        // The server knows no such method and refuses the stream (REFUSED_STREAM): UNAVAILABLE.
        expect(status, name).toBe(GrpcStatus.UNAVAILABLE);
      }
      const after = (await firstValueFrom(
        asMarc.transport.request(
          governance,
          governance.methods.listAuditEntries,
          ListAuditEntriesRequest.fromPartial({}),
        ),
      )) as ListAuditEntriesResponse;
      expect(after.total).toBe(1);
      expect(after.entries[0]!.after).toBe(`${robin.lastName}-Steiner`);
    } finally {
      asMarc.close();
    }
  });
});

/** A call of a method the GovernanceService does not have, under the service's name. */
function rpcRequest(rpc: RawRpc, method: { readonly name: string }, request: ListAuditEntriesRequest) {
  return rpc.transport.request(
    { ...governance, methods: { [method.name]: method } } as never,
    method as never,
    request as never,
  );
}

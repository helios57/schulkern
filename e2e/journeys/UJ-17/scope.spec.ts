import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { Role } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: what other roles may not do (slice 1A.3). The menus show only what the view may use, an
// address of another area leads to the start page, and a call made past the UI is refused by the
// server (authz, deny by default) with PERMISSION_DENIED and nothing about other people.

const service = MasterDataServiceDefinition;
const roster = seed.roster;
const elin = roster.students.find((s) => s.externalId === roster.cast.elin)!;
const petra = roster.staff.find((s) => s.name === 'Petra Lang')!;

/** The labels of the main navigation, in order. */
const menu = (page: Page) => page.getByRole('navigation', { name: 'Hauptnavigation' }).getByRole('link');

/** Opens an address directly; it ends on the person's start page. */
async function opensStart(page: Page, path: string, name: string): Promise<void> {
  await page.goto(path);
  await expect(page).toHaveURL('/');
  await expect(page.getByTestId('shell.start.title')).toHaveText(`Hallo ${name}`);
}

/** Opens an address directly; for the office it ends on its start, the Übersicht. */
async function opensOverview(page: Page, path: string): Promise<void> {
  await page.goto(path);
  await expect(page).toHaveURL('/overview');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Übersicht');
}
/** Runs one raw call and returns the status it was refused with (OK when it was not refused). */
async function statusOf(call: Promise<unknown>): Promise<GrpcStatus> {
  try {
    await call;
    return GrpcStatus.OK;
  } catch (error) {
    return (error as { code?: GrpcStatus }).code ?? GrpcStatus.UNKNOWN;
  }
}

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

test.describe('UJ-17 other roles are denied', () => {
  test('the secretary has the people, but no settings, audit trail, roles or rights @UJ-17.E6', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'andrea');
    // In core her menu holds Übersicht, Personen, Besuche and Termine; nothing else (no Start: the office starts there).
    await expect(menu(page)).toHaveText(['Übersicht', 'Personen', 'Besuche', 'Termine']);
    await page.getByTestId('shell.nav.people').click();
    await expect(page).toHaveURL('/people');
    await expect(page.getByTestId('people.list.row').first()).toBeVisible();
    await shot('UJ-17.E6', 'People');
    // The dashboard shows what needs attention, but not the audit trail (Protokoll).
    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    await expect(page.getByTestId('people.dashboard.attention')).toBeVisible();
    await expect(page.getByTestId('people.dashboard.audit')).toHaveCount(0);
    // Einstellungen and Protokoll are not hers: the addresses lead to her start, the Übersicht.
    await opensOverview(page, '/settings');
    await opensOverview(page, '/audit');

    // Past the UI, the server refuses to give a role of the school admin (the others: UJ-11.E60) and a guardian-rights change.
    const rpc = await rawRpc(page.request, server.url);
    try {
      const staff = await call(rpc, 'listPeople', { kind: PersonKind.PERSON_KIND_STAFF, query: petra.name, limit: 5 });
      const petraId = staff.rows[0]!.id;
      const students = await call(rpc, 'listPeople', {
        kind: PersonKind.PERSON_KIND_STUDENT,
        query: elin.name,
        limit: 5,
      });
      const elinId = students.rows[0]!.id;
      const person = await call(rpc, 'getPerson', { id: elinId });
      const guardianId = person.person!.guardians[0]!.guardianId;

      expect(
        await statusOf(
          call(rpc, 'setRoles', {
            idempotencyKey: crypto.randomUUID(),
            id: petraId,
            roles: [Role.ROLE_TEACHER, Role.ROLE_SCHOOL_ADMIN],
            seen: 'TEACHER',
          }),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
      expect(
        await statusOf(
          call(rpc, 'setGuardianFlags', {
            idempotencyKey: crypto.randomUUID(),
            reason: 'Entscheid vom Januar',
            studentId: elinId,
            guardianId,
            flags: { infoOnly: true },
          }),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
      expect(await statusOf(call(rpc, 'lockAccount', { idempotencyKey: crypto.randomUUID(), id: petraId }))).toBe(
        GrpcStatus.PERMISSION_DENIED,
      );
      // The school settings are the school admin's: SaveSchoolSettings is refused, and the name stays.
      const settings = SettingsServiceDefinition.methods.saveSchoolSettings;
      expect(
        await statusOf(
          firstValueFrom(
            rpc.transport.request(
              SettingsServiceDefinition,
              settings,
              settings.requestType.fromPartial({
                idempotencyKey: crypto.randomUUID(),
                section: { $case: 'school', school: { name: 'Andere Schule', shortName: 'Andere' } },
              }),
            ),
          ),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
      await expect(page.getByTestId('shell.brand.school')).toHaveText(seed.school.name);
    } finally {
      rpc.close();
    }
  });

  test('a teacher and a guardian have no office area and get nothing about other people @UJ-17.E7', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const lukas = seed.people.lukas;
    const mirjam = seed.people.mirjam;
    await useSession(page, 'lukas');
    const guardian = await newPage();
    await signIn(guardian, server, mail, mirjam.email);

    for (const [who, name, entries] of [
      // A teacher's *Besuche* are the announced visits (UJ-09.S87), her *Personen* are the lists of the children (UJ-17.S120), not the office's pages.
      [page, lukas.name, ['Start', 'Besuche', 'Personen', 'Termine']],
      [guardian, mirjam.name, ['Start', 'Termine']],
    ] as const) {
      // No office entry in the menu.
      await expect(menu(who)).toHaveText([...entries]);
      // /people and /settings lead to the start page.
      await opensStart(who, '/people', name);
      await opensStart(who, '/settings', name);
      await opensStart(who, '/people/new', name);

      // ListPeople past the UI: PERMISSION_DENIED, and no person is returned.
      const rpc = await rawRpc(who.request, server.url);
      try {
        let rows: unknown = undefined;
        const status = await statusOf(
          call(rpc, 'listPeople', { kind: PersonKind.PERSON_KIND_STUDENT, query: '', limit: 50 }).then((r) => {
            rows = r;
          }),
        );
        expect(status).toBe(GrpcStatus.PERMISSION_DENIED);
        expect(rows).toBeUndefined();
        expect(await statusOf(call(rpc, 'getDashboard', {}))).toBe(GrpcStatus.PERMISSION_DENIED);
      } finally {
        rpc.close();
      }
    }
    await guardian.getByTestId('shell.account.open').click();
    await expect(guardian.getByTestId('shell.account.appearance')).toBeVisible();
    await shot('UJ-17.E7', 'Account', guardian);
  });
});

import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { firstValueFrom, toArray } from 'rxjs';
import { EmergencyContactServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/contacts';
import { ContactListServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/lists';
import { MasterDataServiceDefinition, PersonKind, PhoneKind } from '../../frontend/src/gen/schulkern/core/v1/people';
import { expect } from '../fixtures';
import { setUpLevels, setUpSites } from './grids';
import type { Server } from './harness';
import { withRpc } from './health';
import { signIn } from './login';
import type { Mail } from './mail';
import { openEntry } from './nav';
import type { RawRpc } from './rpc';
import { seed } from './seed';

// The lists of the children (slices 9B.5 and 9B.6; UJ-17.S120 to S127): the school with its sites and levels, and the family of Mael, whose parents
// live apart. Everything is written through the calls of the people whose data it is.

const master = MasterDataServiceDefinition;
const lists = ContactListServiceDefinition;
const contacts = EmergencyContactServiceDefinition;

export const PETRA = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;
export const MAEL = seed.roster.students.find((s) => s.name === 'Mael Wyss')!;
/** Nora on the roster: her record and her account write her name differently. */
export const NORAH = seed.roster.students.find((s) => s.persona === seed.people.nora.persona)!;
export const RETO = 'Reto Wyss';
export const SANDRA = 'Sandra Wyss';
export const VERENA = 'Verena Muster';
export const SANDRA_EMAIL = seed.roster.guardians.find((g) => g.name === SANDRA)!.email;

/** The children of a site and a level of UJ-17.S71, '' for all, as "Wyss Mael" by last name. */
export function childrenOf(site: string, level: string): string[] {
  const second = seed.grids.secondSiteClasses.map((c) => c.name);
  const range = seed.grids.levels.find((l) => l.name === level) ?? (level ? { from: 1, to: 2 } : { from: 0, to: 12 });
  const by = new Intl.Collator('de-CH', { numeric: true });
  return seed.roster.students
    .filter((s) => !site || (site === seed.grids.sites[1]!.name) === second.includes(s.class))
    .filter((s) => s.grade >= range.from && s.grade <= range.to)
    .map((s) => `${s.lastName} ${s.firstName}`)
    .sort(by.compare);
}

/** The sites of UJ-17.S62 and the levels of UJ-17.S71. */
export async function setUpPlaces(admin: Page, server: Server): Promise<void> {
  await withRpc(admin, server, async (rpc) => {
    await setUpSites(rpc);
    await setUpLevels(rpc);
  });
}

async function personId(rpc: RawRpc, kind: PersonKind, name: string): Promise<string> {
  const request = master.methods.listPeople.requestType.fromPartial({ kind, query: name, limit: 5 });
  const { rows } = await firstValueFrom(rpc.transport.request(master, master.methods.listPeople, request));
  return rows.find((r) => `${r.firstName} ${r.lastName}` === name)!.id;
}

export const childId = (rpc: RawRpc, name: string) => personId(rpc, PersonKind.PERSON_KIND_STUDENT, name);
export const staffId = (rpc: RawRpc, name: string) => personId(rpc, PersonKind.PERSON_KIND_STAFF, name);
export const guardianId = (rpc: RawRpc, name: string) => personId(rpc, PersonKind.PERSON_KIND_GUARDIAN, name);

/** The addresses and the numbers of Mael's parents, as the office keeps them. */
export async function enterParents(admin: Page, server: Server): Promise<void> {
  await withRpc(admin, server, async (rpc) => {
    const parents = [
      {
        name: RETO,
        street: 'Hofmatt',
        no: '',
        code: '9998',
        town: 'Lernwil',
        kinds: [PhoneKind.PHONE_KIND_MOBILE, PhoneKind.PHONE_KIND_WORK],
        numbers: ['079 000 43 41', '044 000 43 42'],
      },
      {
        name: SANDRA,
        street: 'Bernstrasse',
        no: '8',
        code: '3600',
        town: 'Thun',
        kinds: [PhoneKind.PHONE_KIND_MOBILE, PhoneKind.PHONE_KIND_PRIVATE],
        numbers: ['079 000 43 44', '033 000 43 45'],
      },
    ];
    for (const p of parents)
      await firstValueFrom(
        rpc.transport.request(master, master.methods.updateGuardianContact, {
          idempotencyKey: crypto.randomUUID(),
          id: await guardianId(rpc, p.name),
          address: { street: p.street, buildingNumber: p.no, postalCode: p.code, town: p.town, countryCode: 'CH' },
          phones: p.kinds.map((kind, i) => ({ kind, number: p.numbers[i]! })),
        }),
      );
  });
}

/** Adds a role of the school's list before the last ones; returns nothing, the pages read the list again. */
export async function addRole(rpc: RawRpc, name: string): Promise<void> {
  const now = await firstValueFrom(rpc.transport.request(lists, lists.methods.getContactRoles, {}));
  await firstValueFrom(
    rpc.transport.request(lists, lists.methods.saveContactRoles, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: now.version,
      roles: [...now.roles, { id: '', name, people: 0 }],
    }),
  );
}

/** What each guardian of Mael is to him, set by the office. */
export async function setRoles(admin: Page, server: Server): Promise<void> {
  await withRpc(admin, server, async (rpc) => {
    const mael = await childId(rpc, MAEL.name);
    const { roles } = await firstValueFrom(rpc.transport.request(lists, lists.methods.getContactRoles, {}));
    for (const [guardian, role] of [
      [SANDRA, 'Mutter'],
      [RETO, 'Vater'],
    ] as const)
      await firstValueFrom(
        rpc.transport.request(lists, lists.methods.setGuardianRole, {
          idempotencyKey: crypto.randomUUID(),
          studentId: mael,
          guardianId: await guardianId(rpc, guardian),
          roleId: roles.find((r) => r.name === role)!.id,
        }),
      );
  });
}

/** Sandra stands first and adds her mother behind Reto, with a role of the school's list. */
export async function sandraAddsVerena(sandra: Page, server: Server, mael: string, role: string): Promise<void> {
  await withRpc(sandra, server, async (rpc) => {
    const read = () =>
      firstValueFrom(rpc.transport.request(contacts, contacts.methods.listEmergencyContacts, { studentId: mael }));
    let { list } = await read();
    const own = list!.contacts.find((c) => c.name === SANDRA)!;
    if (list!.contacts[0]!.id !== own.id)
      await firstValueFrom(
        rpc.transport.request(contacts, contacts.methods.moveEmergencyContact, {
          idempotencyKey: crypto.randomUUID(),
          studentId: mael,
          rowVersion: list!.rowVersion,
          contactId: own.id,
        }),
      );
    const now = await read();
    list = now.list;
    const { saveEmergencyContact } = contacts.methods;
    await firstValueFrom(
      rpc.transport.request(
        contacts,
        saveEmergencyContact,
        saveEmergencyContact.requestType.fromPartial({
          idempotencyKey: crypto.randomUUID(),
          studentId: mael,
          rowVersion: list!.rowVersion,
          name: VERENA,
          roleId: now.roles.find((r) => r.name === role)!.id,
          phones: ['033 000 43 50', '079 000 43 51'],
        }),
      ),
    );
  });
}

/** Mael's family as UJ-17.S122 leaves it, for the steps that start there. */
export async function writeFamily(admin: Page, sandra: Page, server: Server, mail: Mail): Promise<string> {
  await enterParents(admin, server);
  await setRoles(admin, server);
  const mael = await withRpc(admin, server, async (rpc) => {
    await addRole(rpc, 'Grossmutter');
    return childId(rpc, MAEL.name);
  });
  await signIn(sandra, server, mail, SANDRA_EMAIL);
  await sandraAddsVerena(sandra, server, mael, 'Grossmutter');
  return mael;
}

/** Opens the telephone list from the menu and waits for its rows. */
export async function openPhones(page: Page): Promise<void> {
  await page.goto('/');
  const office = page.getByTestId('shell.nav.overview');
  await expect(office.or(page.getByTestId('shell.nav.lists'))).toBeAttached();
  if (await office.count()) {
    await openEntry(page, 'people');
    await page.getByTestId('people.tab.phones').click();
  } else await openEntry(page, 'lists');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Telefonnummern');
  await expect(page.getByTestId('lists.phones.count').or(page.getByTestId('lists.phones.none'))).toBeVisible();
}

export const names = (page: Page) => page.getByTestId('lists.child.name');

/** Everything a child's block says, line by line. */
export const block = (page: Page, name: string) =>
  page
    .getByTestId('lists.child')
    .filter({ has: page.getByTestId('lists.child.name').getByText(name, { exact: true }) });

/** The contact persons of a child: "Mutter | Sandra | +41 79 000 43 44 | …" in the order of the page. */
export async function personsOf(page: Page, name: string): Promise<string[]> {
  const rows = await block(page, name).getByTestId('lists.person').all();
  const out: string[] = [];
  for (const row of rows) {
    const parts = [
      await row.getByTestId('lists.person.role').innerText(),
      await row.getByTestId('lists.person.name').innerText(),
    ];
    for (const kind of ['private', 'work', 'mobile', 'email'])
      for (const text of await row.getByTestId(`lists.person.${kind}`).allInnerTexts()) parts.push(`${kind} ${text}`);
    out.push(parts.map((p) => p.trim()).join(' | '));
  }
  return out;
}

/** Clicks a button that downloads and returns the name and the bytes of the file. */
export async function download(page: Page, button: string): Promise<{ name: string; data: Buffer }> {
  const pending = page.waitForEvent('download');
  await page.getByTestId(button).click();
  const file = await pending;
  return { name: file.suggestedFilename(), data: readFileSync((await file.path())!) };
}

/** Calls every call of the lists a person may try; the codes in their order. */
export async function tryLists(rpc: RawRpc, student: string): Promise<(number | 'answered')[]> {
  const code = (call: Promise<unknown>) =>
    call.then(
      () => 'answered' as const,
      (error: { code: number }) => error.code,
    );
  const { transport } = rpc;
  return [
    await code(firstValueFrom(transport.request(lists, lists.methods.getPhoneList, {}).pipe(toArray()))),
    await code(
      firstValueFrom(
        transport
          .request(lists, lists.methods.exportPhoneList, {
            siteId: '',
            levelId: '',
            studentIds: [student],
            search: undefined,
          })
          .pipe(toArray()),
      ),
    ),
    await code(firstValueFrom(transport.request(lists, lists.methods.getContactRoles, {}))),
  ];
}

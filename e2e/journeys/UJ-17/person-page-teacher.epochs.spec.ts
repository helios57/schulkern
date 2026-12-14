import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind, PhoneKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { NORA } from '../../fixtures/coach';
import { signIn, signInByLink, simonEmail, useSession } from '../../fixtures/login';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { guardianAccepts } from '../../fixtures/week';
import { codeOf, newestAudit, noticeCount } from '../../fixtures/weekplans';

// UJ-17.S78, E55, E56: a teacher reads a student's person page, read-only (slice 2D.16, feature epochs, boards
// CoachPlans, PersonDetail, MyWeek; ADR-27, *Every teacher reads every student's school data*). The server leaves out
// what the page must not show, a teacher reads students only, and reading tells nobody and writes no audit row.

const people = MasterDataServiceDefinition;
const AHV = '756.1234.5678.97';
const mirjam = seed.people.mirjam;
const MOBILE = 'Mobil +41 79 000 11 22';
const WORK = 'Geschäft +41 44 000 33 44';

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

async function idOf(rpc: RawRpc, kind: PersonKind, name: string): Promise<string> {
  const rows = (await call(rpc, 'listPeople', { kind, query: name, limit: 5 })).rows;
  const row = rows.find((r) => `${r.firstName} ${r.lastName}` === name);
  expect(row, `${name} is in the people list`).toBeDefined();
  return row!.id;
}

interface World {
  admin: Page;
  simon: Page;
  /** Nora's guardian and her coach, signed in: whose notices must stay as they are. */
  mirjam: Page;
  lukas: Page;
  noraId: string;
  mirjamId: string;
  petraId: string;
}

/** UJ-17.S58 and S59: the office has entered Nora's statistics and Mirjam's address and numbers; Simon is signed in. */
async function world(
  server: Parameters<typeof signIn>[1],
  mail: Parameters<typeof signIn>[2],
  newPage: () => Promise<Page>,
): Promise<World> {
  const admin = await newPage();
  await useSession(admin, 'karin');
  const rpc = await rawRpc(admin.request, server.url);
  let ids: Pick<World, 'noraId' | 'mirjamId' | 'petraId'>;
  try {
    const noraId = await idOf(rpc, PersonKind.PERSON_KIND_STUDENT, NORA.name);
    const person = (await call(rpc, 'getPerson', { id: noraId })).person!;
    await call(rpc, 'updateStudent', {
      idempotencyKey: crypto.randomUUID(),
      id: noraId,
      firstName: person.firstName,
      lastName: person.lastName,
      birthDate: person.birthDate,
      email: person.email,
      locale: person.locale,
      statistics: { sex: 'F', nationality: 'CH', firstLanguage: 'de', ahvNumber: AHV, curriculumStatus: 'REGULAR' },
    });
    const mirjamId = await idOf(rpc, PersonKind.PERSON_KIND_GUARDIAN, mirjam.name);
    await call(rpc, 'updateGuardianContact', {
      idempotencyKey: crypto.randomUUID(),
      id: mirjamId,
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
    ids = { noraId, mirjamId, petraId: await idOf(rpc, PersonKind.PERSON_KIND_STAFF, 'Petra Lang') };
  } finally {
    rpc.close();
  }
  const simon = await newPage();
  const [mirjamPage, lukas] = await Promise.all([newPage(), newPage()]);
  await Promise.all([
    signIn(simon, server, mail, simonEmail()),
    signInByLink(mirjamPage, server, mail, mirjam.email),
    useSession(lukas, 'lukas'),
  ]);
  return { admin, simon, mirjam: mirjamPage, lukas, ...ids };
}

test.describe('UJ-17 a teacher reads a student’s person page', () => {
  test('Simon opens Nora’s person page from her week plan: read-only, without the AHV number and the external ID @UJ-17.S78 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage);
    await server.quiesce();
    const audit = await newestAudit(w.admin);
    const counts = async () => ({
      simon: await noticeCount(w.simon, server),
      mirjam: await noticeCount(w.mirjam, server),
      lukas: await noticeCount(w.lukas, server),
    });
    const notices = await counts();

    // Wochenplan ansehen → Nora → Personenseite next to her name.
    await w.simon.goto('/');
    await w.simon.getByTestId('week.find.input').fill('Nora');
    await w.simon.getByTestId('week.find.hit').filter({ hasText: NORA.name }).click();
    await expect(w.simon.getByTestId('coach.detail.name')).toHaveText(NORA.name);
    await expect(w.simon.getByTestId('coach.detail.readonly')).toHaveText('Nur lesen');
    await shot('UJ-17.S78', 'CoachPlans', w.simon);
    await w.simon.getByTestId('coach.detail.person').click();

    // Master data without the external ID.
    const page = w.simon;
    await expect(page.getByTestId('people.read.name')).toHaveText(NORA.name);
    await expect(page.getByTestId('people.read.readonly')).toHaveText('Nur lesen');
    await expect(page.getByTestId('people.read.birthDate')).toHaveText('14.03.2012');
    await expect(page.getByTestId('people.read.grade')).toContainText('OS 8');
    await expect(page.getByTestId('people.read.class')).toContainText('OS 7/8');
    await expect(page.getByTestId('people.read.class')).toContainText('Petra Lang');
    await expect(page.getByTestId('people.read.coach')).toHaveText('Lukas Meier');
    await expect(page.getByTestId('people.read.email')).toHaveText(seed.people.nora.email);

    // Eltern: address, both numbers as phone links, email as a link; 44 px targets.
    const parent = page.getByTestId('people.read.guardian');
    await expect(parent).toHaveCount(1);
    await expect(parent.getByTestId('people.read.guardian.name')).toHaveText(mirjam.name);
    await expect(parent.getByTestId('people.read.guardian.address')).toHaveText('Seefeldstrasse 42, 8008 Zürich');
    const phones = parent.getByTestId('people.read.guardian.phone');
    await expect(phones).toHaveText([MOBILE, WORK]);
    await expect(phones.first()).toHaveAttribute('href', 'tel:+41790001122');
    await expect(phones.last()).toHaveAttribute('href', 'tel:+41440003344');
    await expect(parent.getByTestId('people.read.guardian.email')).toHaveAttribute('href', `mailto:${mirjam.email}`);
    for (const link of [...(await phones.all()), parent.getByTestId('people.read.guardian.email')])
      expect((await link.boundingBox())!.height).toBeGreaterThanOrEqual(44);

    // Angaben für die Statistik: four values, no AHV number.
    const stats = page.getByTestId('people.read.stats');
    await expect(stats.getByTestId('people.read.stats.sex')).toHaveText('weiblich');
    await expect(stats.getByTestId('people.read.stats.nationality')).toHaveText('Schweiz');
    await expect(stats.getByTestId('people.read.stats.firstLanguage')).toHaveText('Deutsch');
    await expect(stats.getByTestId('people.read.stats.curriculum')).toHaveText('Regulärer Lehrplan');

    // Nothing the page must not show, and no action at all.
    const body = page.locator('body');
    for (const text of [
      NORA.externalId,
      '756',
      'Konto und Einladung',
      'Rechte',
      'Bearbeiten',
      'Coach wechseln',
      'Konto sperren',
      'Elternteil verknüpfen',
    ])
      await expect(body, text).not.toContainText(text);
    await expect(page.locator('main a[href^="/people"], main button[type="submit"]')).toHaveCount(0);
    await shot('UJ-17.S78', 'PersonDetail', page);

    // Reading tells nobody and writes no audit row.
    await server.quiesce();
    expect(await newestAudit(w.admin)).toBe(audit);
    expect(await counts()).toEqual(notices);
  });

  test('Simon’s raw GetPerson holds no AHV number, external ID, corrections, account or rights; his changes are refused @UJ-17.E55', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage);
    await server.quiesce();
    const audit = await newestAudit(w.admin);
    const notices = [await noticeCount(w.mirjam, server), await noticeCount(w.lukas, server)];
    const rpc = await rawRpc(w.simon.request, server.url);
    try {
      const nora = (await call(rpc, 'getPerson', { id: w.noraId })).person!;
      expect(nora.firstName).toBe(NORA.firstName);
      expect(nora.email).toBe(seed.people.nora.email);
      expect(nora.statistics?.sex).toBe('F');
      expect(nora.statistics?.ahvNumber).toBe('');
      expect(nora.externalId).toBe('');
      expect(nora.lastSyncedAt).toBeUndefined();
      expect(nora.corrections).toEqual([]);
      expect(nora.account).toBeUndefined();
      expect(nora.signInEmail).toBe('');
      expect(nora.coachUserId).toBe('');
      expect(nora.guardians).toHaveLength(1);
      expect(nora.guardians[0]!.flags).toBeUndefined();
      expect(nora.guardians[0]!.guardianId).toBe('');
      expect(nora.guardians[0]!.phones).toHaveLength(2);

      const update = call(rpc, 'updateStudent', {
        idempotencyKey: crypto.randomUUID(),
        id: w.noraId,
        firstName: 'Changed',
        lastName: NORA.lastName,
        email: nora.email,
        locale: nora.locale,
      });
      expect(await codeOf(update)).toBe(GrpcStatus.PERMISSION_DENIED);
      expect(await codeOf(call(rpc, 'listPeople', { kind: PersonKind.PERSON_KIND_STUDENT, limit: 5 }))).toBe(
        GrpcStatus.PERMISSION_DENIED,
      );
    } finally {
      rpc.close();
    }
    // Nothing changed, nobody was told.
    await w.simon.goto(`/student/${w.noraId}`);
    await expect(w.simon.getByTestId('people.read.name')).toHaveText(NORA.name);
    await shot('UJ-17.E55', 'PersonDetail', w.simon);
    await server.quiesce();
    expect(await newestAudit(w.admin)).toBe(audit);
    expect([await noticeCount(w.mirjam, server), await noticeCount(w.lukas, server)]).toEqual(notices);
  });

  test('a teacher reads no guardian’s and no colleague’s page; another family’s guardian is sent to his start page @UJ-17.E56', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage);
    const retoG = seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!;
    const reto = await newPage();
    await guardianAccepts(w.admin, reto, server, mail, retoG);
    await server.quiesce();
    const audit = await newestAudit(w.admin);

    const simon = await rawRpc(w.simon.request, server.url);
    try {
      for (const id of [w.mirjamId, w.petraId])
        expect(await codeOf(call(simon, 'getPerson', { id })), id).toBe(GrpcStatus.PERMISSION_DENIED);
    } finally {
      simon.close();
    }

    // Reto opens the address of Nora's page: his start page, nothing about Nora; his raw call is refused.
    await reto.goto(`/student/${w.noraId}`);
    await expect(reto).toHaveURL('/');
    await expect(reto.getByTestId('week.title')).toBeVisible();
    await expect(reto.locator('body')).not.toContainText(NORA.lastName);
    await shot('UJ-17.E56', 'MyWeek', reto);
    const retoRpc = await rawRpc(reto.request, server.url);
    try {
      expect(await codeOf(call(retoRpc, 'getPerson', { id: w.noraId }))).toBe(GrpcStatus.PERMISSION_DENIED);
    } finally {
      retoRpc.close();
    }
    await server.quiesce();
    expect(await newestAudit(w.admin)).toBe(audit);
  });
});

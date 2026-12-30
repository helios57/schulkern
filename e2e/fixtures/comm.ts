import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CalendarKind, CalendarServiceDefinition } from '../../frontend/src/gen/schulkern/account/v1/calendar';
import {
  AnnouncementContent,
  AnnouncementKind,
  AnnouncementServiceDefinition,
  AudienceKind,
} from '../../frontend/src/gen/schulkern/comm/v1/announcements';
import type { LocalDate } from '../../frontend/src/gen/schulkern/common/v1/types';
import { ConferenceServiceDefinition } from '../../frontend/src/gen/schulkern/comm/v1/conferences';
import {
  type AuditEntry,
  GuardianFlags,
  MasterDataServiceDefinition,
  PersonKind,
  PhoneKind,
} from '../../frontend/src/gen/schulkern/core/v1/people';
import { GovernanceServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/governance';
import { type IcsEvent, feedEvents } from './calendar';
import type { Server } from './harness';
import { rawRpc } from './rpc';
import { seed } from './seed';

// The communication journeys (UJ-04, feature comm) play in the autumn of 2026, before the fixture instant of the seed.

const guardian = (name: string) => seed.roster.guardians.find((g) => g.name === name)!;
export const RETO = guardian('Reto Wyss');
export const SANDRA = guardian('Sandra Wyss');
export const LEO = seed.roster.students.find((s) => s.name === 'Leo Keller')!;
export const MAEL = seed.roster.students.find((s) => s.name === 'Mael Wyss')!;
export const CLASS = '3./4. Klasse';
export const EXCURSION = 'Herbstwaldausflug';

/** The first guardian of a child in the roster. */
export const guardianOf = (child: string) => seed.roster.guardians.find((g) => g.children.split(', ').includes(child))!;

/** Sets the server's clock to an instant ("2026-09-21T10:12:00+02:00") and lets due jobs run. */
export async function at(server: Server, instant: string): Promise<void> {
  await server.clock.set(instant);
  await server.quiesce();
}

type Service = { methods: Record<string, { requestType: object; responseType: object }> };
type Request<S extends Service, M extends keyof S['methods']> = S['methods'][M]['requestType'] extends {
  fromPartial(o: infer P): unknown;
}
  ? P
  : never;
type Answer<S extends Service, M extends keyof S['methods']> = S['methods'][M]['responseType'] extends {
  fromPartial(o: never): infer R;
}
  ? R
  : never;

/** A raw call of a service as the person of the page: what the app sends, without the app. */
export async function call<S extends Service, M extends keyof S['methods'] & string>(
  page: Page,
  server: Server,
  service: S,
  method: M,
  request: Request<S, M>,
): Promise<Answer<S, M>> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const m = service.methods[method]!;
    const message = (m.requestType as { fromPartial(o: unknown): object }).fromPartial(request);
    return (await firstValueFrom(rpc.transport.request(service as never, m as never, message as never))) as Answer<
      S,
      M
    >;
  } finally {
    rpc.close();
  }
}

/** The status of a refused raw call as "<code>:<message>"; fails when the call goes through. */
export async function refusal(run: Promise<unknown>): Promise<string> {
  try {
    await run;
  } catch (error) {
    const e = error as { code?: number; message?: string };
    return `${e.code}:${e.message}`;
  }
  throw new Error('the call went through');
}

export const key = () => crypto.randomUUID();
export const day = (year: number, month: number, d: number) => ({ year, month, day: d });

/** The ID of a person of the office's list. */
export async function personId(office: Page, server: Server, kind: PersonKind, name: string): Promise<string> {
  const list = await call(office, server, MasterDataServiceDefinition, 'listPeople', { kind, query: name, limit: 5 });
  return list.rows[0]!.id;
}

/** The addresses of the separated parents of Mael (PROFILES, UP-02): two households. */
export async function apart(office: Page, server: Server): Promise<void> {
  const homes = [
    { name: RETO.name, address: { street: 'Hofmatt', postalCode: '3006', town: 'Bern', countryCode: 'CH' } },
    {
      name: SANDRA.name,
      address: { street: 'Bernstrasse', buildingNumber: '8', postalCode: '3600', town: 'Thun', countryCode: 'CH' },
    },
  ];
  for (const { name, address } of homes)
    await call(office, server, MasterDataServiceDefinition, 'updateGuardianContact', {
      idempotencyKey: key(),
      id: await personId(office, server, PersonKind.PERSON_KIND_GUARDIAN, name),
      address,
    });
}

/** The phone numbers of a guardian, by kind. */
export async function phones(
  office: Page,
  server: Server,
  name: string,
  numbers: { mobile?: string; home?: string },
): Promise<void> {
  await call(office, server, MasterDataServiceDefinition, 'updateGuardianContact', {
    idempotencyKey: key(),
    id: await personId(office, server, PersonKind.PERSON_KIND_GUARDIAN, name),
    phones: [
      ...(numbers.mobile ? [{ kind: PhoneKind.PHONE_KIND_MOBILE, number: numbers.mobile }] : []),
      ...(numbers.home ? [{ kind: PhoneKind.PHONE_KIND_PRIVATE, number: numbers.home }] : []),
    ],
  });
}

/** Every right of a guardian who looks after her child. */
export const FULL: GuardianFlags = {
  custody: true,
  academicView: true,
  billing: true,
  pickup: true,
  consentAuthority: true,
  infoOnly: false,
};

/** The rights of a guardian for one of her children. */
export async function rights(
  admin: Page,
  server: Server,
  name: string,
  student: string,
  flags: Partial<GuardianFlags>,
): Promise<void> {
  const studentId = await personId(admin, server, PersonKind.PERSON_KIND_STUDENT, student);
  const { person } = await call(admin, server, MasterDataServiceDefinition, 'getPerson', { id: studentId });
  const link = person!.guardians.find((g) => g.name === name)!;
  await call(admin, server, MasterDataServiceDefinition, 'setGuardianFlags', {
    idempotencyKey: key(),
    reason: 'Entscheid vom Januar',
    studentId,
    guardianId: link.guardianId,
    rowVersion: link.rowVersion,
    flags,
  });
}

/** The excursion of UJ-04.S1 without the form, published by the person of the page; returns its ID. */
export async function publishExcursion(
  teacher: Page,
  server: Server,
  audience?: { kind: AudienceKind; ids?: string[] },
): Promise<string> {
  const form = await call(teacher, server, AnnouncementServiceDefinition, 'getAnnouncementForm', {});
  const content = AnnouncementContent.fromPartial({
    kind: AnnouncementKind.ANNOUNCEMENT_KIND_EVENT,
    title: EXCURSION,
    text: 'Wir verbringen einen Tag im Wald, bauen Unterstände und kochen am Feuer.',
    audience: audience ?? { kind: AudienceKind.AUDIENCE_KIND_CLASSES, ids: [form.classes[0]!.id] },
    event: {
      day: day(2026, 10, 6),
      startsAt: '08:30',
      endsAt: '15:30',
      place: 'Haupteingang Spielhausen',
      registration: true,
      registerUntil: day(2026, 10, 2),
      questions: ['Braucht Regenstiefel der Schule?'],
    },
  });
  const saved = await call(teacher, server, AnnouncementServiceDefinition, 'saveAnnouncement', {
    idempotencyKey: key(),
    content,
    publish: true,
  });
  return saved.announcement!.id;
}

/** An appointment of UJ-04 for one child, on Wednesday 7 October 2026 at 16:00 unless said otherwise; the office names the teacher. */
export async function offerConference(
  staff: Page,
  server: Server,
  child: string,
  options: { teacher?: string; startsAt?: string; day?: LocalDate; roundId?: string } = {},
): Promise<void> {
  const service = ConferenceServiceDefinition;
  let form = await call(staff, server, service, 'getConferenceForm', {});
  const teacherId = form.teachers.find((t) => t.name === options.teacher)?.id ?? '';
  if (teacherId) form = await call(staff, server, service, 'getConferenceForm', { teacherId });
  await call(staff, server, service, 'offerConference', {
    idempotencyKey: key(),
    teacherId,
    studentId: form.students.find((s) => s.name === child)!.id,
    day: options.day ?? day(2026, 10, 7),
    startsAt: options.startsAt ?? '16:00',
    minutes: 30,
    roomId: form.rooms[0]!.id,
    roundId: options.roundId ?? '',
  });
  await server.quiesce();
}

/** The entries of the caller's calendar as her calendar app fetches them from a new subscription link. */
export async function calendarOf(page: Page, server: Server, kind: CalendarKind): Promise<IcsEvent[]> {
  const feed = await call(page, server, CalendarServiceDefinition, 'createCalendarFeed', { kind });
  return feedEvents(`${server.url}${feed.path}`);
}

/** The newest rows of the audit trail with an action, read by the school admin. */
export async function auditOf(admin: Page, server: Server, action: string): Promise<AuditEntry[]> {
  const list = await call(admin, server, GovernanceServiceDefinition, 'listAuditEntries', { actions: [action] });
  return list.entries;
}

/** Many letters to the family of one child, over one connection. */
export async function publishLetters(teacher: Page, server: Server, child: string, count: number): Promise<void> {
  const rpc = await rawRpc(teacher.request, server.url);
  const { methods } = AnnouncementServiceDefinition;
  const service = AnnouncementServiceDefinition;
  try {
    const form = await firstValueFrom(
      rpc.transport.request(
        service,
        methods.getAnnouncementForm,
        methods.getAnnouncementForm.requestType.fromPartial({}),
      ),
    );
    const ids = [form.students.find((s) => s.name === child)!.id];
    for (let n = 1; n <= count; n++)
      await firstValueFrom(
        rpc.transport.request(
          service,
          methods.saveAnnouncement,
          methods.saveAnnouncement.requestType.fromPartial({
            idempotencyKey: key(),
            content: AnnouncementContent.fromPartial({
              kind: AnnouncementKind.ANNOUNCEMENT_KIND_LETTER,
              title: `Brief ${n}`,
              audience: { kind: AudienceKind.AUDIENCE_KIND_GROUP, ids, groupName: 'Einzeln' },
            }),
            publish: true,
          }),
        ),
      );
  } finally {
    rpc.close();
  }
}

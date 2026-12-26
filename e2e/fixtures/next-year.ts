import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  type YearChoice,
  SchoolYearServiceDefinition,
  type YearStudent,
} from '../../frontend/src/gen/schulkern/core/v1/school_year';
import { MasterDataServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/people';
import { YearPart, YearPartAudience } from '../../frontend/src/gen/schulkern/core/v1/year_parts';
import { TODAY, parts } from './early-dates';
import type { Server } from './harness';
import { withRpc } from './health';
import { setUpPlaces, staffId } from './lists';
import { signIn, storedFactor } from './login';
import type { Mail } from './mail';
import type { RawRpc } from './rpc';
import { createYear } from './school-year';
import { seed } from './seed';
import { localDate } from './dates';

// The children of 2027/28 while it is in preparation (UJ-07.S23, S24, S34, S41 to S44, E33): written through the calls of the office.

export const years = SchoolYearServiceDefinition;
const master = MasterDataServiceDefinition;
export const COACHES = YearPart.YEAR_PART_COACHES;
export const CLASSES = YearPart.YEAR_PART_CLASSES;

/** The school with its two sites and three levels on Monday 10.05.2027; the school admin is signed in on the page and has created 2027/28. */
export async function prepareChildren(page: Page, server: Server, mail: Mail): Promise<string> {
  await server.clock.set(`${TODAY}T08:00:00+02:00`);
  storedFactor(server, 'karin', seed.people.karin.email);
  await signIn(page, server, mail, seed.people.karin.email);
  await setUpPlaces(page, server);
  await createYear(page, server);
  return withRpc(page, server, async (rpc) => (await listStudents(rpc)).yearId);
}

export const listStudents = (rpc: RawRpc, studentId = '') =>
  firstValueFrom(rpc.transport.request(years, years.methods.listYearStudents, { studentId }));

/** The child in the year in preparation. */
export async function inYear(rpc: RawRpc, name: string): Promise<YearStudent> {
  const { students } = await listStudents(rpc);
  return students.find((s) => `${s.firstName} ${s.lastName}` === name)!;
}

/** Sets something of a child by hand. */
export async function choose(rpc: RawRpc, name: string, choice: Partial<YearChoice>): Promise<void> {
  const { yearId } = await listStudents(rpc);
  const child = await inYear(rpc, name);
  await firstValueFrom(
    rpc.transport.request(
      years,
      years.methods.saveYearStudents,
      years.methods.saveYearStudents.requestType.fromPartial({
        idempotencyKey: crypto.randomUUID(),
        yearId,
        students: [{ studentId: child.studentId, version: child.version, choice: { ...child.choice, ...choice } }],
      }),
    ),
  );
}

/** Noa Zimmerli enters the Basisstufe, and Ida Kälin goes (UJ-07.S20, S28). */
export async function noaEntersIdaGoes(rpc: RawRpc): Promise<void> {
  const { yearId, classes } = await listStudents(rpc);
  await firstValueFrom(
    rpc.transport.request(
      years,
      years.methods.addYearStudent,
      years.methods.addYearStudent.requestType.fromPartial({
        idempotencyKey: crypto.randomUUID(),
        yearId,
        firstName: 'Noa',
        lastName: 'Zimmerli',
        birthDate: localDate('2022-02-14'),
        grade: 1,
        classId: classes.find((c) => c.name === 'Basisstufe')!.id,
        locale: 'de-CH',
        guardianFirstName: 'Vera',
        guardianLastName: 'Zimmerli',
        guardianEmail: 'vera.zimmerli@example.ch',
      }),
    ),
  );
  await choose(rpc, 'Ida Kälin', { goes: true });
}

/** A child changes her class in the running year. */
export async function changesClass(rpc: RawRpc, name: string, grade: number, className: string): Promise<void> {
  const { studentId } = await inYear(rpc, name);
  const { classes } = await firstValueFrom(rpc.transport.request(master, master.methods.listClasses, {}));
  await firstValueFrom(
    rpc.transport.request(master, master.methods.setStudentClass, {
      idempotencyKey: crypto.randomUUID(),
      studentId,
      grade,
      classId: classes.find((c) => c.name === className)!.id,
      reason: 'Wechsel während des Jahres',
    }),
  );
}

/** The school admin releases a part of the year: to the whole team, or to these people. */
export async function releasePart(
  admin: Page,
  server: Server,
  yearId: string,
  part: YearPart,
  names: readonly string[] = [],
): Promise<void> {
  await withRpc(admin, server, async (rpc) => {
    const userIds: string[] = [];
    for (const name of names) userIds.push(await staffId(rpc, name));
    const audience = names.length
      ? YearPartAudience.YEAR_PART_AUDIENCE_PERSONS
      : YearPartAudience.YEAR_PART_AUDIENCE_TEAM;
    await firstValueFrom(
      rpc.transport.request(parts, parts.methods.saveYearPart, {
        idempotencyKey: crypto.randomUUID(),
        yearId,
        part,
        rowVersion: 0n,
        audience,
        places: [],
        userIds,
        deadline: undefined,
        finishDrafts: false,
      }),
    );
  });
}

const of = (page: Page, id: string) => page.getByTestId(`lists.${id}`);

/** The row of a child on the coach list, by her short name. */
export const coachee = (page: Page, name: string) =>
  of(page, 'coachee').filter({ has: of(page, 'coachee.name').getByText(name, { exact: true }) });

/** The children under a coach. */
export const under = (page: Page, coach: string) =>
  of(page, 'coach')
    .filter({ has: of(page, 'coach.name').getByText(coach, { exact: true }) })
    .getByTestId('lists.coachee.name');

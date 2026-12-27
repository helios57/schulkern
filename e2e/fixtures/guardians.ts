import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  MasterDataServiceDefinition,
  PersonKind,
  SetGuardianFlagsRequest,
} from '../../frontend/src/gen/schulkern/core/v1/people';
import { offerAll } from './behalf';
import { withRpc } from './catalog';
import type { Server } from './harness';
import { useSession } from './login';
import type { Mail } from './mail';
import { JOURNEY_DAY } from './planner';
import { seed } from './seed';
import { epochOf } from './warnings';
import { enrolFor, guardianAccepts } from './week';

/** The family of UP-14 on the day of the journey: Lina Graf, her mother Anna, and her father Daniel, who is only informed. */
export interface LinasFamily {
  office: Page;
  anna: Page;
  daniel: Page;
  linaId: string;
  /** *Singen* of Miriam Hofer in Epoch 2 (Tue W1). */
  singen: string;
  /** The ID of Epoch 2. */
  epoch: string;
}

/** The status of a guardian who was just added. */
const NEW = 'Noch nicht eingeladen';

/** The office adds the family and both parents accept their invitation; `enrolled` puts Lina into *Singen*. */
export async function makeInformedOnly(
  server: Server,
  mail: Mail,
  newPage: () => Promise<Page>,
  { enrolled = true }: { enrolled?: boolean } = {},
): Promise<LinasFamily> {
  const people = MasterDataServiceDefinition;
  const { lina, anna, daniel } = seed.roster.additions;
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const [office, annaPage, danielPage] = await Promise.all([newPage(), newPage(), newPage()]);
  await useSession(office, 'karin');
  const made = await withRpc(office, server, async (admin) => {
    const classes = await firstValueFrom(admin.transport.request(people, people.methods.listClasses, {}));
    const student = await firstValueFrom(
      admin.transport.request(people, people.methods.createStudent, {
        idempotencyKey: crypto.randomUUID(),
        firstName: lina.firstName,
        lastName: lina.lastName,
        birthDate: undefined,
        enteredOn: undefined,
        locale: 'de-CH',
        email: '',
        grade: lina.grade!,
        classId: classes.classes.find((c) => c.name === lina.class)!.id,
        coachUserId: '',
        guardians: [anna, daniel].map((g) => ({
          firstName: g.firstName,
          lastName: g.lastName,
          email: g.email!,
          trialAddress: false,
        })),
      }),
    );
    const person = await firstValueFrom(admin.transport.request(people, people.methods.getPerson, { id: student.id }));
    await firstValueFrom(
      admin.transport.request(
        people,
        people.methods.setGuardianFlags,
        SetGuardianFlagsRequest.fromPartial({
          idempotencyKey: crypto.randomUUID(),
          reason: 'Entscheid vom Januar',
          studentId: student.id,
          guardianId: person.person!.guardians.find((g) => g.name === daniel.name)!.guardianId,
          flags: {
            custody: false,
            academicView: false,
            billing: false,
            pickup: false,
            consentAuthority: false,
            infoOnly: true,
          },
        }),
      ),
    );
    const offered = await offerAll(admin, [
      { title: 'Singen', teacher: 'Miriam Hofer', weekday: 2, window: 1, tenths: 10 },
    ]);
    if (enrolled) await enrolFor(admin, student.id, offered['Singen']!);
    return { linaId: student.id, singen: offered['Singen']!, epoch: (await epochOf(admin, 2)).id };
  });
  await guardianAccepts(office, annaPage, server, mail, { name: anna.name, email: anna.email! }, NEW);
  await guardianAccepts(office, danielPage, server, mail, { name: daniel.name, email: daniel.email! }, NEW);
  return { office, anna: annaPage, daniel: danielPage, ...made };
}

/** The office makes a guardian the mother of more children, by their names; answers the ID of each. Used where a journey needs many reports and not many people. */
export async function linkChildren(
  office: Page,
  server: Server,
  guardian: { name: string; email: string },
  names: readonly string[],
): Promise<Map<string, string>> {
  const people = MasterDataServiceDefinition;
  return withRpc(office, server, async ({ transport }) => {
    const { rows } = await firstValueFrom(
      transport.request(people, people.methods.listPeople, { ...EVERYONE, kind: PersonKind.PERSON_KIND_STUDENT }),
    );
    const [firstName, lastName] = guardian.name.split(' ') as [string, string];
    const hers = seed.roster.guardians.find((g) => g.email === guardian.email)!.children;
    const out = new Map<string, string>();
    for (const name of names) {
      const { id } = rows.find((r) => `${r.firstName} ${r.lastName}` === name)!;
      out.set(name, id);
      if (hers.includes(name)) continue;
      await firstValueFrom(
        transport.request(people, people.methods.linkGuardian, {
          idempotencyKey: crypto.randomUUID(),
          studentId: id,
          firstName,
          lastName,
          email: guardian.email,
          flags: {
            custody: true,
            academicView: true,
            billing: false,
            pickup: true,
            consentAuthority: true,
            infoOnly: false,
          },
          trialAddress: false,
          validFrom: undefined,
          validUntil: undefined,
          invite: false,
          restrictedPersonConfirmed: false,
        }),
      );
    }
    return out;
  });
}

const EVERYONE = { query: '', classId: '', status: 0, siteId: '', limit: 500 };

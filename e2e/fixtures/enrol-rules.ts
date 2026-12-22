import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { EnrolmentRuleServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/enrolment_rules';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import type { Server } from './harness';
import { signIn, useSession } from './login';
import type { Mail } from './mail';
import { JOURNEY_DAY } from './planner';
import { type RawRpc, rawRpc } from './rpc';
import { seed } from './seed';
import { createModule, epochOf, offer } from './warnings';
import { studentIds } from './week';

/** Leo's level and Nora's, by the default levels of the seed. */
export const PRIMARY = 'Primarschule';
export const UPPER = 'Orientierungsschule';
export const LEO = seed.roster.students.find((s) => s.name === 'Leo Keller')!;
export const NORA = seed.roster.students.find((s) => s.persona === seed.people.nora.persona)!;

/** Sets who enrols the students of a level, as the school admin. */
export async function setRule(admin: RawRpc, level: string, student: boolean, guardians: boolean): Promise<void> {
  const service = EnrolmentRuleServiceDefinition;
  const { rules } = await firstValueFrom(admin.transport.request(service, service.methods.listEnrolmentRules, {}));
  const levelId = rules.find((r) => r.name === level)!.levelId;
  await firstValueFrom(
    admin.transport.request(service, service.methods.saveEnrolmentRule, {
      idempotencyKey: crypto.randomUUID(),
      levelId,
      student,
      guardians,
    }),
  );
}

/** The setting of issue #423: only the coach enrols on Leo's level, Nora enrols herself, the parents nowhere. */
export async function onlyCoach(admin: RawRpc): Promise<void> {
  await setRule(admin, PRIMARY, false, false);
  await setRule(admin, UPPER, true, false);
}

export interface EnrolWorld {
  office: Page;
  /** Mirjam Keller, the mother of Leo and Nora. */
  mirjam: Page;
  leo: string;
  nora: string;
  epochId: string;
  /** Two modules of Tuesday's first window and one of Thursday's. */
  offerings: Record<'Werken' | 'Malen' | 'Singen', string>;
}

/** 2026-10-06, the window of Epoch 2 is open: three modules, Karin and Mirjam signed in. */
export async function enrolWorld(server: Server, mail: Mail, newPage: () => Promise<Page>): Promise<EnrolWorld> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  try {
    const epochId = (await epochOf(admin, 2)).id;
    const make = async (title: string, teacher: string, weekday: number) =>
      offer(admin, await createModule(admin, title, '', ModuleKind.MODULE_KIND_GUIDED, 10), teacher, {
        epochId,
        weekday,
        firstWindow: 1,
        lastWindow: 1,
      });
    const offerings = {
      Werken: await make('Werken', 'Ruth Ammann', 2),
      Malen: await make('Malen', 'Petra Lang', 2),
      Singen: await make('Singen', 'Daniel Ryser', 4),
    };
    const ids = await studentIds(admin);
    const mirjam = await newPage();
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    return { office, mirjam, leo: ids.get(LEO.name)!, nora: ids.get(NORA.name)!, epochId, offerings };
  } finally {
    admin.close();
  }
}

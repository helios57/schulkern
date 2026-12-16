import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { EnrolmentAdminServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/enrolments';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { TeacherServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/teacher';
import { enrolWithNote, ELIN } from './decide';
import type { Server } from './harness';
import { type RawRpc, rawRpc } from './rpc';
import { enrolFor, studentIds } from './week';
import { createModule, epochOf, offer } from './warnings';
import type { SofiaWorld } from './weekplans';

/**
 * The preconditions of slice 2D.12 (UJ-16.S32, E23) as a test writes them through the domain services, on top of
 * Sofia's drawn world: Elin Bucher (coach Lukas Meier) holds *Metallwerkstatt* (Ruth Ammann, Tue W4, entered by the
 * school admin) and asks for *Holzwerkstatt II* (Tue W4-W5) with a note, so her enrolment waits with the warning
 * `CLASH`.
 */
const teacher = TeacherServiceDefinition;
const admin = EnrolmentAdminServiceDefinition;

/** The note Elin writes to Lukas Meier. */
export const ELIN_NOTE = 'Ich arbeite gern mit Holz.';

/** Elin's pending enrolment in *Holzwerkstatt II*; `elin` is her signed-in page. Returns the students' IDs by name. */
export async function elinWaits(w: SofiaWorld, server: Server, elin: Page): Promise<Map<string, string>> {
  const office = await rawRpc(w.office.request, server.url);
  let ids: Map<string, string>;
  try {
    ids = await studentIds(office);
    const module = await createModule(office, 'Metallwerkstatt', 'Werken', ModuleKind.MODULE_KIND_GUIDED, 10);
    const metall = await offer(office, module, 'Ruth Ammann', {
      epochId: (await epochOf(office, 2)).id,
      weekday: 2,
      firstWindow: 4,
      lastWindow: 4,
    });
    await enrolFor(office, ids.get(ELIN.name)!, metall);
  } finally {
    office.close();
  }
  await enrolWithNote(elin, server, w.world.offerings['holz']!, ELIN_NOTE);
  await server.quiesce();
  return ids;
}

/** What the person of the page reads of an offering (TeacherService.GetTeacherOffering). */
export function readOffering(rpc: RawRpc, offeringId: string) {
  return firstValueFrom(
    rpc.transport.request(teacher, teacher.methods.getTeacherOffering, { offeringId, withPool: false }),
  );
}

/** The office's roster of an offering: its participants and its waitlist. */
export function roster(rpc: RawRpc, offeringId: string) {
  return firstValueFrom(rpc.transport.request(admin, admin.methods.getOfferingEnrolments, { offeringId }));
}

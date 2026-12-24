import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  AbsenceHalf,
  AbsenceServiceDefinition,
  ReportAbsenceRequest,
  type ReportAbsenceResponse,
} from '../../frontend/src/gen/schulkern/absences/v1/absences';
import type { LocalDate } from '../../frontend/src/gen/schulkern/common/v1/types';
import { withRpc } from './catalog';
import type { Server } from './harness';

// The absences of the journeys (UJ-03, UJ-17.E35), reported over the raw client of a guardian.

export const absences = AbsenceServiceDefinition;

export interface PlannedAbsence {
  firstName: string;
  first: LocalDate;
  last?: LocalDate;
  half?: AbsenceHalf;
  note?: string;
  sendRequest?: boolean;
}

/** The guardian of the page reports a child absent with the category *Krankheit*. */
export async function reportAbsent(page: Page, server: Server, a: PlannedAbsence): Promise<ReportAbsenceResponse> {
  return withRpc(page, server, async (rpc) => {
    const family = await firstValueFrom(rpc.transport.request(absences, absences.methods.getFamilyAbsences, {}));
    const request = ReportAbsenceRequest.fromPartial({
      idempotencyKey: crypto.randomUUID(),
      studentId: family.children.find((c) => c.firstName === a.firstName)!.studentId,
      days: { firstDay: a.first, lastDay: a.last ?? a.first, half: a.half ?? AbsenceHalf.ABSENCE_HALF_DAY },
      categoryId: family.categories.find((c) => c.builtin === 'ILLNESS')!.id,
      note: a.note ?? '',
      sendRequest: a.sendRequest ?? false,
    });
    return firstValueFrom(rpc.transport.request(absences, absences.methods.reportAbsence, request));
  });
}

/** The guardian of the page reports many of her children absent for one whole day, one after the other over one connection. */
export async function reportAll(
  page: Page,
  server: Server,
  students: readonly string[],
  day: LocalDate,
): Promise<void> {
  await withRpc(page, server, async (rpc) => {
    const family = await firstValueFrom(rpc.transport.request(absences, absences.methods.getFamilyAbsences, {}));
    const categoryId = family.categories.find((c) => c.builtin === 'ILLNESS')!.id;
    for (const studentId of students) {
      const days = { firstDay: day, lastDay: day, half: AbsenceHalf.ABSENCE_HALF_DAY };
      const request = ReportAbsenceRequest.fromPartial({
        idempotencyKey: crypto.randomUUID(),
        studentId,
        days,
        categoryId,
      });
      await firstValueFrom(rpc.transport.request(absences, absences.methods.reportAbsence, request));
    }
  });
}

/** The guardian of the page withdraws one of the absences in her list. */
export async function withdrawOne(page: Page, server: Server): Promise<void> {
  await withRpc(page, server, async (rpc) => {
    const family = await firstValueFrom(rpc.transport.request(absences, absences.methods.getFamilyAbsences, {}));
    const { id, version } = family.absences[0]!;
    await firstValueFrom(
      rpc.transport.request(absences, absences.methods.cancelAbsence, {
        idempotencyKey: crypto.randomUUID(),
        absenceId: id,
        version,
        overrideReason: '',
      }),
    );
  });
}

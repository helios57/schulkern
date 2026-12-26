import { Injectable, Signal, WritableSignal, computed, inject } from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { NG_GO_RPC_CLIENT, GrpcError, GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import datesCss from '../../../styles/dates.css' with { loader: 'file' };
import { SchoolYearServiceDefinition, YearStudentSave } from '../../../gen/schulkern/core/v1/school_year';
import { YearPart } from '../../../gen/schulkern/core/v1/year_parts';
import type { PartEntry } from '../dates/early-part';
import { I18n } from '../i18n/i18n';
import { lazyCard } from '../lazy-card';
import { loadStyles } from '../styles';

/** What the class list and the coach list have in common in the year in preparation (UJ-07.S23, S41, S42). */
export interface NextYear {
  /** The list on the page is the one of the year in preparation. */
  readonly on: Signal<boolean>;
  /** *In Vorbereitung* beside its name in the filter. */
  readonly name: (year: { readonly id: string; readonly name: string }) => string;
  /** The card of whoever of the team has the part early. */
  readonly card: ReturnType<typeof lazyCard>;
  readonly inputs: Signal<Record<string, unknown>>;
}

/** Called where inject() works. */
export function nextYear(
  part: YearPart,
  list: () => { readonly yearId: string; readonly preparedYearId: string } | null,
  yearName: () => string,
  entries: () => readonly PartEntry[],
): NextYear {
  const i18n = inject(I18n);
  const on = computed(() => {
    const l = list();
    return !!l && !!l.preparedYearId && l.yearId === l.preparedYearId;
  });
  // With its styles, so that it never stands there without them.
  const card = lazyCard(
    () => Promise.all([import('../dates/early-list'), loadStyles(datesCss)]).then(([m]) => m.EarlyList),
    on,
  );
  return {
    on,
    name: (y) => (y.id === list()?.preparedYearId ? `${y.name} · ${i18n.t('lists.prepared')}` : y.name),
    card,
    inputs: computed(() => ({ part, yearId: list()?.yearId ?? '', yearName: yearName(), entries: entries() })),
  };
}

/** The year the address asks for: a notice leads to the year in preparation. Called where inject() works. */
export const askedYear = (): string => inject(ActivatedRoute).snapshot.queryParamMap.get('year') ?? '';

/** The year of the address is not there for her any more, for example because it was taken back: the list falls back to the running one. */
export function yearIsGone(error: unknown, yearId: WritableSignal<string>): boolean {
  if (!yearId() || !(error instanceof GrpcError) || error.code !== GrpcStatus.NOT_FOUND) return false;
  yearId.set('');
  return true;
}

/** The coach of a child in the year in preparation, from the coach list: it stands there by hand and tells nobody (REQ-CUST-ACAD-082; UJ-07.S23). */
@Injectable()
export class NextCoach {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = SchoolYearServiceDefinition;

  /** Sets the coach and keeps what else stands by hand; answers with the way back. */
  async set(yearId: string, studentId: string, coachUserId: string): Promise<YearStudentSave> {
    const { students } = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.listYearStudents, { studentId }),
    );
    const child = students.find((s) => s.studentId === studentId);
    if (!child) throw new Error('the child is not in the year');
    const version = await this.save(yearId, {
      studentId,
      version: child.version,
      choice: { ...child.choice, coachUserId },
      // The list says nothing of a change of the current year, so that stays open.
      keepsOpen: true,
    });
    return { studentId, version, choice: child.choice, keepsOpen: true };
  }

  async save(yearId: string, student: YearStudentSave): Promise<bigint> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveYearStudents, {
        idempotencyKey: crypto.randomUUID(),
        yearId,
        students: [student],
      }),
    );
    return answer.versions[0]?.version ?? 0n;
  }
}

import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import {
  DaySheetServiceDefinition,
  GetDaySheetResponse,
  ModuleCheckIn,
  NotThereMark,
} from '../../../../gen/schulkern/epochs/v1/daysheet';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import { EventStream } from '../../../core/rpc/events';
import { ABSENCES_EVENT } from '../../../core/shell/daily';

/** The live event of a mark set or removed (scopes: the office and every teacher). */
const EVENT = 'schulkern.epochs.v1.NotThereChanged';

/** What the screen asks for: the epoch, the date or the weekday, the grid. */
export interface SheetQuery {
  epochId: string;
  date: LocalDate | undefined;
  weekday: number;
  gridId: string;
}

/**
 * The day sheet and the marks *nicht da* (DaySheetService, slice 2E.6; board DaySheet). `changes` moves with every mark and absence of
 * anyone and every reload the stream asks for, so the page loads again ("live").
 */
@Injectable()
export class DaySheetApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = DaySheetServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(EVENT).subscribe(bump),
      events?.of(ABSENCES_EVENT).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  sheet(q: SheetQuery): Promise<GetDaySheetResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getDaySheet, q));
  }

  async marks(date: LocalDate): Promise<NotThereMark[]> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.listNotThere, { date })))
      .marks;
  }

  async mark(studentId: string, date: LocalDate, windowId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setNotThere, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        date,
        windowId,
      }),
    );
  }

  async unmark(studentId: string, date: LocalDate, windowId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.clearNotThere, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        date,
        windowId,
      }),
    );
  }

  /** The modules of a date with their check-in. */
  async modules(date: LocalDate, gridId: string): Promise<ModuleCheckIn[]> {
    const request = this.transport.request(this.service, this.service.methods.listModuleCheckIns, { date, gridId });
    return (await firstValueFrom(request)).modules;
  }

  async tickModule(offeringId: string, studentId: string, here: boolean): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), offeringId, studentId, here };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.tickModule, request));
  }

  async finishModule(offeringId: string, missingIds: string[]): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), offeringId, missingIds };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.finishModule, request));
  }

  /** The sheet as an A4 PDF: with the date (and its marks), or the sheet of the weekday. */
  async pdf(q: SheetQuery): Promise<ExportFile> {
    const answer = await firstValueFrom(this.transport.request(this.service, this.service.methods.getDaySheetPdf, q));
    return answer.file!;
  }
}

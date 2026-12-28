import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  ListClassesResponse,
  MasterDataServiceDefinition,
  SaveClassResponse,
  SchoolClass,
} from '../../../gen/schulkern/core/v1/people';
import {
  SaveSchoolSettingsRequest,
  SaveSchoolSettingsResponse,
  DeleteTimeGridResponse,
  SaveTimeGridRequest,
  SaveTimeGridResponse,
  SaveTimeWindowsRequest,
  SaveTimeWindowsResponse,
  SchoolSettings,
  SchoolSettingsChanged,
  SetSubjectColourResponse,
  SettingsServiceDefinition,
} from '../../../gen/schulkern/core/v1/settings';
import { EventStream } from '../rpc/events';
import { SETTINGS_CHANGED } from '../rpc/session.store';
import { Turns } from '../rpc/turns';
import { SavedPart, forNow, partOf, untouched } from './sections';

/**
 * The school settings (SettingsService) for the settings pages (the settings and the time windows). `settings` holds the newest version
 * this page knows: its own saves, the live changes of another admin, and a reload after a gap.
 */
@Injectable()
export class SettingsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = SettingsServiceDefinition;
  /** The settings; null until the first answer. */
  readonly settings = signal<SchoolSettings | null>(null);

  constructor() {
    const events = inject(EventStream);
    const live = events.of(SETTINGS_CHANGED).subscribe((event) => {
      const changed = SchoolSettingsChanged.decode(event.payload).settings;
      // The event carries no usage counts (they are the school admin's only): a page that holds them
      // asks again instead of dropping them.
      const held = this.settings();
      const counts =
        !!held && [...held.timeWindows, ...held.timeGrids, ...held.rooms, ...held.subjects].some((x) => x.uses > 0);
      // The event says nothing about whom a switch-off reaches either (slice 5A.3).
      // And nothing about a next school year in preparation, which is for the office alone (slice 11A.2a).
      if (changed && (counts || held?.reach || held?.nextCalendar?.yearId || held?.canCreateNextYear))
        void this.load().catch(() => undefined);
      else if (changed) this.take(changed);
    });
    const snapshots = events.snapshots.subscribe(() => void this.load().catch(() => undefined));
    inject(DestroyRef).onDestroy(() => {
      live.unsubscribe();
      snapshots.unsubscribe();
    });
  }

  async load(): Promise<void> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getSchoolSettings, {}),
    );
    if (answer.settings) this.take(answer.settings);
  }

  /** Saves one card; `opened` is the settings its form started from (see `fresh`). */
  async save(
    request: Omit<SaveSchoolSettingsRequest, 'expectedVersion'>,
    opened: SchoolSettings | null,
  ): Promise<SaveSchoolSettingsResponse> {
    const section = request.section!;
    const answer = await this.fresh(
      opened,
      (now) => partOf(section, now),
      (expectedVersion, now) =>
        firstValueFrom(
          this.transport.request(this.service, this.service.methods.saveSchoolSettings, {
            ...request,
            section: now ? forNow(section, now) : section,
            expectedVersion,
          }),
        ),
    );
    if (answer.settings) this.take(answer.settings);
    return answer;
  }

  async saveTimeWindows(
    request: Omit<SaveTimeWindowsRequest, 'expectedVersion'>,
    opened: SchoolSettings | null,
  ): Promise<SaveTimeWindowsResponse> {
    const answer = await this.fresh(
      opened,
      () => ({ windowsOf: request.gridId }),
      (expectedVersion) =>
        firstValueFrom(
          this.transport.request(this.service, this.service.methods.saveTimeWindows, { ...request, expectedVersion }),
        ),
    );
    if (answer.settings) this.take(answer.settings);
    return answer;
  }

  /** Creates or changes a time grid (slice 2D.10); the answer names it. */
  async saveTimeGrid(request: Omit<SaveTimeGridRequest, 'expectedVersion'>): Promise<SaveTimeGridResponse> {
    const answer = await this.fresh(
      this.settings(),
      () => 'newGrid',
      (expectedVersion) =>
        firstValueFrom(
          this.transport.request(this.service, this.service.methods.saveTimeGrid, { ...request, expectedVersion }),
        ),
    );
    if (answer.settings) this.take(answer.settings);
    return answer;
  }

  async deleteTimeGrid(gridId: string): Promise<DeleteTimeGridResponse> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.deleteTimeGrid, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: this.settings()?.version ?? 0n,
        gridId,
      }),
    );
    if (answer.settings) this.take(answer.settings);
    return answer;
  }

  /** Gives a subject a colour of the palette (1-12), or none (0); the settings follow the answer. */
  setSubjectColour(subjectId: string, colour: number): Promise<SetSubjectColourResponse> {
    return this.colours.run(() => this.sendColour(subjectId, colour));
  }

  /** Each colour goes out on the version the one before left: the second of two quick choices is not refused as stale. */
  private readonly colours = new Turns();

  private async sendColour(subjectId: string, colour: number): Promise<SetSubjectColourResponse> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setSubjectColour, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: this.settings()?.version ?? 0n,
        subjectId,
        colour,
      }),
    );
    if (answer.settings) this.take(answer.settings);
    return answer;
  }

  /** The classes of the current school year with their sites (the school admin's Standorte, slice 1B.2). */
  classes(): Promise<ListClassesResponse> {
    const people = MasterDataServiceDefinition;
    return firstValueFrom(this.transport.request(people, people.methods.listClasses, {}));
  }

  /** Legt eine Klasse an oder ändert sie (slice 1D.17); the class teacher is told, the students' coach changes follow. */
  async saveClass(request: {
    idempotencyKey: string;
    classId: string;
    name: string;
    siteId: string;
    classTeacherId: string;
    confirmNoCoach: boolean;
    /** The class as the form was opened with it; undefined for a new one. */
    opened: SchoolClass | undefined;
  }): Promise<SaveClassResponse> {
    const people = MasterDataServiceDefinition;
    return firstValueFrom(this.transport.request(people, people.methods.saveClass, request));
  }

  async archiveClass(classId: string): Promise<void> {
    const people = MasterDataServiceDefinition;
    await firstValueFrom(
      this.transport.request(people, people.methods.archiveClass, { idempotencyKey: crypto.randomUUID(), classId }),
    );
  }

  async restoreClass(classId: string): Promise<void> {
    const people = MasterDataServiceDefinition;
    await firstValueFrom(
      this.transport.request(people, people.methods.restoreClass, { idempotencyKey: crypto.randomUUID(), classId }),
    );
  }

  /**
   * Sends a save with the version its form started from. All cards share one version, so the server refuses it as stale
   * (ABORTED) also when only another card was saved meanwhile; then nothing speaks against the change, and it is sent once
   * more on the new version (issue 359). When the part itself changed, the refusal stands: nobody's change is overwritten.
   */
  private async fresh<T>(
    opened: SchoolSettings | null,
    part: (now: SchoolSettings) => SavedPart,
    send: (expectedVersion: bigint, now?: SchoolSettings) => Promise<T>,
  ): Promise<T> {
    try {
      return await send(opened?.version ?? 0n);
    } catch (error) {
      if (!(error instanceof GrpcError) || error.code !== GrpcStatus.ABORTED) throw error;
      await this.load().catch(() => undefined);
      const now = this.settings();
      if (!opened || !now || now.version === opened.version || !untouched(opened, now, part(now))) throw error;
      return send(now.version, now);
    }
  }

  /** Keeps the newer of two versions: a live change older than what the page holds is dropped. */
  private take(next: SchoolSettings): void {
    const held = this.settings();
    if (!held || next.version >= held.version) this.settings.set(next);
  }
}

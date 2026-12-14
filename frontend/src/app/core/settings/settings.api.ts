import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ListClassesResponse, MasterDataServiceDefinition } from '../../../gen/schulkern/core/v1/people';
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
      if (changed && counts) void this.load().catch(() => undefined);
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

  async save(request: SaveSchoolSettingsRequest): Promise<SaveSchoolSettingsResponse> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveSchoolSettings, request),
    );
    if (answer.settings) this.take(answer.settings);
    return answer;
  }

  async saveTimeWindows(request: SaveTimeWindowsRequest): Promise<SaveTimeWindowsResponse> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveTimeWindows, request),
    );
    if (answer.settings) this.take(answer.settings);
    return answer;
  }

  /** Creates or changes a time grid (slice 2D.10); the answer names it. */
  async saveTimeGrid(request: SaveTimeGridRequest): Promise<SaveTimeGridResponse> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveTimeGrid, request),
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
  async setSubjectColour(subjectId: string, colour: number): Promise<SetSubjectColourResponse> {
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
  }): Promise<void> {
    const people = MasterDataServiceDefinition;
    await firstValueFrom(this.transport.request(people, people.methods.saveClass, request));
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

  /** Keeps the newer of two versions: a live change older than what the page holds is dropped. */
  private take(next: SchoolSettings): void {
    const held = this.settings();
    if (!held || next.version >= held.version) this.settings.set(next);
  }
}

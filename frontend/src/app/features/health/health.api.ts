import { DOCUMENT, DestroyRef, Injectable, computed, inject, signal } from '@angular/core';
import { ConnectionState, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Observable, firstValueFrom, takeUntil } from 'rxjs';
import {
  EmergencyContactServiceDefinition,
  EmergencyContacts,
  EmergencyContactsChanged,
  ListEmergencyContactsResponse,
  SaveEmergencyContactRequest,
} from '../../../gen/schulkern/core/v1/contacts';
import { FamilyServiceDefinition, MyChild } from '../../../gen/schulkern/core/v1/family';
import {
  AccessLogCheck,
  CloseSafetyFlagResponse,
  GetHealthProfileResponse,
  GetHealthSummaryResponse,
  HealthAccessLogServiceDefinition,
  HealthChanged,
  HealthServiceDefinition,
  HealthStudent,
  ListEmergencyCardsResponse,
  ListHealthAccessRequest,
  ListHealthAccessResponse,
  OpenEmergencyCardInEmergencyResponse,
  OpenEmergencyCardResponse,
  ReadHealthInSingleCaseResponse,
  ReadParentsNoteResponse,
  SafetyFlag,
  SaveHealthDataRequest,
  SaveHealthDataResponse,
} from '../../../gen/schulkern/health/v1/health';
import { EventStream } from '../../core/rpc/events';
import { SessionStore } from '../../core/rpc/session.store';

const HEALTH_EVENT = 'schulkern.health.v1.HealthChanged';
const CONTACTS_EVENT = 'schulkern.core.v1.EmergencyContactsChanged';

/** Something changed for a student (undefined: for anyone, the stream asks for a reload); a new object for each change. */
export interface Change {
  readonly studentId: string | undefined;
  /** The version of the data after the change; 0 for a change of the consent. */
  readonly rowVersion?: bigint;
}

/**
 * The services of the feature health and the emergency contacts of core. The live events name the student only: `health` and `contacts`
 * hold the last change, and the open page decides whether it is about its student. Nothing of a health text is kept here.
 */
@Injectable()
export class HealthApi {
  private readonly client = inject(NG_GO_RPC_CLIENT);
  private readonly transport = this.client.createTransport();
  /** The device knows that it has no network, long before the client gives its silent socket up. */
  private readonly online = signal(true);
  /** While this is false a call would wait and go out later, when nobody expects it any more. */
  readonly connected = computed(() => this.online() && this.client.connectionState() === ConnectionState.Connected);
  private readonly rpc = HealthServiceDefinition;
  private readonly people = EmergencyContactServiceDefinition;
  private readonly session = inject(SessionStore, { optional: true });
  readonly health = signal<Change | null>(null);
  readonly contacts = signal<Change | null>(null);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const subs = [
      events
        ?.of(HEALTH_EVENT)
        .subscribe((e) =>
          this.health.set({ studentId: HealthChanged.decode(e.payload).studentId, rowVersion: e.rowVersion }),
        ),
      events
        ?.of(CONTACTS_EVENT)
        .subscribe((e) => this.contacts.set({ studentId: EmergencyContactsChanged.decode(e.payload).studentId })),
      events?.snapshots.subscribe(() => {
        this.health.set({ studentId: undefined });
        this.contacts.set({ studentId: undefined });
      }),
    ];
    const view = inject(DOCUMENT).defaultView;
    const look = () => {
      const on = view?.navigator.onLine !== false;
      if (on && !this.online()) this.reconnect();
      this.online.set(on);
    };
    look();
    view?.addEventListener('online', look);
    view?.addEventListener('offline', look);
    inject(DestroyRef).onDestroy(() => {
      subs.forEach((s) => s?.unsubscribe());
      view?.removeEventListener('online', look);
      view?.removeEventListener('offline', look);
    });
  }

  /** The children the guardian has custody of: whose health data she keeps. */
  async children(): Promise<MyChild[]> {
    const answer = await firstValueFrom(
      this.transport.request(FamilyServiceDefinition, FamilyServiceDefinition.methods.listMyChildren, {}),
    );
    return answer.children.filter((c) => c.custody);
  }

  profile(studentId: string): Promise<GetHealthProfileResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getHealthProfile, { studentId }));
  }

  async give(idempotencyKey: string, studentId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.giveHealthConsent, { idempotencyKey, studentId }),
    );
  }

  async askForConsent(idempotencyKey: string, studentId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.askForHealthConsent, { idempotencyKey, studentId }),
    );
  }

  async revoke(idempotencyKey: string, studentId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.revokeHealthConsent, { idempotencyKey, studentId }),
    );
  }

  save(request: SaveHealthDataRequest): Promise<SaveHealthDataResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveHealthData, request));
  }

  summary(studentId: string): Promise<GetHealthSummaryResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getHealthSummary, { studentId }));
  }

  cards(): Promise<ListEmergencyCardsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listEmergencyCards, {}));
  }

  openCard(studentId: string): Promise<OpenEmergencyCardResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.openEmergencyCard, { studentId }));
  }

  readNote(studentId: string): Promise<ReadParentsNoteResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.readParentsNote, { studentId }));
  }

  singleCase(studentId: string, reason: string): Promise<ReadHealthInSingleCaseResponse> {
    return firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.readHealthInSingleCase, { studentId, reason }),
    );
  }

  async atSchool(): Promise<HealthStudent[]> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listStudentsInEmergency, {})))
      .students;
  }

  /** Tries the connection again at once, instead of at the end of the client's own wait. */
  reconnect(): void {
    this.client.reconnect();
  }

  /** Opens the card of a child with *Notfall*; `stop` takes the call back, so it never goes out later. */
  emergency(
    idempotencyKey: string,
    studentId: string,
    stop: Observable<unknown>,
  ): Promise<OpenEmergencyCardInEmergencyResponse> {
    return firstValueFrom(
      this.transport
        .request(this.rpc, this.rpc.methods.openEmergencyCardInEmergency, { idempotencyKey, studentId })
        .pipe(takeUntil(stop)),
    );
  }

  async flags(): Promise<SafetyFlag[]> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listSafetyFlags, {}))).flags;
  }

  closeFlag(idempotencyKey: string, flagId: string, talked: boolean): Promise<CloseSafetyFlagResponse> {
    return firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.closeSafetyFlag, { idempotencyKey, flagId, talked }),
    );
  }

  accesses(request: ListHealthAccessRequest): Promise<ListHealthAccessResponse> {
    const log = HealthAccessLogServiceDefinition;
    return firstValueFrom(this.transport.request(log, log.methods.listHealthAccess, request));
  }

  async check(): Promise<AccessLogCheck | undefined> {
    const log = HealthAccessLogServiceDefinition;
    return (await firstValueFrom(this.transport.request(log, log.methods.checkAccessLog, {}))).check;
  }

  /** The list as her view shows it: a teacher reads that of her own child as staff and keeps it as a guardian. */
  contactList(studentId: string): Promise<ListEmergencyContactsResponse> {
    return firstValueFrom(
      this.transport.request(this.people, this.people.methods.listEmergencyContacts, {
        studentId,
        view: this.session?.view(),
      }),
    );
  }

  async saveContact(request: SaveEmergencyContactRequest): Promise<EmergencyContacts | undefined> {
    return (
      await firstValueFrom(this.transport.request(this.people, this.people.methods.saveEmergencyContact, request))
    ).list;
  }

  async moveContact(
    idempotencyKey: string,
    studentId: string,
    rowVersion: bigint,
    contactId: string,
  ): Promise<EmergencyContacts | undefined> {
    const request = { idempotencyKey, studentId, rowVersion, contactId };
    return (
      await firstValueFrom(this.transport.request(this.people, this.people.methods.moveEmergencyContact, request))
    ).list;
  }

  async removeContact(
    idempotencyKey: string,
    studentId: string,
    rowVersion: bigint,
    contactId: string,
  ): Promise<EmergencyContacts | undefined> {
    const request = { idempotencyKey, studentId, rowVersion, contactId };
    return (
      await firstValueFrom(this.transport.request(this.people, this.people.methods.removeEmergencyContact, request))
    ).list;
  }
}

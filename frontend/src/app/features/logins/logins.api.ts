import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject, firstValueFrom } from 'rxjs';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  GetStudentLoginsResponse,
  ListLoginLogRequest,
  ListLoginLogResponse,
  ListLoginServicesResponse,
  ListLoginsResponse,
  LoginEntryRow,
  LoginScope,
  LoginServiceSettings,
  LoginServicesServiceDefinition,
  LoginValue,
  LoginsChanged,
  LoginsServiceDefinition,
  NewLogin,
  PrintLoginsResponse,
  SaveLoginServiceResponse,
  SaveLoginsResponse,
} from '../../../gen/schulkern/logins/v1/logins';
import { Commands } from '../../core/rpc/attempt';
import { EventStream } from '../../core/rpc/events';

const LOGINS_EVENT = 'schulkern.logins.v1.LoginsChanged';

/** The view of a person with several roles, which the client fills in where it matters (core/rpc/view.ts). */
const view = Role.ROLE_UNSPECIFIED;

/**
 * The services of the feature logins. `changes` moves with every live change and every reload the stream asks for, so an open page reads again; `live`
 * says what a change was about, so that it touches only the child and the fields it names. What `reveal` answers is handed to the caller and kept nowhere here.
 */
@Injectable()
export class LoginsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = LoginsServiceDefinition;
  private readonly settings = LoginServicesServiceDefinition;
  private readonly commands = new Commands();
  /** Apart from the others: a choice is saved while a form waits for its answer. */
  private readonly choices = new Commands();
  readonly changes = signal(0);
  readonly live = new Subject<LoginsChanged>();

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(LOGINS_EVENT).subscribe((event) => {
        this.live.next(LoginsChanged.decode(event.payload));
        bump();
      }),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  list(): Promise<ListLoginsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listLogins, { view }));
  }

  student(studentId: string): Promise<GetStudentLoginsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getStudentLogins, { studentId, view }));
  }

  async reveal(studentId: string, serviceId: string): Promise<LoginValue[]> {
    const request = { studentId, serviceId, view };
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.revealLogin, request))).values;
  }

  print(whom: { studentId: string } | { classId: string }): Promise<PrintLoginsResponse> {
    const request = { studentId: '', classId: '', ...whom, view };
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.printLogins, request));
  }

  async entry(serviceId: string): Promise<LoginEntryRow[]> {
    const request = { serviceId, view };
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getLoginEntry, request))).rows;
  }

  save(serviceId: string, rows: NewLogin[]): Promise<SaveLoginsResponse> {
    return this.commands.send('saveLogins', { serviceId, rows, view }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.saveLogins, request),
    );
  }

  /** Keeps what the caller narrowed the list to. */
  async choose(scope: LoginScope): Promise<void> {
    await this.choices.send('setLoginScope', { scope }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.setLoginScope, request),
    );
  }

  services(): Promise<ListLoginServicesResponse> {
    return firstValueFrom(this.transport.request(this.settings, this.settings.methods.listLoginServices, {}));
  }

  saveService(service: LoginServiceSettings, removedValues: number): Promise<SaveLoginServiceResponse> {
    return this.commands.send('saveLoginService', { service, removedValues }, (request) =>
      this.transport.request(this.settings, this.settings.methods.saveLoginService, request),
    );
  }

  async saveLogReads(logReads: boolean): Promise<void> {
    await this.choices.send('saveLoginSettings', { logReads }, (request) =>
      this.transport.request(this.settings, this.settings.methods.saveLoginSettings, request),
    );
  }

  removeService(serviceId: string, children: number): Promise<unknown> {
    return this.commands.send('deleteLoginService', { serviceId, children }, (request) =>
      this.transport.request(this.settings, this.settings.methods.deleteLoginService, request),
    );
  }

  log(request: ListLoginLogRequest): Promise<ListLoginLogResponse> {
    return firstValueFrom(this.transport.request(this.settings, this.settings.methods.listLoginLog, request));
  }
}

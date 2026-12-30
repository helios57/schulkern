import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import {
  AnswerPermissionRequest,
  ChildPermissions,
  GetPermissionSettingsResponse,
  ListAllowedResponse,
  PermissionServiceDefinition,
  PermissionTopic,
  PermissionsChanged,
} from '../../../gen/schulkern/core/v1/permissions';
import type { I18n } from '../i18n/i18n';
import { pdfOf } from '../lists/lists.api';
import { PEOPLE_EVENT } from '../people/people.api';
import { EventStream } from '../rpc/events';

const EVENT = 'schulkern.core.v1.PermissionsChanged';

/** What a topic is called on a page that shows more than photos: a question about them is called "Schulintern" alone. */
export function topicName(
  i18n: Pick<I18n, 't'>,
  topic: { readonly photo: boolean; readonly name: string } | undefined,
): string {
  return topic?.photo ? i18n.t('permissions.photo.of', { audience: topic.name }) : (topic?.name ?? '');
}

/** An answer by its place, the most careful one first; photos are no or yes. */
export function choiceName(
  i18n: Pick<I18n, 't'>,
  topic: { readonly photo: boolean; readonly options: readonly string[] } | undefined,
  choice: number | undefined,
): string {
  if (choice === undefined) return i18n.t('permissions.open');
  if (topic?.photo) return i18n.t(choice > 0 ? 'permissions.photo.yes' : 'permissions.photo.no');
  return topic?.options[choice] ?? '';
}

/** The answers one can choose, the most careful one first. */
export function choices(
  i18n: Pick<I18n, 't'>,
  topic: { readonly photo: boolean; readonly options: readonly string[] },
): readonly string[] {
  return topic.photo ? [choiceName(i18n, topic, 0), choiceName(i18n, topic, 1)] : topic.options;
}

/**
 * What the families allow (PermissionService, slice 9B.20). `changed` holds the child of the last change ('' for a setting or anyone), a new object for
 * each change.
 */
@Injectable()
export class PermissionsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = PermissionServiceDefinition;
  readonly changed = signal<{ readonly studentId: string } | null>(null);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const moved = (studentId: string) => this.changed.set({ studentId });
    const subscriptions = [
      events?.of(EVENT).subscribe((e) => moved(PermissionsChanged.decode(e.payload).studentId)),
      events?.of(PEOPLE_EVENT).subscribe(() => moved('')),
      events?.snapshots.subscribe(() => moved('')),
    ];
    inject(DestroyRef).onDestroy(() => subscriptions.forEach((s) => s?.unsubscribe()));
  }

  settings(): Promise<GetPermissionSettingsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getPermissionSettings, {}));
  }

  async saveTopic(
    idempotencyKey: string,
    topic: PermissionTopic,
    askAgain: boolean,
    dropChildNo = false,
  ): Promise<void> {
    const request = { idempotencyKey, topic, askAgain, dropChildNo };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.savePermissionTopic, request));
  }

  async removeTopic(idempotencyKey: string, topicId: string): Promise<void> {
    const request = { idempotencyKey, topicId };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.removePermissionTopic, request));
  }

  async saveRules(idempotencyKey: string, withdrawAtOnce: boolean, rowVersion: bigint): Promise<void> {
    const request = { idempotencyKey, withdrawAtOnce, rowVersion };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.savePermissionRules, request));
  }

  /** The caller's own children or herself; the office names the child. */
  async permissions(studentId = ''): Promise<ChildPermissions[]> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listPermissions, { studentId })))
      .children;
  }

  async answer(request: AnswerPermissionRequest): Promise<ChildPermissions | undefined> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.answerPermission, request))).child;
  }

  allowed(studentId = ''): Promise<ListAllowedResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listAllowed, { studentId }));
  }

  async takeOver(idempotencyKey: string, requestIds: readonly string[]): Promise<void> {
    const request = { idempotencyKey, requestIds: [...requestIds] };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.takeOverPermissions, request));
  }

  async pdf(studentIds: readonly string[], topicIds: readonly string[], narrowed: string) {
    const request = { studentIds: [...studentIds], topicIds: [...topicIds], narrowed };
    return pdfOf(
      await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.exportAllowed, request).pipe(toArray())),
    );
  }
}

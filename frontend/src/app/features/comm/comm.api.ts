import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  Announcement,
  AnnouncementContent,
  AnnouncementServiceDefinition,
  Audience,
  ChildRegistration,
  CountAudienceResponse,
  ExportRegistrationsResponse,
  GetAnnouncementFormResponse,
  ListAnnouncementsResponse,
  ListRegistrationsResponse,
  ReadReceipts,
  RemindUnreadResponse,
  SaveAnnouncementResponse,
} from '../../../gen/schulkern/comm/v1/announcements';
import {
  CommSettings,
  CommSettingsServiceDefinition,
  SaveCommSettingsResponse,
} from '../../../gen/schulkern/comm/v1/settings';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Commands } from '../../core/rpc/attempt';
import { EventStream } from '../../core/rpc/events';

/** The live events of the communication; `changes` moves with each of them. */
const EVENTS = ['schulkern.comm.v1.AnnouncementChanged', 'schulkern.comm.v1.CommSettingsChanged'];

/** The registration of a child as the page shows it: an answer to another state of it is another action. */
const stateOf = (c: ChildRegistration) => `${c.state} ${c.at ? c.at.getTime() : ''} ${c.answers.join()}`;

/** What a save of an announcement sends. */
export interface Save {
  /** The page makes it for a new one, so a second save changes the first and never writes a second letter. */
  id: string;
  version: bigint;
  content: AnnouncementContent;
  publish: boolean;
  message: string;
  /** The author knows that the change of a consent form ends the answers so far. */
  askAgain: boolean;
}

/**
 * The communication of the school (feature comm, slice 8A.1). `changes` moves with every live change and every reload the stream asks
 * for, so an open page reads again.
 */
@Injectable()
export class CommApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly posts = AnnouncementServiceDefinition;
  private readonly config = CommSettingsServiceDefinition;
  private readonly commands = new Commands();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((type) => events?.of(type).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** What belongs to the chosen view; `limit` is how many each list holds. */
  list(view: Role, limit: number): Promise<ListAnnouncementsResponse> {
    return firstValueFrom(this.transport.request(this.posts, this.posts.methods.listAnnouncements, { view, limit }));
  }

  async get(announcementId: string, view: Role): Promise<Announcement> {
    const request = { announcementId, view };
    return (await firstValueFrom(this.transport.request(this.posts, this.posts.methods.getAnnouncement, request)))
      .announcement!;
  }

  form(view: Role): Promise<GetAnnouncementFormResponse> {
    return firstValueFrom(this.transport.request(this.posts, this.posts.methods.getAnnouncementForm, { view }));
  }

  count(audience: Audience, announcementId: string): Promise<CountAudienceResponse> {
    const request = { audience, announcementId };
    return firstValueFrom(this.transport.request(this.posts, this.posts.methods.countAudience, request));
  }

  /**
   * The announcement as saved. Nothing was stored when a child on its photos has no consent (`missing`), or when families answered the
   * consent form already (`answered`) and she does not know yet that they are asked again.
   */
  save(s: Save): Promise<SaveAnnouncementResponse> {
    const { id: announcementId, version, content, publish, message, askAgain } = s;
    const request = { announcementId, version, content, publish, message, askAgain };
    return this.commands.send('save', request, (r) =>
      this.transport.request(this.posts, this.posts.methods.saveAnnouncement, r),
    );
  }

  async cancel(a: Announcement, message: string): Promise<Announcement> {
    const answer = await this.commands.send('cancel', { announcementId: a.id, version: a.version, message }, (r) =>
      this.transport.request(this.posts, this.posts.methods.cancelAnnouncement, r),
    );
    return answer.announcement!;
  }

  async remove(a: Announcement): Promise<void> {
    await this.commands.send('remove', { announcementId: a.id, version: a.version }, (r) =>
      this.transport.request(this.posts, this.posts.methods.deleteAnnouncement, r),
    );
  }

  async register(
    a: Announcement,
    child: ChildRegistration,
    coming: boolean,
    answers: boolean[],
    message: string,
  ): Promise<ChildRegistration> {
    const questions = coming ? a.content!.event!.questions : [];
    const request = { announcementId: a.id, studentId: child.studentId, coming, answers, message, questions };
    const answer = await this.commands.send(
      'register',
      request,
      (r) => this.transport.request(this.posts, this.posts.methods.registerChild, r),
      stateOf(child),
    );
    return answer.child!;
  }

  async withdraw(announcementId: string, child: ChildRegistration): Promise<ChildRegistration> {
    const answer = await this.commands.send(
      'withdraw',
      { announcementId, studentId: child.studentId },
      (r) => this.transport.request(this.posts, this.posts.methods.withdrawRequest, r),
      stateOf(child),
    );
    return answer.child!;
  }

  registrations(announcementId: string): Promise<ListRegistrationsResponse> {
    return firstValueFrom(this.transport.request(this.posts, this.posts.methods.listRegistrations, { announcementId }));
  }

  export(announcementId: string): Promise<ExportRegistrationsResponse> {
    return firstValueFrom(
      this.transport.request(this.posts, this.posts.methods.exportRegistrations, { announcementId }),
    );
  }

  /** Notes that the caller opened the announcement; the first time counts. */
  async read(announcementId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.posts, this.posts.methods.markAnnouncementRead, { announcementId }),
    );
  }

  async receipts(announcementId: string): Promise<ReadReceipts> {
    const answer = this.transport.request(this.posts, this.posts.methods.getReadReceipts, { announcementId });
    return (await firstValueFrom(answer)).receipts!;
  }

  /** `last` is the reminder the page shows: a click after it is a new one. */
  remind(announcementId: string, last: string): Promise<RemindUnreadResponse> {
    return this.commands.send(
      'remind',
      { announcementId },
      (r) => this.transport.request(this.posts, this.posts.methods.remindUnread, r),
      last,
    );
  }

  async settings(): Promise<CommSettings> {
    return (await firstValueFrom(this.transport.request(this.config, this.config.methods.getCommSettings, {})))
      .settings!;
  }

  /** Nothing was stored when `ending` photo consents would end with another text and she does not know it yet (`endConsents`). */
  saveSettings(settings: CommSettings, endConsents: boolean): Promise<SaveCommSettingsResponse> {
    return this.commands.send('settings', { settings, endConsents }, (r) =>
      this.transport.request(this.config, this.config.methods.saveCommSettings, r),
    );
  }
}

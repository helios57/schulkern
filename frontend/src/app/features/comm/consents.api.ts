import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ChildRegistration, ConsentDecision } from '../../../gen/schulkern/comm/v1/announcements';
import {
  ChildConsents,
  ConsentForm,
  ConsentServiceDefinition,
  PhotoConsent,
  PhotoTakedown,
} from '../../../gen/schulkern/comm/v1/consents';
import { Commands } from '../../core/rpc/attempt';
import { EventStream } from '../../core/rpc/events';

/** The live events that change the page: a consent of a child, what the office took over about her photos (core), a consent form, and the audiences of the school. */
const EVENTS = [
  'schulkern.comm.v1.ConsentsChanged',
  'schulkern.core.v1.PermissionsChanged',
  'schulkern.comm.v1.AnnouncementChanged',
  'schulkern.comm.v1.CommSettingsChanged',
];

/** What a guardian signed on paper, as the office enters it: whose it is and where it lies. */
export interface Paper {
  readonly guardianUserId: string;
  readonly note: string;
}

const NO_PAPER: Paper = { guardianUserId: '', note: '' };

/** What was decided before: the same decision after another one is another action. */
const before = (c: { decisions: ConsentDecision[] }) =>
  c.decisions.map((d) => `${d.userId} ${d.agrees} ${d.at?.getTime()}`).join();

/** The photo consent and the consent forms (ConsentService, slice 8A.8); `changes` moves with every live change. */
@Injectable()
export class ConsentsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ConsentServiceDefinition;
  private readonly commands = new Commands();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((type) => events?.of(type).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The consents of the caller's children, or for the office those of one student. */
  async list(studentId = ''): Promise<ChildConsents[]> {
    const answer = this.transport.request(this.service, this.service.methods.listConsents, { studentId });
    return (await firstValueFrom(answer)).children;
  }

  /** Decides about a photo consent, for the text the page shows. */
  async setPhoto(studentId: string, c: PhotoConsent, granted: boolean, paper = NO_PAPER): Promise<ChildConsents> {
    const answer = await this.commands.send(
      'setPhotoConsent',
      { studentId, reach: c.reach, granted, textVersion: c.textVersion, ...paper },
      (r) => this.transport.request(this.service, this.service.methods.setPhotoConsent, r),
      before(c),
    );
    return answer.child!;
  }

  /** Answers a consent form in the version the page shows. */
  async answer(
    announcementId: string,
    version: number,
    child: ChildRegistration,
    agrees: boolean,
  ): Promise<ChildRegistration> {
    const answer = await this.commands.send(
      'answerConsent',
      { announcementId, version, studentId: child.studentId, agrees, ...NO_PAPER },
      (r) => this.transport.request(this.service, this.service.methods.answerConsent, r),
      before(child),
    );
    return answer.child!;
  }

  /** Enters the answer of a guardian from a paper. */
  async enter(studentId: string, form: ConsentForm, agrees: boolean, paper: Paper): Promise<void> {
    const { announcementId, version } = form;
    await this.commands.send(
      'answerConsent',
      { announcementId, version, studentId, agrees, ...paper },
      (r) => this.transport.request(this.service, this.service.methods.answerConsent, r),
      before(form),
    );
  }

  /** The photos to take down outside Schulkern. */
  async takedowns(): Promise<PhotoTakedown[]> {
    const answer = this.transport.request(this.service, this.service.methods.listTakedowns, {});
    return (await firstValueFrom(answer)).takedowns;
  }

  async settle(takedownId: string): Promise<void> {
    await this.commands.send('settleTakedown', { takedownId }, (r) =>
      this.transport.request(this.service, this.service.methods.settleTakedown, r),
    );
  }
}

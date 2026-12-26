import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { GetShortTalkFormResponse } from '../../../gen/schulkern/comm/v1/conference_notes';
import { I18n } from '../../core/i18n/i18n';
import { cardTexts, onConnection } from '../../core/lazy-card';
import { Leave } from '../../core/leave';
import { Call, Calls } from '../../core/people/calls';
import { Button } from '../../ui/button';
import { roundsDictionary } from './comm.i18n';
import { NotesApi } from './notes.api';
import { TalkForm } from './talk-form';

/**
 * *Gespräch notieren?* after a phone number was tapped (board PhoneList; REQ-CUST-COMM-029; UJ-04.S97): day, time, how and with whom stand there already. Whoever
 * may not write one is not asked, and the call itself waits for nothing here. When the network goes with the call, the question comes with the connection.
 */
@Component({
  selector: 'sk-call-note',
  imports: [Button, RouterLink, TalkForm],
  providers: [NotesApi],
  template: `
    @if (ready() && asked(); as a) {
      <section class="sk-card sk-vstack" aria-labelledby="cn-title" data-e2e="call.note">
        <h2 class="sk-h3 sk-m0" id="cn-title" tabindex="-1" #title>
          {{ i18n.t('rounds.talk.ask', { name: a.start.studentName }) }}
        </h2>
        <a
          skButton
          [type]="null"
          variant="ghost"
          class="sk-btn--flush sk-self-start"
          [routerLink]="['/post/conferences/about', a.call.studentId]"
          [attr.aria-label]="i18n.t('rounds.notes.of', { student: a.start.studentName })"
          data-e2e="call.notes"
          >{{ i18n.t('rounds.notes') }}</a
        >
        @for (x of [a]; track x) {
          <sk-talk-form
            [studentId]="a.call.studentId"
            [start]="a.start"
            [whose]="a.call.whose"
            (closed)="asked.set(undefined)"
          />
        }
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CallNote {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(NotesApi);
  private readonly calls = inject(Calls);
  private readonly leave = inject(Leave);
  private readonly form = viewChild(TalkForm);
  private readonly title = viewChild<ElementRef<HTMLElement>>('title');
  protected readonly ready = cardTexts(['rounds', roundsDictionary]);
  protected readonly asked = signal<{ call: Call; start: GetShortTalkFormResponse } | undefined>(undefined);

  constructor() {
    effect(() => {
      if (this.calls.last()) untracked(() => void this.ask());
    });
    effect(() => {
      const title = this.title()?.nativeElement;
      title?.scrollIntoView({ block: 'nearest' });
      title?.focus({ preventScroll: true });
    });
    onConnection(() => void this.ask());
  }

  /** Prepares the form for the last call that waits for one; what is typed for the one before stays, unless she gives it up. */
  private async ask(): Promise<void> {
    const call = this.calls.last();
    if (!call) return;
    try {
      const start = await this.api.form(call.studentId);
      if (this.calls.last() !== call) return;
      this.calls.last.set(undefined);
      const before = this.form();
      if (!before || (await this.leave.mayLeave([before.note.form]))) this.asked.set({ call, start });
    } catch (error) {
      const denied = error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED;
      if (denied && this.calls.last() === call) this.calls.last.set(undefined);
    }
  }
}

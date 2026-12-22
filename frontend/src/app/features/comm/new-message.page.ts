import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GetThreadFormResponse, Recipient, RecipientKind } from '../../../gen/schulkern/comm/v1/messages';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n } from '../../core/i18n/i18n';
import { checked, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { MessageBox } from './message-box';
import { arrivalNote, recipientName, refused } from './message-labels';
import { MessageChoice, MessagesApi, NO_CHOICE } from './messages.api';

/** Who a recipient is, as the value of the select. */
const keyOf = (r: Recipient) => `${r.kind}:${r.userId || r.duty}`;

const isTeacher = (r: Recipient) => r.kind === RecipientKind.RECIPIENT_KIND_TEACHER;

/** The longest topic. */
const MAX_TOPIC = 80;

/** *Neue Nachricht* (board Messages; UJ-04.S2): the child, whom it goes to and when it arrives, the topic and the text. */
@Component({
  selector: 'sk-new-message-page',
  imports: [Button, Field, Icon, Input, MessageBox, RouterLink, BackLink],
  templateUrl: './new-message.page.html',
  host: { class: 'sk-cm-detail' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NewMessagePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MessagesApi);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly maxTopic = MAX_TOPIC;
  protected readonly keyOf = keyOf;

  protected readonly form = signal<GetThreadFormResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  private readonly tried = signal(false);
  protected readonly draft = computed(() => {
    this.session.view();
    return this.api.draft('');
  });

  /** What she chose stays with what she typed; a live change of the form never moves it. */
  protected readonly student = computed(() => this.draft().choice().student);
  private readonly chosen = computed(() => this.draft().choice().to);
  protected readonly co = computed(() => this.draft().choice().co);
  protected readonly withAdmin = computed(() => this.draft().choice().admin);

  /** A student writes for herself. */
  protected readonly own = computed(() => this.session.view() === Role.ROLE_STUDENT_OS);
  private readonly family = computed(() => [Role.ROLE_GUARDIAN, Role.ROLE_STUDENT_OS].includes(this.session.view()));
  /** For the staff the teachers among the recipients only read along. */
  protected readonly recipients = computed(() =>
    (this.form()?.recipients ?? []).filter((r) => this.family() || !isTeacher(r)),
  );
  protected readonly to = computed(() => {
    const all = this.recipients();
    // The only one there is needs no choice.
    if (this.chosen() === '' && all.length === 1) return all[0];
    return all.find((r) => keyOf(r) === this.chosen());
  });
  /** The conversation is with a teacher: a second one and the school admin may read along. */
  private readonly withTeacher = computed(() => {
    const to = this.to();
    return !!to && (isTeacher(to) || this.session.view() === Role.ROLE_TEACHER);
  });
  protected readonly colleagues = computed(() =>
    this.withTeacher()
      ? (this.form()?.recipients ?? []).filter((r) => isTeacher(r) && r.userId !== this.to()!.userId)
      : [],
  );
  protected readonly adminToo = this.withTeacher;
  protected readonly urgent = computed(() => this.to()?.kind === RecipientKind.RECIPIENT_KIND_DUTY);
  protected readonly note = computed(() => {
    const to = this.to();
    if (to?.dutyUntil)
      return this.i18n.t('comm.msg.duty.goes', {
        names: to.onDuty.join(', '),
        time: zurichTime(to.dutyUntil.toISOString()),
      });
    if (!to) return '';
    const co = this.colleagues().find((r) => r.userId === this.co());
    const today = this.session.me()?.today;
    return [to, ...(co ? [co] : [])]
      .map((r) => arrivalNote(this.i18n, r, today))
      .filter((text) => text !== '')
      .join(' ');
  });
  protected readonly errors = computed(() => {
    const need = (bad: boolean, key: 'student' | 'to' | 'topic' | 'text') =>
      this.tried() && bad ? this.i18n.t(`comm.msg.error.${key}`) : '';
    return {
      student: need(!this.student(), 'student'),
      to: need(!this.to(), 'to'),
      topic: need(this.draft().topic().trim() === '', 'topic'),
      text: need(this.draft().text().trim() === '', 'text'),
    };
  });

  constructor() {
    // *Nachricht an den Coach* of another page (core/coach-message.ts) names the child and the teacher; what she typed before stays.
    const asked = inject(ActivatedRoute).snapshot.queryParamMap;
    const to = asked.get('to');
    if (to)
      this.set({ student: asked.get('student') ?? '', to: `${RecipientKind.RECIPIENT_KIND_TEACHER}:${to}`, co: '' });
    let latest = 0;
    let shown = this.session.view();
    effect(() => {
      this.api.changes();
      const [view, student] = [this.session.view(), this.student()];
      const call = ++latest;
      untracked(() => {
        if (view !== shown) this.form.set(undefined);
        shown = view;
        void this.load(student, view, () => call === latest);
      });
    });
  }

  private async load(student: string, view: Role, current: () => boolean): Promise<void> {
    try {
      const form = await this.api.form(student, view);
      if (!current()) return;
      this.failed.set(false);
      this.form.set(form);
      if (!student && form.studentId) this.set({ student: form.studentId });
    } catch (error) {
      if (!current()) return;
      const refusedChild = error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED;
      // She may not write about the child she chose earlier any more: she chooses again, and what she typed stays. This reads the form anew.
      if (student && refusedChild) this.pickStudent('');
      else this.failed.set(true);
    }
  }

  protected name(r: Recipient): string {
    return recipientName(this.i18n, r);
  }

  protected set(change: Partial<MessageChoice>): void {
    this.draft().choice.update((c) => ({ ...c, ...change }));
  }

  protected pickStudent(student: string): void {
    // Whom she wrote to about the other child may be nobody of this one.
    this.set({ student, to: '', co: '' });
  }

  protected async send(): Promise<void> {
    const [view, draft, to] = [this.session.view(), this.draft(), this.to()];
    if (draft.busy()) return;
    this.tried.set(true);
    if (!to || Object.values(this.errors()).some((e) => e !== '')) return;
    draft.busy.set(true);
    draft.error.set('');
    try {
      const id = await this.api.start(draft, {
        view,
        studentId: this.student(),
        recipient: Recipient.fromPartial({ kind: to.kind, userId: to.userId, duty: to.duty }),
        coTeacherId: this.colleagues().some((r) => r.userId === this.co()) ? this.co() : '',
        withAdmin: this.adminToo() && this.withAdmin(),
        topic: draft.topic().trim(),
        text: draft.text(),
        attachmentIds: draft.files().map((f) => f.id),
      });
      draft.choice.set(NO_CHOICE);
      draft.topic.set('');
      draft.text.set('');
      draft.files.set([]);
      await this.router.navigate(['/post/messages', id], { replaceUrl: true });
    } catch (error) {
      draft.error.set(this.i18n.t(refused(error)));
    } finally {
      draft.busy.set(false);
      this.api.reload();
    }
  }
}

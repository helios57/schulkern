import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import type { FamilyFormChange, GetFamilyFormChangesResponse } from '../../../gen/schulkern/core/v1/family_form';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { StepUp, StepUpCancelled, needsStepUp } from '../auth/step-up';
import { BackLink } from '../back-link';
import { focusAfterRender } from '../focus';
import { I18n } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { numericDate, parseDate, value, zurichDay } from '../people/labels';
import { FormApi, refused } from './form.api';
import { problemKey } from './problems';
import { ValueView } from './value-view';
import { blockName, fieldName } from './values';

/** What the office is about to decide about one change. */
interface Decision {
  readonly change: FamilyFormChange;
  readonly accept: boolean;
  /** The day from which a dated field holds, as it is typed. */
  readonly day: string;
  /** Why it is declined, or why a rule of the school is left aside (needsReason). */
  readonly reason: string;
  readonly needsReason: boolean;
  readonly key: string;
  readonly touched: boolean;
}

/**
 * What a family wants to change (boards FormReview, FormReviewPhone; slice 9B.18; REQ-CUST-GOV-076; UJ-17.S162, E161): the old and the new value side by
 * side, each taken over or declined on its own. It opens with the second factor, because health data may be among them. Live.
 */
@Component({
  selector: 'sk-form-changes',
  imports: [BackLink, Button, Chip, DateDots, Field, Icon, Input, LeaveQuestion, RouterLink, ValueView],
  providers: [Leave],
  templateUrl: './changes.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FormChangesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(FormApi);
  private readonly stepUp = inject(StepUp);
  private readonly leave = inject(Leave);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly value = value;
  protected readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });

  protected readonly data = signal<GetFamilyFormChangesResponse | undefined>(undefined);
  protected readonly missing = signal(false);
  protected readonly failed = signal(false);
  /** The second factor is too old, or she did not give it: nothing is shown until she opens the page again. */
  protected readonly closed = signal(false);
  protected readonly decision = signal<Decision | undefined>(undefined);
  protected readonly busy = signal(false);
  protected readonly tried = signal(false);
  protected readonly problem = signal('');
  protected readonly done = signal('');
  /** The change that only a school admin decides, as the server said. */
  protected readonly adminOnly = signal('');
  private latest = 0;

  protected readonly name = computed(() => this.data()?.child?.name ?? '');
  protected readonly rows = computed(() =>
    (this.data()?.changes ?? []).map((c) => {
      const name = fieldName(this.i18n, c.field);
      const block = blockName(this.i18n, { builtin: c.blockBuiltin, title: c.blockTitle });
      return {
        change: c,
        field: c.field!,
        name: name === block ? name : `${block}: ${name}`,
        by:
          this.i18n.t('form.office.by', { name: c.byName, date: zurichDay(c.at) }) +
          (c.enteredByName ? ` · ${this.i18n.t('form.entered.by', { name: c.enteredByName })}` : ''),
        decision: this.decision()?.change.id === c.id ? this.decision() : undefined,
      };
    }),
  );
  protected readonly dayError = computed(() =>
    this.tried() && !parseDate(this.decision()?.day ?? '') ? this.i18n.t('form.date.wrong') : undefined,
  );
  /** What stands at the day: that the next school year is proposed, or why it is not. */
  protected readonly dayHelp = computed(() => {
    const data = this.data();
    if (data?.nextYear) return this.i18n.t('form.office.day.help');
    return data?.nextYearInPreparation ? this.i18n.t('form.office.day.preparation') : undefined;
  });
  protected readonly reasonError = computed(() =>
    this.tried() && !this.decision()?.reason.trim() ? this.i18n.t('form.office.reason.missing') : undefined,
  );

  constructor() {
    let shown = '';
    effect(() => {
      const change = this.api.changed();
      const id = this.id();
      untracked(() => {
        const other = shown !== id;
        shown = id;
        if (other) this.reset();
        else if ((change?.studentId && change.studentId !== id) || this.closed()) return;
        // Only she herself is asked for the second factor, never a live change.
        if (id) void this.load(other);
      });
    });
    this.leave.watch({
      dirty: () => this.decision()?.touched ?? false,
      discard: () => this.decision.set(undefined),
    });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  private reset(): void {
    this.latest++;
    this.data.set(undefined);
    this.missing.set(false);
    this.failed.set(false);
    this.closed.set(false);
    this.stop();
    this.done.set('');
    this.adminOnly.set('');
  }

  /** Reads the changes; only the newest answer counts. */
  protected async load(ask: boolean): Promise<void> {
    const mine = ++this.latest;
    const read = () => this.api.changesOf(this.id());
    try {
      const data = await (ask ? this.stepUp.run(read, 'form.office.stepUp') : read());
      if (mine !== this.latest) return;
      this.failed.set(false);
      this.closed.set(false);
      this.data.set(data);
      // Decided by somebody else, or replaced by the family: there is nothing to decide any more.
      const open = this.decision();
      const now = data.changes.find((c) => c.id === open?.change.id);
      if (open && !now) {
        this.stop();
        this.problem.set(this.i18n.t('form.office.overtaken'));
      } else if (open && now) this.decision.set({ ...open, change: now });
    } catch (error) {
      if (mine !== this.latest) return;
      if (error instanceof StepUpCancelled || needsStepUp(error)) {
        this.data.set(undefined);
        this.closed.set(true);
        return;
      }
      console.warn('the changes of a family did not load', error);
      if (refused(error, GrpcStatus.PERMISSION_DENIED)) {
        this.reset();
        this.missing.set(true);
      } else this.failed.set(true);
    }
  }

  /** Takes over at once, unless there is a day to choose. */
  protected async take(change: FamilyFormChange): Promise<void> {
    if (!(await this.mayStart())) return;
    const day = change.field?.dated && this.data()?.nextYear ? numericDate(this.data()!.nextYear) : '';
    this.start({ change, accept: true, day, reason: '', needsReason: false });
    if (change.field?.dated) this.focus(change.id, '[data-e2e="changes.day"]');
    else void this.send();
  }

  protected async decline(change: FamilyFormChange): Promise<void> {
    if (!(await this.mayStart())) return;
    this.start({ change, accept: false, day: '', reason: '', needsReason: true });
    this.focus(change.id, 'textarea');
  }

  /** What is typed for another change is asked for before this one takes its place. */
  private async mayStart(): Promise<boolean> {
    return !this.decision()?.touched || this.leave.mayLeave();
  }

  private start(d: Omit<Decision, 'key' | 'touched'>): void {
    this.tried.set(false);
    this.problem.set('');
    this.done.set('');
    this.decision.set({ ...d, key: crypto.randomUUID(), touched: false });
  }

  protected type(change: Partial<Pick<Decision, 'day' | 'reason'>>): void {
    this.decision.update((d) => (d ? { ...d, ...change, key: crypto.randomUUID(), touched: true } : d));
  }

  protected stop(): void {
    const id = this.decision()?.change.id;
    this.decision.set(undefined);
    this.tried.set(false);
    this.problem.set('');
    if (id) this.focus(id, 'button');
  }

  protected async send(): Promise<void> {
    const d = this.decision();
    const studentId = this.id();
    if (!d || this.busy()) return;
    this.tried.set(true);
    this.problem.set('');
    const dated = d.accept && !!d.change.field?.dated;
    if ((dated && this.dayError()) || (d.needsReason && this.reasonError())) return;
    this.busy.set(true);
    const request = {
      idempotencyKey: d.key,
      studentId,
      changeId: d.change.id,
      accept: d.accept,
      passOn: false,
      reason: d.reason.trim(),
      fromDay: dated ? parseDate(d.day) : undefined,
      seen: d.change.seen,
    };
    try {
      const out = await this.stepUp.run(() => this.api.decide(request), 'form.office.stepUp');
      if (studentId !== this.id()) return;
      this.decision.set(undefined);
      this.tried.set(false);
      const what = this.i18n.t(d.accept ? 'form.office.taken' : 'form.office.declined');
      this.done.set(out.waiting === 0 ? `${what} ${this.i18n.t('form.office.all')}` : what);
      await this.load(false);
    } catch (error) {
      if (studentId !== this.id() || error instanceof StepUpCancelled) return;
      console.warn('a change was not decided', error);
      if (refused(error, GrpcStatus.FAILED_PRECONDITION, 'reason_required')) {
        this.tried.set(false);
        this.decision.set({ ...d, needsReason: true });
        this.problem.set(this.i18n.t('form.problem.reasonRequired'));
        this.focus(d.change.id, 'textarea');
      } else if (refused(error, GrpcStatus.FAILED_PRECONDITION, 'admin_only')) {
        this.decision.set(undefined);
        this.adminOnly.set(d.change.id);
        this.focus(d.change.id, '[data-e2e="changes.passOn"]');
      } else if (
        refused(error, GrpcStatus.ABORTED) ||
        refused(error, GrpcStatus.NOT_FOUND) ||
        refused(error, GrpcStatus.FAILED_PRECONDITION, 'decided')
      ) {
        await this.load(false);
        this.problem.set(this.i18n.t('form.office.stale'));
      } else this.problem.set(this.i18n.t(problemKey(error, 'form.office.failed')));
    } finally {
      this.busy.set(false);
      // Without a day and a reason there is no form to send again: the two buttons come back.
      const left = this.decision();
      if (left?.key === d.key && !left.needsReason && !dated) this.decision.set(undefined);
    }
  }

  /** Gives a change to the school admins; it waits on. */
  protected async passOn(change: FamilyFormChange): Promise<void> {
    const studentId = this.id();
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set('');
    this.done.set('');
    try {
      const request = {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        changeId: change.id,
        accept: false,
        passOn: true,
        reason: '',
        fromDay: undefined,
        seen: change.seen,
      };
      await this.stepUp.run(() => this.api.decide(request), 'form.office.stepUp');
      if (studentId !== this.id()) return;
      this.adminOnly.set('');
      this.done.set(this.i18n.t('form.office.passed'));
      await this.load(false);
    } catch (error) {
      if (studentId !== this.id() || error instanceof StepUpCancelled) return;
      console.warn('a change was not given on', error);
      await this.load(false);
      this.problem.set(this.i18n.t(problemKey(error, 'form.office.failed')));
    } finally {
      this.busy.set(false);
    }
  }

  private focus(id: string, what: string): void {
    focusAfterRender(this.injector, this.host, `[data-change="${id}"] ${what}`);
  }
}

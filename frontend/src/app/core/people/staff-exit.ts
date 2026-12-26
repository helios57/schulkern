import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { PersonKind, PersonRow, PersonStatus } from '../../../gen/schulkern/core/v1/people';
import { PreviewStaffExitResponse, StaffExit, StaffExitState } from '../../../gen/schulkern/core/v1/staff';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { EffectLine } from '../../ui/effect-line';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { StepUpCancelled } from '../auth/step-up';
import { I18n, I18nKey } from '../i18n/i18n';
import { ROLE_KEYS } from '../shell/shell';
import { itemText, itemsText } from './exit-items';
import { numericDate, parseDate } from './labels';
import { PeopleApi } from './people.api';
import { StaffApi } from './staff.api';

/** The longest message, in characters (people.MaxMessage on the server). */
const MESSAGE_MAX = 200;

/** The refusals the server names, each with the way forward. */
const REFUSALS: Readonly<Record<string, I18nKey>> = {
  last_day: 'people.exit.error.lastDay',
  successor: 'people.exit.error.successor',
  message: 'people.exit.error.message',
  no_exit: 'people.exit.error.stale',
  stale: 'people.exit.error.stale',
  self: 'people.exit.error.self',
  last_admin: 'people.exit.error.lastAdmin',
  no_handover: 'people.exit.error.stale',
  demo: 'people.exit.error.demo',
};

/**
 * The exit of a staff member on her page (board PersonDetail, *vorgang*; slice 5C.3; UJ-11.S4, S41, E40): the form with
 * the last day, the successor and what the day will do, the planned exit with *Ändern* and *Austritt aufheben*, and what
 * became of it. After the day, what nobody took over is listed until a school admin names who does (UJ-11.E49). The form keeps the version it was opened with: when somebody else changed the exit meanwhile, what was
 * typed stays and the page offers the new state.
 */
@Component({
  selector: 'sk-staff-exit',
  imports: [Button, DateDots, EffectLine, Field, Icon, Input, RouterLink],
  templateUrl: './staff-exit.html',
  host: { class: 'sk-staff-flow' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffExitPanel {
  protected readonly i18n = inject(I18n);
  protected readonly api = inject(StaffApi);
  private readonly people = inject(PeopleApi);

  readonly userId = input.required<string>();
  readonly name = input.required<string>();
  /** Whether the reader is in the view of the school admin, who alone plans it. */
  readonly admin = input(false);
  /** Whether the staff member is a teacher: then the successor needs the role too, or a reason. */
  readonly teacher = input(false);
  /** Whether her account is active: only then she reads the notice of the plan now. */
  readonly active = input(true);

  protected readonly states = StaffExitState;
  protected readonly dayText = numericDate;
  protected readonly messageMax = MESSAGE_MAX;

  protected readonly day = signal('');
  protected readonly successor = signal('');
  protected readonly message = signal('');
  protected readonly reason = signal('');
  protected readonly staff = signal<readonly PersonRow[]>([]);
  protected readonly preview = signal<PreviewStaffExitResponse | null>(null);
  protected readonly missing = signal<'day' | 'successor' | 'reason' | 'replacement' | null>(null);
  /** Those whose successor she is herself, as the server named them, and who takes her place there. */
  protected readonly successorFor = signal<readonly string[]>([]);
  protected readonly replacement = signal('');
  /** The server asked for a reason: a successor has no teacher role. */
  private readonly reasonAsked = signal(false);
  protected readonly problem = signal<I18nKey | null>(null);
  protected readonly busy = signal(false);
  /** The version of the exit when the form was opened, 0 for a new one. */
  private version = 0n;
  private asked = 0;

  protected readonly stale = computed(() => this.problem() === 'people.exit.error.stale');
  protected readonly chosen = computed(() => this.staff().find((r) => r.id === this.successor()));
  protected readonly noTeacher = computed(
    () =>
      !!this.chosen() && (this.reasonAsked() || (this.teacher() && !this.chosen()!.roles.includes(Role.ROLE_TEACHER))),
  );
  /** Whom the warning names: the successor without the role, else the one who takes her place. */
  protected readonly withoutRole = computed(() => {
    const other = this.staff().find((r) => r.id === this.replacement());
    const row = this.chosen()?.roles.includes(Role.ROLE_TEACHER) && other ? other : this.chosen();
    return row ? `${row.firstName} ${row.lastName}` : '';
  });
  protected readonly open = computed(() => itemsText(this.i18n, this.api.exit()?.open ?? []));
  /** Who took over what, one line for each. */
  protected readonly handed = computed(() =>
    (this.api.exit()?.handed ?? []).map((h) => ({ name: h.name, items: itemsText(this.i18n, h.items) })),
  );
  /** Who takes over what is open has no teacher role: then she needs a reason. */
  protected readonly takerWithoutRole = computed(
    () => !!this.chosen() && (this.reasonAsked() || !this.chosen()!.roles.includes(Role.ROLE_TEACHER)),
  );
  /** Whether each of the two reads the notice now: an account that is not active yet reads it after the first sign-in. */
  protected readonly effect = computed((): { key: I18nKey; params: Record<string, string> } => {
    const row = this.chosen();
    if (!row) return { key: 'people.exit.effect.nobody', params: { name: this.name() } };
    const successor = `${row.firstName} ${row.lastName}`;
    const reads = row.status === PersonStatus.PERSON_STATUS_ACTIVE;
    if (reads && this.active()) return { key: 'people.exit.effect', params: { name: this.name(), successor } };
    if (!reads && !this.active()) return { key: 'people.exit.effect.later', params: { name: this.name(), successor } };
    return {
      key: 'people.exit.effect.one',
      params: reads ? { reads: successor, waits: this.name() } : { reads: this.name(), waits: successor },
    };
  });
  protected readonly items = computed(() =>
    (this.preview()?.items ?? []).map((item) => itemText(this.i18n, item)).filter((text) => text !== ''),
  );
  protected readonly ending = computed(() => (this.preview()?.endingRoles ?? []).map((r) => this.role(r)).join(', '));

  private readonly heading = viewChild<ElementRef<HTMLElement>>('heading');

  constructor() {
    const injector = inject(Injector);
    effect(() => {
      if (this.api.form() !== 'exit') return;
      untracked(() => void this.start());
      afterNextRender(
        () => {
          const heading = this.heading()?.nativeElement;
          heading?.scrollIntoView({ block: 'center' });
          heading?.focus({ preventScroll: true });
        },
        { injector },
      );
    });
    // Something is still open after the day: who can take over is read for the select.
    effect(() => {
      if (this.admin() && this.api.exit()?.state === StaffExitState.STAFF_EXIT_STATE_ENDED) {
        untracked(() => void this.loadStaff());
      }
    });
    // What the day will do, as soon as the day is one; the answer of an older question never replaces a newer one's.
    effect(() => {
      const lastDay = parseDate(this.day());
      const call = ++this.asked;
      if (!lastDay || this.api.form() !== 'exit') return this.preview.set(null);
      this.api.previewExit(this.userId(), lastDay).then(
        (answer) => call === this.asked && this.preview.set(answer),
        (error: unknown) => console.warn('the preview of the exit did not load', error),
      );
    });
  }

  protected role(role: Role): string {
    const key = ROLE_KEYS[role];
    return key ? this.i18n.t(key) : '';
  }

  protected roles(row: PersonRow): string {
    return row.roles
      .map((r) => this.role(r))
      .filter(Boolean)
      .join(', ');
  }

  protected text(event: Event): string {
    return (event.target as HTMLInputElement).value;
  }

  /** Fills the form with the planned exit, or empties it for a new one, and reads who can take over. */
  protected async start(): Promise<void> {
    const planned: StaffExit | null = this.api.exitPlanned() ? this.api.exit() : null;
    this.version = planned?.version ?? 0n;
    this.day.set(planned ? numericDate(planned.lastDay) : '');
    this.successor.set(planned?.successorUserId ?? '');
    this.message.set(planned?.message ?? '');
    this.reason.set(planned?.overrideReason ?? '');
    this.replacement.set('');
    this.successorFor.set([]);
    this.reasonAsked.set(false);
    this.missing.set(null);
    this.problem.set(null);
    await this.loadStaff();
  }

  /** Reads who can take over; what is typed in the form stays. */
  private async loadStaff(): Promise<void> {
    try {
      const list = await this.people.list({
        kind: PersonKind.PERSON_KIND_STAFF,
        query: '',
        classId: '',
        status: PersonStatus.PERSON_STATUS_UNSPECIFIED,
        limit: 500,
        siteId: '',
      });
      this.staff.set(list.rows.filter((r) => r.id !== this.userId() && r.status !== PersonStatus.PERSON_STATUS_LOCKED));
    } catch (error) {
      console.warn('the staff did not load', error);
      this.problem.set('people.person.actionFailed');
    }
  }

  protected close(): void {
    this.api.form.set(null);
  }

  /** Neuen Stand laden: the exit as it is now, in the form. */
  protected async reload(): Promise<void> {
    await this.act(async () => {
      await this.api.load(this.userId());
      if (this.api.form() === 'exit') await this.start();
    });
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    const lastDay = parseDate(this.day());
    if (!lastDay) return this.missing.set('day');
    if (!this.chosen()) return this.missing.set('successor');
    if (this.successorFor().length > 0 && !this.replacement()) return this.missing.set('replacement');
    if (this.noTeacher() && this.reason().trim() === '') return this.missing.set('reason');
    await this.act(async () => {
      const answer = await this.api.planExit({
        userId: this.userId(),
        lastDay,
        successorUserId: this.successor(),
        message: this.message().trim(),
        overrideReason: this.noTeacher() ? this.reason().trim() : '',
        version: this.version,
        replacementUserId: this.replacement(),
      });
      // A warning the page did not know of: it asks for what is missing, and everything typed stays.
      if (answer.warnings.length === 0) return;
      this.successorFor.set(answer.successorFor);
      if (answer.warnings.includes('SUCCESSOR_NO_TEACHER')) this.reasonAsked.set(true);
      this.missing.set(answer.warnings.includes('IS_SUCCESSOR') ? 'replacement' : 'reason');
      await this.loadStaff();
    });
  }

  /** Another successor: what the server said about the one before does not hold for her. */
  protected choose(event: Event): void {
    this.successor.set(this.text(event));
    this.reasonAsked.set(false);
  }

  protected replace(event: Event): void {
    this.replacement.set(this.text(event));
    this.reasonAsked.set(false);
  }

  /** Übergeben: what is still open after the last day. */
  protected complete(exit: StaffExit): Promise<void> {
    if (!this.chosen()) {
      this.missing.set('successor');
      return Promise.resolve();
    }
    if (this.takerWithoutRole() && this.reason().trim() === '') {
      this.missing.set('reason');
      return Promise.resolve();
    }
    return this.act(async () => {
      const warnings = await this.api.completeHandover({
        userId: this.userId(),
        successorUserId: this.successor(),
        overrideReason: this.takerWithoutRole() ? this.reason().trim() : '',
        version: exit.version,
      });
      if (warnings.length > 0) {
        this.reasonAsked.set(true);
        this.missing.set('reason');
        return;
      }
      this.successor.set('');
      this.reason.set('');
    });
  }

  protected lift(exit: StaffExit): Promise<void> {
    return this.act(() => this.api.liftExit(this.userId(), exit.version));
  }

  private async act(run: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.missing.set(null);
    this.problem.set(null);
    try {
      await run();
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      const known = error instanceof GrpcError ? REFUSALS[error.message] : undefined;
      if (!known) console.warn('the exit command failed', error);
      this.problem.set(known ?? 'people.person.actionFailed');
      // Without the form nothing is lost: the page shows the new state at once.
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED && this.api.form() !== 'exit') {
        void this.api.load(this.userId());
      }
    } finally {
      this.busy.set(false);
    }
  }
}

import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { DateDots } from '../../../ui/date-input';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { OwnCoachingWindow } from '../../../../gen/schulkern/epochs/v1/catalog';
import { CoachingAppointment, CoachingRepeat, CoachingWarning } from '../../../../gen/schulkern/epochs/v1/coaching';
import { TimeWindow } from '../../../../gen/schulkern/core/v1/settings';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { Button } from '../../../ui/button';
import { WEEKDAYS } from '../plan/plan';
import {
  CoachingDraft,
  DRAFT_ERROR_KEY,
  DraftError,
  FIELD_REFUSALS,
  NOTE_MAX,
  REASON_MAX,
  appointmentOf,
  checkDraft,
  draftOf,
  emptyDraft,
  firstAfterChange,
  isoDay,
  longDay,
  parseIso,
  shortDay,
  warningLine,
  weekdayOfDate,
  withKnownWindow,
} from './coaching';
import { CoachingAppointmentsApi } from './coaching.api';

/**
 * The refusals the form shows as its own text at its foot; those that name a field stand next to it (FIELD_REFUSALS), any other
 * answer is the general failure.
 */
const REFUSALS: Readonly<Record<string, I18nKey>> = {
  coaching_off: 'plan.coaching.error.off',
  coaching_mixed_grids: 'plan.coaching.error.grids',
  coaching_mixed_coaches: 'plan.coaching.error.coaches',
};

/**
 * The dialog *Coaching eintragen* and the sheet *Überschneidung* (board CoachPlans, slice 2F.9d; UJ-16.S56, E46; ADR-23): the
 * coach enters or changes an appointment for one child (a group appointment keeps its students). *Speichern* checks first; with
 * warnings the sheet lists them and *Trotzdem speichern* saves with a reason (stored, audited, badged). What is only a hint to the coach
 * (her own module at that time, a child who is not at school then) stands there too and asks for none.
 */
@Component({
  selector: 'sk-coaching-form',
  imports: [DateDots, Button],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="sk-pl-sheet-wrap">
      @if (!warnings()) {
        <form
          class="sk-sheet sk-pl-sheet"
          role="dialog"
          aria-modal="true"
          aria-labelledby="coaching-form-title"
          novalidate
          (submit)="$event.preventDefault(); save()"
          data-e2e="coaching.form"
        >
          <h2 class="sk-h3 sk-m0" id="coaching-form-title">
            {{ i18n.t(draft().id ? 'plan.coaching.form.edit' : 'plan.coaching.form.title') }}
          </h2>
          <p class="sk-sm sk-muted sk-m0" data-e2e="coaching.form.for">
            {{ i18n.t('plan.coaching.form.for', { name: names() }) }}
          </p>
          <div class="sk-field">
            <label class="sk-label" for="cf-weekday">{{ i18n.t('plan.coaching.form.weekday') }}</label>
            <select
              class="sk-input"
              id="cf-weekday"
              (change)="setWeekday(value($event))"
              data-e2e="coaching.form.weekday"
            >
              <option value="0" [selected]="draft().weekday === 0">
                {{ i18n.t('plan.coaching.form.weekday.pick') }}
              </option>
              @for (d of days; track d) {
                <option [value]="d" [selected]="draft().weekday === d">{{ dayName(d) }}</option>
              }
            </select>
            @if (error() === 'weekday') {
              <div class="sk-error" role="alert" data-e2e="coaching.form.error">{{ errorText() }}</div>
            }
          </div>
          <div class="sk-field">
            <label class="sk-label" for="cf-window">{{ i18n.t('plan.coaching.form.window') }}</label>
            <select class="sk-input" id="cf-window" (change)="setWindow(value($event))" data-e2e="coaching.form.window">
              @for (w of windowsOfDay(); track w.position) {
                <option [value]="w.id" [selected]="draft().windowId === w.id">{{ w.startsAt }}–{{ w.endsAt }}</option>
              }
              @for (w of ownOfDay(); track $index) {
                <option [value]="ownValue(w)" [selected]="ownChosen() === w" data-e2e="coaching.form.window.coaching">
                  {{ i18n.t('plan.coaching.form.window.coaching', { from: w.startsAt, to: w.endsAt }) }}
                </option>
              }
              <option value="" [selected]="draft().windowId === '' && !ownChosen()">
                {{ i18n.t('plan.coaching.form.window.own') }}
              </option>
            </select>
            @if (markedText()) {
              <div class="sk-help" data-e2e="coaching.form.marked">{{ markedText() }}</div>
            }
            @if (error() === 'window') {
              <div class="sk-error" role="alert" data-e2e="coaching.form.error">{{ errorText() }}</div>
            }
          </div>
          @if (!draft().windowId && !ownChosen()) {
            <div class="sk-row">
              <div class="sk-field">
                <label class="sk-label" for="cf-start">{{ i18n.t('plan.coaching.form.start') }}</label>
                <input
                  class="sk-input sk-num"
                  id="cf-start"
                  type="time"
                  [value]="draft().start"
                  (input)="patch({ start: value($event) })"
                  data-e2e="coaching.form.start"
                />
              </div>
              <div class="sk-field">
                <label class="sk-label" for="cf-end">{{ i18n.t('plan.coaching.form.end') }}</label>
                <input
                  class="sk-input sk-num"
                  id="cf-end"
                  type="time"
                  [value]="draft().end"
                  (input)="patch({ end: value($event) })"
                  data-e2e="coaching.form.end"
                />
              </div>
            </div>
            @if (error() === 'time') {
              <div class="sk-error" role="alert" data-e2e="coaching.form.error">{{ errorText() }}</div>
            }
          }
          <div class="sk-field">
            <label class="sk-label" for="cf-repeat">{{ i18n.t('plan.coaching.form.repeat') }}</label>
            <select class="sk-input" id="cf-repeat" (change)="setRepeat(value($event))" data-e2e="coaching.form.repeat">
              @for (r of repeats; track r.value) {
                <option [value]="r.value" [selected]="draft().repeat === r.value">{{ i18n.t(r.key) }}</option>
              }
            </select>
          </div>
          @if (appointment()) {
            <div class="sk-field">
              <label class="sk-label" for="cf-from">{{ i18n.t('plan.coaching.form.from') }}</label>
              <input
                skDate
                class="sk-input sk-num"
                id="cf-from"
                type="date"
                [value]="draft().from"
                (input)="patch({ from: value($event) })"
                data-e2e="coaching.form.from"
              />
              <div class="sk-help">{{ i18n.t('plan.coaching.form.from.help') }}</div>
              @if (nextText()) {
                <div class="sk-help" role="status" data-e2e="coaching.form.next">{{ nextText() }}</div>
              }
              @if (error() === 'from') {
                <div class="sk-error" role="alert" data-e2e="coaching.form.error">{{ errorText() }}</div>
              }
            </div>
          }
          @if (!appointment() || draft().repeat === once) {
            <div class="sk-field">
              <label class="sk-label" for="cf-first">{{ i18n.t('plan.coaching.form.first') }}</label>
              <input
                skDate
                class="sk-input sk-num"
                id="cf-first"
                type="date"
                [value]="draft().first"
                (input)="patch({ first: value($event) })"
                data-e2e="coaching.form.first"
              />
              @if (error() === 'first') {
                <div class="sk-error" role="alert" data-e2e="coaching.form.error">{{ errorText() }}</div>
              }
            </div>
          }
          @if (draft().repeat !== once) {
            <div class="sk-field">
              <label class="sk-label" for="cf-last">{{ i18n.t('plan.coaching.form.last') }}</label>
              <input
                skDate
                class="sk-input sk-num"
                id="cf-last"
                type="date"
                [value]="draft().last"
                (input)="patch({ last: value($event) })"
                data-e2e="coaching.form.last"
              />
              <div class="sk-help">{{ i18n.t('plan.coaching.form.last.help') }}</div>
              @if (error() === 'last') {
                <div class="sk-error" role="alert" data-e2e="coaching.form.error">{{ errorText() }}</div>
              }
            </div>
          }
          <div class="sk-field">
            <label class="sk-label" for="cf-note">{{ i18n.t('plan.coaching.form.note') }}</label>
            <input
              class="sk-input"
              id="cf-note"
              type="text"
              autocomplete="off"
              [attr.maxlength]="noteMax"
              [value]="draft().note"
              (input)="patch({ note: value($event) })"
              data-e2e="coaching.form.note"
            />
            <div class="sk-help">{{ i18n.t('plan.coaching.form.note.help') }}</div>
          </div>
          @if (failed()) {
            <p class="sk-error sk-m0" role="alert" data-e2e="coaching.form.failed">{{ failedText() }}</p>
          }
          <div class="sk-actions">
            <button skButton type="button" [disabled]="busy()" (click)="closed.emit()" data-e2e="coaching.form.cancel">
              {{ i18n.t('plan.coaching.form.cancel') }}
            </button>
            <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="coaching.form.save">
              {{ i18n.t('plan.coaching.form.save') }}
            </button>
          </div>
        </form>
      } @else {
        <section
          class="sk-sheet sk-pl-sheet"
          role="dialog"
          aria-modal="true"
          aria-labelledby="coaching-sheet-title"
          data-e2e="coaching.sheet"
        >
          <h2 class="sk-h3 sk-m0" id="coaching-sheet-title">
            {{ i18n.t(asks() ? 'plan.coaching.sheet.title' : 'plan.coaching.hint.title') }}
          </h2>
          @if (asks()) {
            <ul class="sk-pl-warns" data-e2e="coaching.sheet.warnings">
              @for (line of warningLines(); track $index) {
                <li data-e2e="coaching.sheet.warning">{{ line }}</li>
              }
            </ul>
            <p class="sk-sm sk-m0">{{ i18n.t('plan.coaching.sheet.intro') }}</p>
            <div class="sk-field">
              <label class="sk-label" for="cf-reason">{{ i18n.t('plan.coaching.sheet.reason') }}</label>
              <textarea
                class="sk-input"
                id="cf-reason"
                rows="3"
                [attr.maxlength]="reasonMax"
                [attr.aria-invalid]="reasonMissing()"
                [value]="reason()"
                (input)="setReason($event)"
                data-e2e="coaching.sheet.reason"
              ></textarea>
              @if (reasonMissing()) {
                <div class="sk-error" role="alert" data-e2e="coaching.sheet.reason.error">
                  {{ i18n.t('plan.coaching.sheet.reason.missing') }}
                </div>
              }
            </div>
          }
          @if (hintLines().length > 0) {
            @if (asks()) {
              <h3 class="sk-sm sk-strong sk-m0">{{ i18n.t('plan.coaching.hint.also') }}</h3>
            }
            <ul class="sk-sm sk-m0" data-e2e="coaching.sheet.hints">
              @for (line of hintLines(); track $index) {
                <li data-e2e="coaching.sheet.hint">{{ line }}</li>
              }
            </ul>
            @if (!asks()) {
              <p class="sk-sm sk-m0">{{ i18n.t('plan.coaching.hint.intro') }}</p>
            }
          }
          @if (failed()) {
            <p class="sk-error sk-m0" role="alert" data-e2e="coaching.sheet.failed">{{ failedText() }}</p>
          }
          <div class="sk-actions">
            <button
              skButton
              type="button"
              [disabled]="busy()"
              (click)="warnings.set(undefined)"
              data-e2e="coaching.sheet.back"
            >
              {{ i18n.t('plan.coaching.sheet.cancel') }}
            </button>
            <button
              skButton
              variant="primary"
              type="button"
              [disabled]="busy()"
              (click)="confirm()"
              data-e2e="coaching.sheet.confirm"
            >
              {{ i18n.t(asks() ? 'plan.coaching.sheet.confirm' : 'plan.coaching.form.save') }}
            </button>
          </div>
        </section>
      }
    </div>
  `,
})
export class CoachingForm implements OnInit {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CoachingAppointmentsApi);
  private readonly session = inject(SessionStore);
  protected readonly days = WEEKDAYS;
  protected readonly once = CoachingRepeat.COACHING_REPEAT_ONCE;
  protected readonly noteMax = NOTE_MAX;
  protected readonly reasonMax = REASON_MAX;
  protected readonly repeats: readonly { value: CoachingRepeat; key: I18nKey }[] = [
    { value: CoachingRepeat.COACHING_REPEAT_WEEKLY, key: 'plan.coaching.repeat.weekly' },
    { value: CoachingRepeat.COACHING_REPEAT_BIWEEKLY, key: 'plan.coaching.repeat.biweekly' },
    { value: CoachingRepeat.COACHING_REPEAT_ONCE, key: 'plan.coaching.form.repeat.once' },
  ];

  /** The students of the appointment: a new one takes this child. */
  readonly studentIds = input.required<readonly string[]>();
  /** Their names, for "für Mael". */
  readonly studentNames = input.required<readonly string[]>();
  /** The time grid of the children: its module windows are offered (a fixed block takes no appointment). */
  readonly gridId = input.required<string>();
  /** The appointment to change; unset for a new one. */
  readonly appointment = input<CoachingAppointment | undefined>(undefined);
  /** The appointment was saved. */
  readonly saved = output<void>();
  /** The dialog was left. */
  readonly closed = output<void>();

  protected readonly draft = signal<CoachingDraft>(emptyDraft());
  protected readonly error = signal<DraftError | undefined>(undefined);
  /** The text of a field the server refused, in place of the form's own. */
  private readonly refused = signal<I18nKey | undefined>(undefined);
  protected readonly warnings = signal<readonly CoachingWarning[] | undefined>(undefined);
  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal<I18nKey | undefined>(undefined);
  private readonly key = crypto.randomUUID();
  private readonly windows = signal<readonly TimeWindow[]>([]);
  /** The windows marked *Coaching wählbar* (none marked and no own one: every window is allowed). */
  private readonly marked = signal<readonly string[]>([]);
  /** The coaching windows beside the grid's: an appointment in one has its time as its own. */
  private readonly own = signal<readonly OwnCoachingWindow[]>([]);
  /** "Coaching-Fenster: Dienstag 11:00–12:00, Donnerstag 11:00–12:00". */
  protected readonly markedText = computed(() => {
    const list = [...this.windows().filter((w) => this.marked().includes(w.id)), ...this.own()].sort(
      (a, b) => a.weekday - b.weekday || a.startsAt.localeCompare(b.startsAt),
    );
    return list.length === 0
      ? ''
      : this.i18n.t('plan.coaching.form.marked', {
          list: list.map((w) => `${this.dayName(w.weekday)} ${w.startsAt}–${w.endsAt}`).join(', '),
        });
  });

  /** The names after "für": up to three, else the count. */
  protected readonly names = computed(() => {
    const list = this.appointment()?.studentNames.length ? this.appointment()!.studentNames : this.studentNames();
    return list.length > 3 ? this.i18n.t('plan.coaching.form.many', { n: String(list.length) }) : list.join(', ');
  });
  /** *Erster Termin: Mittwoch, 28.10.2026.* of a change to another weekday or repetition: the day it counts from. */
  protected readonly nextText = computed(() => {
    const a = this.appointment();
    const d = this.draft();
    if (!a || (a.weekday === d.weekday && a.repeat === d.repeat)) return '';
    const first = firstAfterChange(a, d);
    return first
      ? this.i18n.t('plan.coaching.form.next', {
          day: this.dayName(d.weekday),
          date: shortDay(first, true),
        })
      : '';
  });
  protected readonly windowsOfDay = computed(() => this.windows().filter((w) => w.weekday === this.draft().weekday));
  protected readonly ownOfDay = computed(() => this.own().filter((w) => w.weekday === this.draft().weekday));
  /** The own window the time of the form is. */
  protected readonly ownChosen = computed(() => {
    const d = this.draft();
    return d.windowId ? undefined : this.ownOfDay().find((w) => w.startsAt === d.start && w.endsAt === d.end);
  });
  /** The warnings that ask for a reason, and the hints that do not. */
  private readonly asking = computed(() => (this.warnings() ?? []).filter((w) => !w.hint));
  protected readonly asks = computed(() => this.asking().length > 0);
  protected readonly warningLines = computed(() => this.asking().map((w) => warningLine(this.i18n, w)));
  protected readonly hintLines = computed(() =>
    (this.warnings() ?? []).filter((w) => w.hint).map((w) => warningLine(this.i18n, w)),
  );
  protected readonly errorText = computed(() => {
    const e = this.error();
    if (!e) return '';
    const first = parseIso(this.draft().first);
    return this.i18n.t(this.refused() ?? DRAFT_ERROR_KEY[e], {
      day: this.dayName(this.draft().weekday || (first ? weekdayOfDate(first) : 1)),
    });
  });
  protected readonly failedText = computed(() => {
    const k = this.failed();
    return k ? this.i18n.t(k) : '';
  });

  ngOnInit(): void {
    // The form opens on the appointment to change, else empty; the windows of the grid follow.
    const a = this.appointment();
    if (a) this.draft.set({ ...draftOf(a), from: isoDay(this.session.me()?.today) });
    this.api.windows(this.gridId()).then(
      (list) => {
        this.windows.set(list);
        if (a) this.draft.update((d) => withKnownWindow(d, a, list));
      },
      (error: unknown) => console.warn('the time windows did not load', error),
    );
    // The marked windows are those of the students' grid: one of them tells.
    const first = this.studentIds()[0];
    if (first) {
      this.api.list({ studentId: first }).then(
        (answer) => {
          this.marked.set(answer.markedWindowIds);
          this.own.set(answer.ownWindows);
        },
        (error: unknown) => console.warn('the marked windows did not load', error),
      );
    }
  }

  protected dayName(d: number): string {
    return longDay(this.i18n, d);
  }

  /** What the choice of the window holds for an own one: its times, which are no ID. */
  protected ownValue(w: OwnCoachingWindow): string {
    return `${w.startsAt}-${w.endsAt}`;
  }

  protected value(event: Event): string {
    return (event.target as HTMLInputElement).value;
  }

  protected setReason(event: Event): void {
    this.reason.set((event.target as HTMLTextAreaElement).value);
    this.reasonMissing.set(false);
  }

  protected patch(p: Partial<CoachingDraft>): void {
    this.draft.update((d) => ({ ...d, ...p }));
    this.error.set(undefined);
    this.refused.set(undefined);
  }

  protected setWeekday(text: string): void {
    const weekday = Number(text);
    // A coaching window of the new day stands in, else its first window; a day without windows takes an own time.
    const there = this.windows().filter((w) => w.weekday === weekday);
    const own = this.own().find((w) => w.weekday === weekday);
    const window = there.find((w) => this.marked().includes(w.id)) ?? (own ? undefined : there[0]);
    this.patch(
      window || !own
        ? { weekday, windowId: window?.id ?? '' }
        : { weekday, windowId: '', start: own.startsAt, end: own.endsAt },
    );
  }

  protected setWindow(value: string): void {
    const own = this.ownOfDay().find((w) => this.ownValue(w) === value);
    if (own) this.patch({ windowId: '', start: own.startsAt, end: own.endsAt });
    // *Eigene Zeit* after an own window begins empty, else it would be that window again.
    else this.patch(value === '' && this.ownChosen() ? { windowId: '', start: '', end: '' } : { windowId: value });
  }

  protected setRepeat(text: string): void {
    this.patch({ repeat: Number(text) as CoachingRepeat });
  }

  private request(): CoachingAppointment {
    return appointmentOf(this.draft(), this.appointment()?.studentIds ?? this.studentIds());
  }

  /** Checks the form, then asks the server for the warnings; none: saved. */
  protected async save(): Promise<void> {
    if (this.busy()) return;
    const bad = checkDraft(this.draft());
    this.error.set(bad);
    this.refused.set(undefined);
    if (bad) return;
    this.busy.set(true);
    this.failed.set(undefined);
    try {
      const checked = await this.api.save(this.key, this.request(), { checkOnly: true, fromDay: this.fromDay() });
      if (checked.warnings.length > 0) {
        this.warnings.set(checked.warnings);
        return;
      }
      await this.api.save(this.key, this.request(), { fromDay: this.fromDay() });
      this.saved.emit();
    } catch (error) {
      this.fail(error);
    } finally {
      this.busy.set(false);
    }
  }

  /** The day a change of a stored appointment begins; none for a new one. */
  private fromDay() {
    return this.appointment() ? parseIso(this.draft().from) : undefined;
  }

  /** *Trotzdem speichern*: saves over the warnings with the reason; hints alone need none. */
  protected async confirm(): Promise<void> {
    if (this.busy()) return;
    if (this.asks() && !this.reason().trim()) {
      this.reasonMissing.set(true);
      return;
    }
    this.busy.set(true);
    this.failed.set(undefined);
    try {
      await this.api.save(this.key, this.request(), {
        overrideReason: this.asks() ? this.reason().trim() : '',
        fromDay: this.fromDay(),
      });
      this.saved.emit();
    } catch (error) {
      this.fail(error);
    } finally {
      this.busy.set(false);
    }
  }

  private fail(error: unknown): void {
    console.warn('the coaching appointment was not saved', error);
    const field =
      error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT
        ? FIELD_REFUSALS[error.message]
        : undefined;
    if (field) {
      // Next to the field, also after *Trotzdem speichern*: back from the sheet to the form.
      this.warnings.set(undefined);
      this.error.set(field.field);
      this.refused.set(field.key);
    } else if (error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED) {
      this.failed.set('plan.coaching.error.denied');
    } else if (error instanceof GrpcError && REFUSALS[error.message]) {
      this.failed.set(REFUSALS[error.message]);
    } else {
      this.failed.set('plan.coaching.error.failed');
    }
  }
}

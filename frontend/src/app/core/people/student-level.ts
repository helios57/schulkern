import {
  ChangeDetectionStrategy,
  Component,
  Injectable,
  computed,
  effect,
  inject,
  input,
  model,
  output,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { LocalDate, StudentLevel } from '../../../gen/schulkern/common/v1/types';
import { MasterDataServiceDefinition } from '../../../gen/schulkern/core/v1/people';
import { Level, SettingsServiceDefinition } from '../../../gen/schulkern/core/v1/settings';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { numericDate, parseDate, value } from './labels';

/**
 * A student's level today and how she has it: "Mittelstufe · von Hand ab 08.12.2026, bis Ende Schuljahr 2026/27" or
 * "Unterstufe · nach Klassenstufe". When a change is set for a later day, the end of the school year is not its end.
 */
export function levelLine(i18n: I18n, level: StudentLevel | undefined): string {
  if (!level || level.name === '') return i18n.t('people.level.none');
  if (!level.byHand) return i18n.t('people.level.byGrade', { level: level.name });
  const from = numericDate(level.fromDay);
  return level.nextDay
    ? i18n.t('people.level.byHandUntil', { level: level.name, from })
    : i18n.t('people.level.byHand', { level: level.name, from, year: level.yearName });
}

/** The change that is set for a later day: "Ab 11.01.2027: Mittelstufe (von Hand)", empty for none. */
export function nextLine(i18n: I18n, level: StudentLevel | undefined): string {
  if (!level?.nextDay) return '';
  const from = numericDate(level.nextDay);
  if (level.nextName === '') return i18n.t('people.level.nextNone', { from });
  return i18n.t(level.nextByHand ? 'people.level.next' : 'people.level.nextGrade', { from, level: level.nextName });
}

/** The levels of the school and the command of a level by hand (slice 2D.15; REQ-CUST-GOV-028). */
@Injectable()
export class StudentLevelApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();

  /** The school's levels in the order of their grades (readable by every signed-in role). */
  async levels(): Promise<Level[]> {
    const settings = SettingsServiceDefinition;
    const answer = await firstValueFrom(this.transport.request(settings, settings.methods.getSchoolSettings, {}));
    return answer.settings?.levels ?? [];
  }

  /** Sets the level by hand from a day of the school year on; an empty level resets it to the level of her grade. */
  async set(
    studentId: string,
    levelId: string,
    fromDay: LocalDate,
  ): Promise<{ level: StudentLevel | undefined; stayed: number }> {
    const service = MasterDataServiceDefinition;
    const answer = await firstValueFrom(
      this.transport.request(service, service.methods.setStudentLevel, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        levelId,
        fromDay,
        preview: false,
      }),
    );
    return { level: answer.level, stayed: answer.oldGridEnrolments };
  }

  /**
   * How many enrolments the change would leave in the old time grid: 0 for a change the server refuses (it says why on
   * saving), null when the number could not be read.
   */
  async staying(studentId: string, levelId: string, fromDay: LocalDate): Promise<number | null> {
    const service = MasterDataServiceDefinition;
    try {
      const answer = await firstValueFrom(
        this.transport.request(service, service.methods.setStudentLevel, {
          idempotencyKey: crypto.randomUUID(),
          studentId,
          levelId,
          fromDay,
          preview: true,
        }),
      );
      return answer.oldGridEnrolments;
    } catch (error) {
      const refused =
        error instanceof GrpcError &&
        (error.code === GrpcStatus.FAILED_PRECONDITION || error.code === GrpcStatus.INVALID_ARGUMENT);
      if (!refused) console.warn('the enrolments that stay were not read', error);
      return refused ? 0 : null;
    }
  }
}

/**
 * A student's level with how she has it and what is set for a later day, and for whoever may change it a sentence that
 * says what *Stufe ändern* is for, *Stufe ändern* (a choice of the school's levels, the level of her grade first) and *Auf
 * Klassenstufe zurücksetzen*, both from a day on, today by default (boards PersonDetail, PersonEdit, CoachPlans; slice
 * 2D.15, issue 361; UJ-17.S76, S101, E54, E102). `changeLink` makes *Stufe ändern* a link to the page that holds the
 * choice; without one the choice opens in place. One column of 44 px targets on a phone.
 */
@Component({
  selector: 'sk-student-level',
  imports: [RouterLink, Button, DateDots, Field, Icon, Input],
  providers: [StudentLevelApi],
  template: `
    <div class="sk-vstack sk-vstack--tight" data-e2e="level">
      <div class="sk-sm" data-e2e="level.line">
        <span class="sk-label">{{ i18n.t('people.level.label') }}</span>
        {{ line() }}
      </div>
      @if (next(); as text) {
        <p class="sk-sm sk-m0" data-e2e="level.next">{{ text }}</p>
      }
      @if (level()?.epochLevelName; as name) {
        <p class="sk-sm sk-m0" data-e2e="level.epoch">{{ i18n.t('people.level.inEpoch', { level: name }) }}</p>
      }
      <div role="status" data-e2e="level.stayed">
        @if (open() === null && stayed()) {
          <p class="sk-notice-line sk-m0">
            <sk-icon name="alert" /><span>{{
              i18n.t(stayed() === 1 ? 'people.level.stayed.one' : 'people.level.stayed.other', { n: stayed()! })
            }}</span>
          </p>
        }
      </div>
      @if (canAct() && open() === null) {
        <p class="sk-notice-line sk-m0" data-e2e="level.hint">
          <sk-icon name="people" /><span>{{ i18n.t('people.level.hint') }}</span>
        </p>
        <div class="sk-actions">
          @if (changeLink(); as link) {
            <a skButton [routerLink]="link" [queryParams]="{ stufe: 1 }" data-e2e="level.change">{{
              i18n.t('people.level.change')
            }}</a>
          } @else {
            <button skButton type="button" (click)="show('change')" data-e2e="level.change">
              {{ i18n.t('people.level.change') }}
            </button>
          }
          @if (level()?.byHand || level()?.nextByHand) {
            <button skButton variant="ghost" type="button" (click)="show('reset')" data-e2e="level.reset">
              {{ i18n.t('people.level.reset') }}
            </button>
          }
        </div>
      }
      @if (canAct() && open(); as what) {
        <form
          class="sk-vstack"
          novalidate
          (submit)="$event.preventDefault(); save(what === 'reset' ? '' : choice())"
          data-e2e="level.form"
        >
          @if (what === 'reset') {
            <p class="sk-strong sk-m0">{{ i18n.t('people.level.resetLead') }}</p>
          } @else {
            <fieldset class="sk-vstack sk-vstack--tight">
              <legend class="sk-label">{{ i18n.t('people.level.choose') }}</legend>
              @for (o of options(); track o.id) {
                <label class="sk-check">
                  <input
                    type="radio"
                    name="student-level"
                    [value]="o.id"
                    [checked]="choice() === o.id"
                    [disabled]="busy()"
                    (change)="choice.set(o.id)"
                    data-e2e="level.option"
                  />
                  <span
                    >{{ o.name }}
                    @if (o.byGrade) {
                      <span class="sk-muted"> ({{ i18n.t('people.level.byGradeShort') }})</span>
                    }
                  </span>
                </label>
              }
            </fieldset>
          }
          <sk-field [label]="i18n.t('people.level.from')" [help]="fromHelp()" [error]="fromError()">
            <input
              skInput
              skDate
              type="text"
              inputmode="numeric"
              autocomplete="off"
              [placeholder]="i18n.t('people.new.datePlaceholder')"
              [value]="from()"
              (input)="from.set(value($event)); fromError.set('')"
              data-e2e="level.from"
            />
          </sk-field>
          <div role="status" data-e2e="level.stay">
            @if (staying() === null) {
              <p class="sk-notice-line sk-m0">
                <sk-icon name="alert" /><span>{{ i18n.t('people.level.stay.unknown') }}</span>
              </p>
            }
            @if (staying(); as n) {
              <p class="sk-notice-line sk-m0">
                <sk-icon name="alert" /><span>{{
                  i18n.t(n === 1 ? 'people.level.stay.one' : 'people.level.stay.other', { n })
                }}</span>
              </p>
            }
          </div>
          <div class="sk-actions">
            <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="level.save">
              {{ i18n.t(what === 'reset' ? 'people.level.resetSave' : 'people.level.save') }}
            </button>
            <button
              skButton
              variant="ghost"
              type="button"
              [disabled]="busy()"
              (click)="cancel()"
              data-e2e="level.cancel"
            >
              {{ i18n.t('people.level.cancel') }}
            </button>
          </div>
        </form>
      }
      @if (failed(); as key) {
        <p class="sk-error" role="alert" data-e2e="level.failed"><sk-icon name="alert" />{{ i18n.t(key) }}</p>
      }
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StudentLevelPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(StudentLevelApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;

  readonly studentId = input.required<string>();
  readonly level = input<StudentLevel | undefined>(undefined);
  /** The caller may change the level (the school admin, the student's coach). */
  readonly canAct = input(false);
  /** The page with the choice; without one the choice opens here. */
  readonly changeLink = input<readonly string[] | null>(null);
  /** The choice is open from the start (the page *Stufe ändern* leads to). */
  readonly startOpen = input(false);
  /** The enrolments the last save left in the old time grid, as its answer said; a page that comes after the form sets it. */
  readonly stayed = model(0);
  /** How many enrolments a save left in the old time grid; the page loads again. */
  readonly saved = output<number>();
  readonly cancelled = output<void>();

  /** The open form: the choice of a level, or the reset; null for none. */
  protected readonly open = signal<'change' | 'reset' | null>(null);
  /** The first day of the change as typed. */
  protected readonly from = signal('');
  protected readonly fromError = signal('');
  /** Schools with epochs read that a running epoch keeps its level. */
  protected readonly fromHelp = computed(() =>
    this.i18n.t(this.session.features().includes('epochs') ? 'people.level.fromHelpEpochs' : 'people.level.fromHelp'),
  );
  protected readonly busy = signal(false);
  protected readonly failed = signal<I18nKey | null>(null);
  private readonly levels = signal<Level[]>([]);
  protected readonly choice = signal('');
  protected readonly line = computed(() => levelLine(this.i18n, this.level()));
  protected readonly next = computed(() => nextLine(this.i18n, this.level()));
  protected readonly current = computed(() => this.level()?.levelId ?? '');
  /** The level of her grade first (*nach Klassenstufe*), then the others in the order of their grades. */
  protected readonly options = computed(() => {
    const grade = this.level()?.gradeLevelId ?? '';
    const all = this.levels().map((l) => ({ id: l.id, name: l.name, byGrade: l.id === grade }));
    return [...all.filter((o) => o.byGrade), ...all.filter((o) => !o.byGrade)];
  });

  /** The enrolments that stay in the old grid with the level and the day of the form. */
  protected readonly staying = signal<number | null>(0);
  /** The newest question wins. */
  private asked = 0;

  constructor() {
    queueMicrotask(() => this.prepare());
    effect(() => {
      const what = this.open();
      const level = what === 'reset' ? '' : this.choice();
      const from = parseDate(this.from());
      const student = this.studentId();
      const asks = what !== null && !!from && (what === 'reset' || level !== this.current());
      untracked(() => void this.ask(asks && from ? () => this.api.staying(student, level, from) : null));
    });
  }

  private async ask(question: (() => Promise<number | null>) | null): Promise<void> {
    const mine = ++this.asked;
    const n = question ? await question() : 0;
    if (mine === this.asked) this.staying.set(n);
  }

  private async prepare(): Promise<void> {
    if (this.startOpen()) this.show('change');
    this.choice.set(this.current());
    try {
      this.levels.set(await this.api.levels());
    } catch {
      this.failed.set('people.level.failed');
    }
  }

  /** Opens a form; the change begins today unless another day is typed. */
  protected show(what: 'change' | 'reset'): void {
    this.from.set(numericDate(this.session.me()?.today));
    this.fromError.set('');
    this.failed.set(null);
    this.stayed.set(0);
    this.open.set(what);
  }

  protected cancel(): void {
    this.open.set(null);
    this.choice.set(this.current());
    this.cancelled.emit();
  }

  protected async save(levelId: string): Promise<void> {
    if (this.busy()) return;
    const from = parseDate(this.from());
    if (!from) {
      this.fromError.set(this.i18n.t('people.level.fromError'));
      return;
    }
    this.busy.set(true);
    this.failed.set(null);
    try {
      const { level, stayed } = await this.api.set(this.studentId(), levelId, from);
      this.open.set(null);
      this.choice.set(level?.levelId ?? '');
      this.stayed.set(stayed);
      this.saved.emit(stayed);
    } catch (error) {
      if (error instanceof GrpcError && error.message === 'from_day') {
        this.fromError.set(this.i18n.t('people.level.fromError'));
      } else {
        this.failed.set(
          error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION
            ? 'people.level.same'
            : 'people.level.failed',
        );
      }
    } finally {
      this.busy.set(false);
    }
  }
}

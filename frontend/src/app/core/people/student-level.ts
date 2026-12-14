import { ChangeDetectionStrategy, Component, Injectable, computed, inject, input, output, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { StudentLevel } from '../../../gen/schulkern/common/v1/types';
import { MasterDataServiceDefinition } from '../../../gen/schulkern/core/v1/people';
import { Level, SettingsServiceDefinition } from '../../../gen/schulkern/core/v1/settings';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';

/** A student's level and how she has it: "Mittelstufe · von Hand, bis Ende Schuljahr 2026/27" or "Unterstufe · nach Klassenstufe". */
export function levelLine(i18n: I18n, level: StudentLevel | undefined): string {
  if (!level || level.name === '') return i18n.t('people.level.none');
  return level.byHand
    ? i18n.t('people.level.byHand', { level: level.name, year: level.yearName })
    : i18n.t('people.level.byGrade', { level: level.name });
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

  /** Sets the level by hand for the school year; an empty level resets it to the level of her grade. */
  async set(studentId: string, levelId: string): Promise<StudentLevel | undefined> {
    const service = MasterDataServiceDefinition;
    const answer = await firstValueFrom(
      this.transport.request(service, service.methods.setStudentLevel, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        levelId,
      }),
    );
    return answer.level;
  }
}

/**
 * A student's level with how she has it, and for whoever may change it *Stufe ändern* (a choice of the school's levels,
 * the level of her grade first) and *Auf Klassenstufe zurücksetzen* (boards PersonDetail, PersonEdit, CoachPlans;
 * slice 2D.15; UJ-17.S76, E54). `changeLink` makes *Stufe ändern* a link to the page that holds the choice; without one
 * the choice opens in place. One column of 44 px targets on a phone.
 */
@Component({
  selector: 'sk-student-level',
  imports: [RouterLink, Button, Icon],
  providers: [StudentLevelApi],
  template: `
    <div class="sk-vstack sk-vstack--tight" data-e2e="level">
      <div class="sk-sm" data-e2e="level.line">
        <span class="sk-label">{{ i18n.t('people.level.label') }}</span>
        {{ line() }}
      </div>
      @if (canAct() && !open()) {
        <div class="sk-actions">
          @if (changeLink(); as link) {
            <a skButton [routerLink]="link" [queryParams]="{ stufe: 1 }" data-e2e="level.change">{{
              i18n.t('people.level.change')
            }}</a>
          } @else {
            <button skButton type="button" (click)="open.set(true)" data-e2e="level.change">
              {{ i18n.t('people.level.change') }}
            </button>
          }
          @if (level()?.byHand) {
            <button
              skButton
              variant="ghost"
              type="button"
              [disabled]="busy()"
              (click)="save('')"
              data-e2e="level.reset"
            >
              {{ i18n.t('people.level.reset') }}
            </button>
          }
        </div>
      }
      @if (canAct() && open()) {
        <form class="sk-vstack" (submit)="$event.preventDefault(); save(choice())" data-e2e="level.form">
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
          <div class="sk-actions">
            <button
              skButton
              variant="primary"
              type="submit"
              [disabled]="busy() || choice() === current()"
              data-e2e="level.save"
            >
              {{ i18n.t('people.level.save') }}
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

  readonly studentId = input.required<string>();
  readonly level = input<StudentLevel | undefined>(undefined);
  /** The caller may change the level (the school admin, the student's coach). */
  readonly canAct = input(false);
  /** The page with the choice; without one the choice opens here. */
  readonly changeLink = input<readonly string[] | null>(null);
  /** The choice is open from the start (the page *Stufe ändern* leads to). */
  readonly startOpen = input(false);
  /** The level after a change; the page loads again. */
  readonly saved = output<StudentLevel | undefined>();
  readonly cancelled = output<void>();

  protected readonly open = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal<I18nKey | null>(null);
  private readonly levels = signal<Level[]>([]);
  protected readonly choice = signal('');
  protected readonly line = computed(() => levelLine(this.i18n, this.level()));
  protected readonly current = computed(() => this.level()?.levelId ?? '');
  /** The level of her grade first (*nach Klassenstufe*), then the others in the order of their grades. */
  protected readonly options = computed(() => {
    const grade = this.level()?.gradeLevelId ?? '';
    const all = this.levels().map((l) => ({ id: l.id, name: l.name, byGrade: l.id === grade }));
    return [...all.filter((o) => o.byGrade), ...all.filter((o) => !o.byGrade)];
  });

  constructor() {
    queueMicrotask(() => this.prepare());
  }

  private async prepare(): Promise<void> {
    if (this.startOpen()) this.open.set(true);
    this.choice.set(this.current());
    try {
      this.levels.set(await this.api.levels());
    } catch {
      this.failed.set('people.level.failed');
    }
  }

  protected cancel(): void {
    this.open.set(false);
    this.choice.set(this.current());
    this.cancelled.emit();
  }

  protected async save(levelId: string): Promise<void> {
    this.busy.set(true);
    this.failed.set(null);
    try {
      const level = await this.api.set(this.studentId(), levelId);
      this.open.set(false);
      this.choice.set(level?.levelId ?? '');
      this.saved.emit(level);
    } catch (error) {
      this.failed.set(
        error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION
          ? 'people.level.same'
          : 'people.level.failed',
      );
    } finally {
      this.busy.set(false);
    }
  }
}

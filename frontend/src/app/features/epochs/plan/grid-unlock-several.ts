import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  Injectable,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  GridOption,
  GridUnlockResult,
  PlanServiceDefinition,
  UnlockGridForStudentsResponse,
} from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';
import { Icon } from '../../../ui/icon';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../../../core/rpc/session.store';
import { epochsDictionary } from '../epochs.i18n';

/** A student the panel works on: her ID, name and, when it is shown, her class. */
export interface UnlockStudent {
  id: string;
  name: string;
  className?: string;
}

/** The command *Andere Stufe freischalten* for several students (slice 2D.18; REQ-CUST-ACAD-044). */
@Injectable()
export class GridUnlockSeveralApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();

  /** Asks what a save would do (the grids to choose from without a grid), or saves. */
  run(studentIds: string[], epochId: string, gridId: string, preview: boolean): Promise<UnlockGridForStudentsResponse> {
    const service = PlanServiceDefinition;
    return firstValueFrom(
      this.transport.request(service, service.methods.unlockGridForStudents, {
        idempotencyKey: crypto.randomUUID(),
        studentIds,
        epochId,
        gridId,
        preview,
      }),
    );
  }
}

/** Whether the roles hold the office (the secretary or the school admin), as the server decides, whatever view is chosen. */
export function actsAsOffice(roles: readonly Role[]): boolean {
  return roles.some((r) => r === Role.ROLE_SECRETARY || r === Role.ROLE_SCHOOL_ADMIN);
}

/** The key of what a refused unlock says. */
export function unlockManyFailure(error: unknown, office = false): I18nKey {
  if (error instanceof GrpcError) {
    if (error.code === GrpcStatus.PERMISSION_DENIED)
      return office ? 'epochs.unlockMany.deniedOffice' : 'epochs.unlockMany.denied';
    if (error.code === GrpcStatus.FAILED_PRECONDITION) {
      if (error.message.includes('year_over')) return 'epochs.unlockMany.yearOver';
      if (error.message.includes('grid_not_unlockable')) return 'epochs.unlockMany.notUnlockable';
    }
  }
  return 'epochs.unlockMany.failed';
}

const REASONS: Readonly<Record<string, I18nKey>> = {
  own_grid: 'epochs.unlockMany.reason.own_grid',
  other_site: 'epochs.unlockMany.reason.other_site',
  already_visible: 'epochs.unlockMany.reason.already_visible',
};

/**
 * *Andere Stufe freischalten* for several students at once (boards CoachPlans and Classes, slice 2D.18; UJ-16.S34, E28,
 * UJ-17.S80; REQ-CUST-ACAD-044): the grids at least one student may get, the students with the reason for those the
 * chosen grid does not fit (*nicht möglich: anderer Standort*), and *Freischalten (n)* for the others. With `selectable` each
 * student has a box (the class panel: all ticked, single ones can be unticked). The result names the skipped students.
 * One column of 44 px targets on a phone.
 */
@Component({
  selector: 'sk-grid-unlock-several',
  imports: [Button, Icon, NgTemplateOutlet],
  providers: [GridUnlockSeveralApi],
  template: `
    @if (ready()) {
      <section class="sk-sheet sk-vstack" [attr.aria-label]="heading()" data-e2e="unlockMany">
        <h2 class="sk-h3 sk-m0" data-e2e="unlockMany.title">{{ heading() }}</h2>
        @if (year()) {
          <p class="sk-sm sk-muted sk-m0" data-e2e="unlockMany.year">
            {{ i18n.t('epochs.unlockMany.year', { year: year() }) }}
          </p>
        }
        @if (outcome(); as text) {
          <p class="sk-notice-line" role="status" data-e2e="unlockMany.result"><sk-icon name="check" />{{ text }}</p>
          <div class="sk-actions">
            <button skButton type="button" (click)="close()()" data-e2e="unlockMany.close">
              {{ i18n.t('epochs.unlockMany.close') }}
            </button>
          </div>
        } @else {
          @if (choices().length > 0) {
            <fieldset class="sk-vstack sk-vstack--tight">
              <legend class="sk-label">{{ i18n.t('epochs.unlockMany.choose') }}</legend>
              @for (g of choices(); track g.id) {
                <label class="sk-check">
                  <input
                    type="radio"
                    name="unlock-many"
                    [value]="g.id"
                    [checked]="choice() === g.id"
                    [disabled]="busy()"
                    (change)="choice.set(g.id)"
                    data-e2e="unlockMany.option"
                  />
                  <span>{{ g.name }}</span>
                </label>
              }
            </fieldset>
          } @else if (loaded()) {
            <p class="sk-sm sk-muted sk-m0" data-e2e="unlockMany.none">{{ i18n.t('epochs.unlockMany.none') }}</p>
          }
          @if (students().length === 0) {
            <p class="sk-sm sk-muted sk-m0" data-e2e="unlockMany.empty">{{ i18n.t('epochs.unlockMany.empty') }}</p>
          }
          <ul
            class="sk-vstack sk-vstack--tight"
            [attr.aria-label]="i18n.t('epochs.unlockMany.students')"
            data-e2e="unlockMany.list"
          >
            @for (s of students(); track s.id) {
              <li data-e2e="unlockMany.row" [attr.data-student]="s.id">
                @if (selectable()) {
                  <label class="sk-check">
                    <input
                      type="checkbox"
                      [checked]="ticked().has(s.id)"
                      [disabled]="busy()"
                      (change)="toggle(s.id)"
                      data-e2e="unlockMany.row.select"
                    />
                    <ng-container [ngTemplateOutlet]="who" [ngTemplateOutletContext]="{ $implicit: s }" />
                  </label>
                } @else {
                  <div class="sk-check">
                    <ng-container [ngTemplateOutlet]="who" [ngTemplateOutletContext]="{ $implicit: s }" />
                  </div>
                }
              </li>
            }
          </ul>
          @if (year()) {
            <p class="sk-xs sk-muted sk-m0">{{ i18n.t('epochs.unlockMany.hint', { year: year() }) }}</p>
          }
          @if (failed(); as key) {
            <p class="sk-error" role="alert" data-e2e="unlockMany.failed"><sk-icon name="alert" />{{ i18n.t(key) }}</p>
          }
          <div class="sk-actions">
            <button
              skButton
              variant="primary"
              type="button"
              [disabled]="busy() || possible() === 0 || choice() === ''"
              (click)="save()"
              data-e2e="unlockMany.save"
            >
              {{ i18n.t('epochs.unlockMany.save', { n: possible() }) }}
            </button>
            <button
              skButton
              variant="ghost"
              type="button"
              [disabled]="busy()"
              (click)="close()()"
              data-e2e="unlockMany.cancel"
            >
              {{ i18n.t('epochs.unlockMany.cancel') }}
            </button>
          </div>
        }
      </section>
    }
    <ng-template #who let-s>
      <span>
        <span class="sk-strong" data-e2e="unlockMany.row.name">{{ s.name }}</span>
        @if (s.className) {
          <span class="sk-xs sk-muted"> {{ s.className }}</span>
        }
        @if (reasonOf(s.id); as reason) {
          <span class="sk-xs sk-muted sk-block" data-e2e="unlockMany.row.skip">{{
            i18n.t('epochs.unlockMany.cannot', { reason })
          }}</span>
        }
      </span>
    </ng-template>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class GridUnlockSeveralPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(GridUnlockSeveralApi);
  private readonly session = inject(SessionStore);
  /** The office acts (her roles hold the secretary or the school admin, as the server decides); a coach acts for her own coachees. */
  private readonly office = () => actsAsOffice(this.session.roles());

  /** The students the unlock is for. */
  readonly students = input<readonly UnlockStudent[]>([]);
  /** Each student has a box and can be unticked (the class panel); else all of them are part of the run. */
  readonly selectable = input<boolean>(false);
  /** The epoch whose school year is the year of the unlock; empty takes the epoch being planned. */
  readonly epochId = input<string>('');
  /** What the panel is about ("3./4. Klasse"); empty for the coach's own choice. */
  readonly subject = input<string>('');
  /** Called when the person leaves the panel (*Abbrechen*, *Schliessen*). */
  readonly close = input<() => void>(() => undefined);
  /** Called after a save. */
  readonly saved = input<() => void>(() => undefined);

  protected readonly ready = signal(false);
  protected readonly choices = signal<readonly GridOption[]>([]);
  protected readonly choice = signal('');
  protected readonly year = signal('');
  protected readonly results = signal<readonly GridUnlockResult[]>([]);
  protected readonly loaded = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal<I18nKey | null>(null);
  protected readonly outcome = signal('');
  /** The students unticked in the class panel; the rest is part of the run. */
  private readonly unticked = signal<ReadonlySet<string>>(new Set());
  protected readonly ticked = computed(() => {
    const out = new Set<string>();
    for (const s of this.students()) if (!this.selectable() || !this.unticked().has(s.id)) out.add(s.id);
    return out;
  });
  private readonly ids = computed(() =>
    this.students()
      .filter((s) => this.ticked().has(s.id))
      .map((s) => s.id),
  );
  protected readonly heading = computed(() =>
    this.subject()
      ? this.i18n.t('epochs.unlockMany.titleFor', { name: this.subject() })
      : this.i18n.t('epochs.unlockMany.title'),
  );
  /** The students the chosen grid fits: the number on the button. */
  protected readonly possible = computed(() => this.results().filter((r) => r.skipped === '').length);
  private latest = 0;

  constructor() {
    void this.i18n.register('epochs', epochsDictionary).then(() => this.ready.set(true));
    effect(() => {
      const ids = this.ids();
      const grid = this.choice();
      if (!this.ready() || this.outcome()) return;
      untracked(() => void this.refresh(ids, grid));
    });
  }

  protected toggle(id: string): void {
    const next = new Set(this.unticked());
    if (next.has(id)) next.delete(id);
    else next.add(id);
    this.unticked.set(next);
  }

  /** The reason the chosen grid does not fit the student, as text; empty when it fits. */
  protected reasonOf(id: string): string {
    const r = this.results().find((x) => x.studentId === id);
    return r && r.skipped !== '' ? this.reasonText(r.skipped) : '';
  }

  private reasonText(reason: string): string {
    const key = REASONS[reason];
    return key ? this.i18n.t(key) : reason;
  }

  /** Loads the grids to choose from and, for the chosen one, what would happen to each student. */
  private async refresh(ids: string[], grid: string): Promise<void> {
    const call = ++this.latest;
    if (ids.length === 0) {
      this.choices.set([]);
      this.results.set([]);
      this.loaded.set(true);
      return;
    }
    try {
      const pick = await this.api.run(ids, this.epochId(), '', true);
      if (call !== this.latest) return;
      this.choices.set(pick.choices);
      this.year.set(pick.yearName);
      this.loaded.set(true);
      this.failed.set(null);
      if (!pick.choices.some((c) => c.id === grid)) {
        // The choice is not offered any more (or not yet made): the first grid, which loads the preview again.
        this.results.set([]);
        this.choice.set(pick.choices[0]?.id ?? '');
        return;
      }
      const preview = await this.api.run(ids, this.epochId(), grid, true);
      if (call !== this.latest) return;
      this.results.set(preview.results);
    } catch (error) {
      if (call !== this.latest) return;
      console.warn('the unlock preview did not load', error);
      this.failed.set(unlockManyFailure(error, this.office()));
      this.loaded.set(true);
    }
  }

  protected async save(): Promise<void> {
    if (this.busy() || this.choice() === '') return;
    this.busy.set(true);
    this.failed.set(null);
    try {
      const answer = await this.api.run(this.ids(), this.epochId(), this.choice(), false);
      this.latest++;
      const skipped = answer.results.filter((r) => r.skipped !== '');
      this.outcome.set(
        skipped.length === 0
          ? this.i18n.t('epochs.unlockMany.done', { n: answer.unlocked })
          : this.i18n.t('epochs.unlockMany.doneSkipped', {
              n: answer.unlocked,
              m: skipped.length,
              list: skipped
                .map((r) => this.i18n.t('epochs.unlockMany.item', { name: r.name, reason: this.reasonText(r.skipped) }))
                .join(', '),
            }),
      );
      this.saved()();
    } catch (error) {
      this.failed.set(unlockManyFailure(error, this.office()));
    } finally {
      this.busy.set(false);
    }
  }
}

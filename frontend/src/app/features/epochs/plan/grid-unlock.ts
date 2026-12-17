import { ChangeDetectionStrategy, Component, Injectable, computed, inject, input, output, signal } from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { GridUnlocks, PlanServiceDefinition } from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';
import { Icon } from '../../../ui/icon';

/** The command of *Andere Stufe freischalten* and *Aufheben* (slice 2D.13; REQ-CUST-ACAD-042). */
@Injectable()
export class GridUnlockApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();

  /** Shows the offerings of a grid to the student for the school year of the epoch, or takes that back. */
  async set(studentId: string, epochId: string, gridId: string, unlock: boolean): Promise<GridUnlocks | undefined> {
    const service = PlanServiceDefinition;
    const answer = await firstValueFrom(
      this.transport.request(service, service.methods.setGridUnlock, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        epochId,
        gridId,
        unlock,
      }),
    );
    return answer.gridUnlocks;
  }
}

/** The key of what a refused unlock says. */
export function unlockFailure(error: unknown): I18nKey {
  if (error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION) {
    const text = error.message;
    if (text.includes('grid_not_unlockable')) return 'plan.unlock.notUnlockable';
    if (text.includes('unlock_same')) return 'plan.unlock.same';
    if (text.includes('year_over')) return 'plan.unlock.yearOver';
  }
  return 'plan.unlock.failed';
}

/**
 * The grids shown to one student besides her own: *Freigeschaltet: Oberstufe Spielhausen · Schuljahr 2026/27* with *Aufheben*
 * and, for whoever may unlock (her coach, the office), *Andere Stufe freischalten* with the grids to choose from (boards
 * CoachPlans and Planner; slice 2D.13; UJ-16.S33, E24, E25, UJ-17.S75). Without the right it only reads. One column of
 * 44 px targets on a phone.
 */
@Component({
  selector: 'sk-grid-unlock',
  imports: [Button, Icon],
  providers: [GridUnlockApi],
  template: `
    @if (unlocks(); as u) {
      @if (u.unlocked.length > 0 || u.byRule.length > 0 || u.canUnlock) {
        <div class="sk-vstack sk-vstack--tight" data-e2e="unlock">
          @for (g of u.byRule; track g.id) {
            <div class="sk-cluster sk-sm" data-e2e="unlock.rule">
              <span data-e2e="unlock.rule.line">{{ i18n.t('plan.unlock.rule', { grid: g.name }) }}</span>
            </div>
          }
          @for (g of u.unlocked; track g.id) {
            <div class="sk-cluster sk-sm" data-e2e="unlock.item">
              <span data-e2e="unlock.line">{{ i18n.t('plan.unlock.line', { grid: g.name, year: u.yearName }) }}</span>
              @if (u.canUnlock) {
                <button
                  skButton
                  variant="ghost"
                  type="button"
                  [disabled]="busy()"
                  (click)="save(g.id, false)"
                  data-e2e="unlock.remove"
                >
                  {{ i18n.t('plan.unlock.remove') }}
                </button>
              }
            </div>
          }
          @if (u.canUnlock && u.unlockable.length > 0 && !open()) {
            <div class="sk-actions">
              <button skButton type="button" (click)="start()" data-e2e="unlock.open">
                {{ i18n.t('plan.unlock.change') }}
              </button>
            </div>
          }
          @if (u.canUnlock && u.byRule.length > 0 && u.unlockable.length === 0) {
            <p class="sk-sm sk-muted sk-m0" data-e2e="unlock.none">
              {{ i18n.t('plan.unlock.none', { name: studentName() }) }}
            </p>
          }
          @if (u.canUnlock && open()) {
            <form class="sk-vstack" (submit)="$event.preventDefault(); save(choice(), true)" data-e2e="unlock.form">
              <fieldset class="sk-vstack sk-vstack--tight">
                <legend class="sk-label">{{ i18n.t('plan.unlock.choose') }}</legend>
                @for (g of u.unlockable; track g.id) {
                  <label class="sk-check">
                    <input
                      type="radio"
                      name="grid-unlock"
                      [value]="g.id"
                      [checked]="choice() === g.id"
                      [disabled]="busy()"
                      (change)="choice.set(g.id)"
                      data-e2e="unlock.option"
                    />
                    <span>{{ g.name }}</span>
                  </label>
                }
              </fieldset>
              <p class="sk-xs sk-muted">{{ i18n.t('plan.unlock.hint', { year: u.yearName }) }}</p>
              <div class="sk-actions">
                <button
                  skButton
                  variant="primary"
                  type="submit"
                  [disabled]="busy() || choice() === ''"
                  data-e2e="unlock.save"
                >
                  {{ i18n.t('plan.unlock.save') }}
                </button>
                <button
                  skButton
                  variant="ghost"
                  type="button"
                  [disabled]="busy()"
                  (click)="open.set(false)"
                  data-e2e="unlock.cancel"
                >
                  {{ i18n.t('plan.unlock.cancel') }}
                </button>
              </div>
            </form>
          }
          @if (failed(); as key) {
            <p class="sk-error" role="alert" data-e2e="unlock.failed"><sk-icon name="alert" />{{ i18n.t(key) }}</p>
          }
        </div>
      }
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class GridUnlockPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(GridUnlockApi);

  readonly studentId = input.required<string>();
  /** The epoch of the plan on the screen: its school year is the year of the unlock. */
  readonly epochId = input.required<string>();
  readonly unlocks = input<GridUnlocks | undefined>(undefined);
  /** The student's first name, for the text that nothing more can be unlocked. */
  readonly studentName = input<string>('');
  /** The grids after a change; the page shows them and loads again. */
  readonly saved = output<GridUnlocks | undefined>();

  protected readonly open = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal<I18nKey | null>(null);
  protected readonly choice = signal('');
  /** The choice offers the first grid until the person picks another. */
  protected readonly first = computed(() => this.unlocks()?.unlockable[0]?.id ?? '');

  protected start(): void {
    this.choice.set(this.first());
    this.failed.set(null);
    this.open.set(true);
  }

  protected async save(gridId: string, unlock: boolean): Promise<void> {
    this.busy.set(true);
    this.failed.set(null);
    try {
      const after = await this.api.set(this.studentId(), this.epochId(), gridId, unlock);
      this.open.set(false);
      this.choice.set('');
      this.saved.emit(after);
    } catch (error) {
      this.failed.set(unlockFailure(error));
    } finally {
      this.busy.set(false);
    }
  }
}

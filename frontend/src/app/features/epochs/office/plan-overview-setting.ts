import { ChangeDetectionStrategy, Component, DestroyRef, effect, inject, signal, untracked } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { PlanOverviewLevel, PlanOverviewServiceDefinition } from '../../../../gen/schulkern/epochs/v1/plan_overview';
import { I18n } from '../../../core/i18n/i18n';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live events that move the setting: a level switched, and the levels of the school. */
const EVENTS = ['schulkern.epochs.v1.PlanOverviewLevelsChanged', SETTINGS_CHANGED];

/**
 * *Übersicht der Epochenpläne* (issue 457; REQ-CUST-ACAD-091; UJ-16.S84; board Epochs): the school admin says for each level whether coaches have the
 * overview there. Each change is saved at once.
 */
@Component({
  selector: 'sk-plan-overview-setting',
  template: `
    <section class="sk-card sk-vstack" aria-labelledby="po-t" data-e2e="planOverview">
      <div>
        <h2 class="sk-h3 sk-m0" id="po-t">{{ i18n.t('epochs.planOverview.setting') }}</h2>
        <div class="sk-help">{{ i18n.t('epochs.planOverview.setting.help') }}</div>
      </div>
      <div>
        @for (l of levels(); track l.levelId) {
          <label class="sk-check"
            ><input
              type="checkbox"
              [checked]="l.enabled"
              [disabled]="saving()"
              (change)="save($event, l)"
              data-e2e="planOverview.level"
            />{{ l.name }}</label
          >
        }
      </div>
      <div class="sk-xs sk-muted" role="status" data-e2e="planOverview.status">
        @if (saved()) {
          {{ i18n.t('epochs.timetable.setting.saved') }}
        }
      </div>
      @if (failed()) {
        <div class="sk-error" role="alert" data-e2e="planOverview.failed">
          {{ i18n.t('epochs.timetable.setting.failed') }}
        </div>
      }
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PlanOverviewSetting {
  protected readonly i18n = inject(I18n);
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PlanOverviewServiceDefinition;
  private readonly changes = signal(0);
  protected readonly levels = signal<readonly PlanOverviewLevel[]>([]);
  protected readonly saving = signal(false);
  protected readonly saved = signal(false);
  protected readonly failed = signal(false);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((e) => events?.of(e).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
    effect(() => {
      this.changes();
      untracked(() => void this.load());
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    try {
      const { levels } = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.listPlanOverviewLevels, {}),
      );
      if (!this.saving()) this.levels.set(levels);
    } catch (error) {
      console.warn('the levels with the overview did not load', error);
    }
  }

  protected async save(event: Event, level: PlanOverviewLevel): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    this.saved.set(false);
    this.failed.set(false);
    const box = event.target as HTMLInputElement;
    try {
      const { levels } = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.savePlanOverviewLevel, {
          idempotencyKey: crypto.randomUUID(),
          levelId: level.levelId,
          enabled: box.checked,
        }),
      );
      this.levels.set(levels);
      this.saved.set(true);
    } catch (error) {
      console.warn('the levels with the overview were not saved', error);
      this.failed.set(true);
      // The box shows what was chosen; the binding, unchanged, does not take it back.
      box.checked = level.enabled;
    } finally {
      this.saving.set(false);
    }
  }
}

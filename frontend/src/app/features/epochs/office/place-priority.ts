import { ChangeDetectionStrategy, Component, DestroyRef, effect, inject, signal, untracked } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { EnrolmentRuleServiceDefinition } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { PlacePriority, PriorityRule } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../../core/i18n/i18n';
import { EventStream } from '../../../core/rpc/events';
import { PriorityChoice, complete } from '../priority';

/**
 * *Vortritt bei beschränkten Plätzen* (wish 441; REQ-CUST-ACAD-090; UJ-02.S116; board Epochs): the default of the school for every limited
 * offering without a rule of its own. Each choice is saved at once.
 */
@Component({
  selector: 'sk-place-priority',
  imports: [PriorityChoice],
  template: `
    <section class="sk-card sk-vstack sk-vstack--tight" aria-labelledby="pp-t" data-e2e="placePriority">
      <h2 class="sk-h3 sk-m0" id="pp-t">{{ i18n.t('plan.priority.title') }}</h2>
      <div class="sk-help">{{ i18n.t('plan.priority.help') }}</div>
      <label class="sk-label" for="pp-rule">{{ i18n.t('plan.priority.field') }}</label>
      <sk-priority-choice
        fieldId="pp-rule"
        [priority]="priority()"
        [rules]="rules"
        [disabled]="saving() || !priority()"
        (picked)="save($event)"
      />
      <div class="sk-xs sk-muted" role="status" data-e2e="placePriority.status">
        @if (saved()) {
          {{ i18n.t('epochs.timetable.setting.saved') }}
        }
      </div>
      @if (failed()) {
        <div class="sk-error" role="alert" data-e2e="placePriority.failed">
          {{ i18n.t('epochs.timetable.setting.failed') }}
        </div>
      }
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PlacePrioritySetting {
  protected readonly i18n = inject(I18n);
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = EnrolmentRuleServiceDefinition;
  private readonly changes = signal(0);
  protected readonly rules = [
    PriorityRule.PRIORITY_RULE_NONE,
    PriorityRule.PRIORITY_RULE_LAST_OF_LEVEL,
    PriorityRule.PRIORITY_RULE_GRADES,
  ];
  protected readonly priority = signal<PlacePriority | undefined>(undefined);
  protected readonly saving = signal(false);
  protected readonly saved = signal(false);
  protected readonly failed = signal(false);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of('schulkern.epochs.v1.EnrolmentRulesChanged').subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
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
      const { priority } = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.getPlacePriority, {}),
      );
      if (!this.saving()) this.priority.set(priority);
    } catch (error) {
      console.warn('the priority did not load', error);
    }
  }

  protected async save(priority: PlacePriority): Promise<void> {
    this.saved.set(false);
    if (this.saving() || !complete(priority)) return;
    const was = this.priority();
    this.saving.set(true);
    this.saved.set(false);
    this.failed.set(false);
    try {
      const answer = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.savePlacePriority, {
          idempotencyKey: crypto.randomUUID(),
          priority,
        }),
      );
      this.priority.set(answer.priority);
      this.saved.set(true);
    } catch (error) {
      console.warn('the priority was not saved', error);
      // A new object, so the controls show again what holds.
      this.priority.set(was && { ...was });
      this.failed.set(true);
    } finally {
      this.saving.set(false);
    }
  }
}

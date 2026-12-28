import { ChangeDetectionStrategy, Component, DestroyRef, effect, inject, signal, untracked } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { EnrolmentRule, EnrolmentRuleServiceDefinition } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live events that move the rules: a rule saved, and the levels of the school. */
const EVENTS = ['schulkern.epochs.v1.EnrolmentRulesChanged', SETTINGS_CHANGED];

/**
 * *Wer schreibt ein* (issue 423; REQ-CUST-ACAD-085; UJ-02.S101; board Epochs): the school admin sets for each level whether the student enrols
 * herself or only the coach does, whether the parents may, and whether a copy of an offering may take the enrolments along
 * (issue 559; REQ-CUST-ACAD-104). Each change is saved at once and carries only itself.
 */
@Component({
  selector: 'sk-enrolment-rules',
  templateUrl: './enrolment-rules.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EnrolmentRules {
  protected readonly i18n = inject(I18n);
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = EnrolmentRuleServiceDefinition;
  private readonly changes = signal(0);
  protected readonly value = value;
  protected readonly rules = signal<readonly EnrolmentRule[]>([]);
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
      const { rules } = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.listEnrolmentRules, {}),
      );
      if (!this.saving()) this.rules.set(rules);
    } catch (error) {
      console.warn('who enrols did not load', error);
    }
  }

  protected async save(
    event: Event,
    levelId: string,
    change: { student?: boolean; guardians?: boolean; copyEnrolments?: boolean },
  ): Promise<void> {
    if (this.saving()) return;
    const was = this.rules();
    // The controls show the choice at once, and what holds again when it was not saved.
    this.rules.set(was.map((r) => (r.levelId === levelId ? { ...r, ...change } : r)));
    this.saving.set(true);
    this.saved.set(false);
    this.failed.set(false);
    try {
      const { rules } = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.saveEnrolmentRule, {
          idempotencyKey: crypto.randomUUID(),
          levelId,
          ...change,
        }),
      );
      this.rules.set(rules);
      this.saved.set(true);
    } catch (error) {
      console.warn('who enrols was not saved', error);
      this.rules.set(was);
      this.failed.set(true);
      // The control shows what was chosen; the bindings, unchanged by now, do not take it back.
      const rule = was.find((r) => r.levelId === levelId);
      const control = event.target as HTMLInputElement | HTMLSelectElement;
      if (control instanceof HTMLSelectElement)
        control.value =
          'copyEnrolments' in change
            ? rule?.copyEnrolments
              ? 'possible'
              : 'never'
            : rule?.student
              ? 'student'
              : 'coach';
      else control.checked = !!rule?.guardians;
    } finally {
      this.saving.set(false);
    }
  }
}

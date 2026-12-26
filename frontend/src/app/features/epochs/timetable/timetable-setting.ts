import { ChangeDetectionStrategy, Component, effect, inject, signal, untracked } from '@angular/core';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { I18n } from '../../../core/i18n/i18n';
import { TimetableApi } from './timetable.api';

/**
 * *Angebote nach Zeitfenstern für Kinder und Eltern* (wish 356; REQ-CUST-GOV-024; UJ-17.S98; board Epochs): the school admin
 * decides whether students and guardians see the timetable under *Module suchen*. It saves as it is switched.
 */
@Component({
  selector: 'sk-timetable-setting',
  template: `
    <section class="sk-card sk-vstack sk-vstack--tight" aria-labelledby="tt-set" data-e2e="timetable.setting">
      <h2 class="sk-h3 sk-m0" id="tt-set">{{ i18n.t('epochs.timetable.setting') }}</h2>
      <label class="sk-check"
        ><input
          type="checkbox"
          [checked]="on()"
          [disabled]="saving() || !loaded()"
          (change)="save(!on())"
          data-e2e="timetable.setting.families"
        />{{ i18n.t('epochs.timetable.setting.families') }}</label
      >
      <div class="sk-help">{{ i18n.t('epochs.timetable.setting.help') }}</div>
      <div class="sk-xs sk-muted" role="status" data-e2e="timetable.setting.status">
        @if (saved()) {
          {{ i18n.t('epochs.timetable.setting.saved') }}
        }
      </div>
      @if (failed()) {
        <div class="sk-error" role="alert">{{ i18n.t('epochs.timetable.setting.failed') }}</div>
      }
    </section>
  `,
  providers: [TimetableApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TimetableSetting {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(TimetableApi);
  protected readonly on = signal(true);
  protected readonly loaded = signal(false);
  protected readonly saving = signal(false);
  protected readonly saved = signal(false);
  protected readonly failed = signal(false);

  constructor() {
    effect(() => {
      this.api.changes();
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
      const on = await this.api.families();
      if (this.saving()) return;
      this.on.set(on);
      this.loaded.set(true);
    } catch (error) {
      console.warn('the timetable setting did not load', error);
    }
  }

  protected async save(on: boolean): Promise<void> {
    if (this.saving()) return;
    const was = this.on();
    this.on.set(on);
    this.saving.set(true);
    this.saved.set(false);
    this.failed.set(false);
    try {
      this.on.set(await this.api.saveFamilies(crypto.randomUUID(), on));
      this.saved.set(true);
    } catch (error) {
      console.warn('the timetable setting was not saved', error);
      this.on.set(was);
      this.failed.set(true);
    } finally {
      this.saving.set(false);
    }
  }
}

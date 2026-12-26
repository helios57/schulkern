import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { I18n } from '../../../core/i18n/i18n';
import { TimetableApi } from './timetable.api';

/**
 * *Name der Modulform «Blockzeit»* (issue 517; REQ-CUST-ACAD-039; UJ-17.S182): the school admin gives it the school's own name, the same in
 * every language; empty is the built-in one. Every page takes it from WhoAmI (I18n.setStudyTimeName), which the change makes them ask again.
 */
@Component({
  selector: 'sk-study-time-name',
  template: `
    <form
      class="sk-card sk-vstack sk-vstack--tight"
      aria-labelledby="st-name"
      data-e2e="studyTime"
      (submit)="$event.preventDefault(); save(field.value)"
    >
      <h2 class="sk-h3 sk-m0" id="st-name">{{ i18n.t('epochs.studyTime.title') }}</h2>
      <label class="sk-field"
        ><span class="sk-label">{{ i18n.t('epochs.studyTime.name') }}</span
        ><input
          #field
          class="sk-input"
          maxlength="30"
          autocomplete="off"
          aria-describedby="st-help"
          [value]="name()"
          [placeholder]="builtin()"
          [disabled]="!loaded()"
          (input)="touched.set(true); saved.set(false)"
          data-e2e="studyTime.name"
      /></label>
      <div class="sk-help" id="st-help">{{ i18n.t('epochs.studyTime.help') }}</div>
      <div>
        <button class="sk-btn" type="submit" [disabled]="saving() || !loaded()" data-e2e="studyTime.save">
          {{ i18n.t('epochs.studyTime.save') }}
        </button>
      </div>
      <div class="sk-xs sk-muted" role="status" data-e2e="studyTime.status">
        @if (saved()) {
          {{ i18n.t('epochs.timetable.setting.saved') }}
        }
      </div>
      @if (failed()) {
        <div class="sk-error" role="alert">{{ i18n.t('epochs.timetable.setting.failed') }}</div>
      }
    </form>
  `,
  providers: [TimetableApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StudyTimeName {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(TimetableApi);
  protected readonly name = signal('');
  protected readonly builtin = computed(() => this.i18n.builtin('modules.kind.studyTime'));
  protected readonly loaded = signal(false);
  /** Something is typed that is not saved: a change of somebody else does not take it away. */
  protected readonly touched = signal(false);
  protected readonly saving = signal(false);
  protected readonly saved = signal(false);
  protected readonly failed = signal(false);
  private readonly loads = new SingleFlight(() => this.read());

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.loads.run());
    });
  }

  private async read(): Promise<void> {
    try {
      const { studyTimeName } = await this.api.settings();
      if (this.saving() || this.touched()) return;
      this.name.set(studyTimeName);
      this.loaded.set(true);
    } catch (error) {
      console.warn('the name of the study time did not load', error);
    }
  }

  protected async save(typed: string): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    this.saved.set(false);
    this.failed.set(false);
    this.name.set(typed);
    try {
      this.name.set(await this.api.saveStudyTimeName(crypto.randomUUID(), typed));
      this.touched.set(false);
      this.saved.set(true);
    } catch (error) {
      console.warn('the name of the study time was not saved', error);
      this.failed.set(true);
    } finally {
      this.saving.set(false);
    }
  }
}

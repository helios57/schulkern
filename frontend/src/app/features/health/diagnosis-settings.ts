import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import type { GetDiagnosisSettingsResponse } from '../../../gen/schulkern/health/v1/diagnoses';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { DiagnosesApi } from './diagnoses.api';
import { refusedWith } from './health';

interface Draft {
  readonly rowVersion: bigint;
  readonly key: string;
  readonly years: string;
}

const MAX_YEARS = 50;

/**
 * *Diagnosen* in the school settings (board SettingsSchool; slice 9B.17; REQ-CUST-GOV-072; UJ-06.S88): how many years the diagnoses
 * stay after a child left.
 */
@Component({
  selector: 'sk-diagnosis-settings',
  imports: [Button, Field, Input, SaveNote],
  providers: [DiagnosesApi],
  template: `
    <section class="sk-card sk-st-card" aria-labelledby="st-t-diagnoses" data-e2e="settings.diagnoses">
      <div class="sk-st-head">
        <h2 class="sk-h3" id="st-t-diagnoses">{{ i18n.t('health.diagnoses.title') }}</h2>
        @if (data() && !draft()) {
          <button
            skButton
            variant="ghost"
            class="sk-st-edit"
            [attr.aria-label]="i18n.t('health.diagnoses.settings.edit')"
            (click)="open()"
            data-e2e="settings.diagnoses.edit"
          >
            {{ i18n.t('settings.edit') }}
          </button>
        }
      </div>
      <p class="sk-help sk-m0">{{ i18n.t('health.diagnoses.settings.what') }}</p>
      @if (draft(); as f) {
        <form class="sk-form" novalidate (submit)="$event.preventDefault(); save()">
          <sk-field
            [label]="i18n.t('health.diagnoses.settings.years')"
            [help]="i18n.t('health.diagnoses.settings.years.help')"
          >
            <input
              skInput
              type="number"
              inputmode="numeric"
              min="1"
              [attr.max]="maxYears"
              autocomplete="off"
              [readOnly]="saving()"
              [value]="f.years"
              (input)="set({ years: value($event) })"
              data-e2e="settings.diagnoses.years"
            />
          </sk-field>
          <div class="sk-actions">
            <button skButton [disabled]="saving()" (click)="close()" data-e2e="settings.diagnoses.cancel">
              {{ i18n.t('settings.cancel') }}
            </button>
            <button skButton variant="primary" type="submit" [disabled]="saving()" data-e2e="settings.diagnoses.save">
              {{ i18n.t('settings.save') }}
            </button>
          </div>
        </form>
      } @else if (data(); as d) {
        <dl class="sk-kv">
          <dt>{{ i18n.t('health.diagnoses.settings.years') }}</dt>
          <dd class="sk-num" data-e2e="settings.diagnoses.years.value">
            {{ d.retentionYears || i18n.t('health.diagnoses.settings.never') }}
          </dd>
        </dl>
      }
      <sk-save-note
        okId="settings.diagnoses.saved"
        badId="settings.diagnoses.failed"
        [saved]="saved()"
        [failed]="problem()"
        [stale]="stale()"
        (reload)="reload()"
      />
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DiagnosisSettings {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DiagnosesApi);
  protected readonly value = value;
  protected readonly maxYears = MAX_YEARS;
  protected readonly data = signal<GetDiagnosisSettingsResponse | null>(null);
  /** The open form; what somebody else saves never touches it. */
  protected readonly draft = signal<Draft | null>(null);
  protected readonly saving = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  protected readonly stale = signal(false);

  constructor() {
    void this.load();
  }

  private async load(): Promise<boolean> {
    try {
      this.data.set(await this.api.settings());
      return true;
    } catch (error) {
      console.warn('the settings of the diagnoses did not load', error);
      this.problem.set(this.i18n.t('settings.error.reload'));
      return false;
    }
  }

  private clear(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.set(false);
  }

  protected open(): void {
    const d = this.data();
    if (!d) return;
    this.clear();
    const years = d.retentionYears ? String(d.retentionYears) : '';
    this.draft.set({ rowVersion: d.rowVersion, key: crypto.randomUUID(), years });
  }

  protected close(): void {
    this.draft.set(null);
    this.clear();
  }

  protected set(change: Partial<Draft>): void {
    this.draft.update((f) => (f ? { ...f, ...change, key: crypto.randomUUID() } : f));
  }

  protected async save(): Promise<void> {
    const f = this.draft();
    if (!f || this.saving()) return;
    this.clear();
    const retentionYears = f.years.trim() === '' ? 0 : Number(f.years);
    if (
      f.years.trim() !== '' &&
      !(Number.isInteger(retentionYears) && retentionYears >= 1 && retentionYears <= MAX_YEARS)
    ) {
      this.problem.set(this.i18n.t('health.diagnoses.settings.badYears', { max: MAX_YEARS }));
      return;
    }
    this.saving.set(true);
    try {
      const request = { idempotencyKey: f.key, rowVersion: f.rowVersion, retentionYears };
      const at = await this.api.saveSettings(request);
      this.draft.set(null);
      await this.load();
      this.saved.set(this.i18n.t('settings.saved', { time: at ? zurichTime(at.toISOString()) : '' }));
    } catch (error) {
      console.warn('the settings of the diagnoses were not saved', error);
      this.stale.set(refusedWith(error, GrpcStatus.ABORTED));
      this.problem.set(this.i18n.t(this.stale() ? 'settings.error.stale' : 'settings.error.save'));
    } finally {
      this.saving.set(false);
    }
  }

  protected async reload(): Promise<void> {
    if (await this.load()) this.open();
  }
}

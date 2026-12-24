import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import type { GetEmergencyListSettingsResponse } from '../../../gen/schulkern/health/v1/emergency_list';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n } from '../../core/i18n/i18n';
import { formatPhone } from '../../core/people/contact';
import { value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { EmergencyListApi } from './emergency-list.api';
import { refusedWith } from './health';

interface Draft {
  readonly rowVersion: bigint;
  readonly key: string;
  readonly schoolPhone: string;
  readonly numbers: string;
  readonly sentence: string;
}

/**
 * *Notfallliste* in the school settings (board SettingsSchool; slice 9B.16; REQ-CUST-GOV-071; UJ-06.S83): the foot of the printed list, the telephone
 * of the school, the other emergency numbers and the sentence.
 */
@Component({
  selector: 'sk-emergency-list-settings',
  imports: [Button, Field, Input, SaveNote],
  providers: [EmergencyListApi],
  template: `
    <section class="sk-card sk-st-card" aria-labelledby="st-t-elist" data-e2e="settings.emergencyList">
      <div class="sk-st-head">
        <h2 class="sk-h3" id="st-t-elist">{{ i18n.t('health.list.title') }}</h2>
        @if (data() && !draft()) {
          <button
            skButton
            variant="ghost"
            class="sk-st-edit"
            [attr.aria-label]="i18n.t('health.list.settings.edit')"
            (click)="open()"
            data-e2e="settings.emergencyList.edit"
          >
            {{ i18n.t('settings.edit') }}
          </button>
        }
      </div>
      <p class="sk-help sk-m0">{{ i18n.t('health.list.settings.what') }}</p>
      @if (draft(); as f) {
        <form class="sk-form" novalidate (submit)="$event.preventDefault(); save()">
          <sk-field [label]="i18n.t('health.list.settings.phone')">
            <input
              skInput
              type="tel"
              autocomplete="off"
              [readOnly]="saving()"
              [value]="f.schoolPhone"
              (input)="set({ schoolPhone: value($event) })"
              data-e2e="settings.emergencyList.phone"
            />
          </sk-field>
          <sk-field [label]="i18n.t('health.list.settings.numbers')" [help]="i18n.t('health.list.settings.empty')">
            <input
              skInput
              type="text"
              maxlength="300"
              autocomplete="off"
              [readOnly]="saving()"
              [value]="f.numbers"
              (input)="set({ numbers: value($event) })"
              data-e2e="settings.emergencyList.numbers"
            />
          </sk-field>
          <sk-field [label]="i18n.t('health.list.settings.sentence')">
            <textarea
              skInput
              rows="3"
              maxlength="300"
              [readOnly]="saving()"
              [value]="f.sentence"
              (input)="set({ sentence: value($event) })"
              data-e2e="settings.emergencyList.sentence"
            ></textarea>
          </sk-field>
          <div class="sk-actions">
            <button skButton [disabled]="saving()" (click)="close()" data-e2e="settings.emergencyList.cancel">
              {{ i18n.t('settings.cancel') }}
            </button>
            <button
              skButton
              variant="primary"
              type="submit"
              [disabled]="saving()"
              data-e2e="settings.emergencyList.save"
            >
              {{ i18n.t('settings.save') }}
            </button>
          </div>
        </form>
      } @else if (data(); as d) {
        <dl class="sk-kv">
          <dt>{{ i18n.t('health.list.settings.phone') }}</dt>
          <dd class="sk-num" data-e2e="settings.emergencyList.phone.value">
            {{ d.schoolPhone ? phone(d.schoolPhone) : i18n.t('health.list.settings.noPhone') }}
          </dd>
          <dt>{{ i18n.t('health.list.settings.numbers') }}</dt>
          <dd data-e2e="settings.emergencyList.numbers.value">{{ d.numbers }}</dd>
          <dt>{{ i18n.t('health.list.settings.sentence') }}</dt>
          <dd data-e2e="settings.emergencyList.sentence.value">{{ d.sentence }}</dd>
        </dl>
      }
      <sk-save-note
        okId="settings.emergencyList.saved"
        badId="settings.emergencyList.failed"
        [saved]="saved()"
        [failed]="problem()"
        [stale]="stale()"
        (reload)="reload()"
      />
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EmergencyListSettings {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EmergencyListApi);
  protected readonly value = value;
  protected readonly phone = formatPhone;
  protected readonly data = signal<GetEmergencyListSettingsResponse | null>(null);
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
      console.warn('the foot of the emergency list did not load', error);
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
    this.draft.set({
      rowVersion: d.rowVersion,
      key: crypto.randomUUID(),
      schoolPhone: d.schoolPhone ? formatPhone(d.schoolPhone) : '',
      numbers: d.numbers,
      sentence: d.sentence,
    });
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
    this.saving.set(true);
    try {
      const { key, ...rest } = f;
      const at = await this.api.saveSettings({ idempotencyKey: key, ...rest });
      this.draft.set(null);
      await this.load();
      this.saved.set(this.i18n.t('settings.saved', { time: at ? zurichTime(at.toISOString()) : '' }));
    } catch (error) {
      console.warn('the foot of the emergency list was not saved', error);
      this.stale.set(refusedWith(error, GrpcStatus.ABORTED));
      const noNumber = refusedWith(error, GrpcStatus.INVALID_ARGUMENT, 'school_phone');
      this.problem.set(
        this.i18n.t(
          noNumber ? 'health.list.settings.badPhone' : this.stale() ? 'settings.error.stale' : 'settings.error.save',
        ),
      );
    } finally {
      this.saving.set(false);
    }
  }

  protected async reload(): Promise<void> {
    if (await this.load()) this.open();
  }
}

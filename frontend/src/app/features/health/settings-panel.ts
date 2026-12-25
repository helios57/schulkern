import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n } from '../../core/i18n/i18n';
import { gradeLabel, value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { SettingsApi } from '../../core/settings/settings.api';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { DiagnosisSettings } from './diagnosis-settings';
import { healthDictionary } from './health.i18n';
import { EmergencyListSettings } from './list-settings';

/** The grades to choose from (HarmoS): every grade of the school, the voluntary tenth year included. */
const GRADES: readonly number[] = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12];
/** OS 7, the default of the school's settings. */
const DEFAULT_GRADE = 9;

/**
 * *Gesundheitsangaben* in the school settings (boards SettingsSchool, SettingsSchoolPhone; slice 6A.1; REQ-CUST-GOV-004, REQ-CUST-GOV-024; UJ-06.S61): the
 * grade from which a student decides about her health data herself, with what that changes. The settings page loads this panel only while the
 * feature health is on.
 */
@Component({
  selector: 'sk-health-settings',
  imports: [Button, DiagnosisSettings, EmergencyListSettings, Field, Input, SaveNote],
  template: `
    @if (ready()) {
      <section class="sk-card sk-st-card" aria-labelledby="st-t-health" data-e2e="settings.health">
        <div class="sk-st-head">
          <h2 class="sk-h3" id="st-t-health">{{ i18n.t('health.settings.title') }}</h2>
          @if (draft() === null) {
            <button
              skButton
              variant="ghost"
              class="sk-st-edit"
              [attr.aria-label]="i18n.t('health.settings.edit')"
              (click)="open()"
              data-e2e="settings.health.edit"
            >
              {{ i18n.t('settings.edit') }}
            </button>
          }
        </div>
        @if (draft(); as grade) {
          <form class="sk-form" novalidate (submit)="$event.preventDefault(); save()">
            <sk-field [label]="i18n.t('health.settings.grade')" [help]="i18n.t('health.settings.effect')">
              <select skInput (change)="pick($event)" data-e2e="settings.health.grade">
                @for (g of grades; track g) {
                  <option [value]="g" [selected]="g === grade">{{ label(g) }}</option>
                }
              </select>
            </sk-field>
            <div class="sk-actions">
              <button skButton (click)="close()" data-e2e="settings.health.cancel">
                {{ i18n.t('settings.cancel') }}
              </button>
              <button skButton variant="primary" type="submit" [disabled]="saving()" data-e2e="settings.health.save">
                {{ i18n.t('settings.save') }}
              </button>
            </div>
          </form>
        } @else {
          <dl class="sk-kv">
            <dt>{{ i18n.t('health.settings.grade') }}</dt>
            <dd data-e2e="settings.health.grade.value">{{ label(saved()) }}</dd>
          </dl>
          <p class="sk-help sk-m0">{{ i18n.t('health.settings.effect') }}</p>
        }
        <sk-save-note
          okId="settings.health.saved"
          badId="settings.health.failed"
          [saved]="savedText()"
          [failed]="problem()"
          [stale]="stale()"
          (reload)="reload()"
        />
      </section>
      <sk-emergency-list-settings />
      <sk-diagnosis-settings />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class HealthSettingsPanel {
  protected readonly i18n = inject(I18n);
  private readonly settings = inject(SettingsApi);
  protected readonly grades = GRADES;
  protected readonly ready = signal(false);
  protected readonly saved = computed(() => this.settings.settings()?.coDecideGrade || DEFAULT_GRADE);
  /** The grade of the open form; null while the card is read. A live change of the settings never resets it. */
  protected readonly draft = signal<number | null>(null);
  protected readonly saving = signal(false);
  protected readonly savedText = signal('');
  protected readonly problem = signal('');
  protected readonly stale = signal(false);
  private opened: SchoolSettings | null = null;
  private key = '';

  constructor() {
    void this.i18n.register('health', healthDictionary).then(() => this.ready.set(true));
  }

  protected label(grade: number): string {
    return gradeLabel(this.i18n, grade);
  }

  protected open(): void {
    this.key = crypto.randomUUID();
    this.opened = this.settings.settings();
    this.draft.set(this.saved());
    this.savedText.set('');
    this.clear();
  }

  protected close(): void {
    this.draft.set(null);
    this.clear();
  }

  private clear(): void {
    this.problem.set('');
    this.stale.set(false);
  }

  protected pick(event: Event): void {
    this.key = crypto.randomUUID();
    this.draft.set(Number(value(event)));
  }

  protected async save(): Promise<void> {
    const grade = this.draft();
    if (grade === null || this.saving()) return;
    this.saving.set(true);
    this.clear();
    try {
      const answer = await this.settings.save(
        { idempotencyKey: this.key, section: { $case: 'coDecideGrade', coDecideGrade: grade } },
        this.opened,
      );
      this.draft.set(null);
      this.savedText.set(
        this.i18n.t('settings.saved', { time: answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '' }),
      );
    } catch (error) {
      console.warn('the grade was not saved', error);
      this.stale.set(error instanceof GrpcError && error.code === GrpcStatus.ABORTED);
      this.problem.set(this.i18n.t(this.stale() ? 'settings.error.stale' : 'settings.error.save'));
    } finally {
      this.saving.set(false);
    }
  }

  /** The form opens again on what applies now; without an answer the choice stays. */
  protected async reload(): Promise<void> {
    try {
      await this.settings.load();
      this.open();
    } catch (error) {
      console.warn('the new settings did not load', error);
      this.problem.set(this.i18n.t('settings.error.reload'));
    }
  }
}

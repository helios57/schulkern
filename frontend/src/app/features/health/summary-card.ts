import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import type { GetHealthSummaryResponse } from '../../../gen/schulkern/health/v1/health';
import { I18n } from '../../core/i18n/i18n';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { EmergencyListApi } from './emergency-list.api';
import { allergyText, refusedWith } from './health';
import { HealthApi } from './health.api';
import { healthDictionary } from './health.i18n';
import { ImportantCard } from './important-card';

/**
 * *Gesundheit und Notfall* on a student's page (boards PersonDetail, PersonDetailPhone; slice 6A.1; UJ-06.S21, S27): her allergies for every teacher of
 * hers and the office, or the safety flag, and the way to the emergency card (class teacher, coach, substitute) or to the single case (school
 * admin). Somebody who teaches her nothing sees no card at all. Loaded only while the feature health is on. Live.
 */
@Component({
  selector: 'sk-health-summary',
  imports: [Chip, Icon, ImportantCard, RouterLink],
  providers: [HealthApi, EmergencyListApi],
  template: `
    @if (ready() && data(); as d) {
      <section class="sk-card sk-vstack" aria-labelledby="hs-title" data-e2e="summary">
        <h2 class="sk-h3 sk-m0" id="hs-title">{{ i18n.t('health.summary.title') }}</h2>
        <div class="sk-cluster">
          @for (a of tags(); track a.text) {
            <span skChip [tone]="a.severe ? 'danger' : 'neutral'" data-e2e="summary.tag"
              ><sk-icon name="alert" />{{ a.text }}</span
            >
          } @empty {
            <span class="sk-sm sk-muted" data-e2e="summary.none">{{ i18n.t('health.summary.none') }}</span>
          }
        </div>
        @if (d.canOpenCard || d.canReadSingleCase) {
          <div class="sk-list">
            @if (d.canOpenCard) {
              <a [routerLink]="['/health/cards', studentId()]" data-e2e="summary.card">
                <sk-icon name="lock" />
                <span class="sk-list-main"
                  ><span class="sk-list-title">{{ i18n.t('health.summary.card') }}</span
                  ><span class="sk-list-meta">{{ i18n.t('health.summary.cardMeta') }}</span></span
                >
                <sk-icon name="chevron" />
              </a>
            }
            @if (d.canReadSingleCase) {
              <a [routerLink]="['/health/case', studentId()]" data-e2e="summary.case">
                <sk-icon name="lock" />
                <span class="sk-list-main"
                  ><span class="sk-list-title">{{ i18n.t('health.summary.case') }}</span
                  ><span class="sk-list-meta">{{ i18n.t('health.summary.caseMeta') }}</span></span
                >
                <sk-icon name="chevron" />
              </a>
            }
          </div>
        }
      </section>
      @if (d.canKeepImportantInfo) {
        <sk-important-card [studentId]="studentId()" [reported]="d.importantInfoReported" />
        <div class="sk-list">
          <a [routerLink]="['/lists/diagnoses', studentId()]" data-e2e="summary.diagnoses">
            <sk-icon name="lock" />
            <span class="sk-list-main"
              ><span class="sk-list-title">{{ i18n.t('health.diagnosis.title') }}</span
              ><span class="sk-list-meta">{{ i18n.t('health.summary.diagnoses') }}</span></span
            >
            <sk-icon name="chevron" />
          </a>
        </div>
      }
    }
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class HealthSummary {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(HealthApi);
  readonly studentId = input.required<string>();
  protected readonly ready = signal(false);
  protected readonly data = signal<GetHealthSummaryResponse | null>(null);
  protected readonly tags = computed(() => {
    const d = this.data();
    if (d?.safetyFlag) return [{ text: this.i18n.t('health.flag'), severe: true }];
    return d?.allergies.map((a) => ({ text: allergyText(this.i18n, a), severe: a.lifeThreatening })) ?? [];
  });

  constructor() {
    void this.i18n.register('health', healthDictionary).then(() => this.ready.set(true));
    // A report about the important information came or was decided: the mark on the closed card follows.
    const list = inject(EmergencyListApi);
    const reports = signal(0);
    effect(() => {
      const change = list.info();
      if (change && (!change.studentId || change.studentId === untracked(this.studentId)))
        untracked(() => reports.update((n) => n + 1));
    });
    let latest = 0;
    effect(() => {
      reports();
      const change = this.api.health();
      const id = this.studentId();
      if (!id || (change?.studentId && change.studentId !== id)) return;
      const call = ++latest;
      untracked(() =>
        this.api.summary(id).then(
          (d) => {
            if (call === latest) this.data.set(d);
          },
          (error: unknown) => {
            if (call === latest) this.data.set(null);
            if (!refusedWith(error, GrpcStatus.PERMISSION_DENIED)) console.warn('the allergies did not load', error);
          },
        ),
      );
    });
  }
}

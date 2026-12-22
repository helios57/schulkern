import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { EmergencyCardRow, ListEmergencyCardsResponse } from '../../../gen/schulkern/health/v1/health';
import { I18n } from '../../core/i18n/i18n';
import { WayBack } from '../../core/way-back';
import { gradeLabel, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { allergyText, matches, studentName } from './health';
import { HealthApi } from './health.api';

/**
 * *Notfallkarten* of a teacher (board EmergencyCard, states *Liste*; slice 6A.1; UJ-06.S1, E21, S60): her class, her coachees and those she
 * stands in for, with their allergies, a search, and *Notfall* for any child of the school while she is on duty. The list is no access to
 * health data; opening a card is.
 */
@Component({
  selector: 'sk-emergency-cards-page',
  imports: [Button, Chip, Field, Icon, Input, RouterLink],
  template: `
    <header class="sk-pagehead">
      <div>
        <h1 class="sk-h1">{{ i18n.t('health.cards.title') }}</h1>
        <p class="sk-sm sk-muted sk-m0">{{ i18n.t('health.cards.lead') }}</p>
      </div>
    </header>
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="cards.failed">{{ i18n.t('health.failed') }}</p>
    }
    @if (toEmergency()) {
      <section class="sk-hp-narrow sk-vstack sk-vstack--tight">
        <a skButton variant="danger" class="sk-hp-big" routerLink="/health/emergency" data-e2e="cards.emergency"
          ><sk-icon name="alert" />{{ i18n.t('health.cards.emergency') }}</a
        >
        <p class="sk-xs sk-muted sk-m0">{{ i18n.t('health.cards.emergencyHint') }}</p>
      </section>
    }
    @if (data(); as d) {
      @if (d.rows.length === 0) {
        <p class="sk-card sk-empty sk-hp-narrow" data-e2e="cards.empty">{{ i18n.t('health.cards.empty') }}</p>
      } @else {
        <sk-field class="sk-hp-search" [label]="i18n.t('health.cards.search')">
          <input
            skInput
            type="search"
            autocomplete="off"
            [value]="search()"
            (input)="search.set(value($event))"
            data-e2e="cards.search"
          />
        </sk-field>
        <div role="status">
          @if (rows().length === 0) {
            <p class="sk-card sk-empty sk-hp-narrow" data-e2e="cards.noHit">{{ i18n.t('health.cards.noHit') }}</p>
          }
        </div>
        @if (rows().length > 0) {
          <div class="sk-list sk-hp-narrow" data-e2e="cards.list">
            @for (r of rows(); track r.id) {
              <a class="sk-hp-row" [routerLink]="['/health/cards', r.id]" data-e2e="cards.row">
                <span class="sk-list-main">
                  <span class="sk-list-title" data-e2e="cards.row.name">{{ r.name }}</span>
                  <span class="sk-list-meta">{{ r.meta }}</span>
                </span>
                @for (tag of r.tags; track tag) {
                  <span skChip [tone]="r.severe ? 'danger' : 'neutral'" data-e2e="cards.row.tag"
                    ><sk-icon name="alert" />{{ tag }}</span
                  >
                }
                <sk-icon name="chevron" />
              </a>
            }
          </div>
        }
      }
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EmergencyCardsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(HealthApi);
  protected readonly value = value;
  protected readonly data = signal<ListEmergencyCardsResponse | null>(null);
  /** Whether she is on duty the server says; without a connection the way stands open, for 144 and what to do (issue 399). */
  protected readonly toEmergency = computed(() => this.data()?.onDuty ?? !this.api.connected());
  protected readonly failed = signal(false);
  protected readonly search = signal('');
  protected readonly rows = computed(() =>
    (this.data()?.rows ?? [])
      .map((r) => ({
        id: r.student?.id ?? '',
        name: studentName(r.student),
        meta: this.meta(r),
        tags: r.safetyFlag ? [this.i18n.t('health.flag')] : r.allergies.map((a) => allergyText(this.i18n, a)),
        severe: r.safetyFlag || r.allergies.some((a) => a.lifeThreatening),
      }))
      .filter((r) => matches(r.name, this.search())),
  );

  constructor() {
    inject(WayBack).keep('cards.search', this.search);
    let latest = 0;
    effect(() => {
      this.api.health();
      const call = ++latest;
      untracked(() =>
        this.api.cards().then(
          (d) => {
            if (call !== latest) return;
            this.data.set(d);
            this.failed.set(false);
          },
          (error: unknown) => {
            console.warn('the emergency cards did not load', error);
            if (call === latest) this.failed.set(true);
          },
        ),
      );
    });
  }

  private meta(r: EmergencyCardRow): string {
    const why = [
      r.ownClass ? this.i18n.t('health.cards.ownClass') : '',
      r.coachee ? this.i18n.t('health.cards.coachee') : '',
      r.substitute ? this.i18n.t('health.cards.substitute') : '',
    ].filter(Boolean);
    return [r.student?.className ? gradeLabel(this.i18n, r.student.grade) : '', why.join(', ')]
      .filter(Boolean)
      .join(' · ');
  }
}

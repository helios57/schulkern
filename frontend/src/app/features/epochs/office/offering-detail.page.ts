import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { ModulesApi } from '../teacher/modules.api';
import { roomText, slotText } from '../teacher/offering-labels';
import { enrolledText, placesText, stateLook, workloadText } from './catalog';

/**
 * One offering for the office (board OfferingDetail; slice 2A.7): its state, time, room, teachers,
 * places and enrolments, live; the school admin opens the offering form from here. The participants,
 * the waitlist and the decisions join with the enrolments of milestone 2D.
 */
@Component({
  selector: 'sk-offering-detail-page',
  imports: [RouterLink, Button, Chip, Icon],
  templateUrl: './offering-detail.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OfferingDetailPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ModulesApi);
  private readonly id = inject(ActivatedRoute).snapshot.paramMap.get('id') ?? '';

  protected readonly offering = signal<Offering | null>(null);
  protected readonly failed = signal(false);
  protected readonly look = computed(() => {
    const o = this.offering();
    return o ? stateLook(o) : null;
  });
  protected readonly title = computed(() => {
    const o = this.offering();
    if (!o) return '';
    return o.fields?.groupLabel ? `${o.moduleTitle} · ${o.fields.groupLabel}` : o.moduleTitle;
  });
  protected readonly slotText = (o: Offering) => slotText(this.i18n, o);
  protected readonly roomText = (o: Offering) => roomText(this.i18n, o);
  protected readonly placesText = (o: Offering) => placesText(this.i18n, o);
  protected readonly enrolledText = (o: Offering) => enrolledText(this.i18n, o);
  protected readonly workloadText = (o: Offering) => workloadText(this.i18n, o);

  constructor() {
    effect(() => {
      this.api.changes();
      void untracked(() => this.load());
    });
  }

  private async load(): Promise<void> {
    try {
      this.offering.set((await this.api.offering(this.id)) ?? null);
      this.failed.set(false);
    } catch (error) {
      console.warn('the offering did not load', error);
      this.failed.set(true);
    }
  }
}

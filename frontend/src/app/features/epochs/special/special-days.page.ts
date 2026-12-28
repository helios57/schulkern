import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { ListSpecialDaysResponse, SpecialDay } from '../../../../gen/schulkern/epochs/v1/special_days';
import { BackLink } from '../../../core/back-link';
import { I18n } from '../../../core/i18n/i18n';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { audienceText, childrenText, spanText } from './special';
import { SpecialDaysApi } from './special-days.api';

/** *Spezialtage* (issue 562; REQ-CUST-ACAD-110; board SpecialDays): the special days of the school year, for the team; who prepares epochs adds one. */
@Component({
  selector: 'sk-special-days-page',
  imports: [BackLink, Button, Chip, Icon, RouterLink],
  templateUrl: './special-days.page.html',
  host: { class: 'sk-page' },
  providers: [SpecialDaysApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SpecialDaysPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SpecialDaysApi);
  protected readonly audience = audienceText;
  protected readonly children = childrenText;
  protected readonly span = spanText;
  /** An epoch of the school year to show; without one it is the year of today. */
  protected readonly epochId = inject(ActivatedRoute).snapshot.queryParamMap.get('epoch') ?? '';
  protected readonly list = signal<ListSpecialDaysResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly days = computed(() => this.list()?.days ?? []);
  protected readonly number = (d: SpecialDay) =>
    this.list()?.epochs.find((e) => e.id === d.fields?.epochId)?.number ?? '';

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.loads.run());
    });
  }

  private readonly loads = new SingleFlight(async () => {
    try {
      this.list.set(await this.api.list(this.epochId));
      this.failed.set(false);
    } catch (error) {
      console.warn('the special days did not load', error);
      this.failed.set(true);
    }
  });
}

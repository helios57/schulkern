import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { CareOffer, CareOfferKind, CareSite } from '../../../gen/schulkern/care/v1/offers';
import { weekdayList } from '../../core/format/weekdays';
import { Leave, LeaveQuestion } from '../../core/leave';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate, value } from '../../core/people/labels';
import { newestOf } from '../../core/rpc/live-api';
import { EditState } from '../../core/settings/edit-state';
import { SaveNote } from '../../core/settings/save-note';
import { WeekdayPick } from '../../core/settings/weekday-pick';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { CareApi } from './care.api';
import { OfferDraft, checkOffer, francs, offerDraft } from './offer-form';

/** *Hort* in the settings (board CareOffers; slice 6C.0, UJ-03.S72, E72): the groups with their times, places and price. */
@Component({
  selector: 'sk-care-offers',
  imports: [Button, DateDots, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote, WeekdayPick],
  providers: [Leave],
  templateUrl: './offers.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CareOffersPage {
  private readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CareApi);
  protected readonly value = value;

  protected readonly offers = signal<readonly CareOffer[] | undefined>(undefined);
  protected readonly sites = signal<readonly CareSite[]>([]);
  protected readonly failed = signal(false);
  protected readonly form = new EditState<OfferDraft>();
  protected readonly removing = signal(false);
  protected readonly saved = signal('');

  protected readonly errors = computed(() => {
    const d = this.form.draft();
    return d && this.form.tried() ? checkOffer(d).errors : {};
  });
  protected readonly nameError = computed(() =>
    this.form.refusal() === 'name_taken' ? this.i18n.t('care.error.nameTaken') : this.text(this.errors().name),
  );
  protected readonly note = computed(() => {
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    if (this.nameError() || Object.keys(this.errors()).length > 0) return this.i18n.t('settings.error.entry');
    return this.form.refusal() ? this.i18n.t('settings.error.save') : '';
  });

  /** The guard of the route. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch(this.form));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private readonly loads = newestOf();

  private async load(): Promise<void> {
    const newest = this.loads();
    try {
      const answer = await this.api.offers();
      if (!newest()) return;
      this.offers.set(answer.offers);
      this.sites.set(answer.sites);
      this.failed.set(false);
    } catch (error) {
      console.warn('the groups did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  protected text(key: I18nKey | undefined): string {
    return key ? this.i18n.t(key) : '';
  }

  protected isHoliday(o: CareOffer): boolean {
    return o.kind === CareOfferKind.CARE_OFFER_KIND_HOLIDAY;
  }

  /** "Mo, Di, Do, 15:30–17:30" */
  protected when(o: CareOffer): string {
    return `${weekdayList(o.weekdays, this.i18n.locale())}, ${o.startsAt}–${o.endsAt}`;
  }

  /** "12.10.–16.10.2026", "ab 17.08.2026", or nothing. */
  protected period(o: CareOffer): string {
    const from = numericDate(o.firstDay);
    const last = numericDate(o.lastDay);
    if (from && last) return this.i18n.t('care.period.both', { from, last });
    if (from) return this.i18n.t('care.period.from', { from });
    return last ? this.i18n.t('care.period.until', { last }) : '';
  }

  protected facts(o: CareOffer): string {
    const site = this.sites().find((s) => s.id === o.siteId)?.name;
    return [
      ...(this.sites().length > 0 ? [site ?? this.i18n.t('care.allSites')] : []),
      this.i18n.t('care.places', { n: o.places }),
      this.i18n.t('care.price', { price: francs(o.priceRappen) }),
    ].join(' · ');
  }

  protected edit(o?: CareOffer): void {
    this.saved.set('');
    this.removing.set(false);
    this.form.open(offerDraft(o));
  }

  protected close(): void {
    this.removing.set(false);
    this.form.close();
  }

  protected set(patch: Partial<OfferDraft>): void {
    this.form.set(patch);
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    const draft = this.form.draft();
    const offer = draft && checkOffer(draft).offer;
    if (!offer) return;
    if (await this.form.run(async (_, keyOf) => void (await this.api.save(keyOf({ offer }), offer))))
      await this.finish('care.saved');
  }

  protected async remove(): Promise<void> {
    const draft = this.form.draft();
    const offer = this.offers()?.find((o) => o.id === draft?.id);
    if (!offer || !draft) return;
    const opened = { ...offer, version: draft.version };
    if (await this.form.run(async (_, keyOf) => void (await this.api.remove(keyOf({ remove: opened }), opened))))
      await this.finish('care.removed');
  }

  private async finish(key: I18nKey): Promise<void> {
    this.close();
    this.saved.set(this.i18n.t(key));
    await this.load();
  }

  protected reload(): Promise<void> {
    const id = this.form.draft()?.id;
    return this.form.stale.reload(async () => {
      const answer = await this.api.offers();
      this.offers.set(answer.offers);
      const now = answer.offers.find((o) => o.id === id);
      if (now) this.edit(now);
      else this.close();
    });
  }
}

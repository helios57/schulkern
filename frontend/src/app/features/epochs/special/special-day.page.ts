import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { toSignal } from '@angular/core/rxjs-interop';
import {
  GetSpecialDayResponse,
  ListSpecialDaysResponse,
  SpecialBusy,
  SpecialClash,
  SpecialOffering,
} from '../../../../gen/schulkern/epochs/v1/special_days';
import { BackLink } from '../../../core/back-link';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { SavedChoice } from '../../../ui/saved-choice';
import {
  WEEKDAY_KEYS,
  audienceText,
  childrenText,
  errorText,
  blockHours,
  hours,
  iso,
  momentText,
  offeringDays,
  placeText,
  shortDay,
  spanText,
} from './special';
import { SpecialChildren } from './special-children';
import { SpecialDayForm } from './special-day.form';
import { SpecialDaysApi } from './special-days.api';
import { SpecialOfferingForm } from './special-offering.form';

/**
 * One special day (issue 562; REQ-CUST-ACAD-110 to -114; board SpecialDays): what it is and for whom, its offerings with their children, and the usual
 * offerings its teachers cannot hold. At /modules/special/new it is the empty form.
 */
@Component({
  selector: 'sk-special-day-page',
  imports: [
    BackLink,
    Button,
    Chip,
    Icon,
    NgTemplateOutlet,
    RouterLink,
    SavedChoice,
    SpecialChildren,
    SpecialDayForm,
    SpecialOfferingForm,
  ],
  templateUrl: './special-day.page.html',
  host: { class: 'sk-page' },
  providers: [SpecialDaysApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SpecialDayPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SpecialDaysApi);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly params = toSignal(this.route.paramMap);
  protected readonly id = computed(() => {
    const id = this.params()?.get('id') ?? '';
    return id === 'new' ? '' : id;
  });
  protected readonly value = value;
  protected readonly audience = audienceText;
  protected readonly children = childrenText;
  protected readonly span = spanText;
  protected readonly hours = hours;
  protected readonly place = placeText;
  protected readonly moment = momentText;

  protected readonly page = signal<GetSpecialDayResponse | null>(null);
  /** What the form can choose from; loaded when it opens. */
  protected readonly options = signal<ListSpecialDaysResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly editing = signal(false);
  /** The offering in the form: its ID, "new", or none. */
  protected readonly offer = signal('');
  /** The offering whose children are open. */
  protected readonly open = signal('');
  /** What waits for a second click: "day" or the ID of an offering. */
  protected readonly asking = signal('');
  protected readonly busy = signal(false);
  protected readonly said = signal('');
  protected readonly besides = signal<readonly SpecialBusy[]>([]);

  protected readonly times = computed(() =>
    (this.page()?.day?.fields?.times ?? [])
      .map((t) => `${t.weekday ? this.i18n.t(WEEKDAY_KEYS[t.weekday]) + ' ' : ''}${blockHours(t)}`)
      .join(' · '),
  );
  protected readonly when = (o: SpecialOffering) =>
    `${offeringDays(o.fields, this.i18n.locale())} · ${hours(o.fields)}`;
  protected readonly count = (o: SpecialOffering) =>
    [
      o.fields?.maxParticipants
        ? this.i18n.t('special.offer.of', { n: o.enrolled, of: o.fields.maxParticipants })
        : this.i18n.t('special.offer.enrolled', { n: o.enrolled }),
      ...(o.waiting > 0 ? [this.i18n.t('special.offer.waiting', { n: o.waiting })] : []),
    ].join(' · ');
  /** What waits for a decision, and what the special day covers without a child in it: that is dropped unless it is kept. */
  protected readonly clashes = computed(() => {
    const all = this.page()?.clashes ?? [];
    const quiet = (c: SpecialClash) => c.covered && c.teacherNames.length === 0;
    return { open: all.filter((c) => !quiet(c)), covered: all.filter(quiet) };
  });
  protected readonly choiceOf = (c: SpecialClash) => (c.kept ? 'kept' : c.dropped ? 'dropped' : c.substituteId);
  protected readonly clashKey = (c: SpecialClash) => `${c.offeringId}/${iso(c.date)}`;
  protected readonly clashText = (c: SpecialClash) =>
    [c.date ? shortDay(c.date, this.i18n.locale()) : '', hours(c), c.teacherNames.join(', ')].join(' · ');
  protected readonly busyText = (b: SpecialBusy) =>
    this.i18n.t(b.room ? 'special.busy.room' : 'special.busy.teacher', {
      title: b.title,
      day: b.date ? shortDay(b.date, this.i18n.locale()) : '',
    });

  constructor() {
    effect(() => {
      const id = this.id();
      // A live change does not open the empty form again: what she typed there is her own.
      if (id) this.api.changes();
      untracked(() => {
        if (id) void this.loads.run();
        else {
          this.page.set(null);
          void this.edit();
        }
      });
    });
  }

  protected readonly loads = new SingleFlight(async () => {
    const id = this.id();
    try {
      const page = await this.api.get(id);
      if (id !== this.id()) return;
      this.page.set(page);
      this.failed.set(false);
    } catch (error) {
      console.warn('the special day did not load', error);
      this.page.set(null);
      this.failed.set(true);
    }
  });

  protected async edit(): Promise<void> {
    this.said.set('');
    const id = this.id();
    try {
      const epoch = this.page()?.day?.fields?.epochId ?? this.route.snapshot.queryParamMap.get('epoch') ?? '';
      const options = await this.api.list(epoch);
      if (id !== this.id()) return;
      this.options.set(options);
      this.editing.set(options.canEdit);
      this.failed.set(!options.canEdit);
    } catch (error) {
      console.warn('the form did not open', error);
      this.failed.set(true);
    }
  }

  protected daySaved(id: string): void {
    this.editing.set(false);
    if (this.id()) void this.loads.run();
    else void this.router.navigate(['/modules/special', id], { replaceUrl: true });
  }

  protected closeForm(): void {
    this.editing.set(false);
    if (!this.id()) void this.router.navigate(['/modules/special']);
  }

  protected offeringSaved(besides: readonly SpecialBusy[]): void {
    this.offer.set('');
    this.besides.set(besides);
    void this.loads.run();
  }

  protected release(): Promise<void> {
    const day = this.page()?.day;
    return this.act(() => (day ? this.api.release(day) : Promise.resolve()));
  }

  protected async remove(): Promise<void> {
    const day = this.page()?.day;
    if (day && (await this.did(() => this.api.remove(day)))) void this.router.navigate(['/modules/special']);
  }

  protected releaseOffering(o: SpecialOffering): Promise<void> {
    return this.act(() => this.api.releaseOffering(o));
  }

  protected removeOffering(o: SpecialOffering): Promise<void> {
    return this.act(() => this.api.removeOffering(o));
  }

  protected cover(c: SpecialClash, choice: string): Promise<void> {
    const [dropped, kept] = [choice === 'dropped', choice === 'kept'];
    return this.act(() =>
      this.api.cover(this.id(), c, dropped || kept ? { dropped, kept } : choice ? { substituteId: choice } : {}),
    );
  }

  private async act(call: () => Promise<unknown>): Promise<void> {
    await this.did(call);
    await this.loads.run();
  }

  private async did(call: () => Promise<unknown>): Promise<boolean> {
    if (this.busy()) return false;
    this.busy.set(true);
    this.said.set('');
    this.asking.set('');
    try {
      await call();
      return true;
    } catch (error) {
      this.said.set(errorText(this.i18n, error));
      return false;
    } finally {
      this.busy.set(false);
    }
  }
}

import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { DayPart } from '../../../gen/schulkern/core/v1/staff_plan';
import { ListVisitsResponse, Visit } from '../../../gen/schulkern/core/v1/visits';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { focusAfterRender } from '../focus';
import { longDate } from '../format/local-date';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { numericDate, parseDate, value } from '../people/labels';
import { newestOf } from '../rpc/live-api';
import { SessionStore } from '../rpc/session.store';
import { EditState } from '../settings/edit-state';
import { SaveNote } from '../settings/save-note';
import { DailyTabs } from '../shell/daily-tabs';
import { OWN_WORDS, PARTS, VisitDraft, VisitErrors, checkVisit, visitDraft, whenText, whereText } from './visit-form';
import { VisitsApi } from './visits.api';

/**
 * *Besuche* (board Visits; UJ-09.S87, S88): the visitors of today and later by day, and the form that enters, changes or cancels one. It says that
 * the name goes after the day, when the team is reminded, and when there is no school on the day.
 */
@Component({
  selector: 'sk-visits-page',
  imports: [Button, DailyTabs, DateDots, Field, Icon, Input, LeaveQuestion, PeopleSearch, SaveNote],
  providers: [Leave],
  templateUrl: './visits.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class VisitsPage {
  private readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(VisitsApi);
  private readonly session = inject(SessionStore);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly value = value;
  protected readonly OWN_WORDS = OWN_WORDS;

  protected readonly answer = signal<ListVisitsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly form = new EditState<VisitDraft>();
  protected readonly cancelling = signal(false);
  protected readonly saved = signal('');
  protected readonly search = new ListSearch();
  /** The day of the form has no school. */
  protected readonly noSchool = signal(false);
  private readonly today = computed<LocalDate>(() => this.session.me()?.today ?? { year: 1970, month: 1, day: 1 });

  protected readonly parts = computed(() =>
    [DayPart.DAY_PART_MORNING, DayPart.DAY_PART_MIDDAY, DayPart.DAY_PART_AFTERNOON]
      .filter((p) => p !== DayPart.DAY_PART_MIDDAY || this.answer()?.places?.hasMidday)
      .map((p) => ({ id: p, name: this.i18n.t(PARTS[p]!) })),
  );
  protected readonly visits = computed(() =>
    this.search.find(this.answer()?.visits ?? [], (v) => [v.firstName, v.lastName]),
  );
  protected readonly days = computed(() => {
    const a = this.answer();
    const out: { id: string; name: string; visits: { v: Visit; name: string; when: string; where: string }[] }[] = [];
    for (const v of this.visits()) {
      const id = numericDate(v.day);
      if (out.at(-1)?.id !== id) {
        const today = id === numericDate(this.today());
        const name = today ? this.i18n.t('visits.today', { date: id }) : longDate(v.day!, this.i18n.locale());
        out.push({ id, name, visits: [] });
      }
      out.at(-1)!.visits.push({
        v,
        name: `${v.firstName} ${v.lastName}`,
        when: whenText(this.i18n, v, a!.kinds),
        where: whereText(this.i18n, v, a!.places),
      });
    }
    return out;
  });
  /** The kinds to choose; a removed one only while the visit has it. */
  protected readonly kinds = computed(() =>
    (this.answer()?.kinds ?? []).filter((k) => !k.removed || k.id === this.form.draft()?.kind),
  );
  private readonly errors = computed<VisitErrors>(() => {
    const d = this.form.draft();
    return d && this.form.tried() ? checkVisit(d, this.today()).errors : {};
  });
  /** The sentence at each field that is wrong. */
  protected readonly wrong = computed(() => {
    const e = this.errors();
    const text = (key: I18nKey | undefined) => (key ? this.i18n.t(key) : '');
    return {
      firstName: text(e.firstName),
      lastName: text(e.lastName),
      day: text(e.day),
      parts: text(e.parts),
      remark: text(e.remark),
    };
  });
  /** Who is told and when: nobody of a visit today, the team on the last school day before. */
  protected readonly told = computed(() => {
    const [d, a] = [this.form.draft(), this.answer()];
    if (!d || !a) return '';
    if (d.day.trim() === numericDate(this.today())) return this.i18n.t('visits.told.today');
    return this.i18n.t('visits.told', { time: a.remindAt });
  });
  protected readonly note = computed(() => {
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    if (Object.keys(this.errors()).length > 0) return this.i18n.t('settings.error.entry');
    return this.form.refusal() ? this.i18n.t('settings.error.save') : '';
  });

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch(this.form));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
    const day = computed(() => this.form.draft()?.day ?? '');
    effect(() => {
      const typed = parseDate(day());
      untracked(() => void this.ask(typed));
    });
  }

  /** The guard of the route. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  private readonly loads = newestOf();
  protected async load(): Promise<void> {
    const newest = this.loads();
    try {
      const answer = await this.api.list();
      if (!newest()) return;
      this.answer.set(answer);
      this.failed.set(false);
    } catch (error) {
      console.warn('the visits did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  private readonly asks = newestOf();
  /** Asks whether there is school on the day of the form. */
  private async ask(day: LocalDate | undefined): Promise<void> {
    const newest = this.asks();
    this.noSchool.set(false);
    if (!day) return;
    try {
      const { noSchool } = await this.api.list(day);
      if (newest()) this.noSchool.set(noSchool);
    } catch (error) {
      console.warn('the day was not asked for', error);
    }
  }

  /** *Ändern* at a visit takes the place of the open form; what is typed there is asked for first. */
  protected async change(v: Visit): Promise<void> {
    if (!(await this.leave.mayLeave())) return;
    const now = this.answer()?.visits.find((x) => x.id === v.id);
    if (now) this.edit(now);
  }

  protected edit(v?: Visit): void {
    this.saved.set('');
    this.cancelling.set(false);
    this.form.open(visitDraft(v, this.today(), this.answer()?.places));
    // The form stands above the list: on the phone nobody would see that it has opened.
    focusAfterRender(this.injector, this.host, '[data-e2e="visits.firstName"]');
  }

  protected close(): void {
    this.cancelling.set(false);
    this.form.close();
  }

  protected toggle(part: DayPart): void {
    const parts = this.form.draft()?.parts ?? [];
    this.form.set({ parts: parts.includes(part) ? parts.filter((p) => p !== part) : [...parts, part] });
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    const draft = this.form.draft();
    const visit = draft && checkVisit(draft, this.today()).visit;
    if (!visit) return;
    if (await this.form.run((_, keyOf) => this.api.save(keyOf(visit), visit))) await this.finish('visits.saved');
  }

  protected async cancel(): Promise<void> {
    const d = this.form.draft();
    if (!d) return;
    const gone = { cancel: d.id, version: d.version };
    if (await this.form.run((_, keyOf) => this.api.cancel(keyOf(gone), d.id, d.version)))
      await this.finish('visits.cancelled');
  }

  private async finish(key: I18nKey): Promise<void> {
    this.close();
    this.saved.set(this.i18n.t(key));
    await this.load();
  }

  /** What applies to the visit now, or nothing when somebody else cancelled it. */
  protected reload(): Promise<void> {
    const id = this.form.draft()?.id;
    return this.form.stale.reload(async () => {
      const answer = await this.api.list();
      this.answer.set(answer);
      const now = answer.visits.find((v) => v.id === id);
      if (now) this.edit(now);
      else this.close();
    });
  }
}

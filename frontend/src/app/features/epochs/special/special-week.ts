import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  DayLesson,
  DayLessonKind,
  DayLessonState,
  SpecialEnrolmentState,
  SpecialOffering,
  SpecialWeek,
} from '../../../../gen/schulkern/epochs/v1/special_days';
import specialCss from '../../../../styles/special.css' with { loader: 'file' };
import { longDate } from '../../../core/format/local-date';
import { I18n } from '../../../core/i18n/i18n';
import { cardTexts } from '../../../core/lazy-card';
import { SessionStore } from '../../../core/rpc/session.store';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { loadStyles } from '../../../core/styles';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import {
  STATE,
  daysOf,
  errorText,
  hours,
  iso,
  momentText,
  offeringDays,
  placeText,
  shortDay,
  spanText,
  weekday,
} from './special';
import { specialDictionary } from './special.i18n';
import { SpecialDaysApi } from './special-days.api';
import { SpecialChoice } from './special-slot';

/**
 * The special days in a week (issue 562; board SpecialWeek; REQ-CUST-ACAD-113): the switch between the usual week and each released special day of the epoch,
 * and in its place the timetable of those days with the offerings to choose from; above the usual week what of it does not take place or is held by somebody
 * else. A teacher sees everything she has on those days. What stands on a day is the answer of the server alone, the same as in the calendars.
 */
@Component({
  selector: 'sk-special-week',
  imports: [Button, Chip, Icon, RouterLink],
  templateUrl: './special-week.html',
  host: { class: 'sk-vstack', '[class.sk-sp-empty]': '!there()' },
  providers: [SpecialDaysApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SpecialWeekCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SpecialDaysApi);
  private readonly session = inject(SessionStore);
  protected readonly choice = inject(SpecialChoice);
  protected readonly ready = cardTexts(['special', specialDictionary]);
  readonly epochId = input.required<string>();
  readonly studentId = input('');
  /** The week of a teacher: her offerings lead to their page. */
  readonly team = input(false);

  protected readonly weeks = signal<readonly SpecialWeek[]>([]);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly said = signal('');
  private of = '';

  protected readonly shown = computed(() => this.weeks().find((w) => w.id === this.choice.shown()));
  /** Something to show: also that it did not load. */
  protected readonly there = computed(
    () => this.failed() || (this.ready() && (this.weeks().length > 0 || this.choice.changes().length > 0)),
  );
  protected readonly days = computed(() => {
    const w = this.shown();
    if (!w) return [];
    // What she wishes for or waits for stands on the day too; what she has says the server.
    const open = w.offerings.filter(
      (o) => o.state && o.state !== SpecialEnrolmentState.SPECIAL_ENROLMENT_STATE_CONFIRMED,
    );
    return daysOf(w.firstDay, w.lastDay)
      .map((day) => ({
        key: iso(day),
        name: longDate(day, this.i18n.locale()),
        weekend: weekday(day) > 5,
        slots: [
          ...w.lessons.filter((l) => iso(l.date) === iso(day)).map((l) => this.slot(l, w)),
          ...open
            .filter((o) => o.fields?.days.some((d) => iso(d) === iso(day)))
            .map((o) => ({
              id: o.id,
              start: o.fields?.startsAt ?? '',
              time: hours(o.fields),
              kind: null,
              title: o.fields?.title ?? '',
              place: placeText(o),
              link: [] as string[],
              off: false,
              state: this.i18n.t(STATE[o.state]!.key),
            })),
        ].sort((a, b) => a.start.localeCompare(b.start)),
      }))
      .filter((d) => !d.weekend || d.slots.length > 0);
  });
  private slot(l: DayLesson, w: SpecialWeek) {
    const coaching = l.kind === DayLessonKind.DAY_LESSON_KIND_COACHING;
    const offering = w.offerings.find((o) => o.id === l.lessonId);
    return {
      id: l.lessonId,
      start: l.startsAt,
      time: l.startsAt ? hours(l) : '',
      kind: coaching ? 'coaching' : null,
      title: coaching ? this.i18n.t('special.coaching') : l.title,
      place: coaching ? l.title : offering ? placeText(offering) : l.roomName,
      link:
        !this.team() || l.kind !== DayLessonKind.DAY_LESSON_KIND_UNSPECIFIED
          ? []
          : l.special
            ? ['/modules/special', w.id]
            : ['/modules/offering', l.lessonId],
      off: l.state !== DayLessonState.DAY_LESSON_STATE_HELD,
      state: this.what(l) || (offering ? this.i18n.t('special.state.confirmed') : ''),
    };
  }
  /** What is not as usual with something of a day, in words. */
  protected readonly what = (l: DayLesson): string =>
    l.state === DayLessonState.DAY_LESSON_STATE_DROPPED
      ? this.i18n.t('special.clash.dropped')
      : l.state === DayLessonState.DAY_LESSON_STATE_AWAY
        ? this.i18n.t('special.day.away')
        : l.substituteName
          ? this.i18n.t('special.clash.by', { name: l.substituteName })
          : '';
  protected readonly changes = computed(() =>
    this.choice.changes().map((l) => ({
      key: `${iso(l.date)}/${l.lessonId}`,
      when: `${l.date ? shortDay(l.date, this.i18n.locale()) : ''} · ${hours(l)}`,
      title: l.title,
      what: this.what(l),
    })),
  );
  protected readonly window = computed(() => {
    const w = this.shown();
    return w
      ? this.i18n.t('special.window', { from: momentText(w.windowOpens), until: momentText(w.windowCloses) })
      : '';
  });
  protected readonly look = (o: SpecialOffering) => STATE[o.state];
  protected readonly span = (w: SpecialWeek) => spanText(w.firstDay, w.lastDay);
  protected readonly when = (o: SpecialOffering) =>
    `${offeringDays(o.fields, this.i18n.locale())} · ${hours(o.fields)}`;
  protected readonly place = placeText;

  constructor() {
    loadStyles(specialCss).catch((error) => console.warn('the sheet of the special days did not load', error));
    effect(() => {
      this.api.changes();
      this.epochId();
      this.studentId();
      untracked(() => void this.loads.run());
    });
  }

  private readonly loads = new SingleFlight(() => this.read());

  private async read(): Promise<void> {
    const [epochId, studentId] = [this.epochId(), this.studentId()];
    const of = `${epochId}/${studentId}`;
    if (this.of !== of) {
      this.weeks.set([]);
      this.choice.changes.set([]);
      this.said.set('');
    }
    try {
      const { weeks, changes } = await this.api.weeks(epochId, studentId);
      if (epochId !== this.epochId() || studentId !== this.studentId()) return;
      this.weeks.set(weeks);
      this.choice.changes.set(changes);
      const today = iso(this.session.me()?.today);
      const now = weeks.find((w) => iso(w.firstDay) <= today && today <= iso(w.lastDay));
      this.choice.today.set(!!now);
      // The first look opens on the special day that holds today; one that is gone leaves the usual week.
      if (this.of !== of) this.choice.shown.set(now?.id ?? '');
      else if (!weeks.some((w) => w.id === this.choice.shown())) this.choice.shown.set('');
      this.of = of;
      this.failed.set(false);
    } catch (error) {
      console.warn('the special days did not load', error);
      this.failed.set(true);
    }
    if (epochId === this.epochId() && studentId === this.studentId()) this.choice.known.set(true);
  }

  protected pick(id: string): void {
    this.said.set('');
    this.choice.shown.set(id);
  }

  protected async enrol(o: SpecialOffering, enrolled: boolean): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.said.set('');
    try {
      await this.api.enrol(o.id, this.studentId(), enrolled);
    } catch (error) {
      this.said.set(errorText(this.i18n, error));
    } finally {
      await this.loads.run();
      this.busy.set(false);
    }
  }
}

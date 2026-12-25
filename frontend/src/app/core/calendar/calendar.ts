import {
  ApplicationRef,
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  ElementRef,
  EnvironmentInjector,
  Injector,
  afterNextRender,
  computed,
  createComponent,
  inject,
  input,
  linkedSignal,
  output,
} from '@angular/core';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { I18n } from '../i18n/i18n';
import { value } from '../people/labels';
import { calendarDictionary } from './calendar.i18n';
import { before, plusDays, plusMonths, readField, sameDay, weekday, weeksOf, writeField } from './days';

/** How many years before and after today the calendar offers: a birth date and the school years to come. */
const [BEFORE, AFTER] = [100, 10];

/**
 * The calendar of a date field (issue 521, UJ-17.S181): one month to click, with the days of the arrow keys, *Bild auf* and *Bild ab* for the months, Enter
 * to take a day and Escape to go back to the field. Today is the day of the school (WhoAmI), never the clock of the device.
 */
@Component({
  selector: 'sk-calendar',
  template: `
    <div class="sk-calendar-head">
      <button type="button" [attr.aria-label]="i18n.t('calendar.back')" (click)="turn(-1)" data-e2e="calendar.back">
        ‹
      </button>
      <select
        [attr.aria-label]="i18n.t('calendar.month')"
        (change)="show({ month: +value($event) })"
        data-e2e="calendar.month"
      >
        @for (name of months(); track $index) {
          <option [value]="$index + 1" [selected]="$index + 1 === at().month">{{ name }}</option>
        }
      </select>
      <select
        [attr.aria-label]="i18n.t('calendar.year')"
        (change)="show({ year: +value($event) })"
        data-e2e="calendar.year"
      >
        @for (year of years(); track year) {
          <option [value]="year" [selected]="year === at().year">{{ year }}</option>
        }
      </select>
      <button type="button" [attr.aria-label]="i18n.t('calendar.next')" (click)="turn(1)" data-e2e="calendar.next">
        ›
      </button>
    </div>
    <table role="grid" [attr.aria-label]="title()">
      <thead>
        <tr>
          @for (d of weekdays(); track $index) {
            <th scope="col">
              <span aria-hidden="true">{{ d.short }}</span><span class="sk-vh">{{ d.long }}</span>
            </th>
          }
        </tr>
      </thead>
      <tbody>
        @for (week of weeks(); track $index) {
          <tr>
            @for (d of week; track $index) {
              <td role="gridcell" [attr.aria-selected]="same(d, chosen())">
                <button
                  type="button"
                  [attr.tabindex]="same(d, at()) ? 0 : -1"
                  [attr.aria-label]="full(d)"
                  [attr.aria-current]="same(d, today()) ? 'date' : null"
                  [class.sk-calendar-other]="d.month !== at().month"
                  [disabled]="off(d)"
                  (click)="picked.emit(d)"
                  data-e2e="calendar.day"
                >
                  {{ d.day }}
                </button>
              </td>
            }
          </tr>
        }
      </tbody>
    </table>
    <button
      type="button"
      class="sk-calendar-today"
      [disabled]="off(today())"
      (click)="picked.emit(today())"
      data-e2e="calendar.today"
    >
      {{ i18n.t('calendar.today') }}
    </button>
  `,
  host: {
    class: 'sk-calendar',
    role: 'dialog',
    '[attr.aria-label]': "i18n.t('calendar.title')",
    'data-e2e': 'calendar',
    '(keydown)': 'key($event)',
  },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Calendar {
  protected readonly i18n = inject(I18n);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  readonly today = input.required<LocalDate>();
  /** The day of the field, none while it holds no date. */
  readonly chosen = input<LocalDate>();
  /** The first and the last day the field takes, none for no limit. */
  readonly min = input<LocalDate>();
  readonly max = input<LocalDate>();
  readonly picked = output<LocalDate>();
  protected readonly value = value;
  protected readonly same = sameDay;
  /** The day the keys move from; its month is the one that shows. */
  protected readonly at = linkedSignal(() => this.within(this.chosen() ?? this.today()));
  protected readonly weeks = computed(() => weeksOf(this.at()));
  protected readonly years = computed(() => {
    const [first, last] = [this.today().year - BEFORE, this.today().year + AFTER];
    const all = Array.from({ length: last - first + 1 }, (_, i) => first + i);
    const years = all.includes(this.at().year) ? all : [...all, this.at().year].sort((a, b) => a - b);
    return years.filter((y) => y >= (this.min()?.year ?? y) && y <= (this.max()?.year ?? y));
  });
  protected readonly months = computed(() =>
    Array.from({ length: 12 }, (_, i) => this.format({ month: 'long' }, { year: 2024, month: i + 1, day: 1 })),
  );
  /** 1 January 2024 was a Monday. */
  protected readonly weekdays = computed(() =>
    Array.from({ length: 7 }, (_, i) => {
      const d = { year: 2024, month: 1, day: i + 1 };
      return { short: this.format({ weekday: 'short' }, d).slice(0, 2), long: this.format({ weekday: 'long' }, d) };
    }),
  );
  protected readonly title = computed(() => this.format({ month: 'long', year: 'numeric' }, this.at()));

  private format(options: Intl.DateTimeFormatOptions, d: LocalDate): string {
    return new Intl.DateTimeFormat(this.i18n.locale(), { ...options, timeZone: 'UTC' }).format(
      Date.UTC(d.year, d.month - 1, d.day),
    );
  }

  protected full(d: LocalDate): string {
    return this.format({ weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }, d);
  }

  protected off(d: LocalDate): boolean {
    return !sameDay(d, this.within(d));
  }

  /** The day, or the nearest one the field takes. */
  private within(d: LocalDate): LocalDate {
    const [min, max] = [this.min(), this.max()];
    if (min && before(d, min)) return min;
    return max && before(max, d) ? max : d;
  }

  protected turn(months: number): void {
    this.at.update((d) => this.within(plusMonths(d, months)));
  }

  protected show(change: Partial<LocalDate>): void {
    this.at.update((d) => this.within(plusMonths({ ...d, ...change, day: 1 }, 0)));
  }

  protected key(event: KeyboardEvent): void {
    if (!(event.target as Element).closest('td')) return; // the choices above have keys of their own
    const d = this.at();
    if (event.key === 'Enter' || event.key === ' ') {
      // The day the keys stand on, also when the focus has not followed yet.
      event.preventDefault();
      return this.picked.emit(d);
    }
    const moves: Record<string, () => LocalDate> = {
      ArrowLeft: () => plusDays(d, -1),
      ArrowRight: () => plusDays(d, 1),
      ArrowUp: () => plusDays(d, -7),
      ArrowDown: () => plusDays(d, 7),
      Home: () => plusDays(d, -weekday(d)),
      End: () => plusDays(d, 6 - weekday(d)),
      PageUp: () => plusMonths(d, -1),
      PageDown: () => plusMonths(d, 1),
    };
    const move = moves[event.key];
    if (!move) return;
    event.preventDefault();
    this.at.set(this.within(move()));
    this.focus();
  }

  /** Puts the focus on the day the keys move from. */
  focus(): void {
    afterNextRender(() => this.host.querySelector<HTMLElement>('td button[tabindex="0"]')?.focus(), {
      injector: this.injector,
    });
  }
}

/** An open calendar: `focus` takes the keys to it, `close` removes it. */
export interface OpenCalendar {
  readonly element: HTMLElement;
  focus(): void;
  close(): void;
}

/** Opens the calendar under a date field; a day that is taken stands in the field as if she had typed it. */
export async function openCalendar(
  field: HTMLInputElement,
  today: LocalDate,
  injector: Injector,
  byTouch: boolean,
  gone: () => void,
): Promise<OpenCalendar> {
  await injector.get(I18n).register('calendar', calendarDictionary);
  const app = injector.get(ApplicationRef);
  const document = injector.get(DOCUMENT);
  const calendar = createComponent(Calendar, {
    environmentInjector: injector.get(EnvironmentInjector),
    elementInjector: injector,
  });
  const element: HTMLElement = calendar.location.nativeElement;
  calendar.setInput('today', today);
  calendar.setInput('min', readField(field.min));
  calendar.setInput('max', readField(field.max));
  calendar.setInput('chosen', readField(field.value));
  app.attachView(calendar.hostView);
  (field.closest('dialog') ?? document.body).append(element);
  const place = () => {
    const [box, own] = [field.getBoundingClientRect(), element.getBoundingClientRect()];
    const { clientWidth, clientHeight } = document.documentElement;
    const below = box.bottom + 4 + own.height <= clientHeight || box.top < own.height + 4;
    element.style.top = `${Math.max(4, below ? Math.min(box.bottom + 4, clientHeight - own.height - 4) : box.top - own.height - 4)}px`;
    element.style.left = `${Math.max(8, Math.min(box.left, clientWidth - own.width - 8))}px`;
  };
  const stop = new AbortController();
  const close = () => {
    if (stop.signal.aborted) return;
    stop.abort();
    app.detachView(calendar.hostView);
    calendar.destroy();
    element.remove();
    gone();
  };
  const back = () => {
    close();
    // A focused field opens the keypad of a phone, which whoever chose the day with her finger does not want.
    if (!byTouch) field.focus({ preventScroll: true });
  };
  calendar.instance.picked.subscribe((day) => {
    field.value = writeField(day, field.type === 'date');
    for (const name of ['input', 'change']) field.dispatchEvent(new Event(name, { bubbles: true }));
    back();
  });
  const elsewhere = (target: EventTarget | null) =>
    target instanceof Node && target !== field && !element.contains(target) && !field.labels?.[0]?.contains(target);
  document.addEventListener('pointerdown', (e) => elsewhere(e.target) && close(), {
    capture: true,
    signal: stop.signal,
  });
  document.addEventListener('focusin', (e) => elsewhere(e.target) && close(), { signal: stop.signal });
  document.addEventListener(
    'keydown',
    (e) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      e.stopPropagation(); // the sheet it lies on stays open
      back();
    },
    { capture: true, signal: stop.signal },
  );
  for (const name of ['scroll', 'resize'] as const)
    document.defaultView?.addEventListener(name, place, { capture: true, signal: stop.signal });
  app.tick();
  place();
  return { element, focus: () => calendar.instance.focus(), close };
}

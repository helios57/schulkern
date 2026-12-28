import { ChangeDetectionStrategy, Component, DOCUMENT, computed, inject, input, signal } from '@angular/core';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { ChoreClass, ChorePaper, ChorePeriod } from '../../../gen/schulkern/core/v1/chores';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { numericDate, parseDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { saveFile } from '../save-file';
import { mondayOf } from '../staff/week';
import { ChoresApi } from './chores.api';
import { dayNumber, refusalOf, weekNumber } from './words';

const PAPERS: readonly { readonly id: ChorePaper; readonly key: I18nKey }[] = [
  { id: ChorePaper.CHORE_PAPER_WEEK, key: 'chores.paper.1' },
  { id: ChorePaper.CHORE_PAPER_DAY, key: 'chores.paper.2' },
  { id: ChorePaper.CHORE_PAPER_CHORES, key: 'chores.paper.3' },
];

/** The most weeks of a grid. */
const WEEKS = 6;

/** *Drucken* (UJ-19.S3, S65): the grid of the week, the list of a day or the chores, as a PDF with first names, and up to three empty columns. */
@Component({
  selector: 'sk-chore-print',
  imports: [Button, DateDots, Field, Icon, Input],
  template: `
    <form
      class="sk-card sk-form sk-dl-form"
      novalidate
      (submit)="$event.preventDefault(); print()"
      data-e2e="chores.print"
    >
      <h2 class="sk-h2 sk-m0">{{ i18n.t('chores.view.print') }}</h2>
      <fieldset class="sk-dl-set">
        <legend class="sk-label">{{ i18n.t('chores.paper') }}</legend>
        @for (p of PAPERS; track p.id) {
          <label class="sk-check">
            <input
              type="radio"
              name="chores-paper"
              [checked]="paper() === p.id"
              (change)="paper.set(p.id)"
              [attr.data-e2e]="'chores.paper.' + p.id"
            />
            {{ i18n.t(p.key) }}
          </label>
        }
      </fieldset>
      @if (byWeeks() && paper() !== DAY) {
        <div class="sk-fieldrow">
          <sk-field [label]="i18n.t('chores.firstWeek')">
            <select skInput (change)="first.set(+value($event))" data-e2e="chores.print.first">
              @for (w of options(); track w.at) {
                <option [value]="w.at" [selected]="w.at === from()">{{ w.text }}</option>
              }
            </select>
          </sk-field>
          <sk-field [label]="i18n.t('chores.lastWeek')">
            <select skInput (change)="last.set(+value($event))" data-e2e="chores.print.last">
              @for (w of ends(); track w.at) {
                <option [value]="w.at" [selected]="w.at === to()">{{ w.text }}</option>
              }
            </select>
          </sk-field>
        </div>
      } @else {
        <sk-field
          [label]="i18n.t(paper() === DAY ? 'chores.day' : 'chores.dayOfWeek')"
          [error]="wrong() ? i18n.t('chores.error.day') : ''"
        >
          <input
            skInput
            skDate
            class="sk-num"
            inputmode="numeric"
            autocomplete="off"
            [value]="date()"
            (input)="typed.set(value($event))"
            data-e2e="chores.print.day"
          />
        </sk-field>
      }
      <sk-field [label]="i18n.t('chores.columns')">
        <select skInput (change)="columns.set(+value($event))" data-e2e="chores.columns">
          @for (n of [0, 1, 2, 3]; track n) {
            <option [value]="n" [selected]="n === columns()">{{ n }}</option>
          }
        </select>
      </sk-field>
      <p class="sk-help sk-m0">{{ i18n.t('chores.print.help') }}</p>
      @if (refused(); as why) {
        <p class="sk-error" role="alert" data-e2e="chores.print.refused"><sk-icon name="alert" />{{ i18n.t(why) }}</p>
      }
      <div class="sk-actions">
        <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="chores.pdf">
          <sk-icon name="download" />{{ i18n.t('chores.pdf') }}
        </button>
      </div>
    </form>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChorePrint {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ChoresApi);
  private readonly document = inject(DOCUMENT);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly PAPERS = PAPERS;
  protected readonly DAY = ChorePaper.CHORE_PAPER_DAY;

  readonly list = input.required<ChoreClass>();
  /** The day the page shows. */
  readonly day = input<LocalDate>();
  /** The school weeks, for a list by weeks. */
  readonly weeks = input<readonly LocalDate[]>([]);

  protected readonly paper = signal(ChorePaper.CHORE_PAPER_WEEK);
  protected readonly columns = signal(0);
  protected readonly typed = signal<string | undefined>(undefined);
  protected readonly first = signal<number | undefined>(undefined);
  protected readonly last = signal<number | undefined>(undefined);
  protected readonly busy = signal(false);
  protected readonly tried = signal(false);
  protected readonly refused = signal<I18nKey | ''>('');
  protected readonly byWeeks = computed(() => this.list().rules?.period === ChorePeriod.CHORE_PERIOD_WEEKS);
  protected readonly date = computed(() => this.typed() ?? numericDate(this.day() ?? this.session.me()?.today));
  protected readonly wrong = computed(() => this.tried() && !parseDate(this.date()));

  protected readonly options = computed(() =>
    this.weeks().map((w, at) => ({
      at,
      text: `${this.i18n.t('chores.week', { n: weekNumber(w) })}, ${numericDate(w)}`,
    })),
  );
  /** The week of today, or the next one. */
  private readonly now = computed(() => {
    const today = this.session.me()?.today;
    const at = this.weeks().findIndex((w) => today && dayNumber(w) >= dayNumber(mondayOf(today)));
    return Math.max(at, 0);
  });
  protected readonly from = computed(() => this.first() ?? this.now());
  /** A grid has at most six weeks, counted by the calendar. */
  protected readonly ends = computed(() => {
    const start = this.weeks()[this.from()];
    const days = (d: LocalDate) => Date.UTC(d.year, d.month - 1, d.day) / 86_400_000;
    return this.options().filter(
      (o) => start && o.at >= this.from() && days(this.weeks()[o.at]!) - days(start) < WEEKS * 7,
    );
  });
  protected readonly to = computed(() => {
    const ends = this.ends();
    return ends.find((o) => o.at === this.last())?.at ?? ends[Math.min(3, ends.length - 1)]?.at ?? this.from();
  });

  protected async print(): Promise<void> {
    this.tried.set(true);
    this.refused.set('');
    const day = parseDate(this.date());
    const grid = this.byWeeks() && this.paper() !== this.DAY;
    if ((!grid && !day) || this.busy()) return;
    this.busy.set(true);
    try {
      const file = await this.api.paper(this.list(), {
        paper: this.paper(),
        noteColumns: this.columns(),
        ...(grid ? { firstWeek: this.weeks()[this.from()], lastWeek: this.weeks()[this.to()] } : { day }),
      });
      saveFile(this.document, file);
    } catch (error) {
      console.warn('the chores were not printed', error);
      this.refused.set(refusalOf(error) === 'chores.error.save' ? 'chores.error.print' : refusalOf(error));
    } finally {
      this.busy.set(false);
    }
  }
}

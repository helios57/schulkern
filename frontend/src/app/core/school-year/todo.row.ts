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
import type { YearPreparation } from '../../../gen/schulkern/core/v1/school_year';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { numericDate } from '../people/labels';
import { OfficeTodos } from '../people/office-todos';
import { SchoolYearApi } from './school-year.api';
import { schoolYearDictionary } from './school-year.i18n';

/** *Schuljahr 2027/28 freigeben* under *Braucht Aufmerksamkeit* (board Dashboard, slice 11A.2c; UJ-07.S24): how much is still open in the year in preparation. Nothing while nothing is. */
@Component({
  selector: 'sk-year-todo',
  imports: [Icon, RouterLink],
  providers: [SchoolYearApi],
  template: `
    @if (shown(); as y) {
      <a class="sk-row sk-db-row" routerLink="/school-year" data-e2e="people.dashboard.year">
        <sk-icon name="clock" />
        <span class="sk-grow sk-min0">
          <span class="sk-strong sk-block" data-e2e="people.dashboard.year.title">{{
            i18n.t('schoolyear.todo.title', { year: y.name })
          }}</span>
          <span class="sk-xs sk-muted sk-block" data-e2e="people.dashboard.year.hint">{{
            i18n.t(y.open.length === 1 ? 'schoolyear.todo.hint.one' : 'schoolyear.todo.hint', {
              n: y.open.length,
              day: day(y.firstDay),
            })
          }}</span>
        </span>
        <span class="sk-live" role="img" [attr.aria-label]="i18n.t('people.live')"></span>
        <sk-icon name="chevron" />
      </a>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearTodo {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchoolYearApi);
  private readonly todos = inject(OfficeTodos);
  protected readonly day = numericDate;
  private readonly texts = cardTexts(['schoolyear', schoolYearDictionary]);
  private readonly year = signal<YearPreparation | undefined>(undefined);
  protected readonly shown = computed(() => (this.texts() && this.year()?.open.length ? this.year() : undefined));

  constructor() {
    inject(DestroyRef).onDestroy(() => this.todos.set('schoolyear', 0));
    let latest = 0;
    effect(() => {
      this.api.changes();
      const call = ++latest;
      untracked(() =>
        this.api.preparation().then(
          (year) => {
            if (call !== latest) return;
            this.year.set(year);
            this.todos.set('schoolyear', year?.open.length ?? 0);
          },
          (error: unknown) => console.warn('the year in preparation did not load', error),
        ),
      );
    });
  }
}

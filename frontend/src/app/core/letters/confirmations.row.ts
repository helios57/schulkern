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
import { ListConfirmationsResponse, SendingState } from '../../../gen/schulkern/core/v1/communes';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { OfficeTodos } from '../people/office-todos';
import { CommunesApi } from './communes.api';
import { communesDictionary } from './communes.i18n';
import { hintText, isHint } from './confirmation-text';

/** The confirmations for the communes under *Braucht Aufmerksamkeit* (board Dashboard; slice 9B.50; UJ-19.S55 to S57): the children who came or leave, those of the school year, and what did
 * not go out. Nothing while nothing waits. */
@Component({
  selector: 'sk-confirmations-row',
  imports: [Icon, RouterLink],
  providers: [CommunesApi],
  template: `
    @if (ready()) {
      @for (row of rows(); track row.id) {
        <a class="sk-row sk-db-row" routerLink="/letters/confirmations" [attr.data-e2e]="row.id">
          <sk-icon [name]="row.failed ? 'alert' : 'mail'" [class.sk-db-warn]="row.failed" />
          <span class="sk-grow sk-min0 sk-strong sk-wrap-anywhere">{{ row.text }}</span>
          <span class="sk-live" role="img" [attr.aria-label]="i18n.t('people.live')"></span>
          <sk-icon name="chevron" />
        </a>
      }
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ConfirmationsRow {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CommunesApi);
  private readonly todos = inject(OfficeTodos);
  protected readonly ready = cardTexts(['communes', communesDictionary]);
  private readonly data = signal<ListConfirmationsResponse | undefined>(undefined);
  protected readonly rows = computed(() => {
    const groups = this.data()?.communes ?? [];
    // What somebody else of the office has to do about the reader's own child is no work of hers.
    const due = groups.flatMap((g) => g.due).filter((c) => !c.own);
    const hints = due.filter(isHint);
    const yearly = due.length - hints.length;
    const failed = groups.filter((g) => g.sendings.some((s) => s.state === SendingState.SENDING_STATE_FAILED));
    const rows: { id: string; text: string; failed?: boolean }[] = failed.map((g) => ({
      id: 'people.dashboard.confirmations.failed',
      text: this.i18n.t('communes.todo.failed', { commune: g.name }),
      failed: true,
    }));
    if (hints.length > 0)
      rows.push({
        id: 'people.dashboard.confirmations.hint',
        text:
          hints.length === 1 ? hintText(this.i18n, hints[0]!) : this.i18n.t('communes.todo.hints', { n: hints.length }),
      });
    if (yearly > 0)
      rows.push({
        id: 'people.dashboard.confirmations.due',
        text: this.i18n.t(yearly === 1 ? 'communes.todo.due.one' : 'communes.todo.due.other', { n: yearly }),
      });
    return rows;
  });

  constructor() {
    inject(DestroyRef).onDestroy(() => this.todos.set('confirmations', 0));
    effect(() => this.todos.set('confirmations', this.rows().length));
    let latest = 0;
    effect(() => {
      this.api.changed();
      const call = ++latest;
      untracked(() =>
        this.api.confirmations().then(
          (data) => {
            if (call === latest) this.data.set(data);
          },
          (error: unknown) => console.warn('the confirmations for the communes did not load', error),
        ),
      );
    });
  }
}

import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ChoreStudent } from '../../../gen/schulkern/core/v1/chores';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { newestOf } from '../rpc/live-api';
import { SessionStore } from '../rpc/session.store';
import { DailyTabs } from '../shell/daily-tabs';
import { ChoresApi } from './chores.api';
import { whenText } from './words';

/**
 * *Ämtli* of a family (UJ-19.S1, S3, S65): a student's own, and for guardians those of the children whose level shows them, without anything that is counted
 * or skipped. What is not over comes first; for a list by weeks the checks stand with it.
 */
@Component({
  selector: 'sk-my-chores-page',
  imports: [Button, DailyTabs, Icon],
  template: `
    <header class="sk-pagehead">
      <h1 class="sk-h1">{{ i18n.t('chores.title') }}</h1>
    </header>
    <sk-daily-tabs current="ownChores" />
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="chores.failed">
        <sk-icon name="alert" />{{ i18n.t('chores.error.load') }}
      </p>
      <button skButton class="sk-self-start" (click)="load()">{{ i18n.t('chores.retry') }}</button>
    }
    @for (s of students(); track s.id) {
      <section class="sk-card sk-vstack" [attr.aria-label]="s.name" data-e2e="chores.mine">
        <h2 class="sk-h2 sk-m0">{{ s.name }}</h2>
        <ul class="sk-list" [attr.aria-label]="s.name">
          @for (a of s.chores; track a.id) {
            <li data-e2e="chores.mine.item">
              <span class="sk-list-main">
                <span class="sk-list-title">{{ a.name }}</span>
                <span>{{ a.when }}</span>
                @if (a.note) {
                  <span class="sk-list-meta">{{ a.note }}</span>
                }
                @if (a.checks) {
                  <span class="sk-list-meta">{{ a.checks }}</span>
                }
              </span>
            </li>
          } @empty {
            <li class="sk-muted">{{ i18n.t('chores.mine.none') }}</li>
          }
        </ul>
      </section>
    } @empty {
      @if (loaded()) {
        <div class="sk-card sk-empty" data-e2e="chores.mine.none">{{ i18n.t('chores.mine.none') }}</div>
      }
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MyChoresPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ChoresApi);
  private readonly session = inject(SessionStore);
  private readonly answer = signal<readonly ChoreStudent[] | undefined>(undefined);
  protected readonly loaded = computed(() => this.answer() !== undefined);
  protected readonly failed = signal(false);

  protected readonly students = computed(() =>
    (this.answer() ?? []).map((s) => ({
      id: s.studentId,
      name: s.firstName,
      chores: s.assignments.map((a) => ({
        id: a.id,
        name: a.choreName,
        note: a.note,
        when: whenText(this.i18n, a),
        checks: a.checks.length
          ? this.i18n.t('chores.mine.checks', {
              done: a.checks.filter((c) => c.done).length,
              not: a.checks.filter((c) => !c.done).length,
            })
          : '',
      })),
    })),
  );

  constructor() {
    effect(() => {
      this.api.changes();
      this.session.view();
      untracked(() => void this.load());
    });
  }

  private readonly loads = newestOf();
  protected async load(): Promise<void> {
    const newest = this.loads();
    try {
      const answer = await this.api.mine();
      if (!newest()) return;
      this.answer.set(answer);
      this.failed.set(false);
    } catch (error) {
      console.warn('the chores did not load', error);
      if (newest()) this.failed.set(true);
    }
  }
}

import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { FamilyFormChangesOf } from '../../../gen/schulkern/core/v1/family_form';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { PeopleSearch } from '../lists/people-search';
import { PeopleTabs } from '../lists/people-tabs';
import { ListSearch } from '../lists/search';
import { zurichDay } from '../people/labels';
import { FormApi } from './form.api';

/** *Formulare* of the office (board FormChanges; slice 9B.18; UJ-17.S162): the children whose families asked for changes, the oldest first. Never what they say. Live. */
@Component({
  selector: 'sk-form-change-list',
  imports: [Button, Icon, PeopleSearch, PeopleTabs, RouterLink],
  template: `
    <header class="sk-pagehead">
      <h1 class="sk-h1">{{ i18n.t('form.office.title') }}</h1>
      <a skButton routerLink="/family-form/check" data-e2e="changes.check"
        ><sk-icon name="clock" />{{ i18n.t('form.check.title') }}</a
      >
    </header>
    <sk-people-tabs />
    <p class="sk-m0">{{ i18n.t('form.office.lead') }}</p>
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="changes.failed">{{ i18n.t('form.failed') }}</p>
    }
    @if (children(); as all) {
      @if (all.length > 0) {
        <sk-people-search [search]="search" [shown]="rows().length" [of]="all.length" />
      }
      <ul class="sk-ff-list" data-e2e="changes">
        @for (r of rows(); track r.id) {
          <li>
            <a class="sk-row" [routerLink]="['/family-form/changes', r.id]" data-e2e="changes.child">
              <span class="sk-grow sk-min0">
                <span class="sk-strong sk-block">{{ r.name }}</span>
                <span class="sk-xs sk-muted sk-num sk-block">{{ r.meta }}</span>
              </span>
              <sk-icon name="chevron" />
            </a>
          </li>
        }
        @if (all.length === 0) {
          <li class="sk-empty" data-e2e="changes.none">{{ i18n.t('form.office.none') }}</li>
        }
      </ul>
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FormChangeListPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(FormApi);
  protected readonly search = new ListSearch();
  protected readonly children = signal<readonly FamilyFormChangesOf[] | undefined>(undefined);
  protected readonly failed = signal(false);
  private latest = 0;

  protected readonly rows = computed(() =>
    this.search
      .find(this.children() ?? [], (c) => [c.name, c.className])
      .map((c) => ({
        id: c.studentId,
        name: c.name,
        meta: [
          c.className,
          this.i18n.t(c.changes === 1 ? 'form.office.one' : 'form.office.many', { count: c.changes }),
          this.i18n.t('form.office.since', { date: zurichDay(c.since) }),
        ]
          .filter(Boolean)
          .join(' · '),
      })),
  );

  constructor() {
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const children = await this.api.waiting();
      if (mine !== this.latest) return;
      this.children.set(children);
      this.failed.set(false);
    } catch (error) {
      console.warn('the changes of the families did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }
}

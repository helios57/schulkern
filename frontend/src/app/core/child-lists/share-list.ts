import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { ChildListPerson } from '../../../gen/schulkern/core/v1/child_lists';
import { Button } from '../../ui/button';
import { I18n } from '../i18n/i18n';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { ChildListsApi } from './child-lists.api';
import { problemOf } from './problems';

/** With whom of the team an own list is shared (board ChildListRequest; slice 9B.22; UJ-17.S214): they open, print and fill it in, each with her own rights. */
@Component({
  selector: 'sk-share-list',
  imports: [Button, PeopleSearch],
  template: `
    <details class="sk-ol-filter" data-e2e="childlists.share">
      <summary>
        {{ i18n.t('childlists.share') }}
        @if (holding().length > 0) {
          ({{ holding().length }})
        }
      </summary>
      <div class="sk-vstack">
        <p class="sk-help sk-m0">{{ i18n.t('childlists.share.help') }}</p>
        <sk-people-search
          by="adults"
          name="childlists.share.search"
          [search]="search"
          [shown]="shown().length"
          [of]="people().length"
        />
        <div class="sk-ol-answers" role="group" [attr.aria-label]="i18n.t('childlists.share')">
          @for (p of shown(); track p.userId) {
            <label class="sk-check"
              ><input
                type="checkbox"
                [checked]="picked().includes(p.userId)"
                (change)="toggle(p.userId)"
                data-e2e="childlists.share.person"
              /><span class="sk-wrap-anywhere">{{ p.name }}</span></label
            >
          }
        </div>
        @if (problem()) {
          <p class="sk-error sk-m0" role="alert">{{ problem() }}</p>
        }
        <button
          skButton
          class="sk-self-start"
          [disabled]="busy() || !changed()"
          (click)="save()"
          data-e2e="childlists.share.save"
        >
          {{ i18n.t('childlists.share.save') }}
        </button>
      </div>
    </details>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ShareList {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ChildListsApi);
  readonly listId = input.required<string>();
  readonly people = input.required<readonly ChildListPerson[]>();
  readonly sharedWith = input.required<readonly string[]>();
  protected readonly search = new ListSearch();
  protected readonly shown = computed(() => this.search.find(this.people(), (p) => [p.name]));
  /** What was ticked since; undefined for what holds. */
  private readonly ticked = signal<readonly string[] | undefined>(undefined);
  /** Who has it and is still in the team: whoever left falls out by herself. */
  protected readonly holding = computed(() => {
    const team = new Set(this.people().map((p) => p.userId));
    return this.sharedWith().filter((id) => team.has(id));
  });
  protected readonly picked = computed(() => this.ticked() ?? this.holding());
  protected readonly changed = computed(() => [...this.picked()].sort().join() !== [...this.holding()].sort().join());
  protected readonly busy = signal(false);
  protected readonly problem = signal('');

  protected toggle(id: string): void {
    const now = this.picked();
    this.ticked.set(now.includes(id) ? now.filter((x) => x !== id) : [...now, id]);
  }

  protected async save(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set('');
    try {
      await this.api.share(this.listId(), this.picked());
    } catch (error) {
      console.warn('the list was not shared', error);
      this.problem.set(this.i18n.t(problemOf(error)));
    } finally {
      this.busy.set(false);
    }
  }
}

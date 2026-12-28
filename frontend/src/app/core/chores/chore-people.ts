import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { ChoreClass, ChorePupil, GetChorePlanResponse } from '../../../gen/schulkern/core/v1/chores';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import { I18n } from '../i18n/i18n';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import type { Act } from './chore-plan';
import { listOf } from './chores.api';
import { choreLine, dayNumber, listed, weekdayName } from './words';

/** What a select says for a child who has no chore in the epoch, on purpose. */
const NONE = '-';

/**
 * The distribution of an epoch (UJ-19.S60): for each child one chore or *Kein Ämtli*, saved at once, with the chore of the epoch before; and for each chore who
 * has it, how many are missing or too many and on which weekday nobody of it is there. It hints and never blocks.
 */
@Component({
  selector: 'sk-chore-people',
  imports: [Chip, Field, Icon, Input, PeopleSearch, SavedChoice],
  template: `
    @if (plan().terms.length > 0) {
      <div class="sk-place-filter">
        <sk-field class="sk-place-pick" [label]="i18n.t('chores.term.label')">
          <select skInput (change)="term.emit(value($event))" data-e2e="chores.term">
            @for (t of plan().terms; track t.id) {
              <option [value]="t.id" [selected]="t.id === plan().termId">
                {{ i18n.t('chores.term', { n: t.number }) }}
              </option>
            }
          </select>
        </sk-field>
      </div>
    } @else {
      <div class="sk-card sk-empty" data-e2e="chores.noTerms">{{ i18n.t('chores.noTerms') }}</div>
    }
    @if (plan().chores.length === 0) {
      <div class="sk-card sk-empty" data-e2e="chores.none">{{ i18n.t('chores.none') }}</div>
    } @else if (plan().termId) {
      <h2 class="sk-h2 sk-m0">{{ i18n.t('chores.overview') }}</h2>
      <ul class="sk-ch-list" [attr.aria-label]="i18n.t('chores.overview')">
        @for (x of overview(); track x.chore.id) {
          <li class="sk-card" data-e2e="chores.overview">
            <div class="sk-ch-head">
              <h3 class="sk-h3 sk-m0 sk-grow">{{ x.chore.name }}</h3>
              @if (x.missing) {
                <span skChip tone="warn" data-e2e="chores.missing"> <sk-icon name="alert" />{{ x.missing }} </span>
              }
            </div>
            @if (x.line) {
              <span class="sk-list-meta">{{ x.line }}</span>
            }
            <p class="sk-m0">{{ x.names || i18n.t(plan().ownLeftOut ? 'chores.nobodySeen' : 'chores.nobody') }}</p>
            @if (x.uncovered) {
              <p class="sk-notice-line sk-m0" data-e2e="chores.uncovered">
                <sk-icon name="alert" /><span>{{ i18n.t('chores.uncovered', { days: x.uncovered }) }}</span>
              </p>
            }
          </li>
        }
      </ul>
      <h2 class="sk-h2 sk-m0">{{ i18n.t('chores.view.people') }}</h2>
      <p class="sk-help sk-m0" data-e2e="chores.open">
        {{ i18n.t(plan().ownLeftOut ? 'chores.openCountOthers' : 'chores.openCount', { n: open() }) }}
      </p>
      <sk-people-search [search]="search" by="names" [shown]="found().length" [of]="plan().pupils.length" />
      <ul class="sk-ch-list" [attr.aria-label]="i18n.t('chores.view.people')">
        @for (p of found(); track p.studentId) {
          <li class="sk-card" data-e2e="chores.person">
            @if (changeable()) {
              <sk-field [label]="p.firstName + ' ' + p.lastName" [help]="before(p)">
                <select
                  skInput
                  [skSaved]="has(p)"
                  #box="skSaved"
                  (change)="box.until(give(p, value($event)))"
                  data-e2e="chores.person.chore"
                >
                  <option value="" disabled>{{ i18n.t('chores.open') }}</option>
                  <option [value]="NONE">{{ i18n.t('chores.noChore') }}</option>
                  @for (c of plan().chores; track c.id) {
                    <option [value]="c.id">{{ c.name }}</option>
                  }
                </select>
              </sk-field>
            } @else {
              <span class="sk-list-title">{{ p.firstName }} {{ p.lastName }}</span>
              <p class="sk-m0">{{ said(p) }}</p>
              @if (before(p); as text) {
                <span class="sk-list-meta">{{ text }}</span>
              }
            }
          </li>
        }
      </ul>
    }
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChorePeople {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly NONE = NONE;

  readonly list = input.required<ChoreClass>();
  readonly plan = input.required<GetChorePlanResponse>();
  readonly act = input.required<Act>();
  readonly term = output<string>();

  protected readonly search = new ListSearch();
  protected readonly found = computed(() => this.search.find(this.plan().pupils, (p) => [p.firstName, p.lastName]));
  /** Of how many of the children on the page nobody has said anything yet. */
  protected readonly open = computed(() => this.plan().pupils.filter((p) => !p.assignmentId).length);
  /** An epoch that is over keeps what it had. */
  protected readonly changeable = computed(() => {
    const term = this.plan().terms.find((t) => t.id === this.plan().termId);
    return this.plan().editable && dayNumber(term?.lastDay) >= dayNumber(this.session.me()?.today);
  });

  protected readonly overview = computed(() =>
    this.plan().chores.map((chore) => {
      const has = this.plan().pupils.filter((p) => p.choreId === chore.id);
      const less = chore.missing;
      const missing = !less
        ? ''
        : less > 0
          ? this.i18n.t('chores.missing', { n: less })
          : this.i18n.t('chores.tooMany', { n: -less });
      return {
        chore,
        line: choreLine(this.i18n, chore),
        names: has.map((p) => `${p.firstName} ${p.lastName}`).join(', '),
        missing,
        uncovered: listed(
          this.i18n,
          chore.uncovered.map((d) => weekdayName(this.i18n, d, 'long')),
        ),
      };
    }),
  );

  protected has(p: ChorePupil): string {
    return p.assignmentId ? p.choreId || NONE : '';
  }

  protected said(p: ChorePupil): string {
    if (!p.assignmentId) return this.i18n.t('chores.open');
    if (!p.choreId) return this.i18n.t('chores.noChore');
    return this.plan().chores.find((c) => c.id === p.choreId)?.name ?? this.i18n.t('chores.removed');
  }

  protected before(p: ChorePupil): string {
    return p.previousChore ? this.i18n.t('chores.before', { chore: p.previousChore }) : '';
  }

  protected give(p: ChorePupil, choice: string): Promise<boolean> {
    const about = { studentId: p.studentId, termId: this.plan().termId };
    return this.act()(`epoch ${p.studentId}`, (api) =>
      api.assign(choice === NONE ? { ...listOf(this.list()), ...about } : { ...about, choreId: choice }),
    );
  }
}

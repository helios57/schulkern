import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { YearReportPerson } from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { LearningApi } from './learning.api';

let nextId = 0;

/** Adds or takes out one person of a list of account IDs. */
export type Pick = (userIds: string[]) => string[];

/**
 * People who write (board YearReportTemplate, *Personen*; UJ-02.S80): those who are named, each to be taken out, and a choice of the
 * teachers and care staff to add. A person without an active account or role is marked, to be replaced.
 */
@Component({
  selector: 'sk-yr-people-pick',
  imports: [Button, Icon],
  template: `
    <ul class="sk-yr-people">
      @for (p of people(); track p.userId) {
        <li data-e2e="yr.person">
          <span class="sk-grow sk-min0">
            <span class="sk-strong sk-block" data-e2e="yr.person.name">{{ p.name }}</span>
            <span class="sk-xs sk-muted">{{ role(p) }}</span>
          </span>
          <button
            skButton
            variant="ghost"
            class="sk-btn--icon"
            [attr.aria-label]="i18n.t('learning.people.remove', { name: p.name })"
            (click)="remove(p)"
            data-e2e="yr.person.remove"
          >
            <sk-icon name="close" />
          </button>
        </li>
      } @empty {
        <li class="sk-sm sk-muted">{{ i18n.t('learning.by.nobody') }}</li>
      }
    </ul>
    <label class="sk-label" [attr.for]="id">{{ i18n.t('learning.people.add', { name: name() }) }}</label>
    <select class="sk-input" [id]="id" (change)="add($event)" data-e2e="yr.person.add">
      <option value="" selected>{{ i18n.t('learning.people.choose') }}</option>
      @for (p of others(); track p.userId) {
        <option [value]="p.userId">{{ p.name }} · {{ role(p) }}</option>
      }
    </select>
  `,
  host: { class: 'sk-field' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PeoplePick {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  protected readonly id = `yt-pick-${nextId++}`;

  readonly templateId = input.required<string>();
  readonly people = input.required<readonly YearReportPerson[]>();
  /** What they are chosen for, for the label. */
  readonly name = input.required<string>();
  /** Somebody was added or taken out. */
  readonly picked = output<Pick>();

  private readonly all = signal<readonly YearReportPerson[]>([]);
  protected readonly others = computed(() =>
    this.all().filter((p) => !this.people().some((x) => x.userId === p.userId)),
  );

  constructor() {
    effect(() => {
      const id = this.templateId();
      untracked(() =>
        this.api.people(id).then(
          (r) => this.all.set(r.people),
          (error: unknown) => console.warn('the people did not load', error),
        ),
      );
    });
  }

  protected role(p: YearReportPerson): string {
    if (!p.active) return this.i18n.t('learning.people.gone');
    const role = this.i18n.t(p.teacher ? 'learning.people.teacher' : 'learning.people.care');
    return p.coach ? `${role} · ${this.i18n.t('learning.people.coach')}` : role;
  }

  protected add(event: Event): void {
    const id = value(event);
    (event.target as HTMLSelectElement).value = '';
    if (id) this.picked.emit((ids) => [...ids.filter((x) => x !== id), id]);
  }

  protected remove(p: YearReportPerson): void {
    this.picked.emit((ids) => ids.filter((id) => id !== p.userId));
  }
}

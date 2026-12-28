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
import { SpecialEnrolmentState, SpecialParticipant } from '../../../../gen/schulkern/epochs/v1/special_days';
import { I18n } from '../../../core/i18n/i18n';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { STATE, errorText } from './special';
import { SpecialDaysApi } from './special-days.api';

const PENDING = SpecialEnrolmentState.SPECIAL_ENROLMENT_STATE_PENDING;

/** The children of an offering of a special day and those who can still come (REQ-CUST-ACAD-112): its teacher, the coach and the office enrol them. */
@Component({
  selector: 'sk-special-children',
  imports: [Button, Chip, Icon, PeopleSearch],
  template: `
    @if (said()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="special.children.said"><sk-icon name="alert" />{{ said() }}</p>
    }
    @if (children().length > 0) {
      <sk-people-search [search]="search" [shown]="rows().length" [of]="children().length" />
    }
    <ul class="sk-list">
      @for (c of rows(); track c.studentId) {
        <li class="sk-sp-row" data-e2e="special.child">
          <span class="sk-list-main">
            <span class="sk-list-title" data-e2e="special.child.name">{{ c.name }}</span>
            <span class="sk-list-meta">{{ c.className }}</span>
            @if (c.elsewhere) {
              <span class="sk-list-meta" data-e2e="special.child.elsewhere">{{
                i18n.t('special.children.elsewhere', { title: c.elsewhere })
              }}</span>
            }
          </span>
          @if (look(c); as s) {
            <span skChip [tone]="s.tone" data-e2e="special.child.state"
              ><sk-icon [name]="s.icon" />{{ i18n.t(s.key) }}</span
            >
          }
          @if (c.canChange) {
            @if (!c.state || c.state === pending) {
              <button
                skButton
                [disabled]="busy()"
                [attr.aria-label]="i18n.t('special.children.enrolLabel', { name: c.name })"
                (click)="enrol(c, true)"
                data-e2e="special.child.enrol"
              >
                {{ i18n.t('special.enrol') }}
              </button>
            }
            @if (c.state) {
              <button
                skButton
                variant="ghost"
                [disabled]="busy()"
                [attr.aria-label]="
                  i18n.t(c.state === pending ? 'special.children.declineLabel' : 'special.children.removeLabel', {
                    name: c.name,
                  })
                "
                (click)="enrol(c, false)"
                data-e2e="special.child.remove"
              >
                {{ i18n.t(c.state === pending ? 'special.children.decline' : 'special.children.remove') }}
              </button>
            }
          }
        </li>
      } @empty {
        @if (loaded() && !search.on()) {
          <li class="sk-sm sk-muted">{{ i18n.t('special.children.none') }}</li>
        }
      }
    </ul>
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SpecialChildren {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SpecialDaysApi);
  readonly offeringId = input.required<string>();
  readonly changed = output<void>();
  protected readonly pending = PENDING;
  protected readonly search = new ListSearch();
  protected readonly children = signal<readonly SpecialParticipant[]>([]);
  protected readonly loaded = signal(false);
  protected readonly busy = signal(false);
  protected readonly said = signal('');
  protected readonly rows = computed(() => this.search.find(this.children(), (c) => [c.name, c.className]));
  protected readonly look = (c: SpecialParticipant) => STATE[c.state];

  constructor() {
    effect(() => {
      this.api.changes();
      this.offeringId();
      untracked(() => void this.loads.run());
    });
  }

  private readonly loads = new SingleFlight(async () => {
    const id = this.offeringId();
    try {
      const children = await this.api.participants(id);
      if (id !== this.offeringId()) return;
      this.children.set(children);
      this.loaded.set(true);
    } catch (error) {
      console.warn('the children of an offering did not load', error);
      this.said.set(this.i18n.t('special.failed'));
    }
  });

  protected async enrol(c: SpecialParticipant, enrolled: boolean): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.said.set('');
    try {
      await this.api.enrol(this.offeringId(), c.studentId, enrolled);
      this.changed.emit();
    } catch (error) {
      this.said.set(errorText(this.i18n, error));
    } finally {
      await this.loads.run();
      this.busy.set(false);
    }
  }
}

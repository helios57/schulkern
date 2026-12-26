import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GetAttendanceOverviewResponse } from '../../../gen/schulkern/safety/v1/roll_call';
import { BackLink } from '../../core/back-link';
import { I18n } from '../../core/i18n/i18n';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { numericDate, value } from '../../core/people/labels';
import { newestOf } from '../../core/rpc/live-api';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { RollApi } from './roll.api';

/**
 * How often each child was away or late in the school year (board AttendanceOverview; UJ-09.S10), without a reason: for a teacher her class or her coachees, for
 * the office every class, which also takes the numbers without names as a file.
 */
@Component({
  selector: 'sk-attendance-overview',
  imports: [BackLink, Button, Chip, Field, Icon, Input, PeopleSearch, RouterLink],
  template: `
    <header class="sk-pagehead">
      <div>
        <a
          sk-back
          skButton
          variant="ghost"
          class="sk-btn--flush sk-self-start"
          [type]="null"
          routerLink="/attendance"
          >{{ i18n.t('attendance.title') }}</a
        >
        <h1 class="sk-h1">{{ i18n.t('roll.overview') }}</h1>
        @if (answer(); as a) {
          <p class="sk-sm sk-muted sk-m0" data-e2e="counts.since">
            {{ i18n.t('roll.overview.since', { day: numericDate(a.since!) }) }}
          </p>
        }
      </div>
    </header>
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="counts.failed">
        {{ i18n.t(failed() === 'none' ? 'roll.overview.none' : 'roll.overview.failed') }}
      </p>
    }
    @if (answer(); as a) {
      <div class="sk-place-filter">
        @if (a.classes.length > 1 || classId()) {
          <sk-field class="sk-place-pick" [label]="i18n.t('roll.overview.class')">
            <select skInput (change)="classId.set(value($event))" data-e2e="counts.class">
              <option value="" [selected]="!classId()">{{ i18n.t('roll.overview.all') }}</option>
              @for (c of a.classes; track c.id) {
                <option [value]="c.id" [selected]="c.id === classId()">{{ c.name }}</option>
              }
            </select>
          </sk-field>
        }
      </div>
      <sk-people-search [search]="search" [shown]="rows().length" [of]="a.students.length" />
      <p class="sk-sm sk-m0">{{ i18n.t('roll.overview.often', { n: a.lateCount, weeks: a.lateWeeks }) }}</p>
      <ul class="sk-roll-counts">
        @for (s of rows(); track s.studentId) {
          <li class="sk-card" data-e2e="counts.row">
            <div class="sk-row">
              <span class="sk-grow sk-min0"
                ><strong data-e2e="counts.name">{{ s.name }}</strong
                >&ngsp; <span class="sk-sm sk-muted">{{ s.className }}</span></span
              >
              @if (s.often) {
                <span skChip tone="warn" data-e2e="counts.often"
                  ><sk-icon name="message" />{{ i18n.t('roll.overview.talk') }}</span
                >
              }
            </div>
            <dl class="sk-roll-numbers">
              <div>
                <dt>{{ i18n.t('roll.overview.reported') }}</dt>
                <dd class="sk-num" data-e2e="counts.reported">{{ s.reported }}</dd>
              </div>
              <div>
                <dt>{{ i18n.t('roll.overview.unreported') }}</dt>
                <dd class="sk-num" data-e2e="counts.unreported">{{ s.unreported }}</dd>
              </div>
              <div>
                <dt>{{ i18n.t('roll.overview.late') }}</dt>
                <dd class="sk-num" data-e2e="counts.late">{{ s.late }}</dd>
              </div>
              <div>
                <dt>{{ i18n.t('roll.overview.leave') }}</dt>
                <dd class="sk-num" data-e2e="counts.leave">{{ s.leave }}</dd>
              </div>
            </dl>
          </li>
        }
      </ul>
      <p class="sk-xs sk-muted sk-m0">{{ i18n.t('roll.overview.text') }}</p>
      @if (a.mayExport) {
        <button skButton class="sk-self-start" [disabled]="busy()" (click)="take()" data-e2e="counts.export">
          <sk-icon name="download" />{{ i18n.t('roll.overview.export') }}
        </button>
        @if (notMade()) {
          <p class="sk-error sk-m0" role="alert">{{ i18n.t('roll.overview.export.failed') }}</p>
        }
      }
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AttendanceOverviewPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(RollApi);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly numericDate = numericDate;
  protected readonly search = new ListSearch();
  protected readonly classId = signal('');
  protected readonly answer = signal<GetAttendanceOverviewResponse | undefined>(undefined);
  protected readonly failed = signal<'' | 'none' | 'load'>('');
  protected readonly busy = signal(false);
  protected readonly notMade = signal(false);
  protected readonly rows = computed(() =>
    this.search.find(this.answer()?.students ?? [], (s) => [s.name, s.className]),
  );
  private readonly loads = newestOf();

  constructor() {
    effect(() => {
      this.api.changes();
      const id = this.classId();
      untracked(() => void this.load(id));
    });
  }

  private async load(id: string): Promise<void> {
    const newest = this.loads();
    try {
      const a = await this.api.overview(id);
      if (!newest()) return;
      // The choice of the class stays whole while one is chosen.
      const classes = id ? (this.answer()?.classes ?? a.classes) : a.classes;
      this.answer.set({ ...a, classes });
      this.failed.set('');
    } catch (error) {
      console.warn('the attendance overview did not load', error);
      if (!newest()) return;
      const none = error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED;
      if (none) this.answer.set(undefined);
      this.failed.set(none ? 'none' : 'load');
    }
  }

  protected async take(): Promise<void> {
    this.busy.set(true);
    this.notMade.set(false);
    try {
      saveFile(this.document, await this.api.file());
    } catch (error) {
      console.warn('the file was not made', error);
      this.notMade.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}

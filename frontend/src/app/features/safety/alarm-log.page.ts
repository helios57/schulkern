import { ChangeDetectionStrategy, Component, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import {
  Evacuation,
  EvacuationAnswer,
  EvacuationState,
  GetEvacuationLogResponse,
} from '../../../gen/schulkern/safety/v1/evacuation';
import { BackLink } from '../../core/back-link';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { newestOf } from '../../core/rpc/live-api';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { AlarmApi } from './alarm.api';
import { alarmText, emergency, fullText, missingText, sum } from './assembly-text';

const SAID: Readonly<Record<number, I18nKey>> = {
  [EvacuationState.EVACUATION_STATE_PRESENT]: 'alarm.log.there',
  [EvacuationState.EVACUATION_STATE_MISSING]: 'alarm.log.missing',
  [EvacuationState.EVACUATION_STATE_NOT_HERE]: 'alarm.log.notHere',
  [EvacuationState.EVACUATION_STATE_OPEN]: 'alarm.log.back',
};
const ANSWERS: Readonly<Record<number, I18nKey>> = {
  [EvacuationAnswer.EVACUATION_ANSWER_HOME]: 'alarm.answer.home',
  [EvacuationAnswer.EVACUATION_ANSWER_NOT_YET]: 'alarm.answer.notYet',
  [EvacuationAnswer.EVACUATION_ANSWER_FOUND]: 'alarm.answer.found',
  [EvacuationAnswer.EVACUATION_ANSWER_CASE]: 'alarm.answer.case',
};

/** "12.01.2027, 14:05 bis 14:21". */
function times(i18n: I18n, e: Evacuation): string {
  const when = e.end ? i18n.t('alarm.ended.times', { from: e.since, until: e.end.clock }) : e.since;
  return `${numericDate(e.day)}, ${when}`;
}

/** Every alarm and drill of the school, the newest first (board AssemblyPoint, *Protokolle*; UJ-09.S86): the office's. */
@Component({
  selector: 'sk-alarm-logs-page',
  imports: [BackLink, Button, Chip, RouterLink],
  template: `
    <header class="sk-pagehead">
      <div>
        <a sk-back skButton variant="ghost" class="sk-btn--flush" [type]="null" routerLink="/attendance">{{
          i18n.t('attendance.title')
        }}</a>
        <h1 class="sk-h1">{{ i18n.t('alarm.logs') }}</h1>
      </div>
    </header>
    @if (failed()) {
      <p class="sk-error" role="alert">{{ i18n.t('attendance.failed') }}</p>
    }
    @if (rows(); as list) {
      <ul class="sk-list" [attr.aria-label]="i18n.t('alarm.logs')">
        @for (e of list; track e.id) {
          <li data-e2e="alarm.logs.row">
            <span class="sk-list-main">
              <span class="sk-list-title">{{ text(e) }}</span>
              <span class="sk-list-meta">{{ when(e) }}</span>
            </span>
            @if (!e.end) {
              <span skChip tone="danger">{{ i18n.t('alarm.logs.runs') }}</span>
            } @else if (e.end.missing) {
              <span skChip [tone]="n(e) > 0 || e.end.notEnded ? 'danger' : 'ok'">{{ result(e) }}</span>
            }
            <a
              skButton
              variant="ghost"
              [type]="null"
              [routerLink]="['/attendance/alarms', e.id]"
              [attr.aria-label]="i18n.t('alarm.logs.open.label', { alarm: text(e), when: when(e) })"
              data-e2e="alarm.logs.open"
              >{{ i18n.t('alarm.logs.open') }}</a
            >
          </li>
        } @empty {
          <li class="sk-empty" data-e2e="alarm.logs.none">{{ i18n.t('alarm.logs.none') }}</li>
        }
      </ul>
      @if (more()) {
        <button skButton class="sk-self-start" (click)="load(list.at(-1)!.id)" data-e2e="alarm.logs.more">
          {{ i18n.t('alarm.logs.more') }}
        </button>
      }
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AlarmLogsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AlarmApi);
  protected readonly rows = signal<readonly Evacuation[] | undefined>(undefined);
  protected readonly more = signal(false);
  protected readonly failed = signal(false);
  private readonly loads = newestOf();

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load(''));
    });
  }

  protected async load(before: string): Promise<void> {
    const newest = this.loads();
    try {
      const { evacuations, more } = await this.api.past(before);
      if (!newest()) return;
      this.rows.update((list) => (before ? [...(list ?? []), ...evacuations] : evacuations));
      this.more.set(more);
      this.failed.set(false);
    } catch (error) {
      console.warn('the alarms did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  protected readonly text = (e: Evacuation) => alarmText(this.i18n, e);
  protected readonly when = (e: Evacuation) => times(this.i18n, e);
  protected readonly n = (e: Evacuation) => sum(e.end?.missing);
  protected result(e: Evacuation): string {
    const n = e.end!.missing!;
    if (e.end!.notEnded) return this.i18n.t('alarm.logs.notEnded');
    return sum(n) > 0 ? missingText(this.i18n, n) : this.i18n.t('alarm.allThere');
  }
}

/** Who did what in an alarm (board AssemblyPoint, *Protokoll*; UJ-09.S84, S86). */
@Component({
  selector: 'sk-alarm-log-page',
  imports: [BackLink, Button, RouterLink],
  templateUrl: './alarm-log.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AlarmLogPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AlarmApi);
  protected readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    requireSync: true,
  });
  protected readonly log = signal<GetEvacuationLogResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  private readonly loads = newestOf();

  constructor() {
    effect(() => {
      this.api.changes();
      const id = this.id();
      if (id) untracked(() => void this.load(id));
    });
  }

  private async load(id: string): Promise<void> {
    const newest = this.loads();
    try {
      const log = await this.api.log(id);
      if (!newest()) return;
      this.log.set(log);
      this.failed.set(false);
    } catch (error) {
      console.warn('the log did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  protected title(l: GetEvacuationLogResponse): string {
    return alarmText(this.i18n, l.evacuation!);
  }
  protected over(l: GetEvacuationLogResponse): string {
    const end = l.evacuation!.end;
    const long =
      end && this.i18n.t(end.minutes === 1 ? 'alarm.minutes.one' : 'alarm.minutes.other', { n: end.minutes });
    return [times(this.i18n, l.evacuation!), long].filter(Boolean).join(', ');
  }
  protected starts(l: GetEvacuationLogResponse): string[] {
    return l.starts.map((s) =>
      this.i18n.t(s.turned ? 'alarm.log.turned' : emergency(s) ? 'alarm.log.emergency' : 'alarm.log.drill', {
        name: s.by,
        time: s.clock,
      }),
    );
  }
  protected end(l: GetEvacuationLogResponse): string {
    const end = l.evacuation!.end;
    if (!end) return this.i18n.t('alarm.logs.runs');
    if (end.notEnded) return this.i18n.t('alarm.logs.notEnded');
    const told = end.told && this.i18n.t('alarm.ended.told', { name: end.told });
    return [`${end.by}, ${end.clock}`, told].filter(Boolean).join(', ');
  }
  protected missing(l: GetEvacuationLogResponse): string[] {
    return l.missing.map((p) =>
      [fullText(this.i18n, p), ANSWERS[p.answer] && this.i18n.t(ANSWERS[p.answer]!)].filter(Boolean).join(', '),
    );
  }
  protected asked(l: GetEvacuationLogResponse): string[] {
    return l.asked.map((p) => `${p.name}, ${this.i18n.t(ANSWERS[p.answer]!)}`);
  }
  protected allThere(l: GetEvacuationLogResponse): boolean {
    const end = l.evacuation!.end;
    return !!end?.missing && !end.notEnded && sum(end.missing) === 0;
  }
  protected lines(l: GetEvacuationLogResponse) {
    return l.lines.map((x, i) => ({
      i,
      clock: x.clock,
      text: [
        this.i18n.t(SAID[x.state]!, { name: x.name, by: x.by }),
        x.received && this.i18n.t('alarm.log.received', { time: x.received }),
        x.late && this.i18n.t('alarm.log.late'),
      ]
        .filter(Boolean)
        .join(', '),
    }));
  }
}

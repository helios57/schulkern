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
import { toSignal } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router, RouterLink } from '@angular/router';
import { filter, map } from 'rxjs';
import { Evacuation, ListRunningEvacuationsResponse } from '../../../gen/schulkern/safety/v1/evacuation';
import { I18n } from '../../core/i18n/i18n';
import { cardTexts } from '../../core/lazy-card';
import { newestOf } from '../../core/rpc/live-api';
import { Icon } from '../../ui/icon';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { MissingCase } from '../../../gen/schulkern/safety/v1/missing';
import { SessionStore } from '../../core/rpc/session.store';
import { AlarmApi } from './alarm.api';
import { CaseCard } from './case-card';
import { CaseGroup } from './case-group';
import { MissingApi } from './missing.api';
import { missingDictionary } from './missing.i18n';
import { AlarmDesk } from './alarm-desk';
import { alarmDictionary } from './alarm.i18n';
import { alarmText, sinceText } from './assembly-text';
import { attendanceDictionary } from './attendance.i18n';
import { RollDesk } from './roll-desk';
import { RollApi } from './roll.api';

/** Who counts at the assembly point (authz.ActionEvacuation). */
const COUNTERS: readonly Role[] = [
  Role.ROLE_TEACHER,
  Role.ROLE_CARE_STAFF,
  Role.ROLE_SECRETARY,
  Role.ROLE_SCHOOL_ADMIN,
];

/**
 * The red bar on every page while an alarm runs of which she was told (UJ-09.S84, E87): it leads to the list. One that nobody ended, and one that was closed
 * without an end while somebody was still open, stay there until somebody has said what was. It also hands the desk its connection, so what was ticked
 * without a network goes out from whatever page she is on. A child who is missing after an alarm stands below it with what there is to do (UJ-09.S89),
 * several of one alarm in one box (UJ-09.S96).
 */
@Component({
  selector: 'sk-alarm-strip',
  imports: [CaseCard, CaseGroup, Icon, RouterLink],
  providers: [AlarmApi, MissingApi, RollApi],
  template: `
    @if (ready()) {
      <div role="alert">
        @for (b of bars(); track b.id) {
          <a class="sk-as-bar" [routerLink]="['/attendance/assembly', b.id]" data-e2e="alarm.bar">
            <sk-icon name="alert" /><span class="sk-grow sk-min0">{{ b.text }}</span>
            <sk-icon name="chevron" />
          </a>
        }
      </div>
      @for (g of groups(); track g.id) {
        <sk-case-group [cases]="g.cases" [shown]="shown()" />
      }
      @for (c of cards(); track c.id) {
        <sk-case-card [case]="c" />
      }
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AlarmStrip {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AlarmApi);
  private readonly desk = inject(AlarmDesk);
  private readonly router = inject(Router);
  protected readonly ready = cardTexts(
    ['alarm', alarmDictionary],
    ['attendance', attendanceDictionary],
    ['missing', missingDictionary],
  );
  private readonly missing = inject(MissingApi);
  /** Whoever counts has the alarms; a guardian has only the case of her child. */
  private readonly counts = inject(SessionStore)
    .roles()
    .some((r) => COUNTERS.includes(r));
  private readonly open = signal<readonly MissingCase[]>([]);
  private readonly runs = signal<ListRunningEvacuationsResponse | undefined>(undefined);
  private timer: ReturnType<typeof setTimeout> | undefined;
  private readonly here = toSignal(
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      map(() => this.router.url),
    ),
    { initialValue: this.router.url },
  );

  /** The case whose page is open. */
  protected readonly shown = computed(() => /^\/missing\/([^/?#]+)/.exec(this.here())?.[1] ?? '');
  /** The staff's cases, one box per alarm: from the second case on, and for every other case while the page of one is open. */
  protected readonly groups = computed(() => {
    const byAlarm = new Map<string, MissingCase[]>();
    for (const c of this.open()) {
      if (c.asParent) continue;
      const cases = byAlarm.get(c.groupId);
      if (cases) cases.push(c);
      else byAlarm.set(c.groupId, [c]);
    }
    return [...byAlarm]
      .map(([id, cases]) => ({ id, cases }))
      .filter(({ cases }) => cases.length > 1 || (this.shown() && cases[0]!.id !== this.shown()));
  });
  /** Alone after an alarm, and what a guardian is asked: a card of its own, except above its own page. */
  protected readonly cards = computed(() => {
    const grouped = new Set(this.groups().flatMap((g) => g.cases));
    return this.open().filter((c) => !grouped.has(c) && c.id !== this.shown());
  });

  protected readonly bars = computed(() => {
    const runs = this.runs();
    return [
      // One that began on this device without a network: the way back to its list.
      ...this.desk
        .all()
        .filter((v) => v.local)
        .map((v) => ({ id: v.alarm.id, text: sinceText(this.i18n, v.alarm) })),
      ...(runs?.running ?? [])
        .filter((e) => e.mine)
        .map((e) => ({ id: e.id, text: e.quiet ? this.late(e) : sinceText(this.i18n, e) })),
      ...(runs?.open ?? []).map((e) => ({ id: e.id, text: this.still(e) })),
    ].filter((b) => !this.here().startsWith(`/attendance/assembly/${b.id}`));
  });

  private late(e: Evacuation): string {
    return this.i18n.t('alarm.bar.open', { alarm: alarmText(this.i18n, e) });
  }
  private still(e: Evacuation): string {
    const alarm = alarmText(this.i18n, e);
    if (e.unanswered === 0) return this.i18n.t('alarm.bar.open', { alarm });
    return this.i18n.t(e.unanswered === 1 ? 'alarm.bar.still.one' : 'alarm.bar.still.other', {
      alarm,
      n: e.unanswered,
    });
  }

  constructor() {
    this.desk.use(this.api);
    inject(DestroyRef).onDestroy(() => {
      this.desk.use(undefined);
      clearTimeout(this.timer);
    });
    const reads = newestOf();
    effect(() => {
      this.missing.changes();
      const newest = reads();
      untracked(() =>
        this.missing.open().then(
          (list) => {
            if (newest()) this.open.set(list);
          },
          (error: unknown) => console.warn('the open cases did not load', error),
        ),
      );
    });
    if (!this.counts) return;
    // What was ticked at the check-in without a network goes out from whatever page she is on.
    const rolls = inject(RollDesk);
    rolls.use(inject(RollApi));
    inject(DestroyRef).onDestroy(() => rolls.use(undefined));
    const loads = newestOf();
    effect(() => {
      this.api.changes();
      const newest = loads();
      const asked = performance.now();
      untracked(() =>
        this.api.running().then(
          (runs) => {
            if (newest()) this.set(runs, asked);
          },
          (error: unknown) => console.warn('the alarms did not load', error),
        ),
      );
    });
  }

  private set(runs: ListRunningEvacuationsResponse, asked: number): void {
    this.runs.set(runs);
    this.desk.runs(
      runs.running.map((e) => e.id),
      asked,
    );
    // It becomes quiet by itself: the server says so then.
    clearTimeout(this.timer);
    const next = Math.min(...runs.running.filter((e) => !e.quiet).map((e) => e.quietInSeconds));
    if (Number.isFinite(next)) this.timer = setTimeout(() => this.reload(), next * 1000);
  }

  private reload(): void {
    this.api.changes.update((n) => n + 1);
  }
}

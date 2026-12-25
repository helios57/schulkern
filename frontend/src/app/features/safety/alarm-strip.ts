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
import { newestOf } from '../../core/rpc/live-api';
import { Icon } from '../../ui/icon';
import { AlarmApi } from './alarm.api';
import { AlarmDesk } from './alarm-desk';
import { alarmDictionary } from './alarm.i18n';
import { alarmText, sinceText } from './assembly-text';
import { attendanceDictionary } from './attendance.i18n';

/**
 * The red bar on every page while an alarm runs of which she was told (UJ-09.S84, E87): it leads to the list. One that nobody ended, and one that was closed
 * without an end while somebody was still open, stay there until somebody has said what was. It also hands the desk its connection, so what was ticked
 * without a network goes out from whatever page she is on.
 */
@Component({
  selector: 'sk-alarm-strip',
  imports: [Icon, RouterLink],
  providers: [AlarmApi],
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
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AlarmStrip {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AlarmApi);
  private readonly desk = inject(AlarmDesk);
  private readonly router = inject(Router);
  protected readonly ready = signal(false);
  private readonly runs = signal<ListRunningEvacuationsResponse | undefined>(undefined);
  private timer: ReturnType<typeof setTimeout> | undefined;
  private readonly here = toSignal(
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      map(() => this.router.url),
    ),
    { initialValue: this.router.url },
  );

  protected readonly bars = computed(() => {
    const runs = this.runs();
    return [
      ...(runs?.running ?? [])
        .filter((e) => e.mine)
        .map((e) => ({ id: e.id, text: e.quiet ? this.open(e) : sinceText(this.i18n, e) })),
      ...(runs?.open ?? []).map((e) => ({ id: e.id, text: this.still(e) })),
    ].filter((b) => !this.here().startsWith(`/attendance/assembly/${b.id}`));
  });

  private open(e: Evacuation): string {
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
    void Promise.all([
      this.i18n.register('alarm', alarmDictionary),
      this.i18n.register('attendance', attendanceDictionary),
    ]).then(() => this.ready.set(true));
    const loads = newestOf();
    effect(() => {
      this.api.changes();
      const newest = loads();
      untracked(() =>
        this.api.running().then(
          (runs) => {
            if (newest()) this.set(runs);
          },
          (error: unknown) => console.warn('the alarms did not load', error),
        ),
      );
    });
  }

  private set(runs: ListRunningEvacuationsResponse): void {
    this.runs.set(runs);
    // It becomes quiet by itself: the server says so then.
    clearTimeout(this.timer);
    const next = Math.min(...runs.running.filter((e) => !e.quiet).map((e) => e.quietInSeconds));
    if (Number.isFinite(next)) this.timer = setTimeout(() => this.reload(), next * 1000);
  }

  private reload(): void {
    this.api.changes.update((n) => n + 1);
  }
}

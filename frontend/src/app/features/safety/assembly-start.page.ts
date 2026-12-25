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
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import {
  Evacuation,
  EvacuationGroup,
  EvacuationKind,
  ListRunningEvacuationsResponse,
} from '../../../gen/schulkern/safety/v1/evacuation';
import { BackLink } from '../../core/back-link';
import { I18n } from '../../core/i18n/i18n';
import { newestOf } from '../../core/rpc/live-api';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { AlarmApi } from './alarm.api';
import { AlarmDesk } from './alarm-desk';
import { alarmText, emergency, sinceText } from './assembly-text';
import { dayText } from './attendance-text';

/**
 * The start of an alarm at a site (board AssemblyPoint; UJ-09.S84, E82, E83): 118 first, a drill or an emergency, also without a network; an alarm at
 * another site is named before, and one that runs here leads to its list.
 */
@Component({
  selector: 'sk-assembly-start-page',
  imports: [BackLink, Button, Icon, RouterLink],
  templateUrl: './assembly-start.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AssemblyStartPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AlarmApi);
  protected readonly desk = inject(AlarmDesk);
  private readonly router = inject(Router);
  protected readonly Kind = EvacuationKind;

  /** The site (`?site=`); without one the reader's own. */
  private readonly site = toSignal(inject(ActivatedRoute).queryParamMap.pipe(map((p) => p.get('site') ?? '')), {
    requireSync: true,
  });

  private readonly runs = signal<ListRunningEvacuationsResponse | undefined>(undefined);
  protected readonly lists = computed(() => {
    const lists = this.desk.lists();
    return !this.site() || lists?.site?.id === this.site() ? lists : undefined;
  });
  private readonly siteId = computed(() => this.site() || this.lists()?.site?.id || '');
  protected readonly siteName = computed(() => this.lists()?.site?.name ?? '');
  /** "Dienstag, 12.01.2027, 38 Personen". */
  protected readonly over = computed(() => {
    const lists = this.lists();
    if (!lists?.day) return '';
    const n = (lists.moments[0]?.seats ?? []).filter(
      (s) => s.group === EvacuationGroup.EVACUATION_GROUP_EXPECTED,
    ).length;
    const people = this.i18n.t(`attendance.person.${n === 1 ? 'one' : 'other'}`, { n });
    const known = !lists.noNumbers && !lists.moments[0]?.unknown;
    return [dayText(lists.day, this.i18n.locale()), lists.clock, known && people].filter(Boolean).join(', ');
  });
  protected readonly here = computed(() => [
    // One that began on this device and has not reached the school yet.
    ...this.desk
      .all()
      .filter((v) => v.local && (v.alarm.site?.id ?? '') === this.siteId())
      .map((v) => this.shown(v.alarm)),
    ...(this.runs()?.running ?? [])
      .filter((e) => (e.site?.id ?? '') === this.siteId() && !e.quiet)
      .map((e) => this.shown(e)),
  ]);
  /** The lists did not come although there is a connection: an alarm starts all the same, on the list of the school. */
  protected readonly unread = signal(false);
  protected readonly waits = computed(() => this.desk.connected() && !this.lists() && !this.site() && !this.unread());
  protected readonly elsewhere = computed(() =>
    this.runs()
      ?.running.filter((e) => (e.site?.id ?? '') !== this.siteId())
      .map((e) => this.shown(e)),
  );
  /** She has read that another site has an alarm, and is here. */
  protected readonly chosen = signal(false);
  protected readonly choosing = computed(() => (this.elsewhere()?.length ?? 0) === 0 || this.chosen());
  /** Her drill was not started, because an emergency runs. */
  protected readonly emergencyRuns = signal('');
  protected readonly busy = signal(false);
  protected readonly failed = signal<'' | 'list' | 'other'>('');

  private readonly loads = newestOf();

  constructor() {
    this.desk.attach(this.api);
    effect(() => {
      this.api.changes();
      this.desk.connected();
      const site = this.site();
      untracked(() => void this.load(site));
    });
    inject(DestroyRef).onDestroy(() => this.loads());
  }

  private shown(e: Evacuation) {
    return {
      id: e.id,
      text: sinceText(this.i18n, e),
      name: alarmText(this.i18n, e),
      by: e.startedBy,
      since: e.since,
      emergency: emergency(e),
      site: e.site?.name ?? '',
    };
  }

  private async load(site: string): Promise<void> {
    if (!this.desk.connected()) return;
    const newest = this.loads();
    try {
      const [runs, lists] = await Promise.all([this.api.running(), this.api.lists(site)]);
      if (!newest()) return;
      this.runs.set(runs);
      this.unread.set(false);
      await this.desk.keepLists(lists);
    } catch (error) {
      console.warn('the alarms did not load', error);
      if (newest()) this.unread.set(true);
    }
  }

  protected async start(kind: EvacuationKind): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set('');
    try {
      const got = await this.desk.start(kind, this.siteId());
      if (!got) this.failed.set('list');
      else if (got.emergencyRuns) this.emergencyRuns.set(got.id);
      else await this.router.navigate(['/attendance/assembly', got.id], { replaceUrl: true });
    } catch (error) {
      console.warn('the alarm did not start', error);
      this.failed.set('other');
    } finally {
      this.busy.set(false);
    }
  }
}

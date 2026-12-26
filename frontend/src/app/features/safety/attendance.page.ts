import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { DayPart } from '../../../gen/schulkern/core/v1/staff_plan';
import { AttendancePhase, GetAttendanceResponse } from '../../../gen/schulkern/safety/v1/attendance';
import { GetRollCallsResponse } from '../../../gen/schulkern/safety/v1/roll_call';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, parseDate, value } from '../../core/people/labels';
import { officeView } from '../../core/people/office';
import { newestOf } from '../../core/rpc/live-api';
import { injectLive } from '../../core/rpc/connects';
import { SessionStore } from '../../core/rpc/session.store';
import { saveFile } from '../../core/save-file';
import { DailyTabs } from '../../core/shell/daily-tabs';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AlarmApi } from './alarm.api';
import { AlarmDesk } from './alarm-desk';
import { AttendanceApi } from './attendance.api';
import { RollApi } from './roll.api';
import { RollDesk } from './roll-desk';
import { RollList } from './roll-list';
import { PARTS, folderWeek, noteText, peopleText, splitText, titleOf } from './attendance-text';

/** The longest wait a timer of the browser takes. */
const MAX_WAIT_MS = 2 ** 31 - 1;

/**
 * *Wer ist da* (board AttendanceList; UJ-09.S82, S83, S93): who is expected at a site, at once now at the reader's own one, by level with the
 * numbers. Another site, level, day or part is a choice for this visit of the page alone. It follows live and reads again when a part of the day
 * begins or ends. A reader who does not see everybody of the site reads no number, but who gives them. The children of a level stand on the list of
 * its check-in (RollList; UJ-09.S98), which is open for the reader's own team.
 */
@Component({
  selector: 'sk-attendance-page',
  imports: [Button, Chip, DailyTabs, DateDots, Field, Icon, Input, PeopleSearch, RollList, RouterLink],
  templateUrl: './attendance.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AttendancePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AttendanceApi);
  private readonly alarms = inject(AlarmApi);
  private readonly desk = inject(AlarmDesk);
  private readonly rollApi = inject(RollApi);
  protected readonly rollDesk = inject(RollDesk);
  private readonly session = inject(SessionStore);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly search = new ListSearch();

  /** What was chosen: an empty site is the reader's own one, no day is today, part 0 is now. */
  protected readonly siteId = signal('');
  protected readonly levelId = signal('');
  protected readonly dayTyped = signal<string | undefined>(undefined);
  protected readonly part = signal<number>(DayPart.DAY_PART_UNSPECIFIED);

  protected readonly answer = signal<GetAttendanceResponse | undefined>(undefined);
  /** The check-in lists of the half-day on the screen, and the site they belong to. */
  protected readonly rolls = signal<{ site: string; lists: GetRollCallsResponse } | undefined>(undefined);
  /** The levels that somebody opened or closed herself. */
  private readonly toggled = signal<ReadonlyMap<string, boolean>>(new Map());
  protected readonly failed = signal(false);
  protected readonly live = injectLive(this.failed);
  protected readonly connected = this.session.connected;
  protected readonly office = computed(() => officeView(this.session.view()));
  /** Whoever reads the overview of a class: the office, and a teacher for her own children. */
  protected readonly counts = computed(() => this.office() || this.session.view() === Role.ROLE_TEACHER);

  private readonly today = computed(() => this.session.me()?.today);
  protected readonly dayField = computed(() => this.dayTyped() ?? numericDate(this.answer()?.day ?? this.today()));
  private readonly day = computed(() => (this.dayTyped() === undefined ? undefined : parseDate(this.dayTyped()!)));
  protected readonly wrongDay = computed(() => this.dayTyped() !== undefined && !this.day());
  protected readonly isToday = computed(() => {
    const day = this.day();
    return !day || numericDate(day) === numericDate(this.today());
  });
  protected readonly partChoices = computed(() => [
    ...(this.isToday() ? [{ id: 0, text: this.i18n.t('attendance.now') }] : []),
    ...[DayPart.DAY_PART_MORNING, DayPart.DAY_PART_MIDDAY, DayPart.DAY_PART_AFTERNOON]
      .filter((p) => p !== DayPart.DAY_PART_MIDDAY || (this.answer()?.hasMidday ?? true))
      .map((p) => ({ id: p as number, text: this.i18n.t(PARTS[p]!) })),
  ]);

  protected readonly title = computed(() => {
    const a = this.answer();
    return a ? titleOf(this.i18n, a) : this.i18n.t('attendance.title');
  });
  protected readonly level = computed(() =>
    this.answer()?.levels.some((l) => l.id === this.levelId()) ? this.levelId() : '',
  );
  protected readonly groups = computed(() => {
    const a = this.answer();
    return this.counted()
      .filter((g) => g.people.length > 0 || !this.search.on())
      .map((g) => {
        const name = g.levelId ? g.name : this.i18n.t(g.visits ? 'attendance.visits' : 'attendance.noLevel');
        return {
          id: g.visits ? 'visits' : g.levelId || 'none',
          name,
          head: this.numbers() ? `${name}: ${peopleText(this.i18n, [g])}` : name,
          split: splitText(this.i18n, [g]),
          people: g.people.map((p) => ({
            ...p,
            text: [p.remark, noteText(this.i18n, p, a!.now)].filter(Boolean).join(', '),
          })),
        };
      });
  });
  /** The levels with their adults and visitors as they are now, and the children on the list of the check-in where there is one. */
  protected readonly sections = computed(() => {
    const a = this.answer();
    const rolls = this.rolls();
    const lists = rolls && rolls.site === (a?.site?.id ?? '') ? rolls.lists.lists : [];
    const level = this.level();
    const groups = this.groups();
    const own = lists.some((l) => l.own);
    const of = (id: string) => lists.find((l) => (l.levelId || 'none') === id);
    const open = (id: string, mine: boolean) => this.toggled().get(id) ?? (!own || mine);
    const out = groups.map((g) => {
      const roll = g.id === 'visits' ? undefined : of(g.id);
      return {
        ...g,
        roll,
        now: new Set(g.people.map((p) => p.id)),
        // Whoever is here now and stands on the check-in of another site (a module for an hour) keeps her place.
        people: roll ? g.people.filter((p) => p.adult || !roll.entries.some((e) => e.studentId === p.id)) : g.people,
        open: !roll || this.search.on() || open(g.id, roll.own),
      };
    });
    // A level whose children are all excused, or are somewhere else just now, has a check-in too.
    for (const roll of lists) {
      const id = roll.levelId || 'none';
      if (out.some((s) => s.id === id) || (level && level !== roll.levelId)) continue;
      const name = roll.levelName || this.i18n.t('attendance.noLevel');
      out.push({
        id,
        name,
        head: name,
        split: '',
        people: [],
        roll,
        now: new Set<string>(),
        open: this.search.on() || open(id, roll.own),
      });
    }
    return out;
  });
  private readonly placed = computed(() => {
    const level = this.level();
    return (this.answer()?.groups ?? []).filter((g) => !level || g.levelId === level);
  });
  /** The groups with whom the search leaves; every number counts these. */
  private readonly counted = computed(() =>
    this.placed().map((g) => ({
      ...g,
      people: [
        ...this.search.find(g.people, (p) => [
          p.name,
          p.remark,
          p.adult ? this.i18n.t('attendance.adult') : '',
          g.name,
        ]),
      ],
    })),
  );
  private readonly size = (groups: readonly { people: readonly unknown[] }[]) =>
    groups.reduce((n, g) => n + g.people.length, 0);
  protected readonly shown = computed(() => this.size(this.counted()) + this.size(this.beside()));
  protected readonly of = computed(() => {
    const a = this.answer();
    return a && this.numbers()
      ? this.size(this.placed()) + a.away.length + a.justLeft.length + a.coming.length
      : undefined;
  });
  protected readonly all = computed(() => peopleText(this.i18n, this.counted()));
  protected readonly split = computed(() => splitText(this.i18n, this.counted()));
  protected readonly before = computed(() => this.outside(AttendancePhase.ATTENDANCE_PHASE_BEFORE));
  protected readonly after = computed(() => this.outside(AttendancePhase.ATTENDANCE_PHASE_AFTER));
  /** Numbers stand only where they are whole and mean something. */
  protected readonly numbers = computed(() => {
    const a = this.answer();
    return !!a && !a.noNumbers && !this.before() && !this.after() && (a.school || a.groups.length > 0);
  });
  /** The groups below the list, which nobody counts. */
  protected readonly beside = computed(() => {
    const a = this.answer();
    if (!a) return [];
    const row = (id: string, name: string, text: string, people: typeof a.away) => ({
      id,
      name,
      text,
      people: this.search
        .find(people, (p) => [p.name])
        .map((p) => ({ id: p.id, name: p.name, text: noteText(this.i18n, p, a.now) })),
    });
    const t = this.i18n;
    return [
      row('away', t.t('attendance.away'), t.t(a.now ? 'attendance.away.text' : 'attendance.away.part'), a.away),
      row(
        'left',
        t.t('attendance.left'),
        a.leftUntil ? t.t('attendance.left.text', { time: a.leftUntil }) : t.t('attendance.left.end'),
        a.justLeft,
      ),
      row('coming', t.t('attendance.coming'), t.t('attendance.coming.text', { time: a.comingFrom }), a.coming),
    ].filter((x) => x.people.length > 0);
  });

  protected readonly printing = signal(false);
  protected readonly printFailed = signal(false);

  private readonly loads = newestOf();
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor() {
    this.desk.attach(this.alarms);
    this.rollDesk.attach(this.rollApi);
    effect(() => {
      this.api.changes();
      this.siteId();
      this.day();
      this.part();
      untracked(() => void this.load());
    });
    effect(() => {
      this.rollApi.changes();
      const a = this.answer();
      const asked = this.part();
      const day = this.day();
      untracked(() => void this.loadRolls(a, asked, day));
    });
    inject(DestroyRef).onDestroy(() => {
      this.loads();
      this.rollLoads();
      clearTimeout(this.timer);
    });
  }

  private outside(phase: AttendancePhase): boolean {
    const a = this.answer();
    return !!a?.now && a.school && a.phase === phase;
  }

  protected async load(): Promise<void> {
    if (this.wrongDay()) return;
    const newest = this.loads();
    try {
      const a = await this.api.get({ day: this.day(), part: this.part(), siteId: this.siteId() });
      if (!newest()) return;
      this.answer.set(a);
      this.failed.set(false);
      if (a.now) void this.keep(a.site?.id ?? '', newest);
      clearTimeout(this.timer);
      if (a.nextInSeconds > 0) {
        this.timer = setTimeout(() => void this.load(), Math.min((a.nextInSeconds + 1) * 1000, MAX_WAIT_MS));
      }
    } catch (error) {
      console.warn('who is there did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  private readonly rollLoads = newestOf();
  protected async loadRolls(a = this.answer(), part = this.part(), day = this.day()): Promise<void> {
    const newest = this.rollLoads();
    if (!a || !a.school || part === (DayPart.DAY_PART_MIDDAY as number)) {
      this.rolls.set(undefined);
      return;
    }
    const site = a.site?.id ?? '';
    const sent = this.rollDesk.sentNow();
    try {
      const lists = await this.rollApi.lists({ day, part, siteId: site });
      if (!newest()) return;
      this.rolls.set({ site, lists });
      this.rollDesk.settle(sent);
    } catch (error) {
      console.warn('the check-in did not load', error);
    }
  }

  protected toggle(id: string, event: Event): void {
    const { open } = event.target as HTMLDetailsElement;
    if (this.search.on() || open === this.sections().find((s) => s.id === id)?.open) return;
    this.toggled.update((m) => new Map([...m, [id, open]]));
  }

  /** The lists of the site for the rest of the day stay on the device: an alarm can then be started without a network. */
  private async keep(site: string, newest: () => boolean): Promise<void> {
    try {
      const lists = await this.alarms.lists(site);
      if (newest()) await this.desk.keepLists(lists);
    } catch (error) {
      console.warn('the lists of an alarm did not load', error);
    }
  }
  /** The site at which an alarm starts from here: the one on the screen. */
  protected readonly alarmSite = computed(() => {
    const site = this.printSite()?.id;
    return site ? { site } : {};
  });

  /** Another day is read from its morning on; only today has a now. */
  protected type(text: string): void {
    this.dayTyped.set(text);
    if (this.day() && !this.isToday() && this.part() === 0) this.part.set(DayPart.DAY_PART_MORNING);
  }

  protected pickPart(id: string): void {
    this.part.set(Number(id));
  }

  /** Back to now at one's own site. */
  protected toNow(): void {
    this.dayTyped.set(undefined);
    this.part.set(DayPart.DAY_PART_UNSPECIFIED);
  }

  /** The site whose week the button prints: the chosen one, also while its list is still on the way. */
  protected readonly printSite = computed(() => {
    const a = this.answer();
    return a?.sites.find((s) => s.id === this.siteId()) ?? a?.site;
  });
  protected async print(): Promise<void> {
    const a = this.answer();
    const day = this.day() ?? this.today() ?? a?.day;
    if (!a || !day || this.printing()) return;
    this.printing.set(true);
    this.printFailed.set(false);
    try {
      saveFile(this.document, await this.api.week(folderWeek(day), this.printSite()?.id ?? ''));
    } catch (error) {
      console.warn('the week was not made', error);
      this.printFailed.set(true);
    } finally {
      this.printing.set(false);
    }
  }
}

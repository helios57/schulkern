import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { GrpcError } from 'nggorpc';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import type { DaySheetWindow } from '../../../../gen/schulkern/epochs/v1/daysheet';
import type { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import {
  GetTeamDayRequest,
  GetTeamDayResponse,
  TeamBlockState,
  TeamCell,
  TeamDropped,
  TeamDuty,
  TeamMeeting,
  TeamPerson,
  TeamReminder,
  TeamTime,
  TeamWarning,
} from '../../../../gen/schulkern/epochs/v1/teamday';
import { StaffPicker } from '../../../core/dates/staff-picker';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { checked, value } from '../../../core/people/labels';
import { officeView } from '../../../core/people/office';
import { newestOf } from '../../../core/rpc/live-api';
import { SessionStore } from '../../../core/rpc/session.store';
import { DailyTabs } from '../../../core/shell/daily-tabs';
import { Button } from '../../../ui/button';
import { DateDots } from '../../../ui/date-input';
import { Icon } from '../../../ui/icon';
import { PrintButton } from '../exports/print-button';
import { isoOf, localDateOf, windowLabel } from './day-sheet';
import { ModuleChecks } from './module-checks';
import { SheetSwitch, keep, kept } from './sheet-switch';
import { SubstituteChoice } from './substitute-choice';
import { TeamDayApi } from './team-day.api';
import { NewerText, SaveAnyway, WarningSign } from './team-warnings';

const { TEAM_BLOCK_STATE_OFF, TEAM_BLOCK_STATE_HERE, TEAM_BLOCK_STATE_ELSEWHERE, TEAM_BLOCK_STATE_AWAY } =
  TeamBlockState;

/** The site and the level chosen last on this device. */
const PLACE = 'sk.daysheet.place';

const REFUSED: Readonly<Record<string, I18nKey>> = {
  stale: 'epochs.td.error.stale',
  own: 'epochs.td.error.own',
  kept: 'epochs.td.error.kept',
  outside_epoch: 'epochs.ds.error.outside_epoch',
  other_epoch: 'epochs.ds.error.other_epoch',
  weekend: 'epochs.ds.error.weekend',
  title: 'epochs.td.meeting.fields',
  starts_at: 'epochs.td.meeting.fields',
  ends_at: 'epochs.td.meeting.fields',
  user_ids: 'epochs.td.meeting.fields',
  special_day: 'epochs.td.error.special',
  person: 'epochs.td.error.person',
};

/** What is written in a panel until it is saved. */
interface PersonDraft {
  readonly id: string;
  readonly whole: boolean;
  readonly windows: readonly string[];
  readonly note: string;
  /** What stood there when the entry began: only that is replaced. */
  readonly seen: string;
  readonly noteWas: string;
  readonly noteVersion: bigint;
}
interface NoteDraft {
  readonly text: string;
  readonly version: bigint;
}
/** Something that does not fit and is not stored yet: where it was entered, and how it goes out again. */
interface Asked {
  readonly at: string;
  readonly warnings: readonly TeamWarning[];
  readonly again: () => Promise<unknown>;
}
interface MeetingDraft {
  readonly meetingId: string;
  readonly version: bigint;
  readonly title: string;
  readonly from: string;
  readonly until: string;
  readonly people: readonly string[];
}

/**
 * The view *Team* of *Tagblatt* (issue 565, board DaySheet; UJ-17.S245 to S249): who works on a day at a site and a level and who does what when, what is open
 * because somebody is absent, the substitutes, the meetings and the notes. The office enters everything, everybody else *nicht da* at herself, her meetings and her note.
 */
@Component({
  selector: 'sk-team-day-page',
  imports: [
    Button,
    DailyTabs,
    DateDots,
    Icon,
    ModuleChecks,
    NewerText,
    PeopleSearch,
    PrintButton,
    SaveAnyway,
    SheetSwitch,
    StaffPicker,
    SubstituteChoice,
    WarningSign,
  ],
  templateUrl: './team-day.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TeamDayPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(TeamDayApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly checked = checked;

  protected readonly data = signal<GetTeamDayResponse | undefined>(undefined);
  protected readonly loaded = signal(false);
  protected readonly error = signal('');
  protected readonly notSaved = signal('');
  protected readonly busy = signal(false);
  protected readonly query = signal<GetTeamDayRequest>(first());
  protected readonly person = signal<PersonDraft | undefined>(undefined);
  protected readonly meeting = signal<MeetingDraft | undefined>(undefined);
  protected readonly asked = signal<Asked | undefined>(undefined);
  protected readonly note = signal<NoteDraft | undefined>(undefined);

  protected readonly date = computed(() => isoOf(this.data()?.date));
  protected readonly firstDay = computed(() => isoOf(this.data()?.epoch?.dates?.firstDay));
  protected readonly lastDay = computed(() => isoOf(this.data()?.epoch?.dates?.lastDay));
  /** Another day, site or level was chosen and its answer is not here yet: what is on the page still belongs to the one before. */
  private readonly moving = signal(false);
  /** Today and the days after it can be changed, but nothing of a page that is about to go: it would be stored for the wrong one. */
  protected readonly editable = computed(
    () => !this.moving() && !!this.date() && this.date() >= isoOf(this.session.me()?.today),
  );
  protected readonly office = computed(() => this.data()?.mayEnter === true);
  protected readonly staff = computed(() =>
    (this.data()?.staff ?? []).map((p) => ({ userId: p.id, name: p.name, places: [] })),
  );
  /** Whoever is no teacher and stands in today checks the children of the lesson in here; the sheet of the children is not hers. */
  protected readonly checksIn = computed(() => {
    const view = this.session.view();
    return (
      !officeView(view) &&
      view !== Role.ROLE_TEACHER &&
      this.date() === isoOf(this.session.me()?.today) &&
      (this.data()?.people ?? []).some((p) => p.me && this.all(p).some((d) => d.substitute && !d.coaching))
    );
  });
  /** The check-in shows everybody: the search of the page is for the team. */
  protected readonly whole = new ListSearch();
  protected readonly search = new ListSearch();
  /** The reader's own row comes first, for whoever looks on the phone what her day is. */
  protected readonly people = computed(() => {
    const all = this.search.find(this.data()?.people ?? [], (p) => [p.name]);
    return [...all.filter((p) => p.me), ...all.filter((p) => !p.me)];
  });
  protected readonly make = (): Promise<ExportFile> => this.api.pdf(this.shown());

  private readonly loads = newestOf();

  constructor() {
    effect(() => {
      const q = this.query();
      this.api.changes();
      untracked(() => void this.load(q));
    });
  }

  private async load(q: GetTeamDayRequest): Promise<void> {
    const newest = this.loads();
    try {
      const d = await this.api.day(q);
      if (!newest()) return;
      this.data.set(d);
      this.error.set('');
    } catch (e) {
      if (!newest()) return;
      // A site or a level that is not there any more: the page opens on the reader's own again.
      if (
        e instanceof GrpcError &&
        ['site', 'level', 'site_id', 'level_id'].includes(e.message) &&
        (q.siteId || q.levelId)
      ) {
        keep(PLACE, '');
        this.query.set({ ...q, siteId: '', levelId: '' });
        return;
      }
      console.warn('the team of the day did not load', e);
      this.error.set(this.why(e));
    } finally {
      if (newest()) {
        this.loaded.set(true);
        this.moving.set(false);
      }
    }
  }

  private why(e: unknown): string {
    const key = e instanceof GrpcError ? REFUSED[e.message] : undefined;
    return this.i18n.t(key ?? 'epochs.td.error.failed');
  }

  /** The day, the site and the level of the page as it stands. */
  private shown(): GetTeamDayRequest {
    const d = this.data()!;
    return { epochId: '', date: d.date, siteId: d.siteId, levelId: d.levelId };
  }

  protected pickEpoch(id: string): void {
    this.leave({ ...this.query(), epochId: id, date: undefined });
  }
  protected pickDate(iso: string): void {
    const date = localDateOf(iso);
    if (date) this.leave({ ...this.query(), epochId: '', date });
  }
  protected pickPlace(place: { siteId?: string; levelId?: string }): void {
    // What was chosen a moment ago holds, also before its answer is here.
    const q = this.query();
    const { siteId, levelId } = { ...(q.siteId && q.levelId ? q : this.shown()), ...place };
    keep(PLACE, `${siteId}|${levelId}`);
    this.leave({ ...q, siteId, levelId });
  }
  private leave(q: GetTeamDayRequest): void {
    this.person.set(undefined);
    this.meeting.set(undefined);
    this.note.set(undefined);
    this.asked.set(undefined);
    this.notSaved.set('');
    this.moving.set(true);
    this.query.set(q);
  }

  protected epochName(n: number): string {
    return this.i18n.t('epochs.name', { n });
  }
  protected present(n: number): string {
    return this.i18n.t(n === 1 ? 'epochs.td.present.one' : 'epochs.td.present.other', { n });
  }
  protected title(w: GetTeamDayResponse['windows'][number]): string {
    return windowLabel(w);
  }
  protected look(c: TeamCell): string {
    switch (c.state) {
      case TEAM_BLOCK_STATE_OFF:
        return 'off';
      case TEAM_BLOCK_STATE_ELSEWHERE:
        return 'elsewhere';
      case TEAM_BLOCK_STATE_AWAY:
        return 'away';
      default:
        return 'here';
    }
  }
  /** What a cell says of the person herself; "" where her duties say it. */
  protected stateText(c: TeamCell): string {
    if (c.state === TEAM_BLOCK_STATE_AWAY) return this.i18n.t('epochs.td.away');
    if (c.duties.length > 0) return '';
    if (c.state === TEAM_BLOCK_STATE_ELSEWHERE) return c.place;
    return c.state === TEAM_BLOCK_STATE_OFF ? this.i18n.t('epochs.td.off') : '';
  }
  /** The number of the block in the white field of whoever is there and not assigned. */
  protected freeNumber(c: TeamCell, w: DaySheetWindow): string {
    return c.duties.length === 0 && c.state === TEAM_BLOCK_STATE_HERE && !w.fixed ? `${w.number}` : '';
  }
  protected emptyText(c: TeamCell): string {
    if (c.duties.length > 0) return '';
    if (c.state === TEAM_BLOCK_STATE_HERE) return this.i18n.t('epochs.td.here');
    return c.state === TeamBlockState.TEAM_BLOCK_STATE_UNSPECIFIED ? this.i18n.t('epochs.td.unknown') : '';
  }
  protected what(d: TeamDuty): string {
    const what = d.coaching ? [this.i18n.t('epochs.td.coaching'), ...d.children].join(' ') : this.titleOf(d);
    return d.substitute ? `${what} ${this.i18n.t('epochs.td.sub')}` : what;
  }
  private titleOf(d: TeamDuty): string {
    return d.unnamed ? this.i18n.t('epochs.td.offering') : d.title;
  }
  /** The words beside the colour: is replaced, is open. */
  protected signs(d: TeamDuty): string[] {
    return [
      d.substitutedBy && this.i18n.t('epochs.td.by', { name: d.substitutedBy }),
      d.open && this.i18n.t('epochs.td.open'),
    ].filter((x) => typeof x === 'string' && x !== '') as string[];
  }
  protected reminder(r: TeamReminder): string {
    const what = r.duty ? this.what(r.duty) : r.title;
    const others = r.with.length > 0 ? this.i18n.t('epochs.td.with', { names: r.with.join(', ') }) : '';
    return [r.startsAt, what, others].filter(Boolean).join(' ');
  }
  protected names(list: readonly { name: string }[]): string {
    return list.map((p) => p.name).join(', ');
  }
  protected whatAt(d: TeamDuty): string {
    return `${this.what(d)}, ${d.startsAt}–${d.endsAt}`;
  }

  /** The reader changes the row: the office every one, everybody else her own. */
  protected mayChange(p: TeamPerson): boolean {
    return this.editable() && (this.office() || p.me);
  }
  /** What the person holds herself on the day, each once. */
  protected held(p: TeamPerson): TeamDuty[] {
    const all = this.all(p);
    return all.filter((d, i) => !d.substitute && !d.elsewhere && all.findIndex((x) => x.id === d.id) === i);
  }
  private all(p: TeamPerson): TeamDuty[] {
    return [...p.cells.flatMap((c) => c.duties), ...p.reminders.flatMap((r) => (r.duty ? [r.duty] : []))];
  }
  protected freeAt(d: TeamDuty) {
    return this.data()?.open.find((o) => o.duty?.id === d.id)?.free ?? [];
  }

  protected open(p: TeamPerson): void {
    this.notSaved.set('');
    this.asked.set(undefined);
    if (this.person()?.id === p.personId) {
      this.person.set(undefined);
      return;
    }
    this.person.set({ id: p.personId, ...this.markOf(p), ...noteOf(p) });
  }
  /** The mark as it stands now. */
  private markOf(p: TeamPerson): Pick<PersonDraft, 'whole' | 'windows' | 'seen'> {
    const seen = p.awaySeen.split(', ').map((x) => x.split('–'));
    const windows = (this.data()?.windows ?? [])
      .filter((w) => seen.some(([from, until]) => !!until && from! < w.endsAt && w.startsAt < until))
      .map((w) => w.id);
    return { whole: p.awaySeen === 'day', windows, seen: p.awaySeen };
  }
  private timesOf(d: PersonDraft): TeamTime[] {
    return (this.data()?.windows ?? [])
      .filter((w) => d.windows.includes(w.id))
      .map((w) => ({ startsAt: w.startsAt, endsAt: w.endsAt }));
  }
  /** What the ticks of the panel say, as the server says it. */
  private chosen(d: PersonDraft): string {
    const times = this.timesOf(d);
    if (d.whole || times.length === this.data()?.windows.length) return 'day';
    return times.map((t) => `${t.startsAt}–${t.endsAt}`).join(', ');
  }
  /** The mark that somebody else set since the panel was opened, in words; "" while there is none, or when it says the same. */
  protected newerMark(p: TeamPerson, d: PersonDraft): string {
    if (p.awaySeen === d.seen || p.awaySeen === this.chosen(d)) return '';
    if (!p.awaySeen) return this.i18n.t('epochs.td.newer.there');
    return p.awaySeen === 'day' ? this.i18n.t('epochs.td.absent.day') : p.awaySeen;
  }
  protected takeMark(p: TeamPerson): void {
    this.change(this.markOf(p));
  }
  protected takeNote(p: TeamPerson): void {
    this.change(noteOf(p));
  }
  /** Another text than the own one was stored since the own one was begun. */
  protected newer(version: bigint, now: bigint, mine: string, theirs: string): boolean {
    return version !== now && mine.trim() !== theirs;
  }
  protected writeNote(text: string): void {
    const version = this.note()?.version ?? this.data()!.noteVersion;
    this.note.set({ text, version });
  }
  protected change(part: Partial<PersonDraft>): void {
    this.person.update((d) => d && { ...d, ...part });
  }
  protected toggleWindow(id: string, on: boolean): void {
    const d = this.person();
    if (d) this.change({ windows: on ? [...d.windows, id] : d.windows.filter((x) => x !== id) });
  }

  /**
   * Runs a command, one at a time; true once it is saved. The page reads again either way, so it shows what holds now. What comes back with warnings is not
   * saved: the page asks at that place, and `again` sends it anyway.
   */
  private async save(run: () => Promise<TeamWarning[] | void>, at = '', again?: () => Promise<unknown>) {
    if (this.busy()) return false;
    this.busy.set(true);
    this.notSaved.set('');
    this.asked.set(undefined);
    try {
      const warnings = await run();
      if (!warnings?.length) return true;
      this.asked.set({ at, warnings, again: again! });
      return false;
    } catch (e) {
      console.warn('a change of the team of the day was not saved', e);
      this.notSaved.set(this.why(e));
      return false;
    } finally {
      await this.load(this.query());
      this.busy.set(false);
    }
  }
  /** The warnings asked about at a place of the page. */
  protected askedAt(at: string): Asked | undefined {
    const a = this.asked();
    return a?.at === at ? a : undefined;
  }

  protected async saveAway(p: TeamPerson): Promise<void> {
    const d = this.person();
    const day = this.data();
    if (!d || !day?.date) return;
    const whole = this.chosen(d) === 'day';
    // What says the same already is no other entry.
    const seen = p.awaySeen === this.chosen(d) ? p.awaySeen : d.seen;
    const times = whole ? [] : this.timesOf(d);
    if (!(await this.save(() => this.api.away(p.personId, day.date!, whole, times, seen)))) return;
    const now = this.person();
    if (now?.id !== d.id) return;
    // A note that is not saved yet stays.
    if (now.note === now.noteWas) this.person.set(undefined);
    else this.takeMark(this.rowOf(p));
  }
  protected async savePersonNote(p: TeamPerson): Promise<void> {
    const d = this.person();
    if (!d) return;
    const expectedVersion = d.note.trim() === p.note ? p.noteVersion : d.noteVersion;
    const { date } = this.shown();
    const note = { date, userId: p.userId, siteId: '', levelId: '', text: d.note, expectedVersion };
    if (!(await this.save(() => this.api.note(note)))) return;
    const now = this.person();
    if (now?.id !== d.id) return;
    // Ticks that are not saved yet stay.
    if (this.chosen(now) === now.seen || (now.windows.length === 0 && !now.whole && !now.seen))
      this.person.set(undefined);
    else this.takeNote(this.rowOf(p));
  }
  /** The row as it was read last. */
  private rowOf(p: TeamPerson): TeamPerson {
    return this.data()?.people.find((x) => x.personId === p.personId) ?? p;
  }
  protected substitute(at: string, d: TeamDuty, personId: string, anyway = false): Promise<boolean> {
    return this.save(
      () => this.api.substitute(this.data()!.date!, d.id, d.replacedId, personId, d.substituteId, anyway),
      `${at}-${d.id}`,
      () => this.substitute(at, d, personId, true),
    );
  }

  protected takeBack(x: TeamDropped): Promise<boolean> {
    return this.save(() => this.api.takeBack(this.data()!.date!, x.offeringId));
  }

  protected newMeeting(): void {
    const me = this.session.me()?.userId ?? '';
    this.meeting.set({ meetingId: '', version: 0n, title: '', from: '', until: '', people: me ? [me] : [] });
  }
  protected changeMeeting(m: TeamMeeting): void {
    const people = m.people.map((p) => p.id);
    this.meeting.set({
      meetingId: m.id,
      version: m.version,
      title: m.title,
      from: m.startsAt,
      until: m.endsAt,
      people,
    });
  }
  protected setMeeting(part: Partial<MeetingDraft>): void {
    this.meeting.update((m) => m && { ...m, ...part });
  }
  protected async saveMeeting(anyway = false): Promise<void> {
    const m = this.meeting();
    if (!m) return;
    if (!m.title.trim() || !m.from || (m.until && m.until <= m.from) || m.people.length === 0) {
      this.notSaved.set(this.i18n.t('epochs.td.meeting.fields'));
      return;
    }
    const { date } = this.shown();
    const request = {
      meetingId: m.meetingId,
      expectedVersion: m.version,
      date,
      startsAt: m.from,
      endsAt: m.until,
      title: m.title,
      userIds: [...m.people],
      anyway,
    };
    const saved = await this.save(
      () => this.api.meeting(request),
      'meeting',
      () => this.saveMeeting(true),
    );
    if (saved) this.meeting.set(undefined);
  }
  protected async removeMeeting(m: TeamMeeting): Promise<void> {
    if (await this.save(() => this.api.removeMeeting(m.id, this.meeting()?.version ?? m.version)))
      this.meeting.set(undefined);
  }

  protected async saveNote(): Promise<void> {
    const d = this.data()!;
    const mine = this.note();
    if (!mine) return;
    const expectedVersion = mine.text.trim() === d.note ? d.noteVersion : mine.version;
    const note = { date: d.date, userId: '', siteId: d.siteId, levelId: d.levelId, text: mine.text, expectedVersion };
    if (await this.save(() => this.api.note(note))) this.note.set(undefined);
  }
}

/** The note of a person as it stands now. */
function noteOf(p: TeamPerson): Pick<PersonDraft, 'note' | 'noteWas' | 'noteVersion'> {
  return { note: p.note, noteWas: p.note, noteVersion: p.noteVersion };
}

/** Today, at the site and the level chosen last; the server knows her own ones. */
function first(): GetTeamDayRequest {
  const [siteId = '', levelId = ''] = kept(PLACE).split('|');
  return { epochId: '', date: undefined, siteId, levelId };
}

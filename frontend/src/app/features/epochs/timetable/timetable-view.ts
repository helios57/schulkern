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
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import {
  FreeHint,
  GetTimetableResponse,
  ListFreeStudentsResponse,
  TimetableParticipant,
  TimetableSlot,
} from '../../../../gen/schulkern/epochs/v1/timetable';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { WayBack } from '../../../core/way-back';
import { value } from '../../../core/people/labels';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { Button } from '../../../ui/button';
import { Icon } from '../../../ui/icon';
import { offeringPriority } from '../priority';
import { hours, kindName, noHours } from '../teacher/labels';
import { DAYS, colourOf, slotText } from '../teacher/offering-labels';
import { ALL_FREE, FreeFilter, FreePerson, coachesOf, freeByWindow } from './free';
import { TimetableApi } from './timetable.api';
import { cellsOf, firstDay, Mark, marksOf, unplacedOf } from './timetable';

const LONG_DAYS: readonly I18nKey[] = ['plan.day.1', 'plan.day.2', 'plan.day.3', 'plan.day.4', 'plan.day.5'];

/**
 * *Nach Zeitfenstern*, the second view of *Angebote der Epoche* and of *Module suchen* (wish 356; REQ-CUST-ACAD-059; UJ-16.S67,
 * UJ-15.S58; boards Catalog and Browse): every released offering of an epoch on one time grid by weekday and window, in the
 * colour of its *Art*. A click opens an offering in place: its teachers, room and, for staff, the number of participants and
 * with another click their names. For staff each window of the grid also says who is free then (*Frei: 3*, wish 440; REQ-CUST-ACAD-089;
 * UJ-02.S114), narrowed by site, level and coach. From 900 px the weekdays stand side by side, below it one day shows at a time.
 */
@Component({
  selector: 'sk-timetable',
  imports: [RouterLink, Button, Icon],
  templateUrl: './timetable-view.html',
  host: { class: 'sk-vstack' },
  providers: [TimetableApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TimetableView {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(TimetableApi);

  /** The epoch; empty for the one being planned. */
  readonly epochId = input('');
  /** The time grid; empty for the first one shown. */
  readonly gridId = input('');
  /** The student whose view it is; empty for the caller's own. */
  readonly studentId = input('');
  /** Where *Angebot öffnen* leads: the ID follows. */
  readonly link = input.required<string>();
  /** Moves when an offering or a plan of the page changed: the timetable loads again. */
  readonly changes = input(0);
  /** The grid one picked. */
  readonly gridPicked = output<string>();

  protected readonly value = value;
  protected readonly days = DAYS;
  protected readonly weekdays = [1, 2, 3, 4, 5];
  protected readonly colourOf = colourOf;
  protected readonly slotText = (o: Offering) => slotText(this.i18n, o);
  protected readonly answer = signal<GetTimetableResponse | null>(null);
  protected readonly failed = signal(false);
  /** The grids to choose from and the one asked for: they stay while the timetable of one does not load. */
  protected readonly grids = signal<GetTimetableResponse['grids']>([]);
  protected readonly shownGrid = computed(() => this.answer()?.gridId ?? this.gridId());
  protected readonly empty = computed(() => this.answer()?.offerings.length === 0);
  protected readonly unplaced = computed(() => {
    const t = this.answer();
    return t ? unplacedOf(t) : [];
  });

  /** The offerings the student is in or waits for. */
  protected readonly marks = computed(() => {
    const t = this.answer();
    return t ? marksOf(t) : new Map<string, Mark>();
  });

  /** The weekday a phone shows; 0 until one is picked. */
  private readonly picked = signal(0);
  protected readonly day = computed(() => this.picked() || (this.answer() ? firstDay(this.answer()!) : 1));
  /** The open offering, by its window and ID (an offering over two windows stands in both). */
  protected readonly open = signal('');
  protected readonly names = signal<readonly TimetableParticipant[] | null>(null);
  protected readonly namesFailed = signal(false);
  protected readonly priority = (o: Offering) => offeringPriority(this.i18n, o);

  /** Who is free, for the staff view only: the server gives it to nobody else. */
  protected readonly free = signal<ListFreeStudentsResponse | null>(null);
  protected readonly freeFailed = signal(false);
  /** The epoch and the grid that `free` is of. */
  private freeOf = '';
  private readonly freeFilter = signal<FreeFilter>(ALL_FREE);
  protected readonly coaches = computed(() => (this.free() ? coachesOf(this.free()!) : []));
  /** The filter without a choice that this grid does not have. */
  protected readonly shownFilter = computed<FreeFilter>(() => {
    const f = this.freeFilter();
    const known = (id: string, list: readonly { id: string }[]) => (list.some((x) => x.id === id) ? id : '');
    return {
      site: known(f.site, this.free()?.sites ?? []),
      level: known(f.level, this.free()?.levels ?? []),
      coach: known(f.coach, this.coaches()),
    };
  });
  private readonly freeWindows = computed(() =>
    this.free() ? freeByWindow(this.free()!, this.shownFilter()) : new Map<string, readonly FreePerson[]>(),
  );
  /** The offering whose names are shown or asked for, and the number of the question. */
  private named = '';
  private asked = 0;

  private readonly request = computed(() => ({
    epochId: this.epochId(),
    gridId: this.gridId(),
    studentId: this.studentId(),
  }));
  private readonly loads = new SingleFlight(() => this.fetch());
  /** The PDF, for the button in the head of the page around it: beside the one of the list, at the same place (report 481). */
  readonly printable = computed(() => !!this.answer());
  readonly makePdf = () => this.api.pdf({ ...this.request(), gridId: this.answer()?.gridId ?? this.gridId() });

  constructor() {
    const wayBack = inject(WayBack);
    wayBack.keep('timetable.day', this.picked);
    wayBack.keep('timetable.free', this.freeFilter);
    effect(() => {
      this.request();
      this.changes();
      this.api.changes();
      untracked(() => void this.loads.run());
    });
  }

  private async fetch(): Promise<void> {
    const request = this.request();
    try {
      const answer = await this.api.get(request);
      // A late answer for another epoch or grid is dropped: its own load follows.
      if (request !== this.request()) return;
      // The numbers of another epoch or grid never stand in this one.
      const shows = `${answer.epoch?.id}.${answer.gridId}`;
      if (shows !== this.freeOf) {
        this.freeOf = shows;
        this.free.set(null);
        if (this.open().startsWith('free.')) this.open.set('');
      }
      this.answer.set(answer);
      this.grids.set(answer.grids);
      this.failed.set(false);
      if (answer.participants) await this.loadFree(request, answer);
      // The names somebody looks at follow the numbers beside them.
      const shown = answer.offerings.find((o) => o.id === this.named);
      if (shown) void this.showNames(shown);
    } catch (error) {
      if (request !== this.request()) return;
      if (request.gridId && error instanceof GrpcError && error.code === GrpcStatus.NOT_FOUND) {
        // The picked grid is not shown any more (its unlock was taken back, or it is gone): the first one shown takes its place.
        this.pickGrid('');
        return;
      }
      console.warn('the timetable did not load', error);
      this.answer.set(null);
      this.failed.set(true);
    }
  }

  private async loadFree(request: object, answer: GetTimetableResponse): Promise<void> {
    try {
      const free = await this.api.free(answer.epoch?.id ?? '', answer.gridId);
      if (request !== this.request()) return;
      this.free.set(free);
      this.freeFailed.set(false);
    } catch (error) {
      if (request !== this.request()) return;
      console.warn('who is free did not load', error);
      this.free.set(null);
      this.freeFailed.set(true);
    }
  }

  /** Who is free in a window; undefined for a window without the line (a fixed block, an extra window, the view of a family). */
  protected freeIn(slot: TimetableSlot): readonly FreePerson[] | undefined {
    return slot.position > 0 && !slot.fixedLabel
      ? this.freeWindows().get(`${slot.weekday}.${slot.position}`)
      : undefined;
  }

  protected narrow(change: Partial<FreeFilter>): void {
    this.freeFilter.set({ ...this.shownFilter(), ...change });
  }

  /** "OS 7/8 · Coach: Lukas Meier". */
  protected whose(p: FreePerson): string {
    const coach = p.student.coachName
      ? this.i18n.t('plan.free.by', { name: p.student.coachName })
      : this.i18n.t('plan.free.noCoach');
    return [p.student.className, coach].filter((t) => t).join(' · ');
  }

  /** "Warteliste: Robotik". */
  protected hint(h: FreeHint): string {
    return this.i18n.t(h.rejected ? 'plan.free.rejected' : 'plan.free.waitlist', { title: h.title });
  }

  protected cells(weekday: number) {
    const t = this.answer();
    return t ? cellsOf(t, weekday) : [];
  }

  protected dayName(weekday: number): string {
    return this.i18n.t(LONG_DAYS[weekday - 1]);
  }

  protected pickDay(weekday: number): void {
    this.picked.set(weekday);
  }

  protected pickGrid(id: string): void {
    this.named = '';
    this.open.set('');
    this.gridPicked.emit(id);
  }

  /** "Robotik-Labor · G1". */
  protected title(o: Offering): string {
    const group = o.fields?.groupLabel ?? '';
    return group ? `${o.moduleTitle} · ${group}` : o.moduleTitle;
  }

  /** "Atelier · Ruth Ammann". */
  protected where(o: Offering): string {
    return [o.roomName, o.teacherNames.join(', ')].filter((t) => t).join(' · ');
  }

  /** "1,5 WS · Input"; without weekly hours only the *Art*. */
  protected kind(o: Offering): string {
    const art = o.typeLabel || kindName(this.i18n, o.moduleKind);
    return noHours(o.moduleKind) || o.workloadTenths === 0
      ? art
      : `${this.i18n.t('modules.ws', { n: hours(this.i18n, o.workloadTenths) })} · ${art}`;
  }

  /** *Du bist eingeschrieben.*, for a guardian *Nora ist eingeschrieben.* */
  protected sentence(m: Mark): string {
    const name = this.answer()?.childName ?? '';
    return name ? this.i18n.t(m.child, { name }) : this.i18n.t(m.own);
  }

  /** "12 eingeschrieben · 3 angefragt". */
  protected people(o: Offering): string {
    const parts = [this.i18n.t('plan.timetable.enrolled', { n: o.enrolled })];
    if (o.requested > 0) parts.push(this.i18n.t('plan.timetable.requested', { n: o.requested }));
    return parts.join(' · ');
  }

  /** "Aula · Daniel Ryser · 1 WS · Input" of an offering without a fixed time. */
  protected unplacedLine(o: Offering): string {
    return [this.where(o), this.kind(o)].filter((t) => t).join(' · ');
  }

  protected toggle(key: string): void {
    this.named = '';
    this.names.set(null);
    this.namesFailed.set(false);
    this.open.set(this.open() === key ? '' : key);
  }

  /** *Namen zeigen*: the participants of the open offering, read again when the timetable loads again. */
  protected async showNames(o: Offering): Promise<void> {
    this.named = o.id;
    const ask = ++this.asked;
    // A late answer is dropped: another offering is open, or a newer question is on its way.
    const late = () => ask !== this.asked || this.named !== o.id;
    try {
      const names = await this.api.participants(o.id);
      if (late()) return;
      this.names.set(names);
      this.namesFailed.set(false);
    } catch (error) {
      if (late()) return;
      console.warn('the participants did not load', error);
      this.names.set(null);
      this.namesFailed.set(true);
    }
  }
}

import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  linkedSignal,
  output,
  signal,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError } from 'nggorpc';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { MissingOutcome } from '../../../gen/schulkern/safety/v1/missing';
import { RollCallEntry, RollCallList, RollCallState } from '../../../gen/schulkern/safety/v1/roll_call';
import { I18n } from '../../core/i18n/i18n';
import { ListSearch } from '../../core/lists/search';
import { checked, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { ChildWindow } from './child-window';
import { RollDesk, withSteps } from './roll-desk';
import { RollApi } from './roll.api';

const { ROLL_CALL_STATE_OPEN, ROLL_CALL_STATE_HERE, ROLL_CALL_STATE_MISSING, ROLL_CALL_STATE_EXCUSED } = RollCallState;

/** Whom the end of the list makes missing: marked so, or open, not expected later and without an answer. */
export const lost = (e: RollCallEntry): boolean =>
  e.state === ROLL_CALL_STATE_MISSING || (e.state === ROLL_CALL_STATE_OPEN && e.from === '' && !e.accounted);

/**
 * The check-in of a level (board RollCall; UJ-09.S1, S11, S50, S98): a tap on the box of a child says that she is there, and takes it back; *e* stands in place of
 * the box of whoever is reported absent. *Fertig* makes the others missing, after a look at their names. On a finished list a missing child can still arrive, and
 * one who was there can be gone.
 */
@Component({
  selector: 'sk-roll-list',
  imports: [Button, ChildWindow, Chip, Field, Icon, Input, RouterLink],
  templateUrl: './roll-list.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RollList {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(RollApi);
  protected readonly desk = inject(RollDesk);
  private readonly me = inject(SessionStore).name;
  protected readonly value = value;
  protected readonly checked = checked;

  readonly list = input.required<RollCallList>();
  readonly day = input.required<LocalDate>();
  readonly part = input.required<number>();
  readonly siteId = input.required<string>();
  /** The time of the answer, "HH:MM". */
  readonly clock = input.required<string>();
  readonly search = input.required<ListSearch>();
  /** Who is expected at the moment that the page shows: the ones that its numbers count. */
  readonly now = input<ReadonlySet<string>>(new Set());
  /** Whether the numbers of the page mean something at the moment (not before and after school). */
  readonly numbers = input(true);
  /** The list is of today: it can still be finished. */
  readonly today = input(true);
  /** Something was saved: the page reads the lists again. */
  readonly changed = output<void>();

  private readonly key = computed(() => `${this.list().levelId} ${this.part()} ${this.list().done}`);
  protected readonly busy = signal(false);
  protected readonly failed = signal('');
  /** *Fertig* asks first: the names of whoever is missing stand open. */
  protected readonly asking = linkedSignal<string, boolean>({ source: this.key, computation: () => false });
  /** *Ein Kind fehlt seither* on a finished list: whom, and where she was seen last. */
  protected readonly gone = linkedSignal<string, { studentId: string; lastSeen: string } | undefined>({
    source: this.key,
    computation: () => undefined,
  });
  /** *Fehlt* beside an open child on a finished list: it asks once more. */
  protected readonly lacking = linkedSignal<string, string>({ source: this.key, computation: () => '' });
  /** The missing child who has arrived, and since when. */
  protected readonly arriving = linkedSignal<string, { studentId: string; time: string; wrong: boolean } | undefined>({
    source: this.key,
    computation: () => undefined,
  });
  protected readonly window = signal<RollCallEntry | undefined>(undefined);

  protected readonly entries = computed(() => {
    const steps = this.desk.of(this.day(), this.part());
    return this.list().entries.map((e) => withSteps(e, steps, this.me()));
  });
  protected readonly shown = computed(() =>
    this.search()
      .find(this.entries(), (e) => [e.name, this.list().levelName])
      .map((e) => ({ ...e, meta: this.meta(e) })),
  );
  protected readonly missing = computed(() => this.entries().filter(lost));
  /** Two people contradict each other about them: whoever finishes the list says first which holds. */
  protected readonly differing = computed(() => this.entries().filter((e) => this.differs(e)));
  /** Who may be reported as gone: whoever was there. */
  protected readonly here = computed(() => this.entries().filter((e) => e.state === ROLL_CALL_STATE_HERE));
  protected readonly status = computed(() => {
    const l = this.list();
    if (l.done) return this.i18n.t('roll.done', { time: l.done, name: l.doneBy });
    if (!this.numbers()) return '';
    const all = this.entries().filter((e) => e.state !== ROLL_CALL_STATE_EXCUSED && e.state < 5);
    const n = all.filter((e) => e.state === ROLL_CALL_STATE_HERE).length;
    return this.i18n.t('roll.count', { n, of: all.length });
  });

  private meta(e: RollCallEntry): string {
    const t = this.i18n;
    return [
      e.arrived && t.t('roll.arrived', { time: e.arrived }),
      e.state === ROLL_CALL_STATE_EXCUSED && t.t('roll.excused'),
      e.missedBy && !e.seenBy && t.t('roll.marked', { name: e.missedBy, time: e.missed }),
      e.state === RollCallState.ROLL_CALL_STATE_AWAY && t.t('attendance.note.trip'),
      e.from && t.t('attendance.note.from', { time: e.from }),
      e.until && t.t('attendance.note.until', { time: e.until }),
      this.answer(e),
      e.by && t.t('roll.by', { name: e.by, time: e.clock }),
    ]
      .filter(Boolean)
      .join(' · ');
  }

  /** Her case of today was closed with where she is: whoever finishes the next list has to know it before the parents are alarmed again. */
  protected answer(e: RollCallEntry): string {
    if (!e.answered) return '';
    const excused = e.answer === MissingOutcome.MISSING_OUTCOME_EXCUSED;
    return this.i18n.t(excused ? 'roll.answer.excused' : 'roll.answer.parent', { time: e.answered });
  }

  protected differs(e: RollCallEntry): boolean {
    return e.seenBy !== '';
  }
  protected differ(e: RollCallEntry): string {
    return this.i18n.t('roll.differ', {
      name: e.name,
      seenBy: e.seenBy,
      seen: e.seen,
      missedBy: e.missedBy,
      missed: e.missed,
    });
  }
  /** What holds of a child about whom two people contradict each other. */
  protected decide(e: RollCallEntry, here: boolean): void {
    this.say(e, here ? ROLL_CALL_STATE_HERE : ROLL_CALL_STATE_MISSING, { decides: true });
  }

  /** Who hears of a report on the finished list: nobody alarms the parents of a child who is excused at this moment but somebody of the team. */
  protected told(e: RollCallEntry | undefined): string {
    if (this.list().parentsWait) return this.i18n.t('roll.ask.team');
    if (e?.awayNow) return this.i18n.t('roll.ask.away');
    return this.i18n.t(e && !e.wasHere ? 'roll.ask.parents' : 'roll.gone.told');
  }
  protected readonly goneChild = computed(() => this.entries().find((e) => e.studentId === this.gone()?.studentId));

  protected readonly states = RollCallState;

  protected isHere(e: RollCallEntry): boolean {
    return e.state === ROLL_CALL_STATE_HERE;
  }

  private say(
    e: RollCallEntry,
    state: RollCallState,
    more: { arrived?: string; lastSeen?: string; decides?: boolean } = {},
  ): void {
    this.failed.set('');
    const mark = {
      studentId: e.studentId,
      state,
      arrived: more.arrived ?? '',
      lastSeen: more.lastSeen ?? '',
      replaces: e.marks,
      decides: more.decides ?? false,
    };
    void this.desk.add(this.day(), this.part(), mark, e.name);
  }

  /** A tap on the box, while the list is open. */
  protected tap(e: RollCallEntry): void {
    if (!this.isHere(e)) this.say(e, ROLL_CALL_STATE_HERE);
    // Where everybody is there by default, a tap says that she is missing; where she was open before, it only takes the tick back.
    else this.say(e, this.list().ticking || e.startsOpen ? ROLL_CALL_STATE_OPEN : ROLL_CALL_STATE_MISSING);
  }

  protected late(e: RollCallEntry, arrived: string): void {
    this.window.set(undefined);
    this.say(e, ROLL_CALL_STATE_HERE, { arrived });
  }

  protected arrive(e: RollCallEntry): void {
    this.arriving.set({ studentId: e.studentId, time: this.clock(), wrong: false });
  }
  protected arrived(e: RollCallEntry): void {
    const { time } = this.arriving()!;
    if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(time.trim())) {
      this.arriving.update((a) => a && { ...a, wrong: true });
      return;
    }
    this.arriving.set(undefined);
    this.say(e, ROLL_CALL_STATE_HERE, { arrived: time.trim() });
  }

  protected lacks(e: RollCallEntry): void {
    this.lacking.set('');
    this.say(e, ROLL_CALL_STATE_MISSING);
  }

  protected report(): void {
    const { studentId, lastSeen } = this.gone()!;
    const e = this.entries().find((x) => x.studentId === studentId);
    if (!e) return;
    this.gone.set(undefined);
    this.say(e, ROLL_CALL_STATE_MISSING, { lastSeen: lastSeen.trim() });
  }

  /** *Fertig*: at once when nobody is missing and nobody differs, else after the names. */
  protected async finish(sure: boolean): Promise<void> {
    if (this.busy()) return;
    if (!sure && this.missing().length + this.differing().length > 0) {
      this.asking.set(true);
      return;
    }
    this.busy.set(true);
    this.failed.set('');
    try {
      await this.api.finish({
        part: this.part(),
        siteId: this.siteId(),
        levelId: this.list().levelId,
        missingIds: this.missing().map((e) => e.studentId),
      });
      this.asking.set(false);
    } catch (error) {
      console.warn('the check-in was not finished', error);
      const why = error instanceof GrpcError ? error.message : '';
      this.failed.set(this.i18n.t(why === 'stale' ? 'roll.stale' : why === 'done' ? 'roll.already' : 'roll.failed'));
    } finally {
      this.busy.set(false);
      this.changed.emit();
    }
  }
}

import { DOCUMENT, NgComponentOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { CoachListChild, ListKind } from '../../../gen/schulkern/core/v1/lists';
import type { YearStudentSave } from '../../../gen/schulkern/core/v1/school_year';
import { PeopleSearch } from './people-search';
import { ListSearch } from './search';
import { YearPart } from '../../../gen/schulkern/core/v1/year_parts';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { checked, numericDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { saveFile } from '../save-file';
import { coachChoice, coachGroups } from './coach-list';
import { KeptChoice, oneAtATime } from './kept-choice';
import { CoachList, ListsApi } from './lists.api';
import { NextCoach, nextYear, askedYear, yearIsGone } from './next-year';
import { PeopleTabs } from './people-tabs';
import { PlaceFilter, placeLine, shownChoice } from './place-filter';

/** A change of a coach that can still be undone. */
interface Changed {
  readonly studentId: string;
  readonly name: string;
  readonly moveId: string;
  readonly coachId: string;
  readonly from: string;
  readonly to: string;
  readonly hadCoach: boolean;
  /** In the year in preparation: the way back, which nobody hears of. */
  readonly next?: { readonly yearId: string; readonly save: YearStudentSave };
}

const REFUSED: Readonly<Record<string, I18nKey>> = {
  moved_again: 'lists.coaches.movedAgain',
  undo_over: 'lists.coaches.undoOver',
};

/**
 * *Mein Coach ist:* (board CoachList; REQ-CUST-GOV-065; UJ-17.S128, S129, E128, E129): the children of a school year under their coach, for the team and as a
 * printout for the wall. The office changes a coach in the row of the child; for a minute she can undo it, and the notices leave only after it.
 */
@Component({
  selector: 'sk-coach-list-page',
  imports: [Button, Chip, Icon, LeaveQuestion, NgComponentOutlet, PeopleSearch, PeopleTabs, PlaceFilter],
  providers: [Leave, NextCoach],
  templateUrl: './coach-list.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CoachListPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ListsApi);
  private readonly nextCoach = inject(NextCoach);
  private readonly session = inject(SessionStore);
  private readonly document = inject(DOCUMENT);
  private readonly leave = inject(Leave);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly search = new ListSearch();
  private readonly undoButton = viewChild<ElementRef<HTMLButtonElement>>('undoButton');

  protected readonly list = signal<CoachList | null>(null);
  protected readonly failed = signal(false);
  protected readonly yearId = signal(askedYear());
  protected readonly coachId = signal('');
  protected readonly kept = new KeptChoice((c) => this.api.choose(ListKind.LIST_KIND_COACHES, c));
  /** *Nachricht zum nächsten Wechsel*: it goes with the notices of the next change. */
  protected readonly message = signal('');
  protected readonly busy = signal(false);
  protected readonly changed = signal<Changed | null>(null);
  /** What just happened, said aloud. */
  protected readonly note = signal('');
  protected readonly problem = signal('');
  protected readonly paged = signal(false);
  protected readonly printing = signal(false);
  protected readonly notPrinted = signal(false);

  protected readonly choice = computed(() => {
    const l = this.list();
    return shownChoice(this.kept.picked(), l?.head.sites ?? [], l?.head.levels ?? [], l?.children ?? []);
  });
  /** The coaches to narrow the list to: those with children at the site and of the level. */
  protected readonly coaches = computed(() => {
    const l = this.list();
    if (!l) return [];
    const here = coachGroups(l.children, l.coaches, { ...this.choice(), coachId: '' }).filter((g) => g.id);
    return here.map((g) => ({ id: g.id, name: l.coaches.find((c) => c.userId === g.id)!.name }));
  });
  protected readonly coach = computed(() =>
    this.coaches().some((c) => c.id === this.coachId()) ? this.coachId() : '',
  );
  private readonly all = computed(() => {
    const l = this.list();
    return l ? coachGroups(l.children, l.coaches, { ...this.choice(), coachId: this.coach() }) : [];
  });
  /** What the search leaves: a coach who is found by her own name keeps all her children. */
  protected readonly groups = computed(() =>
    this.all()
      .map((g) => ({
        ...g,
        children: this.search.find(g.children, (c) => [c.name, c.lastName, c.className, this.nameOf(g.id)]),
      }))
      .filter((g) => g.children.length > 0),
  );
  protected readonly shown = computed(() => this.groups().reduce((n, g) => n + g.children.length, 0));
  protected readonly of = computed(() => this.all().reduce((n, g) => n + g.children.length, 0));
  /** A printout has no children without a coach. */
  protected readonly printable = computed(() => this.groups().some((g) => g.id));
  protected readonly year = computed(() => {
    const l = this.list();
    return l?.years.find((y) => y.id === l.yearId)?.name ?? '';
  });
  protected readonly next = nextYear(YearPart.YEAR_PART_COACHES, this.list, this.year, () =>
    (this.list()?.children ?? []).map((c) => ({
      id: c.studentId,
      about: c.name,
      line: `${c.name}, ${this.nameOf(c.coachUserId)}`,
    })),
  );
  protected readonly printed = computed(() =>
    [
      this.year(),
      this.next.on() ? this.i18n.t('lists.prepared') : '',
      this.i18n.t('lists.asOf', { date: numericDate(this.session.me()?.today) }),
      placeLine(this.i18n, this.choice(), this.list()?.head),
    ]
      .filter(Boolean)
      .join(' · '),
  );

  private readonly load = oneAtATime(async () => {
    const year = this.yearId();
    try {
      const list = await this.api.coaches(year);
      if (year !== this.yearId()) return;
      this.list.set(list);
      this.failed.set(false);
      this.kept.open(list.head.scope);
    } catch (error) {
      if (year === this.yearId() && yearIsGone(error, this.yearId)) return;
      console.warn('the coach list did not load', error);
      this.failed.set(true);
    }
  });

  constructor() {
    effect(() => {
      this.api.changes();
      this.yearId();
      untracked(() => void this.load());
    });
    // The row of the child moved to another coach: the focus goes to the way back.
    effect(() => {
      if (this.changed()) this.undoButton()?.nativeElement.focus();
    });
  }

  protected children(n: number): string {
    return this.i18n.t(n === 1 ? 'lists.count.one' : 'lists.count.other', { n });
  }

  protected options(child: CoachListChild) {
    return coachChoice(child, this.list()?.coaches ?? []);
  }

  private nameOf(coachId: string): string {
    const coach = this.list()?.coaches.find((c) => c.userId === coachId);
    return coach?.name ?? this.i18n.t('lists.coaches.none');
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  /** A feedback she types on the year in preparation asks first. */
  protected async chooseYear(event: Event): Promise<void> {
    const select = event.target as HTMLSelectElement;
    const id = select.value;
    if (!(await this.leave.mayLeave())) {
      select.value = this.list()?.yearId ?? '';
      return;
    }
    this.changed.set(null);
    this.note.set('');
    this.yearId.set(id);
  }

  protected async change(child: CoachListChild, event: Event): Promise<void> {
    const select = event.target as HTMLSelectElement;
    const coachId = select.value;
    if (this.busy() || !coachId || coachId === child.coachUserId) return;
    const [from, to] = [this.nameOf(child.coachUserId), this.nameOf(coachId)];
    const yearId = this.next.on() ? this.list()!.yearId : '';
    this.start();
    try {
      const save = yearId ? await this.nextCoach.set(yearId, child.studentId, coachId) : undefined;
      const moveId = save ? '' : await this.api.moveCoach(child.studentId, coachId, this.message().trim());
      if (!save) this.message.set('');
      await this.load();
      this.changed.set({
        studentId: child.studentId,
        name: child.name,
        moveId,
        coachId,
        from,
        to,
        hadCoach: !!child.coachUserId,
        next: save && { yearId, save },
      });
      this.note.set(this.i18n.t('lists.coaches.moved', { name: child.name, from, to }));
    } catch (error) {
      console.warn('the coach was not changed', error);
      this.problem.set(this.i18n.t('lists.coaches.failed'));
      await this.load();
      // Refused: the select shows who is her coach, not who was tried.
      select.value = child.coachUserId;
    } finally {
      this.busy.set(false);
    }
  }

  protected async undo(): Promise<void> {
    const c = this.changed();
    if (!c || this.busy()) return;
    this.start();
    try {
      let pending = false;
      if (c.next) await this.nextCoach.save(c.next.yearId, c.next.save);
      else pending = await this.api.undoCoach(c.studentId, c.moveId, c.coachId);
      const key = pending ? 'undonePending' : c.hadCoach ? 'undone' : 'undoneNone';
      this.note.set(this.i18n.t(`lists.coaches.${key}`, { name: c.name, coach: c.from }));
    } catch (error) {
      console.warn('the change was not undone', error);
      const known =
        error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION
          ? REFUSED[error.message]
          : error instanceof GrpcError && error.code === GrpcStatus.ABORTED
            ? REFUSED['moved_again']
            : undefined;
      this.problem.set(this.i18n.t(known ?? 'lists.coaches.failed'));
    } finally {
      await this.load();
      this.busy.set(false);
    }
  }

  private start(): void {
    this.busy.set(true);
    this.changed.set(null);
    this.note.set('');
    this.problem.set('');
  }

  protected async pdf(): Promise<void> {
    const l = this.list();
    if (!l || this.printing() || !this.printable()) return;
    this.printing.set(true);
    this.notPrinted.set(false);
    try {
      const search = this.search.printed(this.groups().flatMap((g) => g.children.map((c) => c.studentId)));
      saveFile(this.document, await this.api.coachesPdf(l.yearId, this.choice(), this.coach(), this.paged(), search));
    } catch (error) {
      console.warn('the coach list was not exported', error);
      this.notPrinted.set(true);
    } finally {
      this.printing.set(false);
    }
  }
}

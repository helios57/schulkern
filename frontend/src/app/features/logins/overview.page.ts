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
import { GrpcStatus } from 'nggorpc';
import type { ListLoginsResponse } from '../../../gen/schulkern/logins/v1/logins';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { StepUp, StepUpCancelled } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { KeptChoice } from '../../core/lists/kept-choice';
import { PlaceChoice, PlaceFilter, shownChoice } from '../../core/lists/place-filter';
import { numericDate, value } from '../../core/people/labels';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { ChildLogins, refusedFor } from './child-logins';
import { DemoWarning } from './demo-warning';
import { LeaveQuestion, Leave } from '../../core/leave';
import { OTHERS_FROM, Narrowed, classesOf, fullOf, shownStudents } from './list';
import { LoginsApi } from './logins.api';
import { PrintHint } from './print-hint';

/**
 * *Passwörter Übersicht* for the school (boards Logins, LoginsPhone; UJ-17.S132, S134, E130, E133): the children the reader may open, by site, level,
 * class and name, one opened at a time. A teacher's search also names a child she may not open, with the sentence who helps. The office prints the slips
 * of a class. Who may what is the server's answer, asked anew with every change, whenever the page is looked at again and for every password.
 */
@Component({
  selector: 'sk-logins-page',
  imports: [
    Button,
    ChildLogins,
    Chip,
    DemoWarning,
    Field,
    Icon,
    Input,
    LeaveQuestion,
    PeopleSearch,
    PlaceFilter,
    PrintHint,
    RouterLink,
  ],
  templateUrl: './overview.page.html',
  providers: [Leave],
  host: { class: 'sk-page sk-lg-private', '(document:visibilitychange)': 'back()' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LoginsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LoginsApi);
  private readonly stepUp = inject(StepUp);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly search = new ListSearch();

  protected readonly data = signal<ListLoginsResponse | null>(null);
  protected readonly failed = signal(false);
  /** The site and the level are kept for her on the server, the class and the name only while the page is open. */
  protected readonly kept = new KeptChoice((c) => this.api.choose(c));
  private readonly within = signal({ classId: '' });
  protected readonly narrowed = computed<Narrowed>(() => ({
    ...shownChoice(this.kept.picked(), this.data()?.sites ?? [], this.data()?.levels ?? [], this.readable()),
    ...this.within(),
    text: this.search.text(),
  }));
  /** How many children the search looks through: from two letters on also those whose logins somebody else keeps. */
  protected readonly placed = computed(() => {
    const others = this.search.text().trim().length >= OTHERS_FROM;
    const all = (this.data()?.students ?? []).map((s) => ({ ...s, readable: s.readable || others }));
    return shownStudents(all, { ...this.narrowed(), text: '' }).length;
  });
  private readonly leave = inject(Leave);
  /** The child whose logins are open. */
  protected readonly open = signal('');
  /** A child was open whom she may not open any more. */
  protected readonly lost = signal(false);
  protected readonly busy = signal(false);
  /** After the slips of a class: the children without one. The file itself is not kept. */
  protected readonly printed = signal<readonly string[] | null>(null);
  /** The children of the class whose logins she may not open herself. */
  protected readonly barred = signal<readonly string[]>([]);
  protected readonly nothing = signal(false);

  protected readonly readable = computed(() => (this.data()?.students ?? []).filter((s) => s.readable));
  protected readonly canEnter = computed(() => this.readable().some((s) => s.writable));
  protected readonly classes = computed(() => classesOf(this.readable(), this.narrowed()));
  protected readonly printClass = computed(() =>
    this.data()?.canPrintClass ? this.classes().find((c) => c.id === this.narrowed().classId) : undefined,
  );
  /** The children of the choice, and the open one while something is typed there: a filter loses nothing. */
  private readonly shown = computed(() => {
    const all = this.data()?.students ?? [];
    const found = new Set(shownStudents(all, this.narrowed()).map((s) => s.id));
    return all.filter((s) => found.has(s.id) || (s.id === this.open() && this.leave.dirty()));
  });
  protected readonly rows = computed(() =>
    this.shown().map((s) => ({
      id: s.id,
      name: `${s.lastName} ${s.firstName}`,
      className: s.className,
      readable: s.readable,
      state: s.logins.length === 0 ? this.i18n.t('logins.state.none') : this.i18n.t('logins.state', fullOf(s)),
      left: s.leftOn ? this.i18n.t('logins.left', { date: numericDate(s.leftOn) }) : '',
      deleted: s.deletedOn ? this.i18n.t('logins.deletedOn', { date: numericDate(s.deletedOn) }) : '',
    })),
  );

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
    effect(() => {
      this.search.text();
      untracked(() => this.narrow({}));
    });
  }

  /** A page that was left open shows whom she may open now when she comes back to it: an epoch may be over by then. */
  protected back(): void {
    if (this.document.visibilityState === 'visible') void this.load();
  }

  private latest = 0;
  protected async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.list();
      if (call !== this.latest) return;
      this.kept.open(answer.scope);
      this.data.set(answer);
      this.failed.set(false);
      if (this.open() && !answer.students.some((s) => s.id === this.open() && s.readable)) this.end();
    } catch {
      if (call === this.latest) this.failed.set(true);
    }
  }

  /** The right to the open child has ended: she is closed, and the sentence stays until another child is opened. */
  protected end(): void {
    this.open.set('');
    this.lost.set(true);
  }

  protected place(choice: PlaceChoice): void {
    void this.kept.pick({ siteId: choice.siteId, levelId: choice.levelId });
    this.narrow({ classId: '' });
  }

  protected narrow(change: Partial<{ classId: string }>): void {
    this.within.update((n) => ({ ...n, ...change }));
    this.printed.set(null);
    this.nothing.set(false);
    // A child the filter hides is closed, not only out of sight.
    if (!this.rows().some((r) => r.id === this.open())) this.open.set('');
  }

  protected async toggle(id: string): Promise<void> {
    if (!(await this.leave.mayLeave())) return;
    this.lost.set(false);
    this.open.set(this.open() === id ? '' : id);
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  protected async print(classId: string): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    this.printed.set(null);
    this.nothing.set(false);
    try {
      const file = await this.stepUp.run(() => this.api.print({ classId }), 'logins.stepUp.printClass');
      saveFile(this.document, file);
      this.barred.set(file.barred);
      this.printed.set(file.without);
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      if (refusedFor(error, GrpcStatus.NOT_FOUND)) this.nothing.set(true);
      else this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}

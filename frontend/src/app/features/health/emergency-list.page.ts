import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  linkedSignal,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import type { ListSearch as Printed } from '../../../gen/schulkern/common/v1/types';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { StepUp, StepUpCancelled, needsStepUp } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { KeptChoice, oneAtATime } from '../../core/lists/kept-choice';
import { PeopleTabs } from '../../core/lists/people-tabs';
import { childRows } from '../../core/lists/phone-list';
import { PlaceFilter, placeLine, shownChoice } from '../../core/lists/place-filter';
import { checked, numericDate, value } from '../../core/people/labels';
import { officeView } from '../../core/people/office';
import { SessionStore } from '../../core/rpc/session.store';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { EmergencyListApi, EmergencyListData } from './emergency-list.api';
import { ImportantShown } from './important-text';
import { OutdatedLists } from './outdated-lists';

/** What is printed: the site, the level, the class and whether only the children with important information. */
interface Narrowed {
  readonly siteId: string;
  readonly levelId: string;
  readonly classId: string;
  readonly onlyImportant: boolean;
  /** What she searches for; the lists that hang on a wall have none. */
  readonly search?: Printed;
}

/**
 * *Notfallliste* (board EmergencyList; slice 9B.16; REQ-CUST-GOV-071; UJ-06.S82 to S84, E80): every child with whom to call and what is important
 * about her, to look up on the phone and to hang up as a PDF. The server sends the list once; the filters and the order work here. Opening and
 * printing ask for the second factor. When it is too old by the time something changes, the page says so instead of asking out of the blue.
 */
@Component({
  selector: 'sk-emergency-list-page',
  imports: [
    Button,
    Chip,
    Field,
    Icon,
    ImportantShown,
    Input,
    OutdatedLists,
    PeopleSearch,
    PeopleTabs,
    PlaceFilter,
    RouterLink,
  ],
  providers: [EmergencyListApi],
  templateUrl: './emergency-list.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EmergencyListPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EmergencyListApi);
  private readonly session = inject(SessionStore);
  private readonly stepUp = inject(StepUp);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly search = new ListSearch();

  protected readonly list = signal<EmergencyListData | null>(null);
  protected readonly failed = signal(false);
  /** She closed the question for the second factor: the list stays shut until she opens it. */
  protected readonly shut = signal(false);
  /** Something changed, and reading it needs the second factor again. */
  protected readonly old = signal(false);
  protected readonly kept = new KeptChoice((c) => this.api.choose(c));
  protected readonly byFirstName = signal(false);
  protected readonly only = signal(false);
  protected readonly printing = signal(false);
  protected readonly printed = signal('');
  protected readonly notPrinted = signal(false);

  protected readonly office = computed(() => officeView(this.session.view()));
  /** Whoever reads the page of a child gets there from her name. */
  protected readonly childPage = computed(() =>
    this.office() ? '/people' : this.session.view() === Role.ROLE_TEACHER ? '/student' : '',
  );
  protected readonly today = computed(() => numericDate(this.session.me()?.today));
  protected readonly rows = computed(() => {
    const children = this.list()?.children ?? [];
    const rows = childRows(
      children.map((c) => c.child!),
      () => '',
    );
    return rows.map((row, i) => ({
      ...row,
      firstName: children[i]!.child!.firstName,
      className: children[i]!.child!.className,
      classId: children[i]!.classId,
      important: children[i]!.important,
      info: { text: children[i]!.text, unreadable: false, givenUp: false },
      reachable: row.private.length > 0 || row.mobile.length > 0 || row.persons.length > 0,
    }));
  });
  protected readonly choice = computed(() => {
    const head = this.list()?.head;
    return shownChoice(this.kept.picked(), head?.sites ?? [], head?.levels ?? [], this.rows());
  });
  private readonly there = computed(() => {
    const { siteId, levelId } = this.choice();
    return this.rows().filter((r) => (!siteId || r.siteId === siteId) && (!levelId || r.levelId === levelId));
  });
  private readonly by = computed(() => new Intl.Collator(this.i18n.locale(), { numeric: true }));
  /** The classes of the site and the level, by name. */
  protected readonly classes = computed(() =>
    [...new Map(this.there().map((r) => [r.classId, r.className]))]
      .map(([id, name]) => ({ id, name }))
      .sort((a, b) => this.by().compare(a.name, b.name)),
  );
  /** The class she chose; one that is not there any more is all of them. */
  protected readonly classId = linkedSignal<readonly { id: string }[], string>({
    source: this.classes,
    computation: (classes, was) => (classes.some((c) => c.id === was?.value) ? was!.value : ''),
  });
  protected readonly picked = computed(() =>
    this.there().filter((r) => (!this.classId() || r.classId === this.classId()) && (!this.only() || r.important)),
  );
  /** The search finds a child by herself and by whom to call. */
  protected readonly shown = computed(() => {
    const by = this.by();
    return [...this.search.find(this.picked(), (r) => [r.text.name, r.className])].sort(
      (a, b) => (this.byFirstName() && by.compare(a.firstName, b.firstName)) || by.compare(a.name, b.name),
    );
  });
  protected readonly count = computed(() => {
    const n = this.shown().length;
    return this.i18n.t(n === 1 ? 'lists.count.one' : 'lists.count.other', { n });
  });
  /**
   * Whether a print would hold a child whom she reads about only as a guardian does: the paper says her name and to ask in the office, and it is no list
   * to hang up. Such a child stands among those with important information too, so that nobody learns whether there is any.
   */
  protected readonly partly = computed(() => {
    const own = this.rows().filter((r) => r.own);
    return ({ siteId, levelId, classId }: Pick<Narrowed, 'siteId' | 'levelId' | 'classId'>) =>
      own.some(
        (r) =>
          (!siteId || r.siteId === siteId) &&
          (!levelId || r.levelId === levelId) &&
          (!classId || r.classId === classId),
      );
  });
  protected readonly partlyShown = computed(() => this.partly()({ ...this.choice(), classId: this.classId() }));
  /** The sites of a teacher whose school shows her no others, while she chose none of them: the list and the print hold only these. */
  protected readonly ownSites = computed(() => {
    const head = this.list()?.head;
    return head?.ownSiteOnly && !this.choice().siteId ? head.sites.map((s) => s.name).join(', ') : '';
  });
  protected readonly printLine = computed(() =>
    [this.ownSites(), placeLine(this.i18n, this.choice(), this.list()?.head), this.count()].filter(Boolean).join(' · '),
  );

  private latest = 0;

  private readonly load = oneAtATime(async () => {
    // Without the list nobody is asked twice: she opens it herself after she closed the question.
    if (this.shut()) return;
    const [first, call] = [this.list() === null, ++this.latest];
    try {
      this.show(call, await (first ? this.confirmed(() => this.api.list()) : this.api.list()));
    } catch (error) {
      if (error instanceof StepUpCancelled) this.shut.set(true);
      else if (needsStepUp(error)) this.old.set(true);
      else {
        console.warn('the emergency list did not load', error);
        this.failed.set(true);
      }
    }
  });

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private confirmed<T>(command: () => Promise<T>): Promise<T> {
    return this.stepUp.run(command, 'health.important.stepup');
  }

  /** Only the answer to the newest question is shown. */
  private show(call: number, list: EmergencyListData): void {
    if (call !== this.latest) return;
    this.list.set(list);
    this.failed.set(false);
    this.old.set(false);
    this.kept.open(list.head.scope);
  }

  /** Opens the list, or what changed in it, with the second factor. */
  protected async open(): Promise<void> {
    this.shut.set(false);
    const call = ++this.latest;
    try {
      this.show(call, await this.confirmed(() => this.api.list()));
    } catch (error) {
      if (error instanceof StepUpCancelled) {
        this.shut.set(this.list() === null);
        return;
      }
      console.warn('the emergency list did not load', error);
      this.failed.set(true);
    }
  }

  protected print(): Promise<void> {
    const search = this.search.printed(this.shown().map((r) => r.id));
    return this.pdf({ ...this.choice(), classId: this.classId(), onlyImportant: this.only(), search });
  }

  protected async pdf({ siteId, levelId, classId, onlyImportant, search }: Narrowed): Promise<void> {
    if (this.printing()) return;
    this.printing.set(true);
    this.notPrinted.set(false);
    this.printed.set('');
    try {
      const request = { siteId, levelId, classId, onlyImportant, byFirstName: this.byFirstName(), search };
      saveFile(this.document, await this.confirmed(() => this.api.print(request)));
      const partly = this.partly()({ siteId, levelId, classId });
      this.printed.set(
        this.i18n.t(
          search ? 'health.list.printed.search' : partly ? 'health.list.printed.partly' : 'health.list.printed',
        ),
      );
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      console.warn('the emergency list was not printed', error);
      this.notPrinted.set(true);
    } finally {
      this.printing.set(false);
    }
  }

  protected showAll(): void {
    this.search.text.set('');
    this.classId.set('');
    this.only.set(false);
    void this.kept.pick({ siteId: '', levelId: '' });
  }
}

import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  ChildListCell,
  ChildListCellState,
  ChildListColumn,
  ChildListColumnState,
  ChildListDefinition,
  ChildListOwnField,
  ChildListRow,
  ChildListShows,
  ChildListSummary,
  ChildListUnit,
  ListChildListsResponse,
} from '../../../gen/schulkern/core/v1/child_lists';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { StepUp, StepUpCancelled, needsStepUp } from '../auth/step-up';
import { focusAfterRender } from '../focus';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { KeptChoice, oneAtATime } from '../lists/kept-choice';
import { PeopleSearch } from '../lists/people-search';
import { PeopleTabs } from '../lists/people-tabs';
import { PlaceFilter, shownChoice } from '../lists/place-filter';
import { ListSearch } from '../lists/search';
import { value } from '../people/labels';
import { saveFile } from '../save-file';
import { WayBack } from '../way-back';
import { AskedList, ChildListsApi, WorkedOut } from './child-lists.api';
import { FillCell } from './fill-cell';
import { OwnFields } from './own-fields';
import { problemOf } from './problems';
import { RequestSlot } from './request-slot';
import { ShareList } from './share-list';

const CLASS = 'core.class';
/** The key of the column of an own field is this and its ID. */
const OWN = 'own.';
const S = ChildListCellState;

const SAYS: Partial<Record<ChildListCellState, I18nKey>> = {
  [S.CHILD_LIST_CELL_STATE_OPEN]: 'childlists.cell.open',
  [S.CHILD_LIST_CELL_STATE_UNREADABLE]: 'childlists.cell.unreadable',
  [S.CHILD_LIST_CELL_STATE_NO_RIGHT]: 'childlists.cell.noRight',
};

const same = (a: ChildListDefinition, b: ChildListDefinition): boolean =>
  JSON.stringify(ChildListDefinition.toJSON(a)) === JSON.stringify(ChildListDefinition.toJSON(b));

/**
 * *Eigene Listen* (boards ChildLists, ChildListsPhone, ChildListsPdf, ChildListRequest; slices 9B.21, 9B.22; REQ-CUST-GOV-090 to -094; UJ-17.S210 to S214, E210 to E216): a list of the
 * children from what the school knows, put together from fields, narrowed, ordered, grouped and counted, kept as an own list or, by the office, as a template.
 * An own list can have fields of its own, which the team fills in or the parents answer (RequestSlot). The server works every list out, with the rights of who asks; the page shows what comes back while somebody changes it. Live.
 */
@Component({
  selector: 'sk-child-list-page',
  imports: [
    Button,
    Field,
    FillCell,
    Icon,
    Input,
    LeaveQuestion,
    OwnFields,
    PeopleSearch,
    PeopleTabs,
    PlaceFilter,
    RequestSlot,
    ShareList,
  ],
  templateUrl: './child-list.page.html',
  host: { class: 'sk-page' },
  providers: [Leave],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChildListPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ChildListsApi);
  private readonly stepUp = inject(StepUp);
  private readonly document = inject(DOCUMENT);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  private readonly leave = inject(Leave);
  private readonly asksFor = inject(ActivatedRoute, { optional: true })?.snapshot.queryParamMap.get('list') ?? '';
  protected readonly value = value;
  protected readonly shows = ChildListShows;
  protected readonly states = ChildListColumnState;
  protected readonly openingId = this.api.openingId;

  protected readonly all = signal<ListChildListsResponse | null>(null);
  protected readonly out = signal<WorkedOut | null>(null);
  protected readonly failed = signal(false);
  /** The page shows an older state: it asked for the second factor again and did not get it. */
  protected readonly locked = signal(false);
  protected readonly kept = new KeptChoice((c) => this.api.choose(c));
  protected readonly search = new ListSearch();
  /** The ID of the list on the screen; '' for a new one. */
  protected readonly listId = signal('');
  private readonly saved = signal(ChildListDefinition.create());
  /** The version of the list that `saved` is: a change is made to this one, also when somebody else has saved meanwhile. */
  private version = 0n;
  protected readonly draft = signal(ChildListDefinition.create());
  protected readonly editing = signal(false);
  protected readonly removing = signal(false);
  protected readonly busy = signal(false);
  protected readonly done = signal('');
  protected readonly problem = signal('');

  protected readonly templates = computed(() => this.all()?.lists.filter((l) => l.template) ?? []);
  protected readonly own = computed(() => this.all()?.lists.filter((l) => !l.template) ?? []);
  protected readonly chosen = computed(() => this.all()?.lists.find((l) => l.id === this.listId()));
  protected readonly mayChange = computed(() => !!this.chosen()?.mayChange);
  /** The cell that is being filled in: the child, the field and whose answer it is. */
  protected readonly filling = signal('');
  protected readonly dirty = computed(() => !same(this.draft(), this.saved()));
  /** Every level is at every site: the server narrows the list. */
  protected readonly pairs = computed(() => {
    const head = this.all()?.head;
    return (head?.sites ?? []).flatMap((s) => (head?.levels ?? []).map((l) => ({ siteId: s.id, levelId: l.id })));
  });
  protected readonly choice = computed(() => {
    const head = this.all()?.head;
    return shownChoice(this.kept.picked(), head?.sites ?? [], head?.levels ?? [], this.pairs());
  });

  /** The columns as they are put together, each with what the server said about it. */
  protected readonly columns = computed(() => {
    const [table, fields] = [this.out()?.table, this.all()?.fields ?? []];
    const list = this.draft().columns;
    return list.map((c, at) => {
      const told = table?.columns.find((x) => c.key && x.key === c.key);
      return {
        at,
        c,
        name: c.key ? told?.heading || this.nameOf(c.key, fields) : c.heading,
        state: told?.state ?? ChildListColumnState.CHILD_LIST_COLUMN_STATE_SHOWN,
        sensitive: told?.sensitive ?? false,
        answers: (c.key === CLASS ? table?.classes : told?.answers) ?? [],
      };
    });
  });
  protected readonly placed = computed(() => this.columns().filter((c) => c.c.key !== CLASS));
  /** What the class is narrowed to, which is no column of its own. */
  protected readonly classFilter = computed(() => this.draft().columns.find((c) => c.key === CLASS)?.filter ?? []);
  /** The fields that are not on the list, block by block. */
  protected readonly offered = computed(() => {
    const taken = new Set(this.draft().columns.map((c) => c.key));
    const blocks = new Map<string, { key: string; name: string; sensitive: boolean }[]>();
    const own = this.draft().fields.map((f) => ({ key: OWN + f.id, name: f.name, sensitive: false }));
    const free = own.filter((f) => !taken.has(f.key));
    if (free.length > 0) blocks.set(this.i18n.t('childlists.fields'), free);
    for (const f of this.all()?.fields ?? [])
      if (!taken.has(f.key)) blocks.set(f.block, [...(blocks.get(f.block) ?? []), f]);
    return [...blocks].map(([name, list]) => ({ name, list }));
  });
  protected readonly full = computed(() => this.placed().length >= 20);

  /** The columns of the table that can be shown, with their place in the rows. */
  protected readonly heads = computed(() =>
    (this.out()?.table.columns ?? [])
      .map((c, at) => ({ c, at }))
      .filter((x) => x.c.state === ChildListColumnState.CHILD_LIST_COLUMN_STATE_SHOWN),
  );
  protected readonly without = computed(() =>
    (this.out()?.table.columns ?? []).filter((c) => c.state === ChildListColumnState.CHILD_LIST_COLUMN_STATE_NO_RIGHT),
  );
  protected readonly gone = computed(() =>
    (this.out()?.table.columns ?? []).some((c) => c.state === ChildListColumnState.CHILD_LIST_COLUMN_STATE_GONE),
  );
  protected readonly names = computed(
    () => this.out()?.table.definition?.shows !== ChildListShows.CHILD_LIST_SHOWS_NUMBERS,
  );
  protected readonly counts = computed(() => {
    const shows = this.out()?.table.definition?.shows;
    return shows === ChildListShows.CHILD_LIST_SHOWS_BOTH || shows === ChildListShows.CHILD_LIST_SHOWS_NUMBERS;
  });
  protected readonly rows = computed(() =>
    this.search.find(this.out()?.rows ?? [], (r) => [r.firstName, r.lastName, r.className]),
  );
  protected readonly found = computed(() => new Set(this.rows().map((r) => r.studentId)).size);
  protected readonly groups = computed(() => {
    const of = new Map<number, ChildListRow[]>();
    for (const r of this.rows()) of.set(r.group, [...(of.get(r.group) ?? []), r]);
    return (this.out()?.table.groups ?? [])
      .map((g, at) => ({ g, at, rows: of.get(at) ?? [] }))
      .filter((x) => x.rows.length > 0);
  });

  /** The groups and then all children, for the numbers. */
  protected readonly numbered = computed(() => {
    const t = this.out()?.table;
    return t?.total ? [...t.groups.filter((g) => g.name), t.total] : [];
  });

  private readonly load = oneAtATime(async () => {
    try {
      const all = await this.api.lists();
      const first = this.all() === null;
      this.all.set(all);
      this.kept.open(all.head?.scope);
      // A notice leads to its list; afterwards the page stays with what is chosen.
      const asked = first ? all.lists.find((l) => l.id === this.asksFor) : undefined;
      const l = asked ?? this.chosen() ?? (first && !this.dirty() ? all.lists[0] : undefined);
      if (l && !this.dirty()) this.show(l);
      else if (!l && this.listId()) this.listId.set(''); // removed elsewhere: what is on the screen can be saved anew
    } catch (error) {
      console.warn('the lists of children did not load', error);
      this.failed.set(true);
      return;
    }
    await this.work(false);
  });
  /** The last thing asked wins; `asks` opens the question for the second factor, which an event from elsewhere never does. */
  private wanted = 0;

  constructor() {
    inject(WayBack).keep('childlists.list', this.listId);
    this.leave.watch({ dirty: () => this.dirty(), discard: () => this.draft.set(this.saved()) });
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private nameOf(key: string, fields: readonly { key: string; name: string }[]): string {
    const own = key.startsWith(OWN) ? this.draft().fields.find((f) => OWN + f.id === key) : undefined;
    return own?.name ?? fields.find((f) => f.key === key)?.name ?? '';
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  private asked(): AskedList {
    const listId = this.dirty() ? '' : this.listId();
    return { listId, definition: listId ? undefined : this.draft(), ...this.choice() };
  }

  private async work(asks: boolean): Promise<void> {
    const call = ++this.wanted;
    const read = () => this.api.read(this.asked());
    try {
      const out = await (asks || !this.out() ? this.stepUp.run(read, 'childlists.stepup') : read());
      if (call !== this.wanted) return;
      this.out.set(out);
      this.failed.set(false);
      this.locked.set(false);
    } catch (error) {
      if (call !== this.wanted) return;
      if (error instanceof StepUpCancelled || needsStepUp(error)) {
        this.locked.set(true);
        return;
      }
      console.warn('the list of children did not load', error);
      this.locked.set(false);
      this.failed.set(true);
    }
  }

  protected again(): void {
    if (this.all()) void this.work(true);
    else void this.load();
  }

  private show(l: ChildListSummary): void {
    const d = ChildListDefinition.fromPartial(l.definition ?? {});
    this.listId.set(l.id);
    this.version = l.rowVersion;
    this.saved.set(d);
    this.draft.set(d);
  }

  private clear(): void {
    this.done.set('');
    this.problem.set('');
    this.removing.set(false);
    this.filling.set('');
  }

  protected async open(select: HTMLSelectElement): Promise<void> {
    const id = select.value;
    if (!(await this.leave.mayLeave())) {
      select.value = this.listId();
      return;
    }
    this.clear();
    this.search.text.set('');
    const l = this.all()?.lists.find((x) => x.id === id);
    if (l) this.show(l);
    else this.show(ChildListSummary.create({ definition: { shows: ChildListShows.CHILD_LIST_SHOWS_CHILDREN } }));
    this.editing.set(!l);
    this.out.set(null);
    await this.work(true);
  }

  protected pick(choice: { siteId: string; levelId: string }): void {
    void this.kept.pick(choice);
    void this.work(true);
  }

  /** Takes a change; the title alone needs no other table. */
  protected change(part: Partial<ChildListDefinition>, reads = true): void {
    this.clear();
    this.draft.update((d) => ({ ...d, ...part }));
    if (reads) void this.work(true);
  }

  protected add(select: HTMLSelectElement): void {
    const key = select.value;
    select.value = '';
    if (key) this.change({ columns: [...this.draft().columns, ChildListColumn.create({ key })] });
  }

  protected addEmpty(): void {
    this.change({ columns: [...this.draft().columns, ChildListColumn.create({})] });
  }

  /** Takes an own field; a new one stands on the list at once. */
  protected keepField(f: ChildListOwnField): void {
    const d = this.draft();
    const isNew = !d.fields.some((x) => x.id === f.id);
    this.change({
      fields: isNew ? [...d.fields, f] : d.fields.map((x) => (x.id === f.id ? f : x)),
      columns: isNew && !this.full() ? [...d.columns, ChildListColumn.create({ key: OWN + f.id })] : d.columns,
    });
  }

  protected removeField(id: string): void {
    const at = this.draft().columns.findIndex((c) => c.key === OWN + id);
    if (at >= 0) this.remove(at);
    this.change({ fields: this.draft().fields.filter((f) => f.id !== id) });
  }

  /** The own field of a column that can be filled in: the list is saved, and the server gave whose answers they are. */
  protected fillable(key: string): ChildListOwnField | undefined {
    if (!key.startsWith(OWN) || !this.chosen() || this.dirty()) return undefined;
    return this.draft().fields.find((f) => OWN + f.id === key);
  }

  /** An answer that does not open stays, and that of her own household is not hers to enter. */
  protected mayFill(u: ChildListUnit): boolean {
    return u.state !== S.CHILD_LIST_CELL_STATE_UNREADABLE && u.state !== S.CHILD_LIST_CELL_STATE_NO_RIGHT;
  }

  protected cellId(studentId: string, f: ChildListOwnField, u: ChildListUnit): string {
    return `${studentId} ${f.id} ${u.id}`;
  }

  protected head(at: number, heading: string): void {
    this.change({ columns: this.draft().columns.map((c, i) => (i === at ? { ...c, heading } : c)) });
  }

  /** Moves a column by one place among those that are shown; the focus stays on the button, or goes to the other one at the end. */
  protected move(at: number, by: number): void {
    const order = this.placed().map((c) => c.at);
    const to = order[order.indexOf(at) + by];
    if (to === undefined) return;
    const columns = [...this.draft().columns];
    [columns[at], columns[to]] = [columns[to]!, columns[at]!];
    this.change({ columns });
    const next = order[order.indexOf(to) + by] === undefined ? -by : by;
    focusAfterRender(this.injector, this.host, `[data-column="${to}"] [data-move="${next}"]`);
  }

  protected remove(at: number): void {
    const d = this.draft();
    const key = d.columns[at]!.key;
    this.change({
      columns: d.columns.filter((_, i) => i !== at),
      sortKey: key && d.sortKey === key && key !== CLASS ? '' : d.sortKey,
      groupKey: key && d.groupKey === key && key !== CLASS ? '' : d.groupKey,
    });
  }

  protected narrow(key: string, answer: string, on: boolean): void {
    const with_ = (list: readonly string[]) => (on ? [...list, answer].sort() : list.filter((a) => a !== answer));
    const columns = this.draft().columns;
    if (!columns.some((c) => c.key === key))
      this.change({ columns: [...columns, ChildListColumn.create({ key, filter: [answer] })] });
    else this.change({ columns: columns.map((c) => (c.key === key ? { ...c, filter: with_(c.filter) } : c)) });
  }

  protected showAs(shows: string): void {
    this.change({ shows: Number(shows) });
  }

  protected save(as: 'same' | 'own' | 'template'): Promise<void> {
    return this.command(async () => {
      const l = as === 'same' ? this.chosen() : undefined;
      const draft = this.savedAs(as);
      const answer = await this.api.save(l?.id ?? '', l ? this.version : 0n, as === 'template', draft);
      // The server gave the new fields their IDs: what is stored is read again.
      this.draft.set(draft);
      this.saved.set(draft);
      this.listId.set(answer.listId);
      this.version = answer.rowVersion;
      this.done.set(this.i18n.t('childlists.saved'));
      await this.load();
    });
  }

  /** The draft as it is kept: a template has no own fields, because their answers belong to one list. */
  private savedAs(as: 'same' | 'own' | 'template'): ChildListDefinition {
    const draft = this.draft();
    if (as !== 'template' && !(as === 'same' && this.chosen()?.template)) return draft;
    const mine = (key: string) => key.startsWith(OWN);
    return {
      ...draft,
      fields: [],
      columns: draft.columns.filter((c) => !mine(c.key)),
      sortKey: mine(draft.sortKey) ? '' : draft.sortKey,
      groupKey: mine(draft.groupKey) ? '' : draft.groupKey,
    };
  }

  protected delete(): Promise<void> {
    return this.command(async () => {
      const l = this.chosen()!;
      await this.api.remove(l.id, this.version);
      this.draft.set(this.saved());
      this.listId.set('');
      this.all.set(null);
      this.out.set(null);
      this.editing.set(false);
      this.removing.set(false);
      this.done.set(this.i18n.t('childlists.removed'));
      await this.load();
    });
  }

  protected print(): Promise<void> {
    return this.command(async () => {
      const search = this.names() ? this.search.printed(this.rows().map((r) => r.studentId)) : undefined;
      saveFile(this.document, await this.stepUp.run(() => this.api.print(this.asked(), search), 'childlists.stepup'));
      this.done.set(this.i18n.t('childlists.printed'));
    });
  }

  private async command(run: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.clear();
    try {
      await run();
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      console.warn('the list of children was not handled', error);
      this.problem.set(this.i18n.t(problemOf(error)));
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) await this.load();
    } finally {
      this.busy.set(false);
    }
  }

  /** The words of a cell that has no value. */
  protected says(cell: ChildListCell): string {
    const key = SAYS[cell.state];
    return key ? this.i18n.t(key) : '';
  }
}

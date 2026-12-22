import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { PlanReflections } from '../../../../gen/schulkern/epochs/v1/completions';
import type { Satisfaction } from '../../../../gen/schulkern/epochs/v1/reflections';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { BackLink } from '../../../core/back-link';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { Autosave } from '../../../core/drafts/autosave';
import { MyGoalField } from './my-goal';
import { PlanApi } from './plan.api';
import { PlanNotesApi } from './plan-notes.api';
import { initialWeek, weekKey, weekRange } from './plan-notes';
import {
  Lost,
  MAX_ANSWER,
  Patch,
  catalogOf,
  isEmpty,
  itemId,
  itemText,
  patchKey,
  patchedWeek,
  withoutRefused,
} from './reflection-entry';
import { ReflectionEpochEntry } from './reflection-epoch';
import { ReflectionWeekEntry } from './reflection-week';

/**
 * The weekly and epoch reflection (board SelfReflection, slices 2F.4 and 2F.11; REQ-CUST-ACAD-024; UJ-15.S32, S47, E17, E24, E33, E34):
 * the student, or a guardian of a child without a login, may rate her modules and answer the school's statements for each school week of
 * the epoch, and answers the school's questions for the whole epoch, each answer saved as it is given. An earlier empty week can still be
 * filled in; once the epoch is over everything is read-only. Coach, guardians, teachers and the school admin read; nobody is told. Live.
 *
 * The page shows the server's state with the answers that wait for their save on top: a read never touches an answer that is typed or
 * in flight, and a save carries only what was given here.
 */
@Component({
  selector: 'sk-reflections-page',
  imports: [Button, Chip, Icon, MyGoalField, ReflectionEpochEntry, ReflectionWeekEntry, RouterLink, BackLink],
  providers: [PlanNotesApi],
  templateUrl: './reflections.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReflectionsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PlanNotesApi);
  protected readonly plan = inject(PlanApi);
  private readonly route = inject(ActivatedRoute);
  private readonly session = inject(SessionStore);

  protected readonly data = signal<PlanReflections | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly denied = signal(false);
  /** The epoch the person picked; empty for the one that runs today. */
  private readonly picked = signal('');
  protected readonly tab = signal<'weeks' | 'epoch'>('weeks');
  /** The Monday of the week on the screen, as `weekKey`. */
  protected readonly week = signal('');
  /** The answers that wait for their save, by `patchKey`. */
  private readonly waiting = signal<Readonly<Record<string, Patch>>>({});
  /** The texts of the epoch reflection as typed in this visit, by question (`itemId`): also one that is too long to save. */
  private readonly typed = signal<Readonly<Record<string, string>>>({});
  /** What the server refused or what lost its question, so nobody loses a text without knowing: shown until it is closed. */
  protected readonly lost = signal<readonly Lost[]>([]);
  private readonly lostNotice = viewChild<ElementRef<HTMLElement>>('lostNotice');
  private readonly statusLine = viewChild<ElementRef<HTMLElement>>('statusLine');
  private readonly injector = inject(Injector);
  private readonly save = new Autosave(
    () => this.saveWaiting(),
    [],
    () => Promise.resolve(),
    () => this.reloadIfIdle(),
  );
  /** Counts the reads: only the answer of the newest one is shown, whichever comes in last. */
  private reads = 0;
  /** A read was dropped or came while an answer was in flight: it is read again once nothing is pending. */
  private reloadWanted = false;

  protected readonly canEdit = computed(() => !!this.data()?.canEdit);
  protected readonly weeks = computed(() => this.data()?.weeks ?? []);
  protected readonly shown = computed(() => {
    const d = this.data();
    const w = this.weeks().find((x) => weekKey(x.weekStart) === this.week());
    return d && w && patchedWeek(w, d.modules, this.waiting()[patchKey(d.epochId, w.weekStart)]);
  });
  protected readonly weekCatalog = computed(() => catalogOf(this.data(), this.shown()?.catalogId ?? ''));
  protected readonly epochCatalog = computed(() => catalogOf(this.data(), this.data()?.epochCatalogId ?? ''));
  /** The texts on the screen: what was typed here while it waits, is too long, or only differs in the spaces the server cuts. */
  protected readonly texts = computed(() => {
    const d = this.data();
    if (!d) return [];
    const waiting = this.waiting()[patchKey(d.epochId, undefined)]?.texts ?? {};
    const questions = this.epochCatalog().questions;
    return d.epochTexts.map((saved, i) => {
      const typed = this.typed()[itemId(questions[i]!)];
      if (typed === undefined || !d.canEdit) return saved;
      return i + 1 in waiting || tooLong(typed) || typed.trim() === saved ? typed : saved;
    });
  });
  protected readonly child = computed(() => this.plan.children().find((c) => c.studentId === this.plan.child()));
  protected readonly title = computed(() =>
    this.child()
      ? this.i18n.t('plan.nt.title.child', { first: this.child()!.firstName })
      : this.i18n.t('plan.nt.title'),
  );
  protected readonly over = computed(() => this.i18n.t('plan.nt.over', { n: this.data()?.epochNumber ?? '' }));
  protected readonly intro = computed(() => {
    const d = this.data();
    if (!d) return '';
    if (d.over) return this.i18n.t('plan.nt.intro.over');
    return this.i18n.t(d.canEdit ? 'plan.nt.intro' : 'plan.nt.intro.read', { first: d.firstName });
  });
  /** The status line under the answers. */
  protected readonly status = computed(() => {
    if (!this.canEdit()) return this.i18n.t(this.data()?.over ? 'plan.nt.status.over' : 'plan.nt.status.read');
    // *Gespeichert* would be wrong next to what was not saved.
    const state = this.save.state();
    return this.i18n.t(`plan.nt.status.${state === 'saved' && this.lost().length > 0 ? 'idle' : state}`);
  });

  constructor() {
    const student = this.route.snapshot.queryParamMap.get('student') ?? '';
    if (student) this.plan.child.set(student);
    const epoch = this.route.snapshot.queryParamMap.get('epoch') ?? '';
    if (epoch) this.picked.set(epoch);
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  protected rangeOf(w: { weekStart?: LocalDate; weekEnd?: LocalDate }): string {
    return weekRange(w.weekStart, w.weekEnd);
  }

  protected key(w: { weekStart?: LocalDate }): string {
    return weekKey(w.weekStart);
  }

  protected selectWeek(w: { weekStart?: LocalDate }): void {
    this.week.set(weekKey(w.weekStart));
  }

  protected pickEpoch(id: string): void {
    if (id === this.data()?.epochId) return;
    this.picked.set(id);
    // An answer of the epoch left behind is still saved: it names its epoch.
    this.data.set(undefined);
    this.typed.set({});
    this.week.set('');
    void this.load();
  }

  protected rate(moduleId: string, level: Satisfaction): void {
    this.give(this.shown()?.weekStart, (p) => ({ ...p, modules: { ...p.modules, [moduleId]: level } }));
  }

  protected choose(statement: number, answer: number): void {
    this.give(this.shown()?.weekStart, (p) => ({ ...p, statements: { ...p.statements, [statement]: answer } }));
  }

  protected write(question: number, text: string): void {
    const item = this.epochCatalog().questions[question - 1];
    if (!this.canEdit() || !item) return;
    this.typed.update((t) => ({ ...t, [itemId(item)]: text }));
    if (tooLong(text)) {
      // Said next to the field and not saved: the earlier text stays.
      this.take(question);
      return;
    }
    this.give(undefined, (p) => ({ ...p, texts: { ...p.texts, [question]: text } }));
  }

  /** Adds an answer to what waits and saves. */
  private give(weekStart: LocalDate | undefined, change: (p: Patch) => Patch): void {
    const d = this.data();
    if (!d || !this.canEdit()) return;
    const key = patchKey(d.epochId, weekStart);
    const catalogId = weekStart ? (this.shown()?.catalogId ?? '') : d.epochCatalogId;
    const start: Patch = {
      source: d,
      epochId: d.epochId,
      catalogId,
      weekStart,
      modules: {},
      statements: {},
      texts: {},
    };
    this.waiting.update((all) => ({ ...all, [key]: change(all[key] ?? start) }));
    this.save.touch();
  }

  /** A text that got too long does not wait any more. */
  private take(question: number): void {
    const key = patchKey(this.data()?.epochId ?? '', undefined);
    const p = this.waiting()[key];
    if (!p || !(question in p.texts)) return;
    const texts = Object.fromEntries(Object.entries(p.texts).filter(([q]) => Number(q) !== question));
    this.waiting.update((all) => ({ ...all, [key]: { ...p, texts } }));
    // A save that is running sends what is left once more.
    if (this.save.running) this.save.touch();
  }

  /**
   * Saves what waits. An answer given meanwhile keeps everything waiting: the save runs again with it. An answer the server refuses for
   * good is taken out and named on the page, and the save runs again with the rest.
   */
  private async saveWaiting(): Promise<void> {
    const sent = this.waiting();
    let answer: PlanReflections | undefined;
    const refused: [string, string][] = [];
    for (const [key, p] of Object.entries(sent)) {
      const saved = await this.send(p);
      if (typeof saved === 'string') refused.push([key, saved]);
      else if (saved.epochId === this.data()?.epochId) answer = saved;
    }
    if (refused.length > 0) {
      await this.drop(refused);
      return;
    }
    if (this.waiting() !== sent) return;
    if (answer) {
      this.rescueTyped(answer);
      this.data.set(answer);
    }
    this.waiting.set({});
  }

  /** Saves the answers of one entry: the state after it, or why the server refuses them for good. */
  private async send(p: Patch): Promise<PlanReflections | string> {
    try {
      return await this.api.saveReflection(this.plan.child(), p.epochId, p.weekStart, {
        catalogId: p.catalogId,
        moduleLevels: Object.entries(p.modules).map(([moduleId, level]) => ({ moduleId, level })),
        statements: Object.entries(p.statements).map(([statement, a]) => ({ statement: Number(statement), answer: a })),
        texts: Object.entries(p.texts).map(([question, text]) => ({ question: Number(question), text })),
      });
    } catch (e) {
      if (isFinal(e)) return e.message;
      throw e;
    }
  }

  /** The state of an epoch, or undefined when it cannot be read any more. */
  private async stateOf(epochId: string): Promise<PlanReflections | undefined> {
    try {
      return await this.api.reflections(this.plan.child(), epochId);
    } catch (e) {
      if (isFinal(e)) return undefined;
      throw e;
    }
  }

  /** Takes the refused answers out of what waits, names them, and saves the rest. */
  private async drop(refused: readonly [string, string][]): Promise<void> {
    for (const [key, reason] of refused) {
      const now = reason === 'module_gone' ? await this.stateOf(this.waiting()[key]!.epochId) : undefined;
      // As it is after the read: an answer given meanwhile is in it.
      const p = this.waiting()[key]!;
      const { left, lost } = withoutRefused(this.i18n, p, reason, now);
      this.waiting.update((all) =>
        Object.fromEntries(Object.entries({ ...all, [key]: left }).filter(([, x]) => !isEmpty(x))),
      );
      if (left.texts !== p.texts) {
        const gone = Object.keys(p.texts).map((n) =>
          itemId(catalogOf(p.source, p.catalogId).questions[Number(n) - 1]!),
        );
        this.typed.update((t) => Object.fromEntries(Object.entries(t).filter(([id]) => !gone.includes(id))));
      }
      this.name(lost);
    }
    this.reloadWanted = true;
    if (Object.keys(this.waiting()).length > 0) this.save.touch();
  }

  /** Names answers that were not saved: the notice is a live region and comes into view, the focus stays where she types. */
  private name(lost: readonly Lost[]): void {
    this.lost.update((l) => [...l, ...lost]);
    afterNextRender(() => this.lostNotice()?.nativeElement.scrollIntoView({ block: 'nearest' }), {
      injector: this.injector,
    });
  }

  /** *Verstanden*: the notice goes, the focus moves to the status line that stands below it. */
  protected closeLost(): void {
    this.lost.set([]);
    this.statusLine()?.nativeElement.focus();
  }

  /** A text that is too long to save has no field any more when the school took its question out or the epoch is over: it is named. */
  private rescueTyped(r: PlanReflections): void {
    const now = catalogOf(r, r.epochCatalogId).questions.map(itemId);
    const kept = (id: string) => r.canEdit && now.includes(id);
    const homeless = Object.entries(this.typed()).filter(([id, text]) => tooLong(text) && !kept(id));
    if (homeless.length === 0) return;
    this.name(homeless.map(([id, answer]) => ({ asked: itemText(this.i18n, { key: id, text: id }), answer })));
    this.typed.update((t) => Object.fromEntries(Object.entries(t).filter(([id]) => kept(id))));
  }

  private reloadIfIdle(): void {
    if (!this.reloadWanted || this.save.pending) return;
    this.reloadWanted = false;
    void this.load();
  }

  private async load(): Promise<void> {
    const read = ++this.reads;
    try {
      await this.plan.ensureChildren();
      const seen = this.save.version;
      const r = await this.api.reflections(this.plan.child(), this.picked());
      if (read !== this.reads) return;
      this.denied.set(false);
      this.failed.set(false);
      // The screen holds an answer that is not saved yet, or one that was saved while the read ran: this state may be older than the
      // screen, and its questions may be others than the ones that were answered. It is read again once nothing is pending.
      if (this.data()?.epochId === r.epochId && (this.save.pending || seen !== this.save.version)) {
        this.reloadWanted = true;
        if (this.save.pending && !this.save.running) void this.save.flush();
        this.reloadIfIdle();
        return;
      }
      this.rescueTyped(r);
      this.data.set(r);
      if (!this.week()) this.week.set(initialWeek(r.weeks, this.session.me()?.today));
    } catch (e) {
      if (read !== this.reads) return;
      console.warn('the reflections did not load', e);
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) this.denied.set(true);
      else this.failed.set(true);
    }
  }
}

/** What no retry changes: the call, the plan or the rights no longer fit. Everything else (offline, a restart, a new sign-in) is tried again. */
const FINAL: readonly GrpcStatus[] = [
  GrpcStatus.INVALID_ARGUMENT,
  GrpcStatus.NOT_FOUND,
  GrpcStatus.PERMISSION_DENIED,
  GrpcStatus.FAILED_PRECONDITION,
  GrpcStatus.OUT_OF_RANGE,
];

function isFinal(e: unknown): e is GrpcError {
  return e instanceof GrpcError && FINAL.includes(e.code);
}

function tooLong(text: string): boolean {
  return [...text.trim()].length > MAX_ANSWER;
}

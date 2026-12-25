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
import { RouterLink } from '@angular/router';
import type { ListLoginsResponse, LoginEntryRow, LoginValue, NewLogin } from '../../../gen/schulkern/logins/v1/logins';
import { GrpcStatus } from 'nggorpc';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { StepUp, StepUpCancelled } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { KeptChoice } from '../../core/lists/kept-choice';
import { PlaceChoice, PlaceFilter, shownChoice } from '../../core/lists/place-filter';
import { value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { StaleSave } from '../../core/settings/stale';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { refusedFor } from './child-logins';
import { DemoWarning } from './demo-warning';
import { LeaveQuestion, Leave } from '../../core/leave';
import { Narrowed, classesOf, shownStudents } from './list';
import { LoginsApi } from './logins.api';
import { PrintHint } from './print-hint';
import { MAX_VALUE, cells, madeUp, printable } from './words';

type Typed = ReadonlyMap<string, ReadonlyMap<string, string>>;

/**
 * *Für eine Klasse eintragen* (boards LoginEntry, LoginEntryPhone; UJ-17.S131, E132): one service, a row for each child, a column for each field. A
 * column copied from a spreadsheet goes down from the field it is pasted into, missing passwords are made up in the browser, and one *Speichern* saves
 * all of it or nothing. What is typed is kept by child and field, so a filter hides rows and loses none; the count names the hidden ones. An empty cell,
 * typed or pasted, leaves what is stored: a login is emptied at the child alone (*Feld leeren*).
 */
@Component({
  selector: 'sk-login-entry-page',
  imports: [
    Button,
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
    SaveNote,
  ],
  templateUrl: './entry.page.html',
  host: { class: 'sk-page sk-lg-private' },
  providers: [Leave],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LoginEntryPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LoginsApi);
  private readonly stepUp = inject(StepUp);
  private readonly leave = inject(Leave);
  protected readonly value = value;

  protected readonly list = signal<ListLoginsResponse | null>(null);
  protected readonly service = signal('');
  private readonly entries = signal<readonly LoginEntryRow[] | null>(null);
  protected readonly kept = new KeptChoice((c) => this.api.choose(c));
  protected readonly classId = signal('');
  protected readonly narrowed = computed<Narrowed>(() => ({
    ...shownChoice(this.kept.picked(), this.list()?.sites ?? [], this.list()?.levels ?? [], this.writable()),
    classId: this.classId(),
    text: this.search.text(),
  }));
  /** It hides rows, but never one in which something is typed; the filter does, and the count names the hidden ones. */
  protected readonly search = new ListSearch();
  private readonly there = computed(() => shownStudents(this.held(), { ...this.narrowed(), text: '' }));
  protected readonly placed = computed(() => this.there().length);
  protected readonly found = computed(() => new Set(shownStudents(this.held(), this.narrowed()).map((s) => s.id)));
  protected readonly failed = signal(false);
  /** What was typed and differs from what is stored, by child and field. */
  private readonly typed = signal<Typed>(new Map());
  /** The children somebody else changed since the table was opened. */
  protected readonly changed = signal<ReadonlySet<string>>(new Set());
  protected readonly note = signal('');
  protected readonly saving = signal(false);
  protected readonly saved = signal('');
  protected readonly stale = new StaleSave();
  private readonly problem = signal('');
  /** The save was refused because of a child she may not enter any more. */
  protected readonly denied = signal(false);
  protected readonly notSaved = computed(() => {
    if (this.denied()) return this.i18n.t('logins.entry.denied');
    const stale = this.stale.text();
    return stale ? this.i18n.t(stale) : this.problem();
  });

  protected readonly writable = computed(() => (this.list()?.students ?? []).filter((s) => s.writable));
  private readonly held = computed(() => {
    const rows = new Set((this.entries() ?? []).map((r) => r.studentId));
    return this.writable().filter((s) => rows.has(s.id));
  });
  protected readonly classes = computed(() => classesOf(this.held(), this.narrowed()));
  protected readonly rows = computed(() => {
    const entries = this.entries();
    if (!entries) return null;
    const by = new Map(entries.map((r) => [r.studentId, r]));
    const shown = this.there().filter((s) => this.found().has(s.id) || this.typed().has(s.id));
    return shown.map((s) => ({
      id: s.id,
      name: `${s.lastName} ${s.firstName}`,
      className: s.className,
      values: by.get(s.id)!.values,
    }));
  });
  protected readonly dirty = computed(() => [...this.typed().keys()]);
  /** The empty password fields in sight. */
  protected readonly missing = computed(
    () => (this.rows() ?? []).flatMap((r) => r.values.filter((v) => this.lacks(r.id, v))).length,
  );
  protected readonly invalid = computed(() =>
    [...this.typed().values()].some((m) => [...m.values()].some((t) => this.wrong(t))),
  );
  protected readonly count = computed(() => {
    const n = this.dirty().length;
    if (n === 0) return this.i18n.t('logins.entry.count.none');
    const rows = this.rows() ?? [];
    const seen = new Set(rows.map((r) => r.id));
    const hidden = this.dirty().filter((id) => !seen.has(id)).length;
    const stored = new Set(
      (this.entries() ?? []).flatMap((r) => r.values.filter((v) => v.filled).map((v) => `${r.studentId} ${v.fieldId}`)),
    );
    const typed = [...this.typed()].flatMap(([id, fields]) => [...fields.keys()].map((f) => `${id} ${f}`));
    const changed = typed.filter((x) => stored.has(x)).length;
    const same = rows.reduce((sum, r) => sum + r.values.length - (this.typed().get(r.id)?.size ?? 0), 0);
    const text = this.i18n.t('logins.entry.count', { added: typed.length - changed, changed, same });
    return hidden === 0 ? text : `${text} ${this.i18n.t('logins.entry.count.hidden', { n: hidden })}`;
  });

  constructor() {
    const form = { dirty: () => this.dirty().length > 0, discard: () => this.discard() };
    inject(DestroyRef).onDestroy(this.leave.watch(form));
    // A live change never touches what is typed: the versions stay those the table was opened with, and a save says that somebody else was faster.
    effect(() => {
      this.api.changes();
      untracked(() => {
        if (this.dirty().length === 0) void this.load();
      });
    });
  }

  private latest = 0;
  private async load(): Promise<void> {
    const [call, service] = [++this.latest, this.service()];
    try {
      const [list, entries] = await Promise.all([this.api.list(), service ? this.api.entry(service) : null]);
      // Somebody began to type while it loaded: the versions stay those of the table she sees.
      if (call !== this.latest || this.dirty().length > 0) return;
      this.kept.open(list.scope);
      this.list.set(list);
      this.entries.set(entries);
      this.failed.set(false);
    } catch {
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected pick(service: string): void {
    this.service.set(service);
    this.entries.set(null);
    this.discard();
    this.saved.set('');
    void this.load();
  }

  protected place(choice: PlaceChoice): void {
    this.classId.set('');
    void this.kept.pick({ siteId: choice.siteId, levelId: choice.levelId });
  }

  /** What stands in a field: what was typed, else the stored value of an open field. */
  protected textOf(studentId: string, v: LoginValue): string {
    return this.typed().get(studentId)?.get(v.fieldId) ?? (v.secret ? '' : v.text);
  }

  private lacks(studentId: string, v: LoginValue): boolean {
    return v.secret && !v.filled && !this.textOf(studentId, v);
  }

  /** Takes what was typed; nothing or a space is no entry, so the field stays what it is. */
  protected type(studentId: string, v: LoginValue, text: string): void {
    if (this.saving()) return;
    this.typed.update((all) => {
      const next = new Map(all);
      const row = new Map(next.get(studentId));
      if (text.trim() === '' || (!v.secret && text.trim() === v.text)) row.delete(v.fieldId);
      else row.set(v.fieldId, text);
      if (row.size > 0) next.set(studentId, row);
      else next.delete(studentId);
      return next;
    });
    this.saved.set('');
  }

  /** Leaving a field somebody emptied: it shows again what stays stored. */
  protected settle(event: Event, studentId: string, v: LoginValue): void {
    (event.target as HTMLInputElement).value = this.textOf(studentId, v);
  }

  protected wrong(text: string): boolean {
    return text.length > MAX_VALUE || !printable(text);
  }

  /** A column (or several) from a spreadsheet goes down and to the right from the field it is pasted into. */
  protected paste(event: ClipboardEvent, row: number, column: number): void {
    const lines = cells(event.clipboardData?.getData('text/plain') ?? '');
    if (lines.length === 1 && lines[0]!.length === 1) return;
    event.preventDefault();
    if (this.saving()) return;
    const rows = this.rows() ?? [];
    let lost = 0;
    lines.forEach((line, i) => {
      const r = rows[row + i];
      line.forEach((text, j) => {
        const v = r?.values[column + j];
        if (!text) return; // an empty cell leaves the field alone
        if (r && v) this.type(r.id, v, text);
        else lost++;
      });
    });
    const n = Math.min(lines.length, rows.length - row);
    const text = this.i18n.t(n === 1 ? 'logins.entry.pasted.one' : 'logins.entry.pasted.many', {
      n,
      name: rows[row]!.name,
    });
    this.note.set(lost === 0 ? text : `${text} ${this.i18n.t('logins.entry.lost', { n: lost })}`);
  }

  protected makeUpAll(): void {
    const n = this.missing();
    for (const r of this.rows() ?? []) for (const v of r.values) if (this.lacks(r.id, v)) this.type(r.id, v, madeUp());
    this.note.set(this.i18n.t(n === 1 ? 'logins.entry.madeUp.one' : 'logins.entry.madeUp.many', { n }));
  }

  protected discard(): void {
    this.typed.set(new Map());
    this.changed.set(new Set());
    this.note.set('');
    this.problem.set('');
    this.denied.set(false);
    this.stale.clear();
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    if (this.saving() || this.dirty().length === 0 || this.invalid()) return;
    const by = new Map((this.entries() ?? []).map((r) => [r.studentId, r]));
    const rows: NewLogin[] = [...this.typed()].map(([studentId, fields]) => ({
      studentId,
      rowVersion: by.get(studentId)?.rowVersion ?? 0n,
      values: [...fields].map(([fieldId, text]) => ({ fieldId, text: text.trim(), clear: false })),
    }));
    this.saving.set(true);
    this.problem.set('');
    this.denied.set(false);
    this.stale.clear();
    try {
      const service = this.service();
      const n = (await this.stepUp.run(() => this.api.save(service, rows), 'logins.stepUp.save')).rows.length;
      this.discard();
      this.saved.set(this.i18n.t(n === 1 ? 'logins.entry.saved.one' : 'logins.entry.saved.many', { n }));
      await this.load();
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      if (refusedFor(error, GrpcStatus.PERMISSION_DENIED)) this.denied.set(true);
      else if (!this.stale.refused(error)) this.problem.set(this.i18n.t('logins.failed'));
    } finally {
      this.saving.set(false);
    }
  }

  /**
   * *Neuen Stand laden*: the rows somebody else saved show the new state and are marked, and what was typed for them goes; a child she may not enter any
   * more leaves the table and is named. Everything else that was typed stays, so nobody types a class twice.
   */
  protected async reload(): Promise<void> {
    await this.stale.reload(async () => {
      const before = this.entries() ?? [];
      const [list, entries] = await Promise.all([this.api.list(), this.api.entry(this.service())]);
      const now = new Map(entries.map((r) => [r.studentId, r]));
      const fieldsOf = (r: LoginEntryRow | undefined) => r?.values.map((v) => v.fieldId).join();
      const gone = new Set(
        before
          .filter((r) => {
            const next = now.get(r.studentId);
            return next?.rowVersion !== r.rowVersion || fieldsOf(next) !== fieldsOf(r);
          })
          .map((r) => r.studentId),
      );
      const left = this.held().filter((s) => this.typed().has(s.id) && !now.has(s.id));
      this.typed.update((all) => new Map([...all].filter(([id]) => !gone.has(id) && now.has(id))));
      this.changed.set(gone);
      const names = left.map((s) => `${s.firstName} ${s.lastName}`).join(', ');
      this.note.set(names ? this.i18n.t('logins.entry.dropped', { names }) : '');
      this.denied.set(false);
      this.list.set(list);
      this.entries.set(entries);
    });
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }
}

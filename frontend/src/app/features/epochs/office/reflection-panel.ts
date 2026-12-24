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
} from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { focusAfterRender } from '../../../core/focus';
import { ReflectionCatalog, type ReflectionItem } from '../../../../gen/schulkern/epochs/v1/reflections';
import { zurichTime } from '../../../core/format/zurich-time';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { SaveNote } from '../../../core/settings/save-note';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { itemText } from '../plan/reflection-entry';
import { reflectionDictionary } from '../plan/reflection.i18n';
import { Draft, LISTS, ListKind, draftErrors, missingIn, moved, sameSet, toItem } from './reflection-draft';
import { ReflectionApi } from './reflection.api';

type Drafts = Readonly<Record<ListKind['name'], readonly Draft[]>>;
const NONE: Drafts = { scale: [], statements: [], questions: [] };

/**
 * *Reflexion* in the school settings (board SettingsSchool, slice 2F.11; UJ-17.S94, E94; REQ-CUST-ACAD-057): the statements of the weekly
 * reflection with their answers and the questions of the epoch reflection. The school admin rewords, adds, removes and moves them, or
 * restores the built-in set; a save is a new version, and what is answered keeps its questions. When somebody else saves while the form is
 * open, the form says what changed, keeps what is typed and asks which one holds (UJ-17.E95). The settings page loads this component
 * only when the feature epochs is on.
 */
@Component({
  selector: 'sk-reflection-panel',
  imports: [Button, Chip, Field, Icon, Input, SaveNote],
  templateUrl: './reflection-panel.html',
  providers: [ReflectionApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReflectionPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ReflectionApi);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);

  protected readonly value = value;
  protected readonly lists = LISTS;
  protected readonly ready = signal(false);
  protected readonly failed = signal(false);
  protected readonly catalog = signal<ReflectionCatalog | undefined>(undefined);
  private readonly defaults = signal<ReflectionCatalog | undefined>(undefined);
  protected readonly editing = signal(false);
  protected readonly drafts = signal<Drafts>(NONE);
  /** The version the form was opened with, or that the admin decided to replace. */
  private readonly opened = signal<ReflectionCatalog>(ReflectionCatalog.fromPartial({}));
  /** Somebody else's change since then: the texts that are new and gone (both empty when only the order changed). */
  protected readonly newer = computed(() => {
    const [was, is] = [this.opened(), this.catalog()];
    if (!this.editing() || !is || sameSet(was, is)) return undefined;
    const texts = (items: ReflectionItem[]) => items.map((i) => `«${itemText(this.i18n, i)}»`).join(', ');
    return { added: texts(missingIn(is, was)), gone: texts(missingIn(was, is)) };
  });
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly saveFailed = signal(false);
  protected readonly savedAt = signal('');
  /** The errors of each list, shown once saving was tried. */
  protected readonly errors = computed(() => {
    const d = this.drafts();
    return {
      scale: draftErrors(d.scale, LISTS[0]!.longest),
      statements: draftErrors(d.statements, LISTS[1]!.longest),
      questions: draftErrors(d.questions, LISTS[2]!.longest),
    };
  });
  protected readonly fewAnswers = computed(() => this.drafts().scale.length < 2);
  private readonly wrong = computed(() => {
    const e = this.errors();
    return this.fewAnswers() || e.scale.size + e.statements.size + e.questions.size > 0;
  });
  /** An entry of the open form was refused: *Zur Eingabe* leads to it. */
  protected readonly refused = computed(() => this.editing() && this.tried() && this.wrong());
  /** What stands at the button when nothing was saved. */
  protected readonly unsaved = computed(() => {
    if (this.refused()) return this.i18n.t('settings.error.entry');
    return this.editing() && this.saveFailed() ? this.i18n.t('reflection.set.failed.save') : '';
  });
  private key = crypto.randomUUID();
  private nextId = 0;

  constructor() {
    void this.i18n.register('reflection', reflectionDictionary).then(() => this.ready.set(true));
    effect(() => {
      this.api.changes();
      if (this.ready()) untracked(() => void this.load());
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    try {
      const r = await this.api.read();
      this.catalog.set(r.catalog);
      this.defaults.set(r.defaults);
      this.failed.set(false);
    } catch (error) {
      console.warn('the questions of the reflection did not load', error);
      this.failed.set(true);
    }
  }

  protected items(list: ListKind): string[] {
    return (this.catalog()?.[list.name] ?? []).map((i) => itemText(this.i18n, i));
  }

  protected label(list: ListKind, i: number): string {
    return this.i18n.t(list.item, { n: i + 1 });
  }

  protected error(list: ListKind, i: number): string | undefined {
    const e = this.tried() ? this.errors()[list.name].get(i) : undefined;
    return e && this.i18n.t(`reflection.set.e.${e}`, { n: list.longest });
  }

  /** *Neuen Stand laden*: the form starts again with the version that holds, the focus on its first field. */
  protected reload(): void {
    this.open();
    this.focus('[data-e2e="settings.reflection.text"]');
  }

  /** *Eigene Eingaben behalten*: the next save replaces the newer version knowingly; the focus is on that button. */
  protected keepMine(): void {
    this.keep();
    this.focus('[data-e2e="settings.reflection.save"]');
  }

  /** The focus once the form is drawn again: the button that had it is gone. */
  private focus(selector: string): void {
    focusAfterRender(this.injector, this.host.nativeElement, selector);
  }

  /** Opens the form with the version that holds. */
  protected open(): void {
    this.keep();
    this.fill(this.catalog());
    this.tried.set(false);
    this.saveFailed.set(false);
    this.savedAt.set('');
    this.key = crypto.randomUUID();
    this.editing.set(true);
  }

  /** The version that holds is the one the form changes. */
  private keep(): void {
    this.opened.set(this.catalog() ?? ReflectionCatalog.fromPartial({}));
  }

  /** *Vorgabe wiederherstellen*: the built-in set in the form; it holds once it is saved. */
  protected restore(): void {
    this.fill(this.defaults());
  }

  private fill(c: ReflectionCatalog | undefined): void {
    const drafts = (list: ListKind): Draft[] =>
      (c?.[list.name] ?? []).map((i) => {
        const text = itemText(this.i18n, i);
        return { id: this.nextId++, text, key: i.key, builtIn: i.key ? text : '' };
      });
    this.drafts.set({ scale: drafts(LISTS[0]!), statements: drafts(LISTS[1]!), questions: drafts(LISTS[2]!) });
  }

  protected cancel(): void {
    this.editing.set(false);
  }

  private change(list: ListKind, change: (d: readonly Draft[]) => readonly Draft[]): void {
    this.drafts.update((all) => ({ ...all, [list.name]: change(all[list.name]) }));
  }

  protected write(list: ListKind, i: number, text: string): void {
    this.change(list, (d) => d.map((x, j) => (j === i ? { ...x, text } : x)));
  }

  protected add(list: ListKind): void {
    this.change(list, (d) =>
      d.length < list.most ? [...d, { id: this.nextId++, text: '', key: '', builtIn: '' }] : d,
    );
  }

  protected remove(list: ListKind, i: number): void {
    this.change(list, (d) => d.filter((_, j) => j !== i));
  }

  /** Moves an entry; the focus goes with it, to the other direction once it has reached the end. */
  protected move(list: ListKind, i: number, by: -1 | 1): void {
    const id = this.drafts()[list.name][i]?.id;
    this.change(list, (d) => moved(d, i, by));
    afterNextRender(
      () => {
        const row = this.host.nativeElement.querySelector(`[data-item="${id}"]`);
        const [up, down] = row?.querySelectorAll('button') ?? [];
        const same = by < 0 ? up : down;
        (same?.disabled ? (by < 0 ? down : up) : same)?.focus();
      },
      { injector: this.injector },
    );
  }

  protected async save(): Promise<void> {
    this.tried.set(true);
    if (this.saving() || this.newer() || this.wrong()) return;
    this.saving.set(true);
    this.saveFailed.set(false);
    const d = this.drafts();
    try {
      const r = await this.api.save(this.key, this.opened().catalogId, {
        scale: d.scale.map(toItem),
        statements: d.statements.map(toItem),
        questions: d.questions.map(toItem),
      });
      this.catalog.set(r.catalog);
      this.savedAt.set(r.savedAt ? zurichTime(r.savedAt.toISOString()) : '');
      this.saveFailed.set(false);
      this.editing.set(false);
    } catch (error) {
      console.warn('the questions of the reflection were not saved', error);
      // A changed form is another command.
      this.key = crypto.randomUUID();
      // Somebody else saved meanwhile: the read shows what, and the form keeps what is typed.
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) await this.load();
      this.saveFailed.set(!this.newer());
    } finally {
      this.saving.set(false);
    }
  }
}

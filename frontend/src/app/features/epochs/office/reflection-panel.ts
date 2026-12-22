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
import { ReflectionCatalog } from '../../../../gen/schulkern/epochs/v1/reflections';
import { zurichTime } from '../../../core/format/zurich-time';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { itemText } from '../plan/reflection-entry';
import { reflectionDictionary } from '../plan/reflection.i18n';
import { Draft, LISTS, ListKind, draftErrors, moved, toItem } from './reflection-draft';
import { ReflectionApi } from './reflection.api';

type Drafts = Readonly<Record<ListKind['name'], readonly Draft[]>>;
const NONE: Drafts = { scale: [], statements: [], questions: [] };

/**
 * *Reflexion* in the school settings (board SettingsSchool, slice 2F.11; UJ-17.S94, E94; REQ-CUST-ACAD-057): the statements of the weekly
 * reflection with their answers and the questions of the epoch reflection. The school admin rewords, adds, removes and moves them, or
 * restores the built-in set; a save is a new version, and what is answered keeps its questions. The settings page loads this component
 * only when the feature epochs is on.
 */
@Component({
  selector: 'sk-reflection-panel',
  imports: [Button, Chip, Field, Icon, Input],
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
  private key = crypto.randomUUID();
  private nextId = 0;

  constructor() {
    void this.i18n.register('reflection', reflectionDictionary).then(() => this.ready.set(true));
    effect(() => {
      this.api.changes();
      if (this.ready()) untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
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

  protected open(): void {
    this.fill(this.catalog());
    this.tried.set(false);
    this.saveFailed.set(false);
    this.savedAt.set('');
    this.key = crypto.randomUUID();
    this.editing.set(true);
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
    const e = this.errors();
    if (this.saving() || this.fewAnswers() || e.scale.size + e.statements.size + e.questions.size > 0) return;
    this.saving.set(true);
    const d = this.drafts();
    try {
      const r = await this.api.save(this.key, {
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
      this.saveFailed.set(true);
      // A changed form is another command.
      this.key = crypto.randomUUID();
    } finally {
      this.saving.set(false);
    }
  }
}

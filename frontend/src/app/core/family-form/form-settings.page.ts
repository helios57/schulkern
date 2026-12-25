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
import { RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import {
  ChildField,
  ChildFieldKind,
  FamilyFormBlock,
  FamilyFormReaders,
  GetFamilyFormSettingsResponse,
} from '../../../gen/schulkern/core/v1/family_form';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { focusAfterRender } from '../focus';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { value } from '../people/labels';
import { SaveNote } from '../settings/save-note';
import { FormApi, refused } from './form.api';
import { blockName } from './values';

/** What a level shows, while it is changed: every block, the shown ones first and in their order. */
interface LevelDraft {
  readonly levelId: string;
  readonly rowVersion: bigint;
  readonly blocks: readonly { readonly id: string; readonly shown: boolean }[];
  readonly key: string;
  readonly touched: boolean;
}

interface OptionDraft {
  readonly id: string;
  readonly name: string;
}

interface FieldDraft {
  /** Tells the rows of new fields apart. */
  readonly row: number;
  readonly key: string;
  readonly name: string;
  readonly kind: ChildFieldKind;
  readonly options: readonly OptionDraft[];
}

interface BlockDraft {
  readonly id: string;
  readonly rowVersion: bigint;
  readonly title: string;
  readonly note: string;
  readonly readers: FamilyFormReaders;
  readonly fields: readonly FieldDraft[];
  readonly key: string;
  readonly touched: boolean;
}

const KINDS: readonly { kind: ChildFieldKind; key: I18nKey }[] = [
  { kind: ChildFieldKind.CHILD_FIELD_KIND_TEXT, key: 'form.kind.text' },
  { kind: ChildFieldKind.CHILD_FIELD_KIND_NUMBER, key: 'form.kind.number' },
  { kind: ChildFieldKind.CHILD_FIELD_KIND_YES_NO, key: 'form.kind.yesNo' },
  { kind: ChildFieldKind.CHILD_FIELD_KIND_CHOICE, key: 'form.kind.choice' },
];

/** What the server finds wrong with a block. */
const PROBLEMS: Readonly<Record<string, I18nKey>> = {
  title: 'form.settings.problem.title',
  fields: 'form.settings.problem.fields',
  field_name: 'form.settings.problem.fieldName',
  options: 'form.settings.problem.options',
  in_use: 'form.settings.problem.inUse',
};

/**
 * *Formular der Familien* in the school settings (boards FormSettings, FormSettingsPhone; slice 9B.18; REQ-CUST-GOV-074; UJ-17.S160, E162): which blocks each level shows and
 * in which order, and the blocks that the school makes itself.
 */
@Component({
  selector: 'sk-form-settings',
  imports: [BackLink, Button, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote],
  providers: [Leave],
  templateUrl: './form-settings.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FormSettingsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(FormApi);
  private readonly leave = inject(Leave);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly value = value;
  protected readonly kinds = KINDS;
  protected readonly Choice = ChildFieldKind.CHILD_FIELD_KIND_CHOICE;
  protected readonly readers = [
    { who: FamilyFormReaders.FAMILY_FORM_READERS_OFFICE, key: 'form.settings.readers.office' },
    { who: FamilyFormReaders.FAMILY_FORM_READERS_TEACHERS, key: 'form.settings.readers.teachers' },
  ] as const;

  protected readonly data = signal<GetFamilyFormSettingsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly level = signal<LevelDraft | undefined>(undefined);
  protected readonly block = signal<BlockDraft | undefined>(undefined);
  protected readonly removing = signal('');
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  protected readonly stale = signal(false);
  protected readonly blockProblem = signal('');
  protected readonly blockDone = signal('');
  private latest = 0;
  private rows = 0;

  protected readonly levels = computed(() => this.data()?.levels ?? []);
  protected readonly shown = computed(() => {
    const all = this.data()?.blocks ?? [];
    const draft = this.level()?.blocks ?? [];
    const last = draft.filter((b) => b.shown).length - 1;
    return draft.flatMap((b, i) => {
      const block = all.find((x) => x.id === b.id);
      return block
        ? [{ id: b.id, shown: b.shown, name: blockName(this.i18n, block), own: !block.builtin, last: i === last }]
        : [];
    });
  });
  protected readonly own = computed(() =>
    (this.data()?.blocks ?? [])
      .filter((b) => !b.builtin)
      .map((block) => ({ block, fields: block.fields.map((f) => f.name).join(', ') })),
  );

  constructor() {
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
    this.leave.watch({
      dirty: () => !!this.level()?.touched || !!this.block()?.touched,
      discard: () => {
        this.block.set(undefined);
        this.level.update((l) => (l ? { ...l, touched: false } : l));
      },
    });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  /** Reads the settings. What is being changed stays as it is; saving it says that somebody else saved. */
  private async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const data = await this.api.settings();
      if (mine !== this.latest) return;
      this.failed.set(false);
      this.data.set(data);
      const open = this.level();
      if (!open?.touched) this.show(open?.levelId ?? data.levels[0]?.levelId ?? '');
      else {
        // What she has chosen stays; a block that is gone goes from it, and a new one stands behind, not shown.
        const kept = open.blocks.filter((b) => data.blocks.some((x) => x.id === b.id));
        const added = data.blocks.filter((x) => !open.blocks.some((b) => b.id === x.id));
        if (kept.length === open.blocks.length && added.length === 0) return;
        const blocks = [...kept, ...added.map((x) => ({ id: x.id, shown: false }))];
        this.level.set({ ...open, blocks, key: crypto.randomUUID() });
      }
    } catch (error) {
      console.warn('the settings of the form did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }

  private show(levelId: string): void {
    const l = this.levels().find((x) => x.levelId === levelId) ?? this.levels()[0];
    if (!l) return;
    const rest = (this.data()?.blocks ?? []).filter((b) => !l.blockIds.includes(b.id));
    this.level.set({
      levelId: l.levelId,
      rowVersion: l.rowVersion,
      blocks: [...l.blockIds.map((id) => ({ id, shown: true })), ...rest.map((b) => ({ id: b.id, shown: false }))],
      key: crypto.randomUUID(),
      touched: false,
    });
  }

  private clear(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.set(false);
  }

  /** Another level; what is changed at this one is asked about first. */
  protected async choose(event: Event): Promise<void> {
    const select = event.target as HTMLSelectElement;
    const levelId = select.value;
    const draft = this.level();
    if (draft?.touched && !(await this.leave.mayLeave([{ dirty: () => true, discard: () => undefined }]))) {
      select.value = draft.levelId;
      return;
    }
    this.clear();
    this.show(levelId);
  }

  private order(change: (blocks: { id: string; shown: boolean }[]) => { id: string; shown: boolean }[]): void {
    this.clear();
    this.level.update((l) =>
      l ? { ...l, blocks: change([...l.blocks]), key: crypto.randomUUID(), touched: true } : l,
    );
  }

  /** A block that is shown goes behind the shown ones; one that is hidden goes behind them too, before the other hidden ones. */
  protected toggle(id: string, on: boolean): void {
    this.order((all) => {
      const rest = all.filter((b) => b.id !== id);
      const at = rest.filter((b) => b.shown).length;
      return [...rest.slice(0, at), { id, shown: on }, ...rest.slice(at)];
    });
  }

  protected move(id: string, by: 1 | -1): void {
    this.order((all) => {
      const at = all.findIndex((b) => b.id === id);
      const to = at + by;
      if (!all[to]?.shown) return all;
      [all[at], all[to]] = [all[to]!, all[at]!];
      return all;
    });
    focusAfterRender(this.injector, this.host, `[data-block="${id}"] [data-move="${by}"]`);
  }

  protected async saveLevel(): Promise<void> {
    const l = this.level();
    if (!l || this.busy()) return;
    this.clear();
    this.busy.set(true);
    try {
      const shown = l.blocks.filter((b) => b.shown).map((b) => b.id);
      await this.api.saveLevel(l.key, l.levelId, l.rowVersion, shown);
      this.level.update((now) => (now?.key === l.key ? { ...now, touched: false } : now));
      await this.load();
      this.saved.set(this.i18n.t('form.settings.saved'));
    } catch (error) {
      console.warn('a level of the form was not saved', error);
      this.stale.set(refused(error, GrpcStatus.ABORTED));
      this.problem.set(this.i18n.t(this.stale() ? 'form.settings.stale' : 'form.settings.failed'));
    } finally {
      this.busy.set(false);
    }
  }

  protected async reload(): Promise<void> {
    this.level.update((l) => (l ? { ...l, touched: false } : l));
    this.clear();
    await this.load();
  }

  protected edit(block?: FamilyFormBlock): void {
    this.blockProblem.set('');
    this.blockDone.set('');
    this.removing.set('');
    this.block.set({
      id: block?.id ?? '',
      rowVersion: block?.rowVersion ?? 0n,
      title: block?.title ?? '',
      note: block?.note ?? '',
      readers: block?.readers ?? FamilyFormReaders.FAMILY_FORM_READERS_OFFICE,
      fields: block?.fields.map((f) => this.field(f)) ?? [this.field()],
      key: crypto.randomUUID(),
      touched: false,
    });
    focusAfterRender(this.injector, this.host, '[data-e2e="form.block.name"]');
  }

  private field(f?: ChildField): FieldDraft {
    return {
      row: ++this.rows,
      key: f?.key ?? '',
      name: f?.name ?? '',
      kind: f?.kind ?? ChildFieldKind.CHILD_FIELD_KIND_TEXT,
      options: f?.options.map((o) => ({ id: o.id, name: o.name })) ?? [],
    };
  }

  protected type(change: Partial<Pick<BlockDraft, 'title' | 'note' | 'readers' | 'fields'>>): void {
    this.block.update((b) => (b ? { ...b, ...change, key: crypto.randomUUID(), touched: true } : b));
  }

  protected typeField(row: number, change: Partial<FieldDraft>): void {
    this.type({ fields: (this.block()?.fields ?? []).map((f) => (f.row === row ? { ...f, ...change } : f)) });
  }

  /** A choice begins with two options to fill in. */
  protected setKind(f: FieldDraft, kind: ChildFieldKind): void {
    const options = kind === this.Choice && f.options.length < 2 ? [...f.options, ...this.blank(2)] : f.options;
    this.typeField(f.row, { kind, options: options.slice(0, Math.max(2, f.options.length)) });
  }

  private blank(n: number): OptionDraft[] {
    return Array.from({ length: n }, () => ({ id: '', name: '' }));
  }

  protected setOption(f: FieldDraft, at: number, name: string): void {
    this.typeField(f.row, { options: f.options.map((o, i) => (i === at ? { ...o, name } : o)) });
  }

  protected addOption(f: FieldDraft): void {
    this.typeField(f.row, { options: [...f.options, ...this.blank(1)] });
  }

  protected withoutOption(f: FieldDraft, at: number): void {
    this.typeField(f.row, { options: f.options.filter((_, i) => i !== at) });
  }

  protected addField(): void {
    this.type({ fields: [...(this.block()?.fields ?? []), this.field()] });
  }

  protected withoutField(row: number): void {
    this.type({ fields: (this.block()?.fields ?? []).filter((f) => f.row !== row) });
  }

  protected closeBlock(): void {
    this.block.set(undefined);
    this.blockProblem.set('');
  }

  protected async saveBlock(): Promise<void> {
    const b = this.block();
    if (!b || this.busy()) return;
    this.blockProblem.set('');
    this.busy.set(true);
    const fields = b.fields.map((f) =>
      ChildField.fromPartial({
        key: f.key,
        name: f.name,
        kind: f.kind,
        options: f.kind === this.Choice ? f.options.filter((o) => o.id || o.name.trim()) : [],
      }),
    );
    try {
      const { id, title, note, readers, rowVersion } = b;
      await this.api.saveBlock(b.key, FamilyFormBlock.fromPartial({ id, title, note, readers, rowVersion, fields }));
      this.block.set(undefined);
      await this.load();
      this.blockDone.set(this.i18n.t('form.settings.saved'));
    } catch (error) {
      console.warn('a block of the form was not saved', error);
      this.blockProblem.set(this.i18n.t(this.why(error)));
    } finally {
      this.busy.set(false);
    }
  }

  protected async remove(id: string): Promise<void> {
    if (this.busy()) return;
    this.blockProblem.set('');
    this.blockDone.set('');
    this.busy.set(true);
    try {
      await this.api.removeBlock(crypto.randomUUID(), id);
      this.removing.set('');
      await this.load();
      this.blockDone.set(this.i18n.t('form.settings.removed'));
    } catch (error) {
      console.warn('a block of the form was not removed', error);
      this.blockProblem.set(this.i18n.t(this.why(error)));
    } finally {
      this.busy.set(false);
    }
  }

  private why(error: unknown): I18nKey {
    if (refused(error, GrpcStatus.ALREADY_EXISTS)) return 'form.settings.problem.taken';
    if (refused(error, GrpcStatus.ABORTED) || refused(error, GrpcStatus.NOT_FOUND)) return 'form.settings.stale';
    const message = error instanceof Error ? error.message : '';
    return PROBLEMS[message] ?? 'form.settings.failed';
  }
}

import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
  viewChildren,
} from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { OfferingType } from '../../../../gen/schulkern/epochs/v1/offerings';
import { zurichTime } from '../../../core/format/zurich-time';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { PALETTE, PALETTE_NAMES } from '../../../core/settings/palette';
import { SaveNote } from '../../../core/settings/save-note';
import { StaleSave } from '../../../core/settings/stale';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { epochsDictionary } from '../epochs.i18n';
import { KINDS, kindName } from '../teacher/labels';
import { modulesDictionary } from '../teacher/modules.i18n';
import { KindsApi } from './kinds.api';
import {
  GridDrafts,
  KIND_ORDER,
  KindRow,
  MAX_LABEL,
  canEdit,
  isDirty,
  kindRefusal,
  mergeRows,
  openedAfter,
  openedOf,
  rowsOf,
  toSave,
  withAdded,
} from './kinds';

/**
 * The kinds (*Arten*) of one time grid on the page *Zeitfenster* (board TimeWindows, slice 2D.11; UJ-17.S70, E45;
 * REQ-CUST-ACAD-039): per row the label, the kind (fixed once saved) and one of the 12 colours or none, as a list of
 * cards for the phone. *Speichern* saves the changed rows at once; *Entfernen* removes an unused Art at once (a used
 * one says how many offerings name it). The built-in label of a kind is never stored, so a row that is left as it is
 * is not sent. The settings page loads this component only when the feature epochs is on.
 */
@Component({
  selector: 'sk-kinds-panel',
  imports: [Button, Field, Icon, Input, SaveNote],
  templateUrl: './kinds-panel.html',
  providers: [KindsApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class KindsPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(KindsApi);
  private readonly injector = inject(Injector);
  private readonly labels = viewChildren<ElementRef<HTMLInputElement>>('label');

  /** The grid whose kinds are edited. */
  readonly gridId = input.required<string>();

  protected readonly value = value;
  protected readonly maxLabel = MAX_LABEL;
  protected readonly palette = PALETTE;
  protected readonly kinds = KINDS;
  protected readonly order = KIND_ORDER;
  protected readonly ready = signal(false);
  protected readonly failed = signal(false);
  protected readonly saved = signal<readonly OfferingType[]>([]);
  protected readonly rows = signal<KindRow[]>([]);
  /** The kind a new row gets. */
  protected readonly addKind = signal<ModuleKind>(ModuleKind.MODULE_KIND_GUIDED);
  protected readonly saving = signal(false);
  protected readonly note = signal('');
  /** The refusal of a save by row key: the text under the label (key 0: not about one row). */
  protected readonly errors = signal<Record<number, string>>({});
  /** The refusal of a removal by row key: the Art is used by offerings. */
  protected readonly blocked = signal<Record<number, string>>({});
  /** A refusal of one row, which may be far above the button. */
  protected readonly atRow = computed(() => Object.keys(this.errors()).some((k) => k !== '0'));
  /** What stands at the button when nothing was saved. */
  protected readonly unsaved = computed(() => {
    const stale = this.stale.text();
    if (stale) return this.i18n.t(stale);
    return this.atRow() ? this.i18n.t('settings.error.entry') : (this.errors()[0] ?? '');
  });
  protected readonly stale = new StaleSave();
  protected readonly dirty = computed(() => isDirty(this.rows(), this.saved(), this.builtin));
  private key = crypto.randomUUID();
  /** The unsaved rows of the grids left behind, so that choosing another grid drops nothing. */
  private readonly drafts = new GridDrafts();
  private shown = '';
  /** The grid whose rows are on the page: set only after a successful load, so a failed or late load keeps nothing wrong. */
  private readonly loadedGrid = signal('');
  /** False while another grid than the one shown is on the page: nothing can be changed, saved or removed then. */
  protected readonly editable = computed(() => canEdit(this.loadedGrid(), this.gridId()));

  protected readonly builtin = (kind: ModuleKind): string => kindName(this.i18n, kind);

  constructor() {
    // The dictionaries of the feature: the settings page does not load them.
    void Promise.all([
      this.i18n.register('epochs', epochsDictionary),
      this.i18n.register('modules', modulesDictionary),
    ]).then(() => this.ready.set(true));
    effect(() => {
      const grid = this.gridId();
      const ready = this.ready();
      if (!grid || !ready) return;
      untracked(() => {
        this.stash();
        this.shown = grid;
        this.stale.clear();
        void this.load(grid);
      });
    });
  }

  /** Keeps the unsaved rows of the grid that is shown, before another one is loaded. */
  private stash(): void {
    this.drafts.stash(this.shown, this.loadedGrid(), this.dirty(), this.rows(), this.saved());
  }

  private async load(grid: string): Promise<void> {
    try {
      const types = await this.api.list(grid);
      // A late answer for a grid that is not shown any more is ignored.
      if (grid !== this.gridId()) return;
      this.take(types);
      this.loadedGrid.set(grid);
      const draft = this.drafts.restore(grid);
      if (draft) {
        // Compared with, and sent as opened, is the list the draft was typed on.
        this.saved.set(draft.opened);
        this.rows.set(draft.rows);
      }
      this.failed.set(false);
    } catch (error) {
      console.warn('the kinds did not load', error);
      this.failed.set(true);
    }
  }

  /** Drops what was typed and shows the Arten as they are now. */
  protected reload(): Promise<void> {
    const grid = this.gridId();
    return this.stale.reload(async () => {
      const types = await this.api.list(grid);
      if (grid !== this.gridId()) return;
      this.drafts.forget(grid);
      this.take(types);
    });
  }

  private take(types: readonly OfferingType[]): void {
    this.saved.set(types);
    this.rows.set(rowsOf(types, this.builtin));
    this.errors.set({});
    this.blocked.set({});
    this.key = crypto.randomUUID();
  }

  private takeKeeping(types: readonly OfferingType[]): void {
    const before = this.saved();
    const draft = this.rows();
    this.saved.set(openedAfter(draft, types, this.builtin, before));
    this.rows.set(mergeRows(draft, types, this.builtin, before));
    this.errors.set({});
    this.blocked.set({});
    this.key = crypto.randomUUID();
  }

  protected paletteName(n: number): string {
    return this.i18n.t(PALETTE_NAMES[n] ?? PALETTE_NAMES[0]!);
  }

  protected kindText(kind: ModuleKind): string {
    return kindName(this.i18n, kind);
  }

  protected setLabel(key: number, label: string): void {
    this.rows.update((rows) => rows.map((r) => (r.key === key ? { ...r, label } : r)));
    this.clear(key);
  }

  protected setColour(key: number, colour: number): void {
    this.rows.update((rows) => rows.map((r) => (r.key === key ? { ...r, colour } : r)));
    this.clear(key);
  }

  protected setText(key: number, ownText: boolean): void {
    this.rows.update((rows) => rows.map((r) => (r.key === key ? { ...r, ownText } : r)));
    this.clear(key);
  }

  private clear(key: number): void {
    this.note.set('');
    this.errors.update((all) => Object.fromEntries(Object.entries(all).filter(([k]) => Number(k) !== key)));
  }

  /** A new row at the bottom of the list: into view, with the cursor in its name (issue 359). */
  protected add(): void {
    if (!this.editable()) return;
    this.rows.update((rows) => withAdded(rows, this.addKind()));
    this.note.set('');
    afterNextRender(
      () => {
        const label = this.labels().at(-1)?.nativeElement;
        label?.scrollIntoView?.({ block: 'center' });
        label?.focus({ preventScroll: true });
      },
      { injector: this.injector },
    );
  }

  /** Whether *Entfernen* shows: for a stored Art and a new row, not for the built-in label of a kind. */
  protected removable(r: KindRow): boolean {
    return r.id !== '' || r.added;
  }

  /** What a row says about its offerings: "wird von 2 Angeboten genutzt". */
  protected usesText(r: KindRow): string {
    if (r.uses === 0) return '';
    return this.i18n.t(r.uses === 1 ? 'epochs.kinds.usesOne' : 'epochs.kinds.uses', { n: r.uses });
  }

  protected async save(): Promise<void> {
    if (this.saving() || !this.dirty() || !this.editable()) return;
    this.errors.set({});
    this.blocked.set({});
    const send = toSave(this.rows(), this.saved(), this.builtin);
    // An empty label is refused here, next to its field.
    const empty = this.rows().filter((r) => send.some((s) => s.kind === r.kind && s.id === r.id) && !r.label.trim());
    if (empty.length > 0) {
      this.errors.set(Object.fromEntries(empty.map((r) => [r.key, this.i18n.t('epochs.kinds.error.label')])));
      return;
    }
    this.saving.set(true);
    this.note.set('');
    this.stale.clear();
    const opened = openedOf(send, this.saved(), this.gridId());
    try {
      const { types, savedAt } = await this.api.save(this.key, this.gridId(), send, opened);
      this.take(types);
      this.drafts.forget(this.gridId());
      this.note.set(this.i18n.t('settings.saved', { time: savedAt ? zurichTime(savedAt.toISOString()) : '' }));
    } catch (error) {
      console.warn('saving the kinds failed', error);
      this.refused(error);
    } finally {
      this.saving.set(false);
    }
  }

  /** Puts a refusal next to the row it is about; the draft stays as it was typed. */
  private refused(error: unknown): void {
    this.key = crypto.randomUUID();
    if (this.stale.refused(error)) return;
    const r =
      error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT ? kindRefusal(error.message) : null;
    if (r?.kind === 'taken') {
      const row = [...this.rows()].reverse().find((x) => x.label.trim().toLowerCase() === r.label.toLowerCase());
      this.errors.set({ [row?.key ?? 0]: this.i18n.t('epochs.kinds.error.taken') });
    } else if (r?.kind === 'label') {
      const row = this.rows().find((x) => !x.label.trim() || x.label.trim().length > MAX_LABEL);
      this.errors.set({ [row?.key ?? 0]: this.i18n.t('epochs.kinds.error.label') });
    } else {
      this.errors.set({ 0: this.i18n.t('epochs.kinds.error.failed') });
    }
  }

  protected async remove(r: KindRow): Promise<void> {
    if (!this.editable()) return;
    if (r.id === '') {
      this.rows.update((rows) => rows.filter((x) => x.key !== r.key));
      return;
    }
    this.note.set('');
    this.errors.set({});
    this.blocked.set({});
    try {
      // The other rows keep what was typed and not yet saved.
      this.takeKeeping(await this.api.remove(crypto.randomUUID(), r.id));
    } catch (error) {
      console.warn('removing the kind failed', error);
      const refusal =
        error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT ? kindRefusal(error.message) : null;
      this.blocked.set({
        [r.key]:
          refusal?.kind === 'inUse'
            ? this.i18n.t(refusal.n === 1 ? 'epochs.kinds.error.inUseOne' : 'epochs.kinds.error.inUse', {
                name: refusal.label || this.kindText(r.kind),
                n: refusal.n,
              })
            : this.i18n.t('epochs.kinds.error.failed'),
      });
    }
  }
}

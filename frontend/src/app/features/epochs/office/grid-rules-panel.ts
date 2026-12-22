import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GridGradeRule } from '../../../../gen/schulkern/epochs/v1/catalog';
import { zurichTime } from '../../../core/format/zurich-time';
import { I18n } from '../../../core/i18n/i18n';
import { GRADES, gradePick, value } from '../../../core/people/labels';
import { GridRuleNotes } from '../../../core/settings/grid-rule-notes';
import { SaveNote } from '../../../core/settings/save-note';
import { StaleSave } from '../../../core/settings/stale';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { epochsDictionary } from '../epochs.i18n';
import { GridRulesApi } from './grid-rules.api';
import { RuleRow, hasDuplicate, isDirty, rowsOf, storedFor, toSave, withAdded } from './grid-rules';

/**
 * *Auch sichtbar für* of one time grid on the page *Zeitfenster* (board TimeWindows, slice 2D.17; UJ-17.S79, E57, E58;
 * REQ-CUST-ACAD-043): the grades whose students also see the grid's offerings, each for a site (fixed for a grid of one
 * site, chosen for a grid of all sites), with the number of students the rule reaches. *Speichern* saves the whole list.
 * The default grid has none. The settings page loads this component only when the feature epochs is on.
 */
@Component({
  selector: 'sk-grid-rules-panel',
  imports: [Button, Field, Icon, Input, SaveNote],
  templateUrl: './grid-rules-panel.html',
  providers: [GridRulesApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class GridRulesPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(GridRulesApi);
  private readonly notes = inject(GridRuleNotes);

  /** The grid whose rules are edited, the site it covers ("" for all) and whether it is the default grid. */
  readonly gridId = input.required<string>();
  readonly gridSite = input<string>('');
  readonly isDefault = input<boolean>(false);
  readonly sites = input<readonly { id: string; name: string }[]>([]);

  protected readonly value = value;
  protected readonly grades = GRADES;
  protected readonly ready = signal(false);
  protected readonly failed = signal(false);
  protected readonly saved = signal<readonly GridGradeRule[]>([]);
  protected readonly rows = signal<RuleRow[]>([]);
  protected readonly saving = signal(false);
  protected readonly note = signal('');
  protected readonly errors = signal<Record<number, string>>({});
  protected readonly dirty = computed(() => isDirty(this.rows(), this.saved()));
  /** A refusal that stands at one row, which may be far above the button. */
  protected readonly atRow = computed(() => Object.keys(this.errors()).some((k) => k !== '0'));
  /** What stands at the button when nothing was saved. */
  protected readonly unsaved = computed(() => {
    const stale = this.stale.text();
    if (stale) return this.i18n.t(stale);
    return this.atRow() ? this.i18n.t('settings.error.entry') : (this.errors()[0] ?? '');
  });
  protected readonly stale = new StaleSave();
  private key = crypto.randomUUID();
  /** The grid whose rules are on the page: set only after a successful load, so nothing can be changed while another grid is shown. */
  private readonly loadedGrid = signal('');
  protected readonly editable = computed(() => this.loadedGrid() === this.gridId());

  constructor() {
    void this.i18n.register('epochs', epochsDictionary).then(() => this.ready.set(true));
    effect(() => {
      const grid = this.gridId();
      if (!this.ready() || this.isDefault()) return;
      untracked(() => {
        // Another grid: nothing of the one before stays on the page until the rules of this one arrive.
        this.loadedGrid.set('');
        this.saved.set([]);
        this.rows.set([]);
        this.errors.set({});
        this.stale.clear();
        this.note.set('');
        void this.load(grid);
      });
    });
  }

  private async load(grid: string): Promise<void> {
    try {
      const rules = await this.api.list(grid);
      if (grid !== this.gridId()) return;
      this.take(rules);
      this.loadedGrid.set(grid);
      this.failed.set(false);
    } catch (error) {
      console.warn('the rules did not load', error);
      this.failed.set(true);
    }
  }

  /** Drops what was typed and shows the list as it is now. */
  protected reload(): Promise<void> {
    const grid = this.gridId();
    return this.stale.reload(async () => {
      const rules = await this.api.list(grid);
      if (grid === this.gridId()) this.take(rules);
    });
  }

  private take(rules: readonly GridGradeRule[]): void {
    this.saved.set(rules);
    this.rows.set(rowsOf(rules));
    this.errors.set({});
    this.key = crypto.randomUUID();
    this.notes.rules.set({ gridId: this.gridId(), grades: rules.map((r) => r.grade) });
  }

  protected gradePick(grade: number): string {
    return gradePick(this.i18n, grade);
  }

  protected siteName(id: string): string {
    return id ? (this.sites().find((s) => s.id === id)?.name ?? '') : this.i18n.t('epochs.rules.allSites');
  }

  /** "6 · 4. Klasse · Spielhausen". */
  protected rowTitle(r: RuleRow): string {
    return `${gradePick(this.i18n, r.grade)} · ${this.siteName(r.siteId)}`;
  }

  protected storedFor(r: RuleRow): GridGradeRule | undefined {
    return storedFor(r, this.saved());
  }

  protected add(): void {
    if (!this.editable()) return;
    this.rows.update((rows) => withAdded(rows, this.gridSite()));
    this.note.set('');
  }

  protected setGrade(key: number, grade: number): void {
    if (!this.editable()) return;
    this.rows.update((rows) => rows.map((r) => (r.key === key ? { ...r, grade } : r)));
    this.errors.set({});
    this.note.set('');
  }

  protected setSite(key: number, siteId: string): void {
    if (!this.editable()) return;
    this.rows.update((rows) => rows.map((r) => (r.key === key ? { ...r, siteId } : r)));
    this.errors.set({});
    this.note.set('');
  }

  protected remove(key: number): void {
    if (!this.editable()) return;
    this.rows.update((rows) => rows.filter((r) => r.key !== key));
    this.errors.set({});
    this.note.set('');
  }

  protected async save(): Promise<void> {
    if (this.saving() || !this.dirty() || !this.editable()) return;
    const twice = hasDuplicate(this.rows());
    if (twice) {
      const last = [...this.rows()].reverse().find((r) => r.added);
      this.errors.set({ [last?.key ?? 0]: this.i18n.t('epochs.rules.error.twice') });
      return;
    }
    this.saving.set(true);
    this.note.set('');
    this.errors.set({});
    this.stale.clear();
    try {
      const { rules, savedAt } = await this.api.save(this.key, this.gridId(), toSave(this.rows()), this.saved());
      this.take(rules);
      this.note.set(this.i18n.t('settings.saved', { time: savedAt ? zurichTime(savedAt.toISOString()) : '' }));
    } catch (error) {
      console.warn('saving the rules failed', error);
      this.key = crypto.randomUUID();
      if (this.stale.refused(error)) return;
      const bad = error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT;
      this.errors.set({ 0: this.i18n.t(bad ? 'epochs.rules.error.invalid' : 'epochs.rules.error.failed') });
    } finally {
      this.saving.set(false);
    }
  }
}

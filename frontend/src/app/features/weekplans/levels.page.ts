import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { WeekPlanLevel } from '../../../gen/schulkern/weekplans/v1/weekplans';
import { BackLink } from '../../core/back-link';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { Leave, LeaveQuestion } from '../../core/leave';
import { checked, value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { StaleSave } from '../../core/settings/stale';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { MAX_AREAS, up } from './draft';
import { WeekCollection, WeekKeep } from './settings-cards';
import { WeekPlansApi } from './weekplans.api';

/** What is wrong with the areas of a level; undefined when it can be saved. */
export function wrongLevel(l: Pick<WeekPlanLevel, 'enabled' | 'areas'>): I18nKey | undefined {
  const names = l.areas.map((a) => a.trim().toLowerCase()).filter(Boolean);
  if (new Set(names).size !== names.length) return 'weekplans.error.areaTwice';
  return l.enabled && names.length === 0 ? 'weekplans.error.noArea' : undefined;
}

/**
 * *Einstellungen* of the week plans (boards WeekTaskLevels, WeekTaskLevelsPhone; REQ-CUST-ACAD-095; UJ-16.S100): the school admin says which levels work
 * with week plans and with which areas a new plan of the level begins.
 */
@Component({
  selector: 'sk-week-plan-levels-page',
  imports: [BackLink, Button, Chip, Icon, LeaveQuestion, RouterLink, SaveNote, WeekCollection, WeekKeep],
  template: `
    <header class="sk-pagehead">
      <div class="sk-vstack sk-vstack--tight">
        <a skButton variant="ghost" class="sk-btn--flush sk-self-start" sk-back routerLink="/week-plans">{{
          i18n.t('weekplans.title')
        }}</a>
        <h1 class="sk-h1 sk-m0">{{ i18n.t('weekplans.levels') }}</h1>
        <p class="sk-sm sk-muted sk-m0 sk-wp-lead">{{ i18n.t('weekplans.levels.lead') }}</p>
      </div>
    </header>
    <sk-leave />
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="weekplans.levels.failed">{{ i18n.t('weekplans.failed') }}</p>
    }
    @for (l of levels(); track l.levelId) {
      <section class="sk-card sk-vstack sk-wp-lead" [attr.aria-labelledby]="'wp-l-' + l.levelId" data-e2e="level">
        <div class="sk-wp-head">
          <h2 class="sk-h2 sk-m0" [id]="'wp-l-' + l.levelId" data-e2e="level.name">{{ l.name }}</h2>
          <span skChip [tone]="l.enabled ? 'ok' : 'neutral'" data-e2e="level.state">{{
            i18n.t(l.enabled ? 'weekplans.level.on' : 'weekplans.level.off')
          }}</span>
        </div>
        @if (draft()?.levelId === l.levelId) {
          <form class="sk-form" novalidate (submit)="save($event)" data-e2e="level.form">
            <label class="sk-check">
              <input
                type="checkbox"
                [checked]="draft()!.enabled"
                (change)="set({ enabled: checked($event) })"
                data-e2e="level.enabled"
              />
              {{ i18n.t('weekplans.level.enable') }}
            </label>
            <fieldset class="sk-wp-set">
              <legend class="sk-label">{{ i18n.t('weekplans.level.areas') }}</legend>
              <p class="sk-help sk-m0">{{ i18n.t('weekplans.level.areas.help') }}</p>
              @for (a of draft()!.areas; track $index) {
                <div class="sk-wp-edit" data-e2e="level.area">
                  <input
                    class="sk-input"
                    type="text"
                    autocomplete="off"
                    maxlength="60"
                    [attr.aria-label]="i18n.t('weekplans.area.n', { n: $index + 1 })"
                    [value]="a"
                    (input)="setArea($index, value($event))"
                    data-e2e="level.area.name"
                  />
                  <button
                    skButton
                    variant="ghost"
                    class="sk-btn--icon"
                    [disabled]="$first"
                    [attr.aria-label]="i18n.t('weekplans.up', { name: a })"
                    (click)="set({ areas: moved(draft()!.areas, $index) })"
                    data-e2e="level.area.up"
                  >
                    <sk-icon name="up" />
                  </button>
                  <button
                    skButton
                    variant="ghost"
                    class="sk-btn--icon"
                    [attr.aria-label]="i18n.t('weekplans.drop', { name: a })"
                    (click)="removeArea($index)"
                    data-e2e="level.area.remove"
                  >
                    <sk-icon name="trash" />
                  </button>
                </div>
              }
              <button
                skButton
                class="sk-self-start"
                [disabled]="draft()!.areas.length >= maxAreas"
                (click)="set({ areas: [...draft()!.areas, ''] })"
                data-e2e="level.area.add"
              >
                <sk-icon name="plus" />{{ i18n.t('weekplans.area.add') }}
              </button>
            </fieldset>
            <div class="sk-actions">
              <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="level.save">
                {{ i18n.t('weekplans.save') }}
              </button>
              <button skButton (click)="close()">{{ i18n.t('weekplans.cancel') }}</button>
            </div>
            <sk-save-note
              okId="level.none"
              badId="level.refused"
              [failed]="refusal()"
              [stale]="stale.is()"
              (reload)="renew()"
            />
          </form>
        } @else {
          <p class="sk-m0" data-e2e="level.areas">
            {{ l.areas.length > 0 ? l.areas.join(', ') : i18n.t('weekplans.level.noAreas') }}
          </p>
          <button skButton class="sk-self-start" (click)="open(l)" data-e2e="level.edit">
            <sk-icon name="edit" />{{ i18n.t('weekplans.edit') }}<span class="sk-vh">: {{ l.name }}</span>
          </button>
          <sk-save-note
            okId="level.saved"
            badId="level.none"
            [saved]="saved() === l.levelId ? i18n.t('weekplans.saved') : ''"
          />
        }
      </section>
    }
    <sk-week-collection />
    <sk-week-keep />
  `,
  providers: [Leave],
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekPlanLevelsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(WeekPlansApi);
  private readonly leave = inject(Leave);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly moved = up<string>;
  protected readonly maxAreas = MAX_AREAS;

  protected readonly levels = signal<readonly WeekPlanLevel[]>([]);
  protected readonly failed = signal(false);
  /** The level in the form, with the version it was opened with. */
  protected readonly draft = signal<WeekPlanLevel | undefined>(undefined);
  private before = '';
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly stale = new StaleSave();
  private readonly problem = signal<I18nKey | undefined>(undefined);
  protected readonly refusal = computed(() => {
    const key = this.stale.text() ?? this.problem();
    return key ? this.i18n.t(key) : '';
  });

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load().catch(() => this.failed.set(true)));
    });
    this.leave.watch({
      dirty: () => !!this.draft() && this.says(this.draft()!) !== this.before,
      discard: () => this.close(),
    });
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  private latest = 0;
  private async load(): Promise<void> {
    const call = ++this.latest;
    const levels = await this.api.levels();
    if (call !== this.latest) return;
    this.levels.set(levels);
    this.failed.set(false);
  }

  private says(l: WeekPlanLevel): string {
    return JSON.stringify([l.enabled, l.areas]);
  }

  /** A level that never had a template begins with an example she changes. */
  protected async open(l: WeekPlanLevel): Promise<void> {
    if (!(await this.leave.mayLeave())) return;
    const areas = l.rowVersion === 0n ? this.i18n.t('weekplans.level.example').split('|') : l.areas;
    this.saved.set('');
    this.problem.set(undefined);
    this.stale.clear();
    this.draft.set({ ...l, areas });
    this.before = this.says({ ...l, areas });
  }

  protected close(): void {
    this.draft.set(undefined);
    this.stale.clear();
  }

  protected set(change: Partial<WeekPlanLevel>): void {
    this.draft.update((d) => d && { ...d, ...change });
  }

  protected setArea(at: number, name: string): void {
    this.set({ areas: this.draft()!.areas.map((a, i) => (i === at ? name : a)) });
  }

  protected removeArea(at: number): void {
    this.set({ areas: this.draft()!.areas.filter((_, i) => i !== at) });
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    const d = this.draft();
    if (!d || this.busy()) return;
    this.stale.clear();
    this.problem.set(wrongLevel(d));
    if (this.problem()) return;
    this.busy.set(true);
    try {
      await this.api.saveLevel({ ...d, areas: d.areas.map((a) => a.trim()).filter(Boolean) });
      this.draft.set(undefined);
      this.saved.set(d.levelId);
      await this.load();
    } catch (error) {
      console.warn('the level was not saved', error);
      if (!this.stale.refused(error)) this.problem.set('weekplans.error.save');
    } finally {
      this.busy.set(false);
    }
  }

  /** *Neuen Stand laden*: the form opens again on what somebody else saved. */
  protected async renew(): Promise<void> {
    const id = this.draft()?.levelId;
    await this.stale.reload(() => this.load());
    if (this.stale.is()) return;
    this.draft.set(undefined);
    const now = this.levels().find((l) => l.levelId === id);
    if (now) await this.open(now);
  }
}

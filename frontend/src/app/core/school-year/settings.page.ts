import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GetYearSettingsResponse, YearCoachRule, YearSettings } from '../../../gen/schulkern/core/v1/school_year';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { BackLink } from '../back-link';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { checked, gradePick, value } from '../people/labels';
import { SaveNote } from '../settings/save-note';
import { StaleSave } from '../settings/stale';
import { kids } from './children';
import { SchoolYearApi } from './school-year.api';

const WAITS: readonly { minutes: number; key: I18nKey }[] = [
  { minutes: 0, key: 'schoolyear.settings.wait.none' },
  { minutes: 10, key: 'schoolyear.settings.wait.10' },
  { minutes: 30, key: 'schoolyear.settings.wait.30' },
  { minutes: 120, key: 'schoolyear.settings.wait.120' },
  { minutes: 1440, key: 'schoolyear.settings.wait.1440' },
];

/**
 * The settings of the preparation (board Rollover, slice 11A.2c; REQ-CUST-GOV-063; UJ-07.S34), for the school admin: the last grade with how many
 * children it lets go, the coach at a change of the level, whether the weeks are checked every year, and how long a release can be taken back.
 */
@Component({
  selector: 'sk-year-settings-page',
  imports: [BackLink, Button, Field, Input, LeaveQuestion, RouterLink, SaveNote],
  providers: [Leave],
  template: `
    <sk-leave />
    <header class="sk-pagehead">
      <div class="sk-vstack sk-vstack--tight">
        <a sk-back skButton variant="ghost" class="sk-btn--flush sk-self-start" routerLink="/school-year">{{
          i18n.t('schoolyear.none.title')
        }}</a>
        <h1 class="sk-h1 sk-m0">{{ i18n.t('schoolyear.settings.title') }}</h1>
        <p class="sk-sm sk-muted sk-m0">{{ i18n.t('schoolyear.settings.lead') }}</p>
      </div>
    </header>
    @if (failed()) {
      <p class="sk-error" role="alert">{{ i18n.t('schoolyear.loadFailed') }}</p>
    }
    @if (form(); as f) {
      <form
        class="sk-card sk-form sk-sy-narrow"
        novalidate
        (submit)="$event.preventDefault(); save()"
        data-e2e="schoolyear.settings"
      >
        <sk-field
          [label]="i18n.t('schoolyear.settings.lastGrade')"
          [help]="i18n.t('schoolyear.settings.lastGrade.help')"
        >
          <select skInput (change)="set({ lastGrade: number($event) })" data-e2e="schoolyear.settings.lastGrade">
            @for (g of grades; track g) {
              <option [value]="g" [selected]="g === f.lastGrade">{{ pick(g) }}</option>
            }
          </select>
        </sk-field>
        @if (finish(); as text) {
          <p class="sk-m0 sk-strong" role="status" data-e2e="schoolyear.settings.finish">{{ text }}</p>
        }
        <sk-field [label]="i18n.t('schoolyear.settings.coach')">
          <select skInput (change)="set({ coachOnLevelChange: number($event) })" data-e2e="schoolyear.settings.coach">
            <option
              [value]="rules.YEAR_COACH_RULE_KEEP"
              [selected]="f.coachOnLevelChange === rules.YEAR_COACH_RULE_KEEP"
            >
              {{ i18n.t('schoolyear.settings.coach.keep') }}
            </option>
            <option
              [value]="rules.YEAR_COACH_RULE_OPEN"
              [selected]="f.coachOnLevelChange === rules.YEAR_COACH_RULE_OPEN"
            >
              {{ i18n.t('schoolyear.settings.coach.open') }}
            </option>
          </select>
        </sk-field>
        <label class="sk-check"
          ><input
            type="checkbox"
            [checked]="f.checkWeeks"
            (change)="set({ checkWeeks: checked($event) })"
            data-e2e="schoolyear.settings.weeks"
          />{{ i18n.t('schoolyear.settings.weeks') }}</label
        >
        <sk-field [label]="i18n.t('schoolyear.settings.wait')">
          <select skInput (change)="set({ releaseWaitMinutes: number($event) })" data-e2e="schoolyear.settings.wait">
            @if (ownWait(); as minutes) {
              <option [value]="minutes" selected>
                {{ i18n.t('schoolyear.settings.wait.minutes', { n: minutes }) }}
              </option>
            }
            @for (w of waits; track w.minutes) {
              <option [value]="w.minutes" [selected]="w.minutes === f.releaseWaitMinutes">{{ i18n.t(w.key) }}</option>
            }
          </select>
        </sk-field>
        <p class="sk-help sk-m0">{{ i18n.t('schoolyear.settings.effect') }}</p>
        <sk-save-note
          okId="schoolyear.settings.saved"
          badId="schoolyear.settings.failed"
          [saved]="saved()"
          [failed]="notSaved()"
          [stale]="stale.is()"
          (reload)="reload()"
        />
        <div class="sk-actions">
          <button
            skButton
            variant="primary"
            type="submit"
            [disabled]="busy() || !dirty()"
            data-e2e="schoolyear.settings.save"
          >
            {{ i18n.t('schoolyear.save') }}
          </button>
        </div>
      </form>
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearSettingsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchoolYearApi);
  private readonly leave = inject(Leave);
  protected readonly checked = checked;
  protected readonly rules = YearCoachRule;
  protected readonly waits = WAITS;
  protected readonly grades = Array.from({ length: 13 }, (_, g) => g);

  private readonly answer = signal<GetYearSettingsResponse | undefined>(undefined);
  protected readonly form = signal<YearSettings | undefined>(undefined);
  private readonly opened = signal<YearSettings | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  private readonly problem = signal('');
  protected readonly stale = new StaleSave();
  protected readonly notSaved = computed(() => {
    const stale = this.stale.text();
    return stale ? this.i18n.t(stale) : this.problem();
  });
  protected readonly dirty = computed(() => {
    const [f, was] = [this.form(), this.opened()];
    return !!f && !!was && (Object.keys(f) as (keyof YearSettings)[]).some((k) => f[k] !== was[k]);
  });
  /** How many children of the running year finish with the last grade of the form, before it is saved. */
  protected readonly finish = computed(() => {
    const n = this.answer()?.finish[this.form()?.lastGrade ?? -1];
    return n === undefined
      ? ''
      : this.i18n.t(n === 1 ? 'schoolyear.settings.finish.one' : 'schoolyear.settings.finish', {
          children: kids(this.i18n, n),
        });
  });
  /** A time that is none of the choices stays one until she takes another. */
  protected readonly ownWait = computed(() => {
    const minutes = this.form()?.releaseWaitMinutes ?? 0;
    return WAITS.some((w) => w.minutes === minutes) ? 0 : minutes;
  });

  constructor() {
    this.leave.watch({ dirty: () => this.dirty(), discard: () => this.form.set(this.opened()) });
    effect(() => {
      this.api.changes();
      untracked(() => void this.load(false).catch((error: unknown) => this.away(error)));
    });
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  private away(error: unknown): void {
    console.warn('the settings of the preparation did not load', error);
    if (!this.form()) this.failed.set(true);
  }

  private latest = 0;
  /** The numbers follow what others change; what she typed stays unless `anew`. */
  private async load(anew: boolean): Promise<void> {
    const call = ++this.latest;
    const answer = await this.api.settings();
    if (call !== this.latest) return;
    this.answer.set(answer);
    this.failed.set(false);
    if (!anew && this.dirty()) return;
    this.opened.set(answer.settings);
    this.form.set(answer.settings);
  }

  protected number(event: Event): number {
    return Number(value(event));
  }

  protected pick(grade: number): string {
    return gradePick(this.i18n, grade);
  }

  protected set(change: Partial<YearSettings>): void {
    this.saved.set('');
    this.form.update((f) => f && { ...f, ...change });
  }

  protected async save(): Promise<void> {
    const [f, was] = [this.form(), this.opened()];
    if (!f || !was || this.busy()) return;
    this.busy.set(true);
    this.saved.set('');
    this.problem.set('');
    this.stale.clear();
    try {
      await this.api.saveSettings(f, was);
      this.opened.set(f);
      this.saved.set(this.i18n.t('schoolyear.settings.saved'));
    } catch (error) {
      console.warn('the settings of the preparation were not saved', error);
      if (!this.stale.refused(error)) this.problem.set(this.i18n.t('schoolyear.notSaved'));
    } finally {
      this.busy.set(false);
    }
  }

  protected reload(): Promise<void> {
    return this.stale.reload(() => this.load(true));
  }
}

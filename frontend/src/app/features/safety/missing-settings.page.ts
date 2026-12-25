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
import { SafetySettings } from '../../../gen/schulkern/safety/v1/missing';
import { I18n } from '../../core/i18n/i18n';
import { Leave, LeaveQuestion } from '../../core/leave';
import { value } from '../../core/people/labels';
import { newestOf } from '../../core/rpc/live-api';
import { EditState } from '../../core/settings/edit-state';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { MissingApi } from './missing.api';

interface Draft {
  version: bigint;
  office: boolean;
  coach: boolean;
  wait: boolean;
  minutes: string;
}

/** Who is told of a child missing after an alarm, and whether the parents wait (board SettingsDaily; UJ-09.S89), for the school admin. */
@Component({
  selector: 'sk-missing-settings-page',
  imports: [Button, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote],
  providers: [Leave],
  template: `
    <header class="sk-pagehead">
      <div>
        <a skButton variant="ghost" class="sk-btn--flush sk-self-start" [type]="null" routerLink="/settings">
          <sk-icon name="back" />{{ i18n.t('settings.title') }}
        </a>
        <h1 class="sk-h1">{{ i18n.t('settings.missing.title') }}</h1>
      </div>
    </header>
    <sk-leave />
    @if (failed()) {
      <p class="sk-error" role="alert"><sk-icon name="alert" />{{ i18n.t('settings.error.load') }}</p>
    }
    @if (form.draft(); as d) {
      <form
        [attr.inert]="form.saving() ? '' : null"
        class="sk-card sk-form sk-dl-form"
        novalidate
        (submit)="$event.preventDefault(); save()"
        data-e2e="missing.settings"
      >
        <fieldset class="sk-dl-set">
          <legend class="sk-label">{{ i18n.t('missing.settings.told') }}</legend>
          <label class="sk-check">
            <input
              type="checkbox"
              [checked]="d.office"
              (change)="form.set({ office: !d.office })"
              data-e2e="missing.settings.office"
            />
            {{ i18n.t('missing.told.office') }}
          </label>
          <label class="sk-check">
            <input
              type="checkbox"
              [checked]="d.coach"
              (change)="form.set({ coach: !d.coach })"
              data-e2e="missing.settings.coach"
            />
            {{ i18n.t('missing.settings.coach') }}
          </label>
        </fieldset>
        <fieldset class="sk-dl-set">
          <legend class="sk-label">{{ i18n.t('missing.settings.parents') }}</legend>
          <label class="sk-check">
            <input
              type="radio"
              name="ms-parents"
              [checked]="!d.wait"
              (change)="form.set({ wait: false })"
              data-e2e="missing.settings.now"
            />
            {{ i18n.t('missing.settings.now') }}
          </label>
          <label class="sk-check">
            <input
              type="radio"
              name="ms-parents"
              [checked]="d.wait"
              (change)="form.set({ wait: true })"
              data-e2e="missing.settings.wait"
            />
            {{ i18n.t('missing.settings.wait') }}
          </label>
        </fieldset>
        @if (d.wait) {
          <div class="sk-banner" role="note" data-e2e="missing.settings.risk">
            <sk-icon name="alert" /><span class="sk-grow sk-min0">{{ i18n.t('missing.settings.risk') }}</span>
          </div>
          <sk-field
            [label]="i18n.t('missing.settings.minutes')"
            [help]="i18n.t('missing.settings.minutes.help')"
            [error]="wrong() ? i18n.t('missing.settings.minutes.error') : ''"
          >
            <input
              skInput
              class="sk-num"
              type="text"
              inputmode="numeric"
              autocomplete="off"
              [value]="d.minutes"
              (input)="form.set({ minutes: value($event) })"
              data-e2e="missing.settings.minutes"
            />
          </sk-field>
        }
        <div class="sk-actions">
          <button skButton variant="primary" type="submit" [disabled]="form.saving()" data-e2e="missing.settings.save">
            {{ i18n.t('missing.settings.save') }}
          </button>
        </div>
      </form>
    }
    <sk-save-note
      okId="missing.settings.saved"
      badId="missing.settings.note"
      [saved]="saved()"
      [failed]="note()"
      [jump]="form.tried()"
      [stale]="form.stale.is()"
      (reload)="reload()"
    />
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MissingSettingsPage {
  private readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MissingApi);
  protected readonly value = value;
  protected readonly failed = signal(false);
  protected readonly form = new EditState<Draft>();
  protected readonly saved = signal('');
  private readonly minutes = computed(() => {
    const text = this.form.draft()?.minutes.trim() ?? '';
    const n = /^\d{1,2}$/.test(text) ? Number(text) : 0;
    return n >= 1 && n <= 60 ? n : undefined;
  });
  protected readonly wrong = computed(() => this.form.tried() && this.minutes() === undefined);
  protected readonly note = computed(() => {
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    if (this.wrong()) return this.i18n.t('settings.error.entry');
    return this.form.refusal() ? this.i18n.t('settings.error.save') : '';
  });

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch(this.form));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** The guard of the route. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  private readonly loads = newestOf();
  private async load(): Promise<void> {
    const newest = this.loads();
    try {
      const s = await this.api.settings();
      if (!newest()) return;
      this.failed.set(false);
      if (!this.form.dirty() && !this.form.saving()) this.open(s);
    } catch (error) {
      console.warn('who is told of a missing child did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  private open(s: SafetySettings): void {
    const { version, tellsOffice: office, tellsCoach: coach, parentsWait: wait } = s;
    this.form.open({ version, office, coach, wait, minutes: String(s.takeOverMinutes) });
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    this.saved.set('');
    if (this.wrong()) return;
    const done = await this.form.run((d, keyOf) => {
      const settings: SafetySettings = {
        version: d.version,
        tellsOffice: d.office,
        tellsCoach: d.coach,
        parentsWait: d.wait,
        takeOverMinutes: Number(d.minutes),
      };
      return this.api.saveSettings(keyOf(settings), settings);
    });
    if (!done) return;
    this.form.close();
    this.saved.set(this.i18n.t('missing.settings.saved'));
    await this.load();
  }

  protected reload(): Promise<void> {
    return this.form.stale.reload(async () => this.open(await this.api.settings()));
  }
}

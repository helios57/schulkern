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
import { NgTemplateOutlet } from '@angular/common';
import { RouterLink } from '@angular/router';
import { RollCallRule, RollCallSettings } from '../../../gen/schulkern/safety/v1/roll_call';
import { I18n } from '../../core/i18n/i18n';
import { Leave, LeaveQuestion } from '../../core/leave';
import { value } from '../../core/people/labels';
import { newestOf } from '../../core/rpc/live-api';
import { EditState } from '../../core/settings/edit-state';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { RollApi } from './roll.api';

interface Draft {
  version: bigint;
  school: RollCallRule;
  rules: readonly RollCallRule[];
  minutes: string;
  infoOnly: boolean;
  count: string;
  weeks: string;
}

const CLOCK = /^(([01]\d|2[0-3]):[0-5]\d)?$/;
const between = (text: string, from: number, to: number) =>
  /^\d{1,2}$/.test(text.trim()) && Number(text) >= from && Number(text) <= to;
const right = (r: RollCallRule) => CLOCK.test(r.morningDue.trim()) && CLOCK.test(r.afternoonDue.trim());

/**
 * How the levels check in (board SettingsDaily; UJ-09.S31): what holds for the school, and for a level of a site its own rule; how long the guardians may take to
 * answer, whether guardians for information only are alerted too, and from when on the overview marks somebody who is often late.
 */
@Component({
  selector: 'sk-roll-settings-page',
  imports: [Button, Field, Icon, Input, LeaveQuestion, NgTemplateOutlet, RouterLink, SaveNote],
  providers: [Leave],
  templateUrl: './roll-settings.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RollSettingsPage {
  private readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(RollApi);
  protected readonly value = value;
  protected readonly clock = CLOCK;
  protected readonly failed = signal(false);
  protected readonly form = new EditState<Draft>();
  protected readonly saved = signal('');
  protected readonly wrongMinutes = computed(
    () => this.form.tried() && !between(this.form.draft()?.minutes ?? '', 5, 30),
  );
  protected readonly wrongCount = computed(() => this.form.tried() && !between(this.form.draft()?.count ?? '', 1, 50));
  protected readonly wrongWeeks = computed(() => this.form.tried() && !between(this.form.draft()?.weeks ?? '', 1, 52));
  private readonly wrong = computed(() => {
    const d = this.form.draft();
    return (
      this.wrongMinutes() ||
      this.wrongCount() ||
      this.wrongWeeks() ||
      (this.form.tried() && !!d && ![d.school, ...d.rules.filter((r) => r.own)].every(right))
    );
  });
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
      console.warn('the settings of the check-in did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  private open(s: RollCallSettings): void {
    this.form.open({
      version: s.version,
      school: s.school!,
      rules: s.rules,
      minutes: String(s.windowMinutes),
      infoOnly: s.tellsInfoOnly,
      count: String(s.lateCount),
      weeks: String(s.lateWeeks),
    });
  }

  protected nameOf(r: RollCallRule): string {
    return [r.levelName, r.siteName].filter(Boolean).join(' ');
  }

  /** Changes the rule of the school (at -1) or of a level. */
  protected change(at: number, patch: Partial<RollCallRule>): void {
    const d = this.form.draft();
    if (!d) return;
    if (at < 0) this.form.set({ school: { ...d.school, ...patch } });
    else this.form.set({ rules: d.rules.map((r, i) => (i === at ? { ...r, ...patch } : r)) });
  }

  /** A level gets a rule of its own, which begins as the one of the school, or gives it up. */
  protected own(at: number, own: boolean): void {
    const { ticking, parentsWait, morningDue, afternoonDue } = this.form.draft()!.school;
    this.change(at, { own, ticking, parentsWait, morningDue, afternoonDue });
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    this.saved.set('');
    if (this.wrong()) return;
    const trimmed = (r: RollCallRule) => ({
      ...r,
      morningDue: r.own ? r.morningDue.trim() : '',
      afternoonDue: r.own ? r.afternoonDue.trim() : '',
    });
    const done = await this.form.run((d, keyOf) => {
      const settings: RollCallSettings = {
        version: d.version,
        school: trimmed({ ...d.school, own: true }),
        rules: d.rules.map(trimmed),
        windowMinutes: Number(d.minutes),
        tellsInfoOnly: d.infoOnly,
        lateCount: Number(d.count),
        lateWeeks: Number(d.weeks),
      };
      return this.api.saveSettings(keyOf(settings), settings);
    });
    if (!done) return;
    this.form.close();
    this.saved.set(this.i18n.t('roll.settings.saved'));
    await this.load();
  }

  protected reload(): Promise<void> {
    return this.form.stale.reload(async () => this.open(await this.api.settings()));
  }
}

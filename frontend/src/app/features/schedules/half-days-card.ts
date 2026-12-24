import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { SingleFlight } from '../../core/rpc/single-flight';
import { LevelHalfDays, ScheduleSettings } from '../../../gen/schulkern/schedules/v1/schedules';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n } from '../../core/i18n/i18n';
import { checked, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { HalfPick } from './half-pick';
import { count, countText, names, whole } from './half-days';
import { SchedulesApi } from './schedules.api';
import { schedulesDictionary } from './schedules.i18n';

/** The longest notice period in days. */
const MAX_NOTICE = 365;

/**
 * *Halbtage* in the school settings (board SettingsSchool; slice 5B.1; UJ-02.S30, S36, S37, E31, E36; REQ-CUST-GOV-040): the minimum per
 * week, the mandatory half-days of each level, the notice period and, while the school has epochs, whether a change starts with one.
 * Every rule warns; none blocks. The settings page loads this card only when the feature schedules is on.
 */
@Component({
  selector: 'sk-half-days-card',
  imports: [Button, Chip, Field, HalfPick, Input],
  providers: [SchedulesApi],
  templateUrl: './half-days-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class HalfDaysCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchedulesApi);
  protected readonly value = value;
  protected readonly checked = checked;

  protected readonly ready = signal(false);
  protected readonly failed = signal(false);
  protected readonly settings = signal<ScheduleSettings | undefined>(undefined);
  protected readonly editing = signal(false);
  protected readonly minimum = signal('');
  protected readonly notice = signal('');
  protected readonly epochStart = signal(false);
  protected readonly levels = signal<readonly LevelHalfDays[]>([]);
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly error = signal<'' | 'save' | 'stale'>('');
  protected readonly savedAt = signal('');
  private key = '';
  /** The version the form was opened on. */
  private version = 0n;

  private readonly min = computed(() => whole(this.minimum(), 1, 10));
  private readonly days = computed(() => whole(this.notice(), 0, MAX_NOTICE));
  protected readonly minError = computed(() =>
    this.tried() && this.min() === undefined ? this.i18n.t('schedules.settings.min.error') : undefined,
  );
  protected readonly noticeError = computed(() =>
    this.tried() && this.days() === undefined ? this.i18n.t('schedules.settings.notice.error') : undefined,
  );

  constructor() {
    void this.i18n.register('schedules', schedulesDictionary).then(() => this.ready.set(true));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    try {
      this.settings.set(await this.api.settings());
      this.failed.set(false);
    } catch (error) {
      console.warn('the rules for half-days did not load', error);
      this.failed.set(true);
    }
  }

  protected minText(s: ScheduleSettings): string {
    return countText(this.i18n, s.minHalfDays);
  }
  protected noticeText(s: ScheduleSettings): string {
    if (s.noticeDays === 0) return this.i18n.t('schedules.settings.notice.none');
    return this.i18n.t(s.noticeDays === 1 ? 'schedules.settings.notice.one' : 'schedules.settings.notice.days', {
      n: s.noticeDays,
    });
  }
  protected mandatoryText(l: LevelHalfDays): string {
    return names(this.i18n, l.mandatory) || this.i18n.t('schedules.settings.mandatory.none');
  }

  protected open(s: ScheduleSettings): void {
    this.minimum.set(String(s.minHalfDays));
    this.notice.set(String(s.noticeDays));
    this.epochStart.set(s.epochStartOnly);
    this.levels.set(s.levels);
    this.version = s.version;
    this.key = crypto.randomUUID();
    this.tried.set(false);
    this.error.set('');
    this.savedAt.set('');
    this.editing.set(true);
  }

  protected setLevel(levelId: string, mandatory: string): void {
    this.levels.update((all) => all.map((l) => (l.levelId === levelId ? { ...l, mandatory } : l)));
  }

  protected async save(): Promise<void> {
    this.tried.set(true);
    const [minHalfDays, noticeDays] = [this.min(), this.days()];
    if (minHalfDays === undefined || noticeDays === undefined || this.saving()) return;
    this.saving.set(true);
    try {
      const answer = await this.api.saveSettings({
        idempotencyKey: this.key,
        expectedVersion: this.version,
        minHalfDays,
        noticeDays,
        epochStartOnly: this.epochStart(),
        levels: this.levels().filter((l) => count(l.mandatory) > 0),
      });
      this.settings.set(answer.settings);
      this.savedAt.set(answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '');
      this.editing.set(false);
      this.error.set('');
    } catch (error) {
      console.warn('the rules for half-days were not saved', error);
      this.error.set(error instanceof GrpcError && error.code === GrpcStatus.ABORTED ? 'stale' : 'save');
    } finally {
      this.saving.set(false);
    }
  }
}

import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { CompletionReminders } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { zurichTime } from '../../../core/format/zurich-time';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { epochsDictionary } from '../epochs.i18n';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { isStale } from '../../../core/drafts/draft-field';
import { Typing } from '../teacher/typing';
import { REMINDERS, daysOf, parseDays, remindersOf } from './completion-reminders';

/**
 * *Erinnerungen an offene Abschlüsse* in the school settings (board SettingsSchool, slice 2F.10; REQ-CUST-ACAD-018; UJ-17.S91, E91): how
 * many reminders a teacher with open completions gets after an epoch (none to three) and the days of each. The settings page loads
 * this component only when the feature epochs is on.
 */
@Component({
  selector: 'sk-completion-reminders-panel',
  imports: [Button, Chip, Field, Icon, Input],
  templateUrl: './completion-reminders-panel.html',
  providers: [EvaluationApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CompletionRemindersPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EvaluationApi);

  protected readonly value = value;
  protected readonly counts = [0, 1, 2, 3] as const;
  protected readonly ready = signal(false);
  protected readonly failed = signal(false);
  protected readonly current = signal<CompletionReminders | undefined>(undefined);
  protected readonly editing = signal(false);
  protected readonly count = signal(0);
  /** The days as typed, of all three reminders: a lower count keeps what was typed for the later ones. */
  protected readonly days = signal<readonly string[]>([]);
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly saveFailed = signal(false);
  /** Another person saved the reminders meanwhile: what is typed stays, the new state shows, and the next *Speichern* replaces it. */
  protected readonly stale = signal(false);
  private version = 0n;
  private readonly typing = new Typing();
  protected readonly savedAt = signal('');
  /** The reminders that hold: "1. Erinnerung: 7 Tage nach der Abschlusswoche". */
  protected readonly rows = computed(() => {
    const r = this.current();
    if (!r) return [];
    return REMINDERS.slice(0, r.count).map((k, i) => ({
      label: this.i18n.t(k.label),
      text: `${daysOf(r)[i]} ${this.i18n.t(k.unit)}`,
    }));
  });
  protected readonly form = computed(() =>
    REMINDERS.slice(0, this.count()).map((k, i) => ({
      index: i,
      label: `${this.i18n.t(k.label)} (${this.i18n.t(k.unit)})`,
      help: this.i18n.t(k.help),
      days: this.days()[i] ?? '',
      bad: this.tried() && parseDays(this.days()[i] ?? '') === undefined,
    })),
  );
  private key = crypto.randomUUID();

  constructor() {
    void this.i18n.register('epochs', epochsDictionary).then(() => this.ready.set(true));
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
      this.current.set(await this.api.reminders());
      this.failed.set(false);
    } catch (error) {
      console.warn('the reminders did not load', error);
      this.failed.set(true);
    }
  }

  protected open(): void {
    const r = this.current();
    if (!r) return;
    this.count.set(r.count);
    this.days.set(daysOf(r).map(String));
    this.tried.set(false);
    this.version = r.rowVersion;
    this.saveFailed.set(false);
    this.stale.set(false);
    this.savedAt.set('');
    this.key = crypto.randomUUID();
    this.editing.set(true);
  }

  protected cancel(): void {
    this.editing.set(false);
  }

  protected setCount(n: number): void {
    this.count.set(n);
    this.typing.touch();
  }

  protected setDays(index: number, text: string): void {
    this.typing.touch();
    this.days.update((d) => d.map((v, i) => (i === index ? text : v)));
  }

  protected async save(): Promise<void> {
    this.tried.set(true);
    const reminders = remindersOf(this.count(), this.days());
    if (!reminders || this.saving()) return;
    this.saving.set(true);
    const mark = this.typing.mark();
    try {
      const saved = await this.api.saveReminders(this.key, { ...reminders, rowVersion: this.version });
      this.current.set(saved.reminders);
      this.savedAt.set(saved.savedAt ? zurichTime(saved.savedAt.toISOString()) : '');
      this.saveFailed.set(false);
      this.version = saved.reminders.rowVersion;
      this.key = crypto.randomUUID();
      // Something changed while the save ran: the form stays open with it.
      if (this.typing.saved(mark)) this.editing.set(false);
    } catch (error) {
      console.warn('the reminders were not saved', error);
      this.saveFailed.set(true);
      this.stale.set(isStale(error));
      if (isStale(error)) {
        await this.load();
        this.version = this.current()?.rowVersion ?? this.version;
      }
      this.key = crypto.randomUUID();
    } finally {
      this.saving.set(false);
    }
  }
}

import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError } from 'nggorpc';
import {
  DatesYear,
  HolidayFileEntry,
  HolidayFileState,
  PreviewHolidayFileResponse,
} from '../../../gen/schulkern/core/v1/dates';
import { Button } from '../../ui/button';
import { Chip, ChipTone } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { I18n, I18nKey } from '../i18n/i18n';
import { checked, value } from '../people/labels';
import { StaleSave } from '../settings/stale';
import { DatesApi } from './dates.api';
import { daysText } from './words';

/** The longest file the server takes. */
const MAX_FILE_BYTES = 150 * 1024;

const { HOLIDAY_FILE_STATE_NEW: NEW, HOLIDAY_FILE_STATE_CHANGED: CHANGED } = HolidayFileState;

/** How an entry of the file stands to the school year, in words. */
const STATES: Partial<Record<HolidayFileState, { text: I18nKey; tone: ChipTone }>> = {
  [NEW]: { text: 'dates.import.new', tone: 'ok' },
  [CHANGED]: { text: 'dates.import.changed', tone: 'accent' },
  [HolidayFileState.HOLIDAY_FILE_STATE_UNCHANGED]: { text: 'dates.import.unchanged', tone: 'neutral' },
  [HolidayFileState.HOLIDAY_FILE_STATE_OWN]: { text: 'dates.import.own', tone: 'warn' },
  [HolidayFileState.HOLIDAY_FILE_STATE_REMOVED]: { text: 'dates.import.removed', tone: 'warn' },
};

/** Why a file is no use, by the answer of the server. */
const REFUSED: Readonly<Record<string, I18nKey>> = {
  file: 'dates.import.error.file',
  file_size: 'dates.import.error.size',
  file_repeats: 'dates.import.error.repeats',
  file_entries: 'dates.import.error.entries',
  too_many: 'dates.error.many',
};

/** The entries that are ticked when a file is read: what is new and what the file changed; never what the school decided itself. */
export function ticked(entries: readonly HolidayFileEntry[]): ReadonlySet<string> {
  return new Set(entries.filter((e) => e.state === NEW || e.state === CHANGED).map((e) => e.key));
}

/**
 * *Kalenderdatei einlesen* (board DateImport; REQ-CUST-COMM-023; UJ-17.S152, S153): the office reads the holidays of the canton from an .ics file, sees
 * what is new, changed or its own, and takes the chosen entries over as drafts. Nothing holds before the school admin releases them.
 */
@Component({
  selector: 'sk-holiday-file-page',
  imports: [BackLink, Button, Chip, Field, Icon, Input, NgTemplateOutlet, RouterLink],
  templateUrl: './import.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class HolidayFilePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DatesApi);
  protected readonly value = value;
  protected readonly checked = checked;

  /** The school years that are not over: the running one, the next one, also in preparation. */
  protected readonly years = signal<readonly DatesYear[]>([]);
  protected readonly yearId = signal(inject(ActivatedRoute).snapshot.queryParamMap.get('year') ?? '');
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly name = signal('');
  private readonly file = signal<Uint8Array | undefined>(undefined);
  protected readonly preview = signal<PreviewHolidayFileResponse | undefined>(undefined);
  protected readonly chosen = signal<ReadonlySet<string>>(new Set());
  protected readonly problem = signal<I18nKey | undefined>(undefined);
  protected readonly done = signal('');
  private readonly stale = new StaleSave();
  private readonly yearName = computed(() => this.years().find((y) => y.id === this.yearId())?.name ?? '');

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private loads = 0;
  private async load(): Promise<void> {
    const call = ++this.loads;
    try {
      const list = await this.api.list('');
      if (call !== this.loads) return;
      this.years.set(list.years.filter((y) => !y.over));
      if (!this.years().some((y) => y.id === this.yearId()))
        this.yearId.set((this.years().find((y) => y.id === list.yearId) ?? this.years()[0])?.id ?? '');
      this.failed.set(false);
    } catch (error) {
      console.warn('the school years did not load', error);
      this.failed.set(true);
    } finally {
      this.loaded.set(true);
    }
  }

  protected stateOf(e: HolidayFileEntry) {
    return STATES[e.state];
  }

  protected choosable(e: HolidayFileEntry): boolean {
    return e.state !== HolidayFileState.HOLIDAY_FILE_STATE_UNCHANGED;
  }

  protected days(e: HolidayFileEntry): string {
    return daysText(this.i18n, e);
  }

  protected current(e: HolidayFileEntry): string {
    return daysText(this.i18n, { firstDay: e.currentFirstDay, lastDay: e.currentLastDay });
  }

  protected toggle(key: string, on: boolean): void {
    const next = new Set(this.chosen());
    if (on) next.add(key);
    else next.delete(key);
    this.chosen.set(next);
  }

  protected async pick(input: HTMLInputElement): Promise<void> {
    const picked = input.files?.[0];
    if (picked) await this.open(picked);
    input.value = ''; // the same file can be chosen again
  }

  protected async drop(event: DragEvent): Promise<void> {
    event.preventDefault();
    const picked = event.dataTransfer?.files[0];
    if (picked && !this.busy()) await this.open(picked);
  }

  private async open(picked: File): Promise<void> {
    this.preview.set(undefined);
    this.name.set(picked.name);
    this.file.set(undefined);
    if (picked.size > MAX_FILE_BYTES) {
      this.problem.set('dates.import.error.size');
      return;
    }
    this.file.set(new Uint8Array(await picked.arrayBuffer()));
    await this.compare();
  }

  protected async pickYear(id: string): Promise<void> {
    this.yearId.set(id);
    if (this.file()) await this.compare();
  }

  private latest = 0;
  private async compare(why?: I18nKey): Promise<void> {
    const call = ++this.latest;
    this.busy.set(true);
    this.problem.set(why);
    this.preview.set(undefined);
    try {
      const answer = await this.api.holidayFile(this.yearId(), this.file()!);
      if (call !== this.latest) return;
      this.preview.set(answer);
      this.chosen.set(ticked(answer.entries));
    } catch (error) {
      if (call === this.latest) this.refuse(error);
    } finally {
      if (call === this.latest) this.busy.set(false);
    }
  }

  private refuse(error: unknown): void {
    console.warn('the calendar file was not taken', error);
    this.problem.set((error instanceof GrpcError && REFUSED[error.message]) || 'dates.failed');
  }

  protected async take(): Promise<void> {
    const chosen = this.preview()?.entries.filter((e) => this.chosen().has(e.key)) ?? [];
    if (this.busy() || chosen.length === 0) return;
    this.busy.set(true);
    this.problem.set(undefined);
    try {
      await this.api.takeHolidays(this.yearId(), this.file()!, chosen);
      const n = chosen.length;
      this.done.set(
        this.i18n.t(n === 1 ? 'dates.import.done.one' : 'dates.import.done.many', { n, year: this.yearName() }),
      );
    } catch (error) {
      // Somebody else changed the holidays meanwhile: the file is compared again.
      if (this.stale.refused(error)) await this.compare('dates.import.stale');
      else this.refuse(error);
    } finally {
      this.busy.set(false);
    }
  }

  protected again(): void {
    this.done.set('');
    this.name.set('');
    this.file.set(undefined);
    this.preview.set(undefined);
    this.problem.set(undefined);
  }
}

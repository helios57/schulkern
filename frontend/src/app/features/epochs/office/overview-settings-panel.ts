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
  viewChild,
} from '@angular/core';
import type { FormattedText } from '../../../../gen/schulkern/common/v1/types';
import { GetOverviewSettingsResponse, OverviewSettings } from '../../../../gen/schulkern/epochs/v1/reports';
import { isStale } from '../../../core/drafts/draft-field';
import { focusAfterRender } from '../../../core/focus';
import { FormattedBox } from '../../../core/formatted-box';
import { I18n } from '../../../core/i18n/i18n';
import { cardTexts } from '../../../core/lazy-card';
import { value } from '../../../core/people/labels';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { epochsDictionary } from '../epochs.i18n';
import { Typing } from '../teacher/typing';
import { OverviewSettingsApi } from './overview-settings.api';

/** The most characters of the title and the text, as the server takes them. */
const MAX_TITLE = 120;
const MAX_BODY = 4000;

/**
 * *Modulabschluss-Übersicht* in the school settings (board SettingsSchool, slice 9B.52; REQ-CUST-ACAD-102, -103; UJ-17.S215, E217): the text that explains the
 * overview, with its preview, and the percentage a completion asks for. The settings page loads this component only when the feature epochs is on.
 */
@Component({
  selector: 'sk-overview-settings-panel',
  imports: [Button, Chip, Field, FormattedBox, Icon, Input],
  templateUrl: './overview-settings-panel.html',
  providers: [OverviewSettingsApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OverviewSettingsPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(OverviewSettingsApi);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly area = viewChild<ElementRef<HTMLTextAreaElement>>('area');

  protected readonly value = value;
  protected readonly ready = cardTexts(['epochs', epochsDictionary]);
  protected readonly current = signal<GetOverviewSettingsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly editing = signal(false);
  protected readonly title = signal('');
  protected readonly body = signal('');
  protected readonly percent = signal('');
  /** What is typed as it would be read. */
  protected readonly shown = signal<FormattedText | undefined>(undefined);
  /** What the server refuses of it: a placeholder it does not know. */
  protected readonly unknown = signal('');
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly saveFailed = signal(false);
  protected readonly stale = signal(false);
  protected readonly saved = signal(false);
  private version = 0n;
  private key = crypto.randomUUID();
  private readonly typing = new Typing();

  protected readonly badPercent = computed(() => {
    const n = this.percent().trim();
    return !/^[0-9]{1,3}$/.test(n) || Number(n) < 1 || Number(n) > 100;
  });
  protected readonly bodyError = computed(() => {
    if ([...this.body()].length > MAX_BODY) return this.i18n.t('epochs.overview.tooLong', { n: MAX_BODY });
    const word = this.unknown();
    if (!word) return '';
    const all = (this.current()?.placeholders ?? []).map((w) => `{${w}}`).join(', ');
    return this.i18n.t('epochs.overview.placeholder.unknown', { word: `{${word}}`, all });
  });
  protected readonly titleError = computed(() =>
    [...this.title()].length > MAX_TITLE ? this.i18n.t('epochs.overview.tooLong', { n: MAX_TITLE }) : '',
  );
  /** The text is not the one of the program. */
  protected readonly own = computed(() => {
    const c = this.current();
    return !!c && (this.title() !== c.standardTitle || this.body() !== c.standardBody);
  });

  constructor() {
    effect(() => {
      this.api.changes();
      if (this.ready()) untracked(() => void this.loads.run());
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. The same for the preview. */
  private readonly loads = new SingleFlight(() => this.read());
  private readonly looks = new SingleFlight(() => this.look());

  private async read(): Promise<void> {
    try {
      this.current.set(await this.api.read());
      this.failed.set(false);
    } catch (error) {
      console.warn('the settings of the overview did not load', error);
      this.failed.set(true);
    }
  }

  private async look(): Promise<void> {
    if (this.titleError() || [...this.body()].length > MAX_BODY) return;
    try {
      // The percentage is checked by itself; while it is none, the text shows the one that holds.
      const passPercent = this.badPercent() ? this.current()!.settings!.passPercent : Number(this.percent());
      this.shown.set(await this.api.preview({ ...this.typed(), passPercent }));
      this.unknown.set('');
    } catch (error) {
      this.refused(error);
    }
  }

  private typed(): OverviewSettings {
    return {
      title: this.title(),
      body: this.body(),
      passPercent: Number(this.percent()),
      rowVersion: this.version,
    };
  }

  /** Whether the server named a placeholder. */
  private refused(error: unknown): boolean {
    const message = error instanceof Error ? error.message : '';
    const at = message.indexOf('placeholder:');
    if (at < 0) return false;
    this.unknown.set(message.slice(at + 'placeholder:'.length));
    return true;
  }

  protected open(): void {
    const c = this.current();
    if (!c?.settings) return;
    this.title.set(c.settings.title);
    this.body.set(c.settings.body);
    this.percent.set(String(c.settings.passPercent));
    this.shown.set(c.shown);
    this.version = c.settings.rowVersion;
    this.unknown.set('');
    for (const s of [this.tried, this.saveFailed, this.stale, this.saved]) s.set(false);
    this.key = crypto.randomUUID();
    this.typing.reset();
    this.editing.set(true);
  }

  protected type(field: 'title' | 'body' | 'percent', text: string): void {
    this[field].set(text);
    this.typing.touch();
    void this.looks.run();
  }

  /** Puts a placeholder where the cursor stands in the text. */
  protected insert(word: string): void {
    const area = this.area()?.nativeElement;
    if (!area) return;
    area.setRangeText(`{${word}}`, area.selectionStart, area.selectionEnd, 'end');
    this.type('body', area.value);
    area.focus();
  }

  protected standard(): void {
    const c = this.current()!;
    this.title.set(c.standardTitle);
    this.type('body', c.standardBody);
  }

  private toError(): void {
    focusAfterRender(this.injector, this.host.nativeElement, '[aria-invalid="true"]');
  }

  protected async save(): Promise<void> {
    this.tried.set(true);
    if (this.saving()) return;
    if (this.badPercent() || this.bodyError() || this.titleError()) return this.toError();
    this.saving.set(true);
    const mark = this.typing.mark();
    try {
      const { settings, shown } = await this.api.save(this.key, this.typed());
      this.current.update((c) => ({ ...c!, settings, shown }));
      this.version = settings!.rowVersion;
      this.saveFailed.set(false);
      this.stale.set(false);
      this.key = crypto.randomUUID();
      this.saved.set(true);
      // Something changed while the save ran: the form stays open with it.
      if (this.typing.saved(mark)) this.editing.set(false);
    } catch (error) {
      console.warn('the settings of the overview were not saved', error);
      this.key = crypto.randomUUID();
      if (this.refused(error)) return this.toError();
      this.saveFailed.set(true);
      this.stale.set(isStale(error));
      if (isStale(error)) {
        await this.loads.run();
        this.version = this.current()?.settings?.rowVersion ?? this.version;
      }
    } finally {
      this.saving.set(false);
    }
  }
}

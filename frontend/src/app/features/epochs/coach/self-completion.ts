import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { CompletionStatus, SelfModuleCompletion } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n } from '../../../core/i18n/i18n';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { date } from '../teacher/offering-labels';
import { CompletionApi } from '../teacher/completion.api';
import { Typing } from '../teacher/typing';

/**
 * The block *Abschluss* of an approved self module (board SelfModuleReview, slice 2F.2; REQ-CUST-ACAD-018): the coach (and the school
 * admin) record *Abgeschlossen* or *Nicht abgeschlossen* with a comment; it shows as recorded by her. Every other teacher reads it.
 */
@Component({
  selector: 'sk-self-completion',
  imports: [Chip, Field, Icon, Input],
  providers: [CompletionApi],
  templateUrl: './self-completion.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SelfCompletion {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CompletionApi);

  readonly selfModuleId = input.required<string>();

  protected readonly data = signal<SelfModuleCompletion | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly saving = signal(false);
  protected readonly savedNote = signal(false);
  protected readonly choice = signal(CompletionStatus.COMPLETION_STATUS_UNSPECIFIED);
  protected readonly comment = signal('');
  private readonly typing = new Typing();
  protected readonly dirty = this.typing.dirty;
  protected readonly st = CompletionStatus;
  protected readonly canRecord = computed(() => this.data()?.canRecord ?? false);
  protected readonly stateText = computed(() => {
    const s = this.data()?.status;
    return s === CompletionStatus.COMPLETION_STATUS_COMPLETED
      ? this.i18n.t('epochs.cmp.state.done')
      : s === CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED
        ? this.i18n.t('epochs.cmp.state.not')
        : this.i18n.t('epochs.cmp.state.open');
  });
  protected readonly by = computed(() => {
    const d = this.data();
    return d?.recordedByName
      ? this.i18n.t('epochs.scmp.by', { name: d.recordedByName, date: date(d.recordedOn, true) })
      : '';
  });
  protected readonly status = computed(() =>
    this.dirty() ? this.i18n.t('epochs.cmp.unsaved') : this.savedNote() ? this.i18n.t('epochs.cmp.saved') : '',
  );

  constructor() {
    effect(() => {
      this.api.changes();
      this.selfModuleId();
      void untracked(() => this.load());
    });
  }

  /** Moves with every change on the screen and with a save: a load that began before it holds an older state. */
  private version = 0;

  /** A load was dropped because a save ran meanwhile: it may hold another person's newer change, so it runs again after the save. */
  private reloadWanted = false;

  private again(): void {
    this.reloadWanted = false;
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      const seen = this.version;
      const d = await this.api.getSelf(this.selfModuleId());
      if (seen !== this.version) {
        this.reloadWanted = true;
        if (!this.saving()) this.again();
        return;
      }
      this.data.set(d);
      // What is typed or being recorded is not overwritten; the state is read again when the save has finished (for typed text that
      // is the coach's next save, since she decides when to record).
      if (this.dirty() || this.saving()) this.reloadWanted = true;
      if (!this.dirty()) {
        this.choice.set(d.status);
        this.comment.set(d.comment);
      }
      this.failed.set(false);
    } catch {
      this.failed.set(true);
    }
  }

  protected pick(status: CompletionStatus): void {
    this.choice.set(status);
    this.typing.touch();
    this.savedNote.set(false);
  }

  protected typed(ev: Event): void {
    this.comment.set((ev.target as HTMLTextAreaElement).value);
    this.typing.touch();
    this.savedNote.set(false);
  }

  protected async save(): Promise<void> {
    if (this.saving() || this.choice() === CompletionStatus.COMPLETION_STATUS_UNSPECIFIED) return;
    this.saving.set(true);
    this.version++;
    const mark = this.typing.mark();
    try {
      const saved = await this.api.recordSelf(this.selfModuleId(), this.choice(), this.comment());
      this.version++;
      this.data.set(saved);
      // What was typed while the save ran is not saved yet: it stays, and the line says so.
      this.savedNote.set(this.typing.saved(mark));
      this.failed.set(false);
    } catch {
      this.failed.set(true);
    } finally {
      this.saving.set(false);
      if (this.reloadWanted) this.again();
    }
  }
}

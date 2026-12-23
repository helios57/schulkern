import { ChangeDetectionStrategy, Component, computed, inject, input, linkedSignal, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GetPhoneEntriesResponse, PhoneEntry, PhoneEntryChild } from '../../../gen/schulkern/comm/v1/phone_list';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { formatPhone } from '../../core/people/contact';
import { checked, value, zurichDay } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { PhoneApi } from './phone.api';
import { readersText } from './phone-readers';

const REFUSED: Readonly<Record<string, I18nKey>> = {
  restricted: 'comm.phones.error.restricted',
  full: 'comm.phones.error.full',
  not_offered: 'comm.phones.off',
};

/** What is typed; `entry` is undefined for a new number. */
interface Draft {
  readonly entry?: PhoneEntry;
  readonly label: string;
  readonly number: string;
  readonly agreed: boolean;
  /** Somebody changed the entry meanwhile, and she has read so: the next save is about the entry as it is now. */
  readonly again?: boolean;
}

/**
 * The numbers of one child on *Telefonnummern zum Abmachen* (boards PhoneList and SchoolPhoneList; REQ-CUST-COMM-017; UJ-04.S12, S64, E53): a guardian with
 * custody releases a number with a label after she has read what the list shows, who reads it and that she can withdraw it; the office enters what the
 * parents agreed to. Withdrawing is one click.
 */
@Component({
  selector: 'sk-phone-entries',
  imports: [Button, Chip, Field, Icon, Input],
  templateUrl: './phone-entries.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PhoneEntries {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PhoneApi);
  readonly child = input.required<PhoneEntryChild>();
  readonly rules = input.required<GetPhoneEntriesResponse>();
  /** The office enters what the parents agreed to. */
  readonly office = input(false);

  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly format = formatPhone;
  private readonly id = computed(() => this.child().studentId);
  protected readonly draft = linkedSignal<string, Draft | null>({ source: this.id, computation: () => null });
  protected readonly problem = linkedSignal({ source: this.id, computation: () => '' });
  protected readonly said = linkedSignal({ source: this.id, computation: () => '' });
  protected readonly busy = signal(false);
  protected readonly tried = signal(false);
  protected readonly full = computed(() => this.child().entries.length >= this.rules().most);
  protected readonly readers = computed(() => readersText(this.i18n, this.child(), this.rules().per));
  protected readonly badLabel = computed(() => this.tried() && !this.draft()?.label.trim());
  protected readonly badNumber = computed(() => this.tried() && !this.draft()?.number.trim());
  protected readonly notAgreed = computed(() => this.tried() && this.office() && !this.draft()?.agreed);

  protected by(e: PhoneEntry): string {
    return this.i18n.t(e.byOffice ? 'comm.phones.byOffice' : 'comm.phones.by', {
      name: e.by || this.i18n.t('comm.phones.gone'),
      day: zurichDay(e.at),
    });
  }

  protected open(entry?: PhoneEntry): void {
    this.tried.set(false);
    this.problem.set('');
    this.said.set('');
    this.draft.set({ entry, label: entry?.label ?? '', number: entry ? formatPhone(entry.number) : '', agreed: false });
  }

  protected set(change: Partial<Draft>): void {
    this.draft.update((d) => d && { ...d, ...change });
  }

  protected async save(): Promise<void> {
    const d = this.draft();
    if (!d || this.busy()) return;
    this.tried.set(true);
    if (this.badLabel() || this.badNumber() || this.notAgreed()) return;
    const { textVersion, per } = this.rules();
    const entry = d.again ? (this.child().entries.find((e) => e.id === d.entry?.id) ?? d.entry) : d.entry;
    await this.run(async () => {
      await this.api.save({
        studentId: this.id(),
        entry,
        label: d.label.trim(),
        number: d.number.trim(),
        textVersion,
        per,
      });
      this.draft.set(null);
      this.said.set(this.i18n.t('comm.phones.released', { name: this.child().firstName }));
    });
  }

  protected remove(entry: PhoneEntry): Promise<void> {
    return this.run(async () => {
      await this.api.remove(entry.id);
      this.draft.set(null);
      this.said.set(this.i18n.t('comm.phones.withdrawn', { name: this.child().firstName }));
    });
  }

  private async run(command: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set('');
    this.said.set('');
    try {
      await command();
    } catch (error) {
      console.warn('the number was not saved', error);
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) this.set({ again: true });
      this.problem.set(this.i18n.t(this.reason(error), { most: this.rules().most }));
    } finally {
      this.busy.set(false);
      // What holds now is read again; what was typed stays.
      this.api.changes.update((n) => n + 1);
    }
  }

  private reason(error: unknown): I18nKey {
    if (!(error instanceof GrpcError)) return 'comm.error.other';
    if (error.code === GrpcStatus.ABORTED) return 'comm.phones.error.stale';
    if (error.code === GrpcStatus.ALREADY_EXISTS) return 'comm.phones.error.twice';
    if (error.code === GrpcStatus.INVALID_ARGUMENT)
      return error.message === 'number' ? 'comm.phones.error.number' : 'comm.phones.error.label';
    if (error.code === GrpcStatus.NOT_FOUND) return 'comm.phones.error.gone';
    return REFUSED[error.message] ?? 'comm.error.other';
  }
}

import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { GuardianFlags, MasterDataServiceDefinition } from '../../../gen/schulkern/core/v1/people';
import { Button } from '../../ui/button';
import { I18n } from '../i18n/i18n';
import { FLAGS, NoFlags, checked } from '../people/labels';
import { Attempt, contentOf } from '../rpc/attempt';
import { SaveNote } from './save-note';
import { StaleSave } from './stale';

/**
 * *Rechte neuer Bezugspersonen* (slice 9B.2; REQ-CUST-GOV-010; UJ-10.S52), a card of the school settings (board SettingsSchool): which rights
 * the form proposes for somebody the school admin adds to a child by hand. None at first; it changes no link that exists.
 */
@Component({
  selector: 'sk-guardian-defaults-card',
  imports: [Button, SaveNote],
  templateUrl: './guardian-defaults-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class GuardianDefaultsCard {
  protected readonly i18n = inject(I18n);
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = MasterDataServiceDefinition;
  protected readonly list = FLAGS;
  protected readonly checked = checked;
  protected readonly stored = signal<GuardianFlags | null>(null);
  /** The ticked rights of the open form; null while the card is read. */
  protected readonly draft = signal<GuardianFlags | null>(null);
  protected readonly saving = signal(false);
  protected readonly saved = signal('');
  protected readonly failed = signal(false);
  protected readonly stale = new StaleSave();
  protected readonly why = computed(() => {
    const key = this.stale.text() ?? (this.failed() ? 'settings.error.save' : null);
    return key ? this.i18n.t(key) : '';
  });
  /** "Abholen, Rechnungen", or "keine". */
  protected readonly text = computed(() => {
    const flags = this.stored();
    const names = FLAGS.filter((f) => flags?.[f.flag]).map((f) => this.i18n.t(f.key));
    return names.join(', ') || this.i18n.t('settings.guardianDefaults.none');
  });
  private opened: GuardianFlags = NoFlags;
  private readonly attempt = new Attempt();

  constructor() {
    this.load().catch((error: unknown) => {
      console.warn('the proposed rights did not load', error);
      this.failed.set(true);
    });
  }

  private async load(): Promise<void> {
    const call = this.service.methods.getGuardianDefaults;
    const answer = await firstValueFrom(this.transport.request(this.service, call, {}));
    this.stored.set({ ...NoFlags, ...answer.flags });
  }

  protected open(): void {
    this.attempt.done();
    this.opened = this.stored() ?? NoFlags;
    this.draft.set({ ...this.opened });
    this.saved.set('');
    this.failed.set(false);
    this.stale.clear();
  }

  protected close(): void {
    this.draft.set(null);
    this.failed.set(false);
    this.stale.clear();
  }

  protected set(flag: keyof GuardianFlags, on: boolean): void {
    this.draft.update((d) => (d ? { ...d, [flag]: on } : d));
  }

  protected reload(): Promise<void> {
    return this.stale.reload(async () => {
      await this.load();
      this.open();
    });
  }

  protected async save(): Promise<void> {
    const draft = this.draft();
    if (!draft || this.saving()) return;
    this.saving.set(true);
    this.failed.set(false);
    try {
      const command = { flags: draft, opened: this.opened };
      const request = { ...command, idempotencyKey: this.attempt.keyFor('', contentOf(command)) };
      await firstValueFrom(this.transport.request(this.service, this.service.methods.saveGuardianDefaults, request));
      this.stored.set(draft);
      this.draft.set(null);
      this.stale.clear();
      this.saved.set(this.i18n.t('settings.guardianDefaults.saved'));
    } catch (error) {
      console.warn('the proposed rights were not saved', error);
      if (!this.stale.refused(error)) this.failed.set(true);
    } finally {
      this.saving.set(false);
    }
  }
}

import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ApiKey } from '../../../gen/schulkern/core/v1/api_keys';
import { ApiAccess, SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { Button } from '../../ui/button';
import { ApiKeysApi, apiKeyLine, usedKey } from '../account/api-keys';
import { zurichTime } from '../format/zurich-time';
import { I18n, I18nKey } from '../i18n/i18n';
import { ROLE_KEYS } from '../shell/shell';
import { SaveNote } from './save-note';
import { SettingsApi } from './settings.api';

/** The three choices of the school's API access, in the order the card shows them. */
const CHOICES: readonly { value: ApiAccess; key: I18nKey; e2e: string }[] = [
  { value: ApiAccess.API_ACCESS_OFF, key: 'settings.api.off', e2e: 'settings.api.off' },
  { value: ApiAccess.API_ACCESS_STAFF, key: 'settings.api.staff', e2e: 'settings.api.staff' },
  { value: ApiAccess.API_ACCESS_ALL, key: 'settings.api.all', e2e: 'settings.api.all' },
];

/**
 * API-Zugang (slice 1D.20; REQ-CUST-GOV-031; UJ-17.S86), a card of the school settings (board SettingsSchool): the
 * choice *Aus* / *Nur Mitarbeitende* / *Alle Rollen* (off by default) with the privacy notice, saved as its own
 * section (one audit row), and every key of the school (person, name, mode, roles, created, expiry, last use; never a
 * value) with *Widerrufen*, which tells the person.
 */
@Component({
  selector: 'sk-api-access-card',
  imports: [Button, SaveNote],
  providers: [ApiKeysApi],
  templateUrl: './api-access-card.html',
  host: { id: 'api' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ApiAccessCard {
  protected readonly i18n = inject(I18n);
  private readonly settings = inject(SettingsApi);
  private readonly keysApi = inject(ApiKeysApi);
  protected readonly choices = CHOICES;

  /** The choice of the form; null while it shows the saved one. */
  protected readonly choice = signal<ApiAccess | null>(null);
  protected readonly saving = signal(false);
  protected readonly status = signal('');
  protected readonly error = signal('');
  protected readonly stale = signal(false);
  protected readonly keys = signal<readonly ApiKey[]>([]);
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  protected readonly confirming = signal<string | null>(null);
  private key = '';
  /** The settings at the first click of a choice: a later change of the access by somebody else is never overwritten. */
  private opened: SchoolSettings | null = null;

  protected readonly saved = computed(() => this.settings.settings()?.apiAccess || ApiAccess.API_ACCESS_OFF);
  protected readonly current = computed(() => this.choice() ?? this.saved());
  protected readonly changed = computed(() => this.choice() !== null && this.choice() !== this.saved());
  protected readonly valid = computed(() => this.keys().filter((k) => k.valid));

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      this.keys.set(await this.keysApi.school());
      this.failed.set(false);
    } catch (error) {
      console.warn('the API keys of the school did not load', error);
      this.failed.set(true);
    } finally {
      this.loaded.set(true);
    }
  }

  protected pick(value: ApiAccess): void {
    if (this.choice() === null) {
      this.key = crypto.randomUUID();
      this.opened = this.settings.settings();
    }
    this.choice.set(value);
    this.status.set('');
    this.error.set('');
    this.stale.set(false);
  }

  protected async save(): Promise<void> {
    const value = this.choice();
    if (value === null || this.saving()) return;
    this.saving.set(true);
    this.error.set('');
    this.stale.set(false);
    try {
      const answer = await this.settings.save(
        { idempotencyKey: this.key, section: { $case: 'apiAccess', apiAccess: value } },
        this.opened,
      );
      this.choice.set(null);
      this.status.set(
        this.i18n.t('settings.saved', { time: answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '' }),
      );
    } catch (error) {
      this.stale.set(error instanceof GrpcError && error.code === GrpcStatus.ABORTED);
      this.error.set(this.i18n.t(this.stale() ? 'settings.error.stale' : 'settings.error.save'));
      this.key = crypto.randomUUID();
    } finally {
      this.saving.set(false);
    }
  }

  protected cancel(): void {
    this.choice.set(null);
    this.error.set('');
    this.stale.set(false);
  }

  /** Drops the choice and shows what the school has now; without an answer the choice stays. */
  protected async reload(): Promise<void> {
    try {
      await this.settings.load();
      this.cancel();
    } catch (error) {
      console.warn('the new settings did not load', error);
      this.error.set(this.i18n.t('settings.error.reload'));
    }
  }

  protected label(value: ApiAccess): string {
    return this.i18n.t(CHOICES.find((c) => c.value === value)?.key ?? 'settings.api.off');
  }

  /** "Lukas Meier · Unterrichtsplanung · Nur lesen · Lehrperson · erstellt 04.01.2027 · läuft ab 03.02.2027 · noch nie benutzt". */
  protected meta(k: ApiKey): string {
    const line = apiKeyLine(k);
    // The school admin sees which roles a key holds, also when they are all of its person's.
    const roles = k.roles
      .map((r) => ROLE_KEYS[r])
      .filter((x): x is I18nKey => x !== undefined)
      .map((x) => this.i18n.t(x))
      .join(', ');
    const used = this.i18n.t(usedKey(line), { when: line.used, channel: line.channel });
    return [
      this.i18n.t(line.mode),
      roles,
      this.i18n.t('account.api.created', { date: line.created }),
      this.i18n.t('account.api.expires', { date: line.expires }),
      used,
    ].join(' · ');
  }

  protected owner(k: ApiKey): string {
    const role = k.ownerRoles.map((r) => ROLE_KEYS[r]).find((x) => x !== undefined);
    return role ? `${k.ownerName} (${this.i18n.t(role)})` : k.ownerName;
  }

  protected question(k: ApiKey): string {
    return this.i18n.t('settings.api.revokeQuestion', { name: k.name, owner: k.ownerName });
  }

  protected async revoke(k: ApiKey): Promise<void> {
    try {
      await this.keysApi.revokeSchool(k.id);
      this.status.set(this.i18n.t('account.api.revoked', { name: k.name }));
      await this.load();
    } catch (error) {
      console.warn('revoking the API key failed', error);
      this.error.set(this.i18n.t('settings.error.save'));
    } finally {
      this.confirming.set(null);
    }
  }
}

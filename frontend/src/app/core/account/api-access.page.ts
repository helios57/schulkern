import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ApiKey, ApiKeyMode } from '../../../gen/schulkern/core/v1/api_keys';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { StepUpCancelled } from '../auth/step-up';
import { I18n } from '../i18n/i18n';
import { checked, value } from '../people/labels';
import { ROLE_KEYS } from '../shell/shell';
import {
  API_KEY_DAYS_DEFAULT,
  API_KEY_DAYS_MAX,
  API_KEY_NAME_MAX,
  ApiKeyDraft,
  ApiKeyProblem,
  ApiKeysApi,
  apiKeyLine,
  apiKeyProblem,
} from './api-keys';

/**
 * Konto › API-Zugang (board ApiAccess; slice 1D.20; REQ-TECH-SEC-014, REQ-CUST-GOV-031; UJ-11.S22, E23): the own
 * personal API keys. *Schlüssel erstellen* asks for a name, the days until it expires (30 by default, at most 90), the
 * mode and the roles, shows the privacy notice and, after the step-up, the key once with *Kopieren*. The list shows
 * every valid key with *Widerrufen*. While the school's setting does not allow the person's roles, the page says why
 * and offers no new key.
 */
@Component({
  selector: 'sk-api-access-page',
  imports: [Button, Card, Field, Icon, Input, RouterLink],
  providers: [ApiKeysApi],
  templateUrl: './api-access.page.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ApiAccessPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ApiKeysApi);
  protected readonly nameMax = API_KEY_NAME_MAX;
  protected readonly daysMax = API_KEY_DAYS_MAX;
  protected readonly modes = [ApiKeyMode.API_KEY_MODE_READ, ApiKeyMode.API_KEY_MODE_WRITE];
  protected readonly value = value;
  protected readonly checked = checked;

  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  protected readonly keys = signal<readonly ApiKey[]>([]);
  protected readonly allowed = signal(false);
  protected readonly reason = signal('');
  /** The person's roles as a key may hold them. */
  protected readonly roles = signal<readonly Role[]>([]);
  protected readonly draft = signal<ApiKeyDraft | null>(null);
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly serverProblem = signal<ApiKeyProblem | 'failed' | 'tooMany' | null>(null);
  /** The new key, shown once. */
  protected readonly secret = signal('');
  protected readonly copied = signal('');
  /** The key whose revocation waits for its confirmation. */
  protected readonly confirming = signal<string | null>(null);
  protected readonly status = signal('');

  protected readonly valid = computed(() => this.keys().filter((k) => k.valid));
  protected readonly problem = computed(() => {
    const d = this.draft();
    const server = this.serverProblem();
    if (server && server !== 'failed' && server !== 'tooMany') return server;
    return d && this.tried() ? apiKeyProblem(d) : null;
  });
  protected readonly nameError = computed(() => {
    switch (this.problem()) {
      case 'name':
        return this.i18n.t('account.api.error.name');
      case 'nameLong':
        return this.i18n.t('account.api.error.nameLong', { max: this.nameMax });
      default:
        return undefined;
    }
  });
  protected readonly daysError = computed(() => {
    switch (this.problem()) {
      case 'days':
        return this.i18n.t('account.api.error.days', { max: this.daysMax });
      case 'daysMin':
        return this.i18n.t('account.api.error.daysMin');
      default:
        return undefined;
    }
  });
  protected readonly rolesError = computed(() =>
    this.problem() === 'roles' ? this.i18n.t('account.api.error.roles') : undefined,
  );
  protected readonly disabledText = computed(() =>
    this.reason() === 'staff' ? this.i18n.t('account.api.off.staff') : this.i18n.t('account.api.off'),
  );

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      const answer = await this.api.list();
      this.keys.set(answer.keys);
      this.allowed.set(answer.allowed);
      this.reason.set(answer.reason);
      this.roles.set(answer.roles);
      this.failed.set(false);
    } catch (error) {
      console.warn('the API keys did not load', error);
      this.failed.set(true);
    } finally {
      this.loaded.set(true);
    }
  }

  /** "Lesen und ändern · alle Rollen · läuft ab 10.02.2027 · noch nie benutzt". */
  protected meta(k: ApiKey): string {
    const line = apiKeyLine(k);
    const roles =
      line.roles.length === 0 ? this.i18n.t('account.api.roles.all') : line.roles.map((r) => this.i18n.t(r)).join(', ');
    const used = line.used
      ? this.i18n.t('account.api.used', { when: line.used })
      : this.i18n.t('account.api.used.never');
    return [this.i18n.t(line.mode), roles, this.i18n.t('account.api.expires', { date: line.expires }), used].join(
      ' · ',
    );
  }

  protected created(k: ApiKey): string {
    return this.i18n.t('account.api.created', { date: apiKeyLine(k).created });
  }

  protected roleLabel(r: Role): string {
    const key = ROLE_KEYS[r];
    return key ? this.i18n.t(key) : '';
  }

  protected modeLabel(m: ApiKeyMode): string {
    return this.i18n.t(m === ApiKeyMode.API_KEY_MODE_WRITE ? 'account.api.mode.write' : 'account.api.mode.read');
  }

  protected open(): void {
    this.secret.set('');
    this.status.set('');
    this.tried.set(false);
    this.serverProblem.set(null);
    this.draft.set({
      name: '',
      days: String(API_KEY_DAYS_DEFAULT),
      mode: ApiKeyMode.API_KEY_MODE_READ,
      roles: [...this.roles()],
    });
  }

  protected cancel(): void {
    this.draft.set(null);
  }

  protected patch(p: Partial<ApiKeyDraft>): void {
    this.serverProblem.set(null);
    this.draft.update((d) => (d ? { ...d, ...p } : d));
  }

  protected toggleRole(r: Role, on: boolean): void {
    const d = this.draft();
    if (!d) return;
    this.patch({ roles: on ? [...d.roles.filter((x) => x !== r), r] : d.roles.filter((x) => x !== r) });
  }

  protected has(r: Role): boolean {
    return this.draft()?.roles.includes(r) ?? false;
  }

  protected async create(event: Event): Promise<void> {
    event.preventDefault();
    const d = this.draft();
    if (!d || this.busy()) return;
    this.tried.set(true);
    if (apiKeyProblem(d)) return;
    this.busy.set(true);
    this.serverProblem.set(null);
    try {
      const all = this.roles().every((r) => d.roles.includes(r));
      const answer = await this.api.create(d, all);
      this.draft.set(null);
      this.secret.set(answer.secret);
      this.copied.set('');
      await this.load();
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      this.serverProblem.set(refusal(error));
      if (error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED) await this.load();
    } finally {
      this.busy.set(false);
    }
  }

  protected async copy(): Promise<void> {
    try {
      await navigator.clipboard.writeText(this.secret());
      this.copied.set(this.i18n.t('account.api.copied'));
    } catch {
      this.copied.set(this.i18n.t('account.api.copyByHand'));
    }
  }

  protected done(): void {
    this.secret.set('');
    this.copied.set('');
  }

  protected async revoke(k: ApiKey): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    try {
      await this.api.revoke(k.id);
      this.status.set(this.i18n.t('account.api.revoked', { name: k.name }));
      await this.load();
    } catch (error) {
      console.warn('revoking the API key failed', error);
      this.status.set(this.i18n.t('account.api.failed'));
    } finally {
      this.confirming.set(null);
      this.busy.set(false);
    }
  }
}

/** The field a refusal of the server names. */
function refusal(error: unknown): ApiKeyProblem | 'failed' | 'tooMany' {
  if (
    error instanceof GrpcError &&
    error.code === GrpcStatus.FAILED_PRECONDITION &&
    error.message === 'too_many_keys'
  ) {
    return 'tooMany';
  }
  if (error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT) {
    if (error.message === 'name') return 'name';
    if (error.message === 'expires_in_days') return 'days';
    if (error.message === 'roles') return 'roles';
  }
  return 'failed';
}

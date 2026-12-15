import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Card } from '../../ui/card';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { Button } from '../../ui/button';
import { I18n } from '../i18n/i18n';
import { checked, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { ROLE_KEYS } from '../shell/shell';
import {
  ALL_ROLES,
  ApiDocsSource,
  DocMethod,
  filterMethods,
  groupByService,
  mayCall,
  methodId,
  roleNames,
  roleOf,
} from './api-docs';

/**
 * Konto › API-Zugang › Dokumentation (board ApiDocs; slice 1D.21; REQ-TECH-RPC-015; UJ-13.S14): the search and the list
 * of the services and methods, by default only those the person may call, and the detail of one method: purpose, rights,
 * the fields of the request and the response, the errors and warnings, the example and the matching curl call. The data
 * is generated on the server from the proto comments and from authz.
 */
@Component({
  selector: 'sk-api-docs-page',
  imports: [Button, Card, Field, Icon, Input, RouterLink],
  templateUrl: './api-docs.page.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ApiDocsPage {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);
  private readonly source = inject(ApiDocsSource);
  protected readonly value = value;
  protected readonly checked = checked;

  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  protected readonly methods = signal<readonly DocMethod[]>([]);
  protected readonly query = signal('');
  protected readonly all = signal(false);
  protected readonly open = signal('');
  protected readonly copied = signal('');
  /** The one HTTP method of the API. */
  protected readonly verb = 'POST';

  private readonly mine = computed(() => roleNames(this.session.roles()));
  protected readonly shown = computed(() => filterMethods(this.methods(), this.query(), this.all(), this.mine()));
  protected readonly groups = computed(() => groupByService(this.shown()));
  protected readonly current = computed(() => this.methods().find((m) => methodId(m) === this.open()) ?? null);
  protected readonly denied = computed(() => {
    const m = this.current();
    return m !== null && !mayCall(m, this.mine());
  });

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      this.methods.set(await this.source.load());
    } catch {
      this.failed.set(true);
    }
    this.loaded.set(true);
  }

  protected id(m: DocMethod): string {
    return methodId(m);
  }

  /** The rights line: *Alle Rollen*, *Nur Schuladministration* or the roles in a list. */
  protected rights(m: DocMethod): string {
    const labels = m.rights.roles.map((r) => this.roleLabel(r));
    if (labels.length === 0) return this.i18n.t('account.api.docs.rights.none');
    if (labels.length >= ALL_ROLES) return this.i18n.t('account.api.docs.rights.all');
    if (labels.length === 1) return this.i18n.t('account.api.docs.rights.only', { role: labels[0] });
    return labels.join(', ');
  }

  private roleLabel(name: string): string {
    const key = ROLE_KEYS[roleOf(name)];
    return key ? this.i18n.t(key) : name;
  }

  protected feature(m: DocMethod): string {
    return m.feature ? this.i18n.t('account.api.docs.mark.feature', { feature: m.feature }) : '';
  }

  protected json(v: unknown): string {
    return JSON.stringify(v, null, 2);
  }

  protected async copy(text: string, what: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(text);
      this.copied.set(this.i18n.t('account.api.docs.copied', { what }));
    } catch {
      this.copied.set('');
    }
  }
}

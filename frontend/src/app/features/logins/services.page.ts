import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import type { LoginField, LoginServiceSettings, Named } from '../../../gen/schulkern/logins/v1/logins';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { checked, value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { StaleSave } from '../../core/settings/stale';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { refusedFor } from './child-logins';
import { DemoWarning } from './demo-warning';
import { LoginsApi } from './logins.api';

/** The limits of a service (backend logins/services.go). */
export const MAX_FIELDS = 6;

/** What is wrong with a typed service, by part. */
export function wrongIn(s: LoginServiceSettings): {
  name?: I18nKey;
  address?: I18nKey;
  levels?: I18nKey;
  fields?: I18nKey;
} {
  const names = s.fields.map((f) => f.name.trim().toLowerCase());
  const address = s.address.trim();
  return {
    ...(s.name.trim() ? {} : { name: 'logins.set.error.name' as const }),
    ...(!address || /^https?:\/\/[^\s@]+$/i.test(address) ? {} : { address: 'logins.set.error.address' as const }),
    ...(s.allLevels || s.levelIds.length > 0 ? {} : { levels: 'logins.set.error.levels' as const }),
    ...(names.length > 0 && names.every(Boolean) && new Set(names).size === names.length
      ? {}
      : { fields: 'logins.set.error.fields' as const }),
  };
}

/** How many stored values the fields hold that the typed service has no more. */
export function removedValues(before: LoginServiceSettings | undefined, now: LoginServiceSettings): LoginField[] {
  const kept = new Set(now.fields.map((f) => f.id));
  return (before?.fields ?? []).filter((f) => !kept.has(f.id) && f.filled > 0);
}

/**
 * *Dienste* (boards LoginServices, LoginServicesPhone; UJ-17.S130, S136): the school's own list of the services it gives out logins for. No service is
 * known to Schulkern: the school names it, its fields, which of them are covered, and the levels it holds for. Whatever deletes stored logins is asked
 * first, with the number of children.
 */
@Component({
  selector: 'sk-login-services-page',
  imports: [Button, Chip, DemoWarning, Field, Icon, Input, RouterLink, SaveNote],
  templateUrl: './services.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LoginServicesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LoginsApi);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly maxFields = MAX_FIELDS;

  protected readonly services = signal<readonly LoginServiceSettings[] | null>(null);
  protected readonly levels = signal<readonly Named[]>([]);
  /** Uncovering and printing are entries of the log beside the changes (S180). */
  protected readonly logReads = signal(true);
  protected readonly failed = signal(false);
  /** The service in the form, with the version it was opened with; a new one has no ID. */
  protected readonly draft = signal<LoginServiceSettings | undefined>(undefined);
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  /** The question before stored values go with a field. */
  protected readonly asked = signal(false);
  /** The service whose removal is asked about. */
  protected readonly removing = signal<LoginServiceSettings | undefined>(undefined);
  protected readonly saved = signal('');
  protected readonly stale = new StaleSave();
  private readonly problem = signal('');
  protected readonly notSaved = computed(() => {
    const stale = this.stale.text();
    return stale ? this.i18n.t(stale) : this.problem();
  });
  protected readonly errors = computed(() => {
    const d = this.draft();
    return d && this.tried() ? wrongIn(d) : {};
  });
  protected readonly lost = computed(() => {
    const d = this.draft();
    if (!d) return [];
    return removedValues(
      this.services()?.find((s) => s.id === d.id),
      d,
    );
  });

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load().catch(() => this.failed.set(true)));
    });
  }

  private latest = 0;
  private async load(): Promise<void> {
    const call = ++this.latest;
    const answer = await this.api.services();
    if (call !== this.latest) return;
    // The form keeps the state it was opened with: what it removes is counted there.
    if (!this.draft() || this.stale.is()) this.services.set(answer.services);
    this.levels.set(answer.levels);
    this.logReads.set(answer.logReads);
    this.failed.set(false);
  }

  protected levelsOf(s: LoginServiceSettings): string {
    if (s.allLevels) return this.i18n.t('logins.set.allLevels');
    const names = this.levels().filter((l) => s.levelIds.includes(l.id));
    return names.map((l) => l.name).join(', ') || this.i18n.t('logins.set.noLevel');
  }

  protected fieldsOf(s: LoginServiceSettings): string {
    return s.fields
      .map((f) => (f.secret ? this.i18n.t('logins.set.field.covered', { name: f.name }) : f.name))
      .join(', ');
  }

  protected childrenOf(s: LoginServiceSettings): string {
    return this.i18n.t(s.children === 1 ? 'logins.set.children.one' : 'logins.set.children.many', { n: s.children });
  }

  /** A field that is stored as covered and holds something stays covered (field_open); a tick of this form alone says nothing yet. */
  protected held(f: LoginField): boolean {
    const stored = this.services()?.find((s) => s.id === this.draft()?.id);
    return !!stored?.fields.some((x) => x.id !== '' && x.id === f.id && x.secret && x.filled > 0);
  }

  /** The question before a service goes; the focus is on the way back, and returns to where it was. */
  protected ask(s: LoginServiceSettings | undefined): void {
    const id = s?.id ?? this.removing()?.id;
    this.removing.set(s);
    const button = s ? 'service.remove.cancel' : 'service.remove';
    afterNextRender(
      () => this.host.querySelector<HTMLElement>(`[aria-labelledby="lg-s-${id}"] [data-e2e="${button}"]`)?.focus(),
      { injector: this.injector },
    );
  }

  protected add(): void {
    this.open({
      id: '',
      rowVersion: 0n,
      name: '',
      address: '',
      allLevels: true,
      levelIds: [],
      children: 0,
      fields: [
        { id: '', name: this.i18n.t('logins.set.field.user'), secret: false, filled: 0 },
        { id: '', name: this.i18n.t('logins.set.field.password'), secret: true, filled: 0 },
      ],
    });
  }

  protected open(s: LoginServiceSettings): void {
    this.removing.set(undefined);
    this.tried.set(false);
    this.asked.set(false);
    this.saved.set('');
    this.problem.set('');
    this.stale.clear();
    this.draft.set(s);
  }

  protected close(): void {
    this.draft.set(undefined);
    this.asked.set(false);
    this.problem.set('');
    this.stale.clear();
    void this.load().catch(() => this.failed.set(true));
  }

  protected set(change: Partial<LoginServiceSettings>): void {
    this.asked.set(false);
    this.draft.update((d) => d && { ...d, ...change });
  }

  protected toggleLevel(id: string): void {
    const ids = this.draft()!.levelIds;
    this.set({ levelIds: ids.includes(id) ? ids.filter((x) => x !== id) : [...ids, id] });
  }

  protected setField(at: number, change: Partial<LoginField>): void {
    this.set({ fields: this.draft()!.fields.map((f, i) => (i === at ? { ...f, ...change } : f)) });
  }

  protected addField(): void {
    this.set({ fields: [...this.draft()!.fields, { id: '', name: '', secret: false, filled: 0 }] });
  }

  protected removeField(at: number): void {
    this.set({ fields: this.draft()!.fields.filter((_, i) => i !== at) });
  }

  protected moveUp(at: number): void {
    const fields = [...this.draft()!.fields];
    [fields[at - 1], fields[at]] = [fields[at]!, fields[at - 1]!];
    this.set({ fields });
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    const d = this.draft();
    if (!d || this.saving()) return;
    this.tried.set(true);
    if (Object.keys(wrongIn(d)).length > 0) return;
    const lost = this.lost();
    if (lost.length > 0 && !this.asked()) {
      this.asked.set(true);
      return;
    }
    await this.act(async () => {
      const removed = lost.reduce((n, f) => n + f.filled, 0);
      await this.api.saveService({ ...d, levelIds: d.allLevels ? [] : d.levelIds }, removed);
      this.draft.set(undefined);
      this.saved.set(this.i18n.t('logins.set.saved', { name: d.name.trim() }));
    });
  }

  protected async remove(s: LoginServiceSettings): Promise<void> {
    await this.act(async () => {
      await this.api.removeService(s.id, s.children);
      this.removing.set(undefined);
      this.saved.set(this.i18n.t('logins.set.removed', { name: s.name }));
    });
  }

  /** The tick follows what the server keeps, so a refused save leaves it as it was. */
  protected async toggleLogReads(event: Event): Promise<void> {
    event.preventDefault();
    const on = !this.logReads();
    await this.act(async () => {
      await this.api.saveLogReads(on);
      this.saved.set(this.i18n.t(on ? 'logins.set.logReads.on' : 'logins.set.logReads.off'));
    });
  }

  private async act(run: () => Promise<void>): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    this.saved.set('');
    this.problem.set('');
    this.stale.clear();
    try {
      await run();
      await this.load();
    } catch (error) {
      this.asked.set(false);
      if (this.stale.refused(error)) return;
      if (refusedFor(error, GrpcStatus.ALREADY_EXISTS)) this.problem.set(this.i18n.t('logins.set.error.taken'));
      else if (refusedFor(error, GrpcStatus.FAILED_PRECONDITION, 'field_open'))
        this.problem.set(this.i18n.t('logins.set.error.open'));
      else this.problem.set(this.i18n.t('logins.failed'));
    } finally {
      this.saving.set(false);
    }
  }

  /** *Neuen Stand laden*: the form or the question opens again on what the other person saved. */
  protected async reload(): Promise<void> {
    await this.stale.reload(() => this.load());
    if (this.stale.is()) return;
    const id = this.draft()?.id ?? this.removing()?.id;
    const now = this.services()?.find((s) => s.id === id);
    if (this.draft()) {
      if (now) this.open(now);
      else this.draft.set(undefined);
    } else this.removing.set(now);
  }
}

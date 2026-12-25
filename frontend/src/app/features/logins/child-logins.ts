import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { Router } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type {
  GetStudentLoginsResponse,
  Login,
  LoginsChanged,
  NewLoginValue,
} from '../../../gen/schulkern/logins/v1/logins';
import { AuthService } from '../../core/auth/auth.service';
import { StepUp, StepUpCancelled } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { StaleSave } from '../../core/settings/stale';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { Leave } from '../../core/leave';
import { LoginsApi } from './logins.api';
import { Uncovered } from './uncovered';
import { MAX_VALUE, madeUp, printable } from './words';

/** Whether an answer refused the call for this reason. */
export const refusedFor = (error: unknown, code: number, message?: string): boolean =>
  error instanceof GrpcError && error.code === code && (message === undefined || error.message === message);

/** A value as the page shows it. */
interface Shown {
  readonly fieldId: string;
  readonly name: string;
  readonly text: string;
  readonly filled: boolean;
  readonly covered: boolean;
  readonly unreadable: boolean;
}

/**
 * The logins of one child (boards Logins, LoginsPhone; UJ-17.S132, S133, E132, E133, E134): the passwords stand covered until somebody uncovers one
 * service, which the server confirms and logs, and are covered again after a minute, as soon as the page is hidden (Uncovered) and when that password
 * changed. The school enters and prints here; a guardian prints the slip of her own child, a student only looks. When the right to look ended meanwhile, everything about the child leaves the page
 * and the page says so (`gone`).
 */
@Component({
  selector: 'sk-child-logins',
  imports: [Button, Chip, Field, Icon, Input, NgTemplateOutlet, SaveNote],
  templateUrl: './child-logins.html',
  host: { class: 'sk-lg-child' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChildLogins {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LoginsApi);
  private readonly stepUp = inject(StepUp);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);
  private readonly leave = inject(Leave, { optional: true });
  protected readonly value = value;

  readonly studentId = input.required<string>();
  /** False while the page waits for the logins of the other children beside this one. */
  readonly shown = input(true);
  /** The first answer is there, or it failed. */
  readonly answered = output<void>();
  /** The caller may not open this child any more. */
  readonly gone = output<void>();

  protected readonly data = signal<GetStudentLoginsResponse | null>(null);
  protected readonly uncovered = new Uncovered();
  /** By service: the version of the login whose passwords are in sight. */
  private readonly versions = new Map<string, bigint>();
  /** The services whose live change left every password as it was. */
  private readonly harmless = new Set<string>();
  private closed = false;
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  /** The service whose uncovering waits for a new sign-in. */
  protected readonly refused = signal('');
  protected readonly printed = signal(false);
  /** The slip waits for a new sign-in. */
  protected readonly printRefused = signal(false);

  // The form is bound to the service and the version it was opened with; a live change never touches what somebody types.
  protected readonly editing = signal('');
  private version = 0n;
  protected readonly typed = signal<ReadonlyMap<string, string>>(new Map());
  protected readonly cleared = signal<ReadonlySet<string>>(new Set());
  protected readonly saving = signal(false);
  protected readonly saved = signal('');
  protected readonly stale = new StaleSave();
  private readonly problem = signal('');
  /** Something typed differs from what the form was opened with. */
  private readonly dirty = computed(() =>
    this.changed(this.data()?.logins.find((l) => l.service!.id === this.editing())),
  );
  protected readonly notSaved = computed(() => {
    const stale = this.stale.text();
    return stale ? this.i18n.t(stale) : this.problem();
  });

  protected readonly control = computed(() => {
    const d = this.data();
    if (!d?.forSchool) return null;
    const t = this.i18n;
    const none = t.t('logins.none');
    return [
      { key: t.t('logins.control.birth'), value: d.birthDate ? numericDate(d.birthDate) : none },
      { key: t.t('logins.control.class'), value: d.student?.className || none },
      { key: t.t('logins.control.mobile'), value: d.mobile || none },
      { key: t.t('logins.control.email'), value: d.email || none },
    ];
  });
  /** Something is stored that a slip can hold. */
  protected readonly printable = computed(() => this.data()?.logins.some((l) => l.values.some((v) => v.filled)));

  constructor() {
    effect(() => {
      this.studentId();
      untracked(() => {
        this.data.set(null);
        this.uncovered.coverAll();
        this.close();
        this.saved.set('');
      });
    });
    effect(() => {
      this.api.changes();
      this.studentId();
      untracked(() => void this.load().catch(() => undefined));
    });
    const live = this.api.live.subscribe((change) => this.follow(change));
    const form = this.leave?.watch({ dirty: () => this.dirty(), discard: () => this.close() });
    inject(DestroyRef).onDestroy(() => {
      this.closed = true;
      live.unsubscribe();
      form?.();
    });
  }

  /** A password in sight is covered when it was saved again; every other change leaves it alone. */
  private follow(change: LoginsChanged): void {
    if (change.studentId !== this.studentId()) return;
    const fields = this.data()?.logins.find((l) => l.service!.id === change.serviceId)?.values ?? [];
    if (change.fieldIds.every((id) => fields.some((v) => v.fieldId === id && !v.secret))) {
      this.harmless.add(change.serviceId);
    } else {
      this.uncovered.cover(change.serviceId);
    }
  }

  /** After a reload: a login that is another one now, for whatever reason, is covered. */
  private compare(logins: readonly Login[]): void {
    for (const id of this.uncovered.open()) {
      const now = logins.find((l) => l.service!.id === id);
      const there = this.uncovered.of(id)!.every((v) => now?.values.some((x) => x.fieldId === v.fieldId && x.filled));
      if (now && there && (now.rowVersion === this.versions.get(id) || this.harmless.has(id)))
        this.versions.set(id, now.rowVersion);
      else this.uncovered.cover(id);
    }
    this.harmless.clear();
  }

  private latest = 0;
  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.student(this.studentId());
      if (call !== this.latest) return;
      this.compare(answer.logins);
      this.data.set(answer);
      this.failed.set(false);
    } catch (error) {
      if (call !== this.latest) return;
      if (!this.end(error)) this.failed.set(true);
      throw error;
    } finally {
      if (call === this.latest && !this.closed) this.answered.emit();
    }
  }

  /** The right to look has ended: nothing about the child stays on the page. True when the error says so. */
  private end(error: unknown): boolean {
    if (!refusedFor(error, GrpcStatus.PERMISSION_DENIED)) return false;
    this.uncovered.coverAll();
    this.data.set(null);
    this.close();
    this.gone.emit();
    return true;
  }

  protected heading(l: Login): string {
    return `lg-${this.studentId()}-${l.service!.id}`;
  }

  protected hasSecret(l: Login): boolean {
    return l.values.some((v) => v.secret && v.filled);
  }

  protected valuesOf(l: Login): Shown[] {
    const open = this.uncovered.of(l.service!.id);
    return l.values.map((v) => {
      const seen = v.secret ? open?.find((o) => o.fieldId === v.fieldId) : v;
      return {
        fieldId: v.fieldId,
        name: v.name,
        filled: v.filled,
        text: seen?.text ?? '',
        covered: v.secret && !seen,
        unreadable: seen?.unreadable ?? false,
      };
    });
  }

  protected async reveal(serviceId: string): Promise<void> {
    if (this.busy()) return;
    const id = this.studentId();
    this.busy.set(true);
    this.failed.set(false);
    this.refused.set('');
    try {
      const values = await this.stepUp.run(() => this.api.reveal(id, serviceId), 'logins.stepUp.reveal');
      if (this.closed || id !== this.studentId()) return;
      this.versions.set(serviceId, this.data()?.logins.find((l) => l.service!.id === serviceId)?.rowVersion ?? 0n);
      this.uncovered.show(serviceId, values);
    } catch (error) {
      if (this.closed || error instanceof StepUpCancelled || id !== this.studentId() || this.end(error)) return;
      if (refusedFor(error, GrpcStatus.FAILED_PRECONDITION, 'SIGN_IN_AGAIN')) this.refused.set(serviceId);
      else this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  /** Neu anmelden: somebody without a second factor proves with a new sign-in that it is she. */
  protected async signInAgain(): Promise<void> {
    await this.auth.signOut();
    await this.router.navigateByUrl('/login', { replaceUrl: true });
  }

  protected async print(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    this.printed.set(false);
    this.printRefused.set(false);
    try {
      const studentId = this.studentId();
      const file = await this.stepUp.run(() => this.api.print({ studentId }), 'logins.stepUp.print');
      if (this.closed || studentId !== this.studentId()) return;
      saveFile(this.document, file);
      this.printed.set(true);
    } catch (error) {
      if (this.closed || error instanceof StepUpCancelled || this.end(error)) return;
      if (refusedFor(error, GrpcStatus.FAILED_PRECONDITION, 'SIGN_IN_AGAIN')) this.printRefused.set(true);
      else this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  protected edit(l: Login): void {
    this.uncovered.cover(l.service!.id);
    this.version = l.rowVersion;
    // What is not secret can be corrected where it stands; a password is typed anew.
    this.typed.set(new Map(l.values.filter((v) => !v.secret).map((v) => [v.fieldId, v.text])));
    this.cleared.set(new Set());
    this.problem.set('');
    this.saved.set('');
    this.stale.clear();
    this.editing.set(l.service!.id);
  }

  protected close(): void {
    this.editing.set('');
    this.typed.set(new Map());
    this.cleared.set(new Set());
    this.problem.set('');
    this.stale.clear();
  }

  protected type(fieldId: string, text: string): void {
    this.typed.update((all) => new Map(all).set(fieldId, text));
  }

  /** What is typed for a field, without the spaces around it; "" leaves the field as it is. */
  private textOf(fieldId: string): string {
    return (this.typed().get(fieldId) ?? '').trim();
  }

  private changed(l: Login | undefined): boolean {
    return (l?.values ?? []).some((v) => {
      const text = this.textOf(v.fieldId);
      return this.cleared().has(v.fieldId) || (text !== '' && (v.secret || text !== v.text));
    });
  }

  /** A made-up password takes the place of what was typed, and of the wish to empty the field. */
  protected makeUp(fieldId: string): void {
    this.cleared.update((all) => new Set([...all].filter((id) => id !== fieldId)));
    this.type(fieldId, madeUp());
  }

  protected toggleClear(fieldId: string): void {
    this.cleared.update((all) =>
      all.has(fieldId) ? new Set([...all].filter((id) => id !== fieldId)) : new Set([...all, fieldId]),
    );
    this.type(fieldId, '');
  }

  protected wrong(fieldId: string): string | undefined {
    const text = this.typed().get(fieldId) ?? '';
    if (text.length > MAX_VALUE) return this.i18n.t('logins.error.long', { max: MAX_VALUE });
    return printable(text) ? undefined : this.i18n.t('logins.error.characters');
  }

  protected async save(event: Event, l: Login): Promise<void> {
    event.preventDefault();
    if (this.saving() || l.values.some((v) => this.wrong(v.fieldId))) return;
    // An empty field stays as it is; only *Feld leeren* empties one.
    const values: NewLoginValue[] = l.values.map((v) => {
      const clear = this.cleared().has(v.fieldId);
      return { fieldId: v.fieldId, text: clear ? '' : this.textOf(v.fieldId), clear };
    });
    const id = this.studentId();
    this.saving.set(true);
    this.problem.set('');
    this.stale.clear();
    try {
      const rows = [{ studentId: id, rowVersion: this.version, values }];
      await this.stepUp.run(() => this.api.save(l.service!.id, rows), 'logins.stepUp.save');
      if (this.closed || id !== this.studentId()) return;
      this.close();
      this.saved.set(this.i18n.t('logins.saved', { service: l.service!.name }));
      await this.load().catch(() => undefined);
    } catch (error) {
      if (this.closed || error instanceof StepUpCancelled) return;
      if (!this.stale.refused(error) && !this.end(error)) this.problem.set(this.i18n.t('logins.failed'));
    } finally {
      this.saving.set(false);
    }
  }

  /** *Neuen Stand laden*: the form opens again on what the other person saved. */
  protected async reload(serviceId: string): Promise<void> {
    await this.stale.reload(() => this.load());
    const l = this.data()?.logins.find((x) => x.service!.id === serviceId);
    if (this.stale.is()) return;
    if (l) this.edit(l);
    else this.close();
  }
}

import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GuardianFlags, GuardianLink, Person } from '../../../gen/schulkern/core/v1/people';
import { BackLink } from '../back-link';
import { Button } from '../../ui/button';
import { EffectLine } from '../../ui/effect-line';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { DefaultFlags, FLAGS, checked, plausibleEmail, value } from './labels';
import { PeopleApi } from './people.api';

/**
 * A guardian's rights for one child (board PersonEdit, *Eltern*; UJ-17.S8): the six rights per child,
 * for a linked guardian (*Rechte bearbeiten*) or for a guardian to link (*Elternteil verknüpfen*, the
 * same form with an empty guardian: a known email is linked, never duplicated). Only the school
 * admin reaches it. The effect line says that the guardian is informed.
 */
@Component({
  selector: 'sk-guardian-rights-page',
  imports: [RouterLink, Button, EffectLine, Field, Input, Icon, BackLink],
  templateUrl: './guardian-rights.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class GuardianRightsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  private readonly router = inject(Router);
  private readonly params = inject(ActivatedRoute).snapshot.paramMap;
  protected readonly id = this.params.get('id') ?? '';
  /** The guardian; "new" links one. */
  private readonly guardianId = this.params.get('guardian') ?? 'new';
  protected readonly isNew = this.guardianId === 'new';

  protected readonly flagList = FLAGS;
  protected readonly value = value;
  protected readonly checked = checked;

  protected readonly student = signal<Person | null>(null);
  protected readonly guardian = signal<GuardianLink | null>(null);
  protected readonly missing = signal(false);
  protected readonly flags = signal<GuardianFlags>({ ...DefaultFlags });
  protected readonly firstName = signal('');
  protected readonly lastName = signal('');
  protected readonly email = signal('');

  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly serverError = signal<I18nKey | null>(null);
  private readonly key = crypto.randomUUID();

  protected readonly childName = computed(() => {
    const p = this.student();
    return p ? `${p.firstName} ${p.lastName}` : '';
  });

  protected readonly errors = computed(() => {
    const e: Partial<Record<'firstName' | 'lastName' | 'email', I18nKey>> = {};
    if (!this.isNew) return e;
    if (!this.firstName().trim()) e.firstName = 'people.error.firstName';
    if (!this.lastName().trim()) e.lastName = 'people.error.lastName';
    if (!plausibleEmail(this.email())) e.email = 'people.error.email';
    return e;
  });

  protected readonly problems = computed(() => {
    const labels = {
      firstName: 'people.field.firstName',
      lastName: 'people.field.lastName',
      email: 'people.field.email',
    } as const;
    return (Object.keys(this.errors()) as (keyof typeof labels)[]).map((k) => this.i18n.t(labels[k]));
  });

  constructor() {
    void this.api.person(this.id).then(
      (p) => {
        const g = p?.guardians.find((x) => x.guardianId === this.guardianId);
        if (!p || (!this.isNew && !g)) {
          this.missing.set(true);
          return;
        }
        this.student.set(p);
        if (g) {
          this.guardian.set(g);
          this.flags.set({ ...DefaultFlags, ...g.flags });
        }
      },
      (error: unknown) => {
        console.warn('the person did not load', error);
        this.missing.set(true);
      },
    );
  }

  protected setFlag(flag: keyof GuardianFlags, on: boolean): void {
    this.flags.update((f) => ({ ...f, [flag]: on }));
  }

  protected async save(): Promise<void> {
    if (this.saving()) return;
    this.tried.set(true);
    this.serverError.set(null);
    if (this.problems().length > 0) return;
    this.saving.set(true);
    try {
      if (this.isNew) {
        await this.api.linkGuardian({
          idempotencyKey: this.key,
          studentId: this.id,
          firstName: this.firstName().trim(),
          lastName: this.lastName().trim(),
          email: this.email().trim(),
          flags: this.flags(),
        });
      } else {
        await this.api.setGuardianFlags({
          idempotencyKey: this.key,
          studentId: this.id,
          guardianId: this.guardianId,
          flags: this.flags(),
        });
      }
      await this.router.navigate(['/people', this.id], { replaceUrl: true });
    } catch (error) {
      console.warn('saving the rights failed', error);
      this.serverError.set(errorKey(error));
    } finally {
      this.saving.set(false);
    }
  }
}

function errorKey(error: unknown): I18nKey {
  if (error instanceof GrpcError && error.code === GrpcStatus.ALREADY_EXISTS) {
    return error.message === 'linked' ? 'people.rights.linked' : 'people.error.emailTaken';
  }
  if (error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION) return 'people.rights.mailDomain';
  return 'people.error.save';
}

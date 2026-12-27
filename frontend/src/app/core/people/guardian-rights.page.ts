import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GuardianFlags, GuardianLink, Person } from '../../../gen/schulkern/core/v1/people';
import { BackLink } from '../back-link';
import type { PickupRestriction } from '../../../gen/schulkern/core/v1/pickup';
import { PickupRestrictionState } from '../../../gen/schulkern/core/v1/pickup';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { EffectLine } from '../../ui/effect-line';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { PickupApi } from '../family/pickup.api';
import { restrictionDays } from '../family/restriction-text';
import { NoFlags, FLAGS, checked, numericDate, parseDate, plausibleEmail, value, zurichDateTime } from './labels';
import { injectOwnNavigation } from '../own-navigation';
import { Attempt, contentOf } from '../rpc/attempt';
import { addressLine } from '../letters/trial-prefill';
import { PeopleApi } from './people.api';

/**
 * A guardian's rights for one child (board PersonEdit, *Eltern*; UJ-17.S8, UJ-10.S2, S3): the six rights per child, from today or a later
 * day on and with a reason, for a linked guardian (*Rechte bearbeiten*), or for a guardian to link (the same form with an empty guardian: a
 * known email is linked, never duplicated). Only the school admin reaches it. The effect line says who is informed. When somebody else
 * changed the rights meanwhile the page names her, shows the new state and asks to save again; the reason stays (UJ-10.E5).
 */
@Component({
  selector: 'sk-guardian-rights-page',
  imports: [RouterLink, Button, DateDots, EffectLine, Field, Input, Icon, BackLink],
  templateUrl: './guardian-rights.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class GuardianRightsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  private readonly pickup = inject(PickupApi);
  /** The way back after the save, which never calls off a link she clicked meanwhile. */
  private readonly lead = injectOwnNavigation();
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
  /** Nobody gets a right that was not ticked; the school may propose some for a new person. */
  protected readonly flags = signal<GuardianFlags>({ ...NoFlags });
  /** The automatic notices of an information-only guardian. */
  protected readonly informed = signal(false);
  protected readonly from = signal('');
  protected readonly until = signal('');
  protected readonly reason = signal('');
  protected readonly invite = signal(true);
  /** Who changed the rights meanwhile, and what: the page shows the new state already. */
  protected readonly overtaken = signal<{ who: string; at: string; changes: string } | null>(null);
  /** The pickup restrictions that name this guardian for the child; null while nobody knows. */
  protected readonly restrictions = signal<readonly PickupRestriction[] | null>(null);
  protected readonly restrictionsFailed = signal(false);
  protected readonly firstName = signal('');
  protected readonly lastName = signal('');
  protected readonly email = signal('');

  /** The address of the child's trial, in words; the admin says whether it is this guardian's. */
  protected readonly trialAddress = computed(() => addressLine(this.student()?.trialAddress));
  protected readonly hasTrialAddress = signal(false);

  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly serverError = signal<I18nKey | null>(null);
  /** A repeat after a lost answer keeps its key, a corrected form gets a new one. */
  private readonly attempt = new Attempt();
  /** The person a pickup restriction may name: the warning stands until another person is typed or she is saved anyway. */
  protected readonly warned = signal('');
  protected readonly typed = computed(() => [this.firstName(), this.lastName(), this.email()].join('\n'));

  protected readonly childName = computed(() => {
    const p = this.student();
    return p ? `${p.firstName} ${p.lastName}` : '';
  });

  protected readonly errors = computed(() => {
    const e: Partial<Record<'firstName' | 'lastName' | 'email' | 'from' | 'until' | 'reason', I18nKey>> = {};
    const [from, until] = [parseDate(this.from()), parseDate(this.until())];
    if (this.from().trim() && !from) e.from = 'people.rights.error.date';
    if (this.until().trim() && !until) e.until = 'people.rights.error.date';
    if (!this.isNew && !this.reason().trim()) e.reason = 'people.rights.error.reason';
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
      from: 'people.rights.from',
      until: 'people.rights.until',
      reason: 'people.rights.reason',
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
        if (g) this.show(g);
      },
      (error: unknown) => {
        console.warn('the person did not load', error);
        this.missing.set(true);
      },
    );
    if (this.isNew) {
      this.api.guardianDefaults().then(
        (flags) => this.flags.update((f) => (FLAGS.some((x) => f[x.flag]) ? f : { ...NoFlags, ...flags })),
        (error: unknown) => console.warn('the proposed rights did not load', error),
      );
      return;
    }
    this.pickup.restrictions(this.id).then(
      (list) =>
        this.restrictions.set(
          list.filter(
            (r) => r.guardianId === this.guardianId && r.state !== PickupRestrictionState.PICKUP_RESTRICTION_STATE_OVER,
          ),
        ),
      (error: unknown) => {
        console.warn('the pickup restrictions did not load', error);
        this.restrictionsFailed.set(true);
      },
    );
  }

  /** The stored state in the form; what is planned for a later day is what the form changes. */
  private show(g: GuardianLink): void {
    this.guardian.set(g);
    this.flags.set({ ...NoFlags, ...(g.plannedFlags ?? g.flags) });
    this.informed.set(g.plannedFlags ? g.plannedInformed : g.informed);
    this.from.set(numericDate(g.plannedFrom ?? g.validFrom));
    this.until.set(numericDate(g.validUntil));
  }

  protected restrictionText(r: PickupRestriction): string {
    return this.i18n.t('people.rights.restriction.text', {
      name: r.personName,
      reference: r.reference,
      days: restrictionDays(this.i18n, r),
    });
  }

  /** "geändert am 11.01.2027, 08:15 von Karin Tobler". */
  protected lastChange(g: GuardianLink): string {
    return g.changedAt
      ? this.i18n.t('people.rights.changed', { at: zurichDateTime(g.changedAt), name: g.changedByName })
      : '';
  }

  /** Whether the new person can be invited: only somebody without an account of her own yet waits for it, and the server decides. */
  protected readonly invitable = this.isNew;

  /** Somebody else saved first: the new state is on the page, and what differs is named. */
  private async takeNewState(): Promise<void> {
    const before = this.guardian();
    const p = await this.api.person(this.id);
    const g = p?.guardians.find((x) => x.guardianId === this.guardianId);
    if (!p || !g) {
      this.missing.set(true);
      this.student.set(null);
      return;
    }
    const was = before?.plannedFlags ?? before?.flags;
    const now = g.plannedFlags ?? g.flags;
    const changes = FLAGS.filter((f) => !!was?.[f.flag] !== !!now?.[f.flag]).map((f) =>
      this.i18n.t(now?.[f.flag] ? 'people.rights.overtaken.on' : 'people.rights.overtaken.off', {
        right: this.i18n.t(f.key),
      }),
    );
    this.student.set(p);
    this.show(g);
    this.overtaken.set({ who: g.changedByName, at: zurichDateTime(g.changedAt), changes: changes.join(' ') });
  }

  private keyFor(request: object): string {
    return this.attempt.keyFor(this.id, contentOf(request));
  }

  protected setFlag(flag: keyof GuardianFlags, on: boolean): void {
    this.flags.update((f) => ({ ...f, [flag]: on }));
  }

  /** Saves; anyway: the warning that a pickup restriction may name the person was read. */
  protected async save(anyway = false): Promise<void> {
    if (this.saving()) return;
    this.tried.set(true);
    this.serverError.set(null);
    if (this.problems().length > 0) return;
    this.saving.set(true);
    try {
      if (this.isNew) {
        const request = {
          studentId: this.id,
          firstName: this.firstName().trim(),
          lastName: this.lastName().trim(),
          email: this.email().trim(),
          flags: this.flags(),
          validFrom: parseDate(this.from()),
          validUntil: parseDate(this.until()),
          invite: this.invite(),
          restrictedPersonConfirmed: anyway,
          trialAddress: this.hasTrialAddress(),
        };
        await this.api.linkGuardian({ ...request, idempotencyKey: this.keyFor(request) });
      } else {
        const request = {
          studentId: this.id,
          guardianId: this.guardianId,
          flags: this.flags(),
          rowVersion: this.guardian()?.rowVersion ?? 0n,
          validFrom: parseDate(this.from()),
          validUntil: parseDate(this.until()),
          informed: this.informed(),
          reason: this.reason().trim(),
        };
        await this.api.setGuardianFlags({ ...request, idempotencyKey: this.keyFor(request) });
      }
      await this.lead(() => ({ commands: ['/people', this.id], extras: { replaceUrl: true } }));
    } catch (error) {
      console.warn('saving the rights failed', error);
      if (error instanceof GrpcError && error.message === 'restricted_person') {
        this.warned.set(this.typed());
        return;
      }
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED && error.message === 'stale') {
        await this.takeNewState().catch(() => this.serverError.set('people.error.save'));
      } else this.serverError.set(errorKey(error));
    } finally {
      this.saving.set(false);
    }
  }
}

function errorKey(error: unknown): I18nKey {
  if (error instanceof GrpcError && error.code === GrpcStatus.ALREADY_EXISTS) {
    return error.message === 'linked' ? 'people.rights.linked' : 'people.error.emailTaken';
  }
  if (error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT && error.message === 'period')
    return 'people.rights.error.period';
  if (error instanceof GrpcError && error.message === 'student_waits') return 'people.rights.waits';
  if (error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION) return 'people.rights.mailDomain';
  return 'people.error.save';
}

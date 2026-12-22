import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import type { ContactRoleOption, EmergencyContact, EmergencyContacts } from '../../../gen/schulkern/core/v1/contacts';
import { PhoneKind } from '../../../gen/schulkern/core/v1/people';
import { I18n } from '../../core/i18n/i18n';
import { formatPhone, normalizePhone } from '../../core/people/contact';
import { checked, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { refusedWith } from './health';
import { HealthApi } from './health.api';

/** A contact as it is typed; `id` is empty for a new one. */
interface Draft {
  id: string;
  rowVersion: bigint;
  name: string;
  /** A role of the school's list, OTHER for one in the words of the family, '' while none is chosen. */
  role: string;
  relationship: string;
  phone: string;
  phone2: string;
  /** What each number is; 0 as the number says (a Swiss mobile number is one, any other is private). */
  kind: PhoneKind;
  kind2: PhoneKind;
  email: string;
  pickup: boolean;
  place: number;
}

const OTHER = 'other';

/** What a number is: as somebody said, else as the number says. */
function kindOf(text: string, kind: PhoneKind): PhoneKind {
  if (kind !== PhoneKind.PHONE_KIND_UNSPECIFIED) return kind;
  return /^\+417[5-9]/.test(normalizePhone(text) ?? '') ? PhoneKind.PHONE_KIND_MOBILE : PhoneKind.PHONE_KIND_PRIVATE;
}

/**
 * *Notfallkontakte* (boards HealthProfile, HealthProfilePhone; UJ-06.S1, S20): whom the school calls, in order. A guardian with custody adds,
 * changes, moves and removes; the parents themselves are always on the list. Live: another parent's change shows at once, and what is
 * being typed stays.
 */
@Component({
  selector: 'sk-emergency-contacts',
  imports: [Button, Chip, Field, Icon, Input],
  templateUrl: './contacts-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ContactsCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(HealthApi);
  protected readonly value = value;
  protected readonly checked = checked;

  readonly studentId = input.required<string>();
  /** The child's first name. */
  readonly name = input('');

  protected readonly other = OTHER;
  protected readonly kinds = [
    { kind: PhoneKind.PHONE_KIND_UNSPECIFIED, key: 'health.contacts.kindAuto' },
    { kind: PhoneKind.PHONE_KIND_MOBILE, key: 'health.contacts.kind.MOBILE' },
    { kind: PhoneKind.PHONE_KIND_PRIVATE, key: 'health.contacts.kind.PRIVATE' },
    { kind: PhoneKind.PHONE_KIND_WORK, key: 'health.contacts.kind.WORK' },
  ] as const;

  protected readonly list = signal<EmergencyContacts | undefined>(undefined);
  /** The roles of the school to choose from. */
  protected readonly roles = signal<readonly ContactRoleOption[]>([]);
  protected readonly wrongEmail = signal(false);
  protected readonly canEdit = signal(false);
  protected readonly draft = signal<Draft | null>(null);
  /** Something is typed that is not saved: the page asks before it goes. */
  readonly typed = signal(false);
  protected readonly tried = signal(false);
  protected readonly wrongPhone = signal(false);
  protected readonly busy = signal(false);
  protected readonly problem = signal('');
  private key = '';

  protected readonly contacts = computed(() => {
    const all = this.list()?.contacts ?? [];
    return all.map((c, i) => ({
      contact: c,
      n: i + 1,
      meta: [
        c.relationship || (c.guardian ? this.i18n.t('health.contacts.guardian') : ''),
        ...c.phones.map(formatPhone),
        c.email,
      ]
        .filter(Boolean)
        .join(' · '),
      removable: !c.guardian && all.length > 1,
    }));
  });
  /** The places of a new contact: the first, or after somebody. */
  protected readonly places = computed(() => [
    { place: 1, label: this.i18n.t('health.contacts.placeFirst') },
    ...(this.list()?.contacts ?? []).map((c, i) => ({
      place: i + 2,
      label: this.i18n.t('health.contacts.placeAfter', { name: c.name }),
    })),
  ]);
  protected readonly nameError = computed(() =>
    this.tried() && !this.draft()?.name.trim() ? this.i18n.t('health.contacts.nameMissing') : undefined,
  );
  protected readonly roleError = computed(() => {
    const d = this.draft();
    const missing = d?.role === '' || (d?.role === OTHER && !d.relationship.trim());
    return this.tried() && missing ? this.i18n.t('health.contacts.roleMissing') : undefined;
  });
  protected readonly phoneError = computed(() =>
    (this.tried() && !this.draft()?.phone.trim()) || this.wrongPhone()
      ? this.i18n.t('health.contacts.phoneWrong')
      : undefined,
  );

  constructor() {
    effect(() => {
      const change = this.api.contacts();
      const id = this.studentId();
      if (id !== this.shown) untracked(() => this.leave(id));
      if (!id || (change?.studentId && change.studentId !== id)) return;
      untracked(() => void this.load(id));
    });
  }

  private latest = 0;
  /** The child whose contacts the card shows. */
  private shown = '';

  /** Another child: nothing of the one before stays, neither what was typed nor an answer that is still on its way. */
  private leave(id: string): void {
    this.shown = id;
    this.latest++;
    this.list.set(undefined);
    this.canEdit.set(false);
    this.draft.set(null);
    this.typed.set(false);
    this.tried.set(false);
    this.wrongPhone.set(false);
    this.wrongEmail.set(false);
    this.problem.set('');
    this.busy.set(false);
  }

  private async load(id: string): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.contactList(id);
      if (call !== this.latest) return;
      this.list.set(answer.list);
      this.canEdit.set(answer.canEdit);
      this.roles.set(answer.roles);
    } catch (error) {
      console.warn('the emergency contacts did not load', error);
      if (call === this.latest) this.problem.set(this.i18n.t('health.failed'));
    }
  }

  protected add(): void {
    const none = {
      id: '',
      name: '',
      relationship: '',
      phones: [],
      pickup: false,
      roleId: '',
      phoneKinds: [],
      email: '',
    };
    this.open(none, this.places().length);
  }

  protected change(c: EmergencyContact): void {
    this.open(c, 0);
  }

  private open(c: Omit<EmergencyContact, 'guardian'>, place: number): void {
    this.key = crypto.randomUUID();
    this.tried.set(false);
    this.wrongPhone.set(false);
    this.wrongEmail.set(false);
    this.problem.set('');
    this.typed.set(false);
    this.draft.set({
      id: c.id,
      rowVersion: this.list()?.rowVersion ?? 0n,
      name: c.name,
      role: c.roleId || (c.id ? OTHER : ''),
      relationship: c.roleId ? '' : c.relationship,
      phone: formatPhone(c.phones[0] ?? ''),
      phone2: formatPhone(c.phones[1] ?? ''),
      kind: c.phoneKinds[0] ?? PhoneKind.PHONE_KIND_UNSPECIFIED,
      kind2: c.phoneKinds[1] ?? PhoneKind.PHONE_KIND_UNSPECIFIED,
      email: c.email,
      pickup: c.pickup,
      place,
    });
  }

  protected set(change: Partial<Draft>): void {
    this.wrongPhone.set(false);
    this.wrongEmail.set(false);
    // The same content sent again (the answer got lost) keeps its key, so nobody stands on the list twice.
    this.key = crypto.randomUUID();
    this.typed.set(true);
    this.draft.update((d) => (d ? { ...d, ...change } : d));
  }

  close(): void {
    this.draft.set(null);
    this.typed.set(false);
    this.problem.set('');
  }

  protected async save(): Promise<void> {
    const d = this.draft();
    this.tried.set(true);
    if (!d || this.busy() || this.nameError() || this.roleError() || this.phoneError()) return;
    const id = this.shown;
    await this.run(
      () =>
        this.api.saveContact({
          idempotencyKey: this.key,
          studentId: this.studentId(),
          rowVersion: d.rowVersion,
          contactId: d.id,
          name: d.name,
          relationship: d.role === OTHER ? d.relationship : '',
          roleId: d.role === OTHER ? '' : d.role,
          phones: [d.phone, d.phone2],
          phoneKinds: [kindOf(d.phone, d.kind), kindOf(d.phone2, d.kind2)],
          email: d.email,
          pickup: d.pickup,
          place: d.place,
        }),
      () => this.close(),
    );
    if (id !== this.shown) return;
    // The list moved on under an open form: what was typed is sent on the new state next time.
    this.draft.update((open) => (open ? { ...open, rowVersion: this.list()?.rowVersion ?? 0n } : open));
  }

  protected up(c: EmergencyContact): Promise<void> {
    return this.run(() =>
      this.api.moveContact(crypto.randomUUID(), this.studentId(), this.list()?.rowVersion ?? 0n, c.id),
    );
  }

  protected remove(c: EmergencyContact): Promise<void> {
    return this.run(() =>
      this.api.removeContact(crypto.randomUUID(), this.studentId(), this.list()?.rowVersion ?? 0n, c.id),
    );
  }

  /** Runs a change and shows its list; a list somebody else changed meanwhile loads again and says so. */
  private async run(command: () => Promise<EmergencyContacts | undefined>, done?: () => void): Promise<void> {
    if (this.busy()) return;
    const id = this.shown;
    this.busy.set(true);
    this.problem.set('');
    try {
      const list = await command();
      if (id !== this.shown) return;
      this.latest++;
      this.list.set(list);
      done?.();
    } catch (error) {
      console.warn('the emergency contacts were not changed', error);
      if (id !== this.shown) return;
      if (refusedWith(error, GrpcStatus.INVALID_ARGUMENT, 'phones')) this.wrongPhone.set(true);
      else if (refusedWith(error, GrpcStatus.INVALID_ARGUMENT, 'email')) this.wrongEmail.set(true);
      else if (refusedWith(error, GrpcStatus.FAILED_PRECONDITION, 'full'))
        this.problem.set(this.i18n.t('health.contacts.full'));
      else if (refusedWith(error, GrpcStatus.ABORTED) || refusedWith(error, GrpcStatus.NOT_FOUND)) {
        await this.load(id);
        if (id !== this.shown) return;
        this.problem.set(this.i18n.t('health.contacts.stale'));
      } else this.problem.set(this.i18n.t('health.saveFailed'));
    } finally {
      if (id === this.shown) this.busy.set(false);
    }
  }
}

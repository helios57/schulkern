import { ChangeDetectionStrategy, Component, computed, inject, input, model } from '@angular/core';
import { EmergencyContact } from '../../../gen/schulkern/core/v1/contacts';
import {
  ChildField,
  ChildFieldKind,
  ChildPhone,
  ChildValue,
  ChildWeek,
} from '../../../gen/schulkern/core/v1/family_form';
import { Address, Phone, PhoneKind } from '../../../gen/schulkern/core/v1/people';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { WEEKDAYS, weekdayName } from '../format/weekdays';
import { I18n } from '../i18n/i18n';
import { checked, numericDate, parseDate, value } from '../people/labels';
import {
  Held,
  MENUS,
  PHONE_NAMES,
  WEEK_PARTS,
  WeekPart,
  afternoon,
  allCodes,
  fieldName,
  morning,
  optionName,
  togglePart,
} from './values';

const OTHER = 'other';
const NO_ADDRESS: Address = { street: '', buildingNumber: '', postalCode: '', town: '', countryCode: 'CH' };

/** The most nationalities or languages, as the server takes them. */
const MAX_CODES = 5;

/**
 * The control for a value of a child, by the kind of its field (boards FamilyForm, FamilyFormPhone; slice 9B.18; UJ-17.S161): the family fills it in. The
 * server checks what it means; a date that is none is said here.
 */
@Component({
  selector: 'sk-child-edit',
  imports: [Button, DateDots, Field, Icon, Input],
  templateUrl: './value-edit.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ValueEdit {
  protected readonly i18n = inject(I18n);
  protected readonly text = value;
  protected readonly checked = checked;
  protected readonly Kind = ChildFieldKind;
  protected readonly other = OTHER;
  protected readonly menus = MENUS;
  protected readonly kinds = PHONE_NAMES;
  readonly field = input.required<ChildField>();
  /** What is typed; undefined takes away what stands there. */
  readonly value = model<ChildValue | undefined>();
  /** The date that is typed is none. */
  readonly noDate = model(false);
  readonly error = input<string>();
  readonly disabled = input(false);
  /** The date as it is typed. */
  private typedDate: string | null = null;

  protected readonly label = computed(() => fieldName(this.i18n, this.field()));
  protected readonly line = computed(() => this.held('text')?.text ?? '');
  protected readonly yesNo = computed(() => this.held('yesNo')?.yesNo);
  protected readonly options = computed(() =>
    this.field().options.map((o) => ({ id: o.id, name: optionName(this.i18n, o) })),
  );
  /** The AHV number is one line of digits, every other text has room for several. */
  protected readonly digits = computed(() => this.field().key === 'core.ahv_number');
  protected readonly codes = computed(() => this.held('codes')?.codes.codes ?? []);
  /** The chosen codes, and an empty place for one more. */
  protected readonly places = computed(() => {
    const chosen = this.codes().map((code, i) => ({
      code,
      label: this.i18n.t('form.code.of', { name: this.label(), n: i + 1 }),
      none: this.i18n.t('form.code.none'),
    }));
    const more = {
      code: '',
      label: this.i18n.t('form.code.more', { name: this.label() }),
      none: this.i18n.t('form.code.add'),
    };
    return chosen.length < MAX_CODES ? [...chosen, more] : chosen;
  });
  protected readonly allCodes = computed(() => allCodes(this.field(), this.i18n.locale()));
  protected readonly week = computed(() => this.held('week')?.week);
  /** The parts of the day: a school without a midday has two. */
  protected readonly parts = computed(() => WEEK_PARTS.filter((p) => p.part !== 'midday' || !!this.week()?.middays));
  protected readonly days = computed(() =>
    WEEKDAYS.map((d) => ({
      day: d - 1,
      name: weekdayName(d, this.i18n.locale()),
      short: weekdayName(d, this.i18n.locale(), 'short'),
    })),
  );
  protected readonly lunch = computed(() => this.held('lunch')?.lunch ?? { weekdays: [], menu: '' });
  protected readonly phones = computed(() => this.held('phones')?.phones.phones ?? []);
  protected readonly address = computed(() => this.held('ownContact')?.ownContact.address);
  private readonly ownPhones = computed(() => this.held('ownContact')?.ownContact.phones ?? []);
  protected readonly contacts = computed(() => this.held('contacts')?.contacts.contacts ?? []);

  private held<K extends Held['$case']>(kind: K): Extract<Held, { $case: K }> | undefined {
    const v = this.value()?.value;
    return v?.$case === kind ? (v as Extract<Held, { $case: K }>) : undefined;
  }

  protected set(held: Held | undefined): void {
    this.value.set(held ? { value: held } : undefined);
  }

  protected setText(text: string): void {
    this.set(text === '' ? undefined : { $case: 'text', text });
  }

  protected date(): string {
    const day = this.held('day')?.day;
    return this.typedDate ?? (day ? numericDate(day) : '');
  }

  protected setDate(text: string): void {
    this.typedDate = text;
    const day = parseDate(text);
    this.noDate.set(!!text.trim() && !day);
    this.set(day ? { $case: 'day', day } : undefined);
  }

  protected setCode(at: number, code: string): void {
    const codes = [...this.codes()];
    if (code) codes[at] = code;
    else codes.splice(at, 1);
    this.set({ $case: 'codes', codes: { codes: [...new Set(codes)] } });
  }

  protected toggle(week: ChildWeek, day: number, part: WeekPart): void {
    this.set({ $case: 'week', week: togglePart(week, day, part) });
  }

  /** The midday follows from the half-days, unless there is exactly one of them. */
  protected fixed(week: ChildWeek, day: number, part: WeekPart): boolean {
    return part === 'midday' && morning(week, day) === afternoon(week, day);
  }

  protected toggleLunch(weekday: number, on: boolean): void {
    const { weekdays, menu } = this.lunch();
    const next = on ? [...weekdays, weekday].sort((a, b) => a - b) : weekdays.filter((d) => d !== weekday);
    this.set({ $case: 'lunch', lunch: { weekdays: next, menu: menu || MENUS[0]!.menu } });
  }

  protected setMenu(menu: string): void {
    this.set({ $case: 'lunch', lunch: { ...this.lunch(), menu } });
  }

  protected setPhone(at: number, change: Partial<ChildPhone>): void {
    this.setPhones(this.phones().map((p, i) => (i === at ? { ...p, ...change } : p)));
  }

  protected setPhones(phones: ChildPhone[]): void {
    this.set({ $case: 'phones', phones: { phones } });
  }

  protected addPhone(): void {
    this.setPhones([...this.phones(), { label: '', number: '' }]);
  }

  protected withoutPhone(at: number): void {
    this.setPhones(this.phones().filter((_, i) => i !== at));
  }

  protected setAddress(change: Partial<Address>): void {
    const next = { ...(this.address() ?? NO_ADDRESS), ...change };
    const empty = !next.street && !next.buildingNumber && !next.postalCode && !next.town;
    this.setOwn(empty ? undefined : next, this.ownPhones());
  }

  protected ownNumber(kind: PhoneKind): string {
    return this.ownPhones().find((p) => p.kind === kind)?.number ?? '';
  }

  protected setNumber(kind: PhoneKind, number: string): void {
    const rest = this.ownPhones().filter((p) => p.kind !== kind);
    const all = number.trim() ? [...rest, { kind, number }] : rest;
    // In the order in which the server answers them.
    this.setOwn(
      this.address(),
      all.sort((a, b) => a.kind - b.kind),
    );
  }

  private setOwn(address: Address | undefined, phones: Phone[]): void {
    this.set({ $case: 'ownContact', ownContact: { address, phones } });
  }

  private setContacts(contacts: EmergencyContact[]): void {
    this.set({ $case: 'contacts', contacts: { contacts, rowVersion: 0n } });
  }

  protected setContact(at: number, change: Partial<EmergencyContact>): void {
    this.setContacts(this.contacts().map((c, i) => (i === at ? { ...c, ...change } : c)));
  }

  protected setRole(at: number, role: string): void {
    this.setContact(at, { roleId: role === OTHER ? '' : role, relationship: '' });
  }

  protected setContactPhone(at: number, n: number, number: string): void {
    const c = this.contacts()[at]!;
    const phones = [c.phones[0] ?? '', c.phones[1] ?? ''];
    phones[n] = number;
    // Of a number that somebody has changed nobody has said what kind it is: the server goes by the number.
    this.setContact(at, { phones, phoneKinds: [] });
  }

  protected up(at: number): void {
    const list = [...this.contacts()];
    [list[at - 1], list[at]] = [list[at]!, list[at - 1]!];
    this.setContacts(list);
  }

  protected withoutContact(at: number): void {
    this.setContacts(this.contacts().filter((_, i) => i !== at));
  }

  protected addContact(): void {
    const roleId = this.field().options[0]?.id ?? '';
    this.setContacts([...this.contacts(), EmergencyContact.fromPartial({ roleId })]);
  }
}

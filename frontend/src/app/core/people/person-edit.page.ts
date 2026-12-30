import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Person, PersonKind, ReportFacts } from '../../../gen/schulkern/core/v1/people';
import { BackLink } from '../back-link';
import { Button } from '../../ui/button';
import { EffectLine } from '../../ui/effect-line';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { School } from '../school';
import { I18n, I18nKey } from '../i18n/i18n';
import {
  AddressForm,
  CURRICULA,
  PHONE_KINDS,
  SEXES,
  addressErrors,
  addressForm,
  addressOf,
  countries,
  formatPhone,
  languages,
  normalizeAhv,
  normalizePhone,
  phonesOf,
} from './contact';
import {
  FIELD_KEYS,
  checked,
  offeredLanguages,
  gradeInCount,
  numericDate,
  parseDate,
  plausibleEmail,
  value,
} from './labels';
import { isGone } from './gone';
import { PeopleApi } from './people.api';
import { SessionStore } from '../rpc/session.store';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { StudentLevelPanel } from './student-level';

/** The statistics of a student as the form holds them. */
interface StatsForm {
  sex: string;
  nationality: string;
  firstLanguage: string;
  ahv: string;
  curriculum: string;
}

const EMPTY_STATS: StatsForm = { sex: '', nationality: '', firstLanguage: '', ahv: '', curriculum: '' };

/**
 * Editing a person (board PersonEdit). A guardian's page edits *Adresse und Telefon* (UJ-17.S59): the
 * household's Type S address and the numbers; a student's page edits the master data and *Angaben
 * für die Statistik* (UJ-17.S58). A problem (an AHV number without its check digit, a number that is none, an address without a postal code) is named
 * next to its field and nothing is saved (UJ-17.E30). Grade, class and coach are changed elsewhere. Nobody is told personally (the effect line says so).
 */
@Component({
  selector: 'sk-person-edit-page',
  imports: [DateDots, RouterLink, Button, EffectLine, Field, Input, Icon, StudentLevelPanel, BackLink],
  templateUrl: './person-edit.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PersonEditPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  protected readonly id = this.route.snapshot.paramMap.get('id') ?? '';
  private readonly session = inject(SessionStore);
  /** The level by hand is the school admin's here (PROFILES §3); the secretary reads it. */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  /** *Stufe ändern* of the person page opens the choice at once. */
  protected readonly levelOpen = this.route.snapshot.queryParamMap.get('stufe') === '1';

  /** A level set or reset: back to the person page. */
  protected levelDone(levelStayed = 0): void {
    void this.router.navigate(['/people', this.id], { state: { levelStayed }, replaceUrl: true });
  }

  private readonly school = inject(School);
  /** The languages the school offers (slice 5A.3). */
  protected readonly languages = computed(() => offeredLanguages(this.school.locales()));
  protected readonly value = value;
  protected readonly checked = checked;

  protected readonly person = signal<Person | null>(null);
  protected readonly missing = signal(false);
  /** The name as stored, for the title and the way back. */
  protected readonly name = computed(() => {
    const p = this.person();
    return p ? `${p.firstName} ${p.lastName}` : '';
  });
  protected readonly firstName = signal('');
  protected readonly lastName = signal('');
  protected readonly birth = signal('');
  protected readonly locale = signal('de-CH');
  protected readonly email = signal('');
  /** The student's own mobile number (REQ-CUST-GOV-049): only a changed one is sent. */
  protected readonly mobile = signal('');
  private mobileWas = '';

  /** A guardian's page edits only the contact (slice 1A.10). */
  protected readonly guardian = computed(() => this.person()?.kind === PersonKind.PERSON_KIND_GUARDIAN);
  protected readonly address = signal<AddressForm>(addressForm(undefined));
  protected readonly numbers = signal<Readonly<Record<string, string>>>({});
  protected readonly stats = signal<StatsForm>({ ...EMPTY_STATS });
  protected readonly phoneKinds = PHONE_KINDS;
  protected readonly sexes = SEXES;
  protected readonly curricula = CURRICULA;
  protected readonly countries = computed(() => countries(this.i18n.locale()));
  protected readonly languageChoices = computed(() => languages(this.i18n.locale()));

  protected readonly addressProblems = computed(() => addressErrors(this.address()));
  protected readonly phoneProblems = computed(() => {
    const e: Record<string, I18nKey> = {};
    for (const k of PHONE_KINDS) {
      const n = (this.numbers()[k.field] ?? '').trim();
      if (n && !normalizePhone(n)) e[k.field] = 'people.error.phone';
    }
    return e;
  });
  protected readonly ahvProblem = computed<I18nKey | undefined>(() =>
    this.stats().ahv.trim() && !normalizeAhv(this.stats().ahv) ? 'people.error.ahv' : undefined,
  );

  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly serverError = signal<I18nKey | null>(null);
  protected readonly serverParams = signal<Readonly<Record<string, string>>>({});
  /** One key per form: a repeated click or a retry after a lost answer saves once. */
  private readonly key = crypto.randomUUID();

  protected readonly errors = computed(() => {
    const e: Partial<Record<'firstName' | 'lastName' | 'birth' | 'email' | 'mobile', I18nKey>> = {};
    if (!this.firstName().trim()) e.firstName = 'people.error.firstName';
    if (!this.lastName().trim()) e.lastName = 'people.error.lastName';
    if (this.birth().trim() && !parseDate(this.birth())) e.birth = 'people.error.date';
    if (this.email().trim() && !plausibleEmail(this.email())) e.email = 'people.error.email';
    if (this.mobile().trim() && !normalizePhone(this.mobile())) e.mobile = 'people.error.phone';
    return e;
  });

  /** The status line: what still needs a look, by field label. */
  protected readonly problems = computed(() => {
    if (this.guardian()) {
      const list: string[] = [];
      const fields: Record<keyof AddressForm, I18nKey> = {
        street: 'people.address.street',
        buildingNumber: 'people.address.buildingNumber',
        postalCode: 'people.address.postalCode',
        town: 'people.address.town',
        countryCode: 'people.address.country',
      };
      for (const k of Object.keys(this.addressProblems()) as (keyof AddressForm)[]) list.push(this.i18n.t(fields[k]));
      for (const k of PHONE_KINDS) if (this.phoneProblems()[k.field]) list.push(this.i18n.t(k.key));
      return list;
    }
    const labels = {
      firstName: 'first_name',
      lastName: 'last_name',
      birth: 'birth_date',
      email: 'email',
      mobile: 'mobile',
    } as const;
    const list = (Object.keys(this.errors()) as (keyof typeof labels)[]).map((k) => this.fieldLabel(labels[k]));
    if (this.ahvProblem()) list.push(this.i18n.t('people.stats.ahv'));
    if (this.enteredProblem()) list.push(this.i18n.t('people.report.enteredOn'));
    return list;
  });

  constructor() {
    // The form keeps what is typed whatever changes, but it closes when she is not there for its reader any more.
    let first = true;
    effect(() => {
      this.api.changes();
      if (first) {
        first = false;
        return;
      }
      untracked(() =>
        this.api.person(this.id).catch((error: unknown) => {
          if (!isGone(error)) return;
          this.person.set(null);
          this.missing.set(true);
        }),
      );
    });
    void this.api.person(this.id).then(
      (p) => {
        if (!p) {
          this.missing.set(true);
          return;
        }
        this.person.set(p);
        this.firstName.set(p.firstName);
        this.lastName.set(p.lastName);
        this.birth.set(numericDate(p.birthDate));
        this.locale.set(p.locale);
        this.email.set(p.email);
        this.mobileWas = formatPhone(p.mobile);
        this.mobile.set(this.mobileWas);
        this.address.set(addressForm(p.address));
        this.numbers.set(
          Object.fromEntries(
            p.phones.map((ph) => [PHONE_KINDS.find((k) => k.kind === ph.kind)?.field ?? '', formatPhone(ph.number)]),
          ),
        );
        const st = p.statistics;
        if (st)
          this.stats.set({
            sex: st.sex,
            nationality: st.nationality,
            firstLanguage: st.firstLanguage,
            ahv: st.ahvNumber,
            curriculum: st.curriculumStatus,
          });
        this.reportFirstName.set(p.reportFirstName);
        this.enteredOn.set(numericDate(p.enteredOn));
        this.facts = { firstName: p.reportFirstName, enteredOn: numericDate(p.enteredOn) };
      },
      (error: unknown) => {
        console.warn('the person did not load', error);
        this.missing.set(true);
      },
    );
  }

  protected fieldLabel(field: string): string {
    const key = FIELD_KEYS[field];
    return key ? this.i18n.t(key) : field;
  }

  protected grade(p: Person): string {
    return gradeInCount(this.i18n, p.grade);
  }

  protected setAddress(field: keyof AddressForm, text: string): void {
    this.address.update((a) => ({ ...a, [field]: text }));
  }

  protected setNumber(field: string, text: string): void {
    this.numbers.update((n) => ({ ...n, [field]: text }));
  }

  /** *Angaben für Berichte* (slice 6B.2; REQ-CUST-GOV-046; UJ-02.S83): the tick and the day she came, never guessed. */
  protected readonly reportFirstName = signal(false);
  protected readonly enteredOn = signal('');
  /** What the form was opened with: only what was changed here is sent, so a tick the coach set meanwhile stays. */
  private facts = { firstName: false, enteredOn: '' };
  protected readonly enteredProblem = computed(() => {
    const text = this.enteredOn().trim();
    // Who was admitted for a later day has it already.
    if (!text || text === this.facts.enteredOn) return false;
    const day = parseDate(text);
    const today = this.session.me()?.today;
    return !day || day.year < 1950 || (!!today && iso(day) > iso(today));
  });

  protected setStat(field: keyof StatsForm, text: string): void {
    this.stats.update((s) => ({ ...s, [field]: text }));
  }

  private changedFacts(): ReportFacts | undefined {
    const [firstName, day] = [this.reportFirstName(), this.enteredOn().trim()];
    const facts = ReportFacts.create();
    if (firstName !== this.facts.firstName) facts.firstName = firstName;
    if (day !== this.facts.enteredOn) {
      if (day) facts.enteredOn = parseDate(day);
      else facts.noEnteredOn = true;
    }
    return facts.firstName === undefined && !facts.enteredOn && !facts.noEnteredOn ? undefined : facts;
  }

  /** Saves a guardian's address and numbers. */
  private async saveContact(): Promise<void> {
    await this.api.updateGuardianContact({
      idempotencyKey: this.key,
      id: this.id,
      address: addressOf(this.address()),
      phones: phonesOf(this.numbers()),
    });
  }

  protected async save(): Promise<void> {
    if (this.saving()) return;
    this.tried.set(true);
    this.serverError.set(null);
    if (this.problems().length > 0) return;
    this.saving.set(true);
    try {
      if (this.guardian()) {
        await this.saveContact();
        await this.router.navigate(['/people', this.id], { replaceUrl: true });
        return;
      }
      const st = this.stats();
      await this.api.updateStudent({
        idempotencyKey: this.key,
        id: this.id,
        firstName: this.firstName().trim(),
        lastName: this.lastName().trim(),
        birthDate: this.birth().trim() ? parseDate(this.birth()) : undefined,
        email: this.email().trim(),
        locale: this.locale(),
        statistics: {
          sex: st.sex,
          nationality: st.nationality,
          firstLanguage: st.firstLanguage,
          ahvNumber: st.ahv.trim(),
          curriculumStatus: st.curriculum,
        },
        reportFacts: this.changedFacts(),
        mobile: this.mobile().trim() === this.mobileWas ? undefined : this.mobile().trim(),
      });
      await this.router.navigate(['/people', this.id], { replaceUrl: true });
    } catch (error) {
      console.warn('saving the person failed', error);
      if (
        error instanceof GrpcError &&
        error.code === GrpcStatus.FAILED_PRECONDITION &&
        error.message.startsWith('mail_domain:')
      ) {
        this.serverParams.set({ domain: error.message.slice('mail_domain:'.length) });
        this.serverError.set('people.error.mailDomain');
      } else {
        this.serverError.set('people.error.save');
      }
    } finally {
      this.saving.set(false);
    }
  }
}

const pad = (n: number) => String(n).padStart(2, '0');
const iso = (d: LocalDate) => `${d.year}-${pad(d.month)}-${pad(d.day)}`;

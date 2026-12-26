import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import { Address, Person, Phone, StudentStatistics } from '../../../gen/schulkern/core/v1/people';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { BackLink } from '../back-link';
import { SessionStore } from '../rpc/session.store';
import { CURRICULA, SEXES, addressLine, countryName, formatPhone, phoneKey } from './contact';
import { gradeInCount, numericDate } from './labels';
import { DocumentsSlot } from '../documents/documents-slot';
import { ChildDataSlot } from '../family-form/data-slot';
import { PermissionSlot } from '../permissions/permission-slot';
import { HealthSlot } from './health-slot';
import { CallLinks, CallSlot, Calls } from './calls';
import { ConferenceSlot } from './conference-slot';
import { ReportSlot } from './report-slot';
import { isGone } from './gone';
import { PeopleApi } from './people.api';
import { levelLine, nextLine } from './student-level';

/**
 * A student's page for a teacher, read-only (board PersonDetail, slice 2D.16, UJ-17.S78; PersonDetailPhone): the master
 * data, the class and coach, the parents with address, phone numbers and email, and the data for the statistics, in
 * cards in one column (phone first), with the way to her report. No action, no link to a parent's page, and nothing the server leaves out of her
 * answer (AHV number, external ID, corrections, account, rights).
 */
@Component({
  selector: 'sk-person-read-page',
  imports: [
    BackLink,
    Button,
    CallLinks,
    CallSlot,
    Chip,
    ChildDataSlot,
    PermissionSlot,
    DocumentsSlot,
    HealthSlot,
    ReportSlot,
    ConferenceSlot,
    Icon,
    LeaveQuestion,
    RouterLink,
  ],
  providers: [Calls, Leave],
  templateUrl: './person-read.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PersonReadPage {
  protected readonly formatPhone = formatPhone;
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  private readonly session = inject(SessionStore);
  private readonly leave = inject(Leave);
  /** The school has the epochs feature: the page leads to the student's report (slice 2G.2). */
  protected readonly epochs = computed(() => this.session.features().includes('epochs'));
  private readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });

  protected readonly person = signal<Person | null>(null);
  protected readonly missing = signal(false);

  protected readonly grade = computed(() => gradeInCount(this.i18n, this.person()?.grade ?? 0));
  protected readonly numericDate = numericDate;
  protected readonly birth = computed(() => numericDate(this.person()?.birthDate) || this.i18n.t('people.unknown'));
  protected readonly coach = computed(() => {
    const p = this.person();
    if (!p) return '';
    if (p.coachName === '') return this.i18n.t('people.person.noCoach');
    return p.coachIsClassTeacher
      ? this.i18n.t('people.person.coachIsClassTeacher', { name: p.coachName })
      : p.coachName;
  });
  protected readonly stats = computed(() => this.statRows(this.person()?.statistics));

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const id = this.id();
      const call = ++latest;
      untracked(() =>
        this.api.person(id).then(
          (person) => {
            if (call !== latest) return;
            this.person.set(person ?? null);
            this.missing.set(!person);
          },
          (error: unknown) => {
            console.warn('the person did not load', error);
            if (call !== latest) return;
            if (this.person()?.id === id && !isGone(error)) return;
            this.missing.set(true);
            this.person.set(null);
          },
        ),
      );
    });
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  /** Her level and how she has it (slice 2D.15). */
  protected levelText(): string {
    const level = this.person()?.level;
    return [levelLine(this.i18n, level), nextLine(this.i18n, level)].filter((x) => x !== '').join('. ');
  }

  /** *Angaben für die Statistik*: what every teacher reads; the nationality and the first language are not among them (REQ-CUST-GOV-074). */
  private statRows(st: StudentStatistics | undefined): { key: I18nKey; value: string; e2e: string }[] {
    const none = this.i18n.t('people.unknown');
    const sex = SEXES.find((x) => x.code === st?.sex);
    const curriculum = CURRICULA.find((x) => x.code === st?.curriculumStatus);
    return [
      { key: 'people.stats.sex', value: sex ? this.i18n.t(sex.key) : none, e2e: 'sex' },
      { key: 'people.stats.curriculum', value: curriculum ? this.i18n.t(curriculum.key) : none, e2e: 'curriculum' },
    ];
  }

  protected addressText(a: Address | undefined): string {
    return addressLine(a, (code) => countryName(code, this.i18n.locale()));
  }

  /** "Mobil", "Geschäft". */
  protected phoneKind(p: Phone): string {
    return this.i18n.t(phoneKey(p.kind));
  }

  protected phoneNumber(p: Phone): string {
    return formatPhone(p.number);
  }
}

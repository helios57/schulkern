import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import { GuardianLink, PersonKind, PersonRow, PersonStatus } from '../../../gen/schulkern/core/v1/people';
import { PickupPersonMatch, PickupRestriction, PickupRestrictionState } from '../../../gen/schulkern/core/v1/pickup';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { StepUpCancelled } from '../auth/step-up';
import { newestOf } from '../rpc/live-api';
import { injectOwnNavigation } from '../own-navigation';
import { I18n, I18nKey } from '../i18n/i18n';
import { checked, numericDate, parseDate, value } from '../people/labels';
import { PeopleApi } from '../people/people.api';
import { SessionStore } from '../rpc/session.store';
import { ROLE_KEYS } from '../shell/shell';
import { PickupApi } from './pickup.api';
import { restrictionDays } from './restriction-text';

/** The choice *Andere Person* in the select of the person. */
const OTHER = 'other';

/** The choice that none of the accounts with a similar name is the person. */
const NOBODY = 'nobody';

/** The open form: a new restriction, or a recorded one with the version it was opened with. */
interface Draft {
  readonly recorded: PickupRestriction | null;
}

/**
 * *Abholverbote* (board PickupRestrictions; slice 9B.2, UJ-10.S3, E50, E51): the decisions of the KESB or a court that somebody may not collect a
 * child. The school admin records, changes and ends them here, the one form for it; the secretary reads. There is no exception. A save that
 * somebody else overtook keeps what was typed.
 */
@Component({
  selector: 'sk-restrictions-page',
  imports: [Button, Chip, DateDots, Field, Icon, Input, PeopleSearch, RouterLink],
  templateUrl: './restrictions.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RestrictionsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PickupApi);
  private readonly people = inject(PeopleApi);
  /** Its own address, which never calls off a link she clicked meanwhile. */
  private readonly lead = injectOwnNavigation();
  private readonly session = inject(SessionStore);
  private readonly query = toSignal(inject(ActivatedRoute).queryParamMap.pipe(map((p) => p)), { requireSync: true });
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly search = new ListSearch();
  protected readonly nobody = NOBODY;
  protected readonly other = OTHER;
  protected readonly active = PickupRestrictionState.PICKUP_RESTRICTION_STATE_ACTIVE;
  protected readonly over = PickupRestrictionState.PICKUP_RESTRICTION_STATE_OVER;

  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly list = signal<readonly PickupRestriction[] | null>(null);
  protected readonly found = computed(() => this.search.find(this.list() ?? [], (r) => [r.studentName, r.personName]));
  /** Whom the search finds, and the one that is being ended with the reason typed so far. */
  protected readonly shown = computed(() => {
    const found = new Set(this.found());
    return (this.list() ?? []).filter((r) => found.has(r) || r.id === this.ending()?.id);
  });
  protected readonly failed = signal(false);
  protected readonly note = signal<I18nKey | null>(null);

  protected readonly draft = signal<Draft | null>(null);
  /** The restriction *Beenden* asks about. */
  protected readonly ending = signal<PickupRestriction | null>(null);
  protected readonly students = signal<readonly PersonRow[]>([]);
  protected readonly guardians = signal<readonly GuardianLink[]>([]);
  protected readonly student = signal('');
  protected readonly person = signal('');
  protected readonly name = signal('');
  /** The accounts with a similar name, and which of them the person is. */
  protected readonly matches = signal<readonly PickupPersonMatch[]>([]);
  protected readonly account = signal('');
  /** *Irrtümlich erfasst*, and why. */
  protected readonly mistaken = signal(false);
  protected readonly reason = signal('');
  protected readonly reference = signal('');
  protected readonly from = signal('');
  protected readonly until = signal('');
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly stale = signal(false);
  protected readonly error = signal<I18nKey | null>(null);

  protected readonly errors = computed(() => {
    const e: Partial<Record<'student' | 'person' | 'name' | 'match' | 'reference' | 'from' | 'until', I18nKey>> = {};
    if (!this.draft()) return e;
    if (!this.draft()!.recorded) {
      if (!this.student()) e.student = 'family.restriction.error.child';
      if (!this.person()) e.person = 'family.restriction.error.person';
      if (this.person() === OTHER && !this.name().trim()) e.name = 'family.restriction.error.name';
    }
    if (this.matches().length > 0 && !this.account()) e.match = 'family.restriction.error.match';
    if (!this.reference().trim()) e.reference = 'family.restriction.error.reference';
    const [from, until] = [parseDate(this.from()), parseDate(this.until())];
    if (!from) e.from = 'family.restriction.error.date';
    if (this.until().trim() && !until) e.until = 'family.restriction.error.date';
    else if (from && until && stamp(until) < stamp(from)) e.until = 'family.restriction.error.order';
    return e;
  });

  /** The problems as they stand next to their fields, once *Speichern* was clicked. */
  protected readonly problems = computed(() => {
    const e: ReturnType<typeof this.errors> = this.tried() ? this.errors() : {};
    const text = (key: I18nKey | undefined) => (key ? this.i18n.t(key) : undefined);
    return {
      student: text(e.student),
      person: text(e.person),
      name: text(e.name),
      match: text(e.match),
      reference: text(e.reference),
      from: text(e.from),
      until: text(e.until),
    };
  });

  /** Who the form is about, for the line that says what follows. */
  protected readonly who = computed(() => {
    const recorded = this.draft()?.recorded;
    if (recorded) return recorded.personName;
    if (this.person() === OTHER) return this.matches().find((m) => m.userId === this.account())?.name ?? '';
    return this.guardians().find((g) => g.guardianId === this.person())?.name ?? '';
  });

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
    // The guardians of the chosen child; a choice for the child before goes.
    let asked = 0;
    effect(() => {
      const id = this.student();
      const call = ++asked;
      untracked(() => {
        this.guardians.set([]);
        if (!id) return;
        this.people.person(id).then(
          (p) => {
            if (call !== asked) return;
            this.guardians.set(p?.guardians ?? []);
            if (this.person() !== OTHER && !p?.guardians.some((g) => g.guardianId === this.person()))
              this.person.set('');
          },
          (error: unknown) => {
            console.warn('the guardians did not load', error);
            if (call === asked) this.error.set('family.failed');
          },
        );
      });
    });
    // *Abholverbot erfassen* on the page of a child opens the form with her, and with the guardian it came from.
    const params = this.query();
    if (params.has('student') && this.admin()) this.open(params.get('student') ?? '', params.get('guardian') ?? '');
  }

  private readonly loads = newestOf();

  /** Reads the restrictions; an older answer never replaces a newer one. It returns what it read, undefined when that failed. */
  private async load(): Promise<readonly PickupRestriction[] | undefined> {
    const newest = this.loads();
    try {
      const list = await this.api.restrictions();
      if (!newest()) return list;
      this.list.set(list);
      this.failed.set(false);
      return list;
    } catch (error) {
      console.warn('the pickup restrictions did not load', error);
      if (newest()) this.failed.set(true);
      return undefined;
    }
  }

  protected days(r: PickupRestriction): string {
    return restrictionDays(this.i18n, r);
  }

  /** The save is over: the buttons work again at once, while the list is read. */
  private settled(saved: boolean): void {
    this.saving.set(false);
    if (saved) void this.load();
  }

  protected open(student = '', guardian = ''): void {
    this.reset();
    this.draft.set({ recorded: null });
    this.student.set(student);
    this.person.set(guardian);
    this.from.set(numericDate(this.session.me()?.today));
    if (this.students().length > 0) return;
    this.people
      .list({
        kind: PersonKind.PERSON_KIND_STUDENT,
        query: '',
        classId: '',
        siteId: '',
        status: PersonStatus.PERSON_STATUS_UNSPECIFIED,
        limit: 500,
      })
      .then(
        (answer) => this.students.set(answer.rows),
        (error: unknown) => {
          console.warn('the children did not load', error);
          this.error.set('family.failed');
        },
      );
  }

  protected edit(r: PickupRestriction): void {
    this.reset();
    this.draft.set({ recorded: r });
    this.matches.set(r.matches);
    this.reference.set(r.reference);
    this.from.set(numericDate(r.validFrom));
    this.until.set(numericDate(r.validUntil));
  }

  /** Another name is another person: whoever was proposed for the one before goes. */
  protected rename(name: string): void {
    this.name.set(name);
    this.matches.set([]);
    this.account.set('');
  }

  /** "Peter Muster (Lehrperson), Kinder: Lina Graf". */
  protected matchText(m: PickupPersonMatch): string {
    const roles = m.roles.map((r) => ROLE_KEYS[r]).flatMap((key) => (key ? [this.i18n.t(key)] : []));
    const name = roles.length > 0 ? `${m.name} (${roles.join(', ')})` : m.name;
    return m.children.length > 0
      ? this.i18n.t('family.restriction.match.children', { name, children: m.children.join(', ') })
      : name;
  }

  protected names(matches: readonly PickupPersonMatch[]): string {
    return matches.map((m) => this.matchText(m)).join('; ');
  }

  protected askEnd(r: PickupRestriction): void {
    this.reset();
    this.ending.set(r);
  }

  protected cancel(): void {
    this.reset();
    this.clearAddress();
  }

  private reset(): void {
    this.draft.set(null);
    this.ending.set(null);
    this.note.set(null);
    const chosen = [this.student, this.person, this.name, this.account, this.reason];
    for (const s of [...chosen, this.reference, this.from, this.until]) s.set('');
    this.matches.set([]);
    this.mistaken.set(false);
    this.tried.set(false);
    this.stale.set(false);
    this.error.set(null);
  }

  /** The address no longer opens the form when the page loads again. */
  private clearAddress(): void {
    if (this.query().has('student'))
      void this.lead(() => ({ commands: [], extras: { queryParams: {}, replaceUrl: true } }));
  }

  protected async save(): Promise<void> {
    const draft = this.draft();
    if (!draft || this.saving()) return;
    this.tried.set(true);
    this.error.set(null);
    if (Object.keys(this.errors()).length > 0) return;
    this.saving.set(true);
    try {
      const other = this.person() === OTHER;
      await this.api.save({
        restrictionId: draft.recorded?.id ?? '',
        studentId: draft.recorded ? '' : this.student(),
        guardianId: draft.recorded || other ? '' : this.person(),
        personName: !draft.recorded && other ? this.name().trim() : '',
        reference: this.reference().trim(),
        validFrom: parseDate(this.from()),
        validUntil: parseDate(this.until()),
        rowVersion: draft.recorded?.rowVersion ?? 0n,
        userId: this.account() === NOBODY ? '' : this.account() || (draft.recorded?.userId ?? ''),
        otherUserIds: this.account() === NOBODY ? this.matches().map((m) => m.userId) : [],
      });
      this.reset();
      this.clearAddress();
      this.note.set('family.restriction.saved');
      this.settled(true);
    } catch (error) {
      await this.refused(error);
      this.settled(false);
    }
  }

  protected async end(): Promise<void> {
    const r = this.ending();
    if (!r || this.saving()) return;
    this.error.set(null);
    if (this.mistaken() && !this.reason().trim()) {
      this.error.set('family.restriction.error.why');
      return;
    }
    this.saving.set(true);
    try {
      const mistaken = this.mistaken();
      await this.api.end(r, mistaken, mistaken ? this.reason().trim() : '');
      this.reset();
      this.note.set(mistaken ? 'family.restriction.ended.mistaken' : 'family.restriction.ended');
      this.settled(true);
    } catch (error) {
      await this.refused(error);
      this.settled(false);
    }
  }

  private async refused(error: unknown): Promise<void> {
    if (error instanceof StepUpCancelled) return; // nothing was written, the form keeps what was typed
    console.warn('the pickup restriction was not saved', error);
    if (error instanceof GrpcError && error.message === 'similar_person') {
      const recorded = this.draft()?.recorded;
      this.account.set('');
      try {
        const found = await this.api.similar(recorded?.personName ?? this.name().trim());
        this.matches.set(found.filter((m) => !recorded?.otherUserIds.includes(m.userId)));
      } catch {
        this.error.set('family.error.save');
      }
    } else if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) this.stale.set(true);
    else if (error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT && error.message === 'period')
      this.error.set('family.restriction.error.past');
    else this.error.set('family.error.save');
  }

  /** *Neuen Stand laden* after somebody else changed the restriction: only at this click what was typed goes. */
  protected async reload(): Promise<void> {
    const id = (this.draft()?.recorded ?? this.ending())?.id;
    const wasEnding = this.ending() !== null;
    const list = await this.load();
    if (!list) return;
    const now = list.find((r) => r.id === id);
    this.reset();
    if (!now || now.state === this.over) this.note.set('family.restriction.gone');
    else if (wasEnding) this.askEnd(now);
    else this.edit(now);
  }
}

const stamp = (d: { year: number; month: number; day: number }) => d.year * 10000 + d.month * 100 + d.day;

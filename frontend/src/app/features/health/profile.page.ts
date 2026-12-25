import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import type { MyChild } from '../../../gen/schulkern/core/v1/family';
import { Role } from '../../../gen/schulkern/core/v1/session';
import type { GetHealthProfileResponse } from '../../../gen/schulkern/health/v1/health';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { checked, gradeLabel, value, zurichDay } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Unsaved } from '../../core/unsaved';
import { SaveNote } from '../../core/settings/save-note';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { ContactsCard } from './contacts-card';
import { ALLERGENS, MAX_HINT, MAX_NOTE, allergenName, allergyText, refusedWith, studentLine } from './health';
import { Change, HealthApi } from './health.api';
import { DiagnosisCard } from './diagnosis-card';
import { ImportantFamily } from './important-family';

/** The readers that are a role: the school's own name of it stands there. */
const OWN_NAMES: Readonly<Partial<Record<string, I18nKey>>> = {
  office: 'shell.role.SECRETARY',
  admin: 'shell.role.SCHOOL_ADMIN',
};

/** A row of the form: an allergen group (0 while none is chosen) and whether a reaction is life-threatening. */
interface Row {
  allergen: number;
  lifeThreatening: boolean;
}

/** What somebody types, bound to the child and the version it was opened on: a live change never resets it. */
interface Draft {
  studentId: string;
  rowVersion: bigint;
  rows: Row[];
  hint: string;
  note: string;
}

/**
 * *Gesundheit und Notfall* of a child (boards HealthProfile, HealthProfilePhone; slice 6A.1; UJ-06.S1, S20, E5, E7): the consent, the
 * allergies, the emergency hint and the note, each with who reads it, the emergency contacts, and *Wer darf was lesen*. Without the
 * consent nothing is stored; revoking it says before what goes and what stays. Live.
 */
@Component({
  selector: 'sk-health-profile-page',
  imports: [
    Button,
    Chip,
    ContactsCard,
    Field,
    Icon,
    Input,
    RouterLink,
    SaveNote,
    BackLink,
    DiagnosisCard,
    ImportantFamily,
  ],
  templateUrl: './profile.page.html',
  host: { class: 'sk-page', '(window:beforeunload)': 'unload($event)' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class HealthProfilePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(HealthApi);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly day = zurichDay;
  protected readonly maxHint = MAX_HINT;
  protected readonly maxNote = MAX_NOTE;
  protected readonly allergens = ALLERGENS;

  protected readonly children = signal<readonly MyChild[]>([]);
  protected readonly none = signal(false);
  /** The child on the page; a student has only herself (""). */
  protected readonly studentId = signal(inject(ActivatedRoute).snapshot.queryParamMap.get('student') ?? '');
  protected readonly data = signal<GetHealthProfileResponse | null>(null);
  protected readonly failed = signal(false);
  private readonly again = signal(0);

  protected readonly draft = signal<Draft | null>(null);
  /** Something is typed in the form that is not saved. */
  private readonly typed = signal(false);
  private readonly contacts = viewChild(ContactsCard);
  private readonly important = viewChild(ImportantFamily);
  private readonly diagnosis = viewChild(DiagnosisCard);
  private readonly holding = inject(Unsaved);
  /** Answers whoever wants to go while something typed is not saved; undefined while nothing is asked. */
  protected readonly leaving = signal<((go: boolean) => void) | undefined>(undefined);
  protected readonly asking = signal(false);
  protected readonly busy = signal(false);
  /** What she typed is on its way to the server. */
  private readonly saving = signal(false);
  protected readonly saved = signal('');
  protected readonly unsaved = signal('');
  protected readonly stale = signal(false);
  /** Two rows name the same group: the server would refuse it. */
  protected readonly twice = signal(false);
  /** A row says that an allergy is life-threatening, and not which one. */
  protected readonly which = signal(false);
  protected readonly actionFailed = signal(false);
  /** The student was just asked for her consent. */
  protected readonly asked = signal(false);
  private key = '';

  protected readonly name = computed(() => this.data()?.student?.firstName ?? '');
  protected readonly line = computed(() => studentLine(this.i18n, this.data()?.student));
  protected readonly consentMeta = computed(() => {
    const d = this.data();
    if (!d?.consentAt) return this.i18n.t('health.consent.scope');
    return this.i18n.t(d.consentGiven ? 'health.consent.givenMeta' : 'health.consent.revokedMeta', {
      date: zurichDay(d.consentAt),
      name: d.consentByName,
    });
  });
  protected readonly guardian = computed(() => this.session.view() === Role.ROLE_GUARDIAN);
  /** Whether the child decides herself: a guardian reads from when, the student below that grade why she cannot change anything. */
  protected readonly decides = computed(() => {
    const d = this.data();
    if (!d) return '';
    const [name, grade] = [this.name(), gradeLabel(this.i18n, d.decidesFromGrade)];
    if (!d.canChange) return this.i18n.t('health.consent.notYet', { grade });
    if (d.revokedByStudent && this.session.view() === Role.ROLE_GUARDIAN)
      return d.studentReachable
        ? this.i18n.t('health.consent.hers', { name })
        : `${this.i18n.t('health.consent.hers', { name })} ${this.i18n.t('health.consent.noAccount', { name })}`;
    if (this.session.view() !== Role.ROLE_GUARDIAN) return '';
    return d.decidesAlone
      ? this.i18n.t('health.consent.alone', { name })
      : this.i18n.t('health.consent.later', { name, grade });
  });
  protected readonly allergies = computed(
    () =>
      this.data()?.allergies.map((a) => ({ text: allergyText(this.i18n, a), lifeThreatening: a.lifeThreatening })) ??
      [],
  );
  protected readonly severe = computed(() => this.data()?.allergies.some((a) => a.lifeThreatening) ?? false);
  /** A stored field does not open: nothing is shown as empty, and nothing may be written over it (UJ-06.E7). */
  protected readonly broken = computed(() =>
    [this.data()?.emergencyHint, this.data()?.parentsNote].some((x) => x?.unreadable && !x.givenUp),
  );
  /** The operator gave a stored field up: it never opens again, and the family enters it anew (UJ-06.E62). */
  protected readonly givenUp = computed(
    () => !!(this.data()?.emergencyHint?.givenUp || this.data()?.parentsNote?.givenUp),
  );
  protected readonly nothing = computed(() => {
    const d = this.data();
    return !d?.allergies.length && !d?.emergencyHint?.text && !d?.parentsNote?.text;
  });
  protected readonly dpo = computed(() => this.data()?.dpoNames.join(', ') || this.i18n.t('health.readers.nobody'));
  /** *Wer darf was lesen*, in the order of the board. */
  protected readonly readers = computed(() => {
    const name = this.name();
    return (
      [
        'parents',
        ...(this.children().find((c) => c.studentId === this.studentId())?.hasLogin === false ? [] : ['student']),
        'class',
        'substitute',
        'care',
        'duty',
        'trip',
        'office',
        'others',
        'admin',
        'rest',
      ] as const
    ).map((who) => ({
      who: this.i18n.t(OWN_NAMES[who] ?? (`health.readers.${who}` as 'health.readers.class'), { name }),
      what: this.i18n.t(`health.readers.${who}.what` as 'health.readers.class.what', { name }),
    }));
  });

  constructor() {
    inject(DestroyRef).onDestroy(this.holding.watch(() => this.mayLeave()));
    const host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
    const injector = inject(Injector);
    // The question stands at the top and she may be far below: it takes the focus, so she sees it.
    effect(() => {
      if (this.leaving())
        afterNextRender(() => host.querySelector<HTMLElement>('[data-e2e="health.leave.stay"]')?.focus(), { injector });
    });
    if (this.session.view() === Role.ROLE_GUARDIAN) {
      this.api.children().then(
        (list) => {
          this.children.set(list);
          this.none.set(list.length === 0);
          if (list.some((c) => c.studentId === this.studentId())) return;
          // The address named no child of hers: the page starts with the first one.
          this.studentId.set(list[0]?.studentId ?? '');
        },
        (error: unknown) => {
          console.warn('the children did not load', error);
          this.failed.set(true);
        },
      );
    }
    effect(() => {
      this.again();
      const id = this.studentId();
      const guardian = this.session.view() === Role.ROLE_GUARDIAN;
      // A guardian's child is known once her children are; an address with another child asks nothing.
      if (guardian && !this.children().some((c) => c.studentId === id)) return;
      untracked(() => void this.load(id));
    });
    // A live change is read again, but only one the page does not show yet: every load is an entry of the access log.
    this.seen = untracked(this.api.health);
    effect(() => {
      const [change, saving] = [this.api.health(), this.saving()];
      const id = untracked(() => this.data()?.student?.id ?? this.studentId());
      if (change && change !== this.seen) {
        this.seen = change;
        const concerns = !change.studentId || !id || change.studentId === id;
        // One that says no version (the consent, a gap in the stream) is read in any case.
        if (concerns && !(this.waiting && !this.waiting.rowVersion)) this.waiting = change;
      }
      // While the own save is on its way the change waits: its event may be here before its answer.
      if (saving || !this.waiting) return;
      const version = this.waiting.rowVersion;
      this.waiting = null;
      if (version && version <= (untracked(this.data)?.rowVersion ?? -1n)) return;
      if (untracked(this.guardian) && !untracked(this.children).some((c) => c.studentId === id)) return;
      untracked(() => void this.load(this.studentId()));
    });
  }

  private latest = 0;
  /** The consent was just given here: the form opens with the next state of the page. */
  private opening = false;
  /** The last change the page has looked at, and the one it still has to read. */
  private seen: Change | null = null;
  private waiting: Change | null = null;

  private async load(id: string): Promise<void> {
    const call = ++this.latest;
    try {
      const data = await this.api.profile(id);
      if (call !== this.latest) return;
      this.data.set(data);
      this.failed.set(false);
      if (!this.opening || !data.consentGiven) return;
      this.opening = false;
      if (this.nothing()) this.edit();
    } catch (error) {
      console.warn('the health profile did not load', error);
      if (call !== this.latest) return;
      this.data.set(null);
      this.failed.set(true);
    }
  }

  private dirty(): boolean {
    return (
      !this.holding.released &&
      (this.typed() || !!this.contacts()?.typed() || !!this.important()?.typed() || !!this.diagnosis()?.typed())
    );
  }

  /** Whether she may go: what she typed and did not save is asked for first (UJ-06.E64); a session that ended holds nobody. */
  mayLeave(): boolean | Promise<boolean> {
    if (!this.dirty()) return true;
    this.leaving()?.(false);
    return new Promise((resolve) =>
      this.leaving.set((go) => {
        this.leaving.set(undefined);
        if (go) this.drop();
        resolve(go);
      }),
    );
  }

  private drop(): void {
    this.draft.set(null);
    this.typed.set(false);
    this.contacts()?.close();
    this.important()?.close();
    this.diagnosis()?.close();
  }

  protected unload(event: BeforeUnloadEvent): void {
    if (this.dirty()) event.preventDefault();
  }

  protected retry(): void {
    this.again.update((n) => n + 1);
  }

  protected async choose(id: string): Promise<void> {
    if (id === this.studentId() || !(await this.mayLeave())) return;
    this.data.set(null);
    this.drop();
    this.asking.set(false);
    this.opening = false;
    this.visit++;
    this.latest++;
    this.waiting = null;
    this.busy.set(false);
    this.clearNotes();
    this.studentId.set(id);
    void this.router.navigate([], { queryParams: { student: id }, replaceUrl: true });
  }

  private clearNotes(): void {
    this.saved.set('');
    this.unsaved.set('');
    this.stale.set(false);
    this.twice.set(false);
    this.which.set(false);
    this.actionFailed.set(false);
    this.asked.set(false);
  }

  /** Counts the children that were chosen: an answer that comes after another one was chosen is about nobody on the page. */
  private visit = 0;

  /** Runs a command for the child on the page; what follows it runs only while she still is. */
  private async run(
    command: (id: string) => Promise<void>,
    then: (id: string, error?: unknown) => Promise<void> | void,
  ) {
    const [id, visit] = [this.data()?.student?.id, this.visit];
    if (!id || this.busy()) return;
    this.clearNotes();
    this.busy.set(true);
    let failure: unknown;
    try {
      await command(id);
    } catch (error) {
      console.warn('the consent did not change', error);
      failure = error;
    }
    if (visit !== this.visit) return;
    await then(id, failure);
    if (visit === this.visit) this.busy.set(false);
  }

  protected give(): Promise<void> {
    return this.run(
      (id) => this.api.give(crypto.randomUUID(), id),
      (id, error) => {
        // The other parent gave it at the same moment: the page shows it.
        this.actionFailed.set(!!error && !refusedWith(error, GrpcStatus.FAILED_PRECONDITION));
        // The live event of the consent may load the page first: whichever answer comes, an empty form opens with it.
        this.opening = true;
        return this.load(id);
      },
    );
  }

  /** Asks the student for the consent she revoked herself; a repeated click within a day asks nobody twice. */
  protected askForConsent(): Promise<void> {
    return this.run(
      (id) => this.api.askForConsent(crypto.randomUUID(), id),
      (id, error) => {
        this.asked.set(!error);
        this.actionFailed.set(!!error && !refusedWith(error, GrpcStatus.FAILED_PRECONDITION));
        return error ? this.load(id) : undefined;
      },
    );
  }

  protected async ask(): Promise<void> {
    if (!(await this.mayLeave())) return;
    this.clearNotes();
    this.draft.set(null);
    this.asking.set(true);
  }

  protected revoke(): Promise<void> {
    return this.run(
      (id) => this.api.revoke(crypto.randomUUID(), id),
      (id, error) => {
        const gone = !error || refusedWith(error, GrpcStatus.FAILED_PRECONDITION, 'not_given');
        if (gone) this.asking.set(false);
        else this.actionFailed.set(true);
        return this.load(id);
      },
    );
  }

  /** Opens the form on what the page shows. */
  protected edit(): void {
    const d = this.data();
    if (!d?.student) return;
    this.clearNotes();
    this.asking.set(false);
    this.key = crypto.randomUUID();
    this.draft.set({
      studentId: d.student.id,
      rowVersion: d.rowVersion,
      rows: d.allergies.map((a) => ({ allergen: a.allergen, lifeThreatening: a.lifeThreatening })),
      hint: d.emergencyHint?.text ?? '',
      note: d.parentsNote?.text ?? '',
    });
    if (!d.allergies.length) this.addRow();
    this.typed.set(false);
  }

  protected close(): void {
    this.draft.set(null);
    this.typed.set(false);
    this.clearNotes();
  }

  protected set(change: Partial<Draft>): void {
    this.twice.set(false);
    this.which.set(false);
    this.typed.set(true);
    // The same content sent again keeps its key; other content is another command.
    this.key = crypto.randomUUID();
    this.draft.update((d) => (d ? { ...d, ...change } : d));
  }

  protected setRow(index: number, change: Partial<Row>): void {
    this.set({ rows: this.draft()!.rows.map((r, i) => (i === index ? { ...r, ...change } : r)) });
  }

  protected addRow(): void {
    this.set({ rows: [...this.draft()!.rows, { allergen: 0, lifeThreatening: false }] });
  }

  protected removeRow(index: number): void {
    this.set({ rows: this.draft()!.rows.filter((_, i) => i !== index) });
  }

  protected allergen(id: number): string {
    return allergenName(this.i18n, id);
  }

  protected removeLabel(row: Row): string {
    return row.allergen
      ? this.i18n.t('health.form.remove', { name: this.allergen(row.allergen) })
      : this.i18n.t('health.form.removeEmpty');
  }

  /** Somebody else saved meanwhile: the form opens again on what applies now, at her click only. */
  protected async reload(): Promise<void> {
    const visit = this.visit;
    await this.load(this.studentId());
    if (visit !== this.visit) return;
    if (this.data()?.consentGiven && !this.broken()) this.edit();
    else this.close();
  }

  protected async save(): Promise<void> {
    const d = this.draft();
    if (!d || this.busy()) return;
    this.clearNotes();
    if (d.rows.some((r) => r.lifeThreatening && !r.allergen)) {
      this.which.set(true);
      return;
    }
    const allergies = d.rows.filter((r) => r.allergen > 0);
    if (new Set(allergies.map((a) => a.allergen)).size !== allergies.length) {
      this.twice.set(true);
      return;
    }
    this.busy.set(true);
    this.saving.set(true);
    const visit = this.visit;
    try {
      const answer = await this.api.save({
        idempotencyKey: this.key,
        studentId: d.studentId,
        rowVersion: d.rowVersion,
        allergies,
        emergencyHint: d.hint,
        parentsNote: d.note,
      });
      if (visit !== this.visit) return;
      // What was typed is what is stored: nothing is read again for it.
      this.data.update((held) =>
        held?.student?.id === d.studentId
          ? {
              ...held,
              rowVersion: answer.rowVersion,
              allergies: [...allergies].sort((a, b) => a.allergen - b.allergen),
              emergencyHint: { text: d.hint.trim(), unreadable: false, givenUp: false },
              parentsNote: { text: d.note.trim(), unreadable: false, givenUp: false },
            }
          : held,
      );
      this.draft.set(null);
      this.typed.set(false);
      this.saved.set(
        this.i18n.t('health.saved', { time: answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '' }),
      );
    } catch (error) {
      console.warn('the health data was not saved', error);
      if (visit !== this.visit) return;
      this.stale.set(refusedWith(error, GrpcStatus.ABORTED));
      if (this.stale()) this.unsaved.set(this.i18n.t('health.stale'));
      else if (refusedWith(error, GrpcStatus.FAILED_PRECONDITION, 'no_consent'))
        this.unsaved.set(this.i18n.t('health.noConsent.gone'));
      else this.unsaved.set(this.i18n.t('health.saveFailed'));
    } finally {
      this.saving.set(false);
      if (visit === this.visit) this.busy.set(false);
    }
  }
}

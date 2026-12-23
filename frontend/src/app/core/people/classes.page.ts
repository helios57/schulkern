import { ChangeDetectionStrategy, Component, Type, computed, effect, inject, signal, untracked } from '@angular/core';
import { NgComponentOutlet } from '@angular/common';
import { ActivatedRoute, RouterLink } from '@angular/router';
import {
  ClassSummary,
  CoachDeputy,
  CoachSummary,
  Coachee,
  GetCoachingResponse,
} from '../../../gen/schulkern/core/v1/people';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { Chip } from '../../ui/chip';
import { EffectLine } from '../../ui/effect-line';
import { DateDots } from '../../ui/date-input';
import { Icon } from '../../ui/icon';
import { PeopleTabs } from '../lists/people-tabs';
import { I18n, I18nKey } from '../i18n/i18n';
import { gradeNames, gradeText, numericDate, parseDate, value, zurichDateTime } from './labels';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../rpc/session.store';
import { CoachSetting } from './coach-setting';
import { PeopleApi } from './people.api';
import { deputyDays, deputyOn } from './deputy-days';

/** The longest message a change carries (MoveCoachees, 200 characters). */
export const MAX_MESSAGE = 200;

/** The outcome line under the form: a confirmation or what to do first. */
interface Outcome {
  ok: boolean;
  text: string;
}

/** The form of a coach's deputy (slice 2D.19): a new one (id '') or the one being changed; the days as typed. */
interface DeputyForm {
  id: string;
  deputy: string;
  first: string;
  last: string;
}

/**
 * Klassen und Coaches (board Classes, slice 1A.8; UJ-17.S17, S18, E8): the classes of the year with
 * grades, class teacher and size, one card per coach with the number of coachees, and the chosen
 * coach's coachees, which the office moves to another coach. Before anyone saves, the effect line
 * names who will be told; the optional message goes with the notices. From two sites on the page
 * filters by site (REQ-CUST-GOV-024). It loads again when the people change (live).
 */
@Component({
  selector: 'sk-classes-page',
  imports: [DateDots, NgComponentOutlet, RouterLink, Button, Card, Chip, CoachSetting, EffectLine, Icon, PeopleTabs],
  templateUrl: './classes.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ClassesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  private readonly session = inject(SessionStore);
  /** Only the school admin edits the classes (slice 1D.17). */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly value = value;
  protected readonly maxMessage = MAX_MESSAGE;

  /**
   * *Andere Stufe freischalten* of a class (slice 2D.18), a part of the feature epochs: the panel is loaded only when the
   * feature is on (ADR-24), and the class it is open for is named here.
   */
  protected readonly unlockPanel = signal<Type<unknown> | null>(null);
  protected readonly unlockFor = signal<ClassSummary | null>(null);
  protected readonly unlockList = computed(() => {
    const c = this.unlockFor();
    return c ? [c] : [];
  });
  protected readonly unlockOn = computed(() => this.unlockPanel() !== null);
  /** The inputs of the panel: the class's students, all ticked, and how to leave. */
  protected readonly unlockInputs = computed(() => {
    const c = this.unlockFor();
    return {
      students: (this.data()?.coachees ?? [])
        .filter((s) => c !== null && s.className === c.name)
        .map((s) => ({ id: s.studentId, name: `${s.firstName} ${s.lastName}` })),
      selectable: true,
      subject: c?.name ?? '',
      close: () => this.unlockFor.set(null),
    };
  });

  protected readonly data = signal<GetCoachingResponse | null>(null);
  protected readonly failed = signal(false);
  /**
   * A school without class teachers never sees the term: the column and the sentences about it appear with the first one
   * (REQ-CUST-GOV-029). The list of one site cannot tell that the school has none, only that it has one.
   */
  protected readonly hasClassTeacher = signal(false);
  protected readonly siteId = signal('');
  /** The chosen coach ('' until the list has loaded: then the one of the address, else the first). */
  protected readonly coachId = signal('');
  protected readonly picked = signal<ReadonlySet<string>>(new Set());
  protected readonly target = signal('');
  protected readonly message = signal('');
  protected readonly moving = signal(false);
  protected readonly outcome = signal<Outcome | null>(null);

  /** *Stellvertretung eintragen* and *Ändern* (slice 2D.19): the open form, its error next to the fields, the line after a save. */
  protected readonly deputyForm = signal<DeputyForm | null>(null);
  protected readonly deputyError = signal('');
  protected readonly deputyBusy = signal(false);
  protected readonly deputyDone = signal('');
  /** The deputy whose *Entfernen* waits for the confirmation. */
  protected readonly removing = signal('');
  /** Who can stand in for the chosen coach: the other teachers whose account is not locked. */
  protected readonly candidates = computed(() =>
    (this.data()?.coaches ?? []).filter((c) => c.canDeputize && c.userId !== this.coachId()),
  );

  /** Who can get the coachees: whoever can be a coach by the setting of the school. */
  protected readonly targets = computed(() => (this.data()?.coaches ?? []).filter((c) => c.mayCoach));

  protected readonly coach = computed(() => this.data()?.coaches.find((c) => c.userId === this.coachId()));
  protected readonly coachees = computed(() =>
    (this.data()?.coachees ?? []).filter((c) => c.coachUserId === this.coachId()),
  );
  /** The chosen coachees that are still the coach's (a reload may have moved some). */
  protected readonly chosen = computed(() => this.coachees().filter((c) => this.picked().has(c.studentId)));
  protected readonly allPicked = computed(
    () => this.coachees().length > 0 && this.chosen().length === this.coachees().length,
  );
  /** "5 Klassen · 6 Lehrpersonen · 55 Schülerinnen und Schüler" (of the site, when one is chosen). */
  protected readonly counts = computed(() => {
    const d = this.data();
    if (!d) return '';
    const n = (count: number, one: I18nKey, other: I18nKey) => this.i18n.t(count === 1 ? one : other, { n: count });
    return [
      n(d.classes.length, 'people.classes.n.classes.one', 'people.classes.n.classes.other'),
      n(d.coaches.length, 'people.classes.n.teachers.one', 'people.classes.n.teachers.other'),
      n(d.students, 'people.classes.n.students.one', 'people.classes.n.students.other'),
    ].join(' · ');
  });
  /**
   * Who will be told, before anyone saves (PROFILES §3, *A student's coach changed*): the coach's deputy of today by name too,
   * unless she is the new coach herself.
   */
  protected readonly tellLine = computed(() => {
    const names = this.chosen()
      .map((c) => c.firstName)
      .join(', ');
    const deputy = deputyOn(this.coach()?.deputies, this.session.me()?.today);
    if (deputy && deputy.userId !== this.target()) {
      return names
        ? this.i18n.t('people.classes.tellDeputy', { names, deputy: deputy.name })
        : this.i18n.t('people.classes.tellNoneDeputy', { deputy: deputy.name });
    }
    return names ? this.i18n.t('people.classes.tell', { names }) : this.i18n.t('people.classes.tellNone');
  });

  constructor() {
    if (this.session.features().includes('epochs')) {
      void import('../../features/epochs/plan/grid-unlock-several').then((m) =>
        this.unlockPanel.set(m.GridUnlockSeveralPanel),
      );
    }
    const params = inject(ActivatedRoute).snapshot.queryParamMap;
    const wanted = params.get('coach') ?? '';
    const student = params.get('student') ?? '';
    let latest = 0;
    let first = true;
    effect(() => {
      this.api.changes();
      const site = this.siteId();
      const call = ++latest;
      untracked(() =>
        this.api.coaching(site).then(
          (answer) => {
            if (call !== latest) return;
            this.data.set(answer);
            const shown = answer.classes.some((c) => !!c.classTeacherName);
            if (shown || site === '') this.hasClassTeacher.set(shown);
            this.failed.set(false);
            if (first) {
              first = false;
              const start = answer.coaches.find((c) => c.userId === wanted) ?? answer.coaches[0];
              this.coachId.set(start?.userId ?? '');
              if (answer.coachees.some((c) => c.studentId === student && c.coachUserId === start?.userId))
                this.picked.set(new Set([student]));
            } else if (!answer.coaches.some((c) => c.userId === this.coachId())) {
              this.coachId.set(answer.coaches[0]?.userId ?? '');
              this.message.set('');
            }
          },
          (error: unknown) => {
            console.warn('the class list did not load', error);
            if (call === latest) this.failed.set(true);
          },
        ),
      );
    });
  }

  /**
   * "OS 7 und OS 8", "1 · Kindergarten bis 3 · 1. Klasse": the grades of a class as the school reads them,
   * the label only, with the number where two shown grades share a label (REQ-CUST-GOV-028).
   */
  protected grades(c: ClassSummary): string {
    const texts = gradeNames(this.i18n, c.grades);
    if (texts.length === 0) return this.i18n.t('people.none');
    if (texts.length === 1) return texts[0]!;
    const key = texts.length === 2 ? 'people.classes.gradesAnd' : 'people.classes.gradesTo';
    return this.i18n.t(key, { first: texts[0]!, last: texts[texts.length - 1]! });
  }

  /** "Kindergarten, Unterstufe": the levels of a class's students; "Ohne Stufe" for grades no level holds. */
  protected levels(c: ClassSummary): string {
    return (
      c.levels.map((name) => name || this.i18n.t('people.classes.noLevel')).join(', ') || this.i18n.t('people.none')
    );
  }

  protected initials(c: CoachSummary): string {
    return c.name
      .split(' ')
      .map((w) => w[0] ?? '')
      .join('');
  }

  protected coachSub(c: CoachSummary): string {
    return c.classTeacherOf.length > 0
      ? this.i18n.t('people.classes.classTeacherOf', { classes: c.classTeacherOf.join(', ') })
      : this.i18n.t('people.classes.noClass');
  }

  protected countText(n: number): string {
    return this.i18n.t(n === 1 ? 'people.classes.coachees.one' : 'people.classes.coachees.other', { n });
  }

  protected coacheeSub(c: Coachee): string {
    const grade = gradeText(c.grade);
    return this.i18n.t('people.classes.coacheeSub', {
      grade: this.i18n.t(grade.key, grade.params),
      class: c.className,
    });
  }

  protected when(at: Date | undefined): string {
    return zurichDateTime(at);
  }

  protected pickCoach(c: CoachSummary): void {
    this.coachId.set(c.userId);
    this.picked.set(new Set());
    // The message was for the families of the coach before.
    this.message.set('');
    this.outcome.set(null);
    this.closeDeputy();
    this.deputyDone.set('');
  }

  /** "Stellvertretung: Petra Lang · 02.11.–13.11.2026". */
  protected deputyLine(d: CoachDeputy): string {
    const { from, to } = deputyDays(d.firstDay, d.lastDay);
    return this.i18n.t('people.classes.deputy.line', { name: d.name, from, to });
  }

  /** Opens the form: empty for a new deputy, filled for *Ändern*. */
  protected openDeputy(d?: CoachDeputy): void {
    this.deputyForm.set(
      d
        ? { id: d.id, deputy: d.userId, first: numericDate(d.firstDay), last: numericDate(d.lastDay) }
        : { id: '', deputy: '', first: '', last: '' },
    );
    this.deputyError.set('');
    this.deputyDone.set('');
    this.removing.set('');
  }

  protected closeDeputy(): void {
    this.deputyForm.set(null);
    this.deputyError.set('');
    this.removing.set('');
  }

  protected editDeputy(field: 'deputy' | 'first' | 'last', text: string): void {
    const f = this.deputyForm();
    if (f) this.deputyForm.set({ ...f, [field]: text });
    this.deputyError.set('');
  }

  /** Saves the form; a refusal shows next to the fields (UJ-17.E59). */
  protected async saveDeputy(): Promise<void> {
    const f = this.deputyForm();
    const coach = this.coach();
    if (!f || !coach || this.deputyBusy()) return;
    const first = parseDate(f.first);
    const last = parseDate(f.last);
    if (!f.deputy || !first || !last) return this.deputyError.set(this.i18n.t('people.classes.deputy.error.missing'));
    const order = (d: LocalDate) => d.year * 10000 + d.month * 100 + d.day;
    if (order(last) < order(first)) return this.deputyError.set(this.i18n.t('people.classes.deputy.error.order'));
    this.deputyBusy.set(true);
    try {
      await this.api.setCoachDeputy(f.id, coach.userId, f.deputy, first, last);
      this.closeDeputy();
      this.deputyDone.set(this.i18n.t('people.classes.deputy.saved'));
      this.api.changes.update((n) => n + 1);
    } catch (error) {
      this.deputyError.set(this.deputyRefusal((error as { message?: string }).message ?? '', coach));
    } finally {
      this.deputyBusy.set(false);
    }
  }

  /** The text of a refusal of SetCoachDeputy. */
  private deputyRefusal(message: string, coach: CoachSummary): string {
    if (message.startsWith('deputy_overlap')) {
      // deputy_overlap:<id>|<name>|<first day>|<last day>
      const [, name, first, last] = message.slice('deputy_overlap:'.length).split('|');
      const day = (text = '') => {
        const [year, month, d] = text.split('-').map(Number);
        return year && month && d ? { year, month, day: d } : undefined;
      };
      const firstDay = day(first);
      const lastDay = day(last);
      if (name && firstDay && lastDay) {
        const { from, to } = deputyDays(firstDay, lastDay);
        return this.i18n.t('people.classes.deputy.error.overlap', { coach: coach.name, from, to, name });
      }
      return this.i18n.t('people.classes.deputy.error.overlapAny', { coach: coach.name });
    }
    if (message.includes('period')) return this.i18n.t('people.classes.deputy.error.past');
    if (message.includes('deputy_invalid')) return this.i18n.t('people.classes.deputy.error.invalid');
    if (message.includes('teacher_locked')) return this.i18n.t('people.classes.deputy.error.locked');
    console.warn('the deputy was not saved', message);
    return this.i18n.t('people.classes.deputy.error.failed');
  }

  /** *Entfernen*, after the confirmation. */
  protected async removeDeputy(d: CoachDeputy): Promise<void> {
    if (this.deputyBusy()) return;
    this.deputyBusy.set(true);
    try {
      await this.api.removeCoachDeputy(d.id);
      this.removing.set('');
      this.deputyDone.set(this.i18n.t('people.classes.deputy.removed'));
      this.api.changes.update((n) => n + 1);
    } catch (error) {
      console.warn('the deputy was not removed', error);
      this.deputyDone.set(this.i18n.t('people.classes.deputy.error.failed'));
    } finally {
      this.deputyBusy.set(false);
    }
  }

  protected chooseSite(site: string): void {
    this.siteId.set(site);
    this.picked.set(new Set());
    this.outcome.set(null);
  }

  protected toggle(c: Coachee): void {
    const next = new Set(this.picked());
    if (next.has(c.studentId)) next.delete(c.studentId);
    else next.add(c.studentId);
    this.picked.set(next);
    this.outcome.set(null);
  }

  protected toggleAll(): void {
    this.picked.set(this.allPicked() ? new Set() : new Set(this.coachees().map((c) => c.studentId)));
    this.outcome.set(null);
  }

  protected chooseTarget(id: string): void {
    this.target.set(id);
    this.outcome.set(null);
  }

  /** Verschieben: refused here with what to do first (UJ-17.E8), else saved and confirmed. */
  protected async move(): Promise<void> {
    if (this.moving()) return;
    const chosen = this.chosen();
    const target = this.data()?.coaches.find((c) => c.userId === this.target());
    const from = this.coach();
    if (chosen.length === 0) return this.refuse(this.i18n.t('people.classes.error.none'));
    if (!target) return this.refuse(this.i18n.t('people.classes.error.noTarget'));
    if (target.userId === from?.userId)
      return this.refuse(this.i18n.t('people.classes.error.same', { name: target.name }));
    this.moving.set(true);
    this.outcome.set(null);
    try {
      const moved = await this.api.moveCoachees(
        chosen.map((c) => c.studentId),
        target.userId,
        this.message().trim(),
      );
      this.picked.set(new Set());
      this.message.set('');
      this.outcome.set({
        ok: true,
        text: this.i18n.t(moved === 1 ? 'people.classes.moved.one' : 'people.classes.moved.other', {
          n: moved,
          name: target.name,
        }),
      });
      this.api.changes.update((n) => n + 1);
    } catch (error) {
      const message = (error as { message?: string }).message ?? '';
      if (message.includes('same_coach')) this.refuse(this.i18n.t('people.classes.error.same', { name: target.name }));
      else {
        console.warn('the coachees were not moved', error);
        this.refuse(this.i18n.t('people.classes.error.failed'));
      }
    } finally {
      this.moving.set(false);
    }
  }

  private refuse(text: string): void {
    this.outcome.set({ ok: false, text });
  }
}

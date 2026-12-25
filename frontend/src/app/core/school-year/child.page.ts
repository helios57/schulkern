import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ListYearStudentsResponse, YearChoice } from '../../../gen/schulkern/core/v1/school_year';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { I18n } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { injectOwnNavigation } from '../own-navigation';
import { gradeLabel, gradePick, value, zurichDateTime } from '../people/labels';
import { ChildDraft, NONE, PROPOSAL, choiceOf, draftOf, emptyChoice, gradesFor, marks } from './children';
import { SchoolYearApi } from './school-year.api';

const same = (a: ChildDraft, b: ChildDraft) => JSON.stringify(a) === JSON.stringify(b);

/**
 * One child in a school year in preparation (board YearStudents, slice 11A.2b; UJ-07.S6, S20): whether she stays, her grade, level, class and coach.
 * Each field follows the proposal until somebody sets it by hand, and goes back to it. When somebody else saves her meanwhile, what was typed stays
 * and nothing is saved. Nobody is told.
 */
@Component({
  selector: 'sk-year-child-page',
  imports: [RouterLink, BackLink, LeaveQuestion, Button, Chip, Field, Input, Icon],
  providers: [Leave],
  templateUrl: './child.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearChildPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchoolYearApi);
  private readonly leave = inject(Leave);
  private readonly lead = injectOwnNavigation();
  private readonly id = inject(ActivatedRoute).snapshot.paramMap.get('id') ?? '';
  protected readonly value = value;
  protected readonly marks = marks;
  protected readonly none = NONE;
  protected readonly proposal = PROPOSAL;

  protected readonly data = signal<ListYearStudentsResponse | null>(null);
  protected readonly child = computed(() => this.data()?.students[0] ?? null);
  /** What the form was opened with (and its version), and what it says now. */
  private readonly opened = signal<ChildDraft | null>(null);
  private version = 0n;
  protected readonly draft = signal<ChildDraft | null>(null);
  protected readonly dirty = computed(() => {
    const [a, b] = [this.opened(), this.draft()];
    return !!a && !!b && !same(a, b);
  });
  /** The proposal of a field follows the ones before it: after a change it is worked out when she is saved. */
  protected readonly gradeKept = computed(
    () => this.opened()?.stays === this.draft()?.stays && this.opened()?.grade === this.draft()?.grade,
  );
  protected readonly classKept = computed(() => this.gradeKept() && this.opened()?.classId === this.draft()?.classId);

  protected readonly missing = signal(false);
  protected readonly failed = signal(false);
  /** Somebody else saved her while the form was open. */
  protected readonly stale = signal(false);
  protected readonly saving = signal(false);
  protected readonly problem = signal('');

  protected readonly name = computed(() => {
    const c = this.child();
    return c ? `${c.firstName} ${c.lastName}` : '';
  });
  protected readonly today = computed(() => {
    const t = this.child()?.today;
    if (!t) return this.i18n.t('schoolyear.child.entering');
    const coach = t.coachName && this.i18n.t('schoolyear.child.coach', { name: t.coachName });
    return this.i18n.t('schoolyear.child.today', {
      place: [gradeLabel(this.i18n, t.grade), t.className, coach].filter(Boolean).join(', '),
    });
  });
  /** Who becomes the guardian of a child who enters, once she is enrolled. */
  protected readonly guardian = computed(() => {
    const c = this.child();
    return c?.guardianName
      ? this.i18n.t('schoolyear.child.guardian', { name: c.guardianName, email: c.guardianEmail })
      : '';
  });
  protected readonly by = computed(() => {
    const c = this.child();
    return c?.setByName && c.setAt
      ? this.i18n.t('schoolyear.child.by', { name: c.setByName, at: zurichDateTime(c.setAt) })
      : '';
  });
  protected readonly grades = computed(() => {
    const c = this.child();
    if (!c) return [];
    const from = c.today?.grade;
    return gradesFor(c).map((g) => {
      const grade = gradePick(this.i18n, g);
      if (g === from) return { g, label: this.i18n.t('schoolyear.grade.repeats', { grade }) };
      if (from !== undefined && g === from + 2) return { g, label: this.i18n.t('schoolyear.grade.skips', { grade }) };
      return { g, label: grade };
    });
  });
  protected readonly gradeProposal = computed(() => {
    const p = this.child()?.proposal;
    return this.named(p ? gradePick(this.i18n, p.grade) : '');
  });

  /** Asks before something typed is lost. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch({ dirty: () => this.dirty(), discard: () => this.opened.set(null) }));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** "Vorschlag: 3./4. Klasse", or that it is worked out when she is saved. */
  protected named(name: string, known = true): string {
    if (!known) return this.i18n.t('schoolyear.proposal.later');
    return this.i18n.t('schoolyear.proposal.named', { name: name || this.i18n.t('schoolyear.group.open') });
  }

  /** Whether the field stands by hand, below it. */
  protected hand(v: string): string {
    return this.i18n.t(v === PROPOSAL ? 'schoolyear.field.proposal' : 'schoolyear.field.hand');
  }

  protected set(patch: Partial<ChildDraft>): void {
    this.draft.update((d) => (d ? { ...d, ...patch } : d));
  }

  protected async save(): Promise<void> {
    const [c, d] = [this.child(), this.draft()];
    if (c && d && this.dirty() && !this.stale()) await this.write(choiceOf(d, c), true);
  }

  /** The current year changed: what stands by hand stays, and the change is seen. */
  protected async keep(): Promise<void> {
    if (!(await this.leave.mayLeave())) return;
    const c = this.child();
    if (c) await this.write(choiceOf(draftOf(c), c), false);
  }

  protected async follow(): Promise<void> {
    if (!(await this.leave.mayLeave())) return;
    await this.write(emptyChoice(), false);
  }

  private async write(choice: YearChoice, leave: boolean): Promise<void> {
    if (this.saving()) return;
    const c = this.child()!;
    this.saving.set(true);
    this.problem.set('');
    try {
      const [saved] = await this.api.save(this.data()!.yearId, [
        { studentId: c.studentId, version: this.version, choice },
      ]);
      this.api.undo.set({
        text: this.i18n.t('schoolyear.child.saved', { name: this.name() }),
        saves: [{ studentId: c.studentId, version: saved?.version ?? 0n, choice: choiceOf(draftOf(c), c) }],
      });
      this.opened.set(null);
      if (leave) await this.lead(() => ({ commands: ['/school-year/children'], extras: { replaceUrl: true } }));
      else await this.load();
    } catch (error) {
      console.warn('the child was not saved', error);
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) {
        this.stale.set(true);
        await this.load();
      } else {
        this.problem.set(this.i18n.t('schoolyear.notSaved'));
        if (!this.opened()) await this.load(); // what was typed is gone, and she said so
      }
    } finally {
      this.saving.set(false);
    }
  }

  /** The new state replaces what was typed. */
  protected async reload(): Promise<void> {
    this.opened.set(null);
    this.stale.set(false);
    await this.load();
  }

  private last = 0;
  private async load(): Promise<void> {
    const mine = ++this.last;
    try {
      const data = await this.api.students(this.id);
      if (mine !== this.last) return; // a newer answer is on its way
      const now = data.students[0]!;
      this.data.set(data);
      this.missing.set(false);
      this.failed.set(false);
      // What somebody else saved never replaces what is being typed: the form says so, and saving waits.
      if (this.dirty() || this.stale()) {
        if (now.version !== this.version) this.stale.set(true);
        return;
      }
      this.version = now.version;
      this.opened.set(draftOf(now));
      this.draft.set(draftOf(now));
    } catch (error) {
      if (mine !== this.last) return;
      if (error instanceof GrpcError && error.code === GrpcStatus.NOT_FOUND) this.missing.set(true);
      else {
        console.warn('the child did not load', error);
        this.failed.set(true);
      }
    }
  }
}

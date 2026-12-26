import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  ListYearStudentsResponse,
  YearOpenPoint,
  YearStudent,
  YearStudentSave,
} from '../../../gen/schulkern/core/v1/school_year';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { checked, gradeLabel, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import {
  KEEP,
  NONE,
  SHOWS,
  Show,
  Step,
  choiceOf,
  draftOf,
  filtered,
  inYear,
  kids,
  marks,
  searched,
  stepped,
} from './children';
import { openTitle } from './open-points';
import { SchoolYearApi } from './school-year.api';

const SHOW_KEYS: Record<Show, I18nKey> = {
  all: 'schoolyear.show.all',
  noClass: 'schoolyear.show.noClass',
  noCoach: 'schoolyear.show.noCoach',
  hand: 'schoolyear.show.hand',
  changed: 'schoolyear.show.changed',
  enters: 'schoolyear.show.enters',
  goes: 'schoolyear.show.goes',
  repeats: 'schoolyear.show.repeats',
  goUp: 'schoolyear.show.goUp',
  level: 'schoolyear.show.level',
};

const untouched = (): Step => ({ classId: KEEP, coach: KEEP, stays: 'keep' });

/**
 * *Kinder* of a school year in preparation (board YearStudents, slice 11A.2b; UJ-07.S20, S21): search and filters, what stands by hand, and one step
 * for many ticked children, which goes back with one click as long as nobody else changed one of them.
 */
@Component({
  selector: 'sk-year-children-page',
  imports: [RouterLink, Button, Chip, Field, Input, Icon, PeopleSearch],
  templateUrl: './children.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearChildrenPage {
  protected readonly i18n = inject(I18n);
  protected readonly api = inject(SchoolYearApi);
  private readonly session = inject(SessionStore);
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly marks = marks;
  protected readonly none = NONE;
  protected readonly keep = KEEP;
  protected readonly shows = SHOWS.map((id) => ({ id, key: SHOW_KEYS[id] }));

  protected readonly data = signal<ListYearStudentsResponse | null>(null);
  protected readonly failed = signal(false);
  /** No year is in preparation. */
  protected readonly gone = signal(false);

  protected readonly search = new ListSearch();
  protected readonly className = signal('');
  protected readonly show = signal<Show>('all');
  protected readonly picked = signal<ReadonlySet<string>>(new Set());
  protected readonly editing = signal(false);
  protected readonly step = signal<Step>(untouched());
  protected readonly saving = signal(false);
  protected readonly problem = signal('');

  /** The open point that led here (UJ-07.S24): only its children are shown until she wants them all; null once it is settled. */
  protected readonly pointId = signal('');
  private readonly point = signal<YearOpenPoint | null>(null);
  protected readonly pointTitle = computed(() => {
    const p = this.point();
    return p ? openTitle(this.i18n, p) : '';
  });
  private readonly here = computed(() => {
    const all = this.data()?.students ?? [];
    return this.pointId() ? all.filter((s) => this.point()?.studentIds.includes(s.studentId)) : all;
  });
  /** Whom the two choices leave, and of them whom the search finds. */
  protected readonly filtered = computed(() => filtered(this.here(), this.className(), this.show()));
  protected readonly list = computed(() => this.search.find(this.filtered(), searched));
  /** Only what the list shows can be ticked, so a step never changes a child nobody sees. */
  protected readonly chosen = computed(() => this.list().filter((s) => this.picked().has(s.studentId)));
  protected readonly allPicked = computed(() => this.list().length > 0 && this.chosen().length === this.list().length);
  protected readonly names = computed(() =>
    this.chosen()
      .map((s) => `${s.firstName} ${s.lastName}`)
      .join(', '),
  );
  protected readonly idle = computed(() => {
    const s = this.step();
    return s.classId === KEEP && s.coach === KEEP && s.stays === 'keep';
  });
  protected readonly count = computed(() => {
    const here = this.list().filter(inYear).length;
    const goes = this.list().length - here;
    return goes
      ? this.i18n.t(goes === 1 ? 'schoolyear.children.countGoes.one' : 'schoolyear.children.countGoes', {
          children: kids(this.i18n, here),
          goes,
        })
      : kids(this.i18n, here);
  });
  protected readonly stepTitle = computed(() => {
    const n = this.chosen().length;
    return this.i18n.t(n === 1 ? 'schoolyear.step.title.one' : 'schoolyear.step.title', { n });
  });

  constructor() {
    // The overview leads here with a filter of its own.
    const address = inject(ActivatedRoute).snapshot.queryParamMap;
    const asked = address.get('show');
    this.pointId.set(address.get('point') ?? '');
    if (SHOWS.includes(asked as Show)) this.show.set(asked as Show);
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  protected meta(s: YearStudent): string {
    const n = s.next!;
    if (!inYear(s))
      return this.i18n.t('schoolyear.child.today', {
        place: [gradeLabel(this.i18n, s.today?.grade ?? n.grade), s.today?.className].filter(Boolean).join(', '),
      });
    return [
      gradeLabel(this.i18n, n.grade),
      n.className || this.i18n.t('schoolyear.group.open'),
      n.coachName || this.i18n.t('schoolyear.child.noCoach'),
    ].join(' · ');
  }

  protected setShow(v: string): void {
    this.show.set(v as Show);
  }

  protected toggle(id: string, on: boolean): void {
    this.picked.update((p) => {
      const next = new Set(p);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  }

  protected toggleAll(on: boolean): void {
    for (const s of this.list()) this.toggle(s.studentId, on);
  }

  protected edit(): void {
    this.step.set(untouched());
    this.problem.set('');
    this.editing.set(true);
  }

  protected setStep(patch: Partial<Step>): void {
    this.step.update((s) => ({ ...s, ...patch }));
  }

  protected setStays(v: string): void {
    this.setStep({ stays: v as Step['stays'] });
  }

  protected async apply(): Promise<void> {
    const children = this.chosen();
    const step = this.step();
    await this.save(
      children.map((s) => ({ studentId: s.studentId, version: s.version, choice: stepped(s, step) })),
      children,
      this.i18n.t(children.length === 1 ? 'schoolyear.children.saved.one' : 'schoolyear.children.saved', {
        n: children.length,
      }),
    );
  }

  protected async takeBack(): Promise<void> {
    const undo = this.api.undo();
    if (undo) await this.save(undo.saves, [], this.i18n.t('schoolyear.children.back'));
  }

  /** Saves a step and remembers how the children stood before, so one click brings them back. */
  private async save(saves: YearStudentSave[], before: readonly YearStudent[], text: string): Promise<void> {
    if (this.saving() || saves.length === 0) return;
    this.saving.set(true);
    this.problem.set('');
    try {
      const saved = await this.api.save(this.data()!.yearId, saves);
      const versions = new Map(saved.map((v) => [v.studentId, v.version]));
      this.api.undo.set({
        text,
        saves: before.map((s) => ({
          studentId: s.studentId,
          version: versions.get(s.studentId) ?? 0n,
          choice: choiceOf(draftOf(s), s),
        })),
      });
      this.editing.set(false);
      this.picked.set(new Set());
      await this.load();
    } catch (error) {
      console.warn('the children were not saved', error);
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) {
        this.api.undo.set(null);
        await this.load();
        this.problem.set(this.i18n.t('schoolyear.children.stale'));
      } else {
        this.problem.set(this.i18n.t('schoolyear.notSaved'));
      }
    } finally {
      this.saving.set(false);
    }
  }

  private last = 0;
  private async load(): Promise<void> {
    const mine = ++this.last;
    try {
      const id = this.pointId();
      const [data, year] = await Promise.all([this.api.students(), id ? this.api.preparation() : undefined]);
      if (mine !== this.last) return; // a newer answer is on its way
      this.point.set(year?.open.find((p) => p.id === id) ?? null);
      this.data.set(data);
      this.gone.set(false);
      this.failed.set(false);
    } catch (error) {
      if (mine !== this.last) return;
      if (error instanceof GrpcError && error.code === GrpcStatus.NOT_FOUND) this.gone.set(true);
      else {
        console.warn('the children did not load', error);
        this.failed.set(true);
      }
    }
  }
}

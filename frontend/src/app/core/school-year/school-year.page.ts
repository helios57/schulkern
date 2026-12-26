import { NgComponentOutlet } from '@angular/common';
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
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { YearClass, YearClassFields, YearGroup, YearPreparation } from '../../../gen/schulkern/core/v1/school_year';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { lazyCard } from '../lazy-card';
import { Leave, LeaveQuestion } from '../leave';
import { gradeText, numericDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { kids } from './children';
import { openText, openTitle } from './open-points';
import { SchoolYearApi } from './school-year.api';

/** The form of a class: a new one (id '') or the one being changed, with what it was opened with. */
interface ClassForm {
  id: string;
  fields: YearClassFields;
  opened: YearClassFields | undefined;
  children: number;
  /** Somebody else changed the class meanwhile: what was typed stays, and nothing is saved until the new state is loaded. */
  stale: boolean;
}

const CLASS_ERRORS: Readonly<Record<string, I18nKey>> = {
  class_name_empty: 'schoolyear.class.error.empty',
  class_name_long: 'schoolyear.class.error.long',
  class_name_taken: 'schoolyear.class.error.taken',
};

/**
 * The next school year while the school prepares it (board Rollover, slices 11A.2a, 11A.2b; REQ-CUST-ACAD-080, REQ-CUST-ACAD-081; UJ-07.S3, S22): how
 * many children go up, finish and enter, where the children of each class go, and the classes with their children. It is a proposal from the current
 * year until somebody sets something by hand, and loads again when that changes. Nothing here holds yet, and nobody outside the office knows of it.
 */
@Component({
  selector: 'sk-school-year-page',
  imports: [RouterLink, LeaveQuestion, Button, Chip, Field, Input, Icon, NgComponentOutlet],
  providers: [Leave],
  templateUrl: './school-year.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SchoolYearPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchoolYearApi);
  private readonly session = inject(SessionStore);
  private readonly leave = inject(Leave);
  protected readonly value = value;
  /** Only the school admin creates a school year and starts again. */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);

  /** The year; null when none is in preparation, undefined until the first answer. */
  protected readonly year = signal<YearPreparation | null | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly saving = signal(false);
  protected readonly problem = signal('');

  /** What the team has early of the year, and who has not confirmed it (UJ-07.S39, S41). */
  protected readonly missing = lazyCard(
    () => import('../dates/missing-card').then((m) => m.PartsMissing),
    () => this.admin() && !!this.year(),
  );
  protected readonly missingInputs = computed(() => ({
    yearId: this.year()?.yearId ?? '',
    yearName: this.year()?.name ?? '',
  }));

  protected readonly form = signal<ClassForm | null>(null);
  protected readonly nameError = signal<I18nKey | null>(null);
  private readonly typed = computed(() => {
    const f = this.form();
    if (!f) return false;
    const was = f.opened ?? { name: '', siteId: '', classTeacherUserId: '', places: 0 };
    return JSON.stringify(f.fields) !== JSON.stringify(was);
  });

  protected readonly days = computed(() => {
    const y = this.year();
    return y ? this.i18n.t('schoolyear.days', { from: numericDate(y.firstDay), to: numericDate(y.lastDay) }) : '';
  });
  protected readonly first = computed(() => numericDate(this.year()?.firstDay));
  protected readonly quiet = computed(() =>
    this.i18n.t('schoolyear.quiet', { day: numericDate(this.year()?.firstDay) }),
  );
  /** The numbers, each with what is worth saying beside it and the children it stands for. */
  protected readonly numbers = computed(() => {
    const y = this.year();
    if (!y) return [];
    const t = (key: I18nKey, params?: Record<string, number>) => this.i18n.t(key, params);
    const list = [
      {
        id: 'children',
        label: t('schoolyear.number.children'),
        show: 'all',
        value: y.children,
        note: y.enter ? t('schoolyear.number.enter', { n: y.enter }) : t('schoolyear.number.enter.none'),
      },
      {
        id: 'goUp',
        label: t('schoolyear.number.goUp'),
        show: 'goUp',
        value: y.goUp,
        note: t('schoolyear.number.level', { n: y.changeLevel }),
      },
      {
        id: 'repeat',
        label: t('schoolyear.number.repeat'),
        show: 'repeats',
        value: y.repeat,
        note: t('schoolyear.number.repeat.note'),
      },
      {
        id: 'go',
        label: t('schoolyear.number.go'),
        show: 'goes',
        value: y.finish + y.go,
        note: t('schoolyear.number.finish', { n: y.finish }),
      },
    ];
    if (y.withoutClass)
      list.push({
        id: 'open',
        label: t('schoolyear.number.open'),
        show: 'noClass',
        value: y.withoutClass,
        note: t('schoolyear.number.open.note'),
      });
    return list.map((n) => ({ ...n, spoken: [n.label, n.value].join(': ') }));
  });

  /** *Noch offen*: every point leads to exactly its children and holds nothing back (UJ-07.S24). */
  protected readonly points = computed(() =>
    (this.year()?.open ?? []).map((p) => ({
      id: p.id,
      title: openTitle(this.i18n, p),
      text: openText(this.i18n, p),
    })),
  );

  /** Asks before something typed is lost. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch({ dirty: () => this.typed(), discard: () => this.form.set(null) }));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  protected grade(group: YearGroup): string {
    const text = gradeText(group.grade);
    return this.i18n.t('schoolyear.group.meta', {
      grade: this.i18n.t(text.key, text.params),
      children: kids(this.i18n, group.children),
    });
  }

  protected tooMany(c: YearClass): boolean {
    return c.places > 0 && c.children > c.places;
  }

  protected size(c: YearClass): string {
    return c.places
      ? this.i18n.t('schoolyear.class.places', { children: kids(this.i18n, c.children), places: c.places })
      : kids(this.i18n, c.children);
  }

  /** The select of a group: when nothing was saved, it shows again where the group goes. */
  protected async moveTo(g: YearGroup, event: Event): Promise<void> {
    const select = event.target as HTMLSelectElement;
    await this.move(g, select.value);
    const now = this.year()?.groups.find((x) => x.fromClassId === g.fromClassId && x.grade === g.grade);
    if (now) select.value = now.toClassId;
  }

  /** Sends a group elsewhere, or keeps where it goes: what the rule says now is seen then. */
  protected async move(g: YearGroup, toClassId: string): Promise<void> {
    await this.run(() =>
      this.api.move({
        yearId: this.year()!.yearId,
        fromClassId: g.fromClassId,
        grade: g.grade,
        toClassId,
        version: g.version,
      }),
    );
  }

  /** Opens the form of a class, or an empty one; asks first when the form that is open has something typed. */
  protected async open(c?: YearClass): Promise<void> {
    if (await this.leave.mayLeave()) this.show(c);
  }

  /** The class as it is now replaces what was typed; when it is gone the form goes too. */
  protected async reload(): Promise<void> {
    await this.load();
    const c = this.year()?.classes.find((x) => x.id === this.form()?.id);
    if (c) this.show(c);
    else this.form.set(null);
  }

  private show(c?: YearClass): void {
    this.problem.set('');
    this.nameError.set(null);
    const fields = {
      name: c?.name ?? '',
      siteId: c?.siteId ?? '',
      classTeacherUserId: c?.classTeacherUserId ?? '',
      places: c?.places ?? 0,
    };
    this.form.set({ id: c?.id ?? '', fields, opened: c && { ...fields }, children: c?.children ?? 0, stale: false });
  }

  protected set(patch: Partial<YearClassFields>): void {
    this.form.update((f) => f && { ...f, fields: { ...f.fields, ...patch } });
  }

  protected setPlaces(text: string): void {
    this.set({ places: Math.max(0, Math.min(1000, Math.trunc(Number(text)) || 0)) });
  }

  protected async saveClass(): Promise<void> {
    const f = this.form();
    if (!f || f.stale) return;
    if (!f.fields.name.trim()) {
      this.nameError.set('schoolyear.class.error.empty');
      return;
    }
    await this.run(async () => {
      try {
        await this.api.saveClass({
          yearId: this.year()!.yearId,
          classId: f.id,
          fields: { ...f.fields, name: f.fields.name.trim() },
          opened: f.opened,
        });
      } catch (error) {
        if (!(error instanceof GrpcError && error.code === GrpcStatus.ABORTED)) throw error;
        this.form.set({ ...f, stale: true });
        return;
      }
      this.form.set(null);
    });
  }

  protected async removeClass(): Promise<void> {
    const f = this.form();
    if (!f) return;
    await this.run(async () => {
      await this.api.removeClass(this.year()!.yearId, f.id);
      this.form.set(null);
    });
  }

  private async run(change: () => Promise<void>): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    this.problem.set('');
    this.nameError.set(null);
    try {
      await change();
    } catch (error) {
      console.warn('the school year was not changed', error);
      const name = error instanceof GrpcError ? CLASS_ERRORS[error.message] : undefined;
      if (name) this.nameError.set(name);
      else if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED)
        this.problem.set(this.i18n.t('schoolyear.stale.page'));
      else if (error instanceof GrpcError && error.message === 'class_used')
        this.problem.set(this.i18n.t('schoolyear.class.used'));
      else this.problem.set(this.i18n.t('schoolyear.notSaved'));
    } finally {
      this.saving.set(false);
      await this.load();
    }
  }

  private last = 0;
  private async load(): Promise<void> {
    const mine = ++this.last;
    try {
      const year = await this.api.preparation();
      if (mine !== this.last) return; // a newer answer is on its way
      this.year.set(year ?? null);
      this.failed.set(false);
    } catch (error) {
      console.warn('the school year did not load', error);
      if (mine === this.last) this.failed.set(true);
    }
  }
}

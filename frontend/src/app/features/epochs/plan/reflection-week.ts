import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { ReflectionWeek } from '../../../../gen/schulkern/epochs/v1/completions';
import {
  ReflectionCatalog,
  type ReflectionModule,
  Satisfaction,
} from '../../../../gen/schulkern/epochs/v1/reflections';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { formatWs } from '../../../core/settings/bands';
import { LEVELS, itemText, moduleWs } from './reflection-entry';

let nextId = 0;

const EARLIER: readonly I18nKey[] = ['plan.nt.q.w.1', 'plan.nt.q.w.2', 'plan.nt.q.w.3'];

/**
 * One week of the weekly reflection (boards SelfReflection and CoachPlans, slice 2F.11; REQ-CUST-ACAD-024; UJ-15.S32, E33, E34): part 1,
 * the modules of the plan with four levels, their weekly hours and the mark of a withdrawn one, and the total; part 2, the statements of
 * the school with their answers. Editable for who fills it in, else read-only; the three answers of an entry from before are always
 * read-only. Choosing an answer again takes it back.
 */
@Component({
  selector: 'sk-reflection-week',
  templateUrl: './reflection-week.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReflectionWeekEntry {
  protected readonly i18n = inject(I18n);

  readonly week = input.required<ReflectionWeek>();
  readonly modules = input.required<readonly ReflectionModule[]>();
  readonly totalTenths = input.required<number>();
  readonly epochNumber = input.required<number>();
  readonly catalog = input.required<ReflectionCatalog>();
  readonly editable = input(false);
  readonly rate = output<{ moduleId: string; level: Satisfaction }>();
  readonly choose = output<{ statement: number; answer: number }>();

  /** Several weeks stand on the coach's page: every one labels its own parts. */
  protected readonly uid = `rw-${nextId++}`;
  protected readonly levels = LEVELS;
  protected readonly earlier = EARLIER;
  protected readonly scale = computed(() => this.catalog().scale.map((i) => itemText(this.i18n, i)));
  protected readonly statements = computed(() => this.catalog().statements.map((i) => itemText(this.i18n, i)));
  protected readonly hasEarlier = computed(() => this.week().answers.some((a) => a !== ''));
  protected readonly total = computed(() =>
    this.i18n.t('reflection.total', { n: formatWs(this.totalTenths(), this.i18n.locale()) }),
  );

  protected subject(m: ReflectionModule): string {
    return m.selfModule ? this.i18n.t('reflection.self') : m.subject || this.i18n.t('reflection.nosubject');
  }

  protected ws(m: ReflectionModule): string {
    return moduleWs(m, this.i18n.locale());
  }

  protected level(i: number): Satisfaction {
    return this.week().moduleLevels[i] ?? Satisfaction.SATISFACTION_UNSPECIFIED;
  }

  protected levelText(i: number): string {
    const key = LEVELS.find((l) => l.level === this.level(i))?.key;
    return this.i18n.t(key ?? 'reflection.none');
  }

  protected answer(i: number): number {
    return this.week().statements[i] ?? 0;
  }

  protected answerText(i: number): string {
    return this.scale()[this.answer(i) - 1] ?? this.i18n.t('reflection.none');
  }

  protected pickLevel(i: number, moduleId: string, level: Satisfaction): void {
    this.rate.emit({ moduleId, level: this.level(i) === level ? Satisfaction.SATISFACTION_UNSPECIFIED : level });
  }

  protected pickAnswer(i: number, answer: number): void {
    this.choose.emit({ statement: i + 1, answer: this.answer(i) === answer ? 0 : answer });
  }
}

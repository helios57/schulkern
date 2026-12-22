import { Injectable, computed, effect, inject, signal, untracked } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import {
  ListPlanTextsResponse,
  PlanText,
  PlanTextServiceDefinition,
} from '../../../../gen/schulkern/epochs/v1/plan_texts';

/** Whose plan of which epoch a page shows. */
export interface PlanOf {
  studentId: string;
  epochId: string;
}

/** "2026-10-26": the key of a week, its Monday. */
export function weekKey(d: LocalDate | undefined): string {
  return d ? `${d.year}-${String(d.month).padStart(2, '0')}-${String(d.day).padStart(2, '0')}` : '';
}

/** "26.10.–30.10.": Monday to Friday of a week. */
export function weekLabel(d: LocalDate): string {
  const friday = new Date(Date.UTC(d.year, d.month - 1, d.day + 4));
  const two = (n: number) => String(n).padStart(2, '0');
  return `${two(d.day)}.${two(d.month)}.–${two(friday.getUTCDate())}.${two(friday.getUTCMonth() + 1)}.`;
}

/** The text of a field in a week: the week's own, else the one of the epoch; without a week the one of the epoch. */
export function textIn(field: PlanText, week: string): string {
  return field.weeks.find((w) => weekKey(w.week) === week)?.text ?? field.text;
}

/**
 * The texts a student writes into her week plan (issue 426; REQ-CUST-ACAD-086; UJ-02.S104 to S106), for one page: the fields the reader may
 * see, the weeks of the epoch and the one that is shown. A page provides it and says with `follow` whose plan it shows.
 */
@Injectable()
export class PlanTexts {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PlanTextServiceDefinition;
  private readonly of = signal<PlanOf | null>(null, { equal: (a, b) => key(a) === key(b) });
  private readonly answer = signal<ListPlanTextsResponse | undefined>(undefined);
  /** The week somebody chose; '' for the one shown first. */
  private readonly chosen = signal('');
  private loads = 0;

  readonly weeks = computed(() =>
    (this.answer()?.weeks ?? []).map((date) => ({ key: weekKey(date), date, label: weekLabel(date) })),
  );
  /** The week that is shown, '' without a text field. */
  readonly week = computed(() => {
    const all = this.weeks();
    if ((this.answer()?.texts.length ?? 0) === 0) return '';
    return all.some((w) => w.key === this.chosen()) ? this.chosen() : weekKey(this.answer()?.week);
  });
  /** The week as a request names it; undefined without a text field. */
  readonly weekDate = computed(() => this.weeks().find((w) => w.key === this.week())?.date);
  readonly canWrite = computed(() => this.answer()?.canWrite ?? false);

  /** Shows the texts of a plan, and reads them again when `changes` moves. Call it in the constructor of the page. */
  follow(of: () => PlanOf | null, changes: () => unknown): void {
    effect(() => {
      const next = of();
      changes();
      untracked(() => {
        if (key(next) !== key(this.of())) {
          this.chosen.set('');
          this.answer.set(undefined);
        }
        this.of.set(next);
        void this.load();
      });
    });
  }

  field(enrolmentId: string): PlanText | undefined {
    return this.answer()?.texts.find((t) => t.enrolmentId === enrolmentId);
  }

  choose(week: string): void {
    this.chosen.set(week);
  }

  private async load(): Promise<void> {
    const of = this.of();
    if (!of?.epochId) return;
    const mine = ++this.loads;
    try {
      const answer = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.listPlanTexts, { ...of }),
      );
      if (mine === this.loads) this.answer.set(answer);
    } catch (error) {
      console.warn('the texts of the plan did not load', error);
    }
  }

  /**
   * Saves the text of a field for a week ('' for every week of the epoch); an empty one removes it. `insteadOf` is the week whose own text
   * a text for every week takes the place of.
   */
  async save(idempotencyKey: string, enrolmentId: string, text: string, week: string, insteadOf = ''): Promise<void> {
    const of = this.of();
    const { text: field } = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.savePlanText, {
        idempotencyKey,
        studentId: of?.studentId ?? '',
        enrolmentId,
        week: this.weeks().find((w) => w.key === week)?.date,
        insteadOfWeek: this.weeks().find((w) => w.key === insteadOf)?.date,
        text,
      }),
    );
    if (key(of) !== key(this.of())) return;
    this.answer.update(
      (a) => a && { ...a, texts: a.texts.map((t) => (t.enrolmentId === enrolmentId && field ? field : t)) },
    );
  }
}

const key = (of: PlanOf | null): string => (of ? `${of.studentId}|${of.epochId}` : '');

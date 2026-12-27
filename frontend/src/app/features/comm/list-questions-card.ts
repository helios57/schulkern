import {
  ChangeDetectionStrategy,
  Component,
  WritableSignal,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { GetListQuestionsResponse, ListQuestion } from '../../../gen/schulkern/comm/v1/list_requests';
import { ChildField, ChildValue } from '../../../gen/schulkern/core/v1/family_form';
import { formDictionary } from '../../core/family-form/form.i18n';
import { ValueEdit } from '../../core/family-form/value-edit';
import { I18n } from '../../core/i18n/i18n';
import { cardTexts } from '../../core/lazy-card';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { refusal } from './labels';
import { ListRequestsApi } from './list-requests.api';

/** A question with what is typed; `was` is the answer it began with. */
interface Typed {
  readonly q: ListQuestion;
  readonly field: ChildField;
  readonly value: WritableSignal<ChildValue | undefined>;
  readonly noDate: WritableSignal<boolean>;
}

const textOf = (v: ChildValue | undefined) => (v ? JSON.stringify(ChildValue.toJSON(v)) : '');

/**
 * The questions of a list to a family (board ListQuestions; slice 9B.22; REQ-CUST-GOV-094; UJ-17.S213, E213, E214): one answer for the household or for each child,
 * which both parents see and change until the last day. Nobody reads here what another family answered.
 */
@Component({
  selector: 'sk-list-questions-card',
  imports: [Button, Icon, ValueEdit],
  providers: [ListRequestsApi],
  templateUrl: './list-questions-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ListQuestionsCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ListRequestsApi);
  readonly announcementId = input.required<string>();
  protected readonly ready = cardTexts(['form', formDictionary]);
  protected readonly data = signal<GetListQuestionsResponse | undefined>(undefined);
  protected readonly typed = signal<readonly Typed[]>([]);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly saved = signal(false);
  protected readonly problem = signal('');
  /** The questions to the family, and then those about each child. */
  protected readonly parts = computed(() => {
    const parts = new Map<string, { id: string; name: string; list: Typed[] }>();
    for (const t of this.typed()) {
      const part = parts.get(t.q.unitId) ?? { id: t.q.unitId, name: t.q.childName, list: [] };
      parts.set(t.q.unitId, part);
      part.list.push(t);
    }
    return [...parts.values()];
  });
  protected readonly wrong = computed(() => this.typed().some((t) => t.noDate()));
  private loads = 0;
  private edits = 0;

  constructor() {
    effect(() => {
      this.api.changes();
      this.announcementId();
      untracked(() => void this.load(false));
    });
  }

  /** Reads the questions; what somebody types now stays, also when the other parent answers meanwhile. */
  private async load(afresh: boolean): Promise<void> {
    const call = ++this.loads;
    try {
      const data = await this.api.questions(this.announcementId());
      if (call !== this.loads) return;
      const before = this.typed();
      this.typed.set(
        data.questions.map((q) => {
          const old = afresh ? undefined : before.find((t) => t.q.fieldId === q.fieldId && t.q.unitId === q.unitId);
          const typing = !!old && (old.noDate() || textOf(old.value()) !== textOf(old.q.value));
          return {
            q,
            field: ChildField.fromPartial({ name: q.name, kind: q.kind, options: q.options }),
            value: signal(typing ? old.value() : q.value),
            noDate: signal(typing && old.noDate()),
          };
        }),
      );
      this.data.set(data);
      this.failed.set(false);
    } catch (error) {
      if (call !== this.loads) return;
      console.warn('the questions of the list did not load', error);
      this.failed.set(true);
    }
  }

  protected async send(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.saved.set(false);
    this.problem.set('');
    try {
      // Only what she changed or what nobody answered yet: the last answer holds, and this one says nothing about the others.
      const answers = this.typed()
        .filter((t) => !t.q.answered || textOf(t.value()) !== textOf(t.q.value))
        .map((t) => ({ fieldId: t.q.fieldId, unitId: t.q.unitId, value: t.value() }));
      if (answers.length > 0) await this.api.answer(this.announcementId(), answers, ++this.edits);
      await this.load(true);
      this.saved.set(true);
    } catch (error) {
      console.warn('the answers were not kept', error);
      this.problem.set(refusal(this.i18n, error));
      await this.load(false);
    } finally {
      this.busy.set(false);
    }
  }
}

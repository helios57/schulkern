import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { ChildListOwnField } from '../../../gen/schulkern/core/v1/child_lists';
import { ChildFieldKind } from '../../../gen/schulkern/core/v1/family_form';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { value } from '../people/labels';

const { CHILD_FIELD_KIND_CHOICE: CHOICE, CHILD_FIELD_KIND_TEXT: TEXT } = ChildFieldKind;

const KINDS: readonly { kind: ChildFieldKind; key: I18nKey }[] = [
  { kind: ChildFieldKind.CHILD_FIELD_KIND_YES_NO, key: 'childlists.kind.yesNo' },
  { kind: CHOICE, key: 'childlists.kind.choice' },
  { kind: ChildFieldKind.CHILD_FIELD_KIND_NUMBER, key: 'childlists.kind.number' },
  { kind: TEXT, key: 'childlists.kind.text' },
  { kind: ChildFieldKind.CHILD_FIELD_KIND_DAY, key: 'childlists.kind.day' },
];

const MAX_FIELDS = 20;
const MAX_OPTIONS = 20;
const MAX_OPTION = 60;

const optionsOf = (text: string) => [
  ...new Set(
    text
      .split('\n')
      .map((o) => o.trim())
      .filter((o) => o !== ''),
  ),
];

/**
 * The own fields of a list (board ChildListRequest; slice 9B.22; REQ-CUST-GOV-093; UJ-17.S212): a name, how one answers, and whether each child or each family has
 * an answer. They stay as they are once the parents were asked.
 */
@Component({
  selector: 'sk-own-fields',
  imports: [Button, Field, Icon, Input],
  templateUrl: './own-fields.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OwnFields {
  protected readonly i18n = inject(I18n);
  readonly fields = input.required<readonly ChildListOwnField[]>();
  readonly asked = input(false);
  /** The field as it is from now on; one with another ID is new. */
  readonly kept = output<ChildListOwnField>();
  readonly removed = output<string>();
  protected readonly value = value;
  protected readonly kinds = KINDS;
  protected readonly choice = CHOICE;
  protected readonly draft = signal<ChildListOwnField | undefined>(undefined);
  /** The options as they are typed, one on each line. */
  protected readonly options = signal('');
  protected readonly problem = signal<I18nKey | ''>('');
  protected readonly full = computed(() => this.fields().length >= MAX_FIELDS);

  protected about(f: ChildListOwnField): string {
    const kind = KINDS.find((k) => k.kind === f.kind);
    const whose = this.i18n.t(f.perFamily ? 'childlists.per.family' : 'childlists.per.child');
    return [kind ? this.i18n.t(kind.key) : '', ...(f.options.length ? [f.options.join(', ')] : []), whose].join(' · ');
  }

  protected edit(f?: ChildListOwnField): void {
    this.draft.set(f ?? ChildListOwnField.create({ id: crypto.randomUUID(), kind: KINDS[0]!.kind }));
    this.options.set((f?.options ?? []).join('\n'));
    this.problem.set('');
  }

  protected change(part: Partial<ChildListOwnField>): void {
    this.draft.update((d) => d && { ...d, ...part });
  }

  protected keep(): void {
    const d = this.draft()!;
    const name = d.name.trim();
    const options = d.kind === CHOICE ? optionsOf(this.options()) : [];
    if (!name) return this.problem.set('childlists.field.name.missing');
    const wrong = options.length < 2 || options.length > MAX_OPTIONS || options.some((o) => o.length > MAX_OPTION);
    if (d.kind === CHOICE && wrong) return this.problem.set('childlists.field.options.wrong');
    this.kept.emit({ ...d, name, options });
    this.draft.set(undefined);
  }
}

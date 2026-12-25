import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import { ChildDatum, ChildFieldKind } from '../../../gen/schulkern/core/v1/family_form';
import { I18n } from '../i18n/i18n';
import { FormApi, refused } from './form.api';
import { formDictionary } from './form.i18n';
import { ValueView } from './value-view';
import { fieldName } from './values';

/** What has a card or a page of its own on the page of a child stands there, not here. */
const ELSEWHERE: readonly ChildFieldKind[] = [
  ChildFieldKind.CHILD_FIELD_KIND_DAY,
  ChildFieldKind.CHILD_FIELD_KIND_CONTACTS,
  ChildFieldKind.CHILD_FIELD_KIND_WEEK,
  ChildFieldKind.CHILD_FIELD_KIND_LUNCH,
  ChildFieldKind.CHILD_FIELD_KIND_PHONES,
];

/**
 * *Angaben der Familie* on the page of a child (boards PersonDetail; slice 9B.18; REQ-CUST-GOV-074; UJ-17.S163): what the office has taken over from the form, for the
 * office, the coach and the teachers of the child, each what she may read. For anybody else there is no card. Live.
 */
@Component({
  selector: 'sk-child-data',
  imports: [ValueView],
  providers: [FormApi],
  template: `
    @if (ready() && rows().length > 0) {
      <section class="sk-card sk-vstack" aria-labelledby="ff-data" data-e2e="childData">
        <h2 class="sk-h3 sk-m0" id="ff-data">{{ i18n.t('form.data.title') }}</h2>
        <dl class="sk-kv">
          @for (r of rows(); track r.key) {
            <dt data-e2e="childData.name">{{ r.name }}</dt>
            <dd data-e2e="childData.value">
              @if (r.datum.unreadable) {
                <span class="sk-error">{{ i18n.t('form.problem.unreadable') }}</span>
              } @else {
                <sk-child-value [field]="r.datum.field!" [value]="r.datum.value" />
              }
            </dd>
          }
        </dl>
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChildDataCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(FormApi);
  readonly studentId = input.required<string>();
  protected readonly ready = signal(false);
  private readonly data = signal<readonly ChildDatum[]>([]);
  private latest = 0;

  protected readonly rows = computed(() =>
    this.data()
      .filter((d) => d.field && d.field.key !== 'core.ahv_number' && !ELSEWHERE.includes(d.field.kind))
      .map((datum) => ({ key: datum.field!.key, name: fieldName(this.i18n, datum.field), datum })),
  );

  constructor() {
    void this.i18n.register('form', formDictionary).then(() => this.ready.set(true));
    let shown = '';
    effect(() => {
      const change = this.api.changed();
      const id = this.studentId();
      untracked(() => {
        const other = shown !== id;
        shown = id;
        if (other) this.data.set([]);
        else if (change?.studentId && change.studentId !== id) return;
        void this.load(id);
      });
    });
  }

  private async load(id: string): Promise<void> {
    const mine = ++this.latest;
    try {
      const data = await this.api.data(id);
      if (mine === this.latest) this.data.set(data);
    } catch (error) {
      if (mine !== this.latest) return;
      this.data.set([]);
      if (!refused(error, GrpcStatus.PERMISSION_DENIED)) console.warn('the data of a child did not load', error);
    }
  }
}

import { ChangeDetectionStrategy, Component, effect, inject, input, signal, untracked } from '@angular/core';
import { OverrideRequest } from '../../../gen/schulkern/core/v1/override';
import { I18n } from '../i18n/i18n';
import { RequestCard } from './request-card';
import { RequestsApi } from './requests.api';

/**
 * The open requests of one student's plan (board CoachPlans) or one offering's participant list (board TeacherModule),
 * with the decision in place (slice 2D.4; UJ-15.E2, UJ-16.S24). Nothing shows while none is open. Live.
 */
@Component({
  selector: 'sk-request-list',
  imports: [RequestCard],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (items().length > 0) {
      <section class="sk-vstack" [attr.aria-label]="i18n.t('requests.section')" data-e2e="requests.section">
        <h2 class="sk-h3 sk-m0" data-e2e="requests.section.title">{{ i18n.t('requests.section') }}</h2>
        @for (r of items(); track r.id) {
          <sk-request [request]="r" [detail]="true" (decided)="decided()" />
        }
      </section>
    }
  `,
})
export class RequestList {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(RequestsApi);

  /** Only the requests about this student; empty for all. */
  readonly studentId = input('');
  /** Only the requests about this record (the offering); empty for all. */
  readonly targetId = input('');
  protected readonly items = signal<OverrideRequest[]>([]);

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const filter = { studentId: this.studentId(), targetId: this.targetId() };
      const call = ++latest;
      untracked(() =>
        this.api.list(filter).then(
          (list) => {
            if (call === latest) this.items.set(list);
          },
          (error: unknown) => console.warn('the requests did not load', error),
        ),
      );
    });
  }

  protected decided(): void {
    // The event of the decision reloads the list; nothing else to do.
  }
}

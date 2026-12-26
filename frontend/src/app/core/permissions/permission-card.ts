import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import { ListAllowedResponse } from '../../../gen/schulkern/core/v1/permissions';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { refused } from '../family-form/form.api';
import { I18n } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { PermissionsApi, choiceName, topicName } from './permissions.api';
import { permissionsDictionary } from './permissions.i18n';

/**
 * *Einwilligungen* on the page of a child (board PersonDetail; slice 9B.20; REQ-CUST-GOV-084; UJ-17.S196): what is allowed for her, never who said no, and whether a
 * withdrawal waits for the office. For whoever reads nothing there is no card. Live.
 */
@Component({
  selector: 'sk-permission-card',
  imports: [Button, Chip, Icon, RouterLink],
  providers: [PermissionsApi],
  template: `
    @if (ready() && rows().length > 0) {
      <section class="sk-card sk-vstack" aria-labelledby="pm-card" data-e2e="childPermissions">
        <h2 class="sk-h3 sk-m0" id="pm-card">{{ i18n.t('permissions.title') }}</h2>
        <dl class="sk-kv">
          @for (r of rows(); track r.id) {
            <dt class="sk-wrap-anywhere">{{ r.name }}</dt>
            <dd class="sk-wrap-anywhere" data-e2e="childPermissions.answer">
              {{ r.text }}
              @if (r.withdrawn) {
                <span skChip tone="warn" data-e2e="childPermissions.withdrawn"
                  ><sk-icon name="alert" />{{ i18n.t('permissions.withdrawn') }}</span
                >
              }
            </dd>
          }
        </dl>
        @if (data()?.mayTakeOver) {
          <a
            skButton
            class="sk-self-start"
            [routerLink]="['/permissions', studentId()]"
            data-e2e="childPermissions.enter"
            ><sk-icon name="edit" />{{ i18n.t('permissions.enter') }}</a
          >
        }
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PermissionCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PermissionsApi);
  readonly studentId = input.required<string>();
  protected readonly ready = cardTexts(['permissions', permissionsDictionary]);
  protected readonly data = signal<ListAllowedResponse | undefined>(undefined);
  private latest = 0;

  protected readonly rows = computed(() => {
    const d = this.data();
    const child = d?.children.find((c) => c.studentId === this.studentId());
    return (child?.answers ?? []).map((a) => {
      const topic = d?.topics.find((t) => t.id === a.topicId);
      return {
        id: a.topicId,
        name: topicName(this.i18n, topic),
        text: choiceName(this.i18n, topic, a.choice),
        withdrawn: a.withdrawalReported,
      };
    });
  });

  constructor() {
    let shown = '';
    effect(() => {
      const change = this.api.changed();
      const id = this.studentId();
      untracked(() => {
        const other = shown !== id;
        shown = id;
        if (other) this.data.set(undefined);
        else if (change?.studentId && change.studentId !== id) return;
        void this.load(id);
      });
    });
  }

  private async load(id: string): Promise<void> {
    const mine = ++this.latest;
    try {
      const data = await this.api.allowed(id);
      if (mine === this.latest) this.data.set(data);
    } catch (error) {
      if (mine !== this.latest) return;
      this.data.set(undefined);
      if (!refused(error, GrpcStatus.PERMISSION_DENIED)) console.warn('what is allowed did not load', error);
    }
  }
}

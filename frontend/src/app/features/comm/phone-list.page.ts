import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GetPhoneListResponse, PhoneListClass } from '../../../gen/schulkern/comm/v1/phone_list';
import { I18n } from '../../core/i18n/i18n';
import { formatPhone } from '../../core/people/contact';
import { Icon } from '../../ui/icon';
import { PhoneApi } from './phone.api';
import { PostTabs } from './post-tabs';

/**
 * *Telefonliste* of a class (board PhoneList; UJ-04.S12, E11): the guardians who share a number, with their children, live. Nobody else is
 * on it, and there is never an address or an email.
 */
@Component({
  selector: 'sk-phone-list-page',
  imports: [Icon, PostTabs, RouterLink],
  templateUrl: './phone-list.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PhoneListPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PhoneApi);
  protected readonly format = formatPhone;
  protected readonly data = signal<GetPhoneListResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  /** There is no list for her: she has no child in a class, or the information alone. */
  protected readonly nobody = signal(false);
  protected readonly classId = signal('');
  /** The classes one can switch to, also while the list of the chosen one cannot be read. */
  protected readonly classes = signal<PhoneListClass[]>([]);
  protected readonly count = computed(() => {
    const n = this.data()?.entries.length ?? 0;
    return this.i18n.t(n === 1 ? 'comm.phones.count.one' : 'comm.phones.count.many', { n });
  });

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const classId = this.classId();
      const call = ++latest;
      untracked(() =>
        this.api.list(classId).then(
          (data) => {
            if (call !== latest) return;
            this.data.set(data);
            this.classes.set(data.offered ? data.classes : []);
            this.failed.set(false);
            this.nobody.set(false);
          },
          (error: unknown) => {
            if (call !== latest) return;
            // Nobody's number stays on the page while it is not known to be shared.
            this.data.set(undefined);
            const refused = error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED;
            if (classId && refused) {
              // None of her children is in the chosen class any more: the list of the first one, with the classes as they are now.
              this.classId.set('');
              return;
            }
            if (refused) this.classes.set([]);
            this.nobody.set(refused);
            this.failed.set(!refused);
          },
        ),
      );
    });
  }

  /** "3./4. Klasse (Leo)". */
  protected label(c: PhoneListClass): string {
    return `${c.class!.name} (${c.children.join(', ')})`;
  }
}

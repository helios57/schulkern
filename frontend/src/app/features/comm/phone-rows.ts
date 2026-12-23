import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { PhoneListPupil } from '../../../gen/schulkern/comm/v1/phone_list';
import { I18n } from '../../core/i18n/i18n';
import { formatPhone } from '../../core/people/contact';

/** Whether a child is found by what somebody typed: every word in the first or the last name, without accents. */
export function found(p: PhoneListPupil, text: string): boolean {
  const plain = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
  const name = plain(`${p.firstName} ${p.lastName}`);
  return plain(text)
    .split(/\s+/)
    .every((word) => name.includes(word));
}

/** The children of a list with their numbers, each one to call (boards PhoneList and SchoolPhoneList; REQ-CUST-COMM-017, -019). */
@Component({
  selector: 'sk-phone-rows',
  template: `
    <ul class="sk-cm-homes">
      @for (p of pupils(); track p.studentId) {
        <li class="sk-cluster sk-cm-slotrow sk-cm-callrow" data-e2e="phones.pupil">
          <span class="sk-grow sk-strong" data-e2e="phones.pupil.name">{{ p.firstName }} {{ p.lastName }}</span>
          <span class="sk-cm-calls">
            @for (n of p.numbers; track n.number) {
              <a
                class="sk-btn"
                [href]="'tel:' + n.number"
                [attr.aria-label]="
                  i18n.t('comm.phones.call', { label: n.label, name: p.firstName, number: format(n.number) })
                "
                data-e2e="phones.call"
                ><span data-e2e="phones.call.label">{{ n.label }}</span
                >&ngsp; <span class="sk-num" data-e2e="phones.call.number">{{ format(n.number) }}</span></a
              >
            }
          </span>
        </li>
      }
    </ul>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PhoneRows {
  protected readonly i18n = inject(I18n);
  protected readonly format = formatPhone;
  readonly pupils = input.required<readonly PhoneListPupil[]>();
}

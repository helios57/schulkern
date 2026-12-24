import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { MyChild, NextHolidays, SchoolDay } from '../../../gen/schulkern/core/v1/family';
import { GuardianFlags } from '../../../gen/schulkern/core/v1/people';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';

const dayText = (d: LocalDate | undefined) =>
  d ? `${String(d.day).padStart(2, '0')}.${String(d.month).padStart(2, '0')}.${d.year}` : '';

/** The six rights in their fixed order (AGENTS.md §5), as a family reads them. */
const RIGHTS: readonly { flag: keyof GuardianFlags; key: I18nKey }[] = [
  { flag: 'custody', key: 'family.right.custody' },
  { flag: 'academicView', key: 'family.right.academicView' },
  { flag: 'billing', key: 'family.right.billing' },
  { flag: 'pickup', key: 'family.right.pickup' },
  { flag: 'consentAuthority', key: 'family.right.consentAuthority' },
  { flag: 'infoOnly', key: 'family.right.infoOnly' },
];

/**
 * What a guardian's rights mean for one child, on her start page (board Guardians; slice 9B.2, UJ-10.S2, S3): that they changed a moment ago
 * and how they were before; for somebody who only collects the child, today, tomorrow and the holidays; and where the school tells by phone
 * where the child is, that it does, never why (REQ-CUST-SAFE-012). A guardian with nothing of it sees nothing.
 */
@Component({
  selector: 'sk-child-standing',
  imports: [Chip, Icon],
  templateUrl: './child-standing.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChildStanding {
  protected readonly i18n = inject(I18n);
  readonly child = input.required<MyChild>();
  readonly holidays = input<NextHolidays | undefined>();
  protected readonly day = dayText;

  /** The rights changed while the page was open. */
  protected readonly justNow = signal(false);
  /** She may collect the child and reads no timetable: the times are all she gets. */
  protected readonly collects = computed(() => {
    const c = this.child();
    return !!c.rights?.pickup && !c.askSchool;
  });
  protected readonly changed = computed(() => {
    const c = this.child();
    return c.rightsBefore && c.rightsSince
      ? { since: dayText(c.rightsSince), before: this.names(c.rightsBefore), now: this.names(c.rights) }
      : null;
  });

  constructor() {
    let last: { child: string; rights: string } | null = null;
    effect(() => {
      const c = this.child();
      const now = { child: c.studentId, rights: this.codes(c.rights) };
      untracked(() => {
        if (last?.child !== now.child) this.justNow.set(false);
        else if (last.rights !== now.rights) this.justNow.set(true);
      });
      last = now;
    });
  }

  private codes(f: GuardianFlags | undefined): string {
    return RIGHTS.filter((r) => f?.[r.flag])
      .map((r) => r.flag)
      .join();
  }

  protected names(f: GuardianFlags | undefined): string {
    const list = RIGHTS.filter((r) => f?.[r.flag]).map((r) => this.i18n.t(r.key));
    return list.length > 0 ? list.join(', ') : this.i18n.t('family.right.none');
  }

  protected school(d: SchoolDay): string {
    if (d.morning && d.afternoon) return this.i18n.t('family.day.both');
    if (d.morning) return this.i18n.t('family.day.morning');
    return this.i18n.t(d.afternoon ? 'family.day.afternoon' : 'family.day.none');
  }
}

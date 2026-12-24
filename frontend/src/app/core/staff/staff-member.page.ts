import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { ListStaffPlansResponse } from '../../../gen/schulkern/core/v1/staff_plan';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { numericDate, parseDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { EditState } from '../settings/edit-state';
import { StaffApi } from './staff.api';
import { before, mondayOf } from './week';

interface MemberDraft {
  firstName: string;
  lastName: string;
  siteId: string;
  lastDay: string;
}

/**
 * Somebody without a login, such as an intern (board StaffPlan; UJ-09.S94): name, site and a last day, new, changed or prolonged after it. She
 * gets no account; after the last day she is on no list.
 */
@Component({
  selector: 'sk-staff-member-page',
  imports: [Button, DateDots, Field, Icon, Input, LeaveQuestion, RouterLink],
  providers: [Leave],
  templateUrl: './staff-member.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffMemberPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(StaffApi);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  private readonly leave = inject(Leave);
  private readonly params = toSignal(inject(ActivatedRoute).paramMap);
  protected readonly value = value;

  /** Empty for a new person. */
  protected readonly id = computed(() => this.params()?.get('id') ?? '');
  private readonly today = computed(() => this.session.me()?.today);
  protected readonly answer = signal<ListStaffPlansResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly form = new EditState<MemberDraft>();
  private version = 0n;

  protected readonly sites = computed(() => this.answer()?.places?.sites ?? []);
  protected readonly wrongFirst = computed(() => this.missing(this.form.draft()?.firstName));
  protected readonly wrongLast = computed(() => this.missing(this.form.draft()?.lastName));
  protected readonly wrongDay = computed(() => {
    const [d, today] = [this.form.draft(), this.today()];
    if (!d || !today || !this.form.tried()) return '';
    const day = parseDate(d.lastDay);
    return !day || before(day, today) ? this.i18n.t('staff.noLogin.lastDay.error') : '';
  });
  protected readonly note = computed(() => {
    if (this.form.stale.is()) return this.i18n.t('staff.stale');
    return this.form.refusal() ? this.i18n.t('staff.error.save') : '';
  });

  /** Asks before something typed is lost. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch(this.form));
    effect(() => {
      const today = this.today();
      if (today) void untracked(() => this.load(today));
    });
  }

  private missing(name: string | undefined): string {
    return this.form.tried() && !name?.trim() ? this.i18n.t('staff.noLogin.name.error') : '';
  }

  private latest = 0;
  /** The session renews its day while the page is open; an open form keeps what is typed. */
  private async load(today: LocalDate): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.plans(mondayOf(today));
      if (call !== this.latest || this.form.draft()) return;
      this.answer.set(answer);
      this.failed.set(false);
      this.open();
    } catch (error) {
      console.warn('the person did not load', error);
      if (call === this.latest && !this.form.draft()) this.failed.set(true);
    }
  }

  private open(): void {
    const a = this.answer();
    const p = [...(a?.weeks ?? []).map((w) => w.person!), ...(a?.ended ?? [])].find((x) => x.id === this.id());
    this.version = p?.version ?? 0n;
    this.form.open({
      firstName: p?.firstName ?? '',
      lastName: p?.lastName ?? '',
      siteId: p?.siteId || (this.sites()[0]?.id ?? ''),
      lastDay: numericDate(p?.lastDay),
    });
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    if (this.wrongFirst() || this.wrongLast() || this.wrongDay()) return;
    let id = '';
    const done = await this.form.run(async (d, keyOf) => {
      const member = {
        personId: this.id(),
        expectedVersion: this.version,
        firstName: d.firstName.trim(),
        lastName: d.lastName.trim(),
        siteId: d.siteId,
        lastDay: parseDate(d.lastDay),
      };
      id = await this.api.saveMember({ idempotencyKey: keyOf(member), ...member });
    });
    if (!done) return;
    this.form.close();
    await this.router.navigate(['/people/staff-plan', id]);
  }

  protected reload(): Promise<void> {
    return this.form.stale.reload(async () => {
      this.answer.set(await this.api.plans(mondayOf(this.today()!)));
      this.open();
    });
  }
}

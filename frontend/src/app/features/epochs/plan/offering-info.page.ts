import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import { EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { GetOfferingInfoResponse, RuleCheck } from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { KINDS, kindName } from '../teacher/labels';
import { epochLabel, roomText, slotText, weekDates } from '../teacher/offering-labels';
import { ruleText } from '../teacher/rules';
import { EnrolSheet } from './enrol-sheet';
import { tenths } from './plan';
import { warningLines } from './warnings';
import { PlanApi } from './plan.api';
import { Action, actionOf, planLine, stateOf, weekRows } from './offering-info';
import { UndoToast } from './undo-toast';

/** A week of the programme as the page shows it. */
interface WeekView {
  position: number;
  title: string;
  closing: boolean;
  current: boolean;
  rows: { label: I18nKey; text: string }[];
}

/**
 * The offering page (board OfferingInfo, slice 2B.3; UJ-15.S11, S25, UJ-14.S2, S20, S21, S24): what a
 * student reads before she picks a module: the topic, where it sits in her plan, the module's texts, the
 * week programme with the current week marked, the rules as they apply to her (hints only), the places
 * and the one action. It loads again with every live change of the offerings. Warnings and decisions,
 * the alternative, the trial and the draw join with their slices.
 */
@Component({
  selector: 'sk-offering-info-page',
  imports: [Chip, EnrolSheet, Icon, RouterLink, UndoToast],
  templateUrl: './offering-info.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OfferingInfoPage {
  protected readonly i18n = inject(I18n);
  protected readonly api = inject(PlanApi);
  private readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    requireSync: true,
  });

  protected readonly info = signal<GetOfferingInfoResponse | undefined>(undefined);
  protected readonly notFound = signal(false);
  protected readonly failed = signal(false);
  protected readonly notStudent = signal(false);
  protected readonly error = signal(false);
  protected readonly busy = signal(false);
  /** The sheet *Trotzdem einschreiben* is open. */
  protected readonly sheet = signal(false);
  /** The page took the student's own action: the line under the title. */
  protected readonly done = signal<'' | 'enrolled' | 'asked'>('');
  /** The title of the module just removed, for the toast. */
  protected readonly removed = signal('');
  private asked = 0;

  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));
  protected readonly offering = computed(() => this.info()?.offering);
  protected readonly canPick = computed(() => this.info()?.epoch?.state === EpochState.EPOCH_STATE_ENROLMENT_OPEN);
  protected readonly title = computed(() => {
    const o = this.offering();
    return o ? (o.fields?.groupLabel ? `${o.moduleTitle} · ${o.fields.groupLabel}` : o.moduleTitle) : '';
  });
  protected readonly over = computed(() => {
    const i = this.info();
    return i?.offering && i.epoch
      ? this.i18n.t('plan.info.over', { epoch: epochLabel(this.i18n, i.epoch), when: slotText(this.i18n, i.offering) })
      : '';
  });
  protected readonly when = computed(() => {
    const o = this.offering();
    return o ? slotText(this.i18n, o) : '';
  });
  protected readonly line = computed(() => {
    const i = this.info();
    if (!i) return '';
    const state = planLine(i);
    return state === 'clash'
      ? this.i18n.t('plan.info.line.clash', { title: i.clashWith.map((c) => c.title).join(', ') })
      : this.i18n.t(state === 'in' ? 'plan.info.line.in' : 'plan.info.line.free');
  });
  protected readonly clash = computed(() => (this.info()?.clashWith.length ?? 0) > 0 && !this.info()?.enrolment);
  protected readonly studyTime = computed(() => this.offering()?.moduleKind === ModuleKind.MODULE_KIND_STUDY_TIME);
  protected readonly kind = computed(() => {
    const o = this.offering();
    if (!o) return '';
    return this.studyTime() ? this.i18n.t('plan.kind.studyTime') : kindName(this.i18n, o.moduleKind);
  });
  protected readonly kindHelp = computed(() => {
    const k = KINDS.find((x) => x.kind === this.offering()?.moduleKind);
    return k ? this.i18n.t(k.help) : '';
  });
  protected readonly ws = computed(() => {
    const o = this.offering();
    if (!o) return '';
    return this.studyTime() || o.workloadTenths === 0
      ? this.i18n.t('plan.search.noWs')
      : this.i18n.t('plan.ws', { n: tenths(o.workloadTenths, this.decimal()) });
  });
  protected readonly wsLine = computed(() => {
    const p = this.info()?.plan;
    if (!p || this.studyTime()) return this.ws();
    return this.i18n.t('plan.info.ws.target', {
      ws: this.ws(),
      min: tenths(p.targetMinTenths, this.decimal()),
      max: tenths(p.targetMaxTenths, this.decimal()),
    });
  });
  protected readonly room = computed(() => {
    const o = this.offering();
    return o ? roomText(this.i18n, o) : '';
  });
  protected readonly goals = computed(() => this.info()?.learningGoals ?? []);
  protected readonly ownTime = computed(() => !!this.offering()?.fields?.ownStart);
  protected readonly state = computed(() => {
    const key = stateOf(this.info()?.enrolment?.status);
    return key
      ? (
          {
            in: { key: 'plan.search.state.in', tone: 'ok', icon: 'check' },
            asked: { key: 'plan.asked', tone: 'accent', icon: 'clock' },
            waiting: { key: 'plan.waiting', tone: 'warn', icon: 'clock' },
          } as const
        )[key]
      : undefined;
  });

  protected readonly weeks = computed<WeekView[]>(() =>
    (this.info()?.weeks ?? []).map((w) => ({
      position: w.position,
      title: this.i18n.t('modules.weeks.week', { n: w.position, dates: weekDates(w.weekStart, w.weekEnd) }),
      closing: w.closing,
      current: w.current,
      rows: weekRows(w.texts),
    })),
  );

  protected readonly rules = computed(() =>
    (this.info()?.rules ?? []).map((r: RuleCheck) => ({ met: r.met, text: ruleText(this.i18n, r.rule!) })),
  );

  protected readonly places = computed(() => {
    const o = this.offering();
    if (!o) return { big: '', percent: 0, over: false, max: 0 };
    const max = o.fields?.maxParticipants ?? 0;
    const n = o.enrolled + o.requested;
    return {
      max,
      over: max > 0 && n > max,
      percent: max > 0 ? Math.min(100, Math.round((100 * n) / max)) : 0,
      big:
        max === 0
          ? this.i18n.t('plan.info.places.none', { n: o.enrolled })
          : n > max
            ? this.i18n.t('plan.info.places.over', { n, max })
            : this.i18n.t('plan.info.places.some', { n, max }),
    };
  });

  protected readonly action = computed<Action>(() => {
    const i = this.info();
    return i ? actionOf(i, this.canPick()) : '';
  });
  protected readonly actionLabel = computed(() => {
    switch (this.action()) {
      case 'ask':
        return this.i18n.t('plan.search.act.ask');
      case 'warn':
        return this.i18n.t('plan.search.act.warn');
      case 'enrol':
        return this.i18n.t('plan.search.act.enrol');
      default:
        return '';
    }
  });
  /** The warnings a pick would be saved with, before the tap. */
  protected readonly warnings = computed(() => {
    const i = this.info();
    return i && !i.enrolment ? warningLines(this.i18n, i.warnings, i.rules, i.clashWith) : [];
  });
  /** The status line under the title of the action bar after the student's own action. */
  protected readonly status = computed(() => {
    const d = this.done();
    return d ? this.i18n.t(d === 'asked' ? 'plan.info.done.asked' : 'plan.info.done.in', { title: this.title() }) : '';
  });

  constructor() {
    effect(() => {
      const id = this.id();
      this.api.changes();
      untracked(() => void this.load(id));
    });
  }

  private async load(id: string): Promise<void> {
    const mine = ++this.asked;
    try {
      const answer = await this.api.offeringInfo(id);
      if (mine !== this.asked) return;
      this.info.set(answer);
      this.failed.set(false);
      this.notFound.set(false);
    } catch (e) {
      if (mine !== this.asked) return;
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) this.notStudent.set(true);
      else if (e instanceof GrpcError && e.code === GrpcStatus.NOT_FOUND) this.notFound.set(true);
      else this.failed.set(true);
    }
  }

  /** The action: a pick without a warning is saved; one with a warning opens the sheet. */
  protected async enrol(note = ''): Promise<void> {
    const i = this.info();
    if (!i || this.busy() || !this.action()) return;
    if (this.action() === 'warn' && !this.sheet()) {
      this.sheet.set(true);
      return;
    }
    const ask = (i.offering?.fields?.maxParticipants ?? 0) > 0 && i.warnings.length === 0;
    await this.change(async () => {
      await this.api.enrol(crypto.randomUUID(), i.offering!.id, '', note);
      this.done.set(i.warnings.length > 0 ? '' : ask ? 'asked' : 'enrolled');
      this.removed.set('');
    });
    this.sheet.set(false);
  }

  /** *Aus dem Plan entfernen*: removes the enrolment; the toast offers *Rückgängig*. */
  protected async remove(): Promise<void> {
    const i = this.info();
    if (!i?.enrolment || this.busy() || !this.canPick()) return;
    const id = i.enrolment.id;
    await this.change(async () => {
      await this.api.withdraw(crypto.randomUUID(), id);
      this.done.set('');
      this.removed.set(this.title());
    });
  }

  protected async undo(): Promise<void> {
    const i = this.info();
    if (!i || this.busy()) return;
    await this.change(async () => {
      await this.api.enrol(crypto.randomUUID(), i.offering!.id, '');
      this.removed.set('');
    });
  }

  private async change(call: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    try {
      await call();
      this.error.set(false);
    } catch {
      this.error.set(true);
    } finally {
      this.busy.set(false);
    }
    await this.load(this.id());
  }
}

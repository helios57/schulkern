import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import {
  CompletionStatus,
  GetMyCompletionsResponse,
  MyCompletion,
  MyEpochCompletions,
} from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { chosenChild } from '../../../core/shell/children-event';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { date } from '../teacher/offering-labels';
import { MyCompletionsApi } from './my-completions.api';
import {
  againstRequired,
  countsAsDone,
  levelKey,
  percentText,
  stateKey,
  stateTone,
  tileOf,
  upgradeText,
} from './my-completions';
import { PlanApi } from './plan.api';

/**
 * *Meine Abschlüsse* (board Completions, slice 2F.3; UJ-15.S20, UJ-02.S7): the student, or the child a guardian looks at, sees three
 * tiles (the epochs and *Schuljahr bisher*) with the WS completed of the WS enrolled and the modules completed, and per epoch each
 * module with its teachers, WS, state, *Tests · Aufträge* and the teacher's comment. A completion a teacher saves appears live.
 */
@Component({
  selector: 'sk-my-completions-page',
  imports: [Chip, Icon, RouterLink],
  templateUrl: './my-completions.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MyCompletionsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MyCompletionsApi);
  protected readonly plan = inject(PlanApi);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  protected readonly data = signal<GetMyCompletionsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  /** The epoch of the notice she came from (`?epoch=<ID>`): the page shows its school year; empty for the current one. */
  private readonly asked = signal(inject(ActivatedRoute).snapshot.queryParamMap.get('epoch') ?? '');
  /** The epoch the person picked (its ID); empty for the latest that has started. */
  private readonly picked = signal(this.asked());
  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));

  protected readonly epochs = computed(() => this.data()?.epochs ?? []);
  protected readonly current = computed<MyEpochCompletions | undefined>(
    () => this.epochs().find((e) => e.epoch?.id === this.picked()) ?? this.epochs().at(-1),
  );
  /** The child a guardian looks at. */
  protected readonly child = computed(() => this.plan.children().find((c) => c.studentId === this.plan.child()));
  protected readonly title = computed(() =>
    this.child()
      ? this.i18n.t('plan.cp.title.child', { first: this.child()!.firstName })
      : this.i18n.t('plan.cp.title.own'),
  );
  protected readonly over = computed(() => {
    const d = this.data();
    if (!d) return '';
    const y = d.yearFirst && d.yearLast ? `${d.yearFirst.year}/${String(d.yearLast.year).slice(-2)}` : '';
    return [
      y ? this.i18n.t('plan.cp.over.year', { year: y }) : '',
      d.className,
      d.coachName ? this.i18n.t('plan.cp.over.coach', { name: d.coachName }) : '',
    ]
      .filter((p) => p)
      .join(' · ');
  });
  /** The tiles: one per epoch that has started, then the school year. */
  protected readonly tiles = computed(() => {
    const d = this.data();
    if (!d) return [];
    const mark = (label: string, key: string, t: Parameters<typeof tileOf>[0]) => {
      const v = tileOf(t, this.decimal());
      return {
        key,
        label,
        ...v,
        modulesText: this.i18n.t(v.modules === 1 ? 'plan.cp.tile.module.one' : 'plan.cp.tile.modules', {
          done: v.modulesDone,
          n: v.modules,
        }),
        wsText: this.i18n.t('plan.cp.tile.ws', { done: v.done, enrolled: v.enrolled }),
      };
    };
    return [
      ...d.epochs.map((e) =>
        mark(this.i18n.t('plan.cp.tile.epoch', { n: e.epoch?.number ?? 0 }), `${e.epoch?.number}`, e.totals),
      ),
      mark(this.i18n.t('plan.cp.tile.year'), 'year', d.year),
    ];
  });
  protected readonly listTitle = computed(() => {
    const e = this.current()?.epoch;
    return e
      ? this.i18n.t('plan.cp.list.title', {
          n: e.number,
          from: date(e.dates?.firstDay, false),
          to: date(e.dates?.lastDay, true),
        })
      : '';
  });
  /** What is open in the epoch (slice 2F.10): all recorded, or how many are open and when the notice comes; empty without a module. */
  protected readonly standing = computed(() => {
    const e = this.current();
    if (!e || e.withSheet === 0) return undefined;
    const first = this.child()?.firstName;
    const n = e.epoch?.number ?? 0;
    if (e.open === 0)
      return {
        open: false,
        title: '',
        text: first ? this.i18n.t('plan.cp.all.child', { first, n }) : this.i18n.t('plan.cp.all.own', { n }),
      };
    return {
      open: true,
      title: this.i18n.t(e.open === 1 ? 'plan.cp.some.one' : 'plan.cp.some', { n: e.open }),
      text: this.i18n.t(first ? 'plan.cp.some.child' : 'plan.cp.some.own'),
    };
  });
  /** The module whose sheet is open (its enrolment or self module ID); empty for none. */
  private readonly opened = signal('');
  /** The read-only sheet *Ansehen* of the open module: it follows the list, so a rating saved by the teacher shows live. */
  protected readonly sheet = computed(() => {
    const r = (this.current()?.rows ?? []).find((x) => (x.enrolmentId || x.selfModuleId) === this.opened());
    if (!r) return undefined;
    const t = (k: I18nKey, p?: Record<string, string | number>) => this.i18n.t(k, p);
    const of = (p: number, req: number) => t('plan.cp.sheet.of', { percent: p, required: req });
    const kv: { key: string; label: string; value: string }[] = [
      { key: 'teacher', label: t('plan.cp.sheet.teacher'), value: r.teachers || '–' },
    ];
    if (!r.selfModuleId) {
      kv.push(
        {
          key: 'assessed',
          label: t('plan.cp.sheet.assessed'),
          value: r.assessedOn ? date(r.assessedOn, true) : t('plan.cp.sheet.noassessment'),
        },
        {
          key: 'tests',
          label: t('plan.cp.sheet.tests'),
          value: againstRequired(r.testsPercent, r.requiredPercent, of),
        },
      );
      r.upgrades.forEach((u, i) =>
        kv.push({
          key: `upgrade-${i + 1}`,
          label: t('plan.cp.sheet.upgrade', { n: i + 1 }),
          value: upgradeText(u, (d) => date(d, true)),
        }),
      );
      kv.push({
        key: 'tasks',
        label: t('plan.cp.sheet.tasks'),
        value: r.assignmentsPercent === undefined ? '–' : `${r.assignmentsPercent} %`,
      });
    }
    kv.push({ key: 'comment', label: t('plan.cp.sheet.comment'), value: r.comment || '–' });
    if (r.recordedByName) {
      kv.push({
        key: 'by',
        label: t('plan.cp.sheet.by'),
        value: r.recordedOn ? `${r.recordedByName} · ${date(r.recordedOn, true)}` : r.recordedByName,
      });
    }
    const first = this.child()?.firstName;
    return {
      row: r,
      title: r.selfModuleId ? t('plan.cp.self', { title: r.title }) : r.title,
      tone: stateTone(r.status),
      done: countsAsDone(r.status),
      not: r.status === CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED,
      state: t(stateKey(r)),
      kv,
      selfWord: first ?? t('plan.cp.sheet.you'),
      goals: r.goals.map((g, i) => ({
        n: i + 1,
        text: g.text,
        teacher: g.level ? t(levelKey(g.level)) : '–',
        own: g.selfLevel ? t(levelKey(g.selfLevel)) : '–',
      })),
    };
  });
  protected readonly rows = computed(() =>
    (this.current()?.rows ?? []).map((r) => ({
      row: r,
      title: r.selfModuleId ? this.i18n.t('plan.cp.self', { title: r.title }) : r.title,
      ws: r.workloadTenths > 0 ? String(r.workloadTenths / 10).replace('.', this.decimal()) : '–',
      state: this.i18n.t(stateKey(r)),
      tone: stateTone(r.status),
      done: countsAsDone(r.status),
      not: r.status === CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED,
      open: !r.noSheet && r.status === CompletionStatus.COMPLETION_STATUS_UNSPECIFIED,
      percent: percentText(r.testsPercent, r.assignmentsPercent),
      comment: r.comment || '–',
    })),
  );

  constructor() {
    const student = this.route.snapshot.queryParamMap.get('student') ?? '';
    if (student) this.plan.child.set(student);
    effect(() => {
      this.api.changes();
      this.plan.changes();
      untracked(() => void this.load());
    });
  }

  protected pickEpoch(id: string): void {
    this.picked.set(id);
    this.opened.set('');
  }

  protected isOpen(r: MyCompletion): boolean {
    return (r.enrolmentId || r.selfModuleId) === this.opened();
  }

  /** Opens the sheet of a module, or closes it when it is open already. */
  protected toggle(r: MyCompletion): void {
    const key = r.enrolmentId || r.selfModuleId;
    this.opened.set(this.opened() === key ? '' : key);
  }

  /** *Schliessen*: the sheet goes and the focus returns to the *Ansehen* of its row. */
  protected close(): void {
    const key = this.opened();
    this.opened.set('');
    this.host.nativeElement.querySelector<HTMLElement>(`[data-e2e="cp.row.open"][data-key="${key}"]`)?.focus();
  }

  protected selectChild(studentId: string): void {
    if (studentId === this.plan.child()) return;
    this.plan.child.set(studentId);
    chosenChild(this.router, this.route, studentId);
    this.asked.set('');
    this.picked.set('');
    this.opened.set('');
    this.data.set(undefined);
    void this.load();
  }

  /** Counts the loads: only the answer of the last one is shown, so never what belongs to another child or epoch. */
  private loads = 0;

  private async load(): Promise<void> {
    const mine = ++this.loads;
    try {
      await this.plan.ensureChildren();
      const data = await this.api.mine(this.plan.child(), this.asked());
      if (mine !== this.loads) return;
      this.data.set(data);
      this.failed.set(false);
    } catch (e) {
      if (mine !== this.loads) return;
      console.warn('the completions did not load', e);
      this.failed.set(true);
    }
  }
}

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
import { RouterLink } from '@angular/router';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import { TeacherYear, YearModule } from '../../../../gen/schulkern/epochs/v1/reports';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { BackLink } from '../../../core/back-link';
import { Chip, type ChipTone } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { PrintButton } from '../exports/print-button';
import { lookOf, yearLabel } from './report';
import { ReportsApi } from './reports.api';

/**
 * *Meine Schülerinnen und Schüler im Schuljahr* (boards Modules and CoachReports, slice 2G.6; REQ-CUST-ACAD-026; UJ-16.S27, E14): everybody with an
 * enrolment in an offering of a teacher, with the modules of each epoch, their status and comment or the feedback, and the list as a CSV. A
 * teacher opens it from *Meine Module* with her own students, the school admin from *Auswertungen*; both pick any teacher.
 */
@Component({
  selector: 'sk-teacher-year-page',
  imports: [BackLink, Chip, Icon, PeopleSearch, PrintButton, RouterLink],
  providers: [ReportsApi],
  templateUrl: './teacher-year.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TeacherYearPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ReportsApi);
  private readonly session = inject(SessionStore);
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly data = signal<TeacherYear | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly search = new ListSearch();
  private readonly teacher = signal('');
  /** One epoch of the year; empty for all. */
  protected readonly epoch = signal('');
  /** The choice whose list is on the screen. */
  private last = { teacher: '', epoch: '' };
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  /** Counts the requests, so a slow answer never replaces a newer one. */
  private turn = 0;

  protected readonly year = computed(() => yearLabel(this.i18n, this.data()?.yearFirst, this.data()?.yearLast));
  protected readonly teacherId = computed(() => this.data()?.teacher?.userId ?? '');
  /** The list opens with the caller's own students; the title names any other teacher. */
  protected readonly title = computed(() => {
    const name = this.data()?.teacher?.name;
    return !name || (!this.admin() && !this.teacher())
      ? this.i18n.t('reports.students.own')
      : this.i18n.t('reports.students.of', { name });
  });
  protected readonly count = computed(() => {
    const n = this.shown().length;
    return this.i18n.t(n === 1 ? 'reports.school.count.one' : 'reports.school.count', { n });
  });
  protected readonly shown = computed(() =>
    this.search.find(this.data()?.students ?? [], (s) => [s.name, s.className, s.coachName]),
  );
  protected readonly rows = computed(() => {
    const d = this.data();
    const numbers = new Map((d?.epochs ?? []).map((e) => [e.id, e.number]));
    return this.shown().map((s) => ({
      id: s.studentId,
      name: s.name,
      meta: [s.className, s.coachName ? this.i18n.t('reports.coach', { name: s.coachName }) : '']
        .filter((p) => p)
        .join(' · '),
      modules: s.modules.map((m) => ({
        epoch: this.i18n.t('reports.epoch', { n: numbers.get(m.epochId) ?? 0 }),
        title: `${m.title} · ${m.code}`,
        text: m.comment,
        ...this.look(m),
      })),
    }));
  });
  /** The general parts of the feedback, each once with its offering. */
  protected readonly general = computed(() => {
    const d = this.data();
    const numbers = new Map((d?.epochs ?? []).map((e) => [e.id, e.number]));
    const modules = (d?.students ?? []).flatMap((s) => s.modules);
    return (d?.generalTexts ?? []).map((t) => {
      const m = modules.find((x) => x.offeringId === t.offeringId);
      const epoch = this.i18n.t('reports.epoch', { n: numbers.get(m?.epochId ?? '') ?? 0 });
      return { id: t.offeringId, title: `${epoch} · ${m?.title ?? ''}`, text: t.text };
    });
  });
  protected readonly epochs = computed(() => this.data()?.epochs ?? []);
  protected readonly csv = (): Promise<ExportFile> => this.api.teacherYearCsv(this.teacherId(), this.epoch());

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private look(m: YearModule): { state: string; tone: ChipTone } {
    if (m.withdrawn) return { state: this.i18n.t('reports.uncounted.withdrawn.nohours'), tone: 'neutral' };
    if (m.feedback) return { state: this.i18n.t('reports.students.feedback'), tone: 'primary' };
    const look = lookOf(m.status);
    return { state: this.i18n.t(look.key), tone: look.tone };
  }

  protected pick(event: Event): void {
    this.teacher.set((event.target as HTMLSelectElement).value);
    void this.load();
  }

  protected pickEpoch(event: Event): void {
    this.epoch.set((event.target as HTMLSelectElement).value);
    void this.load();
  }

  private async load(): Promise<void> {
    const turn = ++this.turn;
    const asked = { teacher: this.teacher(), epoch: this.epoch() };
    try {
      const answer = await this.api.teacherYear(asked.teacher, asked.epoch);
      if (turn !== this.turn) return;
      this.data.set(answer);
      this.last = asked;
      this.failed.set(false);
    } catch (e) {
      if (turn !== this.turn) return;
      console.warn('the students of the year did not load', e);
      this.failed.set(true);
      // The list on the screen stays, and the choice goes back to it.
      this.teacher.set(this.last.teacher);
      this.epoch.set(this.last.epoch);
      for (const [id, value] of [
        ['ty.teacher', this.teacherId()],
        ['ty.epoch', this.last.epoch],
      ]) {
        const select = this.host.nativeElement.querySelector<HTMLSelectElement>(`[data-e2e="${id}"]`);
        if (select) select.value = value!;
      }
    }
  }
}

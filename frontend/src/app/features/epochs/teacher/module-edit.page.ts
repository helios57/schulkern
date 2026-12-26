import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subject } from '../../../../gen/schulkern/core/v1/settings';
import { Module, ModuleKind, ModuleRule, RuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { injectOwnNavigation } from '../../../core/own-navigation';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { BackLink } from '../../../core/back-link';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { gradePick } from '../../../core/people/labels';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { OfferingType } from '../../../../gen/schulkern/epochs/v1/offerings';
import { KindsApi } from '../office/kinds.api';
import { artFields, artOf, artOptions, offeredArts, sameArt } from './arts';
import { KINDS, WORKLOADS, hours, kindName, noHours } from './labels';
import { ModulesApi } from './modules.api';
import { RULE_GRADES, agreementRule, cyclePath, gradeRule, moduleRule, ruleText } from './rules';

type AddKind = 'grade' | 'module' | 'agreement';

/** The value of the subject choice *ohne Fach*. */
const NO_SUBJECT = '';

/** The most learning goals and the longest goal (DATA-MODEL §4, UJ-14.E10). */
const MAX_GOALS = 15;
const MAX_GOAL = 200;

/** What stands in the form. */
interface Entries {
  title: string;
  subject: string;
  kind: ModuleKind;
  art: string;
  workload: number;
  description: string;
  criteria: string;
  goals: readonly string[];
  info: string;
  rules: readonly ModuleRule[];
  excluded: boolean;
}

/** The fields of the form that need a correction (UJ-14.E1, E10). */
interface FormErrors {
  title?: I18nKey;
  description?: I18nKey;
  /** The positions of the learning goals longer than 200 characters. */
  goals?: number[];
}

/**
 * A module in one short form (board ModuleEdit; slice 2A.2, UJ-14.S1, E1, E6, E21): title, subject,
 * *Modulform*, weekly hours (none for *Blockzeit* and *Angebot*) and description, all required; the code is generated when
 * it is first saved and shown read-only under *Weitere Angaben*. The route /modules/new creates, the
 * route /modules/:id edits. *Mehr zum Modul* (slice 2A.6, UJ-14.E10): completion criteria, at most 15
 * learning goals of at most 200 characters and additional information, all optional. Rules (slice
 * 2A.3, UJ-14.S3, S4, UJ-02.E3): a grade range, the modules to have attended and *Nur nach Absprache*;
 * they never block anyone, only a prerequisite that would lead back to this module is refused. *Art* (wishes 184 and
 * 354, UJ-14.S34): one of the names the time grids have for the Modulform; every offering takes it over. A Modulform without weekly
 * hours that takes them from confirmed plans is saved only with a reason (UJ-14.E36).
 * The form of an existing module shows once the module is there, so nothing typed is replaced by what was still loading.
 */
@Component({
  selector: 'sk-module-edit-page',
  imports: [RouterLink, Button, Field, Input, Icon, BackLink],
  templateUrl: './module-edit.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ModuleEditPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ModulesApi);
  private readonly router = inject(Router);
  private readonly go = injectOwnNavigation();
  private readonly kindsApi = inject(KindsApi);

  private readonly route = inject(ActivatedRoute).snapshot;
  /** The module's ID; empty on /modules/new. */
  protected readonly id: string = this.route.paramMap.get('id') ?? '';
  protected readonly kinds = KINDS;
  protected readonly workloads = WORKLOADS;
  protected readonly value = value;
  protected readonly noSubject = NO_SUBJECT;
  protected readonly hours = (tenths: number) => hours(this.i18n, tenths);

  protected readonly subjects = signal<readonly Subject[]>([]);
  /** The module as saved; null while new or loading. */
  protected readonly module = signal<Module | null>(null);
  protected readonly failed = signal(false);

  protected readonly title = signal('');
  protected readonly subject = signal('');
  /** The choice opens once the subjects are there: a new module begins with the first one, and that never replaces what somebody chose. */
  protected readonly subjectsKnown = signal(false);
  private readonly subjectsAsked: Promise<void>;
  protected readonly kind = signal<ModuleKind>(ModuleKind.MODULE_KIND_GUIDED);
  protected readonly workload = signal(20);
  /** The *Arten* of every time grid; the field *Art* offers the names of those of the chosen Modulform. */
  private readonly types = signal<readonly OfferingType[]>([]);
  /** The Art the offerings take over (arts.ts); empty for none. */
  protected readonly art = signal('');
  protected readonly arts = computed(() =>
    artOptions(this.types(), this.kind(), kindName(this.i18n, this.kind()), this.art()),
  );
  protected readonly sameArt = sameArt;
  /** The name of an Art no time grid has any more, as the server refused it; empty otherwise. */
  protected readonly artGone = signal('');
  /** The students whose confirmed plan loses weekly hours; the save waits for a reason (UJ-14.E36). */
  protected readonly loss = signal(0);
  protected readonly reason = signal('');
  protected readonly description = signal('');
  protected readonly criteria = signal('');
  protected readonly goals = signal<readonly string[]>([]);
  protected readonly info = signal('');
  /** *Zählt nicht in der Auswertung* (slice 2G.6). */
  protected readonly excluded = signal(false);
  /** *Mehr zum Modul* open. */
  protected readonly about = signal(false);
  protected readonly maxGoals = MAX_GOALS;

  /** The rules as edited; saved with the module. */
  protected readonly rules = signal<readonly ModuleRule[]>([]);
  private savedRules = '[]';
  /** The form as it stands: another object as soon as anything in it changes, so a save knows whether somebody typed on meanwhile. */
  private readonly entries = computed<Entries>(() => ({
    title: this.title(),
    subject: this.subject(),
    kind: this.kind(),
    art: this.art(),
    workload: this.workload(),
    description: this.description(),
    criteria: this.criteria(),
    goals: this.goals(),
    info: this.info(),
    excluded: this.excluded(),
    rules: this.rules(),
  }));
  /** What was typed on /modules/new while the module was being created: this page goes on with it. */
  private readonly typedOn = this.typedWhileCreating();
  /** Every module of the school, for the choice of a required module and the cycle check. */
  private readonly catalog = signal<readonly Module[]>([]);
  protected readonly adding = signal(false);
  protected readonly addKind = signal<AddKind>('grade');
  protected readonly addFrom = signal(10);
  protected readonly addTo = signal(11);
  protected readonly addModule = signal('');
  protected readonly ruleGrades = RULE_GRADES;
  protected readonly addKinds: readonly { kind: AddKind; name: I18nKey; example: I18nKey }[] = [
    { kind: 'grade', name: 'modules.rules.add.grade', example: 'modules.rules.example.grade' },
    { kind: 'module', name: 'modules.rules.add.module', example: 'modules.rules.example.module' },
    { kind: 'agreement', name: 'modules.rules.add.agreement', example: 'modules.rules.example.agreement' },
  ];
  protected kindKey(r: ModuleRule): I18nKey {
    return r.kind === RuleKind.RULE_KIND_GRADE_RANGE
      ? 'modules.rules.kind.grade'
      : r.kind === RuleKind.RULE_KIND_PREREQUISITE
        ? 'modules.rules.kind.module'
        : 'modules.rules.kind.agreement';
  }
  protected readonly gradeLabel = (g: number) => gradePick(this.i18n, g);
  protected readonly ruleText = (r: ModuleRule) => ruleText(this.i18n, r);

  /** The modules the next rule may require: not this one, not one that is already required. */
  protected readonly moduleOptions = computed(() => {
    const used = new Set(this.rules().map((r) => r.requiredModuleId));
    return this.catalog().filter((m) => m.id !== this.id && !used.has(m.id));
  });
  protected readonly draft = computed<ModuleRule | null>(() => {
    switch (this.addKind()) {
      case 'grade':
        return gradeRule(this.addFrom(), this.addTo());
      case 'agreement':
        return agreementRule();
      default: {
        const m = this.moduleOptions().find((x) => x.id === (this.addModule() || this.moduleOptions()[0]?.id));
        return m ? moduleRule(m) : null;
      }
    }
  });
  protected readonly draftText = computed(() => {
    const d = this.draft();
    return d ? ruleText(this.i18n, d) : '';
  });
  /** The text naming the circle, per rule (null for a rule without one): UJ-02.E3. */
  protected readonly cycles = computed(() => {
    const own = this.rules()
      .filter((r) => r.kind === RuleKind.RULE_KIND_PREREQUISITE)
      .map((r) => r.requiredModuleId);
    const titles = new Map(this.catalog().map((m) => [m.id, m.title]));
    return this.rules().map((r) => {
      if (!this.id || r.kind !== RuleKind.RULE_KIND_PREREQUISITE) return null;
      const path = cyclePath(this.id, r.requiredModuleId, own, this.catalog());
      if (!path) return null;
      const via = path.slice(1).map((id) => '«' + (titles.get(id) ?? '') + '»');
      const params = {
        module: r.requiredModuleTitle,
        self: this.module()?.title ?? this.title(),
        via: via.join(' und '),
      };
      return this.i18n.t(via.length > 0 ? 'modules.rules.cycle.via' : 'modules.rules.cycle.direct', params);
    });
  });
  protected readonly hasCycle = computed(() => this.cycles().some((c) => c !== null));

  /** *Modul löschen*: the confirmation is shown (slice 2A.9). */
  protected readonly confirmDelete = signal(false);
  protected readonly more = signal(false);
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  /** The line under the actions: saved, or the server's refusal. */
  protected readonly status = signal<I18nKey | null>(
    this.route.queryParamMap.get('saved') ? 'modules.form.saved' : null,
  );
  protected readonly failedSave = signal(false);
  /** What the failed save says: the general text, or which epochs keep the module from becoming an *Angebot*. */
  protected readonly failedText = signal('');
  /** One key per save: a repeated click or a retry after a lost answer saves once. */
  private key = crypto.randomUUID();

  protected readonly noHours = computed(() => noHours(this.kind()));
  protected readonly kindHelp = computed(() => KINDS.find((k) => k.kind === this.kind())?.help ?? KINDS[0].help);
  /** New, or the caller may change it (her own; the school admin every one). */
  protected readonly editable = computed(() => !this.id || !!this.module()?.editable);
  protected readonly archived = computed(() => !!this.module()?.archived);

  protected readonly errors = computed(() => {
    const e: FormErrors = {};
    if (!this.title().trim()) e.title = 'modules.form.title.error';
    if (!this.description().trim()) e.description = 'modules.form.description.error';
    const long = this.goals().flatMap((g, i) => ([...g.trim()].length > MAX_GOAL ? [i] : []));
    if (long.length > 0) e.goals = long;
    return e;
  });

  /** The line under *Mehr zum Modul*: "Abschlusskriterien · 3 Lernziele · Zusatzinformationen · alles freiwillig". */
  protected readonly aboutLine = computed(() => {
    const n = this.goals().filter((g) => g.trim()).length;
    return this.i18n.t('modules.form.about.line', {
      goals: n === 1 ? this.i18n.t('modules.form.goals.one') : this.i18n.t('modules.form.goals.other', { n }),
    });
  });

  constructor() {
    this.subjectsAsked = this.api
      .subjects()
      .then(
        (subjects) => {
          this.subjects.set(subjects);
          if (!this.id && subjects.length > 0 && this.subject() === '') this.subject.set(subjects[0].id);
        },
        (error: unknown) => console.warn('the subjects did not load', error),
      )
      .finally(() => this.subjectsKnown.set(true));
    void this.api.all().then(
      (all) => {
        this.catalog.set(all);
        this.addModule.set('');
      },
      (error: unknown) => console.warn('the catalog did not load', error),
    );
    void this.loadKinds();
    if (this.id) {
      void this.api.get(this.id).then(
        (m) => {
          if (m) this.take(m);
          if (m && this.typedOn) this.put(this.typedOn);
        },
        (error: unknown) => {
          console.warn('the module did not load', error);
          this.failed.set(true);
        },
      );
    }
  }

  private loadKinds(): Promise<void> {
    return this.kindsApi.list('').then(
      (types) => this.types.set(types),
      (error: unknown) => console.warn('the kinds did not load', error),
    );
  }

  private typedWhileCreating(): Entries | undefined {
    const from = this.router.getCurrentNavigation();
    // Only right after the creation: back to this page later, the saved module counts.
    return from?.trigger === 'imperative' ? (from.extras.state as { typed?: Entries } | undefined)?.typed : undefined;
  }

  /** The module as it is saved; the form shows it unless `typed` says that somebody typed on since the save began. */
  private take(m: Module, typed = false): void {
    this.module.set(m);
    this.savedRules = JSON.stringify(m.rules.map((r) => this.ruleKey(r)));
    if (typed) return;
    this.put({
      title: m.title,
      subject: m.subjectId,
      kind: m.kind,
      art: artOf(m),
      workload: m.workloadTenths || 20,
      description: m.description,
      criteria: m.completionCriteria,
      goals: m.learningGoals,
      info: m.additionalInfo,
      excluded: m.excludedFromEvaluation,
      rules: m.rules,
    });
  }

  private put(e: Entries): void {
    this.title.set(e.title);
    this.subject.set(e.subject);
    this.kind.set(e.kind);
    this.art.set(e.art);
    this.workload.set(e.workload);
    this.description.set(e.description);
    this.criteria.set(e.criteria);
    this.goals.set(e.goals);
    this.info.set(e.info);
    this.excluded.set(e.excluded);
    this.rules.set(e.rules);
  }

  private ruleKey(r: ModuleRule): string {
    return [r.kind, r.gradeFrom, r.gradeTo, r.requiredModuleId].join(':');
  }

  protected openAdd(): void {
    this.addModule.set('');
    this.adding.set(true);
  }

  /** A second grade rule replaces the first, so does a second agreement (UJ-14.S3). */
  protected addRule(): void {
    const d = this.draft();
    if (!d) return;
    this.rules.update((list) =>
      [...list.filter((r) => d.kind === RuleKind.RULE_KIND_PREREQUISITE || r.kind !== d.kind), d].sort(
        (a, b) => a.kind - b.kind || a.requiredModuleTitle.localeCompare(b.requiredModuleTitle),
      ),
    );
    this.adding.set(false);
    this.status.set(null);
  }

  protected removeRule(i: number): void {
    this.rules.update((list) => list.filter((_, j) => j !== i));
    this.status.set(null);
  }

  protected setGoal(i: number, text: string): void {
    this.goals.update((list) => list.map((g, j) => (j === i ? text : g)));
    this.status.set(null);
  }

  protected addGoal(): void {
    if (this.goals().length < MAX_GOALS) this.goals.update((list) => [...list, '']);
  }

  /** Moves a learning goal one place up (-1) or down (1): the goals are read in this order. */
  protected moveGoal(i: number, by: -1 | 1): void {
    const j = i + by;
    if (j < 0 || j >= this.goals().length) return;
    this.goals.update((list) => list.map((g, k) => (k === i ? list[j]! : k === j ? list[i]! : g)));
    this.status.set(null);
  }

  protected removeGoal(i: number): void {
    this.goals.update((list) => list.filter((_, j) => j !== i));
    this.status.set(null);
  }

  /** Another Modulform has other *Arten*: the chosen one starts over, unless the new one has the same name too. */
  protected setKind(raw: string): void {
    this.kind.set(Number(raw) as ModuleKind);
    if (!offeredArts(this.types(), this.kind(), '').some((o) => sameArt(o.value, this.art()))) this.setArt('');
    this.loss.set(0);
    this.status.set(null);
  }

  protected setArt(art: string): void {
    this.art.set(art);
    this.artGone.set('');
    this.status.set(null);
  }

  /** *Modul löschen*, confirmed (UJ-14.S23): the module is gone and the page goes back to the list. */
  protected async deleteModule(): Promise<void> {
    if (this.saving()) return;
    this.failedText.set('');
    this.saving.set(true);
    this.failedSave.set(false);
    try {
      await this.api.deleteModule(this.key, this.id);
      await this.router.navigate(['/modules'], { replaceUrl: true });
    } catch (error) {
      console.warn('deleting the module failed', error);
      this.failedSave.set(true);
      this.confirmDelete.set(false);
    } finally {
      this.saving.set(false);
    }
  }

  /** *Archivieren* and *Wiederherstellen* (UJ-14.E14): the page shows the module's new state. */
  protected async setArchived(archive: boolean): Promise<void> {
    if (this.saving()) return;
    this.failedText.set('');
    this.saving.set(true);
    this.failedSave.set(false);
    try {
      const m = archive
        ? await this.api.archiveModule(this.key, this.id)
        : await this.api.restoreModule(this.key, this.id);
      this.key = crypto.randomUUID();
      if (m) this.module.set(m);
    } catch (error) {
      console.warn('archiving the module failed', error);
      this.failedSave.set(true);
    } finally {
      this.saving.set(false);
    }
  }

  /** The epochs an offering without a fixed time keeps from the Modulform *Angebot* (UJ-14.E33); empty for another failure. */
  private refusal(error: unknown): string {
    const reason = 'offer_needs_time:';
    if (
      !(error instanceof GrpcError) ||
      error.code !== GrpcStatus.FAILED_PRECONDITION ||
      !error.message.startsWith(reason)
    )
      return '';
    const epochs = error.message.slice(reason.length).split(',');
    return this.i18n.t(epochs.length === 1 ? 'modules.form.offerNeedsTime.one' : 'modules.form.offerNeedsTime.many', {
      epochs: epochs.join(', '),
    });
  }

  protected async save(): Promise<void> {
    if (this.saving()) return;
    this.tried.set(true);
    this.status.set(null);
    this.failedSave.set(false);
    this.artGone.set('');
    if (this.hasCycle()) {
      this.status.set('modules.rules.cycle.status');
      return;
    }
    if (Object.keys(this.errors()).length > 0) {
      if (this.errors().goals) this.about.set(true);
      return;
    }
    if (this.loss() > 0 && !this.reason().trim()) return;
    this.saving.set(true);
    await this.subjectsAsked;
    const sent = this.entries();
    const fields = {
      title: this.title().trim(),
      subjectId: this.subject(),
      kind: this.kind(),
      workloadTenths: this.noHours() ? 0 : this.workload(),
      description: this.description().trim(),
      completionCriteria: this.criteria().trim(),
      learningGoals: this.goals()
        .map((g) => g.trim())
        .filter((g) => g),
      additionalInfo: this.info().trim(),
      excludedFromEvaluation: this.excluded(),
      code: this.module()?.code ?? '',
      ...artFields(this.art()),
    };
    try {
      if (!this.id) {
        const m = await this.api.create(this.key, fields);
        if (m && sent.rules.length > 0) await this.api.setRules(crypto.randomUUID(), m.id, [...sent.rules]);
        if (m)
          await this.go(() => {
            const typed = this.entries() === sent ? undefined : this.entries();
            const queryParams = typed ? {} : { saved: 1 };
            return { commands: ['/modules', m.id], extras: { queryParams, replaceUrl: true, state: { typed } } };
          });
        return;
      }
      // The fields first: a save the server holds back writes nothing at all, the rules included.
      const answer = await this.api.update(this.key, this.id, fields, this.loss() > 0 ? this.reason().trim() : '');
      if (answer.warnings.length > 0) {
        this.loss.set(answer.affectedStudents);
        this.reason.set('');
        return;
      }
      this.key = crypto.randomUUID();
      let m = answer.module;
      if (JSON.stringify(sent.rules.map((r) => this.ruleKey(r))) !== this.savedRules) {
        m = await this.api.setRules(crypto.randomUUID(), this.id, [...sent.rules]);
      }
      this.loss.set(0);
      this.reason.set('');
      // Typed on while the save ran: that stays in the form, and nothing says it is saved.
      const typed = this.entries() !== sent;
      if (m) this.take(m, typed);
      if (!typed) this.status.set('modules.form.saved');
    } catch (error) {
      console.warn('saving the module failed', error);
      if (error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT && error.message === 'type_label') {
        // The school renamed or removed the Art meanwhile: everything typed stays, and the list shows today's Arten.
        this.artGone.set(this.arts().find((o) => sameArt(o.value, this.art()))?.text ?? '');
        await this.loadKinds();
        return;
      }
      this.failedText.set(this.refusal(error));
      this.failedSave.set(true);
    } finally {
      this.saving.set(false);
    }
  }
}

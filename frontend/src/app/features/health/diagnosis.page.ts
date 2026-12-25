import { ChangeDetectionStrategy, Component, inject, viewChild } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import { BackLink } from '../../core/back-link';
import { I18n } from '../../core/i18n/i18n';
import { Leave, LeaveQuestion } from '../../core/leave';
import { Button } from '../../ui/button';
import { DiagnosisCard } from './diagnosis-card';

/** *Diagnosen* of one child for the staff (boards Diagnosis, DiagnosisPhone; slice 9B.17; UJ-06.S85, S86, S88): what the list, a child's page and a notice open. */
@Component({
  selector: 'sk-diagnosis-page',
  imports: [BackLink, Button, DiagnosisCard, LeaveQuestion, RouterLink],
  providers: [Leave],
  template: `
    <header class="sk-pagehead">
      <div>
        <a sk-back skButton variant="ghost" class="sk-btn--flush sk-self-start" routerLink="/lists/diagnoses">{{
          i18n.t('health.diagnoses.title')
        }}</a>
        <h1 class="sk-h1" data-e2e="diagnosis.child">{{ card()?.name() || i18n.t('health.diagnosis.title') }}</h1>
      </div>
    </header>
    <sk-leave />
    <sk-diagnosis [studentId]="id()" />
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DiagnosisPage {
  protected readonly i18n = inject(I18n);
  private readonly leave = inject(Leave);
  protected readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });
  protected readonly card = viewChild(DiagnosisCard);

  constructor() {
    this.leave.watch({ dirty: () => this.card()?.typed() ?? false, discard: () => this.card()?.close() });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }
}

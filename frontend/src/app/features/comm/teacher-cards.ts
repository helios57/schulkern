import { ChangeDetectionStrategy, Component } from '@angular/core';
import { AwayCard } from './away-card';
import { QuietCard } from './quiet-card';

/** What a teacher sets for her messages in her account: the quiet hours and an absence. */
@Component({
  selector: 'sk-teacher-cards',
  imports: [AwayCard, QuietCard],
  template: '<sk-quiet-card /><sk-away-card />',
  host: { class: 'sk-cm-cards' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TeacherCards {}

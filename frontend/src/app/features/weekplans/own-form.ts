import { signal } from '@angular/core';
import { Commands } from '../../core/rpc/attempt';

/**
 * The open form of an own task of the child (REQ-CUST-ACAD-097): what it is for, a new task of an area or a task that is there, belongs to it like the words
 * in it. An answer belongs to the form that sent it; when another one is open by then, that one keeps everything.
 */
export class OwnForm {
  /** The task; empty for a new one until it is saved. */
  readonly task = signal('');
  readonly text = signal('');
  /** What the task said when she opened it, or what she saved last. */
  readonly base = signal('');
  /** What is on its way to the server, as typed. */
  readonly sending = signal<string | undefined>(undefined);
  /** Whether that was saved. */
  answer: Promise<boolean> | undefined;
  /** Every word she sent: when one stands on the server it is hers, also when the answer was lost. */
  readonly sent = new Set<string>();
  /** Its own attempts: a save that is sent again after a lost answer makes no second task. */
  readonly commands = new Commands();

  constructor(
    readonly plan: string,
    /** The area of a new task. */
    readonly area: string,
    /** Her own tasks when she opened it. */
    readonly known: ReadonlySet<string>,
    task?: { id: string; text: string },
  ) {
    this.task.set(task?.id ?? '');
    this.text.set(task?.text ?? '');
    this.base.set(task?.text ?? '');
  }
}

/** What the server refused when a class was saved or archived (slice 1D.17), parsed from its message. */
export type ClassRefusal =
  | { kind: 'empty' }
  | { kind: 'long' }
  | { kind: 'taken' }
  | { kind: 'import'; name: string }
  | { kind: 'noCoach'; names: readonly string[] }
  | { kind: 'inUse'; students: number }
  | { kind: 'someoneElse' }
  | { kind: 'other' };

/** The longest name of a class, in characters (ClassNameMax). */
export const MAX_CLASS_NAME = 40;

/** The message of an INVALID_ARGUMENT or FAILED_PRECONDITION of SaveClass and ArchiveClass. */
export function classRefusal(message: string): ClassRefusal {
  if (message === 'class_name_empty') return { kind: 'empty' };
  if (message === 'class_name_long') return { kind: 'long' };
  if (message === 'class_name_taken') return { kind: 'taken' };
  if (message.startsWith('class_name_taken:'))
    return { kind: 'import', name: message.slice('class_name_taken:'.length) };
  if (message.startsWith('no_coach:'))
    return { kind: 'noCoach', names: message.slice('no_coach:'.length).split('|').filter(Boolean) };
  if (message === 'someone_else') return { kind: 'someoneElse' };
  if (message.startsWith('class_in_use:'))
    return { kind: 'inUse', students: Number(message.slice('class_in_use:'.length)) };
  return { kind: 'other' };
}

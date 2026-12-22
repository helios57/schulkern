import { TestBed } from '@angular/core/testing';
import { OfficeTodos } from './office-todos';

describe('OfficeTodos', () => {
  it('knows whether any row of a feature has open work', () => {
    const todos = TestBed.inject(OfficeTodos);
    expect(todos.any()).toBe(false);
    todos.set('schedules', 2);
    expect(todos.any()).toBe(true);
    todos.set('schedules', 0);
    expect(todos.any()).toBe(false);
  });
});

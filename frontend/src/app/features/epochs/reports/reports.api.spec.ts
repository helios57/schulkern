import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { of } from 'rxjs';
import { describe, expect, it } from 'vitest';
import {
  ExportTeacherYearRequest,
  ExportTeacherYearResponse,
  ListTeacherYearRequest,
  ListTeacherYearResponse,
} from '../../../../gen/schulkern/epochs/v1/reports';
import { ReportsApi } from './reports.api';

// The list of a teacher and its CSV come in parts (UJ-16.S27): the page has them whole, each student and each general text once.
describe('the list of a teacher in parts', () => {
  const bytes = (s: string) => new TextEncoder().encode(s);
  const asked: number[] = [];
  const transport = {
    request: (_s: unknown, method: { name: string }, r: ListTeacherYearRequest | ExportTeacherYearRequest) => {
      const { offset, epochId } = r;
      asked.push(offset);
      expect(epochId).toBe('e2');
      const last = offset === 2;
      if (method.name === 'ListTeacherYear')
        return of(
          ListTeacherYearResponse.fromPartial({
            year: {
              total: 3,
              next: last ? 0 : 2,
              students: last ? [{ studentId: 'c' }] : [{ studentId: 'a' }, { studentId: 'b' }],
              generalTexts: last
                ? [
                    { offeringId: 'o', text: 'x' },
                    { offeringId: 'q', text: 'y' },
                  ]
                : [{ offeringId: 'o', text: 'x' }],
            },
          }),
        );
      return of(
        ExportTeacherYearResponse.fromPartial({
          next: last ? 0 : 2,
          file: { fileName: 'liste.csv', data: bytes(last ? 'c\n' : 'head\na\nb\n'), rows: last ? 1 : 2 },
        }),
      );
    },
  };

  it('puts the students and the file together', async () => {
    TestBed.configureTestingModule({
      providers: [ReportsApi, { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } }],
    });
    const api = TestBed.inject(ReportsApi);
    const year = await api.teacherYear('', 'e2');
    expect(year.students.map((s) => s.studentId)).toEqual(['a', 'b', 'c']);
    expect(year.generalTexts.map((t) => t.offeringId)).toEqual(['o', 'q']);
    const file = await api.teacherYearCsv('', 'e2');
    expect(new TextDecoder().decode(file.data)).toBe('head\na\nb\nc\n');
    expect([file.rows, file.fileName]).toEqual([3, 'liste.csv']);
    expect(asked).toEqual([0, 2, 0, 2]);
  });
});

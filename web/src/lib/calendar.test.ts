import { describe, expect, it } from 'vitest';
import {
  addDays,
  addMonths,
  addMonthsToDay,
  dayDisabled,
  dayLabel,
  inSpan,
  monthGrid,
  monthLabel,
  monthOf,
  orderDays,
  pickDay,
  spanAllowed,
} from './calendar';

describe('monthGrid', () => {
  it('draws six weeks of seven days, Monday first', () => {
    const grid = monthGrid({ year: 2026, month: 10 });
    expect(grid).toHaveLength(6);
    for (const week of grid) expect(week).toHaveLength(7);
    // 1 November 2026 is a Sunday: six days of October lead the first week.
    expect(grid[0]?.[0]).toEqual({ day: '2026-10-26', date: 26, inMonth: false });
    expect(grid[0]?.[6]).toEqual({ day: '2026-11-01', date: 1, inMonth: true });
    expect(grid[4]?.[0]?.day).toBe('2026-11-23');
    expect(grid[4]?.[6]?.day).toBe('2026-11-29');
    expect(grid[5]?.[0]).toEqual({ day: '2026-11-30', date: 30, inMonth: true });
    expect(grid[5]?.[1]?.inMonth).toBe(false);
  });

  it('starts the first week on the first when it is a Monday, and keeps leap days', () => {
    expect(monthGrid({ year: 2026, month: 5 })[0]?.[0]).toEqual({
      day: '2026-06-01',
      date: 1,
      inMonth: true,
    });
    const days = monthGrid({ year: 2028, month: 1 })
      .flat()
      .filter((d) => d.inMonth);
    expect(days).toHaveLength(29);
  });

  it('counts each month of the grid once', () => {
    const days = monthGrid({ year: 2026, month: 11 }).flat();
    expect(new Set(days.map((d) => d.day)).size).toBe(42);
    expect(days.filter((d) => d.inMonth)).toHaveLength(31);
  });
});

describe('months and days', () => {
  it('moves between months across years', () => {
    expect(addMonths({ year: 2026, month: 0 }, -1)).toEqual({ year: 2025, month: 11 });
    expect(addMonths({ year: 2026, month: 10 }, 3)).toEqual({ year: 2027, month: 1 });
    expect(monthLabel({ year: 2026, month: 10 })).toBe('November 2026');
    expect(monthOf('2026-11-28')).toEqual({ year: 2026, month: 10 });
    expect(monthOf('x')).toBeNull();
  });

  it('moves a day by days and by months, clamped to the end of a shorter month', () => {
    expect(addDays('2026-11-30', 1)).toBe('2026-12-01');
    expect(addDays('2026-01-01', -1)).toBe('2025-12-31');
    expect(addMonthsToDay('2026-03-31', -1)).toBe('2026-02-28');
    expect(addMonthsToDay('2026-01-31', 1)).toBe('2026-02-28');
    expect(addMonthsToDay('2026-12-15', 1)).toBe('2027-01-15');
  });

  it('names a day in full', () => {
    expect(dayLabel('2026-11-03')).toBe('3 November 2026');
  });
});

describe('ranges', () => {
  it('orders two days', () => {
    expect(orderDays('2026-11-20', '2026-11-05')).toEqual(['2026-11-05', '2026-11-20']);
    expect(orderDays('2026-11-05', '2026-11-20')).toEqual(['2026-11-05', '2026-11-20']);
    expect(orderDays('2026-11-05', '2026-11-05')).toEqual(['2026-11-05', '2026-11-05']);
  });

  it('allows at most ten years, in either order', () => {
    expect(spanAllowed('2016-11-29', '2026-11-28')).toBe(true);
    expect(spanAllowed('2026-11-28', '2016-11-29')).toBe(true);
    expect(spanAllowed('2016-11-28', '2026-11-28')).toBe(false);
    expect(spanAllowed('2026-11-28', '2016-11-28')).toBe(false);
    expect(spanAllowed('bad', '2026-11-28')).toBe(false);
  });

  it('knows the days in a span, both ends included', () => {
    expect(inSpan('2026-11-10', '2026-11-05', '2026-11-20')).toBe(true);
    expect(inSpan('2026-11-05', '2026-11-20', '2026-11-05')).toBe(true);
    expect(inSpan('2026-11-21', '2026-11-05', '2026-11-20')).toBe(false);
  });
});

describe('dayDisabled', () => {
  const today = '2026-11-28';

  it('disables the days after today and not today itself', () => {
    expect(dayDisabled('2026-11-29', today, null)).toBe(true);
    expect(dayDisabled('2026-11-28', today, null)).toBe(false);
    expect(dayDisabled('2020-01-01', today, null)).toBe(false);
  });

  it('disables days that would make a range of more than ten years once a first day is chosen', () => {
    expect(dayDisabled('2016-11-29', today, today)).toBe(false);
    expect(dayDisabled('2016-11-28', today, today)).toBe(true);
    expect(dayDisabled('2029-12-31', '2036-01-01', '2020-01-01')).toBe(false);
    expect(dayDisabled('2030-01-01', '2036-01-01', '2020-01-01')).toBe(true);
  });
});

describe('pickDay', () => {
  const today = '2026-11-28';

  it('takes the first click as the start and waits', () => {
    expect(pickDay(null, '2026-11-10', today)).toEqual({ anchor: '2026-11-10', range: null });
  });

  it('takes the second click as the end', () => {
    expect(pickDay('2026-11-10', '2026-11-20', today)).toEqual({
      anchor: null,
      range: { from: '2026-11-10', to: '2026-11-20' },
    });
  });

  it('swaps the days when the second is earlier, and allows one day', () => {
    expect(pickDay('2026-11-20', '2026-11-10', today).range).toEqual({
      from: '2026-11-10',
      to: '2026-11-20',
    });
    expect(pickDay('2026-11-20', '2026-11-20', today).range).toEqual({
      from: '2026-11-20',
      to: '2026-11-20',
    });
  });

  it('ignores a future day and a day ten years away', () => {
    expect(pickDay(null, '2026-11-29', today)).toEqual({ anchor: null, range: null });
    expect(pickDay('2026-11-10', '2026-12-01', today)).toEqual({
      anchor: '2026-11-10',
      range: null,
    });
    expect(pickDay('2026-11-28', '2016-11-28', today)).toEqual({
      anchor: '2026-11-28',
      range: null,
    });
  });
});

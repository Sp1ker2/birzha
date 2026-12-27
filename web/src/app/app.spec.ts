import { Book } from './book-state';
import { parsePrice, percent } from './format';
import { addTrade, affordable, ticks } from './math';
import type { Candle, Trade } from './types';

const diff = (n: number, bids: [number, number][], market = 'A') => ({ t: 'diff' as const, market, n, bids, asks: [], trades: [] });

describe('book', () => {
  const fresh = () => {
    const b = new Book();
    b.apply({ t: 'book', market: 'A', n: 5, bids: [[100, 1], [99, 2]], asks: [[101, 3]], trades: [] });
    return b;
  };
  it('applies changes: new, changed and empty levels', () => {
    const b = fresh();
    expect(b.apply(diff(6, [[100, 0], [99, 7], [98, 1]]))).toBe(true);
    expect(b.top('bids', 5)).toEqual([[99, 7], [98, 1]]);
    expect(b.top('asks', 5)).toEqual([[101, 3]]);
  });
  it('notices a lost message', () => {
    const b = fresh();
    expect(b.apply(diff(7, [[100, 0]]))).toBe(false);
    expect(b.top('bids', 1)).toEqual([[100, 1]]);
  });
  it('ignores the previous market', () => {
    const b = fresh();
    expect(b.apply(diff(90, [[100, 0]], 'B'))).toBe(true);
    expect(b.apply(diff(6, []))).toBe(true);
  });
});

it('trades build candles', () => {
  const list: Candle[] = [];
  const trade = (time: number, price: number) => addTrade(list, { id: 1, market: 'A', taker: 'buy', qty: 2, time, price } as Trade, 10);
  trade(20_001, 5); trade(25_000, 9); trade(29_999, 3); trade(30_000, 4);
  expect(list).toEqual([{ t: 20_000, o: 5, h: 9, l: 3, c: 3, v: 6 }, { t: 30_000, o: 4, h: 4, l: 4, c: 4, v: 2 }]);
});

it('axis has round numbers', () => {
  expect(ticks(18397, 18464, 4)).toEqual([18400, 18420, 18440, 18460]);
  expect(ticks(5, 5, 3)).toEqual([5]);
});

it('reads prices as people write them', () => {
  expect([parsePrice('184,20'), parsePrice('2 410.5'), parsePrice('7')]).toEqual([18420, 241050, 700]);
  for (const bad of ['', '-5', '1,234', 'abc', '1e5']) expect(parsePrice(bad)).toBeNaN();
  expect(percent(-1.234)).toBe('−1,23 %');
});

it('counts what one can afford with the fee and the reserve', () => {
  expect(affordable(100_05, 100, 'limit')).toBe(100);
  expect(affordable(100_04, 100, 'limit')).toBe(99);
  expect(affordable(100_00, 100, 'market')).toBe(95);
  expect(affordable(100, 0, 'limit')).toBe(0);
});

import type { Candle, Kind, Trade } from './types';

export const FEE = 5 / 10_000;

/** How many shares this money buys, with the fee and the reserve the exchange asks for. */
export function affordable(cash: number, at: number, kind: Kind): number {
  const worst = kind === 'market' || kind === 'stop' ? at * 1.05 : at;
  return worst > 0 ? Math.max(0, Math.floor(cash / (worst * (1 + FEE)))) : 0;
}

export function addTrade(list: Candle[], t: Trade, step: number): void {
  const start = t.time - (t.time % (step * 1000));
  const last = list.at(-1);
  if (last && last.t >= start) {
    last.h = Math.max(last.h, t.price);
    last.l = Math.min(last.l, t.price);
    last.c = t.price;
    last.v += t.qty;
  } else list.push({ t: start, o: t.price, h: t.price, l: t.price, c: t.price, v: t.qty });
}

/** Round numbers for the axis. */
export function ticks(low: number, high: number, n: number): number[] {
  const rough = (high - low) / n || 1;
  const power = 10 ** Math.floor(Math.log10(rough));
  const step = Math.max(1, [1, 2, 5, 10].map((k) => k * power).find((s) => s >= rough)!);
  const out: number[] = [];
  for (let v = Math.ceil(low / step) * step; v <= high; v += step) out.push(v);
  return out;
}

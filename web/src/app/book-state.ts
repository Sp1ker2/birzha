import type { Level, Trade } from './types';

export interface BookMessage { t: 'book' | 'diff'; market: string; n: number; bids: Level[]; asks: Level[]; trades: Trade[] }

/**
 * The order book on our side. The server sends it whole once and then only
 * the levels that changed. Messages are numbered: after a gap the book would
 * be wrong forever, so it asks for the whole one again.
 */
export class Book {
  market = '';
  private n = -1;
  private bids = new Map<number, number>();
  private asks = new Map<number, number>();

  /** False means "ask for the whole book". */
  apply(m: BookMessage): boolean {
    if (m.t === 'book') {
      this.market = m.market;
      this.bids = new Map(m.bids);
      this.asks = new Map(m.asks);
      this.n = m.n;
      return true;
    }
    if (m.market !== this.market) return true; // left over from the previous market
    if (m.n !== this.n + 1) return false;
    this.n = m.n;
    for (const [side, levels] of [[this.bids, m.bids], [this.asks, m.asks]] as const) {
      for (const [price, qty] of levels) {
        if (qty) side.set(price, qty);
        else side.delete(price);
      }
    }
    return true;
  }

  top(side: 'bids' | 'asks', n: number): Level[] {
    const sign = side === 'bids' ? -1 : 1;
    return [...this[side]].sort((a, b) => sign * (a[0] - b[0])).slice(0, n);
  }
}

import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { computed, inject, Injectable, InjectionToken, signal } from '@angular/core';
import { firstValueFrom, Subject } from 'rxjs';
import { Book, type BookMessage } from './book-state';
import type { Account, Candle, Leader, Listing, NewOrder, News, Plan, Proof, Quote, Report, Result, Trade } from './types';

const ROWS = 14;
const REPEAT = [500, 1000, 2000, 3000]; // ms between attempts: a restart of the exchange takes about a second

const refusals: Record<string, string> = {
  bad_order: 'Проверьте цену и количество.', no_money: 'Не хватает денег на счёте.', no_shares: 'Столько свободных акций у вас нет.',
  no_liquidity: 'Сейчас не с кем совершить такую сделку.', would_trade: 'Заявка исполнилась бы сразу, а вы просили только ждать.',
  halted: 'Торги приостановлены: цена изменилась слишком резко.', too_many_orders: 'Открыто слишком много заявок. Отмените лишние.',
  price_too_far: 'Цена слишком далеко от рыночной.', no_order: 'Этой заявки уже нет.',
};

/** Hears the live messages of a market and says what to show instead. */
export type Live = (market: string, hear: (text: string) => void, ended: () => void) => (text: string) => void;
/** The browser version has another one, inside the page. */
export const LIVE = new InjectionToken<Live>('live', {
  factory: () => (market, hear, ended) => {
    const socket = new WebSocket(`${location.origin.replace('http', 'ws')}/api/live?market=${market}`);
    socket.onmessage = (e) => hear(e.data);
    socket.onclose = ended;
    return (text) => {
      if (socket.readyState === WebSocket.OPEN) socket.send(text);
    };
  },
});

/** Everything the pages know about the exchange. */
@Injectable({ providedIn: 'root' })
export class Exchange {
  private http = inject(HttpClient);
  private open = inject(LIVE);
  readonly listings = signal<Listing[]>([]);
  readonly quotes = signal<Record<string, Quote>>({});
  readonly account = signal<Account | null>(null);
  readonly market = signal(new URLSearchParams(location.search).get('market') ?? 'SMVR');
  readonly bids = signal<[number, number][]>([]);
  readonly asks = signal<[number, number][]>([]);
  readonly tape = signal<Trade[]>([]);
  readonly online = signal(false);
  readonly failed = signal(false);
  readonly trades = new Subject<Trade>();
  /** Something to tell the person: the last answer of the exchange. */
  readonly notice = signal<{ text: string; bad: boolean } | null>(null);
  /** A price chosen in the book or on the chart. */
  readonly picked = signal<{ price: number } | null>(null);

  readonly listing = computed(() => this.listings().find((l) => l.symbol === this.market()));
  readonly quote = computed(() => this.quotes()[this.market()]);
  readonly equity = computed(() => {
    const a = this.account();
    if (!a) return 0;
    return Object.entries(a.shares).reduce((sum, [symbol, h]) => sum + (h.free + h.held) * (this.quotes()[symbol]?.last ?? 0), a.cash + a.held);
  });

  private book = new Book();
  private say?: (text: string) => void;
  private retries = 0;
  private hidden = 0;

  async start() {
    try {
      await firstValueFrom(this.http.post('/api/session', {}));
      const info = await firstValueFrom(this.http.get<{ markets: Listing[]; quotes: Quote[] }>('/api/markets'));
      if (!info.markets.some((m) => m.symbol === this.market())) this.market.set(info.markets[0]!.symbol);
      this.setQuotes(info.quotes);
      this.listings.set(info.markets);
      this.connect();
    } catch {
      this.failed.set(true);
      setTimeout(() => this.start(), 3000);
      return;
    }
    this.failed.set(false);
  }

  private setQuotes(list: Quote[]) {
    this.quotes.set(Object.fromEntries(list.map((q) => [q.symbol, q])));
  }

  private connect() {
    this.say = this.open(this.market(), (text) => this.receive(JSON.parse(text)), () => {
      this.online.set(false);
      setTimeout(() => this.connect(), Math.min(10_000, 400 * 2 ** this.retries++) * (0.5 + Math.random() / 2));
    });
  }

  private receive(m: BookMessage | { t: 'quotes'; quotes: Quote[] } | { t: 'account'; account: Account }) {
    if (m.t === 'quotes') return this.setQuotes(m.quotes);
    if (m.t === 'account') return this.account.set(m.account);
    if (m.t === 'book') {
      this.online.set(true);
      this.retries = 0;
    }
    if (!this.book.apply(m)) {
      if (++this.hidden < 5) this.say?.(JSON.stringify({ market: this.market() }));
      return;
    }
    this.hidden = 0;
    if (m.market !== this.market()) return;
    this.bids.set(this.book.top('bids', ROWS));
    this.asks.set(this.book.top('asks', ROWS));
    if (m.trades.length) {
      m.trades.forEach((t) => this.trades.next(t));
      this.tape.update((old) => [...m.trades.toReversed(), ...old].slice(0, 40));
    }
  }

  watch(symbol: string) {
    if (symbol === this.market()) return;
    this.market.set(symbol);
    this.tape.set([]);
    this.bids.set([]);
    this.asks.set([]);
    this.picked.set(null);
    history.replaceState(null, '', `?market=${symbol}`);
    this.say?.(JSON.stringify({ market: symbol }));
  }

  /** Sends an order and says what became of it. */
  async place(order: NewOrder, describe: (r: Result) => string): Promise<boolean> {
    try {
      const { placed } = await this.send({ ...order, ref: randomName() });
      const r = placed[0]!;
      this.notice.set({ text: r.refusal ? (refusals[r.refusal] ?? 'Заявка не принята.') : describe(r), bad: !!r.refusal });
      return !r.refusal;
    } catch (e) {
      this.complain(e);
      return false;
    }
  }

  /**
   * Without an answer nobody knows if the order was done. The same one is sent
   * again: by its name the exchange sees that it is not a new order.
   */
  private async send(order: NewOrder) {
    for (const pause of [...REPEAT, 0]) {
      try {
        return await firstValueFrom(this.http.post<{ placed: Result[] }>('/api/orders', { place: [order] }));
      } catch (e) {
        const unclear = e instanceof HttpErrorResponse && (e.status === 0 || e.status >= 500);
        if (!unclear || !pause) throw e;
        this.notice.set({ text: 'Связь прервалась. Отправляем ту же заявку ещё раз, дважды она не исполнится.', bad: true });
        await new Promise((go) => setTimeout(go, pause));
      }
    }
    throw new Error('unreachable');
  }

  async cancel(ids: number[] | 'all') {
    try {
      await firstValueFrom(this.http.post('/api/orders', ids === 'all' ? { cancel_all: '' } : { cancel: ids }));
      this.notice.set({ text: ids === 'all' ? 'Все заявки отменены.' : 'Заявка отменена.', bad: false });
    } catch (e) {
      this.complain(e);
    }
  }

  complain(e: unknown) {
    const status = e instanceof HttpErrorResponse ? e.status : 0;
    const text = status === 429 ? 'Слишком часто. Подождите немного.' : status ? 'Биржа не смогла это сделать.' : 'Нет связи с биржей. Заявка могла не дойти: проверьте список заявок.';
    this.notice.set({ text, bad: true });
  }

  rename = (name: string) => firstValueFrom(this.http.put('/api/name', { name }));
  candles = (step: number) => firstValueFrom(this.http.get<Candle[]>('/api/candles', { params: { market: this.market(), step, n: 1500 } }));
  leaders = () => firstValueFrom(this.http.get<Leader[]>('/api/leaders'));
  proof = () => firstValueFrom(this.http.get<Proof>('/api/proof'));
  news = () => firstValueFrom(this.http.get<News[]>('/robots/news'));
  makeNews = (good: boolean) => firstValueFrom(this.http.post<News>('/robots/news', { market: this.market(), good }));
  backtest = (plan: Plan) => firstValueFrom(this.http.post<Report>('/robots/backtest', plan));
  async hire(plan: Plan, money: number) {
    const { key } = await firstValueFrom(this.http.post<{ key: string }>('/api/key', {}));
    try {
      await firstValueFrom(this.http.post('/robots/hire', { ...plan, key, money }));
    } catch (e) {
      await this.dismiss(); // nobody uses the key, so it must not exist
      throw e;
    }
  }
  dismiss = () => firstValueFrom(this.http.delete('/api/key'));
}

/** crypto.randomUUID works only over https and on localhost. */
const randomName = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');

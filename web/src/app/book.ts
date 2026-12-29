import { ChangeDetectionStrategy, Component, computed, DestroyRef, ElementRef, inject, signal } from '@angular/core';
import { Exchange } from './exchange';
import { count, price, time } from './format';
import type { Level } from './types';

@Component({
  selector: 'app-book',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="seg head" role="group" aria-label="Що показати">
      <button type="button" [attr.aria-pressed]="!tape()" (click)="tape.set(false)">Стакан</button>
      <button type="button" [attr.aria-pressed]="tape()" (click)="tape.set(true)">Угоди</button>
    </div>
    @if (tape()) {
      <div class="scroll tape">
        <table>
          <thead><tr><th>Час</th><th>Ціна</th><th>Штук</th></tr></thead>
          <tbody>
            @for (t of x.tape(); track t.id) {
              <tr><td class="soft">{{ time(t.time) }}</td><td [class]="t.taker === 'buy' ? 'up' : 'down'">{{ t.taker === 'buy' ? '▲' : '▼' }} {{ price(t.price) }}</td><td>{{ count(t.qty) }}</td></tr>
            }
          </tbody>
        </table>
      </div>
    } @else {
      <div class="rows asks" aria-label="Продають">
        @for (r of asks(); track r.price) {
          <button type="button" [style.--part.%]="r.part" [class.own]="r.own" (click)="pick(r.price)"><b>{{ price(r.price) }}</b><span>{{ count(r.qty) }}</span></button>
        }
      </div>
      <p class="gap"><strong>{{ price(x.quote()?.last ?? 0) }}</strong><span class="soft">різниця {{ price(gap()) }}</span></p>
      <div class="rows bids" aria-label="Купують">
        @for (r of bids(); track r.price) {
          <button type="button" [style.--part.%]="r.part" [class.own]="r.own" (click)="pick(r.price)"><b>{{ price(r.price) }}</b><span>{{ count(r.qty) }}</span></button>
        }
      </div>
    }
  `,
  styles: `
    :host { display: flex; flex-direction: column; overflow: hidden; }
    .head { margin: 10px 12px 8px; flex: none; }
    .tape { flex: 1; min-height: 0; padding: 0 6px; }
    .rows { flex: 1 1 0; min-height: 0; overflow: hidden; display: flex; flex-direction: column; }
    .asks { flex-direction: column-reverse; --tint: var(--sell-tint); --text: var(--sell-text); }
    .bids { --tint: var(--buy-tint); --text: var(--buy-text); }
    .rows button { position: relative; flex: none; display: flex; justify-content: space-between; height: 24px; align-items: center; padding: 0 14px; font-size: 14px; }
    .rows button::before { content: ''; position: absolute; inset: 1px 0 1px auto; width: 100%; background: var(--tint); transform: scaleX(calc(var(--part) / 100%)); transform-origin: right; transition: transform .15s; }
    .rows button:hover { box-shadow: inset 0 0 0 1px var(--ink); }
    b, .rows span { position: relative; }
    b { color: var(--text); font-weight: 550; }
    .own b::after { content: ' ◆'; font-size: 10px; }
    .gap { flex: none; display: flex; justify-content: space-between; align-items: baseline; padding: 6px 14px; border-block: 1px solid var(--rule); }
    .gap strong { font-size: 18px; }
    .gap span { font-size: 13px; }
    @media (prefers-reduced-motion: reduce) { .rows button::before { transition: none; } }
  `,
})
export class BookView {
  protected x = inject(Exchange);
  protected tape = signal(false);
  protected price = price;
  protected count = count;
  protected time = time;
  /** Rows that are not seen must not take the focus of the keyboard. */
  private fit = signal(Infinity);
  constructor() {
    const host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
    const watch = new ResizeObserver(() => {
      const rows = host.querySelector('.rows');
      if (rows) this.fit.set(Math.max(1, Math.floor(rows.clientHeight / 24)));
    });
    watch.observe(host);
    inject(DestroyRef).onDestroy(() => watch.disconnect());
  }
  /** Bars show how much stands up to this price, not only at it. */
  private most = computed(() => Math.max(sum(this.x.bids()), sum(this.x.asks()), 1));
  private own = computed(() => new Set((this.x.account()?.orders ?? []).filter((o) => o.market === this.x.market() && !o.trigger).map((o) => `${o.side}${o.price}`)));
  private rows(levels: Level[], side: string) {
    let total = 0;
    return levels.map(([p, qty]) => ({ price: p, qty, part: ((total += qty) / this.most()) * 100, own: this.own().has(side + p) })).slice(0, this.fit());
  }
  protected bids = computed(() => this.rows(this.x.bids(), 'buy'));
  protected asks = computed(() => this.rows(this.x.asks(), 'sell'));
  protected gap = computed(() => Math.max(0, (this.x.asks()[0]?.[0] ?? 0) - (this.x.bids()[0]?.[0] ?? 0)));
  protected pick(p: number) {
    this.x.picked.set({ price: p });
  }
}
const sum = (levels: Level[]) => levels.reduce((n, l) => n + l[1], 0);

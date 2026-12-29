import { ChangeDetectionStrategy, Component, computed, effect, inject, signal } from '@angular/core';
import { Exchange } from './exchange';
import { count, money, parsePrice, price } from './format';
import { affordable, FEE } from './math';
import type { Kind, Side } from './types';

@Component({
  selector: 'app-ticket',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <form (submit)="$event.preventDefault(); send()">
      <div class="sides" role="group" aria-label="Сторона">
        <button type="button" class="buy" [attr.aria-pressed]="side() === 'buy'" (click)="side.set('buy')">Купити</button>
        <button type="button" class="sell" [attr.aria-pressed]="side() === 'sell'" (click)="side.set('sell')">Продати</button>
      </div>
      <label class="field">Як
        <select #k (change)="kind.set($any(k.value))">
          <option value="market" [selected]="kind() === 'market'">Одразу, за найкращою ціною</option>
          <option value="limit" [selected]="kind() === 'limit'">За своєю ціною, можна чекати</option>
          <option value="post_only" [selected]="kind() === 'post_only'">За своєю ціною, лише чекати</option>
          <option value="ioc" [selected]="kind() === 'ioc'">За своєю ціною, що встигне</option>
          <option value="fok" [selected]="kind() === 'fok'">За своєю ціною, усе або нічого</option>
          <option value="stop" [selected]="kind() === 'stop'">Коли ціна дійде до…</option>
        </select>
      </label>
      @if (kind() !== 'market') {
        <label class="field">{{ kind() === 'stop' ? 'Спрацювати за ціни, ₴' : 'Ціна, ₴' }}
          <input #p name="price" inputmode="decimal" autocomplete="off" [value]="priceText()" (input)="priceText.set(p.value)" />
        </label>
      }
      <label class="field">Скільки акцій
        <input #q name="qty" inputmode="numeric" autocomplete="off" [value]="qtyText()" (input)="qtyText.set(q.value)" />
      </label>
      <div class="parts">
        @for (part of [10, 25, 50, 100]; track part) {
          <button type="button" class="link" (click)="fill(part)">{{ part }} %</button>
        }
      </div>
      <dl>
        <dt>{{ side() === 'buy' ? 'Приблизно заплатите' : 'Приблизно отримаєте' }}</dt><dd>{{ total() ? money(total()) : '—' }}</dd>
        <dt>{{ side() === 'buy' ? 'Вільних грошей' : 'Вільних акцій' }}</dt>
        <dd>{{ side() === 'buy' ? money(x.account()?.cash ?? 0) : count(free()) }}</dd>
      </dl>
      <button type="submit" class="send" [class]="side()" [disabled]="busy() || !!problem()">{{ side() === 'buy' ? 'Купити' : 'Продати' }} {{ x.listing()?.name }}</button>
      @if (problem() && qtyText()) { <p class="soft">{{ problem() }}</p> }
      @if (x.notice(); as n) { <p class="notice" role="status" [class.down]="n.bad">{{ n.text }}</p> }
    </form>
  `,
  styles: `
    form { display: grid; gap: 11px; padding: 14px; }
    .sides { display: grid; grid-template-columns: 1fr 1fr; gap: 6px; }
    .sides button { padding: 10px; border: 1px solid var(--rule); border-radius: 4px; font-weight: 600; }
    .sides .buy[aria-pressed='true'], .send.buy { background: light-dark(#00745f, var(--buy)); color: var(--on); border-color: transparent; }
    .sides .sell[aria-pressed='true'], .send.sell { background: light-dark(#bb3512, var(--sell)); color: var(--on); border-color: transparent; }
    .parts { display: flex; justify-content: space-between; font-size: 14px; }
    .parts button { padding: 7px 4px; margin: -4px; }
    .notice { animation: stamp .35s cubic-bezier(.3, 1.6, .5, 1); }
    @keyframes stamp { from { opacity: 0; transform: scale(1.35) rotate(-3deg); } }
    @media (prefers-reduced-motion: reduce) { .notice { animation: none; } }
    dl { display: grid; grid-template-columns: 1fr auto; gap: 2px 8px; font-size: 14px; }
    dt { color: var(--soft); }
    dd { text-align: right; }
    .send { padding: 13px; border-radius: 4px; font-weight: 650; font-size: 16px; }
    .send:hover:not(:disabled) { filter: brightness(1.08); }
    p { font-size: 14px; }
  `,
})
export class Ticket {
  protected x = inject(Exchange);
  protected money = money;
  protected count = count;
  protected side = signal<Side>('buy');
  protected kind = signal<Kind>('market');
  protected priceText = signal('');
  protected qtyText = signal('10');
  protected busy = signal(false);

  private at = computed(() => {
    const q = this.x.quote();
    if (this.kind() !== 'market') return parsePrice(this.priceText());
    return (this.side() === 'buy' ? q?.ask : q?.bid) || q?.last || 0;
  });
  private qty = computed(() => (/^\d+$/.test(this.qtyText().trim()) ? Number(this.qtyText()) : 0));
  protected total = computed(() => {
    const sum = this.at() * this.qty();
    return sum ? Math.round(sum * (this.side() === 'buy' ? 1 + FEE : 1 - FEE)) : 0;
  });
  protected free = computed(() => this.x.account()?.shares[this.x.market()]?.free ?? 0);
  protected problem = computed(() => {
    const tick = this.x.listing()?.tick ?? 1;
    if (this.x.quote()?.halt) return 'Торги призупинено на кілька секунд.';
    if (!this.qty()) return 'Укажіть ціле число акцій.';
    if (!this.at()) return 'Укажіть ціну, наприклад 184,20.';
    if (this.kind() !== 'market' && this.at() % tick) return `Ціна має ділитися на ${price(tick)} ₴.`;
    const most = this.side() === 'buy' ? affordable(this.x.account()?.cash ?? 0, this.at(), this.kind()) : this.free();
    return this.qty() > most ? `Зараз можна не більше ${count(most)}.` : '';
  });

  constructor() {
    effect(() => {
      const picked = this.x.picked();
      if (!picked) return;
      this.priceText.set(price(picked.price));
      this.kind.update((k) => (k === 'market' ? 'limit' : k));
    });
    effect(() => {
      this.x.market();
      this.priceText.set('');
    });
    effect(() => {
      // A price field opens with the current price, not empty.
      if (this.kind() !== 'market' && !this.priceText()) this.priceText.set(price(this.x.quote()?.last ?? 0));
    });
  }

  protected fill(part: number) {
    const most = this.side() === 'buy' ? affordable(this.x.account()?.cash ?? 0, this.at(), this.kind()) : this.free();
    this.qtyText.set(String(Math.floor((most * part) / 100)));
  }

  protected async send() {
    if (this.problem() || this.busy()) return;
    this.busy.set(true);
    const [side, kind, qty] = [this.side(), this.kind(), this.qty()];
    const where = kind === 'market' ? {} : kind === 'stop' ? { trigger: this.at() } : { price: this.at() };
    await this.x.place({ market: this.x.market(), side, kind, qty, ...where }, (r) => {
      if (kind === 'stop') return 'Заявка чекає на свою ціну.';
      const done = side === 'buy' ? 'Куплено' : 'Продано';
      const deal = r.filled ? `${done} ${count(r.filled)} по ${price(r.spent! / r.filled)} ₴. ` : '';
      return deal + (r.resting ? `У стакані чекають ${count(r.resting)}.` : r.filled! < qty ? 'Для решти не знайшлося другої сторони.' : '');
    });
    this.busy.set(false);
  }
}

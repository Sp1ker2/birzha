import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { Exchange } from './exchange';
import { count, percent, price, signed, time } from './format';
import { save, table } from './table';

const kinds: Record<string, string> = { limit: 'своя ціна', post_only: 'лише чекати', stop: 'за ціною' };

@Component({
  selector: 'app-orders',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section>
      <h3>Акції</h3>
      <table>
        <thead><tr><th>Компанія</th><th>Штук</th><th>Купили по</th><th>Зараз</th><th>Результат</th></tr></thead>
        <tbody>
          @for (p of positions(); track p.symbol) {
            <tr><td><button type="button" class="link" (click)="x.watch(p.symbol)">{{ p.name }}</button></td><td>{{ count(p.qty) }}</td><td>{{ price(p.paid) }}</td><td>{{ price(p.last) }}</td>
              <td [class]="p.profit >= 0 ? 'up' : 'down'">{{ signed(p.profit) }} ({{ percent(p.part) }})</td></tr>
          } @empty { <tr><td colspan="5" class="soft">Поки нічого немає. Почніть із кнопки «Купити».</td></tr> }
        </tbody>
      </table>
    </section>
    <section>
      <h3>Заявки @if (x.account()?.orders?.length) { <button type="button" class="link" (click)="x.cancel('all')">скасувати всі</button> }</h3>
      <table>
        <thead><tr><th>Заявка</th><th>Ціна</th><th>Залишилося</th><th><span class="soft">Скасування</span></th></tr></thead>
        <tbody>
          @for (o of x.account()?.orders ?? []; track o.id) {
            <tr><td><span [class]="o.side === 'buy' ? 'up' : 'down'">{{ o.side === 'buy' ? 'Купити' : 'Продати' }}</span> {{ names()[o.market] }}, {{ kinds[o.kind] }}</td><td>{{ price(o.trigger ?? o.price) }}</td>
              <td>{{ count(o.left) }} із {{ count(o.qty) }}</td><td><button type="button" class="link" [attr.aria-label]="'Скасувати заявку ' + o.id" (click)="x.cancel([o.id])">скасувати</button></td></tr>
          } @empty { <tr><td colspan="4" class="soft">Відкритих заявок немає.</td></tr> }
        </tbody>
      </table>
    </section>
    <section>
      <h3>Ваші угоди @if (x.account()?.fills?.length) { <button type="button" class="link" (click)="take()">завантажити для Excel</button> }</h3>
      <table>
        <thead><tr><th>Час</th><th>Угода</th><th>Ціна</th><th>Комісія</th></tr></thead>
        <tbody>
          @for (f of x.account()?.fills ?? []; track $index) {
            <tr><td class="soft">{{ time(f.time) }}</td><td><span [class]="f.side === 'buy' ? 'up' : 'down'">{{ f.side === 'buy' ? 'Куплено' : 'Продано' }}</span> {{ count(f.qty) }} {{ names()[f.market] }}</td><td>{{ price(f.price) }}</td><td>{{ price(f.fee) }}</td></tr>
          } @empty { <tr><td colspan="4" class="soft">Угод ще не було.</td></tr> }
        </tbody>
      </table>
    </section>
  `,
  styles: `
    :host { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 360px), 1fr)); gap: 8px 24px; padding: 4px 14px 14px; }
    section { min-width: 0; overflow-x: auto; }
    h3 { font-size: 15px; padding: 8px; }
    h3 button { font-weight: 400; margin-left: 8px; }
    table { font-size: 14px; }
  `,
})
export class Orders {
  protected x = inject(Exchange);
  protected kinds = kinds;
  protected count = count;
  protected price = price;
  protected percent = percent;
  protected signed = signed;
  protected time = time;
  protected names = computed(() => Object.fromEntries(this.x.listings().map((l) => [l.symbol, l.name])));
  protected take(): void {
    save(table(this.x.account()!.fills, this.names()), 'birzha.csv');
  }
  protected positions = computed(() =>
    Object.entries(this.x.account()?.shares ?? {}).filter(([, h]) => h.free + h.held > 0).map(([symbol, h]) => {
      const [qty, last] = [h.free + h.held, this.x.quotes()[symbol]?.last ?? 0];
      const profit = qty * last - h.cost;
      return { symbol, name: this.names()[symbol], qty, last, paid: h.cost / qty, profit, part: h.cost ? (profit / h.cost) * 100 : 0 };
    }),
  );
}

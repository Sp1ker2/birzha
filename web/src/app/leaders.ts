import { ChangeDetectionStrategy, Component, DestroyRef, inject, signal } from '@angular/core';
import { Exchange } from './exchange';
import { count, money, percent, hryvnias, signed } from './format';
import type { Leader, Proof } from './types';

@Component({
  selector: 'app-leaders',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section>
      <table>
        <thead><tr><th>Хто</th><th>Результат</th><th>Усього на рахунку</th></tr></thead>
        <tbody>
          @for (l of list(); track l.id) {
            <tr [class.me]="l.id === x.account()?.id"><td>{{ $index + 1 }}. {{ l.name }} @if (l.robot) { <span class="soft">робот</span> } @if (l.id === x.account()?.id) { <strong>це ви</strong> }</td>
              <td [class]="l.profit >= 0 ? 'up' : 'down'">{{ percent((l.profit / (l.equity - l.profit)) * 100) }} ({{ signed(l.profit) }})</td><td>{{ hryvnias(l.equity) }}</td></tr>
          }
        </tbody>
      </table>
    </section>
    @if (proof(); as p) {
      <section class="proof">
        <h2>{{ p.ok ? 'Усе сходиться' : 'Не сходиться!' }}</h2>
        <p class="soft">Біржа сама перераховує всі рахунки. Жодна копійка й жодна акція не має з’явитися чи зникнути.</p>
        <dl>
          <dt>Видано всім</dt><dd>{{ money(p.granted) }}</dd>
          <dt>Зараз на рахунках</dt><dd>{{ money(p.cash) }}</dd>
          <dt>Комісії біржі</dt><dd>{{ money(p.fees) }}</dd>
          <dt class="sum">Різниця</dt><dd class="sum">{{ money(p.granted - p.cash - p.fees) }}</dd>
          <dt>Команд виконано</dt><dd>{{ count(p.commands) }}</dd>
          <dt>Угод</dt><dd>{{ count(p.trades) }}</dd>
        </dl>
      </section>
    }
  `,
  styles: `
    :host { display: grid; grid-template-columns: minmax(0, 3fr) minmax(280px, 2fr); gap: 28px; padding: 8px 14px 14px; }
    section { min-width: 0; overflow-x: auto; }
    table { font-size: 14px; }
    .me { background: var(--field); }
    .proof { display: grid; gap: 10px; align-content: start; padding-top: 8px; font-size: 14px; }
    dl { display: grid; grid-template-columns: 1fr auto; gap: 5px 16px; }
    dt { color: var(--soft); }
    dd { text-align: right; }
    .sum { border-top: 1px solid var(--ink); padding-top: 5px; margin-bottom: 8px; color: var(--ink); font-weight: 650; }
    @media (max-width: 760px) { :host { grid-template-columns: minmax(0, 1fr); } }
  `,
})
export class Leaders {
  protected x = inject(Exchange);
  protected count = count;
  protected money = money;
  protected percent = percent;
  protected hryvnias = hryvnias;
  protected signed = signed;
  protected list = signal<Leader[]>([]);
  protected proof = signal<Proof | null>(null);
  constructor() {
    const load = () => {
      this.x.leaders().then((l) => this.list.set(l), () => {});
      this.x.proof().then((p) => this.proof.set(p), () => {});
    };
    load();
    const timer = setInterval(() => document.hidden || load(), 2000);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }
}

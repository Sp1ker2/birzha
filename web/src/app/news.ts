import { ChangeDetectionStrategy, Component, DestroyRef, inject, signal } from '@angular/core';
import { HttpErrorResponse } from '@angular/common/http';
import { Exchange } from './exchange';
import { time } from './format';
import type { News } from './types';

@Component({
  selector: 'app-news',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <h2>Новости</h2>
    <p class="soft">Устройте новость про «{{ x.listing()?.name }}» и смотрите, что будет с ценой.</p>
    <div class="make">
      <button type="button" class="up" (click)="make(true)" [disabled]="busy()">▲ Хорошую</button>
      <button type="button" class="down" (click)="make(false)" [disabled]="busy()">▼ Плохую</button>
    </div>
    @if (error()) { <p class="down" role="alert">{{ error() }}</p> }
    <ol class="scroll">
      @for (n of list(); track n.id) {
        <li><time>{{ time(n.time) }}</time> <span [class]="n.good ? 'up' : 'down'">{{ n.good ? '▲' : '▼' }}</span> {{ n.text }}</li>
      } @empty { <li class="soft">Пока тихо.</li> }
    </ol>
  `,
  styles: `
    :host { display: flex; flex-direction: column; gap: 9px; padding: 12px 14px; overflow: hidden; }
    p, li { font-size: 14px; }
    .make { display: grid; grid-template-columns: 1fr 1fr; gap: 6px; }
    .make button { padding: 8px; border: 1px solid currentColor; border-radius: 4px; font-weight: 600; }
    .make button:hover:not(:disabled) { background: var(--field); }
    ol { flex: 1; min-height: 60px; }
    li { padding: 7px 0; border-top: 1px solid var(--rule); animation: come .4s; }
    li span { margin: 0 3px 0 6px; }
    time { color: var(--soft); font-size: 13px; }
    @keyframes come { from { opacity: 0; transform: translateY(-8px); } }
    @media (prefers-reduced-motion: reduce) { li { animation: none; } }
  `,
})
export class NewsList {
  protected x = inject(Exchange);
  protected time = time;
  protected list = signal<News[]>([]);
  protected busy = signal(false);
  protected error = signal('');

  constructor() {
    const load = () => this.x.news().then((n) => this.list.set(n), () => {});
    load();
    const timer = setInterval(() => document.hidden || load(), 3000);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }

  protected async make(good: boolean) {
    this.busy.set(true);
    this.error.set('');
    try {
      const item = await this.x.makeNews(good);
      this.list.update((l) => [item, ...l.filter((n) => n.id !== item.id)]);
    } catch (e) {
      this.error.set(e instanceof HttpErrorResponse && e.status === 429 ? 'Рынок ещё не пришёл в себя. Подождите 15 секунд.' : 'Не получилось. Попробуйте ещё раз.');
    } finally {
      this.busy.set(false);
    }
  }
}

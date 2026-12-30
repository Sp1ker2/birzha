import { ChangeDetectionStrategy, Component, computed, DestroyRef, ElementRef, inject, signal, viewChild } from '@angular/core';
import { BookView } from './book';
import { Chart } from './chart';
import { Exchange } from './exchange';
import { Flap } from './flap';
import { FlapSwitch } from './flap-switch';
import { percent, price, hryvnias } from './format';
import { Lab } from './lab';
import { Leaders } from './leaders';
import { NewsList } from './news';
import { Orders } from './orders';
import { Ticket } from './ticket';

@Component({
  selector: 'app-root',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BookView, Chart, Flap, FlapSwitch, Lab, Leaders, NewsList, Orders, Ticket],
  template: `
    <header>
      <h1>Біржа</h1>
      <nav aria-label="Компанії">
        @for (m of markets(); track m.symbol) {
          <button type="button" [attr.aria-pressed]="m.symbol === x.market()" (click)="x.watch(m.symbol)">
            <span>{{ m.name }}</span>@for (p of [m.last]; track p) { <span class="tick">{{ price(p) }}</span> }<span [class]="m.day >= 0 ? 'up' : 'down'">{{ percent(m.day) }}</span>
          </button>
        }
      </nav>
      <div class="me">
        <p><strong>{{ hryvnias(x.equity()) }}</strong> <span [class]="profit() >= 0 ? 'up' : 'down'">{{ percent(profit()) }}</span></p>
        <button type="button" class="link" (click)="ask()">{{ x.account()?.name ?? '…' }}</button>
      </div>
      <app-flap-switch />
    </header>
    @if (x.failed()) { <p class="alarm" role="alert">Біржа не відповідає. Пробуємо ще раз…</p> }
    <main>
      <section class="sheet price">
        <div class="now">
          <div>
            <h2>{{ x.listing()?.name }}</h2>
            @if (x.online()) { <p class="soft">{{ x.listing()?.about }}</p> } @else { <p class="soft" role="status">З’єднуємося…</p> }
          </div>
          <app-flap [value]="x.quote()?.last ?? 0" />
          @if (halted()) { <p class="halt" role="status">Торги призупинено: ціна змінилася більш ніж на 10 % за хвилину. Залишилося {{ halted() }} с</p> }
        </div>
        <app-chart />
      </section>
      <app-book class="sheet" />
      <aside>
        <app-ticket class="sheet" />
        <app-news class="sheet" />
      </aside>
      <section class="sheet more">
        <div class="seg" role="group" aria-label="Розділ">
          <button type="button" [attr.aria-pressed]="tab() === 'orders'" (click)="tab.set('orders')">Мій рахунок</button>
          <button type="button" [attr.aria-pressed]="tab() === 'lab'" (click)="tab.set('lab')">Свій робот</button>
          <button type="button" [attr.aria-pressed]="tab() === 'leaders'" (click)="tab.set('leaders')">Лідери та звірка</button>
        </div>
        @switch (tab()) {
          @case ('orders') { <app-orders /> }
          @case ('lab') { <app-lab /> }
          @case ('leaders') { <app-leaders /> }
        }
      </section>
    </main>
    <footer class="soft">Компанії, гроші та люди в новинах вигадані. Угоди, черги й роботи справжні. <a href="https://github.com/Sp1ker2/birzha">Як це зроблено</a>, <a href="docs/">API</a></footer>
    <dialog #dialog (click)="$event.target === dialog && dialog.close()">
      <form (submit)="$event.preventDefault(); rename(n.value)">
        <label class="field">Як вас називати у списку лідерів <input #n maxlength="24" [value]="x.account()?.name" /></label>
        @if (nameError()) { <p class="down" role="alert">Потрібно від 2 до 24 літер.</p> }
        <button type="submit" class="main">Зберегти</button>
      </form>
    </dialog>
  `,
  styles: `
    :host { display: block; max-width: 1760px; margin: 0 auto; padding: 0 16px 20px; }
    header { display: flex; align-items: center; gap: 26px; padding: 10px 0; }
    h1 { font-size: 34px; line-height: 1; }
    /* The minimal sizes here are of what comes later: nothing may jump when it comes. */
    nav { flex: 1; display: flex; gap: 4px; min-width: 0; min-height: 55px; overflow-x: auto; scrollbar-width: none; }
    nav button { display: grid; grid-template-columns: auto auto; gap: 0 12px; padding: 5px 14px 6px; border-bottom: 3px solid transparent; text-align: left; white-space: nowrap; }
    nav button span:first-child { grid-column: 1 / -1; font-weight: 600; }
    nav button span:not(:first-child) { font-size: 13px; }
    nav button:hover { background: var(--sheet); }
    nav button[aria-pressed='true'] { background: var(--sheet); border-color: var(--ink); }
    .tick { animation: tick .7s ease-out; }
    @keyframes tick { from { background: color-mix(in srgb, var(--ink) 24%, transparent); box-shadow: 0 0 0 3px color-mix(in srgb, var(--ink) 24%, transparent); } }
    .sheet { animation: rise .6s cubic-bezier(.2, .8, .3, 1) backwards; }
    app-book.sheet { animation-delay: .08s; } aside .sheet { animation-delay: .16s; } .more { animation-delay: .24s; }
    @keyframes rise { from { opacity: 0; transform: translateY(26px); } }
    @media (prefers-reduced-motion: reduce) { .tick, .sheet { animation: none; } }
    .me { min-width: 154px; display: grid; justify-items: end; text-align: right; font-size: 14px; white-space: nowrap; }
    .me strong { font-size: 18px; margin-right: 6px; }
    main { display: grid; grid-template-columns: minmax(0, 1fr) 260px 300px; grid-template-rows: minmax(560px, calc(100dvh - 150px)) auto; gap: 12px; }
    .price { display: flex; flex-direction: column; }
    .now { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 22px; padding: 12px 14px 4px; }
    .now h2 { min-height: 23px; }
    .now p { min-height: 20px; font-size: 14px; }
    app-flap { font-size: 30px; }
    .halt { background: var(--sell-tint); padding: 6px 12px; border-radius: 4px; }
    app-chart { flex: 1; min-height: 0; }
    aside { display: grid; grid-template-rows: auto minmax(0, 1fr); gap: 12px; min-height: 0; }
    app-ticket { display: block; }
    .more { grid-column: 1 / -1; }
    .more > .seg { width: fit-content; max-width: calc(100% - 28px); margin: 12px 14px 0; }
    .alarm { padding: 8px 14px; background: var(--sell-tint); }
    footer { padding: 14px 0 0; font-size: 14px; }
    footer a { color: inherit; }
    dialog { border: 0; border-top: 2px solid var(--ink); background: var(--sheet); color: var(--ink); padding: 24px; width: min(380px, calc(100vw - 32px)); }
    dialog::backdrop { background: #0007; }
    dialog form { display: grid; gap: 14px; }
    @media (max-width: 1150px) {
      main { grid-template-columns: minmax(0, 1fr) 280px; grid-template-rows: 480px auto auto; }
      .price { grid-column: 1 / -1; }
      app-book { height: 640px; }
      aside { grid-column: 2; }
      app-book { grid-column: 1; }
      header { flex-wrap: wrap; gap: 8px 20px; }
      nav { order: 3; flex-basis: 100%; }
      .me { margin-left: auto; }
    }
    @media (max-width: 760px) {
      :host { padding: 0 10px 16px; }
      .link { min-height: 32px; }
      h1 { font-size: 26px; }
      main { grid-template-columns: minmax(0, 1fr); grid-template-rows: none; }
      main > * { grid-column: 1; }
      .price { height: 460px; }
      app-book { height: 470px; order: 1; }
      .more { order: 2; }
      app-flap { font-size: 24px; }
      app-news { max-height: 340px; }
      .more > .seg button { padding: 7px 8px; font-size: 14px; }
    }
    @media (max-width: 370px) {
      h1 { font-size: 23px; }
      header { gap: 8px 10px; }
      .me { min-width: 142px; }
      .me strong { font-size: 16px; }
      .more > .seg { max-width: calc(100% - 16px); margin: 12px 8px 0; }
      .more > .seg button { padding: 7px 6px; font-size: 13px; }
    }
  `,
})
export class App {
  protected x = inject(Exchange);
  protected price = price;
  protected percent = percent;
  protected hryvnias = hryvnias;
  protected tab = signal<'orders' | 'lab' | 'leaders'>('orders');
  protected nameError = signal(false);
  private dialog = viewChild.required<ElementRef<HTMLDialogElement>>('dialog');
  private now = signal(Date.now());

  protected markets = computed(() => this.x.listings().map((l) => {
    const q = this.x.quotes()[l.symbol];
    return { ...l, last: q?.last ?? l.start, day: q ? (q.last / q.day - 1) * 100 : 0 };
  }));
  protected profit = computed(() => {
    const a = this.x.account();
    return a ? (this.x.equity() / a.worth - 1) * 100 : 0;
  });
  protected halted = computed(() => Math.max(0, Math.ceil(((this.x.quote()?.halt ?? 0) - this.now()) / 1000)));

  constructor() {
    this.x.start();
    const timer = setInterval(() => this.now.set(Date.now()), 1000);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }
  protected ask() {
    this.nameError.set(false);
    this.dialog().nativeElement.showModal();
  }
  protected rename(name: string) {
    this.x.rename(name).then(() => this.dialog().nativeElement.close(), () => this.nameError.set(true));
  }
}

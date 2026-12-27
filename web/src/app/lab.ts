import { HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { Exchange } from './exchange';
import { percent, price } from './format';
import type { Plan, Report } from './types';

interface Strategy { id: string; name: string; idea: string; params: { id: string; name: string; min: number; max: number; step: number; value: number }[] }
const strategies: Strategy[] = [
  { id: 'crossing', name: 'Две средние', idea: 'Держит акции, пока быстрая средняя цена выше медленной.', params: [
    { id: 'fast', name: 'Быстрая, свечей', min: 2, max: 100, step: 1, value: 20 }, { id: 'slow', name: 'Медленная, свечей', min: 3, max: 300, step: 1, value: 100 }] },
  { id: 'bounce', name: 'Отскок', idea: 'Покупает, когда цена упала необычно сильно, и продаёт, когда она вернулась к средней.', params: [
    { id: 'period', name: 'Средняя, свечей', min: 5, max: 300, step: 1, value: 60 }, { id: 'width', name: 'Насколько необычно', min: 0.5, max: 4, step: 0.1, value: 2 }] },
  { id: 'breakout', name: 'Прорыв', idea: 'Покупает на новом максимуме и продаёт на новом минимуме.', params: [
    { id: 'period', name: 'Максимум за, свечей', min: 5, max: 300, step: 1, value: 60 }, { id: 'stop', name: 'Минимум за, свечей', min: 3, max: 300, step: 1, value: 30 }] },
];
const W = 640;
const H = 220;

@Component({
  selector: 'app-lab',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <form (submit)="$event.preventDefault(); test()">
      <label class="field">Правило
        <select #s (change)="choose(s.value)">@for (o of strategies; track o.id) { <option [value]="o.id">{{ o.name }}</option> }</select>
      </label>
      <p class="soft">{{ strategy().idea }}</p>
      @for (p of strategy().params; track p.id) {
        <label class="range"><span>{{ p.name }}</span><output>{{ values()[p.id] }}</output>
          <input #r type="range" [min]="p.min" [max]="p.max" [step]="p.step" [value]="values()[p.id]" (input)="set(p.id, +r.value)" (change)="test()" />
        </label>
      }
      <label class="field">Одна свеча
        <select #c (change)="step.set(+c.value); test()"><option value="60">1 минута</option><option value="300">5 минут</option><option value="10">10 секунд</option></select>
      </label>
      <button type="submit" class="main" [disabled]="busy()">Проверить на прошлом</button>
    </form>
    <div class="result" [class.old]="busy()">
      @if (report(); as r) {
        <svg preserveAspectRatio="xMinYMid meet" [attr.viewBox]="'0 0 ' + W + ' ' + H" role="img" [attr.aria-label]="'Робот ' + percent(r.profit) + ', просто держать ' + percent(r.hold_profit)" (pointermove)="hover($event)" (pointerleave)="at.set(null)">
          @for (t of plot()!.ticks; track t.y) { <line x1="0" [attr.x2]="W - 60" [attr.y1]="t.y" [attr.y2]="t.y" class="grid" /><text [attr.x]="W - 54" [attr.y]="t.y + 4">{{ t.name }}</text> }
          <path [attr.d]="plot()!.hold" class="hold" /><path [attr.d]="plot()!.robot" class="robot" />
          @if (at() !== null) { <line [attr.x1]="plot()!.x(at()!)" [attr.x2]="plot()!.x(at()!)" y1="0" [attr.y2]="H" class="cross" /> }
        </svg>
        <p class="legend"><span><i class="robot"></i>Робот {{ percent(r.equity[at() ?? r.equity.length - 1]!) }}</span><span><i class="hold"></i>Купить и держать {{ percent(r.hold[at() ?? r.hold.length - 1]!) }}</span>
          <span class="soft">{{ when(r.time[at() ?? r.time.length - 1]!) }}</span></p>
        <dl>
          <div><dt>Самое большое падение</dt><dd>−{{ price(r.drawdown * 100) }} %</dd></div>
          <div><dt>Сделок</dt><dd>{{ r.deals }}</dd></div>
          <div><dt>Удачных</dt><dd>{{ r.wins === null ? '—' : r.wins + ' %' }}</dd></div>
          <div><dt>Ушло на комиссии</dt><dd>{{ price(r.costs * 100) }} %</dd></div>
          <div><dt>Первая половина</dt><dd>{{ percent(r.halves[0]) }}</dd></div>
          <div><dt>Вторая половина</dt><dd>{{ percent(r.halves[1]) }}</dd></div>
        </dl>
        <p class="soft">Если половины сильно отличаются, правило, скорее всего, просто угадало. Прошлое не обещает будущего.</p>
        <p class="hire">
          @if (x.account()?.robot) { Робот торгует на вашем счёте. <button type="button" class="main" (click)="dismiss()" [disabled]="busy()">Остановить</button> }
          @else { <button type="button" class="main" (click)="hire()" [disabled]="busy()">Доверить роботу 100 000 ₽</button> }
        </p>
      } @else { <p class="soft empty">{{ busy() ? 'Считаем…' : 'Выберите правило, и мы покажем, сколько оно заработало бы за последние два дня.' }}</p> }
      @if (error()) { <p class="down" role="alert">{{ error() }}</p> }
    </div>
  `,
  styles: `
    :host { display: grid; grid-template-columns: 270px 1fr; gap: 24px; padding: 14px; }
    form { display: grid; gap: 12px; align-content: start; }
    form p, .result > p { font-size: 14px; }
    .range { display: grid; grid-template-columns: 1fr auto; font-size: 14px; }
    .range input { grid-column: 1 / -1; width: 100%; accent-color: var(--ink); }
    .result { min-width: 0; display: grid; gap: 8px; align-content: start; }
    .old { opacity: .6; }
    svg { width: 100%; max-height: 240px; touch-action: pan-y; }
    path { fill: none; stroke-width: 2; stroke-linejoin: round; }
    path.robot { stroke: var(--buy); }
    path.hold { stroke: var(--sell); stroke-dasharray: 5 4; }
    .grid { stroke: var(--rule); }
    .cross { stroke: var(--soft); }
    text { fill: var(--soft); font-size: 12px; }
    .legend { display: flex; flex-wrap: wrap; gap: 4px 20px; }
    .legend i { display: inline-block; width: 18px; height: 0; margin-right: 7px; vertical-align: middle; border-top: 2px solid var(--buy); }
    .legend i.hold { border-top: 2px dashed var(--sell); }
    dl { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 8px 16px; }
    dt { font-size: 13px; color: var(--soft); }
    dd { font-size: 17px; font-weight: 600; }
    .hire { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; }
    .empty { padding: 40px 0; }
    @media (max-width: 760px) { :host { grid-template-columns: minmax(0, 1fr); } }
  `,
})
export class Lab {
  protected x = inject(Exchange);
  protected strategies = strategies;
  protected percent = percent;
  protected price = price;
  protected W = W;
  protected H = H;
  protected strategy = signal(strategies[0]!);
  protected values = signal<Record<string, number>>({ fast: 20, slow: 100 });
  protected step = signal(60);
  protected busy = signal(false);
  protected error = signal('');
  protected report = signal<Report | null>(null);
  protected at = signal<number | null>(null);
  private date = new Intl.DateTimeFormat('ru', { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' });
  protected when = (t: number) => this.date.format(t);

  protected plot = computed(() => {
    const r = this.report();
    if (!r) return null;
    const all = [...r.equity, ...r.hold, 0];
    const [low, high] = [Math.min(...all), Math.max(...all)];
    const x = (i: number) => (i / (r.time.length - 1)) * (W - 60);
    const y = (v: number) => H - 14 - ((v - low) / (high - low || 1)) * (H - 28);
    const path = (v: number[]) => `M${v.map((p, i) => `${x(i).toFixed(1)} ${y(p).toFixed(1)}`).join('L')}`;
    const steps = [low, 0, high].filter((v, i, a) => i === a.findIndex((o) => Math.abs(y(o) - y(v)) < 16));
    return { x, robot: path(r.equity), hold: path(r.hold), ticks: steps.map((v) => ({ y: y(v), name: percent(v) })) };
  });

  protected choose(id: string) {
    const s = strategies.find((o) => o.id === id)!;
    this.strategy.set(s);
    this.values.set(Object.fromEntries(s.params.map((p) => [p.id, p.value])));
    this.test();
  }
  protected set(id: string, value: number) {
    this.values.update((v) => ({ ...v, [id]: value }));
  }
  protected hover(e: PointerEvent) {
    const box = (e.currentTarget as SVGElement).getBoundingClientRect();
    const n = this.report()!.time.length;
    const i = Math.round((((e.clientX - box.left) / box.width) * W) / (W - 60) * (n - 1));
    this.at.set(Math.max(0, Math.min(n - 1, i)));
  }
  private plan(): Plan {
    return { market: this.x.market(), strategy: this.strategy().id, params: this.values(), step: this.step() };
  }
  protected test = () => this.act(async () => {
    this.at.set(null);
    this.report.set(await this.x.backtest(this.plan()));
  });
  protected hire = () => this.act(() => this.x.hire(this.plan(), 100_000_00));
  protected dismiss = () => this.act(() => this.x.dismiss());
  private async act(action: () => Promise<unknown>) {
    this.busy.set(true);
    this.error.set('');
    try {
      await action();
    } catch (e) {
      this.error.set(e instanceof HttpErrorResponse && e.status === 409 ? 'Сейчас не получится: роботов слишком много или истории пока мало.' : 'Не получилось. Попробуйте ещё раз.');
    } finally {
      this.busy.set(false);
    }
  }
}

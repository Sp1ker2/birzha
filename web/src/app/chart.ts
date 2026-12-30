import { afterNextRender, ChangeDetectionStrategy, Component, DestroyRef, effect, ElementRef, inject, signal, untracked, viewChild } from '@angular/core';
import { Exchange } from './exchange';
import { count, price } from './format';
import { addTrade, ticks } from './math';
import { color, dark } from './theme';
import type { Candle } from './types';

const AXIS = 74;
const STEPS = [[10, '10 с'], [60, '1 хв'], [300, '5 хв'], [3600, '1 год']] as const;

@Component({
  selector: 'app-chart',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="bar">
      <div class="seg" role="group" aria-label="Одна свічка">
        @for (s of steps; track s[0]) {
          <button type="button" [attr.aria-pressed]="step() === s[0]" (click)="step.set(s[0])">{{ s[1] }}</button>
        }
      </div>
      <p class="soft">{{ caption() }}</p>
    </div>
    <canvas #canvas tabindex="0" role="img" [attr.aria-label]="'Графік ціни. ' + caption()" (keydown)="key($event)"></canvas>
  `,
  styles: `
    :host { display: flex; flex-direction: column; }
    .bar { display: flex; align-items: center; gap: 14px; padding: 10px 14px; min-height: 54px; }
    .seg { flex: none; }
    .bar p { font-size: 13px; overflow: hidden; }
    canvas { flex: 1; min-height: 0; width: 100%; touch-action: pan-y; cursor: crosshair; }
    @media (max-width: 760px) { .bar { flex-wrap: wrap; gap: 6px 14px; } .bar p { flex-basis: 100%; min-height: 38px; } }
    @media (max-width: 370px) { .bar p { min-height: 57px; } }
  `,
})
export class Chart {
  private x = inject(Exchange);
  private canvas = viewChild.required<ElementRef<HTMLCanvasElement>>('canvas');
  protected readonly steps = STEPS;
  readonly step = signal(60);
  protected readonly caption = signal('');

  private list: Candle[] = [];
  private width = 9; // of one candle with its gap
  private back = 0; // candles between the last one and the right edge
  private range: [number, number] | null = null;
  private pointer: [number, number] | null = null;
  private dirty = true;
  private loading = 0;
  private born = 0; // when the candles came: they rise from the floor
  private struck = 0; // when the last trade was made: it leaves a ring
  private readonly calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
  private colors: Record<string, string> = {};

  constructor() {
    const destroy = inject(DestroyRef);
    effect(() => {
      this.x.market();
      this.step();
      if (this.x.online()) untracked(() => this.load());
    });
    effect(() => {
      dark();
      this.x.account();
      this.x.listing();
      this.colors = {};
      this.dirty = true;
    });
    const trades = this.x.trades.subscribe((t) => {
      if (this.loading) return; // will come with the answer
      const n = this.list.length;
      if (n) addTrade(this.list, t, this.step());
      this.struck = performance.now();
      if (this.back > 0 && this.list.length > n) this.back++; // what one looks at stays in place
      this.dirty = true;
    });
    afterNextRender(() => {
      const el = this.canvas().nativeElement;
      let frame = 0;
      const loop = () => {
        frame = requestAnimationFrame(loop);
        if (this.dirty) this.paint();
      };
      loop();
      const size = new ResizeObserver(() => (this.dirty = true));
      size.observe(el);
      this.listen(el);
      destroy.onDestroy(() => {
        cancelAnimationFrame(frame);
        size.disconnect();
        trades.unsubscribe();
      });
    });
  }

  private async load() {
    const mine = ++this.loading;
    const [market, step] = [this.x.market(), this.step()];
    this.list = [];
    this.range = null;
    this.back = 0;
    this.dirty = true;
    const list = await this.x.candles(step).catch(() => []);
    if (mine !== this.loading || market !== this.x.market()) return;
    this.list = list;
    this.born = performance.now();
    this.loading = 0;
    this.dirty = true;
  }

  private listen(el: HTMLCanvasElement) {
    let drag: { x: number; back: number } | null = null;
    el.addEventListener('pointerdown', (e) => {
      drag = { x: e.offsetX, back: this.back };
      el.setPointerCapture(e.pointerId);
    });
    el.addEventListener('pointermove', (e) => {
      this.pointer = [e.offsetX, e.offsetY];
      if (drag) this.move(drag.back + (e.offsetX - drag.x) / this.width);
      this.dirty = true;
    });
    el.addEventListener('pointerup', () => (drag = null));
    el.addEventListener('pointercancel', () => (drag = null));
    el.addEventListener('pointerleave', () => {
      this.pointer = null;
      this.dirty = true;
    });
    el.addEventListener('wheel', (e) => {
      e.preventDefault();
      if (Math.abs(e.deltaX) > Math.abs(e.deltaY)) this.move(this.back - e.deltaX / this.width);
      else this.zoom(Math.exp(-e.deltaY * (e.deltaMode ? 0.05 : 0.002)));
    }, { passive: false });
  }

  private move(back: number) {
    this.back = Math.max(0, Math.min(this.list.length - 10, back));
    this.dirty = true;
  }
  private zoom(k: number) {
    this.width = Math.max(2, Math.min(40, this.width * k));
    this.dirty = true;
  }
  protected key(e: KeyboardEvent) {
    const actions: Record<string, () => void> = {
      ArrowLeft: () => this.move(this.back + 5), ArrowRight: () => this.move(this.back - 5), '+': () => this.zoom(1.2), '=': () => this.zoom(1.2), '-': () => this.zoom(1 / 1.2),
    };
    if (!actions[e.key]) return;
    actions[e.key]!();
    e.preventDefault();
  }

  private paint() {
    this.dirty = false;
    const el = this.canvas().nativeElement;
    const { clientWidth: w, clientHeight: h } = el;
    if (!w || !h) return;
    const ratio = Math.min(devicePixelRatio || 1, 2);
    if (el.width !== Math.round(w * ratio) || el.height !== Math.round(h * ratio)) {
      el.width = Math.round(w * ratio);
      el.height = Math.round(h * ratio);
    }
    if (!this.colors['ink']) for (const c of ['ink', 'soft', 'rule', 'buy', 'sell', 'sheet', 'paper']) this.colors[c] = color(c, el.parentElement!);
    const { ink, soft, rule, buy, sell, sheet, paper } = this.colors as Record<'ink' | 'soft' | 'rule' | 'buy' | 'sell' | 'sheet' | 'paper', string>;
    const g = el.getContext('2d')!;
    g.setTransform(ratio, 0, 0, ratio, 0, 0);
    g.clearRect(0, 0, w, h);
    g.font = '12px "Commissioner Variable", system-ui, sans-serif';
    g.textBaseline = 'middle';
    if (!this.list.length) {
      g.fillStyle = soft;
      g.fillText(this.loading ? 'Завантажуємо графік…' : 'Угод ще не було', 16, h / 2);
      return;
    }
    const right = w - AXIS;
    const bottom = h - 24;
    const volume = Math.min(70, bottom * 0.18);
    const top = 14;
    const floor = bottom - volume - 10;
    const end = this.list.length - 1 - this.back;
    const xOf = (i: number) => right - 14 - (end - i) * this.width;
    const first = Math.max(0, Math.floor(end - right / this.width) - 1);
    const shown = this.list.slice(first, Math.min(this.list.length, Math.ceil(end) + 2));
    let low = Math.min(...shown.map((c) => c.l));
    let high = Math.max(...shown.map((c) => c.h));
    const pad = Math.max((high - low) * 0.08, high * 0.0004);
    [low, high] = [low - pad, high + pad];
    // The scale follows softly, not in jumps.
    if (this.range) {
      const [a, b] = this.range;
      this.range = [a + (low - a) * 0.25, b + (high - b) * 0.25];
      if (Math.abs(low - a) + Math.abs(high - b) > (high - low) * 0.004) this.dirty = true;
      else this.range = [low, high];
    } else this.range = [low, high];
    [low, high] = this.range;
    const yOf = (p: number) => floor - ((p - low) / (high - low)) * (floor - top);
    const now = performance.now();
    const age = this.calm ? Infinity : now - this.born;
    if (age < 900) this.dirty = true;
    /** From 0 to 1, a little later for every next candle. */
    const grown = (i: number) => 1 - (1 - Math.max(0, Math.min(1, (age - (i / shown.length) * 450) / 400))) ** 3;

    g.lineWidth = 1;
    g.strokeStyle = rule;
    g.fillStyle = soft;
    for (const p of ticks(low, high, Math.max(2, floor / 60))) {
      const y = Math.round(yOf(p)) + 0.5;
      line(g, 0, y, right, y);
      if (Math.abs(y - yOf(this.list.at(-1)!.c)) > 17) g.fillText(price(p), right + 8, y); // the price tag is there
    }
    const step = this.step() * 1000;
    const every = [1, 2, 3, 5, 6, 10, 12, 15, 30, 60, 120, 240].find((n) => n * this.width > 84) ?? 480;
    const label = new Intl.DateTimeFormat('uk', this.step() === 3600 ? { day: 'numeric', month: 'short', hour: '2-digit' } : { hour: '2-digit', minute: '2-digit', ...(this.step() === 10 && { second: '2-digit' }) });
    g.textAlign = 'center';
    const zone = new Date().getTimezoneOffset() * 60_000;
    shown.forEach((c, i) => {
      if (((c.t - zone) / step) % every === 0) {
        const x = xOf(first + i);
        if (x > 34 && x < right - 30) g.fillText(label.format(c.t), x, h - 11);
      }
    });
    g.textAlign = 'left';

    g.save();
    g.beginPath();
    g.rect(0, 0, right, bottom);
    g.clip();
    const most = Math.max(...shown.map((c) => c.v));
    const body = Math.max(1, Math.round(this.width - Math.max(1, this.width * 0.28)));
    shown.forEach((c, i) => {
      const x = Math.round(xOf(first + i));
      const k = grown(i);
      if (!k) return;
      const up = (p: number) => floor - (floor - yOf(p)) * k;
      g.fillStyle = g.strokeStyle = c.c >= c.o ? buy : sell;
      g.globalAlpha = 0.35;
      const tall = (c.v / most) * volume * k;
      g.fillRect(x - body / 2, bottom - tall, body, tall);
      g.globalAlpha = 1;
      const mid = Math.round(x - body / 2 + body / 2) + (body % 2 ? 0 : 0.5);
      line(g, mid, up(c.h), mid, up(c.l));
      const [y1, y2] = [up(Math.max(c.o, c.c)), up(Math.min(c.o, c.c))];
      const height = Math.max(1, y2 - y1);
      g.fillRect(x - body / 2, y1, body, height);
      if (c.c >= c.o && body >= 5 && height > 3) {
        // Growing candles are hollow: not by colour alone.
        g.fillStyle = sheet;
        g.fillRect(x - body / 2 + 1.5, y1 + 1.5, body - 3, height - 3);
      }
    });
    const ring = this.calm ? 1 : (now - this.struck) / 700;
    if (ring < 1) {
      const c = this.list.at(-1)!;
      g.strokeStyle = c.c >= c.o ? buy : sell;
      g.lineWidth = 2;
      g.globalAlpha = 1 - ring;
      g.beginPath();
      g.arc(xOf(this.list.length - 1), yOf(c.c), 4 + ring * 18, 0, Math.PI * 2);
      g.stroke();
      g.globalAlpha = g.lineWidth = 1;
      this.dirty = true;
    }
    g.restore();

    const mark = (p: number, back: string, front: string, dash: number[]) => {
      const y = Math.round(yOf(p)) + 0.5;
      if (y < 0 || y > floor + 6) return;
      g.setLineDash(dash);
      g.strokeStyle = back;
      line(g, 0, y, right, y);
      g.setLineDash([]);
      g.fillStyle = back;
      g.beginPath();
      g.roundRect(right + 2, y - 10, AXIS - 4, 20, 3);
      g.fill();
      g.fillStyle = front;
      g.fillText(price(p), right + 8, y);
    };
    for (const o of this.x.account()?.orders ?? []) {
      if (o.market === this.x.market()) mark(o.trigger ?? o.price, o.side === 'buy' ? buy : sell, sheet, [6, 4]);
    }
    mark(this.list.at(-1)!.c, ink, paper, [1, 3]);

    let look = this.list.at(-1)!;
    if (this.pointer) {
      const [px, py] = this.pointer;
      const i = Math.max(0, Math.min(this.list.length - 1, Math.round(end - (right - 14 - px) / this.width)));
      look = this.list[i]!;
      g.strokeStyle = soft;
      const x = Math.round(xOf(i)) + 0.5;
      line(g, x, 0, x, bottom);
      if (py < floor) mark(low + ((floor - py) / (floor - top)) * (high - low), soft, sheet, []);
    }
    const when = new Intl.DateTimeFormat('uk', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit' }).format(look.t);
    this.caption.set(`${when}: відкриття ${price(look.o)}, максимум ${price(look.h)}, мінімум ${price(look.l)}, закриття ${price(look.c)}, обсяг ${count(look.v)}`);
  }
}

function line(g: CanvasRenderingContext2D, x1: number, y1: number, x2: number, y2: number) {
  g.beginPath();
  g.moveTo(x1, y1);
  g.lineTo(x2, y2);
  g.stroke();
}

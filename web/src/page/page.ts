import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { App } from '../app/app';
import { Flap } from '../app/flap';
import { Inside } from './inside';

/** The frame of the browser version: loading, trouble, and a line about where it works. */
@Component({
  selector: 'app-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [App, Flap],
  template: `
    <p class="where soft"><span>Працює у вашому браузері, без сервера</span> <a href="https://sp1ker2.github.io/" target="_top">Усі проєкти</a></p>
    @switch (inside.state()) {
      @case ('ready') { <app-root /> }
      @case ('loading') {
        <div class="hall">
          <h1>Біржа</h1>
          <p class="done"><app-flap [value]="percent()" /> %</p>
          <progress max="1" [value]="inside.loaded()" aria-label="Завантаження біржі"></progress>
          <p class="soft" role="status">{{ inside.loaded() < 1 ? 'Завантажуємо біржу у ваш браузер. Це близько 2 МБ.' : 'Роботи займають місця.' }}</p>
        </div>
      }
      @case ('moved') {
        <div class="hall">
          <h1>Біржа відкрита в іншій вкладці</h1>
          <p class="soft">Рахунок один, тому торги тривають лише там.</p>
          <button type="button" class="main" (click)="again()">Повернути сюди</button>
        </div>
      }
      @case ('broken') {
        <div class="hall">
          <h1>Біржа не відкрилася</h1>
          <p class="soft">Перевірте зв’язок і спробуйте ще раз. Потрібен браузер, не старший за 2023 рік.</p>
          <button type="button" class="main" (click)="again()">Спробувати ще раз</button>
        </div>
      }
    }
  `,
  styles: `
    .where { display: flex; flex-wrap: wrap; gap: 0 14px; justify-content: space-between; max-width: 1760px; margin: 0 auto; padding: 5px 16px; font-size: 13px; }
    .where a { color: inherit; text-underline-offset: 3px; }
    .hall { display: grid; align-content: center; justify-items: center; gap: 16px; min-height: 80dvh; padding: 0 16px; text-align: center; }
    h1 { font-size: 34px; line-height: 1.15; }
    .done { font-size: 30px; }
    progress { width: min(320px, 100%); height: 3px; border: 0; background: var(--rule); appearance: none; }
    progress::-webkit-progress-bar { background: var(--rule); }
    progress::-webkit-progress-value { background: var(--ink); transition: inline-size .3s; }
    progress::-moz-progress-bar { background: var(--ink); }
    @media (max-width: 760px) { .where { padding: 5px 10px; } .hall .soft { min-height: 44px; } h1 { font-size: 26px; } }
  `,
})
export class Page {
  protected inside = inject(Inside);
  protected again = () => location.reload();
  protected percent = computed(() => Math.round(this.inside.loaded() * 10_000));
}

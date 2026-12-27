import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { price } from './format';

/** The price on a split-flap board: changed letters turn over. */
@Component({
  selector: 'app-flap',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <span class="sr">{{ text() }}</span>
    <span class="board" aria-hidden="true">
      @for (c of letters(); track c.key) {
        <i [class.thin]="c.char === ',' || c.char === ' '">{{ c.char }}</i>
      }
    </span>
  `,
  styles: `
    .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
    .board { display: inline-flex; gap: 2px; perspective: 300px; }
    i { position: relative; width: 1.02em; padding: .1em 0; text-align: center; font-style: normal; font-weight: 600; line-height: 1.15; border-radius: 3px; background: var(--flap); color: var(--flap-ink); transform-origin: 50% 50%; animation: turn .28s ease-out; }
    i::after { content: ''; position: absolute; inset: 50% 0 auto; height: 1px; background: #0008; }
    .thin { width: .5em; }
    @keyframes turn { from { transform: rotateX(-88deg); } }
    @media (prefers-reduced-motion: reduce) { i { animation: none; } }
  `,
})
export class Flap {
  readonly value = input.required<number>();
  protected text = computed(() => price(this.value()));
  // The key has the letter in it: another letter is a new element, and it turns.
  protected letters = computed(() => [...this.text().replace(/\s/g, ' ')].map((char, i, all) => ({ char, key: `${all.length - i}${char}` })));
}

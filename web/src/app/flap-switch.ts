import { ChangeDetectionStrategy, Component } from '@angular/core';
import { dark, toggleTheme } from './theme';

/** A leaf of the split-flap board with the sun on one side and the moon on the other. */
@Component({
  selector: 'app-flap-switch',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<button type="button" role="switch" aria-label="Тёмная тема" title="Тёмная тема" [attr.aria-checked]="dark()" (click)="toggle()">
    <span class="leaf" aria-hidden="true">
      <svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="4.5" /><path d="M12 3v2.5M12 18.5V21M3 12h2.5M18.5 12H21M5.6 5.6l1.8 1.8M16.6 16.6l1.8 1.8M18.4 5.6l-1.8 1.8M7.4 16.6l-1.8 1.8" /></svg>
      <svg viewBox="0 0 24 24" class="back"><path class="full" d="M19.5 14.5A8 8 0 0 1 9.5 4.5a8 8 0 1 0 10 10z" /></svg>
    </span></button>`,
  styles: `
    button { display: block; width: 44px; height: 44px; perspective: 200px; }
    .leaf { position: relative; display: block; width: 40px; height: 40px; margin: auto; transform-style: preserve-3d; transition: transform .55s cubic-bezier(.5, 1.7, .5, 1); }
    svg { position: absolute; inset: 0; border-radius: 4px; background: var(--flap); fill: none; stroke: var(--flap-ink); stroke-width: 2; stroke-linecap: round; backface-visibility: hidden; padding: 7px; }
    circle, .full { fill: var(--flap-ink); }
    .back { transform: rotateX(180deg); }
    .leaf::after { content: ''; position: absolute; inset: 50% 0 auto; height: 1px; background: #0008; transform: translateZ(.5px); }
    [aria-checked='true'] .leaf { transform: rotateX(180deg); }
    button:hover .leaf { transform: rotateX(14deg); }
    [aria-checked='true']:hover .leaf { transform: rotateX(194deg); }
    @media (prefers-reduced-motion: reduce) { .leaf { transition: none; } }`,
})
export class FlapSwitch {
  protected readonly dark = dark;
  protected readonly toggle = toggleTheme;
}

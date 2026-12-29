const two = new Intl.NumberFormat('uk', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
const whole = new Intl.NumberFormat('uk', { maximumFractionDigits: 0 });
const clock = new Intl.DateTimeFormat('uk', { hour: '2-digit', minute: '2-digit', second: '2-digit' });

/** Kopecks as hryvnias. */
export const price = (kopecks: number) => two.format(kopecks / 100);
export const money = (kopecks: number) => `${two.format(kopecks / 100)} ₴`;
export const hryvnias = (kopecks: number) => `${whole.format(kopecks / 100)} ₴`;
export const count = (n: number) => whole.format(n);
export const percent = (part: number) => `${part > 0 ? '+' : part < 0 ? '−' : ''}${two.format(Math.abs(part))} %`;
export const signed = (kopecks: number) => `${kopecks > 0 ? '+' : kopecks < 0 ? '−' : ''}${whole.format(Math.abs(kopecks) / 100)} ₴`;
export const time = (ms: number) => clock.format(ms);
/** "184,20" or "184.2" to kopecks; NaN when it is not a price. */
export function parsePrice(text: string): number {
  const clean = text.replace(/[\s\u00a0\u202f₴]/g, '').replace(',', '.');
  return /^\d+(\.\d{1,2})?$/.test(clean) ? Math.round(Number(clean) * 100) : NaN;
}

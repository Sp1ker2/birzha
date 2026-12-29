import type { Fill } from './types';

const hryvnias = (kopecks: number) => (kopecks / 100).toFixed(2).replace('.', ',');
const two = (n: number) => String(n).padStart(2, '0');
const moment = (ms: number) => {
  const d = new Date(ms);
  return `${two(d.getDate())}.${two(d.getMonth() + 1)}.${d.getFullYear()} ${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())}`;
};

/** Own trades for Excel, oldest first. The last column is what the trade did to the money, so its sum is the whole change. */
export function table(fills: Fill[], names: Record<string, string>): string {
  const rows = fills.toSorted((a, b) => a.time - b.time || a.id - b.id).map((f) => {
    const sum = f.price * f.qty;
    return [moment(f.time), names[f.market] ?? f.market, f.side === 'buy' ? 'Покупка' : 'Продажа', f.qty, hryvnias(f.price), hryvnias(f.fee), hryvnias((f.side === 'buy' ? -sum : sum) - f.fee)];
  });
  return '\ufeff' + [['Время', 'Компания', 'Сделка', 'Штук', 'Цена', 'Комиссия', 'Деньги'], ...rows].map((r) => r.join(';') + '\r\n').join('');
}

export function save(text: string, name: string): void {
  const link = document.createElement('a');
  link.href = URL.createObjectURL(new Blob([text], { type: 'text/csv' }));
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}

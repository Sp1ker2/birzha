import { table } from './table';
import type { Fill } from './types';

const fill = (id: number, side: 'buy' | 'sell', price: number, qty: number, fee: number): Fill => ({ id, time: new Date(2027, 0, 5, 9, 3, id).getTime(), market: 'MEDV', price, qty, taker: side, side, fee });

describe('the table of trades', () => {
  it('goes from the oldest trade, and its last column is the change of the money', () => {
    const lines = table([fill(2, 'sell', 18500, 10, 93), fill(1, 'buy', 18420, 10, 92)], { MEDV: 'Медовик' }).split('\r\n');
    expect(lines).toEqual([
      '\ufeffВремя;Компания;Сделка;Штук;Цена;Комиссия;Деньги',
      '05.01.2027 09:03:01;Медовик;Покупка;10;184,20;0,92;-1842,92',
      '05.01.2027 09:03:02;Медовик;Продажа;10;185,00;0,93;1849,07',
      '',
    ]);
  });
});

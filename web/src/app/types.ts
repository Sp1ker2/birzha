export type Side = 'buy' | 'sell';
export type Kind = 'limit' | 'post_only' | 'ioc' | 'fok' | 'market' | 'stop';
export interface Listing { symbol: string; name: string; about: string; start: number; tick: number }
export interface Quote { symbol: string; last: number; day: number; bid: number; ask: number; halt?: number }
export interface Trade { id: number; time: number; market: string; price: number; qty: number; taker: Side }
export interface Fill extends Trade { side: Side; fee: number }
export interface Order { id: number; market: string; side: Side; kind: Kind; price: number; trigger?: number; qty: number; left: number; time: number }
export interface Holding { free: number; held: number; cost: number }
export interface Account {
  id: number; name: string; cash: number; held: number; worth: number; fees: number; robot: boolean;
  shares: Record<string, Holding>; orders: Order[]; fills: Fill[];
}
export interface Candle { t: number; o: number; h: number; l: number; c: number; v: number }
export interface Result { refusal?: string; id?: number; filled?: number; spent?: number; resting?: number; cancelled?: number }
export interface NewOrder { market: string; side: Side; kind: Kind; price?: number; trigger?: number; qty: number; ref?: string }
export interface Leader { id: number; name: string; robot: boolean; equity: number; profit: number; traded: number }
export interface Proof { commands: number; trades: number; accounts: number; granted: number; cash: number; fees: number; ok: boolean }
export interface News { id: number; time: number; market: string; good: boolean; text: string; visitor: boolean }
export type Level = [price: number, qty: number];
export interface Plan { market: string; strategy: string; params: Record<string, number>; step: number }
export interface Report {
  time: number[]; equity: number[]; hold: number[]; trades: { time: number; side: Side; price: number }[];
  profit: number; hold_profit: number; halves: [number, number]; drawdown: number; deals: number; wins: number | null; costs: number;
}

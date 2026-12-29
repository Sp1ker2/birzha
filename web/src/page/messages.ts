/** What the page says to the worker. */
export type ToWorker =
  | { t: 'ask'; id: number; method: string; path: string; body: string }
  | { t: 'open'; id: number; market: string }
  | { t: 'say'; id: number; text: string }
  | { t: 'save' };

/** What the worker answers. */
export type ToPage =
  | { t: 'loaded'; part: number }
  | { t: 'ready' }
  | { t: 'answer'; id: number; status: number; body: string }
  | { t: 'live'; id: number; text: string | null }
  | { t: 'moved' } // another tab has taken the exchange
  | { t: 'broken' };

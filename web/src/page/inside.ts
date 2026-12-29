import { type HttpBackend, HttpErrorResponse, type HttpEvent, type HttpRequest, HttpResponse } from '@angular/common/http';
import { inject, Injectable, signal } from '@angular/core';
import { Observable } from 'rxjs';
import type { Live } from '../app/exchange';
import type { ToPage, ToWorker } from './messages';

/** The connection between the page and the exchange in the worker. */
@Injectable({ providedIn: 'root' })
export class Inside {
  readonly state = signal<'loading' | 'ready' | 'moved' | 'broken'>('loading');
  /** How much of the exchange has come, from 0 to 1. */
  readonly loaded = signal(0);

  private worker = new Worker(new URL('./worker', import.meta.url), { type: 'module' });
  private last = 0;
  private waiting = new Map<number, (status: number, body: string) => void>();
  private connections = new Map<number, { hear: (text: string) => void; ended: () => void }>();

  constructor() {
    this.worker.onmessage = (e: MessageEvent<ToPage>) => this.hear(e.data);
    this.worker.onerror = () => this.stop('broken');
    addEventListener('pagehide', () => this.tell({ t: 'save' }));
  }

  private hear(m: ToPage) {
    if (m.t === 'loaded') this.loaded.set(m.part);
    else if (m.t === 'ready') this.state.set('ready');
    else if (m.t === 'answer') {
      this.waiting.get(m.id)?.(m.status, m.body);
      this.waiting.delete(m.id);
    } else if (m.t === 'live') {
      const connection = this.connections.get(m.id);
      if (m.text !== null) return connection?.hear(m.text);
      this.connections.delete(m.id);
      connection?.ended();
    } else this.stop(m.t);
  }

  private stop(why: 'moved' | 'broken') {
    this.worker.terminate();
    this.waiting.forEach((answer) => answer(0, ''));
    this.waiting.clear();
    this.connections.clear();
    this.state.set(why);
  }

  private tell(m: ToWorker) {
    this.worker.postMessage(m);
  }

  ask(method: string, path: string, body: string, answer: (status: number, body: string) => void) {
    const id = ++this.last;
    this.waiting.set(id, answer);
    this.tell({ t: 'ask', id, method, path, body });
  }

  live: Live = (market, hear, ended) => {
    const id = ++this.last;
    this.connections.set(id, { hear, ended });
    this.tell({ t: 'open', id, market });
    return (text) => this.tell({ t: 'say', id, text });
  };
}

/** Gives every request of the pages to the worker. */
@Injectable({ providedIn: 'root' })
export class InsideBackend implements HttpBackend {
  private inside = inject(Inside);
  handle(req: HttpRequest<unknown>): Observable<HttpEvent<unknown>> {
    return new Observable((to) => {
      this.inside.ask(req.method, req.urlWithParams, req.body === null ? '' : JSON.stringify(req.body), (status, text) => {
        const body: unknown = text ? JSON.parse(text) : null;
        if (status < 200 || status > 299) return to.error(new HttpErrorResponse({ status, error: body, url: req.url }));
        to.next(new HttpResponse({ status, body, url: req.url }));
        to.complete();
      });
    });
  }
}

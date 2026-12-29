import { HttpBackend, provideHttpClient } from '@angular/common/http';
import { inject, provideBrowserGlobalErrorListeners } from '@angular/core';
import { bootstrapApplication } from '@angular/platform-browser';
import { LIVE } from '../app/exchange';
import { Inside, InsideBackend } from './inside';
import { Page } from './page';

// The same pages, but the exchange lives in a worker and not on a server.
bootstrapApplication(Page, {
  providers: [
    provideBrowserGlobalErrorListeners(),
    provideHttpClient(),
    { provide: HttpBackend, useExisting: InsideBackend },
    { provide: LIVE, useFactory: () => inject(Inside).live },
  ],
}).catch((err) => console.error(err));

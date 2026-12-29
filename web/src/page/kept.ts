/** One value in IndexedDB: the saved exchange. All sites of the author share the origin, so the name matters. */
const NAME = 'birzha';

function store<T>(mode: IDBTransactionMode, use: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  return new Promise((done, fail) => {
    const opening = indexedDB.open(NAME, 1);
    opening.onupgradeneeded = () => opening.result.createObjectStore('kept');
    opening.onerror = () => fail(opening.error);
    opening.onsuccess = () => {
      const db = opening.result;
      const deal = db.transaction('kept', mode);
      const request = use(deal.objectStore('kept'));
      deal.oncomplete = () => (db.close(), done(request.result));
      deal.onerror = deal.onabort = () => (db.close(), fail(deal.error));
    };
  });
}

export const keep = (data: Uint8Array) => store('readwrite', (s) => s.put(data, 'exchange'));
export const remembered = async () => ((await store('readonly', (s) => s.get('exchange'))) as Uint8Array | undefined) ?? null;
export const forget = () => store('readwrite', (s) => s.delete('exchange'));

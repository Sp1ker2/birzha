import './built/wasm_exec.js';
import { forget, keep, remembered } from './kept';
import type { ToPage, ToWorker } from './messages';

interface Go { importObject: WebAssembly.Imports; run(instance: WebAssembly.Instance): Promise<void> }
interface Exchange {
  start(saved: Uint8Array | null): Promise<void>;
  ask(method: string, path: string, body: string): Promise<{ status: number; body: string }>;
  live(market: string, tell: (text: string | null) => void): (text?: string) => void;
  save(): Promise<Uint8Array<ArrayBuffer>>;
}
const world = globalThis as unknown as { Go: new () => Go; birzha: Exchange; birzhaReady: () => void };
const post = (m: ToPage) => postMessage(m);

const connections = new Map<number, (text?: string) => void>();
let saving = 0;
let mine = true;

async function save() {
  clearTimeout(saving);
  saving = 0;
  const data = await world.birzha.save();
  if (mine) await keep(data);
}
/** Not after every click: the state is a few megabytes. */
const saveSoon = () => (saving ||= setTimeout(() => save().catch(() => {}), 700) as unknown as number);

/**
 * One saved account cannot be used by two tabs at once. The newest tab takes
 * it, and the previous one stops.
 */
function takeOver() {
  return new Promise<void>((go) => {
    if (!navigator.locks) return go();
    navigator.locks.request('birzha', { steal: true }, () => {
      go();
      return new Promise(() => {});
    }).catch(() => {
      mine = false;
      go();
      post({ t: 'moved' });
    });
  });
}

/** The file is packed by us, not by the server, so its whole size is known. */
async function load() {
  const response = await fetch(new URL('exchange.bin', location.href), { cache: 'no-cache' });
  if (!response.ok || !response.body) throw new Error(`exchange.bin: ${response.status}`);
  const size = Number(response.headers.get('content-length')) || 2_000_000;
  let got = 0;
  const counted = response.body.pipeThrough(new TransformStream<Uint8Array<ArrayBuffer>, Uint8Array<ArrayBuffer>>({
    transform(chunk, to) {
      got += chunk.length;
      post({ t: 'loaded', part: Math.min(1, got / size) });
      to.enqueue(chunk);
    },
  }));
  const wasm = new Response(counted.pipeThrough(new DecompressionStream('gzip')), { headers: { 'Content-Type': 'application/wasm' } });
  const go = new world.Go();
  const { instance } = await WebAssembly.instantiateStreaming(wasm, go.importObject);
  const ready = new Promise<void>((done) => (world.birzhaReady = done));
  go.run(instance).finally(() => post({ t: 'broken' })); // it must never end
  await ready;
}

async function begin() {
  const [saved] = await Promise.all([takeOver().then(remembered).catch(() => null), load()]);
  try {
    await world.birzha.start(saved);
  } catch (e) {
    await forget().catch(() => {}); // perhaps it is the reason
    throw e;
  }
  post({ t: 'ready' });
  setInterval(() => save().catch(() => {}), 30_000);
}
const started = begin();
started.catch((e) => {
  console.error(e);
  post({ t: 'broken' });
});

onmessage = async ({ data: m }: MessageEvent<ToWorker>) => {
  await started;
  if (m.t === 'ask') {
    const { status, body } = await world.birzha.ask(m.method, m.path, m.body);
    post({ t: 'answer', id: m.id, status, body });
    if (m.method !== 'GET' && m.path !== '/robots/backtest') saveSoon();
  } else if (m.t === 'open') {
    connections.set(m.id, world.birzha.live(m.market, (text) => {
      if (text === null) connections.delete(m.id);
      post({ t: 'live', id: m.id, text });
    }));
  } else if (m.t === 'say') connections.get(m.id)?.(m.text);
  else if (saving) await save().catch(() => {});
};

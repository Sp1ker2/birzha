import { randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { expect, test, type APIResponse, type Page } from '@playwright/test'
import Ajv2020 from 'ajv/dist/2020.js'
import addFormats from 'ajv-formats'

// The running exchange is asked for everything, and every answer must be exactly what the documentation promises.
const doc = JSON.parse(readFileSync('../web/public/docs/openapi.json', 'utf8'))
const ajv = new Ajv2020({ strict: false, allErrors: true })
addFormats.default(ajv)
ajv.addSchema({ $id: 'doc', components: doc.components })
const absolute = (x: unknown): unknown => JSON.parse(JSON.stringify(x).replaceAll('"#/components', '"doc#/components'))
function fits(schema: unknown, answer: unknown, what: string) {
  const check = ajv.compile(absolute(schema) as object)
  expect(check(answer), `${what}: ${ajv.errorsText(check.errors)}`).toBe(true)
}
/** The answer has this code, and the documentation knows both the code and the body. */
async function promised(answer: APIResponse, verb: string, path: string, code: number) {
  expect(answer.status(), `${verb} ${path}: ${await answer.text()}`).toBe(code)
  const r = doc.paths[path][verb].responses[code]
  expect(r, `${verb} ${path} may answer ${code}`).toBeTruthy()
  const body = await answer.json()
  fits((r.$ref ? doc.components.responses[r.$ref.split('/').pop()] : r).content['application/json'].schema, body, `${verb} ${path} ${code}`)
  return body
}

test('the answers are what the documentation promises', async ({ playwright, baseURL }) => {
  const person = await playwright.request.newContext({ baseURL })
  await promised(await person.get('/api/account'), 'get', '/api/account', 401)
  await promised(await person.post('/api/session'), 'post', '/api/session', 201)
  await promised(await person.post('/api/session'), 'post', '/api/session', 200)
  const { key } = await promised(await person.post('/api/key'), 'post', '/api/key', 200)
  const program = await playwright.request.newContext({ baseURL, extraHTTPHeaders: { Authorization: `Bearer ${key}` } })

  const { quotes } = await promised(await program.get('/api/markets'), 'get', '/api/markets', 200)
  const candles = '/api/candles'
  expect(await promised(await program.get(`${candles}?market=MEDV&step=60&n=100`), 'get', candles, 200)).toHaveLength(100)
  await promised(await program.get(`${candles}?market=GOLD&step=60`), 'get', candles, 404)
  await promised(await program.get('/api/leaders'), 'get', '/api/leaders', 200)
  await promised(await program.get('/api/proof'), 'get', '/api/proof', 200)

  // The example of the documentation works; the same order sent again is not a second one.
  const orders = '/api/orders'
  const low = Math.floor((quotes.find((q: { symbol: string }) => q.symbol === 'PARS').last * 0.8) / 10) * 10
  const place = [{ market: 'PARS', side: 'buy', kind: 'limit', price: low, qty: 10, ref: randomUUID() }, { market: 'PARS', side: 'buy', kind: 'market', qty: 5 }]
  const { placed } = await promised(await program.post(orders, { data: { place } }), 'post', orders, 200)
  expect(placed[0]).toMatchObject({ resting: 10 })
  const again = await promised(await program.post(orders, { data: { place: [place[0]] } }), 'post', orders, 200)
  expect(again.placed[0].id).toBe(placed[0].id)
  const stop = { market: 'PARS', side: 'sell', kind: 'stop', trigger: low, qty: 5 }
  const poor = { market: 'PARS', side: 'sell', kind: 'market', qty: 500 }
  const more = await promised(await program.post(orders, { data: { place: [stop, poor] } }), 'post', orders, 200)
  expect(more.placed[1].refusal).toBe('no_shares')
  const account = await promised(await program.get('/api/account'), 'get', '/api/account', 200)
  expect(account.orders).toHaveLength(2)
  expect(account.fills).not.toHaveLength(0)
  const { cancelled } = await promised(await program.post(orders, { data: { cancel: [placed[0].id], cancel_all: 'MEDV' } }), 'post', orders, 200)
  expect(cancelled).toHaveLength(2)
  await promised(await program.post(orders, { data: { gift: true } }), 'post', orders, 400)

  // What needs the person, and not a key.
  await promised(await person.put('/api/name', { data: { name: 'Хитрий борсук' } }), 'put', '/api/name', 200)
  await promised(await person.put('/api/name', { data: { name: 'Б' } }), 'put', '/api/name', 400)
  await promised(await program.post('/api/key'), 'post', '/api/key', 403)

  const plan = { market: 'MEDV', strategy: 'crossing', params: { fast: 10, slow: 40 }, step: 60 }
  await promised(await program.post('/robots/backtest', { data: plan }), 'post', '/robots/backtest', 200)
  await promised(await program.post('/robots/backtest', { data: { ...plan, market: 'GOLD' } }), 'post', '/robots/backtest', 404)
  await promised(await program.post('/robots/backtest', { data: { ...plan, params: {} } }), 'post', '/robots/backtest', 422)
  await promised(await program.post('/robots/backtest', { data: { ...plan, step: 7 } }), 'post', '/robots/backtest', 422)
  const hire = '/robots/hire'
  await promised(await program.post(hire, { data: { ...plan, key: 'x'.repeat(26), money: 100_000 } }), 'post', hire, 403)
  await promised(await program.post(hire, { data: { ...plan, key, money: 100_000 } }), 'post', hire, 201)
  await promised(await program.post(hire, { data: { ...plan, key, money: 100_000 } }), 'post', hire, 409)
  await promised(await program.get('/robots/news'), 'get', '/robots/news', 200)
  await promised(await program.post('/robots/news', { data: { market: 'GOLD', good: true } }), 'post', '/robots/news', 404)

  await promised(await person.delete('/api/key'), 'delete', '/api/key', 200)
  await promised(await program.get('/api/account'), 'get', '/api/account', 401) // the key is dead at once
})

interface Heard { t: string; market?: string; n?: number; account?: { orders: { qty: number }[] } }
/** Does in the page what the example of the documentation does, and keeps all the messages. */
const listen = (page: Page) => page.evaluate(() => {
  const heard: unknown[] = []
  const live = new WebSocket(`${location.origin.replace('http', 'ws')}/api/live?market=MEDV`)
  live.onmessage = (e) => heard.push(JSON.parse(e.data))
  Object.assign(window, { heard, live })
})
const heard = (page: Page) => page.evaluate(() => (window as unknown as { heard: unknown[] }).heard) as Promise<Heard[]>

test('the live messages are what the documentation promises', async ({ page }) => {
  await page.goto('/docs/')
  await page.request.post('/api/session')
  await listen(page)
  await expect.poll(async () => new Set((await heard(page)).map((m) => m.t)).size).toBe(4)
  await page.request.post('/api/orders', { data: { place: [{ market: 'SMVR', side: 'buy', kind: 'limit', price: 12_000, qty: 7 }] } })
  await expect.poll(async () => (await heard(page)).findLast((m) => m.t === 'account')!.account!.orders.length).toBe(1)
  await page.evaluate(() => (window as unknown as { live: WebSocket }).live.send('{"market": "PARS"}'))
  await expect.poll(async () => (await heard(page)).filter((m) => m.t === 'book').map((m) => m.market)).toEqual(['MEDV', 'PARS'])
  await expect.poll(async () => (await heard(page)).findLast((m) => m.t === 'diff')?.market).toBe('PARS')

  const all = await heard(page)
  const known = Object.fromEntries(doc.paths['/api/live'].get['x-messages'].map((m: { name: string; schema: unknown }) => [m.name, m.schema]))
  for (const m of all) fits(known[m.t], m, `live ${m.t}`)
  // The numbers grow by one, so a loss is noticed.
  let last: Heard | undefined
  for (const m of all.filter((m) => m.n !== undefined)) {
    if (m.t === 'diff' && last?.market === m.market) expect(m.n).toBe(last!.n! + 1)
    last = m
  }
})

test('the page of the documentation gets a key and trades', async ({ page }) => {
  await page.goto('/docs/')
  await expect(page.getByRole('heading', { name: 'API Біржа' })).toBeVisible()
  await page.getByRole('button', { name: 'Отримати ключ для спроб' }).click()
  await expect(page.getByText('Ключ готовий')).toBeVisible()
  for (const id of ['#orders', '#account', '#dropKey']) { // the last one takes the cookie, although there is a key
    const card = page.locator(id)
    await card.getByText('Спробувати').click()
    await card.getByRole('button', { name: 'Надіслати' }).click()
    await expect(card.locator('.answer .ok')).toHaveText(/^200 /)
  }
  await expect(page.locator('#live')).toContainText('Ви надсилаєте')
})

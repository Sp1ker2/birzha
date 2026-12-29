import { readFile } from 'node:fs/promises'
import { expect, test, type Page } from '@playwright/test'

const ticket = (page: Page) => page.locator('app-ticket')
const said = (page: Page) => ticket(page).getByRole('status')
async function open(page: Page, market = 'MEDV') {
  await page.goto(`/?market=${market}`)
  await expect(page.locator('app-book .bids button').first()).toBeVisible()
  await expect(ticket(page).getByText('1 000 000,00 ₴')).toBeVisible()
}
const last = async (page: Page, market: string): Promise<number> => (await (await page.request.get('/api/markets')).json()).quotes.find((q: { symbol: string }) => q.symbol === market).last

test('buy at once, then sell; the money is right and survives a reload', async ({ page }) => {
  await open(page)
  await ticket(page).locator('[name=qty]').fill('100')
  await ticket(page).locator('.send').click()
  await expect(said(page)).toContainText('Куплено 100 по')
  const row = page.locator('app-orders section').first().getByRole('row', { name: /Медовик/ })
  await expect(row).toContainText('100')

  const account = await (await page.request.get('/api/account')).json()
  const spent = account.fills.reduce((n: number, f: { price: number; qty: number; fee: number }) => n + f.price * f.qty + f.fee, 0)
  expect(account.cash + account.held).toBe(100_000_000 - spent)

  await page.reload()
  await expect(row).toContainText('100')
  await ticket(page).getByRole('button', { name: 'Продати', exact: true }).click()
  await ticket(page).getByRole('button', { name: '100 %' }).click()
  await ticket(page).locator('.send').click()
  await expect(said(page)).toContainText('Продано 100 по')
  await expect(row).toHaveCount(0)
})

test('an order waits in the book and is cancelled', async ({ page }) => {
  await open(page, 'PARS')
  await page.locator('app-book .bids button').nth(8).click()
  await ticket(page).locator('[name=qty]').fill('3')
  await ticket(page).locator('.send').click()
  await expect(said(page)).toContainText('У стакані чекають 3')
  await expect(page.getByText('3 із 3')).toBeVisible()
  await page.getByRole('button', { name: /Скасувати заявку/ }).click()
  await expect(page.getByText('Відкритих заявок немає')).toBeVisible()
  await expect(ticket(page).getByText('1 000 000,00 ₴')).toBeVisible()
})

test('own trades are saved as a table, and its sum is right', async ({ page }) => {
  await open(page)
  await expect(page.getByRole('button', { name: 'завантажити для Excel' })).toHaveCount(0)
  await ticket(page).locator('[name=qty]').fill('70')
  await ticket(page).locator('.send').click()
  await expect(said(page)).toContainText('Куплено 70 по')
  const saved = page.waitForEvent('download')
  await page.getByRole('button', { name: 'завантажити для Excel' }).click()
  const rows = (await readFile(await (await saved).path(), 'utf8')).trim().split('\r\n').slice(1).map((r) => r.split(';'))
  expect(rows.reduce((n, r) => n + Number(r[3]), 0)).toBe(70)
  const { cash, held } = await (await page.request.get('/api/account')).json()
  expect(rows.reduce((n, r) => n + Math.round(Number(r[6]!.replace(',', '.')) * 100), 0)).toBe(cash + held - 100_000_000)
})

test('a lost answer: the order is sent again and is not done twice', async ({ page }) => {
  await open(page)
  let asked = 0
  await page.route('**/api/orders', async (route) => {
    asked++
    if (asked > 2) return route.continue()
    await route.fetch() // the exchange has done it, but the browser does not know
    await route.abort()
  })
  await ticket(page).locator('[name=qty]').fill('40')
  await ticket(page).locator('.send').click()
  await expect(said(page)).toContainText('двічі вона не виконається')
  await expect(said(page)).toContainText('Куплено 40 по', { timeout: 15_000 })
  expect(asked).toBe(3)
  const account = await (await page.request.get('/api/account')).json()
  expect(account.shares.MEDV.free).toBe(40)
})

test('impossible orders are explained before sending', async ({ page }) => {
  await open(page)
  await ticket(page).locator('[name=qty]').fill('9999999')
  await expect(ticket(page).getByText(/не більше/)).toBeVisible()
  await expect(ticket(page).locator('.send')).toBeDisabled()
})

test('bad news push the price down', async ({ page }) => {
  await open(page, 'RKTA')
  const before = await last(page, 'RKTA')
  await page.getByRole('button', { name: /Погану/ }).click()
  await expect(page.locator('app-news li').first()).toContainText('▼')
  await expect.poll(() => last(page, 'RKTA'), { timeout: 40_000 }).toBeLessThan(before * 0.98)
})

test('a robot is checked on the past and hired', async ({ page }) => {
  await open(page, 'SMVR')
  await page.getByRole('button', { name: 'Свій робот' }).click()
  await page.getByRole('button', { name: 'Перевірити на минулому' }).click()
  await expect(page.locator('app-lab svg path')).toHaveCount(2)
  await page.getByRole('button', { name: /Довірити роботові/ }).click()
  await expect(page.getByText('Робот торгує на вашому рахунку')).toBeVisible()
  await page.getByRole('button', { name: 'Зупинити' }).click()
  await expect(page.getByRole('button', { name: /Довірити роботові/ })).toBeVisible()
})

test('the exchange proves that nothing was lost', async ({ page }) => {
  await open(page)
  await page.getByRole('button', { name: 'Лідери та звірка' }).click()
  await expect(page.getByRole('heading', { name: 'Усе сходиться' })).toBeVisible()
  await expect(page.locator('dd.sum')).toHaveText('0,00 ₴')
})

test('phone: no sideways scroll; the theme is kept', async ({ browser }) => {
  const page = await (await browser.newContext({ viewport: { width: 360, height: 740 }, colorScheme: 'light' })).newPage()
  await open(page)
  for (const tab of ['Свій робот', 'Лідери та звірка', 'Мій рахунок']) {
    await page.getByRole('button', { name: tab }).click()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
  }
  await page.getByRole('switch', { name: 'Темна тема' }).click()
  await page.reload()
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
  await expect(page.getByRole('switch', { name: 'Темна тема' })).toBeChecked()
})

test('no screen needs sideways scrolling', async ({ page }) => {
  await open(page)
  for (const [width, height] of [[320, 640], [844, 390], [768, 1024], [1024, 768], [1920, 1080], [2560, 1440]] as const) {
    await page.setViewportSize({ width, height })
    expect(await page.evaluate(() => document.documentElement.scrollWidth), `${width}x${height}`).toBeLessThanOrEqual(width)
    await expect(page.getByRole('switch', { name: 'Темна тема' })).toBeInViewport({ ratio: 1 })
  }
})

test('inner doors are closed', async ({ page }) => {
  expect((await page.request.post('/internal/accounts', { data: {}, headers: { 'X-Internal-Key': 'x' } })).status()).toBe(404)
})

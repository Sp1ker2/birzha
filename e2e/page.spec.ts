import { expect, test as base, type FrameLocator, type Page } from '@playwright/test'

/** Every page must work without errors, failed requests and strangers. */
const test = base.extend<{ quiet: void }>({
  quiet: [async ({ context }, use) => {
    const trouble: string[] = []
    context.on('weberror', (e) => trouble.push(e.error().message))
    context.on('console', (m) => m.type() === 'error' && trouble.push(m.text()))
    // A page that is left stops its downloads: that is not a failure.
    context.on('requestfailed', (r) => r.failure()?.errorText !== 'net::ERR_ABORTED' && trouble.push(`${r.url()} ${r.failure()?.errorText}`))
    context.on('request', (r) => /^(blob|data):|127\.0\.0\.1/.test(r.url()) || trouble.push(`a stranger: ${r.url()}`))
    context.on('response', (r) => r.status() >= 400 && r.request().resourceType() !== 'document' && trouble.push(`${r.status()} ${r.url()}`))
    await use()
    expect(trouble.filter((t) => !t.includes('404 (Not Found)'))).toEqual([])
  }, { auto: true }],
})

const ticket = (page: Page | FrameLocator) => page.locator('app-ticket')
async function open(page: Page, market = 'MEDV') {
  await page.goto(`/birzha/?market=${market}`)
  await expect(page.locator('app-book .bids button').first()).toBeVisible()
}
const last = async (page: Page) => Number((await page.locator('app-flap .sr').textContent())!.replace(/\s/g, '').replace(',', '.'))
const wide = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth)

test('buy, wait in the queue, cancel; the account is there after a reload', async ({ page }) => {
  await open(page)
  await ticket(page).locator('[name=qty]').fill('100')
  await ticket(page).locator('.send').click()
  await expect(ticket(page).getByRole('status')).toContainText('Куплено 100 по')
  await page.locator('app-book .bids button').nth(8).click()
  await ticket(page).locator('[name=qty]').fill('3')
  await ticket(page).locator('.send').click()
  await expect(ticket(page).getByRole('status')).toContainText('У стакані чекають 3')
  const name = await page.locator('.me button').textContent()
  await page.waitForTimeout(2500) // it is saved a moment later
  await page.reload()
  await expect(page.locator('app-orders section').first().getByRole('row', { name: /Медовик/ })).toContainText('100')
  await expect(page.locator('.me button')).toHaveText(name!)
  await page.getByRole('button', { name: /Скасувати заявку/ }).click()
  await expect(page.getByText('Відкритих заявок немає')).toBeVisible()
})

test('the chart has a past, bad news push the price down', async ({ page }) => {
  await open(page, 'RKTA')
  await expect(page.locator('app-chart .bar p')).toContainText('обсяг')
  const before = await last(page)
  await page.getByRole('button', { name: /Погану/ }).click()
  await expect(page.locator('app-news li').first()).toContainText('▼')
  await expect.poll(() => last(page), { timeout: 40_000 }).toBeLessThan(before * 0.98)
})

test('a rule is checked on the past and hired; everything adds up', async ({ page }) => {
  await open(page, 'SMVR')
  await page.getByRole('button', { name: 'Свій робот' }).click()
  for (const rule of ['Відскок', 'Прорив', 'Дві середні']) {
    await page.getByLabel('Правило').selectOption(rule)
    await expect(page.locator('app-lab svg path')).toHaveCount(2)
  }
  await page.getByRole('button', { name: /Довірити роботові/ }).click()
  await expect(page.getByText('Робот торгує на вашому рахунку')).toBeVisible()
  await page.getByRole('button', { name: 'Зупинити' }).click()
  await expect(page.getByRole('button', { name: /Довірити роботові/ })).toBeVisible()
  await page.getByRole('button', { name: 'Лідери та звірка' }).click()
  await expect(page.getByRole('heading', { name: 'Усе сходиться' })).toBeVisible()
  await expect(page.locator('dd.sum')).toHaveText('0,00 ₴')
})

test('the newest tab has the account, the older one steps aside', async ({ page, context }) => {
  await open(page)
  const second = await context.newPage()
  await open(second)
  await expect(page.getByRole('heading', { name: 'Біржа відкрита в іншій вкладці' })).toBeVisible()
  await page.getByRole('button', { name: 'Повернути сюди' }).click()
  await expect(page.locator('app-book .bids button').first()).toBeVisible()
  await expect(second.getByRole('heading', { name: 'Біржа відкрита в іншій вкладці' })).toBeVisible()
})

test('any address opens the exchange', async ({ page }) => {
  await page.goto('/birzha/some/old/link?market=PARS')
  await expect(page.locator('app-book .bids button').first()).toBeVisible()
  await expect(page.locator('.price h2')).toHaveText('Парус')
})

test('works in a frame of the portfolio', async ({ page }) => {
  await page.goto('/frame')
  const frame = page.frameLocator('iframe')
  await expect(frame.locator('app-book .bids button').first()).toBeVisible()
  await ticket(frame).locator('.send').click()
  await expect(ticket(frame).getByRole('status')).toContainText('Куплено 10 по')
  await expect(frame.getByRole('link', { name: 'Усі проєкти' })).toHaveAttribute('target', '_top')
})

for (const colorScheme of ['light', 'dark'] as const) {
  test.describe(colorScheme, () => {
    test.use({ colorScheme })
    test('fits every screen', async ({ page }) => {
      await open(page)
      for (const [width, height] of [[320, 640], [390, 844], [1280, 800]] as const) {
        await page.setViewportSize({ width, height })
        for (const tab of ['Свій робот', 'Лідери та звірка', 'Мій рахунок']) {
          await page.getByRole('button', { name: tab }).click()
          expect(await wide(page), `${width}, ${tab}`).toBeLessThanOrEqual(width)
        }
        await expect(page.getByText('Працює у вашому браузері, без сервера')).toBeVisible()
      }
    })
  })
}

for (const [width, height] of [[320, 640], [390, 844], [1280, 800]] as const) {
  test(`nothing jumps while the page opens on a slow line, ${width}`, async ({ page }) => {
    const line = await page.context().newCDPSession(page)
    await line.send('Network.enable')
    await line.send('Network.emulateNetworkConditions', { offline: false, latency: 150, downloadThroughput: 400_000, uploadThroughput: 90_000 })
    await page.setViewportSize({ width, height })
    await page.addInitScript(() => {
      Object.assign(window, { jumps: 0 })
      new PerformanceObserver((list) => {
        for (const e of list.getEntries()) (window as unknown as { jumps: number }).jumps += (e as PerformanceEntry & { value: number }).value
      }).observe({ type: 'layout-shift', buffered: true })
    })
    await open(page)
    await expect(page.locator('.me button')).not.toHaveText('…')
    await page.waitForTimeout(1500)
    expect(await page.evaluate(() => (window as unknown as { jumps: number }).jumps)).toBeLessThan(0.05) // 0.1 is what Google calls good
  })
}

base('without the file of the exchange the page says so and tries again', async ({ page }) => {
  await page.context().route('**/exchange.bin', (r) => r.abort())
  await page.goto('/birzha/')
  await expect(page.getByRole('heading', { name: 'Біржа не відкрилася' })).toBeVisible()
  await page.context().unroute('**/exchange.bin')
  await page.getByRole('button', { name: 'Спробувати ще раз' }).click()
  await expect(page.locator('app-book .bids button').first()).toBeVisible()
})

// The page of the documentation asks if there is a server, and is refused: this is not a failure, so without the check of quietness.
base('the description of the API is published too, and says that there is no server here', async ({ page }) => {
  await open(page)
  await page.getByRole('link', { name: 'API', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'API Біржа' })).toBeVisible()
  await expect(page.locator('article')).not.toHaveCount(0)
  await expect(page.getByText('Адреса: http://localhost:8105')).toBeVisible()
  for (const width of [320, 1280]) {
    await page.setViewportSize({ width, height: 800 })
    expect(await wide(page), `${width}`).toBeLessThanOrEqual(width)
  }
})

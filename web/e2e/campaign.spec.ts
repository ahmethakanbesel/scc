import { expect, test } from '@playwright/test'

// The marketer's main path in the browser, against the mock LLM and provider. Quiet hours are switched
// off first so the test doesn't depend on the time of day.
test('brief to live sending', async ({ page, request }) => {
  await page.goto('/login')
  await page.getByLabel(/E-posta|Email/).fill('admin@example.com')
  await page.getByLabel(/Şifre|Password/).fill('admin')
  await page.getByRole('button', { name: /Giriş yap|Sign in/ }).click()
  await expect(page).toHaveURL(/\/t\/acme-moda\/campaigns/)

  // English UI for stable labels.
  await page.getByRole('button', { name: 'EN' }).click()

  const cookies = await page.context().cookies()
  const headers = { Cookie: cookies.map((c) => `${c.name}=${c.value}`).join('; ') }
  const settings = await (await request.get('/api/t/acme-moda/settings', { headers })).json()
  await request.put('/api/t/acme-moda/settings', { headers, data: { ...settings, quiet_hours_start: null, quiet_hours_end: null } })

  await page.goto('/t/acme-moda/campaigns/new')
  await page.getByRole('textbox', { name: 'Brief' }).fill(
    "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. İki versiyon dene, yarı yarıya.",
  )
  await page.getByRole('button', { name: 'Propose a plan' }).click()
  await expect(page.getByText('Items left in cart')).toBeVisible({ timeout: 30_000 })
  await expect(page.getByText('Matching')).toBeVisible()

  await page.getByRole('button', { name: 'Write the content' }).click()
  await expect(page.getByRole('button', { name: 'Review and approve' })).toBeVisible({ timeout: 60_000 })
  await expect(page.getByText('Passes checks').first()).toBeVisible()

  // A plain-language change to the audience only: the written content stays valid (DECISIONS.md, 38).
  await page.getByRole('textbox', { name: 'What should change?' }).first().fill("Ankara'yı da ekle")
  await page.getByRole('button', { name: 'Propose' }).first().click()
  await expect(page.getByText('Accepting keeps the written content as it is.')).toBeVisible({ timeout: 30_000 })
  await page.getByRole('button', { name: 'Accept' }).click()
  await expect(page.getByText('Ankara').first()).toBeVisible()
  await expect(page.getByRole('button', { name: 'Review and approve' })).toBeVisible()

  // A content change, accepted for the first proposal.
  await page.getByRole('textbox', { name: 'What should change?' }).last().fill('Ücretsiz kargoyu da belirt')
  await page.getByRole('button', { name: 'Propose' }).last().click()
  await page.getByRole('button', { name: 'Accept' }).first().click({ timeout: 60_000 })
  await expect(page.getByText(/ücretsiz kargo/i).first()).toBeVisible()
  await expect(page.getByRole('button', { name: 'Review and approve' })).toBeVisible()

  // Approving and sending each go through a review of what the send will do (PRODUCT.md, principle 1).
  await page.getByRole('button', { name: 'Review and approve' }).click()
  const review = page.getByRole('dialog')
  await expect(review.getByText('Matching customers', { exact: true })).toBeVisible()
  await review.getByRole('button', { name: 'Approve', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Approved' })).toBeFocused()
  await page.getByRole('button', { name: 'Review and send' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Launch now' }).click()
  await expect(page).toHaveURL(/\/live$/)
  await expect(page.getByText('Messages per second')).toBeVisible()
  await expect(page.getByText('Delivered').first()).toBeVisible()
  await expect(async () => {
    const sent = await page.getByText('Sent', { exact: true }).first().locator('xpath=following-sibling::div').first().innerText()
    expect(Number(sent.replace(/\D/g, ''))).toBeGreaterThan(0)
  }).toPass({ timeout: 60_000 })
})

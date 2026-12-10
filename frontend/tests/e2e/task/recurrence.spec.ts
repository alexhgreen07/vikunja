import {test, expect} from '../../support/fixtures'
import {ProjectFactory} from '../../factories/project'
import {TaskFactory} from '../../factories/task'

// The recurrence engine preserves the anchor's wall clock and walks
// occurrences in UTC (pinned by pkg/recurrence), so a due date seeded at
// 09:00 UTC re-opens at the next occurrence's 09:00 UTC exactly.
function nextMondayUTC0900(): Date {
	const from = new Date(Date.now() + 25 * 3_600_000)
	const out = new Date(Date.UTC(from.getUTCFullYear(), from.getUTCMonth(), from.getUTCDate(), 9, 0, 0, 0))
	while (out.getUTCDay() !== 1 || out.getTime() <= from.getTime()) {
		out.setUTCDate(out.getUTCDate() + 1)
	}
	return out
}

test.describe('Task recurrence', () => {
	test.beforeEach(async () => {
		await ProjectFactory.create(1, {id: 1})
	})

	test('sets repeat-every-day via preset button', async ({authenticatedPage: page, apiContext, userToken}) => {
		const [task] = await TaskFactory.create(1, {
			id: 1,
			project_id: 1,
			due_date: new Date(Date.now() + 86_400_000).toISOString(),
		}, false)
		await page.goto(`/tasks/${task.id}`)

		await page.locator('.task-view .property-repeat .property-value-button').click()

		const save = page.waitForResponse(r =>
			new URL(r.url()).pathname.endsWith(`/tasks/${task.id}`) && r.request().method() === 'PATCH',
		)
		await page.getByRole('button', {name: 'Every Day'}).click()
		expect((await save).ok()).toBeTruthy()
		const response = await apiContext.get(`/api/v2/tasks/${task.id}`, {headers: {Authorization: `Bearer ${userToken}`}})
		expect((await response.json()).repeat_after).toBe(86400)
	})

	test('completing a recurring task reopens with advanced due date', async ({
		authenticatedPage: page, apiContext, userToken,
	}) => {
		const originalDue = new Date(Date.now() + 86_400_000)
		const [task] = await TaskFactory.create(1, {
			id: 1,
			project_id: 1,
			due_date: originalDue.toISOString(),
			repeat_after: 86400,
		}, false)

		await page.goto(`/tasks/${task.id}`)

		const completed = page.waitForResponse(r =>
			new URL(r.url()).pathname.endsWith(`/tasks/${task.id}`) && r.request().method() === 'PATCH',
		)
		await page.locator('.task-view .action-buttons .button').filter({hasText: 'Mark task done!'}).click()
		await completed

		// Fetch fresh state from the API to verify the backend regenerated the task.
		const resp = await apiContext.get(`tasks/${task.id}`, {
			headers: {Authorization: `Bearer ${userToken}`},
		})
		expect(resp.ok()).toBe(true)
		const refreshed = await resp.json()
		expect(refreshed.done).toBe(false)
		const newDue = new Date(refreshed.due_date).getTime()
		// addRepeatIntervalToTime: when the original due date is still in the
		// future, the backend advances it by exactly one interval (86400s here).
		// Tolerance of <5s absorbs sub-second timestamp round-tripping between
		// the JS Date → ISO string → backend time.Time → JSON response path.
		expect(newDue - originalDue.getTime()).toBeCloseTo(86_400_000, -4)
	})

	test('monthly repeat mode hides the amount field', async ({authenticatedPage: page}) => {
		const [task] = await TaskFactory.create(1, {id: 1, project_id: 1}, false)
		await page.goto(`/tasks/${task.id}`)

		await page.locator('.task-view .property-repeat .property-value-button').click()

		await expect(page.locator('#repeatMode')).toBeVisible()
		// Amount input is visible in the default repeat mode
		await expect(page.locator('input[placeholder*="amount" i]')).toHaveCount(1)

		await page.locator('#repeatMode').selectOption({label: 'Monthly'})

		await expect(page.locator('input[placeholder*="amount" i]')).toHaveCount(0)
	})

	test('an RRULE task completes and re-opens at the next occurrence', async ({authenticatedPage: page, apiContext, userToken}) => {
		// Anchor: the next Monday 09:00 UTC at least 25h out. A future anchor
		// means each completion advances exactly one occurrence (the
		// early-completion contract pinned by pkg/recurrence): Mon -> next Mon
		// is +7 days at the same wall clock.
		const anchor = nextMondayUTC0900()
		const [task] = await TaskFactory.create(1, {
			id: 1,
			project_id: 1,
			due_date: anchor.toISOString(),
			repeat_rule: 'FREQ=WEEKLY;BYDAY=MO',
		}, false)

		await page.goto(`/tasks/${task.id}`)

		const completed = page.waitForResponse(r =>
			new URL(r.url()).pathname.endsWith(`/tasks/${task.id}`) && r.request().method() === 'PATCH',
		)
		await page.locator('.task-view .action-buttons .button').filter({hasText: 'Mark task done!'}).click()
		await completed

		// Fetch fresh state from the API: the rule survived, the task re-opened
		// and the due date moved to the next occurrence, exactly.
		const resp = await apiContext.get(`tasks/${task.id}`, {
			headers: {Authorization: `Bearer ${userToken}`},
		})
		expect(resp.ok()).toBe(true)
		const refreshed = await resp.json()
		expect(refreshed.done).toBe(false)
		expect(refreshed.repeat_rule).toBe('FREQ=WEEKLY;BYDAY=MO')
		expect(new Date(refreshed.due_date).getTime()).toBe(anchor.getTime() + 7 * 86_400_000)
	})

	test('the repeat editor matches a stored rule to its preset and replaces it on change', async ({authenticatedPage: page, apiContext, userToken}) => {
		const [task] = await TaskFactory.create(1, {
			id: 1,
			project_id: 1,
			due_date: new Date(Date.now() + 86_400_000).toISOString(),
			repeat_rule: 'FREQ=MONTHLY;INTERVAL=3',
		}, false)
		await page.goto(`/tasks/${task.id}`)

		// The summary humanizes the stored rule (P5) ...
		await expect(page.locator('.task-view .property-repeat .property-value-button')).toContainText('Every 3 months')

		// ... and the editor matches the named quarterly preset.
		await page.locator('.task-view .property-repeat .property-value-button').click()
		await expect(page.locator('#repeatRulePreset')).toHaveValue('quarterly')

		// Switching to the daily preset replaces the rule and clears the
		// legacy interval (mutual exclusion, design 7.2).
		const save = page.waitForResponse(r =>
			new URL(r.url()).pathname.endsWith(`/tasks/${task.id}`) && r.request().method() === 'PATCH',
		)
		await page.locator('#repeatRulePreset').selectOption('daily')
		expect((await save).ok()).toBeTruthy()

		const resp = await apiContext.get(`tasks/${task.id}`, {headers: {Authorization: `Bearer ${userToken}`}})
		const refreshed = await resp.json()
		expect(refreshed.repeat_rule).toBe('FREQ=DAILY')
		expect(refreshed.repeat_after).toBe(0)
	})

	test('the advanced RRULE input rejects a bad shape without touching the stored rule', async ({authenticatedPage: page, apiContext, userToken}) => {
		const [task] = await TaskFactory.create(1, {
			id: 1,
			project_id: 1,
			due_date: new Date(Date.now() + 86_400_000).toISOString(),
			repeat_rule: 'FREQ=WEEKLY;BYDAY=MO',
		}, false)
		await page.goto(`/tasks/${task.id}`)
		await page.locator('.task-view .property-repeat .property-value-button').click()

		// A weekday-list rule is outside the preset grammar: it surfaces in the
		// advanced input, pre-filled.
		await expect(page.locator('#repeatRulePreset')).toHaveValue('advanced')
		const input = page.locator('.repeat-after-input input[placeholder^="FREQ="]')
		await expect(input).toHaveValue('FREQ=WEEKLY;BYDAY=MO')

		// The light client shape check rejects the hourly frequency with an
		// inline error; nothing is sent to the server.
		await input.fill('FREQ=HOURLY')
		await input.blur()
		await expect(page.locator('.repeat-after-input .help.is-danger')).toBeVisible()
		await expect(page.locator('.repeat-after-input .help.is-danger')).toContainText('valid rule')

		const resp = await apiContext.get(`tasks/${task.id}`, {headers: {Authorization: `Bearer ${userToken}`}})
		expect((await resp.json()).repeat_rule).toBe('FREQ=WEEKLY;BYDAY=MO')
	})
})

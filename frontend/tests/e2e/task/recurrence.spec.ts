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

// The recurrence editor is RRULE-first (R4/R5.2): the preset select drives
// task.repeat_rule, the legacy repeat_after/repeat_mode edit controls are gone,
// and the anchor select only offers Default vs From completion date. Legacy
// tasks are converted display-only on load - nothing reaches the server until
// a recurrence control is touched (the server-side backfill migration covers
// tasks the editor never touches).
test.describe('Task recurrence', () => {
	test.beforeEach(async () => {
		await ProjectFactory.create(1, {id: 1})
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

	test('sets a daily rule via the preset select', async ({authenticatedPage: page, apiContext, userToken}) => {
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
		await page.locator('#repeatRulePreset').selectOption('daily')
		expect((await save).ok()).toBeTruthy()

		// The rule supersedes the legacy interval (mutual exclusion, R4 §1):
		// repeat_rule carries the recurrence, repeat_after stays zeroed.
		const response = await apiContext.get(`/api/v2/tasks/${task.id}`, {headers: {Authorization: `Bearer ${userToken}`}})
		const refreshed = await response.json()
		expect(refreshed.repeat_rule).toBe('FREQ=DAILY')
		expect(refreshed.repeat_after).toBe(0)
	})

	test('the repeat editor matches a stored rule to its preset and replaces it on change', async ({authenticatedPage: page, apiContext, userToken}) => {
		const [task] = await TaskFactory.create(1, {
			id: 1,
			project_id: 1,
			due_date: new Date(Date.now() + 86_400_000).toISOString(),
			repeat_rule: 'FREQ=MONTHLY;INTERVAL=3',
		}, false)
		await page.goto(`/tasks/${task.id}`)

		// The summary humanizes the stored rule ...
		await expect(page.locator('.task-view .property-repeat .property-value-button')).toContainText('Every 3 months')

		// ... and the editor matches the named quarterly preset.
		await page.locator('.task-view .property-repeat .property-value-button').click()
		await expect(page.locator('#repeatRulePreset')).toHaveValue('quarterly')

		// Switching to the daily preset replaces the rule and clears the
		// legacy interval (mutual exclusion, R4 §1).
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

	test('the hourly preset exposes its interval sub-control and writes the interval rule', async ({authenticatedPage: page, apiContext, userToken}) => {
		const [task] = await TaskFactory.create(1, {
			id: 1,
			project_id: 1,
			due_date: new Date(Date.now() + 86_400_000).toISOString(),
		}, false)
		await page.goto(`/tasks/${task.id}`)
		await page.locator('.task-view .property-repeat .property-value-button').click()

		// Selecting the hourly preset writes the interval-1 rule immediately.
		const firstSave = page.waitForResponse(r =>
			new URL(r.url()).pathname.endsWith(`/tasks/${task.id}`) && r.request().method() === 'PATCH',
		)
		await page.locator('#repeatRulePreset').selectOption('hourly')
		expect((await firstSave).ok()).toBeTruthy()

		// The contextual sub-control (R4 §2) is part of the RRULE grammar:
		// only the selected preset's row is visible, never a legacy "each" box.
		const intervalInput = page.locator('.repeat-after-input input[type="number"]')
		await expect(intervalInput).toBeVisible()
		await intervalInput.fill('3')

		const secondSave = page.waitForResponse(r =>
			new URL(r.url()).pathname.endsWith(`/tasks/${task.id}`) && r.request().method() === 'PATCH',
		)
		await intervalInput.blur()
		expect((await secondSave).ok()).toBeTruthy()

		const resp = await apiContext.get(`tasks/${task.id}`, {headers: {Authorization: `Bearer ${userToken}`}})
		const refreshed = await resp.json()
		expect(refreshed.repeat_rule).toBe('FREQ=HOURLY;INTERVAL=3')
		expect(refreshed.repeat_after).toBe(0)
	})

	test('the advanced RRULE input accepts sub-daily rules and rejects bad shapes', async ({authenticatedPage: page, apiContext, userToken}) => {
		const [task] = await TaskFactory.create(1, {
			id: 1,
			project_id: 1,
			due_date: new Date(Date.now() + 86_400_000).toISOString(),
		}, false)
		await page.goto(`/tasks/${task.id}`)
		await page.locator('.task-view .property-repeat .property-value-button').click()
		await page.locator('#repeatRulePreset').selectOption('advanced')

		const input = page.locator('.repeat-after-input input[placeholder^="FREQ="]')
		await expect(input).toBeVisible()

		// Sub-daily frequencies pass the light client shape check since the R2
		// validator lift. SECONDLY is the advanced-input escape hatch (no
		// dropdown preset, R4): a rule that matches no preset keeps the editor
		// on 'advanced', so the input stays mounted for the next edit.
		const save = page.waitForResponse(r =>
			new URL(r.url()).pathname.endsWith(`/tasks/${task.id}`) && r.request().method() === 'PATCH',
		)
		await input.fill('FREQ=SECONDLY;INTERVAL=90')
		await input.blur()
		expect((await save).ok()).toBeTruthy()
		await expect(page.locator('.repeat-after-input .help.is-danger')).toHaveCount(0)
		await expect(page.locator('#repeatRulePreset')).toHaveValue('advanced')

		const stored = await apiContext.get(`tasks/${task.id}`, {headers: {Authorization: `Bearer ${userToken}`}})
		expect((await stored.json()).repeat_rule).toBe('FREQ=SECONDLY;INTERVAL=90')

		// A shape outside the grammar surfaces the inline error; nothing is
		// sent to the server and the stored rule survives.
		await input.fill('FREQ=BIWEEKLY')
		await input.blur()
		await expect(page.locator('.repeat-after-input .help.is-danger')).toBeVisible()
		await expect(page.locator('.repeat-after-input .help.is-danger')).toContainText('valid rule')

		const after = await apiContext.get(`tasks/${task.id}`, {headers: {Authorization: `Bearer ${userToken}`}})
		expect((await after.json()).repeat_rule).toBe('FREQ=SECONDLY;INTERVAL=90')
	})

	test('sub-daily rules humanize in the task summary', async ({authenticatedPage: page}) => {
		const [hourly] = await TaskFactory.create(1, {
			id: 1,
			project_id: 1,
			due_date: new Date(Date.now() + 86_400_000).toISOString(),
			repeat_rule: 'FREQ=HOURLY;INTERVAL=2',
		}, false)
		await page.goto(`/tasks/${hourly.id}`)
		await expect(page.locator('.task-view .property-repeat .property-value-button')).toContainText('Every 2 hours')

		const [minutely] = await TaskFactory.create(1, {
			id: 2,
			project_id: 1,
			due_date: new Date(Date.now() + 86_400_000).toISOString(),
			repeat_rule: 'FREQ=MINUTELY;INTERVAL=30',
		}, false)
		await page.goto(`/tasks/${minutely.id}`)
		await expect(page.locator('.task-view .property-repeat .property-value-button')).toContainText('Every 30 minutes')
	})

	test('a legacy task displays its humanized interval and the editor converts display-only', async ({authenticatedPage: page, apiContext, userToken}) => {
		// A pre-migration task: legacy fields only, no rule yet.
		const [task] = await TaskFactory.create(1, {
			id: 1,
			project_id: 1,
			due_date: new Date(Date.now() + 86_400_000).toISOString(),
			repeat_after: 86400,
		}, false)
		await page.goto(`/tasks/${task.id}`)

		// The summary phrases the legacy interval like any recurrence ...
		await expect(page.locator('.task-view .property-repeat .property-value-button')).toContainText('Every day')

		// ... and opening the editor converts it display-only to the matching
		// rule preset (migrate-on-edit, R4 §4).
		await page.locator('.task-view .property-repeat .property-value-button').click()
		await expect(page.locator('#repeatRulePreset')).toHaveValue('daily')

		// Merely inspecting the editor never writes to the server: the
		// conversion is display-only until a recurrence control is touched.
		const resp = await apiContext.get(`tasks/${task.id}`, {headers: {Authorization: `Bearer ${userToken}`}})
		const refreshed = await resp.json()
		expect(refreshed.repeat_rule).toBe('')
		expect(refreshed.repeat_after).toBe(86400)
	})

	test('the anchor select offers Default and From completion date only', async ({authenticatedPage: page, apiContext, userToken}) => {
		const [task] = await TaskFactory.create(1, {
			id: 1,
			project_id: 1,
			due_date: new Date(Date.now() + 86_400_000).toISOString(),
		}, false)
		await page.goto(`/tasks/${task.id}`)
		await page.locator('.task-view .property-repeat .property-value-button').click()

		// Monthly is gone (R4 control 7): a monthly RRULE supersedes it and
		// the server treats mode 1 like mode 0 once a rule is set (R5.1 Fix A).
		const anchor = page.locator('#repeatMode')
		await expect(anchor.locator('option')).toHaveCount(2)
		await expect(anchor.locator('option')).toHaveText(['Default', 'From completion date'])

		const save = page.waitForResponse(r =>
			new URL(r.url()).pathname.endsWith(`/tasks/${task.id}`) && r.request().method() === 'PATCH',
		)
		await anchor.selectOption({label: 'From completion date'})
		expect((await save).ok()).toBeTruthy()

		const resp = await apiContext.get(`tasks/${task.id}`, {headers: {Authorization: `Bearer ${userToken}`}})
		expect((await resp.json()).repeat_mode).toBe(2)
	})
})

import {describe, it, expect} from 'vitest'
import {mount, type VueWrapper} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'

import type {Task as ITask} from '@/client/generated'
import langEN from '@/i18n/lang/en.json'

import RepeatAfter from './RepeatAfter.vue'

// Component-level coverage for the RRULE-first recurrence section (R4 design, R5.2):
// preset select -> canonical rules, the contextual sub-control rows, the advanced
// input + light shape check, stored-rule -> preset matching, migrate-on-edit
// (display-only) and the anchor-only mode select; the retired legacy controls are
// pinned as absent below. Pure helpers: helpers/repeatRule.test.ts; here: wiring.
function taskOf(overrides: Record<string, unknown> = {}): ITask {
	return {
		id: 1,
		project_id: 1,
		title: 'Repeat me',
		done: false,
		created: '2026-01-01T00:00:00Z',
		updated: '2026-01-01T00:00:00Z',
		// Production-shaped task: normalizeTask always carries the three
		// recurrence knobs, so the component never sees them undefined.
		repeat_after: 0,
		repeat_mode: 0,
		repeat_rule: '',
		...overrides,
	} as unknown as ITask
}

function mountRepeat(modelValue?: ITask): VueWrapper {
	return mount(RepeatAfter, {
		props: {modelValue},
		global: {
			plugins: [createI18n({legacy: false, locale: 'en', messages: {en: langEN}})],
		},
	})
}

function lastEmitted(wrapper: VueWrapper): Record<string, unknown> {
	const events = wrapper.emitted('update:modelValue')
	expect(events, 'expected at least one update:modelValue emit').toBeTruthy()
	return events!.at(-1)![0] as Record<string, unknown>
}

function presetValue(wrapper: VueWrapper): string {
	return (wrapper.get('#repeatRulePreset').element as HTMLSelectElement).value
}

describe('RepeatAfter RRULE-first recurrence section', () => {
	it.each([
		['quarterly', 'FREQ=MONTHLY;INTERVAL=3', {repeat_after: 86400}],
		['weeks', 'FREQ=WEEKLY;INTERVAL=2', {}],
		['monthDay', 'FREQ=MONTHLY;BYMONTHDAY=1', {}],
		['hourly', 'FREQ=HOURLY', {}],
		['minutely', 'FREQ=MINUTELY', {}],
		// "No recurrence rule" means no recurrence at all in the RRULE-first editor:
		// a leftover legacy interval would keep the task repeating with no control.
		['none', '', {repeat_rule: 'FREQ=DAILY', repeat_after: 86400}],
	])('picking the %s preset emits %s and clears the legacy interval', async (preset, want, overrides) => {
		const wrapper = mountRepeat(taskOf(overrides))

		await wrapper.get('#repeatRulePreset').setValue(preset)

		const emitted = lastEmitted(wrapper)
		expect(emitted.repeat_rule).toBe(want)
		// RRULE-first mutual exclusion: every rule write zeroes the legacy interval.
		expect(Number(emitted.repeat_after)).toBe(0)
	})

	it('drives the X-weeks preset from its parameter input', async () => {
		const wrapper = mountRepeat(taskOf())

		await wrapper.get('#repeatRulePreset').setValue('weeks')
		// The contextual interval row (the only number input while the weeks
		// preset is selected) re-emits on change.
		await wrapper.get('input[type="number"]').setValue(3)
		expect(lastEmitted(wrapper).repeat_rule).toBe('FREQ=WEEKLY;INTERVAL=3')
	})

	it('drives the monthly-on-day preset including the last day', async () => {
		const wrapper = mountRepeat(taskOf())

		await wrapper.get('#repeatRulePreset').setValue('monthDay')
		// Select order while the day row is open: preset, day, anchor.
		await wrapper.findAll('select')[1]!.setValue('last')
		expect(lastEmitted(wrapper).repeat_rule).toBe('FREQ=MONTHLY;BYMONTHDAY=-1')
	})

	it('drives the hourly and minutely presets with their interval sub-controls', async () => {
		const wrapper = mountRepeat(taskOf())

		await wrapper.get('#repeatRulePreset').setValue('hourly')
		await wrapper.get('input[type="number"]').setValue(3)
		expect(lastEmitted(wrapper).repeat_rule).toBe('FREQ=HOURLY;INTERVAL=3')

		await wrapper.get('#repeatRulePreset').setValue('minutely')
		await wrapper.get('input[type="number"]').setValue(30)
		expect(lastEmitted(wrapper).repeat_rule).toBe('FREQ=MINUTELY;INTERVAL=30')
	})

	it('matches a stored rule to its preset and pre-fills the advanced input for exotic rules', async () => {
		const quarterly = mountRepeat(taskOf({repeat_rule: 'FREQ=MONTHLY;INTERVAL=3'}))
		expect(presetValue(quarterly)).toBe('quarterly')
		// Matching alone must not emit anything.
		expect(quarterly.emitted('update:modelValue')).toBeUndefined()

		// A weekday-list daily rule is outside the preset grammar: it surfaces
		// in the advanced input, pre-filled (named presets win, everything else
		// goes advanced).
		const exotic = mountRepeat(taskOf({repeat_rule: 'FREQ=DAILY;BYHOUR=9'}))
		expect(presetValue(exotic)).toBe('advanced')
		expect((exotic.get('input[type="text"]').element as HTMLInputElement).value).toBe('FREQ=DAILY;BYHOUR=9')
	})

	it('matches a stored sub-daily rule: hourly keeps its preset, secondly goes advanced', () => {
		const hourly = mountRepeat(taskOf({repeat_rule: 'FREQ=HOURLY;INTERVAL=5'}))
		expect(presetValue(hourly)).toBe('hourly')
		expect((hourly.get('input[type="number"]').element as HTMLInputElement).value).toBe('5')

		// SECONDLY has no dropdown preset (R4: advanced escape hatch + the shape
		// migrated sub-minute tasks display in).
		const secondly = mountRepeat(taskOf({repeat_rule: 'FREQ=SECONDLY;INTERVAL=90'}))
		expect(presetValue(secondly)).toBe('advanced')
		expect((secondly.get('input[type="text"]').element as HTMLInputElement).value).toBe('FREQ=SECONDLY;INTERVAL=90')
	})

	it('validates the advanced input client-side and only emits rules that pass the shape check', async () => {
		const wrapper = mountRepeat(taskOf({repeat_rule: 'FREQ=WEEKLY;BYDAY=MO'}))
		// The stored weekday-list rule already selected the advanced preset.
		const input = wrapper.get('input[type="text"]')

		await input.setValue('FREQ=BIWEEKLY')
		// The light check rejects the unknown frequency: inline error, nothing emitted.
		expect(wrapper.find('.help.is-danger').exists()).toBe(true)
		expect(wrapper.find('.help.is-danger').text()).toContain('valid rule')
		expect(wrapper.emitted('update:modelValue')).toBeUndefined()

		// Sub-daily frequencies pass since the R2 validator lift; SECONDLY is the
		// advanced-only escape hatch.
		await input.setValue('FREQ=SECONDLY;INTERVAL=90')
		expect(wrapper.find('.help.is-danger').exists()).toBe(false)
		expect(lastEmitted(wrapper).repeat_rule).toBe('FREQ=SECONDLY;INTERVAL=90')

		// A valid rule passes; the RRULE: prefix is stripped so the stored value
		// is canonical.
		await input.setValue('RRULE:FREQ=DAILY;INTERVAL=2')
		expect(wrapper.find('.help.is-danger').exists()).toBe(false)
		expect(lastEmitted(wrapper).repeat_rule).toBe('FREQ=DAILY;INTERVAL=2')
	})

	it('clears the rule when the advanced input is emptied', async () => {
		const wrapper = mountRepeat(taskOf({repeat_rule: 'FREQ=WEEKLY;BYDAY=MO'}))

		await wrapper.get('input[type="text"]').setValue('')

		expect(lastEmitted(wrapper).repeat_rule).toBe('')
	})

	it.each([
		[{repeat_after: 86400}, 'daily', ''],
		[{repeat_after: 3600}, 'hourly', ''],
		// SECONDLY has no dropdown preset (R4: advanced escape hatch + the shape
		// migrated sub-minute tasks display in); bare MONTHLY has none either, so
		// both surface in the advanced input - never silently dropped.
		[{repeat_after: 90}, 'advanced', 'FREQ=SECONDLY;INTERVAL=90'],
		[{repeat_mode: 1, repeat_after: 0, due_date: ''}, 'advanced', 'FREQ=MONTHLY'],
	])('converts legacy %j to the %s preset on load, display-only', (overrides, preset, advanced) => {
		const wrapper = mountRepeat(taskOf(overrides))
		expect(presetValue(wrapper)).toBe(preset)
		// Migrate-on-edit is display-only: opening the editor never writes.
		expect(wrapper.emitted('update:modelValue')).toBeUndefined()
		if (advanced !== '') {
			expect((wrapper.get('input[type="text"]').element as HTMLInputElement).value).toBe(advanced)
		}
	})

	it('converts a legacy monthly task on load: day preset, Default anchor, no emit', async () => {
		const wrapper = mountRepeat(taskOf({repeat_mode: 1, repeat_after: 0, due_date: '2026-01-31T00:00:00Z'}))

		// R4 section 4 + R1 D1: mode-1 displays through BYMONTHDAY skip semantics.
		expect(presetValue(wrapper)).toBe('monthDay')
		expect(wrapper.emitted('update:modelValue')).toBeUndefined()
		// Monthly has no anchor option anymore; the select shows Default (0).
		expect((wrapper.get('#repeatMode').element as HTMLSelectElement).value).toBe('0')

		// Touching the section writes the rule concept and the normalized anchor.
		await wrapper.get('#repeatRulePreset').setValue('daily')
		const emitted = lastEmitted(wrapper)
		expect(emitted.repeat_rule).toBe('FREQ=DAILY')
		expect(Number(emitted.repeat_mode)).toBe(0)
		expect(Number(emitted.repeat_after)).toBe(0)
	})

	it('offers only the two anchor options (Monthly is gone)', () => {
		const wrapper = mountRepeat(taskOf({repeat_rule: 'FREQ=DAILY'}))

		const options = wrapper.findAll('#repeatMode option')
		expect(options).toHaveLength(2)
		expect(options.map(option => (option.element as HTMLOptionElement).value)).toEqual(['0', '2'])
	})

	it('emits an anchor switch as-is while a rule is set', async () => {
		const wrapper = mountRepeat(taskOf({repeat_rule: 'FREQ=DAILY', repeat_mode: 0}))

		await wrapper.get('#repeatMode').setValue('2')

		const emitted = lastEmitted(wrapper)
		expect(Number(emitted.repeat_mode)).toBe(2)
		expect(emitted.repeat_rule).toBe('FREQ=DAILY')
	})

	it('retires the legacy controls (no quick buttons, no legacy each box)', () => {
		const wrapper = mountRepeat(taskOf({repeat_after: 86400, repeat_mode: 0}))

		// R4 disposition: the separator, the legacy quick-button group and the
		// unconditional "each [N] [unit]" box are gone. The only number input
		// belongs to the preset sub-control grammar (none shown for "daily").
		expect(wrapper.find('.button-group').exists()).toBe(false)
		expect(wrapper.findAll('input[type="number"]')).toHaveLength(0)
		// Migrate-on-edit still shows the task through the rule concept.
		expect(presetValue(wrapper)).toBe('daily')
	})
})
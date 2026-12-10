import {describe, it, expect, vi, beforeEach} from 'vitest'
import {mount, type VueWrapper} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'

import type {Task as ITask} from '@/client/generated'
import langEN from '@/i18n/lang/en.json'

const message = vi.hoisted(() => ({error: vi.fn(), success: vi.fn()}))
vi.mock('@/message', () => message)

import RepeatAfter from './RepeatAfter.vue'

// Component-level coverage for the P5 recurrence-rule section (design 7.2):
// preset select -> canonical rule strings, parameter rows, the advanced raw
// input with its light client shape check, the stored-rule -> preset matching
// on load, and the rule/legacy mutual exclusion in both directions. The pure
// helpers behind these flows are pinned by helpers/repeatRule.test.ts; this
// file pins the wiring between them and the emitted task.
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
			stubs: {XButton: {template: '<button><slot /></button>'}},
		},
	})
}

function lastEmitted(wrapper: VueWrapper): Record<string, unknown> {
	const events = wrapper.emitted('update:modelValue')
	expect(events, 'expected at least one update:modelValue emit').toBeTruthy()
	return events!.at(-1)![0] as Record<string, unknown>
}

describe('RepeatAfter recurrence rule section', () => {
	beforeEach(() => {
		message.error.mockReset()
	})

	it('emits the canonical quarterly rule and clears the legacy interval when the preset is picked', async () => {
		const wrapper = mountRepeat(taskOf({repeat_after: 86400}))

		await wrapper.get('#repeatRulePreset').setValue('quarterly')

		const emitted = lastEmitted(wrapper)
		expect(emitted.repeat_rule).toBe('FREQ=MONTHLY;INTERVAL=3')
		expect(emitted.repeat_after).toBe(0)
	})

	it('drives the X-weeks preset from its parameter input', async () => {
		const wrapper = mountRepeat(taskOf())

		await wrapper.get('#repeatRulePreset').setValue('weeks')
		// The preset itself emits with the default interval of 2...
		expect(lastEmitted(wrapper).repeat_rule).toBe('FREQ=WEEKLY;INTERVAL=2')

		// ...and the parameter row (first number input: the rule section sits
		// above the legacy controls) re-emits on change.
		await wrapper.findAll('input[type="number"]')[0]!.setValue(3)
		expect(lastEmitted(wrapper).repeat_rule).toBe('FREQ=WEEKLY;INTERVAL=3')
	})

	it('drives the monthly-on-day preset including the last day', async () => {
		const wrapper = mountRepeat(taskOf())

		await wrapper.get('#repeatRulePreset').setValue('monthDay')
		expect(lastEmitted(wrapper).repeat_rule).toBe('FREQ=MONTHLY;BYMONTHDAY=1')

		// Select order while the day row is open: preset, day, mode, unit.
		await wrapper.findAll('select')[1]!.setValue('last')
		expect(lastEmitted(wrapper).repeat_rule).toBe('FREQ=MONTHLY;BYMONTHDAY=-1')
	})

	it('matches a stored rule to its preset and pre-fills the advanced input for exotic rules', async () => {
		const quarterly = mountRepeat(taskOf({repeat_rule: 'FREQ=MONTHLY;INTERVAL=3'}))
		expect((quarterly.get('#repeatRulePreset').element as HTMLSelectElement).value).toBe('quarterly')
		// Matching alone must not emit anything.
		expect(quarterly.emitted('update:modelValue')).toBeUndefined()

		// A weekday-list daily rule is outside the preset grammar: it surfaces
		// in the advanced input, pre-filled (P5 decision: named presets win,
		// everything else goes advanced).
		const exotic = mountRepeat(taskOf({repeat_rule: 'FREQ=DAILY;BYHOUR=9'}))
		expect((exotic.get('#repeatRulePreset').element as HTMLSelectElement).value).toBe('advanced')
		expect((exotic.get('input[type="text"]').element as HTMLInputElement).value).toBe('FREQ=DAILY;BYHOUR=9')
	})

	it('validates the advanced input client-side and only emits rules that pass the shape check', async () => {
		const wrapper = mountRepeat(taskOf({repeat_rule: 'FREQ=WEEKLY;BYDAY=MO'}))
		// The stored weekday-list rule already selected the advanced preset.
		const input = wrapper.get('input[type="text"]')

		await input.setValue('FREQ=HOURLY')
		// The light check rejects the frequency: inline error, nothing emitted.
		expect(wrapper.find('.help.is-danger').exists()).toBe(true)
		expect(wrapper.find('.help.is-danger').text()).toContain('valid rule')
		expect(wrapper.emitted('update:modelValue')).toBeUndefined()

		// A valid rule passes; the RRULE: prefix is stripped server-side
		// style so the stored value is canonical.
		await input.setValue('RRULE:FREQ=DAILY;INTERVAL=2')
		expect(wrapper.find('.help.is-danger').exists()).toBe(false)
		expect(lastEmitted(wrapper).repeat_rule).toBe('FREQ=DAILY;INTERVAL=2')
	})

	it('clears the rule when the advanced input is emptied', async () => {
		const wrapper = mountRepeat(taskOf({repeat_rule: 'FREQ=WEEKLY;BYDAY=MO'}))

		await wrapper.get('input[type="text"]').setValue('')

		expect(lastEmitted(wrapper).repeat_rule).toBe('')
	})

	it('forces monthly mode back to default and clears the legacy interval when a rule is set', async () => {
		const wrapper = mountRepeat(taskOf({repeat_mode: 1, repeat_rule: ''}))

		await wrapper.get('#repeatRulePreset').setValue('daily')

		const emitted = lastEmitted(wrapper)
		expect(emitted.repeat_rule).toBe('FREQ=DAILY')
		expect(emitted.repeat_after).toBe(0)
		// The server rejects monthly mode combined with a rule (design 3.2),
		// so setting a rule falls back to the default mode.
		expect(Number(emitted.repeat_mode)).toBe(0)
	})

	it('disables the monthly mode option and shows the conflict hint while a rule is set', async () => {
		const wrapper = mountRepeat(taskOf({repeat_rule: 'FREQ=DAILY'}))

		const monthly = wrapper.get('#repeatMode option[value="1"]')
		expect(monthly.attributes('disabled')).toBeDefined()
		expect(monthly.attributes('title')).toContain('Monthly mode')
		expect(wrapper.find('.help.mbe-2').text()).toContain('Monthly mode cannot be combined')
	})

	it('clears a stored rule when the legacy interval controls are touched', async () => {
		const wrapper = mountRepeat(taskOf({repeat_rule: 'FREQ=DAILY', repeat_mode: 0}))

		// With the daily preset matched, the only number input is the legacy
		// amount; the unit select is the third select (preset, mode, unit).
		await wrapper.get('input[type="number"]').setValue(2)
		await wrapper.findAll('select')[2]!.setValue('days')

		const emitted = lastEmitted(wrapper)
		expect(emitted.repeat_rule).toBe('')
		expect(emitted.repeat_after).toBe(172800)
	})

	it('keeps the legacy every-day button working alongside the rule section', async () => {
		const wrapper = mountRepeat(taskOf())

		await wrapper.findAll('.button-group button')[0]!.trigger('click')

		const emitted = lastEmitted(wrapper)
		expect(emitted.repeat_after).toBe(86400)
		expect(emitted.repeat_rule).toBe('')
	})

	it('emits an anchor switch as-is while a rule is set', async () => {
		const wrapper = mountRepeat(taskOf({repeat_rule: 'FREQ=DAILY', repeat_mode: 0}))

		await wrapper.get('#repeatMode').setValue('2')

		const emitted = lastEmitted(wrapper)
		expect(Number(emitted.repeat_mode)).toBe(2)
		expect(emitted.repeat_rule).toBe('FREQ=DAILY')
	})
})

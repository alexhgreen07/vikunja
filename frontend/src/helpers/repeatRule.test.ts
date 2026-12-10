import {describe, it, expect} from 'vitest'

import {
	buildPresetRule,
	humanizeRepeatRule,
	isRepeatingTask,
	matchPreset,
	quickRuleCheck,
	repeatTooltipContent,
	stripRulePrefix,
	type RepeatPreset,
	type RepeatRuleTranslator,
} from './repeatRule'

// Deterministic stand-in for the global-scope vue-i18n `t`: echoes the key, and
// renders the two named-parameter shapes the tooltip logic actually uses.
const t: RepeatRuleTranslator = (key, named) => {
	if (named && 'interval' in named) return `${String(named.interval)}, from completion date`
	if (named && 'count' in named) return `summary(${String(named.count)})`
	return key
}

describe('humanizeRepeatRule', () => {
	it('phrases the #1369/design 7.3 example grammar verbatim', () => {
		expect(humanizeRepeatRule('FREQ=MONTHLY;INTERVAL=3')).toBe('Every 3 months')
		expect(humanizeRepeatRule('FREQ=MONTHLY;BYMONTHDAY=31')).toBe('Every month on the 31st')
		expect(humanizeRepeatRule('FREQ=MONTHLY;BYMONTHDAY=-1')).toBe('Every month on the last day')
		expect(humanizeRepeatRule('FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29')).toBe('Every year on February 29')
		expect(humanizeRepeatRule('FREQ=WEEKLY;BYDAY=MO,WE,FR')).toBe('Every Monday, Wednesday and Friday')
		expect(humanizeRepeatRule('FREQ=YEARLY;INTERVAL=2')).toBe('Every 2 years')
	})

	it.each([
		['FREQ=DAILY', 'Every day'],
		['FREQ=DAILY;INTERVAL=1', 'Every day'],
		['FREQ=DAILY;INTERVAL=5', 'Every 5 days'],
		['FREQ=WEEKLY', 'Every week'],
		['FREQ=WEEKLY;INTERVAL=2', 'Every 2 weeks'],
		['FREQ=MONTHLY', 'Every month'],
		['FREQ=MONTHLY;INTERVAL=6', 'Every 6 months'],
		['FREQ=YEARLY', 'Every year'],
		['FREQ=MONTHLY;BYMONTHDAY=1', 'Every month on the 1st'],
		['FREQ=MONTHLY;BYMONTHDAY=2', 'Every month on the 2nd'],
		['FREQ=MONTHLY;BYMONTHDAY=3', 'Every month on the 3rd'],
		['FREQ=MONTHLY;BYMONTHDAY=11', 'Every month on the 11th'],
		['FREQ=MONTHLY;BYMONTHDAY=15', 'Every month on the 15th'],
		['FREQ=MONTHLY;BYMONTHDAY=21', 'Every month on the 21st'],
		['FREQ=MONTHLY;BYMONTHDAY=22', 'Every month on the 22nd'],
		['FREQ=MONTHLY;BYMONTHDAY=23', 'Every month on the 23rd'],
		['FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=15', 'Every 2 months on the 15th'],
		['FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=-1', 'Every 2 months on the last day'],
		['FREQ=MONTHLY;BYMONTHDAY=-2', 'Every month on the 2nd-to-last day'],
		['FREQ=MONTHLY;BYDAY=+2MO', 'Every month on the second Monday'],
		['FREQ=MONTHLY;BYDAY=-1SU', 'Every month on the last Sunday'],
		['FREQ=MONTHLY;BYDAY=+2MO,+4TH', 'Every month on the second Monday and fourth Thursday'],
		['FREQ=MONTHLY;BYDAY=-3FR', 'Every month on the third-to-last Friday'],
		['FREQ=WEEKLY;BYDAY=+2MO', 'Every second Monday'],
		['FREQ=WEEKLY;BYDAY=-1SU', 'Every last Sunday'],
		['FREQ=WEEKLY;BYDAY=MO,FR', 'Every Monday and Friday'],
		['FREQ=WEEKLY;BYDAY=MO', 'Every Monday'],
		['FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE,FR', 'Every 2 weeks on Monday, Wednesday and Friday'],
		['FREQ=WEEKLY;INTERVAL=3;BYDAY=+1TU', 'Every 3 weeks on the first Tuesday'],
		['FREQ=YEARLY;BYMONTH=3', 'Every year in March'],
		['FREQ=YEARLY;INTERVAL=2;BYMONTH=3', 'Every 2 years in March'],
		['FREQ=YEARLY;INTERVAL=2;BYMONTH=2;BYMONTHDAY=29', 'Every 2 years on February 29'],
	])('phrases %s', (rule, want) => {
		expect(humanizeRepeatRule(rule)).toBe(want)
	})

	it('phrases COUNT and UNTIL as best-effort suffixes', () => {
		expect(humanizeRepeatRule('FREQ=DAILY;COUNT=3')).toBe('Every day, 3 times')
		expect(humanizeRepeatRule('FREQ=DAILY;COUNT=1')).toBe('Every day, once')
		expect(humanizeRepeatRule('FREQ=DAILY;UNTIL=20270102T000000Z')).toBe('Every day, until January 2, 2027')
		// date-only UNTIL normalizes to the same phrase (design 6.4 form)
		expect(humanizeRepeatRule('FREQ=DAILY;UNTIL=20270102')).toBe('Every day, until January 2, 2027')
	})

	it('phrases the first/last BYSETPOS shape best-effort', () => {
		expect(humanizeRepeatRule('FREQ=MONTHLY;BYSETPOS=-1;BYDAY=FR')).toBe('Every month on the last Friday')
		expect(humanizeRepeatRule('FREQ=MONTHLY;BYSETPOS=1;BYDAY=MO')).toBe('Every month on the first Monday')
	})

	it('ignores WKST and strips the RRULE: prefix', () => {
		expect(humanizeRepeatRule('FREQ=WEEKLY;WKST=SU;BYDAY=MO')).toBe('Every Monday')
		expect(humanizeRepeatRule('RRULE:FREQ=DAILY')).toBe('Every day')
	})

	it.each([
		['FREQ=DAILY;BYHOUR=8,12', 'unphrasable BYHOUR'],
		['FREQ=YEARLY;BYEASTER=366', 'unphrasable BYEASTER'],
		['FREQ=MONTHLY;BYMONTHDAY=1;BYDAY=MO', 'BYMONTHDAY+BYDAY combo'],
		['FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU', 'YEARLY month+weekday combo'],
		['FREQ=WEEKLY;BYDAY=MO,+2TU', 'mixed plain+ordinal BYDAY'],
		['FREQ=MONTHLY;BYDAY=MO', 'plain weekday under MONTHLY'],
		['FREQ=YEARLY;BYMONTHDAY=15', 'BYMONTHDAY without BYMONTH'],
		['FREQ=MONTHLY;BYSETPOS=2;BYDAY=FR', 'BYSETPOS beyond first/last'],
		['FREQ=MONTHLY;BYDAY=FR,MO;BYSETPOS=-1', 'BYSETPOS with multiple weekdays'],
		['FREQ=DAILY;COUNT=0', 'invalid COUNT'],
		['FREQ=DAILY;UNTIL=garbage', 'invalid UNTIL'],
		['FREQ=BIWEEKLY', 'unknown FREQ'],
		['freq=daily', 'lowercase FREQ key'],
		['INTERVAL=2', 'missing FREQ'],
		['garbage', 'not a rule'],
	])('falls back to the raw rule for %s (%s)', (rule, _name) => {
		expect(humanizeRepeatRule(rule)).toBe(rule)
	})

	it('returns the raw input for empty and unparseable rules', () => {
		expect(humanizeRepeatRule('')).toBe('')
		expect(humanizeRepeatRule(undefined as unknown as string)).toBe('')
	})
})

describe('matchPreset', () => {
	it.each([
		['FREQ=DAILY', {preset: 'daily'}],
		['FREQ=DAILY;INTERVAL=1', {preset: 'daily'}],
		['FREQ=DAILY;COUNT=3', {preset: 'daily'}],
		['FREQ=WEEKLY', {preset: 'weekly'}],
		['FREQ=WEEKLY;INTERVAL=1', {preset: 'weekly'}],
		['FREQ=WEEKLY;INTERVAL=2', {preset: 'weeks', interval: 2}],
		['FREQ=MONTHLY;BYMONTHDAY=15', {preset: 'monthDay', day: 15}],
		['FREQ=MONTHLY;BYMONTHDAY=1', {preset: 'monthDay', day: 1}],
		['FREQ=MONTHLY;BYMONTHDAY=31', {preset: 'monthDay', day: 31}],
		['FREQ=MONTHLY;BYMONTHDAY=-1', {preset: 'monthDay', day: 'last'}],
		['FREQ=MONTHLY;INTERVAL=2', {preset: 'months', interval: 2}],
		['FREQ=MONTHLY;INTERVAL=3', {preset: 'quarterly'}],
		['FREQ=MONTHLY;INTERVAL=6', {preset: 'semiannual'}],
		['FREQ=YEARLY', {preset: 'yearly'}],
	])('matches %s', (rule, want) => {
		expect(matchPreset(rule)).toEqual(want)
	})

	it.each([
		['FREQ=DAILY;INTERVAL=5', 'X-days has no preset'],
		['FREQ=MONTHLY', 'bare MONTHLY has no preset'],
		['FREQ=YEARLY;INTERVAL=2', 'X-years has no preset'],
		['FREQ=MONTHLY;BYDAY=+2MO', 'ordinal weekdays have no preset'],
		['FREQ=WEEKLY;BYDAY=MO,WE,FR', 'weekday lists have no preset'],
		['FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=15', 'interval+day combo has no preset'],
		['FREQ=MONTHLY;BYMONTHDAY=45', 'server-rejected day stays advanced'],
		['FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29', 'anniversary rules stay advanced'],
		['FREQ=WEEKLY;WKST=SU;BYDAY=MO', 'BYDAY under WKST stays advanced'],
	])('maps %s to advanced (%s)', (rule, _name) => {
		expect(matchPreset(rule)).toEqual({preset: 'advanced'})
	})

	it('returns null only for empty or unparseable rules', () => {
		expect(matchPreset('')).toBeNull()
		expect(matchPreset('garbage')).toBeNull()
	})
})

describe('buildPresetRule', () => {
	it('emits canonical strings that matchPreset round-trips', () => {
		const cases: Array<[RepeatPreset, {interval?: number, day?: number | 'last'}, string]> = [
			['daily', {}, 'FREQ=DAILY'],
			['weekly', {}, 'FREQ=WEEKLY'],
			['weeks', {interval: 2}, 'FREQ=WEEKLY;INTERVAL=2'],
			['weeks', {interval: 13}, 'FREQ=WEEKLY;INTERVAL=13'],
			['monthDay', {day: 15}, 'FREQ=MONTHLY;BYMONTHDAY=15'],
			['monthDay', {day: 'last'}, 'FREQ=MONTHLY;BYMONTHDAY=-1'],
			['months', {interval: 4}, 'FREQ=MONTHLY;INTERVAL=4'],
			['quarterly', {}, 'FREQ=MONTHLY;INTERVAL=3'],
			['semiannual', {}, 'FREQ=MONTHLY;INTERVAL=6'],
			['yearly', {}, 'FREQ=YEARLY'],
		]
		for (const [preset, options, rule] of cases) {
			expect(buildPresetRule(preset, options)).toBe(rule)
			const matched = matchPreset(rule)
			expect(matched?.preset).toBe(preset)
			if (options.interval !== undefined) expect(matched?.interval).toBe(options.interval)
			if (options.day !== undefined) expect(matched?.day).toBe(options.day)
		}
	})

	it('clamps garbage interval and day values into range', () => {
		expect(buildPresetRule('weeks', {interval: 0})).toBe('FREQ=WEEKLY;INTERVAL=2')
		expect(buildPresetRule('weeks', {interval: 1})).toBe('FREQ=WEEKLY;INTERVAL=2')
		expect(buildPresetRule('weeks', {interval: 150})).toBe('FREQ=WEEKLY;INTERVAL=99')
		expect(buildPresetRule('weeks', {interval: Number.NaN})).toBe('FREQ=WEEKLY;INTERVAL=2')
		expect(buildPresetRule('months', {interval: -3})).toBe('FREQ=MONTHLY;INTERVAL=2')
		expect(buildPresetRule('monthDay', {day: 0})).toBe('FREQ=MONTHLY;BYMONTHDAY=1')
		expect(buildPresetRule('monthDay', {day: 45})).toBe('FREQ=MONTHLY;BYMONTHDAY=31')
		expect(buildPresetRule('monthDay', {day: Number.NaN})).toBe('FREQ=MONTHLY;BYMONTHDAY=1')
	})

	it('builds nothing for none/advanced', () => {
		expect(buildPresetRule('none')).toBe('')
		expect(buildPresetRule('advanced')).toBe('')
	})
})

describe('quickRuleCheck', () => {
	it.each([
		'FREQ=DAILY',
		'FREQ=WEEKLY;BYDAY=MO,WE,FR',
		'FREQ=MONTHLY;INTERVAL=3',
		'FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29',
		'RRULE:FREQ=DAILY',
		'  FREQ=DAILY  ',
	])('accepts %s', rule => {
		expect(quickRuleCheck(rule)).toBeNull()
	})

	it.each([
		['', 'empty'],
		['   ', 'empty'],
		['FREQ=HOURLY', 'not supported'],
		['FREQ=MINUTELY;INTERVAL=2', 'not supported'],
		['FREQ=BIWEEKLY', 'not supported'],
		['FREQ=DAILYX', 'not supported'],
		['INTERVAL=2', 'must start with FREQ='],
		['freq=daily', 'must start with FREQ='],
		['BYDAY=MO;FREQ=WEEKLY', 'must start with FREQ='],
		['FREQ=DAILY\n', 'single line'],
		['DTSTART:20270101T000000Z\nRRULE:FREQ=DAILY', 'single line'],
		['DTSTART:20270101T000000Z', 'DTSTART'],
		[`FREQ=${'D'.repeat(1024)}`, 'too long'],
	])('rejects %j with %s', (rule, reason) => {
		expect(quickRuleCheck(rule)).toContain(reason)
	})
})

describe('stripRulePrefix', () => {
	it('strips and trims', () => {
		expect(stripRulePrefix('RRULE:FREQ=DAILY')).toBe('FREQ=DAILY')
		expect(stripRulePrefix(' rrule:FREQ=DAILY ')).toBe('FREQ=DAILY')
		expect(stripRulePrefix('FREQ=DAILY')).toBe('FREQ=DAILY')
	})
})

describe('isRepeatingTask', () => {
	it('recognizes all three recurrence knobs', () => {
		expect(isRepeatingTask({})).toBe(false)
		expect(isRepeatingTask({repeat_after: 0, repeat_mode: 0, repeat_rule: ''})).toBe(false)
		expect(isRepeatingTask({repeat_after: 86400})).toBe(true)
		expect(isRepeatingTask({repeat_after: 0, repeat_mode: 1})).toBe(true)
		expect(isRepeatingTask({repeat_after: 0, repeat_mode: 0, repeat_rule: 'FREQ=DAILY'})).toBe(true)
	})
})

describe('repeatTooltipContent', () => {
	it('humanizes the rule for rule tasks', () => {
		expect(repeatTooltipContent({repeat_after: 0, repeat_mode: 0, repeat_rule: 'FREQ=MONTHLY;INTERVAL=3'}, t)).toBe('Every 3 months')
	})

	it('appends the from-completion-date suffix for mode 2 rule tasks', () => {
		expect(repeatTooltipContent({repeat_after: 0, repeat_mode: 2, repeat_rule: 'FREQ=DAILY'}, t)).toBe('Every day, from completion date')
	})

	it('falls back to the legacy summary for interval tasks', () => {
		expect(repeatTooltipContent({repeat_after: 3 * 86400, repeat_mode: 0, repeat_rule: ''}, t)).toBe('summary(3)')
		expect(repeatTooltipContent({repeat_after: 3 * 86400, repeat_mode: 2, repeat_rule: ''}, t)).toBe('summary(3), from completion date')
		expect(repeatTooltipContent({repeat_after: 0, repeat_mode: 1, repeat_rule: ''}, t)).toBe('task.repeat.monthly')
		expect(repeatTooltipContent({repeat_after: 0, repeat_mode: 2, repeat_rule: ''}, t)).toBe('task.repeat.fromCurrentDate')
	})
})

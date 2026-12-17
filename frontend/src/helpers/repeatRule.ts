import {secondsToPeriod} from '@/helpers/time/period'
import {TASK_REPEAT_MODES} from '@/types/IRepeatMode'
import type {IRepeatAfter} from '@/types/IRepeatAfter'

export const REPEAT_RULE_MAX_LENGTH = 1024

export const ALLOWED_RULE_FREQUENCIES = ['DAILY', 'WEEKLY', 'MONTHLY', 'YEARLY', 'HOURLY', 'MINUTELY', 'SECONDLY'] as const

export type RepeatPreset =
	| 'none'
	| 'daily'
	| 'weekly'
	| 'weeks'
	| 'monthDay'
	| 'months'
	| 'hourly'
	| 'minutely'
	| 'quarterly'
	| 'semiannual'
	| 'yearly'
	| 'advanced'

export interface PresetMatch {
	preset: RepeatPreset,
	interval?: number,
	day?: number | 'last',
}

const WEEKDAY_NAMES: Record<string, string> = {
	MO: 'Monday',
	TU: 'Tuesday',
	WE: 'Wednesday',
	TH: 'Thursday',
	FR: 'Friday',
	SA: 'Saturday',
	SU: 'Sunday',
}

const MONTH_NAMES = [
	'January',
	'February',
	'March',
	'April',
	'May',
	'June',
	'July',
	'August',
	'September',
	'October',
	'November',
	'December',
]

const ORDINAL_WORDS = ['', 'first', 'second', 'third', 'fourth', 'fifth']

const PHRASABLE_KEYS = new Set(['FREQ', 'INTERVAL', 'WKST', 'BYMONTH', 'BYMONTHDAY', 'BYDAY', 'BYSETPOS', 'COUNT', 'UNTIL'])

const NEUTRAL_KEYS = new Set(['FREQ', 'INTERVAL', 'WKST'])

const SUFFIX_KEYS = new Set(['COUNT', 'UNTIL'])

interface ParsedRule {
	freq: string,
	interval: number,
	parts: Map<string, string>,
}

export function stripRulePrefix(rule: string): string {
	return rule.trim().replace(/^RRULE:/i, '').trim()
}

export function quickRuleCheck(rule: string): string | null {
	if (/[\r\n]/.test(rule)) return 'must be a single line'
	const candidate = stripRulePrefix(rule)
	if (candidate === '') return 'empty'
	if (candidate.length > REPEAT_RULE_MAX_LENGTH) return 'too long'
	if (/^DTSTART/i.test(candidate)) return 'must not carry DTSTART'
	const match = /^FREQ=([A-Z]+)(;|$)/.exec(candidate)
	if (!match) return 'must start with FREQ='
	if (!(ALLOWED_RULE_FREQUENCIES as readonly string[]).includes(match[1])) return `FREQ=${match[1]} is not supported`
	return null
}

function clampInterval(value: number | undefined, floor: number): number {
	if (value === undefined || !Number.isFinite(value)) return floor
	return Math.min(99, Math.max(floor, Math.trunc(value)))
}

function clampDay(value?: number | 'last'): number {
	if (value === undefined || value === 'last' || !Number.isFinite(value)) return 1
	return Math.min(31, Math.max(1, Math.trunc(value)))
}

export function buildPresetRule(preset: RepeatPreset, options: {interval?: number, day?: number | 'last'} = {}): string {
	switch (preset) {
		case 'daily':
			return 'FREQ=DAILY'
		case 'weekly':
			return 'FREQ=WEEKLY'
		case 'weeks':
			return `FREQ=WEEKLY;INTERVAL=${clampInterval(options.interval, 2)}`
		case 'monthDay':
			return options.day === 'last'
				? 'FREQ=MONTHLY;BYMONTHDAY=-1'
				: `FREQ=MONTHLY;BYMONTHDAY=${clampDay(options.day)}`
		case 'months':
			return `FREQ=MONTHLY;INTERVAL=${clampInterval(options.interval, 2)}`
		case 'hourly': {
			const interval = clampInterval(options.interval, 1)
			return interval > 1 ? `FREQ=HOURLY;INTERVAL=${interval}` : 'FREQ=HOURLY'
		}
		case 'minutely': {
			const interval = clampInterval(options.interval, 1)
			return interval > 1 ? `FREQ=MINUTELY;INTERVAL=${interval}` : 'FREQ=MINUTELY'
		}
		case 'quarterly':
			return 'FREQ=MONTHLY;INTERVAL=3'
		case 'semiannual':
			return 'FREQ=MONTHLY;INTERVAL=6'
		case 'yearly':
			return 'FREQ=YEARLY'
		default:
			return ''
	}
}

function parseRuleParts(rule: string): ParsedRule | null {
	const candidate = stripRulePrefix(rule)
	if (candidate === '') return null
	const parts = new Map<string, string>()
	let freq = ''
	for (const segment of candidate.split(';')) {
		const eq = segment.indexOf('=')
		if (eq <= 0) return null
		const key = segment.slice(0, eq).trim()
		const value = segment.slice(eq + 1).trim()
		if (key === 'FREQ') {
			freq = value
		}
		parts.set(key, value)
	}
	if (!freq || !(ALLOWED_RULE_FREQUENCIES as readonly string[]).includes(freq)) return null
	let interval = 1
	const rawInterval = parts.get('INTERVAL')
	if (rawInterval !== undefined) {
		const parsed = Number(rawInterval)
		if (!Number.isInteger(parsed) || parsed < 1) return null
		interval = parsed
	}
	return {freq, interval, parts}
}

function shapingKeys(parsed: ParsedRule): string[] {
	return [...parsed.parts.keys()].filter(key => !NEUTRAL_KEYS.has(key) && !SUFFIX_KEYS.has(key))
}

function matchMonthlyInterval(interval: number): PresetMatch {
	if (interval === 3) return {preset: 'quarterly'}
	if (interval === 6) return {preset: 'semiannual'}
	return interval > 1 ? {preset: 'months', interval} : {preset: 'advanced'}
}

function matchMonthDay(day: string | undefined, interval: number): PresetMatch {
	if (interval > 1) return {preset: 'advanced'}
	const value = Number(day)
	if (!Number.isInteger(value) || value === 0) return {preset: 'advanced'}
	if (value === -1) return {preset: 'monthDay', day: 'last'}
	if (value >= 1 && value <= 31) return {preset: 'monthDay', day: value}
	return {preset: 'advanced'}
}

export function matchPreset(rule: string): PresetMatch | null {
	const parsed = parseRuleParts(rule)
	if (!parsed) return null
	const {freq, interval} = parsed
	const shaping = shapingKeys(parsed)

	if (shaping.length === 0) {
		switch (freq) {
			case 'DAILY':
				return interval > 1 ? {preset: 'advanced'} : {preset: 'daily'}
			case 'WEEKLY':
				return interval > 1 ? {preset: 'weeks', interval} : {preset: 'weekly'}
			case 'MONTHLY':
				return matchMonthlyInterval(interval)
			case 'YEARLY':
				return interval > 1 ? {preset: 'advanced'} : {preset: 'yearly'}
			case 'HOURLY':
				return {preset: 'hourly', interval}
			case 'MINUTELY':
				return {preset: 'minutely', interval}
		}
	}

	if (shaping.length !== 1 || freq !== 'MONTHLY' || shaping[0] !== 'BYMONTHDAY') return {preset: 'advanced'}
	return matchMonthDay(parsed.parts.get('BYMONTHDAY'), interval)
}

function ordinal(day: number): string {
	const rem100 = day % 100
	if (rem100 >= 11 && rem100 <= 13) return `${day}th`
	switch (day % 10) {
		case 1:
			return `${day}st`
		case 2:
			return `${day}nd`
		case 3:
			return `${day}rd`
		default:
			return `${day}th`
	}
}

function joinPhraseList(items: string[]): string {
	if (items.length === 1) return items[0]
	if (items.length === 2) return `${items[0]} and ${items[1]}`
	return `${items.slice(0, -1).join(', ')} and ${items[items.length - 1]}`
}

interface BydayPhrase {
	items: string[],
	allOrdinal: boolean,
}

function phraseByday(byday: string): BydayPhrase | null {
	const items = byday.split(',').map(item => item.trim()).filter(item => item !== '')
	if (items.length === 0) return null
	const phrases: string[] = []
	let hasPlain = false
	let hasOrdinal = false
	for (const item of items) {
		const match = /^([+-]?\d{1,2})?(MO|TU|WE|TH|FR|SA|SU)$/.exec(item)
		if (!match) return null
		const name = WEEKDAY_NAMES[match[2]]
		const rawOrdinal = match[1]
		if (rawOrdinal === undefined || rawOrdinal === '') {
			hasPlain = true
			phrases.push(name)
			continue
		}
		hasOrdinal = true
		const ordinalValue = Number(rawOrdinal)
		if (ordinalValue === -1) {
			phrases.push(`last ${name}`)
		} else if (ordinalValue >= 1 && ordinalValue <= 5) {
			phrases.push(`${ORDINAL_WORDS[ordinalValue]} ${name}`)
		} else if (ordinalValue >= -5 && ordinalValue <= -2) {
			phrases.push(`${ORDINAL_WORDS[-ordinalValue]}-to-last ${name}`)
		} else {
			return null
		}
	}
	if (hasPlain && hasOrdinal) return null
	return {items: phrases, allOrdinal: hasOrdinal}
}

function formatUntil(value: string): string | null {
	const match = /^(\d{4})(\d{2})(\d{2})(T\d{6}Z?)?$/.exec(value.trim())
	if (!match) return null
	const month = MONTH_NAMES[Number(match[2]) - 1]
	if (month === undefined) return null
	const day = Number(match[3])
	if (day < 1 || day > 31) return null
	return `${month} ${day}, ${match[1]}`
}

function ruleSuffix(parts: Map<string, string>): string | null {
	let suffix = ''
	const count = parts.get('COUNT')
	if (count !== undefined) {
		const times = Number(count)
		if (!Number.isInteger(times) || times < 1) return null
		suffix = times === 1 ? ', once' : `, ${times} times`
	}
	const until = parts.get('UNTIL')
	if (until !== undefined) {
		const formatted = formatUntil(until)
		if (formatted === null) return null
		suffix += `, until ${formatted}`
	}
	return suffix
}

function humanizeBysetpos(raw: string, parsed: ParsedRule, suffix: string): string {
	const {freq, interval, parts} = parsed
	const byday = parts.get('BYDAY')
	const position = Number(parts.get('BYSETPOS'))
	const weekdays = byday === undefined ? [] : byday.split(',').map(item => item.trim()).filter(item => item !== '')
	if (weekdays.length !== 1 || (position !== 1 && position !== -1)) return raw
	const weekdayMatch = /^(MO|TU|WE|TH|FR|SA|SU)$/.exec(weekdays[0])
	if (weekdayMatch === null) return raw
	const weekday = WEEKDAY_NAMES[weekdayMatch[1]]
	const edge = position === 1 ? 'first' : 'last'
	if (freq === 'MONTHLY') {
		return `${interval > 1 ? `Every ${interval} months` : 'Every month'} on the ${edge} ${weekday}${suffix}`
	}
	if (freq === 'YEARLY') {
		return `${interval > 1 ? `Every ${interval} years` : 'Every year'} on the ${edge} ${weekday}${suffix}`
	}
	return raw
}

function humanizeWeekly(raw: string, parsed: ParsedRule, suffix: string): string {
	const {interval, parts} = parsed
	const shaping = shapingKeys(parsed)
	if (shaping.length === 0) {
		return `${interval > 1 ? `Every ${interval} weeks` : 'Every week'}${suffix}`
	}
	if (shaping.length === 1 && shaping[0] === 'BYDAY') {
		const phrase = phraseByday(parts.get('BYDAY') ?? '')
		if (phrase === null) return raw
		const days = joinPhraseList(phrase.items)
		if (phrase.allOrdinal) {
			return interval > 1 ? `Every ${interval} weeks on the ${days}${suffix}` : `Every ${days}${suffix}`
		}
		return interval > 1 ? `Every ${interval} weeks on ${days}${suffix}` : `Every ${days}${suffix}`
	}
	return raw
}

function humanizeMonthly(raw: string, parsed: ParsedRule, suffix: string): string {
	const {interval, parts} = parsed
	const shaping = shapingKeys(parsed)
	const base = interval > 1 ? `Every ${interval} months` : 'Every month'
	if (shaping.length === 0) return `${base}${suffix}`
	if (shaping.length === 1 && shaping[0] === 'BYMONTHDAY') {
		const day = Number(parts.get('BYMONTHDAY'))
		if (!Number.isInteger(day) || day === 0) return raw
		const dayPhrase = day === -1
			? 'the last day'
			: day < 0
				? `the ${ordinal(-day)}-to-last day`
				: `the ${ordinal(day)}`
		return `${base} on ${dayPhrase}${suffix}`
	}
	if (shaping.length === 1 && shaping[0] === 'BYDAY') {
		const phrase = phraseByday(parts.get('BYDAY') ?? '')
		if (phrase === null || !phrase.allOrdinal) return raw
		return `${base} on the ${joinPhraseList(phrase.items)}${suffix}`
	}
	return raw
}

function humanizeYearly(raw: string, parsed: ParsedRule, suffix: string): string {
	const {interval, parts} = parsed
	const shaping = shapingKeys(parsed)
	const base = interval > 1 ? `Every ${interval} years` : 'Every year'
	if (shaping.length === 0) return `${base}${suffix}`
	const bymonth = parts.get('BYMONTH')
	if (bymonth === undefined) return raw
	const month = Number(bymonth)
	const monthName = MONTH_NAMES[month - 1]
	if (monthName === undefined || !Number.isInteger(month) || month < 1 || month > 12) return raw
	if (shaping.length === 1) return `${base} in ${monthName}${suffix}`
	if (shaping.length === 2 && shaping.includes('BYMONTHDAY')) {
		const day = Number(parts.get('BYMONTHDAY'))
		if (!Number.isInteger(day) || day < 1 || day > 31) return raw
		return `${base} on ${monthName} ${day}${suffix}`
	}
	return raw
}

const SIMPLE_FREQ_UNITS: Record<string, [string, string]> = {
	DAILY: ['day', 'days'],
	HOURLY: ['hour', 'hours'],
	MINUTELY: ['minute', 'minutes'],
	SECONDLY: ['second', 'seconds'],
}

export function humanizeRepeatRule(rule: string): string {
	const raw = (rule ?? '').trim()
	const parsed = parseRuleParts(raw)
	if (!parsed) return raw
	for (const key of parsed.parts.keys()) {
		if (!PHRASABLE_KEYS.has(key)) return raw
	}
	const suffix = ruleSuffix(parsed.parts)
	if (suffix === null) return raw
	if (parsed.parts.has('BYSETPOS')) return humanizeBysetpos(raw, parsed, suffix)
	const simpleUnits = SIMPLE_FREQ_UNITS[parsed.freq]
	if (simpleUnits !== undefined) {
		if (shapingKeys(parsed).length !== 0) return raw
		return `${parsed.interval > 1 ? `Every ${parsed.interval} ${simpleUnits[1]}` : `Every ${simpleUnits[0]}`}${suffix}`
	}
	if (parsed.freq === 'WEEKLY') return humanizeWeekly(raw, parsed, suffix)
	if (parsed.freq === 'MONTHLY') return humanizeMonthly(raw, parsed, suffix)
	return humanizeYearly(raw, parsed, suffix)
}

export function isRepeatingTask(task: {repeat_after?: number, repeat_mode?: number, repeat_rule?: string}): boolean {
	return (task.repeat_after ?? 0) > 0
		|| task.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_MONTH
		|| (task.repeat_rule ?? '') !== ''
}

export type RepeatRuleTranslator = (key: string, named?: Record<string, unknown>, choices?: number) => string

export function repeatTooltipContent(task: {repeat_after?: number, repeat_mode?: number, repeat_rule?: string}, t: RepeatRuleTranslator): string {
	const rule = task.repeat_rule ?? ''
	if (rule !== '') {
		const humanized = humanizeRepeatRule(rule)
		if (task.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_FROM_CURRENT_DATE) {
			return t('task.repeat.summary.fromCurrentDate', {interval: humanized})
		}
		return humanized
	}
	if (task.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_MONTH) {
		return t('task.repeat.monthly')
	}
	const {unit, amount} = secondsToPeriod(task.repeat_after ?? 0)
	if (amount === 0) {
		return task.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_FROM_CURRENT_DATE
			? t('task.repeat.fromCurrentDate')
			: ''
	}
	const interval = t(`task.repeat.summary.${unit}`, {count: amount}, amount)
	return task.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_FROM_CURRENT_DATE
		? t('task.repeat.summary.fromCurrentDate', {interval})
		: interval
}

const SECONDS_PER_MINUTE = 60
const SECONDS_PER_HOUR = SECONDS_PER_MINUTE * 60
const SECONDS_PER_DAY = SECONDS_PER_HOUR * 24
const SECONDS_PER_WEEK = SECONDS_PER_DAY * 7

// Client port of pkg/recurrence.LegacyIntervalToRRule: byte-identical output keeps export == import == migrate-on-edit a fixed point.
export function legacyIntervalToRule(seconds: number): string {
	if (!Number.isFinite(seconds) || seconds <= 0) return ''
	const value = Math.trunc(seconds)
	if (value % SECONDS_PER_WEEK === 0) return `FREQ=WEEKLY;INTERVAL=${value / SECONDS_PER_WEEK}`
	if (value % SECONDS_PER_DAY === 0) return `FREQ=DAILY;INTERVAL=${value / SECONDS_PER_DAY}`
	if (value % SECONDS_PER_HOUR === 0) return `FREQ=HOURLY;INTERVAL=${value / SECONDS_PER_HOUR}`
	if (value % SECONDS_PER_MINUTE === 0) return `FREQ=MINUTELY;INTERVAL=${value / SECONDS_PER_MINUTE}`
	return `FREQ=SECONDLY;INTERVAL=${value}`
}

// The 1970 floor rejects the API's Go zero time (serialized 0001-01-01); the day comes from UTC to match the backend migration.
function legacyDueDay(dueDate?: string): number | null {
	if (!dueDate) return null
	const parsed = new Date(dueDate)
	if (Number.isNaN(parsed.getTime()) || parsed.getUTCFullYear() < 1970) return null
	return parsed.getUTCDate()
}

// Client mirror of the server backfill migration (pkg/migration 20261214234916): keep both sides in sync.
export function legacyTaskToRule(task: {repeat_after?: number, repeat_mode?: number, repeat_rule?: string, due_date?: string}): string {
	const existing = (task.repeat_rule ?? '').trim()
	if (existing !== '') return existing
	if (task.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_MONTH) {
		const day = legacyDueDay(task.due_date)
		return day === null ? 'FREQ=MONTHLY' : `FREQ=MONTHLY;BYMONTHDAY=${day}`
	}
	return legacyIntervalToRule(task.repeat_after ?? 0)
}

const QUICK_ADD_FREQUENCIES: Record<string, string> = {
	seconds: 'SECONDLY',
	minutes: 'MINUTELY',
	hours: 'HOURLY',
	days: 'DAILY',
	weeks: 'WEEKLY',
	months: 'MONTHLY',
	years: 'YEARLY',
}

export function repeatsToRule(repeats: IRepeatAfter | null | undefined): string {
	if (!repeats || !Number.isFinite(repeats.amount) || repeats.amount <= 0) return ''
	const freq = QUICK_ADD_FREQUENCIES[repeats.type]
	if (freq === undefined) return ''
	return repeats.amount === 1 ? `FREQ=${freq}` : `FREQ=${freq};INTERVAL=${repeats.amount}`
}

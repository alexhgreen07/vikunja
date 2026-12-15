import {secondsToPeriod} from '@/helpers/time/period'
import {TASK_REPEAT_MODES} from '@/types/IRepeatMode'
import type {IRepeatAfter} from '@/types/IRepeatAfter'

// Client-side companion to the backend pkg/recurrence.Validate (P1 design 3.4/7.x,
// epic task 3322). The server is the single source of truth for rule validity: these
// helpers only build rules from presets, phrase them for tooltips, and run the light
// shape check the design assigns to the client (starts with FREQ=, FREQ in the
// allowed set) so obvious garbage does not need a round trip. Canonical part order
// and normalization live in the server (kentonium3/rrule-go String()); the preset
// builder below emits strings that are already in that canonical form (P2 corpus).
//
// R4/R5.2 extension (RRULE-first replacement): the allowed frequency set covers the
// sub-daily RFC frequencies (R2 ruling: SECONDLY included for full legacy coverage),
// hourly/minutely join the preset grammar, and the legacy migration helpers
// (legacyIntervalToRule/legacyTaskToRule) mirror the backend pkg/recurrence
// LegacyIntervalToRRule + the repeat_rule backfill migration so the editor shows the
// same rule the server would store (export fixed-point).

export const REPEAT_RULE_MAX_LENGTH = 1024

// R2 ruling: the full RFC 5545 frequency set, sub-daily included. SECONDLY stays out
// of the dropdown presets (advanced-input escape hatch + how migrated sub-minute
// tasks display); it is valid here so the advanced input and the humanizer accept it.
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

// Keys the humanizer knows how to phrase; anything else forces the raw fallback.
const PHRASABLE_KEYS = new Set(['FREQ', 'INTERVAL', 'WKST', 'BYMONTH', 'BYMONTHDAY', 'BYDAY', 'BYSETPOS', 'COUNT', 'UNTIL'])

// Keys that never change the phrase or the preset shape.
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

// The light client-side shape check from design 7.2. Returns a short machine reason
// (for tests/logs) or null when the rule passes the light check. Deeper validity
// (ranges, ordinals, part combinations) is the server's job; an invalid rule simply
// never reaches the server from this UI, and anything stored out-of-band surfaces
// through the API's own error messages.
export function quickRuleCheck(rule: string): string | null {
	// Newline check runs on the raw input: stripRulePrefix trims, which would
	// otherwise hide the trailing-newline class the server rejects (P2 corpus).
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

function clampInterval(value?: number): number {
	if (value === undefined || !Number.isFinite(value)) return 2
	return Math.min(99, Math.max(2, Math.trunc(value)))
}

// Sub-daily presets carry INTERVAL=1 as their bare form (FREQ=HOURLY, not
// FREQ=HOURLY;INTERVAL=1 - same canonical collapse the weekly/daily presets use),
// so their interval range starts at 1 instead of 2.
function clampSubDailyInterval(value?: number): number {
	if (value === undefined || !Number.isFinite(value)) return 1
	return Math.min(99, Math.max(1, Math.trunc(value)))
}

function clampDay(value?: number | 'last'): number {
	if (value === undefined || value === 'last' || !Number.isFinite(value)) return 1
	return Math.min(31, Math.max(1, Math.trunc(value)))
}

// Builds the rule string for a preset. Every output is already in the server's
// canonical part order (FREQ, INTERVAL, BY*), so a saved preset round-trips
// byte-identically through the server's normalize step.
export function buildPresetRule(preset: RepeatPreset, options: {interval?: number, day?: number | 'last'} = {}): string {
	switch (preset) {
		case 'daily':
			return 'FREQ=DAILY'
		case 'weekly':
			return 'FREQ=WEEKLY'
		case 'weeks':
			return `FREQ=WEEKLY;INTERVAL=${clampInterval(options.interval)}`
		case 'monthDay':
			return options.day === 'last'
				? 'FREQ=MONTHLY;BYMONTHDAY=-1'
				: `FREQ=MONTHLY;BYMONTHDAY=${clampDay(options.day)}`
		case 'months':
			return `FREQ=MONTHLY;INTERVAL=${clampInterval(options.interval)}`
		case 'hourly': {
			const interval = clampSubDailyInterval(options.interval)
			return interval > 1 ? `FREQ=HOURLY;INTERVAL=${interval}` : 'FREQ=HOURLY'
		}
		case 'minutely': {
			const interval = clampSubDailyInterval(options.interval)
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

// The BY*/other keys that shape the phrase or the preset; FREQ, INTERVAL, WKST,
// COUNT and UNTIL do not (COUNT/UNTIL become suffixes, WKST is ignored).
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

// Maps a stored rule onto the preset select. Returns null only for empty or
// unparseable rules; anything valid but outside the preset grammar matches
// {preset: 'advanced'} so the raw input can show it.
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
			// SECONDLY has no dropdown preset (R4: advanced-input escape hatch);
			// it falls through to the advanced match below.
		}
	}

	// Only the single "monthly on day D" shape has a BY-part preset; every other
	// BY combination (weekday lists, ordinals, anniversaries, combos) stays advanced.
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

// Phrases a BYDAY value: plain weekdays ("Monday", "Monday, Wednesday and Friday")
// or ordinals ("second Monday", "last Sunday", "second-to-last Monday"). Returns
// null for anything not phraseable (unknown weekday, out-of-range ordinal, mixed
// plain+ordinal lists).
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
	// Mixed plain+ordinal lists read awkwardly; leave those to the raw fallback.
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

// The COUNT/UNTIL tail shared by every frequency; null when either is unphrasable.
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
	// BYSETPOS is only phrased for the first/last-of-period shape with a single weekday.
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

function humanizeDaily(raw: string, parsed: ParsedRule, suffix: string): string {
	if (shapingKeys(parsed).length !== 0) return raw
	return `${parsed.interval > 1 ? `Every ${parsed.interval} days` : 'Every day'}${suffix}`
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
		// "Every Monday, Wednesday and Friday" (plain list) or "Every second
		// Monday" (ordinals); with an interval the week count leads and the
		// days attach with "on".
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
		// A plain weekday under MONTHLY means "every matching weekday of the month",
		// which reads awkwardly; only ordinals ("second Monday") get phrased.
		const phrase = phraseByday(parts.get('BYDAY') ?? '')
		if (phrase === null || !phrase.allOrdinal) return raw
		return `${base} on the ${joinPhraseList(phrase.items)}${suffix}`
	}
	return raw
}

// Sub-daily phrasers (R4 section 3): mirror the daily/weekly structure and reuse
// the shared suffix; any BY part forces the raw fallback (sub-daily + BY is exotic
// and mostly rejected by the server's RFC 5545 3.3.10 combination rules anyway).
function humanizeHourly(raw: string, parsed: ParsedRule, suffix: string): string {
	if (shapingKeys(parsed).length !== 0) return raw
	return `${parsed.interval > 1 ? `Every ${parsed.interval} hours` : 'Every hour'}${suffix}`
}

function humanizeMinutely(raw: string, parsed: ParsedRule, suffix: string): string {
	if (shapingKeys(parsed).length !== 0) return raw
	return `${parsed.interval > 1 ? `Every ${parsed.interval} minutes` : 'Every minute'}${suffix}`
}

function humanizeSecondly(raw: string, parsed: ParsedRule, suffix: string): string {
	if (shapingKeys(parsed).length !== 0) return raw
	return `${parsed.interval > 1 ? `Every ${parsed.interval} seconds` : 'Every second'}${suffix}`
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

// Human-readable phrase for a stored (canonical) rule, per design 7.3. Covers the
// preset grammar cleanly plus the nearby shapes from the #1369 wishlist; anything
// exotic (BYHOUR, BYEASTER, odd BYSETPOS, unparseable input) falls back to the raw
// rule string. Pure function; English by design (the i18n-ized tooltip phrase is a
// follow-up candidate, see the P5 finish comment).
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
	if (parsed.freq === 'HOURLY') return humanizeHourly(raw, parsed, suffix)
	if (parsed.freq === 'MINUTELY') return humanizeMinutely(raw, parsed, suffix)
	if (parsed.freq === 'SECONDLY') return humanizeSecondly(raw, parsed, suffix)
	if (parsed.freq === 'DAILY') return humanizeDaily(raw, parsed, suffix)
	if (parsed.freq === 'WEEKLY') return humanizeWeekly(raw, parsed, suffix)
	if (parsed.freq === 'MONTHLY') return humanizeMonthly(raw, parsed, suffix)
	return humanizeYearly(raw, parsed, suffix)
}

// A task repeats when any of the three recurrence knobs is set. Shared by the icon
// surfaces so KanbanCard, the list rows and the detail view agree on "repeating"
// (the design 7.3 icon condition, including the pre-existing mode-1 icon gap fix).
export function isRepeatingTask(task: {repeat_after?: number, repeat_mode?: number, repeat_rule?: string}): boolean {
	return (task.repeat_after ?? 0) > 0
		|| task.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_MONTH
		|| (task.repeat_rule ?? '') !== ''
}

// Translator shape accepted by repeatTooltipContent; the global-scope `t` from
// useI18n() satisfies it (the project runs vue-i18n without key schema typing).
export type RepeatRuleTranslator = (key: string, named?: Record<string, unknown>, choices?: number) => string

// Tooltip/summary text for the repeat indicator: the humanized rule for rule tasks,
// the existing legacy summary otherwise (design 7.3). Mirrors the TaskDetailView
// repeatSummary logic so every surface phrases a task the same way.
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

// Client port of the backend pkg/recurrence.LegacyIntervalToRRule (R5.1), which is
// itself the lifted CalDAV export mapping: week > day > hour > minute > second
// precedence, so every legacy repeat_after value maps to an exactly-equivalent
// INTERVAL-only rule. Keeping the strings byte-identical to the backend is what
// makes export == import == migrate-on-edit a fixed point (R4 section 4).
// A non-positive interval is not a repeating state and maps to the empty string.
export function legacyIntervalToRule(seconds: number): string {
	if (!Number.isFinite(seconds) || seconds <= 0) return ''
	const value = Math.trunc(seconds)
	if (value % SECONDS_PER_WEEK === 0) return `FREQ=WEEKLY;INTERVAL=${value / SECONDS_PER_WEEK}`
	if (value % SECONDS_PER_DAY === 0) return `FREQ=DAILY;INTERVAL=${value / SECONDS_PER_DAY}`
	if (value % SECONDS_PER_HOUR === 0) return `FREQ=HOURLY;INTERVAL=${value / SECONDS_PER_HOUR}`
	if (value % SECONDS_PER_MINUTE === 0) return `FREQ=MINUTELY;INTERVAL=${value / SECONDS_PER_MINUTE}`
	return `FREQ=SECONDLY;INTERVAL=${value}`
}

// The stored due day for the mode-1 migration mapping, or null for a zero/unset/
// unparseable due date. The API serializes the Go zero time as 0001-01-01; real due
// dates are never that early, so the year floor is the zero-date guard. The day is
// taken in UTC because the backend migration reads the stored UTC timestamp's day
// (R1 D9: canonical UNPADDED BYMONTHDAY; zero due -> plain FREQ=MONTHLY).
function legacyDueDay(dueDate?: string): number | null {
	if (!dueDate) return null
	const parsed = new Date(dueDate)
	if (Number.isNaN(parsed.getTime()) || parsed.getUTCFullYear() < 1970) return null
	return parsed.getUTCDate()
}

// Migrate-on-edit conversion (R4 section 4): the rule an existing task's legacy
// recurrence fields map to, or '' when the task carries no recurrence. Mirrors the
// server backfill migration (pkg/migration 20261214234916): mode 1 anchors on the
// stored due day with RFC skip semantics (R1 D1 ruling: BYMONTHDAY, unpadded),
// modes 0/2 use the interval mapping. An already-set rule always wins (dual-write
// shape: the rule supersedes the legacy fields).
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

// Quick-add {amount, type} -> RRULE mapper (R4 section 5): the magic-prefix surface
// writes repeat_rule directly instead of the legacy repeat_after seconds, so quick-add
// and the editor share one recurrence concept. Monthly maps to FREQ=MONTHLY with no
// repeat_mode=1 ("Monthly disappears" as an anchor; the rule carries the semantics).
// The parser only produces hours..years (plus the collapsed biennially/semiannually
// amounts); the seconds/minutes entries keep the mapping total for hand-built input.
export function repeatsToRule(repeats: IRepeatAfter | null | undefined): string {
	if (!repeats || !Number.isFinite(repeats.amount) || repeats.amount <= 0) return ''
	const freq = QUICK_ADD_FREQUENCIES[repeats.type]
	if (freq === undefined) return ''
	return repeats.amount === 1 ? `FREQ=${freq}` : `FREQ=${freq};INTERVAL=${repeats.amount}`
}

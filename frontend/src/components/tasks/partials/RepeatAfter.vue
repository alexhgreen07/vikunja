<template>
	<div class="control repeat-after-input">
		<div class="mbs-2">
			<label
				for="repeatRulePreset"
				class="is-fullwidth"
			>
				{{ $t('task.repeat.rule') }}:
			</label>
			<div class="select is-fullwidth">
				<select
					id="repeatRulePreset"
					v-model="rulePreset"
					:disabled="disabled || undefined"
					@change="onPresetChange"
				>
					<option
						v-for="option in presetOptions"
						:key="option.value"
						:value="option.value"
					>
						{{ option.label }}
					</option>
				</select>
			</div>
		</div>

		<div
			v-if="hasIntervalPreset"
			class="is-flex is-align-items-center mbe-2"
		>
			<p class="pis-4">
				{{ $t('task.repeat.each') }}
			</p>
			<div class="control">
				<input
					v-if="rulePreset === 'hourly'"
					v-model.number="ruleHours"
					class="input"
					type="number"
					min="1"
					max="99"
					:disabled="disabled || undefined"
					@change="applyRuleParams"
				>
				<input
					v-else-if="rulePreset === 'minutely'"
					v-model.number="ruleMinutes"
					class="input"
					type="number"
					min="1"
					max="99"
					:disabled="disabled || undefined"
					@change="applyRuleParams"
				>
				<input
					v-else-if="rulePreset === 'weeks'"
					v-model.number="ruleWeeks"
					class="input"
					type="number"
					min="2"
					max="99"
					:disabled="disabled || undefined"
					@change="applyRuleParams"
				>
				<input
					v-else
					v-model.number="ruleMonths"
					class="input"
					type="number"
					min="2"
					max="99"
					:disabled="disabled || undefined"
					@change="applyRuleParams"
				>
			</div>
			<p class="pis-4">
				{{ intervalUnitLabel }}
			</p>
		</div>

		<div
			v-if="rulePreset === 'monthDay'"
			class="is-flex is-align-items-center mbe-2"
		>
			<p class="pis-4">
				{{ $t('task.repeat.ruleDayLabel') }}
			</p>
			<div class="control">
				<div class="select">
					<select
						v-model="ruleDay"
						:disabled="disabled || undefined"
						@change="applyRuleParams"
					>
						<option
							v-for="day in 31"
							:key="day"
							:value="day"
						>
							{{ day }}
						</option>
						<option value="last">
							{{ $t('task.repeat.ruleLastDay') }}
						</option>
					</select>
				</div>
			</div>
		</div>

		<div
			v-if="rulePreset === 'advanced'"
			class="mbe-2"
		>
			<div class="field">
				<div class="control">
					<input
						v-model="ruleAdvancedInput"
						class="input"
						:class="{'is-danger': ruleError !== ''}"
						type="text"
						spellcheck="false"
						:placeholder="$t('task.repeat.ruleAdvancedPlaceholder')"
						:disabled="disabled || undefined"
						@input="ruleError = ''"
						@change="onAdvancedRuleChange"
					>
				</div>
			</div>
			<p
				v-if="ruleError !== ''"
				class="help is-danger"
			>
				{{ ruleError }}
			</p>
			<p
				v-else
				class="help"
			>
				{{ $t('task.repeat.ruleAdvancedHint') }}
			</p>
		</div>

		<div class="is-flex is-align-items-center">
			<label
				for="repeatMode"
				class="is-fullwidth"
			>
				{{ $t('task.repeat.anchor') }}:
			</label>
			<div class="control">
				<div class="select">
					<select
						id="repeatMode"
						v-model="task.repeat_mode"
						:disabled="disabled || undefined"
						@change="onModeChange"
					>
						<option :value="TASK_REPEAT_MODES.REPEAT_MODE_DEFAULT">
							{{ $t('misc.default') }}
						</option>
						<option :value="TASK_REPEAT_MODES.REPEAT_MODE_FROM_CURRENT_DATE">
							{{ $t('task.repeat.fromCurrentDate') }}
						</option>
					</select>
				</div>
			</div>
		</div>
	</div>
</template>

<script setup lang="ts">
import {computed, ref, watch, type Ref} from 'vue'
import {useI18n} from 'vue-i18n'

import {TASK_REPEAT_MODES} from '@/types/IRepeatMode'
import type {Task as ITask} from '@/client/generated'
import {createTaskDraft} from '@/helpers/task'
import {buildPresetRule, legacyTaskToRule, matchPreset, quickRuleCheck, stripRulePrefix, type RepeatPreset} from '@/helpers/repeatRule'

const props = withDefaults(defineProps<{
	modelValue: ITask | undefined,
	disabled?: boolean
}>(), {
	disabled: false,
})

const emit = defineEmits<{
	'update:modelValue': [value: ITask | undefined],
}>()

const {t} = useI18n({useScope: 'global'})

const task = ref<ITask>(createTaskDraft())

const rulePreset = ref<RepeatPreset>('none')
const ruleHours = ref(1)
const ruleMinutes = ref(1)
const ruleWeeks = ref(2)
const ruleMonths = ref(2)
const ruleDay = ref<number | 'last'>(1)
const ruleAdvancedInput = ref('')
const ruleError = ref('')

const INTERVAL_PRESETS: Record<'hourly' | 'minutely' | 'weeks' | 'months', {ref: Ref<number>, unit: string}> = {
	hourly: {ref: ruleHours, unit: 'task.repeat.ruleUnitHours'},
	minutely: {ref: ruleMinutes, unit: 'task.repeat.ruleUnitMinutes'},
	weeks: {ref: ruleWeeks, unit: 'task.repeat.weeks'},
	months: {ref: ruleMonths, unit: 'task.repeat.ruleUnitMonths'},
}

function intervalPreset(preset: RepeatPreset) {
	return preset in INTERVAL_PRESETS ? INTERVAL_PRESETS[preset as keyof typeof INTERVAL_PRESETS] : undefined
}

const hasIntervalPreset = computed(() => intervalPreset(rulePreset.value) !== undefined)

const intervalUnitLabel = computed(() => t(intervalPreset(rulePreset.value)?.unit ?? INTERVAL_PRESETS.months.unit))

const presetOptions = computed<Array<{value: RepeatPreset, label: string}>>(() => [
	{value: 'none', label: t('task.repeat.ruleNone')},
	{value: 'hourly', label: ruleHours.value === 1 ? t('task.repeat.ruleHourly') : t('task.repeat.ruleEveryHours', {count: ruleHours.value})},
	{value: 'minutely', label: ruleMinutes.value === 1 ? t('task.repeat.ruleMinutely') : t('task.repeat.ruleEveryMinutes', {count: ruleMinutes.value})},
	{value: 'daily', label: t('task.repeat.everyDay')},
	{value: 'weekly', label: t('task.repeat.everyWeek')},
	{value: 'weeks', label: t('task.repeat.ruleEveryWeeks', {count: ruleWeeks.value})},
	{value: 'monthDay', label: ruleDay.value === 'last' ? t('task.repeat.ruleMonthlyLastDay') : t('task.repeat.ruleMonthlyOnDay', {day: ruleDay.value})},
	{value: 'months', label: t('task.repeat.ruleEveryMonths', {count: ruleMonths.value})},
	{value: 'quarterly', label: t('task.repeat.ruleQuarterly')},
	{value: 'semiannual', label: t('task.repeat.ruleSemiannual')},
	{value: 'yearly', label: t('task.repeat.ruleYearly')},
	{value: 'advanced', label: t('task.repeat.ruleAdvanced')},
])

watch(
	() => props.modelValue,
	(value) => {
		if (!value) return
		task.value = {...value}
		const wasMonthlyMode = task.value.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_MONTH
		const converted = legacyTaskToRule({
			repeat_after: task.value.repeat_after,
			repeat_mode: task.value.repeat_mode,
			repeat_rule: task.value.repeat_rule ?? '',
			due_date: task.value.due_date,
		})
		if ((task.value.repeat_rule ?? '') === '' && converted !== '') {
			task.value.repeat_rule = converted
			task.value.repeat_after = 0
		}
		if (wasMonthlyMode) {
			task.value.repeat_mode = TASK_REPEAT_MODES.REPEAT_MODE_DEFAULT
		}
		applyRuleFromServer(task.value.repeat_rule ?? '')
	},
	{
		immediate: true,
		deep: true,
	},
)

function applyRuleFromServer(rule: string) {
	ruleError.value = ''
	if (rule === '') {
		rulePreset.value = 'none'
		ruleAdvancedInput.value = ''
		return
	}
	ruleAdvancedInput.value = rule
	const matched = matchPreset(rule)
	rulePreset.value = matched?.preset ?? 'advanced'
	if (matched?.interval !== undefined) {
		const target = intervalPreset(matched.preset)
		if (target !== undefined) target.ref.value = matched.interval
	}
	if (matched?.day !== undefined) ruleDay.value = matched.day
}

function presetParams() {
	if (rulePreset.value === 'monthDay') return {day: ruleDay.value}
	const target = intervalPreset(rulePreset.value)
	return target === undefined ? {} : {interval: target.ref.value}
}

function onPresetChange() {
	ruleError.value = ''
	if (rulePreset.value === 'none') {
		applyRule('')
		return
	}
	if (rulePreset.value === 'advanced') {
		ruleAdvancedInput.value = task.value.repeat_rule ?? ''
		return
	}
	applyRule(buildPresetRule(rulePreset.value, presetParams()))
}

function applyRuleParams() {
	if (rulePreset.value === 'monthDay' || intervalPreset(rulePreset.value) !== undefined) {
		applyRule(buildPresetRule(rulePreset.value, presetParams()))
	}
}

function applyRule(rule: string) {
	if (!task.value) return
	task.value.repeat_rule = rule
	// This section owns the full recurrence state: a leftover repeat_after would keep the task repeating with no visible control.
	task.value.repeat_after = 0
	if (task.value.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_MONTH) {
		task.value.repeat_mode = TASK_REPEAT_MODES.REPEAT_MODE_DEFAULT
	}
	emit('update:modelValue', task.value)
}

function onAdvancedRuleChange() {
	const raw = ruleAdvancedInput.value.trim()
	if (raw === '') {
		ruleError.value = ''
		applyRule('')
		return
	}
	if (quickRuleCheck(raw) !== null) {
		ruleError.value = t('task.repeat.ruleShapeError')
		return
	}
	ruleError.value = ''
	applyRule(stripRulePrefix(raw))
}

function onModeChange() {
	emit('update:modelValue', task.value)
}
</script>

<style lang="scss" scoped>
p {
	padding-block-start: 6px;
}

.input {
	min-inline-size: 2rem;
}
</style>

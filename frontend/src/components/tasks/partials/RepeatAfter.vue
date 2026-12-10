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
					<option value="none">
						{{ $t('task.repeat.ruleNone') }}
					</option>
					<option value="daily">
						{{ $t('task.repeat.everyDay') }}
					</option>
					<option value="weekly">
						{{ $t('task.repeat.everyWeek') }}
					</option>
					<option value="weeks">
						{{ $t('task.repeat.ruleEveryWeeks', {count: ruleWeeks}) }}
					</option>
					<option value="monthDay">
						{{ ruleDay === 'last' ? $t('task.repeat.ruleMonthlyLastDay') : $t('task.repeat.ruleMonthlyOnDay', {day: ruleDay}) }}
					</option>
					<option value="months">
						{{ $t('task.repeat.ruleEveryMonths', {count: ruleMonths}) }}
					</option>
					<option value="quarterly">
						{{ $t('task.repeat.ruleQuarterly') }}
					</option>
					<option value="semiannual">
						{{ $t('task.repeat.ruleSemiannual') }}
					</option>
					<option value="yearly">
						{{ $t('task.repeat.ruleYearly') }}
					</option>
					<option value="advanced">
						{{ $t('task.repeat.ruleAdvanced') }}
					</option>
				</select>
			</div>
		</div>

		<div
			v-if="rulePreset === 'weeks' || rulePreset === 'months'"
			class="is-flex is-align-items-center mbe-2"
		>
			<p class="pis-4">
				{{ $t('task.repeat.each') }}
			</p>
			<div class="control">
				<input
					v-if="rulePreset === 'weeks'"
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
				{{ rulePreset === 'weeks' ? $t('task.repeat.weeks') : $t('task.repeat.ruleUnitMonths') }}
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

		<hr>

		<div class="button-group mbs-2">
			<XButton
				variant="secondary"
				class="is-small"
				@click="() => setRepeatAfter(1, 'days')"
			>
				{{ $t('task.repeat.everyDay') }}
			</XButton>
			<XButton
				variant="secondary"
				class="is-small"
				@click="() => setRepeatAfter(1, 'weeks')"
			>
				{{ $t('task.repeat.everyWeek') }}
			</XButton>
			<XButton
				variant="secondary"
				class="is-small"
				@click="() => setRepeatAfter(30, 'days')"
			>
				{{ $t('task.repeat.every30d') }}
			</XButton>
		</div>
		<div class="is-flex is-align-items-center mbe-2">
			<label
				for="repeatMode"
				class="is-fullwidth"
			>
				{{ $t('task.repeat.mode') }}:
			</label>
			<div class="control">
				<div class="select">
					<select
						id="repeatMode"
						v-model="task.repeat_mode"
						@change="onModeChange"
					>
						<option :value="TASK_REPEAT_MODES.REPEAT_MODE_DEFAULT">
							{{ $t('misc.default') }}
						</option>
						<option
							:value="TASK_REPEAT_MODES.REPEAT_MODE_MONTH"
							:disabled="hasRule || undefined"
							:title="hasRule ? $t('task.repeat.ruleMonthlyModeConflict') : undefined"
						>
							{{ $t('task.repeat.monthly') }}
						</option>
						<option :value="TASK_REPEAT_MODES.REPEAT_MODE_FROM_CURRENT_DATE">
							{{ $t('task.repeat.fromCurrentDate') }}
						</option>
					</select>
				</div>
			</div>
		</div>
		<p
			v-if="hasRule"
			class="help mbe-2"
		>
			{{ $t('task.repeat.ruleMonthlyModeConflict') }}
		</p>
		<div
			v-if="task.repeat_mode !== TASK_REPEAT_MODES.REPEAT_MODE_MONTH"
			class="is-flex"
		>
			<p class="pis-4">
				{{ $t('task.repeat.each') }}
			</p>
			<div class="field has-addons is-fullwidth">
				<div class="control">
					<input
						v-model="repeatAfter.amount"
						:disabled="disabled || undefined"
						class="input"
						:placeholder="$t('task.repeat.specifyAmount')"
						type="number"
						min="0"
						@change="updateData"
					>
				</div>
				<div class="control">
					<div class="select">
						<select
							v-model="repeatAfter.type"
							:disabled="disabled || undefined"
							@change="updateData"
						>
							<option value="hours">
								{{ $t('task.repeat.hours') }}
							</option>
							<option value="days">
								{{ $t('task.repeat.days') }}
							</option>
							<option value="weeks">
								{{ $t('task.repeat.weeks') }}
							</option>
						</select>
					</div>
				</div>
			</div>
		</div>
	</div>
</template>

<script setup lang="ts">
import {computed, ref, reactive, watch} from 'vue'
import {useI18n} from 'vue-i18n'

import {error} from '@/message'

import {TASK_REPEAT_MODES} from '@/types/IRepeatMode'
import type {IRepeatAfter} from '@/types/IRepeatAfter'
import type {Task as ITask} from '@/client/generated'
import {createTaskDraft, parseRepeatAfter, repeatAfterToSeconds} from '@/helpers/task'
import {buildPresetRule, matchPreset, quickRuleCheck, stripRulePrefix, type RepeatPreset} from '@/helpers/repeatRule'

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
const repeatAfter = reactive({
	amount: 0,
	type: '',
})

// Recurrence rule state (design 7.2): the preset select drives task.repeat_rule;
// the legacy interval controls below stay as the fallback path. The two are
// mutually exclusive - touching one clears the other - so the user never has to
// guess which mode is active.
const rulePreset = ref<RepeatPreset>('none')
const ruleWeeks = ref(2)
const ruleMonths = ref(2)
const ruleDay = ref<number | 'last'>(1)
const ruleAdvancedInput = ref('')
const ruleError = ref('')

const hasRule = computed(() => (task.value.repeat_rule ?? '') !== '')

watch(
	() => props.modelValue,
	(value) => {
		if (!value) return
		task.value = {...value}
		if (typeof value.repeat_after !== 'undefined') {
			Object.assign(repeatAfter, parseRepeatAfter(value.repeat_after))
		}
		applyRuleFromServer(value.repeat_rule ?? '')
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
	if (matched?.preset === 'weeks' && matched.interval !== undefined) ruleWeeks.value = matched.interval
	if (matched?.preset === 'months' && matched.interval !== undefined) ruleMonths.value = matched.interval
	if (matched?.day !== undefined) ruleDay.value = matched.day
}

function presetParams() {
	return {
		interval: rulePreset.value === 'weeks'
			? ruleWeeks.value
			: rulePreset.value === 'months'
				? ruleMonths.value
				: undefined,
		day: rulePreset.value === 'monthDay' ? ruleDay.value : undefined,
	}
}

function onPresetChange() {
	ruleError.value = ''
	if (rulePreset.value === 'none') {
		applyRule('')
		return
	}
	if (rulePreset.value === 'advanced') {
		// Reveal the raw input pre-filled with the current rule; nothing is sent
		// until the user commits a value that passes the light shape check.
		ruleAdvancedInput.value = task.value.repeat_rule ?? ''
		return
	}
	applyRule(buildPresetRule(rulePreset.value, presetParams()))
}

function applyRuleParams() {
	if (rulePreset.value === 'weeks' || rulePreset.value === 'months' || rulePreset.value === 'monthDay') {
		applyRule(buildPresetRule(rulePreset.value, presetParams()))
	}
}

function applyRule(rule: string) {
	if (!task.value) return
	task.value.repeat_rule = rule
	if (rule !== '') {
		// Mutual exclusion (design 7.2): the rule supersedes the legacy interval,
		// and the server rejects monthly mode combined with a rule, so fall back
		// to the default mode rather than sending a combination that 400s.
		task.value.repeat_after = 0
		Object.assign(repeatAfter, {amount: 0, type: ''})
		if (task.value.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_MONTH) {
			task.value.repeat_mode = TASK_REPEAT_MODES.REPEAT_MODE_DEFAULT
		}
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
	// Light client-side shape check only; the server's validation is the truth and
	// its error messages surface through the mutation error handling.
	if (quickRuleCheck(raw) !== null) {
		ruleError.value = t('task.repeat.ruleShapeError')
		return
	}
	ruleError.value = ''
	applyRule(stripRulePrefix(raw))
}

function onModeChange() {
	if ((task.value?.repeat_rule ?? '') !== '') {
		// Default and From-current-date stay meaningful with a rule (they choose the
		// anchor); Monthly is disabled while a rule is set, so any change here is a
		// valid anchor switch and can be sent as-is.
		emit('update:modelValue', task.value)
		return
	}
	updateData()
}

function updateData() {
	if (!task.value) return

	const clearedRule = (task.value.repeat_rule ?? '') !== ''

	if (task.value.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_DEFAULT && repeatAfter.amount < 0) {
		error({message: t('task.repeat.invalidAmount')})
		return
	}

	if (clearedRule) {
		// Touching the legacy controls clears any rule (design 7.2 mutual exclusion).
		// The clear must reach the server even when the legacy side stays empty.
		task.value.repeat_rule = ''
		rulePreset.value = 'none'
		ruleAdvancedInput.value = ''
		ruleError.value = ''
		task.value.repeat_after = repeatAfterToSeconds(repeatAfter as IRepeatAfter)
		emit('update:modelValue', task.value)
		return
	}

	if (
		(task.value.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_DEFAULT && repeatAfter.amount === 0) ||
		(task.value.repeat_mode === TASK_REPEAT_MODES.REPEAT_MODE_FROM_CURRENT_DATE && repeatAfter.amount === 0)
	) {
		return
	}

	task.value.repeat_after = repeatAfterToSeconds(repeatAfter as IRepeatAfter)
	emit('update:modelValue', task.value)
}

function setRepeatAfter(amount: number, type: IRepeatAfter['type']) {
	Object.assign(repeatAfter, { amount, type})
	updateData()
}
</script>

<style lang="scss" scoped>
p {
	padding-block-start: 6px;
}

.input {
	min-inline-size: 2rem;
}

.button-group {
	display: flex;
	justify-content: center;

	:deep(.button:not(:last-child)) {
		border-start-end-radius: 0;
		border-end-end-radius: 0;
	}

	:deep(.button:not(:first-child)) {
		border-start-start-radius: 0;
		border-end-start-radius: 0;
	}
}
</style>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import type { ScheduledTestPlan } from '@/types'
import type { AccountQualityAction, AccountQualityHold, AccountQualityRun } from '@/types/accountQuality'

const props = defineProps<{ plan: ScheduledTestPlan }>()
const emit = defineEmits<{ changed: [] }>()
const { t, te } = useI18n()
const api = adminAPI.scheduledTests
const historyLimit = 50

type Operation = 'run' | 'release'
interface History {
  runs: AccountQualityRun[]
  actions: AccountQualityAction[]
  holds: AccountQualityHold[]
}
const history = shallowRef<History | null>(null)
const loading = ref(false)
const loadFailed = ref(false)
const confirmation = ref<Operation | null>(null)
const mutation = ref<Operation | null>(null)
const operationError = ref('')
const success = ref('')
const busy = computed(() => loading.value || mutation.value !== null)
const canRun = computed(() => !!props.plan.quality && props.plan.enabled)
const isBpsPlan = computed(() => props.plan.quality?.action === 'enable_bps')
const canRelease = computed(() => !!history.value && (
  isBpsPlan.value || history.value.holds.length > 0 || history.value.runs.some(run => run.verdict === 'running' && !run.finished_at)
))
let generation = 0

async function load(token: number) {
  const id = props.plan.id
  loading.value = true
  loadFailed.value = false
  try {
    const [runs, actions, holds] = await Promise.all([
      api.listQualityRuns(id, historyLimit), api.listQualityActions(id, historyLimit), api.listQualityHolds(id),
    ])
    if (token === generation) history.value = { runs, actions, holds }
  } catch {
    if (token === generation) {
      history.value = null
      loadFailed.value = true
    }
  } finally {
    if (token === generation) loading.value = false
  }
}

watch(() => props.plan, () => {
  history.value = null
  confirmation.value = null
  mutation.value = null
  operationError.value = ''
  success.value = ''
  void load(++generation)
}, { immediate: true, deep: true, flush: 'sync' })
onBeforeUnmount(() => { generation++ })

function refresh() {
  if (busy.value || confirmation.value) return
  operationError.value = ''
  success.value = ''
  void load(generation)
}

function allowed(op: Operation) {
  return !busy.value && history.value !== null && (op === 'run' ? canRun.value : canRelease.value)
}

function ask(op: Operation) {
  if (!confirmation.value && allowed(op)) confirmation.value = op
}

function safeError(error: unknown, op: Operation) {
  if (error && typeof error === 'object' && 'reason' in error) {
    if (error.reason === 'QUALITY_BUSY') return 'busyError'
    if (error.reason === 'QUALITY_CONFLICT') return 'conflictError'
  }
  return op === 'run' ? 'runError' : 'releaseError'
}

async function confirm() {
  const op = confirmation.value
  confirmation.value = null
  if (!op || !allowed(op)) return
  const token = generation
  const id = props.plan.id
  mutation.value = op
  operationError.value = ''
  success.value = ''
  try {
    if (op === 'run') await api.runQualityNow(id)
    else await api.releaseQuality(id)
    if (token !== generation) return
    success.value = op === 'run' ? 'ran' : 'released'
    if (op === 'release') emit('changed')
  } catch (error) {
    if (token !== generation) return
    operationError.value = safeError(error, op)
  } finally {
    // A timed-out mutation may have committed. Read back all three records before enabling either action.
    if (token === generation) {
      mutation.value = null
      await load(token)
    }
  }
}

// Keep wire values visible for unknown operations without treating server text as an i18n key.
function label(group: 'verdicts' | 'operations' | 'endings' | 'reasons', value: string) {
  if (/^[a-z_]+$/.test(value) && te(`admin.qualityHistory.${group}.${value}`)) return t(`admin.qualityHistory.${group}.${value}`)
  return value || t('admin.qualityHistory.missing')
}
function source(value: string) {
  return value === 'manual' || value === 'scheduled' ? t(`admin.qualityHistory.${value}`) : value || t('admin.qualityHistory.missing')
}
</script>

<template>
  <section class="quality-history min-w-0 space-y-4 text-sm text-gray-800 dark:text-gray-200" :aria-label="t('admin.qualityHistory.title')">
    <header class="flex flex-wrap items-start justify-between gap-2">
      <div>
        <h4 class="font-semibold">{{ t('admin.qualityHistory.title') }}</h4>
        <p>{{ t('admin.qualityHistory.owner', { plan: plan.id, account: plan.account_id }) }}</p>
      </div>
      <button type="button" class="btn btn-secondary" :disabled="busy || !!confirmation" @click="refresh">{{ t('admin.qualityHistory.refresh') }}</button>
    </header>

    <section v-if="plan.quality">
      <h5>{{ t('admin.qualityHistory.savedRule') }}</h5>
      <dl class="facts">
        <div><dt>{{ t('admin.qualityHistory.rule.action') }}</dt><dd>{{ t(`admin.qualityHistory.rule.${plan.quality.action}`) }}</dd></div>
        <div><dt>{{ t('admin.qualityHistory.requested') }}</dt><dd>{{ plan.model_id }}</dd></div>
        <div v-if="plan.quality.selected_models?.length"><dt>{{ t('admin.qualityHistory.rule.models') }}</dt><dd>{{ plan.quality.selected_models.join(', ') }}</dd></div>
        <div v-if="plan.quality.group_ids?.length"><dt>{{ t('admin.qualityHistory.rule.groups') }}</dt><dd>{{ plan.quality.group_ids.join(', ') }}</dd></div>
        <div><dt>{{ t('admin.qualityHistory.rule.failures') }}</dt><dd>{{ plan.quality.failure_threshold }}</dd></div>
        <div><dt>{{ t('admin.qualityHistory.rule.autoRestore') }}</dt><dd>{{ t(plan.quality.auto_restore ? 'admin.qualityHistory.yes' : 'admin.qualityHistory.no') }}</dd></div>
        <div><dt>{{ t('admin.qualityHistory.rule.passes') }}</dt><dd>{{ plan.quality.pass_threshold }}</dd></div>
      </dl>
      <button type="button" class="btn btn-secondary mt-2" :disabled="!allowed('run') || !!confirmation" @click="ask('run')">{{ t('admin.qualityHistory.run') }}</button>
      <p v-if="!plan.enabled">{{ t('admin.qualityHistory.disabled') }}</p>
    </section>

    <p role="status" class="empty:hidden">{{ mutation ? t(mutation === 'run' ? 'admin.qualityHistory.running' : 'admin.qualityHistory.releasing') : loading ? t('admin.qualityHistory.loading') : success ? t(`admin.qualityHistory.${success}`) : '' }}</p>
    <p v-if="operationError" role="alert">{{ t(`admin.qualityHistory.${operationError}`) }}</p>
    <p v-if="loadFailed" role="alert">{{ t('admin.qualityHistory.loadError') }}</p>

    <template v-if="history">
      <section>
        <h5>{{ t('admin.qualityHistory.holds') }}</h5>
        <p v-if="!history.holds.length">{{ t('admin.qualityHistory.noHolds') }}</p>
        <ul v-else class="divide-y divide-gray-200 dark:divide-dark-600">
          <li v-for="hold in history.holds" :key="`${hold.kind}:${hold.target}`" class="py-2">
            <strong>{{ hold.kind }} · {{ hold.target }}</strong>
            <p>{{ t('admin.qualityHistory.runId') }} #{{ hold.run_id }} · {{ t('admin.qualityHistory.planEpoch') }} {{ hold.plan_epoch }} · {{ t('admin.qualityHistory.accountEpoch') }} {{ hold.account_epoch }}</p>
            <p v-if="hold.conflict_reason" class="mt-1">{{ t('admin.qualityHistory.operations.restore_conflict') }} · {{ label('reasons', hold.conflict_reason) }}</p>
          </li>
        </ul>
        <button v-if="canRelease" type="button" class="btn btn-secondary mt-2" :disabled="busy || !!confirmation" @click="ask('release')">{{ t(isBpsPlan ? 'admin.qualityHistory.resetBps' : 'admin.qualityHistory.release') }}</button>
      </section>

      <section>
        <h5>{{ t('admin.qualityHistory.runs') }}</h5>
        <p v-if="!history.runs.length">{{ t('admin.qualityHistory.noRuns') }}</p>
        <details v-for="run in history.runs" :key="run.id" class="entry">
          <summary>
            <strong>{{ t('admin.qualityHistory.runId') }} #{{ run.id }} · {{ label('verdicts', run.verdict) }}</strong>
            · {{ source(run.source) }} · <time :datetime="run.started_at">{{ run.started_at }}</time>
            <span v-if="run.terminal_reason"> · {{ label('endings', run.terminal_reason) }}</span>
            <span v-if="plan.quality_epoch != null && run.plan_epoch < plan.quality_epoch"> · {{ t('admin.qualityHistory.earlier') }}</span>
          </summary>
          <dl class="facts">
            <div><dt>{{ t('admin.qualityHistory.started') }}</dt><dd><time :datetime="run.started_at">{{ run.started_at }}</time></dd></div>
            <div><dt>{{ t('admin.qualityHistory.finished') }}</dt><dd><time v-if="run.finished_at" :datetime="run.finished_at">{{ run.finished_at }}</time><template v-else>{{ t('admin.qualityHistory.pending') }}</template></dd></div>
            <div><dt>{{ t('admin.qualityHistory.requested') }}</dt><dd>{{ run.requested_model }}</dd></div>
            <div><dt>{{ t('admin.qualityHistory.resolved') }}</dt><dd>{{ run.resolved_model || t('admin.qualityHistory.missing') }}</dd></div>
            <div><dt>{{ t('admin.qualityHistory.path') }}</dt><dd>{{ run.path || t('admin.qualityHistory.missing') }}</dd></div>
            <div><dt>{{ t('admin.qualityHistory.rule.version') }}</dt><dd>{{ run.quiz_version }}</dd></div>
            <div><dt>{{ t('admin.qualityHistory.planEpoch') }}</dt><dd>{{ run.plan_epoch }}</dd></div>
            <div><dt>{{ t('admin.qualityHistory.accountEpoch') }}</dt><dd>{{ run.account_epoch }}</dd></div>
          </dl>
          <p v-if="!run.questions?.length" class="py-2">{{ t('admin.qualityHistory.noQuestions') }}</p>
          <section v-for="question in run.questions" :key="question.id" class="my-3 border-t border-gray-200 pt-2 dark:border-dark-600">
            <h6 class="font-semibold">{{ t('admin.qualityHistory.question', { id: question.id }) }} · {{ label('verdicts', question.verdict) }}</h6>
            <dl class="facts">
              <div class="full"><dt>{{ t('admin.qualityHistory.prompt') }}</dt><dd class="whitespace-pre-wrap" dir="auto">{{ question.prompt || t('admin.qualityHistory.missing') }}</dd></div>
              <div class="full"><dt>{{ t('admin.qualityHistory.output') }}</dt><dd class="whitespace-pre-wrap font-mono" dir="auto">{{ question.output || t('admin.qualityHistory.missing') }}</dd></div>
              <div><dt>{{ t('admin.qualityHistory.parsed') }}</dt><dd class="whitespace-pre-wrap">{{ question.parsed || t('admin.qualityHistory.missing') }}</dd></div>
              <div><dt>{{ t('admin.qualityHistory.reason') }}</dt><dd>{{ question.reason || t('admin.qualityHistory.missing') }}</dd></div>
              <div><dt>{{ t('admin.qualityHistory.http') }}</dt><dd>{{ question.http_status || t('admin.qualityHistory.missing') }}</dd></div>
              <div><dt>{{ t('admin.qualityHistory.truncated') }}</dt><dd>{{ t(question.truncated ? 'admin.qualityHistory.yes' : 'admin.qualityHistory.no') }}</dd></div>
            </dl>
          </section>
        </details>
      </section>

      <section>
        <h5>{{ t('admin.qualityHistory.actions') }}</h5>
        <p v-if="!history.actions.length">{{ t('admin.qualityHistory.noActions') }}</p>
        <details v-for="action in history.actions" :key="action.id" class="entry">
          <summary>
            <strong>{{ label('operations', action.operation) }}</strong> · {{ action.kind }} · {{ action.target }}
            · <time :datetime="action.created_at">{{ action.created_at }}</time>
          </summary>
          <dl class="facts">
            <div><dt>{{ t('admin.qualityHistory.actionId') }}</dt><dd>#{{ action.id }}</dd></div>
            <div><dt>{{ t('admin.qualityHistory.actor') }}</dt><dd>{{ action.actor_id ? `#${action.actor_id}` : t('admin.qualityHistory.system') }}</dd></div>
            <div v-if="action.source"><dt>{{ t('admin.qualityHistory.source') }}</dt><dd>{{ action.source }}</dd></div>
            <div><dt>{{ t('admin.qualityHistory.runId') }}</dt><dd>{{ action.run_id ? `#${action.run_id}` : t('admin.qualityHistory.missing') }}</dd></div>
            <div><dt>{{ t('admin.qualityHistory.reason') }}</dt><dd>{{ label('reasons', action.reason) }}</dd></div>
            <div v-if="action.conflict_fields?.length"><dt>{{ t('admin.qualityHistory.fields') }}</dt><dd>{{ action.conflict_fields.join(', ') }}</dd></div>
          </dl>
        </details>
      </section>
    </template>
    <ConfirmDialog
      :show="confirmation !== null"
      :title="t(confirmation === 'run' ? 'admin.qualityHistory.confirmRun' : isBpsPlan ? 'admin.qualityHistory.resetBps' : 'admin.qualityHistory.confirmRelease')"
      :message="confirmation === 'run' ? t('admin.qualityHistory.runCost', { model: plan.model_id, account: plan.account_id, quiz: plan.quality?.quiz_version }) : t(isBpsPlan ? 'admin.qualityHistory.resetBpsEffect' : 'admin.qualityHistory.releaseEffect', { plan: plan.id, account: plan.account_id })"
      :confirm-text="t(confirmation === 'run' ? 'admin.qualityHistory.run' : isBpsPlan ? 'admin.qualityHistory.resetBps' : 'admin.qualityHistory.release')"
      :cancel-text="t('admin.qualityHistory.cancel')"
      :danger="confirmation === 'release'"
      @cancel="confirmation = null"
      @confirm="confirm"
    />
  </section>
</template>

<style scoped>
.quality-history { overflow-wrap: anywhere; }
h5 { @apply mb-1 font-semibold; }
.facts { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr)); gap: .5rem 1rem; }
.full { grid-column: 1 / -1; }
dt { @apply text-xs text-gray-600 dark:text-gray-400; }
.entry { @apply border-t border-gray-200 dark:border-dark-600; }
summary { @apply cursor-pointer py-3; }
button, summary { min-height: 2.75rem; }
button:focus-visible, summary:focus-visible { outline: 2px solid currentColor; outline-offset: 2px; }
</style>

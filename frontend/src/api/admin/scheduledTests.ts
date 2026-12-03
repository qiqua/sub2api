/**
 * Admin Scheduled Tests API endpoints
 * Handles scheduled test plan management for account connectivity monitoring
 */

import { apiClient } from '../client'
import type { AccountQualityRun, AccountQualityAction, AccountQualityHold } from '@/types/accountQuality'
import type {
  ScheduledTestPlan,
  ScheduledTestResult,
  CreateScheduledTestPlanRequest,
  UpdateScheduledTestPlanRequest
} from '@/types'

/**
 * List all scheduled test plans for an account
 * @param accountId - Account ID
 * @returns List of scheduled test plans
 */
export async function listByAccount(accountId: number): Promise<ScheduledTestPlan[]> {
  const { data } = await apiClient.get<ScheduledTestPlan[]>(
    `/admin/accounts/${accountId}/scheduled-test-plans`
  )
  return data ?? []
}

/**
 * Create a new scheduled test plan
 * @param req - Plan creation request
 * @returns Created plan
 */
export async function create(req: CreateScheduledTestPlanRequest): Promise<ScheduledTestPlan> {
  const { data } = await apiClient.post<ScheduledTestPlan>(
    '/admin/scheduled-test-plans',
    req
  )
  return data
}

/**
 * Update an existing scheduled test plan
 * @param id - Plan ID
 * @param req - Fields to update
 * @returns Updated plan
 */
export async function update(id: number, req: UpdateScheduledTestPlanRequest): Promise<ScheduledTestPlan> {
  const { data } = await apiClient.put<ScheduledTestPlan>(
    `/admin/scheduled-test-plans/${id}`,
    req
  )
  return data
}

/**
 * Delete a scheduled test plan
 * @param id - Plan ID
 */
export async function deletePlan(id: number): Promise<void> {
  await apiClient.delete(`/admin/scheduled-test-plans/${id}`)
}

/**
 * List test results for a plan
 * @param planId - Plan ID
 * @param limit - Optional max number of results to return
 * @returns List of test results
 */
export async function listResults(planId: number, limit?: number): Promise<ScheduledTestResult[]> {
  const { data } = await apiClient.get<ScheduledTestResult[]>(
    `/admin/scheduled-test-plans/${planId}/results`,
    {
      params: limit ? { limit } : undefined
    }
  )
  return data ?? []
}

export async function runQualityNow(id: number): Promise<AccountQualityRun> {
  const { data } = await apiClient.post<AccountQualityRun>(`/admin/scheduled-test-plans/${id}/quality-run`, undefined, { timeout: 120_000 })
  return data
}

export async function listQualityRuns(id: number, limit = 20): Promise<AccountQualityRun[]> {
  const { data } = await apiClient.get<AccountQualityRun[]>(`/admin/scheduled-test-plans/${id}/quality-runs`, { params: { limit } })
  return data ?? []
}

export async function listQualityActions(id: number, limit = 20): Promise<AccountQualityAction[]> {
  const { data } = await apiClient.get<AccountQualityAction[]>(`/admin/scheduled-test-plans/${id}/quality-actions`, { params: { limit } })
  return data ?? []
}

export async function listQualityHolds(id: number): Promise<AccountQualityHold[]> {
  const { data } = await apiClient.get<AccountQualityHold[]>(`/admin/scheduled-test-plans/${id}/quality-holds`)
  return data ?? []
}

export async function releaseQuality(id: number): Promise<void> {
  await apiClient.post(`/admin/scheduled-test-plans/${id}/quality-release`)
}

export const scheduledTestsAPI = {
  listByAccount,
  create,
  update,
  delete: deletePlan,
  listResults,
  runQualityNow,
  listQualityRuns,
  listQualityActions,
  listQualityHolds,
  releaseQuality
}

export default scheduledTestsAPI

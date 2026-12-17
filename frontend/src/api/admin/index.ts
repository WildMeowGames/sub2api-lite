/**
 * Admin API barrel export
 * Centralized exports for all admin API modules
 */

import dashboardAPI from './dashboard'
import accountsAPI from './accounts'
import settingsAPI from './settings'
import systemAPI from './system'
import geminiAPI from './gemini'
import antigravityAPI from './antigravity'
import grokAPI from './grok'
import cnProvidersAPI from './cnProviders'
import opsAPI from './ops'
import errorPassthroughAPI from './errorPassthrough'
import scheduledTestsAPI from './scheduledTests'
import tlsFingerprintProfileAPI from './tlsFingerprintProfile'
import riskControlAPI from './riskControl'

/**
 * Unified admin API object for convenient access
 */
export const adminAPI = {
  dashboard: dashboardAPI,
  accounts: accountsAPI,
  settings: settingsAPI,
  system: systemAPI,
  gemini: geminiAPI,
  antigravity: antigravityAPI,
  grok: grokAPI,
  cnProviders: cnProvidersAPI,
  ops: opsAPI,
  errorPassthrough: errorPassthroughAPI,
  scheduledTests: scheduledTestsAPI,
  tlsFingerprintProfiles: tlsFingerprintProfileAPI,
  riskControl: riskControlAPI,
}

export {
  dashboardAPI,
  accountsAPI,
  settingsAPI,
  systemAPI,
  geminiAPI,
  antigravityAPI,
  grokAPI,
  cnProvidersAPI,
  opsAPI,
  errorPassthroughAPI,
  scheduledTestsAPI,
  tlsFingerprintProfileAPI,
  riskControlAPI,
}

export default adminAPI

// Re-export types used by components
export type { ErrorPassthroughRule, CreateRuleRequest, UpdateRuleRequest } from './errorPassthrough'
export type { TLSFingerprintProfile, CreateProfileRequest, UpdateProfileRequest } from './tlsFingerprintProfile'
export type { ContentModerationConfig, ContentModerationLog, ModerationMode } from './riskControl'

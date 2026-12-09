// @arcade/uicheck：版面的機器檢查（README）。
export { LIMITS, NOTICE_SELECTOR, NOTICE_TEXT, VIEWPORTS } from './limits';
export type { Limits, Viewport } from './limits';
export { evaluate, RULE_IDS } from './rules';
export type { Box, NoticeBox, Rect, RuleId, Snapshot, TextBox, Violation } from './rules';
export {
  INTERACTIVE_SELECTOR,
  checkUi,
  expectUiClean,
  formatViolations,
  viewportOptions,
} from './uicheck';
export type { CheckOptions, CheckResult, IgnoreRule } from './uicheck';

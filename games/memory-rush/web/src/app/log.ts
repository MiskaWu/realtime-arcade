// 唯一允許碰 console 的地方（frontend §2）。
/* eslint-disable no-console -- 這是專案唯一的日誌出口，其他檔案禁用 console */
export const log = {
  info(msg: string, ...rest: unknown[]): void {
    console.info(`[mr] ${msg}`, ...rest);
  },
  warn(msg: string, ...rest: unknown[]): void {
    console.warn(`[mr] ${msg}`, ...rest);
  },
  error(msg: string, ...rest: unknown[]): void {
    console.error(`[mr] ${msg}`, ...rest);
  },
};
/* eslint-enable no-console -- 範圍結束 */

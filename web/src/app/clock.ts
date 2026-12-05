// 唯一的時間來源（frontend §5）：performance.now() 的包裝。其他層一律由參數拿到時間。
export interface TimeSource {
  now(): number;
}

export const realClock: TimeSource = {
  now: () => performance.now(),
};

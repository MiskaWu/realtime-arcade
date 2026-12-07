// games/memory-rush/docs/art-direction.md §2 色票（PixiJS 用數值）。DOM 那一份在 ui/styles.css 的 CSS 變數。
export const C = {
  solder: 0x0f3b3f,
  solderDark: 0x082427,
  copper: 0xc8763a,
  gold: 0xf2c14e,
  silk: 0xe9ede4,
  up: 0xff4b55,
  down: 0x2fc98b,
  refurb: 0xb57bff,
  chip: 0x14191c,
  bossBody: 0x3a3f44,
  fan: 0x23272b,
  moduleBody: 0x1f5f57,
  smoke: 0x9aa3a0,
} as const;

/** 四個座位的識別色（art-direction §2）。 */
const SEAT_COLORS: readonly number[] = [0x4fc3f7, 0xf2c14e, 0xff8a65, 0xaed581];

export function seatColor(seat: number): number {
  return SEAT_COLORS[seat] ?? C.silk;
}

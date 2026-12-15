// 減少動態（art-direction §6、§7）：手機設定減少動態時，動畫與轉場全部關掉，偽元素也算。
import { expect, it } from 'vitest';
import css from './styles.css?raw';

it('減少動態時連 ::before、::after 的動畫也關掉（大獎的內圈燈管畫在 .mach::before）', () => {
  const at = css.indexOf('@media (prefers-reduced-motion: reduce) {');
  expect(at, 'styles.css 要有減少動態的區塊').toBeGreaterThanOrEqual(0);
  const body = css.slice(at, css.indexOf('\n}', at));
  expect(body).toMatch(
    /\n {2}\*,\n {2}\*::before,\n {2}\*::after \{\n {4}transition: none !important;\n {4}animation: none !important;\n {2}\}/,
  );
  // 偽元素上確實有動畫：哪天拿掉了，這條會提醒回頭看上面那條還需不需要
  expect(css).toMatch(/::before \{\n {2}animation: tube /);
});

it('直拿時接管主鍵的款式從閒置就替「略過全部」留位置，播放中轉輪不移動（L-1601：鎖定重轉一開始轉輪往上跳 55 px）', () => {
  const at = css.lastIndexOf('@container (orientation: portrait) {');
  const body = css.slice(at);
  // 「略過全部」本身是 margin-top: var(--gp)、height: var(--tap)；藏起來時補一塊同高的空位
  expect(css).toMatch(
    /\n\.skip \{\n {2}width: 100%;\n {2}height: var\(--tap\);\n {2}margin-top: var\(--gp\);/,
  );
  expect(body).toMatch(
    /\n {2}\.g\[data-takeover\] \.bet:has\(> \.skip\[hidden\]\)::after \{\n {4}content: '';\n {4}flex: none;\n {4}height: calc\(var\(--tap\) \+ var\(--gp\)\);\n {2}\}/,
  );
});

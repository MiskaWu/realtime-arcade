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

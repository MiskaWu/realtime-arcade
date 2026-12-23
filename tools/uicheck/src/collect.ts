// 頁面內的收集器：量出元件外框、中心點命中、文字字級與聲明，交給 rules.ts 判斷。
// collectMain 會被 Playwright 轉成字串送進頁面執行，所以必須自給自足：不能引用這個模組裡的其他東西。
import type { Box, NoticeBox, Rect, RuleId, Snapshot, TextBox } from './rules';

export interface CollectIgnore {
  readonly selector: string;
  readonly rules: readonly RuleId[];
}

export interface CollectInput {
  /** 一定算可互動的元素。 */
  readonly interactive: string;
  /** 額外要收的元件（空字串表示沒有）。 */
  readonly include: string;
  /** 整塊不檢查的區域，子孫一律不收（空字串表示沒有）。 */
  readonly exclude: string;
  /** 底層畫面（遊戲場的 canvas 等），其他元件本來就疊在上面，不算重疊。 */
  readonly surfaces: string;
  readonly ignore: readonly CollectIgnore[];
  readonly noticeSelector: string;
  readonly noticeText: string;
}

export function collectMain(input: CollectInput): Snapshot {
  const vw = document.documentElement.clientWidth;
  const vh = document.documentElement.clientHeight;
  const norm = (s: string | null): string => (s ?? '').replace(/\s+/g, '');
  const toRect = (r: DOMRect): Rect => ({ x: r.x, y: r.y, w: r.width, h: r.height });
  const excluded = (el: Element): boolean =>
    input.exclude !== '' && el.closest(input.exclude) !== null;
  // 1×1 以下當成看不見：只給讀屏軟體的隱藏文字（sr-only）常用這種寫法。
  const visible = (el: Element): boolean => {
    const r = el.getBoundingClientRect();
    return (
      r.width > 1 &&
      r.height > 1 &&
      el.checkVisibility({ opacityProperty: true, visibilityProperty: true })
    );
  };
  const describe = (el: Element): string => {
    let s = el.tagName.toLowerCase();
    const tid = el.getAttribute('data-testid');
    if (tid !== null) s += `[data-testid=${tid}]`;
    else if (el.id !== '') s += `#${el.id}`;
    else if (el.classList.length > 0) s += `.${Array.from(el.classList).slice(0, 2).join('.')}`;
    const name = (el.getAttribute('aria-label') ?? el.textContent).replace(/\s+/g, ' ').trim();
    if (name !== '') s += `「${name.length > 24 ? `${name.slice(0, 24)}…` : name}」`;
    return s;
  };
  // 外框與版面尺寸的比例就是累積的縮放（transform、scale）；差不到 1 px 的當成沒縮放（版面尺寸取整數）。
  const scaleOf = (el: Element, r: DOMRect): number => {
    if (!(el instanceof HTMLElement) || el.offsetWidth === 0 || el.offsetHeight === 0) return 1;
    if (Math.abs(r.width - el.offsetWidth) <= 1 && Math.abs(r.height - el.offsetHeight) <= 1)
      return 1;
    return Math.min(r.width / el.offsetWidth, r.height / el.offsetHeight);
  };
  const fontOf = (el: Element): number =>
    parseFloat(getComputedStyle(el).fontSize) * scaleOf(el, el.getBoundingClientRect());
  // 中心點命中：暫時把這個元素設成可被點到，看最上層是不是它自己（或它的子孫、或指向它的 label）。
  const hitOf = (el: Element, r: DOMRect): string => {
    const cx = r.x + r.width / 2;
    const cy = r.y + r.height / 2;
    if (cx < 0 || cy < 0 || cx >= vw || cy >= vh) return 'self';
    const style = el instanceof HTMLElement || el instanceof SVGElement ? el.style : null;
    const prev = style?.getPropertyValue('pointer-events') ?? '';
    const prio = style?.getPropertyPriority('pointer-events') ?? '';
    style?.setProperty('pointer-events', 'auto', 'important');
    const top = document.elementFromPoint(cx, cy);
    if (prev === '') style?.removeProperty('pointer-events');
    else style?.setProperty('pointer-events', prev, prio);
    if (top === null || top === el || el.contains(top)) return 'self';
    if (top instanceof HTMLLabelElement && top.control === el) return 'self';
    return describe(top);
  };
  const ignoredRules = (el: Element): RuleId[] =>
    input.ignore.filter((i) => el.matches(i.selector)).flatMap((i) => i.rules);
  const fontIgnored = (el: Element): boolean =>
    input.ignore.some((i) => i.rules.includes('font-size') && el.closest(i.selector) !== null);

  // 元件：帶測試標記的、可互動的、呼叫端另外指定的。
  const selector = [input.interactive, '[data-testid]', input.include]
    .filter((s) => s !== '')
    .join(', ');
  // 對話框開著時，背後的畫面標成 inert 或 aria-hidden="true"：玩家點不到、也不該去點，算成被蓋住只是誤報（#122）。
  // 只略過元件；字級照常量（背後的字還看得到），聲明照常找。
  const inertOrHidden = (el: Element): boolean =>
    el.closest('[inert], [aria-hidden="true"]') !== null;
  const els = Array.from(document.querySelectorAll(selector)).filter(
    (el) => !excluded(el) && !inertOrHidden(el) && visible(el),
  );
  const interactive = (el: Element): boolean =>
    el.matches(input.interactive) || (input.include !== '' && el.matches(input.include));
  const boxes: Box[] = els.map((el, id) => {
    const r = el.getBoundingClientRect();
    const isInteractive = interactive(el);
    const ignore = ignoredRules(el);
    // 包著其他元件的是版面容器、底層畫面本來就被疊：這兩種的重疊不算（容器蓋住按鈕由命中檢查抓）。
    const container = els.some((o) => o !== el && el.contains(o));
    const surface = input.surfaces !== '' && el.matches(input.surfaces);
    if ((container || surface) && !ignore.includes('overlap')) ignore.push('overlap');
    return {
      id,
      label: describe(el),
      rect: toRect(r),
      interactive: isInteractive,
      ancestors: els.flatMap((o, j) => (o !== el && o.contains(el) ? [j] : [])),
      hit: isInteractive ? hitOf(el, r) : 'self',
      ignore,
    };
  });

  // 文字：每個帶字的元素量一次實際字級。
  const texts: TextBox[] = [];
  const seen = new Set<Element>();
  const skipTags = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE']);
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n = walker.nextNode(); n !== null; n = walker.nextNode()) {
    const el = n.parentElement;
    if (el === null || seen.has(el) || norm(n.textContent) === '') continue;
    seen.add(el);
    if (skipTags.has(el.tagName) || excluded(el) || fontIgnored(el) || !visible(el)) continue;
    texts.push({
      label: describe(el),
      fontPx: fontOf(el),
      rect: toRect(el.getBoundingClientRect()),
    });
  }

  // 聲明：先找測試標記，再找 aria-label，最後找含整句的最內層元素；有看得見的就用看得見的那個。
  const target = norm(input.noticeText);
  const candidates: Element[] = Array.from(document.querySelectorAll(input.noticeSelector));
  for (const el of document.body.querySelectorAll('[aria-label]')) {
    if (norm(el.getAttribute('aria-label')).includes(target)) candidates.push(el);
  }
  for (const el of document.body.querySelectorAll('*')) {
    if (skipTags.has(el.tagName) || !norm(el.textContent).includes(target)) continue;
    if (Array.from(el.children).some((c) => norm(c.textContent).includes(target))) continue;
    candidates.push(el);
  }
  const pick = candidates.find(visible) ?? candidates[0];
  let notice: NoticeBox | null = null;
  if (pick !== undefined) {
    const r = pick.getBoundingClientRect();
    // 字級取聲明裡最小的那段字；只有 aria-label 沒有字時用元素本身的字級。
    const sizes: number[] = [];
    const tw = document.createTreeWalker(pick, NodeFilter.SHOW_TEXT);
    for (let n = tw.nextNode(); n !== null; n = tw.nextNode()) {
      if (n.parentElement !== null && norm(n.textContent) !== '')
        sizes.push(fontOf(n.parentElement));
    }
    notice = {
      label: describe(pick),
      rect: toRect(r),
      visible: visible(pick),
      hit: hitOf(pick, r),
      fontPx: sizes.length > 0 ? Math.min(...sizes) : fontOf(pick),
    };
  }

  return { viewport: { width: vw, height: vh }, boxes, texts, notice };
}

// L6：收集頁面上的內容安全政策違規（#114 P-06），各款的冒煙腳本共用。強制（enforce）與只回報（report）兩種都收：
// 只回報的階段，這裡的 0 則就是「改成強制也不會擋到這一局」的證據。
// 用法：const reportCsp = await watchCsp(page)（開頁之前）；一局結束後（成功或失敗都要、在關掉頁面之前）await reportCsp()，
// 印出每一則「csp violation <處置> <指令> <被擋的來源> <檔案>:<行>」與一行「csp violations <則數>」（l6.sh 判讀）。
// 事件在頁面的 document 上（securitypolicyviolation，會冒泡），由 addInitScript 在每次載入頁面時先掛好，重新整理後照樣收；
// 經 exposeBinding 送回這支程式。綁定的名稱不像測試鉤子（各款腳本檢查 __*TEST*__），不影響「正式版前端」那一項。
export async function watchCsp(page) {
  const seen = [];
  await page.exposeBinding("__l6CspViolation", (_source, v) => {
    seen.push(String(v));
  });
  await page.addInitScript(() => {
    document.addEventListener(
      "securitypolicyviolation",
      (e) => {
        const where = `${e.sourceFile || "-"}:${e.lineNumber}`;
        window.__l6CspViolation(`${e.disposition} ${e.effectiveDirective} ${e.blockedURI || "-"} ${where}`);
      },
      true,
    );
  });
  return async () => {
    await page.waitForTimeout(500).catch(() => {}); // 最後一則可能還在送回來的路上
    for (const v of seen) console.log(`csp violation ${v}`);
    console.log(`csp violations ${seen.length}`);
  };
}

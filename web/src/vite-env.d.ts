/// <reference types="vite/client" />

// 建置期環境變數（Vite 以字面值取代，正式建置會把測試分支整段刪掉）。
interface ImportMetaEnv {
  /** "1" = 測試建置：掛上 window.__MR_TEST__ 與 ?gallery=1（frontend §11）。 */
  readonly VITE_TEST_HOOK?: string;
  /** 用戶端建置識別（Hello.client_build、錯誤回報）。 */
  readonly VITE_BUILD_ID?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}

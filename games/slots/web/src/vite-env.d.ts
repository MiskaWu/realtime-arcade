/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** L4 的測試建置（make verify-l4 以 VITE_TEST_HOOK=1 建置 dist-test）：讀網址的固定玩家種子。 */
  readonly VITE_TEST_HOOK?: string;
}

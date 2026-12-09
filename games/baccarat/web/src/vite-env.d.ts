/// <reference types="vite/client" />

// 建置期環境變數（Vite 以字面值取代）。
interface ImportMetaEnv {
  /** 用戶端建置識別（Hello.client_build）。 */
  readonly VITE_BUILD_ID?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}

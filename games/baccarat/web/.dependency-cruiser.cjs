// dependency-cruiser：前端分層規則（docs/frontend.md §1）。
/** @type {import('dependency-cruiser').IConfiguration} */
module.exports = {
  forbidden: [
    {
      name: 'ui-no-net',
      severity: 'error',
      comment: 'ui 只讀 state，不碰網路',
      from: { path: '^src/ui/' },
      to: { path: '^src/net/' },
    },
    {
      name: 'gen-only-in-net',
      severity: 'error',
      comment: 'proto 型別不得離開 net',
      from: { path: '^src/', pathNot: '^src/(net|gen)/' },
      to: { path: ['^src/gen/', '@bufbuild/protobuf'] },
    },
    {
      name: 'state-pure',
      severity: 'error',
      comment: 'state 是純邏輯',
      from: { path: '^src/state/' },
      to: { path: '^src/(net|ui|app|gen)/' },
    },
    {
      name: 'app-is-root',
      severity: 'error',
      comment: '只有 app 能組裝',
      from: { path: '^src/', pathNot: '^src/app/' },
      to: { path: '^src/app/' },
    },
    {
      name: 'no-escape-package',
      severity: 'error',
      comment:
        '不得以相對路徑跨出本套件；遊戲之間互不依賴（憲法第 13 條）。例外：本遊戲的 Go/TS 共用資料 ../shared/（驗算的發牌向量），關線碼對照測試讀本遊戲的 protocol.md（lessons L-802），演出參數對照測試讀本遊戲的 art-direction.md（§6.1），規則常數對照測試讀本遊戲的 rules.go 與 table/core.go，結果字的對照測試讀本遊戲部署後檢查的腳本（lessons L-825）',
      from: { path: '^src/' },
      to: {
        dependencyTypes: ['local'],
        path: '^\\.\\./',
        pathNot: [
          '^\\.\\./shared/',
          '^\\.\\./docs/spec/protocol\\.md$',
          '^\\.\\./docs/art-direction\\.md$',
          '^\\.\\./internal/sim/rules/rules\\.go$',
          '^\\.\\./internal/table/core\\.go$',
          '^(\\.\\./)+deploy/smoke/games/baccarat\\.mjs$',
        ],
      },
    },
    { name: 'no-circular', severity: 'error', from: {}, to: { circular: true } },
  ],
  options: {
    doNotFollow: { path: 'node_modules' },
    tsConfig: { fileName: 'tsconfig.json' },
    tsPreCompilationDeps: true,
  },
};

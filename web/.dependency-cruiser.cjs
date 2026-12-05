// dependency-cruiser 草案：前端分層規則（docs/frontend.md §1）。
/** @type {import('dependency-cruiser').IConfiguration} */
module.exports = {
  forbidden: [
    {
      name: 'view-no-net',
      severity: 'error',
      comment: 'view 只讀 state，不碰網路',
      from: { path: '^src/view/' },
      to: { path: '^src/net/' },
    },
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
      to: { path: ['^src/(net|view|ui|app|gen)/', 'pixi\\.js'] },
    },
    {
      name: 'app-is-root',
      severity: 'error',
      comment: '只有 app 能組裝',
      from: { path: '^src/', pathNot: '^src/app/' },
      to: { path: '^src/app/' },
    },
    { name: 'no-circular', severity: 'error', from: {}, to: { circular: true } },
  ],
  options: {
    doNotFollow: { path: 'node_modules' },
    tsConfig: { fileName: 'tsconfig.json' },
    tsPreCompilationDeps: true,
  },
};

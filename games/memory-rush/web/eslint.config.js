// ESLint flat config 草案。規則理由見 docs/frontend.md §2、docs/static-analysis.md §3。
// typescript-eslint 8.x 需要 TypeScript < 6.1 的 API：型別資訊由 @typescript/typescript6 提供（docs/references.md §2）。
// 未查證：typescript-eslint 指定替代 TypeScript 套件的方式（此處假設以套件別名 `typescript` → typescript6 安裝）。
import js from '@eslint/js';
import comments from '@eslint-community/eslint-plugin-eslint-comments/configs';
import tseslint from 'typescript-eslint';

const noEnum = { selector: 'TSEnumDeclaration', message: '不用 enum，改用 `as const` 物件。' };
// 全域的 no-restricted-syntax 清單。之後的區塊覆寫這條規則時會整份蓋掉，要用展開寫法帶上它。
const baseRestricted = [noEnum];

export default tseslint.config(
  {
    ignores: [
      'dist/**',
      'dist-test/**',
      'src/gen/**',
      'coverage/**',
      'playwright-report/**',
      'test-results/**',
    ],
  },

  js.configs.recommended,
  ...tseslint.configs.strictTypeChecked,
  ...tseslint.configs.stylisticTypeChecked,
  comments.recommended,

  {
    languageOptions: {
      parserOptions: {
        projectService: true,
        tsconfigRootDir: import.meta.dirname,
      },
    },
    rules: {
      '@typescript-eslint/switch-exhaustiveness-check': [
        'error',
        { considerDefaultExhaustiveForUnions: false, requireDefaultForNonUnion: true },
      ],
      '@typescript-eslint/no-floating-promises': 'error',
      '@typescript-eslint/no-misused-promises': 'error',
      '@typescript-eslint/consistent-type-imports': 'error',
      '@typescript-eslint/no-non-null-assertion': 'error',
      '@typescript-eslint/no-explicit-any': 'error',
      '@typescript-eslint/prefer-readonly': 'error',
      '@typescript-eslint/explicit-module-boundary-types': 'error',
      'no-restricted-syntax': ['error', ...baseRestricted],
      'no-console': 'error',
      eqeqeq: ['error', 'always'],
      '@eslint-community/eslint-comments/require-description': ['error', { ignore: [] }],
      '@eslint-community/eslint-comments/no-unlimited-disable': 'error',
    },
  },

  // state 層：純邏輯，不碰 DOM、時間、亂數（docs/frontend.md §1、§5）
  {
    files: ['src/state/**/*.ts'],
    rules: {
      'no-restricted-globals': [
        'error',
        'window',
        'document',
        'performance',
        'requestAnimationFrame',
        'setTimeout',
        'setInterval',
        'Date',
      ],
      'no-restricted-properties': [
        'error',
        { object: 'Math', property: 'random', message: '用 PRF（game-rules §6）。' },
        { object: 'Date', property: 'now', message: '時間由呼叫端以參數傳入。' },
      ],
      'no-restricted-imports': [
        'error',
        { patterns: ['pixi.js', '@bufbuild/*', '../net/*', '../view/*', '../ui/*', '../gen/*'] },
      ],
    },
  },

  // 只有 net 可以碰 proto（dependency-cruiser 另有同一條規則，雙重保險）
  {
    files: ['src/view/**/*.ts', 'src/ui/**/*.ts'],
    rules: {
      'no-restricted-imports': ['error', { patterns: ['@bufbuild/*', '../net/*', '../gen/*'] }],
    },
  },

  // 場景畫的數字要和特效同一條時間線（lessons L-907）：座位的籌碼、庫存不從鏡像的權威狀態讀
  // （那是最新收到的 tick，比畫面早），改讀 FrameInput 裡 game.ts 用 Mirror.chipsAt 算好的值。
  {
    files: ['src/view/**/*.ts'],
    ignores: ['src/view/**/*.test.ts'],
    rules: {
      'no-restricted-syntax': [
        'error',
        ...baseRestricted,
        {
          selector: 'MemberExpression[property.name=/^(chips|inventory|paidOut|wagered)$/]',
          message:
            '座位的籌碼與庫存讀 FrameInput.plateChips 這類畫面時刻的值（Mirror.chipsAt、inventoryAt）；鏡像的權威值比畫面早，數字會比特效先跳（lessons L-907）。',
        },
      ],
    },
  },

  // 測試檔放寬
  {
    files: ['**/*.test.ts', 'tests/**/*.ts', 'e2e/**/*.ts'],
    rules: {
      '@typescript-eslint/no-non-null-assertion': 'off',
      '@typescript-eslint/explicit-module-boundary-types': 'off',
    },
  },

  // L4 測試的時序寫進程式（lessons L-040）：籌碼與鏡像狀態只經 e2e/helpers.ts 的取樣函式讀；
  // 演出只經 runFx 播與讀；多頁同房用 joinTogether，全部就緒後才一起按開始。這幾條只擋下面寫出的語法形狀，
  // 擋不到的寫法列在 L-040 的「狀態」。一案一頁的參數化測試（for 或 forEach 裡各自 test）
  // 也會被 joinGame 那條擋下：那種情況用 eslint-disable-next-line 並寫明是單頁。disable 關掉的是整條
  // no-restricted-syntax（連同取樣與共用清單的各條），所以那一行只能放 joinGame 的呼叫。
  {
    files: ['e2e/**/*.spec.ts'],
    rules: {
      'no-restricted-syntax': [
        'error',
        ...baseRestricted,
        {
          selector: 'CallExpression[callee.property.name=/^(spendableChips|publicState)$/]',
          message:
            '用 e2e/helpers.ts 的 sample()／sampleAround() 在同一瞬間讀；分兩次 evaluate 讀再比較，會跟中間新到的 Frame 賽跑（lessons L-040）。',
        },
        {
          selector: 'CallExpression[callee.property.name=/^(demoFx|fxStats)$/]',
          message:
            '用 e2e/helpers.ts 的 runFx() 在頁面裡一次播完並讀；分成兩次 evaluate，CI 畫得慢時讀到之前金幣已經落袋、震動已經停了（lessons L-040）。',
        },
        {
          selector:
            ':matches(CallExpression[callee.property.name=/^(all|map|forEach)$/], ForStatement, ForOfStatement, ForInStatement, WhileStatement, DoWhileStatement) CallExpression[callee.name="joinGame"]',
          message:
            '多頁同房用 e2e/helpers.ts 的 joinTogether()：全部載入、填好名稱後才一起按開始；各頁各自 joinGame 會把載入時間算進 3 秒的湊人窗（lessons L-040）。',
        },
        {
          // 等固定時間再斷言頁面已經做完什麼，CI 機器忙時就會紅（lessons L-902）。spec 裡的固定等待只能經
          // helpers.ts 兩個寫明用意的函式；helpers.ts 本身不是 spec，不受這條限制。
          selector: 'CallExpression[callee.property.name="waitForTimeout"]',
          message:
            '不直接用固定等待（lessons L-902）：要等頁面上的事，用 waitForFunction／expect.poll 等那件事本身；「至少等這麼久再做下一個動作」用 e2e/helpers.ts 的 atLeast()；「之後什麼都沒發生」用 quietFor()，它先等頁面回報收尾才開始計時。',
        },
      ],
    },
  },

  // 設定檔本身不做型別檢查
  {
    files: ['*.config.js', '*.config.ts'],
    ...tseslint.configs.disableTypeChecked,
  },
  {
    files: ['*.cjs'],
    ...tseslint.configs.disableTypeChecked,
    languageOptions: {
      ...tseslint.configs.disableTypeChecked.languageOptions,
      sourceType: 'commonjs',
      globals: { module: 'writable', require: 'readonly' },
    },
  },
);

import { describe, expect, test } from 'vitest';
import type { ActiveSeed, SeedRecord } from '../shared/domain';
import { INITIAL } from '../state/game';
import type { Settled, State, Warning } from '../state/game';
import { flaggedText, freeLines, freeSummary, restartText, stopDialog } from './copy';

const REC: SeedRecord = {
  commit: 'c1',
  clientSeed: 'mine',
  version: 'v1',
  before: null,
  done: true,
};
const SERVER: ActiveSeed = { commit: 'c1', clientSeed: 'srv', version: 'v1', nextNonce: 4 };
const LINE_BET: Settled = {
  reason: 'settled',
  roundId: 'r1',
  why: 'lineBet',
  sent: 5,
  got: 10,
  charged: 100,
  won: 0,
};

function seedHalt(warning: Warning, over: Partial<State> = {}): State {
  return {
    ...INITIAL,
    phase: 'halted',
    halt: 'seed',
    warning,
    betUnits: 10,
    balance: 4900,
    ...over,
  };
}

function dialog(s: State) {
  const d = stopDialog(s);
  if (d === null) throw new Error('沒有對話框');
  return d;
}

describe('種子警示的對話框（game-rules §2.3 第 5 點）', () => {
  test('玩家種子不符：講實話（重新整理也會停在這裡、積分沒有變動），並列兩邊的玩家種子', () => {
    const d = dialog(seedHalt({ reason: 'clientSeed', server: SERVER }, { record: REC }));
    expect(d.title).toBe('種子核對失敗');
    expect(d.body).toContain('積分沒有變動');
    expect(d.body).toContain('還是對不上就會停在這裡');
    expect(d.body).not.toContain('這次'); // 不是按旋轉觸發的，沒有「這次」可以指
    expect(d.seeds).toEqual([
      ['承諾', 'c1'],
      ['這個瀏覽器送出的玩家種子', 'mine'],
      ['伺服器用的玩家種子', 'srv'],
    ]);
    expect(d.button).toBe('重新整理');
  });

  test('玩家種子不符、版本也不同：列出兩邊的版本；伺服器沒有種子期也照實寫', () => {
    const v = dialog(
      seedHalt(
        { reason: 'clientSeed', server: { ...SERVER, clientSeed: 'mine', version: 'v2' } },
        { record: REC },
      ),
    );
    expect(v.seeds).toContainEqual(['送出的版本', 'v1']);
    expect(v.seeds).toContainEqual(['伺服器的版本', 'v2']);
    const none = dialog(seedHalt({ reason: 'clientSeed', server: null }, { record: REC }));
    expect(none.seeds).toContainEqual(['伺服器用的玩家種子', '（伺服器沒有已啟用的種子）']);
  });

  test('已結算但線注對不上：有自己的標題，寫出總押注、實際扣的、贏分與目前餘額，不列種子', () => {
    const d = dialog(seedHalt(LINE_BET));
    expect(d.title).not.toBe('種子核對失敗');
    expect(d.body).toContain('不是你下注的總押注 50');
    expect(d.body).toContain('扣了總押注 100、贏得 0');
    expect(d.balance).toBe('目前餘額 4,900');
    expect(d.seeds).toEqual([]);
  });

  test('已結算但玩家種子對不上：列目前的承諾與玩家種子', () => {
    const d = dialog(seedHalt({ ...LINE_BET, why: 'clientSeed' }, { seed: SERVER }));
    expect(d.seeds).toEqual([
      ['目前的承諾', 'c1'],
      ['目前的玩家種子', 'srv'],
    ]);
  });

  test('種子期變了：列伺服器的承諾與玩家種子和目前餘額', () => {
    const d = dialog(seedHalt({ reason: 'epoch', server: { ...SERVER, commit: 'c2' } }));
    expect(d.seeds).toEqual([
      ['伺服器的承諾', 'c2'],
      ['伺服器用的玩家種子', 'srv'],
    ]);
    expect(d.balance).toBe('目前餘額 4,900');
  });

  test.each(['replaced', 'missing', 'rejected'] as const)(
    '%s：積分沒有變動，和其他沒有結算的警示同一種說法',
    (reason) => {
      expect(dialog(seedHalt({ reason })).body).toContain('積分沒有變動');
    },
  );

  test('其他停用沒有種子資訊；沒有停下就沒有對話框', () => {
    const d = dialog({ ...INITIAL, phase: 'halted', halt: 'replaced' });
    expect(d).toMatchObject({ title: '已在其他地方開啟', seeds: [], balance: '' });
    expect(stopDialog(INITIAL)).toBeNull();
  });
});

describe('上次暫停的局的提示', () => {
  test('線注對不上：用總押注寫出下注的、實際扣的與贏分，不寫局號', () => {
    expect(flaggedText(LINE_BET, 10)).toBe(
      '上一局你下注總押注 50，伺服器扣了總押注 100、贏得 0，餘額已照這個結果記帳',
    );
  });

  test('其他原因：說明無法核對，也寫出實際扣的與贏分', () => {
    expect(flaggedText({ ...LINE_BET, why: 'nonce', charged: 50, won: 20 }, 10)).toBe(
      '上一局的結果無法核對（結果沒有接著上一局的順序），伺服器扣了總押注 50、贏得 20，餘額已照這個結果記帳',
    );
  });

  test('積分用完時，提示和「可以領新的」兩句都看得到', () => {
    expect(restartText({ ...INITIAL, betUnits: 10 })).toBe('積分用完了，可以領新的 5,000');
    expect(restartText({ ...INITIAL, betUnits: 10, flagged: LINE_BET })).toBe(
      `${flaggedText(LINE_BET, 10)}。積分用完了，可以領新的 5,000`,
    );
  });
});

// 介面審查 B2、B4：免費遊戲播放中，大數字和它的標籤、說明列要講同一件事。
describe('免費遊戲播放中的贏分框（game-rules §12.4）', () => {
  // 一局：基本局贏 1,270（礦車 1,250 加一組 20），送 10 轉、贏分 × 3；第 2 轉停好時免費遊戲累計 300。
  // 第一個參數是畫面上那一轉，進度只算到停好的那一轉為止。
  const p = (free: number) => ({ spin: 0, of: 10, free, total: 1270 + free });

  // 介面審查（第二輪）：觸發那一刻最重要的消息用了最小的字，也沒寫是什麼觸發的。
  const cart = { name: '礦車', count: 3, amount: 1250 };
  test('觸發那一刻：大字是送幾轉，標籤寫什麼觸發與倍數，說明列寫基本局贏了什麼', () => {
    const l = freeLines(0, p(0), 3, false, cart);
    expect(l.label).toBe('礦車 3 個・免費遊戲贏分 ×\u00a03');
    expect(l.num).toBe('10 轉');
    expect(l.why).toBe('礦車贏 1,250・基本局 1,270');
    expect(freeLines(0, { ...p(0), total: 1250 }, 3, false, cart).why).toBe('礦車贏 1,250');
    expect(freeLines(0, p(0), 3, false, null)).toMatchObject({
      label: '免費遊戲贏分 ×\u00a03',
      why: '基本局贏分 1,270',
    });
  });

  test('播放中：大數字標成整局累計，倍數一直看得到，不拿「第幾轉」當它的標籤', () => {
    const l = freeLines(2, p(300), 3, false, cart);
    expect(l.label).toBe('累計贏分・免費遊戲贏分 ×\u00a03');
    expect(l.why).toBe('第 2／10 轉・免費遊戲 300');
    expect(l.num).toBe('1,570');
  });

  // 矮的橫向畫面一行只放得下「第 25／25 轉・免費遊戲 12,345」：轉動中先頂掉小計，大數字仍是累計。
  test('減少動態時轉輪不動：轉動中的那一轉要寫出來', () => {
    expect(freeLines(3, p(300), 3, true, cart).why).toBe('第 3／10 轉・轉動中');
  });

  test('結束：寫出基本局和免費遊戲各贏多少，加起來是大數字', () => {
    expect(freeSummary(p(3600))).toBe('基本局 1,270＋免費遊戲 3,600');
  });
});

// 玩家端驗算（game-rules §5.4）。共用向量 games/baccarat/shared/testdata/deal_vectors.json 由規格另寫一份的 Python 產生，
// Go 的 sim 也用同一份：瀏覽器重算的承諾、prf、發牌、補牌與派彩和伺服器逐位元相同。
import { describe, expect, it } from 'vitest';
import raw from '../../../shared/testdata/deal_vectors.json';
import { fmt } from '../shared/format';
import type { Area } from '../shared/rules';
import { cardName } from '../shared/rules';
import type { RoundRecord } from './verify';
import { commitOf, deal, fromHex, play, prf, returnOf, toHex, verifyRound } from './verify';

interface DealVector {
  seed: string;
  commit: string;
  prf: string[];
  cards: number[];
  used: number;
  player_drew: boolean;
  banker_drew: boolean;
  player_point: number;
  banker_point: number;
  outcome: 'player' | 'banker' | 'tie';
  returns: number[];
}

const data = raw as { stake: number; vectors: DealVector[] };
const OUTCOME: Readonly<Record<DealVector['outcome'], Area>> = {
  player: 'P',
  banker: 'B',
  tie: 'T',
};
const ORDER: readonly Area[] = ['P', 'B', 'T']; // 向量裡 returns 的順序

describe('共用向量', () => {
  it('有 64 組，押注 100', () => {
    expect(data.vectors).toHaveLength(64);
    expect(data.stake).toBe(100);
  });

  it.each(data.vectors.map((v, i) => [i, v] as const))('第 %i 組逐項相同', async (_, v) => {
    const seed = fromHex(v.seed);
    expect(toHex(await commitOf(seed))).toBe(v.commit);
    for (let i = 0; i < 6; i++) expect((await prf(seed, 1, BigInt(i))).toString()).toBe(v.prf[i]);
    const cards = await deal(seed);
    expect(cards).toEqual(v.cards);
    const hand = play(cards);
    expect(hand.player.length + hand.banker.length).toBe(v.used);
    expect(hand.player.length === 3).toBe(v.player_drew);
    expect(hand.banker.length === 3).toBe(v.banker_drew);
    expect(hand.playerPoint).toBe(v.player_point);
    expect(hand.bankerPoint).toBe(v.banker_point);
    expect(hand.winner).toBe(OUTCOME[v.outcome]);
    ORDER.forEach((area, k) => {
      expect(returnOf(area, data.stake, hand.winner)).toBe(v.returns[k]);
    });
  });
});

describe('派彩（game-rules §4）', () => {
  it.each([
    ['P', 'P', 2000],
    ['P', 'B', 0],
    ['P', 'T', 1000],
    ['B', 'B', 1950],
    ['B', 'P', 0],
    ['B', 'T', 1000],
    ['T', 'T', 9000],
    ['T', 'P', 0],
    ['T', 'B', 0],
  ] as const)('押 %s 1000、%s 勝拿回 %i', (area, winner, want) => {
    expect(returnOf(area, 1000, winner)).toBe(want);
  });
});

/** 照向量第 0 組做一局完整、正確的紀錄；各測試再改掉其中一項。 */
async function goodRecord(bets: RoundRecord['bets'] = []): Promise<RoundRecord> {
  const v = data.vectors[0];
  if (v === undefined) throw new Error('沒有向量');
  const cards = await deal(fromHex(v.seed));
  const hand = play(cards);
  const order = [0, 1, 2, 3, 4, 5].slice(0, hand.player.length + hand.banker.length);
  return {
    roundId: 't1-abc-7',
    commit: v.commit,
    commitEarly: true,
    dealt: {
      roundId: 't1-abc-7',
      cards: order.map((i) => ({
        card: cards[i] ?? 0,
        side: i === 0 || i === 2 || (i === 4 && hand.player.length === 3) ? 'P' : 'B',
        revealAtMs: 0,
      })),
      winner: hand.winner,
      playerPoints: hand.playerPoint,
      bankerPoints: hand.bankerPoint,
    },
    winner: hand.winner,
    seed: v.seed,
    voided: false,
    bets,
    returns:
      bets.length === 0
        ? null
        : bets.map((b) => ({
            betId: b.id,
            area: b.area,
            amount: b.amount,
            returned: returnOf(b.area, b.amount, hand.winner),
          })),
  };
}

const keys = (r: Awaited<ReturnType<typeof verifyRound>>): Record<string, boolean> =>
  Object.fromEntries(r.items.map((i) => [i.key, i.ok]));

describe('驗算一局（game-rules §5.4）', () => {
  it('正確的一局四項都過', async () => {
    const r = await verifyRound(
      await goodRecord([
        { id: 'a1', area: 'B', amount: 100 },
        { id: 'a2', area: 'T', amount: 20 },
      ]),
    );
    expect(keys(r)).toEqual({ commit: true, deal: true, outcome: true, settle: true });
    expect(r.ok).toBe(true);
  });

  it('沒押注：結算那項說明沒有注，不算失敗', async () => {
    const r = await verifyRound(await goodRecord());
    expect(r.ok).toBe(true);
    expect(r.items.find((i) => i.key === 'settle')?.summary).toContain('沒有押注');
  });

  it('種子對不上承諾：第一項失敗', async () => {
    const good = await goodRecord();
    const r = await verifyRound({ ...good, commit: '00'.repeat(32) });
    expect(keys(r)['commit']).toBe(false);
    expect(r.ok).toBe(false);
  });

  it('畫面上的牌被換了一張：第二項失敗，並指出是哪一邊的第幾張', async () => {
    const good = await goodRecord();
    if (good.dealt === null) throw new Error('沒有牌');
    // 翻牌順序是閒、莊、閒、莊：第 3 張是閒的第 2 張，第 4 張是莊的第 2 張。
    for (const [at, where] of [
      [2, '閒的第 2 張'],
      [3, '莊的第 2 張'],
    ] as const) {
      const cards = good.dealt.cards.map((c, i) =>
        i === at ? { ...c, card: (c.card + 1) % 416 } : c,
      );
      const r = await verifyRound({ ...good, dealt: { ...good.dealt, cards } });
      expect(keys(r)['deal']).toBe(false);
      expect(r.items.find((i) => i.key === 'deal')?.summary).toContain(where);
    }
  });

  it('公布的勝方不對：第三項失敗', async () => {
    const good = await goodRecord();
    const wrong: Area = good.winner === 'P' ? 'B' : 'P';
    const r = await verifyRound({ ...good, winner: wrong });
    expect(keys(r)['outcome']).toBe(false);
  });

  it('公布的點數不對：第三項失敗', async () => {
    const good = await goodRecord();
    if (good.dealt === null) throw new Error('沒有牌');
    const r = await verifyRound({
      ...good,
      dealt: { ...good.dealt, bankerPoints: (good.dealt.bankerPoints + 1) % 10 },
    });
    expect(keys(r)['outcome']).toBe(false);
  });

  it('派彩少給：第四項失敗，並指出哪一注', async () => {
    const good = await goodRecord([{ id: 'a1', area: 'B', amount: 100 }]);
    const returns = (good.returns ?? []).map((b) => ({ ...b, returned: b.returned - 1 }));
    const r = await verifyRound({ ...good, returns });
    expect(keys(r)['settle']).toBe(false);
    expect(r.items.find((i) => i.key === 'settle')?.summary).toContain('莊');
  });

  it('自己押進去的注沒出現在結算裡：第四項失敗', async () => {
    const good = await goodRecord([{ id: 'a1', area: 'B', amount: 100 }]);
    const r = await verifyRound({
      ...good,
      bets: [...good.bets, { id: 'a9', area: 'P', amount: 40 }],
    });
    expect(keys(r)['settle']).toBe(false);
  });

  it('中途加入（發牌後才收到承諾）：仍驗得過，但說明承諾不是押注前拿到的', async () => {
    const good = await goodRecord();
    const r = await verifyRound({ ...good, commitEarly: false });
    const c = r.items.find((i) => i.key === 'commit');
    expect(c?.ok).toBe(true);
    expect(c?.details.join('')).toContain('發牌之後');
    // 結論句是玩家第一眼讀到的：不能比證據多說（L-816）。
    expect(c?.summary).not.toContain('收注之前就固定了');
    expect(c?.summary).toContain('進桌時收到的承諾');
    expect(c?.summary).toContain('證明不了');
  });

  it('押注前就拿到承諾的局才說牌在收注之前就固定了', async () => {
    const good = await goodRecord();
    const c = (await verifyRound(good)).items.find((i) => i.key === 'commit');
    expect(c?.summary).toContain('收注之前就固定了');
  });

  it('中途加入、承諾又不符：說的是進桌時收到的承諾', async () => {
    const good = await goodRecord();
    const r = await verifyRound({ ...good, commitEarly: false, commit: '00'.repeat(32) });
    const c = r.items.find((i) => i.key === 'commit');
    expect(c?.ok).toBe(false);
    expect(c?.summary).toContain('進桌時收到的承諾不同');
    expect(c?.summary).not.toContain('開局時');
  });

  it('作廢的局：驗承諾並列出本來會發的牌', async () => {
    const good = await goodRecord();
    const r = await verifyRound({
      ...good,
      voided: true,
      dealt: null,
      winner: null,
      returns: null,
    });
    expect(r.ok).toBe(true);
    expect(r.items.map((i) => i.key)).toEqual(['commit', 'deal']);
    expect(r.items.find((i) => i.key === 'deal')?.summary).toContain('本來會發');
  });

  it('種子長度不對：第一項失敗，不丟例外', async () => {
    const good = await goodRecord();
    const r = await verifyRound({ ...good, seed: 'abcd' });
    expect(r.ok).toBe(false);
    expect(keys(r)['commit']).toBe(false);
  });
});

// 面板要的欄位（設計稿 games/baccarat/docs/design/verify-drafts.html 的「A＋B 建議的混搭」，擁有者 2026-12-15 拍板）：
// 四項用中性名詞；每一項有一句短的；不符的項目列出差在哪；牌不符時有上下兩排的牌面對照；整局先給一句結論。
describe('面板要的欄位', () => {
  const item = (r: Awaited<ReturnType<typeof verifyRound>>, key: string) => {
    const i = r.items.find((x) => x.key === key);
    if (i === undefined) throw new Error(`沒有 ${key}`);
    return i;
  };

  it('相符的局：四項用中性名詞、各一句短的，整局說相符', async () => {
    const r = await verifyRound(
      await goodRecord([
        { id: 'a1', area: 'B', amount: 100 },
        { id: 'a2', area: 'T', amount: 20 },
      ]),
    );
    expect(r.items.map((i) => i.title)).toEqual(['承諾', '牌', '勝負', '派彩']);
    expect(r.items.map((i) => i.mark)).toEqual(['ok', 'ok', 'ok', 'ok']);
    expect(r.mark).toBe('ok');
    expect(r.verdict).toBe('牌、勝負和你的派彩，都和用公開種子重算的相同。');
    expect(item(r, 'commit').brief).toBe('SHA-256(種子) 等於押注前收到的承諾');
    expect(item(r, 'deal').brief).toMatch(/^\d 張逐張相同$/);
    expect(item(r, 'outcome').brief).toContain('和公布的相同');
    expect(item(r, 'settle').brief).toContain('2 注照賠率都對');
    for (const i of r.items) {
      expect(i.diffs).toEqual([]);
      expect(i.compare).toBeNull();
    }
  });

  it('換了一張牌：差在哪一張、上下兩排框出那一張，整局結論先說那張牌', async () => {
    const good = await goodRecord([{ id: 'a1', area: 'B', amount: 100 }]);
    if (good.dealt === null) throw new Error('沒有牌');
    const orig = good.dealt.cards[3]?.card ?? 0;
    const fake = (orig + 1) % 416;
    const cards = good.dealt.cards.map((c, i) => (i === 3 ? { ...c, card: fake } : c));
    const r = await verifyRound({ ...good, dealt: { ...good.dealt, cards } });
    const d = item(r, 'deal');
    expect(d.mark).toBe('ng');
    expect(d.brief).toBe('莊的第 2 張不同');
    expect(d.diffs).toEqual([
      { where: '莊的第 2 張', shown: cardName(fake), recalc: cardName(orig) },
    ]);
    if (d.compare === null) throw new Error('沒有牌面對照');
    expect(d.compare.shown.filter((c) => c.differs)).toEqual([
      { side: 'B', card: fake, differs: true },
    ]);
    expect(d.compare.recalc.filter((c) => c.differs)).toEqual([
      { side: 'B', card: orig, differs: true },
    ]);
    expect(d.compare.recalc.map((c) => c.card)).toEqual(good.dealt.cards.map((c) => c.card));
    expect(r.mark).toBe('ng');
    expect(
      r.verdict.startsWith(
        `莊的第 2 張被換過：畫面上是 ${cardName(fake)}，種子算出是 ${cardName(orig)}`,
      ),
    ).toBe(true);
    // 不符的項目排在前面（面板照這個順序畫）。
    expect(r.items[0]?.ok).toBe(false);
  });

  it('勝方或點數不對：列出哪裡不同', async () => {
    const good = await goodRecord();
    if (good.dealt === null) throw new Error('沒有牌');
    const wrong: Area = good.winner === 'P' ? 'B' : 'P';
    const r = await verifyRound({
      ...good,
      winner: wrong,
      dealt: { ...good.dealt, winner: wrong, bankerPoints: (good.dealt.bankerPoints + 1) % 10 },
    });
    const o = item(r, 'outcome');
    expect(o.mark).toBe('ng');
    expect(o.diffs.map((x) => x.where)).toEqual(['莊的點數', '勝方']);
    expect(o.diffs[1]?.shown).toBe(wrong === 'P' ? '閒勝' : '莊勝');
  });

  it('派彩少給：列出哪一注、拿回多少與該拿回多少，整局結論說少拿多少', async () => {
    const good = await goodRecord([{ id: 'a1', area: 'B', amount: 100 }]);
    const want = good.returns?.[0]?.returned ?? 0;
    const returns = (good.returns ?? []).map((b) => ({ ...b, returned: b.returned - 5 }));
    const r = await verifyRound({ ...good, returns });
    const s = item(r, 'settle');
    expect(s.diffs).toEqual([{ where: '押莊 100 拿回', shown: fmt(want - 5), recalc: fmt(want) }]);
    expect(r.verdict).toContain('押莊 100 少拿 5');
  });

  it('結算裡多出你沒押的注：派彩不符', async () => {
    const good = await goodRecord([{ id: 'a1', area: 'B', amount: 100 }]);
    const extra = { betId: 'zz', area: 'P' as const, amount: 40, returned: 0 };
    const r = await verifyRound({ ...good, returns: [...(good.returns ?? []), extra] });
    const s = item(r, 'settle');
    expect(s.ok).toBe(false);
    expect(s.summary).toContain('押閒 40');
    expect(s.summary).toContain('你沒有押');
  });

  it('斷線時結算的局（本機沒有注的紀錄）：只核對伺服器列出的，不算多出來', async () => {
    const good = await goodRecord([{ id: 'a1', area: 'B', amount: 100 }]);
    const r = await verifyRound({ ...good, bets: [] });
    expect(item(r, 'settle').ok).toBe(true);
  });

  it('有押注但結算還沒收到：派彩先不比對，整局標部分相符', async () => {
    const good = await goodRecord([{ id: 'a1', area: 'B', amount: 100 }]);
    const r = await verifyRound({ ...good, returns: null });
    const s = item(r, 'settle');
    expect(s.ok).toBe(true);
    expect(s.mark).toBe('part');
    expect(s.brief).toContain('還沒收到');
    expect(r.ok).toBe(true);
    expect(r.mark).toBe('part');
    expect(r.verdict).toContain('結算還沒收到');
  });

  it('發牌後才進桌：承諾標「進桌後相符」，結論說押注前有沒有換過驗不到', async () => {
    const good = await goodRecord();
    const r = await verifyRound({ ...good, commitEarly: false });
    const c = item(r, 'commit');
    expect(c.mark).toBe('part');
    expect(c.brief).toBe('從你進桌到開牌，種子沒有被換過');
    expect(r.ok).toBe(true);
    expect(r.mark).toBe('part');
    expect(r.verdict).toContain('從你進桌到開牌，種子沒有被換過');
    expect(r.verdict).toContain('押注前有沒有換過，這局驗不到');
  });

  it('作廢的局：牌那一項叫「本來的牌」，一行列出閒、莊本來會拿到的牌', async () => {
    const good = await goodRecord();
    const r = await verifyRound({
      ...good,
      voided: true,
      dealt: null,
      winner: null,
      returns: null,
    });
    const d = item(r, 'deal');
    expect(d.title).toBe('本來的牌');
    expect(d.brief).toMatch(/^閒 .+；莊 .+$/);
    expect(d.compare).toBeNull();
    expect(r.verdict).toBe('種子和承諾相符；這局作廢沒有開牌，用種子算出本來會發的牌。');
  });

  it('種子不對：整局結論就是承諾那一項的話', async () => {
    const good = await goodRecord();
    const r = await verifyRound({ ...good, commit: '00'.repeat(32) });
    expect(r.mark).toBe('ng');
    expect(r.verdict).toBe(item(r, 'commit').summary);
  });
});
